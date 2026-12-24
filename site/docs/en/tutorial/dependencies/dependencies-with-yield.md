# Dependencies with yield

Some dependencies need to clean up after the request, for example to close a database session. In FastAPI, a dependency with `yield` does this. In FastAPI Go, a provider returns a cleanup function next to its value. This page shows how to write one, when the cleanup runs, and what it can do with errors.

## A dependency with cleanup { #a-dependency-with-cleanup }

A provider that needs cleanup returns three values: the dependency, a `fastapi.Cleanup`, and an `error`. Register it with `fastapi.ProvideWithCleanup` instead of `fastapi.Provide`.

A `fastapi.Cleanup` is a function `func(ctx context.Context, err error) error`. The framework calls it when the dependency is no longer needed. The parameter `err` is the error of the request, or `nil` when the request succeeded. The cleanup runs in both cases, so it plays the part of `finally`.

This provider opens a database session and closes it in the cleanup. The `Trace` field belongs to the example: it records the steps so that the tests can check them:

{* examples/dependencies-with-yield/main.go region[db-session,get-db] *}

A handler asks for the session with a `depends:""` field of the type `*DBSession`, as for any other dependency. The app registers the provider with `fastapi.ProvideWithCleanup(app, getDB)`.

A struct dependency can have a cleanup as well. Implement the `Cleanup(ctx context.Context, err error) error` method, which is the `fastapi.CleanupHook` interface, on a type that you own:

{* examples/dependencies-with-yield/main.go region[session] *}

## Sub-dependencies with cleanup { #sub-dependencies-with-cleanup }

A dependency with cleanup can depend on other dependencies with cleanup. The framework runs the cleanups in the reverse order of resolution, so that each cleanup can still use the values that it depends on.

The example below has three providers, each depending on the one before. The helper `started` records `A:start` when a provider runs, and returns a cleanup that records `A:exit(ok)` or `A:exit(error)`, depending on `err`:

{* examples/dependencies-with-yield/events.go region[started,chain] *}

This example is not served by `go run`. It is an app in `events.go` that the tests of the example run. It has a route `GET /log`, which answers with the events recorded since the previous call:

{* examples/dependencies-with-yield/events.go region[event-app] *}

The event `send` marks the moment the response is sent, which the test records by wrapping the app. The handler records `handler`.

A request to `/chain` creates A, then B, then C. The handler runs and the response is sent. After that, the cleanups run in the order C, B, A:

{* compat/testdata/golden/dependencies-with-yield/008-chain/responses.json case[chain,chain-log] *}

## Use the error in a cleanup { #use-the-error-in-a-cleanup }

When a request fails, each cleanup receives the error, and the cleanups run before the error response is sent. In the next request, the handler returns an error, and every cleanup in the chain sees it, as `exit(error)`:

{* compat/testdata/golden/dependencies-with-yield/008-chain/responses.json case[chain-error,chain-error-log] *}

A cleanup can also change the error. If it returns an error, that error replaces the current one. This provider turns an `OwnerError` from the handler into a `400` response:

{* examples/dependencies-with-yield/main.go region[owner-error,owner-cleanup] hl[8,9,10] *}

`errors.As` finds the `OwnerError` in `err`. `plumbus` belongs to Morty, and the provider always supplies Rick, so the handler returns the `OwnerError`, and the cleanup answers. `go run ./examples/dependencies-with-yield` serves this app:

{* compat/testdata/golden/dependencies-with-yield/008b/responses.json case[plumbus-owner-error] *}

/// warning | A cleanup cannot swallow an error
If a cleanup returns `nil`, or the same `err`, the error of the request stays as it is. FastAPI Go has no way to clear an error in a cleanup. FastAPI also answers `500` when a dependency catches an exception and does not raise it again.
///

This provider logs the problem and returns `nil`. It does not hide the failure:

{* examples/dependencies-with-yield/main.go region[internal-error] hl[6,7,9] *}

The handler returns an `InternalError` for `portal-gun`. The cleanup logs a message, and the client still gets a `500`:

{* compat/testdata/golden/dependencies-with-yield/008d/responses.json case[portal-gun-internal-error] *}

A cleanup can only change the response while the response has not been sent. [When the cleanup runs](#when-the-cleanup-runs) explains which cleanups run in time.

## When the cleanup runs { #when-the-cleanup-runs }

A dependency has a scope, which decides when its cleanup runs:

- **`request`** is the default for a dependency with cleanup. The cleanup runs after the response has been sent, including a streamed body, and after the background tasks of the request.
- **`function`** runs the cleanup as soon as the handler has returned, before the response is sent.
- **`lifespan`** is described [below](#lifespan-dependencies).

Choose the scope where you use the dependency, with a tag on the field: `depends:"scope=function"`. To set a default for the provider, pass `fastapi.ProvideScope` when you register it. The scope at the use site wins.

In this app, the provider supplies a user name and has a cleanup that logs a line. The route asks for the name with `scope=function`, so the line is logged before the response is sent. The `tutorials` map of the example holds this app as `008e`. To serve it, change the number that `main` looks up:

{* examples/dependencies-with-yield/main.go region[function-scope] hl[10] *}

To see the order, the example has another app that records the events of the provider, in the same log as before. The provider records `username:start` and `username:exit`, and each route records `handler`:

{* examples/dependencies-with-yield/events.go region[with-events,scope-routes] hl[12] *}

With `scope=function`, the cleanup runs before `send`:

{* compat/testdata/golden/dependencies-with-yield/008e-scopes/responses.json case[function-scope,function-scope-log] *}

With the default scope, it runs after `send`:

{* compat/testdata/golden/dependencies-with-yield/008e-scopes/responses.json case[request-scope,request-scope-log] *}

A request-scoped cleanup also waits for the [background tasks](../background-tasks.md) of the request. This route adds a task that records `task`:

{* examples/dependencies-with-yield/events.go region[background-route] hl[7] *}

The task runs after the response, and the cleanup runs after the task:

{* compat/testdata/golden/dependencies-with-yield/008e-scopes/responses.json case[request-scope-background,request-scope-background-log] *}

The tests of the example check the orders of the other cases in the same way:

| Case | Order of events |
|---|---|
| The handler fails or the request is invalid, any scope | the cleanup runs before `send` |
| A streamed body, `request` scope | `send`, the chunks, then `username:exit` |
| A streamed body, `function` scope | `username:exit`, `send`, then the chunks |
| A background task, `request` scope | `send`, `task`, then `username:exit` |
| A background task, `function` scope | `username:exit`, `send`, then `task` |

<!-- The orders in the table are checked by compat/cases/dependencies-with-yield/008e-scopes (TestGolden of the example). -->

Use `function` scope when the dependency must be released early, for example a lock that the response does not need. Use the default when the response, such as a streamed body, still reads from the resource.

/// warning | A cleanup after the response cannot change the response
On a successful request, a request-scoped cleanup runs after the response has been sent. If it returns an error, the framework logs the error and the response stays as it was. When the request has already failed, every cleanup runs before the error response and can replace the error. A `function`-scoped cleanup runs before the response is sent, so its error becomes the response.
///

The next two responses come from a provider whose cleanup returns an `HTTPException`. With `scope=function`, the response is the error. With the default scope, the client already has the `200`:

{* compat/testdata/golden/dependencies-with-yield/008e-scopes/responses.json case[exit-raises-http-function,exit-raises-http-request] *}

A dependency with a `request`-scoped cleanup cannot depend on a dependency that you explicitly scoped to `function`, because the inner cleanup would run first. `Build` reports this as an error when the app starts.

## Lifespan dependencies { #lifespan-dependencies }

Some dependencies are expensive to create and are safe to share, for example an HTTP client with a connection pool. Give such a provider the scope `lifespan`. The framework creates the value once, when the app starts, shares it with every request, and runs its cleanup when the app stops:

{* examples/dependencies-with-yield/main.go region[lifespan-provider] hl[7] *}

The server calls `Startup` of the app when it starts, and `Shutdown` when it stops, and `fastapitest.New` does the same in tests. A dependency with the scope `lifespan` is created by `Startup`, before the functions of your [lifespan](../../advanced/lifespan.md) run. Its cleanup runs in `Shutdown`, after your shutdown function.

A lifespan dependency has these limits:

- It can depend only on other lifespan dependencies.
- It cannot read parameters of the request, such as query, header, cookie, or body parameters, because it is created before any request.
- It cannot be `nocache`.
- To limit its concurrency, use `fastapi.ProvideMaxConcurrency` on the provider. The `max_concurrency` tag is not supported for it.

Request-scoped dependencies can use a lifespan dependency. The next example has a client with a lifespan scope and a provider with a request scope that uses it:

{* examples/dependencies-with-yield/events.go region[lifespan] hl[6] *}

The test starts the app, and the log shows that the client was created at startup:

{* compat/testdata/golden/dependencies-with-yield/010c-lifespan/responses.json case[log-after-startup] show[response] *}

A request that uses the client does not create it again. The route `/client` records only `handler` and `send`:

{* compat/testdata/golden/dependencies-with-yield/010c-lifespan/responses.json case[client-log] show[response] *}

A request-scoped provider that uses the client still starts and exits for each request:

{* compat/testdata/golden/dependencies-with-yield/010c-lifespan/responses.json case[per-request-log] show[response] *}

/// warning | Set overrides before startup
A lifespan dependency is created by `Startup`, with the overrides that exist at that moment. If you change an override after `Startup`, the requests that use the dependency fail with a `500`. In tests, call `fastapi.Override` before `fastapitest.New`. See [Testing Dependencies with Overrides](../../advanced/testing-dependencies.md).
///

## Limit concurrent use { #limit-concurrent-use }

To limit how many requests use a provider at the same time, register it with `fastapi.ProvideMaxConcurrency(n)`. At most `n` calls run at once, across all requests and routes, and the others wait in the order they arrived, until a slot is free or their context ends. A provider with a cleanup holds its slot until the cleanup has run.

You can also limit a declaration instead of a provider: the tag `depends:"max_concurrency=2"` limits that field, and `fastapi.Dep[T](fastapi.DepMaxConcurrency(n))` limits that use in `fastapi.Dependencies`. A cached use does not take a slot. A use with `nocache` takes one each time.

## Run providers at the same time { #run-providers-at-the-same-time }

The framework resolves the providers of a request one after the other, in the order of the fields, and runs the cleanups in the reverse order. Independent providers that wait for I/O can overlap if you opt in with `fastapi.Concurrent(true)` on the provider or `fastapi.ParallelDependencies(true)` on the app, a router, or a route. The cleanup order and the errors stay the same. See [Concurrency and Goroutines](../../learn/concurrency.md#dependencies-in-order).

## Recap { #recap }

- A provider with cleanup returns `(value, fastapi.Cleanup, error)` and is registered with `fastapi.ProvideWithCleanup`.
- The cleanup receives the error of the request. It can replace the error by returning another one, and it cannot clear the error.
- Cleanups run in the reverse order of resolution.
- A `request`-scoped cleanup runs after the response, and a `function`-scoped cleanup runs before it. A failed request runs the cleanups before the error response.
- A `lifespan` dependency is created at startup and cleaned up at shutdown.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **A returned cleanup, not `yield`.** FastAPI writes `yield db` inside a `try`/`finally`. FastAPI Go returns the value and a `fastapi.Cleanup` function, and registers the provider with `ProvideWithCleanup`.
* **The error is a parameter.** The cleanup receives the error of the request. FastAPI throws the exception into the generator, so you catch it with `except`.
* **A cleanup cannot swallow an error.** In FastAPI, a dependency that catches an `HTTPException` and does not raise it again makes the request fail with a `500`. In FastAPI Go, the original error is handled, so the client gets the original status. If the swallowed error was not an `HTTPException`, both give a `500`. For `tutorial008c`, the response is a `500` in both. FastAPI also logs an error about a response that was not awaited, and FastAPI Go logs the original `InternalError`.
* **Scopes are the same.** `Depends(f, scope="function")` is a field tagged `depends:"scope=function"`. A provider can set a default scope with `fastapi.ProvideScope`, such as `fastapi.ScopeLifespan`, and the scope at the use site wins.
* **Lifespan dependencies start at the same time.** Independent lifespan dependencies are created in parallel, where FastAPI creates them one after the other. The cleanup order is the same as in FastAPI, and `Startup` returns all the errors, not only the first.
* **`max_concurrency` has three forms.** They are `fastapi.ProvideMaxConcurrency` on a provider, the tag on a field, and `fastapi.DepMaxConcurrency` on a `fastapi.Dep`. The limit of a declaration is not supported for a lifespan dependency. Use `fastapi.ProvideMaxConcurrency` on its provider.
* **No context managers.** Python's context managers have no counterpart that you need. Call `Close` or `Unlock` in the cleanup.

See also: [Intentional differences](../../compatibility/differences.md).
