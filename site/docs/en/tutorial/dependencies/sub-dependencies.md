# Sub-dependencies

A provider can ask for other dependencies in its own input struct. This page builds a chain of two providers, shows how the framework orders them, and shows how to run the same provider more than once in a request.

## The first provider { #the-first-provider }

This provider reads an optional query parameter `q` and returns it. The value has its own named type, `Query`, because the type identifies the dependency. An empty `Query` stands for "no query":

{* examples/dependencies-sub-dependencies/main.go region[query-type,query-extractor] *}

## The second provider { #the-second-provider }

The second provider needs the query. It asks for it with a `depends:""` field, exactly as a handler does. It also reads a cookie, `last_query`, of its own. When the query is empty, it returns the cookie:

{* examples/dependencies-sub-dependencies/main.go region[cookie-type,cookie-extractor] hl[3,4] *}

The input struct of a provider has the same rules as the input struct of a handler. Here it mixes a sub-dependency and a cookie parameter.

## Use the dependency { #use-the-dependency }

Register both providers, and ask for the second one in the handler. The handler does not mention the first provider, because the framework reads the chain from the types:

{* examples/dependencies-sub-dependencies/main.go region[app] hl[3,4,6] *}

The framework resolves the chain in this order:

1. The handler needs a `QueryOrCookie`, and the provider of that type needs a `Query`. The framework starts with the provider of `Query`, which reads `q`.
2. It validates the cookie parameter of the second provider.
3. It runs the second provider with the `Query`.
4. It runs the handler with the result.

The fields of an input struct resolve in the order you declare them, and a provider's sub-dependencies resolve before its own parameters are validated. If several parameters in the chain are invalid, the `422` response lists the errors of the deepest dependency first.

Run the example from the root of the repository:

```sh
go run ./examples/dependencies-sub-dependencies
```

When the request has a query, the query wins over the cookie:

{* compat/testdata/golden/dependencies-sub-dependencies/005/responses.json case[q-wins-over-cookie] *}

Without a query, the second provider returns the cookie:

{* compat/testdata/golden/dependencies-sub-dependencies/005/responses.json case[cookie-only] *}

With neither, the value is `null`:

{* compat/testdata/golden/dependencies-sub-dependencies/005/responses.json case[nothing] show[response] *}

## Use the same dependency more than once { #use-the-same-dependency-more-than-once }

Several fields can ask for the same type, in one handler or in different providers of the chain. The provider runs once in a request, and the framework hands the same value to every field. This is the cache of the request.

To run the provider again, tag the field with `nocache`. The example below uses a database session, which is a provider with a cleanup. [Dependencies with yield](dependencies-with-yield.md) explains the cleanup. Here, only the events matter: `db:open` is recorded each time the provider runs, and `send` marks the moment the response is sent.

{* examples/dependencies-with-yield/events.go region[twice,twice-nocache] hl[14] *}

With the cache, the two fields share one session. The log shows one `db:open`:

{* compat/testdata/golden/dependencies-with-yield/007-db/responses.json case[twice-cached,twice-cached-log] show[response] *}

With `nocache`, the second field gets its own session. The log shows two `db:open` events:

{* compat/testdata/golden/dependencies-with-yield/007-db/responses.json case[twice-nocache,twice-nocache-log] show[response] *}

For a dependency that you list in `fastapi.Dependencies`, pass `fastapi.UseCache(false)` to `fastapi.Dep`. The next pages show `fastapi.Dependencies`.

## Recap { #recap }

- A provider asks for sub-dependencies with `depends:""` fields in its input struct. It can also read query parameters, headers, cookies, and the body.
- The framework builds the chain from the types, and it reports a missing provider or a cycle when the app builds.
- A provider runs once per request for the same type. Tag a field `depends:"nocache"` to run it again.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **A field, not a parameter default.** FastAPI declares a sub-dependency as `q: Annotated[str, Depends(query_extractor)]`. FastAPI Go declares it as a field of the provider's type, tagged `depends:""`.
* **`nocache`, not `use_cache=False`.** The tag `depends:"nocache"` takes the place of `Depends(f, use_cache=False)`. The value is stored only if the cache has no value for the type yet, as in FastAPI.
* **A named type for the value.** The result of a provider has a type that identifies it. The example uses `Query` where the Python function returns a plain `str | None`.
* **Errors are reported at build time.** A cycle or a missing provider stops the app at startup.

See also: [Intentional differences](../../compatibility/differences.md).
