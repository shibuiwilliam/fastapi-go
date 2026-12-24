# Architecture

This chapter explains how FastAPI Go works inside. Read it before you change the request path, the dependency injection, the validation, or the OpenAPI output. This page gives the goals, the design principles, and the map from FastAPI's layers to the Go packages.

## Goals and non-goals { #goals-and-non-goals }

FastAPI Go re-implements FastAPI, the Starlette toolkit under it, Pydantic, and the uvicorn server in Go. You declare types, and you get validation, dependency injection, OpenAPI 3.1, and the documentation pages. The project keeps the developer experience of FastAPI and uses what Go offers: goroutines, static types and generics, a compile step at startup, and a single binary.

The project aims for three results:

- The same request gives the same status code, JSON (including the 422 body), main headers, and OpenAPI document as FastAPI.
- The framework is fast, and every performance claim is backed by a benchmark. See [Benchmarks](../testing/benchmarks.md).
- The framework feels natural to a Go developer. It works with `net/http`, takes a `context.Context`, returns an `error`, and needs only `go build` and `go test`.

These are not goals:

- Source compatibility with Python code, or interoperation with a Python runtime.
- A copy of the ASGI protocol. In Go, `http.Handler` plays the role of ASGI.
- Pydantic v1 compatibility.
- The deprecated APIs of FastAPI and Starlette, such as `on_event`.
- A copy of Python-specific tricks, such as a threadpool, anyio, or `ContextVar`.

When FastAPI's behavior looks strange, check the reference implementation's source and tests first. Then decide whether to copy it, and record the decision. See [Recording decisions](../adding/decisions.md).

## Design principles { #design-principles }

1. **Match FastAPI's observable behavior, and use a Go-shaped API.** The compatibility priority is the HTTP status, then the response JSON (above all the 422 `detail`), then the headers, then the OpenAPI JSON, then the log format. Names such as `APIRouter` and `HTTPException` stay, as long as they do not break Go conventions.
2. **The type is the single source of truth.** One struct with its tags produces the input extraction and validation, the serialization, the JSON Schema and OpenAPI, the dependency graph, the GraphQL schema, and the protobuf descriptors.
3. **Resolve everything at startup.** `App.Build()` compiles the route table, the dependency graph, the codecs, and the OpenAPI document. The hot path uses the compiled plans and keeps reflection to a minimum. See [Build and Startup](build.md).
4. **Be native to `net/http`.** `*fastapi.App` implements `http.Handler`. You can mount any `http.Handler`, use any `func(http.Handler) http.Handler` middleware, and serve any handler with `uvicorn`.
5. **Be deterministic by default, and make parallelism explicit.** The order of execution, errors, and cleanup is the same as in FastAPI. Goroutines run work in parallel where the benefit is clear, either on request or automatically. See [Concurrency](concurrency.md).
6. **Keep dependencies minimal.** The core uses only the standard library. See [Dependency policy](../dependency-policy.md).
7. **Return errors as values.** Handlers and providers return an `error`. A panic during a request is recovered by the outermost layer and becomes a 500. The code panics only for a programming error that is found locally at registration, such as a malformed tag. A definition error that spans the app, such as a missing provider, a cycle, or a scope violation, is returned by `Build()`.

## Layer mapping { #layer-mapping }

FastAPI is built on Starlette and Pydantic, and it runs on an ASGI server. FastAPI Go keeps the same layers, but `net/http` replaces ASGI and takes over much of what Starlette does.

```mermaid
flowchart LR
    subgraph Python
        PU["uvicorn (ASGI server)"]
        PA["ASGI (scope, receive, send)"]
        PS["Starlette (toolkit)"]
        PP["Pydantic"]
        PF["FastAPI"]
    end
    subgraph Go
        GU["uvicorn/"]
        GA["net/http: http.Handler"]
        GS["core, internal/routing, middleware/, staticfiles/, templating/"]
        GP["schema/"]
        GF["core, openapi/, security/, fastapitest/"]
    end
    PU --> GU
    PA --> GA
    PS --> GS
    PP --> GP
    PF --> GF
```

| Layer | Go package | What it holds |
|---|---|---|
| Server | `uvicorn/` | A server built on `net/http.Server`, the command-line flags, and the process supervisor |
| Protocol | `net/http` | `http.Handler`, `ResponseWriter`, `Hijacker`, and `context` |
| Toolkit | `core` and its sub-packages, `internal/routing`, `middleware/`, `staticfiles/`, `templating/` | Request and WebSocket, responses, data structures, routing, middleware |
| Validation | `schema/` | Validation, type conversion, serialization, and JSON Schema |
| Framework | `core` and its sub-packages, `openapi/`, `security/`, `fastapitest/` | The app, the router, dependency injection, exceptions, OpenAPI, security schemes, the test client |
| Extensions | `graphql/`, `grpcx/`, `telemetry/`, `settings/`, `cmd/fastapi-go/` | GraphQL, gRPC, OpenTelemetry, settings, and the command-line tool |

Every public name is available from the root package `fastapi`. The root package is a facade that plays the part of FastAPI's `fastapi/__init__.py`, and a generator writes it. The implementation lives in `core` and its sub-packages and in `internal/`. Users and the packages outside `core` import only the root package. [Repository layout](../repository-layout.md) shows the layers and the rule for where new code goes.

## Python to Go { #python-to-go }

The table that maps each FastAPI, Starlette, Pydantic, and uvicorn concept to its Go counterpart is on the user-facing page [Python to Go](../../learn/python-to-go.md). It lists, for example, how a `yield` dependency becomes a cleanup and how `dependency_overrides` becomes `Override`. Read it first if you know FastAPI's code better than Go's.

## Read next { #read-next }

- [Request flow](request-flow.md): the middleware stack, routing, and what happens inside a route.
- [Build and startup](build.md): what `Build()` compiles, when it runs, and how it reports errors.
- [Dependency injection internals](dependency-injection.md): the compiled graph, the solver, cleanup, and parallel resolution.
- [Schema and validation](schema-and-validation.md): the `schema` package, the error messages, and the JSON decoder.
- [OpenAPI generation](openapi.md): how the document is built and how it matches FastAPI's output.
- [Concurrency](concurrency.md): the goroutines of the framework and the rules for adding one.

## Where the rules live { #where-the-rules-live }

- [Goals, layers, and goroutine policy](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/architecture.md) (Japanese).
- [Design principles and the compatibility policy](https://github.com/shibuiwilliam/fastapi-go/blob/main/CLAUDE.md) (Japanese).
- [Public API design](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/api.md) (Japanese).
- [Package layers and where new code goes](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/layout.md) (Japanese).
