package compat_test

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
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
				t.Skipf("no Go app registered for %q: the tutorial cases are replayed by the tests of examples/<page> (golden.RunPage)", c.Name)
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
		if cc.Name == "first-steps/001" {
			c = cc
		}
	}
	if c == nil {
		t.Fatal("first-steps/001 case missing")
	}
	// The OpenAPI document is served as FastAPI writes it (the golden file without
	// its indentation), so this passes only if the golden file round-trips through
	// the comparison (key order and bytes included).
	var wire bytes.Buffer
	if err := json.Compact(&wire, c.OpenAPI); err != nil {
		t.Fatal(err)
	}
	golden.Run(t, c, firstStepsReference(wire.Bytes()))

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

// TestNoOrphanGolden checks that every golden directory belongs to a case, and
// has both of its files: a renamed or removed case must not leave its golden
// files behind.
func TestNoOrphanGolden(t *testing.T) {
	known := map[string]bool{}
	for _, c := range loadAll(t) {
		known[c.Name] = true
	}
	root := filepath.Join("testdata", "golden")
	dirs := map[string]bool{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if d.Name() != "responses.json" && d.Name() != "openapi.json" && d.Name() != "openapi.sha256" {
			t.Errorf("%s: unexpected file in the golden directory", path)
			return nil
		}
		rel, err := filepath.Rel(root, filepath.Dir(path))
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		dirs[name] = true
		if !known[name] {
			t.Errorf("%s: the golden files of %q have no case under compat/cases", path, name)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for name := range dirs {
		for _, f := range []string{"responses.json", "openapi.json", "openapi.sha256"} {
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(name), f)); err != nil {
				t.Errorf("golden of %q lacks %s", name, f)
			}
		}
	}
}

// multiPortPages are pages that two or more examples replay on purpose: they are
// different Go ports of one FastAPI page (sql-databases: the in-memory example
// and the database/sql one) checked against the same golden.
var multiPortPages = map[string]bool{"sql-databases": true}

var runPageRE = regexp.MustCompile(`golden\.RunPage\(\s*t,\s*"\.\./\.\./compat",\s*"([^"]+)"`)

// TestEveryCaseIsReplayed checks that every case is replayed by some test: a
// case "<page>/<variant>" needs examples/*/main_test.go to call
// golden.RunPage for that page (RunPage itself fails for a variant without a Go
// port or a blocked reason), and any other case needs an app registered in this
// package.
func TestEveryCaseIsReplayed(t *testing.T) {
	pages := map[string]string{} // page -> test file
	tests, err := filepath.Glob(filepath.Join("..", "examples", "*", "*_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range tests {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range runPageRE.FindAllSubmatch(b, -1) {
			if prev, dup := pages[string(m[1])]; dup && !multiPortPages[string(m[1])] {
				t.Errorf("page %q is replayed by both %s and %s", m[1], prev, f)
			}
			pages[string(m[1])] = f
		}
	}
	used := map[string]bool{}
	for _, c := range loadAll(t) {
		page, _, nested := strings.Cut(c.Name, "/")
		switch {
		case nested:
			if _, ok := pages[page]; !ok {
				t.Errorf("case %s: no examples/*/*_test.go calls golden.RunPage for the page %q", c.Name, page)
			}
			used[page] = true
		default:
			if _, ok := apps[c.Name]; !ok {
				t.Errorf("case %s is not replayed: register an app for it in compat's apps, or move it under a page", c.Name)
			}
		}
	}
	for page, f := range pages {
		if !used[page] {
			t.Errorf("%s replays page %q, which has no cases", f, page)
		}
	}
}

// TestSourcesExist checks that the tutorial file a case names exists in the
// reference checkout. It is skipped without .ref (make ref).
func TestSourcesExist(t *testing.T) {
	docsSrc := filepath.Join("..", ".ref", "fastapi", "docs_src")
	if _, err := os.Stat(docsSrc); err != nil {
		t.Skip("no reference checkout (.ref/fastapi); run `make ref`")
	}
	for _, c := range loadAll(t) {
		if c.Scenario.Source == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(docsSrc, filepath.FromSlash(c.Scenario.Source)+".py")); err != nil {
			t.Errorf("case %s: source %q: %v", c.Name, c.Scenario.Source, err)
		}
	}
}

// TestEveryCaseHasOpenAPIBytes checks that the golden of every case holds the
// digest of the bytes FastAPI served for its OpenAPI document, so that golden.Check
// compares the document byte for byte (key order, number spelling, escaping).
func TestEveryCaseHasOpenAPIBytes(t *testing.T) {
	for _, c := range loadAll(t) {
		if len(c.OpenAPIWireSHA256) != 64 {
			t.Errorf("case %s: no openapi.sha256 (regenerate the golden files with `make compat`)", c.Name)
		}
	}
}
