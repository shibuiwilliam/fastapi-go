package routing

import (
	"strings"
	"testing"
)

type matchCase struct {
	pattern string
	path    string
	want    map[string]string // nil: no match
}

// Expectations come from .ref/starlette/tests/test_routing.py
// (test_route_multiple_parameters_in_segment, test_route_converters, ...).
func TestMatchStarlette(t *testing.T) {
	t.Parallel()
	m := func(kv ...string) map[string]string {
		out := map[string]string{}
		for i := 0; i < len(kv); i += 2 {
			out[kv[i]] = kv[i+1]
		}
		return out
	}
	cases := []matchCase{
		// plain
		{"/", "/", m()},
		{"/", "", nil},
		{"/", "/x", nil},
		{"/users", "/users", m()},
		{"/users", "/users/", nil},
		{"/users/{username}", "/users/tomchristie", m("username", "tomchristie")},
		{"/users/{username}", "/users/", nil},
		{"/users/{username}", "/users/a/b", nil},
		{"/users/{username}", "/users/%0A", m("username", "%0A")},
		{"/users/{username}", "/users/a\nb", m("username", "a\nb")},
		{"/users/{username:str}", "/users/x", m("username", "x")},
		{"/admin", "/admin\n", nil}, // \Z, not $
		{"/admin", "/admin%0A", nil},

		// multiple parameters in one segment
		{"/date/{year}-{month}-{day}", "/date/2024-Q1-05-06", m("year", "2024-Q1", "month", "05", "day", "06")},
		{"/date/{year}-{month}-{day}", "/date/-2024-05-06", m("year", "-2024", "month", "05", "day", "06")},
		{"/date/{year}-{month}-{day}", "/date/" + strings.Repeat("-", 1000) + "/", nil},
		{"/files/{page}.{lang}.html", "/files/a.b.en.html", m("page", "a.b", "lang", "en")},
		{"/files/{page}.{lang}.html", "/files/" + strings.Repeat("a.", 1000) + "txt", nil},
		{"/dots/{name}.{ext}", "/dots/.gitignore.txt", m("name", ".gitignore", "ext", "txt")},
		{"/posts/{slug}-{id:int}", "/posts/my-post-42", m("slug", "my-post", "id", "42")},
		{"/mixed/{a}-{id:int}-{b}", "/mixed/foo-123-hello-world", m("a", "foo", "id", "123", "b", "hello-world")},
		{"/tree/{prefix:path}/{name}", "/tree/a/b/c", m("prefix", "a/b", "name", "c")},
		{"/tree-dash/{prefix:path}-{name}", "/tree-dash/a/b-c", m("prefix", "a/b", "name", "c")},
		{"/repos/{repo:path}/blob/{file:path}", "/repos/org/repo/blob/dir/blob/file.py", m("repo", "org/repo/blob/dir", "file", "file.py")},
		{"/paths/{a:path}/{b:path}/{c:path}/end", "/paths/x/y/z/end", m("a", "x", "b", "y", "c", "z")},
		{"/paths/{a:path}/{b:path}/{c:path}/end", "/paths/" + strings.Repeat("a/", 1000) + "wrong", nil},
		{"/joined/{a:path}{b:path}", "/joined/hello", m("a", "hello", "b", "")},
		{"/adj/{a}{b}{c}{d}/end", "/adj/abcdef/end", m("a", "abc", "b", "d", "c", "e", "d", "f")},
		{"/adj/{a}{b}{c}{d}/end", "/adj/abc/end", nil}, // needs at least four characters
		{"/adj/{a}{b}{c}{d}/end", "/adj/" + strings.Repeat("a", 1000) + "/wrong", nil},
		{"/adj/{a}{b}{c}{d}/end", "/adj/é1ü2/end", m("a", "é", "b", "1", "c", "ü", "d", "2")}, // one char = one rune

		// convertors
		{"/int/{param:int}", "/int/5", m("param", "5")},
		{"/int/{param:int}", "/int/05", m("param", "05")},
		{"/int/{param:int}", "/int/-5", nil},
		{"/int/{param:int}", "/int/5.5", nil},
		{"/int/{param:int}", "/int/abc", nil},
		{"/int/{param:int}", "/int/", nil},
		{"/float/{param:float}", "/float/25.5", m("param", "25.5")},
		{"/float/{param:float}", "/float/25", m("param", "25")},
		{"/float/{param:float}", "/float/25.", nil},
		{"/float/{param:float}", "/float/.5", nil},
		{"/float/{param:float}", "/float/1.2.3", nil},
		{"/float/{param:float}", "/float/-1.0", nil},
		{"/path/{param:path}", "/path/some/example", m("param", "some/example")},
		{"/path/{param:path}", "/path/", m("param", "")},
		{"/path/{param:path}", "/path/a\nb", nil}, // `.` does not match "\n"
		{"/{path:path}", "/", m("path", "")},
		{"/{path:path}", "//x", m("path", "/x")},
		{"/uuid/{param:uuid}", "/uuid/ec38df32-ceda-4cfa-9b4a-1aeb94ad551a", m("param", "ec38df32-ceda-4cfa-9b4a-1aeb94ad551a")},
		{"/uuid/{param:uuid}", "/uuid/ec38df32ceda4cfa9b4a1aeb94ad551a", m("param", "ec38df32ceda4cfa9b4a1aeb94ad551a")},
		{"/uuid/{param:uuid}", "/uuid/EC38DF32-ceda-4CFA-9b4a-1aeb94ad551a", m("param", "EC38DF32-ceda-4CFA-9b4a-1aeb94ad551a")},
		{"/uuid/{param:uuid}", "/uuid/ec38df32-ceda4cfa-9b4a-1aeb94ad551a", m("param", "ec38df32-ceda4cfa-9b4a-1aeb94ad551a")},
		{"/uuid/{param:uuid}", "/uuid/ec38df32-ceda-4cfa-9b4a-1aeb94ad551", nil},
		{"/uuid/{param:uuid}", "/uuid/ec38df32-ceda-4cfa-9b4a-1aeb94ad551ag", nil},
		{"/uuid/{param:uuid}", "/uuid/zc38df32-ceda-4cfa-9b4a-1aeb94ad551a", nil},
		{"/path-with-parentheses({param:int})", "/path-with-parentheses(7)", m("param", "7")},
		{"/a.b/{x}", "/aXb/1", nil}, // "." is literal

		// parameter-like text that is not a parameter stays literal
		{"/{}", "/{}", m()},
		{"/{1a}", "/{1a}", m()},
		{"/{a b}/{c}", "/{a b}/x", m("c", "x")},
		{"/{a:}", "/{a:}", m()},

		// root-path-ish edge cases
		{"/{a}/{b}", "//x", nil},
		{"/{a}/{b}", "/x/", nil},
		{"/x/{a:path}/y", "/x//y", m("a", "")},
		{"/x/{a:path}/y", "/x/a/b/y", m("a", "a/b")},
	}
	for _, tc := range cases {
		p := mustCompile(t, tc.pattern)
		got, ok := matchMap(p, tc.path)
		if ok != (tc.want != nil) || !eqMap(got, tc.want) {
			t.Errorf("%q ~ %q: got (%v, %v), want %v", tc.pattern, tc.path, got, ok, tc.want)
		}
	}
}

func TestMatchParamOrderAndNames(t *testing.T) {
	t.Parallel()
	p := mustCompile(t, "/a/{x}/b/{y:int}/{z:path}")
	var ps Params
	if !p.Match("/a/1/b/2/c/d", &ps) {
		t.Fatal("no match")
	}
	if ps.Len() != 3 {
		t.Fatalf("len %d", ps.Len())
	}
	for i, want := range [][2]string{{"x", "1"}, {"y", "2"}, {"z", "c/d"}} {
		n, v := ps.At(i)
		if n != want[0] || v != want[1] {
			t.Errorf("At(%d) = %q,%q want %v", i, n, v, want)
		}
	}
	if got := p.ParamNames(); len(got) != 3 || got[0] != "x" || got[1] != "y" || got[2] != "z" {
		t.Errorf("ParamNames = %v", got)
	}
}

func TestMatchAppendsToExistingParams(t *testing.T) {
	t.Parallel()
	p := mustCompile(t, "/x/{id}")
	var ps Params
	ps.Append("tenant", "t1")
	if !p.Match("/x/9", &ps) {
		t.Fatal("no match")
	}
	if v, _ := ps.Get("tenant"); v != "t1" {
		t.Error("existing param lost")
	}
	if v, _ := ps.Get("id"); v != "9" {
		t.Error("id missing")
	}
	// A failed match leaves the buffer as it was.
	n := ps.Len()
	if p.Match("/y/9", &ps) || ps.Len() != n {
		t.Error("failed match modified params")
	}
	// Later parameters win (dict.update).
	ps.Append("id", "10")
	if v, _ := ps.Get("id"); v != "10" {
		t.Errorf("Get(id) = %q, want last value", v)
	}
}

func TestMatchLongInputIsBounded(t *testing.T) {
	t.Parallel()
	// Pathological patterns must not hang: every subject below would take
	// polynomial or exponential time in a naive matcher.
	patterns := []string{
		"/{a:path}/x/{b:path}/y/{c:path}/z",
		"/{a}{b}{c}{d}{e}{f}/end",
		"/{a:path}-{b}-{c}-{d}-{e}",
		"/{a:path}{b:path}{c:path}/q",
	}
	subjects := []string{
		"/" + strings.Repeat("/x/", 3000),
		"/" + strings.Repeat("a", 100000),
		"/" + strings.Repeat("a-", 50000),
		"/" + strings.Repeat("x/y/", 25000) + "w",
	}
	for _, pat := range patterns {
		p := mustCompile(t, pat)
		for _, s := range subjects {
			var ps Params
			p.Match(s, &ps) // must return; the result is irrelevant
		}
	}
}

func TestMatchUnicodeAndPercent(t *testing.T) {
	t.Parallel()
	p := mustCompile(t, "/{a}/{b:int}")
	if got, ok := matchMap(p, "/日本語/12"); !ok || got["a"] != "日本語" || got["b"] != "12" {
		t.Errorf("unicode: %v %v", got, ok)
	}
	// Matching works on the decoded path; "%2F" is just text here.
	if got, ok := matchMap(p, "/a%2Fb/1"); !ok || got["a"] != "a%2Fb" {
		t.Errorf("%%2F: %v %v", got, ok)
	}
	// Invalid UTF-8 must not panic or split a rune.
	for _, s := range []string{"/\xff\xfe/1", "/\xc3/1", "/x/\xff"} {
		p.Match(s, new(Params))
	}
	q := mustCompile(t, "/{a}{b}")
	if got, ok := matchMap(q, "/é"); ok {
		t.Errorf("one rune cannot fill two single-char params: %v", got)
	}
}
