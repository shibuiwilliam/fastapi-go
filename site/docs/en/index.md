# FastAPI Go

FastAPI Go is a web framework for Go that follows the design of [FastAPI](https://fastapi.tiangolo.com/). You declare the input and output of each route as Go types. The framework validates the requests, injects the dependencies, and generates an OpenAPI 3.1 document and its interactive pages from those types.

FastAPI Go is under development. Until v1.0, the API can change. Read the [release notes](release-notes.md) for each change.

## A small API { #a-small-api }

The types declare the response models, and the handlers read the path and the query parameters.

{* examples/quickstart/main.go region[types,handlers] *}

The routes are registered with `fastapi.Get`, and the server is started with `uvicorn.Main`. The [Quick Start](quickstart.md) shows the whole file and how to run it.

## What the framework does { #what-the-framework-does }

- **Validation.** Each field of the input struct says where its value comes from, such as `path`, `query`, or `body`, and which values are valid. An invalid request gets a `422` response with the same `detail` list that FastAPI returns.
- **Documentation.** The OpenAPI 3.1 document is generated from the types. It is served at `/openapi.json`, with Swagger UI at `/docs` and ReDoc at `/redoc`.
- **Dependency injection.** Providers are registered with `fastapi.Provide`, and a dependency is matched by its Go type. A dependency can have a cleanup function.
- **Server.** The `uvicorn` package serves the app. It accepts uvicorn's command-line options and `UVICORN_*` environment variables, except `--reload`, which is not available yet.
- **Standard library.** The core uses only the Go standard library. An app is an `http.Handler`.

## Next steps { #next-steps }

- [Features](features.md) lists what FastAPI Go supports today.
- [Installation](install.md) explains the Go version and the module.
- [Quick Start](quickstart.md) builds the first API step by step.
- [Learn](learn/index.md) explains the Go you need beyond what you know from FastAPI.

## Differences from FastAPI { #differences-from-fastapi }

- **Registration functions, not decorators.** Instead of a decorator, you register a route with a function, such as `fastapi.Get(app, "/", readRoot)`.
- **Types, not annotations.** The input and output are Go types. Tags on the fields replace the parameter defaults and validators of FastAPI.
- **Errors are values.** A handler returns an `error`, and the framework turns it into a response.
- **No `async def`.** Every request runs in its own goroutine, so a handler is a plain function. [Concurrency](learn/concurrency.md) explains the rest.
- **One binary.** The core uses only the Go standard library, so `go build` produces a single binary with no separate server or virtual environment.
- **Speed.** FastAPI Go has not been compared with FastAPI yet, so this site makes no speed claim against FastAPI. The [benchmarks](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/benchmarks.md) (Japanese) are our own micro-benchmarks.

See also: [Compatibility differences](compatibility/differences.md).
