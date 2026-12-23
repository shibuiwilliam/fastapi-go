package routing

import "testing"

func TestMatchHost(t *testing.T) {
	t.Parallel()
	cases := []struct {
		pattern, header string
		want            map[string]string // nil: no match
	}{
		// test_host_routing
		{"api.example.org", "api.example.org", map[string]string{}},
		{"api.example.org", "www.example.org", nil},
		{"port.example.org:3600", "port.example.org:3600", map[string]string{}},
		{"port.example.org:3600", "port.example.org", map[string]string{}},      // the port is irrelevant
		{"port.example.org:3600", "port.example.org:5600", map[string]string{}}, // ... in both directions
		{"api.example.org", "api.example.org:000080", map[string]string{}},
		{"api.example.org", "api.example.org:65536", nil},
		{"api.example.org", "api.example.org:100000", nil},
		{"api.example.org", "api.example.org:evil", nil},
		{"api.example.org", "[:::]", nil},
		{"api.example.org", "", nil},
		// subdomains
		{"{subdomain}.example.org", "foo.example.org", map[string]string{"subdomain": "foo"}},
		{"{subdomain}.example.org", "foo.example.org:9000", map[string]string{"subdomain": "foo"}},
		{"{subdomain}.example.org", "example.org", nil},
		{"{sub}.{dom}.example.org", "a.b.c.example.org", map[string]string{"sub": "a.b", "dom": "c"}},
		// case-insensitive: the host is lower-cased, the pattern is folded
		{"{subdomain}.Example.org", "Sub.example.ORG", map[string]string{"subdomain": "sub"}},
		{"API.example.org", "api.EXAMPLE.org", map[string]string{}},
		// IP literals (test_host_routing_ip_literals)
		{"[::1]", "[::1]", map[string]string{}},
		{"[::1]", "[::1]:8000", map[string]string{}},
		{"[2001:db8::1]", "[2001:db8::1]", map[string]string{}},
		{"[2001:db8::1]", "[::1]", nil},
		{"[v1.foo]", "[v1.foo]", map[string]string{}},
	}
	for _, tc := range cases {
		p := mustCompile(t, tc.pattern)
		if !p.IsHost() {
			t.Fatalf("%q must be a host pattern", tc.pattern)
		}
		var ps Params
		ok := p.MatchHost(tc.header, &ps)
		if ok != (tc.want != nil) || (ok && !eqMap(ps.Map(), tc.want)) {
			t.Errorf("%q ~ %q: ok=%v params=%v, want %v", tc.pattern, tc.header, ok, ps.Map(), tc.want)
		}
		if !ok && ps.Len() != 0 {
			t.Errorf("%q ~ %q: failed match left params", tc.pattern, tc.header)
		}
	}
}

func TestHostPatternFormat(t *testing.T) {
	t.Parallel()
	p := mustCompile(t, "port.example.org:3600")
	if p.Format() != "port.example.org:3600" {
		t.Errorf("Format = %q", p.Format())
	}
	q := mustCompile(t, "{a}.example.org")
	if q.Format() != "{a}.example.org" || !q.IsHost() {
		t.Errorf("Format = %q", q.Format())
	}
	// A path pattern is not matched against hosts and vice versa.
	r := mustCompile(t, "/x")
	if r.MatchHost("x", new(Params)) {
		t.Error("path pattern matched as host")
	}
	if q.Match("a.example.org", new(Params)) != true {
		t.Error("Match on a host pattern works on the (lower-cased) host string")
	}
}

func TestPatternMatchHostFoldsLiterals(t *testing.T) {
	t.Parallel()
	p := mustCompile(t, "{a}.Example.ORG")
	if got, ok := matchMap(p, "x.example.org"); !ok || got["a"] != "x" {
		t.Errorf("%v %v", got, ok)
	}
}

func TestMatchHostNonASCII(t *testing.T) {
	t.Parallel()
	// The Host header check lets through characters that fold to ASCII letters
	// under a case-insensitive match: U+212A KELVIN SIGN lower-cases to "k", so
	// it matches like Python does.
	p := mustCompile(t, "{a}.kelvin.example.org")
	if !p.MatchHost("x.Kelvin.example.org", new(Params)) {
		t.Error("U+212A must match as k")
	}
	// U+017F LATIN SMALL LETTER LONG S folds to "s" under Python's
	// re.IGNORECASE but is already lower-case, so it does not match here. The
	// difference is documented in compat notes; no real host name has it.
	q := mustCompile(t, "s.example.org")
	if q.MatchHost("ſ.example.org", new(Params)) {
		t.Error("long s is not folded (documented difference)")
	}
	// Other non-ASCII is rejected by the Host header validation.
	if q.MatchHost("é.example.org", new(Params)) {
		t.Error("non-ASCII host accepted")
	}
}
