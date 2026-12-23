package exitstack_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/internal/exitstack"
)

type fn = func(context.Context, error) error

func TestUnwindRunsLIFOAndPassesTheError(t *testing.T) {
	t.Parallel()
	var order []string
	var seen []error
	mk := func(name string) fn {
		return func(_ context.Context, err error) error {
			order = append(order, name)
			seen = append(seen, err)
			return nil
		}
	}
	got := exitstack.Unwind(context.Background(), []fn{mk("a"), mk("b"), mk("c")}, errHandler)
	if got != nil {
		t.Fatalf("Unwind = %v, want nil", got)
	}
	if !slices.Equal(order, []string{"c", "b", "a"}) {
		t.Fatalf("order = %v", order)
	}
	for i, e := range seen {
		if e != errHandler {
			t.Fatalf("cleanup %d got %v, want the handler error itself", i, e)
		}
	}
}

func TestUnwindEmpty(t *testing.T) {
	t.Parallel()
	if got := exitstack.Unwind(context.Background(), nil, errHandler); got != nil {
		t.Fatalf("Unwind(nil) = %v", got)
	}
}

func TestUnwindReturnsOnlyTheFailuresNewestFirst(t *testing.T) {
	t.Parallel()
	var seenByA error
	fns := []fn{
		func(_ context.Context, err error) error { seenByA = err; return nil },
		func(context.Context, error) error { return errB },
		func(context.Context, error) error { return errA },
	}
	got := exitstack.Unwind(context.Background(), fns, errHandler)
	// c fails with errA, then b with errB; a sees both and the handler's error.
	if !errors.Is(got, errA) || !errors.Is(got, errB) || errors.Is(got, errHandler) {
		t.Fatalf("Unwind = %v", got)
	}
	var j interface{ Unwrap() []error }
	if !errors.As(got, &j) || j.Unwrap()[0] != errB {
		t.Fatalf("the newest failure must come first: %v", got)
	}
	if !errors.Is(seenByA, errA) || !errors.Is(seenByA, errB) || !errors.Is(seenByA, errHandler) {
		t.Fatalf("the last cleanup saw %v", seenByA)
	}
}

// A cleanup that returns the error it was given (finally: raise) changes nothing: it is
// not a new failure and the next cleanup still gets the very same error.
func TestUnwindReturningTheSameErrorIsNotAFailure(t *testing.T) {
	t.Parallel()
	var seen error
	fns := []fn{
		func(_ context.Context, err error) error { seen = err; return nil },
		func(_ context.Context, err error) error { return err },
	}
	if got := exitstack.Unwind(context.Background(), fns, errHandler); got != nil {
		t.Fatalf("Unwind = %v, want nil", got)
	}
	if seen != errHandler {
		t.Fatalf("the next cleanup got %v, want the handler error itself", seen)
	}
}

// An error type that cannot be compared must not make Unwind panic; such an error cannot
// be recognised as the one that was passed in, so returning it is a failure.
type uncomparableError struct{ s []string }

func (e uncomparableError) Error() string { return "uncomparable" }

func TestUnwindUncomparableErrors(t *testing.T) {
	t.Parallel()
	in := uncomparableError{s: []string{"x"}}
	fns := []fn{func(_ context.Context, err error) error { return err }}
	if got := exitstack.Unwind(context.Background(), fns, in); got == nil {
		t.Fatal("an uncomparable error that is returned is a failure")
	}
}

func TestUnwindRecoversPanics(t *testing.T) {
	t.Parallel()
	ran := false
	fns := []fn{
		func(context.Context, error) error { ran = true; return nil },
		func(context.Context, error) error { panic(errA) },
	}
	got := exitstack.Unwind(context.Background(), fns, nil)
	if !ran {
		t.Fatal("the cleanup after a panicking one must run")
	}
	var pe *exitstack.PanicError
	if !errors.As(got, &pe) || !errors.Is(got, errA) {
		t.Fatalf("Unwind = %v, want a PanicError that unwraps to the panic value", got)
	}
}

func TestUnwindRunsAfterCancellation(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var cerr error
	fns := []fn{func(ctx context.Context, _ error) error { cerr = ctx.Err(); return nil }}
	exitstack.Unwind(ctx, fns, nil)
	if cerr != nil {
		t.Fatalf("the context of a cleanup must not be cancelled: %v", cerr)
	}
}

// Stack.Close is Unwind over what was pushed: the two agree.
func TestCloseAgreesWithUnwind(t *testing.T) {
	t.Parallel()
	fns := []fn{
		func(context.Context, error) error { return errA },
		func(_ context.Context, err error) error { return err },
		func(context.Context, error) error { return errB },
	}
	var s exitstack.Stack
	for _, f := range fns {
		if err := s.Push(f); err != nil {
			t.Fatal(err)
		}
	}
	a := s.Close(context.Background(), errHandler)
	b := exitstack.Unwind(context.Background(), fns, errHandler)
	if a.Error() != b.Error() {
		t.Fatalf("Close = %q, Unwind = %q", a, b)
	}
}

// A comparable struct can still panic when compared: its interface field holds a slice.
type panickyCompare struct{ v any }

func (panickyCompare) Error() string { return "panicky" }

func TestUnwindComparisonThatPanics(t *testing.T) {
	t.Parallel()
	in := panickyCompare{v: []int{1}}
	fns := []fn{func(_ context.Context, err error) error { return err }}
	// The same value is returned, but comparing it would panic: it is not recognised.
	if got := exitstack.Unwind(context.Background(), fns, in); got == nil {
		t.Fatal("an error that cannot be compared is a failure when returned")
	}
}
