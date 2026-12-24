# Features

FastAPI Go keeps the workflow of FastAPI: you declare the types, and the framework does the rest. This page lists what the framework does.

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
- Middleware is a `func(http.Handler) http.Handler`. The `middleware` package has the standard ones, such as CORS. See [Middleware](tutorial/middleware.md).
- WebSockets, static files, and templates are supported. See [WebSockets](advanced/websockets.md), [Static Files](tutorial/static-files.md), and [Templates](advanced/templates.md).
- `uvicorn.Main` serves the app with uvicorn's command-line flags, including `--workers`, HTTPS, and `--reload`. See [Server settings](deployment/server-settings.md).
- The test client, `fastapitest`, calls the app without a network. See [Testing](tutorial/testing.md).

## Command-line tool { #command-line-tool }

The `fastapi-go` command is a convenience for development. It does not change how your app runs.

- `fastapi-go dev` builds the program, runs it with debug mode on, and rebuilds and restarts it when a Go file changes. `fastapi-go run` runs it the way a server does.
- `fastapi-go openapi`, `sdl`, and `proto` write the OpenAPI document, the GraphQL schema, and the `.proto` files without starting a server.
- `fastapi-go vet` checks struct tags and path parameters in your source, and `fastapi-go new` creates a project.

See [FastAPI Go CLI](cli/index.md). The command is installed with `go install`, as [Installation](install.md#the-command-line-tools) explains.

## Compatibility { #compatibility }

- The [compatibility matrix](compatibility/matrix.md) lists each page of FastAPI's tutorial, advanced user guide, and how-to, with its status. Every page has one.
- Pages that are marked as compatible are checked against the output of FastAPI: the status code, the JSON, the important headers, and the OpenAPI document.
- The intended differences are listed in [Compatibility differences](compatibility/differences.md).

## GraphQL, gRPC, and telemetry { #graphql-grpc-and-telemetry }

Three packages go beyond FastAPI. They are on the experimental track: they work, and their API can change in any minor version. The [release notes](release-notes.md) say what the two tracks promise.

- **GraphQL** (`graphql`). You build the schema from Go types, and the resolvers have the same shape as REST handlers, with the same dependencies and validation. It serves queries, mutations, and subscriptions, GraphiQL, and the schema in SDL. See [GraphQL](graphql/index.md).
- **gRPC** (`grpcx`). A service is served on the same port as the REST routes. You can register a service that `protoc` generated, or declare it with Go structs and let FastAPI Go generate the descriptors. gRPC-Web, reflection, and the health service are included. See [gRPC](grpc/index.md).
- **OpenTelemetry** (`telemetry`). An app records traces, metrics, and logs for each request. An app that does not use it pays nothing for it. See [OpenTelemetry](advanced/opentelemetry.md).

## Go-specific features { #go-specific-features }

- Each request runs in its own goroutine, so a handler is a plain function. See [Concurrency and Goroutines](learn/concurrency.md).
- The core uses only the Go standard library, and an app builds into a single binary.
- The app is checked when it is built, and all the definition errors are reported at once.

## Performance { #performance }

The project has compared FastAPI Go with FastAPI and uvicorn. On one core, FastAPI Go served more requests per second in every scenario that was measured, and the difference depends on the scenario. This site does not state a fixed speed-up, because the runs were done on a shared macOS machine and not on a quiet Linux machine. The [benchmarks](about/benchmarks.md) page has the set-up, the numbers, the noise, and what is not measured.

## Differences from FastAPI { #differences-from-fastapi }

- **Types, not annotations.** The input and output are Go types, and tags on the fields declare the sources and the rules.
- **Sequential by default.** Dependencies resolve one after another, as in FastAPI. Parallel resolution is an opt-in.
- **Errors are reported together.** The app is checked when it is built, and all the definition errors are returned at once.
- **Experimental extensions.** GraphQL, gRPC, and telemetry are in the experimental track, so their API can change in a minor version.

See also: [Compatibility differences](compatibility/differences.md).
