package core

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
)

// Lifespan here is the skeleton: the function given to Lifespan runs at Startup,
// its State is handed to requests, and its ShutdownFunc runs at Shutdown
// (Starlette: Router.lifespan; ASGI lifespan.startup / lifespan.shutdown).

func TestStartupWithoutLifespan(t *testing.T) {
	t.Parallel()
	a := New()
	if err := a.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := a.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestStartupBuilds(t *testing.T) {
	t.Parallel()
	a := New()
	boom := errors.New("bad definition")
	a.addBuildCheck(func() error { return boom })
	if err := a.Startup(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("Startup() = %v, want the build error", err)
	}
}

func TestStartupBuildFailureDoesNotRunLifespan(t *testing.T) {
	t.Parallel()
	ran := false
	a := New(Lifespan(func(ctx context.Context, app *App) (datastructures.State, ShutdownFunc, error) {
		ran = true
		return nil, nil, nil
	}))
	a.addBuildCheck(func() error { return errors.New("bad") })
	_ = a.Startup(context.Background())
	if ran {
		t.Fatal("the lifespan function must not run when Build fails")
	}
}

func TestLifespanRunsInOrder(t *testing.T) {
	t.Parallel()
	var events []string
	var gotApp *App
	a := New(Lifespan(func(ctx context.Context, app *App) (datastructures.State, ShutdownFunc, error) {
		gotApp = app
		events = append(events, "startup")
		return datastructures.State{"k": 1}, func(ctx context.Context) error {
			events = append(events, "shutdown")
			return nil
		}, nil
	}))
	if err := a.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	if gotApp != a {
		t.Fatal("lifespan got a different app")
	}
	events = append(events, "serving")
	if err := a.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(events, ","); got != "startup,serving,shutdown" {
		t.Fatalf("events = %s", got)
	}
}

func TestLifespanContextIsPassed(t *testing.T) {
	t.Parallel()
	type key struct{}
	var gotStart, gotStop any
	a := New(Lifespan(func(ctx context.Context, app *App) (datastructures.State, ShutdownFunc, error) {
		gotStart = ctx.Value(key{})
		return nil, func(ctx context.Context) error { gotStop = ctx.Value(key{}); return nil }, nil
	}))
	ctx := context.WithValue(context.Background(), key{}, "v")
	if err := a.Startup(ctx); err != nil {
		t.Fatal(err)
	}
	if err := a.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if gotStart != "v" || gotStop != "v" {
		t.Fatalf("ctx values = %v, %v", gotStart, gotStop)
	}
}

func TestStartupErrorAbortsAndIsReturned(t *testing.T) {
	t.Parallel()
	boom := errors.New("cannot connect")
	shut := false
	a := New(Lifespan(func(ctx context.Context, app *App) (datastructures.State, ShutdownFunc, error) {
		// A shutdown function returned together with an error must not run.
		return datastructures.State{"k": 1}, func(context.Context) error { shut = true; return nil }, boom
	}))
	if err := a.Startup(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("Startup() = %v", err)
	}
	if err := a.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown() after a failed startup = %v, want nil", err)
	}
	if shut {
		t.Fatal("shutdown ran after a failed startup")
	}
	if a.lifespan.state() != nil {
		t.Fatal("state kept after a failed startup")
	}
}

func TestStartupPanicBecomesError(t *testing.T) {
	t.Parallel()
	a := New(Lifespan(func(ctx context.Context, app *App) (datastructures.State, ShutdownFunc, error) { panic("kaboom") }))
	err := a.Startup(context.Background())
	if err == nil || !strings.Contains(err.Error(), "kaboom") {
		t.Fatalf("Startup() = %v", err)
	}
}

func TestShutdownErrorIsReturned(t *testing.T) {
	t.Parallel()
	boom := errors.New("close failed")
	a := New(Lifespan(func(ctx context.Context, app *App) (datastructures.State, ShutdownFunc, error) {
		return nil, func(context.Context) error { return boom }, nil
	}))
	if err := a.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := a.Shutdown(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("Shutdown() = %v", err)
	}
}

func TestShutdownPanicBecomesError(t *testing.T) {
	t.Parallel()
	a := New(Lifespan(func(ctx context.Context, app *App) (datastructures.State, ShutdownFunc, error) {
		return nil, func(context.Context) error { panic("kaboom") }, nil
	}))
	_ = a.Startup(context.Background())
	err := a.Shutdown(context.Background())
	if err == nil || !strings.Contains(err.Error(), "kaboom") {
		t.Fatalf("Shutdown() = %v", err)
	}
}

func TestShutdownRunsOnce(t *testing.T) {
	t.Parallel()
	n := 0
	a := New(Lifespan(func(ctx context.Context, app *App) (datastructures.State, ShutdownFunc, error) {
		return nil, func(context.Context) error { n++; return nil }, nil
	}))
	_ = a.Startup(context.Background())
	_ = a.Shutdown(context.Background())
	_ = a.Shutdown(context.Background())
	if n != 1 {
		t.Fatalf("shutdown ran %d times", n)
	}
}

func TestShutdownWithoutStartupIsNoop(t *testing.T) {
	t.Parallel()
	if err := New().Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestStartupTwiceIsAnError(t *testing.T) {
	t.Parallel()
	a := New()
	if err := a.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := a.Startup(context.Background()); err == nil {
		t.Fatal("second Startup() = nil, want an error")
	}
}

func TestLifespanCanRestart(t *testing.T) {
	t.Parallel()
	starts := 0
	a := New(Lifespan(func(ctx context.Context, app *App) (datastructures.State, ShutdownFunc, error) {
		starts++
		return datastructures.State{"n": starts}, nil, nil
	}))
	for i := 1; i <= 2; i++ {
		if err := a.Startup(context.Background()); err != nil {
			t.Fatal(err)
		}
		if a.lifespan.state()["n"] != i {
			t.Fatalf("state = %v on run %d", a.lifespan.state(), i)
		}
		if err := a.Shutdown(context.Background()); err != nil {
			t.Fatal(err)
		}
		if a.lifespan.state() != nil {
			t.Fatal("state kept after shutdown")
		}
	}
}

func TestLifespanConcurrentStartup(t *testing.T) {
	t.Parallel()
	var runs int
	var mu sync.Mutex
	a := New(Lifespan(func(ctx context.Context, app *App) (datastructures.State, ShutdownFunc, error) {
		mu.Lock()
		runs++
		mu.Unlock()
		return nil, nil, nil
	}))
	var wg sync.WaitGroup
	var errCount int
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := a.Startup(context.Background()); err != nil {
				mu.Lock()
				errCount++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if runs != 1 || errCount != 15 {
		t.Fatalf("runs=%d errors=%d, want 1 and 15", runs, errCount)
	}
}
