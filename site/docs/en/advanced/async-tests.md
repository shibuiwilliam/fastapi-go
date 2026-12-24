---
stub: true
---

# Async Tests

In Python, a test that calls an async function must run inside an event loop, so FastAPI's documentation shows how to use `httpx.AsyncClient` and `anyio` for it. In Go there is no event loop and no `async` function. A handler is a plain function, and a test is a plain test function. This page explains what replaces the async test setup, and how to test the concurrent parts of your app.

## Why you do not need async tests { #why-you-do-not-need-async-tests }

A Go test calls the same `fastapitest` client as every other test in this guide. `fastapitest.New(t, app)` serves the app in the same process, and a call such as `c.Get("/items/")` runs the whole stack and waits for the response. If the handler starts goroutines, waits for I/O, or streams a body, the client handles that, and the test code stays synchronous.

So, to port a Python async test, remove the `async`, the `await`, the event-loop marker, and the `AsyncClient`. Write the test as in [Testing](../tutorial/testing.md).

## Run tests at the same time { #run-tests-at-the-same-time }

Go runs the tests of a package one after the other, unless a test calls `t.Parallel()`. A test that does not share state can call it at the start, and the test runner runs it together with the other parallel tests. This is the way to test that your app is safe to use from many requests at once, and to keep a large test suite fast.

Three rules keep parallel tests correct:

- **Do not share mutable state.** Each test creates its own app, so the data of an app, such as the store in the [lifespan example](testing-lifespan.md), is not shared. The framework keeps no global state of its own, except explicitly protected registries, so that apps do not affect each other.
- **Share a client with `WithT`.** A `fastapitest` client reports a failure with `t.Fatalf`, which must be called from the goroutine of the test that runs it. To use a client that was created in a parent test inside a subtest, take `c.WithT(t)` in the subtest. It shares the cookies, the transport, and the lifespan, and only the target of the failures changes. Forgetting it lets a subtest call the `t` of its parent, which breaks the test runner.
- **Run with the race detector.** Run `go test -race ./...` always, and in CI. It finds the data races that a parallel test is likely to expose. The framework's own tests run with `-race` in CI.

## Test against a real server { #test-against-a-real-server }

The in-process client skips the network. To test the real server, with the TCP connection, the headers that the server adds, and its shutdown, use `uvicorn.NewServer` in the test:

1. Create the server with `uvicorn.NewServer(app, uvicorn.Config{Port: 0, EphemeralPort: true})`.
2. Start it in a goroutine with `go s.Serve(ctx)`, and wait for `s.WaitStarted(ctx)`. `Started()` is a channel that closes when the server listens. It stays open when the startup fails, so `WaitStarted`, which also watches for the end of `Serve`, is the safer call.
3. Read the address with `s.Addr()`. With `EphemeralPort`, it is the port that the system chose, so tests do not collide on a port.
4. Use a normal `http.Client` against that address.
5. Cancel `ctx` to stop the server, and wait for `Serve` to return. Always give the goroutine an end: cancel the context in `t.Cleanup`.

The server does not install signal handlers, so a test can start and stop many of them.

## Test code that waits { #test-code-that-waits }

A test of a timeout, a retry delay, or a keepalive should not call `time.Sleep`. It is slow, and it fails on a busy machine. Go 1.25 has `testing/synctest`: inside a bubble, the clock is fake and moves forward when every goroutine of the bubble is blocked, so a test of a ten-second timeout takes no real time and does not depend on the speed of the machine. The framework's own tests of timers use it.

Use `synctest` for the code that you can start in the bubble and that does not use the network. Waiting on a real network connection does not count as a blocked goroutine, so it does not move the fake clock. For a route that is slow, test the logic with the fake clock, and test the wiring with the in-process client.

## Streams and long requests { #streams-and-long-requests }

A response that is streamed, such as a body of server-sent events or JSON lines, is read from the client in a loop. `c.Stream(method, path)` returns when the headers have arrived and gives you the body as a reader. Read it in the test as it arrives, and call `Close` when you have seen enough. Closing before the end cancels the request, and the handler stops. See [Stream data](stream-data.md).

A WebSocket has its own in-memory client. See [Testing WebSockets](testing-websockets.md).

## Recap { #recap }

- There are no async tests in Go. Use the plain `fastapitest` client, and remove `async`, `await`, and the async client.
- Use `t.Parallel()` for tests that share no state, take `c.WithT(t)` for a shared client in a subtest, and always run `go test -race`.
- Use `uvicorn.NewServer` with an ephemeral port to test the real server, and cancel it in `t.Cleanup`.
- Use `testing/synctest` instead of `time.Sleep`.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **An alternative, not a port.** FastAPI needs `AsyncClient`, `ASGITransport`, and `pytest.mark.anyio` to call the app from an async test. In Go, the app is called by a normal test, and no part of that is needed.
* **Parallelism is a test option.** Python's tests run one after another in one event loop. In Go, `t.Parallel()` runs tests on several goroutines, so the race detector matters.
* **A real server is available.** `uvicorn.NewServer` runs the same server as `uvicorn.Main` inside a test, with a port chosen by the system.

See also: [Intentional differences](../compatibility/differences.md).
