# Repository Layout

This page shows what each directory of the repository holds, how the packages depend on each other, and where new code goes.

## Top-level directories { #top-level-directories }

| Directory | What it holds |
|---|---|
| Root (`.`) | The package `fastapi`, the public facade. `doc.go` and four generated files. |
| [`core/`](https://github.com/shibuiwilliam/fastapi-go/tree/main/core) | The implementation of the facade: the app, routers, requests, the request pipeline, and the subpackages `datastructures`, `responses`, `exceptions`, and `di`. |
| [`schema/`](https://github.com/shibuiwilliam/fastapi-go/tree/main/schema) | Validation, type coercion, serialization, and JSON Schema. This is the part that corresponds to Pydantic. |
| [`openapi/`](https://github.com/shibuiwilliam/fastapi-go/tree/main/openapi) | The OpenAPI 3.1 model, the generator, and the pages for Swagger UI and ReDoc. |
| [`security/`](https://github.com/shibuiwilliam/fastapi-go/tree/main/security) | The API key, HTTP, OAuth2, and OpenID Connect security schemes. |
| [`middleware/`](https://github.com/shibuiwilliam/fastapi-go/tree/main/middleware) | CORS, gzip, trusted hosts, HTTPS redirect, sessions, authentication, proxy headers, and the body limit. |
| [`staticfiles/`](https://github.com/shibuiwilliam/fastapi-go/tree/main/staticfiles), [`templating/`](https://github.com/shibuiwilliam/fastapi-go/tree/main/templating) | Static files and HTML templates. |
| [`fastapitest/`](https://github.com/shibuiwilliam/fastapi-go/tree/main/fastapitest) | The in-process test client. |
| [`settings/`](https://github.com/shibuiwilliam/fastapi-go/tree/main/settings) | Settings loaded from the environment. |
| [`uvicorn/`](https://github.com/shibuiwilliam/fastapi-go/tree/main/uvicorn) | The server: configuration, command-line flags, logging, and worker supervision. |
| [`graphql/`](https://github.com/shibuiwilliam/fastapi-go/tree/main/graphql), [`grpcx/`](https://github.com/shibuiwilliam/fastapi-go/tree/main/grpcx), [`telemetry/`](https://github.com/shibuiwilliam/fastapi-go/tree/main/telemetry) | The extensions: GraphQL, gRPC, and OpenTelemetry. |
| [`cmd/`](https://github.com/shibuiwilliam/fastapi-go/tree/main/cmd) | The command `fastapi-go` and, in its own module, the vet tool `fastapi-go-vet`. |
| [`internal/`](https://github.com/shibuiwilliam/fastapi-go/tree/main/internal) | The engine and its parts. Nobody outside the module can import it. |
| [`examples/`](https://github.com/shibuiwilliam/fastapi-go/tree/main/examples) | One directory for each documentation page, each with tests. |
| [`compat/`](https://github.com/shibuiwilliam/fastapi-go/tree/main/compat) | The differential tests against Python FastAPI. |
| [`bench/`](https://github.com/shibuiwilliam/fastapi-go/tree/main/bench) | Applications and data for the load comparison with FastAPI. |
| [`tools/`](https://github.com/shibuiwilliam/fastapi-go/tree/main/tools) | Development tools written in Go. |
| [`scripts/`](https://github.com/shibuiwilliam/fastapi-go/tree/main/scripts) | Shell scripts that the `Makefile` calls. |
| [`site/`](https://github.com/shibuiwilliam/fastapi-go/tree/main/site) | The sources of this documentation site. |
| [`docs/`](https://github.com/shibuiwilliam/fastapi-go/tree/main/docs) | Internal documents of the project, in Japanese. |
| [`.github/`](https://github.com/shibuiwilliam/fastapi-go/tree/main/.github) | The CI workflows and the templates for issues and pull requests. |
| [`.claude/`](https://github.com/shibuiwilliam/fastapi-go/tree/main/.claude) | Settings and sub-agent definitions of the maintainer's development environment. |

Two more directories exist only on your machine, and git ignores them. `.ref/` holds the reference implementations (see [Development Setup](setup.md#reference-implementations)). `.harness/` holds the output of the development tool.

## The root package is a facade { #the-root-package-is-a-facade }

The root package is what users import. It plays the part of FastAPI's `fastapi/__init__.py`. It has no code of its own. It holds `doc.go` and four generated files, `app.go`, `di.go`, `requests.go`, and `responses.go`. They contain type aliases such as `type App = core.App`, and thin wrappers for functions. A tool, `tools/facadegen`, writes them from the list in `tools/facadegen/api.txt`.

Do not add a hand-written Go file or a test to the root. The check `make facade-check` fails if the root has any file other than `doc.go` and the generated ones. To make a name public, see [Adding Public API](adding/public-api.md).

## Implementation packages { #implementation-packages }

The facade re-exports the packages `core`, `core/datastructures`, `core/responses`, `core/exceptions`, and `core/di`. They are public Go packages, so that the documentation of every method is visible on pkg.go.dev. They are implementation packages, though, and the project does not promise that they stay compatible. Users, and the packages of this repository that sit on top of the facade, import the root package only.

## Engine packages { #engine-packages }

The code that no user needs to import is in `internal/`:

- `internal/conninfo` holds the information of one connection and derives URLs from it. It is the counterpart of the ASGI scope.
- `internal/params` analyzes input structs and binds path, query, header, cookie, and body values.
- `internal/depgraph` holds the providers and the overrides, compiles the dependency graph, and finds missing providers.
- The parts: `routing`, `wsproto`, `multipart`, `jsonx`, `exitstack`, `reflectx`, `urlx`, `respx`, `srverr`, `afterresp`, and a few more small packages.

## Public subpackages { #public-subpackages }

The stable track is the root package, `schema`, `openapi`, `security`, `middleware`, `staticfiles`, `templating`, `fastapitest`, `settings`, `uvicorn`, and the command `fastapi-go`. A few names of `schema` are marked "Unstable" in their godoc. The experimental track is `graphql`, `grpcx`, and `telemetry`, and it can change in a minor release. [Releasing](release.md) and the [changelog](https://github.com/shibuiwilliam/fastapi-go/blob/main/CHANGELOG.md) explain what each track promises.

## Layers { #layers }

The packages form layers. A package imports only packages in a lower layer, and the compiler rejects an import cycle, so the layers are enforced.

```mermaid
flowchart TB
    U["User code, examples/, security/, middleware/,<br/>staticfiles/, templating/"]
    L6["fastapi (root facade)"]
    L5["core"]
    L4["internal/depgraph"]
    L3["internal/params"]
    L2["internal/conninfo"]
    L1["core/datastructures, core/responses,<br/>core/exceptions, core/di"]
    L0["schema, openapi, internal/ parts"]
    U --> L6
    L6 --> L5
    L5 --> L4
    L4 --> L3
    L3 --> L2
    L2 --> L1
    L1 --> L0
```

The arrows show the main dependencies only. For example, `core` imports `internal/params`, `internal/conninfo`, and the packages of the layer below directly.

## Import rules { #import-rules }

The linter enforces the rules in `.golangci.yml` with the depguard plugin:

- **`core` rule.** The core packages import the standard library and this module only. This covers the root, `core`, `core/...`, `schema`, `openapi`, `internal/...`, and the other packages without a rule of their own.
- **`facade-only` rule.** The rule forbids `core/...` in `security`, `middleware`, `staticfiles`, `templating`, `fastapitest`, `settings`, `uvicorn`, and `compat`, and allows only the standard library and this module. `security`, `middleware`, `staticfiles`, `templating`, and `compat` sit on top of the app: they import the root package (`fastapi`), because its names appear in their signatures. `fastapitest`, `uvicorn`, and `settings` stand beside it: their non-test files do not import the root package at all. `facade-only-examples` forbids `core/...` in `examples/` too, but does not restrict the other dependencies of an example.
- **`graphql` and `grpcx` rules.** These packages use the root package, `internal/...`, and their own dependencies. Only the files `bridge.go` and `bridge_*.go` may import `core`, and they use only the names that `core` marks with `//fastapi:internal` in its `export*.go` files. A test in `core`, `TestExtensionsUseOnlyTheBridge`, checks that.
- **`telemetry` and `cmd` rules.** They allow the dependencies listed in [Dependency Policy](dependency-policy.md).

`schema` and `openapi` import neither the root package nor `core`, so you can use them alone.

## Where new code goes { #where-new-code-goes }

| You add | Put it in |
|---|---|
| A public name | Its defining package (`core` or `core/...`), with a doc comment. Add it to `tools/facadegen/api.txt` and run `make generate`. |
| The app, routers, options, or route registration | `core` |
| A method of `Request` or `WebSocket`, or form parsing | `core` (`request*.go`, `websocket.go`). The protocols are in `internal/wsproto` and `internal/multipart`. |
| A response class, or SSE and JSON Lines output | `core/responses`. Choosing the response from a handler's return value is part of the pipeline in `core`. |
| An exception type or an exception handler | `core/exceptions` for the type, `core` for the handler. |
| A declaration for DI, such as a new option | `core/di` |
| A feature of DI | The graph and the providers in `internal/depgraph`. The parts that need a `*Request`, such as injection and the request scope, in the pipeline of `core`. |
| Binding of parameters, bodies, and forms | `internal/params`. The limits are held in `internal/conninfo` and read in the `Request` of `core`. |
| A value type such as a URL or headers | `core/datastructures` |
| A function that two layers share | If it comes from a public package, put it in that package's `export.go` and mark it `//fastapi:internal`. If it comes from an internal package, make it a normal public function. |

## Development-only directories { #development-only-directories }

- `examples/` has one directory for each documentation page. Each has tests, and the pages of this site include code from it. An example that needs a driver or another dependency has its own `go.mod`.
- `compat/` has the cases, the golden files, and the Python generator for the differential tests. See [Compatibility Tests](testing/compat.md).
- `bench/` and `tools/bench/` hold the applications and the tools for the load comparison.
- `tools/` also holds `facadegen` (the facade), `docsmacro`, `docscheck`, and `docsref` (the documentation), and `harness` (the maintainer's development tool).
- `scripts/` has the scripts that the `Makefile` calls.
- `site/` holds this site: the Markdown, the MkDocs settings, and the translations. `site/build/` is generated and ignored by git.
- `docs/` holds the internal documents. They are in Japanese, and each page of this chapter links to the ones it summarizes.

## Where the rules live { #where-the-rules-live }

- [Repository layout and the root package](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/layout.md) (Japanese)
- [Architecture, section 4 (directory structure)](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/architecture.md) (Japanese)
- [Lint configuration, including the import rules](https://github.com/shibuiwilliam/fastapi-go/blob/main/.golangci.yml)
