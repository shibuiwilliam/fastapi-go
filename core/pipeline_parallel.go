package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"runtime/debug"
	"slices"
	"sync"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/depgraph"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
)

// Parallel resolution of sibling dependencies (FastAPI Go extension, CLAUDE.md §7;
// docs/design/api.md §5.2.6, P3-09). FastAPI has no counterpart: it awaits one
// dependency after the other.
//
// internal/depgraph decides which edges of a node may be resolved at the same time
// (Node.Runs: consecutive siblings of a route that opted in with ParallelDependencies,
// or of Concurrent providers, none of whose subtrees touches state that has an order).
// For each run the solver starts one branch per edge, waits for all of them and merges
// their results in edge order. The invariant is that everything observable is what the
// sequential order gives: the response, the 422 details, the error that stops the
// request, the order of the cleanups. Only the order in which the providers' own side
// effects happen differs, and providers that ran although an earlier sibling failed.
//
// How each part keeps that:
//
//   - A branch has its own solver (a copy that has its own errs, stack, cleanups, holds
//     and context). Nothing but the cache and the request is shared. The merge appends
//     the branches' errs, cleanups and holds in edge order.
//   - The error is the one of the first branch in edge order that failed. A failed
//     branch cancels the branches after it, never those before it (those could still
//     decide the error); the context of a cancelled branch is cancelled, so providers
//     that honour it stop early. A panic is recovered in its goroutine, the merge
//     raises that of the first branch in edge order again, so the server-error layer
//     and the cleanups see what a sequential panic gives. Every branch has ended when
//     the run returns: no goroutine outlives the request.
//   - The context a provider gets lives as long as the request, as in the sequential
//     order: a transaction, a streaming body or a command bound to it must survive the
//     end of the run. Only a failed earlier sibling cancels it; the rest are cancelled
//     after the request's cleanups ran (the first entry of the cleanups list).
//   - The cache is one guarded cell per key (parCache). The first branch to want a key
//     runs the dependency, the others wait for it (singleflight) and share the value.
//     A dependency that fails validation leaves its cell empty, so every use binds it
//     again and reports its errors, as the sequential order does (Q-02); one that
//     failed with an error remembers the error, so the others do not run it again; one
//     whose run was cut short by a cancellation leaves the cell empty for the next
//     user.
//   - The cleanups of a shared dependency go where its first use in edge order is, not
//     where it happened to run: a branch keeps, in place of the cleanups of a
//     dependency it ran, a reference to the cell, and the references are resolved in
//     edge order when the run is merged into the request's own solver. This holds
//     for a dependency that failed or panicked as well (the cleanups of what it had
//     held go to the cell, and the users that get its failure leave a reference):
//     otherwise they would stay where the branch that happened to claim it is.
//   - A request whose lazily computed parts are not ready would be raced on by the
//     branches that read them (Headers, QueryParams, ...): they are computed before
//     the first branch starts.

// parCache is the cache of a request whose graph has runs: one guarded cell per cache
// key. A route without runs keeps the lock-free slice of the sequential solver.
type parCache struct {
	mu     sync.Mutex
	cells  []parCell
	warmed bool
	// cancels are the cancel functions of the branch contexts, called when the request is
	// done with its cleanups (cancelAll).
	cancels []context.CancelFunc
}

// keep registers the cancel function of a branch context.
func (pc *parCache) keep(c context.CancelFunc) {
	pc.mu.Lock()
	pc.cancels = append(pc.cancels, c)
	pc.mu.Unlock()
}

// cancelAll returns the cleanup that cancels the contexts of all the branches, or nil
// when there are none. The request runs it last: it is first in the cleanups list.
func (pc *parCache) cancelAll() di.Cleanup {
	pc.mu.Lock()
	cs := pc.cancels
	pc.cancels = nil
	pc.mu.Unlock()
	if len(cs) == 0 {
		return nil
	}
	return func(context.Context, error) error {
		for _, c := range cs {
			c()
		}
		return nil
	}
}

func newParCache(slots int) *parCache {
	return &parCache{cells: make([]parCell, slots)}
}

type cellState uint8

const (
	cellEmpty   cellState = iota // nobody runs it, nothing is cached
	cellRunning                  // a branch runs it
	cellFilled
	cellFailed
)

// parCell is the cache entry of one key.
type parCell struct {
	state cellState
	val   reflect.Value
	// fail is what a failed run raised; the other users raise it as well.
	fail outcome
	// wait is closed when a running cell is settled; made by the first waiter.
	wait chan struct{}
	// seg are the cleanups that running the dependency (and what it needed first) held,
	// in order; placed is set when they have been put into the request's list.
	seg    []pendingCleanup
	placed bool
}

// outcome is how a branch or a run of a dependency ended abnormally.
type outcome struct {
	err      error
	panicked bool
	// pan is what the branch raises again: the panic value as recovered, wrapped in a
	// *srverr.PanicError that carries the stack of the branch's goroutine (capturePanic).
	pan any
}

func (o outcome) raise() error {
	if o.panicked {
		panic(o.pan)
	}
	return o.err
}

// settle ends the claim of a running cell.
func (pc *parCache) settle(c *parCell, state cellState, val reflect.Value, seg []pendingCleanup, fail outcome) {
	pc.mu.Lock()
	c.state, c.val, c.seg, c.fail = state, val, seg, fail
	w := c.wait
	c.wait = nil
	pc.mu.Unlock()
	if w != nil {
		close(w)
	}
}

// fillIfEmpty is "if key not in cache: cache[key] = value" of a nocache use.
func (pc *parCache) fillIfEmpty(c *parCell, v reflect.Value) {
	pc.mu.Lock()
	if c.state == cellEmpty {
		c.state, c.val = cellFilled, v
	}
	pc.mu.Unlock()
}

// usePar is solver.use for a node that has a cache slot, when the request has a
// parCache. A nocache use runs every time (its subtree is serial: it never runs beside
// a branch) and fills the cell only if it is empty. A cached use takes the value of a
// filled cell, waits for a running one and runs the dependency itself otherwise.
func (s *solver) usePar(e *depgraph.Edge, n *depgraph.Node) (reflect.Value, error) {
	pc := s.pc
	cell := &pc.cells[n.CacheSlot]
	if !n.UseCache {
		in, ok, err := s.solveInput(n)
		if err != nil || !ok {
			return reflect.Value{}, err
		}
		v, err := s.run(e, n, in)
		if err != nil {
			return reflect.Value{}, err
		}
		pc.fillIfEmpty(cell, v)
		return v, nil
	}
	for {
		pc.mu.Lock()
		switch cell.state {
		case cellFilled:
			v := cell.val
			pc.mu.Unlock()
			s.ref(cell)
			return v, nil
		case cellFailed:
			f := cell.fail
			pc.mu.Unlock()
			// What the failed dependency held before it failed goes where its first use in
			// edge order is, which may be this one.
			s.ref(cell)
			return reflect.Value{}, f.raise()
		case cellRunning:
			if cell.wait == nil {
				cell.wait = make(chan struct{})
			}
			ch := cell.wait
			pc.mu.Unlock()
			select {
			case <-ch:
				continue // filled, failed, or empty again: look again
			case <-s.ctx.Done():
				return reflect.Value{}, s.cancelled(n, "the dependency it needs")
			}
		}
		cell.state = cellRunning
		pc.mu.Unlock()
		return s.claimed(e, n, cell)
	}
}

// cancelled is the error of a branch whose context ended while it waited.
func (s *solver) cancelled(n *depgraph.Node, what string) error {
	err := context.Cause(s.ctx)
	if s.req != nil && errors.Is(err, context.Canceled) {
		return fmt.Errorf("%w: waiting for %s of %s: %w", responses.ErrClientDisconnect, what, n.Desc, err)
	}
	return fmt.Errorf("fastapi: waiting for %s of %s: %w", what, n.Desc, err)
}

// claimed runs the dependency of a cell that this solver has taken from the running
// state, and settles the cell whatever happens.
func (s *solver) claimed(e *depgraph.Edge, n *depgraph.Node, cell *parCell) (v reflect.Value, err error) {
	pc := s.pc
	mark := len(s.cleanups)
	settled := false
	defer func() {
		if settled {
			return
		}
		// A panic or runtime.Goexit leaves the claim: the waiters must not wait for ever.
		if r := recover(); r != nil {
			cp := capturePanic(r)
			pc.settle(cell, cellFailed, reflect.Value{}, s.detach(cell, mark), outcome{panicked: true, pan: cp})
			panic(cp)
		}
		pc.settle(cell, cellEmpty, reflect.Value{}, nil, outcome{})
	}()
	in, ok, err := s.solveInput(n)
	if err == nil && ok {
		v, err = s.run(e, n, in)
	}
	settled = true
	switch {
	case err != nil:
		if s.ctx.Err() != nil {
			// Cut short by a cancellation (a failed earlier sibling, a client that left): not
			// a verdict on the dependency, the next user runs it.
			pc.settle(cell, cellEmpty, reflect.Value{}, nil, outcome{})
		} else {
			// The cleanups of what it held before it failed (the dependencies that had run) go
			// where its first use in edge order is, like those of a dependency that succeeded:
			// another branch may have got there first, and the order of the cleanups must not
			// depend on who did.
			pc.settle(cell, cellFailed, reflect.Value{}, s.detach(cell, mark), outcome{err: err})
		}
		return reflect.Value{}, err
	case !ok:
		// A validation error somewhere below: not run, nothing cached; every use binds it
		// again and reports its errors.
		pc.settle(cell, cellEmpty, reflect.Value{}, nil, outcome{})
		return reflect.Value{}, nil
	}
	pc.settle(cell, cellFilled, v, s.detach(cell, mark), outcome{})
	return v, nil
}

// detach takes the cleanups held since mark, those of the dependency of the cell and of
// what it needed first, and leaves a reference to them in their place. Within a run they
// go where the first use of the cell is: the cell keeps them (seg) and every use leaves
// a reference. Outside a run (s is the solver of the request) they stay where they are.
func (s *solver) detach(cell *parCell, mark int) []pendingCleanup {
	if !s.branch || len(s.cleanups) <= mark {
		return nil
	}
	seg := slices.Clone(s.cleanups[mark:])
	s.cleanups = append(s.cleanups[:mark], pendingCleanup{ref: cell})
	return seg
}

// ref notes, in a branch, a use of a dependency whose cleanups are kept in the cell.
func (s *solver) ref(cell *parCell) {
	if s.branch && len(cell.seg) > 0 {
		s.cleanups = append(s.cleanups, pendingCleanup{ref: cell})
	}
}

// flattenCleanups appends to dst the cleanups of src in order, a reference replaced by
// the cleanups it stands for if it is the first use of its cell, else dropped.
func flattenCleanups(dst, src []pendingCleanup) []pendingCleanup {
	for _, pc := range src {
		if pc.ref == nil {
			dst = append(dst, pc)
			continue
		}
		if pc.ref.placed {
			continue
		}
		pc.ref.placed = true
		dst = flattenCleanups(dst, pc.ref.seg)
	}
	return dst
}

// branch is the resolution of one edge of a run.
type branch struct {
	s      solver
	e      *depgraph.Edge
	cancel context.CancelFunc
	v      reflect.Value
	out    outcome
	holds0 int // len of the holds the branch started with
}

// exec resolves the edge of the branch. A failure (an error, a panic) cancels the
// branches after it in the run; all is the run's branches and i this one's place.
func (b *branch) exec(all []branch, i int) {
	finished := false
	defer func() {
		if finished {
			return
		}
		if r := recover(); r != nil {
			// The stack of the branch goes with the panic, which the merge raises again in the
			// goroutine of the request; a panic of a later branch is never raised: log it here.
			cp := capturePanic(r)
			b.out = outcome{panicked: true, pan: cp}
			stack := debug.Stack()
			if pe, ok := cp.(*srverr.PanicError); ok {
				stack = pe.Stack
			}
			slog.ErrorContext(b.s.ctx, "fastapi: a dependency resolved in parallel panicked",
				"dependency", b.e.To.Desc, "panic", r, "stack", string(stack))
		} else {
			b.out = outcome{err: errGoexit}
		}
		cancelAfter(all, i)
	}()
	var err error
	b.v, err = b.s.use(b.e)
	finished = true
	if err != nil {
		b.out = outcome{err: err}
		cancelAfter(all, i)
	}
}

func cancelAfter(all []branch, i int) {
	for j := i + 1; j < len(all); j++ {
		all[j].cancel()
	}
}

// useRun resolves the edges n.Edges[r.Lo:r.Hi] with one branch each and merges the
// result into s as the sequential order would have left it: the cleanups and holds of
// every branch that ran, then the error or panic of the first branch that failed, else
// the validation errors and the values of all of them. It returns only when every
// branch has ended.
func (s *solver) useRun(n *depgraph.Node, r depgraph.Run) error {
	s.pc.warm(s.conn)
	edges := n.Edges[r.Lo:r.Hi]
	all := make([]branch, len(edges))
	for i, e := range edges {
		b := &all[i]
		b.e = e
		b.s = *s
		b.s.errs, b.s.cleanups, b.s.stack = nil, nil, nil
		b.s.holds = slices.Clip(s.holds)
		b.s.branch = true
		b.holds0 = len(s.holds)
		if i == 0 {
			// Nothing is before the first branch: no sibling cancels it.
			b.cancel = func() {}
			continue
		}
		b.s.ctx, b.cancel = context.WithCancel(s.ctx)
		// The context of the branch is the provider's context: whatever it binds to it (a
		// transaction, a streaming body, a command) lives as long as the request. Only a
		// failed earlier sibling cancels it; otherwise it is cancelled after the cleanups
		// of the request ran (see parCache.keep).
		s.pc.keep(b.cancel)
	}
	merged := false
	var wg sync.WaitGroup
	// What the calling goroutine does itself: the trivial uses, and the last real one.
	last := len(edges) - 1
	for last >= 0 && depgraph.IsTrivial(edges[last]) {
		last--
	}
	defer func() {
		// Reached without a merge only if the calling goroutine is leaving through
		// runtime.Goexit: still wait for the branches and keep what they hold.
		if !merged {
			for i := range all {
				all[i].cancel()
			}
			wg.Wait()
			s.mergeHeld(all)
		}
	}()
	for i, e := range edges {
		b := &all[i]
		switch {
		case depgraph.IsTrivial(e):
			b.exec(all, i)
		case i != last:
			wg.Go(func() { b.exec(all, i) })
		}
	}
	if last >= 0 {
		all[last].exec(all, last)
	}
	wg.Wait()
	merged = true
	return s.mergeRun(all)
}

// mergeHeld puts what the branches of a run hold, the cleanups and the units of the
// limits, into s, in edge order.
func (s *solver) mergeHeld(all []branch) {
	for i := range all {
		b := &all[i]
		if s.branch {
			s.cleanups = append(s.cleanups, b.s.cleanups...)
		} else {
			s.cleanups = flattenCleanups(s.cleanups, b.s.cleanups)
		}
		s.holds = append(s.holds, b.s.holds[b.holds0:]...)
	}
}

// mergeRun puts the results of the branches of a run into s, in edge order.
func (s *solver) mergeRun(all []branch) error {
	s.mergeHeld(all)
	for i := range all {
		if err := all[i].out.raise(); err != nil {
			return err
		}
	}
	for i := range all {
		s.errs = append(s.errs, all[i].s.errs...)
		s.stack = append(s.stack, all[i].v)
	}
	return nil
}

// warm computes the lazily cached parts of the request that providers read, so that the
// branches only read them. It runs once, before the first run starts.
func (pc *parCache) warm(c HTTPConnection) {
	if pc.warmed || c == nil {
		return
	}
	pc.warmed = true
	if i, ok := c.(interface{ info() *conninfo.Info }); ok {
		_ = i.info()
	}
	_ = c.Headers()
	_ = c.QueryParams()
	_ = c.CookieMap()
	_ = c.PathParams()
	_ = c.State()
	_ = c.AbsoluteURL()
	_ = c.BaseURL()
}
