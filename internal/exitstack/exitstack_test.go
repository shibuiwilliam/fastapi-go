package exitstack_test

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/internal/exitstack"
)

var (
	errHandler = errors.New("handler failed")
	errA       = errors.New("cleanup A failed")
	errB       = errors.New("cleanup B failed")
)

type step struct {
	name string
	ret  error // returned by the cleanup
	boom any   // panic value, if non-nil
}

func TestCloseTable(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		steps     []step // pushed in this order
		closeErr  error
		wantOrder []string
		wantErrIs []error
		wantNil   bool
	}{
		{
			name:      "empty stack",
			wantOrder: nil,
			wantNil:   true,
		},
		{
			name:      "LIFO order",
			steps:     []step{{name: "a"}, {name: "b"}, {name: "c"}},
			wantOrder: []string{"c", "b", "a"},
			wantNil:   true,
		},
		{
			name:      "handler error reaches every cleanup but is not returned",
			steps:     []step{{name: "a"}, {name: "b"}},
			closeErr:  errHandler,
			wantOrder: []string{"b", "a"},
			wantNil:   true,
		},
		{
			name:      "cleanup error is returned and later cleanups still run",
			steps:     []step{{name: "a"}, {name: "b", ret: errB}, {name: "c"}},
			wantOrder: []string{"c", "b", "a"},
			wantErrIs: []error{errB},
		},
		{
			name:      "errors from several cleanups are aggregated",
			steps:     []step{{name: "a", ret: errA}, {name: "b", ret: errB}},
			closeErr:  errHandler,
			wantOrder: []string{"b", "a"},
			wantErrIs: []error{errA, errB},
		},
		{
			name:      "panicking cleanup becomes PanicError and does not stop the rest",
			steps:     []step{{name: "a"}, {name: "b", boom: "kaboom"}, {name: "c"}},
			wantOrder: []string{"c", "b", "a"},
			wantErrIs: []error{&exitstack.PanicError{}},
		},
		{
			name:      "panic with an error value is unwrappable",
			steps:     []step{{name: "a", boom: errA}},
			wantOrder: []string{"a"},
			wantErrIs: []error{errA},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var order []string
			var s exitstack.Stack
			for _, st := range tc.steps {
				if err := s.Push(func(ctx context.Context, err error) error {
					order = append(order, st.name)
					if st.boom != nil {
						panic(st.boom)
					}
					return st.ret
				}); err != nil {
					t.Fatal(err)
				}
			}
			err := s.Close(context.Background(), tc.closeErr)
			if fmt.Sprint(order) != fmt.Sprint(tc.wantOrder) {
				t.Fatalf("order = %v, want %v", order, tc.wantOrder)
			}
			if tc.wantNil && err != nil {
				t.Fatalf("err = %v, want nil", err)
			}
			for _, want := range tc.wantErrIs {
				if _, ok := want.(*exitstack.PanicError); ok {
					var got *exitstack.PanicError
					if !errors.As(err, &got) {
						t.Fatalf("err = %v, want *PanicError", err)
					}
					if len(got.Stack) == 0 {
						t.Fatal("PanicError.Stack is empty")
					}
					continue
				}
				if !errors.Is(err, want) {
					t.Fatalf("err = %v, want it to wrap %v", err, want)
				}
			}
		})
	}
}

func TestErrorPropagation(t *testing.T) {
	t.Parallel()
	// Mirrors AsyncExitStack: the exception seen by an exit callback is the
	// one raised by the previous (inner) callback, chained onto the original.
	var s exitstack.Stack
	var seenA, seenB, seenC error
	_ = s.Push(func(_ context.Context, err error) error { seenA = err; return nil })
	_ = s.Push(func(_ context.Context, err error) error { seenB = err; return errB })
	_ = s.Push(func(_ context.Context, err error) error { seenC = err; return errA })

	_ = s.Close(context.Background(), errHandler)

	if seenC != errHandler {
		t.Fatalf("first cleanup saw %v, want the handler error", seenC)
	}
	if !errors.Is(seenB, errHandler) || !errors.Is(seenB, errA) {
		t.Fatalf("second cleanup saw %v, want handler error joined with %v", seenB, errA)
	}
	if !errors.Is(seenA, errHandler) || !errors.Is(seenA, errA) || !errors.Is(seenA, errB) {
		t.Fatalf("third cleanup saw %v, want all previous errors", seenA)
	}
}

func TestNilErrorStaysNil(t *testing.T) {
	t.Parallel()
	var s exitstack.Stack
	saw := errors.New("sentinel")
	_ = s.Push(func(_ context.Context, err error) error { saw = err; return nil })
	if err := s.Close(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if saw != nil {
		t.Fatalf("cleanup saw %v, want nil", saw)
	}
}

func TestCleanupRunsAfterContextCancel(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	type key struct{}
	ctx = context.WithValue(ctx, key{}, "v")
	cancel()

	var s exitstack.Stack
	var ctxErr error
	var val any
	ran := false
	_ = s.Push(func(c context.Context, _ error) error {
		ran = true
		ctxErr = c.Err()
		val = c.Value(key{})
		return nil
	})
	if err := s.Close(ctx, context.Canceled); err != nil {
		t.Fatal(err)
	}
	if !ran {
		t.Fatal("cleanup did not run")
	}
	if ctxErr != nil {
		t.Fatalf("cleanup ctx.Err() = %v, want nil (cancellation detached)", ctxErr)
	}
	if val != "v" {
		t.Fatalf("cleanup ctx lost values: %v", val)
	}
}

func TestCloseIsIdempotent(t *testing.T) {
	t.Parallel()
	var s exitstack.Stack
	n := 0
	_ = s.Push(func(context.Context, error) error { n++; return errA })
	if err := s.Close(context.Background(), nil); !errors.Is(err, errA) {
		t.Fatalf("first Close = %v", err)
	}
	if err := s.Close(context.Background(), errHandler); err != nil {
		t.Fatalf("second Close = %v, want nil", err)
	}
	if n != 1 {
		t.Fatalf("cleanup ran %d times, want 1", n)
	}
	if !s.Closed() {
		t.Fatal("Closed() = false")
	}
}

func TestPushAfterClose(t *testing.T) {
	t.Parallel()
	var s exitstack.Stack
	_ = s.Close(context.Background(), nil)
	ran := false
	err := s.Push(func(context.Context, error) error { ran = true; return nil })
	if !errors.Is(err, exitstack.ErrClosed) {
		t.Fatalf("Push = %v, want ErrClosed", err)
	}
	if ran {
		t.Fatal("cleanup must not run implicitly")
	}
}

func TestPushFromWithinCleanup(t *testing.T) {
	t.Parallel()
	var s exitstack.Stack
	var pushErr error
	_ = s.Push(func(context.Context, error) error {
		pushErr = s.Push(func(context.Context, error) error { return nil })
		return nil
	})
	_ = s.Close(context.Background(), nil)
	if !errors.Is(pushErr, exitstack.ErrClosed) {
		t.Fatalf("Push during Close = %v, want ErrClosed", pushErr)
	}
}

func TestPushNilIsNoop(t *testing.T) {
	t.Parallel()
	var s exitstack.Stack
	if err := s.Push(nil); err != nil {
		t.Fatal(err)
	}
	if s.Len() != 0 {
		t.Fatalf("Len = %d", s.Len())
	}
}

func TestLen(t *testing.T) {
	t.Parallel()
	var s exitstack.Stack
	_ = s.Push(func(context.Context, error) error { return nil })
	_ = s.Push(func(context.Context, error) error { return nil })
	if s.Len() != 2 {
		t.Fatalf("Len = %d", s.Len())
	}
	_ = s.Close(context.Background(), nil)
	if s.Len() != 0 {
		t.Fatalf("Len after Close = %d", s.Len())
	}
}

func TestRunClosesWithHandlerError(t *testing.T) {
	t.Parallel()
	var s exitstack.Stack
	var saw error
	_ = s.Push(func(_ context.Context, err error) error { saw = err; return errA })
	err := s.Run(context.Background(), func(context.Context) error { return errHandler })
	if saw != errHandler {
		t.Fatalf("cleanup saw %v", saw)
	}
	if !errors.Is(err, errHandler) || !errors.Is(err, errA) {
		t.Fatalf("Run = %v, want handler error and cleanup error", err)
	}
}

func TestRunSuccess(t *testing.T) {
	t.Parallel()
	var s exitstack.Stack
	_ = s.Push(func(_ context.Context, err error) error {
		if err != nil {
			t.Errorf("cleanup saw %v", err)
		}
		return nil
	})
	if err := s.Run(context.Background(), func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if !s.Closed() {
		t.Fatal("stack not closed")
	}
}

func TestRunPanicRunsCleanupThenRepanics(t *testing.T) {
	t.Parallel()
	var s exitstack.Stack
	var saw error
	_ = s.Push(func(_ context.Context, err error) error { saw = err; return nil })

	func() {
		defer func() {
			r := recover()
			if r != "boom" {
				t.Fatalf("recovered %v, want original panic value", r)
			}
		}()
		_ = s.Run(context.Background(), func(context.Context) error { panic("boom") })
		t.Fatal("Run returned after panic")
	}()

	var pe *exitstack.PanicError
	if !errors.As(saw, &pe) || pe.Value != "boom" {
		t.Fatalf("cleanup saw %v, want PanicError(boom)", saw)
	}
	if !s.Closed() {
		t.Fatal("stack not closed")
	}
}

func TestPanicErrorMessage(t *testing.T) {
	t.Parallel()
	e := &exitstack.PanicError{Value: "x"}
	if !strings.Contains(e.Error(), "panic") || !strings.Contains(e.Error(), "x") {
		t.Fatalf("Error() = %q", e.Error())
	}
}

func TestConcurrentPushAndClose(t *testing.T) {
	t.Parallel()
	const pushers = 64
	var s exitstack.Stack
	var accepted, rejected, ran atomic.Int64
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range pushers {
		wg.Go(func() {
			<-start
			err := s.Push(func(context.Context, error) error {
				ran.Add(1)
				return nil
			})
			switch {
			case err == nil:
				accepted.Add(1)
			case errors.Is(err, exitstack.ErrClosed):
				rejected.Add(1)
			default:
				t.Errorf("Push = %v", err)
			}
		})
	}
	wg.Go(func() {
		<-start
		_ = s.Close(context.Background(), nil)
	})
	close(start)
	wg.Wait()
	// Close has returned; every accepted callback must have run exactly once
	// and no rejected one may have run.
	if accepted.Load()+rejected.Load() != pushers {
		t.Fatalf("accepted=%d rejected=%d", accepted.Load(), rejected.Load())
	}
	if ran.Load() != accepted.Load() {
		t.Fatalf("ran=%d accepted=%d rejected=%d", ran.Load(), accepted.Load(), rejected.Load())
	}
}

func TestConcurrentClose(t *testing.T) {
	t.Parallel()
	var s exitstack.Stack
	var mu sync.Mutex
	n := 0
	_ = s.Push(func(context.Context, error) error { mu.Lock(); n++; mu.Unlock(); return nil })
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() { _ = s.Close(context.Background(), nil) })
	}
	wg.Wait()
	if n != 1 {
		t.Fatalf("ran %d times", n)
	}
}

// TestTwoStages shows the function/request layering used by the request
// handler: the function stack closes before the response is sent, the
// request stack afterwards.
func TestTwoStages(t *testing.T) {
	t.Parallel()
	var order []string
	var req, fn exitstack.Stack
	_ = req.Push(func(context.Context, error) error { order = append(order, "r-exit"); return nil })
	_ = fn.Push(func(context.Context, error) error { order = append(order, "f-exit"); return nil })
	order = append(order, "endpoint")
	_ = fn.Close(context.Background(), nil)
	order = append(order, "send")
	_ = req.Close(context.Background(), nil)
	if got := fmt.Sprint(order); got != "[endpoint f-exit send r-exit]" {
		t.Fatalf("order = %s", got)
	}
}

type errTypeA struct{}

func (errTypeA) Error() string { return "type A" }
func (errTypeA) Kind() string  { return "A" }

type errTypeB struct{}

func (errTypeB) Error() string { return "type B" }
func (errTypeB) Kind() string  { return "B" }

func TestNewestErrorComesFirst(t *testing.T) {
	t.Parallel()
	// Both errors satisfy the same interface so errors.As returns whichever
	// the joined error exposes first.
	type namer interface{ Kind() string }
	var s exitstack.Stack
	_ = s.Push(func(context.Context, error) error { return errTypeB{} })
	err := s.Close(context.Background(), errTypeA{})
	var got namer
	if !errors.As(err, &got) {
		t.Fatal("errors.As failed")
	}
	if _, ok := got.(errTypeB); !ok {
		t.Fatalf("errors.As found %T, want the cleanup error", got)
	}

	// Same through Run: handler returns A, cleanup returns B; B wins.
	var s2 exitstack.Stack
	_ = s2.Push(func(context.Context, error) error { return errTypeB{} })
	err = s2.Run(context.Background(), func(context.Context) error { return errTypeA{} })
	got = nil
	if !errors.As(err, &got) {
		t.Fatal("errors.As failed")
	}
	if _, ok := got.(errTypeB); !ok {
		t.Fatalf("Run: errors.As found %T, want the cleanup error", got)
	}
	if !errors.Is(err, errTypeA{}) || !errors.Is(err, errTypeB{}) {
		t.Fatalf("Run err %v lost an error", err)
	}

	// The error seen by the next cleanup also has the newest first.
	var s3 exitstack.Stack
	var saw error
	_ = s3.Push(func(_ context.Context, err error) error { saw = err; return nil })
	_ = s3.Push(func(context.Context, error) error { return errTypeB{} })
	_ = s3.Close(context.Background(), errTypeA{})
	got = nil
	if !errors.As(saw, &got) {
		t.Fatal("errors.As failed")
	}
	if _, ok := got.(errTypeB); !ok {
		t.Fatalf("next cleanup: errors.As found %T, want newest", got)
	}
}

func TestRunGoexitClosesWithoutPanic(t *testing.T) {
	t.Parallel()
	var s exitstack.Stack
	var saw error
	var rec any
	reachedAfter := false
	done := make(chan struct{})
	_ = s.Push(func(_ context.Context, err error) error { saw = err; return nil })
	go func() {
		defer close(done)
		defer func() { rec = recover() }()
		_ = s.Run(context.Background(), func(context.Context) error {
			runtime.Goexit()
			return nil
		})
		reachedAfter = true
	}()
	<-done
	if reachedAfter {
		t.Fatal("Run returned normally after Goexit")
	}
	if rec != nil {
		t.Fatalf("unexpected panic: %v", rec)
	}
	if saw == nil {
		t.Fatal("cleanup did not run with a non-nil error")
	}
	var pe *exitstack.PanicError
	if errors.As(saw, &pe) {
		t.Fatalf("Goexit reported as panic: %v", saw)
	}
	if !s.Closed() {
		t.Fatal("stack not closed")
	}
}

func TestRunPanicWithFailingCleanup(t *testing.T) {
	t.Parallel()
	var s exitstack.Stack
	var saw error
	// Pushed first, runs last: sees the panic and the failure of the later push.
	_ = s.Push(func(_ context.Context, err error) error { saw = err; return nil })
	_ = s.Push(func(context.Context, error) error { return errA })
	func() {
		defer func() {
			if r := recover(); r != "boom" {
				t.Fatalf("recovered %v, want original panic value", r)
			}
		}()
		_ = s.Run(context.Background(), func(context.Context) error { panic("boom") })
	}()
	var pe *exitstack.PanicError
	if !errors.As(saw, &pe) || pe.Value != "boom" {
		t.Fatalf("saw %v, want PanicError(boom)", saw)
	}
	if !errors.Is(saw, errA) {
		t.Fatalf("saw %v, want it to include the cleanup failure", saw)
	}
}

func TestConcurrentCloseWaitsForFirst(t *testing.T) {
	t.Parallel()
	var s exitstack.Stack
	entered := make(chan struct{})
	release := make(chan struct{})
	_ = s.Push(func(context.Context, error) error {
		close(entered)
		<-release
		return nil
	})
	first := make(chan error, 1)
	go func() { first <- s.Close(context.Background(), nil) }()
	<-entered

	second := make(chan error, 1)
	go func() { second <- s.Close(context.Background(), nil) }()
	select {
	case <-second:
		t.Fatal("second Close returned before the first finished")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	for _, ch := range []chan error{first, second} {
		select {
		case err := <-ch:
			if err != nil {
				t.Fatalf("Close = %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("Close did not return")
		}
	}
}

func TestReentrantCloseDoesNotDeadlock(t *testing.T) {
	t.Parallel()
	var s exitstack.Stack
	inner := errors.New("unset")
	_ = s.Push(func(ctx context.Context, _ error) error {
		inner = s.Close(ctx, errHandler)
		return nil
	})
	done := make(chan error, 1)
	go func() { done <- s.Close(context.Background(), nil) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Close = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("deadlock: Close from inside a cleanup did not return")
	}
	if inner != nil {
		t.Fatalf("inner Close = %v, want nil", inner)
	}
}
