package fastapitest_test

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

type events struct {
	mu sync.Mutex
	ev []string
}

func (e *events) add(s string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.ev = append(e.ev, s)
}

func (e *events) get() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.ev...)
}

func lifespanApp(ev *events, startErr error) *fastapi.App {
	app := fastapi.New(fastapi.Lifespan(func(ctx context.Context, app *fastapi.App) (fastapi.State, fastapi.ShutdownFunc, error) {
		ev.add("startup")
		if startErr != nil {
			return nil, nil, startErr
		}
		return fastapi.State{"db": "pool"}, func(ctx context.Context) error {
			ev.add("shutdown")
			return nil
		}, nil
	}))
	app.AddRoute("/state", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ev.add("request")
		v, _ := fastapi.NewRequest(r).State().Map()["db"].(string)
		_, _ = w.Write([]byte(v))
	}))
	return app
}

// `with TestClient(app)`: the lifespan runs around the test.
func TestLifespanRunsByDefault(t *testing.T) {
	t.Parallel()
	ev := &events{}
	ft := expect(t, func(ft *fakeTB) {
		c := fastapitest.New(ft, lifespanApp(ev, nil))
		if got := ev.get(); len(got) != 1 || got[0] != "startup" {
			t.Errorf("after New: %v", got)
		}
		c.Get("/state").AssertText("pool")
		c.Get("/state").AssertText("pool")
	})
	if ft.Failed() {
		t.Fatal(ft.messages())
	}
	want := []string{"startup", "request", "request", "shutdown"}
	if got := ev.get(); !equal(got, want) {
		t.Fatalf("events = %v, want %v", got, want)
	}
}

func TestExplicitWithLifespanIsTheDefault(t *testing.T) {
	t.Parallel()
	ev := &events{}
	ft := expect(t, func(ft *fakeTB) {
		fastapitest.New(ft, lifespanApp(ev, nil), fastapitest.WithLifespan()).Get("/state").AssertText("pool")
	})
	if got := ev.get(); ft.Failed() || !equal(got, []string{"startup", "request", "shutdown"}) {
		t.Fatalf("events = %v %s", got, ft.messages())
	}
}

func TestNoLifespan(t *testing.T) {
	t.Parallel()
	ev := &events{}
	ft := expect(t, func(ft *fakeTB) {
		// Without a lifespan the app state of the lifespan function is not there.
		fastapitest.New(ft, lifespanApp(ev, nil), fastapitest.NoLifespan()).Get("/state").AssertText("")
	})
	if got := ev.get(); ft.Failed() || !equal(got, []string{"request"}) {
		t.Fatalf("events = %v %s", got, ft.messages())
	}
}

func TestExplicitCloseRunsTheShutdownOnce(t *testing.T) {
	t.Parallel()
	ev := &events{}
	ft := expect(t, func(ft *fakeTB) {
		c := fastapitest.New(ft, lifespanApp(ev, nil))
		c.Get("/state")
		c.Close()
		if got := ev.get(); !equal(got, []string{"startup", "request", "shutdown"}) {
			t.Errorf("after Close: %v", got)
		}
		c.Close()
	})
	if ft.Failed() || !equal(ev.get(), []string{"startup", "request", "shutdown"}) {
		t.Fatalf("events = %v %s", ev.get(), ft.messages())
	}
}

// test_error_on_startup
func TestStartupErrorFailsTheTest(t *testing.T) {
	t.Parallel()
	ev := &events{}
	mustFail(t, "Startup error", func(ft *fakeTB) {
		fastapitest.New(ft, lifespanApp(ev, errors.New("Startup error")))
	})
	if got := ev.get(); !equal(got, []string{"startup"}) {
		t.Fatalf("events = %v (no shutdown after a failed startup)", got)
	}
}

func TestShutdownErrorFailsTheTest(t *testing.T) {
	t.Parallel()
	app := fastapi.New(fastapi.Lifespan(func(ctx context.Context, app *fastapi.App) (fastapi.State, fastapi.ShutdownFunc, error) {
		return nil, func(context.Context) error { return errors.New("shutdown broke") }, nil
	}))
	ft := expect(t, func(ft *fakeTB) { fastapitest.New(ft, app) })
	if !ft.Failed() {
		t.Fatal("a failing shutdown must fail the test")
	}
}

// A handler that is not an App has no lifespan; New serves it as is.
func TestPlainHandlerHasNoLifespan(t *testing.T) {
	t.Parallel()
	fastapitest.New(t, echo()).Get("/").AssertStatus(200)
}

type customLifespan struct {
	http.Handler
	ev *events
}

func (c customLifespan) Startup(context.Context) error  { c.ev.add("startup"); return nil }
func (c customLifespan) Shutdown(context.Context) error { c.ev.add("shutdown"); return nil }

// Any handler with Startup and Shutdown (fastapitest.Lifespan, uvicorn.Lifespan)
// gets its lifespan run.
func TestAnyLifespanImplementation(t *testing.T) {
	t.Parallel()
	ev := &events{}
	var _ fastapitest.Lifespan = customLifespan{}
	ft := expect(t, func(ft *fakeTB) {
		fastapitest.New(ft, customLifespan{echo(), ev}).Get("/")
	})
	if ft.Failed() || !equal(ev.get(), []string{"startup", "shutdown"}) {
		t.Fatalf("events = %v %s", ev.get(), ft.messages())
	}
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Several clients of one app share a lifespan: App.Startup refuses to run twice,
// and a helper that makes a client per call must keep working.
func TestClientsOfOneAppShareTheLifespan(t *testing.T) {
	t.Parallel()
	ev := &events{}
	app := lifespanApp(ev, nil)
	ft := expect(t, func(ft *fakeTB) {
		a := fastapitest.New(ft, app)
		b := fastapitest.New(ft, app)
		a.Get("/state").AssertText("pool")
		a.Close()
		// The lifespan is still running for b.
		b.Get("/state").AssertText("pool")
		b.Close()
	})
	if ft.Failed() {
		t.Fatal(ft.messages())
	}
	want := []string{"startup", "request", "request", "shutdown"}
	if got := ev.get(); !equal(got, want) {
		t.Fatalf("events = %v, want %v", got, want)
	}
	// The app can run a lifespan again afterwards.
	ft = expect(t, func(ft *fakeTB) { fastapitest.New(ft, app).Get("/state").AssertText("pool") })
	if ft.Failed() {
		t.Fatal(ft.messages())
	}
	if got := ev.get(); len(got) != 7 || got[4] != "startup" || got[6] != "shutdown" {
		t.Fatalf("events = %v", got)
	}
}

func TestParallelClientsOfOneApp(t *testing.T) {
	t.Parallel()
	ev := &events{}
	app := lifespanApp(ev, nil)
	t.Run("group", func(t *testing.T) {
		for range 8 {
			t.Run("c", func(t *testing.T) {
				t.Parallel()
				fastapitest.New(t, app).Get("/state").AssertText("pool")
			})
		}
	})
	// Each client may start the lifespan again after the previous ones all closed,
	// but never twice at once: every startup is followed by its shutdown.
	depth := 0
	for _, e := range ev.get() {
		switch e {
		case "startup":
			depth++
		case "shutdown":
			depth--
		}
		if depth < 0 || depth > 1 {
			t.Fatalf("events out of order: %v", ev.get())
		}
	}
	if depth != 0 {
		t.Fatalf("lifespan left running: %v", ev.get())
	}
}

func TestStartupFailureDoesNotLeakTheEntry(t *testing.T) {
	t.Parallel()
	ev := &events{}
	app := lifespanApp(ev, errors.New("nope"))
	for range 2 {
		mustFail(t, "nope", func(ft *fakeTB) { fastapitest.New(ft, app) })
	}
}
