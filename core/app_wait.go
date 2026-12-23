package core

import "context"

// WaitBackground blocks until the BackgroundTasks of every response written so
// far have finished, or until ctx is done (FastAPI: none; Starlette's TestClient
// gets the same effect by running the application task to completion).
//
// fastapitest calls it after each request so that a test sees the effects of a
// background task as soon as the client call returns. Shutdown calls it too. It
// returns nil when no task is running. When ctx ends first the running tasks are
// cancelled and ctx.Err() is returned; the App can be used again afterwards.
func (a *App) WaitBackground(ctx context.Context) error { return a.waitBackground(ctx) }
