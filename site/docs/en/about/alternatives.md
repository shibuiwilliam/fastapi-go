# Alternatives, Inspiration and Comparisons

This page says where FastAPI Go sits among the other Go tools for HTTP APIs, and which projects it learns from. It compares ideas, not features, because a feature list goes out of date quickly.

/// note
The notes on other projects are short and general, and they follow what each project says about itself. Read the documentation of a project for its current features. If you find a mistake, [open an issue](help.md).
///

## What FastAPI Go is for { #what-fastapi-go-is-for }

FastAPI Go starts from a Go type. You declare the input and the output of a route as structs. From those types, the framework reads and validates the request, builds the dependencies, writes the response, and generates the OpenAPI document and the interactive documentation. One declaration drives all of these.

Two more choices set it apart:

- **The behavior follows FastAPI.** A request that FastAPI rejects with a `422` response gets the same status and the same `detail` list from FastAPI Go. The [compatibility chapter](../compatibility/index.md) records where it differs.
- **It stays on `net/http`.** The app is an `http.Handler`. You can mount any other `http.Handler` in it, and you can use any middleware of the form `func(http.Handler) http.Handler`. The [wsgi page](../advanced/wsgi.md) shows how to mount a handler.

If you do not want validation, dependency injection, or generated documentation, a plain router may be a better fit.

## Routers and web frameworks { #routers-and-web-frameworks }

These projects route requests and give you a way to write handlers and middleware. Validation and documentation are your choice.

- [chi](https://github.com/go-chi/chi) is a small router that builds on `net/http` and `context`. It leaves the decoding, the validation, and the documentation to you. Because both are `http.Handler` values, you can mount a chi router inside a FastAPI Go app, and the other way round.
- [Gin](https://github.com/gin-gonic/gin) and [Echo](https://github.com/labstack/echo) are web frameworks with their own context type that handlers receive. They offer binding and validation helpers. FastAPI Go gives the handler a standard `context.Context` and an input struct instead.
- [Fiber](https://github.com/gofiber/fiber) is built on fasthttp, not on `net/http`. Its handlers and middleware do not plug into the `net/http` ecosystem directly. FastAPI Go chooses `net/http` so that existing handlers, middleware, and tools keep working.

Choose one of these when you want the smallest layer over HTTP, or when you already have an application built on it. Choose FastAPI Go when you want the types to drive validation and documentation, with the behavior that FastAPI users expect.

## Frameworks with OpenAPI { #frameworks-with-openapi }

- [Huma](https://github.com/danielgtaylor/huma) describes operations with Go types and generates OpenAPI from them. It works with the router that you choose, through adapters. This is the closest idea to FastAPI Go. The differences are in what comes with the framework and in the goal: FastAPI Go sets out to reproduce the behavior of FastAPI, including the shape of the `422` response, the dependency injection model, and the order in which things run.
- [ogen](https://github.com/ogen-go/ogen) goes the other way. It reads an OpenAPI document and generates server and client code. You write the document first. In FastAPI Go, you write the types first, and the document is the result. The page [Generating SDKs](../advanced/generate-clients.md) shows how to produce a client from the generated document.

## gRPC and REST { #grpc-and-rest }

[gRPC-Gateway](https://github.com/grpc-ecosystem/grpc-gateway) generates a proxy that turns REST and JSON requests into gRPC calls, from annotated protobuf service definitions. FastAPI Go takes a different path. A handler is written once, and the same handler can answer REST, GraphQL, and gRPC requests with the same models, dependencies, and validation. The [gRPC](../grpc/index.md) and [GraphQL](../graphql/index.md) chapters describe this part. Both are experimental in the current version.

## The projects FastAPI Go learns from { #the-projects-fastapi-go-learns-from }

FastAPI Go is a Go implementation of the ideas and the behavior of these projects. It does not copy their code; it ports the behavior, which the tests check against the reference versions. The [License](license.md) page lists the notices.

- **[FastAPI](https://fastapi.tiangolo.com/)** is the model for the programming interface, the OpenAPI output, the security classes, and the error responses. The reference version is 0.168.4.
- **[Starlette](https://github.com/Kludex/starlette)** is the model for requests, responses, routing, middleware, static files, and templates. The reference version is 1.10.x.
- **[Pydantic](https://github.com/pydantic/pydantic)** is the model for validation, the error types and messages, and JSON Schema. The reference version is 2.14.4. FastAPI Go does not use Pydantic or Python. The `schema` package reimplements the behavior in Go.
- **[uvicorn](https://github.com/Kludex/uvicorn)** is the model for the `uvicorn` package: the options, the life cycle, the log format, and the proxy headers. The reference version is 0.54 or later.
- **[Swagger UI](https://github.com/swagger-api/swagger-ui)** and **[ReDoc](https://github.com/Redocly/redoc)** draw the interactive documentation in the browser. FastAPI Go loads them from a CDN by default, as FastAPI does.
- **[graphql-js](https://github.com/graphql/graphql-js)** is the reference for the format of the GraphQL schema output and the error messages.
- **[grpc-go](https://github.com/grpc/grpc-go)** and **[protobuf-go](https://github.com/protocolbuffers/protobuf-go)** are the gRPC and protobuf libraries. The `grpcx` package uses them. The transport that shares the port with your REST routes is written in this project, and its behavior was checked against grpc-go.

## What next { #what-next }

To see how the types, the tags, and the dependencies look, start with the [Quick Start](../quickstart.md). If you know FastAPI, read [Coming from FastAPI](../migration/index.md).
