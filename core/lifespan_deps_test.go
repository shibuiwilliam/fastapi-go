package core

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/core/di"
)

// Lifespan-scoped dependencies (P3-05; FastAPI: Depends(scope="lifespan"),
// APIRouter._lifespan_dependencies and the lifespan branch of solve_dependencies in
// fastapi/routing.py and fastapi/dependencies/utils.py; tests/test_dependency_lifespan.py).
// They are resolved by Startup, shared by every request and route, and cleaned up by
// Shutdown. The golden test (di_lifespan_golden_test.go) compares what FastAPI does.

type (
	ldPool  struct{ id int }
	ldCache struct{ pool *ldPool }
	ldOther struct{ n int }
	ldConf  string
)

type ldNoIn = struct{}

// ldOpts is the registration option that makes a provider lifespan scoped.
var ldLife = di.ProvideScope(di.ScopeLifespan)

func ldStartup(t testing.TB, a *App) {
	t.Helper()
	if err := a.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Shutdown(context.Background()) })
}

func ldGet(a *App, target string) (int, string, *collector) {
	rec, c := plDo(a, "GET", target, "")
	return rec.Code, rec.Body.String(), c
}

// One instance, built at Startup before any request, shared by every request and
// every route (test_nested_lifespan_dependencies).
func TestLifespanDependencySharedByRequestsAndRoutes(t *testing.T) {
	t.Parallel()
	var built atomic.Int32
	a := New()
	Provide(a, func(context.Context, ldNoIn) (*ldPool, error) {
		return &ldPool{id: int(built.Add(1))}, nil
	}, ldLife)
	type in struct {
		P *ldPool `depends:""`
	}
	var seen sync.Map
	h := func(_ context.Context, in in) (int, error) {
		seen.Store(in.P, true)
		return in.P.id, nil
	}
	Get(a, "/a", h, Name("a"))
	Get(a, "/b", h, Name("b"))
	r := NewRouter()
	Get(r, "/c", h, Name("c"))
	a.IncludeRouter(r, Prefix("/inc"))

	if built.Load() != 0 {
		t.Fatalf("built before Startup: %d", built.Load())
	}
	ldStartup(t, a)
	if built.Load() != 1 {
		t.Fatalf("built = %d after Startup, want 1", built.Load())
	}
	for _, target := range []string{"/a", "/b", "/inc/c", "/a", "/b"} {
		if code, body, _ := ldGet(a, target); code != 200 || body != "1" {
			t.Fatalf("%s = %d %q", target, code, body)
		}
	}
	n := 0
	seen.Range(func(_, _ any) bool { n++; return true })
	if n != 1 || built.Load() != 1 {
		t.Fatalf("%d distinct values, built %d times", n, built.Load())
	}
}

// Without Startup there is nothing to share: the request fails with a server error
// that says so, both before Startup and after Shutdown, and the provider does not run
// for the request (FastAPI: DependencyScopeError "was not initialized ... In tests,
// use TestClient as a context manager"; test_lifespan_dependency_requires_active_lifespan).
func TestLifespanDependencyRequiresAnActiveLifespan(t *testing.T) {
	t.Parallel()
	var built atomic.Int32
	a := New()
	Provide(a, func(context.Context, ldNoIn) (*ldPool, error) {
		built.Add(1)
		return &ldPool{}, nil
	}, ldLife)
	Get(a, "/x", func(_ context.Context, in struct {
		P *ldPool `depends:""`
	}) (string, error) {
		return "ok", nil
	}, Name("x"))
	check := func(when string) {
		t.Helper()
		code, body, c := ldGet(a, "/x")
		if code != 500 || body != "Internal Server Error" || len(c.errs) != 1 ||
			!strings.Contains(c.errs[0].Error(), "was not initialized") ||
			!strings.Contains(c.errs[0].Error(), "Startup") {
			t.Fatalf("%s: = %d %q %v", when, code, body, c.errs)
		}
	}
	check("before Startup")
	if err := a.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	if code, body, _ := ldGet(a, "/x"); code != 200 || body != `"ok"` {
		t.Fatalf("running = %d %q", code, body)
	}
	if err := a.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	check("after Shutdown")
	if built.Load() != 1 {
		t.Fatalf("built = %d, want 1 (a request never builds a lifespan dependency)", built.Load())
	}
}

// A mounted sub-application is another App: its lifespan dependencies are not started
// by the parent's Startup (Starlette's Mount does not run the lifespan), so a request to
// it fails (test_lifespan_dependency_requires_active_lifespan, "client.get('/child/')").
func TestLifespanDependencyOfAMountedAppIsNotStartedByTheParent(t *testing.T) {
	t.Parallel()
	mk := func() *App {
		a := New()
		Provide(a, func(context.Context, ldNoIn) (ldConf, error) { return "value", nil }, ldLife)
		Get(a, "/", func(_ context.Context, in struct {
			C ldConf `depends:""`
		}) (string, error) {
			return string(in.C), nil
		}, Name("root"))
		return a
	}
	app, child := mk(), mk()
	app.Mount("/child", child)
	ldStartup(t, app)
	if code, body, _ := ldGet(app, "/"); code != 200 || body != `"value"` {
		t.Fatalf("/ = %d %q", code, body)
	}
	code, _, c := ldGet(app, "/child/")
	if code != 500 || len(c.errs) != 1 || !strings.Contains(c.errs[0].Error(), "was not initialized") {
		t.Fatalf("/child/ = %d %v", code, c.errs)
	}
	// Started on its own, it works.
	ldStartup(t, child)
	if code, body, _ := ldGet(app, "/child/"); code != 200 || body != `"value"` {
		t.Fatalf("/child/ after its own Startup = %d %q", code, body)
	}
}

// The order of events: the dependencies are resolved before the lifespan chain runs and
// cleaned up after its shutdown part (test_including_fastapi_router_initializes_lifespan_dependency_once:
// ["open", "child startup"] and ["child shutdown", "close"]).
func TestLifespanDependenciesAroundTheLifespanChain(t *testing.T) {
	t.Parallel()
	log := &diLog{}
	a := New(Lifespan(func(context.Context, *App) (datastructures.State, ShutdownFunc, error) {
		log.add("app startup")
		return nil, func(context.Context) error { log.add("app shutdown"); return nil }, nil
	}))
	r := NewRouter(Lifespan(func(context.Context, *App) (datastructures.State, ShutdownFunc, error) {
		log.add("router startup")
		return nil, func(context.Context) error { log.add("router shutdown"); return nil }, nil
	}))
	ProvideWithCleanup(a, func(context.Context, ldNoIn) (*ldPool, di.Cleanup, error) {
		log.add("open")
		return &ldPool{}, func(_ context.Context, err error) error {
			if err != nil {
				log.add("close with " + err.Error())
			} else {
				log.add("close")
			}
			return nil
		}, nil
	}, ldLife)
	Get(r, "/x", func(_ context.Context, in struct {
		P *ldPool `depends:""`
	}) (string, error) {
		return "ok", nil
	}, Name("x"))
	a.IncludeRouter(r)
	if err := a.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(log.all(), ","); got != "open,app startup,router startup" {
		t.Fatalf("after Startup: %s", got)
	}
	if err := a.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(log.all(), ","); got != "open,app startup,router startup,router shutdown,app shutdown,close" {
		t.Fatalf("after Shutdown: %s", got)
	}
}

// The cleanups run in reverse of the order FastAPI resolves them (depth first, declaration
// order): FastAPI's exit stack gets A, B (which needs A), C, so they close C, B, A. The
// startup runs the independent ones concurrently, but the cleanup order is the same.
func TestLifespanCleanupOrderIsTheReverseOfSequentialResolution(t *testing.T) {
	t.Parallel()
	type (
		dA struct{}
		dB struct{}
		dC struct{}
		dD struct{}
	)
	log := &diLog{}
	mk := func(name string) di.Cleanup {
		return func(_ context.Context, err error) error {
			if err != nil {
				return fmt.Errorf("%s saw %w", name, err)
			}
			log.add("close " + name)
			return nil
		}
	}
	a := New()
	ProvideWithCleanup(a, func(context.Context, ldNoIn) (dA, di.Cleanup, error) {
		log.add("open A")
		return dA{}, mk("A"), nil
	}, ldLife)
	ProvideWithCleanup(a, func(_ context.Context, in struct {
		A dA `depends:""`
	}) (dB, di.Cleanup, error) {
		log.add("open B")
		return dB{}, mk("B"), nil
	}, ldLife)
	ProvideWithCleanup(a, func(context.Context, ldNoIn) (dC, di.Cleanup, error) {
		log.add("open C")
		return dC{}, mk("C"), nil
	}, ldLife)
	ProvideWithCleanup(a, func(_ context.Context, in struct {
		C dC `depends:""`
		B dB `depends:""`
	}) (dD, di.Cleanup, error) {
		log.add("open D")
		return dD{}, mk("D"), nil
	}, ldLife)
	Get(a, "/x", func(_ context.Context, in struct {
		D dD `depends:""`
	}) (string, error) {
		return "ok", nil
	}, Name("x"))
	if err := a.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	opened := log.all()
	pos := map[string]int{}
	for i, s := range opened {
		pos[strings.TrimPrefix(s, "open ")] = i
	}
	if len(opened) != 4 || pos["B"] < pos["A"] || pos["D"] < pos["B"] || pos["D"] < pos["C"] {
		t.Fatalf("startup = %v: a dependency must open before the one that needs it", opened)
	}
	log.items = nil
	if err := a.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Resolution order of the route: D needs C, then B (which needs A): C, A, B, D.
	if got := strings.Join(log.all(), ","); got != "close D,close B,close A,close C" {
		t.Fatalf("shutdown = %s", got)
	}
}

// Independent lifespan dependencies are resolved at the same time: each waits for the
// other, which a sequential startup could never get past. One that needs another waits
// for it.
func TestLifespanDependenciesResolveInParallel(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		type (
			pa struct{}
			pb struct{}
			pc struct{}
		)
		aIn, bIn := make(chan struct{}), make(chan struct{})
		var aDone, bDone atomic.Bool
		// wait returns when the other dependency has started; a sequential startup never
		// gets there (the fake clock runs out first).
		wait := func(other chan struct{}) error {
			select {
			case <-other:
				return nil
			case <-time.After(5 * time.Second):
				return errors.New("the other dependency did not start: the startup is sequential")
			}
		}
		a := New()
		Provide(a, func(context.Context, ldNoIn) (pa, error) {
			defer aDone.Store(true)
			close(aIn)
			return pa{}, wait(bIn)
		}, ldLife)
		Provide(a, func(context.Context, ldNoIn) (pb, error) {
			defer bDone.Store(true)
			close(bIn)
			return pb{}, wait(aIn)
		}, ldLife)
		var cSawBoth atomic.Bool
		Provide(a, func(_ context.Context, in struct {
			A pa `depends:""`
			B pb `depends:""`
		}) (pc, error) {
			// Both finished before this one started.
			cSawBoth.Store(aDone.Load() && bDone.Load())
			return pc{}, nil
		}, ldLife)
		Get(a, "/x", func(_ context.Context, in struct {
			C pc `depends:""`
		}) (string, error) {
			return "ok", nil
		}, Name("x"))
		if err := a.Startup(context.Background()); err != nil {
			t.Fatal(err)
		}
		defer a.Shutdown(context.Background())
		if !cSawBoth.Load() {
			t.Fatal("the dependent ran before its dependencies")
		}
	})
}

// Every error of the startup is reported, joined; the dependencies that did resolve are
// cleaned up (with the error in flight), the ones that depend on a failed one are not run,
// and the lifespan chain does not start.
func TestLifespanDependencyStartupFailures(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		type (
			ok1   struct{}
			bad1  struct{}
			bad2  struct{}
			after struct{}
		)
		e1, e2 := errors.New("bad1 failed"), errors.New("bad2 failed")
		log := &diLog{}
		var chainRan atomic.Bool
		a := New(Lifespan(func(context.Context, *App) (datastructures.State, ShutdownFunc, error) {
			chainRan.Store(true)
			return nil, nil, nil
		}))
		okOpen := make(chan struct{})
		var okOnce sync.Once
		ProvideWithCleanup(a, func(context.Context, ldNoIn) (ok1, di.Cleanup, error) {
			defer okOnce.Do(func() { close(okOpen) })
			return ok1{}, func(_ context.Context, err error) error {
				log.add(fmt.Sprintf("close ok1 (err=%v)", err != nil && errors.Is(err, e1)))
				return nil
			}, nil
		}, ldLife)
		barrier := make(chan struct{})
		var started atomic.Int32
		rendezvous := func() {
			<-okOpen // the dependency that resolves is open before the others fail
			if started.Add(1) == 2 {
				close(barrier)
			}
			<-barrier // both fail together
		}
		Provide(a, func(context.Context, ldNoIn) (bad1, error) { rendezvous(); return bad1{}, e1 }, ldLife)
		Provide(a, func(context.Context, ldNoIn) (bad2, error) { rendezvous(); return bad2{}, e2 }, ldLife)
		var afterRan atomic.Bool
		Provide(a, func(_ context.Context, in struct {
			B bad1 `depends:""`
		}) (after, error) {
			afterRan.Store(true)
			return after{}, nil
		}, ldLife)
		Get(a, "/x", func(_ context.Context, in struct {
			O ok1   `depends:""`
			B bad1  `depends:""`
			C bad2  `depends:""`
			D after `depends:""`
		}) (string, error) {
			return "ok", nil
		}, Name("x"))
		err := a.Startup(context.Background())
		if !errors.Is(err, e1) || !errors.Is(err, e2) {
			t.Fatalf("Startup = %v, want both errors", err)
		}
		if afterRan.Load() || chainRan.Load() {
			t.Fatalf("dependent ran %v, chain ran %v", afterRan.Load(), chainRan.Load())
		}
		if got := log.all(); len(got) != 1 || got[0] != "close ok1 (err=true)" {
			t.Fatalf("cleanups = %v", got)
		}
		// The app is not running: a request is an uninitialised lifespan, Shutdown is a no-op,
		// and a second Startup is allowed.
		if code, _, _ := ldGet(a, "/x"); code != 500 {
			t.Fatalf("request after a failed Startup = %d", code)
		}
		if err := a.Shutdown(context.Background()); err != nil {
			t.Fatal(err)
		}
		// Which of the independent failures is seen first depends on timing.
		if err := a.Startup(context.Background()); !errors.Is(err, e1) && !errors.Is(err, e2) {
			t.Fatalf("second Startup = %v", err)
		}
	})
}

// A lifespan function that fails after the dependencies resolved: the dependencies are
// cleaned up, with that error in flight (FastAPI: the exception goes through the exit
// stack of the dependencies).
func TestLifespanChainFailureCleansUpTheDependencies(t *testing.T) {
	t.Parallel()
	boom := errors.New("lifespan boom")
	var got atomic.Pointer[error]
	a := New(Lifespan(func(context.Context, *App) (datastructures.State, ShutdownFunc, error) {
		return nil, nil, boom
	}))
	ProvideWithCleanup(a, func(context.Context, ldNoIn) (*ldPool, di.Cleanup, error) {
		return &ldPool{}, func(_ context.Context, err error) error { got.Store(&err); return nil }, nil
	}, ldLife)
	Get(a, "/x", func(_ context.Context, in struct {
		P *ldPool `depends:""`
	}) (string, error) {
		return "ok", nil
	}, Name("x"))
	if err := a.Startup(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("Startup = %v", err)
	}
	if p := got.Load(); p == nil || !errors.Is(*p, boom) {
		t.Fatalf("cleanup saw %v, want the lifespan error", p)
	}
}

// A provider that panics is an error of Startup, not a crash; so is a Resolve hook.
func TestLifespanDependencyPanicIsAnError(t *testing.T) {
	t.Parallel()
	a := New()
	Provide(a, func(context.Context, ldNoIn) (*ldPool, error) { panic("provider exploded") }, ldLife)
	Get(a, "/x", func(_ context.Context, in struct {
		P *ldPool `depends:""`
	}) (string, error) {
		return "ok", nil
	}, Name("x"))
	err := a.Startup(context.Background())
	if err == nil || !strings.Contains(err.Error(), "provider exploded") || !strings.Contains(err.Error(), "panicked") {
		t.Fatalf("Startup = %v", err)
	}
}

// The context of Startup reaches the providers, and a done context stops the startup.
func TestLifespanDependencyContext(t *testing.T) {
	t.Parallel()
	type ctxKey struct{}
	a := New()
	var got atomic.Value
	Provide(a, func(ctx context.Context, _ ldNoIn) (ldConf, error) {
		got.Store(ctx.Value(ctxKey{}))
		return "x", nil
	}, ldLife)
	Get(a, "/x", func(_ context.Context, in struct {
		C ldConf `depends:""`
	}) (string, error) {
		return "ok", nil
	}, Name("x"))
	if err := a.Startup(context.WithValue(context.Background(), ctxKey{}, "v")); err != nil {
		t.Fatal(err)
	}
	if got.Load() != "v" {
		t.Fatalf("provider ctx value = %v", got.Load())
	}
	_ = a.Shutdown(context.Background())

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := a.Startup(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Startup with a cancelled context = %v", err)
	}
}

// Startup after Shutdown builds new instances.
func TestLifespanDependencyRestart(t *testing.T) {
	t.Parallel()
	var built, closed atomic.Int32
	a := New()
	ProvideWithCleanup(a, func(context.Context, ldNoIn) (*ldPool, di.Cleanup, error) {
		return &ldPool{id: int(built.Add(1))}, func(context.Context, error) error { closed.Add(1); return nil }, nil
	}, ldLife)
	Get(a, "/x", func(_ context.Context, in struct {
		P *ldPool `depends:""`
	}) (int, error) {
		return in.P.id, nil
	}, Name("x"))
	for i := 1; i <= 3; i++ {
		if err := a.Startup(context.Background()); err != nil {
			t.Fatal(err)
		}
		if code, body, _ := ldGet(a, "/x"); code != 200 || body != fmt.Sprint(i) {
			t.Fatalf("run %d: = %d %q", i, code, body)
		}
		if err := a.Shutdown(context.Background()); err != nil {
			t.Fatal(err)
		}
		if closed.Load() != int32(i) {
			t.Fatalf("closed = %d after run %d", closed.Load(), i)
		}
	}
}

// What Startup resolves is what the requests use: an override that is set before
// Startup replaces the provider, together with its own lifespan dependencies, and takes
// the scope of the provider it replaces (test_overrides_are_resolved_at_startup).
func TestLifespanOverridesAreAppliedAtStartup(t *testing.T) {
	t.Parallel()
	log := &diLog{}
	a := New()
	Provide(a, func(context.Context, ldNoIn) (ldConf, error) {
		log.add("original conf")
		return "orig", nil
	}, ldLife)
	Provide(a, func(_ context.Context, in struct {
		C ldConf `depends:""`
	}) (*ldPool, error) {
		log.add("original pool")
		return &ldPool{}, nil
	}) // not a lifespan provider: it runs for each request
	Get(a, "/x", func(_ context.Context, in struct {
		P *ldPool `depends:""`
		C ldConf  `depends:""`
	}) (string, error) {
		return string(in.C), nil
	}, Name("x"))

	// The override of the lifespan provider has no scope of its own.
	Override[ldConf](a, func(context.Context, ldNoIn) (ldConf, error) {
		log.add("override conf")
		return "fake", nil
	})
	Override[*ldPool](a, func(_ context.Context, in struct {
		C ldConf `depends:"scope=lifespan"`
	}) (*ldPool, error) {
		log.add("override pool")
		return &ldPool{}, nil
	})
	ldStartup(t, a)
	if got := strings.Join(log.all(), ","); got != "override conf" {
		t.Fatalf("startup ran %s, want only the override of the lifespan dependency", got)
	}
	for range 2 {
		if code, body, _ := ldGet(a, "/x"); code != 200 || body != `"fake"` {
			t.Fatalf("= %d %q", code, body)
		}
	}
	// The pool override is not lifespan scoped: it runs per request.
	if got := strings.Join(log.all(), ","); got != "override conf,override pool,override pool" {
		t.Fatalf("log = %s", got)
	}
}

// A lifespan dependency that is overridden after Startup cannot be replaced (the value
// was resolved at Startup): the request fails with a server error that says to override
// before Startup, instead of serving the stale value (FastAPI would serve the stale value
// silently: the lifespan branch is checked before overrides).
func TestLifespanOverrideAfterStartupIsAnError(t *testing.T) {
	t.Parallel()
	a := New()
	Provide(a, func(context.Context, ldNoIn) (ldConf, error) { return "orig", nil }, ldLife)
	Get(a, "/x", func(_ context.Context, in struct {
		C ldConf `depends:""`
	}) (string, error) {
		return string(in.C), nil
	}, Name("x"))
	ldStartup(t, a)
	OverrideValue[ldConf](a, "fake")
	// The override of a type that has a lifespan provider takes over its scope; its value is
	// not part of what Startup resolved.
	code, _, c := ldGet(a, "/x")
	if code != 500 || len(c.errs) != 1 || !strings.Contains(c.errs[0].Error(), "Override") ||
		!strings.Contains(c.errs[0].Error(), "before Startup") {
		t.Fatalf("= %d %v", code, c.errs)
	}
	a.ClearOverrides()
	if code, body, _ := ldGet(a, "/x"); code != 200 || body != `"orig"` {
		t.Fatalf("after ClearOverrides = %d %q", code, body)
	}
}

// The dependencies come from every route of the App: those of included routers (at any
// depth) too. A type that two routers resolve to different providers gives two lifespan
// dependencies; one provider used by many routes gives one. Mounted apps and webhooks are
// not part of it.
func TestLifespanDependenciesAreCollectedFromEveryRoute(t *testing.T) {
	t.Parallel()
	var shared, perRouter1, perRouter2, hook atomic.Int32
	a := New()
	Provide(a, func(context.Context, ldNoIn) (ldOther, error) {
		return ldOther{n: int(shared.Add(1))}, nil
	}, ldLife)
	type in struct {
		O ldOther `depends:""`
	}
	h := func(_ context.Context, in in) (int, error) { return in.O.n, nil }
	Get(a, "/top", h, Name("top"))

	r1 := NewRouter()
	Provide(r1, func(context.Context, ldNoIn) (ldOther, error) {
		return ldOther{n: 100 + int(perRouter1.Add(1))}, nil
	}, ldLife)
	Get(r1, "/one", h, Name("one"))
	inner := NewRouter()
	Get(inner, "/deep", h, Name("deep"))
	r1.IncludeRouter(inner, Prefix("/inner"))
	a.IncludeRouter(r1, Prefix("/r1"))

	r2 := NewRouter()
	Provide(r2, func(context.Context, ldNoIn) (ldOther, error) {
		return ldOther{n: 200 + int(perRouter2.Add(1))}, nil
	}, ldLife)
	Get(r2, "/two", h, Name("two"))
	a.IncludeRouter(r2, Prefix("/r2"))

	// A webhook is documentation: it is never served.
	Post(a.Webhooks(), "newItem", func(_ context.Context, in struct {
		C ldConf `depends:""`
	}) (string, error) {
		return "", nil
	}, Name("hook"))
	Provide(a.Webhooks(), func(context.Context, ldNoIn) (ldConf, error) {
		hook.Add(1)
		return "x", nil
	}, ldLife)

	sub := New()
	Provide(sub, func(context.Context, ldNoIn) (ldOther, error) { return ldOther{n: 999}, nil }, ldLife)
	Get(sub, "/s", h, Name("s"))
	a.Mount("/sub", sub)

	ldStartup(t, a)
	if shared.Load() != 1 || perRouter1.Load() != 1 || perRouter2.Load() != 1 || hook.Load() != 0 {
		t.Fatalf("built: app %d, r1 %d, r2 %d, webhook %d", shared.Load(), perRouter1.Load(), perRouter2.Load(), hook.Load())
	}
	for target, want := range map[string]string{
		"/top": "1", "/r1/one": "101", "/r1/inner/deep": "101", "/r2/two": "201",
	} {
		if code, body, _ := ldGet(a, target); code != 200 || body != want {
			t.Fatalf("%s = %d %q, want %s", target, code, body, want)
		}
	}
	if code, _, _ := ldGet(a, "/sub/s"); code != 500 {
		t.Fatalf("/sub/s = %d, want 500 (not started)", code)
	}
}

// A dependency that the routes do not use is not started, and one that only a
// non-lifespan dependency uses is (FastAPI: "Its children may need startup").
func TestLifespanDependencyBehindARequestDependency(t *testing.T) {
	t.Parallel()
	type req struct{ conf ldConf }
	var confBuilt, unusedBuilt atomic.Int32
	a := New()
	Provide(a, func(context.Context, ldNoIn) (ldConf, error) { confBuilt.Add(1); return "c", nil }, ldLife)
	Provide(a, func(context.Context, ldNoIn) (ldOther, error) { unusedBuilt.Add(1); return ldOther{}, nil }, ldLife)
	Provide(a, func(_ context.Context, in struct {
		C ldConf `depends:""`
	}) (req, error) {
		return req{conf: in.C}, nil
	})
	Get(a, "/x", func(_ context.Context, in struct {
		R req `depends:""`
	}) (string, error) {
		return string(in.R.conf), nil
	}, Name("x"))
	ldStartup(t, a)
	if confBuilt.Load() != 1 || unusedBuilt.Load() != 0 {
		t.Fatalf("built conf %d, unused %d", confBuilt.Load(), unusedBuilt.Load())
	}
	for range 3 {
		if code, body, _ := ldGet(a, "/x"); code != 200 || body != `"c"` {
			t.Fatalf("= %d %q", code, body)
		}
	}
	if confBuilt.Load() != 1 {
		t.Fatalf("conf built %d times", confBuilt.Load())
	}
}

// A lifespan dependency may need a fixed value (ProvideValue is not a request thing),
// a struct dependency can be one with DepScope / the tag, and a lifespan struct
// dependency's Resolve and Cleanup hooks run at Startup and Shutdown.
type ldHooked struct {
	Conf ldConf `depends:"scope=lifespan"`
	n    int
}

var (
	ldHookLog   = &diLog{}
	ldHookBuilt atomic.Int32
)

func (h *ldHooked) Resolve(context.Context) error {
	h.n = int(ldHookBuilt.Add(1))
	ldHookLog.add("resolve " + string(h.Conf))
	return nil
}

func (h *ldHooked) Cleanup(_ context.Context, err error) error {
	ldHookLog.add("cleanup")
	return nil
}

func TestLifespanStructDependencyAndFixedValue(t *testing.T) {
	// Not parallel: the hooks use package variables.
	ldHookLog.items = nil
	ldHookBuilt.Store(0)
	a := New()
	ProvideValue(a, ldConf("from-value"))
	Get(a, "/x", func(_ context.Context, in struct {
		H *ldHooked `depends:"scope=lifespan"`
	}) (string, error) {
		return fmt.Sprintf("%s/%d", in.H.Conf, in.H.n), nil
	}, Name("x"))
	// ldConf is provided by a value (scope-less): allowed under a lifespan dependency.
	ldStartup(t, a)
	if got := strings.Join(ldHookLog.all(), ","); got != "resolve from-value" {
		t.Fatalf("after Startup: %s", got)
	}
	for range 2 {
		if code, body, _ := ldGet(a, "/x"); code != 200 || body != `"from-value/1"` {
			t.Fatalf("= %d %q", code, body)
		}
	}
	if err := a.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(ldHookLog.all(), ","); got != "resolve from-value,cleanup" {
		t.Fatalf("after Shutdown: %s", got)
	}
}

// Dependencies(Dep[T](DepScope(lifespan))) is a dependency of the route that nobody
// reads: it is started with the others (FastAPI: dependencies=[Depends(f, scope="lifespan")]).
func TestLifespanDependencyInDependencies(t *testing.T) {
	t.Parallel()
	var built atomic.Int32
	a := New(Dependencies(di.Dep[*ldPool](di.DepScope(di.ScopeLifespan))))
	Provide(a, func(context.Context, ldNoIn) (*ldPool, error) {
		built.Add(1)
		return &ldPool{}, nil
	})
	Get(a, "/x", func(context.Context, ldNoIn) (string, error) { return "ok", nil }, Name("x"))
	Get(a, "/y", func(context.Context, ldNoIn) (string, error) { return "ok", nil }, Name("y"))
	ldStartup(t, a)
	if built.Load() != 1 {
		t.Fatalf("built = %d", built.Load())
	}
	for _, p := range []string{"/x", "/y", "/x"} {
		if code, _, _ := ldGet(a, p); code != 200 {
			t.Fatalf("%s = %d", p, code)
		}
	}
	if built.Load() != 1 {
		t.Fatalf("built = %d after requests", built.Load())
	}
}

// The scope rules are Build errors (FastAPI: DependencyScopeError while the route is
// declared; test_invalid_lifespan_dependencies).
func TestLifespanScopeViolationsAreBuildErrors(t *testing.T) {
	t.Parallel()
	t.Run("parameter", func(t *testing.T) {
		t.Parallel()
		a := New()
		Provide(a, func(_ context.Context, in struct {
			R *Request
		}) (ldConf, error) {
			return "", nil
		}, ldLife)
		Get(a, "/x", func(_ context.Context, in struct {
			C ldConf `depends:""`
		}) (string, error) {
			return "", nil
		}, Name("x"))
		err := a.Build()
		if err == nil || !strings.Contains(err.Error(), "lifespan") || !strings.Contains(err.Error(), "DependencyScopeError") {
			t.Fatalf("Build = %v", err)
		}
	})
	t.Run("request dependency", func(t *testing.T) {
		t.Parallel()
		a := New()
		Provide(a, func(context.Context, ldNoIn) (ldOther, error) { return ldOther{}, nil })
		Provide(a, func(_ context.Context, in struct {
			O ldOther `depends:""`
		}) (ldConf, error) {
			return "", nil
		}, ldLife)
		Get(a, "/x", func(_ context.Context, in struct {
			C ldConf `depends:""`
		}) (string, error) {
			return "", nil
		}, Name("x"))
		err := a.Build()
		if err == nil || !strings.Contains(err.Error(), "requires") {
			t.Fatalf("Build = %v", err)
		}
	})
	t.Run("nocache", func(t *testing.T) {
		t.Parallel()
		a := New()
		Provide(a, func(context.Context, ldNoIn) (ldConf, error) { return "", nil })
		Get(a, "/x", func(_ context.Context, in struct {
			C ldConf `depends:"nocache,scope=lifespan"`
		}) (string, error) {
			return "", nil
		}, Name("x"))
		err := a.Build()
		if err == nil || !strings.Contains(err.Error(), "cannot disable the cache") {
			t.Fatalf("Build = %v", err)
		}
	})
}

// Requests that run while the shared dependency is used from many goroutines (-race), and
// a Shutdown that waits for nothing it does not own.
func TestLifespanDependencyConcurrentRequests(t *testing.T) {
	t.Parallel()
	a := New()
	Provide(a, func(context.Context, ldNoIn) (*ldPool, error) { return &ldPool{id: 7}, nil }, ldLife)
	Get(a, "/x", func(_ context.Context, in struct {
		P *ldPool `depends:""`
	}) (int, error) {
		return in.P.id, nil
	}, Name("x"))
	ldStartup(t, a)
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			for range 50 {
				if code, body, _ := ldGet(a, "/x"); code != 200 || body != "7" {
					t.Errorf("= %d %q", code, body)
					return
				}
			}
		})
	}
	wg.Wait()
}

// Cleanup failures of lifespan dependencies are returned by Shutdown, joined with the
// shutdown errors of the lifespan chain, and every cleanup still runs.
func TestLifespanShutdownErrors(t *testing.T) {
	t.Parallel()
	type d1 struct{}
	type d2 struct{}
	e1, e2, e3 := errors.New("chain shutdown"), errors.New("d1 cleanup"), errors.New("d2 cleanup")
	var order []string
	a := New(Lifespan(func(context.Context, *App) (datastructures.State, ShutdownFunc, error) {
		return nil, func(context.Context) error { order = append(order, "chain"); return e1 }, nil
	}))
	ProvideWithCleanup(a, func(context.Context, ldNoIn) (d1, di.Cleanup, error) {
		return d1{}, func(_ context.Context, err error) error {
			order = append(order, fmt.Sprintf("d1 (saw chain error: %v)", errors.Is(err, e1)))
			return e2
		}, nil
	}, ldLife)
	ProvideWithCleanup(a, func(_ context.Context, in struct {
		D d1 `depends:""`
	}) (d2, di.Cleanup, error) {
		return d2{}, func(context.Context, error) error { order = append(order, "d2"); return e3 }, nil
	}, ldLife)
	Get(a, "/x", func(_ context.Context, in struct {
		D d2 `depends:""`
	}) (string, error) {
		return "", nil
	}, Name("x"))
	if err := a.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	err := a.Shutdown(context.Background())
	if !errors.Is(err, e1) || !errors.Is(err, e2) || !errors.Is(err, e3) {
		t.Fatalf("Shutdown = %v", err)
	}
	if got := strings.Join(order, "|"); got != "chain|d2|d1 (saw chain error: true)" {
		t.Fatalf("order = %s", got)
	}
}

// A request-scoped cleanup and a lifespan value mix in one route; the lifespan one is not
// part of the request's cleanups.
func TestLifespanDependencyIsNotCleanedUpPerRequest(t *testing.T) {
	t.Parallel()
	var life, req atomic.Int32
	a := New()
	ProvideWithCleanup(a, func(context.Context, ldNoIn) (*ldPool, di.Cleanup, error) {
		return &ldPool{}, func(context.Context, error) error { life.Add(1); return nil }, nil
	}, ldLife)
	ProvideWithCleanup(a, func(context.Context, ldNoIn) (ldOther, di.Cleanup, error) {
		return ldOther{}, func(context.Context, error) error { req.Add(1); return nil }, nil
	})
	Get(a, "/x", func(_ context.Context, in struct {
		P *ldPool `depends:""`
		O ldOther `depends:""`
	}) (string, error) {
		return "ok", nil
	}, Name("x"))
	if err := a.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if code, _, _ := ldGet(a, "/x"); code != 200 {
			t.Fatal(code)
		}
	}
	cuWait(a)
	if life.Load() != 0 || req.Load() != 3 {
		t.Fatalf("lifespan cleanups %d (want 0 before Shutdown), request cleanups %d (want 3)", life.Load(), req.Load())
	}
	if err := a.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if life.Load() != 1 {
		t.Fatalf("lifespan cleanups = %d after Shutdown", life.Load())
	}
}

// Requests that run while the lifespan starts, stops and starts again (-race): each is
// served with the shared value or fails with the server error of a lifespan that is not
// running, never anything else, and every Startup that succeeded is matched by one
// cleanup. A request that already holds the value when Shutdown runs finishes with it.
func TestLifespanLifecycleConcurrentWithRequests(t *testing.T) {
	t.Parallel()
	var built, closed atomic.Int32
	a := New()
	ProvideWithCleanup(a, func(context.Context, ldNoIn) (*ldPool, di.Cleanup, error) {
		id := int(built.Add(1))
		return &ldPool{id: id}, func(context.Context, error) error { closed.Add(1); return nil }, nil
	}, ldLife)
	Get(a, "/x", func(_ context.Context, in struct {
		P *ldPool `depends:""`
	}) (int, error) {
		return in.P.id, nil
	}, Name("x"))
	plBuild(t, a)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				code, body, _ := ldGet(a, "/x")
				switch {
				case code == 200 && body != "" && body != "0":
				case code == 500 && body == "Internal Server Error":
				default:
					t.Errorf("= %d %q", code, body)
					return
				}
			}
		})
	}
	// Another goroutine stops the app too: Shutdown of a stopped app does nothing.
	wg.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			_ = a.Shutdown(context.Background())
			runtime.Gosched()
		}
	})
	for range 100 {
		if err := a.Startup(context.Background()); err != nil {
			// The stopper may have raced a Startup of ours with a pending Shutdown; the
			// lifespan lock serialises them, so Startup itself must succeed.
			t.Fatalf("Startup = %v", err)
		}
		runtime.Gosched()
		if err := a.Shutdown(context.Background()); err != nil {
			t.Fatalf("Shutdown = %v", err)
		}
	}
	close(stop)
	wg.Wait()
	if err := a.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if built.Load() != 100 || closed.Load() != 100 {
		t.Fatalf("built %d, closed %d, want 100 and 100", built.Load(), closed.Load())
	}
}
