# Features

FastAPI Go keeps the workflow of FastAPI: you declare the types, and the framework does the rest. This page lists what the framework does today.

## Typed input and validation { #typed-input-and-validation }

The input is a struct. A tag on each field says where its value comes from and which values are valid:

- `path`, `query`, `header`, `cookie`, `form`, `file`, and `body` take a value from the request.
- `ge`, `le`, `min_length`, `max_length`, `pattern`, and `enum` are constraints. `default` sets a default value, and `required` makes a pointer or `Opt` field required.
- `depends` and `security` take a dependency or a security scheme.

See the [struct tags reference](reference/struct-tags.md) for the full list.

Validation errors use FastAPI's format: a `detail` list whose items have `type`, `loc`, `msg`, `input`, and `ctx`.

## Dependency injection { #dependency-injection }

- Providers are registered with `fastapi.Provide`. A dependency is matched by its exact Go type.
- A struct with `depends:""` fields is a dependency itself.
- A dependency has a scope: `function`, `request`, or `lifespan`.
- A cleanup function runs in the reverse order of creation. Function-scope cleanups run before the response is sent, and request-scope cleanups run after.
- `fastapi.Override` replaces a provider, usually in tests.
- Dependencies resolve one after another by default. `fastapi.Concurrent` lets providers resolve at the same time, and `fastapi.ParallelDependencies` does so for an app, a router, or a route. Both are opt-in.
- `fastapi.ProvideMaxConcurrency` limits how many calls of a provider run at once.

## Requests and responses { #requests-and-responses }

- Form fields and files use the `form` and `file` tags. An uploaded file is a `*fastapi.UploadFile`.
- The response types include `JSONResponse`, `HTMLResponse`, `PlainTextResponse`, `RedirectResponse`, `FileResponse`, `StreamingResponse`, and `EventSourceResponse` for server-sent events.
- `fastapi.BackgroundTasks` runs work after the response has been sent.

## Documentation { #documentation }

- The OpenAPI 3.1 document is generated from the types and served at `/openapi.json`.
- Swagger UI is served at `/docs`, and ReDoc at `/redoc`.
- `fastapi.Title` and `fastapi.Version` set the title and the version of the document.

## Security { #security }

The `security` package has API key, HTTP (Basic, Bearer, Digest), OAuth2, and OpenID Connect schemes. Each scheme is documented in the OpenAPI document.

## App structure and servers { #app-structure-and-servers }

- Routers can be included in an app. Any `http.Handler` can be mounted with `Mount`.
- Middleware is a `func(http.Handler) http.Handler`.
- `uvicorn.Main` serves the app with uvicorn's command-line flags.

## Compatibility { #compatibility }

- The [compatibility matrix](compatibility/matrix.md) lists each page of FastAPI's tutorial, advanced user guide, and how-to, with its status.
- Pages marked as done are checked against the output of FastAPI.
- The intended differences are listed in [Compatibility differences](compatibility/differences.md).

## Go-specific features { #go-specific-features }

- The GraphQL and gRPC chapters describe the planned design. Those packages are not available yet.
- Each request runs in its own goroutine. Dependencies resolve one after another unless you opt in to parallel resolution.

## Performance { #performance }

FastAPI Go has not been compared with FastAPI yet, so this site does not claim a speed-up over FastAPI. In our micro-benchmarks, route lookup allocates no memory. The [benchmarks](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/benchmarks.md) (Japanese) give the environment and the numbers.

## Differences from FastAPI { #differences-from-fastapi }

- **Types, not annotations.** The input and output are Go types, and tags on the fields declare the sources and the rules.
- **Sequential by default.** Dependencies resolve one after another, as in FastAPI. Parallel resolution is an opt-in.
- **Errors are reported together.** The app is checked when it is built, and all the definition errors are returned at once.
- **Not everything is available yet.** GraphQL and gRPC are not available in this version.

See also: [Compatibility differences](compatibility/differences.md).
