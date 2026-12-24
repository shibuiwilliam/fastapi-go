# Testing Dependencies with Overrides

A test often needs to replace a dependency: a database session with an in-memory one, a user lookup with a fixed user, or a call to an external service with a fake. FastAPI Go lets you override a dependency for the whole app, without changing the code that uses it.

## The app under test { #the-app-under-test }

The example app has a dependency with common query parameters, and two routes that use it. The dependency is a provider that returns a named type:

{* examples/testing-dependencies/main.go region[commons-in,commons-type,commons] *}

The routes ask for it with a `depends:""` field, and the app registers the provider:

{* examples/testing-dependencies/main.go region[routes-in,app] hl[6] *}

## Override a dependency { #override-a-dependency }

`fastapi.Override` registers another provider for the same type. From then on, every route that depends on that type gets the result of the override. The override has its own input struct, which is resolved like the input of any provider. Here the override reads only `q` from the query, and it returns fixed values for `skip` and `limit`:

{* examples/testing-dependencies/main_test.go region[override-fn,new-test-app] hl[4,8] *}

Make the client and call the routes. The override is app-wide, so both routes use it:

{* examples/testing-dependencies/main_test.go region[test-items] *}

The query parameters `skip` and `limit` that the client sends are ignored by the override. It reads only the parameters that its own input struct declares.

### Overrides are for tests { #overrides-are-for-tests }

/// danger | Do not use an override to satisfy a missing provider
An override replaces a provider or a struct dependency that the app registers for real. If a type has no provider and only an override, `Build` accepts the app, because it sees the override. After you clear the override, or in an environment without it, the type is unresolved, and every request that needs it answers `500`. Register a real provider, and use the override to replace it in a test.
///

Set the overrides in test code only. An override that is left in a production code path replaces, for example, your authentication.

## Change and remove overrides { #change-and-remove-overrides }

Overrides can be changed at any time, also after the client was created and after `Build`. A change takes effect from the next request. To go back to the real dependency, clear the overrides:

{* examples/testing-dependencies/main_test.go region[test-normal] hl[7] *}

The functions are:

| Function | What it does |
|---|---|
| `fastapi.Override[T](app, fn)` | Replaces the provider of `T` with `fn`. |
| `fastapi.OverrideWithCleanup[T](app, fn)` | The same, for an override that returns a cleanup function. |
| `fastapi.OverrideValue(app, v)` | Replaces the provider of the type of `v` with a fixed value. |
| `fastapi.ClearOverride[T](app)` | Removes the override of one type. |
| `app.ClearOverrides()` | Removes all the overrides. |

`OverrideValue` is the shortest way to replace a dependency with a value, and `ClearOverride` undoes one type:

{* examples/testing-dependencies/main_test.go region[test-value] *}

## More than one kind of override { #more-than-one-kind-of-override }

The second app of the example overrides several dependencies of different kinds. The calls are:

{* examples/testing-dependencies/overrides_test.go region[overrides] *}

These cases show how the overrides behave. The responses are the ones that FastAPI gives for the equivalent app.

The override of the common parameters has its own parameter `page`. It replaces the parameters of the original, which are ignored:

{* compat/testdata/golden/dependencies-testing/002-overrides/responses.json case[items-page,items-original-params-ignored] *}

The input of an override is validated. An invalid `page` is a `422` about the override's parameter:

{* compat/testdata/golden/dependencies-testing/002-overrides/responses.json case[items-page-invalid] *}

An override of a dependency with cleanup replaces the cleanup as well. The log shows the fake opening and closing in the same order as the real one would:

{* compat/testdata/golden/dependencies-testing/002-overrides/responses.json case[db,db-log] *}

An override of a sub-dependency replaces only that dependency. The parent still runs, and it receives the override's value. The parameter of the original, `x`, is ignored, and the one of the override, `y`, is read:

{* compat/testdata/golden/dependencies-testing/002-overrides/responses.json case[chain,chain-y,chain-original-param-ignored] *}

An override of a dependency listed in `fastapi.Dependencies` replaces the guard. The route that required the header `X-Key` is open when the override returns without checking:

{* compat/testdata/golden/dependencies-testing/002-overrides/responses.json case[guarded-no-headers,guarded-invalid-header] *}

/// warning | An override can open a guard
The last case is the reason to keep overrides in tests. An override of an authentication or authorization dependency turns the check off for the whole app, for every request, until it is cleared.
///

## Overrides and the docs { #overrides-and-the-docs }

The OpenAPI document is built from the real dependencies. An override does not change the parameters or the security schemes that the docs show. A test that replaces the authentication dependency still sees the scheme in the docs.

## Overrides and the lifespan { #overrides-and-the-lifespan }

A dependency with the `lifespan` scope is created once, by `Startup`, with the overrides that exist at that moment. In a test, call `fastapi.Override` before `fastapitest.New`, because `fastapitest.New` starts the app. An override that you set or clear after the start, for such a dependency, makes the requests that use it fail with `500`. An override of a lifespan dependency keeps the scope of the provider that it replaces, unless it declares its own. See [Testing the lifespan](testing-lifespan.md).

## Recap { #recap }

- `fastapi.Override(app, fn)` replaces the provider of a type for the whole app. The override has its own input struct.
- `OverrideValue` uses a fixed value, `ClearOverride` and `ClearOverrides` remove overrides, and a change applies from the next request.
- Overrides are for tests. Do not depend on one to supply a type that has no provider.
- Override lifespan dependencies before you create the client.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **A typed function, not a dictionary.** FastAPI assigns `app.dependency_overrides[original] = replacement`, keyed by the original function. FastAPI Go calls `fastapi.Override(app, replacement)`, keyed by the type that the replacement returns. Give each dependency its own named type.
* **Removing an override.** `app.dependency_overrides = {}` is `app.ClearOverrides()`, and `del app.dependency_overrides[f]` is `fastapi.ClearOverride[T](app)`.
* **A change in the middle of a request.** An override that you change during a request applies from the next request. FastAPI reads the dictionary for every dependency, so a dependency that runs earlier can change the override for a dependency that runs later in the same request.
* **A definition error panics.** If the override is not valid (its input is not a struct, or its type cannot be provided), `Override` panics, because test code sets it after the definitions were checked.
* **Lifespan dependencies.** FastAPI keeps serving the value that a lifespan dependency had at startup after you change an override. FastAPI Go fails the request with a `500` and logs it.
* **`max_concurrency` and scope are inherited.** An override takes the concurrency limit of the provider that it replaces, and shares its semaphore.

See also: [Intentional differences](../compatibility/differences.md).
