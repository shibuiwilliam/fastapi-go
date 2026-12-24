# Reference

This section is the reference for the public API of FastAPI Go. The reference of record for every name, signature, and behavior is the godoc of the packages, which pkg.go.dev shows. The pages here give you an overview of each package, tables for the things that godoc does not show well (struct tags, options, errors), and a way to find the FastAPI Go name for a FastAPI name.

## Packages { #packages }

Every package has the module path `github.com/shibuiwilliam/fastapi-go` as its prefix. Import the packages that you use. You almost always import the root package `fastapi`, which holds the application, the routes, the requests and responses, and the dependency injection.

| Package | What it has | FastAPI, Starlette, or uvicorn | Page | pkg.go.dev |
|---|---|---|---|---|
| `fastapi` | The app, routers, registration functions, options, requests, responses, WebSockets, errors, and dependency injection. | `fastapi`, and most of `starlette` | [fastapi](fastapi.md) | [`fastapi`](https://pkg.go.dev/github.com/shibuiwilliam/fastapi-go) |
| `schema` | Validation, the error types and messages, JSON output, JSON Schema, and the value types (`Opt`, `Union2`, `Date`, `Email`). | Pydantic | [schema](schema.md) | [`schema`](https://pkg.go.dev/github.com/shibuiwilliam/fastapi-go/schema) |
| `openapi` | The OpenAPI 3.1 document types. | `fastapi.openapi` | [openapi](openapi.md) | [`openapi`](https://pkg.go.dev/github.com/shibuiwilliam/fastapi-go/openapi) |
| `security` | API key, HTTP, OAuth2, and OpenID Connect schemes. | `fastapi.security` | [security](security.md) | [`security`](https://pkg.go.dev/github.com/shibuiwilliam/fastapi-go/security) |
| `middleware` | CORS, GZip, trusted hosts, HTTPS redirect, sessions, authentication, proxy headers. | `starlette.middleware` | [middleware](middleware.md) | [`middleware`](https://pkg.go.dev/github.com/shibuiwilliam/fastapi-go/middleware) |
| `staticfiles` | A handler for static files. | `StaticFiles` | [staticfiles](staticfiles.md) | [`staticfiles`](https://pkg.go.dev/github.com/shibuiwilliam/fastapi-go/staticfiles) |
| `templating` | HTML templates with `html/template`. | `Jinja2Templates` | [templating](templating.md) | [`templating`](https://pkg.go.dev/github.com/shibuiwilliam/fastapi-go/templating) |
| `fastapitest` | A test client for HTTP and WebSockets. | `TestClient` | [fastapitest](fastapitest.md) | [`fastapitest`](https://pkg.go.dev/github.com/shibuiwilliam/fastapi-go/fastapitest) |
| `settings` | Settings from environment variables and `.env` files. | `pydantic-settings`, `starlette.config` | [settings](settings.md) | [`settings`](https://pkg.go.dev/github.com/shibuiwilliam/fastapi-go/settings) |
| `uvicorn` | The server: configuration, graceful shutdown, TLS, HTTP/2, workers, reload. | `uvicorn` | [uvicorn](uvicorn.md) | [`uvicorn`](https://pkg.go.dev/github.com/shibuiwilliam/fastapi-go/uvicorn) |
| `graphql` | A code-first GraphQL schema and its transports. | None. It is modeled on Strawberry. | [graphql](graphql.md) | [`graphql`](https://pkg.go.dev/github.com/shibuiwilliam/fastapi-go/graphql) |
| `grpcx` | gRPC services that use the same handlers, models, and dependencies. | None. | [grpcx](grpcx.md) | [`grpcx`](https://pkg.go.dev/github.com/shibuiwilliam/fastapi-go/grpcx) |
| `telemetry` | OpenTelemetry for the app. | `fastapi.telemetry` | [telemetry](telemetry.md) | [`telemetry`](https://pkg.go.dev/github.com/shibuiwilliam/fastapi-go/telemetry) |

/// note | Stable and experimental packages
The root package and the packages that mirror FastAPI, Starlette, and uvicorn are the stable track. `graphql`, `grpcx`, and `telemetry`, and the identifiers of `schema` that its godoc marks as unstable (the engine API), are the experimental track. They can change in any minor version before 1.0, and the changes are listed in the release notes. See [About](../about/history-design-future.md#the-future).
///

The command `fastapi-go` is not a package. See the [CLI](../cli/index.md).

/// warning | Import the root package, not `core`
The module also has packages under `core/`. They hold the implementation of the root package, and the root package re-exports what is public with the same names (`fastapi.HTTPException` is the same type as `exceptions.HTTPException`). Do not import `core/...` or `internal/...`: they have no compatibility guarantee. In your code, import the root package for every name that it re-exports. The other public packages, such as `security` and `middleware`, do the same.
///

## Reference pages { #reference-pages }

| Page | What it has |
|---|---|
| [Struct tags](struct-tags.md) | Every struct tag, with its value, where it works, and the FastAPI argument it replaces. |
| [Options](options.md) | The options of the app, routers, includes, and routes, with their defaults. |
| [Errors](errors.md) | The error types, the JSON of the error responses, and the error types of validation. |
| [FastAPI names](fastapi-names.md) | A table from the names of FastAPI, Starlette, Pydantic, and uvicorn to the names of FastAPI Go. |

## Examples in godoc { #examples-in-godoc }

Some packages have runnable examples in their godoc. pkg.go.dev shows them under the name that they document, for example `ExampleLoad` and `ExampleSecret` in `settings`, `ExampleNew` and `ExampleFS` in `staticfiles`, and the examples of `security`. The `go test` command runs them, so they stay correct.

For examples that put a whole app together, see the [tutorial](../tutorial/index.md) and the [advanced guide](../advanced/index.md). Each page of them includes code from the `examples/` directory of the repository, and that code is tested.

## Find a name { #find-a-name }

- You know the FastAPI name: look in [FastAPI names](fastapi-names.md).
- You want a tag: look in [Struct tags](struct-tags.md).
- You want an argument of `FastAPI()` or of a route registration: look in [Options](options.md).
- You have a status code or an error type: look in [Errors](errors.md).
- Anything else: search the package on pkg.go.dev, or run `go doc github.com/shibuiwilliam/fastapi-go <Name>`.
