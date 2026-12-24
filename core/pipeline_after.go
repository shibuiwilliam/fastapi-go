package core

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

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
	a.tasks.spawn(r.Context(), true, func(ctx context.Context) {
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

// cancelGrace is how long wait still waits for the tasks to return once it has cancelled
// them. A task that honours its context returns within moments (and its request-scoped
// cleanups run in the same goroutine); for one that has not returned after the grace, wait
// stops waiting and reports it (see taskRegistry.wait).
const cancelGrace = time.Second

// taskRegistry tracks the goroutines that run background tasks, so that Shutdown
// waits for them (api.md §6) and tests can wait for one request's tasks. Its zero
// value is ready to use.
type taskRegistry struct {
	mu      sync.Mutex
	n       int // the goroutines that run: live ones and the ones that were given up
	z       int // those of n that a wait gave up on (see waitFor)
	gen     uint64
	waiters []taskWaiter
	// base is the context the tasks derive from; it is cancelled when a Shutdown
	// gives up waiting.
	base   context.Context
	cancel context.CancelCauseFunc
	// slots bounds the tasks that run at once (BackgroundWorkers); nil means no limit.
	// It is set by New and never changed.
	slots chan struct{}
	// grace is how long wait waits for the cancelled tasks to return; 0 is cancelGrace
	// (tests shorten it).
	grace time.Duration
}

// taskWaiter is a goroutine blocked in waitFor. live says that it does not count the tasks
// that an earlier wait gave up on.
type taskWaiter struct {
	c    chan struct{}
	live bool
}

// setLimit bounds the number of goroutines that run at once to n (n <= 0: no limit).
func (t *taskRegistry) setLimit(n int) {
	if n > 0 {
		t.slots = make(chan struct{}, n)
	}
}

// baseCtx returns the context shared by the running tasks.
func (t *taskRegistry) baseCtx() context.Context {
	if t.base == nil {
		t.base, t.cancel = context.WithCancelCause(context.Background())
	}
	return t.base
}

// spawn runs fn on a tracked goroutine. Its context keeps the values of the request
// but not its cancellation, and ends when the registry is shut down (with the cause
// of the context that Shutdown was given). limited says that
// fn is a list of background tasks, which BackgroundWorkers bounds; the cleanups of a
// request that has no tasks are never held back (a cleanup releases what other requests
// wait for, such as a pooled connection, so queueing it behind slow tasks could
// deadlock).
func (t *taskRegistry) spawn(req context.Context, limited bool, fn func(ctx context.Context)) {
	t.mu.Lock()
	t.n++
	gen := t.gen
	base := t.baseCtx()
	t.mu.Unlock()

	ctx, cancel := context.WithCancelCause(context.WithoutCancel(req))
	stop := context.AfterFunc(base, func() { cancel(context.Cause(base)) })
	go func() {
		defer func() {
			stop()
			cancel(nil)
			t.done(gen)
		}()
		if limited && t.slots != nil {
			// BackgroundWorkers: wait for a free worker. When the registry is shut
			// down (ctx ends) the work starts anyway, with the cancelled context, so
			// that what it must do at the end (the cleanups) still happens.
			select {
			case t.slots <- struct{}{}:
				defer func() { <-t.slots }()
			case <-ctx.Done():
			}
		}
		fn(ctx)
	}()
}

func (t *taskRegistry) done(gen uint64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.n--
	if gen != t.gen {
		t.z-- // it had been given up
	}
	t.notify()
}

// idle says whether a waiter has nothing left to wait for. mu is held.
func (t *taskRegistry) idle(live bool) bool {
	if live {
		return t.n-t.z == 0
	}
	return t.n == 0
}

// notify wakes the waiters that have nothing left to wait for. mu is held.
func (t *taskRegistry) notify() {
	kept := t.waiters[:0]
	for _, w := range t.waiters {
		if t.idle(w.live) {
			close(w.c)
		} else {
			kept = append(kept, w)
		}
	}
	t.waiters = kept
}

// wait blocks until no task is running or ctx is done (see waitFor). It counts every task,
// also the ones that an earlier wait gave up on.
func (t *taskRegistry) wait(ctx context.Context) error { return t.waitFor(ctx, false) }

// waitLive is wait that does not count the tasks that an earlier wait gave up on: the wait of
// Shutdown, which the server calls after its own bounded wait, with a context that only a
// forced exit ends.
func (t *taskRegistry) waitLive(ctx context.Context) error { return t.waitFor(ctx, true) }

// waitFor blocks until no task is running or ctx is done. When ctx ends first the
// running tasks are cancelled, with context.Cause(ctx) as the cause of their
// contexts, and waitFor gives them a short grace to return (they run their cleanups
// then). Tasks that still run after it are not waited for any longer, and that is logged:
// the wait is bounded by ctx plus the grace, never by a task. They stay goroutines of the
// process. They are given up: waitLive does not count them, while wait still does, so a later
// wait that is given a longer ctx still sees them. waitFor returns
// context.Cause(ctx) (ctx.Err() when it has no other cause); the registry can be used
// again afterwards.
func (t *taskRegistry) waitFor(ctx context.Context, live bool) error {
	t.mu.Lock()
	if t.idle(live) {
		t.mu.Unlock()
		return nil
	}
	c := make(chan struct{})
	t.waiters = append(t.waiters, taskWaiter{c, live})
	t.mu.Unlock()
	select {
	case <-c:
		return nil
	case <-ctx.Done():
	}
	cause := context.Cause(ctx)
	t.mu.Lock()
	if t.cancel != nil {
		t.cancel(cause)
		t.base, t.cancel = nil, nil
	}
	t.mu.Unlock()

	grace := t.grace
	if grace <= 0 {
		grace = cancelGrace
	}
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-c:
	case <-timer.C:
		t.mu.Lock()
		n := t.n - t.z
		if n > 0 {
			t.gen++ // what runs now is given up
			t.z = t.n
			t.notify()
		}
		t.mu.Unlock()
		if n > 0 {
			slog.Error("fastapi: background task(s) did not return after the cancellation, not waiting for them",
				"tasks", n, "cause", cause.Error(), "grace", grace.String())
		}
	}
	return cause
}

// waitBackground waits for the running background tasks of all requests (see
// taskRegistry.wait). Shutdown calls it; fastapitest calls it after every request.
func (a *App) waitBackground(ctx context.Context) error { return a.tasks.wait(ctx) }

// waitBackgroundLive is waitBackground for Shutdown: it does not wait for the tasks that an
// earlier wait gave up on.
func (a *App) waitBackgroundLive(ctx context.Context) error { return a.tasks.waitLive(ctx) }
