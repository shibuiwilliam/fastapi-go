package golden

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// Scenario is compat/cases/<case>/scenario.json.
type Scenario struct {
	Description string `json:"description,omitempty"`
	// Source names the FastAPI tutorial file the case was generated from,
	// relative to .ref/fastapi/docs_src and without ".py" (informational on
	// the Go side; gen.py imports it instead of app.py).
	Source string `json:"source,omitempty"`
	// FreezeTime, if set, is the time (RFC 3339, the only accepted value is 2100-01-01T00:00:00Z)
	// at which gen.py froze datetime.now() of the tutorial module, so that what depends on the
	// clock (the exp claim of a JWT) is the same on every run. It is informational on the Go side:
	// the port freezes its own clock at the same time (examples/security-oauth2-jwt).
	FreezeTime string `json:"freeze_time,omitempty"`
	// KnownOpenAPIDiffs lists differences between FastAPI Go's OpenAPI document
	// and FastAPI's that are understood and accepted (a Go type that stands in
	// for a Python one). Check ignores a difference whose JSON path is exactly
	// one of the paths (a leaf, no prefix), and reports a known difference that
	// no longer occurs; RunPage logs them.
	KnownOpenAPIDiffs []KnownDiff `json:"known_openapi_diffs,omitempty"`
	// OpenAPIPath is where the app serves its OpenAPI document when it is not
	// the default OpenAPIPath (FastAPI(openapi_url=...)).
	OpenAPIPath string `json:"openapi_path,omitempty"`
	// VolatileHeaders are response headers whose value changes from run to run
	// (X-Process-Time, Last-Modified, ETag of a file): only their presence is
	// compared (both sides record "<volatile>").
	VolatileHeaders []string `json:"volatile_headers,omitempty"`
	// The fields below are read by gen.py only: Cwd, CwdRef, CwdTmp and Env set
	// the working directory and the environment the Python app is loaded in.
	Cwd      string            `json:"cwd,omitempty"`
	CwdRef   string            `json:"cwd_ref,omitempty"`
	CwdTmp   bool              `json:"cwd_tmp,omitempty"`
	Env      map[string]string `json:"env,omitempty"`
	Requests []Request         `json:"requests"`
}

// KnownDiff is an accepted difference: Path is the exact JSON path of the leaf ("$.components...")
// of the OpenAPI node, Reason says why.
type KnownDiff struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// Case is one loaded differential-test case.
type Case struct {
	Name     string
	Scenario Scenario
	// Entries are the golden responses, one per scenario request, in order.
	Entries []Entry
	// OpenAPI is the golden openapi.json, exactly as written by gen.py.
	OpenAPI []byte
	// OpenAPIWireSHA256 is the hex SHA-256 of the bytes that FastAPI answered
	// for GET <openapi url> (compact JSON, ensure_ascii off, as Starlette's
	// JSONResponse writes it), from openapi.sha256. Empty when the file is
	// absent. Check compares the Go bytes with it: the key order, the number
	// spelling (1.0 and 1) and the escaping are all part of it.
	OpenAPIWireSHA256 string
}

// OpenAPIPath is where Check fetches the OpenAPI document from the handler
// (FastAPI's default openapi_url).
const OpenAPIPath = "/openapi.json"

// Cases lists the case names under root/cases, sorted. A case is a directory
// holding a scenario.json; cases may be nested (a tutorial page with several
// variants is "<page>/<NNN>"), and the name is the slash-separated path below
// root/cases.
func Cases(root string) ([]string, error) {
	base := filepath.Join(root, "cases")
	var names []string
	err := filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || d.Name() != "scenario.json" {
			return nil
		}
		rel, err := filepath.Rel(base, filepath.Dir(path))
		if err != nil {
			return err
		}
		names = append(names, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	return names, nil
}

// LoadCase reads root/cases/<name>/scenario.json and the golden files under
// root/testdata/golden/<name>, and verifies that they correspond to each other.
func LoadCase(root, name string) (*Case, error) {
	c := &Case{Name: name}
	if err := readJSON(filepath.Join(root, "cases", filepath.FromSlash(name), "scenario.json"), &c.Scenario); err != nil {
		return nil, err
	}
	gdir := filepath.Join(root, "testdata", "golden", filepath.FromSlash(name))
	if err := readJSON(filepath.Join(gdir, "responses.json"), &c.Entries); err != nil {
		return nil, fmt.Errorf("%w (generate the golden files with `make compat`)", err)
	}
	var err error
	if c.OpenAPI, err = os.ReadFile(filepath.Join(gdir, "openapi.json")); err != nil {
		return nil, fmt.Errorf("%w (generate the golden files with `make compat`)", err)
	}
	if b, err := os.ReadFile(filepath.Join(gdir, "openapi.sha256")); err == nil {
		c.OpenAPIWireSHA256 = strings.TrimSpace(string(b))
	}
	if len(c.Entries) != len(c.Scenario.Requests) {
		return nil, fmt.Errorf("case %q: scenario has %d requests but golden has %d entries: regenerate with `make compat`",
			name, len(c.Scenario.Requests), len(c.Entries))
	}
	for i, r := range c.Scenario.Requests {
		if r.Name == "" || r.Name != c.Entries[i].Name {
			return nil, fmt.Errorf("case %q: request %d is %q in the scenario but %q in the golden file: regenerate with `make compat`",
				name, i, r.Name, c.Entries[i].Name)
		}
	}
	return c, nil
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// Check replays the case against h and returns every difference from the
// golden files, each prefixed with the request name (or "openapi.json").
// extraIgnoredHeaders are lower-case header names to disregard in addition to
// the volatile ones. A nil result means h behaves like the Python reference.
func Check(c *Case, h http.Handler, extraIgnoredHeaders ...string) []string {
	var diffs []string
	for i, req := range c.Scenario.Requests {
		got, err := Do(h, req)
		if req.Skip != "" {
			// FastAPI ran the request, so the app runs it too (state that later
			// requests depend on); only the comparison is skipped.
			continue
		}
		if err != nil {
			diffs = append(diffs, req.Name+": "+err.Error())
			continue
		}
		want := c.Entries[i]
		want.Headers = NormalizeHeaders(want.Headers, extraIgnoredHeaders...)
		got.Headers = NormalizeHeaders(got.Headers, extraIgnoredHeaders...)
		for _, h := range c.Scenario.VolatileHeaders {
			if _, ok := got.Headers[strings.ToLower(h)]; ok {
				got.Headers[strings.ToLower(h)] = []string{"<volatile>"}
			}
		}
		compare := CompareEntry
		switch {
		case req.Unordered:
			compare = CompareEntryUnordered
		case len(req.UnorderedPaths) > 0:
			compare = func(w, g Entry) []string { return CompareEntryUnorderedAt(w, g, req.UnorderedPaths) }
		}
		for _, d := range compare(want, got) {
			diffs = append(diffs, req.Name+": "+d)
		}
	}
	path := OpenAPIPath
	if c.Scenario.OpenAPIPath != "" {
		path = c.Scenario.OpenAPIPath
	}
	got, err := Do(h, Request{Name: "openapi", Method: http.MethodGet, Path: path})
	switch {
	case err != nil:
		diffs = append(diffs, "openapi.json: "+err.Error())
	case got.Status != http.StatusOK:
		diffs = append(diffs, fmt.Sprintf("openapi.json: status: want 200, got %d", got.Status))
	case got.Body.Type != BodyJSON:
		diffs = append(diffs, fmt.Sprintf("openapi.json: body: want type %q, got %q", BodyJSON, got.Body.Type))
	default:
		used := make([]bool, len(c.Scenario.KnownOpenAPIDiffs))
		for _, d := range CompareOpenAPI(c.OpenAPI, got.Body.Value) {
			if i := c.knownOpenAPIDiff(d); i >= 0 {
				used[i] = true
				continue
			}
			diffs = append(diffs, "openapi.json: "+d)
		}
		if want := c.OpenAPIWireSHA256; want != "" {
			if sum := sha256.Sum256(got.Raw); hex.EncodeToString(sum[:]) != want {
				diffs = append(diffs, fmt.Sprintf("openapi.json: the bytes differ from FastAPI's (sha256 %x, want %s, %d bytes): the document is equal as JSON, so the spelling of a number, the escaping or the separators differ", sum, want, len(got.Raw)))
			}
		}
		for i, k := range c.Scenario.KnownOpenAPIDiffs {
			if !used[i] {
				diffs = append(diffs, fmt.Sprintf("openapi.json: known difference %s no longer occurs: remove it from known_openapi_diffs", k.Path))
			}
		}
	}
	return diffs
}

// Run is Check reporting through t: every difference is a test error.
func Run(t testing.TB, c *Case, h http.Handler, extraIgnoredHeaders ...string) {
	t.Helper()
	for _, d := range Check(c, h, extraIgnoredHeaders...) {
		t.Error(d)
	}
}

// knownOpenAPIDiff returns the index of the known difference that the
// difference d ("$.path: message") is, or -1. A known difference names the exact
// JSON path of one leaf: a path is not a prefix.
func (c *Case) knownOpenAPIDiff(d string) int {
	path, _, _ := strings.Cut(d, ": ")
	for i, k := range c.Scenario.KnownOpenAPIDiffs {
		if path == k.Path {
			return i
		}
	}
	return -1
}
