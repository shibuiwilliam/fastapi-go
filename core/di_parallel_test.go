package core

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/depgraph"
)

// Parallel resolution of sibling dependencies (P3-09; docs/design/api.md §5.2.6).
//
// FastAPI resolves dependencies one after the other (solve_dependencies awaits each
// sub-dependant in turn), so there is no reference behaviour for the concurrent
// mode. What the tests pin is the invariant of the design: with ParallelDependencies
// (or Concurrent providers) the observable result of a request, that is the status, the
// body, the error that is reported, the 422 details and the order in which the
// cleanups run, is the one the sequential order gives. The tests run in synctest
// bubbles where they can, so the fake clock makes "everyone is waiting" and the
// elapsed time observable without depending on the scheduler.

type (
	pzA string
	pzB string
	pzC string
	pzD string
	pzE string
	pzF string
)

type pzNo = struct{}

// pzLog records events from several goroutines.
type pzLog struct {
	mu sync.Mutex
	ev []string
}

func (l *pzLog) add(s string) {
	l.mu.Lock()
	l.ev = append(l.ev, s)
	l.mu.Unlock()
}

func (l *pzLog) list() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.ev)
}

// pzSleep waits for d or the context.
func pzSleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// pzProv registers a provider of T that logs "start name" and "end name" around run.
func pzProv[T ~string, In any](a Registrar, name string, lg *pzLog, run func(ctx context.Context, in In) error, opts ...di.ProvideOption) {
	Provide(a, func(ctx context.Context, in In) (T, error) {
		lg.add("start " + name)
		err := run(ctx, in)
		lg.add("end " + name)
		return T(name), err
	}, opts...)
}

// pzProvC is pzProv with a teardown that logs "cleanup name".
func pzProvC[T ~string, In any](a Registrar, name string, lg *pzLog, run func(ctx context.Context, in In) error, opts ...di.ProvideOption) {
	ProvideWithCleanup(a, func(ctx context.Context, in In) (T, di.Cleanup, error) {
		lg.add("start " + name)
		err := run(ctx, in)
		lg.add("end " + name)
		if err != nil {
			return "", nil, err
		}
		return T(name), func(context.Context, error) error {
			lg.add("cleanup " + name)
			return nil
		}, nil
	}, opts...)
}

type pzIn3 struct {
	A pzA `depends:""`
	B pzB `depends:""`
	C pzC `depends:""`
}

func pzHandler3(context.Context, pzIn3) (string, error) { return "ok", nil }

func pzSleeper[In any](d time.Duration) func(context.Context, In) error {
	return func(ctx context.Context, _ In) error { return pzSleep(ctx, d) }
}

// elapsed serves GET /x and returns the fake time it took.
func pzServe(a *App, target string) (*httptest.ResponseRecorder, *collector, time.Duration) {
	start := time.Now()
	rec, c := plDo(a, "GET", target, "")
	cuWait(a)
	return rec, c, time.Since(start)
}

// ---- opting in ----------------------------------------------------------------

// Siblings that do not depend on each other are resolved at the same time when the route
// opted in, and one after the other when it did not.
func TestParallelDependenciesRunSiblingsTogether(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		opts []AppOption
		want time.Duration
	}{
		{"default is sequential", nil, 300 * time.Millisecond},
		{"explicitly off", []AppOption{ParallelDependencies(false)}, 300 * time.Millisecond},
		{"app option", []AppOption{ParallelDependencies(true)}, 100 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				lg := &pzLog{}
				a := New(tc.opts...)
				pzProv[pzA](a, "a", lg, pzSleeper[pzNo](100*time.Millisecond))
				pzProv[pzB](a, "b", lg, pzSleeper[pzNo](100*time.Millisecond))
				pzProv[pzC](a, "c", lg, pzSleeper[pzNo](100*time.Millisecond))
				Get(a, "/x", pzHandler3, Name("x"))
				rec, _, took := pzServe(a, "/x")
				if rec.Code != 200 || rec.Body.String() != `"ok"` {
					t.Fatalf("= %d %q", rec.Code, rec.Body)
				}
				if took != tc.want {
					t.Fatalf("took %v, want %v (%v)", took, tc.want, lg.list())
				}
			})
		})
	}
}

// The default order is the declaration order, each dependency finishing before the next
// one starts (CLAUDE.md §3 rule 5).
func TestParallelDependenciesOffRunsInDeclarationOrder(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		lg := &pzLog{}
		a := New()
		pzProv[pzA](a, "a", lg, pzSleeper[pzNo](30*time.Millisecond))
		pzProv[pzB](a, "b", lg, pzSleeper[pzNo](20*time.Millisecond))
		pzProv[pzC](a, "c", lg, pzSleeper[pzNo](10*time.Millisecond))
		Get(a, "/x", pzHandler3, Name("x"))
		pzServe(a, "/x")
		want := []string{"start a", "end a", "start b", "end b", "start c", "end c"}
		if got := lg.list(); !slices.Equal(got, want) {
			t.Fatalf("events = %v, want %v", got, want)
		}
	})
}

// The route option overrides the app's, as every common option does (innermost wins).
func TestParallelDependenciesRouteOption(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		lg := &pzLog{}
		a := New(ParallelDependencies(true))
		pzProv[pzA](a, "a", lg, pzSleeper[pzNo](100*time.Millisecond))
		pzProv[pzB](a, "b", lg, pzSleeper[pzNo](100*time.Millisecond))
		pzProv[pzC](a, "c", lg, pzSleeper[pzNo](100*time.Millisecond))
		Get(a, "/par", pzHandler3, Name("par"))
		Get(a, "/seq", pzHandler3, Name("seq"), ParallelDependencies(false))
		if _, _, took := pzServe(a, "/par"); took != 100*time.Millisecond {
			t.Fatalf("/par took %v", took)
		}
		if _, _, took := pzServe(a, "/seq"); took != 300*time.Millisecond {
			t.Fatalf("/seq took %v", took)
		}
	})
}

// A Concurrent provider opts in without the route option, and only the consecutive
// Concurrent siblings run together: the others keep their place in the sequence.
func TestParallelConcurrentProvidersRunTogether(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		lg := &pzLog{}
		a := New()
		pzProv[pzA](a, "a", lg, pzSleeper[pzNo](100*time.Millisecond), di.Concurrent(true))
		pzProv[pzB](a, "b", lg, pzSleeper[pzNo](100*time.Millisecond), di.Concurrent(true))
		pzProv[pzC](a, "c", lg, pzSleeper[pzNo](100*time.Millisecond))
		Get(a, "/x", pzHandler3, Name("x"))
		rec, _, took := pzServe(a, "/x")
		if rec.Code != 200 || took != 200*time.Millisecond {
			t.Fatalf("= %d in %v (a and b together, then c): %v", rec.Code, took, lg.list())
		}
		got := lg.list()
		if len(got) != 6 || got[4] != "start c" || got[5] != "end c" {
			t.Fatalf("c must run after a and b: %v", got)
		}
	})
}

// A single Concurrent provider has nobody to run with.
func TestParallelLoneConcurrentProviderIsSequential(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		lg := &pzLog{}
		a := New()
		pzProv[pzA](a, "a", lg, pzSleeper[pzNo](100*time.Millisecond))
		pzProv[pzB](a, "b", lg, pzSleeper[pzNo](100*time.Millisecond), di.Concurrent(true))
		pzProv[pzC](a, "c", lg, pzSleeper[pzNo](100*time.Millisecond))
		Get(a, "/x", pzHandler3, Name("x"))
		if _, _, took := pzServe(a, "/x"); took != 300*time.Millisecond {
			t.Fatalf("took %v: %v", took, lg.list())
		}
	})
}

// An Override keeps the Concurrent of the provider it replaces (as it keeps its limit).
func TestParallelOverrideInheritsConcurrent(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		lg := &pzLog{}
		a := New()
		pzProv[pzA](a, "a", lg, pzSleeper[pzNo](100*time.Millisecond), di.Concurrent(true))
		pzProv[pzB](a, "b", lg, pzSleeper[pzNo](100*time.Millisecond), di.Concurrent(true))
		pzProv[pzC](a, "c", lg, pzSleeper[pzNo](100*time.Millisecond))
		Override(a, func(ctx context.Context, _ pzNo) (pzA, error) {
			return "fake", pzSleep(ctx, 100*time.Millisecond)
		})
		Get(a, "/x", pzHandler3, Name("x"))
		// The override of a keeps the Concurrent of the provider it replaces: a and b
		// still run together, then c.
		if _, _, took := pzServe(a, "/x"); took != 200*time.Millisecond {
			t.Fatalf("took %v: %v", took, lg.list())
		}
	})
}

// ---- the plan ------------------------------------------------------------------

func pzRuns(t *testing.T, a *App) []depgraph.Run {
	t.Helper()
	g := slPlan(t, a).graphFor().g
	return g.Root.Runs
}

func TestParallelPlanRuns(t *testing.T) {
	t.Parallel()
	lg := &pzLog{}
	build := func(opts ...AppOption) *App {
		a := New(opts...)
		pzProv[pzA](a, "a", lg, pzSleeper[pzNo](0))
		pzProv[pzB](a, "b", lg, pzSleeper[pzNo](0))
		pzProv[pzC](a, "c", lg, pzSleeper[pzNo](0))
		return a
	}
	t.Run("nothing by default", func(t *testing.T) {
		t.Parallel()
		a := build()
		Get(a, "/x", pzHandler3, Name("x"))
		if r := pzRuns(t, a); len(r) != 0 {
			t.Fatalf("runs = %v", r)
		}
		if slPlan(t, a).graphFor().g.HasRuns {
			t.Fatal("HasRuns")
		}
	})
	t.Run("all siblings", func(t *testing.T) {
		t.Parallel()
		a := build(ParallelDependencies(true))
		Get(a, "/x", pzHandler3, Name("x"))
		if r := pzRuns(t, a); !slices.Equal(r, []depgraph.Run{{Lo: 0, Hi: 3}}) {
			t.Fatalf("runs = %v", r)
		}
	})
	t.Run("a nocache use is serial and splits the run", func(t *testing.T) {
		t.Parallel()
		a := build(ParallelDependencies(true))
		Get(a, "/x", func(context.Context, struct {
			A pzA `depends:""`
			B pzB `depends:"nocache"`
			C pzC `depends:""`
			D pzD `depends:""`
		}) (string, error) {
			return "", nil
		}, Name("x"))
		pzProv[pzD](a, "d", lg, pzSleeper[pzNo](0))
		if r := pzRuns(t, a); len(r) != 1 || r[0] != (depgraph.Run{Lo: 2, Hi: 4}) {
			t.Fatalf("runs = %v, want [{2 4}]", r)
		}
	})
	t.Run("a dependency that uses the Response is serial, and so is what depends on it", func(t *testing.T) {
		t.Parallel()
		a := New(ParallelDependencies(true))
		pzProv[pzA](a, "a", lg, func(context.Context, struct {
			R *responses.Response
		}) error {
			return nil
		})
		pzProv[pzB](a, "b", lg, func(context.Context, struct {
			A pzA `depends:""`
		}) error {
			return nil
		})
		pzProv[pzC](a, "c", lg, pzSleeper[pzNo](0))
		pzProv[pzD](a, "d", lg, pzSleeper[pzNo](0))
		Get(a, "/x", func(context.Context, struct {
			B pzB `depends:""`
			C pzC `depends:""`
			D pzD `depends:""`
		}) (string, error) {
			return "", nil
		}, Name("x"))
		if r := pzRuns(t, a); len(r) != 1 || r[0] != (depgraph.Run{Lo: 1, Hi: 3}) {
			t.Fatalf("runs = %v, want [{1 3}]", r)
		}
	})
	// What a dependency that injects the shared state is, its parents are as well; the
	// siblings next to them run together. serial is where the injecting dependency is.
	for _, tc := range []struct {
		name  string
		build func(a *App, lg *pzLog)
	}{
		{"*BackgroundTasks directly", func(a *App, lg *pzLog) {
			pzProv[pzB](a, "b", lg, func(context.Context, struct {
				BG *responses.BackgroundTasks
			}) error {
				return nil
			})
			pzProv[pzA](a, "a", lg, pzSleeper[pzNo](0))
		}},
		{"*BackgroundTasks in a grandchild", func(a *App, lg *pzLog) {
			pzProv[pzF](a, "f", lg, func(context.Context, struct {
				BG *responses.BackgroundTasks
			}) error {
				return nil
			})
			pzProv[pzE](a, "e", lg, func(context.Context, struct {
				F pzF `depends:""`
			}) error {
				return nil
			})
			pzProv[pzB](a, "b", lg, func(context.Context, struct {
				E pzE `depends:""`
			}) error {
				return nil
			})
			pzProv[pzA](a, "a", lg, pzSleeper[pzNo](0))
		}},
		{"*Response in a grandchild", func(a *App, lg *pzLog) {
			pzProv[pzF](a, "f", lg, func(context.Context, struct {
				R *responses.Response
			}) error {
				return nil
			})
			pzProv[pzE](a, "e", lg, func(context.Context, struct {
				F pzF `depends:""`
			}) error {
				return nil
			})
			pzProv[pzB](a, "b", lg, func(context.Context, struct {
				E pzE `depends:""`
			}) error {
				return nil
			})
			pzProv[pzA](a, "a", lg, pzSleeper[pzNo](0))
		}},
	} {
		t.Run(tc.name+" is serial", func(t *testing.T) {
			t.Parallel()
			a := New(ParallelDependencies(true))
			tc.build(a, lg)
			pzProv[pzC](a, "c", lg, pzSleeper[pzNo](0))
			pzProv[pzD](a, "d", lg, pzSleeper[pzNo](0))
			// b (the serial one) first: a, c and d are the run.
			Get(a, "/x", func(context.Context, struct {
				B pzB `depends:""`
				A pzA `depends:""`
				C pzC `depends:""`
				D pzD `depends:""`
			}) (string, error) {
				return "", nil
			}, Name("x"))
			if r := pzRuns(t, a); len(r) != 1 || r[0] != (depgraph.Run{Lo: 1, Hi: 4}) {
				t.Fatalf("runs = %v, want [{1 4}]", r)
			}
		})
	}
	t.Run("a limited dependency with a teardown is serial", func(t *testing.T) {
		t.Parallel()
		a := New(ParallelDependencies(true))
		pzProvC[pzA](a, "a", lg, pzSleeper[pzNo](0), di.ProvideMaxConcurrency(1))
		pzProv[pzB](a, "b", lg, pzSleeper[pzNo](0), di.ProvideMaxConcurrency(1))
		pzProv[pzC](a, "c", lg, pzSleeper[pzNo](0))
		Get(a, "/x", pzHandler3, Name("x"))
		if r := pzRuns(t, a); len(r) != 1 || r[0] != (depgraph.Run{Lo: 1, Hi: 3}) {
			t.Fatalf("runs = %v, want [{1 3}]", r)
		}
	})
	t.Run("values and lifespan dependencies sit in a run without a goroutine", func(t *testing.T) {
		t.Parallel()
		a := New(ParallelDependencies(true))
		pzProv[pzA](a, "a", lg, pzSleeper[pzNo](0))
		ProvideValue(a, pzE("fixed"))
		pzProv[pzC](a, "c", lg, pzSleeper[pzNo](0))
		Get(a, "/x", func(context.Context, struct {
			A pzA `depends:""`
			E pzE `depends:""`
			C pzC `depends:""`
		}) (string, error) {
			return "", nil
		}, Name("x"))
		if r := pzRuns(t, a); len(r) != 1 || r[0] != (depgraph.Run{Lo: 0, Hi: 3}) {
			t.Fatalf("runs = %v, want [{0 3}]", r)
		}
	})
	t.Run("one real dependency is not a run", func(t *testing.T) {
		t.Parallel()
		a := New(ParallelDependencies(true))
		pzProv[pzA](a, "a", lg, pzSleeper[pzNo](0))
		ProvideValue(a, pzE("fixed"))
		Get(a, "/x", func(context.Context, struct {
			A pzA `depends:""`
			E pzE `depends:""`
		}) (string, error) {
			return "", nil
		}, Name("x"))
		if r := pzRuns(t, a); len(r) != 0 {
			t.Fatalf("runs = %v", r)
		}
	})
}

// ---- determinism ---------------------------------------------------------------

// pzKind is what a provider of the differential test does.
const (
	pzOK = iota
	pzFail
	pzHTTP
	pzPanic
)

type pzBehavior struct {
	delay time.Duration
	kind  int
}

// pzApp is the application of the differential tests. Its graph (every provider has a
// teardown, and every edge a shared dependency somewhere) is
//
//	handler: A, B, C, D, E
//	B -> F;   C -> F, A;   E -> C, D;   D has a required query parameter ?d (int)
//
// so that the handler's five uses share F (B and C), A (handler and C), C (handler and E)
// and D (handler and E): every cache cell is claimed by one branch and used by others.
type pzApp struct {
	app *App
	lg  *pzLog
	// plan is what each provider does in the next request.
	plan map[string]pzBehavior
}

type (
	pzInB struct {
		F pzF `depends:""`
	}
	pzInC struct {
		F pzF `depends:""`
		A pzA `depends:""`
	}
	pzInD struct {
		Q int `query:"d" default:"1"`
	}
	pzInE struct {
		C pzC `depends:""`
		D pzD `depends:""`
	}
	pzInRoot struct {
		A pzA `depends:""`
		B pzB `depends:""`
		C pzC `depends:""`
		D pzD `depends:""`
		E pzE `depends:""`
	}
)

func (p *pzApp) behave(name string) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		b := p.plan[name]
		if err := pzSleep(ctx, b.delay); err != nil {
			return err
		}
		switch b.kind {
		case pzFail:
			return errors.New(name + " failed")
		case pzHTTP:
			return exceptions.NewHTTPException(http.StatusTeapot, name+" teapot")
		case pzPanic:
			panic(name + " panics")
		}
		return nil
	}
}

func newPzApp(parallel bool) *pzApp {
	p := &pzApp{lg: &pzLog{}, plan: map[string]pzBehavior{}}
	a := New(ParallelDependencies(parallel))
	p.app = a
	pzProvC[pzF](a, "f", p.lg, func(ctx context.Context, _ pzNo) error { return p.behave("f")(ctx) })
	pzProvC[pzA](a, "a", p.lg, func(ctx context.Context, _ pzNo) error { return p.behave("a")(ctx) })
	pzProvC[pzB](a, "b", p.lg, func(ctx context.Context, _ pzInB) error { return p.behave("b")(ctx) })
	pzProvC[pzC](a, "c", p.lg, func(ctx context.Context, _ pzInC) error { return p.behave("c")(ctx) })
	pzProvC[pzD](a, "d", p.lg, func(ctx context.Context, _ pzInD) error { return p.behave("d")(ctx) })
	pzProvC[pzE](a, "e", p.lg, func(ctx context.Context, _ pzInE) error { return p.behave("e")(ctx) })
	Get(a, "/x", func(context.Context, pzInRoot) (string, error) {
		p.lg.add("handler")
		return "ok", nil
	}, Name("x"))
	return p
}

func cleanupsOf(ev []string) []string {
	var out []string
	for _, e := range ev {
		if strings.HasPrefix(e, "cleanup ") {
			out = append(out, e)
		}
	}
	return out
}

// pzRandomPlan is a random behaviour for the providers: mostly fine, sometimes
// failing, with delays in a few distinct lengths so that the finishing order varies.
func pzRandomPlan(rng *rand.Rand, failures bool) map[string]pzBehavior {
	plan := map[string]pzBehavior{}
	for _, n := range []string{"a", "b", "c", "d", "e", "f"} {
		b := pzBehavior{delay: time.Duration(rng.IntN(4)) * 10 * time.Millisecond}
		if failures && rng.IntN(5) == 0 {
			b.kind = 1 + rng.IntN(3)
		}
		plan[n] = b
	}
	return plan
}

// pzSubsequence reports whether sub appears in all, in order.
func pzSubsequence(sub, all []string) bool {
	i := 0
	for _, s := range all {
		if i < len(sub) && sub[i] == s {
			i++
		}
	}
	return i == len(sub)
}

// pzCompare serves the same request to the sequential and the parallel app with the same
// plan and checks that everything observable is the same: the response, the errors that
// were reported, and the order of the cleanups.
func pzCompare(t *testing.T, plan map[string]pzBehavior, target string) {
	t.Helper()
	seq, par := newPzApp(false), newPzApp(true)
	seq.plan, par.plan = plan, plan
	recS, cS := plDo(seq.app, "GET", target, "")
	cuWait(seq.app)
	recP, cP := plDo(par.app, "GET", target, "")
	cuWait(par.app)
	if recS.Code != recP.Code || recS.Body.String() != recP.Body.String() {
		t.Fatalf("plan %v %s:\nsequential %d %q\nparallel   %d %q", plan, target, recS.Code, recS.Body, recP.Code, recP.Body)
	}
	if len(cS.errs) != len(cP.errs) || (len(cS.errs) > 0 && cS.errs[0].Error() != cP.errs[0].Error()) {
		t.Fatalf("plan %v %s: reported errors differ:\nsequential %v\nparallel   %v", plan, target, cS.errs, cP.errs)
	}
	cs, cp := cleanupsOf(seq.lg.list()), cleanupsOf(par.lg.list())
	if recS.Code == 200 || recS.Code == 422 {
		// Everything that can run did, in the same order of use: the same cleanups in the
		// same order.
		if !slices.Equal(cs, cp) {
			t.Fatalf("plan %v %s: cleanups differ:\nsequential %v\nparallel   %v\nparallel events %v", plan, target, cs, cp, par.lg.list())
		}
		return
	}
	// A failure: the sequential order stopped at the first, the parallel one may have run
	// later siblings as well. What ran sequentially is cleaned up in the same relative
	// order.
	if !pzSubsequence(cs, cp) {
		t.Fatalf("plan %v %s: the sequential cleanups %v are not an ordered part of the parallel ones %v", plan, target, cs, cp)
	}
}

// Whatever the providers do and however long they take, the response, the reported
// error and the order of the cleanups are those of the sequential order.
func TestParallelIsDeterministic(t *testing.T) {
	t.Parallel()
	for _, failures := range []bool{false, true} {
		for _, target := range []string{"/x", "/x?d=1", "/x?d=bad"} {
			t.Run(fmt.Sprintf("failures=%v %s", failures, target), func(t *testing.T) {
				t.Parallel()
				synctest.Test(t, func(t *testing.T) {
					rng := rand.New(rand.NewPCG(7, 11))
					for range 250 {
						pzCompare(t, pzRandomPlan(rng, failures), target)
					}
				})
			})
		}
	}
}

// The same with real time and the real scheduler (and the race detector under -race).
func TestParallelIsDeterministicInRealTime(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewPCG(3, 5))
	for range 150 {
		plan := pzRandomPlan(rng, true)
		for n, b := range plan {
			b.delay = time.Duration(rng.IntN(300)) * time.Microsecond
			plan[n] = b
		}
		pzCompare(t, plan, "/x")
	}
}

// When several siblings fail, the one that is first in declaration order is the one that
// is reported, whichever fails first in time.
func TestParallelReportsTheFirstFailureInDeclarationOrder(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		lg := &pzLog{}
		a := New(ParallelDependencies(true))
		pzProv[pzA](a, "a", lg, func(ctx context.Context, _ pzNo) error {
			if err := pzSleep(ctx, 100*time.Millisecond); err != nil {
				return err
			}
			return exceptions.NewHTTPException(http.StatusForbidden, "a is first")
		})
		pzProv[pzB](a, "b", lg, func(ctx context.Context, _ pzNo) error {
			_ = pzSleep(ctx, 10*time.Millisecond)
			return errors.New("b is faster")
		})
		pzProv[pzC](a, "c", lg, func(context.Context, pzNo) error { return errors.New("c is immediate") })
		Get(a, "/x", pzHandler3, Name("x"))
		rec, c, _ := pzServe(a, "/x")
		if rec.Code != 403 || rec.Body.String() != `{"detail":"a is first"}` || len(c.errs) != 0 {
			t.Fatalf("= %d %q, reported %v", rec.Code, rec.Body, c.errs)
		}
	})
}

// A branch is cancelled only by a failure of an earlier one: a later failure must not
// cut short the sibling that decides the error.
func TestParallelFailureCancelsLaterSiblingsOnly(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var cancelled sync.Map
		lg := &pzLog{}
		a := New(ParallelDependencies(true))
		wait := func(name string, d time.Duration, fail bool) func(context.Context, pzNo) error {
			return func(ctx context.Context, _ pzNo) error {
				if fail {
					_ = pzSleep(ctx, d)
					return errors.New(name + " failed")
				}
				if err := pzSleep(ctx, d); err != nil {
					cancelled.Store(name, true)
					return err
				}
				return nil
			}
		}
		// b fails at 10ms. c is later in the order and is cancelled; a is earlier and is not.
		pzProv[pzA](a, "a", lg, wait("a", 50*time.Millisecond, false))
		pzProv[pzB](a, "b", lg, wait("b", 10*time.Millisecond, true))
		pzProv[pzC](a, "c", lg, wait("c", 50*time.Millisecond, false))
		Get(a, "/x", pzHandler3, Name("x"))
		rec, c, took := pzServe(a, "/x")
		if rec.Code != 500 || len(c.errs) != 1 || !strings.Contains(c.errs[0].Error(), "b failed") {
			t.Fatalf("= %d, reported %v", rec.Code, c.errs)
		}
		if _, ok := cancelled.Load("c"); !ok {
			t.Fatal("c, later than the failed b, was not cancelled")
		}
		if _, ok := cancelled.Load("a"); ok {
			t.Fatal("a, earlier than the failed b, was cancelled")
		}
		if took != 50*time.Millisecond {
			t.Fatalf("took %v: a had to finish", took)
		}
	})
}

// An earlier sibling that fails after a later one did decides the error.
func TestParallelEarlierFailureWinsAfterLaterFailure(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		lg := &pzLog{}
		a := New(ParallelDependencies(true))
		pzProv[pzA](a, "a", lg, func(ctx context.Context, _ pzNo) error {
			_ = pzSleep(ctx, 50*time.Millisecond)
			return errors.New("a failed")
		})
		pzProv[pzB](a, "b", lg, func(ctx context.Context, _ pzNo) error {
			_ = pzSleep(ctx, 10*time.Millisecond)
			return errors.New("b failed")
		})
		pzProv[pzC](a, "c", lg, pzSleeper[pzNo](0))
		Get(a, "/x", pzHandler3, Name("x"))
		_, c, _ := pzServe(a, "/x")
		if len(c.errs) != 1 || !strings.Contains(c.errs[0].Error(), "a failed") {
			t.Fatalf("reported %v, want a's error", c.errs)
		}
	})
}

// A panic of a branch is not lost: it reaches the server-error layer as the panic of the
// request, the first in declaration order if several branches panic, and the cleanups of
// the branches that succeeded still run.
func TestParallelPanicReachesTheServerErrorLayer(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		lg := &pzLog{}
		a := New(ParallelDependencies(true))
		pzProvC[pzA](a, "a", lg, pzSleeper[pzNo](20*time.Millisecond))
		pzProvC[pzB](a, "b", lg, func(ctx context.Context, _ pzNo) error {
			_ = pzSleep(ctx, 10*time.Millisecond)
			panic("b panics")
		})
		pzProvC[pzC](a, "c", lg, func(context.Context, pzNo) error { panic("c panics") })
		Get(a, "/x", pzHandler3, Name("x"))
		rec, c, _ := pzServe(a, "/x")
		if rec.Code != 500 || rec.Body.String() != "Internal Server Error" {
			t.Fatalf("= %d %q", rec.Code, rec.Body)
		}
		if len(c.errs) != 1 || !strings.Contains(c.errs[0].Error(), "b panics") {
			t.Fatalf("reported %v, want the panic of b (first in declaration order)", c.errs)
		}
		if got := cleanupsOf(lg.list()); !slices.Equal(got, []string{"cleanup a"}) {
			t.Fatalf("cleanups = %v", got)
		}
	})
}

// A panic with an error value keeps its identity: the exception layer sees the same
// value as it does for a sequential panic.
func TestParallelPanicKeepsAnErrorValue(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		boom := &clBoom{"boom"}
		var got error
		lg := &pzLog{}
		a := New(ParallelDependencies(true))
		pzProvC[pzA](a, "a", lg, pzSleeper[pzNo](0))
		pzProvC[pzB](a, "b", lg, func(context.Context, pzNo) error { panic(boom) })
		Get(a, "/x", func(context.Context, struct {
			A pzA `depends:""`
			B pzB `depends:""`
		}) (string, error) {
			return "", nil
		}, Name("x"))
		_, c := plDo(a, "GET", "/x", "")
		cuWait(a)
		if len(c.errs) == 1 {
			got = c.errs[0]
		}
		if !errors.Is(got, error(boom)) {
			t.Fatalf("reported %v (%T), want an error that wraps the panic value", got, got)
		}
	})
}

// A dependency that already succeeded is cleaned up when a sibling fails, with the failure
// as the error in flight.
func TestParallelCleansUpWhatRanWhenASiblingFails(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var seen atomic.Value
		a := New(ParallelDependencies(true))
		lg := &pzLog{}
		ProvideWithCleanup(a, func(ctx context.Context, _ pzNo) (pzA, di.Cleanup, error) {
			return "a", func(_ context.Context, err error) error {
				seen.Store(fmt.Sprint(err))
				lg.add("cleanup a")
				return nil
			}, pzSleep(ctx, 10*time.Millisecond)
		})
		pzProv[pzB](a, "b", lg, func(ctx context.Context, _ pzNo) error {
			_ = pzSleep(ctx, 30*time.Millisecond)
			return errors.New("b failed")
		})
		pzProv[pzC](a, "c", lg, pzSleeper[pzNo](0))
		Get(a, "/x", pzHandler3, Name("x"))
		rec, _, _ := pzServe(a, "/x")
		if rec.Code != 500 {
			t.Fatalf("status = %d", rec.Code)
		}
		if got, _ := seen.Load().(string); got != "b failed" {
			t.Fatalf("the cleanup of a saw %q, want %q", got, "b failed")
		}
	})
}

// ---- the cache -----------------------------------------------------------------

// A dependency that several parallel siblings use is run once, and they all get the same
// value (singleflight).
func TestParallelSharedDependencyRunsOnce(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var runs atomic.Int32
		lg := &pzLog{}
		a := New(ParallelDependencies(true))
		Provide(a, func(ctx context.Context, _ pzNo) (*pzShared, error) {
			runs.Add(1)
			return &pzShared{}, pzSleep(ctx, 50*time.Millisecond)
		})
		type inUser struct {
			S *pzShared `depends:""`
		}
		var ptrs sync.Map
		for _, name := range []string{"a", "b", "c"} {
			switch name {
			case "a":
				pzProv[pzA](a, name, lg, func(_ context.Context, in inUser) error { ptrs.Store(name, in.S); return nil })
			case "b":
				pzProv[pzB](a, name, lg, func(_ context.Context, in inUser) error { ptrs.Store(name, in.S); return nil })
			case "c":
				pzProv[pzC](a, name, lg, func(_ context.Context, in inUser) error { ptrs.Store(name, in.S); return nil })
			}
		}
		Get(a, "/x", pzHandler3, Name("x"))
		rec, _, took := pzServe(a, "/x")
		if rec.Code != 200 || runs.Load() != 1 || took != 50*time.Millisecond {
			t.Fatalf("= %d, runs = %d, took %v", rec.Code, runs.Load(), took)
		}
		a1, _ := ptrs.Load("a")
		b1, _ := ptrs.Load("b")
		c1, _ := ptrs.Load("c")
		if a1 == nil || a1 != b1 || b1 != c1 {
			t.Fatalf("the siblings got different values: %p %p %p", a1, b1, c1)
		}
	})
}

type pzShared struct{ n int }

// A shared dependency that has a validation error is not run, and each use reports it,
// as in the sequential order (Q-02).
func TestParallelSharedDependencyErrorsAreReportedPerUse(t *testing.T) {
	t.Parallel()
	body := func(parallel bool) string {
		a := New(ParallelDependencies(parallel))
		lg := &pzLog{}
		Provide(a, func(context.Context, struct {
			Q int `query:"q"`
		}) (*pzShared, error) {
			return &pzShared{}, nil
		})
		type inUser struct {
			S *pzShared `depends:""`
		}
		pzProv[pzA](a, "a", lg, func(context.Context, inUser) error { return nil })
		pzProv[pzB](a, "b", lg, func(context.Context, inUser) error { return nil })
		pzProv[pzC](a, "c", lg, pzSleeper[pzNo](0))
		Get(a, "/x", pzHandler3, Name("x"))
		rec, _ := plDo(a, "GET", "/x", "")
		return fmt.Sprintf("%d %s", rec.Code, rec.Body)
	}
	seq, par := body(false), body(true)
	if seq != par || strings.Count(seq, `"missing"`) != 2 {
		t.Fatalf("sequential %s\nparallel   %s", seq, par)
	}
}

// A nocache use stays in its place and runs every time, whatever the neighbours do; the
// cache then holds the value of the first use, in the order of the uses.
func TestParallelNoCacheKeepsItsPlace(t *testing.T) {
	t.Parallel()
	for _, parallel := range []bool{false, true} {
		t.Run(fmt.Sprint("parallel=", parallel), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				var runs atomic.Int32
				var peak, running atomic.Int32
				lg := &pzLog{}
				a := New(ParallelDependencies(parallel))
				Provide(a, func(ctx context.Context, _ pzNo) (*pzShared, error) {
					r := running.Add(1)
					for {
						p := peak.Load()
						if r <= p || peak.CompareAndSwap(p, r) {
							break
						}
					}
					defer running.Add(-1)
					return &pzShared{n: int(runs.Add(1))}, pzSleep(ctx, 10*time.Millisecond)
				})
				var got [3]int
				pzProv[pzA](a, "a", lg, func(_ context.Context, in struct {
					S *pzShared `depends:""`
				}) error {
					got[0] = in.S.n
					return nil
				})
				pzProv[pzB](a, "b", lg, func(_ context.Context, in struct {
					S *pzShared `depends:"nocache"`
				}) error {
					got[1] = in.S.n
					return nil
				})
				pzProv[pzC](a, "c", lg, func(_ context.Context, in struct {
					S *pzShared `depends:""`
				}) error {
					got[2] = in.S.n
					return nil
				})
				Get(a, "/x", pzHandler3, Name("x"))
				rec, _, _ := pzServe(a, "/x")
				// a runs the shared dependency (1), b runs it again (2) and does not replace the
				// cached one, c uses the cached one (1).
				if rec.Code != 200 || got != [3]int{1, 2, 1} || runs.Load() != 2 {
					t.Fatalf("= %d, got %v, runs %d", rec.Code, got, runs.Load())
				}
				if peak.Load() != 1 {
					t.Fatalf("the shared dependency ran %d at a time, want 1 (a nocache subtree is serial)", peak.Load())
				}
			})
		})
	}
}

// ---- shared per-request state ----------------------------------------------------

// Dependencies that write the shared Response run in their place, so the headers are
// those of the sequential order.
func TestParallelResponseWritersKeepTheirOrder(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var peak, running atomic.Int32
		write := func(v string, d time.Duration) func(context.Context, struct {
			R *responses.Response
		}) error {
			return func(ctx context.Context, in struct{ R *responses.Response }) error {
				r := running.Add(1)
				for {
					p := peak.Load()
					if r <= p || peak.CompareAndSwap(p, r) {
						break
					}
				}
				defer running.Add(-1)
				err := pzSleep(ctx, d)
				in.R.Headers.Set("X-Who", v)
				in.R.Headers.Add("X-Trail", v)
				return err
			}
		}
		lg := &pzLog{}
		a := New(ParallelDependencies(true))
		pzProv[pzA](a, "a", lg, write("a", 30*time.Millisecond))
		pzProv[pzB](a, "b", lg, write("b", 10*time.Millisecond))
		pzProv[pzC](a, "c", lg, write("c", 20*time.Millisecond))
		Get(a, "/x", pzHandler3, Name("x"))
		rec, _, _ := pzServe(a, "/x")
		if got := rec.Header().Get("X-Who"); got != "c" {
			t.Fatalf("X-Who = %q, want the last in declaration order", got)
		}
		if got := rec.Header().Values("X-Trail"); !slices.Equal(got, []string{"a", "b", "c"}) {
			t.Fatalf("X-Trail = %v", got)
		}
		if peak.Load() != 1 {
			t.Fatalf("%d writers ran at once", peak.Load())
		}
	})
}

// Providers read the request from several goroutines: the lazily computed parts of it are
// ready before the branches start (run under -race).
func TestParallelBranchesReadTheRequest(t *testing.T) {
	t.Parallel()
	lg := &pzLog{}
	a := New(ParallelDependencies(true))
	type inReq struct {
		R *Request
		Q string `query:"q" default:"none"`
		H string `header:"x-h" default:"none"`
	}
	read := func(_ context.Context, in inReq) error {
		_, _ = in.R.Headers().Get("x-h")
		_, _ = in.R.QueryParams().Get("q")
		_ = in.R.CookieMap()["c"]
		_ = in.R.PathParams()
		_ = in.R.AbsoluteURL()
		_ = in.R.BaseURL()
		_ = in.R.Client()
		_ = in.R.RootPath()
		_ = in.R.State()
		return nil
	}
	pzProv[pzA](a, "a", lg, read)
	pzProv[pzB](a, "b", lg, read)
	pzProv[pzC](a, "c", lg, read)
	Get(a, "/x", pzHandler3, Name("x"))
	for range 50 {
		rec, _ := plDo(a, "GET", "/x?q=1", "", "X-H", "h", "Cookie", "c=1")
		if rec.Code != 200 {
			t.Fatalf("status %d: %s", rec.Code, rec.Body)
		}
	}
}

// ---- max_concurrency -----------------------------------------------------------

// A provider limit holds across requests whose branches run in parallel, and no unit is
// lost.
func TestParallelWithMaxConcurrency(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var peak, running atomic.Int32
		lg := &pzLog{}
		a := New(ParallelDependencies(true))
		pzProv[pzA](a, "a", lg, func(ctx context.Context, _ pzNo) error {
			r := running.Add(1)
			for {
				p := peak.Load()
				if r <= p || peak.CompareAndSwap(p, r) {
					break
				}
			}
			defer running.Add(-1)
			return pzSleep(ctx, 10*time.Millisecond)
		}, di.ProvideMaxConcurrency(2))
		pzProv[pzB](a, "b", lg, pzSleeper[pzNo](10*time.Millisecond))
		pzProv[pzC](a, "c", lg, pzSleeper[pzNo](10*time.Millisecond))
		Get(a, "/x", pzHandler3, Name("x"))
		var wg sync.WaitGroup
		codes := make([]int, 8)
		for i := range codes {
			wg.Go(func() {
				rec := httptest.NewRecorder()
				a.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
				codes[i] = rec.Code
			})
		}
		wg.Wait()
		for i, c := range codes {
			if c != 200 {
				t.Fatalf("request %d = %d", i, c)
			}
		}
		if peak.Load() != 2 {
			t.Fatalf("peak = %d, want the limit 2", peak.Load())
		}
		if sem := ccSem(t, a); sem.InUse() != 0 {
			t.Fatalf("%d units in use after the requests", sem.InUse())
		}
	})
}

// A teardown that holds a limited unit is kept until the cleanup, with the branches
// running in parallel.
func TestParallelWithMaxConcurrencyAndCleanup(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		lg := &pzLog{}
		a := New(ParallelDependencies(true))
		pzProvC[pzA](a, "a", lg, pzSleeper[pzNo](10*time.Millisecond), di.ProvideMaxConcurrency(1))
		pzProv[pzB](a, "b", lg, pzSleeper[pzNo](10*time.Millisecond))
		pzProv[pzC](a, "c", lg, pzSleeper[pzNo](10*time.Millisecond))
		Get(a, "/x", pzHandler3, Name("x"))
		for range 3 {
			if rec, _, _ := pzServe(a, "/x"); rec.Code != 200 {
				t.Fatalf("status %d", rec.Code)
			}
		}
		if sem := ccSem(t, a); sem.InUse() != 0 {
			t.Fatalf("%d units in use after the requests", sem.InUse())
		}
	})
}

// ---- cancellation and leaks ----------------------------------------------------

// A request whose client goes away stops all its branches, and the handler's goroutines
// are gone when ServeHTTP returns.
func TestParallelContextCancellation(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var started, stopped atomic.Int32
		lg := &pzLog{}
		a := New(ParallelDependencies(true))
		block := func(ctx context.Context, _ pzNo) error {
			started.Add(1)
			<-ctx.Done()
			stopped.Add(1)
			return ctx.Err()
		}
		pzProv[pzA](a, "a", lg, block)
		pzProv[pzB](a, "b", lg, block)
		pzProv[pzC](a, "c", lg, block)
		Get(a, "/x", pzHandler3, Name("x"))
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			rec := httptest.NewRecorder()
			a.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil).WithContext(ctx))
		}()
		synctest.Wait()
		if started.Load() != 3 {
			t.Fatalf("started = %d, want 3 in flight", started.Load())
		}
		cancel()
		<-done
		if stopped.Load() != 3 {
			t.Fatalf("stopped = %d, want 3", stopped.Load())
		}
	})
}

// Nothing is left running when a request ends, in every outcome (synctest checks that the
// bubble has no goroutine left when the test returns).
func TestParallelLeavesNoGoroutines(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		rng := rand.New(rand.NewPCG(1, 2))
		for range 100 {
			p := newPzApp(true)
			p.plan = pzRandomPlan(rng, true)
			plDo(p.app, "GET", "/x", "")
			cuWait(p.app)
		}
		synctest.Wait()
	})
}

// ---- lifespan dependencies -----------------------------------------------------

func TestParallelWithLifespanDependency(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		lg := &pzLog{}
		a := New(ParallelDependencies(true))
		Provide(a, func(context.Context, pzNo) (*pzShared, error) { return &pzShared{n: 7}, nil }, di.ProvideScope(di.ScopeLifespan))
		type inL struct {
			S *pzShared `depends:""`
		}
		var n atomic.Int32
		pzProv[pzA](a, "a", lg, func(ctx context.Context, in inL) error {
			n.Store(int32(in.S.n))
			return pzSleep(ctx, 10*time.Millisecond)
		})
		pzProv[pzB](a, "b", lg, pzSleeper[pzNo](10*time.Millisecond))
		Get(a, "/x", func(context.Context, struct {
			A pzA       `depends:""`
			S *pzShared `depends:""`
			B pzB       `depends:""`
		}) (string, error) {
			return "ok", nil
		}, Name("x"))
		if err := a.Startup(context.Background()); err != nil {
			t.Fatal(err)
		}
		defer a.Shutdown(context.Background()) //nolint:errcheck
		rec, _, took := pzServe(a, "/x")
		if rec.Code != 200 || n.Load() != 7 || took != 10*time.Millisecond {
			t.Fatalf("= %d, n = %d, took %v", rec.Code, n.Load(), took)
		}
	})
}

// A shared dependency that fails is run once: the siblings that needed it get its error,
// and the error reported is the same as the sequential order's.
func TestParallelSharedDependencyFailureIsShared(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var runs atomic.Int32
		lg := &pzLog{}
		a := New(ParallelDependencies(true))
		Provide(a, func(ctx context.Context, _ pzNo) (*pzShared, error) {
			runs.Add(1)
			_ = pzSleep(ctx, 10*time.Millisecond)
			return nil, exceptions.NewHTTPException(http.StatusServiceUnavailable, "shared is down")
		})
		type inUser struct {
			S *pzShared `depends:""`
		}
		pzProv[pzA](a, "a", lg, func(context.Context, inUser) error { return nil })
		pzProv[pzB](a, "b", lg, func(context.Context, inUser) error { return nil })
		pzProv[pzC](a, "c", lg, func(context.Context, inUser) error { return nil })
		Get(a, "/x", pzHandler3, Name("x"))
		rec, _, _ := pzServe(a, "/x")
		if rec.Code != 503 || rec.Body.String() != `{"detail":"shared is down"}` || runs.Load() != 1 {
			t.Fatalf("= %d %q, runs = %d", rec.Code, rec.Body, runs.Load())
		}
	})
}

// pzCancelApp is the app of the two tests below: a, b and c are Concurrent (no route
// option, so the inputs of a stay sequential), c claims the shared dependency S at once,
// b fails at 10ms and cancels c, and a needs S after pre.
func pzCancelApp(pre time.Duration, runs, cancelledRuns *atomic.Int32) *App {
	lg := &pzLog{}
	a := New()
	Provide(a, func(ctx context.Context, _ pzNo) (*pzShared, error) {
		runs.Add(1)
		if err := pzSleep(ctx, 50*time.Millisecond); err != nil {
			cancelledRuns.Add(1)
			return nil, err
		}
		return &pzShared{}, nil
	})
	pzProv[pzF](a, "z", lg, pzSleeper[pzNo](pre))
	pzProv[pzA](a, "a", lg, func(context.Context, struct {
		Z pzF       `depends:""`
		S *pzShared `depends:""`
	}) error {
		return nil
	}, di.Concurrent(true))
	pzProv[pzB](a, "b", lg, func(ctx context.Context, _ pzNo) error {
		_ = pzSleep(ctx, 10*time.Millisecond)
		return errors.New("b failed")
	}, di.Concurrent(true))
	pzProv[pzC](a, "c", lg, func(context.Context, struct {
		S *pzShared `depends:""`
	}) error {
		return nil
	}, di.Concurrent(true))
	Get(a, "/x", pzHandler3, Name("x"))
	return a
}

// A run of a shared dependency that was cut short because an earlier sibling failed is not
// a verdict on the dependency: a branch that comes before the failed one and needs it
// afterwards runs it again and succeeds, so the error is still the failed sibling's.
func TestParallelCancelledClaimDoesNotPoisonTheCache(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var runs, cancelledRuns atomic.Int32
		// a asks for S at 20ms, after c's run of it was cancelled at 10ms.
		a := pzCancelApp(20*time.Millisecond, &runs, &cancelledRuns)
		rec, c, took := pzServe(a, "/x")
		if rec.Code != 500 || len(c.errs) != 1 || !strings.Contains(c.errs[0].Error(), "b failed") {
			t.Fatalf("= %d, reported %v", rec.Code, c.errs)
		}
		if runs.Load() != 2 || cancelledRuns.Load() != 1 || took != 70*time.Millisecond {
			t.Fatalf("S ran %d times (%d cancelled) in %v, want 2, 1 and 70ms", runs.Load(), cancelledRuns.Load(), took)
		}
	})
}

// The same, with a already waiting for c's run of S when it is cancelled: the waiter takes
// over the claim (the cell is empty again) instead of failing with the cancellation.
func TestParallelWaiterTakesOverACancelledClaim(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var runs, cancelledRuns atomic.Int32
		// a asks for S at 5ms, while c's run of it is going; it is cancelled at 10ms.
		a := pzCancelApp(5*time.Millisecond, &runs, &cancelledRuns)
		rec, c, took := pzServe(a, "/x")
		if rec.Code != 500 || len(c.errs) != 1 || !strings.Contains(c.errs[0].Error(), "b failed") {
			t.Fatalf("= %d, reported %v", rec.Code, c.errs)
		}
		if runs.Load() != 2 || cancelledRuns.Load() != 1 || took != 60*time.Millisecond {
			t.Fatalf("S ran %d times (%d cancelled) in %v, want 2, 1 and 60ms", runs.Load(), cancelledRuns.Load(), took)
		}
	})
}

// ---- the context of a provider -------------------------------------------------------

// The context a provider gets lives as long as the request, wherever the provider is in
// the run: a resource bound to it (a transaction, a streaming body, a command) is still
// usable after the run, in the handler and in the cleanups.
func TestParallelProviderContextOutlivesTheRun(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		ctxs := map[string]context.Context{}
		inCleanup := map[string]error{}
		note := func(name string, ctx context.Context) {
			mu.Lock()
			ctxs[name] = ctx
			mu.Unlock()
		}
		lg := &pzLog{}
		a := New(ParallelDependencies(true))
		for _, n := range []string{"a", "b", "c"} {
			prov := func(ctx context.Context) (di.Cleanup, error) {
				note(n, ctx)
				return func(context.Context, error) error {
					mu.Lock()
					inCleanup[n] = ctx.Err()
					mu.Unlock()
					return nil
				}, pzSleep(ctx, 10*time.Millisecond)
			}
			switch n {
			case "a":
				ProvideWithCleanup(a, func(ctx context.Context, _ pzNo) (pzA, di.Cleanup, error) { c, err := prov(ctx); return "a", c, err })
			case "b":
				ProvideWithCleanup(a, func(ctx context.Context, _ pzNo) (pzB, di.Cleanup, error) { c, err := prov(ctx); return "b", c, err })
			case "c":
				ProvideWithCleanup(a, func(ctx context.Context, _ pzNo) (pzC, di.Cleanup, error) { c, err := prov(ctx); return "c", c, err })
			}
		}
		_ = lg
		afterRun := map[string]error{}
		Get(a, "/x", func(context.Context, pzIn3) (string, error) {
			mu.Lock()
			defer mu.Unlock()
			for n, c := range ctxs {
				afterRun[n] = c.Err()
			}
			return "ok", nil
		}, Name("x"))
		if rec, _, _ := pzServe(a, "/x"); rec.Code != 200 {
			t.Fatalf("status %d", rec.Code)
		}
		for _, n := range []string{"a", "b", "c"} {
			if ctxs[n] == nil || afterRun[n] != nil || inCleanup[n] != nil {
				t.Fatalf("%s: context after the run = %v, in the cleanup = %v (want both nil)", n, afterRun[n], inCleanup[n])
			}
			// The request is over: now the context of the branch is cancelled.
			if ctxs[n].Err() == nil && n != "a" {
				t.Fatalf("%s: the context of the branch is still live after the request", n)
			}
		}
	})
}

// The same for the branches of a run inside a branch.
func TestParallelNestedRunContextsOutliveTheRun(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		ctxs := map[string]context.Context{}
		note := func(name string, ctx context.Context) error {
			mu.Lock()
			ctxs[name] = ctx
			mu.Unlock()
			return pzSleep(ctx, 10*time.Millisecond)
		}
		lg := &pzLog{}
		a := New(ParallelDependencies(true))
		pzProv[pzA](a, "a", lg, func(ctx context.Context, _ pzNo) error { return note("a", ctx) })
		pzProv[pzD](a, "d", lg, func(ctx context.Context, _ pzNo) error { return note("d", ctx) })
		pzProv[pzE](a, "e", lg, func(ctx context.Context, _ pzNo) error { return note("e", ctx) })
		// b is in the second place of the outer run and has a run of its own.
		pzProv[pzB](a, "b", lg, func(ctx context.Context, _ struct {
			D pzD `depends:""`
			E pzE `depends:""`
		}) error {
			return note("b", ctx)
		})
		after := map[string]error{}
		Get(a, "/x", func(context.Context, struct {
			A pzA `depends:""`
			B pzB `depends:""`
		}) (string, error) {
			mu.Lock()
			defer mu.Unlock()
			for n, c := range ctxs {
				after[n] = c.Err()
			}
			return "ok", nil
		}, Name("x"))
		if rec, _, _ := pzServe(a, "/x"); rec.Code != 200 {
			t.Fatalf("status %d", rec.Code)
		}
		for _, n := range []string{"a", "b", "d", "e"} {
			if ctxs[n] == nil || after[n] != nil {
				t.Fatalf("%s: context after the run = %v (want live)", n, after[n])
			}
		}
	})
}

// A failure of an earlier sibling cancels every branch after it, the branches that those
// have started included.
func TestParallelCancellationReachesNestedBranches(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var cancelled atomic.Int32
		lg := &pzLog{}
		a := New(ParallelDependencies(true))
		wait := func(ctx context.Context, _ pzNo) error {
			if err := pzSleep(ctx, 100*time.Millisecond); err != nil {
				cancelled.Add(1)
				return err
			}
			return nil
		}
		pzProv[pzA](a, "a", lg, func(ctx context.Context, _ pzNo) error {
			_ = pzSleep(ctx, 10*time.Millisecond)
			return errors.New("a failed")
		})
		pzProv[pzD](a, "d", lg, wait)
		pzProv[pzE](a, "e", lg, wait)
		pzProv[pzB](a, "b", lg, func(context.Context, struct {
			D pzD `depends:""`
			E pzE `depends:""`
		}) error {
			return nil
		})
		Get(a, "/x", func(context.Context, struct {
			A pzA `depends:""`
			B pzB `depends:""`
		}) (string, error) {
			return "ok", nil
		}, Name("x"))
		rec, c, took := pzServe(a, "/x")
		if rec.Code != 500 || len(c.errs) != 1 || !strings.Contains(c.errs[0].Error(), "a failed") {
			t.Fatalf("= %d, reported %v", rec.Code, c.errs)
		}
		if cancelled.Load() != 2 || took != 10*time.Millisecond {
			t.Fatalf("cancelled %d (want 2) in %v (want 10ms)", cancelled.Load(), took)
		}
	})
}
