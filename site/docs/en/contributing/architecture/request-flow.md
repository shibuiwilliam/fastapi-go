# Request Flow

This page follows one request from the server to the handler and back. It shows the layers that wrap the app, the order of the routing checks, and what happens inside a route. Use it to decide in which layer a change belongs.

## Middleware stack { #middleware-stack }

`uvicorn.Server` accepts the connection, tracks it, applies the concurrency limit and the proxy headers, adds the default headers, and writes the access log. It then calls `App.ServeHTTP`, which runs a stack of layers. Each layer wraps the next one, and the outermost layer comes first. The diagram is simplified, and it follows the order of FastAPI. When you enable telemetry or attach gRPC to the app, the build adds layers outside of ServerError, and the table lists them. The ExitStack box of the diagram is not a layer of this implementation, as the table explains:

```mermaid
flowchart TB
    S["uvicorn.Server"] --> SE["ServerError"]
    SE --> ET["ExceptionTelemetry"]
    ET --> BL["AppBodyLimit"]
    BL --> UM["user middleware"]
    UM --> EX["Exception"]
    EX --> ES["ExitStack"]
    ES --> RT["Router"]
    RT --> RO["Route"]
```

| Layer | What it does |
|---|---|
| Instrumentation | The server span and the metrics of telemetry. It is the outermost layer, and it is in the stack only when telemetry is enabled. It is outside of ServerError so that it sees the status that ServerError wrote. |
| Protocols | Serves the requests of an attached protocol, which is gRPC. It is in the stack only when you attach one. |
| ServerError | The outermost layer of a plain app. It recovers a panic and answers with a 500. With `Debug(true)`, it answers with a traceback page instead. |
| ExceptionTelemetry | The telemetry layer for exceptions. It is in the stack only when telemetry is enabled. |
| AppBodyLimit | Applies the body size limit of the app. A route can set its own limit, which the route applies later. |
| user middleware | The layers that you add with `AddMiddleware`. A layer that you add later is outer, as in FastAPI. |
| Exception | Turns `HTTPException`, validation errors, and the errors that a registered exception handler matches into responses. |
| ExitStack | A place in the order that has no layer of its own. FastAPI has a middleware here, but this implementation does not add one. The uploaded form files are closed by `Request.Close`. The route closes them after the request-scope cleanup. After a failure, the Exception layer closes them once it has answered. |
| Router | Finds the route. See [Routing](#routing). |
| Route | Reads the body, solves the dependencies, runs the handler, and writes the response. See [Inside a route](#inside-a-route). |

The order is part of the design. User middleware sits between ServerError and Exception. A handled exception is therefore visible to a middleware as a response, and an unhandled one is visible as a panic.

## Routing { #routing }

The router checks the request in this order:

1. A full match of the path and the method.
2. A partial match, which answers 405. The `Allow` header lists the methods that the path accepts.
3. The redirect of a missing or extra trailing slash, which answers 307 when the `RedirectSlashes` option is on.
4. The frontend, if you configured one.
5. A 404.

The 405 with its `Allow` header and the 307 are among the behaviors that must match FastAPI exactly. A 404 and a 405 travel through the Exception layer as an `HTTPException`, so you can replace them with an exception handler. When you registered no handler for them, the router skips the panic and writes the same bytes that the default handler would write. The 307 is a response, not an exception.

## Inside a route { #inside-a-route }

The Route applies the limit of the route, and then runs the request handler. The numbers in the diagram give the order:

```mermaid
sequenceDiagram
    participant C as Client
    participant R as Route
    participant D as Dependencies
    participant H as Handler
    participant S as Serializer
    R->>R: 1. read the body
    R->>D: 2. solve the dependencies
    D-->>R: input struct, cleanup stacks
    R->>H: 3. run the handler
    H-->>R: Out value
    R->>S: 4. serialize the result
    S-->>R: response
    R->>R: 5. function-scope cleanup
    R->>C: 6. send the response
    R->>R: 7. BackgroundTasks
    R->>R: 8. request-scope cleanup
```

1. The route reads the body once. A broken JSON body is reported before the errors of the dependencies.
2. The route solves the dependencies and binds the input. The function-scope and request-scope cleanups that the dependencies return are kept on two stacks.
3. The handler runs.
4. The result is serialized. The serializer follows the response model, JSON Lines, Server-Sent Events, or a `Responder` that passes through unchanged.
5. The function-scope cleanup runs **before** the response is sent.
6. The response is sent.
7. The background tasks of the response run.
8. The request-scope cleanup runs **after** the response is sent. When the response has background tasks, it runs after the last task, as in FastAPI. The cleanup goroutine is tracked by the app, so a graceful shutdown waits for it.

The cleanup of the dependencies runs in the reverse order of their resolution. [Dependency injection internals](dependency-injection.md#cleanup-and-scopes) explains the two scopes.

## Errors { #errors }

An error travels as a value until the layer that can answer it:

- A handler or a provider returns an `error`. The route raises it inside the route, and the nearest Exception layer looks for an exception handler. For an `*HTTPException`, it checks the handler for its status first, and then the handlers for its type in the order you registered them.
- Validation errors are collected while the input is bound. The route reports all of them together as a `RequestValidationError`, and the default handler writes the 422 body `{"detail": [...]}`. The `detail` array comes from the `schema` package. See [Schema and validation](schema-and-validation.md#error-types-and-messages).
- A response that does not match the response model is a `ResponseValidationError`, which ends as a 500.
- A panic whose value is an `error` goes to the Exception layer like a returned error. Any other panic value goes to ServerError, which answers with a 500 and reports it. A panic with `http.ErrAbortHandler` is passed on to `net/http`, which aborts the connection.
- When no handler matches, or the handler itself fails, the error becomes a server error. `ExceptionHandler[error]` is the server error handler, and it is always checked last.
- After the response has started, the layers cannot write a new response. The Exception layer does not call a handler, and the problem is logged and the connection is aborted.

An error returned by a cleanup replaces the current error, and a cleanup cannot swallow an error. The error of a request-scope cleanup after the response was sent is only reported.

## Mounted handlers { #mounted-handlers }

`App.Mount` serves any `http.Handler` under a path prefix. The handler sees the path without the prefix, and the request still knows the full path and the root path. When the handler is another `*App`, that app routes by the full path, and it keeps its own middleware, exception handlers, and OpenAPI document.

A mounted handler such as `staticfiles.Handler` can answer a 404, a 405, or a 401 in the same form as the app does. It calls `fastapi.RaiseHTTPException`, which does one of two things:

- Inside an app, it panics with the exception, on the same path as in [Errors](#errors). The exception layer of the innermost app finds the handler. Call it before the handler writes anything. After the response has started, the layer can only abort the connection.
- Outside an app, for example under a plain `net/http` server, it writes a short `text/plain` answer and returns.

## Where the rules live { #where-the-rules-live }

- [The request flow](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/architecture.md) (Japanese), section 4.3.
- [Responses, errors, and exception handlers](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/api.md) (Japanese), sections 6 and 7.
- [Mounted handlers and exception handlers](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/api.md) (Japanese), section 9.4.
