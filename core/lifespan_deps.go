package core

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"runtime/debug"
	"sync"
	"sync/atomic"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/internal/depgraph"
	"github.com/shibuiwilliam/fastapi-go/internal/exitstack"
)

// Lifespan-scoped dependencies (FastAPI: Depends(scope="lifespan"),
// APIRouter._lifespan_dependencies in fastapi/routing.py and the lifespan branch of
// solve_dependencies in fastapi/dependencies/utils.py; docs/design/api.md §5.2.4).
//
// Startup resolves them before the functions of the lifespan chain run, and Shutdown cleans
// them up after the chain's shutdown functions, so a lifespan function may rely on them
// being started and a shutdown function on their still being there (FastAPI merges the
// lifespans as `_merge_lifespan_context(self.router._lifespan_dependencies,
// self.router.lifespan_context)`: the dependencies are the outermost context manager).
//
// What is resolved. FastAPI collects the dependency roots of the whole router tree
// (_iter_dependency_roots: the App's routes and the routes of every included router, not the
// mounted sub-applications and not the webhooks) and solves them with request=None: a
// dependency whose scope is "lifespan" runs and is cached under its cache key, any other
// dependency is skipped, but its children are still solved ("Its children may need
// startup"). The same here, on the compiled graphs: every route's graph is compiled
// against the overrides as they are now, which is how an Override that was set before
// Startup applies, and every node whose scope is lifespan is collected, once per cache key
// (depgraph.Node.Key, which includes the provider, so two routers that resolve one type to
// two providers give two dependencies).
//
// How. FastAPI solves them one after the other. Here the dependencies that do not need each
// other run at the same time (the design of architecture.md §7: startup of a DB pool, a
// cache client and so on takes as long as the slowest one), and one that needs another
// waits for it. What stays as in FastAPI is everything observable that does not depend on
// timing: the cleanups run in reverse of the sequential resolution order (the order of
// depgraph.Graph.Nodes: depth first, declaration order), a dependency whose own
// dependency failed does not run, and the errors are reported together, in that order.
// When one fails, dependencies that have not started yet do not start; those running
// finish, and everything that resolved is cleaned up with the failure in flight.
//
// A request reads the values (solver.lifespanValue): nothing is solved for a request.

// lifespanValues is the result of a startup: the values of the lifespan dependencies by
// cache key, and what Shutdown has to clean up. It is immutable once published.
type lifespanValues struct {
	// gen is the generation of the overrides the dependencies were resolved with.
	gen  uint64
	vals map[depgraph.NodeKey]reflect.Value
	// cleanups are in the order of resolution; they run last first.
	cleanups []pendingCleanup
}

// stop runs the cleanups, last resolved first, with err in flight (the error of the
// shutdown functions, or of the startup that failed) and returns the failures. A nil
// receiver has nothing to clean up.
func (lv *lifespanValues) stop(ctx context.Context, err error) error {
	if lv == nil || len(lv.cleanups) == 0 {
		return nil
	}
	return unwindCleanups(ctx, lv.cleanups, err)
}

// unwindCleanups runs the teardowns of cs, last first, as an exit stack does.
func unwindCleanups(ctx context.Context, cs []pendingCleanup, err error) error {
	fns := make([]func(context.Context, error) error, len(cs))
	for i := range cs {
		fns[i] = cs[i].fn
	}
	return exitstack.Unwind(ctx, fns, err)
}

// lifespanRoutes returns the routes whose dependencies Startup resolves: the App's own and
// those of the routers included into it, resolved as they are served. A mounted
// sub-application is another App with its own startup; the webhooks are only documentation.
func (a *App) lifespanRoutes() []*resolvedRoute {
	routes, _, _ := a.resolveAll()
	out := routes[:0]
	for _, rr := range routes {
		if len(rr.routers) > 0 && rr.routers[0] == a.router {
			out = append(out, rr)
		}
	}
	return out
}

// lifespanNodes collects the lifespan-scoped dependencies of the App, each once, in the
// order FastAPI resolves them (a dependency before what needs it). The error is a
// definition error that the overrides of the moment cause (see depgraph.CompileGraph).
func (a *App) lifespanNodes() (nodes []*depgraph.Node, gen uint64, err error) {
	gen = a.overrides.Generation()
	seen := map[depgraph.NodeKey]bool{}
	for _, rr := range a.lifespanRoutes() {
		g, probs := depgraph.CompileGraph(a.depRoute(rr))
		if len(probs) > 0 {
			pg := &planGraph{probs: probs}
			return nil, gen, pg.problemsError(rr.entry.label())
		}
		if g == nil {
			continue
		}
		for _, n := range g.Nodes {
			if n.Scope == di.ScopeLifespan && !seen[n.Key] {
				seen[n.Key] = true
				nodes = append(nodes, n)
			}
		}
		// The input structs of an extension (WithExtInputs) may need lifespan
		// dependencies that no route of the App does.
		if x := extOf(rr); x != nil {
			if err := a.extLifespanNodes(rr, x, seen, &nodes); err != nil {
				return nil, gen, err
			}
		}
	}
	// So may the ones that belong to the App (AttachExtInputs).
	for _, at := range a.attachedExts() {
		if err := a.extLifespanNodes(at.rr, at.x, seen, &nodes); err != nil {
			return nil, gen, err
		}
	}
	return nodes, gen, nil
}

// extLifespanNodes adds the lifespan-scoped dependencies of the entries of x, as route rr (or
// the App, for ExtInputs that were attached to it) serves them, to nodes.
func (a *App) extLifespanNodes(rr *resolvedRoute, x *ExtInputs, seen map[depgraph.NodeKey]bool, nodes *[]*depgraph.Node) error {
	x.prepare()
	for i := range x.entries {
		if x.deps[i] == nil {
			continue // a definition error that Build reports
		}
		g, probs := depgraph.CompileGraph(a.extDepRoute(rr, x, i, nil))
		if len(probs) > 0 {
			pg := &planGraph{probs: probs}
			return pg.problemsError(x.entries[i].Label + " (" + rr.entry.label() + ")")
		}
		if g == nil {
			continue
		}
		for _, n := range g.Nodes {
			if n.Scope == di.ScopeLifespan && !seen[n.Key] {
				seen[n.Key] = true
				*nodes = append(*nodes, n)
			}
		}
	}
	return nil
}

// depRun is the startup of one lifespan dependency.
type depRun struct {
	n *depgraph.Node
	// needs are the indices of the lifespan dependencies it waits for.
	needs   []int
	done    chan struct{}
	val     reflect.Value
	cleanup pendingCleanup
	hasCl   bool
	ok      bool
	err     error
	// skipped: not started because something failed before, or ctx was done.
	cancelled bool
}

// startLifespanDeps resolves the lifespan dependencies of the App. It returns nil, nil when
// there are none (the common case costs one walk of the routes at Startup). On an error
// everything that resolved has been cleaned up.
func (a *App) startLifespanDeps(ctx context.Context) (*lifespanValues, error) {
	nodes, gen, err := a.lifespanNodes()
	if err != nil {
		return nil, err
	}
	if len(nodes) == 0 {
		return nil, nil
	}
	idx := make(map[depgraph.NodeKey]int, len(nodes))
	for i, n := range nodes {
		idx[n.Key] = i
	}
	runs := make([]*depRun, len(nodes))
	for i, n := range nodes {
		r := &depRun{n: n, done: make(chan struct{})}
		for _, e := range n.Edges {
			if j, ok := idx[e.To.Key]; ok && e.To.Scope == di.ScopeLifespan && j != i {
				r.needs = append(r.needs, j)
			}
		}
		runs[i] = r
	}

	var failed atomic.Bool
	var wg sync.WaitGroup
	for _, r := range runs {
		wg.Go(func() { r.exec(ctx, runs, idx, &failed) })
	}
	wg.Wait()

	var errs []error
	cancelled := false
	for _, r := range runs {
		if r.err != nil {
			errs = append(errs, r.err)
		}
		cancelled = cancelled || r.cancelled
	}
	if cancelled {
		// One report for the context, however many dependencies it stopped.
		if cerr := context.Cause(ctx); cerr != nil {
			errs = append(errs, cerr)
		}
	}
	lv := &lifespanValues{gen: gen, vals: make(map[depgraph.NodeKey]reflect.Value, len(runs))}
	for _, r := range runs {
		if r.hasCl {
			lv.cleanups = append(lv.cleanups, r.cleanup)
		}
		if r.ok {
			lv.vals[r.n.Key] = r.val
		}
	}
	if len(errs) > 0 {
		err := errors.Join(errs...)
		if len(errs) == 1 {
			err = errs[0]
		}
		// The context may be the reason of the failure; the cleanup must not be cut short.
		if cerr := lv.stop(context.WithoutCancel(ctx), err); cerr != nil {
			err = errors.Join(err, cerr)
		}
		return nil, err
	}
	return lv, nil
}

// exec waits for the dependencies of r and resolves it.
func (r *depRun) exec(ctx context.Context, runs []*depRun, idx map[depgraph.NodeKey]int, failed *atomic.Bool) {
	defer close(r.done)
	for _, j := range r.needs {
		<-runs[j].done
		if !runs[j].ok {
			return // its error is reported by the dependency itself
		}
	}
	if failed.Load() {
		return
	}
	if ctx.Err() != nil {
		r.cancelled = true
		failed.Store(true)
		return
	}
	in, err := r.input(runs, idx)
	if err == nil {
		err = r.call(ctx, in)
	}
	if err != nil {
		r.err = err
		failed.Store(true)
	}
}

// input builds the input struct of the node from the values of its dependencies.
func (r *depRun) input(runs []*depRun, idx map[depgraph.NodeKey]int) (reflect.Value, error) {
	n := r.n
	if n.Dep == nil {
		return reflect.Value{}, nil
	}
	in := reflect.New(n.Dep.Typ).Elem()
	for _, e := range n.Edges {
		var v reflect.Value
		switch {
		case e.To.Scope == di.ScopeLifespan:
			j, ok := idx[e.To.Key]
			if !ok || !runs[j].ok {
				return reflect.Value{}, fmt.Errorf("fastapi: %s: its dependency %s was not resolved", n.Desc, e.To.Desc)
			}
			v = runs[j].val
		case e.To.Kind == depgraph.NodeValue:
			v = valueOf(e.To.Prov.Value)
		default:
			// The scope rules of the graph compile do not allow it.
			return reflect.Value{}, fmt.Errorf("fastapi: %s: the dependency %s is not a lifespan dependency", n.Desc, e.To.Desc)
		}
		if e.Ref != nil && v.IsValid() {
			e.Ref.Set(in, v)
		}
	}
	return in, nil
}

// call runs the node, turning a panic into an error: nobody above would recover it.
func (r *depRun) call(ctx context.Context, in reflect.Value) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("fastapi: lifespan dependency %s panicked: %v\n%s", r.n.Desc, v, debug.Stack())
		}
	}()
	s := solver{ctx: ctx}
	v, err := s.run(nil, r.n, in)
	if len(s.cleanups) > 0 {
		r.cleanup, r.hasCl = s.cleanups[len(s.cleanups)-1], true
	}
	if err != nil {
		return err
	}
	r.val, r.ok = v, true
	return nil
}

// lifespanValue is the value of the lifespan dependency n for a request: what Startup
// resolved. A dependency that is not there means the lifespan is not running (Startup was
// not called, or Shutdown was), or an override changed the dependency after Startup
// (FastAPI: DependencyScopeError "Lifespan dependency ... was not initialized").
func (s *solver) lifespanValue(n *depgraph.Node) (reflect.Value, error) {
	if lv := s.life; lv != nil {
		if v, ok := lv.vals[n.Key]; ok {
			return v, nil
		}
		why := "it was not part of what Startup resolved"
		if lv.gen != s.gen {
			why = "the overrides changed after Startup and this dependency is not the one that was resolved"
		}
		return reflect.Value{}, fmt.Errorf(
			"fastapi: lifespan dependency %s was not initialized: %s. "+
				"A lifespan dependency is resolved once, at Startup: call Override before Startup, "+
				"and do not change the overrides of a lifespan dependency while the app runs (DependencyScopeError in FastAPI)", n.Desc, why)
	}
	return reflect.Value{}, fmt.Errorf(
		"fastapi: lifespan dependency %s was not initialized: the lifespan is not running. "+
			"Call App.Startup before serving requests (uvicorn.Run and fastapitest.New do), and do not serve after Shutdown "+
			"(DependencyScopeError in FastAPI: \"In tests, use TestClient as a context manager\")", n.Desc)
}
