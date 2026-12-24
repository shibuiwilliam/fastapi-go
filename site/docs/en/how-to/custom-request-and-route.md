# Custom Request and Route Behavior

Sometimes a route needs to read the request in another way, or to change what the route answers, and you want to do it in one place. FastAPI does this with a custom `Request` class and a custom `APIRoute` class. FastAPI Go has no route class. This page shows what you use instead, with the three standard examples.

## No route class, but two hooks { #no-route-class-but-two-hooks }

In FastAPI, a route class wraps the function that handles a route. It sees the request before the route reads it, and it sees the response or the error after the route is done. FastAPI Go gives you two other places for the same jobs:

- **An HTTP middleware**, made with `fastapi.HTTPMiddleware`. It sees the request before the routing and the response after it, and it can replace the body of the request or change the response. It belongs to the app, so it runs for every route.
- **An exception handler**, registered with `fastapi.ExceptionHandler`. It receives the error of a route, for example a `*fastapi.RequestValidationError`, together with the request, and it builds the response.

`fastapi.Middleware` is the type `func(http.Handler) http.Handler`, so any middleware from the standard library ecosystem also works with `app.AddMiddleware`. The page [Middleware](../tutorial/middleware.md) covers middleware in general. Here, the focus is on what the route-class examples need.

/// info | Where a middleware sits
A middleware that you make with `fastapi.HTTPMiddleware` runs inside the layer that turns panics into a `500`, and outside the layer that runs the exception handlers. It sees the response after the exception handlers have written it. An error that the middleware function returns does not reach the exception handlers. It becomes a `500`. To answer an error with another status, return a response from the function, as the next example does.
///

## Decompress a gzip request body { #decompress-a-gzip-request-body }

The first example is a client that compresses its request body and sends `Content-Encoding: gzip`. The route does not know about it. A middleware decompresses the body before the route reads it:

{* examples/custom-request-and-route/main.go region[gunzip] hl[3,19:20] *}

The middleware does four things:

1. It looks for a `Content-Encoding` header with the value `gzip`. Other requests go straight to the route.
2. It reads the whole body with `r.BodyBytes()`.
3. It decompresses the body. If the data is not gzip data, it answers `400` with the same message as FastAPI. It builds that response itself, because an error that it returned would become a `500`.
4. It puts the decompressed bytes back as the request body, and sets the length, so the route reads them as if the client had sent them plain.

Register it on the app, and write the route as usual:

{* examples/custom-request-and-route/main.go region[sum-type,tutorial001] hl[6] *}

Run the example from the root of the repository:

```sh
go run ./examples/custom-request-and-route --port 8000
```

A plain body is read as usual:

{* compat/testdata/golden/custom-request-and-route/001/responses.json case[plain] *}

A gzip body gives the same answer. Compress a body and send it with the header:

```sh
echo '[1,2,3]' | gzip | curl -X POST http://127.0.0.1:8000/sum \
  -H 'Content-Type: application/json' -H 'Content-Encoding: gzip' --data-binary @-
```

{* compat/testdata/golden/custom-request-and-route/001/responses.json case[gzip] show[response] *}

Data that is not gzip data is a `400`, and the validation of the route still runs on the decompressed body. A list with a string in it is an ordinary `422`:

{* compat/testdata/golden/custom-request-and-route/001/responses.json case[gzip-bad-data] show[response] *}

{* compat/testdata/golden/custom-request-and-route/001/responses.json case[gzip-invalid-items] show[response] *}

The value of the header must be exactly `gzip`. The middleware compares each header line, as the example in FastAPI does, so `GZIP` and `br, gzip` in one line are not decompressed.

/// danger | Limit the size of the decompressed body
A small gzip body can expand to a very large one. The example reads the decompressed bytes with `io.ReadAll`, and it sets no limit, to keep the code short. In a real app, read through an `io.LimitReader` with the largest size that you accept, and answer `413` when the data is larger.
///

## Show the body in a validation error { #show-the-body-in-a-validation-error }

The second example answers a validation error with more than the list of errors. It adds the body that the client sent, which can help to debug a client. The work is the job of an exception handler:

{* examples/custom-request-and-route/main.go region[tutorial002] hl[7:15] *}

The handler reads the body with `r.BodyBytes()`. It returns a `422` whose `detail` has the `errors` and the `body`:

{* compat/testdata/golden/custom-request-and-route/002/responses.json case[invalid-item] *}

The body is a string, so a body that is not valid JSON is shown as it was sent:

{* compat/testdata/golden/custom-request-and-route/002/responses.json case[broken-json] show[response] *}

/// warning | Do not echo or log secrets
A body can hold passwords, tokens, and personal data. This example sends the body back to the caller, who knows it already, but if you write it to a log, you store those values. Log only what you need, or leave out the fields that are secret.
///

## Add a header to the routes of a router { #add-a-header-to-the-routes-of-a-router }

The third example measures how long the routes of one router take, and sends the time in the header `X-Response-Time`. In FastAPI, you set the route class on the router, and the routes of the app are not changed.

A middleware belongs to the app, not to a router. To limit the work to one router, the middleware checks the path. The router in this example has one route, `/timed`:

{* examples/custom-request-and-route/main.go region[message-type,tutorial003] hl[10,13] *}

The `if` on line 10 is the check, and line 13 sets the header. A path other than `/timed` is passed through. A `405` is passed through too, because the route class of FastAPI wraps only a route that matched. The path `/timed` with a method that the route does not have gets a `405`, and it has no timing header. The `404` of an unknown path has no header, because the path is not `/timed`.

The route of the app has no header:

{* compat/testdata/golden/custom-request-and-route/003/responses.json case[not-timed] *}

The route of the router has the header. The value is the number of seconds, so it differs on every request:

{* compat/testdata/golden/custom-request-and-route/003/responses.json case[timed] headers[content-type,x-response-time] *}

A method that the route does not support is a `405` with no timing header:

{* compat/testdata/golden/custom-request-and-route/003/responses.json case[timed-method-not-allowed] headers[content-type,allow] *}

/// tip
To cover every route of a router that has a path prefix, test the prefix with `strings.HasPrefix` instead of comparing the whole path.
///

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **No `APIRoute` subclass.** FastAPI sets `route_class` on a router or on the app. FastAPI Go has no route class. A custom request is an HTTP middleware (`fastapi.HTTPMiddleware`) that replaces the body of the request, and a custom route that changes the answer is a middleware or an exception handler.
* **A middleware is per app.** A route class affects one router. A middleware affects every route of the app, so the third example checks the path.
* **A middleware answers its own errors.** An error that a middleware returns becomes a `500`, as in Starlette. The example builds the `400` itself.
* **A body that is not JSON.** In the second example, FastAPI cannot write the details of a request with a `text/plain` body, because the input of the error is bytes, and it answers `500`. FastAPI Go keeps the input as a string, so the answer is a `422` with the details. This case is not part of the golden comparison.
* **The responses match.** For the three apps, the status codes, the bodies, and the OpenAPI documents are the same as FastAPI's, with this one exception.

See also: [Middleware](../tutorial/middleware.md), [Handling Errors](../tutorial/handling-errors.md), and [Intentional differences](../compatibility/differences.md).
