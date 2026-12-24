package core

import (
	"context"
	"fmt"
	"reflect"
	"slices"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/internal/depgraph"
	"github.com/shibuiwilliam/fastapi-go/internal/params"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// The dependency solver (FastAPI: solve_dependencies, fastapi/dependencies/utils.py).
//
// It walks the compiled graph of the route (internal/depgraph, docs/design/api.md
// §5.2.1) and builds the input struct of the handler. It never resolves a type,
// reads a tag or looks at a scope: all of that was decided when the graph was
// compiled. What it does, per use of a dependency and depth first, as FastAPI does:
//
//  1. solve the sub-dependencies in order (the Dependencies(...) entries first, then
//     the depends / security fields in declaration order);
//  2. bind the dependency's own path, query, header, cookie and body parameters and
//     its injected values, with the errors appended to those of the sub-dependencies
//     (so the 422 detail lists the deepest dependencies first);
//  3. if nothing in the subtree failed validation, produce the value: the cached one
//     if the key is cached, else run the provider (or the Resolve hook of a struct
//     dependency, or the security scheme) and keep the value under the node's key.
//
// Three rules follow FastAPI exactly and are easy to get wrong:
//
//   - A dependency is solved once per use, also when its value is cached: the
//     parameters of a shared dependency are bound, and their errors reported, for
//     every use (Q-02). Visiting each node once would report them once and in a
//     different place of the list.
//   - A dependency whose subtree has validation errors is not run, but its siblings
//     are: the errors of the whole route are collected before the 422 is sent.
//   - An error that a provider (or hook) returns stops the request at once, whatever
//     validation errors were collected before: it is FastAPI's "a dependency raised".
//     A panic is not caught here; it travels to the server-error layer.
//
// The cache is a slice indexed by Node.CacheSlot (one slot per cache key); a `nocache`
// use runs every time and fills the slot only if it is still empty ("if use_cache and
// key not in cache" / "if key not in cache" of utils.py), in the order of the uses.
//
// The solver is sequential unless the route opted in (D-030, Q-03: ParallelDependencies,
// Concurrent). Then the edges that the graph marks as a run (Node.Runs) are resolved by
// one branch each, concurrently (pipeline_parallel.go); everything else, and every
// route that did not opt in, takes the sequential code below. Seams:
//
//   - pipeline_cleanup.go runs the cleanups that hold() collects (see pendingCleanup).
//   - lifespan-scoped nodes are not solved: they have the value that Startup resolved
//     (lifespan_deps.go), which use reads (solver.lifespanValue).
//   - max_concurrency (P3-08) takes the semaphores around the call in run (acquire) and
//     keeps them until the cleanup of a dependency that has one; P6 replaces the call of
//     Sec.Authenticate there.
//   - A branch has a solver of its own (errs, stack, cleanups, holds and the context are
//     per-branch state, merged in edge order afterwards) and shares the cache, whose
//     cells are guarded and whose first user is decided by the order of the edges.

// pendingCleanup is the teardown of a dependency that ran, waiting for the cleanup
// phase of the request.
//
// The solver pushes in the order the dependencies were resolved, so running the list
// backwards is the LIFO order that FastAPI's exit stacks give. node.Computed says when
// the cleanup runs (function: before the response is written; request: after). The
// cleanup phase is pipeline_cleanup.go.
type pendingCleanup struct {
	fn   di.Cleanup
	node *depgraph.Node
	// ref is set, with fn nil, only while the branches of a parallel run are being solved:
	// the place at which the cleanups of a shared dependency go if this is the first use
	// of it in edge order (pipeline_parallel.go). It never reaches the cleanup phase.
	ref *parCell
}

// solver is the state of one request's solve.
type solver struct {
	ctx context.Context
	// req is what the parameters are bound from, and conn what a security scheme is
	// given: the *Request of an HTTP route (both), or the *WebSocket of a WebSocket
	// route (req is then its wsParams adapter). Both are nil at startup.
	req  params.Request
	conn HTTPConnection
	body *params.RequestBody
	// opts are the route-level binder options (EmbedBody, LenientContentType).
	opts params.BindOptions
	// inj are the injected values every dependency gets; Scopes is set per node.
	inj params.InjectValues
	// cache holds the value of a cache key, by Node.CacheSlot.
	cache []cacheCell
	// errs are the validation errors of the whole tree, in FastAPI's order.
	errs []schema.ErrorDetail
	// cleanups are the teardowns held so far (see pendingCleanup); solve hands them to
	// the request's injectValues when it is done. (The solver does not point at the
	// injectValues: it is recursive, so escape analysis would move the request's
	// state to the heap.)
	cleanups []pendingCleanup
	// stack holds the values of the sub-dependencies of the nodes being solved: a
	// node reserves one entry per edge. An invalid value is one that is not stored in
	// a field (a Dependencies entry, a dependency that failed validation).
	stack []reflect.Value
	// life is what Startup resolved for the lifespan-scoped dependencies; nil when the
	// lifespan is not running.
	life *lifespanValues
	// gen is the generation of the overrides the graph was compiled with.
	gen uint64
	// holds are the semaphores this request keeps until its cleanups ran (see acquire).
	holds []*depgraph.Semaphore
	// pc is the cache of a route that has runs of parallel branches, in place of cache;
	// branch says that this solver is the one of a branch of such a run.
	pc     *parCache
	branch bool
	// sess is set when the solver works for an ExtSession (export_ext.go): the cache pc is
	// the session's, the cleanups and holds go to the session as soon as a dependency has
	// run (run), and skipRoot says that the root's own arguments are the caller's.
	sess     *ExtSession
	skipRoot bool
	// into, when valid, is the input struct that the root binds into instead of a new one
	// (ExtSession.SolveInto).
	into reflect.Value
}

// cacheCell is the cache entry of one key.
type cacheCell struct {
	filled bool
	val    reflect.Value
}

// solve builds the input struct of the request from the graph g (see the table
// above). The contract of buildInput applies: an error is one of the failures of
// params.BindInput or an error of a provider, and stops the request; Errs are the
// 422 details of the whole tree; In is meaningful only when Errs is empty.
func (p *routePlan) solve(ctx context.Context, pg *planGraph, req *Request, iv *injectValues) (params.BindResult, error) {
	g := pg.g
	// The body is read once, before any dependency runs (FastAPI order), so a body that
	// cannot be read or parsed answers before anything else is looked at.
	body, err := params.ReadBody(req, g.Media, g.Lenient)
	if err != nil {
		return params.BindResult{}, err
	}
	s := solver{ctx: ctx, req: req, conn: req, body: body, opts: g.BindOptions(), life: p.app.lifespan.deps.Load(), gen: pg.gen}
	// params takes the injected values as any: a nil pointer must stay a nil
	// interface so that the field keeps its zero value.
	s.inj.Request = req
	return p.solveWith(&s, pg, iv)
}

// solveWith is the rest of solve, for the solver s that has its connection, body and
// injected connection values set (an HTTP route: solve; a WebSocket route:
// solveWebSocket).
func (p *routePlan) solveWith(s *solver, pg *planGraph, iv *injectValues) (params.BindResult, error) {
	g := pg.g
	if iv.response != nil {
		s.inj.Response = iv.response
	}
	if iv.bg != nil {
		s.inj.Background = iv.bg
	}
	// The stack never holds more than the edges of the graph, whatever the shape; one
	// allocation, none for a graph without edges.
	if pg.edges > 0 {
		s.stack = make([]reflect.Value, 0, pg.edges)
	}
	switch {
	case g.HasRuns:
		s.pc = newParCache(g.CacheSlots)
	case g.CacheSlots > 0:
		s.cache = make([]cacheCell, g.CacheSlots)
	}
	// The dependencies that ran have their teardown, whether the request goes on or
	// not: a validation error, a failing dependency and a panic of a later dependency
	// are all requests that need the cleanups of the earlier ones (FastAPI unwinds the
	// exit stack of the dependencies that had run). The deferred assignment also holds
	// them when a provider panics.
	defer func() {
		iv.cleanups = s.cleanups
		if s.pc != nil {
			// The contexts of the parallel branches end after everything else was cleaned up
			// (the cleanups run last to first, so this one goes first).
			if c := s.pc.cancelAll(); c != nil {
				iv.cleanups = append([]pendingCleanup{{fn: c}}, s.cleanups...)
			}
		}
	}()
	in, _, err := s.solveInput(g.Root)
	if err != nil {
		return params.BindResult{}, err
	}
	return params.BindResult{In: in, Errs: s.errs, Body: s.body}, nil
}

// solveInput is solve_dependencies for the node n: its sub-dependencies, then its
// own parameters. in is the input struct (invalid for a node without one: a fixed
// value or a security scheme); ok is false when anything in the subtree failed
// validation, in which case the errors are in s.errs.
func (s *solver) solveInput(n *depgraph.Node) (in reflect.Value, ok bool, err error) {
	mark := len(s.errs)
	base := len(s.stack)
	defer func() { s.stack = s.stack[:base] }()
	ri := 0
	for i := 0; i < len(n.Edges); {
		if ri < len(n.Runs) && n.Runs[ri].Lo == i {
			// Edges i..Hi resolved by concurrent branches; their values go on the stack in
			// edge order, their errors onto errs in edge order.
			r := n.Runs[ri]
			ri++
			if err := s.useRun(n, r); err != nil {
				return reflect.Value{}, false, err
			}
			i = r.Hi
			continue
		}
		v, err := s.use(n.Edges[i])
		if err != nil {
			return reflect.Value{}, false, err
		}
		s.stack = append(s.stack, v)
		i++
	}
	if n.Dep == nil {
		return reflect.Value{}, len(s.errs) == mark, nil
	}
	o := s.opts
	inj := s.inj
	if injectsScopes(n.Dep) {
		// n.Scopes is shared by every request (it belongs to the graph); a provider may
		// append to, sort or write into what it gets, so it gets a copy.
		inj.Scopes = di.SecurityScopes{Scopes: slices.Clone(n.Scopes)}
	}
	o.Inject = &inj
	if s.skipRoot && n.Kind == depgraph.NodeRoot {
		o.SkipArgs = true
	}
	var res params.BindResult
	if s.into.IsValid() && n.Kind == depgraph.NodeRoot {
		res = params.BindInputInto(s.req, n.Dep, s.body, o, s.into)
	} else {
		res = params.BindInputWith(s.req, n.Dep, s.body, o)
	}
	s.errs = append(s.errs, res.Errs...)
	if len(s.errs) != mark {
		return res.In, false, nil
	}
	for i, e := range n.Edges {
		// A Dependencies entry has no field; a nil value (a provider of an interface
		// type that returned nil) leaves the field at its zero value.
		if v := s.stack[base+i]; e.Ref != nil && v.IsValid() {
			e.Ref.Set(res.In, v)
		}
	}
	return res.In, true, nil
}

// use solves one use of a dependency (one edge) and returns its value, which is
// invalid when the dependency is not run because its subtree failed validation, and
// for a nil value.
func (s *solver) use(e *depgraph.Edge) (reflect.Value, error) {
	n := e.To
	if n.Scope == di.ScopeLifespan {
		// Resolved at Startup and shared by every request: nothing to bind (a lifespan
		// dependency has no parameters) and nothing to run.
		return s.lifespanValue(n)
	}
	var cell *cacheCell
	if n.CacheSlot >= 0 {
		if s.pc != nil {
			return s.usePar(e, n)
		}
		cell = &s.cache[n.CacheSlot]
		// A filled cell means the same key already ran without a single validation
		// error in its subtree, and the request has not changed since, so binding it
		// again could only find the same (no) errors: FastAPI re-reports the errors of a
		// shared dependency for every use (Q-02), but it can only do so while the
		// dependency has errors, and then the cell is empty. Skipping the re-bind of a
		// cache hit costs nothing observable and saves an input struct per hit.
		if n.UseCache && cell.filled {
			return cell.val, nil
		}
	}
	in, ok, err := s.solveInput(n)
	if err != nil || !ok {
		return reflect.Value{}, err
	}
	v, err := s.run(e, n, in)
	if err != nil {
		return reflect.Value{}, err
	}
	if cell != nil && !cell.filled {
		cell.filled, cell.val = true, v
	}
	return v, nil
}

// run produces the value of the node n, used through the edge e (nil at startup), whose
// input struct is in. A node with a max_concurrency limit runs under its semaphores.
func (s *solver) run(e *depgraph.Edge, n *depgraph.Node, in reflect.Value) (reflect.Value, error) {
	if s.sess != nil {
		return s.runForSession(e, n, in)
	}
	return s.runUnit(e, n, in)
}

// runUnit is run without the bookkeeping of an ExtSession.
func (s *solver) runUnit(e *depgraph.Edge, n *depgraph.Node, in reflect.Value) (reflect.Value, error) {
	var edgeSem *depgraph.Semaphore
	if e != nil {
		edgeSem = e.Sem
	}
	if edgeSem == nil && n.Sem == nil {
		return s.runNode(n, in)
	}
	return s.runLimited(edgeSem, n, in)
}

// runNode produces the value of the node n whose input struct is in.
func (s *solver) runNode(n *depgraph.Node, in reflect.Value) (reflect.Value, error) {
	switch n.Kind {
	case depgraph.NodeValue:
		return valueOf(n.Prov.Value), nil
	case depgraph.NodeFunc:
		var arg any
		if in.IsValid() {
			arg = in.Addr().Interface()
		} else {
			arg = n.Prov.NewIn() // the analysis of In failed; Build reports it
		}
		v, cleanup, err := n.Prov.Call(s.ctx, arg)
		if err != nil {
			return reflect.Value{}, err
		}
		s.hold(cleanup, n)
		return valueOf(v), nil
	case depgraph.NodeSecurity:
		// P6 connects the schemes; the call is made here. The scheme gets the
		// request as its HTTPConnection (docs/design/api.md §5.4).
		v, err := n.Prov.Sec.Authenticate(s.ctx, s.conn)
		if err != nil {
			return reflect.Value{}, err
		}
		return valueOf(v), nil
	case depgraph.NodeStruct:
		ptr := in.Addr()
		if n.Dep.HasResolve {
			if err := ptr.Interface().(di.ResolveHook).Resolve(s.ctx); err != nil {
				return reflect.Value{}, err
			}
		}
		if n.Dep.HasCleanup {
			s.hold(ptr.Interface().(di.CleanupHook).Cleanup, n)
		}
		if n.Typ.Kind() == reflect.Pointer {
			return ptr, nil
		}
		return in, nil
	}
	return reflect.Value{}, fmt.Errorf("fastapi: %s: cannot be resolved (node kind %s)", n.Desc, n.Kind)
}

// injectsScopes reports whether the input struct d has a SecurityScopes field.
func injectsScopes(d *params.Dependant) bool {
	for _, in := range d.Injects {
		if in.Kind == reflectx.InjectSecurityScopes {
			return true
		}
	}
	return false
}

// hold keeps the teardown of a dependency that ran (see pendingCleanup).
func (s *solver) hold(fn di.Cleanup, n *depgraph.Node) {
	if fn != nil {
		s.cleanups = append(s.cleanups, pendingCleanup{fn: fn, node: n})
	}
}

// valueOf boxes the value of a provider for reflect.Value.Set; nil (an interface
// result that is nil) is the invalid Value, which leaves the field at zero.
func valueOf(v any) reflect.Value {
	if v == nil {
		return reflect.Value{}
	}
	return reflect.ValueOf(v)
}
