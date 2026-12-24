package responses

import "context"

// BackgroundTasks runs functions after the response has been sent (FastAPI:
// BackgroundTasks). A field of type *BackgroundTasks in an input struct receives
// the request's task list, shared by the whole dependency tree.
//
// Tasks of one request run sequentially in the order they were added; an error
// is logged and stops the remaining tasks (FastAPI behaviour). Tasks receive a
// context that is independent of the request and is cancelled when the
// graceful-shutdown timeout expires (context.Cause is then the server's reason,
// uvicorn.ErrGracefulTimeout under uvicorn.Run); the server waits for running tasks
// during shutdown, and a task that finishes within the timeout is never cut. A task
// should watch its context: one that ignores it is not waited for after the timeout.
type BackgroundTasks struct {
	tasks []func(ctx context.Context) error
}

// NewBackgroundTasks returns an empty task list, for use with a Responder's
// Background field.
func NewBackgroundTasks() *BackgroundTasks { return &BackgroundTasks{} }

// AddTask appends a task (FastAPI: add_task). Bind arguments with a closure:
//
//	in.BG.AddTask(func(ctx context.Context) error { return sendEmail(ctx, addr) })
func (b *BackgroundTasks) AddTask(fn func(ctx context.Context) error) {
	b.tasks = append(b.tasks, fn)
}
