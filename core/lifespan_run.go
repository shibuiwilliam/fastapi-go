package core

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
)

// lifespanRuntime runs the lifespan chain of an App (see Lifespan). It is the
// ASGI lifespan protocol: lifespan-scoped dependencies (lifespan_deps.go) are resolved
// by the same Startup before the functions run and cleaned up after the shutdown
// functions.
type lifespanRuntime struct {
	// mu serialises Startup and Shutdown.
	mu      sync.Mutex
	running bool
	// stops are the shutdown functions of the lifespans that started, in
	// startup order; stop runs them in reverse.
	stops []ShutdownFunc
	// st is the State of the running lifespan, read by every request.
	st atomic.Pointer[datastructures.State]
	// deps are the lifespan-scoped dependencies that Startup resolved (lifespan_deps.go),
	// read by every request that uses one; nil when there are none or the lifespan is
	// not running.
	deps atomic.Pointer[lifespanValues]
}

// state returns the lifespan State, or nil if the app is not running a lifespan
// that returned one. Callers must not modify it; requests receive a copy.
func (l *lifespanRuntime) state() datastructures.State {
	if p := l.st.Load(); p != nil {
		return *p
	}
	return nil
}

// start runs the functions of the chain in order (nil entries are skipped).
func (l *lifespanRuntime) start(ctx context.Context, app *App, fns []LifespanFunc) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.running {
		return errors.New("fastapi: Startup called twice without Shutdown")
	}
	deps, err := app.startLifespanDeps(ctx)
	if err != nil {
		return err
	}
	var (
		stops    []ShutdownFunc
		states   []datastructures.State
		hasState bool
	)
	for _, fn := range fns {
		if fn == nil {
			continue
		}
		st, sd, err := callLifespan(ctx, app, fn)
		if err != nil {
			// The lifespans that started are shut down, last first, as Python's
			// nested "async with" does. The startup context may be the reason of
			// the failure, so it is not allowed to cut the cleanup short. The
			// dependencies go last: they were resolved first.
			cctx := context.WithoutCancel(ctx)
			err = joinErrors(err, runStops(cctx, stops))
			return joinErrors(err, deps.stop(cctx, err))
		}
		if sd != nil {
			stops = append(stops, sd)
		}
		if st != nil {
			hasState = true
		}
		states = append(states, st)
	}
	l.running, l.stops = true, stops
	l.deps.Store(deps)
	if hasState {
		// The merge is a copy, so the maps the lifespans returned stay theirs. The
		// lifespan that started first wins a clash: {**nested, **original}.
		merged := make(datastructures.State)
		for i := len(states) - 1; i >= 0; i-- {
			for k, v := range states[i] {
				merged[k] = v
			}
		}
		l.st.Store(&merged)
	}
	return nil
}

// stop runs the shutdown functions, last started first. It does nothing unless
// the lifespan is running. Every function runs; the errors are joined.
func (l *lifespanRuntime) stop(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.running {
		return nil
	}
	stops := l.stops
	l.running, l.stops = false, nil
	l.st.Store(nil)
	// New requests find the dependencies gone before anything is closed.
	deps := l.deps.Swap(nil)
	serr := runStops(ctx, stops)
	// The dependencies are cleaned up after the shutdown functions, with their error (if
	// any) in flight, as the exit stack of FastAPI's lifespan dependencies sees it.
	return joinErrors(serr, deps.stop(ctx, serr))
}

// joinErrors is errors.Join of two errors that returns the other one as it is when one is
// nil, so that a single error keeps its identity.
func joinErrors(a, b error) error {
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	}
	return errors.Join(a, b)
}

// runStops calls stops from the last to the first and joins their errors.
func runStops(ctx context.Context, stops []ShutdownFunc) error {
	var errs []error
	for i := len(stops) - 1; i >= 0; i-- {
		if err := callShutdown(ctx, stops[i]); err != nil {
			errs = append(errs, err)
		}
	}
	switch len(errs) {
	case 0:
		return nil
	case 1:
		return errs[0]
	}
	return errors.Join(errs...)
}

// lifespanChain returns the lifespan functions of the app and of the routers
// it includes, in startup order (see Lifespan).
func (a *App) lifespanChain() []LifespanFunc {
	var fns []LifespanFunc
	if a.cfg.lifespan != nil {
		fns = append(fns, a.cfg.lifespan)
	}
	var stack []*APIRouter
	var walk func(r *APIRouter)
	walk = func(r *APIRouter) {
		stack = append(stack, r)
		defer func() { stack = stack[:len(stack)-1] }()
		for _, e := range r.snapshot() {
			if e.kind != routeInclude || e.inc == nil || len(e.errs) > 0 {
				continue
			}
			child := e.inc.child
			if slices.Contains(stack, child) {
				continue // an inclusion cycle: reported by Build
			}
			if child.cfg.lifespan != nil {
				fns = append(fns, child.cfg.lifespan)
			}
			walk(child)
		}
	}
	walk(a.router)
	return fns
}

func callLifespan(ctx context.Context, app *App, fn LifespanFunc) (st datastructures.State, sd ShutdownFunc, err error) {
	defer func() {
		if v := recover(); v != nil {
			st, sd, err = nil, nil, fmt.Errorf("fastapi: lifespan startup panicked: %v\n%s", v, debug.Stack())
		}
	}()
	st, sd, err = fn(ctx, app)
	if err != nil {
		// A shutdown function returned together with an error is not run:
		// startup did not complete (Starlette: the context manager's __aenter__ raised).
		return nil, nil, err
	}
	return st, sd, nil
}

func callShutdown(ctx context.Context, sd ShutdownFunc) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("fastapi: lifespan shutdown panicked: %v\n%s", v, debug.Stack())
		}
	}()
	return sd(ctx)
}
