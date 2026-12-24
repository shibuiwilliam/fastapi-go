package core

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
)

// P8-14: the wait for the background tasks ends with the context it is given (the graceful
// timeout of the server), the tasks see why they were cancelled, and a task that does not
// return is given up, not waited for.

var errTestStop = errors.New("test: stop the tasks")

func TestWaitBackgroundCancelsTasksWithTheCause(t *testing.T) {
	t.Parallel()
	seen := make(chan error, 1)
	a := plBGApp(func(bg *responses.BackgroundTasks) {
		bg.AddTask(func(ctx context.Context) error {
			<-ctx.Done()
			seen <- context.Cause(ctx)
			return ctx.Err()
		})
	})
	do(a, "GET", "/x")
	ctx, cancel := context.WithCancelCause(context.Background())
	time.AfterFunc(20*time.Millisecond, func() { cancel(errTestStop) })
	if err := a.WaitBackground(ctx); !errors.Is(err, errTestStop) {
		t.Fatalf("WaitBackground = %v, want the cause of ctx", err)
	}
	select {
	case got := <-seen:
		if !errors.Is(got, errTestStop) {
			t.Errorf("the task saw cause %v, want %v", got, errTestStop)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the task was not cancelled")
	}
}

func TestWaitBackgroundIsBoundedWhenATaskIgnoresItsContext(t *testing.T) {
	t.Parallel()
	release := make(chan struct{}, 1)
	started := make(chan struct{})
	a := plBGApp(func(bg *responses.BackgroundTasks) {
		bg.AddTask(func(context.Context) error {
			close(started)
			<-release // never looks at ctx
			return nil
		})
	})
	a.tasks.grace = 50 * time.Millisecond
	do(a, "GET", "/x")
	<-started
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	begin := time.Now()
	err := a.WaitBackground(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	if d := time.Since(begin); d > 2*time.Second {
		t.Fatalf("WaitBackground took %v for a task that does not return", d)
	}
	// The task is still counted: once it returns, a wait with no limit gets through.
	release2 := make(chan error, 1)
	go func() { release2 <- a.WaitBackground(context.Background()) }()
	select {
	case err := <-release2:
		t.Fatalf("the wait returned while the task runs: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	release <- struct{}{}
	select {
	case err := <-release2:
		if err != nil {
			t.Errorf("second wait = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the wait did not end when the task returned")
	}
}

func TestShutdownStopsWaitingForATaskThatIgnoresItsContext(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	started := make(chan struct{})
	var stopped atomic.Bool
	a := New(Lifespan(func(context.Context, *App) (datastructures.State, ShutdownFunc, error) {
		return nil, func(context.Context) error { stopped.Store(true); return nil }, nil
	}))
	Get(a, "/x", func(_ context.Context, in struct{ BG *responses.BackgroundTasks }) (pgAB, error) {
		in.BG.AddTask(func(context.Context) error {
			close(started)
			<-release
			return nil
		})
		return pgAB{1}, nil
	}, Name("x"))
	t.Cleanup(func() { close(release) })
	a.tasks.grace = 50 * time.Millisecond
	if err := a.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	do(a, "GET", "/x")
	<-started
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	err := a.Shutdown(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Shutdown = %v, want the timeout", err)
	}
	if !stopped.Load() {
		t.Error("the shutdown function of the lifespan did not run")
	}
}

func TestWaitBackgroundDoesNotCutATaskThatFinishesInTime(t *testing.T) {
	t.Parallel()
	var done atomic.Bool
	a := plBGApp(func(bg *responses.BackgroundTasks) {
		bg.AddTask(func(ctx context.Context) error {
			select {
			case <-time.After(100 * time.Millisecond):
				done.Store(true)
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
	})
	do(a, "GET", "/x")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := a.WaitBackground(ctx); err != nil {
		t.Fatal(err)
	}
	if !done.Load() {
		t.Error("the task was cut")
	}
}

// A wait that gave up on a task that ignores its context (the server's wait under the graceful
// timeout) leaves a task that Shutdown does not wait for: the server then calls Shutdown with a
// context that only a forced exit ends, and it must not hang on the task that was given up.
func TestShutdownDoesNotWaitForATaskThatAWaitGaveUpOn(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	started := make(chan struct{})
	var stopped atomic.Bool
	a := New(Lifespan(func(context.Context, *App) (datastructures.State, ShutdownFunc, error) {
		return nil, func(context.Context) error { stopped.Store(true); return nil }, nil
	}))
	Get(a, "/x", func(_ context.Context, in struct{ BG *responses.BackgroundTasks }) (pgAB, error) {
		in.BG.AddTask(func(context.Context) error {
			close(started)
			<-release
			return nil
		})
		return pgAB{1}, nil
	}, Name("x"))
	t.Cleanup(func() { close(release) })
	a.tasks.grace = 30 * time.Millisecond
	if err := a.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	do(a, "GET", "/x")
	<-started
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := a.WaitBackground(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("WaitBackground = %v", err)
	}
	// The strict wait still counts the task (WaitBackground is documented to), Shutdown does not.
	done := make(chan error, 1)
	go func() { done <- a.Shutdown(context.Background()) }()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Shutdown = %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Shutdown waits for a task that the earlier wait gave up on")
	}
	if !stopped.Load() {
		t.Error("the shutdown function did not run")
	}
}
