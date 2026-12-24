package routing

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// FuzzTableVsLinear checks the trie-accelerated Table against Starlette's
// linear Router loop for route sets built from arbitrary patterns (the
// compile_path reference is covered by FuzzCompileMatch; this one covers the
// ordering, partial-match and scope rules across several routes).
func FuzzTableVsLinear(f *testing.F) {
	f.Add("/users/{id}", "/users/me", "/{a}/{b}", uint8(0), "/users/me", "GET")
	f.Add("/files/{p:path}", "/files", "/files/{q:int}", uint8(0x09), "/files/12", "POST")
	f.Add("/a/{x}.txt", "/a/b", "/a/{y}-{z}", uint8(0x12), "/a/1-2", "DELETE")
	f.Add("/{a}", "/{b:int}", "/{c:float}", uint8(0x24), "/1.5", "GET")
	f.Add("/", "", "/x/", uint8(0xff), "/x/", "")
	f.Add("/m", "/m/n", "/{a:path}", uint8(0x3f), "/m/n/o", "PUT")
	methodSets := [][]string{nil, {"GET"}, {"POST"}, {"GET", "POST"}, {"delete"}, {"GET", "HEAD", "get"}}
	f.Fuzz(func(t *testing.T, p1, p2, p3 string, cfg uint8, path, method string) {
		if len(p1)+len(p2)+len(p3) > 300 || len(path) > 300 || !utf8.ValidString(path) {
			return
		}
		var entries []Entry
		for i, pat := range []string{p1, p2, p3} {
			if !utf8.ValidString(pat) || !strings.HasPrefix(pat, "/") && pat != "" {
				continue
			}
			// Two bits per route select the kind: 0 route, 1 mount, 2 websocket, 3 route with methods.
			kind := (cfg >> (uint(i) * 2)) & 3
			if kind == 1 {
				m, err := CompileMount(pat)
				if err != nil {
					continue
				}
				entries = append(entries, Entry{Pattern: m, Scopes: ScopeHTTP | ScopeWebSocket})
				continue
			}
			if pat == "" {
				continue
			}
			p, err := Compile(pat)
			if err != nil {
				continue
			}
			e := Entry{Pattern: p, Scopes: ScopeHTTP}
			switch kind {
			case 2:
				e.Scopes = ScopeWebSocket
			case 3:
				e.Methods = methodSets[int(cfg)%len(methodSets)]
			}
			entries = append(entries, e)
		}
		var b TableBuilder
		var kept []Entry
		for _, e := range entries {
			if _, err := b.Add(e); err == nil {
				kept = append(kept, e)
			}
		}
		tb := b.Build()
		for _, scope := range []Scope{ScopeHTTP, ScopeWebSocket} {
			var got, want Params
			gi, gm := tb.Lookup(scope, path, method, &got)
			wi, wm := linearLookup(kept, scope, path, method, &want)
			if gi != wi || gm != wm || !slices.Equal(got.names, want.names) || !slices.Equal(got.values, want.values) {
				t.Fatalf("%s %q scope=%d\nroutes: %s\ntrie:   %d %v %v\nlinear: %d %v %v",
					method, path, scope, describe(kept), gi, gm, got.Map(), wi, wm, want.Map())
			}
		}
	})
}

// FuzzURLPathRoundTrip builds a URL from arbitrary parameter values with
// Pattern.URLPath and matches it again: whatever the convertors accept must
// come back unchanged.
func FuzzURLPathRoundTrip(f *testing.F) {
	f.Add("user", uint64(42), "a/b/c")
	f.Add("a b", uint64(0), "")
	f.Add("é%2F", uint64(18446744073709551615), "x\\y")
	f.Add("", uint64(1), "/lead")
	f.Add("//", uint64(7), "a\nb")
	p := mustCompilePkg("/u/{name}/items/{n:int}/{rest:path}")
	f.Fuzz(func(t *testing.T, name string, n uint64, rest string) {
		if len(name) > 200 || len(rest) > 200 || !utf8.ValidString(name) || !utf8.ValidString(rest) {
			return
		}
		out, err := p.URLPath(map[string]any{"name": name, "n": n, "rest": rest})
		if err != nil {
			// The str convertor rejects empty values and values with "/".
			if name != "" && !strings.Contains(name, "/") {
				t.Fatalf("URLPath rejected %q %d %q: %v", name, n, rest, err)
			}
			return
		}
		if name == "" || strings.Contains(name, "/") {
			t.Fatalf("URLPath accepted name %q: %q", name, out)
		}
		if strings.Contains(out, `\`) {
			t.Fatalf("backslash survived NormalizeURLPath: %q", out)
		}
		if strings.ContainsAny(name+rest, "\\\n") {
			return // rewritten by NormalizeURLPath, or not matched by ".*"
		}
		var ps Params
		if !p.Match(out, &ps) {
			t.Fatalf("URLPath output %q does not match its pattern", out)
		}
		m := ps.Map()
		if m["name"] != name || m["rest"] != rest || m["n"] != itoa(n) {
			t.Fatalf("round trip of %q %d %q via %q gave %v", name, n, rest, out, m)
		}
	})
}

func itoa(n uint64) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func mustCompilePkg(path string) *Pattern {
	p, err := Compile(path)
	if err != nil {
		panic(err)
	}
	return p
}

// FuzzMountSplit checks the arithmetic of Mount.matches and get_route_path:
// the matched prefix and the remaining path always rebuild the route path.
func FuzzMountSplit(f *testing.F) {
	f.Add("/api", "/api/users/1", "/api")
	f.Add("/", "/x", "")
	f.Add("/a/b", "/a/b", "/a")
	f.Add("/a{b}", "/aXY/z", "/a")
	f.Add("", "/a//b", "/a/")
	f.Add("/mount", "/mount/é", "/mount")
	f.Fuzz(func(t *testing.T, mount, path, root string) {
		if len(mount) > 200 || len(path) > 400 || len(root) > 200 {
			return
		}
		if rp := RoutePath(path, root); rp != path {
			// A stripped root leaves "" or something that starts at a segment boundary.
			if !strings.HasSuffix(path, rp) || path[:len(path)-len(rp)] != root || (rp != "" && rp[0] != '/') {
				t.Fatalf("RoutePath(%q, %q) = %q", path, root, rp)
			}
		}
		if got := NormalizeURLPath(path); strings.Contains(got, `\`) || strings.HasPrefix(got, "//") {
			t.Fatalf("NormalizeURLPath(%q) = %q", path, got)
		} else if NormalizeURLPath(got) != got && !strings.HasPrefix(path, "//") {
			t.Fatalf("NormalizeURLPath not idempotent for %q: %q", path, got)
		}
		m, err := CompileMount(mount)
		if err != nil || !utf8.ValidString(path) {
			return
		}
		var ps Params
		if !m.Match(path, &ps) {
			return
		}
		rest, ok := ps.Get("path")
		if !ok {
			t.Fatalf("mount %q matched %q without a path parameter", mount, path)
		}
		matched, remaining := MountSplit(path, rest)
		if remaining != "/"+rest || matched+remaining != path {
			t.Fatalf("MountSplit(%q, %q) = %q, %q", path, rest, matched, remaining)
		}
	})
}

// FuzzMatchHost compares Pattern.MatchHost with the reference regexp for
// headers where the port and IP-literal rules do not come into play.
func FuzzMatchHost(f *testing.F) {
	f.Add("{sub}.example.org", "a.Example.ORG")
	f.Add("api.example.org:80", "api.example.org")
	f.Add("{a}.{b}.org", "x.y.z.org")
	f.Add("[::1]", "[::1]:8000")
	f.Add("{h}", "")
	f.Add("example.org", "example.org:99999")
	f.Fuzz(func(t *testing.T, pattern, header string) {
		if len(pattern) > 200 || len(header) > 300 || strings.HasPrefix(pattern, "/") {
			return
		}
		p, err := Compile(pattern)
		if err != nil {
			return
		}
		var ps Params
		ok := p.MatchHost(header, &ps)
		if !ok && ps.Len() != 0 {
			t.Fatalf("failed MatchHost(%q, %q) left params %v", pattern, header, ps.Map())
		}
		// Anything but plain reg-name characters goes through the Host header
		// validation of urlx.ParseHostHeader, which the regexp reference lacks.
		if header == "" || strings.Trim(header, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789.-") != "" || !isASCII(pattern) {
			return
		}
		re, rerr := refCompile(pattern)
		if rerr != nil {
			return
		}
		want, wantOK := refMatch(re, strings.ToLower(header))
		if ok != wantOK || (ok && !eqMap(ps.Map(), want)) {
			t.Fatalf("MatchHost(%q, %q) = %v %v, reference %v %v", pattern, header, ok, ps.Map(), wantOK, want)
		}
	})
}
