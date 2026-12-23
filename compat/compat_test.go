package compat_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
)

// apps maps a case name to a constructor of the Go port of that case's
// specification app. Register an entry when the port becomes importable; until
// then the case is skipped. (examples/* are package main, so a port has to be
// exposed from a library package or a compat-local file first.)
var apps = map[string]func() http.Handler{}

func loadAll(t *testing.T) []*golden.Case {
	t.Helper()
	names, err := golden.Cases(".")
	if err != nil {
		t.Fatal(err)
	}
	if len(names) == 0 {
		t.Fatal("no cases found under compat/cases")
	}
	var cs []*golden.Case
	for _, n := range names {
		c, err := golden.LoadCase(".", n)
		if err != nil {
			t.Fatalf("case %s: %v", n, err)
		}
		cs = append(cs, c)
	}
	return cs
}

// TestCases checks every case's golden files against the Go implementation.
func TestCases(t *testing.T) {
	for _, c := range loadAll(t) {
		t.Run(c.Name, func(t *testing.T) {
			mk, ok := apps[c.Name]
			if !ok {
				t.Skipf("no Go app registered for %q yet (the examples/%s port is still an API stub)", c.Name, c.Name)
			}
			golden.Run(t, c, mk())
		})
	}
}

// TestRegisteredAppsHaveCases guards against typos in apps.
func TestRegisteredAppsHaveCases(t *testing.T) {
	known := map[string]bool{}
	for _, c := range loadAll(t) {
		known[c.Name] = true
	}
	for name := range apps {
		if !known[name] {
			t.Errorf("apps[%q] has no case under compat/cases", name)
		}
	}
}

// firstStepsReference is a hand-written net/http handler that behaves like the
// first-steps app. It is not part of FastAPI Go: it validates the harness
// end to end against the real Python golden files (status, headers including
// content-length and Allow, bodies, and the OpenAPI document with key order).
func firstStepsReference(openapi []byte) http.Handler {
	writeJSON := func(w http.ResponseWriter, status int, body string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			if r.Method != http.MethodGet {
				w.Header().Set("Allow", "GET")
				writeJSON(w, http.StatusMethodNotAllowed, `{"detail":"Method Not Allowed"}`)
				return
			}
			writeJSON(w, http.StatusOK, `{"message":"Hello World"}`)
		case "/openapi.json":
			writeJSON(w, http.StatusOK, string(openapi))
		default:
			writeJSON(w, http.StatusNotFound, `{"detail":"Not Found"}`)
		}
	})
}

func TestHarnessAgainstFirstStepsGolden(t *testing.T) {
	var c *golden.Case
	for _, cc := range loadAll(t) {
		if cc.Name == "first-steps" {
			c = cc
		}
	}
	if c == nil {
		t.Fatal("first-steps case missing")
	}
	// The OpenAPI document is served verbatim, so this passes only if the
	// golden file round-trips through the comparison (including key order).
	golden.Run(t, c, firstStepsReference(c.OpenAPI))

	// And the facts the reference sources dictate (fastapi/routing.py,
	// starlette/routing.py), so that a broken generator cannot pass silently.
	by := map[string]golden.Entry{}
	for _, e := range c.Entries {
		by[e.Name] = e
	}
	if e := by["root"]; e.Status != 200 || len(golden.CompareJSON(e.Body.Value, []byte(`{"message":"Hello World"}`))) != 0 {
		t.Errorf("root = %d %s", e.Status, e.Body.Value)
	}
	if e := by["not-found"]; e.Status != 404 || len(golden.CompareJSON(e.Body.Value, []byte(`{"detail":"Not Found"}`))) != 0 {
		t.Errorf("not-found = %d %s", e.Status, e.Body.Value)
	}
	if e := by["method-not-allowed"]; e.Status != 405 || strings.Join(e.Headers["allow"], ",") != "GET" {
		t.Errorf("method-not-allowed = %d allow=%v", e.Status, e.Headers["allow"])
	}
	for _, e := range c.Entries {
		for _, h := range []string{"date", "server"} {
			if _, ok := e.Headers[h]; ok {
				t.Errorf("%s: volatile header %q not normalized away", e.Name, h)
			}
		}
	}
	if !strings.Contains(string(c.OpenAPI), `"operationId": "root__get"`) {
		t.Error("openapi.json lacks operationId root__get")
	}
}
