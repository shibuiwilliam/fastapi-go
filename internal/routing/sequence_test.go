package routing

import (
	"math/rand"
	"slices"
	"strings"
	"testing"
)

func hostPattern(t testing.TB, h string) *Pattern {
	t.Helper()
	p := mustCompile(t, h)
	if !p.IsHost() {
		t.Fatalf("%q is not a host pattern", h)
	}
	return p
}

func TestSequenceKeepsRegistrationOrderAcrossHosts(t *testing.T) {
	t.Parallel()
	var b SequenceBuilder
	add := func(e Entry) int {
		i, err := b.AddRoute(e)
		if err != nil {
			t.Fatal(err)
		}
		return i
	}
	addHost := func(h string) int {
		i, err := b.AddHost(hostPattern(t, h))
		if err != nil {
			t.Fatal(err)
		}
		return i
	}
	// Mirrors Starlette's mixed_hosts_app: routes, hosts and a mount in one list.
	r0 := add(route(t, "/users/{id}", "GET")) // 0
	h1 := addHost("api.example.org")          // 1
	r2 := add(route(t, "/users/me", "GET"))   // 2
	h3 := addHost("{sub}.example.org")        // 3
	r4 := add(route(t, "/late", "GET"))       // 4
	if r0 != 0 || h1 != 1 || r2 != 2 || h3 != 3 || r4 != 4 {
		t.Fatalf("indices %d %d %d %d %d", r0, h1, r2, h3, r4)
	}
	sq := b.Build()
	if sq.Len() != 5 || !sq.IsHost(1) || sq.IsHost(0) || sq.Pattern(3).Path() != "{sub}.example.org" {
		t.Error("Len/IsHost/Pattern")
	}
	if got := strings.Join(sq.Methods(2), ","); got != "GET" {
		t.Errorf("Methods(2) = %q", got)
	}
	cases := []struct {
		host, path, method string
		idx                int
		m                  Match
		params             map[string]string
	}{
		{"x.test", "/users/me", "GET", 0, MatchFull, map[string]string{"id": "me"}}, // route 0 shadows route 2
		{"x.test", "/nope", "GET", -1, MatchNone, nil},
		{"api.example.org", "/anything", "GET", 1, MatchFull, map[string]string{}}, // host 1 comes before host 3 and /late
		{"www.example.org", "/anything", "GET", 3, MatchFull, map[string]string{"sub": "www"}},
		{"www.example.org", "/late", "GET", 3, MatchFull, map[string]string{"sub": "www"}}, // the host precedes /late
		{"x.test", "/late", "GET", 4, MatchFull, map[string]string{}},
		{"x.test", "/late", "POST", 4, MatchPartial, map[string]string{}},
		{"x.test", "/users/5", "POST", 0, MatchPartial, map[string]string{"id": "5"}},
		{"", "/late", "GET", 4, MatchFull, map[string]string{}}, // no Host header: hosts never match
		{"[:::]", "/late", "GET", 4, MatchFull, map[string]string{}},
	}
	for _, tc := range cases {
		var ps Params
		idx, m := sq.Lookup(ScopeHTTP, tc.host, tc.path, tc.method, &ps)
		if idx != tc.idx || m != tc.m || (tc.params != nil && !eqMap(ps.Map(), tc.params)) || (m == MatchNone && ps.Len() != 0) {
			t.Errorf("%s %s %s: got %d %v %v, want %d %v %v", tc.host, tc.method, tc.path, idx, m, ps.Map(), tc.idx, tc.m, tc.params)
		}
	}
}

func TestSequencePartialThenFullAcrossSegments(t *testing.T) {
	t.Parallel()
	var b SequenceBuilder
	mustAdd := func(e Entry) {
		if _, err := b.AddRoute(e); err != nil {
			t.Fatal(err)
		}
	}
	mustAdd(route(t, "/x/{a}", "POST")) // 0, partial for GET
	if _, err := b.AddHost(hostPattern(t, "{h}.example.org")); err != nil {
		t.Fatal(err)
	} // 1, a different segment
	mustAdd(route(t, "/x/{b}", "POST"))  // 2, partial again: ignored
	mustAdd(route(t, "/{c}/{d}", "GET")) // 3
	sq := b.Build()

	var ps Params
	idx, m := sq.Lookup(ScopeHTTP, "", "/x/1", "GET", &ps)
	if idx != 3 || m != MatchFull || !eqMap(ps.Map(), map[string]string{"c": "x", "d": "1"}) || ps.Len() != 2 {
		t.Errorf("got %d %v %v", idx, m, ps.Map())
	}
	// With the host matching, the host (FULL) beats the earlier partial.
	ps.Reset()
	idx, m = sq.Lookup(ScopeHTTP, "w.example.org", "/x/1", "GET", &ps)
	if idx != 1 || m != MatchFull || !eqMap(ps.Map(), map[string]string{"h": "w"}) || ps.Len() != 1 {
		t.Errorf("got %d %v %v", idx, m, ps.Map())
	}
	// Only partials: the first one, with only its own params.
	ps.Reset()
	idx, m = sq.Lookup(ScopeHTTP, "", "/x/1", "PUT", &ps)
	if idx != 0 || m != MatchPartial || !eqMap(ps.Map(), map[string]string{"a": "1"}) || ps.Len() != 1 {
		// idx 3 is GET only, so PUT is partial everywhere; 0 is the first.
		t.Errorf("got %d %v %v", idx, m, ps.Map())
	}
	// Params collected by an outer router stay in front.
	ps.Reset()
	ps.Append("outer", "o")
	idx, m = sq.Lookup(ScopeHTTP, "", "/x/1", "GET", &ps)
	if idx != 3 || ps.Len() != 3 || !eqMap(ps.Map(), map[string]string{"outer": "o", "c": "x", "d": "1"}) {
		t.Errorf("got %d %v %v", idx, m, ps.Map())
	}
}

func TestSequenceWebSocketAndRejects(t *testing.T) {
	t.Parallel()
	var b SequenceBuilder
	if _, err := b.AddRoute(Entry{Pattern: hostPattern(t, "a.example.org"), Scopes: ScopeHTTP}); err == nil {
		t.Error("a host pattern must go through AddHost")
	}
	if _, err := b.AddHost(mustCompile(t, "/x")); err == nil {
		t.Error("a path pattern cannot be added as a host")
	}
	if _, err := b.AddHost(nil); err == nil {
		t.Error("nil host pattern")
	}
	if _, err := b.AddRoute(Entry{Pattern: mustCompile(t, "/ws"), Scopes: ScopeWebSocket}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddHost(hostPattern(t, "a.example.org")); err != nil {
		t.Fatal(err)
	}
	sq := b.Build()
	if idx, m := sq.Lookup(ScopeWebSocket, "x", "/ws", "", new(Params)); idx != 0 || m != MatchFull {
		t.Errorf("ws route: %d %v", idx, m)
	}
	// Host.matches serves websocket scopes too.
	if idx, m := sq.Lookup(ScopeWebSocket, "a.example.org", "/other", "", new(Params)); idx != 1 || m != MatchFull {
		t.Errorf("ws host: %d %v", idx, m)
	}
}

// TestSequenceMatchesLinearScan compares the sequence with Starlette's plain
// loop over a random mixed list of routes, mounts and hosts.
func TestSequenceMatchesLinearScan(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(3))
	paths := []string{"/a", "/a/{x}", "/{y}", "/a/b/{z:path}", "/b/{w:int}", "/{p}/{q}"}
	hosts := []string{"a.test", "{s}.test", "b.test", "{s}.{t}.test"}
	headers := []string{"a.test", "b.test", "x.test", "x.y.test", "", "other.org"}
	methodsets := [][]string{nil, {"GET"}, {"POST"}, {"GET", "POST"}}
	type lin struct {
		host *Pattern
		e    Entry
	}
	for iter := 0; iter < 300; iter++ {
		var b SequenceBuilder
		var list []lin
		for i, n := 0, 1+rng.Intn(10); i < n; i++ {
			if rng.Intn(3) == 0 {
				h := hostPattern(t, hosts[rng.Intn(len(hosts))])
				// parameter names must not clash with the path patterns of the same list
				if _, err := b.AddHost(h); err != nil {
					t.Fatal(err)
				}
				list = append(list, lin{host: h})
				continue
			}
			var e Entry
			if rng.Intn(5) == 0 {
				m, _ := CompileMount([]string{"/a", "/b", ""}[rng.Intn(3)])
				e = Entry{Pattern: m, Scopes: ScopeHTTP | ScopeWebSocket}
			} else {
				e = Entry{Pattern: mustCompile(t, paths[rng.Intn(len(paths))]), Scopes: ScopeHTTP, Methods: methodsets[rng.Intn(len(methodsets))]}
			}
			if _, err := b.AddRoute(e); err != nil {
				t.Fatal(err)
			}
			list = append(list, lin{e: e})
		}
		sq := b.Build()
		for k := 0; k < 80; k++ {
			host := headers[rng.Intn(len(headers))]
			path := []string{"/a", "/a/1", "/a/b/c/d", "/b/7", "/b/x", "/zz/yy", "/", "/a/b"}[rng.Intn(8)]
			method := []string{"GET", "POST", "PUT"}[rng.Intn(3)]
			var got, want Params
			gi, gm := sq.Lookup(ScopeHTTP, host, path, method, &got)

			// Starlette's loop.
			wi, wm := -1, MatchNone
			partial := -1
			var pp Params
			for i, l := range list {
				var tmp Params
				if l.host != nil {
					if l.host.MatchHost(host, &tmp) {
						wi, wm, want = i, MatchFull, tmp
						break
					}
					continue
				}
				if !l.e.Pattern.Match(path, &tmp) {
					continue
				}
				if len(l.e.Methods) > 0 && !slices.Contains(l.e.Methods, method) {
					if partial < 0 {
						partial, pp = i, tmp
					}
					continue
				}
				wi, wm, want = i, MatchFull, tmp
				break
			}
			if wm == MatchNone && partial >= 0 {
				wi, wm, want = partial, MatchPartial, pp
			}
			if gi != wi || gm != wm || !slices.Equal(got.names, want.names) || !slices.Equal(got.values, want.values) {
				t.Fatalf("iter %d: %s %q host %q: got %d %v %v, want %d %v %v", iter, method, path, host, gi, gm, got.Map(), wi, wm, want.Map())
			}
		}
	}
}
