# Including Other Handlers - Mounting an `http.Handler`

In Python, WSGI lets you mix an older web app, for example Flask or Django, into a FastAPI app. Go has no WSGI. The counterpart is simpler: anything that implements `http.Handler` can be mounted under a path of your app. That includes a router from chi or gin, a reverse proxy, a file server, and the handler of an existing service.

## Mount a handler { #mount-a-handler }

Call `app.Mount(path, handler)`. The app sends every request below the path to the handler:

{* examples/wsgi/main.go region[app] hl[8] *}

The example mounts a small handler at `/v1`, and it has a normal FastAPI Go route at `/v2`. The handler plays the part of the Flask app of the Python tutorial: it greets a name and answers like Flask for an unknown path and a method it does not allow.

{* examples/wsgi/main.go region[handler] *}

Run it from the root of the repository:

```sh
go run ./examples/wsgi
```

The route of the app answers as usual:

{* compat/testdata/golden/wsgi/001/responses.json case[v2] *}

Everything below `/v1/` goes to the mounted handler:

{* compat/testdata/golden/wsgi/001/responses.json case[flask-name] *}

The handler answers by its own rules. Its `404` is its own page, not the JSON of the app:

{* compat/testdata/golden/wsgi/001/responses.json case[flask-not-found] *}

## What the handler sees { #what-the-handler-sees }

The mounted handler receives a copy of the request in which the mount path is removed from the URL, as `http.StripPrefix` does. For the request `GET /v1/?name=Rick` the handler sees the path `/`. The prefix is available as the root path of the request (`Request.RootPath()` for a `*fastapi.Request`), so a handler that builds links can add it.

A mounted `*fastapi.App` is the exception. It receives the whole path and routes by it, minus the root path. See [Sub applications](sub-applications.md).

The mount path may contain parameters, such as `/{tenant}/api`. The handler reads them with `r.PathValue("tenant")`.

The request for the mount path without a slash is redirected with `307` to the path with a slash:

{* compat/testdata/golden/wsgi/001/responses.json case[v1-redirect] headers[location] *}

## What the app does not do for a mounted handler { #what-the-app-does-not-do-for-a-mounted-handler }

A mounted handler is outside the routing of the framework. These are the consequences:

- **No validation and no dependencies.** The input struct, the `depends` and `security` fields, and the validation do not apply. The framework passes the request on.
- **No OpenAPI.** The mounted routes are not in the OpenAPI document of the app. In the golden file of the example, the document lists only `/v2`.
- **Middleware applies.** The middleware that you added to the app, such as CORS and GZip, wraps the mounted handler too, and so does the limit on the size of the request body.
- **The exception handlers of the app do not answer for the handler.** The handler writes its own error responses, unless it asks the app to answer. See below. A panic in the handler is caught by the server-error layer, which answers `500`, as for any route.

/// danger | Authentication does not carry over
A route is protected by the dependencies that it declares. A mounted handler declares none. If the mounted handler must be protected, the protection has to be a middleware that wraps the handler, or part of the handler itself. Mounting a handler under a protected-looking path does not protect it. The `Dependencies` of the app or of a router do not reach a mounted handler either, and `Mount` panics if you give it the `Dependencies` option.
///

To protect the mount, wrap the handler with a function of the type `func(http.Handler) http.Handler` that checks the credentials, and mount the wrapped handler: `app.Mount("/admin", requireLogin(adminHandler))`, where `requireLogin` is your own middleware or one from a library. Check the credential before the handler runs, and compare secrets in constant time.

### Answer errors like the app { #answer-errors-like-the-app }

A handler that you write for this app can ask the app to answer an error with its exception handlers. `fastapi.RaiseHTTPException(w, r, exc)` hands an `*fastapi.HTTPException` to the app, which answers in its normal form (`{"detail": ...}` by default, with the headers of the exception). `staticfiles` uses it for its `404` and `405`.

Call it before the handler writes anything to the response. After the response has started, the app cannot answer, and the connection is aborted. Outside an app, in a test with `httptest`, the function writes a plain-text response instead.

## Why there is no WSGI middleware { #why-there-is-no-wsgi-middleware }

WSGI is a Python protocol, and a WSGI app cannot run inside a Go program. If you have a Flask or Django service, run it as a separate process and put a reverse proxy in front. A reverse proxy from `net/http/httputil` is an `http.Handler` too, so you can mount it under a path and forward that path to the other service. Give it a fixed target address, and do not build the target from a value of the request.

## Recap { #recap }

- `app.Mount(path, handler)` serves any `http.Handler` under a path. The handler sees the path without the prefix.
- A mounted handler has no validation, no dependencies, no OpenAPI entry, and no automatic authentication. Add a middleware to protect it.
- The middleware of the app and the body limit do apply.
- Use `fastapi.RaiseHTTPException` to answer an error in the form that the app uses.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **An alternative, not WSGI.** FastAPI's `WSGIMiddleware` wraps a WSGI app so that it runs inside ASGI. There is no WSGI in Go. FastAPI Go mounts any `http.Handler`, which covers chi, gin, `http.FileServer`, and an existing service.
* **The prefix is stripped by copy.** A mounted handler gets a copy of the request with the path below the mount, like `http.StripPrefix`. The original request is not changed. Starlette passes `path` and `root_path` in the scope.
* **A mounted `*fastapi.App` is routed by the whole path.** It is the one kind of handler that sees the full path.
* **Mount path parameters.** `Mount("/{tenant}/api", h)` gives the handler the value through `r.PathValue`.
* **Errors can go to the app.** `fastapi.RaiseHTTPException` takes the place of raising an `HTTPException` in a mounted ASGI app. It panics inside an app and writes a plain-text answer outside it.

See also: [Intentional differences](../compatibility/differences.md).
