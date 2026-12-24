# Dependency Policy

This page says which packages each part of the repository may depend on, how the linter enforces it, and how to ask for a new dependency.

## The rule { #the-rule }

The core of FastAPI Go depends on the Go standard library only. The core is the root package, `core` and `core/...`, `schema`, `openapi`, `security`, `middleware`, `staticfiles`, `templating`, `fastapitest`, `settings`, `uvicorn`, and `internal/...`. Do not import a package from `golang.org/x/...` either, unless a maintainer has agreed to it.

The reasons are practical:

- Every dependency is code that you did not write or review, and it can bring a vulnerability or a malicious change into every application that uses FastAPI Go. The fewer dependencies there are, the smaller that risk is.
- An application built on the core is a single binary with nothing else to track.
- The behavior of the core has to match FastAPI exactly. When the project owns the code, it can fix a difference at once.

## Allowed dependencies { #allowed-dependencies }

| Part | May depend on |
|---|---|
| The core (listed above) | The standard library and this module only. |
| `graphql/` | `github.com/vektah/gqlparser/v2` for parsing and validating queries. The executor is part of the project. |
| `grpcx/` | `google.golang.org/grpc` (pinned to v1.84.1), `google.golang.org/protobuf`, and `google.golang.org/genproto/googleapis/rpc`. |
| `telemetry/` | The OpenTelemetry packages under `go.opentelemetry.io/otel`. |
| `cmd/fastapi-go` | The standard library, and other packages only when they are really needed. File watching starts with polling from the standard library. |
| `cmd/fastapi-go-vet` | `golang.org/x/tools`, for the `go/analysis` framework. It is a separate module, so the root `go.mod` does not get it. |
| `tools/...` | The standard library only. This covers the tools for the facade, the documentation, the benchmarks, and the development tool. |
| `site/` (Python) | For the documentation build only: MkDocs and Material for MkDocs, pinned in `site/pyproject.toml` and locked in `site/uv.lock`. They are never part of a release. |
| `compat/python` | For the golden files only: FastAPI and the packages it needs, pinned and locked in `compat/python`. They are never part of a release. |
| `examples/` | An example may have its own `go.mod` and use any package that it needs, such as a database driver. |

[Repository Layout](repository-layout.md#public-subpackages) shows how the packages relate to each other.

## How it is enforced { #how-it-is-enforced }

The linter `depguard`, which `make lint` runs, checks every import against the rules in [`.golangci.yml`](https://github.com/shibuiwilliam/fastapi-go/blob/main/.golangci.yml). The rule named `core` allows the standard library and this module only, and it covers every package that has no rule of its own. The rules for `graphql`, `grpcx`, `telemetry`, and `cmd` list their allowed packages. The rule `facade-only` also keeps `security`, `middleware`, and the other packages that sit on top of the root package from importing `core/...`.

You can also check by hand that the core pulls in nothing else. The command below prints the packages that the root package needs and that are not part of the standard library. Every line that it prints is a package of this module, and no line names another module:

```sh
go list -deps -f '{{if not .Standard}}{{.ImportPath}}{{end}}' .
```

## Pinned versions { #pinned-versions }

- **grpc-go is pinned to v1.84.1.** From v1.85 on, grpc-go needs Go 1.26, and CI also runs Go 1.25. The pin stays until the project drops Go 1.25.
- **Choose versions that have been public for 14 days.** The version of a new dependency should be at least 14 days old. The OpenTelemetry packages and the Python packages of the site follow this rule, and `exclude-newer` in `site/pyproject.toml` enforces it for the site. A brand-new version has not had time for anyone to find a problem in it.
- **An example is pinned when a newer version needs a newer Go.** The SQLite example uses the last version of its driver that builds with Go 1.25.

## Adding a dependency { #adding-a-dependency }

1. Open an issue first. Explain why the standard library cannot do the job, what the package does, who maintains it, and what its license is.
2. Wait for the maintainer to agree. The maintainer records the reason in the decision log before the dependency is added.
3. Then open the pull request that adds it and uses it. The linter rule in `.golangci.yml` may need a line for the new package, and the pull request makes that change as well.

A pull request that changes only `go.mod`, `go.sum`, or a lock file is not accepted.

## Modules inside the repository { #modules-inside-the-repository }

Besides the root module, the repository has two kinds of nested module:

- `cmd/fastapi-go-vet` has its own `go.mod`, because of `golang.org/x/tools`. `make vet-module` vets, tests, and lints it.
- An example with its own `go.mod`, such as `examples/sql-databases-sqlite`, is checked by `make examples-modules`. The root `go test ./...` skips it.

`make verify` runs both targets. [Development Setup](setup.md#the-vet-module-and-go-work) explains how the vet module finds the root module.

## Where the rules live { #where-the-rules-live }

- [Coding rules and the dependency policy, section 12](https://github.com/shibuiwilliam/fastapi-go/blob/main/CLAUDE.md) (Japanese)
- [Lint configuration with the import rules](https://github.com/shibuiwilliam/fastapi-go/blob/main/.golangci.yml)
- [Decision log](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/plan/decisions.md) (Japanese)
