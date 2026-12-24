# History, Design and Future

This page tells why FastAPI Go exists, which principles shape its design, and what is not finished. Read it when you want to understand the reasons behind the framework, not only how to use it.

## Why the project exists { #why-the-project-exists }

[FastAPI](https://fastapi.tiangolo.com/) gives a developer a short path from a type declaration to a working API: validation, dependency injection, an OpenAPI document, and interactive documentation, all from the types. FastAPI Go aims to keep that workflow and to use what Go is good at. These are real parallelism with goroutines, static types and generics, a check of the whole application when it starts, and a single binary.

The project is a Go reimplementation of FastAPI and of the layers under it. The table shows which Go package takes the role of each Python layer.

| Python layer | In FastAPI Go |
|---|---|
| uvicorn (the server) | the `uvicorn` package, built on `net/http` |
| ASGI (the interface between server and app) | `http.Handler` from `net/http` |
| Starlette (requests, responses, routing, middleware, static files, templates) | the root package, `middleware`, `staticfiles`, and `templating` |
| Pydantic (validation and JSON Schema) | the `schema` package |
| FastAPI (the framework) | the root package, `openapi`, `security`, and `fastapitest` |

The root package `fastapi` provides the names of the framework itself. The packages under `core/` are implementation packages that the root package re-exports, and they do not carry a compatibility promise. Import the root package, not `core/`.

The project has three measures of success:

1. The code of the pages of the FastAPI tutorial and the advanced guide can be written in FastAPI Go. For the same request, the status code, the JSON (including the `422` response), the main headers, and the OpenAPI document match.
2. The project aims at much better throughput and latency than FastAPI with uvicorn. [Benchmarks](benchmarks.md) shows what has been measured so far, and how reliable it is.
3. A Go developer finds it natural: it works with `net/http`, takes a `context.Context`, returns an `error`, and needs only `go build` and `go test`.

### What it does not try to be { #what-it-does-not-try-to-be }

- It is not source-compatible with Python code, and it does not run Python.
- It does not reproduce the ASGI protocol. In Go, `http.Handler` takes the place of ASGI.
- It does not support Pydantic v1.
- It does not reproduce the deprecated parts of FastAPI and Starlette, such as `on_event`, `example=`, `regex=`, `ORJSONResponse`, and `routes=`.
- It does not imitate tricks that exist because of Python, such as the thread pool, anyio, and the context-variable tricks.

## Design principles { #design-principles }

These principles decide most of the questions that come up in the design.

1. **Observable behavior follows FastAPI. The shape of the API follows Go.** The order of importance is the HTTP status, the response JSON (above all the `422` body), the headers, the OpenAPI document, and then the log format. The code uses Go conventions, and keeps the names of FastAPI, such as `APIRouter`, `HTTPException`, and `BackgroundTasks`, where they do not clash with Go.
2. **The type is the single source of truth.** One struct with its tags gives the extraction and validation of input, the serialization of output, the JSON Schema and OpenAPI, the dependency graph, the GraphQL schema, and the protobuf descriptors.
3. **Everything is resolved at start-up.** `App.Build()` compiles the route table, the dependency graph, the codecs, and the OpenAPI document. It runs automatically on the first request, in `uvicorn.Run`, in the test client, and when you export the OpenAPI document. Mistakes in the definitions are reported together, before any request arrives. The request path uses compiled plans and as little reflection as possible.
4. **It is native to `net/http`.** The app is an `http.Handler`. You can mount any `http.Handler`, use any `func(http.Handler) http.Handler` as middleware, and serve with any server.
5. **The default is deterministic. Parallelism is explicit.** The order of execution, of errors, and of clean-up is the same as in FastAPI. You turn on concurrent work, such as parallel dependency resolution, on purpose.
6. **Dependencies are few.** The core packages use only the standard library. The extension packages bring their own dependencies. The [dependency policy](../contributing/dependency-policy.md) lists them.
7. **Errors are values.** Handlers and providers return an `error`. A panic while a request runs is recovered at the outermost layer and becomes a `500` response. A panic is used only for a mistake in a definition that is found when you register it, as `regexp.MustCompile` does.

### How a request flows { #how-a-request-flows }

The layers, from the outside to the inside, are the server, the error layer that turns a panic into a `500`, your middleware, the exception layer, the router, and the route. The route reads the body, resolves the dependencies, calls your handler, serializes the result, and runs the clean-up. The [architecture pages](../contributing/architecture/index.md) for contributors describe each layer.

## Where to read more { #where-to-read-more }

The design documents of the repository are written in Japanese. They describe the public API, the architecture, the layout of the code, and the design of the extensions. The index is [the design documents](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/README.md) (Japanese). The reasons for the differences from FastAPI are in the [compatibility record](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/compat.md) (Japanese), and the summary for readers is [Intentional Differences](../compatibility/differences.md).

## The future { #the-future }

FastAPI Go is under development, and the first release is in preparation. What is open today:

- **Stability.** Until version 1.0, a minor version, such as 0.2, can break the Go API. A patch version does not. Breaking changes are listed with a migration note in the [release notes](../release-notes.md). The root package, the packages that mirror FastAPI, Starlette, and uvicorn, the struct tags, and the `fastapi-go` command are the stable track. `graphql`, `grpcx`, `telemetry`, and the parts of `schema` that are marked as unstable are the experimental track, and they can change in any minor version.
- **Version 1.0.** The rough condition is that the experimental packages have settled, and that two minor versions in a row have made no breaking change to the root package.
- **Performance.** The comparison with FastAPI has been run on a shared macOS machine. A new run on a quiet Linux machine, with a stronger load generator, is still to do. Until then the project does not state a fixed speed-up.
- **Following the references.** The project follows specific versions of FastAPI, Starlette, uvicorn, and Pydantic. Moving to newer versions is done in a minor release, with the changes recorded.
- **Translations.** The documentation is in English first. The Japanese pages follow. See [Translations](../contributing/translations.md) if you want to help.

The plan and the roadmap that the maintainers use are in the repository. The text is in Japanese: [project plan](https://github.com/shibuiwilliam/fastapi-go/blob/main/PLAN.md) (Japanese). To propose a change, read the [contributing guide](../contributing/index.md).
