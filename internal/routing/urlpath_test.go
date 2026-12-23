package routing

import (
	"errors"
	"strings"
	"testing"
)

func TestURLPath(t *testing.T) {
	t.Parallel()
	cases := []struct {
		pattern string
		params  map[string]any
		want    string
		err     string
	}{
		{"/", nil, "/", ""},
		{"/users/{username}", map[string]any{"username": "tomchristie"}, "/users/tomchristie", ""},
		{"/int/{param:int}", map[string]any{"param": 5}, "/int/5", ""},
		{"/path-with-parentheses({param:int})", map[string]any{"param": 7}, "/path-with-parentheses(7)", ""},
		{"/float/{param:float}", map[string]any{"param": 25.5}, "/float/25.5", ""},
		{"/path/{param:path}", map[string]any{"param": "some/example"}, "/path/some/example", ""},
		{"/uuid/{param:uuid}", map[string]any{"param": UUID{0xec, 0x38, 0xdf, 0x32, 0xce, 0xda, 0x4c, 0xfa, 0x9b, 0x4a, 0x1a, 0xeb, 0x94, 0xad, 0x55, 0x1a}},
			"/uuid/ec38df32-ceda-4cfa-9b4a-1aeb94ad551a", ""},
		{"/date/{y}-{m}", map[string]any{"y": "2024", "m": "05"}, "/date/2024-05", ""},
		// test_url_path_for_with_placeholder_like_value
		{"/{category}/{id}", map[string]any{"category": "{id}", "id": "42"}, "/{id}/42", ""},
		// test_url_path_for_with_double_slash_path
		{"/{path:path}", map[string]any{"path": "/example.org/a"}, "/%2Fexample.org/a", ""},
		{"/{path:path}", map[string]any{"path": `\example.org/a`}, "/%5Cexample.org/a", ""},
		// to_string assertions surface as errors
		{"/users/{username}", map[string]any{"username": "tom/christie"}, "", "May not contain path separators"},
		{"/users/{username}", map[string]any{"username": ""}, "", "Must not be empty"},
		// the parameter set must match exactly
		{"/users/{username}", nil, "", "no match"},
		{"/users/{username}", map[string]any{"username": "a", "extra": 1}, "", "no match"},
		{"/users/{username}", map[string]any{"other": "a"}, "", "no match"},
		{"/", map[string]any{"x": 1}, "", "no match"},
	}
	for _, tc := range cases {
		p := mustCompile(t, tc.pattern)
		got, err := p.URLPath(tc.params)
		switch {
		case tc.err == "" && (err != nil || got != tc.want):
			t.Errorf("%q %v = %q, %v; want %q", tc.pattern, tc.params, got, err, tc.want)
		case tc.err == "no match" && !errors.Is(err, ErrParamsMismatch):
			t.Errorf("%q %v: err = %v, want ErrParamsMismatch", tc.pattern, tc.params, err)
		case tc.err != "" && tc.err != "no match" && (err == nil || !strings.Contains(err.Error(), tc.err)):
			t.Errorf("%q %v: err = %v, want %q", tc.pattern, tc.params, err, tc.err)
		}
	}
	// Value errors are not "no match": the router must propagate them.
	p := mustCompile(t, "/users/{username}")
	_, err := p.URLPath(map[string]any{"username": ""})
	var pe *ParamError
	if errors.Is(err, ErrParamsMismatch) || !errors.As(err, &pe) || pe.Param != "username" {
		t.Errorf("err = %#v", err)
	}
}

func TestReplace(t *testing.T) {
	t.Parallel()
	// test_url_path_for_mount_keeps_missing_params
	m, err := CompileMount("/{tenant}")
	if err != nil {
		t.Fatal(err)
	}
	got, rest, err := m.Replace(map[string]any{"path": ""})
	if err != nil || got != "/{tenant}/" || len(rest) != 0 {
		t.Errorf("Replace = %q %v %v", got, rest, err)
	}
	got, rest, err = m.Replace(map[string]any{"path": "", "tenant": "acme", "other": 1})
	if err != nil || got != "/acme/" || len(rest) != 1 || rest["other"] != 1 {
		t.Errorf("Replace = %q %v %v", got, rest, err)
	}
	// The input map is never modified.
	in := map[string]any{"path": "x", "tenant": "t"}
	if _, _, err := m.Replace(in); err != nil || len(in) != 2 {
		t.Errorf("input modified: %v %v", in, err)
	}
	// No params at all: the format is returned as is, placeholders included.
	got, rest, err = m.Replace(nil)
	if err != nil || got != "/{tenant}/{path}" || len(rest) != 0 {
		t.Errorf("Replace(nil) = %q %v %v", got, rest, err)
	}
	// Host format keeps the port.
	h, err := Compile("{sub}.example.org:8080")
	if err != nil {
		t.Fatal(err)
	}
	if got, _, _ := h.Replace(map[string]any{"sub": "api"}); got != "api.example.org:8080" {
		t.Errorf("host format = %q", got)
	}
}

func TestNormalizeURLPath(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"/a/b":       "/a/b",
		`/a\b`:       "/a%5Cb",
		"//evil.com": "/%2Fevil.com",
		"///x":       "/%2F/x",
		"/":          "/",
		"":           "",
	} {
		if got := NormalizeURLPath(in); got != want {
			t.Errorf("NormalizeURLPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNoMatchFoundMessage(t *testing.T) {
	t.Parallel()
	// test_url_path_for
	e := &NoMatchFound{Name: "broken"}
	if got, want := e.Error(), `No route exists for name "broken" and params "".`; got != want {
		t.Errorf("got %q", got)
	}
	e = &NoMatchFound{Name: "broken", Params: []string{"key", "key2"}}
	if got, want := e.Error(), `No route exists for name "broken" and params "key, key2".`; got != want {
		t.Errorf("got %q", got)
	}
}

func TestMountSplitDoesNotAllocate(t *testing.T) {
	// The mount of every request goes through it; it slices the route path.
	for _, tc := range []struct{ path, param, matched, remaining string }{
		{"/static/css/site.css", "css/site.css", "/static", "/css/site.css"},
		{"/static/", "", "/static", "/"},
		{"/a/b/", "b/", "/a", "/b/"},
		{"/x//y", "/y", "/x", "//y"},
		{"/", "", "", "/"},
	} {
		var m, r string
		if n := testing.AllocsPerRun(100, func() { m, r = MountSplit(tc.path, tc.param) }); n != 0 {
			t.Errorf("MountSplit(%q, %q) allocates %v times", tc.path, tc.param, n)
		}
		if m != tc.matched || r != tc.remaining {
			t.Errorf("MountSplit(%q, %q) = %q, %q; want %q, %q", tc.path, tc.param, m, r, tc.matched, tc.remaining)
		}
	}
}
