# Bigger Applications - Multiple Files

An application rarely fits in one file. This page shows how to split an app into packages, with one router for each group of routes, and how to put the pieces together in `main.go`.

/// note | Coming from Flask?
Routers play the part of Flask's Blueprints.
///

## An example file structure { #an-example-file-structure }

The example of this page has a `main.go` file and three directories. Each directory is a Go package, and a router lives in each of the packages `users`, `items`, and `admin`:

| Path | Package | What it holds |
|---|---|---|
| `main.go` | `main` | The app. It includes the routers. |
| `dependencies/dependencies.go` | `dependencies` | The checks that several routers share. |
| `routers/users/users.go` | `users` | The router of the routes `/users/...`. |
| `routers/items/items.go` | `items` | The router of the routes `/items/...`. |
| `internal/admin/admin.go` | `admin` | A router that another team could share. |

A directory is a package, so you need no extra files to make it one. A file can use the code of another package when it imports the path of the package. For example, `main.go` imports the package `routers/items` and calls `items.Router()`.

The directory `internal` is special in Go. Only the code in the tree that is rooted at the parent of `internal` can import the packages inside it. Here, that tree is this example, so `main.go` and the packages under `routers` can import `internal/admin`, and code outside the example cannot.

## Create a router { #create-a-router }

The routes of the users are in the package `users`, in the file `routers/users/users.go`. You want them apart from the rest of the code, but they are still part of the same app.

`fastapi.NewRouter` creates a router. You register routes on it with the same functions that you use for the app, such as `fastapi.Get`. The package exports one function, `Router`, which builds the router and returns it:

{* examples/bigger-applications/routers/users/users.go region[router] hl[2,3:5] title["routers/users/users.go"] *}

The handlers of the router are ordinary functions of the package:

{* examples/bigger-applications/routers/users/users.go region[handlers] title["routers/users/users.go"] *}

A router takes the same options as the app, such as `fastapi.Tags`, `fastapi.Dependencies`, and `fastapi.Responses`. Here, each route sets its own tag, `users`.

/// tip
`Router` is a function, and not a variable of the package. Each call builds a new router, so that two apps, for example two tests, never share one. A router that you build at the start of the program has no state to clean up.
///

Before you include this router in the app, look at the checks that the routers share, and at another router.

## Dependencies { #dependencies }

Some checks are needed in several places. You put them in their own package, `dependencies`. They are struct dependencies: the tagged fields are read from the request, and the `Resolve` method runs the check. The page [Classes as Dependencies](dependencies/classes-as-dependencies.md) explains how they work.

The first check reads the header `X-Token`. A wrong value gives a `400`:

{* examples/bigger-applications/dependencies/dependencies.go region[token-header] hl[1:3,6:8] title["dependencies/dependencies.go"] *}

The second check reads the query parameter `token`:

{* examples/bigger-applications/dependencies/dependencies.go region[query-token] title["dependencies/dependencies.go"] *}

/// tip
The example uses an invented header to stay short. In a real app, use the [security tools](security/index.md), which also document the scheme in OpenAPI.
///

## Another router with defaults { #another-router-with-defaults }

The package `items` has the routes `/items/` and `/items/{item_id}`. They have more in common than the users' routes, so the router declares it once. All of them have:

* The prefix `/items`.
* The tag `items`.
* An extra response, `404`.
* The check of the `X-Token` header.

Pass these options to `fastapi.NewRouter`, instead of adding them to each route:

{* examples/bigger-applications/routers/items/items.go region[router-options] hl[2:5] title["routers/items/items.go"] *}

`fastapi.Prefix` must start with `/` and must not end with `/`. The paths of the routes start with `/`, so the prefix `/items` and the path `/{item_id}` give `/items/{item_id}`, and the path `/` gives `/items/`.

`fastapi.Dependencies` takes the dependencies by type, with `fastapi.Dep[T]()`. They run before the handler of every route of the router, and no value is passed to the handler. Use them, for example, to require authentication for a group of routes.

The result for the routes of `items`:

* The paths are `/items/` and `/items/{item_id}`.
* Every route has the tag `items`. Tools such as the interactive docs use tags to group the routes.
* Every route documents the response `404`.
* Every route runs the check of the header before its handler. A route can add dependencies of its own. They run after the ones of the router.

### Add more tags, responses, and dependencies { #add-more-tags-responses-and-dependencies }

A single route can still add to what the router sets. The route `PUT /items/{item_id}` adds the tag `custom` and the response `403`:

{* examples/bigger-applications/routers/items/items.go region[put-route] hl[2,3] title["routers/items/items.go"] *}

The tags of this route are `items` and `custom`, in that order. The route documents both responses, `404` and `403`.

## The main app { #the-main-app }

Now you can read `main.go`. It creates the app and puts the pieces together. As most of the logic is in the packages, the file is short.

`fastapi.New` creates the app. Dependencies that you pass to it run for every route of the app, and they combine with the dependencies of the routers. This app requires the query parameter `token` everywhere:

{* examples/bigger-applications/main.go region[app-dependencies] title["main.go"] *}

The app includes the routers with `app.IncludeRouter`. The first two calls have no options, because the routers already carry their prefix, tags, responses, and dependencies:

{* examples/bigger-applications/main.go region[include-routers] title["main.go"] *}

The call `users.Router()` uses the name of the package. The two packages `users` and `items` both export a function `Router`, and the package names tell them apart. You never get a name clash, as you would with two variables of the same name in one file.

/// tip
The routes of an included router are resolved once, when the app is built, and not for each request.
///

### Include a router with options { #include-a-router-with-options }

The package `admin` is the router that your organization gave you. Other projects use it too, so you cannot add a prefix, tags, or dependencies inside it. It only registers one route, `POST /`:

{* examples/bigger-applications/internal/admin/admin.go region[router] title["internal/admin/admin.go"] *}

You can still set all of these for this app, in the call to `IncludeRouter`. The options of the call apply to the routes of the included router, and the router itself does not change:

{* examples/bigger-applications/main.go region[include-admin] hl[2:5] title["main.go"] *}

Every route of the admin router now has:

* The prefix `/admin`, so the route is `POST /admin/`.
* The tag `admin`.
* The check of the `X-Token` header.
* The response `418`.

These settings are for this app only. Another project can include the same router with a different prefix and a different check.

### Add a route to the app { #add-a-route-to-the-app }

The app can have routes of its own. Here, the handler `root` answers `GET /`:

{* examples/bigger-applications/main.go region[root] title["main.go"] *}

`newApp` registers it with `fastapi.Get(app, "/", root)`, after the includes. The route works together with the routes of the routers.

/// info | Routers are not mounted
A router is not a separate app. Its routes join the routing table of the app, and they appear in the same OpenAPI document and the same interactive docs. To mount a separate app, with its own OpenAPI document, see [Sub Applications](../advanced/sub-applications.md).
///

## Check it { #check-it }

Run the app from the root of the repository:

```sh
go run ./examples/bigger-applications
```

Open `http://127.0.0.1:8000/docs`. The page lists the routes of all the routers, with the right paths and the right tags. The pages `/docs` and `/openapi.json` need no token. The dependencies run for your routes only.

The checks run in the order app, then router. The app asks for `token` first. Without it, a route of the users answers `422`:

{* compat/testdata/golden/bigger-applications/001/responses.json case[users-slash-no-token] *}

With the token, the same route works:

{* compat/testdata/golden/bigger-applications/001/responses.json case[users-slash-token] *}

The routes of `items` also need the header. A wrong value is the `400` of the check in `dependencies`:

{* compat/testdata/golden/bigger-applications/001/responses.json case[items-bar-invalid-token-header] *}

A missing header is a validation error. The answer is a `422`, and the `loc` of the error is `header` and `x-token`:

{* compat/testdata/golden/bigger-applications/001/responses.json case[items-plumbus-missing-x-token] *}

A route that you registered with a trailing slash, such as `/users/`, answers a request without the slash with a redirect:

{* compat/testdata/golden/bigger-applications/001/responses.json case[users-token] headers[location] *}

The route `PUT /items/{item_id}` shows the extra tag and response of a single route. The OpenAPI document lists the tags of the route, in the order of the levels:

{* compat/testdata/golden/bigger-applications/001/openapi.json path[$.paths./items/{item_id}.put.tags] *}

And the responses that the levels add are in the document:

{* compat/testdata/golden/bigger-applications/001/openapi.json path[$.paths./items/{item_id}.put.responses.404] *}

{* compat/testdata/golden/bigger-applications/001/openapi.json path[$.paths./items/{item_id}.put.responses.403] *}

The admin route has the response `418` that the app added at the include:

{* compat/testdata/golden/bigger-applications/001/openapi.json path[$.paths./admin/.post.responses.418] *}

## Include the same router several times { #include-the-same-router-several-times }

You can call `IncludeRouter` more than once with the same router, and give each call a different prefix. For example, `app.IncludeRouter(r, fastapi.Prefix("/api/v1"))` and `app.IncludeRouter(r, fastapi.Prefix("/api/latest"))` serve one API under two prefixes. Each call has its own options, and the router itself does not change.

You rarely need this, but it is there when you do.

## Include a router in another { #include-a-router-in-another }

A router can include another router in the same way as the app does, with `parent.IncludeRouter(child)`. The prefixes of the levels add up, and so do the tags and the dependencies. The order of the levels is: the app, the parent router, the options of the include, the child router, and the route. The inclusion is live. A route that you register on the child later is served too.

## Recap { #recap }

* Make one package for each group of routes. Export a function that builds a `*fastapi.APIRouter` with `fastapi.NewRouter`.
* Put the settings that the routes of a router share, `fastapi.Prefix`, `fastapi.Tags`, `fastapi.Responses`, and `fastapi.Dependencies`, in the options of the router.
* Put the shared checks in their own package, and refer to them by type with `fastapi.Dep[T]()`.
* Include the routers in `main.go` with `app.IncludeRouter`. Pass options to the call to change a router that you cannot edit.
* Routes of the app, routes of the routers, and the interactive docs all share one app and one OpenAPI document.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **Packages, not modules.** FastAPI uses `__init__.py` files and relative imports such as `from ..dependencies import get_token_header`. In Go, a directory is a package, and you import it with its full path. There are no relative imports, and the package name in front of the call, as in `items.Router()`, avoids name clashes.
* **A function, not a variable.** FastAPI declares `router = APIRouter(...)` at the top of the module. The example exports `Router()`, which builds a new router on each call. The effect is the same, and the router has no global state.
* **Options, not arguments.** FastAPI writes `APIRouter(prefix="/items", tags=["items"], dependencies=[Depends(get_token_header)], responses={404: {"description": "Not found"}})`. FastAPI Go passes `fastapi.Prefix`, `fastapi.Tags`, `fastapi.Dependencies`, and `fastapi.Responses` to `fastapi.NewRouter`, and the same options to `IncludeRouter`. The compiler rejects an option at a level where it has no meaning.
* **Dependencies by type.** FastAPI lists functions: `Depends(get_token_header)`. FastAPI Go lists types: `fastapi.Dep[dependencies.TokenHeader]()`. The check is a struct with a `Resolve` method.
* **Registration functions.** FastAPI uses `@router.get("/")`. FastAPI Go uses `fastapi.Get(router, "/", handler)`, because Go methods cannot have type parameters.
* **No `entrypoint` setting.** FastAPI reads `[tool.fastapi] entrypoint` in `pyproject.toml`, so the `fastapi` command finds the app. A Go program has a `main` function, so you run it with `go run`.

See also: [Compatibility differences](../compatibility/differences.md), [Global Dependencies](dependencies/global-dependencies.md), and [Metadata and Docs URLs](metadata.md).
