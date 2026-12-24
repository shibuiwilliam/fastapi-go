// Package afterresp connects the response classes of the fastapi package with
// the App that serves them, for the work that must happen after a response has
// been written: the Background tasks of a response.
//
// Starlette runs a response's background task after it has sent the last body
// message, while the client already has the complete response. A net/http
// handler cannot do that: for HTTP/1.1 chunked bodies and HTTP/2 the end of
// the body is only sent when the handler returns, so a task run inside the
// handler would delay the end of the response. The App therefore installs a
// [Sink] in the request context; a response class hands its tasks to it
// instead of running them, and the App runs them on a tracked goroutine after
// the handler returned (and before the request-scoped cleanup). Without a Sink,
// for example when a response is written to an httptest.ResponseRecorder, the
// response class runs the tasks itself, synchronously.
package afterresp

import "context"

// Sink receives the work that has to run after the response. run executes the
// tasks of one response in order and returns the failure of the first task that
// fails or panics (a *fastapi.BackgroundError); the Sink decides the context,
// the goroutine and what to do with the error, and must call run at most once.
// A Sink must not block: it only schedules run.
type Sink func(run func(ctx context.Context) error)

type sinkKey struct{}

// WithSink returns a context whose response classes hand their Background tasks
// to s. The innermost Sink wins.
func WithSink(ctx context.Context, s Sink) context.Context {
	return context.WithValue(ctx, sinkKey{}, s)
}

// FromContext returns the Sink installed by WithSink, if any.
func FromContext(ctx context.Context) (Sink, bool) {
	s, ok := ctx.Value(sinkKey{}).(Sink)
	return s, ok && s != nil
}

// TaskHook observes one background task: it is called before the task runs and returns
// the context to run it with and the function that is called with the task's outcome
// (nil for success). The telemetry hooks of the core use it to put a span around each
// task (FastAPI: BackgroundTasks.__call__).
type TaskHook func(ctx context.Context, task func(context.Context) error) (context.Context, func(err error))

type taskHookKey struct{}

// WithTaskHook returns a context whose background tasks are observed by h.
func WithTaskHook(ctx context.Context, h TaskHook) context.Context {
	return context.WithValue(ctx, taskHookKey{}, h)
}

// TaskHookFrom returns the TaskHook installed by WithTaskHook, or nil.
func TaskHookFrom(ctx context.Context) TaskHook {
	h, _ := ctx.Value(taskHookKey{}).(TaskHook)
	return h
}
