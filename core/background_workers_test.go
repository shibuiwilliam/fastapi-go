package core

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
)

// BackgroundWorkers (P5-07) bounds how many responses run their BackgroundTasks at the same
// time; the tasks of one response stay sequential.

func bwApp(n int, tasks func(i int, bg *responses.BackgroundTasks)) *App {
	a := New(BackgroundWorkers(n))
	var count atomic.Int64
	Get(a, "/x", func(_ context.Context, in struct{ BG *responses.BackgroundTasks }) (pgAB, error) {
		tasks(int(count.Add(1)), in.BG)
		return pgAB{1}, nil
	}, Name("x"))
	return a
}

func TestBackgroundWorkersLimitConcurrency(t *testing.T) {
	t.Parallel()
	const workers, requests = 2, 8
	var running, peak atomic.Int64
	release := make(chan struct{})
	a := bwApp(workers, func(_ int, bg *responses.BackgroundTasks) {
		bg.AddTask(func(context.Context) error {
			n := running.Add(1)
			for {
				p := peak.Load()
				if n <= p || peak.CompareAndSwap(p, n) {
					break
				}
			}
			<-release
			running.Add(-1)
			return nil
		})
	})
	for range requests {
		if rec := do(a, "GET", "/x"); rec.Code != 200 {
			t.Fatalf("status = %d", rec.Code)
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for running.Load() < workers && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond) // the others had their chance to start
	if got := running.Load(); got != workers {
		t.Fatalf("%d lists are running, want %d", got, workers)
	}
	close(release)
	if err := a.WaitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := peak.Load(); got != workers {
		t.Fatalf("peak = %d, want %d", got, workers)
	}
}

// Within one response the order is the order of AddTask, with or without a limit.
func TestBackgroundWorkersKeepTheOrderOfOneResponse(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var order []int
	a := bwApp(1, func(_ int, bg *responses.BackgroundTasks) {
		for j := range 5 {
			bg.AddTask(func(context.Context) error {
				mu.Lock()
				order = append(order, j)
				mu.Unlock()
				return nil
			})
		}
	})
	do(a, "GET", "/x")
	if err := a.WaitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
	for i, v := range order {
		if v != i {
			t.Fatalf("order = %v", order)
		}
	}
}

// A queued response is not lost: Shutdown waits for it, too. When the wait is given up
// the queued tasks start with a cancelled context instead of being skipped.
func TestBackgroundWorkersShutdownDrainsTheQueue(t *testing.T) {
	t.Parallel()
	var done atomic.Int64
	a := bwApp(1, func(_ int, bg *responses.BackgroundTasks) {
		bg.AddTask(func(context.Context) error {
			time.Sleep(10 * time.Millisecond)
			done.Add(1)
			return nil
		})
	})
	for range 5 {
		do(a, "GET", "/x")
	}
	if err := a.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := done.Load(); got != 5 {
		t.Fatalf("%d of 5 queued responses ran their tasks before Shutdown returned", got)
	}
}

func TestBackgroundWorkersGivenUpWaitCancelsTheQueued(t *testing.T) {
	t.Parallel()
	var sawCancelled, started atomic.Int64
	a := bwApp(1, func(_ int, bg *responses.BackgroundTasks) {
		bg.AddTask(func(ctx context.Context) error {
			if started.Add(1) == 1 {
				<-ctx.Done() // holds the only worker until the wait is given up
				return nil
			}
			select {
			case <-ctx.Done(): // cancelled with the registry, a moment after it was given up
				sawCancelled.Add(1)
			case <-time.After(5 * time.Second):
			}
			return nil
		})
	})
	for range 3 {
		do(a, "GET", "/x")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if err := a.WaitBackground(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	// Giving up cancelled the registry's context, which lets the queued ones go on.
	if err := a.WaitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := sawCancelled.Load(); got != 2 {
		t.Fatalf("%d queued tasks saw a cancelled context, want 2", got)
	}
}

func TestBackgroundWorkersZeroMeansUnlimited(t *testing.T) {
	t.Parallel()
	for _, n := range []int{0, -3} {
		var running atomic.Int64
		release := make(chan struct{})
		reached := make(chan struct{})
		a := bwApp(n, func(_ int, bg *responses.BackgroundTasks) {
			bg.AddTask(func(context.Context) error {
				if running.Add(1) == 4 {
					close(reached)
				}
				<-release
				return nil
			})
		})
		for range 4 {
			do(a, "GET", "/x")
		}
		select {
		case <-reached:
		case <-time.After(5 * time.Second):
			t.Fatalf("n = %d: not all four ran at once", n)
		}
		close(release)
		if err := a.WaitBackground(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
}

// BackgroundWorkers limits task lists, not cleanups: request A holds the only worker with
// a long task while request B, which has only a yield dependency, must finish its cleanup
// at once (with a pool of two connections, B's cleanup is what frees one for the next
// request; queued behind A it would deadlock).
func TestBackgroundWorkersDoNotThrottleCleanups(t *testing.T) {
	t.Parallel()
	hold, cleaned := make(chan struct{}), make(chan struct{})
	taskRunning := make(chan struct{})
	type conn struct{}
	a := New(BackgroundWorkers(1))
	ProvideWithCleanup(a, func(context.Context, struct{}) (*conn, di.Cleanup, error) {
		return &conn{}, func(context.Context, error) error { cleaned <- struct{}{}; return nil }, nil
	})
	Get(a, "/slow", func(_ context.Context, in struct{ BG *responses.BackgroundTasks }) (any, error) {
		in.BG.AddTask(func(context.Context) error { close(taskRunning); <-hold; return nil })
		return "a", nil
	}, Name("slow"))
	Get(a, "/db", func(_ context.Context, in struct {
		C *conn `depends:""`
	}) (any, error) {
		return "b", nil
	}, Name("db"))
	do(a, "GET", "/slow")
	<-taskRunning // A holds the only worker
	do(a, "GET", "/db")
	select {
	case <-cleaned:
	case <-time.After(5 * time.Second):
		t.Fatal("the cleanup of a request without tasks waited for a worker")
	}
	close(hold)
	if err := a.WaitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
}
