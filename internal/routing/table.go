package routing

import (
	"errors"
	"slices"
	"strings"
)

// Match is the result of matching a route (starlette.routing.Match).
type Match uint8

const (
	// MatchNone: the route does not match the path.
	MatchNone Match = iota
	// MatchPartial: the path matches but the method is not allowed (405).
	MatchPartial
	// MatchFull: the route matches.
	MatchFull
)

// String returns the Starlette name of the match: NONE, PARTIAL or FULL.
func (m Match) String() string {
	switch m {
	case MatchNone:
		return "NONE"
	case MatchPartial:
		return "PARTIAL"
	case MatchFull:
		return "FULL"
	}
	return "Match(?)"
}

// Scope is the kind of connection a route serves; it is the ASGI scope type.
// A lookup is done for exactly one scope.
type Scope uint8

const (
	// ScopeHTTP is an HTTP request. Method restrictions apply.
	ScopeHTTP Scope = 1 << iota
	// ScopeWebSocket is a WebSocket handshake. Methods are ignored.
	ScopeWebSocket
)

// Entry describes one route for a [Table].
type Entry struct {
	// Pattern is a path pattern or a mount pattern ([CompileMount]); host
	// patterns do not belong in a path table.
	Pattern *Pattern
	// Scopes says which connection types the route answers. A Route is
	// ScopeHTTP, a WebSocketRoute ScopeWebSocket and a Mount both.
	Scopes Scope
	// Methods are the allowed HTTP methods. Empty means any method (Starlette
	// treats None and an empty set alike). The caller adds HEAD where wanted
	// (Route does for GET; FastAPI's API routes do not, decision D-011).
	// Registered methods are upper-cased, sorted and de-duplicated, like
	// Route.__init__ does. Request methods are not normalised at lookup.
	Methods []string
}

type tableEntry struct {
	pattern *Pattern
	scopes  Scope
	methods []string // normalised
}

// TableBuilder accumulates routes in registration order.
type TableBuilder struct {
	entries []tableEntry
}

// Add appends a route and returns its index, which is its registration order.
func (b *TableBuilder) Add(e Entry) (int, error) {
	switch {
	case e.Pattern == nil:
		return 0, errors.New("routing: entry without a pattern")
	case e.Pattern.isHost:
		return 0, errors.New("routing: host patterns cannot be added to a path table")
	case e.Scopes&(ScopeHTTP|ScopeWebSocket) == 0:
		return 0, errors.New("routing: entry without a scope")
	}
	ms := make([]string, len(e.Methods))
	for i, m := range e.Methods {
		ms[i] = strings.ToUpper(m)
	}
	slices.Sort(ms)
	ms = slices.Compact(ms)
	b.entries = append(b.entries, tableEntry{pattern: e.Pattern, scopes: e.Scopes & (ScopeHTTP | ScopeWebSocket), methods: ms})
	return len(b.entries) - 1, nil
}

// maxDepth is the number of trie levels a lookup descends.
const maxDepth = maxStaticDepth

type node struct {
	children map[string]*node
	entries  []int32 // ascending registration order
}

// Table matches a path against routes registered in order, with
// Starlette's semantics and a trie to skip routes that cannot match. See the
// package documentation. A Table is immutable and safe for concurrent use.
type Table struct {
	entries []tableEntry
	root    *node
}

// Build freezes the routes into a Table. The builder can be reused to extend
// the list and build again.
func (b *TableBuilder) Build() *Table {
	t := &Table{entries: slices.Clone(b.entries), root: &node{}}
	for i, e := range t.entries {
		n := t.root
		for _, seg := range e.pattern.static {
			if n.children == nil {
				n.children = map[string]*node{}
			}
			c := n.children[seg]
			if c == nil {
				c = &node{}
				n.children[seg] = c
			}
			n = c
		}
		n.entries = append(n.entries, int32(i))
	}
	return t
}

// Len returns the number of routes.
func (t *Table) Len() int { return len(t.entries) }

// Pattern returns the pattern of route i.
func (t *Table) Pattern(i int) *Pattern { return t.entries[i].pattern }

// Methods returns the allowed methods of route i, upper-case and sorted, ready
// for ", "-joining into an Allow header (Route.handle). Empty means any
// method. The slice is shared; do not modify it.
func (t *Table) Methods(i int) []string { return t.entries[i].methods }

// Lookup finds the route for path in the given scope, trying routes in
// registration order like Starlette's Router loop: the first route that
// matches fully wins; if none does, the first route that matches the path but
// not the method (HTTP only) is returned as [MatchPartial]. It returns the
// route index and the kind of match, or -1 and [MatchNone].
//
// method is compared as is, like Starlette compares scope["method"]: the
// caller must not upper-case it, and a lower-case "get" is not allowed by a
// route registered for GET (it is [MatchPartial], a 405). HTTP servers hand
// over upper-case methods already.
//
// On a match, the path parameters are appended to params (those of the
// returned route only); otherwise params is unchanged. path is the decoded
// route path (see [RoutePath]).
//
// Lookup does not allocate when params has capacity for the parameters.
func (t *Table) Lookup(scope Scope, path, method string, params *Params) (int, Match) {
	if path == "" || path[0] != '/' {
		return -1, MatchNone
	}
	// Collect the candidate lists along the path.
	var lists [maxDepth + 1][]int32
	n := 1
	cur := t.root
	lists[0] = cur.entries
	rest := path[1:]
	for n <= maxDepth && cur.children != nil {
		seg, more := rest, false
		if i := strings.IndexByte(rest, '/'); i >= 0 {
			seg, more = rest[:i], true
		}
		next := cur.children[seg]
		if next == nil {
			break
		}
		cur = next
		lists[n] = cur.entries
		n++
		if !more {
			break
		}
		rest = rest[len(seg)+1:]
	}

	base := params.Len()
	partial, partialEnd := -1, base
	var pos [maxDepth + 1]int
	for {
		// Next candidate: the smallest registration index among the lists.
		best, bi := -1, int32(0)
		for j := 0; j < n; j++ {
			if pos[j] < len(lists[j]) {
				if v := lists[j][pos[j]]; best < 0 || v < bi {
					best, bi = j, v
				}
			}
		}
		if best < 0 {
			break
		}
		pos[best]++

		e := &t.entries[bi]
		if e.scopes&scope == 0 || !e.pattern.Match(path, params) {
			continue
		}
		if scope == ScopeHTTP && len(e.methods) > 0 && !slices.Contains(e.methods, method) {
			if partial < 0 {
				partial, partialEnd = int(bi), params.Len()
			} else {
				params.Truncate(partialEnd)
			}
			continue
		}
		if partial >= 0 {
			// Drop the parameters of the earlier partial match.
			k := copy(params.names[base:], params.names[partialEnd:])
			copy(params.values[base:], params.values[partialEnd:])
			params.Truncate(base + k)
		}
		return int(bi), MatchFull
	}
	if partial >= 0 {
		return partial, MatchPartial
	}
	return -1, MatchNone
}
