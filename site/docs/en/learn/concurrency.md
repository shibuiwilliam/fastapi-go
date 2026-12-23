# Concurrency and Goroutines

FastAPI uses `async def` and `await` for concurrency. Go has goroutines instead. A handler is a plain function, and the server runs each request in its own goroutine. This page explains three things: the context, the work that runs after the response, and the order in which dependencies resolve.

## No async and no threadpool { #no-async }

You do not mark a handler as `async`. Every handler is a plain function, and each request runs in a goroutine. You do not need a threadpool for blocking calls.

## Pass the context { #context }

The first argument of every handler and provider is a `context.Context`. Pass it to anything that waits, such as a database call or an HTTP request. When the client disconnects, the context is cancelled, and the work stops:

{* examples/learn-concurrency/main.go region[context] *}

The tests of the example check that a slow handler stops when its request's context is cancelled.

## Work after the response { #background-tasks }

A handler can add work that runs after the response has been sent. Use `fastapi.BackgroundTasks`:

{* examples/learn-concurrency/main.go region[background] *}

- The tasks of one request run one after the other, in the order they were added.
- A task that returns an error is logged, and the remaining tasks of that request do not run.
- The context of a task is not cancelled when the request ends. It is cancelled when the graceful-shutdown timeout expires.
- Handlers of different requests run at the same time, so shared state needs a lock. The example's `service` uses a `sync.Mutex`.

## Dependencies resolve in order by default { #dependencies-in-order }

FastAPI resolves dependencies one after another, and FastAPI Go does the same by default. To let independent providers run at the same time, opt in:

{* examples/learn-concurrency/main.go region[parallel] *}

- `fastapi.Concurrent(true)` on a provider lets it run at the same time as its `Concurrent` siblings. `fastapi.ParallelDependencies(true)` does this for an app, a router, or a route.
- The results, the errors, and the order of cleanup stay the same as in the sequential run. Only the start order of the providers' work is not fixed.
- The tests of the example use a fake clock. The default run takes 2 × 50 ms, and the concurrent run takes 1 × 50 ms.

/// warning | Shared state
Providers that run at the same time run in different goroutines. Give a provider `Concurrent(true)` only when it waits for I/O and does not share state without a lock. A provider that receives the request must not call `BodyBytes`, `FormData`, or `JSON` on it.
///

## Errors are values { #errors }

A handler returns an `error`. To answer with a status code, return `fastapi.NewHTTPException` as the error. A panic during a request is recovered, and the client gets a `500` response.

## Differences from FastAPI { #differences-from-fastapi }

- **No `async def`.** Every handler is a plain function. The server does not run handlers on a threadpool.
- **Context, not ContextVar.** The context is the first argument, so it is visible in the signature.
- **Dependencies are sequential by default.** FastAPI awaits dependencies one by one. FastAPI Go does the same unless you add `Concurrent` or `ParallelDependencies`.
- **Goroutines are not coroutines.** The Go runtime can run goroutines on all the cores of the process.

See also: [Compatibility differences](../compatibility/differences.md).
