package exitstack

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"runtime/debug"
	"sync"
)

// ErrClosed is returned by [Stack.Push] when the stack has already been
// closed (or is being closed). The callback is not retained and not run.
var ErrClosed = errors.New("exitstack: stack is closed")

// PanicError reports a panic that was recovered while running a cleanup
// callback or the function given to [Stack.Run]. It unwraps to Value when the
// panic value is an error.
type PanicError struct {
	// Value is the value passed to panic.
	Value any
	// Stack is the goroutine stack captured at recovery time.
	Stack []byte
}

// Error implements error.
func (e *PanicError) Error() string {
	return fmt.Sprintf("exitstack: panic: %v", e.Value)
}

// Unwrap returns Value if it is an error, so errors.Is/As see through panics
// that carried an error.
func (e *PanicError) Unwrap() error {
	if err, ok := e.Value.(error); ok {
		return err
	}
	return nil
}

func newPanicError(v any) *PanicError {
	return &PanicError{Value: v, Stack: debug.Stack()}
}

// errGoexit is the in-flight error given to cleanups when the function passed
// to [Stack.Run] terminated its goroutine with runtime.Goexit.
var errGoexit = errors.New("exitstack: goroutine exited via runtime.Goexit")

// closingKey marks contexts handed to cleanup callbacks so that a callback
// calling Close on its own stack (with the context it was given) is detected
// instead of deadlocking.
type closingKey struct{ s *Stack }

// Stack is a LIFO stack of cleanup callbacks (Python: contextlib.AsyncExitStack;
// FastAPI's function_astack / request_astack, one Stack each).
//
// The zero value is an empty, open stack ready to use. A Stack is safe for
// concurrent use. When callbacks are pushed concurrently (for example by
// parallel dependency resolution) they run in the reverse of the order in
// which the Push calls completed, so callers that need a deterministic order
// must push sequentially.
// A Stack must not be copied after first use.
type Stack struct {
	mu     sync.Mutex
	fns    []func(ctx context.Context, err error) error
	closed bool
	done   chan struct{} // closed when the first Close has finished
}

// Push registers fn to run when the stack is closed. fn receives the error
// in flight at that point (see the package documentation) and returns its own
// cleanup failure, if any (Python: an exit callback registered with
// push_async_exit / enter_async_context). A nil fn is ignored.
//
// Push returns [ErrClosed] if the stack was already closed; in that case fn
// is neither stored nor run, and the caller owns the cleanup.
func (s *Stack) Push(fn func(ctx context.Context, err error) error) error {
	if fn == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrClosed
	}
	s.fns = append(s.fns, fn)
	return nil
}

// Len reports the number of registered callbacks.
func (s *Stack) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.fns)
}

// Closed reports whether Close has been called.
func (s *Stack) Closed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

// Close runs all registered callbacks in LIFO order (Python:
// AsyncExitStack.__aexit__ / aclose) and marks the stack closed.
//
// err is the handler-side error, or nil on success; it is passed to the first
// callback. When a callback returns an error (or panics, which is recovered
// into a [*PanicError]) the error handed to the following callbacks becomes
// errors.Join(new, previous): the newest error comes first, so errors.As and
// errors.Is find it before older ones, mirroring Python where an exception
// raised in an exit callback replaces the current one. Close never stops
// early.
//
// A callback that returns the very error it was given (errors that cannot be
// compared excepted) changed nothing: it is not a failure of its own.
//
// The returned error is errors.Join of only the errors produced by the
// callbacks, newest first (nil if there were none); err itself is not
// included because the caller already has it.
//
// Callbacks receive ctx with cancellation removed, so they run to completion
// even if ctx is already done.
//
// Close is idempotent. A second or later call, including a concurrent one,
// runs nothing and returns nil; a concurrent call first waits for the
// in-progress Close to finish. A callback that calls Close on its own stack
// using the context it was given returns nil immediately instead of waiting
// (which would deadlock). Calling Close on its own stack with an unrelated
// context from inside a callback is not supported and will block forever.
func (s *Stack) Close(ctx context.Context, err error) error {
	s.mu.Lock()
	if s.closed {
		done := s.done
		s.mu.Unlock()
		if ctx.Value(closingKey{s}) == nil {
			<-done
		}
		return nil
	}
	s.closed = true
	s.done = make(chan struct{})
	done := s.done
	fns := s.fns
	s.fns = nil
	s.mu.Unlock()
	defer close(done)

	ctx = context.WithValue(context.WithoutCancel(ctx), closingKey{s}, struct{}{})
	return unwind(ctx, fns, err)
}

// Unwind runs fns in reverse order, the way [Stack.Close] runs a stack, without the
// stack: it is for a caller that already holds the callbacks in registration order and
// closes them once (the pipeline of a request keeps its dependencies' cleanups in a
// slice, so that a request that has none pays nothing). err is the error in flight; it
// is passed to the first callback and evolves as described for Close: a callback that
// fails (or panics, as a [*PanicError]) makes errors.Join(new, previous) the error of the
// next ones. A callback that returns the error it was given has changed nothing: it is
// not a failure and the next callback gets the same error (Python: "finally: raise"). The
// result is errors.Join of the failures only, newest first, nil if there were none. fns is
// not modified. Callbacks get ctx without its cancellation.
func Unwind(ctx context.Context, fns []func(ctx context.Context, err error) error, err error) error {
	if len(fns) == 0 {
		return nil
	}
	return unwind(context.WithoutCancel(ctx), fns, err)
}

func unwind(ctx context.Context, fns []func(ctx context.Context, err error) error, err error) error {
	inFlight := err
	var failures error
	for i := len(fns) - 1; i >= 0; i-- {
		cerr := runCleanup(ctx, fns[i], inFlight)
		if cerr == nil || sameError(cerr, inFlight) {
			continue
		}
		failures = errors.Join(cerr, failures)
		inFlight = errors.Join(cerr, inFlight)
	}
	return failures
}

// sameError reports whether a and b are the same error value. An error whose type
// cannot be compared is never the same, and neither is one whose comparison panics (a
// comparable struct with an interface field that holds a map or a slice).
func sameError(a, b error) (same bool) {
	if a == nil || b == nil || !reflect.TypeOf(a).Comparable() || !reflect.TypeOf(b).Comparable() {
		return false
	}
	defer func() {
		if recover() != nil {
			same = false
		}
	}()
	return a == b
}

func runCleanup(ctx context.Context, fn func(context.Context, error) error, err error) (out error) {
	defer func() {
		if r := recover(); r != nil {
			out = newPanicError(r)
		}
	}()
	return fn(ctx, err)
}

// Run calls fn and then closes the stack, passing fn's error to the cleanup
// callbacks (the typical "handler, then function-scope cleanup" sequence).
// The result is errors.Join(cleanupErr, fnErr), newest first like [Stack.Close].
//
// If fn panics, Run closes the stack with a [*PanicError] describing the
// panic, then re-panics with the original value so an outer recovery layer
// (the ServerError middleware) still observes it. If fn terminates the
// goroutine with runtime.Goexit, Run closes the stack (cleanups see a
// non-nil error) and lets the Goexit continue; it does not panic.
func (s *Stack) Run(ctx context.Context, fn func(ctx context.Context) error) (err error) {
	completed := false
	defer func() {
		if completed {
			return
		}
		if r := recover(); r != nil {
			_ = s.Close(ctx, newPanicError(r))
			panic(r)
		}
		// recover() == nil without completion means runtime.Goexit.
		_ = s.Close(ctx, errGoexit)
	}()
	err = fn(ctx)
	completed = true
	cerr := s.Close(ctx, err)
	return errors.Join(cerr, err)
}
