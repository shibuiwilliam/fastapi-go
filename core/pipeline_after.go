package core

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"

	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
)

// Work after the response: BackgroundTasks (FastAPI: the background of the response,
// which Starlette awaits after the last body message). Decisions D-043 and D-044.
//
// The response classes hand the tasks of a response to the after-response sink of the
// request context instead of running them (response_write.go: runBackground), because
// net/http only sends the end of a chunked or HTTP/2 body when the handler returns.
// The pipeline installs the sink only for a response that has tasks (withAfterState,
// so a request without them pays nothing). When WriteResponse has returned, runAfter
// starts one tracked goroutine that runs what the sink collected, in order. A failure
// is reported, never answered: the response is long sent. The request-scoped cleanups
// of the dependencies run in that goroutine after the tasks (pipeline_cleanup.go).
//
// A response that is written by something other than the pipeline (a raw http.Handler
// that writes a *Response with Background) finds no sink and runs its tasks itself,
// synchronously, as response_write.go documents.

// runAfter runs what the sink of st collected, and then the request-scoped cleanups of
// the request (pipeline_cleanup.go), on a tracked goroutine. st is nil when the response
// had no tasks: there is nothing to wait for, and the request-scoped cleanups run when
// ServeHTTP returns.
//
// The cleanups see the first failure of a task as the error in flight (FastAPI: the
// exception of `await response(...)` reaches the exit of request_astack), and may replace
// it; whatever they return is only reported, the response is long sent. The uploaded
// files of the form stay open until the last task is done: they may read them.
func (a *App) runAfter(r *http.Request, st *afterState, iv *injectValues) {
	if st == nil || len(st.runs) == 0 {
		return
	}
	runs := st.runs
	end := iv.detach()
	a.tasks.spawn(r.Context(), func(ctx context.Context) {
		var terr error
		for _, run := range runs {
			if err := run(ctx); err != nil {
				a.reportBackground(r, err)
				terr = err
				break // the first failure stops the remaining tasks
			}
		}
		if changed, err := end.finishRequest(ctx, terr); changed {
			a.reportCleanup(r, err)
		}
	})
}

// reportBackground reports the failure of a background task to the srverr.Reporter
// of the request context, or logs it.
func (a *App) reportBackground(r *http.Request, err error) {
	if srverr.Report(r.Context(), err) {
		return
	}
	var be *responses.BackgroundError
	if errors.As(err, &be) && len(be.Stack) > 0 {
		slog.ErrorContext(r.Context(), "fastapi: a background task panicked", "error", err.Error(), "stack", string(be.Stack))
		return
	}
	slog.ErrorContext(r.Context(), "fastapi: a background task failed", "error", err)
}

// logUnhandled is the log line of an error that nothing reports.
func logUnhandled(r *http.Request, msg string, err error, stack []byte) {
	if len(stack) > 0 {
		slog.ErrorContext(r.Context(), msg, "error", err, "stack", string(stack))
		return
	}
	slog.ErrorContext(r.Context(), msg, "error", err)
}

func isDisconnect(err error) bool { return errors.Is(err, responses.ErrClientDisconnect) }

// taskRegistry tracks the goroutines that run background tasks, so that Shutdown
// waits for them (api.md §6) and tests can wait for one request's tasks. Its zero
// value is ready to use.
type taskRegistry struct {
	mu      sync.Mutex
	n       int
	waiters []chan struct{}
	// base is the context the tasks derive from; it is cancelled when a Shutdown
	// gives up waiting.
	base   context.Context
	cancel context.CancelFunc
}

// baseCtx returns the context shared by the running tasks.
func (t *taskRegistry) baseCtx() context.Context {
	if t.base == nil {
		t.base, t.cancel = context.WithCancel(context.Background())
	}
	return t.base
}

// spawn runs fn on a tracked goroutine. Its context keeps the values of the request
// but not its cancellation, and ends when the registry is shut down.
func (t *taskRegistry) spawn(req context.Context, fn func(ctx context.Context)) {
	t.mu.Lock()
	t.n++
	base := t.baseCtx()
	t.mu.Unlock()

	ctx, cancel := context.WithCancel(context.WithoutCancel(req))
	stop := context.AfterFunc(base, cancel)
	go func() {
		defer func() {
			stop()
			cancel()
			t.done()
		}()
		fn(ctx)
	}()
}

func (t *taskRegistry) done() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.n--
	if t.n == 0 {
		for _, c := range t.waiters {
			close(c)
		}
		t.waiters = nil
	}
}

// wait blocks until no task is running or ctx is done. When ctx ends first the
// running tasks are cancelled and ctx.Err() is returned; the registry can be used
// again afterwards.
func (t *taskRegistry) wait(ctx context.Context) error {
	t.mu.Lock()
	if t.n == 0 {
		t.mu.Unlock()
		return nil
	}
	c := make(chan struct{})
	t.waiters = append(t.waiters, c)
	t.mu.Unlock()
	select {
	case <-c:
		return nil
	case <-ctx.Done():
		t.mu.Lock()
		if t.cancel != nil {
			t.cancel()
			t.base, t.cancel = nil, nil
		}
		t.mu.Unlock()
		return ctx.Err()
	}
}

// waitBackground waits for the running background tasks of all requests (see
// taskRegistry.wait). Shutdown calls it; fastapitest calls it after every request.
func (a *App) waitBackground(ctx context.Context) error { return a.tasks.wait(ctx) }
