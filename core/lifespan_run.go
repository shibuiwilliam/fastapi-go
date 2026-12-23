package core

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"sync"
	"sync/atomic"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
)

// lifespanRuntime runs the LifespanFunc of an App. It is the skeleton of the
// ASGI lifespan protocol: lifespan-scoped dependencies (P7-10) are resolved by
// the same Startup before the function runs and cleaned up after the shutdown
// function.
type lifespanRuntime struct {
	// mu serialises Startup and Shutdown.
	mu       sync.Mutex
	running  bool
	shutdown ShutdownFunc
	// st is the State of the running lifespan, read by every request.
	st atomic.Pointer[datastructures.State]
}

// state returns the lifespan State, or nil if the app is not running a lifespan
// that returned one. Callers must not modify it; requests receive a copy.
func (l *lifespanRuntime) state() datastructures.State {
	if p := l.st.Load(); p != nil {
		return *p
	}
	return nil
}

// start runs fn (which may be nil) as the startup part.
func (l *lifespanRuntime) start(ctx context.Context, app *App, fn LifespanFunc) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.running {
		return errors.New("fastapi: Startup called twice without Shutdown")
	}
	var (
		st  datastructures.State
		sd  ShutdownFunc
		err error
	)
	if fn != nil {
		st, sd, err = callLifespan(ctx, app, fn)
	}
	if err != nil {
		return err
	}
	l.running, l.shutdown = true, sd
	if st != nil {
		l.st.Store(&st)
	}
	return nil
}

// stop runs the shutdown part. It does nothing unless the lifespan is running.
func (l *lifespanRuntime) stop(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.running {
		return nil
	}
	sd := l.shutdown
	l.running, l.shutdown = false, nil
	l.st.Store(nil)
	if sd == nil {
		return nil
	}
	return callShutdown(ctx, sd)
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
