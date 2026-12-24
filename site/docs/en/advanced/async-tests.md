# Async Tests

In Python, a test that calls an async function runs inside an event loop, and FastAPI's documentation uses `httpx.AsyncClient` and `anyio` for that. Go has no event loop and no `async` function, so you write these tests as plain test functions. This page shows what replaces the async setup, and how to test the concurrent parts of your app.

The code on this page comes from [`examples/async-tests`](https://github.com/shibuiwilliam/fastapi-go/tree/main/examples/async-tests). Read the app in [main.go](https://github.com/shibuiwilliam/fastapi-go/blob/main/examples/async-tests/main.go) and the tests in [main_test.go](https://github.com/shibuiwilliam/fastapi-go/blob/main/examples/async-tests/main_test.go).

## The example app { #the-example-app }

The app keeps a store of counters, and a mutex guards it, so that many requests can call it at the same time. It has four routes:

| Method and path | What it does |
|---|---|
| `POST /counters/{name}/increment` | Adds 1 to a counter and returns it. A new counter starts at 0. |
| `GET /counters/{name}` | Returns a counter. If the counter does not exist, it returns `404` with `{"detail":"Counter not found"}`. |
| `GET /slow` | Waits 10 seconds, then returns `{"name":"slow","value":1}`. It stops early when the request is cancelled. |
| `GET /ticks` | Streams a line `tick N` every millisecond, until the client closes the response. |

`newApp` builds the app with a store of its own. Each test calls it, so no test shares data with another test. Run the app with `go run ./examples/async-tests`.

## Why you do not need async tests { #why-you-do-not-need-async-tests }

A Go test calls the app through `fastapitest`, the same client as every other test in this guide. `fastapitest.New(t, app)` serves the app in the same process, and a call such as `c.Get("/counters/visits")` runs the request path and waits for the response. If the handler waits or streams a body, the client handles that, and the test code stays synchronous.

To port a Python async test, remove the `async`, the `await`, the event-loop marker, and the `AsyncClient`. Then write the test as in [Testing](../tutorial/testing.md). The test below calls the increment and read routes. It is the Go form of a Python async test, with the async parts removed:

{* examples/async-tests/main_test.go region[plain] hl[6,7,10,11] *}

## Run tests at the same time { #run-tests-at-the-same-time }

Go runs the tests of a package one after the other, unless a test calls `t.Parallel()`. A test that shares no state can call it at the start. The test runner then runs that test together with the other parallel tests. Use this to check that your app is safe to call from many requests at once, and to keep a large test suite fast.

Three rules keep parallel tests correct:

- **Do not share mutable state.** Each test creates its own app, so its store, such as the counters in `newApp`, is not shared. The framework keeps no global state that changes behaviour, only concurrency-safe caches and registries, so apps do not affect each other. For a lifespan that creates shared state, see [Testing lifespan](testing-lifespan.md).
- **Share a client with `WithT`.** A `fastapitest` client reports a failure with `t.Fatalf`, which must run on the goroutine of the test that owns it. To use a client made in a parent test inside a subtest, call `c.WithT(t)` in the subtest. The view shares the cookies, the transport, and the lifespan. Only the test that receives the failures changes. Forgetting `WithT` lets a subtest call the `t` of its parent, which breaks the test runner.
- **Run with the race detector.** Run `go test -race ./...` always, and in CI. It finds the data races that parallel tests are likely to expose.

### Many requests at one app { #many-requests-at-one-app }

This test sends 200 requests from 8 goroutines to one app. The mutex in the store keeps the count exact. The client is safe for concurrent use, but the goroutines do not call its `t`-reporting methods. They send with `c.HTTPClient()`, which returns a `*http.Client`, and report with `t.Error`. The client's base URL is `http://testserver`, so the request URLs use that host.

{* examples/async-tests/main_test.go region[parallel] hl[14,16] *}

### Share a client with subtests { #share-a-client-with-subtests }

This test runs three subtests in parallel. Each subtest uses the client of the parent test through `c.WithT(t)`, so a failure fails only the subtest that owns it.

{* examples/async-tests/main_test.go region[with-t] hl[9] *}

## Streams and long requests { #streams-and-long-requests }

A streamed response, such as server-sent events or JSON lines, is read in a loop. `c.Stream` returns when the headers arrive, and the body is still to be read. Read it through `Body`, `Chunks`, or `Lines`. `Lines` yields one string for each line, so the handler ends each chunk with `\n`.

Call `Close` when you have seen enough. Closing before the end cancels the request, and the handler stops. See [Stream data](stream-data.md) for the handler side.

The test below reads three lines from `/ticks`, closes the response, and waits for the handler to return. The handler sends on a channel when it returns, so the test waits on that channel and does not sleep. The timeout is only a limit for a failure.

{* examples/async-tests/main_test.go region[stream] hl[6,16,19] *}

A WebSocket has its own in-memory client. See [Testing WebSockets](testing-websockets.md).

## Test code that waits { #test-code-that-waits }

A test of a timeout, a retry delay, or a keepalive should not call `time.Sleep`. The sleep is slow, and it fails on a busy machine. Go 1.25 has `testing/synctest`. Inside a bubble, the clock is fake, and it moves forward only when every goroutine in the bubble is blocked. A test of a ten-second timeout then takes no real time. The framework's concurrency tests use it too.

Use `synctest` for code that you can start in the bubble and that does not use the network. A wait on a real network connection does not count as a blocked goroutine, so it does not move the fake clock.

The example tests the `/slow` route, which waits ten seconds. It builds the app before the bubble, and it calls the handler with `httptest` inside the bubble, because a network does not count as a blocked goroutine.

{* examples/async-tests/main_test.go region[synctest] hl[6,9,13] *}

## Test against a real server { #test-against-a-real-server }

The in-process client skips the network. To test the real server, with its TCP connection, the headers it adds, and its shutdown, use `uvicorn.NewServer` in the test:

1. Create the server with `uvicorn.NewServer(app, uvicorn.Config{Port: 0, EphemeralPort: true})`. The example also sets `NoAccessLog`, and a `LogWriter` that discards the log, so a passing test prints nothing.
2. Start it in a goroutine with `go s.Serve(ctx)`, and wait with `s.WaitStarted(ctx)`. `Started()` returns a channel that closes when the server listens. That channel stays open when the startup fails. `WaitStarted` also watches for the end of `Serve`, so it is the safer call.
3. Read the address with `s.Addr()`. With `EphemeralPort`, it is the port that the system chose, so tests do not collide on a port.
4. Use a normal `http.Client` against that address.
5. Cancel the context to stop the server, and wait for `Serve` to return. Always give the goroutine an end. The example cancels the context in `t.Cleanup` and waits for `Serve` there.

`Serve` does not install signal handlers, so a test can start and stop many servers.

The test below starts the server, sends a request, and checks the status, the body, and the `Server` header. The real server adds that header with the value `fastapi-go`.

{* examples/async-tests/main_test.go region[real-server] hl[15:20,22] *}

### Check the graceful shutdown { #check-the-graceful-shutdown }

Cancelling the context stops the server gracefully, and `Serve` returns `nil`. After that, a request to the address fails. The example checks both:

{* examples/async-tests/main_test.go region[shutdown] hl[14,16,23] *}

## Recap { #recap }

- There are no async tests in Go. Use the plain `fastapitest` client, and remove `async`, `await`, and the async client.
- Use `t.Parallel()` for tests that share no state, call `c.WithT(t)` for a shared client in a subtest, and always run `go test -race`.
- Use `uvicorn.NewServer` with an ephemeral port to test the real server, and cancel it in `t.Cleanup`.
- Use `testing/synctest` instead of `time.Sleep`.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **An alternative, not a port.** FastAPI needs `AsyncClient`, `ASGITransport`, and `pytest.mark.anyio` to call the app from an async test. In Go, a normal test calls the app, and none of those is needed.
* **No `await`.** A FastAPI test awaits other async functions that it calls. In Go, a test calls any function directly, and a handler is a plain function.
* **Parallelism is a test option.** Python's pytest runs tests one after another by default. In Go, `t.Parallel()` runs tests on several goroutines, so the race detector matters.
* **A real server is available.** `uvicorn.NewServer` runs the same server as `uvicorn.Main` inside a test, with a port chosen by the system.

See also: [Intentional differences](../compatibility/differences.md).
