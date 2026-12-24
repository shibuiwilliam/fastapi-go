# Installation

FastAPI Go needs Go 1.25 or later. The module is `github.com/shibuiwilliam/fastapi-go`, and the root package is named `fastapi`.

## Requirements { #requirements }

- Go 1.25 or later. The `go` line of `go.mod` is `go 1.25`, and the continuous integration runs the tests with Go 1.25 and 1.26.

## Add the module { #add-the-module }

Create a module for your app, and add FastAPI Go. `go get` records the version in `go.mod`. The command works after the repository is public and tagged. If `go run .` later reports a missing `go.sum` entry, run `go mod tidy`:

```sh
mkdir hello
cd hello
go mod init example.com/hello
go get github.com/shibuiwilliam/fastapi-go
```

Import the root package as `fastapi`, and the sub-packages by their paths:

```text
fastapi "github.com/shibuiwilliam/fastapi-go"
"github.com/shibuiwilliam/fastapi-go/uvicorn"
"github.com/shibuiwilliam/fastapi-go/fastapitest"
```

## Dependencies { #dependencies }

The core packages use only the Go standard library. This covers the root package, `uvicorn`, `fastapitest`, `security`, `middleware`, `schema`, and `openapi`. A program that imports only these needs nothing but the module itself.

The extension packages are in the same module. You do not install them separately. They have their own dependencies, and Go takes in a dependency only when your program imports the package that needs it:

| Import path | What it adds |
|---|---|
| `github.com/shibuiwilliam/fastapi-go/graphql` | A GraphQL parser, `github.com/vektah/gqlparser/v2`. |
| `github.com/shibuiwilliam/fastapi-go/grpcx` | `google.golang.org/grpc` and `google.golang.org/protobuf`. |
| `github.com/shibuiwilliam/fastapi-go/telemetry` | The OpenTelemetry packages under `go.opentelemetry.io/otel`. |

After you add an import, run `go mod tidy` to record what the package needs. These packages are on the experimental track, so their API can change in a minor version. See [GraphQL](graphql/index.md), [gRPC](grpc/index.md), and [OpenTelemetry](advanced/opentelemetry.md).

## The command-line tools { #the-command-line-tools }

Two programs are optional. Your app does not need either of them to run.

- `fastapi-go` runs the app for development, writes the OpenAPI document, and creates projects. It is part of the module.
- `fastapi-go-vet` checks struct tags. It is a separate module, because it depends on `golang.org/x/tools`, and it has its own version tag.

Install them with `go install`, and pin a version:

```sh
go install github.com/shibuiwilliam/fastapi-go/cmd/fastapi-go@vX.Y.Z
go install github.com/shibuiwilliam/fastapi-go/cmd/fastapi-go-vet@vX.Y.Z
```

Like `go get`, these commands work after the repository is public and tagged. The `fastapi-go` command needs the Go toolchain on the machine, because it runs `go build`. `fastapi-go vet` runs `fastapi-go-vet`, so install both if you want it. See [FastAPI Go CLI](cli/index.md) and [Checking Your Code with vet](cli/vet.md).

## Check the installation { #check-the-installation }

```sh
go version
go doc github.com/shibuiwilliam/fastapi-go
```

The reference is also on [pkg.go.dev](https://pkg.go.dev/github.com/shibuiwilliam/fastapi-go). Continue with the [Quick Start](quickstart.md).

## Differences from FastAPI { #differences-from-fastapi }

- **Modules, not virtual environments.** Go records the dependencies in `go.mod` and `go.sum`. You do not create a virtual environment or install packages with `pip`.
- **One toolchain.** `go build` builds the app into a single binary, and `go test` runs its tests. The `uvicorn` package is part of the module, so you do not install a separate server.

See also: [Compatibility differences](compatibility/differences.md).
