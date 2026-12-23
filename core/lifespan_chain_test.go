package core

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
)

// Tests of the lifespan chain (App and included routers): the cases of
// tests/test_router_events.py that the golden does not state, and the mutation
// guards for the rules (parent wins, reverse shutdown, state copies).

type chainRec struct {
	mu     sync.Mutex
	events []string
}

func (c *chainRec) add(s string) {
	c.mu.Lock()
	c.events = append(c.events, s)
	c.mu.Unlock()
}

func (c *chainRec) got() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return strings.Join(c.events, ",")
}

func chainLS(rec *chainRec, id string, st datastructures.State) LifespanFunc {
	return func(ctx context.Context, app *App) (datastructures.State, ShutdownFunc, error) {
		rec.add(id + "+")
		return st, func(context.Context) error { rec.add(id + "-"); return nil }, nil
	}
}

func TestRouterLifespanOrderAndReverseShutdown(t *testing.T) {
	t.Parallel()
	rec := &chainRec{}
	app := New(Lifespan(chainLS(rec, "app", nil)))
	r1 := NewRouter(Lifespan(chainLS(rec, "r1", nil)))
	r1a := NewRouter(Lifespan(chainLS(rec, "r1a", nil)))
	r2 := NewRouter(Lifespan(chainLS(rec, "r2", nil)))
	r1.IncludeRouter(r1a)
	app.IncludeRouter(r1)
	app.IncludeRouter(r2)
	ctx := context.Background()
	if err := app.Startup(ctx); err != nil {
		t.Fatal(err)
	}
	if err := app.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if got, want := rec.got(), "app+,r1+,r1a+,r2+,r2-,r1a-,r1-,app-"; got != want {
		t.Fatalf("events = %s, want %s", got, want)
	}
}

func TestRouterLifespanParentKeyWins(t *testing.T) {
	t.Parallel()
	app := New(Lifespan(func(context.Context, *App) (datastructures.State, ShutdownFunc, error) {
		return datastructures.State{"k": "app", "a": 1}, nil, nil
	}))
	r := NewRouter(Lifespan(func(context.Context, *App) (datastructures.State, ShutdownFunc, error) {
		return datastructures.State{"k": "router", "r": 2}, nil, nil
	}))
	app.IncludeRouter(r)
	if err := app.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := datastructures.State{"k": "app", "a": 1, "r": 2}
	if got := app.lifespan.state(); !reflect.DeepEqual(got, want) {
		t.Fatalf("state = %v, want %v", got, want)
	}
}

func TestLifespanStateIsCopied(t *testing.T) {
	t.Parallel()
	own := datastructures.State{"k": 1}
	app := New(Lifespan(func(context.Context, *App) (datastructures.State, ShutdownFunc, error) {
		return own, nil, nil
	}))
	app.AddRoute("/s", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		st := NewRequest(r).State()
		st["leak"] = true // must not reach the lifespan state or another request
		if _, ok := st["after"]; ok {
			w.WriteHeader(500)
		}
	}))
	if err := app.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	own["after"] = true // the lifespan's own map is not shared with the app
	for range 2 {
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, httptest.NewRequest("GET", "/s", nil))
		if rec.Code != 200 {
			t.Fatalf("status = %d: the state shares the map the lifespan returned", rec.Code)
		}
	}
	if _, ok := app.lifespan.state()["leak"]; ok {
		t.Fatal("a request changed the lifespan state")
	}
}

func TestLifespanRouterReceivesTheApp(t *testing.T) {
	t.Parallel()
	var got *App
	app := New()
	app.IncludeRouter(NewRouter(Lifespan(func(_ context.Context, a *App) (datastructures.State, ShutdownFunc, error) {
		got = a
		return nil, nil, nil
	})))
	if err := app.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got != app {
		t.Fatal("the router lifespan did not get the app")
	}
}

func TestRouterLifespanIsLive(t *testing.T) {
	t.Parallel()
	// A router included into a child after the child was included is part of the
	// chain (documented difference from FastAPI's include-time snapshot).
	rec := &chainRec{}
	app := New()
	child := NewRouter(Lifespan(chainLS(rec, "child", nil)))
	app.IncludeRouter(child)
	child.IncludeRouter(NewRouter(Lifespan(chainLS(rec, "late", nil))))
	if err := app.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	_ = app.Shutdown(context.Background())
	if got := rec.got(); got != "child+,late+,late-,child-" {
		t.Fatalf("events = %s", got)
	}
}

func TestRouterLifespanStartupFailureUnwinds(t *testing.T) {
	t.Parallel()
	rec := &chainRec{}
	boom := errors.New("boom")
	stopErr := errors.New("stop failed")
	app := New(Lifespan(func(context.Context, *App) (datastructures.State, ShutdownFunc, error) {
		return nil, func(context.Context) error { rec.add("app-"); return stopErr }, nil
	}))
	app.IncludeRouter(NewRouter(Lifespan(chainLS(rec, "r1", nil))))
	app.IncludeRouter(NewRouter(Lifespan(func(context.Context, *App) (datastructures.State, ShutdownFunc, error) {
		rec.add("r2+")
		return nil, func(context.Context) error { rec.add("r2-"); return nil }, boom
	})))
	app.IncludeRouter(NewRouter(Lifespan(chainLS(rec, "r3", nil))))
	err := app.Startup(context.Background())
	if !errors.Is(err, boom) || !errors.Is(err, stopErr) {
		t.Fatalf("Startup() = %v, want the startup error joined with the unwinding error", err)
	}
	if got, want := rec.got(), "r1+,r2+,r1-,app-"; got != want {
		t.Fatalf("events = %s, want %s (r3 never starts, r2's shutdown does not run)", got, want)
	}
	if app.lifespan.state() != nil {
		t.Fatal("state kept after a failed startup")
	}
	// A failed startup leaves the app startable again (it fails again here: the chain is the same).
	if err := app.Startup(context.Background()); errors.Is(err, errors.New("Startup called twice")) || err == nil {
		t.Fatalf("second Startup() = %v, want the chain's startup error", err)
	}
}

func TestStartupFailureUnwindIgnoresCancelledContext(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	var stopCtxErr error
	app := New(Lifespan(func(context.Context, *App) (datastructures.State, ShutdownFunc, error) {
		return nil, func(c context.Context) error { stopCtxErr = c.Err(); return nil }, nil
	}))
	app.IncludeRouter(NewRouter(Lifespan(func(context.Context, *App) (datastructures.State, ShutdownFunc, error) {
		cancel() // the startup context ends, which is why the lifespan fails
		return nil, nil, ctx.Err()
	})))
	if err := app.Startup(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Startup() = %v", err)
	}
	if stopCtxErr != nil {
		t.Fatalf("the unwinding shutdown got a cancelled context: %v", stopCtxErr)
	}
}

func TestShutdownRunsEveryStopAndJoinsErrors(t *testing.T) {
	t.Parallel()
	rec := &chainRec{}
	e1, e2 := errors.New("e1"), errors.New("e2")
	mk := func(id string, err error) LifespanOption {
		return Lifespan(func(context.Context, *App) (datastructures.State, ShutdownFunc, error) {
			return nil, func(context.Context) error { rec.add(id + "-"); return err }, nil
		})
	}
	app := New(mk("app", e2))
	app.IncludeRouter(NewRouter(mk("r1", e1)))
	app.IncludeRouter(NewRouter(mk("r2", nil)))
	if err := app.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	err := app.Shutdown(context.Background())
	if !errors.Is(err, e1) || !errors.Is(err, e2) {
		t.Fatalf("Shutdown() = %v, want both errors", err)
	}
	if got := rec.got(); got != "r2-,r1-,app-" {
		t.Fatalf("events = %s", got)
	}
	// The failure did not leave the app "running".
	if err := app.Startup(context.Background()); err != nil {
		t.Fatalf("restart after a failed shutdown: %v", err)
	}
}

func TestRouterLifespanPanicBecomesStartupError(t *testing.T) {
	t.Parallel()
	rec := &chainRec{}
	app := New(Lifespan(chainLS(rec, "app", nil)))
	app.IncludeRouter(NewRouter(Lifespan(func(context.Context, *App) (datastructures.State, ShutdownFunc, error) {
		panic("kaboom")
	})))
	err := app.Startup(context.Background())
	if err == nil || !strings.Contains(err.Error(), "kaboom") {
		t.Fatalf("Startup() = %v", err)
	}
	if got := rec.got(); got != "app+,app-" {
		t.Fatalf("events = %s", got)
	}
}

func TestRouterWithoutLifespanOptionIsSkipped(t *testing.T) {
	t.Parallel()
	rec := &chainRec{}
	app := New()
	mid := NewRouter(Lifespan(nil))
	mid.IncludeRouter(NewRouter(Lifespan(chainLS(rec, "leaf", nil))))
	app.IncludeRouter(mid)
	if err := app.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	_ = app.Shutdown(context.Background())
	if got := rec.got(); got != "leaf+,leaf-" {
		t.Fatalf("events = %s", got)
	}
}

func TestSameRouterIncludedTwiceRunsTwice(t *testing.T) {
	t.Parallel()
	rec := &chainRec{}
	r := NewRouter(Lifespan(chainLS(rec, "r", nil)))
	app := New()
	app.IncludeRouter(r)
	app.IncludeRouter(r, Prefix("/again"))
	if err := app.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	_ = app.Shutdown(context.Background())
	if got := rec.got(); got != "r+,r+,r-,r-" {
		t.Fatalf("events = %s", got)
	}
}

func TestLifespanChainConcurrent(t *testing.T) {
	t.Parallel()
	app := New(Lifespan(func(context.Context, *App) (datastructures.State, ShutdownFunc, error) {
		return datastructures.State{"a": 1}, nil, nil
	}))
	app.IncludeRouter(NewRouter(Lifespan(func(context.Context, *App) (datastructures.State, ShutdownFunc, error) {
		return datastructures.State{"b": 2}, nil, nil
	})))
	app.AddRoute("/s", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = NewRequest(r).State()["a"]
	}))
	ctx := context.Background()
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 50 {
				_ = app.Startup(ctx)
				_ = app.Shutdown(ctx)
			}
		})
		wg.Go(func() {
			for range 200 {
				rec := httptest.NewRecorder()
				app.ServeHTTP(rec, httptest.NewRequest("GET", "/s", nil))
			}
		})
	}
	wg.Wait()
}

func TestAppSatisfiesLifespanInterface(t *testing.T) {
	t.Parallel()
	// uvicorn.Lifespan and fastapitest.Lifespan are structural.
	var _ interface {
		Startup(context.Context) error
		Shutdown(context.Context) error
	} = (*App)(nil)
}
