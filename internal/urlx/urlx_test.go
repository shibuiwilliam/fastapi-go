package urlx

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

// Expected values come from Python 3.12 urllib.parse and Starlette's
// tests/test_datastructures.py and tests/test_requests.py.

func TestUnquote(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in   string
		plus bool
		want string
	}{
		{"abc", false, "abc"},
		{"a%20b", false, "a b"},
		{"a+b", false, "a+b"},
		{"a+b", true, "a b"},
		{"%C3%A9", false, "é"},
		{"%", false, "%"},
		{"%zz", false, "%zz"},
		{"%4", false, "%4"},
		{"%41%4a%4A", false, "AJJ"},
		// Invalid UTF-8 is replaced per maximal subpart (errors="replace").
		{"%FF", false, "�"},
		{"%E2%82", false, "�"},
		{"%E2%82%AC", false, "€"},
		{"%C3(", false, "�("},
		{"%E2%28%A1", false, "�(�"},
		// Non-ASCII characters (latin-1 decoded bytes) are left as they are.
		{"é%41", false, "éA"},
		{"%C3©", false, "�©"},
	}
	for _, tt := range tests {
		if got := Unquote(tt.in, tt.plus); got != tt.want {
			t.Errorf("Unquote(%q, %v) = %q, want %q", tt.in, tt.plus, got, tt.want)
		}
	}
}

func TestLatin1(t *testing.T) {
	t.Parallel()
	if got := Latin1("abc"); got != "abc" {
		t.Errorf("ascii: %q", got)
	}
	// "\xc3\xa9" (UTF-8 for e-acute) is two latin-1 characters.
	if got := Latin1("\xc3\xa9"); got != "Ã©" {
		t.Errorf("got %q", got)
	}
}

type kv = [2]string

func parseQSL(s string, keepBlank bool) []kv {
	var out []kv
	ParseQSL(s, keepBlank, func(k, v string) { out = append(out, kv{k, v}) })
	return out
}

func TestParseQSL(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in        string
		keepBlank bool
		want      []kv
	}{
		{"a=123&a=456&b=789", true, []kv{{"a", "123"}, {"a", "456"}, {"b", "789"}}},
		{"a=123&abc&def&b=456", true, []kv{{"a", "123"}, {"abc", ""}, {"def", ""}, {"b", "456"}}},
		{"a=123&abc&def&b=456", false, []kv{{"a", "123"}, {"b", "456"}}},
		{"", true, nil},
		{"&&a=1&&", true, []kv{{"a", "1"}}},
		{"flag&q=hello%20world&&invalid=%FF", true, []kv{{"flag", ""}, {"q", "hello world"}, {"invalid", "�"}}},
		{"a=b=c", true, []kv{{"a", "b=c"}}},
		{"a+b=c+d", true, []kv{{"a b", "c d"}}},
		{"=x", true, []kv{{"", "x"}}},
		{"a=1;b=2", true, []kv{{"a", "1;b=2"}}},
		{"a=", false, nil},
		{"a=", true, []kv{{"a", ""}}},
	}
	for _, tt := range tests {
		got := parseQSL(tt.in, tt.keepBlank)
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("ParseQSL(%q, %v) = %q, want %q", tt.in, tt.keepBlank, got, tt.want)
		}
	}
}

func TestSplitUnsplit(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in   string
		want Parts
	}{
		{"https://example.org:123/path/to/somewhere?abc=123#anchor",
			Parts{"https", "example.org:123", "/path/to/somewhere", "abc=123", "anchor"}},
		{"/path?a=1", Parts{"", "", "/path", "a=1", ""}},
		{"//host/p", Parts{"", "host", "/p", "", ""}},
		{"HTTP://X", Parts{"http", "X", "", "", ""}},
		{"mailto:a@b", Parts{"mailto", "", "a@b", "", ""}},
		{"https://example.org/path/?", Parts{"https", "example.org", "/path/", "", ""}},
		{"http://localhost//google.com/x?a=b", Parts{"http", "localhost", "//google.com/x", "a=b", ""}},
		{"", Parts{}},
	}
	for _, tt := range tests {
		if got := Split(tt.in); got != tt.want {
			t.Errorf("Split(%q) = %+v, want %+v", tt.in, got, tt.want)
		}
	}

	unsplit := []struct {
		in   Parts
		want string
	}{
		{Parts{"https", "example.org", "/p", "q=1", "f"}, "https://example.org/p?q=1#f"},
		{Parts{"", ":8080", "/path", "a=1", ""}, "//:8080/path?a=1"},
		{Parts{"", "u@", "/path", "a=1", ""}, "//u@/path?a=1"},
		{Parts{"http", "h", "x", "", ""}, "http://h/x"},
		{Parts{"", "", "/a", "", ""}, "/a"},
		{Parts{"http", "", "/a", "", ""}, "http:///a"},
	}
	for _, tt := range unsplit {
		if got := Unsplit(tt.in); got != tt.want {
			t.Errorf("Unsplit(%+v) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestNetloc(t *testing.T) {
	t.Parallel()
	tests := []struct {
		netloc   string
		user     string
		hasUser  bool
		pass     string
		hasPass  bool
		hostname string
		port     int
		hasPort  bool
	}{
		{"example.org:123", "", false, "", false, "example.org", 123, true},
		{"EXAMPLE.org", "", false, "", false, "example.org", 0, false},
		{"u:p@host:80", "u", true, "p", true, "host", 80, true},
		{"u@host", "u", true, "", false, "host", 0, false},
		{"[fe::2]:12345", "", false, "", false, "fe::2", 12345, true},
		{"[fe::2]", "", false, "", false, "fe::2", 0, false},
		{"[v1.foo]", "", false, "", false, "v1.foo", 0, false},
		{"example.com:000080", "", false, "", false, "example.com", 80, true},
		{":8080", "", false, "", false, "", 8080, true},
		{"", "", false, "", false, "", 0, false},
		// CPython _hostinfo: text before "[" is dropped, an unmatched "[" takes the rest.
		{"a[b]", "", false, "", false, "b", 0, false},
		{"a[b]:80", "", false, "", false, "b", 80, true},
		{"][", "", false, "", false, "", 0, false},
		{"[abc", "", false, "", false, "abc", 0, false},
		{"x@[::1", "x", true, "", false, "::1", 0, false},
	}
	for _, tt := range tests {
		user, hasUser, pass, hasPass := Userinfo(tt.netloc)
		if user != tt.user || hasUser != tt.hasUser || pass != tt.pass || hasPass != tt.hasPass {
			t.Errorf("Userinfo(%q) = %q %v %q %v", tt.netloc, user, hasUser, pass, hasPass)
		}
		if got := Hostname(tt.netloc); got != tt.hostname {
			t.Errorf("Hostname(%q) = %q, want %q", tt.netloc, got, tt.hostname)
		}
		port, ok := Port(tt.netloc)
		if port != tt.port || ok != tt.hasPort {
			t.Errorf("Port(%q) = %d %v, want %d %v", tt.netloc, port, ok, tt.port, tt.hasPort)
		}
	}
	if _, ok := Port("host:99999"); ok {
		t.Error("port out of range must not be valid")
	}
	if _, ok := Port("host:abc"); ok {
		t.Error("non-numeric port must not be valid")
	}
}

func TestParseHostHeader(t *testing.T) {
	t.Parallel()
	valid := map[string]string{
		"example.com":        "example.com",
		"example.com:8000":   "example.com:8000",
		"example.com:000080": "example.com:000080",
		"[::1]":              "[::1]",
		"[::1]:80":           "[::1]:80",
		"[v1.foo]":           "[v1.foo]",
		"Example.COM":        "Example.COM",
		"[fe::2]:12345":      "[fe::2]:12345",
		"[::ffff:1.2.3.4]":   "[::ffff:1.2.3.4]",
	}
	for in, want := range valid {
		got, ok := ParseHostHeader(in)
		if !ok || got != want {
			t.Errorf("ParseHostHeader(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	invalid := []string{
		"foo/?x=", "foo/#", "foo/bar", "user@foo", "foo\\bar", "foo bar",
		"foo:65536", "foo:100000", "[:::]", "[::ffff:999.999.999.999]", "[V1.foo]", "", "foo\n",
		// ASGI headers are Latin-1: no byte above 0x7f is part of a host. The expression's
		// case-insensitivity would take the Kelvin sign and the long s for "k" and "s".
		"\u212a.example.com", "example.\u212aom", "\u017f.example.com", "ex\xe4mple.com", "caf\xc3\xa9", "[::1]\xc2\xa0",
	}
	for _, in := range invalid {
		if got, ok := ParseHostHeader(in); ok {
			t.Errorf("ParseHostHeader(%q) = %q, want invalid", in, got)
		}
	}
}

func TestFromScope(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   ScopeURL
		want string
	}{
		{"relative", ScopeURL{Path: "/path/to/somewhere", Query: "abc=123"}, "/path/to/somewhere?abc=123"},
		{"relative no query", ScopeURL{Path: "/path/to/somewhere"}, "/path/to/somewhere"},
		{"server", ScopeURL{Scheme: "https", Server: Server{Host: "example.org", Port: 123, Has: true}, Path: "/path/to/somewhere", Query: "abc=123"},
			"https://example.org:123/path/to/somewhere?abc=123"},
		{"server default port", ScopeURL{Scheme: "https", Server: Server{Host: "example.org", Port: 443, Has: true}, Path: "/path/to/somewhere", Query: "abc=123"},
			"https://example.org/path/to/somewhere?abc=123"},
		{"host header", ScopeURL{Scheme: "http", Host: "example.com:8000", HasHost: true, Path: "/some/path", Query: "query=string"},
			"http://example.com:8000/some/path?query=string"},
		{"host header leading zeros", ScopeURL{Scheme: "http", Host: "example.com:000080", HasHost: true, Path: "/some/path"},
			"http://example.com:000080/some/path"},
		{"delimiters in path", ScopeURL{Host: "example.org", HasHost: true, Path: "/a?b#c", Query: "d=e"}, "http://example.org/a%3Fb%23c?d=e"},
		{"backslash", ScopeURL{Path: "/\\example.org/a"}, "/%5Cexample.org/a"},
		{"double slash no host", ScopeURL{Path: "//example.org/a"}, "/%2Fexample.org/a"},
		{"unix socket", ScopeURL{Scheme: "http", Server: Server{Host: "/run/app.sock", Has: true}, Path: "/items"}, "/items"},
		{"invalid host falls back to server", ScopeURL{Scheme: "http", Server: Server{Host: "example.com", Port: 80, Has: true}, Host: "foo/bar", HasHost: true, Path: "/admin"},
			"http://example.com/admin"},
		{"ipv6 server default port", ScopeURL{Scheme: "http", Server: Server{Host: "::1", Port: 80, Has: true}, Host: "[:::]", HasHost: true, Path: "/admin"},
			"http://[::1]/admin"},
		{"ipv6 server", ScopeURL{Scheme: "http", Server: Server{Host: "::1", Port: 8000, Has: true}, Host: "[:::]", HasHost: true, Path: "/admin"},
			"http://[::1]:8000/admin"},
		{"authority in path: at-sign", ScopeURL{Scheme: "http", Host: "localhost", HasHost: true, Path: "@google.com", Query: "a=b"},
			"http://localhost/@google.com?a=b"},
		{"authority in path: scheme relative", ScopeURL{Scheme: "http", Host: "localhost", HasHost: true, Path: "//google.com/x", Query: "a=b"},
			"http://localhost//google.com/x?a=b"},
	}
	for _, tt := range tests {
		if got := FromScope(tt.in); got != tt.want {
			t.Errorf("%s: FromScope = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestCookieParse(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in   string
		want []kv // in order of appearance (later duplicates override at the caller)
	}{
		{"chips=ahoy; vienna=finger", []kv{{"chips", "ahoy"}, {"vienna", "finger"}}},
		{`keebler="E=mc2; L=\"Loves\"; fudge=\012;"`,
			[]kv{{"keebler", `"E=mc2`}, {"L", `\"Loves\"`}, {"fudge", `\012`}, {"", `"`}}},
		{"keebler=E=mc2", []kv{{"keebler", "E=mc2"}}},
		{"key:term=value:term", []kv{{"key:term", "value:term"}}},
		{"a=b; c=[; d=r; f=h", []kv{{"a", "b"}, {"c", "["}, {"d", "r"}, {"f", "h"}}},
		{"abc=def; unnamed; django_language=en", []kv{{"abc", "def"}, {"", "unnamed"}, {"django_language", "en"}}},
		{`a=b; "; c=d`, []kv{{"a", "b"}, {"", `"`}, {"c", "d"}}},
		{"a b c=d e = f; gh=i", []kv{{"a b c", "d e = f"}, {"gh", "i"}}},
		{"  =  b  ;  ;  =  ;   c  =  ;  ", []kv{{"", "b"}, {"c", ""}}},
		{`a="quoted value"`, []kv{{"a", "quoted value"}}},
		{`a="x\"y"`, []kv{{"a", `x"y`}}},
		{`a="\101\102"`, []kv{{"a", "AB"}}},
		{`a="\"`, []kv{{"a", `\`}}},
		{`a=""`, []kv{{"a", ""}}},
		{`a="`, []kv{{"a", `"`}}},
		{"", nil},
	}
	for _, tt := range tests {
		var got []kv
		CookieParse(tt.in, func(k, v string) { got = append(got, kv{k, v}) })
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("CookieParse(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func BenchmarkFromScopeHostHeader(b *testing.B) {
	s := ScopeURL{Scheme: "http", Host: "example.com:8000", HasHost: true, Path: "/items/42", Query: "q=1&r=2"}
	b.ReportAllocs()
	for b.Loop() {
		_ = FromScope(s)
	}
}

func BenchmarkParseQSL(b *testing.B) {
	const q = "a=123&b=hello%20world&c=x&d=y&e=1&e=2"
	b.ReportAllocs()
	for b.Loop() {
		ParseQSL(q, true, func(k, v string) {})
	}
}

func FuzzParseQSL(f *testing.F) {
	for _, s := range []string{"", "a=1&b=2", "a&b=&=c", "%", "a=%E2%82", "a+b=c+d&&", "\u00e9=1", "a=1;b=2"} {
		f.Add(s, true)
		f.Add(s, false)
	}
	f.Fuzz(func(t *testing.T, s string, keepBlank bool) {
		n := 0
		ParseQSL(s, keepBlank, func(k, v string) {
			n++
			if !utf8.ValidString(k) && utf8.ValidString(s) {
				t.Fatalf("invalid UTF-8 name %q from valid input", k)
			}
			if !keepBlank && v == "" && !strings.Contains(s, "%") {
				t.Fatalf("blank value kept without keepBlank: %q", s)
			}
		})
		if n > strings.Count(s, "&")+1 {
			t.Fatalf("%d pairs from %q", n, s)
		}
	})
}

func FuzzCookieParse(f *testing.F) {
	for _, s := range []string{
		"", "a=b; c=d", `keebler="E=mc2; L=\"Loves\"; fudge=\012;"`, `a="\101\102"`, `a="\`, `"`, ";;;", "=", "a=b=c",
		"\u00e9=\u00e8", `a="\777"`, "  =  b  ;  ;  =  ;   c  =  ;  ",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		n := 0
		CookieParse(s, func(name, value string) { n++ })
		if n > strings.Count(s, ";")+1 {
			t.Fatalf("%d cookies from %q", n, s)
		}
	})
}

func FuzzSplitUnsplit(f *testing.F) {
	for _, s := range []string{
		"", "https://example.org:123/p?q=1#f", "/path?a=1", "//host/p", "mailto:a@b", "http://[::1]:80/", "a:b:c",
		"//u:p@h:1", "http://localhost//google.com/x?a=b", "\t\nhttp://x", "?", "#", "::",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		p := Split(s)
		// Re-splitting what Unsplit produced is stable: Split(Unsplit(p)) == Split(Unsplit(Split(Unsplit(p)))).
		once := Unsplit(p)
		twice := Unsplit(Split(once))
		if Unsplit(Split(twice)) != twice {
			t.Fatalf("unstable: %q -> %q -> %q", s, once, twice)
		}
		_ = Hostname(p.Netloc)
		_, _ = Port(p.Netloc)
		_, _, _, _ = Userinfo(p.Netloc)
	})
}

func FuzzHostPort(f *testing.F) {
	for _, s := range []string{"", "a", "a:80", "[::1]:80", "a[b]", "][", "[", "]", "x@y:z", "@", "h:99999", "[v1.x]", "u:p@[fe::2]:1"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		_ = Hostname(s)
		if p, ok := Port(s); ok && (p < 0 || p > 65535) {
			t.Fatalf("Port(%q) = %d", s, p)
		}
		_, _, _, _ = Userinfo(s)
		if a, ok := ParseHostHeader(s); ok && a != s {
			t.Fatalf("ParseHostHeader(%q) = %q", s, a)
		}
	})
}

func FuzzFromScope(f *testing.F) {
	f.Add("http", "example.com", 80, true, "/p", "q=1", "example.com:8000", true)
	f.Add("https", "::1", 443, true, "//x", "", "[:::]", true)
	f.Add("", "", 0, false, "/a?b#c\\d", "", "foo/bar", true)
	f.Add("ws", "/run/s.sock", 0, true, "", "", "", false)
	f.Fuzz(func(t *testing.T, scheme, host string, port int, hasServer bool, path, query, hostHeader string, hasHost bool) {
		switch scheme {
		case "", "http", "https", "ws", "wss":
		default:
			t.Skip("scheme is chosen by the server")
		}
		if hasServer && strings.ContainsAny(host, "/?#\\@ ") {
			t.Skip("server address is trusted, not validated")
		}
		u := FromScope(ScopeURL{
			Scheme: scheme, Server: Server{Host: host, Port: port, Has: hasServer},
			Path: path, Query: query, Host: hostHeader, HasHost: hasHost,
		})
		p := Split(u)
		if p.Fragment != "" && !strings.Contains(query, "#") {
			t.Fatalf("a fragment appeared: path %q query %q -> %q", path, query, u)
		}
		if p.Query != query && !strings.ContainsAny(query, "#\t\r\n") {
			t.Fatalf("query changed: %q -> %q", query, u)
		}
	})
}

func FuzzUnquote(f *testing.F) {
	for _, s := range []string{"", "%", "%41", "%E2%82", "a+b", "\u00e9%C3"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		_ = Unquote(s, true)
		ParseQSL(s, true, func(k, v string) {})
		CookieParse(s, func(k, v string) {})
		_ = Split(s)
		_, _ = ParseHostHeader(s)
	})
}
