package core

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
// resolveType says what supplies the type (an override, a provider on the include
// path, or the struct itself), and the supplier's own input struct is analysed in
// turn.
//
// The graph of a route is compiled by App.compileGraph and is immutable. Build
// compiles every route's graph to check it (the result is thrown away); the request
// path compiles its own for the route plan, and again when the overrides change
// (overrideStore.generation). The solver (P3-03) walks the graph: it never resolves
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

// nodeKind says what supplies the value of a node.
type nodeKind uint8

const (
	// nodeRoot is the route itself: its input struct and its Dependencies.
	nodeRoot nodeKind = iota + 1
	// nodeFunc is a provider function (Provide, ProvideWithCleanup) or an override.
	nodeFunc
	// nodeValue is a fixed value (ProvideValue, OverrideValue).
	nodeValue
	// nodeSecurity is a security scheme (ProvideSecurity).
	nodeSecurity
	// nodeStruct is a struct dependency.
	nodeStruct
)

func (k nodeKind) String() string {
	switch k {
	case nodeRoot:
		return "root"
	case nodeFunc:
		return "func"
	case nodeValue:
		return "value"
	case nodeSecurity:
		return "security"
	case nodeStruct:
		return "struct"
	}
	return fmt.Sprintf("nodeKind(%d)", k)
}

// nodeKey is the cache key of a node (FastAPI: DependencyCacheKey, the tuple
// (call, scopes, computed scope)).
//
// FastAPI keys by the function, which is the provider; here the type stands for it
// within one route, but two routes can resolve the same type to different
// providers (one per router), so the key carries the provider record too. A
// lifespan dependency is therefore shared across routes by key alone: the same
// key is the same provider with the same scopes.
type nodeKey struct {
	// typ is the dependency type.
	typ reflect.Type
	// prov is the provider or override that supplies the type; nil for a struct
	// dependency and the root.
	prov *provider
	// scopes are the OAuth2 scopes, sorted and deduplicated, joined by a NUL byte;
	// empty unless the node uses scopes.
	scopes string
	// scope is the computed scope.
	scope di.Scope
}

// fieldKey identifies the declaration of a depends or security field: the input
// struct and the Go field name. A `max_concurrency=N` tag limits per declaration.
type fieldKey struct {
	typ    reflect.Type
	goName string
}

// depNode is a dependency of a route (FastAPI: Dependant). It is immutable.
type depNode struct {
	kind nodeKind
	// typ is the dependency type, the key a field asks for. For the root it is the
	// input struct type, nil for a route without an analysable input.
	typ reflect.Type
	// prov is the provider or override of a nodeFunc, nodeValue or nodeSecurity
	// node; nil for a struct dependency and the root.
	prov *provider
	// override is true when prov is an override.
	override bool
	// dep is the analysis of the input struct: the provider's In, the struct
	// dependency itself or the handler's In. Nil for a value, a security scheme and
	// a provider whose In failed analysis (reported separately).
	dep *params.Dependant
	// edges are the sub-dependencies in resolution order. For the root, the
	// Dependencies(...) entries come first (outermost level first), then the fields
	// of the input struct in declaration order.
	edges []*depEdge
	// index is the position of the node in depGraph.nodes (dependencies before the
	// nodes that need them); -1 for the root.
	index int

	// scope is the declared scope: the use site's (the tag or DepScope), else the
	// provider's ProvideScope (an override inherits the one of the provider it
	// replaces); empty if none was declared. computed is scope or, for a dependency
	// with teardown, request (FastAPI: _get_computed_scope).
	scope, computed di.Scope
	// cleanup: the node has teardown (ProvideWithCleanup, a CleanupHook).
	cleanup bool
	// useCache is false for a `nocache` use (FastAPI: use_cache=False): the node runs
	// every time and keeps its value only if the key is free.
	useCache bool
	// scopes are the OAuth2 scopes the node was requested with, those of every
	// dependant above it first (FastAPI: _get_oauth_scopes). It is the value of an
	// injected SecurityScopes. usesScopes says whether they matter: the node, or
	// something under it, reads them or is a security scheme (FastAPI: _uses_scopes).
	scopes     []string
	usesScopes bool
	// key is the cache key.
	key nodeKey
	// cacheSlot is the dense index of key in the graph (0 .. depGraph.cacheSlots-1),
	// the same for every node that has the same key (a cached node and the nocache
	// nodes of the key), so that the solver keeps its per-request cache in a slice.
	// -1 for the root.
	cacheSlot int
	// concurrent: the provider asked to be resolved in parallel with its siblings
	// (Concurrent); maxConcurrency is the provider's MaxConcurrency, 0 for none.
	concurrent     bool
	maxConcurrency int
	// desc names the node in messages: `provider for *sql.DB (openDB)`.
	desc string
}

// depEdge is one use of a dependency: a depends or security field of an input
// struct, or an entry of Dependencies(...).
type depEdge struct {
	to *depNode
	// ref is the field the value goes to; nil for a Dependencies entry, whose value
	// is discarded (FastAPI: a parameterless dependency).
	ref *params.DepRef
	// desc names the use in messages: `GetItemIn.DB (depends "")` or
	// `Dependencies(Dep[*sql.DB])`.
	desc string
	// noCache: the use is `nocache` / UseCache(false).
	noCache bool
	// scope is the scope given at this use, "" if none.
	scope di.Scope
	// scopes are the OAuth2 scopes of this use alone (a security tag or Security[T]).
	scopes []string
	// maxConcurrency is the `max_concurrency=N` of a tag, 0 if none; limit
	// identifies the declaration it belongs to (one semaphore per declaration).
	maxConcurrency int
	limit          fieldKey
}

// depGraph is the compiled dependency graph of one route.
//
// Solving (P3-03). The body is read once, with readBody(req, g.media, g.lenient),
// and passed to every dependant. FastAPI solves the dependencies per use: it
// recurses into each sub-dependant, in declaration order (the Dependencies entries
// first), and for a dependant whose cache key is already filled it still binds the
// parameters of the dependant and reports their validation errors, once for every
// use, before it takes the cached value (solve_dependencies, utils.py). So the
// solver must walk the edges, depth first, once per use, and bind node.dep with
// params.BindInputWith at every use; it must not run the nodes of g.nodes once each,
// which would report a parameter error of a shared dependency only once and in a
// different place of the 422 list.
//
// The cache is a slice of g.cacheSlots entries indexed by depNode.cacheSlot. A
// cached node reads its slot and, if it is empty, runs and fills it. A nocache
// node of the same key always runs, and fills the slot only if it is still empty
// (FastAPI: "if use_cache and key not in cache"). Which node of a key meets the
// empty slot first is decided by the order of the uses (the depth-first order of
// the edges), not by the node's index in g.nodes, so a solver that resolves
// siblings concurrently (Concurrent) must treat the slot as one guarded cell and
// take the order of the uses from the edges.
//
// The resolution of a type, the scopes and the cache keys are all decided here.
type depGraph struct {
	// root is the route's own node; its edges are what the handler needs.
	root *depNode
	// nodes are the other nodes, each once, dependencies before dependents. A
	// nocache use is a node of its own. nodes is a list for walking the whole graph
	// (collecting lifespan nodes, the OpenAPI document, checks); it is not the
	// execution plan, see "Solving" below.
	nodes []*depNode
	// cacheSlots is the number of distinct cache keys (the length of the solver's
	// per-request cache); see depNode.cacheSlot.
	cacheSlots int
	// params are the path, query, header and cookie parameters of the whole route
	// (FastAPI: get_flat_dependant), param models replaced by their members; the
	// body list is the body, form and file parameters as the dependants declare them.
	// A dependency that appears twice with the same key counts once.
	params params.FlatParams
	// embedBody is the route's embed_body_fields (FastAPI: _should_embed_body_fields
	// over the body parameters of every dependant); pass it as params.BindOptions.EmbedBody.
	embedBody bool
	// media is the body the route reads (FastAPI: _get_body_field over every
	// dependant): the body is read once for the whole route.
	media params.BodyMedia
	// lenient is strict_content_type=False for the route.
	lenient bool
	// parallel is the effective ParallelDependencies option of the route.
	parallel bool
}

// bindOptions returns the route-level options of the request binder; the injected
// values are the caller's.
func (g *depGraph) bindOptions() params.BindOptions {
	return params.BindOptions{LenientContentType: g.lenient, EmbedBody: g.embedBody}
}

// walk visits the root and then every node once, depth first, in the order of the
// edges, a node before what it depends on (the order FastAPI's get_flat_dependant
// visits the dependants).
func (g *depGraph) walk(visit func(n *depNode)) {
	seen := make(map[*depNode]bool, len(g.nodes)+1)
	var rec func(n *depNode)
	rec = func(n *depNode) {
		if seen[n] {
			return
		}
		seen[n] = true
		visit(n)
		for _, e := range n.edges {
			rec(e.to)
		}
	}
	rec(g.root)
}

// ---- problems --------------------------------------------------------------

// probKind classifies the problems the compile finds.
type probKind uint8

const (
	// probMissing: nothing supplies a dependency type.
	probMissing probKind = iota + 1
	// probStruct: a struct dependency whose own definition is wrong.
	probStruct
	// probCycle: the dependencies depend on themselves.
	probCycle
	// probScope: a DependencyScopeError.
	probScope
	// probInput: the input struct of a dependency cannot be compiled by the binder.
	probInput
	// probUse: an invalid use of a dependency (a zero Dependency, a bad scope).
	probUse
)

// depProblem is one definition error of a dependency graph. The same problem is
// found by every route that reaches it; the checker reports each once with the
// routes that need it (finding).
type depProblem struct {
	kind probKind
	// typ is the dependency type of probMissing and probStruct.
	typ reflect.Type
	// err is the analysis error of probStruct.
	err error
	// msg is the text of the other kinds, without the "fastapi: " prefix.
	msg string
	req requirer
	// hints are the registered types that look like a missing one.
	hints []reflect.Type
}

// ---- the compile -------------------------------------------------------------

// graphCompiler compiles the graph of one route.
type graphCompiler struct {
	ov    *overrideStore
	chain providerChain
	label string

	probs []depProblem
	cache map[nodeKey]*depNode
	slots map[nodeKey]int
	nodes []*depNode
	// stack holds the dependency types of the path being expanded, to find cycles.
	stack []reflect.Type
	// entry is the use at the root that is being expanded, the requirer of a cycle.
	entry string
	res   map[reflect.Type]resolution
	uses  map[reflect.Type]usesState
}

type usesState uint8

const (
	usesUnknown usesState = iota
	usesVisiting
	usesNo
	usesYes
)

// chainOfRoute returns the registries that rr sees, innermost first.
func (a *App) chainOfRoute(rr *resolvedRoute) providerChain {
	if rr.routers != nil {
		return a.providerChainOfStack(rr.routers)
	}
	return a.providerChainOf(rr.entry)
}

// compileGraph compiles the dependency graph of rr against the overrides of the
// App as they are now. The Build check calls it for every route to report the
// definition errors; the request path calls it for its own resolvedRoute when it
// plans the route, and again when overrideStore.generation has changed.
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
//     analysis (resolveAs reported that; Build fails).
func (a *App) compileGraph(rr *resolvedRoute) (*depGraph, []depProblem) {
	e := rr.entry
	if e == nil || e.kind == routeRaw {
		return nil, nil
	}
	c := &graphCompiler{
		ov:    &a.overrides,
		chain: a.chainOfRoute(rr),
		label: e.label(),
		cache: map[nodeKey]*depNode{},
		slots: map[nodeKey]int{},
		res:   map[reflect.Type]resolution{},
		uses:  map[reflect.Type]usesState{},
	}
	root := &depNode{
		kind: nodeRoot, dep: rr.dep, index: -1, cacheSlot: -1, useCache: true,
		// The handler is function scoped (FastAPI: get_dependant(scope="function")).
		scope: di.ScopeFunction, computed: di.ScopeFunction,
		desc: "the handler of " + c.label,
	}
	if rr.dep != nil {
		root.typ = rr.dep.Typ
	}
	// Dependencies(...) of every level, outermost first, before the parameters
	// (FastAPI: get_parameterless_sub_dependant inserted at index 0).
	for _, d := range rr.common.dependencies {
		c.entry = depDesc(d)
		if ed, ok := c.dependencySpec(d); ok {
			c.addEdge(root, ed, "")
		}
	}
	if rr.dep != nil {
		for _, ref := range rr.dep.Deps {
			c.entry = ref.Desc
			c.addEdge(root, refSpec(ref, rr.dep), "")
		}
	}
	if len(c.probs) > 0 {
		return nil, c.probs
	}
	if e.inType != nil && rr.dep == nil {
		return nil, nil
	}
	g := &depGraph{
		root:       root,
		nodes:      c.nodes,
		cacheSlots: len(c.slots),
		lenient:    rr.common.strictContentType != nil && !*rr.common.strictContentType,
		parallel:   rr.common.parallelDependencies != nil && *rr.common.parallelDependencies,
	}
	g.flatten()
	return g, nil
}

// flatten computes the parameters of the whole route (get_flat_dependant,
// _get_flat_body_params and the embed decision).
func (g *depGraph) flatten() {
	var body []*params.Param
	seenNode := make(map[*depNode]bool, len(g.nodes)+1)
	seenKey := make(map[nodeKey]bool, len(g.nodes)+1)
	var rec func(n *depNode)
	rec = func(n *depNode) {
		if seenNode[n] {
			return
		}
		seenNode[n] = true
		if n.dep != nil {
			body = append(body, n.dep.Body...)
			// FastAPI's get_flat_params skips a dependant whose cache key it has
			// already taken the parameters of, and what it depends on.
			if n.kind == nodeRoot || !seenKey[n.key] {
				if n.kind != nodeRoot {
					seenKey[n.key] = true
				}
				f := n.dep.Flat()
				g.params.Path = append(g.params.Path, f.Path...)
				g.params.Query = append(g.params.Query, f.Query...)
				g.params.Header = append(g.params.Header, f.Header...)
				g.params.Cookie = append(g.params.Cookie, f.Cookie...)
			}
		}
		for _, e := range n.edges {
			rec(e.to)
		}
	}
	rec(g.root)
	g.params.Body = body
	g.media = params.BodyMediaOf(body)
	g.embedBody = params.ShouldEmbedBody(body)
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
	limit          fieldKey
}

func refSpec(ref *params.DepRef, owner *params.Dependant) edgeSpec {
	return edgeSpec{
		typ: ref.Typ, ref: ref, desc: ref.Desc, noCache: ref.Opts.NoCache,
		scope: di.Scope(ref.Opts.Scope.String()), scopes: ref.Scopes,
		maxConcurrency: ref.Opts.MaxConcurrency, limit: fieldKey{owner.Typ, ref.GoName},
	}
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
		c.problem(depProblem{
			kind: probUse, msg: "Dependencies got a zero Dependency: create it with Dep[T]() or Security[T](scopes...)",
			req: requirer{route: c.label, field: depDesc(d)},
		})
		return edgeSpec{}, false
	}
	return edgeSpec{
		typ: spec.Type, desc: depDesc(d), noCache: spec.UseCache != nil && !*spec.UseCache,
		scope: spec.Scope, scopes: spec.Scopes,
	}, true
}

func (c *graphCompiler) problem(p depProblem) { c.probs = append(c.probs, p) }

// resolve is resolveType, once per type for the route.
func (c *graphCompiler) resolve(t reflect.Type) resolution {
	if r, ok := c.res[t]; ok {
		return r
	}
	r := resolveType(c.ov, c.chain, t)
	c.res[t] = r
	return r
}

// providerScope is the scope a provider declares. An override that declares none
// takes the one of the provider it replaces, so that overriding a lifespan
// dependency in a test keeps it a lifespan dependency.
func (c *graphCompiler) providerScope(p *provider, t reflect.Type) di.Scope {
	if p.cfg.Scope != "" || !p.override {
		return p.cfg.Scope
	}
	if orig := c.chain.lookup(t); orig != nil {
		return orig.cfg.Scope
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
	switch res.kind {
	case resOverride, resProvider:
		if res.prov.kind == provSecurity {
			return true
		}
		dep = res.prov.dep
	case resStruct:
		dep = res.dep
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
func describeDep(kind nodeKind, t reflect.Type, p *provider) string {
	switch {
	case kind == nodeStruct:
		return fmt.Sprintf("struct dependency %s", reflectx.TypeString(t))
	case p.override:
		return fmt.Sprintf("override for %s (%s)", reflectx.TypeString(t), p.name)
	case kind == nodeValue:
		return fmt.Sprintf("value for %s", reflectx.TypeString(t))
	}
	return p.describe()
}

// addEdge resolves the use s of a dependency below parent and appends the edge to
// the parent. A use that cannot be resolved adds a problem instead. via names the
// provider whose input holds the field, for messages.
func (c *graphCompiler) addEdge(parent *depNode, s edgeSpec, via string) {
	if e := c.edge(parent, s, via); e != nil {
		parent.edges = append(parent.edges, e)
	}
}

func (c *graphCompiler) edge(parent *depNode, s edgeSpec, via string) *depEdge {
	req := requirer{route: c.label, field: s.desc, via: via}
	t := s.typ
	res := c.resolve(t)
	switch {
	case res.kind == resNone:
		c.problem(depProblem{kind: probMissing, typ: t, req: req, hints: nearTypes(c.chain, t)})
		return nil
	case res.err != nil:
		c.problem(depProblem{kind: probStruct, typ: t, err: res.err, req: req})
		return nil
	}
	if i := slices.Index(c.stack, t); i >= 0 {
		c.problem(depProblem{
			kind: probCycle, msg: cycleMessage(c.stack[i:]),
			req: requirer{route: c.label, field: c.entry},
		})
		return nil
	}

	// What the node is.
	p := res.prov
	dep := res.dep
	kind := nodeStruct
	if p != nil {
		dep = p.dep
		switch p.kind {
		case provValue:
			kind = nodeValue
		case provSecurity:
			kind = nodeSecurity
		default:
			kind = nodeFunc
		}
	}
	desc := describeDep(kind, t, p)

	// The scope: the use site's, then the provider's.
	scope := s.scope
	if !validScope(scope) {
		c.problem(depProblem{
			kind: probUse, req: req,
			msg: fmt.Sprintf("invalid scope %q for %s (want %q, %q or %q)", scope, reflectx.TypeString(t), di.ScopeFunction, di.ScopeRequest, di.ScopeLifespan),
		})
		scope = ""
	}
	if scope == "" && p != nil {
		scope = c.providerScope(p, t)
	}
	cleanup := (p != nil && p.cleanup) || (p == nil && dep != nil && dep.HasCleanup)
	computed := scope
	if computed == "" && cleanup {
		computed = di.ScopeRequest
	}

	// DependencyScopeError (get_dependant).
	if parent.kind != nodeRoot {
		if parent.scope == di.ScopeLifespan && scope != di.ScopeLifespan && kind != nodeValue {
			c.problem(depProblem{kind: probScope, req: req, msg: lifespanRequires(parent, s.desc)})
		}
		if parent.cleanup && parent.computed == di.ScopeRequest && scope == di.ScopeFunction {
			c.problem(depProblem{kind: probScope, req: req, msg: fmt.Sprintf(
				"the dependency %s has a scope of \"request\", it cannot depend on %s, which has scope \"function\" (FastAPI: DependencyScopeError)",
				parent.desc, desc)})
		}
	}
	if scope == di.ScopeLifespan && s.noCache {
		c.problem(depProblem{kind: probScope, req: req, msg: fmt.Sprintf(
			"%s has scope \"lifespan\" and cannot disable the cache (nocache, UseCache(false)) (FastAPI: Depends(scope=\"lifespan\") requires use_cache=True)", desc)})
	}
	if scope == di.ScopeLifespan && kind == nodeSecurity {
		c.problem(depProblem{kind: probScope, req: req, msg: fmt.Sprintf(
			"%s reads the request, so a security scheme cannot have scope \"lifespan\" (FastAPI: DependencyScopeError)", desc)})
	}

	// The OAuth2 scopes and the cache key.
	scopes := mergeScopes(parent.scopes, s.scopes)
	uses := len(s.scopes) > 0 || c.typeUses(t)
	key := nodeKey{typ: t, prov: p, scope: computed}
	if uses {
		key.scopes = scopesKey(scopes)
	}
	edge := &depEdge{
		ref: s.ref, desc: s.desc, noCache: s.noCache, scope: s.scope, scopes: s.scopes,
		maxConcurrency: s.maxConcurrency, limit: s.limit,
	}
	if !s.noCache {
		if n := c.cache[key]; n != nil {
			edge.to = n
			return edge
		}
	}

	slot, ok := c.slots[key]
	if !ok {
		slot = len(c.slots)
		c.slots[key] = slot
	}
	n := &depNode{
		cacheSlot: slot,
		kind:      kind, typ: t, prov: p, override: p != nil && p.override, dep: dep,
		scope: scope, computed: computed, cleanup: cleanup, useCache: !s.noCache,
		scopes: scopes, usesScopes: uses, key: key, desc: desc,
	}
	if p != nil {
		n.concurrent, n.maxConcurrency = p.cfg.Concurrent, p.cfg.MaxConcurrency
	}
	if dep != nil {
		c.expand(n, via)
	}
	n.index = len(c.nodes)
	c.nodes = append(c.nodes, n)
	if !s.noCache {
		c.cache[key] = n
	}
	edge.to = n
	return edge
}

// expand compiles the sub-dependencies of n, whose input struct is n.dep.
func (c *graphCompiler) expand(n *depNode, via string) {
	d := n.dep
	if err := d.Prepare(); err != nil {
		for _, sub := range params.FlattenErrors(nil, err) {
			c.problem(depProblem{
				kind: probInput,
				msg:  fmt.Sprintf("the input type %s of %s is not valid: %v", params.TypeLabel(d.Typ), n.desc, sub),
				req:  requirer{route: c.label, field: c.entry},
			})
		}
	}
	if n.scope == di.ScopeLifespan {
		c.lifespanParams(n)
	}
	if n.kind == nodeFunc || n.kind == nodeSecurity {
		via = n.desc
	}
	c.stack = append(c.stack, n.typ)
	for _, ref := range d.Deps {
		c.addEdge(n, refSpec(ref, d), via)
	}
	c.stack = c.stack[:len(c.stack)-1]
}

// lifespanParams reports the parameters of a lifespan dependency that are not
// dependencies: nothing of the request exists at startup (FastAPI: get_dependant
// requires every parameter of a lifespan dependency to be a lifespan dependency).
func (c *graphCompiler) lifespanParams(n *depNode) {
	d := n.dep
	req := requirer{route: c.label, field: c.entry}
	for _, list := range [][]*params.Param{d.Path, d.Query, d.Header, d.Cookie, d.Body} {
		for _, p := range list {
			c.problem(depProblem{kind: probScope, req: req, msg: lifespanRequires(n, p.Desc)})
		}
	}
	for _, in := range d.Injects {
		c.problem(depProblem{kind: probScope, req: req, msg: lifespanRequires(n, injectDesc(d, in))})
	}
}

func lifespanRequires(n *depNode, field string) string {
	return fmt.Sprintf("lifespan dependency %s requires %s to be a dependency with scope \"lifespan\" (FastAPI: DependencyScopeError)", n.desc, field)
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
