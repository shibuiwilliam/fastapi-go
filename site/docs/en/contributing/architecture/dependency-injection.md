# Dependency Injection Internals

This page explains how providers are registered, how `Build()` compiles them into a graph, and how a request solves that graph. It also covers cleanup, the lifespan scope, the concurrency limit, and the opt-in parallel resolution. For how to use dependencies, read the [Dependencies tutorial](../../tutorial/dependencies/index.md). This page is for changing how they work.

## Providers are keyed by type { #providers-are-keyed-by-type }

A dependency is identified by its Go type. You register a provider with `fastapi.Provide` (or `ProvideWithCleanup`, `ProvideValue`, `ProvideSecurity`) on an app or a router. A provider is a function that takes its own input struct and returns a value of the type `T`. It can read parameters, the body, and other dependencies, with the same rules as a handler.

A field of an input struct that asks for `T` is resolved in this order. The first match wins:

1. The override that you registered with `fastapi.Override[T]`, for the whole app.
2. The `Provide` of the innermost router that owns the route, then the router around it, and so on up to the app.
3. `T` itself, when it is a struct dependency. This is a struct that has tagged or injected fields, or that implements the resolve or cleanup hook. A struct dependency needs no registration.
4. Otherwise, `Build()` reports an error.

The key is the exact type. `T` and `*T` are different keys. An interface and a type that implements it are different keys. Two named types with the same underlying type are different keys. Nothing resolves implicitly. When a provider returns `*pgStore` and a field asks for `Store`, `Build()` fails with a hint that names the close types. To fix it, return the type that the field asks for. When the same Go type must mean two things, use a named type such as `type AdminUser User`.

An override is for tests. You can change overrides at any time, even after `Build()`, and a change takes effect from the next request. An override of a provider keeps the scope and the concurrency limit of the provider that it replaces.

## The compiled graph { #the-compiled-graph }

`internal/depgraph` compiles the graph of each route. A node is one dependency: a provider or an override, a fixed value, a security scheme, a struct dependency, or the route itself. An edge is one use of a dependency, from a field or from a `Dependencies(...)` element. Each node knows its type key, its scope, whether it has a cleanup, and its slot in the per-request cache. The input of the compiler comes from `core`, which collects the providers along the chain from the route to the app.

`Build()` compiles the graph of every route to check it, and it reports each problem once, with up to five of the routes that hit it:

- A type with no provider.
- A dependency cycle.
- A scope violation.
- A provider whose input cannot be compiled.

The request path compiles its own graph in the route plan. The graph uses the overrides that exist at that time, and it is compiled again when the generation of the overrides changes. If an override added after `Build()` makes the graph invalid, the request gets a 500 and the problems are logged. It is not a 422, and it is not a panic. The route works again when you remove the override.

## Solving a request { #solving-a-request }

The solver does not look at types or tags. It walks the compiled graph from the route, depth first, one use after another:

1. The route reads the body once, before any dependency runs.
2. For each use, the solver solves the sub-dependencies in the declaration order. A `Dependencies(...)` element comes first.
3. The solver then binds the parameters of the dependency and its injected values, and it validates them.
4. When the sub-tree has no validation error, the solver builds the value. It takes the value from the cache or runs the provider.

The cache lives for one request. Its key is the type, the provider, the sorted security scopes when the dependency uses scopes, and the computed scope. A use with `nocache`, which you write as the `depends:"nocache"` tag or `UseCache(false)`, skips the cache. As in FastAPI, a cached dependency binds and validates its parameters again for each use. If two uses both miss a query parameter, the 422 lists the error twice.

A dependency with a validation error does not run, but its siblings do, so the 422 collects all the errors. An error that a provider returns stops the request at once and wins over the validation errors collected so far. A panic is not caught here. It travels up to the ServerError layer.

## Cleanup and scopes { #cleanup-and-scopes }

A provider that returns a `Cleanup` function, and a struct dependency that implements the cleanup hook, run their cleanup when the scope ends. There are two scopes for a request. The **function** scope ends **before** the response is sent. The **request** scope ends **after** the response is sent, and after the background tasks when there are any. A dependency with a cleanup is in the request scope unless you set the function scope on the use or on the provider. A dependency without a cleanup has no scope of its own.

```mermaid
flowchart TB
    H["Handler"] -->|"needs"| A["Provider A"]
    A -->|"needs"| B["Provider B"]
    A -->|"needs"| C["Provider C"]
    O1["Resolve: B, then C, then A, then the handler runs"] -.- H
    O2["Cleanup, in reverse: A, then C, then B"] -.- A
```

The diagram assumes that A declares B before C, and that all three have a cleanup. The solver keeps the cleanups in the order of resolution, and the scope that ends runs them in the reverse order (LIFO).

Rules that you must keep when you change this code:

- A cleanup receives the current error, or nil when the request succeeded. Returning nil or the same error changes nothing. Returning another error **replaces** the current one, and the replaced error stays in the message. A cleanup cannot swallow an error.
- An error from a function-scope cleanup becomes the response, because nothing was written yet. An error from a request-scope cleanup after a successful response cannot change it, so it is reported and logged.
- The context of a cleanup carries the values of the request, and it is not cancelled. The cleanup runs even if the client disconnects.
- A request-scope cleanup runs in a goroutine that the app tracks, after the handler returns. A slow cleanup, such as a database rollback, must not delay the end of the response. A graceful shutdown waits for it.
- A dependency in the request scope cannot depend on a dependency that you explicitly put in the function scope. `Build()` reports it.
- A cleanup that panics is recovered and reported as an error, and the remaining cleanups still run.

## Lifespan dependencies { #lifespan-dependencies }

A dependency in the lifespan scope is created once, when the app starts, and it is closed when the app stops. `Startup` resolves these dependencies **before** it calls the functions of the lifespan chain. `Shutdown` calls the cleanup of the dependencies **after** the stop functions of the chain, in reverse order. A lifespan function can rely on the dependencies being up, and a stop function can rely on them still being alive.

Dependencies that do not depend on each other start at the same time, so a slow pool and a slow cache client start in the time of the slower one. A dependency waits for what it depends on. The observable order is the same as in sequential FastAPI: the cleanup runs in the reverse of the sequential resolution order. If one dependency fails, the ones that depend on it do not run, the ones that have not started do not start, and the ones that started are cleaned up with that error. `Startup` returns all the errors joined.

A lifespan dependency can depend only on other lifespan dependencies, and it cannot take parameters or injected request values. A request does not solve a lifespan dependency. It reads the value that `Startup` created, the same instance for every request. A request that arrives when the app is not initialized gets a 500 and a log line that names the cause.

The routes that are mounted as a separate `*App`, and the webhooks, are not collected. A mounted app starts its own lifespan dependencies when you call its `Startup`.

## Concurrency limits { #concurrency-limits }

A concurrency limit caps how many executions of a dependency run at the same time. You set it with `ProvideMaxConcurrency(n)` on the provider, with the `max_concurrency=N` tag on a field, or with `DepMaxConcurrency(n)` on a `Dep` call. It is the counterpart of `max_concurrency` on FastAPI's `Depends`.

The semaphore belongs to the **app**, so one router that is included into two apps does not make them wait for each other. If a use has both a declaration limit and a provider limit, the code always takes the declaration limit first, and then the provider limit. A fixed order prevents two requests from waiting for each other in opposite orders.

- Only executions count. A cache hit does not take a slot.
- A dependency with a cleanup keeps its slot until the cleanup ends.
- Waiting respects the context. When the client disconnects, the wait ends and the request ends without a response. When a deadline passes, the wait ends with a 500.
- Waiters are served in arrival order.
- A request that already holds every slot and asks for one more would wait forever. The code detects this case and answers with a 500 that explains it.

## Parallel resolution { #parallel-resolution }

The default is sequential, in the declaration order, as in FastAPI. Parallel resolution is an extension that you opt in to. A benchmark showed that parallel resolution helps when siblings wait for I/O and hurts when they only use the CPU. You turn it on in one of two ways:

- `fastapi.ParallelDependencies(true)` on an app, a router, an include, or a route. The innermost setting wins.
- `fastapi.Concurrent(true)` on a provider. This is the recommended form, for providers that mostly wait for I/O and do not use shared state of the request.

Parallel resolution never changes what you can observe, except the order in which the side effects of providers start. The response, the order of the errors in a 422, the error that is reported (the first failure in edge order), and the order of cleanup are the same as in a sequential run.

These parts stay in their sequential place, outside any parallel group:

- A dependency that takes `*Response` or `*BackgroundTasks`, and what depends on it, because the order of headers and tasks is visible.
- A sub-tree that contains a `nocache` use, because the result depends on who fills the cache slot first.
- A use of a dependency that has a concurrency limit and a cleanup.

A group of parallel siblings is a set of branches. The last branch runs in the calling goroutine, and the others run in new goroutines. The call returns only when **all** the branches have finished, so no goroutine outlives the call. When a branch fails, only the branches after it in edge order are cancelled. The first failure in edge order wins, even when another branch failed earlier in time. A panic in a branch is recovered in that goroutine and raised again at the merge, with the stack of the branch. The cache cell of a key lets the first branch that needs it run the dependency, and the others wait and share the value.

The `Request` of a parallel route is shared by the branches. `Request.State()` is safe for concurrent use, but other state that your providers share is not.

## Security dependencies { #security-dependencies }

A security scheme is a dependency with two extra duties: it authenticates the request, and it describes itself for OpenAPI. You register one with `ProvideSecurity`. The scheme implements `Authenticate(ctx, conn)`, `SecuritySchemeName()`, and `OpenAPISecurityScheme()`. `Authenticate` receives the connection, so a scheme works for a WebSocket too. A scheme must be safe to call concurrently.

A route that depends on a scheme, directly or through other dependencies, gets the scheme in the `security` of its OpenAPI operation. The scopes that you write in a `security` tag travel along the edges of the graph. They become the injected `SecurityScopes` value and the scopes in OpenAPI. The generator reads the graph **without** the overrides, so a test that replaces the authentication with an override still sees the scheme in the documentation.

To add a scheme, see [Adding a security scheme](../adding/security-scheme.md).

## Where the rules live { #where-the-rules-live }

- [Registration, resolution rules, and the compiled graph](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/api.md) (Japanese), sections 5.1, 5.2, and 5.2.1.
- [The solver, cleanup, and lifespan dependencies](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/api.md) (Japanese), sections 5.2.2 to 5.2.4.
- [Concurrency limits and parallel resolution](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/api.md) (Japanese), sections 5.2.5 and 5.2.6.
- [Dependencies that only have side effects, and security](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/api.md) (Japanese), sections 5.3 and 5.4.
- [Goroutines in the framework](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/architecture.md) (Japanese), section 7.
