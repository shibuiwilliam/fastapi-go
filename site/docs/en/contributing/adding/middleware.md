# Adding Middleware

This page explains how middleware fits into FastAPI Go, and how to add a standard middleware to the `middleware` package. To use a middleware in an app, read the [Middleware tutorial](../../tutorial/middleware.md) instead.

## Two kinds of middleware { #two-kinds-of-middleware }

The type `fastapi.Middleware` is `func(http.Handler) http.Handler`. Any function of that form is a middleware, so you can use code written for chi, gin, or plain `net/http`. You add it with `app.AddMiddleware`.

`fastapi.HTTPMiddleware` is a helper that builds such a function from a handler of the form `func(ctx, r *Request, next CallNext) (Responder, error)`. It is the replacement for `@app.middleware("http")` in FastAPI. The response that `next` returns is streamed, so the function can change the status and the headers without reading the body.

The package `middleware` holds the standard middleware of Starlette and FastAPI: CORS, GZip, trusted hosts, HTTPS redirect, proxy headers, sessions, and authentication. They are ordinary `net/http` middleware. Starlette's versions ignore everything but HTTP connections, and the host and HTTPS checks also handle WebSocket handshakes. Ours do the same.

## Ordering { #ordering }

A middleware that you add later is outside the ones that you added before it. All of them are outside the exception handlers of the app. This is why the CORS headers and the compression also apply to the responses of errors, including 404 and 422.

The order matters when one middleware depends on what another does. `ProxyHeaders` must be outside `TrustedHost` and `HTTPSRedirect`, so that they see the scheme and the client address that the proxy reports. You get this by adding `ProxyHeaders` last. See [Request Flow](../architecture/request-flow.md) for where user middleware sits among the layers of the app.

## Adding a standard middleware { #adding-a-standard-middleware }

Add a standard middleware only when Starlette or FastAPI has the same one. Other middleware belongs in your own code or in a separate module, because any `func(http.Handler) http.Handler` already works.

1. Read the Starlette middleware in `.ref/starlette` and its tests. The behavior that you must reproduce is the one that the source and the tests show. Start from the tests: they are the list of cases.
2. Put the code in `middleware/`. Import the root package `fastapi` and the standard library. Do not import `core/...`; the linter rejects it.
3. Name the constructor after the Starlette class without `Middleware`, for example `CORS` for `CORSMiddleware`. Keep the suffix only when the name collides with a type of the package (`SessionMiddleware`).
4. Take the settings as options. An option is a function over an unexported config, and its name starts with the constructor name (`CORSAllowOrigins`). A mistake in the settings that you can find while the app is wired, such as a pattern that does not compile, panics in the constructor.
5. Return a `fastapi.Middleware`.
6. Do not write to the `http.ResponseWriter` after the handler returns. The writer that a middleware passes down comes from a pool and goes back to it when the handler returns. A goroutine that outlives the request and writes to it would use a writer that is gone, or one that belongs to another request.
7. Write the godoc in the usual way: the first sentence starts with the name, and it names the FastAPI or Starlette counterpart.

Add the new name to the package documentation of `middleware` if it is a new kind of middleware.

## Tests and documentation { #tests-and-documentation }

- **Expected values.** The tests of `middleware` compare against behavior that was recorded from Starlette with scripts in `middleware/testdata/` (`gen_golden.py` and its siblings). Add your cases to the script, run it as its docstring says (it needs uv), and commit the golden file. See [Compatibility Tests](../testing/compat.md).
- **Compatibility case.** A behavior that you can see over HTTP also gets a case in `compat/cases/`, as the existing `cors` and `advanced-middleware` cases do.
- **Fuzzing.** A middleware that parses a header or a cookie gets a fuzz test. See [Fuzzing, Race Detection, and synctest](../testing/fuzz-race-synctest.md).
- **Example and page.** Add the middleware to the matching example in `examples/` and to the documentation page, such as the [advanced middleware](../../advanced/middleware.md) page or the [CORS](../../tutorial/cors.md) page.
- **Differences.** If the behavior differs from Starlette on purpose, say so under "Compatibility notes" in the pull request.

## Where the rules live { #where-the-rules-live }

- [API design: middleware, lifespan, and background tasks](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/api.md) (Japanese)
- [Package documentation of `middleware`](https://github.com/shibuiwilliam/fastapi-go/blob/main/middleware/doc.go)
- [Architecture design: the request flow](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/architecture.md) (Japanese)
