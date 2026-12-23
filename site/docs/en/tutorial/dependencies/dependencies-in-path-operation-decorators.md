# Dependencies in path operation decorators

Sometimes a dependency does its work for its side effect, such as a check that stops the request, and the handler does not need its value. This page shows how to add such dependencies to a route with the `fastapi.Dependencies` option, so that the handler does not have to declare them.

## Add dependencies to the route { #add-dependencies-to-the-route }

A dependency that only checks something can be a struct dependency with a `Resolve` method. The framework fills the tagged fields from the request, and then calls `Resolve`. If `Resolve` returns an error, the request stops and the error becomes the response.

These two checks read a header each and answer `400` when the value is wrong:

{* examples/dependencies-in-path-operation-decorators/main.go region[verify-token,verify-key] *}

`fastapi.NewHTTPException` builds the error with a status code and a `detail`. `Resolve` is the method of the `fastapi.ResolveHook` interface.

To run the checks for a route, pass `fastapi.Dependencies` as an option of the registration function. Each `fastapi.Dep[T]()` names one dependency by its type:

{* examples/dependencies-in-path-operation-decorators/main.go region[app] hl[6] *}

/// tip | Placeholders
The fixed strings and the `!=` comparison keep the example short. A real key is read from your configuration and compared with `crypto/subtle.ConstantTimeCompare` (see [Security](../security/index.md#the-schemes-in-the-security-package)).
///

The handler has an empty input struct, because it does not use the dependencies. They run before it, in the order you list them.

/// tip
The same checks also work as `depends:""` fields in the input struct. Use `fastapi.Dependencies` when the handler does not need the values, so that the input struct has no unused fields.
///

## Errors and return values { #errors-and-return-values }

The dependencies in `fastapi.Dependencies` can do everything that other dependencies do:

- **Requirements.** They read parameters with tags. Here, `X-Token` and `X-Key` are header parameters, so they are required, and they are part of the OpenAPI document of the route.
- **Errors.** `Resolve` returns an error to stop the request. An `*HTTPException`, such as the one from `fastapi.NewHTTPException`, answers with its status code. Any other error is a `500`.
- **Values.** The framework drops the value of these dependencies. `VerifyKey` does not return the key, because nothing would use it.

Run the example from the root of the repository:

```sh
go run ./examples/dependencies-in-path-operation-decorators
```

A request that sends no headers fails validation, for both headers:

{* compat/testdata/golden/dependencies-in-path-operation-decorators/006/responses.json case[no-headers] *}

A wrong token is a `400` with the `detail` that `Resolve` chose:

{* compat/testdata/golden/dependencies-in-path-operation-decorators/006/responses.json case[token-invalid] *}

With both headers right, the handler runs:

{* compat/testdata/golden/dependencies-in-path-operation-decorators/006/responses.json case[both-valid] *}

An error that a dependency returns has priority over the validation errors of the other dependencies. In the next request, `X-Token` is missing, which is a validation error, and `X-Key` is wrong. The answer is the `400` of `VerifyKey`, not a `422`:

{* compat/testdata/golden/dependencies-in-path-operation-decorators/006/responses.json case[token-missing-key-invalid] *}

## Dependencies for a group of routes { #dependencies-for-a-group-of-routes }

`fastapi.Dependencies` is not limited to a route. You can pass it to a router, to the inclusion of a router, or to the app, and the dependencies then run for every route below. The next page shows it for the whole app. The page about [bigger applications](../bigger-applications.md) shows routers.

When the options are set at several levels, the dependencies run in this order: the app, the parent router, the inclusion, the router, and the route.

## Recap { #recap }

- Use `fastapi.Dependencies(fastapi.Dep[T]())` to run a dependency for its side effect.
- A check is a struct with tagged fields and a `Resolve(ctx) error` method.
- The value is dropped, errors stop the request, and the parameters are validated and documented.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **An option, not an argument of the decorator.** FastAPI writes `@app.get("/items/", dependencies=[Depends(verify_token)])`. FastAPI Go passes `fastapi.Dependencies(fastapi.Dep[VerifyToken]())` to `fastapi.Get`.
* **A type, not a function.** `Dep[T]` names the dependency by its type. A check is usually a struct with a `Resolve` method, where FastAPI uses a function that raises.
* **Errors are returned.** `Resolve` returns the `HTTPException` instead of raising it, and the value that a FastAPI dependency returns is not available at all.
* **Same order and priority.** The dependencies run in the order app, router, route, as in FastAPI, and a raised error wins over validation errors of the other dependencies.

See also: [Intentional differences](../../compatibility/differences.md).
