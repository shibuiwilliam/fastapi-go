# Global Dependencies

Some checks belong to the whole app, such as a token or a key that every request must carry. This page shows how to add dependencies to the app once, so that every route runs them.

## Dependencies for the whole app { #dependencies-for-the-whole-app }

The `fastapi.Dependencies` option that the previous page passed to a route also works as an option of `fastapi.New`. This example uses the same two checks, `VerifyToken` and `VerifyKey`, which read the headers `X-Token` and `X-Key`:

{* examples/dependencies-global-dependencies/main.go region[app] hl[2] *}

/// tip | Placeholders
The fixed strings and the `!=` comparison keep the example short. A real key is read from your configuration and compared with `crypto/subtle.ConstantTimeCompare` (see [Security](../security/index.md#the-schemes-in-the-security-package)).
///

The two routes do not declare anything. Both run the checks before their handlers, in the order you list them.

## Try it { #try-it }

Run the example from the root of the repository:

```sh
go run ./examples/dependencies-global-dependencies
```

Without the headers, both routes fail validation:

{* compat/testdata/golden/dependencies-global-dependencies/012/responses.json case[users-no-headers] *}

A wrong key is a `400` for every route:

{* compat/testdata/golden/dependencies-global-dependencies/012/responses.json case[items-key-invalid] *}

With both headers right, the handlers run:

{* compat/testdata/golden/dependencies-global-dependencies/012/responses.json case[users-valid] *}

## What the dependencies cover { #what-the-dependencies-cover }

The dependencies of the app run for the routes that you register. They do not run for requests that no route handles. A path that does not exist is a `404` even without the headers, and a wrong method on an existing path is a `405`.

They also do not run for the pages that the framework adds: `/docs`, `/redoc`, `/docs/oauth2-redirect`, and `/openapi.json`. The tests of this example request each of them without headers and get `200`.

## Dependencies for a group of routes { #dependencies-for-a-group-of-routes }

To protect only some routes, pass `fastapi.Dependencies` to a router or to the inclusion of a router instead of the app. The dependencies then run for the routes of that router. When you set them at several levels, they run in this order: the app, the parent router, the inclusion, the router, and the route.

See [Bigger Applications - Multiple Files](../bigger-applications.md) for routers.

## Recap { #recap }

- `fastapi.New(fastapi.Dependencies(...))` runs the dependencies for every route of the app.
- The same option works on routers, on inclusions, and on routes.
- The documentation pages and the requests that match no route are not affected.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **An option of `New`.** FastAPI writes `FastAPI(dependencies=[Depends(verify_token)])`. FastAPI Go writes `fastapi.New(fastapi.Dependencies(fastapi.Dep[VerifyToken]()))`.
* **The same coverage.** As in FastAPI, the docs pages and the OpenAPI document are open without the dependencies.
* **The same order.** The dependencies run in the order app, parent router, inclusion, router, and route.

See also: [Intentional differences](../../compatibility/differences.md).
