package routing

import (
	"math"
	"math/big"
	"strings"
	"testing"
)

func TestCompileFormatAndConvertors(t *testing.T) {
	t.Parallel()
	cases := []struct {
		path, format string
		names        []string
		regexes      []string
	}{
		{"/", "/", nil, nil},
		{"/users/{username}", "/users/{username}", []string{"username"}, []string{"[^/]+"}},
		{"/users/{username:str}", "/users/{username}", []string{"username"}, []string{"[^/]+"}},
		{"/a/{x:int}/{y:float}/{z:uuid}/{w:path}", "/a/{x}/{y}/{z}/{w}",
			[]string{"x", "y", "z", "w"},
			[]string{"[0-9]+", `[0-9]+(\.[0-9]+)?`,
				"[0-9a-fA-F]{8}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{12}", ".*"}},
		{"/{a}-{b}.txt", "/{a}-{b}.txt", []string{"a", "b"}, []string{"[^/]+", "[^/]+"}},
		{"/_x1/{_p9:int}", "/_x1/{_p9}", []string{"_p9"}, []string{"[0-9]+"}},
		{"/{}/{1a}", "/{}/{1a}", nil, nil}, // not parameters: kept as literal text
	}
	for _, tc := range cases {
		p, err := Compile(tc.path)
		if err != nil {
			t.Fatalf("%q: %v", tc.path, err)
		}
		if p.Path() != tc.path || p.Format() != tc.format || p.IsHost() {
			t.Errorf("%q: path=%q format=%q host=%v", tc.path, p.Path(), p.Format(), p.IsHost())
		}
		if p.NumParams() != len(tc.names) {
			t.Fatalf("%q: NumParams=%d", tc.path, p.NumParams())
		}
		for i, n := range tc.names {
			if p.ParamNames()[i] != n {
				t.Errorf("%q: name %d = %q, want %q", tc.path, i, p.ParamNames()[i], n)
			}
			if got := p.ConvertorAt(i).Regex(); got != tc.regexes[i] {
				t.Errorf("%q: regex %d = %q, want %q", tc.path, i, got, tc.regexes[i])
			}
			c, ok := p.Convertor(n)
			if !ok || c.Regex() != tc.regexes[i] {
				t.Errorf("%q: Convertor(%q) = %v %v", tc.path, n, c, ok)
			}
		}
		if _, ok := p.Convertor("nope"); ok {
			t.Error("Convertor(nope) should not exist")
		}
	}
}

func TestCompileErrors(t *testing.T) {
	t.Parallel()
	cases := []struct{ path, msg string }{
		{"/{id}/{id}", "Duplicated param name id at path /{id}/{id}"},
		{"/{id}/{name}/{id}/{name}", "Duplicated param names id, name at path /{id}/{name}/{id}/{name}"},
		{"/{id:int}/{id:str}", "Duplicated param name id at path /{id:int}/{id:str}"},
		{"/{a}/{b:nope}", "Unknown path convertor 'nope'"},
		{"/{a:INT}", "Unknown path convertor 'INT'"},
		{"{sub}.{sub}.example.org", "Duplicated param name sub at path {sub}.{sub}.example.org"},
	}
	for _, tc := range cases {
		_, err := Compile(tc.path)
		if err == nil || err.Error() != tc.msg {
			t.Errorf("Compile(%q) error = %v, want %q", tc.path, err, tc.msg)
		}
	}
	// Unknown convertors are reported before duplicates, like the assert in
	// compile_path's loop.
	if _, err := Compile("/{a}/{a:zzz}"); err == nil || !strings.Contains(err.Error(), "Unknown path convertor 'zzz'") {
		t.Errorf("got %v", err)
	}
}

func TestCompileMount(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in, prefix, format string
	}{
		{"/sub", "/sub", "/sub/{path}"},
		{"/sub/", "/sub", "/sub/{path}"},
		{"/sub//", "/sub", "/sub/{path}"},
		{"", "", "/{path}"},
		{"/", "", "/{path}"},
		{"/{tenant}", "/{tenant}", "/{tenant}/{path}"},
	}
	for _, tc := range cases {
		p, err := CompileMount(tc.in)
		if err != nil {
			t.Fatalf("%q: %v", tc.in, err)
		}
		if p.Prefix() != tc.prefix || p.Format() != tc.format || !p.IsMount() {
			t.Errorf("%q: prefix=%q format=%q mount=%v", tc.in, p.Prefix(), p.Format(), p.IsMount())
		}
	}
	if _, err := CompileMount("sub"); err == nil {
		t.Error(`CompileMount("sub") must fail: Routed paths must start with '/'`)
	}
	if _, err := CompileMount("/{path}/x"); err == nil || !strings.Contains(err.Error(), "Duplicated param name path") {
		t.Errorf("a mount prefix may not use the param name path: %v", err)
	}
}

func TestMountMatching(t *testing.T) {
	t.Parallel()
	p, _ := CompileMount("/sub")
	for _, tc := range []struct {
		path      string
		ok        bool
		sub, rest string
	}{
		{"/sub/x/y", true, "/sub", "/x/y"},
		{"/sub/", true, "/sub", "/"},
		{"/sub", false, "", ""}, // redirect_slashes turns this into a 307
		{"/subx/y", false, "", ""},
		{"/other", false, "", ""},
	} {
		var ps Params
		ok := p.Match(tc.path, &ps)
		if ok != tc.ok {
			t.Errorf("%q: ok=%v", tc.path, ok)
			continue
		}
		if !ok {
			continue
		}
		rest, _ := ps.Pop("path")
		if ps.Len() != 0 {
			t.Errorf("%q: stray params %v", tc.path, ps.Map())
		}
		matched, remaining := MountSplit(tc.path, rest)
		if matched != tc.sub || remaining != tc.rest {
			t.Errorf("%q: split = %q, %q want %q, %q", tc.path, matched, remaining, tc.sub, tc.rest)
		}
	}
	q, _ := CompileMount("")
	if !q.Match("/anything", new(Params)) || q.Match("", new(Params)) {
		t.Error(`Mount("") matches every path starting with "/"`)
	}
}

func TestRoutePath(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ path, root, want string }{
		{"/a/b", "", "/a/b"},
		{"/root/a", "/root", "/a"},
		{"/root", "/root", ""},
		{"/rootx/a", "/root", "/rootx/a"}, // only at a segment boundary
		{"/other", "/root", "/other"},
		{"/root/", "/root", "/"},
	} {
		if got := RoutePath(tc.path, tc.root); got != tc.want {
			t.Errorf("RoutePath(%q,%q) = %q, want %q", tc.path, tc.root, got, tc.want)
		}
	}
}

func TestParamsOps(t *testing.T) {
	t.Parallel()
	var ps Params
	ps.Append("a", "1")
	ps.Append("b", "2")
	ps.Append("a", "3")
	if v, ok := ps.Get("a"); !ok || v != "3" {
		t.Errorf("Get(a) = %q", v)
	}
	if got := ps.Map(); !eqMap(got, map[string]string{"a": "3", "b": "2"}) {
		t.Errorf("Map = %v", got)
	}
	if v, ok := ps.Pop("a"); !ok || v != "3" || ps.Len() != 2 {
		t.Errorf("Pop(a) = %q %v len=%d", v, ok, ps.Len())
	}
	if v, ok := ps.Pop("a"); !ok || v != "1" || ps.Len() != 1 {
		t.Errorf("Pop(a) = %q %v len=%d", v, ok, ps.Len())
	}
	if _, ok := ps.Pop("a"); ok {
		t.Error("Pop of a missing name")
	}
	ps.Truncate(0)
	if ps.Len() != 0 {
		t.Error("Truncate")
	}
	ps.Append("x", "y")
	ps.Reset()
	if ps.Len() != 0 {
		t.Error("Reset")
	}
}

func TestToString(t *testing.T) {
	t.Parallel()
	u := UUID{0xec, 0x38, 0xdf, 0x32, 0xce, 0xda, 0x4c, 0xfa, 0x9b, 0x4a, 0x1a, 0xeb, 0x94, 0xad, 0x55, 0x1a}
	cases := []struct {
		conv string
		in   any
		want string
		err  string // substring; "" = no error
	}{
		{"str", "tomchristie", "tomchristie", ""},
		{"str", 42, "42", ""},
		{"str", "tom/christie", "", "May not contain path separators"},
		{"str", "", "", "Must not be empty"},
		{"path", "some/example", "some/example", ""},
		{"path", "", "", ""},
		{"path", 7, "7", ""},
		{"int", 5, "5", ""},
		{"int", int64(0), "0", ""},
		{"int", uint8(200), "200", ""},
		{"int", "12", "12", ""},
		{"int", 5.9, "5", ""}, // int(5.9)
		{"int", true, "1", ""},
		{"int", big.NewInt(1 << 40), "1099511627776", ""},
		{"int", -1, "", "Negative integers are not supported"},
		{"int", "-3", "", "Negative integers are not supported"},
		{"int", "abc", "", "invalid literal for int()"},
		{"int", math.NaN(), "", "cannot convert float NaN to integer"},
		{"int", struct{}{}, "", "int() argument must be"},
		{"float", 25.5, "25.5", ""},
		{"float", 25, "25", ""},
		{"float", 100.0, "100", ""},
		{"float", 0.0, "0", ""},
		{"float", 0.1, "0.10000000000000000555", ""},
		{"float", "2.50", "2.5", ""},
		{"float", float32(0.5), "0.5", ""},
		{"float", 1e22, "10000000000000000000000", ""},
		{"float", math.NaN(), "", "NaN values are not supported"},
		{"float", math.Inf(1), "", "Infinite values are not supported"},
		{"float", math.Inf(-1), "", "Infinite values are not supported"},
		{"float", -0.5, "", "Negative floats are not supported"},
		{"float", "x", "", "could not convert string to float"},
		{"uuid", u, "ec38df32-ceda-4cfa-9b4a-1aeb94ad551a", ""},
		{"uuid", &u, "ec38df32-ceda-4cfa-9b4a-1aeb94ad551a", ""},
		{"uuid", "anything", "anything", ""}, // str(value): no validation, like Starlette
	}
	for _, tc := range cases {
		c, ok := Default.Lookup(tc.conv)
		if !ok {
			t.Fatalf("no convertor %q", tc.conv)
		}
		got, err := c.ToString(tc.in)
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("%s.ToString(%#v) error = %v, want %q", tc.conv, tc.in, err, tc.err)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("%s.ToString(%#v) = %q, %v, want %q", tc.conv, tc.in, got, err, tc.want)
		}
	}
}

func TestConvert(t *testing.T) {
	t.Parallel()
	p := mustCompile(t, "/{a}/{b:int}/{c:float}/{d:uuid}/{e:path}")
	vals := []string{"x", "42", "2.5", "ec38df32-ceda-4cfa-9b4a-1aeb94ad551a", "p/q"}
	got := make([]any, len(vals))
	for i, v := range vals {
		var err error
		if got[i], err = p.ConvertorAt(i).Convert(v); err != nil {
			t.Fatalf("Convert(%q): %v", v, err)
		}
	}
	if got[0] != "x" || got[1] != int64(42) || got[2] != 2.5 || got[4] != "p/q" {
		t.Errorf("converted: %#v", got)
	}
	if u, ok := got[3].(UUID); !ok || u.String() != "ec38df32-ceda-4cfa-9b4a-1aeb94ad551a" {
		t.Errorf("uuid: %#v", got[3])
	}
	// Dashes are optional in the input; the canonical form always has them.
	c, _ := Default.Lookup("uuid")
	v, err := c.Convert("ec38df32ceda4cfa9b4a1aeb94ad551a")
	if err != nil || v.(UUID).String() != "ec38df32-ceda-4cfa-9b4a-1aeb94ad551a" {
		t.Errorf("uuid without dashes: %v %v", v, err)
	}
	// Integers beyond int64 keep working (Python ints are unbounded).
	ci, _ := Default.Lookup("int")
	v, err = ci.Convert("123456789012345678901234567890")
	if bi, ok := v.(*big.Int); err != nil || !ok || bi.String() != "123456789012345678901234567890" {
		t.Errorf("big int: %#v %v", v, err)
	}
	cf, _ := Default.Lookup("float")
	v, err = cf.Convert(strings.Repeat("9", 400))
	if err != nil || !math.IsInf(v.(float64), 1) {
		t.Errorf("float overflow: %#v %v", v, err)
	}
}

type slugConvertor struct{}

func (slugConvertor) Regex() string                 { return "[a-z]+(?:-[a-z]+)*" }
func (slugConvertor) Convert(s string) (any, error) { return s, nil }
func (slugConvertor) ToString(v any) (string, error) {
	s, _ := v.(string)
	return s, nil
}

type badRegexConvertor struct{ slugConvertor }

func (badRegexConvertor) Regex() string { return "(" }

type strLikeConvertor struct{ slugConvertor }

func (strLikeConvertor) Regex() string { return "[^/]+" }

func TestRegisterCustomConvertor(t *testing.T) {
	t.Parallel()
	reg := NewRegistry()
	if err := reg.Register("slug", slugConvertor{}); err != nil {
		t.Fatal(err)
	}
	p, err := reg.Compile("/b/{s:slug}/{n:int}")
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := matchMap(p, "/b/hello-world/3"); !ok || got["s"] != "hello-world" || got["n"] != "3" {
		t.Errorf("got %v %v", got, ok)
	}
	if _, ok := matchMap(p, "/b/Hello/3"); ok {
		t.Error("uppercase must not match [a-z]+")
	}
	// The default registry is not affected.
	if _, err := Compile("/b/{s:slug}"); err == nil {
		t.Error("slug leaked into the default registry")
	}
	// A custom convertor between literals, inside one segment.
	q, err := reg.Compile("/f/{s:slug}.{ext}")
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := matchMap(q, "/f/a-b.tar.gz"); !ok || got["s"] != "a-b" || got["ext"] != "tar.gz" {
		// Python's regex yields s="a-b", ext="tar.gz" because the group is greedy
		// but cannot cross the "." after the slug.
		t.Errorf("got %v %v", got, ok)
	}
	// Adjacent custom parameters: longest first, like a greedy group.
	r, err := reg.Compile("/g/{a:slug}{b:int}")
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := matchMap(r, "/g/ab12"); !ok || got["a"] != "ab" || got["b"] != "12" {
		t.Errorf("got %v %v", got, ok)
	}

	for _, tc := range []struct {
		key string
		c   Convertor
	}{
		{"", slugConvertor{}},
		{"1x", slugConvertor{}},
		{"a-b", slugConvertor{}},
		{"x", nil},
		{"bad", badRegexConvertor{}},
	} {
		if err := reg.Register(tc.key, tc.c); err == nil {
			t.Errorf("Register(%q, %v) should fail", tc.key, tc.c)
		}
	}
	// Replacing a convertor is allowed (register_url_convertor overwrites).
	if err := reg.Register("slug", slugConvertor{}); err != nil {
		t.Error(err)
	}
}

func TestRegisterRejectsNonRE2Syntax(t *testing.T) {
	t.Parallel()
	reg := NewRegistry()
	// Python-only constructs: lookaround and backreferences.
	for _, expr := range []string{`(?=a)a`, `(?!a)b`, `(?<=a)b`, `(?<!a)b`, `(a)\1`, `(?P<x>a)(?P=x)`, `a++`} {
		if err := reg.Register("bad", exprConvertor(expr)); err == nil {
			t.Errorf("Register accepted %q", expr)
		}
	}
	// RE2 supports these; they are accepted.
	for _, expr := range []string{`a+?`, `(?i)abc`, `\d{2}`, `a|ab`} {
		if err := reg.Register("ok", exprConvertor(expr)); err != nil {
			t.Errorf("Register(%q): %v", expr, err)
		}
	}
	// Alternation: any alternative that makes the whole text match works,
	// whatever Python's priority order would have picked.
	if err := reg.Register("alt", exprConvertor(`a|ab`)); err != nil {
		t.Fatal(err)
	}
	p, err := reg.Compile("/{x:alt}b")
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := matchMap(p, "/ab"); !ok || got["x"] != "a" {
		t.Errorf("got %v %v", got, ok)
	}
}

type exprConvertor string

func (e exprConvertor) Regex() string                { return string(e) }
func (exprConvertor) Convert(s string) (any, error)  { return s, nil }
func (exprConvertor) ToString(v any) (string, error) { return pyStr(v), nil }

func TestCustomConvertorWithBuiltinRegexBehavesLikeBuiltin(t *testing.T) {
	t.Parallel()
	// Starlette keys the in-segment lookahead on the regex string, so a
	// convertor declaring "[^/]+" is bounded exactly like str.
	reg := NewRegistry()
	if err := reg.Register("mystr", strLikeConvertor{}); err != nil {
		t.Fatal(err)
	}
	p, err := reg.Compile("/{a:mystr}-{b:mystr}-{c:mystr}")
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := matchMap(p, "/x-y-z-w"); !ok || got["a"] != "x-y" || got["b"] != "z" || got["c"] != "w" {
		t.Errorf("got %v %v", got, ok)
	}
}

func TestDefaultRegisterConcurrent(t *testing.T) {
	t.Parallel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 100 {
			_ = Register("conc_slug", slugConvertor{})
		}
	}()
	for range 100 {
		_, _ = Compile("/x/{a:int}")
		if p, err := Compile("/x/{a:conc_slug}"); err == nil {
			p.Match("/x/ab", new(Params))
		}
	}
	<-done
}
