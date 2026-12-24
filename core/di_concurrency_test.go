package core

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/internal/depgraph"
)

// max_concurrency (P3-08; FastAPI: Depends(max_concurrency=N); tests/test_dependency_concurrency.py):
// ProvideMaxConcurrency(n) limits a provider across all routes, the `max_concurrency=N` tag limits a
// declaration. The tests run in a synctest bubble, so "everyone is waiting" is observable
// (synctest.Wait) and no test depends on timing.

type (
	ccRes   struct{ id int }
	ccOther struct{}
)

type ccRequest struct {
	done chan struct{}
	rec  *httptest.ResponseRecorder
}

// ccGo serves GET target in a goroutine of the bubble.
func ccGo(ctx context.Context, a *App, target string) *ccRequest {
	r := &ccRequest{done: make(chan struct{}), rec: httptest.NewRecorder()}
	req := httptest.NewRequest("GET", target, nil).WithContext(ctx)
	go func() {
		defer close(r.done)
		a.ServeHTTP(r.rec, req)
	}()
	return r
}

func (r *ccRequest) finished() bool {
	select {
	case <-r.done:
		return true
	default:
		return false
	}
}

// ccApp is an app with provider P (limit n), which counts its entries, and the routes
// /x (uses P) and /y (uses P twice, nocache the second time unless noted).
type ccCounters struct {
	started, running, peak, finished atomic.Int32
	gate                             chan struct{}
}

func (c *ccCounters) enter() {
	c.started.Add(1)
	r := c.running.Add(1)
	for {
		p := c.peak.Load()
		if r <= p || c.peak.CompareAndSwap(p, r) {
			break
		}
	}
}

func (c *ccCounters) leave() { c.running.Add(-1); c.finished.Add(1) }

func ccSem(t testing.TB, a *App) *depgraph.Semaphore {
	t.Helper()
	g := slPlan(t, a).graphFor().g
	var sem *depgraph.Semaphore
	g.Walk(func(n *depgraph.Node) {
		if n.Sem != nil {
			sem = n.Sem
		}
	})
	if sem == nil {
		t.Fatal("no node has a semaphore")
	}
	return sem
}

// At most n executions of the provider are in flight; the others wait and go on as units
// come back (test_shared_declaration_limits_both_routes).
func TestMaxConcurrencyLimitsTheProvider(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c := &ccCounters{gate: make(chan struct{})}
		a := New()
		Provide(a, func(context.Context, ldNoIn) (*ccRes, error) {
			c.enter()
			defer c.leave()
			<-c.gate
			return &ccRes{}, nil
		}, di.ProvideMaxConcurrency(2))
		h := func(context.Context, struct {
			R *ccRes `depends:""`
		}) (string, error) {
			return "ok", nil
		}
		Get(a, "/x", h, Name("x"))
		Get(a, "/y", h, Name("y")) // the limit is the provider's: shared by the routes
		var reqs []*ccRequest
		for i := range 6 {
			path := "/x"
			if i%2 == 1 {
				path = "/y"
			}
			reqs = append(reqs, ccGo(context.Background(), a, path))
		}
		synctest.Wait()
		if c.started.Load() != 2 || c.running.Load() != 2 {
			t.Fatalf("started %d, running %d, want 2 and 2", c.started.Load(), c.running.Load())
		}
		for want := int32(3); want <= 6; want++ {
			c.gate <- struct{}{} // one finishes, one more starts
			synctest.Wait()
			if c.started.Load() != want {
				t.Fatalf("started = %d, want %d", c.started.Load(), want)
			}
		}
		close(c.gate)
		synctest.Wait()
		for i, r := range reqs {
			if !r.finished() || r.rec.Code != 200 {
				t.Fatalf("request %d: finished %v, code %d", i, r.finished(), r.rec.Code)
			}
		}
		if c.peak.Load() != 2 {
			t.Fatalf("peak = %d, want 2", c.peak.Load())
		}
		if sem := ccSem(t, a); sem.InUse() != 0 {
			t.Fatalf("units in use = %d, want 0", sem.InUse())
		}
	})
}

// A cache hit is not an execution: a dependency used twice in one request takes one
// unit, so a limit of 1 does not deadlock the request on itself; a nocache use runs again
// and takes another unit (test_cached_reuse_and_separate_executions_with_default_dependencies,
// use_cache True: 1 execution, False: 2).
func TestMaxConcurrencyCacheHitIsNotCounted(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var runs atomic.Int32
		a := New()
		Provide(a, func(context.Context, ldNoIn) (*ccRes, error) {
			return &ccRes{id: int(runs.Add(1))}, nil
		}, di.ProvideMaxConcurrency(1))
		Get(a, "/cached", func(_ context.Context, in struct {
			A *ccRes `depends:""`
			B *ccRes `depends:""`
		}) ([]int, error) {
			return []int{in.A.id, in.B.id}, nil
		}, Name("cached"))
		Get(a, "/nocache", func(_ context.Context, in struct {
			A *ccRes `depends:""`
			B *ccRes `depends:"nocache"`
		}) ([]int, error) {
			return []int{in.A.id, in.B.id}, nil
		}, Name("nocache"))
		for _, c := range []struct{ target, want string }{{"/cached", "[1,1]"}, {"/nocache", "[2,3]"}} {
			r := ccGo(context.Background(), a, c.target)
			synctest.Wait()
			if !r.finished() || r.rec.Body.String() != c.want {
				t.Fatalf("%s: finished %v, %q, want %s", c.target, r.finished(), r.rec.Body, c.want)
			}
		}
	})
}

// A dependency with teardown holds its unit until the cleanup ran, not until the
// handler is done (test_capacity_follows_scope_through_streaming_and_background_work): the
// second request waits for the cleanup of the first, which runs after the response was
// sent.
func TestMaxConcurrencyYieldDependencyHoldsUntilCleanup(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var started atomic.Int32
		cleanupGate := make(chan struct{})
		a := New()
		ProvideWithCleanup(a, func(context.Context, ldNoIn) (*ccRes, di.Cleanup, error) {
			id := int(started.Add(1))
			return &ccRes{id: id}, func(context.Context, error) error {
				<-cleanupGate
				return nil
			}, nil
		}, di.ProvideMaxConcurrency(1))
		Get(a, "/x", func(_ context.Context, in struct {
			R *ccRes `depends:""`
		}) (int, error) {
			return in.R.id, nil
		}, Name("x"))
		first := ccGo(context.Background(), a, "/x")
		synctest.Wait()
		// The response of the first is complete; its cleanup is blocked, holding the unit.
		if !first.finished() || first.rec.Body.String() != "1" {
			t.Fatalf("first: finished %v %q", first.finished(), first.rec.Body)
		}
		second := ccGo(context.Background(), a, "/x")
		synctest.Wait()
		if second.finished() || started.Load() != 1 {
			t.Fatalf("second ran while the first one's cleanup was pending: finished %v, started %d", second.finished(), started.Load())
		}
		cleanupGate <- struct{}{} // the cleanup of the first ends: the unit comes back
		synctest.Wait()
		if started.Load() != 2 {
			t.Fatalf("started = %d after the cleanup, want 2", started.Load())
		}
		cleanupGate <- struct{}{}
		synctest.Wait()
		if !second.finished() || second.rec.Body.String() != "2" {
			t.Fatalf("second: finished %v %q", second.finished(), second.rec.Body)
		}
		if err := a.waitBackground(context.Background()); err != nil {
			t.Fatal(err)
		}
		if sem := ccSem(t, a); sem.InUse() != 0 {
			t.Fatalf("units in use = %d, want 0", sem.InUse())
		}
	})
}

// A request that waits for a unit stops waiting when its context ends, and takes nothing:
// the next request gets the unit when the holder is done (test_cancelled_waiter_does_not_leak_capacity).
func TestMaxConcurrencyCancelledWaiterLeaksNothing(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c := &ccCounters{gate: make(chan struct{})}
		a := New()
		Provide(a, func(context.Context, ldNoIn) (*ccRes, error) {
			c.enter()
			defer c.leave()
			<-c.gate
			return &ccRes{}, nil
		}, di.ProvideMaxConcurrency(1))
		Get(a, "/x", func(context.Context, struct {
			R *ccRes `depends:""`
		}) (string, error) {
			return "ok", nil
		}, Name("x"))
		holder := ccGo(context.Background(), a, "/x")
		synctest.Wait()
		ctx, cancel := context.WithCancel(context.Background())
		waiter := ccGo(ctx, a, "/x")
		later := ccGo(context.Background(), a, "/x")
		synctest.Wait()
		if c.started.Load() != 1 || waiter.finished() {
			t.Fatalf("started %d, waiter finished %v", c.started.Load(), waiter.finished())
		}
		cancel()
		synctest.Wait()
		if !waiter.finished() {
			t.Fatal("the waiter is still waiting after its context was cancelled")
		}
		// The waiter went away silently (a disconnect): it never ran the provider.
		if c.started.Load() != 1 {
			t.Fatalf("started = %d", c.started.Load())
		}
		c.gate <- struct{}{} // the holder is done
		synctest.Wait()
		if !holder.finished() || c.started.Load() != 2 {
			t.Fatalf("holder finished %v, started %d: the unit was lost to the cancelled waiter", holder.finished(), c.started.Load())
		}
		close(c.gate)
		synctest.Wait()
		if !later.finished() || later.rec.Code != 200 {
			t.Fatalf("the request behind the cancelled one: finished %v, code %d", later.finished(), later.rec.Code)
		}
		if sem := ccSem(t, a); sem.InUse() != 0 {
			t.Fatalf("units in use = %d", sem.InUse())
		}
	})
}

// A deadline is an error of the request, not a disconnect: 500 with the reason logged.
func TestMaxConcurrencyDeadlineWhileWaiting(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		gate := make(chan struct{})
		a := New()
		Provide(a, func(context.Context, ldNoIn) (*ccRes, error) { <-gate; return &ccRes{}, nil }, di.ProvideMaxConcurrency(1))
		Get(a, "/x", func(context.Context, struct {
			R *ccRes `depends:""`
		}) (string, error) {
			return "ok", nil
		}, Name("x"))
		holder := ccGo(context.Background(), a, "/x")
		synctest.Wait()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		waiter := ccGo(ctx, a, "/x")
		time.Sleep(2 * time.Second) // fake time
		synctest.Wait()
		if !waiter.finished() || waiter.rec.Code != 500 {
			t.Fatalf("waiter: finished %v code %d", waiter.finished(), waiter.rec.Code)
		}
		close(gate)
		synctest.Wait()
		if !holder.finished() || holder.rec.Code != 200 {
			t.Fatalf("holder: %v %d", holder.finished(), holder.rec.Code)
		}
	})
}

// The units come back on every way out of a request (test_errors_return_capacity): an
// error of the provider, a panic, an error of the handler, a validation error of a later
// dependency, and an error of the cleanup. A limit of 1 would block the next request
// for ever if one of them leaked.
func TestMaxConcurrencyUnitsComeBack(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"entry error", "entry panic", "handler error", "validation", "cleanup error", "success"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				a := New()
				ProvideWithCleanup(a, func(_ context.Context, in struct {
					Q *string `query:"fail"`
				}) (*ccRes, di.Cleanup, error) {
					if in.Q != nil && *in.Q == "entry error" {
						return nil, nil, errors.New("entry")
					}
					if in.Q != nil && *in.Q == "entry panic" {
						panic("entry")
					}
					return &ccRes{}, func(context.Context, error) error {
						if in.Q != nil && *in.Q == "cleanup error" {
							return errors.New("cleanup")
						}
						return nil
					}, nil
				}, di.ProvideMaxConcurrency(1))
				Provide(a, func(_ context.Context, in struct {
					N int `query:"n"`
				}) (ccOther, error) {
					return ccOther{}, nil
				})
				Get(a, "/x", func(_ context.Context, in struct {
					R *ccRes  `depends:""`
					O ccOther `depends:""`
					Q *string `query:"fail"`
				}) (string, error) {
					if in.Q != nil && *in.Q == "handler error" {
						return "", errors.New("handler")
					}
					return "ok", nil
				}, Name("x"))
				target := "/x?n=1&fail=" + strings.ReplaceAll(kind, " ", "%20")
				if kind == "validation" {
					target = "/x?n=notanint&fail=validation"
				}
				r := ccGo(context.Background(), a, target)
				synctest.Wait()
				if !r.finished() {
					t.Fatalf("the request did not finish")
				}
				if err := a.waitBackground(context.Background()); err != nil {
					t.Fatal(err)
				}
				if sem := ccSem(t, a); sem.InUse() != 0 {
					t.Fatalf("%s: %d units in use after the request", kind, sem.InUse())
				}
				next := ccGo(context.Background(), a, "/x?n=1")
				synctest.Wait()
				if !next.finished() || next.rec.Code != 200 {
					t.Fatalf("the next request: finished %v, code %d", next.finished(), next.rec.Code)
				}
				if err := a.waitBackground(context.Background()); err != nil {
					t.Fatal(err)
				}
			})
		})
	}
}

// A request that holds every unit of a yield dependency until its cleanup and asks for one
// more would wait for itself for ever; it gets an error naming the dependency.
func TestMaxConcurrencySelfDeadlockIsAnError(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		a := New()
		ProvideWithCleanup(a, func(context.Context, ldNoIn) (*ccRes, di.Cleanup, error) {
			return &ccRes{}, func(context.Context, error) error { return nil }, nil
		}, di.ProvideMaxConcurrency(2))
		Get(a, "/two", func(_ context.Context, in struct {
			A *ccRes `depends:""`
			B *ccRes `depends:"nocache"`
		}) (string, error) {
			return "ok", nil
		}, Name("two"))
		Get(a, "/three", func(_ context.Context, in struct {
			A *ccRes `depends:""`
			B *ccRes `depends:"nocache"`
			C *ccRes `depends:"nocache"`
		}) (string, error) {
			return "ok", nil
		}, Name("three"))
		r := ccGo(context.Background(), a, "/two")
		synctest.Wait()
		if !r.finished() || r.rec.Code != 200 {
			t.Fatalf("two uses of a limit of 2: finished %v code %d", r.finished(), r.rec.Code)
		}
		c := &collector{}
		req := httptest.NewRequest("GET", "/three", nil)
		rec := httptest.NewRecorder()
		done := make(chan struct{})
		go func() { defer close(done); serveWithReporter(a, c, req) }()
		_ = rec
		synctest.Wait()
		select {
		case <-done:
		default:
			t.Fatal("the request waits for itself")
		}
		if len(c.errs) != 1 || !strings.Contains(c.errs[0].Error(), "wait for itself") {
			t.Fatalf("errors = %v", c.errs)
		}
		if err := a.waitBackground(context.Background()); err != nil {
			t.Fatal(err)
		}
		if sem := ccSem(t, a); sem.InUse() != 0 {
			t.Fatalf("units in use = %d", sem.InUse())
		}
	})
}

// The waiters are served in the order they came, so a busy dependency does not starve the
// request that has waited longest.
func TestMaxConcurrencyIsFair(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		var order []string
		gate := make(chan struct{})
		a := New()
		Provide(a, func(_ context.Context, in struct {
			Who string `query:"who"`
		}) (*ccRes, error) {
			mu.Lock()
			order = append(order, in.Who)
			mu.Unlock()
			<-gate
			return &ccRes{}, nil
		}, di.ProvideMaxConcurrency(1), di.Concurrent(false))
		Get(a, "/x", func(context.Context, struct {
			R *ccRes `depends:""`
		}) (string, error) {
			return "ok", nil
		}, Name("x"))
		const n = 8
		var reqs []*ccRequest
		for i := range n {
			reqs = append(reqs, ccGo(context.Background(), a, fmt.Sprintf("/x?who=%d", i)))
			synctest.Wait() // request i is queued before request i+1 is sent
		}
		for range n {
			gate <- struct{}{}
			synctest.Wait()
		}
		for i, r := range reqs {
			if !r.finished() || r.rec.Code != 200 {
				t.Fatalf("request %d: %v %d", i, r.finished(), r.rec.Code)
			}
		}
		for i, who := range order {
			if who != fmt.Sprint(i) {
				t.Fatalf("service order = %v, want the order of arrival", order)
			}
		}
	})
}

// Many requests, a small limit: no more than the limit run, all of them finish, and the
// semaphore ends empty (no deadlock, no leak).
func TestMaxConcurrencyManyRequests(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c := &ccCounters{}
		a := New()
		ProvideWithCleanup(a, func(context.Context, ldNoIn) (*ccRes, di.Cleanup, error) {
			c.enter()
			time.Sleep(10 * time.Millisecond) // fake time
			return &ccRes{}, func(context.Context, error) error { c.leave(); return nil }, nil
		}, di.ProvideMaxConcurrency(3))
		Get(a, "/x", func(context.Context, struct {
			R *ccRes `depends:""`
		}) (string, error) {
			time.Sleep(time.Millisecond)
			return "ok", nil
		}, Name("x"))
		var reqs []*ccRequest
		for range 60 {
			reqs = append(reqs, ccGo(context.Background(), a, "/x"))
		}
		synctest.Wait()
		time.Sleep(time.Second)
		synctest.Wait()
		for i, r := range reqs {
			if !r.finished() || r.rec.Code != 200 {
				t.Fatalf("request %d: %v %d", i, r.finished(), r.rec.Code)
			}
		}
		if err := a.waitBackground(context.Background()); err != nil {
			t.Fatal(err)
		}
		if c.peak.Load() > 3 || c.finished.Load() != 60 {
			t.Fatalf("peak = %d (limit 3), finished = %d", c.peak.Load(), c.finished.Load())
		}
		if sem := ccSem(t, a); sem.InUse() != 0 {
			t.Fatalf("units in use = %d", sem.InUse())
		}
	})
}

// The `max_concurrency=N` tag limits one declaration: every route that uses that field of
// that struct shares the semaphore; another declaration of the same provider does not
// (test_separate_declarations_are_independent_even_with_identical_annotations).
type (
	ccIn1 struct {
		R *ccRes `depends:"max_concurrency=1"`
	}
	ccIn2 struct {
		R *ccRes `depends:"max_concurrency=1"`
	}
)

func TestMaxConcurrencyTagIsPerDeclaration(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c := &ccCounters{gate: make(chan struct{})}
		a := New()
		Provide(a, func(context.Context, ldNoIn) (*ccRes, error) {
			c.enter()
			defer c.leave()
			<-c.gate
			return &ccRes{}, nil
		})
		Get(a, "/a1", func(context.Context, ccIn1) (string, error) { return "ok", nil }, Name("a1"))
		Get(a, "/a2", func(context.Context, ccIn1) (string, error) { return "ok", nil }, Name("a2")) // same declaration
		Get(a, "/b", func(context.Context, ccIn2) (string, error) { return "ok", nil }, Name("b"))   // another one
		r1 := ccGo(context.Background(), a, "/a1")
		r2 := ccGo(context.Background(), a, "/a2")
		r3 := ccGo(context.Background(), a, "/b")
		synctest.Wait()
		// a1 and b run; a2 waits for a1.
		if c.started.Load() != 2 || c.running.Load() != 2 {
			t.Fatalf("started %d, running %d, want 2 and 2", c.started.Load(), c.running.Load())
		}
		close(c.gate)
		synctest.Wait()
		for i, r := range []*ccRequest{r1, r2, r3} {
			if !r.finished() || r.rec.Code != 200 {
				t.Fatalf("request %d: %v %d", i, r.finished(), r.rec.Code)
			}
		}
		if c.started.Load() != 3 {
			t.Fatalf("started = %d", c.started.Load())
		}
	})
}

// A provider limit and a declaration limit apply together, and the limit of the provider an
// override replaces stays (FastAPI keeps the limit of the declaration for the override;
// test_copied_declaration_uses_its_configured_limit, test_override_installed_by_earlier_dependency).
func TestMaxConcurrencyOverrideKeepsTheLimit(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c := &ccCounters{gate: make(chan struct{})}
		a := New()
		Provide(a, func(context.Context, ldNoIn) (*ccRes, error) { panic("original ran") }, di.ProvideMaxConcurrency(1))
		Override[*ccRes](a, func(context.Context, ldNoIn) (*ccRes, error) {
			c.enter()
			defer c.leave()
			<-c.gate
			return &ccRes{}, nil
		})
		Get(a, "/x", func(context.Context, struct {
			R *ccRes `depends:""`
		}) (string, error) {
			return "ok", nil
		}, Name("x"))
		r1 := ccGo(context.Background(), a, "/x")
		r2 := ccGo(context.Background(), a, "/x")
		synctest.Wait()
		if c.started.Load() != 1 {
			t.Fatalf("started = %d, want 1: the override is limited like the provider it replaces", c.started.Load())
		}
		close(c.gate)
		synctest.Wait()
		if !r1.finished() || !r2.finished() || c.peak.Load() != 1 {
			t.Fatalf("finished %v %v, peak %d", r1.finished(), r2.finished(), c.peak.Load())
		}
	})
}

// Both limits of one use are taken, the declaration's and the provider's.
func TestMaxConcurrencyDeclarationAndProviderLimits(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c := &ccCounters{gate: make(chan struct{})}
		a := New()
		Provide(a, func(context.Context, ldNoIn) (*ccRes, error) {
			c.enter()
			defer c.leave()
			<-c.gate
			return &ccRes{}, nil
		}, di.ProvideMaxConcurrency(2))
		Get(a, "/tagged", func(context.Context, ccIn1) (string, error) { return "ok", nil }, Name("tagged"))
		Get(a, "/plain", func(context.Context, struct {
			R *ccRes `depends:""`
		}) (string, error) {
			return "ok", nil
		}, Name("plain"))
		t1 := ccGo(context.Background(), a, "/tagged")
		t2 := ccGo(context.Background(), a, "/tagged") // waits: tag limit 1
		p1 := ccGo(context.Background(), a, "/plain")
		p2 := ccGo(context.Background(), a, "/plain") // waits: provider limit 2 reached by t1, p1
		synctest.Wait()
		if c.started.Load() != 2 {
			t.Fatalf("started = %d, want 2", c.started.Load())
		}
		close(c.gate)
		synctest.Wait()
		for i, r := range []*ccRequest{t1, t2, p1, p2} {
			if !r.finished() || r.rec.Code != 200 {
				t.Fatalf("request %d: %v %d", i, r.finished(), r.rec.Code)
			}
		}
		if c.peak.Load() > 2 {
			t.Fatalf("peak = %d, want at most 2", c.peak.Load())
		}
	})
}

// A struct dependency's Resolve runs under the declaration's limit like a function.
func TestMaxConcurrencyStructDependency(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ccStructGate = make(chan struct{})
		ccStructRunning.Store(0)
		ccStructPeak.Store(0)
		a := New()
		Get(a, "/x", func(context.Context, struct {
			S *ccStruct `depends:"max_concurrency=2"`
		}) (string, error) {
			return "ok", nil
		}, Name("x"))
		var reqs []*ccRequest
		for range 5 {
			reqs = append(reqs, ccGo(context.Background(), a, "/x"))
		}
		synctest.Wait()
		if ccStructRunning.Load() != 2 {
			t.Fatalf("running = %d, want 2", ccStructRunning.Load())
		}
		close(ccStructGate)
		synctest.Wait()
		for i, r := range reqs {
			if !r.finished() || r.rec.Code != 200 {
				t.Fatalf("request %d: %v %d", i, r.finished(), r.rec.Code)
			}
		}
		if ccStructPeak.Load() != 2 {
			t.Fatalf("peak = %d", ccStructPeak.Load())
		}
	})
}

var (
	ccStructGate    chan struct{}
	ccStructRunning atomic.Int32
	ccStructPeak    atomic.Int32
)

type ccStruct struct{}

func (*ccStruct) Resolve(context.Context) error {
	r := ccStructRunning.Add(1)
	for {
		p := ccStructPeak.Load()
		if r <= p || ccStructPeak.CompareAndSwap(p, r) {
			break
		}
	}
	<-ccStructGate
	ccStructRunning.Add(-1)
	return nil
}

// A lifespan dependency holds its unit from Startup to Shutdown.
func TestMaxConcurrencyLifespanHoldsUntilShutdown(t *testing.T) {
	t.Parallel()
	a := New()
	ProvideWithCleanup(a, func(context.Context, ldNoIn) (*ccRes, di.Cleanup, error) {
		return &ccRes{}, func(context.Context, error) error { return nil }, nil
	}, ldLife, di.ProvideMaxConcurrency(1))
	Get(a, "/x", func(context.Context, struct {
		R *ccRes `depends:""`
	}) (string, error) {
		return "ok", nil
	}, Name("x"))
	if err := a.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	sem := ccSem(t, a)
	if sem.InUse() != 1 {
		t.Fatalf("in use = %d after Startup", sem.InUse())
	}
	for range 3 { // requests use the shared value: no unit
		if code, _, _ := ldGet(a, "/x"); code != 200 {
			t.Fatal(code)
		}
	}
	if sem.InUse() != 1 {
		t.Fatalf("in use = %d after requests", sem.InUse())
	}
	if err := a.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if sem.InUse() != 0 {
		t.Fatalf("in use = %d after Shutdown", sem.InUse())
	}
}

// The semaphore itself.
func TestSemaphore(t *testing.T) {
	t.Parallel()
	s := depgraph.NewSemaphore(2)
	first, second, third := s.TryAcquire(), s.TryAcquire(), s.TryAcquire()
	if !first || !second || third {
		t.Fatal("TryAcquire")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.Acquire(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Acquire on a cancelled context with no unit free = %v", err)
	}
	s.Release()
	if err := s.Acquire(ctx); err != nil { // a free unit is taken even if ctx is done
		t.Fatalf("Acquire with a free unit = %v", err)
	}
	s.Release()
	s.Release()
	defer func() {
		if recover() == nil {
			t.Fatal("a double release did not panic")
		}
	}()
	s.Release()
}

// A declaration in Dependencies(...) can carry a limit (FastAPI: dependencies=[Depends(f,
// max_concurrency=1)]; test_declaration_survives_parameterless_and_inferred_dependencies):
// every route that is given the same Dependency value shares it, and another Dep[T]() call
// is a declaration of its own (test_separate_declarations_are_independent...).
func TestMaxConcurrencyOfDependenciesDeclaration(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c := &ccCounters{gate: make(chan struct{})}
		a := New()
		Provide(a, func(context.Context, ldNoIn) (*ccRes, error) {
			c.enter()
			defer c.leave()
			<-c.gate
			return &ccRes{}, nil
		})
		shared := di.Dep[*ccRes](di.DepMaxConcurrency(1))
		other := di.Dep[*ccRes](di.DepMaxConcurrency(1))
		h := func(context.Context, struct{}) (string, error) { return "ok", nil }
		Get(a, "/one", h, Name("one"), Dependencies(shared))
		Get(a, "/two", h, Name("two"), Dependencies(shared))    // the same declaration as /one
		Get(a, "/other", h, Name("other"), Dependencies(other)) // another one
		r1 := ccGo(context.Background(), a, "/one")
		r2 := ccGo(context.Background(), a, "/two")
		r3 := ccGo(context.Background(), a, "/other")
		synctest.Wait()
		// /one and /other run; /two waits for /one.
		if c.started.Load() != 2 || c.running.Load() != 2 {
			t.Fatalf("started %d, running %d, want 2 and 2", c.started.Load(), c.running.Load())
		}
		close(c.gate)
		synctest.Wait()
		for i, r := range []*ccRequest{r1, r2, r3} {
			if !r.finished() || r.rec.Code != 200 {
				t.Fatalf("request %d: %v %d", i, r.finished(), r.rec.Code)
			}
		}
		if c.started.Load() != 3 {
			t.Fatalf("started = %d", c.started.Load())
		}
	})
}

// A declaration limit cannot apply to a lifespan dependency (it is resolved once, at
// Startup): the combinations that would silently ignore it are Build errors that say what
// to do instead; a provider limit on a lifespan dependency is fine.
func TestMaxConcurrencyOnALifespanDeclarationIsABuildError(t *testing.T) {
	t.Parallel()
	const want = "not supported"
	t.Run("tag with scope", func(t *testing.T) {
		t.Parallel()
		a := New()
		Provide(a, func(context.Context, ldNoIn) (ldConf, error) { return "", nil })
		Get(a, "/x", func(context.Context, struct {
			C ldConf `depends:"scope=lifespan,max_concurrency=2"`
		}) (string, error) {
			return "", nil
		}, Name("x"))
		err := a.Build()
		if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "ProvideMaxConcurrency") {
			t.Fatalf("Build = %v", err)
		}
	})
	t.Run("tag with a lifespan provider", func(t *testing.T) {
		t.Parallel()
		a := New()
		Provide(a, func(context.Context, ldNoIn) (ldConf, error) { return "", nil }, ldLife)
		Get(a, "/x", func(context.Context, struct {
			C ldConf `depends:"max_concurrency=2"`
		}) (string, error) {
			return "", nil
		}, Name("x"))
		if err := a.Build(); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("Build = %v", err)
		}
	})
	t.Run("Dependencies", func(t *testing.T) {
		t.Parallel()
		a := New()
		Provide(a, func(context.Context, ldNoIn) (ldConf, error) { return "", nil })
		Get(a, "/x", func(context.Context, struct{}) (string, error) { return "", nil }, Name("x"),
			Dependencies(di.Dep[ldConf](di.DepScope(di.ScopeLifespan), di.DepMaxConcurrency(1))))
		if err := a.Build(); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("Build = %v", err)
		}
	})
	t.Run("provider limit", func(t *testing.T) {
		t.Parallel()
		a := New()
		Provide(a, func(context.Context, ldNoIn) (ldConf, error) { return "", nil }, ldLife, di.ProvideMaxConcurrency(1))
		Get(a, "/x", func(context.Context, struct {
			C ldConf `depends:""`
		}) (string, error) {
			return "", nil
		}, Name("x"))
		if err := a.Build(); err != nil {
			t.Fatalf("Build = %v", err)
		}
	})
	t.Run("DepMaxConcurrency(0)", func(t *testing.T) {
		t.Parallel()
		a := New()
		Provide(a, func(context.Context, ldNoIn) (ldConf, error) { return "", nil })
		Get(a, "/x", func(context.Context, struct{}) (string, error) { return "", nil }, Name("x"),
			Dependencies(di.Dep[ldConf](di.DepMaxConcurrency(0))))
		if err := a.Build(); err == nil || !strings.Contains(err.Error(), "at least 1") {
			t.Fatalf("Build = %v", err)
		}
	})
}

// The semaphores belong to the App: a router with a limited provider that two Apps include
// (an app factory called by every test) does not make the Apps wait for each other, and
// the limit holds in each.
func TestMaxConcurrencyIsPerApp(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c := &ccCounters{gate: make(chan struct{})}
		router := NewRouter()
		Provide(router, func(context.Context, ldNoIn) (*ccRes, error) {
			c.enter()
			defer c.leave()
			<-c.gate
			return &ccRes{}, nil
		}, di.ProvideMaxConcurrency(1))
		Get(router, "/x", func(context.Context, struct {
			R *ccRes `depends:""`
		}) (string, error) {
			return "ok", nil
		}, Name("x"))
		a1, a2 := New(), New()
		a1.IncludeRouter(router)
		a2.IncludeRouter(router)
		r1 := ccGo(context.Background(), a1, "/x")
		r1b := ccGo(context.Background(), a1, "/x") // waits: the same App
		r2 := ccGo(context.Background(), a2, "/x")  // does not
		synctest.Wait()
		if c.started.Load() != 2 {
			t.Fatalf("started = %d, want 2 (one per App)", c.started.Load())
		}
		close(c.gate)
		synctest.Wait()
		for i, r := range []*ccRequest{r1, r1b, r2} {
			if !r.finished() || r.rec.Code != 200 {
				t.Fatalf("request %d: %v %d", i, r.finished(), r.rec.Code)
			}
		}
		if c.peak.Load() != 2 {
			t.Fatalf("peak = %d, want 2", c.peak.Load())
		}
	})
}
