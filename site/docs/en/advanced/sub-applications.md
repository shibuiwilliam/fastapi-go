# Sub Applications - Mounts

When you need two independent APIs, each with its own OpenAPI document and docs page, mount one app under a path of the other. This is also the way to put an API with a version prefix next to another one.

If you only want to split one API over several files and keep one OpenAPI document, use routers instead. See [Bigger applications](../tutorial/bigger-applications.md).

## Mount an app { #mount-an-app }

Create the main app as usual. Then create the second `*fastapi.App`, give it its own routes, and mount it with `app.Mount`:

{* examples/sub-applications/main.go region[app] hl[5,6,8] *}

The sub application is a full app. It has its own routes, middleware, exception handlers, OpenAPI document, and docs pages. The main app handles the path `/subapi` and everything below it by passing the request to the sub application.

Run it from the root of the repository:

```sh
go run ./examples/sub-applications
```

The main app answers on its own paths:

{* compat/testdata/golden/sub-applications/001/responses.json case[app] *}

The path of a route of the sub application is the mount path followed by the route's own path. The route `/sub` is served at `/subapi/sub`:

{* compat/testdata/golden/sub-applications/001/responses.json case[sub] *}

The sub application's route is not reachable without the prefix. `GET /sub` is a `404` from the main app:

{* compat/testdata/golden/sub-applications/001/responses.json case[main-sub-path] *}

## Check the docs { #check-the-docs }

Open `http://127.0.0.1:8000/docs` for the docs of the main app. Open `http://127.0.0.1:8000/subapi/docs` for the docs of the sub application. They are separate pages, each with its own `openapi.json`.

The document of the main app lists only the routes of the main app:

{* compat/testdata/golden/sub-applications/001/openapi.json path[$.paths] *}

The document of the sub application is the answer to `GET /subapi/openapi.json`. It lists the route `/sub`, and its `servers` entry tells the docs page to call the routes under the mount path:

{* compat/testdata/golden/sub-applications/001/responses.json case[sub-openapi] show[response] *}

The app takes the mount path as its root path, which is why its docs page asks for `/subapi/openapi.json` and its `servers` lists `/subapi`. See [Behind a proxy](behind-a-proxy.md) for the root path.

## What the two apps share { #what-the-two-apps-share }

A mounted app does not inherit most of the main app. Plan for these points:

- **Middleware and exception handlers are separate.** A handler for `HTTPException` registered on the main app does not apply to the sub application, and the other way round. Register what the sub application needs on the sub application.
- **The middleware of the parent wraps the mounted app.** The middleware that you add to the main app sees every request, including the ones for the mounted app, and the sub application then runs its own middleware inside it.
- **`Dependencies` do not protect a mounted app.** The `Dependencies` option of the main app or of a router applies to routes, not to a mount, and `Mount` panics if you pass it `Dependencies`. To guard a sub application, add a middleware to the main app or to the sub application, or give the sub application its own `Dependencies`.
- **Dependencies and overrides are separate.** A provider registered on the main app is not available in the sub application, and `Override` on one does not touch the other.
- **The request body limit is inherited.** A mounted app uses the limit of its parent unless it sets its own with `MaxBodySize`. See [Request body limits](request-body-limits.md).
- **The request state is copied.** A request in the sub application starts with a copy of the parent's lifespan state.
- **Errors are collected at build time.** The `Build` of the main app also builds the mounted app and reports its definition errors together, with the mount path in the message. After the build, you cannot add middleware to the sub application, because it is frozen with its parent.

/// warning | The lifespan of a mounted app is not started for you
`Startup` of the main app does not run the lifespan of a mounted `*fastapi.App`, and `Shutdown` does not stop it. If the sub application has a lifespan, or lifespan dependencies, call `sub.Startup(ctx)` and `sub.Shutdown(ctx)` yourself, for example from the main app's lifespan. This follows Starlette's `Mount`.
///

## Redirects and the trailing slash { #redirects-and-the-trailing-slash }

The slash redirect works inside the sub application. A request for `/subapi/sub/` is redirected to `/subapi/sub`, as the route has no trailing slash:

{* compat/testdata/golden/sub-applications/001/responses.json case[sub-slash] headers[location] *}

The mount path itself is redirected to the path with a slash. The sub application in the example has no route for `/`, so the next request is a `404`:

{* compat/testdata/golden/sub-applications/001/responses.json case[mount-redirect,mount-slash] headers[location] *}

A request for a path that the sub application does not have is a `404` from the sub application, in the same JSON form as the main app:

{* compat/testdata/golden/sub-applications/001/responses.json case[sub-not-found] *}

## Mount something that is not an app { #mount-something-that-is-not-an-app }

`Mount` takes any `http.Handler`, so you can put a different server, a file server, or another router under a path. The handler receives the request with the mount path moved to the root path and the remaining path in `r.URL.Path`. A mounted `*fastapi.App` is the exception: it receives the whole path and uses the root path to route. See [WSGI and other handlers](wsgi.md) and [Static files](../tutorial/static-files.md).

## Recap { #recap }

- `app.Mount("/path", sub)` serves a second `*fastapi.App` under a prefix, with its own docs and OpenAPI document.
- The sub application has its own middleware, exception handlers, and dependencies.
- You start and stop its lifespan yourself.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **`Mount` takes an `http.Handler`.** FastAPI's `app.mount("/subapi", subapi)` takes an ASGI app. FastAPI Go's `app.Mount("/subapi", subapi)` takes any `http.Handler`, and a `*fastapi.App` is one.
* **Sub-application errors appear at build time.** The parent's `Build` builds the mounted app and reports its definition errors with the mount path. FastAPI treats a sub-application as independent and reports them on its first request.
* **Frozen with the parent.** After the parent is built, `AddMiddleware` on the sub application panics.
* **Lifespan.** The parent does not start a mounted app's lifespan, as in Starlette. Call `sub.Startup` and `sub.Shutdown`.
* **The path a mounted `*fastapi.App` sees.** It sees the whole path and routes by it with the root path. Other handlers get a copy of the request with the prefix stripped, like `http.StripPrefix`.
* **A middleware that rewrites the path.** In Starlette, a middleware inside a mounted app can change `scope["path"]` and the change affects routing. In FastAPI Go, it does not affect routing inside a mounted `*fastapi.App`.

See also: [Intentional differences](../compatibility/differences.md).
