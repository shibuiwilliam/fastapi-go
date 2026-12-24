package depgraph

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/internal/params"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
)

// The compiled dependency graph of a route (FastAPI: the Dependant tree that
// get_dependant builds for an endpoint, together with
// get_parameterless_sub_dependant, get_flat_dependant and the caching rules of
// solve_dependencies).
//
// FastAPI binds a dependency to a function, so its tree is built from the
// signatures. Here a dependency is identified by its Go type (docs/design/api.md
// §5.2), so the graph is built by resolving types: for every `depends` and
// `security` field of an input struct and every Dependencies(...) entry,
// ResolveType says what supplies the type (an override, a provider on the include
// path, or the struct itself), and the supplier's own input struct is analysed in
// turn.
//
// The graph of a route is compiled by CompileGraph and is immutable. Build
// compiles every route's graph to check it (the result is thrown away); the request
// path compiles its own for the route plan, and again when the overrides change
// (OverrideStore.Generation). The solver (P3-03) walks the graph: it never resolves
// a type, looks at a tag or reflects at request time. What the compile checks, in one pass:
//
//   - every dependency type has a supplier (the errors of P3-01);
//   - the dependencies do not form a cycle: A -> B -> A is a Build error that names
//     the chain (FastAPI recurses without end, a RecursionError at import);
//   - the scope rules of FastAPI's DependencyScopeError: a lifespan dependency may
//     depend only on lifespan dependencies and on nothing of the request, a request
//     scoped dependency with teardown may not depend on a function scoped one, and
//     lifespan requires the cache;
//   - the input structs the binder has to compile (prepare) are valid.
//
// Nodes are shared: a dependency that is reached along several paths with the same
// cache key (type, the sorted OAuth scopes if the dependency uses scopes, the
// computed scope; FastAPI: _get_cache_key) is one node, which is what makes the
// per-request cache a lookup by node. A `nocache` use is a node of its own that
// has the same key.

// NodeKind says what supplies the value of a node.
type NodeKind uint8

const (
	// NodeRoot is the route itself: its input struct and its Dependencies.
	NodeRoot NodeKind = iota + 1
	// NodeFunc is a provider function (Provide, ProvideWithCleanup) or an override.
	NodeFunc
	// NodeValue is a fixed value (ProvideValue, OverrideValue).
	NodeValue
	// NodeSecurity is a security scheme (ProvideSecurity).
	NodeSecurity
	// NodeStruct is a struct dependency.
	NodeStruct
)

func (k NodeKind) String() string {
	switch k {
	case NodeRoot:
		return "root"
	case NodeFunc:
		return "func"
	case NodeValue:
		return "value"
	case NodeSecurity:
		return "security"
	case NodeStruct:
		return "struct"
	}
	return fmt.Sprintf("nodeKind(%d)", k)
}

// NodeKey is the cache key of a node (FastAPI: DependencyCacheKey, the tuple
// (call, scopes, computed scope)).
//
// FastAPI keys by the function, which is the provider; here the type stands for it
// within one route, but two routes can resolve the same type to different
// providers (one per router), so the key carries the provider record too. A
// lifespan dependency is therefore shared across routes by key alone: the same
// key is the same provider with the same scopes.
type NodeKey struct {
	// Typ is the dependency type.
	Typ reflect.Type
	// Prov is the provider or override that supplies the type; nil for a struct
	// dependency and the root.
	Prov *Provider
	// Scopes are the OAuth2 scopes, sorted and deduplicated, joined by a NUL byte;
	// empty unless the node uses scopes.
	Scopes string
	// Scope is the computed scope.
	Scope di.Scope
}

// FieldKey identifies the declaration of a depends or security field: the input
// struct and the Go field name. A `max_concurrency=N` tag limits per declaration.
type FieldKey struct {
	Typ    reflect.Type
	GoName string
}

// Node is a dependency of a route (FastAPI: Dependant). It is immutable.
type Node struct {
	Kind NodeKind
	// Typ is the dependency type, the key a field asks for. For the root it is the
	// input struct type, nil for a route without an analysable input.
	Typ reflect.Type
	// Prov is the provider or override of a nodeFunc, nodeValue or nodeSecurity
	// node; nil for a struct dependency and the root.
	Prov *Provider
	// Override is true when prov is an override.
	Override bool
	// Dep is the analysis of the input struct: the provider's In, the struct
	// dependency itself or the handler's In. Nil for a value, a security scheme and
	// a provider whose In failed analysis (reported separately).
	Dep *params.Dependant
	// Edges are the sub-dependencies in resolution order. For the root, the
	// Dependencies(...) entries come first (outermost level first), then the fields
	// of the input struct in declaration order.
	Edges []*Edge
	// Index is the position of the node in Graph.Nodes (dependencies before the
	// nodes that need them); -1 for the root.
	Index int

	// Scope is the declared scope: the use site's (the tag or DepScope), else the
	// provider's ProvideScope (an override inherits the one of the provider it
	// replaces); empty if none was declared. computed is scope or, for a dependency
	// with teardown, request (FastAPI: _get_computed_scope).
	Scope, Computed di.Scope
	// Cleanup: the node has teardown (ProvideWithCleanup, a CleanupHook).
	Cleanup bool
	// UseCache is false for a `nocache` use (FastAPI: use_cache=False): the node runs
	// every time and keeps its value only if the key is free.
	UseCache bool
	// Scopes are the OAuth2 scopes the node was requested with, those of every
	// dependant above it first (FastAPI: _get_oauth_scopes). It is the value of an
	// injected SecurityScopes. usesScopes says whether they matter: the node, or
	// something under it, reads them or is a security scheme (FastAPI: _uses_scopes).
	Scopes     []string
	UsesScopes bool
	// Key is the cache key.
	Key NodeKey
	// CacheSlot is the dense index of key in the graph (0 .. Graph.cacheSlots-1),
	// the same for every node that has the same key (a cached node and the nocache
	// nodes of the key), so that the solver keeps its per-request cache in a slice.
	// -1 for the root.
	CacheSlot int
	// Concurrent: the provider asked to be resolved in parallel with its siblings
	// (Concurrent); maxConcurrency is the provider's MaxConcurrency, 0 for none.
	Concurrent     bool
	MaxConcurrency int
	// Serial: the subtree of the node must be resolved in its place in the sequence of
	// its siblings, never concurrently with them (see parallel.go). Runs are the ranges
	// of Edges that the solver may resolve concurrently; nil unless the route opted in
	// to ParallelDependencies or the providers are Concurrent.
	Serial bool
	Runs   []Run
	// Sem is the semaphore that limits the executions of the node: the provider's
	// (MaxConcurrency), which an override that sets no limit of its own takes from the
	// provider it replaces (FastAPI keeps the limit of the declaration when the
	// dependency is overridden). Nil for no limit. The edge may carry one more (Edge.Sem).
	Sem *Semaphore
	// Desc names the node in messages: `provider for *sql.DB (openDB)`.
	Desc string
}

// Edge is one use of a dependency: a depends or security field of an input
// struct, or an entry of Dependencies(...).
type Edge struct {
	To *Node
	// Ref is the field the value goes to; nil for a Dependencies entry, whose value
	// is discarded (FastAPI: a parameterless dependency).
	Ref *params.DepRef
	// Desc names the use in messages: `GetItemIn.DB (depends "")` or
	// `Dependencies(Dep[*sql.DB])`.
	Desc string
	// NoCache: the use is `nocache` / UseCache(false).
	NoCache bool
	// Scope is the scope given at this use, "" if none.
	Scope di.Scope
	// Scopes are the OAuth2 scopes of this use alone (a security tag or Security[T]).
	Scopes []string
	// MaxConcurrency is the `max_concurrency=N` of a tag, 0 if none; limit
	// identifies the declaration it belongs to (one semaphore per declaration).
	MaxConcurrency int
	// Limit is FieldKey or the token of a Dep[T](DepMaxConcurrency(n)); nil for none.
	Limit any
	// Sem is the semaphore of the declaration (Limit), nil when it sets no limit.
	// It is the App's (LimitStore), so it outlives the graph.
	Sem *Semaphore
}

// Graph is the compiled dependency graph of one route.
//
// Solving (P3-03). The body is read once, with readBody(req, g.Media, g.Lenient),
// and passed to every dependant. FastAPI solves the dependencies per use: it
// recurses into each sub-dependant, in declaration order (the Dependencies entries
// first), and for a dependant whose cache key is already filled it still binds the
// parameters of the dependant and reports their validation errors, once for every
// use, before it takes the cached value (solve_dependencies, utils.py). So the
// solver must walk the edges, depth first, once per use, and bind node.Dep with
// params.BindInputWith at every use; it must not run the nodes of g.Nodes once each,
// which would report a parameter error of a shared dependency only once and in a
// different place of the 422 list.
//
// The cache is a slice of g.CacheSlots entries indexed by Node.CacheSlot. A
// cached node reads its slot and, if it is empty, runs and fills it. A nocache
// node of the same key always runs, and fills the slot only if it is still empty
// (FastAPI: "if use_cache and key not in cache"). Which node of a key meets the
// empty slot first is decided by the order of the uses (the depth-first order of
// the edges), not by the node's index in g.Nodes, so a solver that resolves
// siblings concurrently (Concurrent) must treat the slot as one guarded cell and
// take the order of the uses from the edges.
//
// The resolution of a type, the scopes and the cache keys are all decided here.
type Graph struct {
	// Root is the route's own node; its edges are what the handler needs.
	Root *Node
	// Nodes are the other nodes, each once, dependencies before dependents. A
	// nocache use is a node of its own. nodes is a list for walking the whole graph
	// (collecting lifespan nodes, the OpenAPI document, checks); it is not the
	// execution plan, see "Solving" below.
	Nodes []*Node
	// CacheSlots is the number of distinct cache keys (the length of the solver's
	// per-request cache); see Node.CacheSlot.
	CacheSlots int
	// Params are the path, query, header and cookie parameters of the whole route
	// (FastAPI: get_flat_dependant), param models replaced by their members; the
	// body list is the body, form and file parameters as the dependants declare them.
	// A dependency that appears twice with the same key counts once.
	Params params.FlatParams
	// EmbedBody is the route's embed_body_fields (FastAPI: _should_embed_body_fields
	// over the body parameters of every dependant); pass it as params.BindOptions.EmbedBody.
	EmbedBody bool
	// Media is the body the route reads (FastAPI: _get_body_field over every
	// dependant): the body is read once for the whole route.
	Media params.BodyMedia
	// Lenient is strict_content_type=False for the route.
	Lenient bool
	// Parallel is the effective ParallelDependencies option of the route.
	Parallel bool
	// HasRuns: some node has Runs, so the solver needs the shared cache of the
	// parallel solver.
	HasRuns bool
	// RootArgs: the path, query, body, form and file parameters of the root's input are
	// arguments that the caller binds (Route.RootArgs); the solver passes
	// params.BindOptions.SkipArgs for the root.
	RootArgs bool
}

// SlotTable numbers the cache keys of several graphs with one sequence, so that the
// graphs of the input structs that one operation solves (the resolvers of a GraphQL
// query) can share one per-operation cache: a node of the same NodeKey has the same
// Node.CacheSlot in all of them. It is not safe for concurrent use: compile the graphs
// that share a table one after the other. The zero value is ready.
type SlotTable struct {
	m map[NodeKey]int
}

// slot returns the slot of k, numbering it if it is new.
func (t *SlotTable) slot(k NodeKey) int {
	if s, ok := t.m[k]; ok {
		return s
	}
	if t.m == nil {
		t.m = map[NodeKey]int{}
	}
	s := len(t.m)
	t.m[k] = s
	return s
}

// Len is the number of slots handed out so far: the length of the cache that a session
// over all the graphs of the table needs.
func (t *SlotTable) Len() int { return len(t.m) }

// BindOptions returns the route-level options of the request binder; the injected
// values are the caller's.
func (g *Graph) BindOptions() params.BindOptions {
	return params.BindOptions{LenientContentType: g.Lenient, EmbedBody: g.EmbedBody}
}

// Walk visits the root and then every node once, depth first, in the order of the
// edges, a node before what it depends on (the order FastAPI's get_flat_dependant
// visits the dependants).
func (g *Graph) Walk(visit func(n *Node)) {
	seen := make(map[*Node]bool, len(g.Nodes)+1)
	var rec func(n *Node)
	rec = func(n *Node) {
		if seen[n] {
			return
		}
		seen[n] = true
		visit(n)
		for _, e := range n.Edges {
			rec(e.To)
		}
	}
	rec(g.Root)
}

// ---- problems --------------------------------------------------------------

// ProbKind classifies the problems the compile finds.
type ProbKind uint8

const (
	// ProbMissing: nothing supplies a dependency type.
	ProbMissing ProbKind = iota + 1
	// ProbStruct: a struct dependency whose own definition is wrong.
	ProbStruct
	// ProbCycle: the dependencies depend on themselves.
	ProbCycle
	// ProbScope: a DependencyScopeError.
	ProbScope
	// ProbInput: the input struct of a dependency cannot be compiled by the binder.
	ProbInput
	// ProbUse: an invalid use of a dependency (a zero Dependency, a bad scope).
	ProbUse
)

// Problem is one definition error of a dependency graph. The same problem is
// found by every route that reaches it; the checker reports each once with the
// routes that need it (finding).
type Problem struct {
	Kind ProbKind
	// Typ is the dependency type of probMissing and probStruct.
	Typ reflect.Type
	// Err is the analysis error of probStruct.
	Err error
	// Msg is the text of the other kinds, without the "fastapi: " prefix.
	Msg string
	Req Requirer
	// Hints are the registered types that look like a missing one.
	Hints []reflect.Type
}

// ---- the compile -------------------------------------------------------------

// graphCompiler compiles the graph of one route.
type graphCompiler struct {
	ov     *OverrideStore
	limits *LimitStore
	chain  ProviderChain
	label  string

	probs []Problem
	cache map[NodeKey]*Node
	slots map[NodeKey]int
	nodes []*Node
	// shared, when set, numbers the keys instead of slots (Route.SharedSlots).
	shared *SlotTable
	// stack holds the dependency types of the path being expanded, to find cycles.
	stack []reflect.Type
	// entry is the use at the root that is being expanded, the requirer of a cycle.
	entry string
	res   map[reflect.Type]Resolution
	uses  map[reflect.Type]usesState
}

type usesState uint8

const (
	usesUnknown usesState = iota
	usesVisiting
	usesNo
	usesYes
)

// Route is what the compile reads of a route (docs/design/layout.md §3.5 T3):
// the route as package core knows it, packed in plain values so that this
// package does not depend on the App, the routers or the route entries.
type Route struct {
	// Label names the route in messages ("GET /items/{item_id}").
	Label string
	// Raw is a route that serves a bare http.Handler (AddRoute): it has no
	// dependency graph. A nil route entry is Raw too.
	Raw bool
	// InType is the input struct type of the handler; nil when the route has none.
	InType reflect.Type
	// Dependant is the analysis of InType; nil when the analysis failed (the
	// errors were reported by the route's resolve step).
	Dependant *params.Dependant
	// Dependencies are the Dependencies(...) entries of every level, outermost
	// first.
	Dependencies []di.Dependency
	// StrictContentType is the route's StrictContentType option, nil when not set.
	StrictContentType *bool
	// ParallelDependencies is the route's ParallelDependencies option, nil when
	// not set.
	ParallelDependencies *bool
	// Chain are the provider registries the route sees, innermost first.
	Chain ProviderChain
	// Overrides are the overrides of the App as they are now; nil for none.
	Overrides *OverrideStore
	// Limits holds the semaphores of the `max_concurrency=N` tags; nil means the tags
	// give no limit (a graph compiled only to be checked or documented).
	Limits *LimitStore

	// The fields below are for an extension that solves input structs of its own
	// (GraphQL resolvers, gRPC methods; docs/design/graphql.md §8.5.2). A REST route
	// leaves them zero.

	// SharedSlots, when set, numbers the cache keys of this graph (see SlotTable).
	SharedSlots *SlotTable
	// RootArgs: the path, query, body, form and file parameters of the root's own input
	// are bound by the caller. They are not route parameters (Graph.Params) and the
	// graph reads no body (Graph.Media is none). The dependencies of the root, and the
	// providers' own parameters, are compiled as usual.
	RootArgs bool
	// Sequential: plan no concurrent runs (Node.Runs). The solver of an extension
	// resolves the edges of one input struct in order; its callers are the concurrent
	// ones.
	Sequential bool
}

// CompileGraph compiles the dependency graph of r against the overrides of the
// App as they are now. The Build check calls it for every route to report the
// definition errors; the request path calls it for its own route when it plans
// the route, and again when OverrideStore.Generation has changed.
//
// The contract:
//
//   - (graph, nil): the graph is complete and immutable.
//   - (nil, problems): the dependencies of the route have a definition error. At
//     Build this is part of the *BuildError. After Build an Override can make an
//     error appear that Build did not see (an override whose own input needs a type
//     nothing provides, or whose scope breaks a rule, or a cycle): the request must
//     fail with a 500 and the problems must be logged, as FastAPI raises
//     DependencyScopeError while it solves the request. It is not a validation
//     error and not a panic; the next request, after the override is cleared,
//     compiles again and works.
//   - (nil, nil): the route has no dependency graph at all, which is only a raw
//     http.Handler route (AddRoute) or a route whose input struct failed its own
//     analysis (the resolve step reported that; Build fails).
func CompileGraph(r *Route) (*Graph, []Problem) {
	if r.Raw {
		return nil, nil
	}
	c := &graphCompiler{
		ov:     r.Overrides,
		limits: r.Limits,
		chain:  r.Chain,
		label:  r.Label,
		cache:  map[NodeKey]*Node{},
		slots:  map[NodeKey]int{},
		shared: r.SharedSlots,
		res:    map[reflect.Type]Resolution{},
		uses:   map[reflect.Type]usesState{},
	}
	rdep := r.Dependant
	root := &Node{
		Kind: NodeRoot, Dep: rdep, Index: -1, CacheSlot: -1, UseCache: true,
		// The handler is function scoped (FastAPI: get_dependant(scope="function")).
		Scope: di.ScopeFunction, Computed: di.ScopeFunction,
		Desc: "the handler of " + c.label,
	}
	if rdep != nil {
		root.Typ = rdep.Typ
	}
	// Dependencies(...) of every level, outermost first, before the parameters
	// (FastAPI: get_parameterless_sub_dependant inserted at index 0).
	for _, d := range r.Dependencies {
		c.entry = depDesc(d)
		if ed, ok := c.dependencySpec(d); ok {
			c.addEdge(root, ed, "")
		}
	}
	if rdep != nil {
		for _, ref := range rdep.Deps {
			c.entry = ref.Desc
			c.addEdge(root, refSpec(ref, rdep), "")
		}
	}
	if len(c.probs) > 0 {
		return nil, c.probs
	}
	if r.InType != nil && rdep == nil {
		return nil, nil
	}
	g := &Graph{
		Root:       root,
		Nodes:      c.nodes,
		CacheSlots: len(c.slots),
		Lenient:    r.StrictContentType != nil && !*r.StrictContentType,
		Parallel:   r.ParallelDependencies != nil && *r.ParallelDependencies,
		RootArgs:   r.RootArgs,
	}
	if c.shared != nil {
		g.CacheSlots = c.shared.Len()
	}
	g.flatten()
	if !r.Sequential {
		g.planParallel()
	}
	return g, nil
}

// flatten computes the parameters of the whole route (get_flat_dependant,
// _get_flat_body_params and the embed decision).
func (g *Graph) flatten() {
	var body []*params.Param
	seenNode := make(map[*Node]bool, len(g.Nodes)+1)
	seenKey := make(map[NodeKey]bool, len(g.Nodes)+1)
	var rec func(n *Node)
	rec = func(n *Node) {
		if seenNode[n] {
			return
		}
		seenNode[n] = true
		// The arguments of the root are the caller's (Route.RootArgs): not route
		// parameters and not part of the body the route reads.
		if n.Dep != nil && (!g.RootArgs || n.Kind != NodeRoot) {
			body = append(body, n.Dep.Body...)
			// FastAPI's get_flat_params skips a dependant whose cache key it has
			// already taken the parameters of, and what it depends on.
			if n.Kind == NodeRoot || !seenKey[n.Key] {
				if n.Kind != NodeRoot {
					seenKey[n.Key] = true
				}
				f := n.Dep.Flat()
				g.Params.Path = append(g.Params.Path, f.Path...)
				g.Params.Query = append(g.Params.Query, f.Query...)
				g.Params.Header = append(g.Params.Header, f.Header...)
				g.Params.Cookie = append(g.Params.Cookie, f.Cookie...)
			}
		}
		for _, e := range n.Edges {
			rec(e.To)
		}
	}
	rec(g.Root)
	g.Params.Body = body
	g.Media = params.BodyMediaOf(body)
	g.EmbedBody = params.ShouldEmbedBody(body)
}

// edgeSpec is a use of a dependency, before it is resolved.
type edgeSpec struct {
	typ            reflect.Type
	ref            *params.DepRef
	desc           string
	noCache        bool
	scope          di.Scope
	scopes         []string
	maxConcurrency int
	limit          any
}

func refSpec(ref *params.DepRef, owner *params.Dependant) edgeSpec {
	return edgeSpec{
		typ: ref.Typ, ref: ref, desc: ref.Desc, noCache: ref.Opts.NoCache,
		scope: di.Scope(ref.Opts.Scope.String()), scopes: ref.Scopes,
		maxConcurrency: ref.Opts.MaxConcurrency, limit: limitOf(ref.Opts.MaxConcurrency, FieldKey{owner.Typ, ref.GoName}),
	}
}

// limitOf returns k when n sets a limit, so that an edge without one has a nil Limit.
func limitOf(n int, k any) any {
	if n > 0 {
		return k
	}
	return nil
}

func depDesc(d di.Dependency) string {
	spec := di.SpecOf(d)
	switch {
	case spec.Type == nil:
		return "Dependencies(<zero Dependency>)"
	case len(spec.Scopes) > 0:
		return fmt.Sprintf("Dependencies(Security[%s])", reflectx.TypeString(spec.Type))
	}
	return fmt.Sprintf("Dependencies(Dep[%s])", reflectx.TypeString(spec.Type))
}

// dependencySpec converts a Dependencies entry; it reports the entries that cannot
// be used.
func (c *graphCompiler) dependencySpec(d di.Dependency) (edgeSpec, bool) {
	spec := di.SpecOf(d)
	if spec.Type == nil {
		c.problem(Problem{
			Kind: ProbUse, Msg: "Dependencies got a zero Dependency: create it with Dep[T]() or Security[T](scopes...)",
			Req: Requirer{Route: c.label, Field: depDesc(d)},
		})
		return edgeSpec{}, false
	}
	if spec.MaxConcurrencySet && spec.MaxConcurrency < 1 {
		c.problem(Problem{
			Kind: ProbUse, Msg: fmt.Sprintf("DepMaxConcurrency must be at least 1, got %d", spec.MaxConcurrency),
			Req: Requirer{Route: c.label, Field: depDesc(d)},
		})
		return edgeSpec{}, false
	}
	return edgeSpec{
		typ: spec.Type, desc: depDesc(d), noCache: spec.UseCache != nil && !*spec.UseCache,
		scope: spec.Scope, scopes: spec.Scopes,
		maxConcurrency: spec.MaxConcurrency, limit: limitOf(spec.MaxConcurrency, spec.Limit),
	}, true
}

func (c *graphCompiler) problem(p Problem) { c.probs = append(c.probs, p) }

// resolve is ResolveType, once per type for the route.
func (c *graphCompiler) resolve(t reflect.Type) Resolution {
	if r, ok := c.res[t]; ok {
		return r
	}
	r := ResolveType(c.ov, c.chain, t)
	c.res[t] = r
	return r
}

// providerScope is the scope a provider declares. An override that declares none
// takes the one of the provider it replaces, so that overriding a lifespan
// dependency in a test keeps it a lifespan dependency.
func (c *graphCompiler) providerScope(p *Provider, t reflect.Type) di.Scope {
	if p.Cfg.Scope != "" || !p.Override {
		return p.Cfg.Scope
	}
	if orig := c.chain.Lookup(t); orig != nil {
		return orig.Cfg.Scope
	}
	return ""
}

// typeUses reports whether a dependency of type t uses OAuth2 scopes apart from
// those of the use itself: it is a security scheme, it has an injected
// SecurityScopes, or something it depends on does (FastAPI: _uses_scopes).
func (c *graphCompiler) typeUses(t reflect.Type) bool {
	switch c.uses[t] {
	case usesYes:
		return true
	case usesNo, usesVisiting:
		// A type that is being visited is part of a cycle, which is reported
		// elsewhere; it does not decide anything here.
		return false
	}
	c.uses[t] = usesVisiting
	r := c.computeUses(t)
	if r {
		c.uses[t] = usesYes
	} else {
		c.uses[t] = usesNo
	}
	return r
}

func (c *graphCompiler) computeUses(t reflect.Type) bool {
	res := c.resolve(t)
	var dep *params.Dependant
	switch res.Kind {
	case ResOverride, ResProvider:
		if res.Prov.Kind == ProvSecurity {
			return true
		}
		dep = res.Prov.Dep
	case ResStruct:
		dep = res.Dep
	}
	if dep == nil {
		return false
	}
	for _, in := range dep.Injects {
		if in.Kind == reflectx.InjectSecurityScopes {
			return true
		}
	}
	for _, ref := range dep.Deps {
		if len(ref.Scopes) > 0 || c.typeUses(ref.Typ) {
			return true
		}
	}
	return false
}

// mergeScopes returns the scopes of a dependency: those of the dependant above
// it, then its own that are not there yet (FastAPI: _get_oauth_scopes). The
// result may share parent and must not be modified.
func mergeScopes(parent, own []string) []string {
	if len(own) == 0 {
		return parent
	}
	out := slices.Clone(parent)
	for _, s := range own {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// scopesKey is the scopes part of a cache key: sorted, without duplicates
// (FastAPI: tuple(sorted(set(scopes)))).
func scopesKey(scopes []string) string {
	if len(scopes) == 0 {
		return ""
	}
	s := slices.Clone(scopes)
	slices.Sort(s)
	return strings.Join(slices.Compact(s), "\x00")
}

// validScope reports whether s is a scope a use site may give.
func validScope(s di.Scope) bool {
	switch s {
	case "", di.ScopeFunction, di.ScopeRequest, di.ScopeLifespan:
		return true
	}
	return false
}

// describeDep names a dependency in messages.
func describeDep(kind NodeKind, t reflect.Type, p *Provider) string {
	switch {
	case kind == NodeStruct:
		return fmt.Sprintf("struct dependency %s", reflectx.TypeString(t))
	case p.Override:
		return fmt.Sprintf("override for %s (%s)", reflectx.TypeString(t), p.Name)
	case kind == NodeValue:
		return fmt.Sprintf("value for %s", reflectx.TypeString(t))
	}
	return p.Describe()
}

// addEdge resolves the use s of a dependency below parent and appends the edge to
// the parent. A use that cannot be resolved adds a problem instead. via names the
// provider whose input holds the field, for messages.
func (c *graphCompiler) addEdge(parent *Node, s edgeSpec, via string) {
	if e := c.edge(parent, s, via); e != nil {
		parent.Edges = append(parent.Edges, e)
	}
}

func (c *graphCompiler) edge(parent *Node, s edgeSpec, via string) *Edge {
	req := Requirer{Route: c.label, Field: s.desc, Via: via}
	t := s.typ
	res := c.resolve(t)
	switch {
	case res.Kind == ResNone:
		c.problem(Problem{Kind: ProbMissing, Typ: t, Req: req, Hints: nearTypes(c.chain, t)})
		return nil
	case res.Err != nil:
		c.problem(Problem{Kind: ProbStruct, Typ: t, Err: res.Err, Req: req})
		return nil
	}
	if i := slices.Index(c.stack, t); i >= 0 {
		c.problem(Problem{
			Kind: ProbCycle, Msg: cycleMessage(c.stack[i:]),
			Req: Requirer{Route: c.label, Field: c.entry},
		})
		return nil
	}

	// What the node is.
	p := res.Prov
	dep := res.Dep
	kind := NodeStruct
	if p != nil {
		dep = p.Dep
		switch p.Kind {
		case ProvValue:
			kind = NodeValue
		case ProvSecurity:
			kind = NodeSecurity
		default:
			kind = NodeFunc
		}
	}
	desc := describeDep(kind, t, p)

	// The scope: the use site's, then the provider's.
	scope := s.scope
	if !validScope(scope) {
		c.problem(Problem{
			Kind: ProbUse, Req: req,
			Msg: fmt.Sprintf("invalid scope %q for %s (want %q, %q or %q)", scope, reflectx.TypeString(t), di.ScopeFunction, di.ScopeRequest, di.ScopeLifespan),
		})
		scope = ""
	}
	if scope == "" && p != nil {
		scope = c.providerScope(p, t)
	}
	cleanup := (p != nil && p.Cleanup) || (p == nil && dep != nil && dep.HasCleanup)
	computed := scope
	if computed == "" && cleanup {
		computed = di.ScopeRequest
	}

	// DependencyScopeError (get_dependant).
	if parent.Kind != NodeRoot {
		if parent.Scope == di.ScopeLifespan && scope != di.ScopeLifespan && kind != NodeValue {
			c.problem(Problem{Kind: ProbScope, Req: req, Msg: lifespanRequires(parent, s.desc)})
		}
		if parent.Cleanup && parent.Computed == di.ScopeRequest && scope == di.ScopeFunction {
			c.problem(Problem{Kind: ProbScope, Req: req, Msg: fmt.Sprintf(
				"the dependency %s has a scope of \"request\", it cannot depend on %s, which has scope \"function\" (FastAPI: DependencyScopeError)",
				parent.Desc, desc)})
		}
	}
	if scope == di.ScopeLifespan && s.noCache {
		c.problem(Problem{Kind: ProbScope, Req: req, Msg: fmt.Sprintf(
			"%s has scope \"lifespan\" and cannot disable the cache (nocache, UseCache(false)) (FastAPI: Depends(scope=\"lifespan\") requires use_cache=True)", desc)})
	}
	if scope == di.ScopeLifespan && s.maxConcurrency > 0 {
		c.problem(Problem{Kind: ProbScope, Req: req, Msg: fmt.Sprintf(
			"%s has scope \"lifespan\" and a max_concurrency on its declaration (%s): a declaration limit of a lifespan dependency is not supported, "+
				"because it is resolved once at Startup. Give the provider ProvideMaxConcurrency (ProvideOption) instead", desc, s.desc)})
	}
	if scope == di.ScopeLifespan && kind == NodeSecurity {
		c.problem(Problem{Kind: ProbScope, Req: req, Msg: fmt.Sprintf(
			"%s reads the request, so a security scheme cannot have scope \"lifespan\" (FastAPI: DependencyScopeError)", desc)})
	}

	// The OAuth2 scopes and the cache key.
	scopes := mergeScopes(parent.Scopes, s.scopes)
	uses := len(s.scopes) > 0 || c.typeUses(t)
	key := NodeKey{Typ: t, Prov: p, Scope: computed}
	if uses {
		key.Scopes = scopesKey(scopes)
	}
	edge := &Edge{
		Ref: s.ref, Desc: s.desc, NoCache: s.noCache, Scope: s.scope, Scopes: s.scopes,
		MaxConcurrency: s.maxConcurrency, Limit: s.limit,
	}
	if s.maxConcurrency > 0 && c.limits != nil {
		edge.Sem = c.limits.For(s.limit, s.maxConcurrency)
	}
	if !s.noCache {
		if n := c.cache[key]; n != nil {
			edge.To = n
			return edge
		}
	}

	var slot int
	if c.shared != nil {
		slot = c.shared.slot(key)
	} else {
		var ok bool
		if slot, ok = c.slots[key]; !ok {
			slot = len(c.slots)
			c.slots[key] = slot
		}
	}
	n := &Node{
		CacheSlot: slot,
		Kind:      kind, Typ: t, Prov: p, Override: p != nil && p.Override, Dep: dep,
		Scope: scope, Computed: computed, Cleanup: cleanup, UseCache: !s.noCache,
		Scopes: scopes, UsesScopes: uses, Key: key, Desc: desc,
	}
	if p != nil {
		n.Concurrent, n.MaxConcurrency = p.Cfg.Concurrent, p.Cfg.MaxConcurrency
		// The limit of the provider; an override that sets none takes the replaced
		// provider's (Override has no options, so today it always does), sharing its
		// semaphore.
		lp, limit := p, p.Cfg.MaxConcurrency
		if limit == 0 && p.Override {
			if orig := c.chain.Lookup(t); orig != nil {
				lp, limit = orig, orig.Cfg.MaxConcurrency
			}
		}
		if limit > 0 && c.limits != nil {
			n.Sem = c.limits.For(lp, limit)
		}
		// An override that does not say takes the replaced provider's Concurrent too.
		if p.Override && !n.Concurrent {
			if orig := c.chain.Lookup(t); orig != nil {
				n.Concurrent = orig.Cfg.Concurrent
			}
		}
	}
	if dep != nil {
		c.expand(n, via)
	}
	n.Index = len(c.nodes)
	c.nodes = append(c.nodes, n)
	if !s.noCache {
		c.cache[key] = n
	}
	edge.To = n
	return edge
}

// expand compiles the sub-dependencies of n, whose input struct is n.dep.
func (c *graphCompiler) expand(n *Node, via string) {
	d := n.Dep
	if err := d.Prepare(); err != nil {
		for _, sub := range params.FlattenErrors(nil, err) {
			c.problem(Problem{
				Kind: ProbInput,
				Msg:  fmt.Sprintf("the input type %s of %s is not valid: %v", params.TypeLabel(d.Typ), n.Desc, sub),
				Req:  Requirer{Route: c.label, Field: c.entry},
			})
		}
	}
	if n.Scope == di.ScopeLifespan {
		c.lifespanParams(n)
	}
	if n.Kind == NodeFunc || n.Kind == NodeSecurity {
		via = n.Desc
	}
	c.stack = append(c.stack, n.Typ)
	for _, ref := range d.Deps {
		c.addEdge(n, refSpec(ref, d), via)
	}
	c.stack = c.stack[:len(c.stack)-1]
}

// lifespanParams reports the parameters of a lifespan dependency that are not
// dependencies: nothing of the request exists at startup (FastAPI: get_dependant
// requires every parameter of a lifespan dependency to be a lifespan dependency).
func (c *graphCompiler) lifespanParams(n *Node) {
	d := n.Dep
	req := Requirer{Route: c.label, Field: c.entry}
	for _, list := range [][]*params.Param{d.Path, d.Query, d.Header, d.Cookie, d.Body} {
		for _, p := range list {
			c.problem(Problem{Kind: ProbScope, Req: req, Msg: lifespanRequires(n, p.Desc)})
		}
	}
	for _, in := range d.Injects {
		c.problem(Problem{Kind: ProbScope, Req: req, Msg: lifespanRequires(n, params.InjectDesc(d, in))})
	}
}

func lifespanRequires(n *Node, field string) string {
	return fmt.Sprintf("lifespan dependency %s requires %s to be a dependency with scope \"lifespan\" (FastAPI: DependencyScopeError)", n.Desc, field)
}

// cycleMessage describes the cycle formed by types, the path from the first
// occurrence of the type that repeats. The chain starts at the type whose name
// sorts first, so that the same cycle entered at different places reads the same
// and is reported once.
func cycleMessage(types []reflect.Type) string {
	start := 0
	for i, t := range types {
		if typeSortKey(t) < typeSortKey(types[start]) {
			start = i
		}
	}
	names := make([]string, 0, len(types)+1)
	for i := range types {
		names = append(names, reflectx.TypeString(types[(start+i)%len(types)]))
	}
	names = append(names, names[0])
	return fmt.Sprintf("dependency cycle: %s (a dependency cannot depend on itself, directly or through other dependencies)", strings.Join(names, " -> "))
}

// typeSortKey orders types for a deterministic message. The import path comes
// first, so that two types with the same package name and type name (different
// import paths) still order the same way every time.
func typeSortKey(t reflect.Type) string {
	base, stars := t, ""
	for base.Kind() == reflect.Pointer {
		base, stars = base.Elem(), stars+"*"
	}
	return base.PkgPath() + "\x00" + stars + t.String()
}
