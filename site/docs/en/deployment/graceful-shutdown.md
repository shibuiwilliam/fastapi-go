# Graceful Shutdown

When you stop or replace a server, the requests that it is serving should finish, and new ones should go to another copy. This page describes what the server does when it receives a stop signal, how to bound the wait, and what to do about WebSockets and background tasks.

## Signals { #signals }

`uvicorn.Main` and `uvicorn.Run` handle two signals:

- The **first** `SIGTERM` or `SIGINT` (`CTRL+C`) starts a graceful shutdown.
- A **second `SIGINT`** forces the exit. A second `SIGTERM` changes nothing. What a forced exit does depends on where the shutdown is (see [the order below](#what-happens-in-order)):
    - **Before the shutdown functions of the lifespan start** (in the lame duck, while the server waits for requests, or while the app waits for background tasks): the waits end, the contexts of the requests and of the background tasks are cancelled with the cause `uvicorn.ErrForcedExit`, and the shutdown functions of the lifespan are **skipped**.
    - **While the shutdown functions run:** their context is cancelled with the cause `uvicorn.ErrForcedExit`. They are not skipped, and the server logs `Application shutdown aborted by a forced exit.` when they return because of it.

Orchestrators and process managers send `SIGTERM`, so that is the one to use. After the shutdown, `uvicorn.Main` ends the process with the same signal when the last signal it caught was `SIGTERM`, so a parent sees that the process was stopped by `SIGTERM` (the exit code is 143). A `SIGINT` ends with the exit code 0. As process 1 of a container the kernel does not deliver the signal, so `SIGTERM` also ends with 0, as it does for uvicorn: see [Docker](docker.md#the-exit-code). `uvicorn.Run` does not re-raise the signal, so the code after `Run` in your program still runs.

If you use `uvicorn.Server` in a larger program, the signals are yours. Cancelling the context of `Serve(ctx)` is the first signal, and `ForceExit()` is the second `SIGINT`.

## What happens, in order { #what-happens-in-order }

```text
INFO:     Shutting down
INFO:     Waiting for connections to close. (CTRL+C to force quit)
INFO:     Waiting for application shutdown.
INFO:     Application shutdown complete.
INFO:     Finished server process [4121]
```

1. **`Shutting down`.**
2. **Lame duck**, when `--timeout-lame-duck` is above 0. The server keeps accepting connections for that many seconds, and every response says `Connection: close` (an HTTP/2 connection gets a GOAWAY). A load balancer that has not yet noticed the shutdown moves its connections to another copy. A second `SIGINT` ends this period early.
3. **The listener closes.** The server stops accepting connections. The sockets of a supervisor or a reloader stay open in the parent, so the next process gets what is queued.
4. **A short wait for fresh connections.** A connection that was accepted shortly before the listener closed and has not sent its request yet would lose that request, because the standard library drops it once the shutdown has begun. The server waits **up to 250 ms** for each such connection to send its request headers. A client that connects and then sends nothing delays the shutdown by those 250 ms, and then the server goes on. This wait happens even when you ask for no waiting with `--timeout-graceful-shutdown 0`, and only a forced exit ends it early. Connections that already sent a request, are idle, or are closed are not waited for.
5. **Handlers are told.** Handlers of long-lived connections, such as WebSockets, get a notification (see below), and idle connections are closed.
6. **The requests in flight finish.** The server waits for them, and logs `Waiting for connections to close.` while there are some. The wait ends when the last handler returns.
7. **The timeout**, if you set one. When `--timeout-graceful-shutdown` expires, the server logs `Cancel N running task(s), timeout graceful shutdown exceeded`, cancels the context of every request still running, and closes the remaining connections.
8. **Background tasks.** The app waits for its background tasks, still under the same timeout. When the timeout expires first, the app cancels the context of the tasks and logs `Cancel the application's background work, timeout graceful shutdown exceeded`.
9. **The lifespan shutdown.** The shutdown functions of the lifespan run. The graceful timeout does **not** bound them (as in uvicorn): a function that needs longer than what is left of the timeout, such as closing a pool, still gets a live context. Only a forced exit cancels it. See [Lifespan](../advanced/lifespan.md).
10. **`Finished server process`.**

### The timeout { #the-timeout }

`--timeout-graceful-shutdown N` bounds step 6, the wait for long-lived handlers, and the wait for background tasks in step 8, in seconds. It counts from the end of the lame duck, and these waits share it. It does not bound the shutdown functions of the lifespan in step 9. The field is `TimeoutGracefulShutdown` in `uvicorn.Config`.

| Value | Meaning |
|---|---|
| not set | Wait for ever. |
| `N` above 0 | Wait N seconds, and then cancel what is left: the requests and the background tasks. |
| `0` on the command line | Do not wait for requests. In a `Config`, use a negative value for this, because the zero `Duration` stands for "not set". |

/// warning | Always set a timeout in production
Without a timeout, one request that never ends, one background task that never ends, or one WebSocket handler that ignores the shutdown, keeps the server alive until a second `SIGINT` or a `SIGKILL`. Set a number of seconds shorter than the stop timeout of your platform. [Docker](docker.md#the-exec-form-and-signals) has the numbers to compare.
///

A program that sets the shutdown times in a `uvicorn.Config` can do it like this. The numbers add up to less than the 30 seconds that Kubernetes gives a pod by default (`terminationGracePeriodSeconds`):

{* examples/uvicorn-config/main.go region[config] *}

## Test results under load { #test-results-under-load }

We tested the shutdown with real connections, over HTTP/1.1, h2c, TLS with HTTP/1.1, and TLS with HTTP/2:

- 64 clients sent requests that took 100 ms each, back to back. We sent `SIGTERM` in the middle. Every request that had reached its handler got a **complete** `200` response. There were no truncated, reset, or empty responses. New connections after the signal were refused or closed without an answer, and the server returned after about 140 ms, which is the time the last requests needed, not the timeout.
- As a real process, 48 clients sent requests that took 300 ms each, and a real `SIGTERM` came in the middle. 288 requests completed with no broken response, and the process ended in about 0.5 seconds, killed by `SIGTERM` as uvicorn is.
- With 50 requests that never end and `--timeout-graceful-shutdown 1`, the process ended 1.004 seconds after the signal and logged `Cancel 50 running task(s), timeout graceful shutdown exceeded`.
- With a lame duck of 500 ms and 16 clients sending requests all the time, 466 requests reached a handler and all got complete responses, and connections made after the period were refused.

## WebSockets { #websockets }

The standard library does not track a connection that a handler has taken over, and a WebSocket is such a connection. So the server tells the handler. When the shutdown reaches step 5, it sends the close frame **1012** (Service Restart) on every open WebSocket, and it waits for the handler to return. The frame is sent even when the timeout has already run out (`--timeout-graceful-shutdown 0`); the timeout only limits how long the server waits for the client's close frame in answer. The handlers that FastAPI Go provides for WebSocket routes do this for you. A connection that is accepted after the shutdown began is closed at once.

If you write your own handler for a connection that you take over, watch the channel `uvicorn.ShuttingDown(ctx)`. It closes when the shutdown begins. Send the close frame, and return. A handler that neither returns nor watches the channel is cancelled through its context only when the timeout expires. With no timeout, only a second `SIGINT` stops the wait. See [WebSockets](../advanced/websockets.md).

## Background tasks { #background-tasks }

A [background task](../tutorial/background-tasks.md) runs after the response is sent, so the request is already complete from the server's point of view. At shutdown, the app waits for the running tasks in step 8, before the lifespan shutdown functions run.

The graceful timeout bounds that wait, as it bounds the requests (uvicorn counts a background task as part of its request, and cancels it at the timeout). We checked it with real processes:

- A task that needs 4 seconds and watches its context, with `--timeout-graceful-shutdown 1`: the process ended after about 1 second, and the task saw its context end. `context.Cause(ctx)` is `uvicorn.ErrGracefulTimeout`, so the task can tell a shutdown from other cancellations.
- A task that is shorter than the timeout is **not** cut. The shutdown waits until it is done.
- A task that does not watch its context and does not return: the server cancels the context at the timeout, gives the tasks one more second to return and run their cleanups, and then stops waiting. The app logs `background task(s) did not return after the cancellation, not waiting for them`, the shutdown functions run, and the process ends. The goroutine of such a task is only ended by the exit of the process, so a task that must stop at the right time has to watch its context.
- With no timeout, only a second `SIGINT` (the context cause is `uvicorn.ErrForcedExit`) ends the wait. The tasks are cancelled then, also when the forced exit skips the shutdown functions.

So:

- Watch the `context.Context` that a task receives, and return when it ends. Use a `select` or pass it to the calls that you make.
- Set the stop timeout of your platform to more than `--timeout-graceful-shutdown`, and the timeout to more than the longest task that you want to finish. For work that must not be lost, use a queue and a separate worker, not a background task.

## Many workers { #many-workers }

With `--workers`, the supervisor sends `SIGTERM` to each worker, and every worker does the shutdown above. A worker that has not finished is killed with `SIGKILL` after the graceful timeout plus 5 seconds (30 seconds plus 5 when no timeout is set). See [Server Workers](server-workers.md).

## Differences from FastAPI { #differences-from-fastapi }

* **A short wait for fresh connections.** After the listener closes, the server waits up to 250 ms for connections that were accepted and have not sent a request. This is not in uvicorn, and it prevents lost requests during a restart.
* **Idle connections stay until their next request.** In the lame-duck period, uvicorn closes idle connections at a random time in the first half. The Go server cannot do that safely, so an idle connection stays until its next request or the keep-alive timeout.
* **Background tasks are waited for by the app, not counted as requests.** The timeout bounds them and cancels their context like uvicorn does, but the server does not count them with the requests: the wait is the app's, in the lifespan shutdown. A task that ignores its context is given one more second after the timeout and then left behind, where uvicorn's task is cancelled by force.
* **WebSocket handlers are notified through a channel.** uvicorn closes the transport. A handler here receives `uvicorn.ShuttingDown(ctx)` and answers with close code 1012.
* **The signal is re-raised only by `Main`.** `Run` returns instead, so your program can do more work after the server.
* **No sleep after closing.** uvicorn waits 0.1 seconds after it closes the server. This server does not.

See also: [Compatibility differences](../compatibility/differences.md).
