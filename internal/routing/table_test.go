package routing

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"
)

func buildTable(t testing.TB, entries ...Entry) *Table {
	t.Helper()
	var b TableBuilder
	for i, e := range entries {
		idx, err := b.Add(e)
		if err != nil {
			t.Fatalf("Add(%d): %v", i, err)
		}
		if idx != i {
			t.Fatalf("Add returned %d, want %d", idx, i)
		}
	}
	return b.Build()
}

func route(t testing.TB, path string, methods ...string) Entry {
	return Entry{Pattern: mustCompile(t, path), Scopes: ScopeHTTP, Methods: methods}
}

func TestTableRegistrationOrderWins(t *testing.T) {
	t.Parallel()
	// A catch-all registered first shadows later, more specific routes.
	tb := buildTable(t,
		route(t, "/users/{id}", "GET"), // 0
		route(t, "/users/me", "GET"),   // 1
		route(t, "/{a}/{b}", "GET"),    // 2
	)
	var ps Params
	idx, m := tb.Lookup(ScopeHTTP, "/users/me", "GET", &ps)
	if idx != 0 || m != MatchFull || ps.Map()["id"] != "me" {
		t.Errorf("got %d %v %v", idx, m, ps.Map())
	}
	// The reverse registration order flips the winner.
	tb = buildTable(t,
		route(t, "/users/me", "GET"),
		route(t, "/users/{id}", "GET"),
	)
	ps.Reset()
	idx, m = tb.Lookup(ScopeHTTP, "/users/me", "GET", &ps)
	if idx != 0 || m != MatchFull || ps.Len() != 0 {
		t.Errorf("got %d %v %v", idx, m, ps.Map())
	}
	ps.Reset()
	idx, m = tb.Lookup(ScopeHTTP, "/users/42", "GET", &ps)
	if idx != 1 || m != MatchFull || ps.Map()["id"] != "42" {
		t.Errorf("got %d %v %v", idx, m, ps.Map())
	}
	// A root-level dynamic route registered between two static ones still
	// keeps its place in the order.
	tb = buildTable(t,
		route(t, "/a/b/c", "GET"),     // 0
		route(t, "/{x}/b/{y}", "GET"), // 1
		route(t, "/a/b/{z}", "GET"),   // 2
	)
	ps.Reset()
	if idx, _ := tb.Lookup(ScopeHTTP, "/a/b/c", "GET", &ps); idx != 0 {
		t.Errorf("idx = %d", idx)
	}
	ps.Reset()
	if idx, _ := tb.Lookup(ScopeHTTP, "/a/b/d", "GET", &ps); idx != 1 || ps.Map()["x"] != "a" || ps.Map()["y"] != "d" {
		t.Errorf("idx = %d %v", idx, ps.Map())
	}
}

func TestTablePartialAndFull(t *testing.T) {
	t.Parallel()
	tb := buildTable(t,
		route(t, "/x", "POST"),              // 0
		route(t, "/x/{id}", "GET"),          // 1
		route(t, "/x", "GET", "HEAD"),       // 2
		route(t, "/{any}", "DELETE", "PUT"), // 3
		route(t, "/y"),                      // 4: any method
	)
	cases := []struct {
		path, method string
		idx          int
		m            Match
	}{
		{"/x", "POST", 0, MatchFull},
		{"/x", "GET", 2, MatchFull}, // 0 is PARTIAL, 2 FULL wins
		{"/x", "HEAD", 2, MatchFull},
		{"/x", "DELETE", 3, MatchFull},   // FULL at 3 beats PARTIAL at 0
		{"/x", "PATCH", 0, MatchPartial}, // first PARTIAL
		{"/x/1", "POST", 1, MatchPartial},
		{"/x/1", "GET", 1, MatchFull},
		{"/y", "BREW", 4, MatchFull},
		{"/nope/nope", "GET", -1, MatchNone},
		{"", "GET", -1, MatchNone},
		{"x", "GET", -1, MatchNone},
	}
	for _, tc := range cases {
		var ps Params
		idx, m := tb.Lookup(ScopeHTTP, tc.path, tc.method, &ps)
		if idx != tc.idx || m != tc.m {
			t.Errorf("%s %s: got %d %v, want %d %v", tc.method, tc.path, idx, m, tc.idx, tc.m)
		}
		if m == MatchNone && ps.Len() != 0 {
			t.Errorf("%s %s: params left behind", tc.method, tc.path)
		}
	}
	// PARTIAL carries the params of the partial route only.
	var ps Params
	idx, m := tb.Lookup(ScopeHTTP, "/x/7", "POST", &ps)
	if idx != 1 || m != MatchPartial || !eqMap(ps.Map(), map[string]string{"id": "7"}) {
		t.Errorf("got %d %v %v", idx, m, ps.Map())
	}
	// FULL after PARTIAL: the partial's params are discarded.
	idx, m = tb.Lookup(ScopeHTTP, "/x", "DELETE", new(Params))
	if idx != 3 || m != MatchFull {
		t.Errorf("got %d %v", idx, m)
	}
	ps.Reset()
	idx, m = tb.Lookup(ScopeHTTP, "/x", "PUT", &ps)
	if idx != 3 || m != MatchFull || !eqMap(ps.Map(), map[string]string{"any": "x"}) {
		t.Errorf("got %d %v %v", idx, m, ps.Map())
	}
}

func TestTableAllowMethods(t *testing.T) {
	t.Parallel()
	tb := buildTable(t,
		route(t, "/", "post", "GET", "delete", "GET"),
		route(t, "/any"),
	)
	// Upper-cased, de-duplicated and sorted: "Allow: ", ".join(sorted(methods)).
	if got := strings.Join(tb.Methods(0), ", "); got != "DELETE, GET, POST" {
		t.Errorf("Methods = %q", got)
	}
	if len(tb.Methods(1)) != 0 {
		t.Errorf("Methods(any) = %v", tb.Methods(1))
	}
	if tb.Len() != 2 || tb.Pattern(0).Path() != "/" {
		t.Error("Len/Pattern")
	}
	// Lower-case request methods are not normalised: ASGI methods are upper case.
	if _, m := tb.Lookup(ScopeHTTP, "/", "get", new(Params)); m != MatchPartial {
		t.Errorf("lower-case method: %v", m)
	}
}

func TestTableScopes(t *testing.T) {
	t.Parallel()
	mnt, err := CompileMount("/sub")
	if err != nil {
		t.Fatal(err)
	}
	tb := buildTable(t,
		Entry{Pattern: mustCompile(t, "/ws/{id}"), Scopes: ScopeWebSocket},                                     // 0
		route(t, "/ws/{id}", "GET"),                                                                            // 1
		Entry{Pattern: mnt, Scopes: ScopeHTTP | ScopeWebSocket},                                                // 2
		Entry{Pattern: mustCompile(t, "/both"), Scopes: ScopeHTTP | ScopeWebSocket, Methods: []string{"POST"}}, // 3
	)
	var ps Params
	if idx, m := tb.Lookup(ScopeWebSocket, "/ws/9", "", &ps); idx != 0 || m != MatchFull {
		t.Errorf("ws: %d %v", idx, m)
	}
	ps.Reset()
	if idx, m := tb.Lookup(ScopeHTTP, "/ws/9", "GET", &ps); idx != 1 || m != MatchFull {
		t.Errorf("http: %d %v", idx, m)
	}
	ps.Reset()
	if idx, m := tb.Lookup(ScopeWebSocket, "/sub/a/b", "", &ps); idx != 2 || m != MatchFull || ps.Map()["path"] != "a/b" {
		t.Errorf("mount via ws: %d %v %v", idx, m, ps.Map())
	}
	ps.Reset()
	// Methods only restrict HTTP: a websocket upgrade is always FULL.
	if idx, m := tb.Lookup(ScopeWebSocket, "/both", "", &ps); idx != 3 || m != MatchFull {
		t.Errorf("ws methods: %d %v", idx, m)
	}
	if idx, m := tb.Lookup(ScopeHTTP, "/both", "GET", &ps); idx != 3 || m != MatchPartial {
		t.Errorf("http methods: %d %v", idx, m)
	}
	// Mounts never report PARTIAL, regardless of the method.
	if idx, m := tb.Lookup(ScopeHTTP, "/sub/x", "TRACE", new(Params)); idx != 2 || m != MatchFull {
		t.Errorf("mount: %d %v", idx, m)
	}
}

func TestTableAddRejects(t *testing.T) {
	t.Parallel()
	var b TableBuilder
	if _, err := b.Add(Entry{}); err == nil {
		t.Error("nil pattern")
	}
	if _, err := b.Add(Entry{Pattern: mustCompile(t, "{sub}.example.org"), Scopes: ScopeHTTP}); err == nil {
		t.Error("host pattern in a path table")
	}
	if _, err := b.Add(Entry{Pattern: mustCompile(t, "/x")}); err == nil {
		t.Error("no scope")
	}
}

func TestTableNestedParams(t *testing.T) {
	t.Parallel()
	// Params already collected by an outer router (a Mount, a Host) are kept
	// in front of the new ones; failed attempts must not leave residue.
	tb := buildTable(t,
		route(t, "/a/{x}/zzz", "GET"),
		route(t, "/a/{y}", "GET"),
	)
	var ps Params
	ps.Append("tenant", "acme")
	idx, m := tb.Lookup(ScopeHTTP, "/a/1", "GET", &ps)
	if idx != 1 || m != MatchFull || !eqMap(ps.Map(), map[string]string{"tenant": "acme", "y": "1"}) || ps.Len() != 2 {
		t.Errorf("got %d %v %v", idx, m, ps.Map())
	}
	ps.Truncate(1)
	idx, m = tb.Lookup(ScopeHTTP, "/nope", "GET", &ps)
	if idx != -1 || m != MatchNone || ps.Len() != 1 {
		t.Errorf("got %d %v len=%d", idx, m, ps.Len())
	}
}

func TestTableDeepStaticPrefix(t *testing.T) {
	t.Parallel()
	// Prefixes deeper than the trie depth cap are still routed correctly.
	deep := "/" + strings.Repeat("s/", 20)
	tb := buildTable(t,
		route(t, deep+"{id}", "GET"),
		route(t, deep+"x/{id}", "GET"),
		route(t, strings.TrimSuffix(deep, "/"), "GET"),
		route(t, "/{a:path}", "GET"),
	)
	for _, tc := range []struct {
		path string
		idx  int
	}{
		{deep + "1", 0},
		{deep + "x/1", 1},
		{strings.TrimSuffix(deep, "/"), 2},
		{deep + "x/1/2", 3},
		{"/other", 3},
	} {
		if idx, m := tb.Lookup(ScopeHTTP, tc.path, "GET", new(Params)); idx != tc.idx || m != MatchFull {
			t.Errorf("%q: got %d %v, want %d", tc.path, idx, m, tc.idx)
		}
	}
}

// linearLookup is Starlette's Router loop.
func linearLookup(entries []Entry, scope Scope, path, method string, ps *Params) (int, Match) {
	base := ps.Len()
	partial, partialLen := -1, 0
	var pBuf Params
	for i, e := range entries {
		if e.Scopes&scope == 0 {
			continue
		}
		var tmp Params
		if !e.Pattern.Match(path, &tmp) {
			continue
		}
		part := false
		if scope == ScopeHTTP && len(e.Methods) > 0 {
			part = !slices.Contains(normMethods(e.Methods), method)
		}
		if !part {
			for j := 0; j < tmp.Len(); j++ {
				n, v := tmp.At(j)
				ps.Append(n, v)
			}
			return i, MatchFull
		}
		if partial < 0 {
			partial, pBuf = i, tmp
			partialLen = tmp.Len()
		}
	}
	if partial >= 0 {
		for j := 0; j < partialLen; j++ {
			n, v := pBuf.At(j)
			ps.Append(n, v)
		}
		_ = base
		return partial, MatchPartial
	}
	return -1, MatchNone
}

func normMethods(ms []string) []string {
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = strings.ToUpper(m)
	}
	return out
}

// TestTableMatchesLinearScan checks the trie against Starlette's linear loop
// on random route sets and paths.
func TestTableMatchesLinearScan(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(1))
	segs := []string{"a", "b", "users", "x", ""}
	dyn := []string{"{p}", "{q:int}", "{r:path}", "{s}.txt", "pre{t}", "{u}-{v}"}
	methodsets := [][]string{nil, {"GET"}, {"POST"}, {"GET", "POST"}, {"DELETE"}}
	for iter := 0; iter < 300; iter++ {
		var entries []Entry
		n := 1 + rng.Intn(12)
		for len(entries) < n {
			var parts []string
			depth := rng.Intn(4)
			for d := 0; d < depth; d++ {
				parts = append(parts, segs[rng.Intn(len(segs))])
			}
			var used = map[string]bool{}
			for d, k := 0, rng.Intn(3); d < k; d++ {
				seg := dyn[rng.Intn(len(dyn))]
				if used[seg] {
					continue
				}
				used[seg] = true
				parts = append(parts, strings.NewReplacer("{p}", fmt.Sprintf("{p%d}", d), "{q:int}", fmt.Sprintf("{q%d:int}", d),
					"{r:path}", fmt.Sprintf("{r%d:path}", d), "{s}", fmt.Sprintf("{s%d}", d), "{t}", fmt.Sprintf("{t%d}", d),
					"{u}", fmt.Sprintf("{u%d}", d), "{v}", fmt.Sprintf("{v%d}", d)).Replace(seg))
			}
			pat := "/" + strings.Join(parts, "/")
			var e Entry
			if rng.Intn(6) == 0 {
				m, err := CompileMount(pat)
				if err != nil {
					continue
				}
				e = Entry{Pattern: m, Scopes: ScopeHTTP | ScopeWebSocket}
			} else {
				p, err := Compile(pat)
				if err != nil {
					continue
				}
				e = Entry{Pattern: p, Scopes: ScopeHTTP, Methods: methodsets[rng.Intn(len(methodsets))]}
				if rng.Intn(5) == 0 {
					e.Scopes = ScopeWebSocket
					e.Methods = nil
				}
			}
			entries = append(entries, e)
		}
		tb := buildTable(t, entries...)
		for k := 0; k < 60; k++ {
			var parts []string
			for d, depth := 0, rng.Intn(6); d < depth; d++ {
				parts = append(parts, []string{"a", "b", "users", "x", "", "7", "v.txt", "preZ", "1-2", "q"}[rng.Intn(10)])
			}
			path := "/" + strings.Join(parts, "/")
			method := []string{"GET", "POST", "PUT", "DELETE"}[rng.Intn(4)]
			scope := ScopeHTTP
			if rng.Intn(4) == 0 {
				scope = ScopeWebSocket
			}
			var got, want Params
			gi, gm := tb.Lookup(scope, path, method, &got)
			wi, wm := linearLookup(entries, scope, path, method, &want)
			if gi != wi || gm != wm || !slices.Equal(got.values, want.values) || !slices.Equal(got.names, want.names) {
				t.Fatalf("iter %d: %s %q scope=%d\nroutes: %s\ntrie:   %d %v %v\nlinear: %d %v %v", iter, method, path, scope,
					describe(entries), gi, gm, got.Map(), wi, wm, want.Map())
			}
		}
	}
}

func describe(es []Entry) string {
	var sb strings.Builder
	for i, e := range es {
		fmt.Fprintf(&sb, "\n  %d: %s scopes=%d methods=%v", i, e.Pattern.Path(), e.Scopes, e.Methods)
	}
	return sb.String()
}

func TestTableConcurrentLookup(t *testing.T) {
	t.Parallel()
	tb := buildTable(t, route(t, "/a/{id}", "GET"), route(t, "/b/{id}", "POST"))
	done := make(chan struct{})
	for g := 0; g < 8; g++ {
		go func() {
			defer func() { done <- struct{}{} }()
			var ps Params
			for i := 0; i < 1000; i++ {
				ps.Reset()
				if idx, m := tb.Lookup(ScopeHTTP, "/a/5", "GET", &ps); idx != 0 || m != MatchFull {
					t.Error("bad lookup")
					return
				}
			}
		}()
	}
	for g := 0; g < 8; g++ {
		<-done
	}
}

func TestTableMethodsComparedAsIs(t *testing.T) {
	t.Parallel()
	// Registration upper-cases the allowed methods (Route.__init__); the request
	// method is compared as is, so a lower-case "get" is not allowed (405).
	tb := buildTable(t, route(t, "/x", "get", "Post"))
	for _, tc := range []struct {
		method string
		m      Match
	}{
		{"GET", MatchFull}, {"POST", MatchFull}, {"get", MatchPartial}, {"Post", MatchPartial}, {"", MatchPartial},
	} {
		if _, m := tb.Lookup(ScopeHTTP, "/x", tc.method, new(Params)); m != tc.m {
			t.Errorf("method %q: %v, want %v", tc.method, m, tc.m)
		}
	}
	if got := strings.Join(tb.Methods(0), ", "); got != "GET, POST" {
		t.Errorf("Methods = %q", got)
	}
}

func TestMatchString(t *testing.T) {
	t.Parallel()
	for m, want := range map[Match]string{MatchNone: "NONE", MatchPartial: "PARTIAL", MatchFull: "FULL", Match(9): "Match(?)"} {
		if m.String() != want {
			t.Errorf("%d: %q", m, m.String())
		}
	}
}
