package golden

import (
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"testing"
)

// RunPage replays every case of one FastAPI tutorial page, "<page>/<variant>"
// under root/cases, against the Go port registered for it, one parallel
// subtest per variant named after the variant (for example "001").
//
// apps maps a variant to a constructor of the Go port; the constructor is called
// once per case so that handlers with state start fresh. blocked maps a variant
// that cannot be ported yet to the reason; its subtest is skipped with that
// reason. A case without an entry in apps or blocked, and an entry without a
// case, are test errors, so a page cannot silently lose a variant.
//
// root is the path of the compat directory from the test's package directory
// (examples/<page> uses "../../compat").
func RunPage[H http.Handler](t *testing.T, root, page string, apps map[string]func() H, blocked map[string]string, extraIgnoredHeaders ...string) {
	t.Helper()
	// An unhandled error is logged by the app (slog's default logger); the
	// scenarios that provoke a 500 would fill the test output with stack traces.
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.DiscardHandler))
	t.Cleanup(func() { slog.SetDefault(prev) })
	names, err := Cases(root)
	if err != nil {
		t.Fatal(err)
	}
	variants, problems := planPage(names, page, apps, blocked)
	for _, p := range problems {
		t.Error(p)
	}
	prefix := page + "/"
	for _, v := range variants {
		t.Run(v, func(t *testing.T) {
			t.Parallel()
			if why, ok := blocked[v]; ok {
				t.Skipf("blocked: %s", why)
			}
			mk, ok := apps[v]
			if !ok {
				t.Skip("no Go port (reported above)")
			}
			c, err := LoadCase(root, prefix+v)
			if err != nil {
				t.Fatal(err)
			}
			for _, r := range c.Scenario.Requests {
				if r.Skip != "" {
					t.Logf("known difference, request %q not compared: %s", r.Name, r.Skip)
				}
			}
			for _, k := range c.Scenario.KnownOpenAPIDiffs {
				t.Logf("known difference in openapi.json at %s: %s", k.Path, k.Reason)
			}
			Run(t, c, mk(), extraIgnoredHeaders...)
		})
	}
}

// planPage matches the cases "<page>/<variant>" among names with the Go ports:
// it returns the variants to run (sorted) and the problems, which the caller
// reports as test errors: a page without cases, an app or a blocked entry
// without a case, a variant registered as both a port and blocked, and a case
// that has neither.
func planPage[H http.Handler](names []string, page string, apps map[string]func() H, blocked map[string]string) (variants, problems []string) {
	prefix := page + "/"
	have := map[string]bool{}
	for _, n := range names {
		if variant, ok := strings.CutPrefix(n, prefix); ok && !strings.Contains(variant, "/") {
			have[variant] = true
		}
	}
	if len(have) == 0 {
		return nil, []string{fmt.Sprintf("no cases under cases/%s", page)}
	}
	for v := range apps {
		if !have[v] {
			problems = append(problems, fmt.Sprintf("app %q has no case %s%s", v, prefix, v))
		}
		if _, both := blocked[v]; both {
			problems = append(problems, fmt.Sprintf("variant %q is registered both as a port and as blocked", v))
		}
	}
	for v := range blocked {
		if !have[v] {
			problems = append(problems, fmt.Sprintf("blocked variant %q has no case %s%s", v, prefix, v))
		}
	}
	for v := range have {
		_, port := apps[v]
		_, block := blocked[v]
		if !port && !block {
			problems = append(problems, fmt.Sprintf("case %s%s has no Go port: register it in apps (or in blocked with a reason)", prefix, v))
		}
		variants = append(variants, v)
	}
	sort.Strings(variants)
	sort.Strings(problems)
	return variants, problems
}
