package core

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/di"
)

// Dependency overrides (P3-07; FastAPI: app.dependency_overrides, the override step of
// solve_dependencies in fastapi/dependencies/utils.py; tests/test_dependency_overrides.py,
// tests/test_dependency_security_overrides.py and docs_src/dependency_testing). The golden
// test (di_lifespan_golden_test.go: dep_overrides, sec_overrides, testing_dependencies)
// replays every case of those tests; these are the properties around it.

type (
	ovName  string
	ovStore struct{ kind string }
	ovTx    struct{ id int }
)

// An override is app-wide: it replaces the dependency for routes of the App, of an included
// router, behind Dependencies(...), and for the dependency of another dependency ("the
// override applies wherever the original would"), and ClearOverride of one type leaves the
// others in place.
func TestOverrideIsAppWide(t *testing.T) {
	t.Parallel()
	log := &diLog{}
	a := New()
	Provide(a, func(context.Context, struct{}) (ovName, error) { return "real", nil })
	Provide(a, func(context.Context, struct{}) (*ovStore, error) { return &ovStore{"real"}, nil })
	Provide(a, func(_ context.Context, in struct {
		N ovName `depends:""`
	}) (ovTx, error) {
		log.add("tx for " + string(in.N))
		return ovTx{len(in.N)}, nil
	})
	h := func(_ context.Context, in struct {
		N ovName   `depends:""`
		S *ovStore `depends:""`
	}) (string, error) {
		return string(in.N) + "/" + in.S.kind, nil
	}
	Get(a, "/top", h, Name("top"))
	r := NewRouter()
	Get(r, "/in", h, Name("in"))
	Get(r, "/side", func(context.Context, struct{}) (string, error) { return "ok", nil }, Name("side"),
		Dependencies(di.Dep[ovTx]()))
	a.IncludeRouter(r, Prefix("/r"))

	get := func(p string) string {
		t.Helper()
		rec, c := slServe(a, p)
		if rec.Code != 200 || len(c.errs) != 0 {
			t.Fatalf("%s = %d %q %v", p, rec.Code, rec.Body, c.errs)
		}
		return rec.Body.String()
	}
	if got := get("/top") + get("/r/in"); got != `"real/real""real/real"` {
		t.Fatalf("before = %s", got)
	}
	OverrideValue[ovName](a, "fake")
	Override[*ovStore](a, func(context.Context, struct{}) (*ovStore, error) { return &ovStore{"fake"}, nil })
	if got := get("/top") + get("/r/in"); got != `"fake/fake""fake/fake"` {
		t.Fatalf("overridden = %s", got)
	}
	get("/r/side")
	if got := strings.Join(log.all(), ","); got != "tx for fake" {
		t.Fatalf("the dependency of a dependency was not overridden: %s", got)
	}
	ClearOverride[ovName](a)
	if got := get("/top"); got != `"real/fake"` {
		t.Fatalf("after ClearOverride[ovName] = %s", got)
	}
	a.ClearOverrides()
	if got := get("/top"); got != `"real/real"` {
		t.Fatalf("after ClearOverrides = %s", got)
	}
}

// An override may add or remove a teardown: the cleanup that runs is that of the dependency
// in effect (FastAPI: the override of a function by a generator and the reverse).
func TestOverrideChangesTheCleanup(t *testing.T) {
	t.Parallel()
	log := &diLog{}
	a := New()
	ProvideWithCleanup(a, func(context.Context, struct{}) (ovTx, di.Cleanup, error) {
		log.add("open real")
		return ovTx{1}, func(context.Context, error) error { log.add("close real"); return nil }, nil
	})
	Get(a, "/x", func(_ context.Context, in struct {
		T ovTx `depends:""`
	}) (int, error) {
		return in.T.id, nil
	}, Name("x"))
	run := func() string {
		t.Helper()
		log.items = nil
		rec, _ := slServe(a, "/x")
		cuWait(a)
		return fmt.Sprintf("%d %s [%s]", rec.Code, rec.Body, strings.Join(log.all(), ","))
	}
	if got := run(); got != "200 1 [open real,close real]" {
		t.Fatalf("real: %s", got)
	}
	Override[ovTx](a, func(context.Context, struct{}) (ovTx, error) {
		log.add("plain override")
		return ovTx{2}, nil
	})
	if got := run(); got != "200 2 [plain override]" {
		t.Fatalf("plain override: %s", got)
	}
	OverrideWithCleanup[ovTx](a, func(context.Context, struct{}) (ovTx, di.Cleanup, error) {
		log.add("open fake")
		return ovTx{3}, func(context.Context, error) error { log.add("close fake"); return nil }, nil
	})
	if got := run(); got != "200 3 [open fake,close fake]" {
		t.Fatalf("override with cleanup: %s", got)
	}
}

// A struct dependency (FastAPI: a class dependency) can be overridden by a function.
type ovStructDep struct {
	Q string `query:"q" default:"orig"`
}

func TestOverrideOfAStructDependency(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/x", func(_ context.Context, in struct {
		D ovStructDep `depends:""`
	}) (string, error) {
		return in.D.Q, nil
	}, Name("x"))
	if rec, _ := slServe(a, "/x?q=a"); rec.Body.String() != `"a"` {
		t.Fatalf("= %q", rec.Body)
	}
	Override[ovStructDep](a, func(_ context.Context, in struct {
		Other string `query:"other" default:"none"`
	}) (ovStructDep, error) {
		return ovStructDep{Q: "override:" + in.Other}, nil
	})
	if rec, _ := slServe(a, "/x?q=a&other=b"); rec.Body.String() != `"override:b"` {
		t.Fatalf("overridden = %q", rec.Body)
	}
}

// A change of the overrides made while a request runs takes effect for the next request.
// FastAPI reads dependency_overrides at every dependency of the request, so an override
// installed by an earlier dependency applies to the later ones at once
// (test_override_installed_by_earlier_dependency_applies_immediately); here the graph of a
// request is the one compiled when the request started (docs/compat.md).
func TestOverrideChangedDuringARequestAppliesToTheNextOne(t *testing.T) {
	t.Parallel()
	type configure struct{}
	a := New()
	Provide(a, func(context.Context, struct{}) (ovName, error) { return "original", nil })
	Provide(a, func(context.Context, struct{}) (configure, error) {
		OverrideValue[ovName](a, "replacement")
		return configure{}, nil
	})
	Get(a, "/x", func(_ context.Context, in struct {
		C configure `depends:""`
		N ovName    `depends:""`
	}) (string, error) {
		return string(in.N), nil
	}, Name("x"))
	for i, want := range []string{`"original"`, `"replacement"`, `"replacement"`} {
		if rec, _ := slServe(a, "/x"); rec.Body.String() != want {
			t.Fatalf("request %d = %q, want %s", i, rec.Body, want)
		}
	}
}

// An override that takes SecurityScopes gets the scopes of the dependant that asked for the
// original (FastAPI: parent_oauth_scopes of the get_dependant call of the override), together
// with the scopes the use itself declares.
func TestOverrideInheritsTheScopesOfItsParent(t *testing.T) {
	t.Parallel()
	type tok []string
	type user []string
	a := New()
	Provide(a, func(_ context.Context, in struct{ SC di.SecurityScopes }) (tok, error) {
		return tok(append([]string{"orig"}, in.SC.Scopes...)), nil
	})
	Provide(a, func(_ context.Context, in struct {
		T tok `security:"own"`
	}) (user, error) {
		return user(in.T), nil
	})
	Get(a, "/x", func(_ context.Context, in struct {
		U user `security:"route"`
	}) ([]string, error) {
		return in.U, nil
	}, Name("x"))
	if rec, _ := slServe(a, "/x"); rec.Body.String() != `["orig","route","own"]` {
		t.Fatalf("= %q", rec.Body)
	}
	Override[tok](a, func(_ context.Context, in struct{ SC di.SecurityScopes }) (tok, error) {
		return tok(append([]string{"fake"}, in.SC.Scopes...)), nil
	})
	if rec, _ := slServe(a, "/x"); rec.Body.String() != `["fake","route","own"]` {
		t.Fatalf("overridden = %q", rec.Body)
	}
}

// Overrides can be changed while requests are served (a test that runs in parallel with
// others on one app, a dev tool): every request sees one of the sets, never a mix, under -race.
func TestOverridesChangedWhileServing(t *testing.T) {
	t.Parallel()
	a := New()
	Provide(a, func(context.Context, struct{}) (ovName, error) { return "real", nil })
	Provide(a, func(_ context.Context, in struct {
		N ovName `depends:""`
	}) (ovTx, error) {
		return ovTx{len(in.N)}, nil
	})
	Get(a, "/x", func(_ context.Context, in struct {
		N ovName `depends:""`
		T ovTx   `depends:""`
	}) (string, error) {
		return fmt.Sprintf("%s/%d", in.N, in.T.id), nil
	}, Name("x"))
	plBuild(t, a)
	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Go(func() {
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			if i%2 == 0 {
				OverrideValue[ovName](a, "fake!")
			} else {
				a.ClearOverrides()
			}
		}
	})
	var servers sync.WaitGroup
	for range 6 {
		servers.Go(func() {
			for range 200 {
				rec, _ := slServe(a, "/x")
				if b := rec.Body.String(); b != `"real/4"` && b != `"fake!/5"` {
					t.Errorf("a mix of the override sets: %q", b)
					return
				}
			}
		})
	}
	servers.Wait()
	close(stop)
	wg.Wait()
}
