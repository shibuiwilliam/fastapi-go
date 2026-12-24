# Middleware

A middleware is code that runs for every request before a route handles it, and for every response before the app returns it. Use it for things that apply to the whole app, such as timing, headers, or logging. This page shows how to write a middleware, and in which order several of them run.

A middleware does this for each request:

* It takes the request that comes to your app.
* It can run code, or change the request.
* It passes the request to the rest of the app, which ends in a route handler.
* It takes the response that the app produced.
* It can run code, or change the response.
* It returns the response.

/// note | Technical details
The background tasks of a response start in their own goroutine when the route handler returns. They run after the function of an `HTTPMiddleware` has returned. They run concurrently with the response phase of a plain `net/http` middleware (the code after `next.ServeHTTP`), in no fixed order. A background task must not use a resource that a plain middleware closes after `next.ServeHTTP`. See [Background Tasks](background-tasks.md).
///

## Create a middleware { #create-a-middleware }

The simplest way to write a middleware is `fastapi.HTTPMiddleware`. You give it a function, and it returns a `fastapi.Middleware`. The function receives:

* The context `ctx` and the request `r`.
* A function `next`. It passes the request to the rest of the app, and returns the response that the app produced.

The function returns the response, which it can change first, or an error:

{* examples/middleware/main.go region[process-time] hl[3,4,8,9] *}

Add the middleware to the app with `app.AddMiddleware`, before the app is built:

{* examples/middleware/main.go region[app] hl[3] *}

The response that `next` returns is streamed: the function gets its status and headers without waiting for the body. You can change the status and the headers before you return it.

/// tip
Custom headers that you invent are usually written with the `X-` prefix. If a client in a browser must be able to read them, also list them in the CORS configuration with `middleware.CORSExposeHeaders`. See [CORS](cors.md).
///

## Before and after the response { #before-and-after-the-response }

The code before the call to `next` runs with the request, before any route receives it. The code after the call runs with the response, before the app returns it.

In this example, the middleware measures the time that the app took, and adds it to the response as the header `X-Process-Time`, in seconds. It reads the clock with `time.Now`, and `time.Since` uses the monotonic clock, so a change of the system time does not affect the result.

This example app has no routes. Its OpenAPI document is still answered, and the middleware adds the header to that response:

{* compat/testdata/golden/middleware/001/responses.json case[openapi] headers[content-type,x-process-time] *}

The value changes with every request, so the output on this page shows `<volatile>` for it. The middleware also sees the answers that the app writes without a route. A request for a path that does not exist gets a `404` with the same header:

{* compat/testdata/golden/middleware/001/responses.json case[root-404] headers[content-type,x-process-time] *}

### Errors in a middleware { #errors-in-a-middleware }

The function can return an error. In the example above, it returns the error of `next` unchanged. A middleware is outside the exception handlers of the app, so an error that it returns is not turned into a response by them. It goes to the outermost layer of the app, which answers with status `500`. This is also true for an `*fastapi.HTTPException`.

To answer a request from a middleware, return a response instead of an error, for example `fastapi.NewJSONResponse(status, body)`.

/// warning | Call next once
`next` runs the rest of the app, and you can call it only once. A second call returns an error. Do not call `next` from another goroutine.
///

## Plain net/http middleware { #plain-net-http-middleware }

`fastapi.Middleware` is the type `func(http.Handler) http.Handler`, so any middleware written for `net/http` works with `app.AddMiddleware`. Use one when you do not need to change the response object. The function `named` of the next example is a plain middleware. It wraps `next`, and does its work before and after `next.ServeHTTP`:

{* examples/middleware/main.go region[order] hl[2:10] *}

## Multiple middleware execution order { #multiple-middleware-execution-order }

When you add several middleware, each new one wraps the app. The last middleware that you add is the outermost, and the first one is the innermost.

On the request path, the outermost middleware runs first. On the response path, it runs last.

In the example above, `A` is added before `B`:

{* examples/middleware/main.go region[order] hl[16,17] *}

The order is:

* **Request:** B, then A, then the route.
* **Response:** the route, then A, then B.

The example records this in a log. A request to `/` writes `B request`, `A request`, `endpoint`, `A response`, and `B response`, in that order. The order does not depend on the kind of middleware: `HTTPMiddleware` and a plain function follow the same rule. The example appends to a shared slice so that you can follow one request. It is not safe for concurrent requests, so do not copy that part into a real app.

/// warning | Add middleware before the app is built
`AddMiddleware` panics when you call it after the first request, after `uvicorn.Run`, or after `Build`. It also panics for a `nil` middleware.
///

## Other middleware { #other-middleware }

The `middleware` package has ready-made middleware: HTTPS redirect, trusted hosts, compression, sessions, and more. They are described in [Advanced Middleware](../advanced/middleware.md). The next page shows how to handle cross-origin requests with one of them: [CORS](cors.md).

## Recap { #recap }

- A middleware runs for every request, before the route, and for every response, after it.
- `fastapi.HTTPMiddleware` turns a function of the request and `next` into a middleware. Change the response that `next` returns, and return it.
- Any `func(http.Handler) http.Handler` is a middleware too. Add either kind with `app.AddMiddleware`.
- The middleware that you add last is the outermost: it sees the request first and the response last.
- An error that a middleware returns answers `500`. To answer from a middleware, return a response.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **A function, not a decorator.** FastAPI uses `@app.middleware("http")` on a function with `call_next`. FastAPI Go uses `app.AddMiddleware(fastapi.HTTPMiddleware(fn))`, and `fn` receives `next`. `app.add_middleware(Class)` becomes `app.AddMiddleware(mw)` with a `func(http.Handler) http.Handler`.
* **No ASGI middleware.** Middleware classes written for ASGI have no counterpart. Use a `net/http` middleware.
* **Return, do not raise.** An error that the function returns, or that `next` returns and the function passes on, answers `500`. It does not reach the exception handlers of the app, as in Starlette. Return a response to answer an error yourself.
* **Nothing written.** If the rest of the app writes nothing, the answer is an empty `200`, as in `net/http`. Starlette raises a `RuntimeError` for this.
* **WebSocket.** A WebSocket handshake does not pass through the function of `HTTPMiddleware`, as in Starlette.
* **Background tasks.** They start in their own goroutine when the route handler returns, so they run after the function of an `HTTPMiddleware` has returned. They run concurrently with the response phase of a plain `net/http` middleware, whether or not an `HTTPMiddleware` is also in the stack, and the order is not fixed. FastAPI runs them inside the ASGI middleware that wraps the route. A background task must not use a resource that a plain middleware closes after `next.ServeHTTP`.

See also: [Compatibility differences](../compatibility/differences.md), [Advanced Middleware](../advanced/middleware.md), and [Handling Errors](handling-errors.md).
