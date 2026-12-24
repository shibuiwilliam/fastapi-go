# About FastAPI Go Versions

A deployed app depends on the version of FastAPI Go that it was built with. This page explains how to pin the version, what a version number promises today, and how to upgrade with confidence.

## Pin the version { #pin-the-version }

A Go module records the version of every dependency in `go.mod`, and the checksums in `go.sum`. `go get` writes the version, and a build always uses the version that is recorded:

```sh
go get github.com/shibuiwilliam/fastapi-go@v0.1.0
```

Commit both `go.mod` and `go.sum`. The build of the same commit then uses the same code on every machine, and `go build` verifies the files against the checksums. You do not need a separate lock file or a requirements file.

No release is tagged yet, and `v0.1.0` is the planned first one. Look at the releases of the repository and at [Release Notes](../release-notes.md) for the versions that exist.

## What a version number promises { #what-a-version-number-promises }

FastAPI Go uses semantic versions (`v0.1.0`). Until the first stable release (`v1.0.0`), **the API can change in any minor release**. Read the release notes before you move to a new minor version, and pin the version that you tested.

Only the public API of the root package, `fastapi`, is the interface that the versions describe. The packages under `core/` are the implementation behind it. They are public so that the module can use them, but they carry no compatibility promise, and you should import `fastapi` and not `core/...`. The release notes list a change to them separately.

## Which Go version { #which-go-version }

The module needs **Go 1.25 or later**. That is the `go` line of `go.mod`, and the project runs its tests with Go 1.25 and 1.26. The `go` line says which version is the oldest that can build the module. It does not say which version to deploy with: build with the newest patch release of Go that you can. HTTP/2 and TLS are part of the Go standard library, so their security fixes come with the Go releases. See [HTTPS](https.md#http2).

## What the version of the reference means { #what-the-version-of-the-reference-means }

FastAPI Go reproduces the behavior of the Python projects. The versions that the behavior was taken from are:

| Project | Version |
|---|---|
| FastAPI | 0.168.4 |
| Starlette | 1.10 |
| uvicorn | 0.54 |

`./app --version` prints the version of uvicorn whose behavior the server follows, with the Go version it was built with: `Running uvicorn 0.54 with Go 1.26.2 on Linux`. It is not the version of FastAPI Go. Your app does not install any of the Python projects, so there is no version of them to pin. The core of FastAPI Go depends only on the Go standard library. The extension packages (`graphql`, `grpcx`, and `telemetry`) have their own dependencies, and a program that does not import them does not build them.

## Upgrade { #upgrade }

1. Read the release notes for every version between yours and the new one.
2. Upgrade the module: `go get github.com/shibuiwilliam/fastapi-go@<version>`, and then `go mod tidy`.
3. Run `go vet ./...` and your tests. The test client in the `fastapitest` package runs your app in memory, so a test suite that covers your routes finds most changes. `fastapi-go vet` checks the tags of your input structs. See [Testing](../tutorial/testing.md).
4. Compare the OpenAPI document before and after: `fastapi-go openapi` writes it from your program.
5. Deploy to a test environment first.

## Differences from FastAPI { #differences-from-fastapi }

* **`go.mod` pins, not a requirements file.** FastAPI advice is to pin `fastapi` in a requirements file, because its dependencies on Starlette and Pydantic move with it. In Go, `go.mod` and `go.sum` pin everything, and the build checks them.
* **Pre-1.0 means breaking minors.** FastAPI is also at `0.x`, and the same care applies: pin, and read the release notes before an upgrade.
* **No Starlette or Pydantic to track.** Their behavior is built into FastAPI Go, so you do not upgrade them on their own.
* **The Go toolchain is part of the version.** A new Go patch release can matter for security, so rebuild with it.

See also: [Compatibility differences](../compatibility/differences.md).
