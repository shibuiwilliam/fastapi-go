package responses

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/internal/afterresp"
)

// The tasks of a response are reported to the TaskHook of the request context (the
// telemetry spans of background tasks): once per task that runs, with its outcome, and the
// task runs with the context that the hook returned.
func TestBackgroundTasksReportToTheTaskHook(t *testing.T) {
	t.Parallel()
	type key struct{}
	var events []string
	hook := func(ctx context.Context, _ func(context.Context) error) (context.Context, func(error)) {
		events = append(events, "start")
		return context.WithValue(ctx, key{}, "hooked"), func(err error) {
			if err != nil {
				var be *BackgroundError
				if !errors.As(err, &be) {
					t.Errorf("the hook is told %T, want the *BackgroundError of the response classes", err)
				}
				events = append(events, "end:error")
				return
			}
			events = append(events, "end")
		}
	}
	bg := NewBackgroundTasks()
	var got any
	bg.AddTask(func(ctx context.Context) error { got = ctx.Value(key{}); return nil })
	bg.AddTask(func(context.Context) error { return errors.New("failed") })
	bg.AddTask(func(context.Context) error { t.Error("runs after a failure"); return nil })
	req := httptest.NewRequest("GET", "/", nil)
	req = req.WithContext(afterresp.WithTaskHook(req.Context(), hook))
	err := RunBackground(httptest.NewRecorder(), req, bg)
	if err == nil {
		t.Fatal("the failure of the second task is lost")
	}
	if got != "hooked" {
		t.Fatalf("the task ran with %v, not the context of the hook", got)
	}
	want := []string{"start", "end", "start", "end:error"}
	if len(events) != len(want) {
		t.Fatalf("events = %v, want %v", events, want)
	}
	for i := range want {
		if events[i] != want[i] {
			t.Fatalf("events = %v, want %v", events, want)
		}
	}
}
