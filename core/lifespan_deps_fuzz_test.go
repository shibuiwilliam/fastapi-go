package core

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/core/di"
)

// FuzzLifespanDependencies builds a graph of lifespan-scoped (and not) dependencies, picks
// by the fuzzer's choice which are lifespan scoped, which have a teardown, which fail or
// panic, which are overridden and which have a max_concurrency limit, and runs
// Startup, a request and Shutdown. Whatever the choice: nothing hangs or panics out of
// Startup; Startup fails exactly when a lifespan dependency that the routes reach fails;
// everything that opened was closed exactly once and a dependency is closed before what it
// depends on; and when Startup works every lifespan dependency opened once and the request
// uses the shared values.
//
//	n0 <- n1 <- n3 <- n4 <- handler
//	n0 <- n2 <- n3 <- R  <- handler        (R is never lifespan scoped)
//	n5 <- handler
type (
	fzl0 int
	fzl1 int
	fzl2 int
	fzl3 int
	fzl4 int
	fzl5 int
	fzlR int
)

type fzlState struct {
	mu      sync.Mutex
	opened  [6]int
	closed  [6]int
	order   []int // the order of the lifespan closes
	ropened [7]atomic.Int32
	rclosed [7]atomic.Int32
}

func (s *fzlState) open(i int) { s.mu.Lock(); s.opened[i]++; s.mu.Unlock() }
func (s *fzlState) close(i int) {
	s.mu.Lock()
	s.closed[i]++
	s.order = append(s.order, i)
	s.mu.Unlock()
}

// fzlDeps are the dependencies of the nodes, by index.
var fzlDeps = [6][]int{{}, {0}, {0}, {1, 2}, {3}, {}}

func FuzzLifespanDependencies(f *testing.F) {
	f.Add(uint32(0))
	f.Add(uint32(0b111111))                       // everything lifespan scoped
	f.Add(uint32(0b111111) | 0b111111<<6)         // + teardowns
	f.Add(uint32(0b111111) | 0b111111<<6 | 1<<12) // + node 0 fails
	f.Add(uint32(0b111111) | 0b111111<<6 | 2<<16) // + node 2 panics
	f.Add(uint32(0b111111) | 0b001000<<24)        // node 3 overridden
	f.Add(uint32(0b111111) | 0b111111<<6 | 0b110000<<18)
	f.Fuzz(func(t *testing.T, bits uint32) {
		life := func(i int) bool { return bits>>i&1 == 1 }
		cleanup := func(i int) bool { return bits>>(6+i)&1 == 1 }
		behave := func(i int) int { return int(bits >> (12 + 2*i) & 3) } // 0, 3 ok; 1 error; 2 panic
		overridden := func(i int) bool { return bits>>(24+i)&1 == 1 }
		limit := func(i int) bool { return bits>>(30)&1 == 1 && i%2 == 0 }

		var st fzlState
		boom := errors.New("fuzz failure")
		step := func(i int, req bool) error {
			if req {
				st.ropened[i].Add(1)
			} else {
				st.open(i)
			}
			switch behave(i) {
			case 1:
				return boom
			case 2:
				panic(fmt.Sprintf("node %d panics", i))
			}
			return nil
		}
		closer := func(i int, req bool) di.Cleanup {
			if !cleanup(i) {
				return nil
			}
			return func(context.Context, error) error {
				if req {
					st.rclosed[i].Add(1)
				} else {
					st.close(i)
				}
				return nil
			}
		}
		opts := func(i int) []di.ProvideOption {
			var o []di.ProvideOption
			if life(i) {
				o = append(o, di.ProvideScope(di.ScopeLifespan))
			}
			if limit(i) {
				o = append(o, di.ProvideMaxConcurrency(1))
			}
			return o
		}
		a := New()
		// The same function shape for every node; each has its own In and T.
		ProvideWithCleanup(a, func(context.Context, struct{}) (fzl0, di.Cleanup, error) {
			err := step(0, !life(0))
			return 0, closer(0, !life(0)), err
		}, opts(0)...)
		ProvideWithCleanup(a, func(_ context.Context, in struct {
			A fzl0 `depends:""`
		}) (fzl1, di.Cleanup, error) {
			err := step(1, !life(1))
			return 1, closer(1, !life(1)), err
		}, opts(1)...)
		ProvideWithCleanup(a, func(_ context.Context, in struct {
			A fzl0 `depends:""`
		}) (fzl2, di.Cleanup, error) {
			err := step(2, !life(2))
			return 2, closer(2, !life(2)), err
		}, opts(2)...)
		ProvideWithCleanup(a, func(_ context.Context, in struct {
			A fzl1 `depends:""`
			B fzl2 `depends:""`
		}) (fzl3, di.Cleanup, error) {
			err := step(3, !life(3))
			return 3, closer(3, !life(3)), err
		}, opts(3)...)
		ProvideWithCleanup(a, func(_ context.Context, in struct {
			A fzl3 `depends:""`
		}) (fzl4, di.Cleanup, error) {
			err := step(4, !life(4))
			return 4, closer(4, !life(4)), err
		}, opts(4)...)
		ProvideWithCleanup(a, func(context.Context, struct{}) (fzl5, di.Cleanup, error) {
			err := step(5, !life(5))
			return 5, closer(5, !life(5)), err
		}, opts(5)...)
		Provide(a, func(_ context.Context, in struct {
			A fzl3 `depends:""`
		}) (fzlR, error) {
			st.ropened[6].Add(1)
			return 6, nil
		})
		// An override has no dependencies; it keeps the scope of what it replaces.
		if overridden(0) {
			OverrideWithCleanup[fzl0](a, func(context.Context, struct{}) (fzl0, di.Cleanup, error) {
				err := step(0, !life(0))
				return 0, closer(0, !life(0)), err
			})
		}
		if overridden(3) {
			OverrideWithCleanup[fzl3](a, func(context.Context, struct{}) (fzl3, di.Cleanup, error) {
				err := step(3, !life(3))
				return 3, closer(3, !life(3)), err
			})
		}
		if overridden(5) {
			OverrideWithCleanup[fzl5](a, func(context.Context, struct{}) (fzl5, di.Cleanup, error) {
				err := step(5, !life(5))
				return 5, closer(5, !life(5)), err
			})
		}
		Get(a, "/x", func(_ context.Context, in struct {
			N4 fzl4 `depends:""`
			N5 fzl5 `depends:""`
			R  fzlR `depends:""`
		}) (string, error) {
			return fmt.Sprintf("%d%d%d", in.N4, in.N5, in.R), nil
		}, Name("x"))

		if err := a.Build(); err != nil {
			// A lifespan dependency that needs a request-scoped one is a definition error.
			if !strings.Contains(err.Error(), "DependencyScopeError") {
				t.Fatalf("Build = %v", err)
			}
			return
		}

		// Which lifespan nodes does the route reach, and does one of them fail?
		reach := map[int]bool{}
		var visit func(i int)
		visit = func(i int) {
			if reach[i] {
				return
			}
			reach[i] = true
			if (i == 0 && overridden(0)) || (i == 3 && overridden(3)) {
				return // the override has no dependencies
			}
			for _, d := range fzlDeps[i] {
				visit(d)
			}
		}
		visit(4)
		visit(5)
		visit(3) // R
		wantErr := false
		for i := range reach {
			if life(i) && (behave(i) == 1 || behave(i) == 2) {
				wantErr = true
			}
		}

		var startErr error
		done := make(chan struct{})
		go func() {
			defer close(done)
			startErr = a.Startup(context.Background())
		}()
		select {
		case <-done:
		case <-time.After(20 * time.Second):
			t.Fatal("Startup does not return")
		}
		if (startErr != nil) != wantErr {
			t.Fatalf("Startup = %v, want an error: %v (bits %b)", startErr, wantErr, bits)
		}
		st.mu.Lock()
		for i := range 6 {
			if life(i) && st.opened[i] > 1 {
				t.Fatalf("node %d opened %d times", i, st.opened[i])
			}
			if startErr == nil && life(i) && reach[i] && st.opened[i] != 1 {
				t.Fatalf("node %d opened %d times at a successful Startup", i, st.opened[i])
			}
		}
		st.mu.Unlock()

		var code int
		var body string
		if startErr == nil {
			rec := httptest.NewRecorder()
			a.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
			code, body = rec.Code, rec.Body.String()
			// The request-level dependencies fail as their behaviour says.
			reqFails := false
			for i := range 6 {
				if !life(i) && reach[i] && (behave(i) == 1 || behave(i) == 2) {
					reqFails = true
				}
			}
			if !reqFails && (code != 200 || body != `"456"`) {
				t.Fatalf("request = %d %q (bits %b)", code, body, bits)
			}
			if reqFails && code != 500 {
				t.Fatalf("request = %d %q, want 500 (bits %b)", code, body, bits)
			}
			cuWait(a)
		}
		if err := a.Shutdown(context.Background()); err != nil {
			t.Fatalf("Shutdown = %v", err)
		}
		cuWait(a)

		st.mu.Lock()
		defer st.mu.Unlock()
		for i := range 6 {
			// A provider that failed has no teardown (the one it returned with the error is not run).
			if failing := behave(i) == 1 || behave(i) == 2; life(i) && cleanup(i) && st.closed[i] != st.opened[i]*b2i(!failing) {
				t.Fatalf("node %d: opened %d, closed %d (bits %b)", i, st.opened[i], st.closed[i], bits)
			}
		}
		// A dependency is closed after what depends on it.
		pos := func(n int) int { return slices.Index(st.order, n) }
		for i, ds := range fzlDeps {
			if overridden(i) {
				continue // the override has no dependencies
			}
			for _, d := range ds {
				if pi, pd := pos(i), pos(d); pi >= 0 && pd >= 0 && pi > pd {
					t.Fatalf("node %d was closed after node %d, which it depends on: %v", i, d, st.order)
				}
			}
		}
		// Per request, every teardown ran.
		for i := range 6 {
			if !life(i) && cleanup(i) && behave(i) == 0 && int(st.ropened[i].Load()) != int(st.rclosed[i].Load()) {
				t.Fatalf("request node %d: opened %d, closed %d", i, st.ropened[i].Load(), st.rclosed[i].Load())
			}
		}
	})
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
