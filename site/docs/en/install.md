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

The core packages use only the Go standard library. The extension packages (`graphql`, `grpcx`, and `telemetry`) are not available yet. When they are, they add their own dependencies.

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
