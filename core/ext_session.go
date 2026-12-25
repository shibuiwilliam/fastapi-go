package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"slices"
	"sync"

	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/depgraph"
	"github.com/shibuiwilliam/fastapi-go/internal/dispatch"
	"github.com/shibuiwilliam/fastapi-go/internal/params"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// The request side of the extension bridge (export_ext.go): one ExtSession solves the
// entries of an ExtInputs for one operation, with the solver of the REST routes
// (pipeline_solve.go).
//
// What differs from a route's solve:
//
//   - The cache is one guarded cell per key shared by all the Solve calls of the session
//     (parCache, the singleflight cache of the parallel solver): the first Solve to want a
//     key runs the dependency, the others wait for it. The cells are numbered by a
//     depgraph.SlotTable common to the graphs of all the entries, so an equal key is one
//     cell whichever entry asks.
//   - The edges of one input struct are resolved in order (Route.Sequential); the
//     concurrency is the caller's, who calls Solve from many goroutines.
//   - Cleanups go to the session as soon as the dependency that holds them has run
//     (solver.runForSession), not when the Solve ends: a dependency is then always cleaned
//     up after the ones that needed it, whichever Solve got there first. The units of
//     max_concurrency are kept with them, and the check for a request that waits for itself
//     counts the units of the whole session.
//   - The session is ended by its caller (EndFunction, End, Finish), or handed to the
//     request's cleanup phase. A session that is not owned is registered with the request
//     (extHandoff) when it is made, so that the pipeline takes over what its handler left,
//     however the handler ended (it panicked, it returned without Finish).
//   - A Solve that completes after the session ended (a goroutine of an operation that was
//     cancelled) has no list to leave its cleanups in: they run at once, on its goroutine, and
//     its units of max_concurrency come back with them (take).
//   - A Solve that waits for a unit of max_concurrency does not know whether the Solves that
//     hold units now will keep them until their cleanup (a dependency without teardown gives
//     the unit back when it returns; one with a teardown keeps it): it waits, and checks again
//     whenever the session's holds change (waitUnit).

// extHandoff is what a route that is serving an HTTP request (Request.ext) knows of the
// sessions that were made for it without own: the pipeline takes their cleanups over when the
// handler returns, or panics, before the function scoped ones run (routePlan.ServeHTTP).
type extHandoff struct {
	mu       sync.Mutex
	sessions []*ExtSession
	closed   bool
}

// register notes a session of the request; it fails once the handler has returned.
func (h *extHandoff) register(s *ExtSession) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return extErrorf("the handler of the request has returned, so the cleanups of a new session could not run with the request's (use own)")
	}
	h.sessions = append(h.sessions, s)
	return nil
}

// moveTo closes the handoff and appends the cleanups of its sessions, finished or not, to iv's,
// in the order the sessions were made. It is idempotent.
func (h *extHandoff) moveTo(iv *injectValues) {
	h.mu.Lock()
	h.closed = true
	ss := h.sessions
	h.sessions = nil
	h.mu.Unlock()
	for _, s := range ss {
		iv.cleanups = append(iv.cleanups, s.reclaim()...)
	}
}

// newExtSession is NewExtSession.
func newExtSession(ctx context.Context, conn HTTPConnection, x *ExtInputs, own bool) (*ExtSession, error) {
	if x == nil {
		return nil, extErrorf("nil ExtInputs")
	}
	s := &ExtSession{ctx: ctx, own: own}
	var reg *extHandoff // the request's, for a session that is not owned
	switch c := conn.(type) {
	case *Request:
		if c == nil {
			return nil, extErrorf("nil connection")
		}
		s.hr, s.req, s.conn = c.Request, c, c
		s.inj.Request = c
		if !own {
			if c.ext == nil {
				return nil, extErrorf("the request is not served by a route with ExtInputs, so its cleanups cannot be handed to it (use own)")
			}
			reg = c.ext
		}
	case *WebSocket:
		if c == nil {
			return nil, extErrorf("nil connection")
		}
		if !own {
			return nil, extErrorf("a WebSocket connection has no response to end the cleanups with: use own")
		}
		s.hr, s.req, s.conn = c.req, wsParams{c}, c
		s.inj.WebSocket = c
	case nil:
		return nil, extErrorf("nil connection")
	default:
		return nil, extErrorf("the connection must be a *Request or a *WebSocket, got %T", conn)
	}
	var plan *extPlan
	if ci := conninfo.Of(s.hr); ci != nil {
		if it, _ := ci.Route.(*dispatch.Item); it != nil {
			if ep, _ := it.Ext.(*extPlan); ep != nil && ep.x == x {
				plan = ep
			}
		}
	}
	if plan == nil {
		// Not the route that has x: x may belong to the App (AttachExtInputs), and the
		// request may be one that no route serves.
		app := x.app.Load()
		if app == nil {
			return nil, errExtNotAttached
		}
		if plan = app.extPlanOf(x); plan == nil {
			return nil, errExtNotAttached
		}
		if conninfo.Of(s.hr) == nil {
			c, ok := conn.(*Request)
			if !ok {
				return nil, extErrorf("a connection without the connection information of the App must be a *Request, got %T", conn)
			}
			b := app.built.Load()
			if b == nil {
				b = app.build()
			}
			if b.err != nil {
				return nil, extErrorf("the App failed to build: %v", b.err)
			}
			nc := NewRequest(app.withConn(c.Request, b))
			s.hr, s.req, s.conn = nc.Request, nc, nc
			s.inj.Request = nc
		}
	}
	s.plan = plan
	s.eg = s.plan.graphsFor()
	s.life = s.plan.app.lifespan.deps.Load()
	s.pc = newParCache(s.eg.slots)
	// The branches of an operation read the lazily computed parts of the connection
	// (headers, query, cookies, state, URLs): compute them before the first goroutine does.
	s.pc.warm(s.conn)
	if reg != nil {
		if err := reg.register(s); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// label names entry i in errors (the label of the entry and the route that has it).
func (s *ExtSession) label(i int) string {
	return s.plan.x.entries[i].Label + " (" + s.plan.rr.entry.label() + ")"
}

// solve is Solve.
func (s *ExtSession) solve(ctx context.Context, i int, bindArgs func(in reflect.Value) []schema.ErrorDetail) (reflect.Value, []schema.ErrorDetail, error) {
	return s.solveEntry(ctx, i, reflect.Value{}, bindArgs, nil)
}

// solveInto is SolveInto.
func (s *ExtSession) solveInto(ctx context.Context, i int, in reflect.Value, inputErrs []schema.ErrorDetail) ([]schema.ErrorDetail, error) {
	if i < 0 || i >= len(s.eg.g) {
		return nil, fmt.Errorf("fastapi: ExtSession.SolveInto: entry %d does not exist (the ExtInputs have %d)", i, len(s.eg.g))
	}
	if want := s.plan.x.entries[i].In; !in.IsValid() || in.Kind() != reflect.Pointer || in.IsNil() || in.Type().Elem() != want {
		got := "an invalid value"
		if in.IsValid() {
			got = in.Type().String()
		}
		return nil, fmt.Errorf("fastapi: ExtSession.SolveInto: %s needs a non-nil pointer to %s, got %s", s.label(i), want, got)
	}
	_, errs, err := s.solveEntry(ctx, i, in.Elem(), nil, inputErrs)
	return errs, err
}

// solveEntry is Solve and SolveInto: into, when valid, is the caller's input struct (see
// params.BindOptions.Into), and inputErrs come after the errors of the engine and bindArgs.
func (s *ExtSession) solveEntry(ctx context.Context, i int, into reflect.Value, bindArgs func(in reflect.Value) []schema.ErrorDetail, inputErrs []schema.ErrorDetail) (reflect.Value, []schema.ErrorDetail, error) {
	if i < 0 || i >= len(s.eg.g) {
		return reflect.Value{}, nil, fmt.Errorf("fastapi: ExtSession.Solve: entry %d does not exist (the ExtInputs have %d)", i, len(s.eg.g))
	}
	g := s.eg.g[i]
	if g == nil {
		label := s.label(i)
		if probs := s.eg.probs[i]; len(probs) > 0 {
			pg := planGraph{probs: probs}
			return reflect.Value{}, nil, pg.problemsError(label)
		}
		return reflect.Value{}, nil, fmt.Errorf("fastapi: %s: the input cannot be solved: its definition has errors that Build reports", label)
	}
	if s.hasEnded() {
		return reflect.Value{}, nil, errExtSolveAfterEnd
	}
	sv := solver{
		ctx: ctx, req: s.req, conn: s.conn, opts: g.BindOptions(), inj: s.inj,
		life: s.life, gen: s.eg.gen, pc: s.pc, sess: s, skipRoot: g.RootArgs, into: into,
	}
	if n := s.eg.edges[i]; n > 0 {
		sv.stack = make([]reflect.Value, 0, n)
	}
	// Whatever is still held when the solve ends, a panic included, belongs to the session.
	defer s.take(&sv, 0)
	in, _, err := sv.solveInput(g.Root)
	if err != nil {
		return reflect.Value{}, nil, err
	}
	s.take(&sv, 0)
	if s.hasEnded() {
		// The operation ended while this Solve ran: what it resolved was cleaned up at once
		// (take), so the value it would return is already closed.
		return reflect.Value{}, nil, errExtSolveAfterEnd
	}
	errs := sv.errs
	if in.IsValid() {
		if bindArgs != nil {
			errs = append(errs, bindArgs(in)...)
		}
		errs = append(errs, inputErrs...)
	}
	return in, errs, nil
}

// runForSession is solver.run for a solver that works for an ExtSession: what the
// dependency held (its cleanup and the units of its limits) goes to the session at once.
func (s *solver) runForSession(e *depgraph.Edge, n *depgraph.Node, in reflect.Value) (reflect.Value, error) {
	mark := len(s.cleanups)
	defer s.sess.take(s, mark)
	return s.runUnit(e, n, in)
}

// take moves the cleanups sv held from mark on, and the units it holds, to the session. If
// the session has ended there is nobody to run them later: they run now (a late Solve), and
// give their units back.
func (s *ExtSession) take(sv *solver, mark int) {
	if len(sv.cleanups) <= mark && len(sv.holds) == 0 {
		return
	}
	s.mu.Lock()
	if s.fnDone || s.endDone || s.finished {
		s.mu.Unlock()
		late := slices.Clone(sv.cleanups[mark:])
		clear(sv.cleanups[mark:])
		sv.cleanups = sv.cleanups[:mark]
		sv.holds = nil
		s.runLate(late)
		return
	}
	s.cleanups = append(s.cleanups, sv.cleanups[mark:]...)
	if len(sv.holds) > 0 {
		s.holds = append(s.holds, sv.holds...)
		if s.signal != nil {
			// Whoever waits for a unit may now be waiting for itself: it looks again.
			close(s.signal)
			s.signal = nil
		}
	}
	s.mu.Unlock()
	clear(sv.cleanups[mark:])
	sv.cleanups = sv.cleanups[:mark]
	sv.holds = nil
}

// runLate runs the cleanups of a Solve that ended after its session, function scoped first.
func (s *ExtSession) runLate(cs []pendingCleanup) {
	if len(cs) == 0 {
		return
	}
	iv := injectValues{cleanups: cs}
	ctx := s.cleanupCtx()
	changed, out := iv.unwind(ctx, true, nil)
	c, out := iv.unwind(ctx, false, out)
	if changed || c {
		s.plan.app.reportCleanup(s.hr, out)
	}
}

// hasEnded reports whether the session was ended: by one of the ending calls or, without
// own, by the request that took its cleanups over.
func (s *ExtSession) hasEnded() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.fnDone || s.endDone || s.finished
}

// heldBy counts the units of sem that the session holds until its cleanups ran.
func (s *ExtSession) heldBy(sem *depgraph.Semaphore) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return heldBy(s.holds, sem)
}

// holdsChanged returns a channel that is closed the next time units are added to the
// session's holds.
func (s *ExtSession) holdsChanged() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.signal == nil {
		s.signal = make(chan struct{})
	}
	return s.signal
}

// waitUnit waits for a unit of sem for a solver of this session, whose TryAcquire failed.
//
// Some other holder has the units. If they are all the session's own, kept until a cleanup
// that only the end of the operation runs, nothing will free one: the Solve would wait for
// itself and it is reported. Otherwise a unit comes back sooner or later, but a Solve of the
// session that runs now (and has not left its holds with the session yet) may turn out to keep
// its unit, which is only known when it is done: the wait is then over, because the session's
// holds changed, and the count is made again.
func (s *ExtSession) waitUnit(sv *solver, sem *depgraph.Semaphore, n *depgraph.Node) error {
	for {
		// The signal is taken before counting, so a change after the count is not missed.
		changed := s.holdsChanged()
		if heldBy(sv.holds, sem)+s.heldBy(sem) >= sem.Cap() {
			return selfWaitError(sem, n)
		}
		actx, cancel := context.WithCancel(sv.ctx)
		got := make(chan error, 1)
		go func() { got <- sem.Acquire(actx) }()
		select {
		case err := <-got:
			cancel()
			return sv.acquireError(err, n)
		case <-changed:
			cancel()
			if err := <-got; err == nil {
				return nil // the unit was free after all
			}
			if err := sv.ctx.Err(); err != nil {
				return sv.acquireError(err, n)
			}
		}
	}
}

// reclaim is the end of a session that is not owned, by the request when the handler of the
// route is done: it returns the cleanups that the session still has. After it the session is
// ended (Solve fails, a Solve in flight cleans up at once, the ending calls report it).
func (s *ExtSession) reclaim() []pendingCleanup {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reclaimed {
		return nil
	}
	s.reclaimed, s.finished = true, true
	cs := s.cleanups
	s.cleanups, s.holds = nil, nil // the cleanups give their units back
	return cs
}

// cleanupCtx is the context of the cleanups: the values of the operation, no cancellation
// (the cleanups of a request run to completion when the client is gone).
func (s *ExtSession) cleanupCtx() context.Context { return context.WithoutCancel(s.ctx) }

// handOver is the ending of a session that is not owned by its caller: the cleanups stay
// where they are and the request takes them when the handler returns (reclaim), so that they
// run as the route's own dependencies do. The first call ends the session; it is an error
// only after the request has taken the cleanups over, which no call can undo.
func (s *ExtSession) handOver() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reclaimed {
		return errExtEndedByRequest
	}
	s.finished = true
	return nil
}

// endFunction is EndFunction.
func (s *ExtSession) endFunction(err error) error {
	if !s.own {
		return s.handOver()
	}
	s.mu.Lock()
	if s.fnDone || s.finished {
		s.mu.Unlock()
		return nil
	}
	s.fnDone = true
	iv := injectValues{cleanups: s.cleanups}
	s.mu.Unlock()
	if changed, out := iv.unwind(s.cleanupCtx(), true, err); changed {
		return out
	}
	return nil
}

// end is End.
func (s *ExtSession) end(err error) {
	if !s.own {
		if herr := s.handOver(); herr != nil {
			slog.WarnContext(s.ctx, herr.Error())
		}
		return
	}
	s.mu.Lock()
	if s.endDone || s.finished {
		s.mu.Unlock()
		return
	}
	s.endDone = true
	fnLeft := !s.fnDone
	s.fnDone = true
	iv := injectValues{cleanups: s.cleanups}
	s.holds = nil
	s.mu.Unlock()
	if !fnLeft && !iv.hasRequestScope() {
		return
	}
	app, hr := s.plan.app, s.hr
	app.tasks.spawn(s.ctx, false, func(ctx context.Context) {
		changed, out := false, err
		if fnLeft {
			changed, out = iv.unwind(ctx, true, out)
		}
		c, out := iv.unwind(ctx, false, out)
		if changed || c {
			app.reportCleanup(hr, out)
		}
	})
}

// finish is Finish.
func (s *ExtSession) finish(err error) error {
	if !s.own {
		return s.handOver()
	}
	s.mu.Lock()
	if s.finished || s.endDone {
		s.mu.Unlock()
		return nil
	}
	s.finished = true
	fnLeft := !s.fnDone
	s.fnDone, s.endDone = true, true
	iv := injectValues{cleanups: s.cleanups}
	s.holds = nil
	s.mu.Unlock()
	ctx := s.cleanupCtx()
	changed, out := false, err
	if fnLeft {
		changed, out = iv.unwind(ctx, true, out)
	}
	c, out := iv.unwind(ctx, false, out)
	if changed || c {
		return out
	}
	return nil
}

var (
	errExtSolveAfterEnd  = errors.New("fastapi: ExtSession.Solve: the session had ended (Finish, End or EndFunction was called, or the handler of the request returned) before or while this Solve ran; Solve must be done before the session is ended")
	errExtEndedByRequest = errors.New("fastapi: ExtSession: ended after the handler of its request returned: the request has already taken over the cleanups of the session (end the session before the handler returns, or use own)")
)

// Compile-time check: the pipeline's request and the session agree on the connection types.
var (
	_ params.Request = (*Request)(nil)
	_ params.Request = wsParams{}
	_ http.Handler   = (*routePlan)(nil)
)
