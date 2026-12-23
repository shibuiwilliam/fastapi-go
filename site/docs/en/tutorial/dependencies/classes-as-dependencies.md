# Classes as Dependencies

In the previous example, a provider function built a `CommonParameters` struct, and the handler received it. This page shows a shorter way for dependencies that only read parameters: a struct whose fields have tags is a dependency by itself, with no provider function and no registration.

## What makes a dependency { #what-makes-a-dependency }

The framework resolves the type of a `depends:""` field in this order:

1. A replacement that you set with `fastapi.Override`, which is meant for tests.
2. A provider that you registered with `fastapi.Provide`, on the innermost router of the route first, then on the routers around it, then on the app.
3. The type itself, when it is a **struct dependency**: a struct with tagged fields, or a struct that implements a hook such as `fastapi.ResolveHook` or `fastapi.CleanupHook`.

If none of these applies, `Build` reports that the type has no provider.

Go has no classes, so a struct plays the part of the class in FastAPI. Its tagged fields are what `__init__` parameters are in Python: the framework reads each one from the request and fills the struct.

## A struct as a dependency { #a-struct-as-a-dependency }

This page uses a list of items to page through:

{* examples/dependencies-classes-as-dependencies/main.go region[data] *}

`CommonQueryParams` has the same three parameters as the provider of the previous page. Its fields carry the tags that say where each value comes from, and there is no provider function:

{* examples/dependencies-classes-as-dependencies/main.go region[class] *}

## Use it { #use-it }

Add a field of the struct's type to the input struct of the handler, and tag it `depends:""`. The framework reads the query parameters, validates them, and passes the filled struct:

{* examples/dependencies-classes-as-dependencies/main.go region[app] hl[4] *}

You do not call `fastapi.Provide` for the struct. The handler builds its answer from the struct:

- `q` appears in the response only when it is not empty, then `items`. The response type of the example, `response`, has an `omitempty` tag on `q`:

  {* examples/dependencies-classes-as-dependencies/main.go region[response] *}

- The slice `fakeItemsDB[skip : skip+limit]` is written with a helper, `pySlice`, which clamps the indexes and handles negative numbers, so an out-of-range page is an empty list, never an error. A Go slice expression would panic for these values.

Run the example from the root of the repository:

```sh
go run ./examples/dependencies-classes-as-dependencies
```

Without parameters, you get all the items:

{* compat/testdata/golden/dependencies-classes-as-dependencies/002/responses.json case[items] *}

With `q`, `skip`, and `limit`, the struct is filled from the query string:

{* compat/testdata/golden/dependencies-classes-as-dependencies/002/responses.json case[items-q-skip-limit] *}

The parameters of a struct dependency are validated like those of a handler:

{* compat/testdata/golden/dependencies-classes-as-dependencies/002/responses.json case[skip-string] *}

## State the type once { #state-the-type-once }

FastAPI has several spellings for a class dependency: `Depends(CommonQueryParams)`, `Annotated[CommonQueryParams, Depends(CommonQueryParams)]`, and the shortcut `Depends()`. They exist because Python needs the class twice, once as the annotation for the editor and once as the dependency for the framework.

In FastAPI Go, the type of the field is the dependency. You write it once, and your editor sees the same type as the framework. The three FastAPI variants of this page are one app in the example.

## Struct dependency or provider function { #struct-dependency-or-provider-function }

Both forms work, and you can mix them:

- Use a **struct dependency** when the value is only its parameters: paging, filters, or a few headers.
- Use a **provider function** when you compute the value, return a type other than the input, or open a resource.

A struct dependency can run code after its fields are filled. Implement the `Resolve(ctx context.Context) error` method, which is the `fastapi.ResolveHook` interface. If it returns an error, the request stops, as when a provider returns an error. [The next pages](dependencies-in-path-operation-decorators.md) use this to check a header.

## Recap { #recap }

- A struct with tagged fields is a dependency, and you do not register it.
- A `depends:""` field of that type receives the filled struct.
- The type of the field is the only place where you name the dependency.
- Implement `Resolve` to run code after the fields are filled.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **Struct, not class.** FastAPI uses a class whose `__init__` parameters are the dependency's parameters. FastAPI Go uses a struct whose tagged fields are the parameters.
* **One spelling.** FastAPI offers `Depends(Class)`, `Annotated[...]`, and `Depends()`. FastAPI Go has the `depends:""` tag on a field of the struct type.
* **Code after the fields.** The body of `__init__` becomes a `Resolve(ctx) error` method on the struct. It returns an `error` instead of raising.
* **Python slices.** FastAPI's `fake_items_db[skip : skip + limit]` never fails. A Go slice expression can panic, so the example uses a small helper with Python's rules.

See also: [Intentional differences](../../compatibility/differences.md).
