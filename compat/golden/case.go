package golden

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// Scenario is compat/cases/<case>/scenario.json.
type Scenario struct {
	Description string    `json:"description,omitempty"`
	Requests    []Request `json:"requests"`
}

// Case is one loaded differential-test case.
type Case struct {
	Name     string
	Scenario Scenario
	// Entries are the golden responses, one per scenario request, in order.
	Entries []Entry
	// OpenAPI is the golden openapi.json, exactly as written by gen.py.
	OpenAPI []byte
}

// OpenAPIPath is where Check fetches the OpenAPI document from the handler
// (FastAPI's default openapi_url).
const OpenAPIPath = "/openapi.json"

// Cases lists the case names under root/cases (directories holding a
// scenario.json), sorted.
func Cases(root string) ([]string, error) {
	ents, err := os.ReadDir(filepath.Join(root, "cases"))
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, "cases", e.Name(), "scenario.json")); err == nil {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

// LoadCase reads root/cases/<name>/scenario.json and the golden files under
// root/testdata/golden/<name>, and verifies that they correspond to each other.
func LoadCase(root, name string) (*Case, error) {
	c := &Case{Name: name}
	if err := readJSON(filepath.Join(root, "cases", name, "scenario.json"), &c.Scenario); err != nil {
		return nil, err
	}
	gdir := filepath.Join(root, "testdata", "golden", name)
	if err := readJSON(filepath.Join(gdir, "responses.json"), &c.Entries); err != nil {
		return nil, fmt.Errorf("%w (generate the golden files with `make compat`)", err)
	}
	var err error
	if c.OpenAPI, err = os.ReadFile(filepath.Join(gdir, "openapi.json")); err != nil {
		return nil, fmt.Errorf("%w (generate the golden files with `make compat`)", err)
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
		if err != nil {
			diffs = append(diffs, req.Name+": "+err.Error())
			continue
		}
		want := c.Entries[i]
		want.Headers = NormalizeHeaders(want.Headers, extraIgnoredHeaders...)
		got.Headers = NormalizeHeaders(got.Headers, extraIgnoredHeaders...)
		for _, d := range CompareEntry(want, got) {
			diffs = append(diffs, req.Name+": "+d)
		}
	}
	got, err := Do(h, Request{Name: "openapi", Method: http.MethodGet, Path: OpenAPIPath})
	switch {
	case err != nil:
		diffs = append(diffs, "openapi.json: "+err.Error())
	case got.Status != http.StatusOK:
		diffs = append(diffs, fmt.Sprintf("openapi.json: status: want 200, got %d", got.Status))
	case got.Body.Type != BodyJSON:
		diffs = append(diffs, fmt.Sprintf("openapi.json: body: want type %q, got %q", BodyJSON, got.Body.Type))
	default:
		for _, d := range CompareOpenAPI(c.OpenAPI, got.Body.Value) {
			diffs = append(diffs, "openapi.json: "+d)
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
