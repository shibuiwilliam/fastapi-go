package core

import "context"

// WaitBackground blocks until the BackgroundTasks of every response written so
// far have finished, or until ctx is done (FastAPI: none; Starlette's TestClient
// gets the same effect by running the application task to completion).
//
// fastapitest calls it after each request so that a test sees the effects of a
// background task as soon as the client call returns. Shutdown calls it too. It
// returns nil when no task is running. When ctx ends first the running tasks are
// cancelled with context.Cause(ctx) as the cause of their contexts, and are given a
// second to return; the tasks that have not returned then are logged and left behind
// (Shutdown no longer waits for them, WaitBackground still counts them). The cause
// is returned; the App can be used again afterwards. uvicorn.Run calls it with a
// context that ends at the graceful-shutdown timeout, so the tasks end with it.
func (a *App) WaitBackground(ctx context.Context) error { return a.waitBackground(ctx) }
