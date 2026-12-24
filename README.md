# FastAPI Go

FastAPI Go is a web framework for Go that follows the design of [FastAPI](https://fastapi.tiangolo.com/). You declare the input and output of each route as Go types, and the framework validates the requests, injects the dependencies, and generates an OpenAPI 3.1 document with Swagger UI and ReDoc from those types.

[![Go Reference](https://pkg.go.dev/badge/github.com/shibuiwilliam/fastapi-go.svg)](https://pkg.go.dev/github.com/shibuiwilliam/fastapi-go)
[![CI](https://github.com/shibuiwilliam/fastapi-go/actions/workflows/ci.yml/badge.svg)](https://github.com/shibuiwilliam/fastapi-go/actions/workflows/ci.yml)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)

> **Status.** FastAPI Go is under development. Until v1.0 the API can change in a minor version, and every change is listed in the [changelog](CHANGELOG.md). The root package and the packages that mirror FastAPI, Starlette, and uvicorn are the stable track. `graphql`, `grpcx`, and `telemetry` are the experimental track and can change in any minor version.

## Features

- **Typed input and validation.** A struct declares where each value comes from (`path`, `query`, `header`, `cookie`, `form`, `file`, `body`) and which values are valid. An invalid request gets a `422` response with the same `detail` list that FastAPI returns.
- **OpenAPI 3.1 and interactive documentation.** The document is generated from the types at start-up. Swagger UI is served at `/docs`, and ReDoc at `/redoc`.
- **Dependency injection.** Providers are matched by Go type, have scopes, and can have cleanup functions. Parallel resolution is opt-in.
- **Security.** API key, HTTP (Basic, Bearer, Digest), OAuth2, and OpenID Connect schemes, documented in the OpenAPI document.
- **A uvicorn-style server.** The `uvicorn` package serves any `http.Handler` with uvicorn's command-line flags and `UVICORN_*` environment variables.
- **GraphQL and gRPC (experimental).** They use the same models, dependencies, and validation as the REST routes.
- **Standard library only in the core.** An app is an `http.Handler`, and `go build` produces a single binary.

## Requirements

Go 1.25 or later.

## Quick start

Create a module and add FastAPI Go:

```sh
mkdir hello
cd hello
go mod init example.com/hello
go get github.com/shibuiwilliam/fastapi-go
```

The `go get` command works after the repository is public and tagged. If `go run .` later reports a missing `go.sum` entry, run `go mod tidy`.

The [Quick Start](https://shibuiwilliam.github.io/fastapi-go/quickstart/) has the complete `main.go`. These are its main parts. The types are the response models, and each handler is a function from an input struct to an output and an error:

<!-- docsmacro:begin {* examples/quickstart/main.go region[types,handlers] *} -->
```go
// Greeting is the response of "/". The type is the response model: it decides
// the JSON and the OpenAPI schema.
type Greeting struct {
	Hello string `json:"Hello"`
}

// Item is the response of "/items/{item_id}". A pointer is a value that can be
// null: q is null when the client sends no q.
type Item struct {
	ItemID int     `json:"item_id"`
	Q      *string `json:"q"`
}
// ...
// readRoot answers "/". A handler is a function from the input to the output
// and an error. This one needs no input.
func readRoot(ctx context.Context, _ struct{}) (Greeting, error) {
	return Greeting{Hello: "World"}, nil
}

// readItem answers "/items/{item_id}". The input is a struct: the fields and
// their tags say where each value comes from. item_id is in the path and must
// be an int; q is a query parameter that may be missing.
func readItem(ctx context.Context, in struct {
	ItemID int     `path:"item_id"`
	Q      *string `query:"q"`
}) (Item, error) {
	return Item{ItemID: in.ItemID, Q: in.Q}, nil
}
```
<!-- docsmacro:end -->

Register the handlers with `fastapi.Get` in an app built by `fastapi.New()`, and serve the app with `uvicorn.Main`, which accepts uvicorn's command-line flags:

<!-- docsmacro:begin {* examples/quickstart/main.go region[routes,main] *} -->
```go
fastapi.Get(app, "/", readRoot)
fastapi.Get(app, "/items/{item_id}", readItem)
// ...
func main() {
	uvicorn.Main(newApp())
}
```
<!-- docsmacro:end -->

With the complete file saved as `main.go`, run it and send a request:

```sh
go run .
curl 'http://127.0.0.1:8000/items/5?q=somequery'
```

The response is `{"item_id":5,"q":"somequery"}`. A request for `/items/foo` gets a `422` response, because `item_id` must be an integer. Open `http://127.0.0.1:8000/docs` for the interactive documentation that FastAPI Go builds from the types.

## Documentation

The documentation is at <https://shibuiwilliam.github.io/fastapi-go/>.

- [Quick Start](https://shibuiwilliam.github.io/fastapi-go/quickstart/) builds the first API step by step.
- [Features](https://shibuiwilliam.github.io/fastapi-go/features/) lists what the framework supports.
- [Compatibility](https://shibuiwilliam.github.io/fastapi-go/compatibility/) lists each FastAPI documentation page with its status, and the intended differences.
- [Release notes](https://shibuiwilliam.github.io/fastapi-go/release-notes/) shows the changes of each version.
- The API reference is on [pkg.go.dev](https://pkg.go.dev/github.com/shibuiwilliam/fastapi-go).

## Compatibility with FastAPI

FastAPI Go aims to give the same observable behavior as FastAPI 0.168.4, with Starlette 1.10, uvicorn 0.54, and Pydantic 2.14 as the reference for the layers below it. For the same request, these match:

- the HTTP status;
- the JSON body, including the `detail` list of a `422` response (`type`, `loc`, `msg`, `input`, `ctx`) and the JSON of `404` and `405` responses, and the `413` response (plain text when `Content-Length` is over the limit, JSON when the body grows over the limit while it is read);
- the main headers, such as `Allow`, and `WWW-Authenticate` for the security schemes;
- the `307` redirect for a missing or extra trailing slash;
- the OpenAPI document, which is generated in a form you can compare with the one from FastAPI.

The differences that are on purpose are listed in [Compatibility differences](https://shibuiwilliam.github.io/fastapi-go/compatibility/differences/). FastAPI Go does not run Python code, does not support Pydantic v1, and does not implement the deprecated APIs of FastAPI and Starlette.

## Packages

Import the root package `github.com/shibuiwilliam/fastapi-go` (named `fastapi`) and the packages below. `core` and its subpackages implement the root package. Do not import them: they are not covered by the compatibility promise, and the root package re-exports everything you need.

| Import path | What it is | Track |
|---|---|---|
| `github.com/shibuiwilliam/fastapi-go` | FastAPI and the parts of Starlette that FastAPI re-exports: app, routers, dependencies, requests, responses | Stable |
| `.../uvicorn` | The server (uvicorn) | Stable |
| `.../security` | Security schemes (`fastapi.security`) | Stable |
| `.../middleware` | The standard middleware (Starlette) | Stable |
| `.../staticfiles`, `.../templating` | Static files and templates (Starlette) | Stable |
| `.../openapi` | OpenAPI models (`fastapi.openapi`) | Stable |
| `.../fastapitest` | The test client (`TestClient`) | Stable |
| `.../settings` | Typed settings from the environment (`pydantic-settings`) | Stable |
| `.../schema` | Validation and JSON Schema (Pydantic) | Stable, except the identifiers marked `Unstable` |
| `.../graphql`, `.../grpcx`, `.../telemetry` | GraphQL, gRPC, and OpenTelemetry | Experimental |

The module also has the `fastapi-go` command (`cmd/fastapi-go`) and, as a separate module, the `fastapi-go-vet` analyzer (`cmd/fastapi-go-vet`).

## Performance

The method and the results of the benchmarks are in [docs/benchmarks.md](docs/benchmarks.md) (Japanese) and on the [Benchmarks](https://shibuiwilliam.github.io/fastapi-go/about/benchmarks/) page of the documentation.

## Contributing

Contributions are welcome. Read [CONTRIBUTING.md](CONTRIBUTING.md) first, and the [contributor guide](https://shibuiwilliam.github.io/fastapi-go/contributing/). Most of FastAPI Go is written with the help of AI tools under the supervision of the maintainer. The guide explains [how that works](https://shibuiwilliam.github.io/fastapi-go/contributing/ai-development/) and what the project expects when you use an AI tool.

## Security

Do not report a vulnerability in a public issue. See [SECURITY.md](SECURITY.md).

## License

FastAPI Go is licensed under the [Apache License 2.0](LICENSE). The [NOTICE](NOTICE) file lists the projects that FastAPI Go draws on, with their licenses.

FastAPI Go is an independent project and is not affiliated with FastAPI.
