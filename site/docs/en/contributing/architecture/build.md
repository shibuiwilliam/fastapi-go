# Build and Startup

This page explains what `App.Build()` does, when it runs, and how it reports errors. Read it before you add a check for a definition error or a new compiled plan.

## What Build compiles { #what-build-compiles }

You register routes, providers, and options on an app or a router. Nothing is compiled at that point. `Build()` turns the registrations into the structures that serve requests:

- **The route table.** It holds every route with its path, methods, name, and options, and the matcher that finds a route for a request.
- **The dependency graph.** It is compiled for each route from the providers, the struct dependencies, and the overrides. See [Dependency injection internals](dependency-injection.md).
- **The codecs.** They are the plans that extract and validate the input of a route and serialize its output. The `schema` package and `internal/reflectx` build them from the struct tags. See [Schema and validation](schema-and-validation.md).
- **The OpenAPI document.** It is generated once when the app serves it. See [OpenAPI generation](openapi.md).

A sub-application that you mount is built too. The parent's `Build()` calls the `Build()` of each mounted `*App`, and reports its errors with the mount path.

```mermaid
flowchart LR
    R["Registration: routes, providers, options"] --> B["Build()"]
    T["First request, uvicorn.Run, test client, OpenAPI output"] -. "runs it" .-> B
    B --> RT["Route table"]
    B --> DG["Dependency graph"]
    B --> CD["Codecs"]
    B --> OA["OpenAPI document"]
    RT --> S["Serving requests"]
    DG --> S
    CD --> S
    OA --> S
    B -. "all definition errors in one error" .-> E["*BuildError"]
```

## When Build runs { #when-build-runs }

You can call `app.Build()` yourself, for example in a test that checks that the app is well defined. You do not have to. The app runs it for you in these cases:

- On the first request.
- When `uvicorn.Run` starts the server.
- When you create a test client with `fastapitest`.
- When you read the OpenAPI document, for example with `app.OpenAPI()` or the `openapi` command.

`Build()` is idempotent and safe to call from several goroutines. The first call compiles, and every call returns the same result. A build check or a middleware factory must not call `Build()` or `ServeHTTP`, because the app is being built. Such a call returns an error that says so, and it does not deadlock.

When you add a route after the first build, the next `Build()` compiles again and replaces the old structures atomically.

## Errors are collected { #errors-are-collected }

`Build()` does not stop at the first problem. It checks the whole definition and returns all the problems in one `*BuildError`. The error supports `errors.Is` and `errors.As` for each problem inside it. A request to an app that failed to build gets a 500. With `Debug(true)`, the body is the full text of the `*BuildError`. Without it, the body is a plain `Internal Server Error`, and the error is only logged.

These are the problems that `Build()` reports:

- A type that no provider supplies, a dependency cycle, and a scope violation.
- A path parameter that does not match the `{name}` in the path.
- An input type that is not a struct, and a status code that cannot carry a body but has a response model.
- A closure registered without `fastapi.Name`, because a closure has no name to derive the operation ID from.
- A schema that the OpenAPI generator cannot represent.
- An error inside a mounted sub-application.

The code panics only for a mistake that is found locally at registration and has no sensible way to continue, such as a malformed struct tag, a nil handler, or a nil registrar. This is the same idea as `regexp.MustCompile`. A problem that depends on how several registrations fit together cannot be known at registration, so `Build()` returns it as an error.

/// fastapi | Failures come earlier
FastAPI reports some definition errors only at run time. For example, a schema that cannot be generated fails on the first request to `/openapi.json`. FastAPI Go generates the document in `Build()` and reports the error at startup.
///

## After Build { #after-build }

The built app is immutable. The route table, the graphs, and the codecs do not change while requests use them. Two rules follow, and the code must keep them:

- Do not keep request state in the app. State that belongs to a request lives in the request and its context.
- Share caches only through `sync.Map` or `atomic` values.

Two things can still change after `Build()`. A registration changes the app and triggers a new build, as described in [When Build runs](#when-build-runs). An override changes how the graph of a route resolves, and it takes effect from the next request. [Dependency injection internals](dependency-injection.md#the-compiled-graph) describes how the graph follows the overrides.

## Why it matters { #why-it-matters }

The work of finding out what a type means is done once at startup, so the request path does not repeat it. A request runs the compiled plan, and it does not read struct tags or walk types with reflection. Keep reflection in the analysis and compile code, such as `internal/reflectx` and `schema`. A hot path that needs reflection needs a benchmark that watches `allocs/op`. See [Benchmarks](../testing/benchmarks.md).

Reporting everything at startup also means that a wrong definition fails the deployment and does not surprise a user at run time. This is the fail-fast rule of the design.

## Where the rules live { #where-the-rules-live }

- [Design principles](https://github.com/shibuiwilliam/fastapi-go/blob/main/CLAUDE.md) (Japanese), principles 3 and 7 of section 3.
- [Handlers and route registration](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/api.md) (Japanese), section 3, with the checks that `Build()` runs.
- [The compiled graph](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/api.md) (Japanese), section 5.2.1.
- [OpenAPI generation at build time](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/api.md) (Japanese), section 8.3.
- [Rules for goroutines and an immutable app](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/architecture.md) (Japanese), section 7.
