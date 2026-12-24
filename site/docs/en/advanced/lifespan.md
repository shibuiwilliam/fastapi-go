# Lifespan

Some work must happen once, before the app starts to answer requests, and some work must happen once when it stops. For example, you load a machine learning model, open a connection pool, and later close it. A lifespan is a function that does both, and it lets the two halves share variables.

## A use case { #a-use-case }

Say that the app has a machine learning model, and several routes use it. Loading the model takes time, so you load it once at startup. You also want to release it when the app stops.

The example uses a fake model that multiplies a number by 42. The app keeps the loaded models in a small registry, and the registry belongs to the app, not to a package-level variable, so that two apps in one test do not share it:

{* examples/events/main.go region[models-type] *}

## The lifespan function { #the-lifespan-function }

A lifespan is a function of the type `fastapi.LifespanFunc`. You give it to the app with `fastapi.Lifespan`:

{* examples/events/main.go region[lifespan] hl[3,4,5,6,7] *}

The function does the startup work in its body, and it returns three values:

- A `fastapi.State`, or `nil`. The state is a set of values that every request can read. See [State](#state).
- A `fastapi.ShutdownFunc`, the function that runs when the app stops. It is the counterpart of the code after `yield` in Python. It may be `nil` when there is nothing to clean up.
- An `error`. When the lifespan returns an error, the app does not start.

The variables that the startup code creates are in scope for the shutdown function, because it is a closure. This is how the two halves share data.

## Use it in the app { #use-it-in-the-app }

Give the lifespan to `fastapi.New` and register the registry as a dependency value, so that the handlers can ask for it:

{* examples/events/main.go region[app] hl[2,3] *}

The handler reads the model from the registry:

{* examples/events/main.go region[predict-in,predict] *}

Run it from the root of the repository:

```sh
go run ./examples/events
```

The server runs the lifespan before it accepts connections. You see the startup messages in the log, and then the app answers:

{* compat/testdata/golden/events/003/responses.json case[predict] *}

When you stop the server with `Ctrl+C`, it stops accepting new requests, finishes the running ones, runs the shutdown function, and exits.

## When the lifespan runs { #when-the-lifespan-runs }

The lifespan runs in three places:

- `uvicorn.Run` and `uvicorn.Main` run it before the server accepts connections and after the server has stopped. A startup error stops the server and exits with code `3`.
- `fastapitest.New` runs it when the client is created, and its `Close` (which `t.Cleanup` calls for you) runs the shutdown. See [Testing the lifespan](testing-lifespan.md).
- `app.Startup(ctx)` and `app.Shutdown(ctx)` run it by hand. You need that when you serve the app with your own `http.Server`.

The test of the example shows both halves. The model is loaded when the client is created, and released when the client is closed:

{* examples/events/main_test.go region[test-events] hl[7,8,12,13] *}

The framework builds the app before it runs the lifespan, so a mistake in the definitions is reported before any work is done. If `Build` fails, the lifespan does not run.

/// warning | There is no readiness gate
A request that reaches the app before `Startup` has finished is served without the lifespan state. `uvicorn` and `fastapitest` start to accept requests after the startup, so they are safe. If you call `Startup` yourself, start the listener after `Startup` returns.
///

### Shutdown { #shutdown }

`Shutdown` first waits for the running background tasks, and then runs the shutdown functions in the reverse order of startup. A shutdown function that fails does not stop the others, and all the errors are returned together.

If the context that you give to `Shutdown` ends while it waits, the tasks are canceled, and the shutdown functions still run. They get a context that keeps the values of the original one, but not its cancellation, and that ends after 5 seconds. So a call such as `pool.Shutdown(ctx)` inside a shutdown function does not fail at once because the context has already expired.

/// danger | Do not call Startup or Shutdown from inside a lifespan
`Startup` and `Shutdown` of one app are serialized, and your lifespan function runs while it holds that lock. If a lifespan function calls `Startup` or `Shutdown` of the same app, the program deadlocks.
///

## State { #state }

A lifespan can return a `fastapi.State`, a bag of values. Every request gets a shallow copy of it, which a handler reads with `request.State()`. The copy means that a handler cannot change the state of other requests by writing to it.

The second example app of this page has an app lifespan and a router lifespan. Both return state:

{* examples/events/main.go region[state-app,read-state] *}

Lifespans of the app and of its routers form one chain. Startup runs the app's lifespan first, and then those of the included routers in the order of inclusion, depth first. Shutdown runs in the reverse order. The states are merged into one, and when two lifespans return the same key, the one that started first wins, which is the parent. The test of the example checks it:

{* examples/events/main_test.go region[test-state] *}

The key `who` is in both states and the app's value wins. A router that is included twice runs its lifespan twice.

If a lifespan fails during startup, the lifespans that have started are shut down in the reverse order, and `Startup` returns the startup error, joined with the errors of those shutdowns.

## Lifespan dependencies { #lifespan-dependencies }

A resource that every request shares, such as an HTTP client or a database pool, can also be a dependency with the `lifespan` scope. The framework creates it at startup, before the first function of the chain, and cleans it up after the last shutdown function. See [Dependencies with yield](../tutorial/dependencies/dependencies-with-yield.md#lifespan-dependencies).

## Sub applications { #sub-applications }

The lifespan of a mounted app is not part of the parent's chain. `Startup` of the parent does not start the lifespan of an app that you [mounted](sub-applications.md), and `Shutdown` does not stop it. If the sub application has a lifespan, call its `Startup` and `Shutdown` yourself.

## Recap { #recap }

- A lifespan is a `fastapi.LifespanFunc` that returns a state, a shutdown function, and an error. Pass it to `fastapi.New` with `fastapi.Lifespan`.
- The server, `fastapitest.New`, and `Startup` and `Shutdown` run it. A failure at startup stops the app.
- Own the shared resources in the app, not in package variables, and put cleanup in the shutdown function.
- There is no `on_event`. Use the lifespan.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **A function with three results, not a context manager.** FastAPI uses an `@asynccontextmanager` function with `yield`. FastAPI Go uses a function that returns `(State, ShutdownFunc, error)`. The shutdown function plays the part of the code after `yield`.
* **No `on_event`, no `on_startup`, no `on_shutdown`.** They are deprecated in FastAPI and are not provided. Use the lifespan.
* **Shutdown always runs for what has started.** In FastAPI, if an inner lifespan fails, the code after the `yield` of an outer one runs only when it has a `try`/`finally`. In FastAPI Go, a lifespan that has started always gets its shutdown function called, as `finally` would do. The failing lifespan's own shutdown function does not run.
* **All the errors are reported.** FastAPI reports only the last exception. `Startup` and `Shutdown` return all the errors, joined.
* **The chain is read at startup.** FastAPI merges the lifespans of a router when `include_router` is called. FastAPI Go reads the chain when `Startup` runs.
* **Lifespan dependencies start in parallel.** Independent lifespan-scope dependencies start at the same time, and their cleanup order is the same as in FastAPI.

See also: [Intentional differences](../compatibility/differences.md).
