# Advanced Dependencies

This page shows two patterns that the [dependencies tutorial](../tutorial/dependencies/index.md) does not cover: a dependency that takes a fixed argument, and a dependency with cleanup that feeds a streamed response.

## A parameterized dependency { #a-parameterized-dependency }

Sometimes a dependency needs a value that is fixed when you set up the app, not a value from the request. For example, a check that looks for a given word in a query parameter, where the word is chosen when you register the check.

In Python you make an instance of a class and add `__call__`. In Go, a provider is a function, so a function that returns the provider does the same job. It captures the fixed value in a closure:

{* examples/advanced-dependencies/main.go region[checker,new-checker] *}

`newChecker("bar")` returns a provider. The provider's input struct `checkerIn` declares the request parameters, as for any provider. The word `bar` belongs to the closure, so it does not appear in the OpenAPI document.

The provider returns `FixedContentIncluded`, a named type. A dependency is identified by its type, and `bool` would collide with every other provider of `bool`. A named type gives this dependency its own key:

{* examples/advanced-dependencies/main.go region[included] *}

Register the provider with `fastapi.Provide`, and ask for it in a handler with a `depends:""` field of the named type:

{* examples/advanced-dependencies/main.go region[app] hl[3,5] *}

Run it from the root of the repository:

```sh
go run ./examples/advanced-dependencies
```

The query parameter `q` comes from the provider's input struct, so it is documented as a parameter of the route. A request without `q` answers `false`:

{* compat/testdata/golden/dependencies-advanced/011/responses.json case[no-q] *}

When `q` contains the word, the answer is `true`:

{* compat/testdata/golden/dependencies-advanced/011/responses.json case[q-match] *}

The test is case sensitive, and an empty `q` counts as no query:

{* compat/testdata/golden/dependencies-advanced/011/responses.json case[q-case-sensitive,q-empty] *}

The OpenAPI document lists `q` as an optional query parameter of the route, with the default `""`:

{* compat/testdata/golden/dependencies-advanced/011/openapi.json path[$.paths./query-checker/.get.parameters] *}

/// tip
To use the same logic with two different words, register two providers with two named types, for example `ContainsBar` and `ContainsFoo`, each built by `newChecker`. One type is one dependency.
///

## Cleanup and streamed responses { #cleanup-and-streamed-responses }

A provider can return a cleanup function, which is the counterpart of `yield` in Python. The [dependencies with cleanup](../tutorial/dependencies/dependencies-with-yield.md) tutorial explains the details. This section looks at one case: a response whose body is streamed.

A cleanup in `request` scope, which is the default, runs after the response has been sent. That includes the whole streamed body. The resource that the dependency holds therefore stays open while the stream is sent. This is what you want when the stream reads from the resource. It is wasteful when the dependency is only a check before the stream starts, because it keeps a database connection busy for as long as the client takes to read.

The app of this section has a provider with cleanup for a session, a dependency that checks the user and reads the session, and a streaming route. The example's `Session` is a stand-in that records when it is opened, read, and closed, so that the tests can check the order. The route reads the query and streams its characters one by one:

{* examples/advanced-dependencies/sessions.go region[streaming-app] hl[10,30] *}

The check is a struct dependency with a `Resolve` method. The method runs after the fields of the struct are resolved. It answers `403` for an unknown user:

{* examples/advanced-dependencies/sessions.go region[get-user] *}

The route lists the check with `fastapi.Dependencies`, because the handler does not use its value. The session stays open until the response is complete, so the log records `session:close` after the last chunk:

{* compat/testdata/golden/dependencies-advanced/013/responses.json case[generate,generate-log] *}

When the user is unknown, the error is answered at once and the cleanup runs before the response is sent:

{* compat/testdata/golden/dependencies-advanced/013/responses.json case[not-authorized,not-authorized-log] *}

### Close the resource early { #close-the-resource-early }

When the dependency needs the session only for the check, close the session yourself as soon as the check is done. The cleanup function can run again afterwards, so the session ignores a second `Close`. This is how the example's `Close` works:

{* examples/advanced-dependencies/sessions.go region[get-user-early-close] hl[11] *}

Now the session is closed before the handler runs, and the stream does not hold it:

{* compat/testdata/golden/dependencies-advanced/014/responses.json case[generate,generate-log] *}

/// warning | The cleanup must be safe to call twice
If you close a resource inside the dependency and also in the cleanup, closing must be idempotent. Some resources report an error for a second close. For example, a second `Rollback` of a `sql.Tx` returns `sql.ErrTxDone`, so ignore the error that means "already closed".
///

An alternative that needs no manual close is `scope=function`: tag the field with `depends:"scope=function"`, and the framework runs the cleanup when the handler returns, before the response is sent. See [When the cleanup runs](../tutorial/dependencies/dependencies-with-yield.md#when-the-cleanup-runs). Use it only when the response body does not read from the dependency.

## Recap { #recap }

- A dependency with a fixed argument is a function that returns a provider. The closure holds the argument.
- Give each dependency its own named type, because the type is the identity of a dependency.
- A request-scoped cleanup runs after a streamed body has been sent, so a resource stays open for the whole response.
- To free a resource before the stream starts, close it in the dependency (and make the cleanup safe to repeat), or use `scope=function` when the body does not read from it.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **A closure, not a callable instance.** FastAPI uses a class with `__init__` and `__call__` and passes an instance to `Depends`. FastAPI Go uses a function that returns a provider, and registers the provider with `fastapi.Provide`.
* **A named type for the result.** FastAPI shows the dependency with an `Annotated[bool, Depends(checker)]` alias. FastAPI Go declares a named type, such as `FixedContentIncluded`, and a `depends:""` field of that type.
* **Cleanup order is the same.** The session is closed after the streamed body in both. The golden files for `013` and `014` come from FastAPI 0.168.4 and match.

See also: [Intentional differences](../compatibility/differences.md).
