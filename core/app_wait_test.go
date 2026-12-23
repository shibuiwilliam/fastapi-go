package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/core/responses"
)

// WaitBackground is the exported waitBackground that fastapitest calls after each
// request: it returns once the tasks have run, and when ctx ends first it cancels
// them and returns ctx.Err().
func TestWaitBackground(t *testing.T) {
	t.Parallel()
	if err := New().WaitBackground(context.Background()); err != nil {
		t.Fatalf("no tasks: %v", err)
	}

	ran := make(chan struct{})
	a := plBGApp(func(bg *responses.BackgroundTasks) {
		bg.AddTask(func(ctx context.Context) error {
			time.Sleep(20 * time.Millisecond)
			close(ran)
			return nil
		})
	})
	if rec := do(a, "GET", "/x"); rec.Code != 200 {
		t.Fatalf("status = %d", rec.Code)
	}
	if err := a.WaitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ran:
	default:
		t.Fatal("WaitBackground returned before the task finished")
	}

	cancelled := make(chan struct{})
	b := plBGApp(func(bg *responses.BackgroundTasks) {
		bg.AddTask(func(ctx context.Context) error {
			<-ctx.Done()
			close(cancelled)
			return ctx.Err()
		})
	})
	do(b, "GET", "/x")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := b.WaitBackground(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want DeadlineExceeded", err)
	}
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("the task was not cancelled")
	}
}
