# Dependencies

FastAPI Go has a dependency injection system. A handler declares the values it needs, such as paging parameters, the current user, or a database session, and the framework builds them before the handler runs. This page shows the first steps: a provider, its registration, and a handler that asks for the value.

## What dependency injection is { #what-dependency-injection-is }

"Dependency injection" means that your code declares what it needs, and the framework supplies it. It helps when:

- several routes share logic, such as paging parameters or an authentication check,
- several routes share a resource, such as a database connection,
- you want to replace a part of the app in tests.

You write the shared logic once, in a **provider**. A route asks for the value that the provider returns. The framework runs the provider, validates its parameters, and passes the value to the handler.

## Create a provider { #create-a-provider }

A provider is a function with the same shape as a handler: it takes a `context.Context` and an input struct, and returns a value and an `error`. The input struct follows the same rules as the input struct of a handler. A provider can read query parameters, headers, cookies, and the body.

This provider reads three query parameters that many routes share: an optional `q`, and `skip` and `limit` for paging:

{* examples/dependencies-index/main.go region[commons-type,provider] *}

`CommonParameters` is the value that the provider returns. A dependency is identified by this type: a handler asks for a `CommonParameters`, and the framework finds the provider that returns one.

## Register the provider { #register-the-provider }

Register the provider with `fastapi.Provide`. It takes the app, or a router, and the provider function:

{* examples/dependencies-index/main.go region[app] hl[3] *}

A provider that you register on a router is visible to the routes of that router and of the routers included in it. A provider on the app is visible to every route.

## Ask for the dependency { #ask-for-the-dependency }

To use the dependency, add a field of the provider's type to the input struct of a handler, and tag it `depends:""`. Both routes in the example above use this input struct:

{* examples/dependencies-index/main.go region[alias] hl[4] *}

`CommonsDep` is a type alias, so it is the same type as `CommonParameters`. An alias gives the dependency a short name that your routes share. It does not create a second dependency.

The handlers in this example return `any`, which leaves the response schema in the OpenAPI document empty. In your own routes, return a type so that the response is validated and documented.

## Try it { #try-it }

Run the example from the root of the repository:

```sh
go run ./examples/dependencies-index
```

A request without parameters gets the defaults. The provider ran before the handler, and the handler returned what it received:

{* compat/testdata/golden/dependencies-index/001/responses.json case[items] *}

The query parameters of the provider are read from the request, and `/users/` uses the same provider:

{* compat/testdata/golden/dependencies-index/001/responses.json case[users-q-skip-limit] *}

The framework validates the parameters of a provider like those of a handler. An invalid `skip` is a `422` response, and the handler does not run:

{* compat/testdata/golden/dependencies-index/001/responses.json case[skip-string] *}

## The OpenAPI document { #the-openapi-document }

The parameters of a provider are part of the routes that use it. The OpenAPI document lists `q`, `skip`, and `limit` as query parameters of `GET /items/`, and the interactive docs show them:

{* compat/testdata/golden/dependencies-index/001/openapi.json path[$.paths./items/.get.parameters] *}

## Dependencies are matched by type { #matched-by-type }

FastAPI identifies a dependency by the function that you pass to `Depends`. FastAPI Go identifies it by the Go type of the field. Three rules follow from this:

- The type must match exactly. `T` and `*T` are different dependencies, and so are an interface and the type that implements it. If a provider returns `User` and a field asks for `*User`, the app does not start.
- If two dependencies have the same underlying type but a different meaning, give each a named type, such as `type ActiveUser User`.
- Within one request, the result of a provider is shared by every field that asks for the same type. [Sub-dependencies](sub-dependencies.md) shows how to turn this off.

The framework checks the definitions when the app builds, and `Build` reports all the problems together: a type without a provider, a cycle between providers, and a scope that a dependency cannot use. You see these errors when the app starts, before the first request.

## Providers and concurrency { #providers-and-concurrency }

A provider is a plain function. You do not mark it as `async`, and the framework runs the providers of a request one after the other, in the order of the fields. To let independent providers wait for I/O at the same time, see [Concurrency and Goroutines](../../learn/concurrency.md#dependencies-in-order).

## Recap { #recap }

- A provider is a function from an input struct to a value and an `error`. Register it with `fastapi.Provide`.
- A handler, or another provider, asks for the value with a field tagged `depends:""`.
- The type of the field identifies the dependency.
- The parameters of a provider are validated and documented like those of a handler.

The next pages show structs as dependencies, dependencies that depend on others, and dependencies that clean up after the response.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **`Provide` and `depends:""`, not `Depends`.** FastAPI reads `Depends(common_parameters)` in the parameter list. FastAPI Go registers the provider with `fastapi.Provide`, and a field tagged `depends:""` receives the value.
* **A type identifies the dependency.** FastAPI identifies a dependency by its function, so two functions that return a `dict` are two dependencies. FastAPI Go identifies it by the type, so you give each a named type.
* **A type alias replaces the shared `Annotated`.** FastAPI shares `Annotated[dict, Depends(f)]` as an alias. In FastAPI Go, a type alias such as `CommonsDep` gives the same type a second name.
* **Definition errors appear at build time.** A missing provider, a cycle, and a scope violation are reported by `Build`. FastAPI does not detect a cycle, and it recurses without end.
* **No `async` choice.** The providers are plain functions, so there is no `def` or `async def` to choose between.
* **Large integers.** Go's `int` is 64 bits, so a `skip` above 9223372036854775807 is a validation error (`422`).

See also: [Intentional differences](../../compatibility/differences.md).
