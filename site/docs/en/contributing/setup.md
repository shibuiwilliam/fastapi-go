# Development Setup

This page takes you from a fresh clone to a passing `make verify`. It also lists every `make` target, so you know which tool each one needs.

## Requirements { #requirements }

You need the first four tools to build, test, and lint the code. The others are for one or two targets, and you can add them when you need them.

| Tool | Needed | Used for | Version |
|---|---|---|---|
| Go | Required | Everything | 1.25 or later. `go.mod` says `go 1.25.0`, and CI runs Go 1.25 and Go 1.26. |
| git | Required | Cloning, and `make ref`, `make fmt-check`, `make verify-quick` | The repository sets no minimum. |
| bash | Required | The `Makefile` (`SHELL := /bin/bash`) and the scripts under `scripts/` | The repository sets no minimum. |
| golangci-lint | Required | `make lint`, `make vet-module`, `make examples-modules`, `make verify` | v2. CI uses v2.11.4. The `.golangci.yml` file uses the v2 format, so v1 cannot read it. |
| uv | Optional | `make compat`, `make compat-ref`, `make docs`, `make docs-serve`, `make docs-lock`, `make docs-screenshots`, `make bench-compare` | CI uses 0.13.13 for the documentation build. |
| Python | Optional | The same targets as uv | uv downloads it when needed: 3.12 for the site (`site/.python-version`) and 3.13 for the compatibility generator (`compat/python/.python-version`). |
| jq | Optional | `make bench-compare` | The repository sets no minimum. |
| curl | Optional | `make docs-smoke` | The repository sets no minimum. |
| docker | Optional | `make autobahn` | The repository sets no minimum. |
| goimports | Optional | `make fmt` runs it when it is installed | The repository sets no minimum. |
| benchstat | Optional | Comparing two benchmark runs | Without it, use `make bench-median`. |

CI runs only on Linux (Ubuntu). The scripts need bash, so on Windows use a bash environment such as WSL.

To install golangci-lint at the version that CI uses, run:

```sh
go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.11.4
```

Any other way to install golangci-lint v2 works too.

## Get the code { #get-the-code }

Fork the repository on GitHub, and clone your fork. The module path is `github.com/shibuiwilliam/fastapi-go`.

```sh
git clone https://github.com/<your-account>/fastapi-go.git
cd fastapi-go
```

Replace `<your-account>` with the account that owns your fork.

## Reference implementations { #reference-implementations }

The behavior of FastAPI Go is defined by the source code and the tests of FastAPI, Starlette, uvicorn, and Pydantic, not by their documentation. `make ref` fetches them at fixed commits into `.ref/`. The directory is ignored by git. Treat it as read-only.

```sh
make ref
```

The command needs the network and git. It creates `.ref/fastapi`, `.ref/starlette`, `.ref/uvicorn`, and `.ref/pydantic`, and a link `.ref/pydantic-core` to the `pydantic-core` directory inside the Pydantic checkout.

| Project | Version | Commit |
|---|---|---|
| FastAPI | 0.168.4 | `7cc661e` |
| Starlette | 1.10.x | `a82d635` |
| uvicorn | 0.54 or later | `2a9369d` |
| Pydantic | 2.14.4 (pydantic-core 2.50.5) | `1642a81` |

The `Makefile` holds the full commits. You do not need `.ref/` to build or to run `make verify`: a few tests that read it are skipped when it is missing. You need it when you write a test, because the expected values come from there. See [Development Workflow](workflow.md#write-tests-first).

The current FastAPI differs from older versions in several places, for example in how routers are included and in the options of `Depends`. Read the source in `.ref/` for the exact behavior, and do not rely on memory.

## Build and test { #build-and-test }

Build everything, and run the tests with the race detector:

```sh
go build ./...
make test
```

Run the linter:

```sh
make lint
```

Before you open a pull request, run the full verification:

```sh
make verify
```

`make verify` runs these steps in order:

1. A check that every Go file is formatted with gofmt (`make fmt-check`).
2. A check that the root package matches its generated source (`make facade-check`).
3. The documentation checks (`make docs-check`).
4. `go vet ./...`, `go build ./...`, and `go test -race ./...`.
5. `golangci-lint run ./...`.
6. `make vet-module`, which checks the separate module in `cmd/fastapi-go-vet`.
7. `make examples-modules`, which checks every example that has its own `go.mod`.
8. `./scripts/harness plan lint`, which checks the format of the task plan file.

The first run of `make vet-module` and `make examples-modules` downloads Go modules, so it needs the network.

## Make targets { #make-targets }

`make help` prints the current list of targets with a short description. The tables below group them by purpose.

### Everyday { #everyday }

| Target | What it does |
|---|---|
| `make test` | Runs `go test -race ./...`. |
| `make lint` | Runs `golangci-lint run`. |
| `make fmt` | Runs `gofmt -w .`, and `goimports -w .` when goimports is installed. |
| `make fmt-check` | Fails if a Go file is not formatted. It does not rewrite files. |
| `make verify` | The full verification described above. |
| `make verify-quick` | A fast check of the changed packages only: gofmt, vet, build, and test. |
| `make cover` | Runs the tests with the race detector and writes `coverage.out` and `coverage.html`. |

### Generated files { #generated-files }

| Target | What it does |
|---|---|
| `make generate` | Regenerates the generated sources: the `Union` types of `schema`, then the root package and `tools/facadegen/surface.txt`. |
| `make facade-check` | Fails if the root package, its file set, or the API surface snapshot is out of date. |
| `make docs-ref` | Regenerates the API index of the reference pages from the godoc. |

### Compatibility { #compatibility }

| Target | What it does |
|---|---|
| `make ref` | Fetches or updates the reference implementations into `.ref/` at the fixed commits. |
| `make compat` | Regenerates the golden files with Python FastAPI, then runs `go test ./compat/...`. It needs uv. |
| `make compat-ref` | Runs the tests of FastAPI itself for the pages in `compat/cases` against the FastAPI that makes the golden files. It needs uv and `make ref`. |

### Performance { #performance }

| Target | What it does |
|---|---|
| `make bench` | Runs all benchmarks. |
| `make bench-quick` | Runs every benchmark a few times as a smoke test. |
| `make bench-median` | Runs the benchmarks six times and prints the median. |
| `make bench-compare` | Compares the load with FastAPI and uvicorn. It needs uv and jq, and it takes a long time. |

### Fuzzing { #fuzzing }

| Target | What it does |
|---|---|
| `make fuzz-short` | Runs every `Fuzz` target for a short time (5 seconds each by default). Set `FUZZTIME` to change the time, `PKGS` to choose packages, and `FUZZ_FILTER` to choose names. `make verify` does not run it. |

### Documentation { #documentation }

| Target | What it does |
|---|---|
| `make docs-check` | Checks the documentation sources. It needs only Go. |
| `make docs-smoke` | Runs the steps that the public pages tell a reader to run, in a new empty module: the Quick Start, First Steps, and the commands of the setup and workflow pages. It needs Go, curl, and make. `DOCS_SMOKE_NETWORK=1` adds the checks of the published module. |
| `make docs` | Builds the site into `site/build/html` with MkDocs, once for each language. It needs uv. |
| `make docs-serve` | Serves the site on `127.0.0.1:8008` with live reload. Use `DOCS_LANG=ja` for another language. It needs uv. |
| `make docs-lock` | Re-resolves `site/uv.lock`. It needs uv. |
| `make docs-screenshots` | Regenerates the screenshots of one page (`PAGE=<page>`) or of all pages. It needs uv and a Playwright browser. |

### Nested modules { #nested-modules }

| Target | What it does |
|---|---|
| `make vet-module` | Vets, tests, and lints the module in `cmd/fastapi-go-vet`. |
| `make examples-modules` | Vets, tests, and lints every example that has its own `go.mod`. |

### Conformance and tooling { #conformance-and-tooling }

| Target | What it does |
|---|---|
| `make autobahn` | Runs the Autobahn TestSuite against the WebSocket echo server. It needs docker. Set `AUTOBAHN_SPEC=quick` to skip the long cases. |
| `make harness` | Builds the development tool in `tools/harness` into `.harness/bin/harness`. |

## The vet module and go.work { #the-vet-module-and-go-work }

`cmd/fastapi-go-vet` is a separate Go module, because it depends on `golang.org/x/tools`, which the main module does not use. During development its `go.mod` has a `replace` line that points to the root of the repository, so it builds against your checkout.

A release removes that line, because `go install` rejects a module that has a `replace`. If you work on a checkout where the line is gone, create a workspace in the root of the repository:

```sh
go work init . ./cmd/fastapi-go-vet
```

The file `go.work` is ignored by git. [Releasing](release.md) explains the release steps.

## Editor { #editor }

Any editor that runs `gopls` works. For the checks of struct tags, which `gopls` does not do, see [Editor Support](../editor-support.md) and [`fastapi-go vet`](../cli/vet.md).

## Troubleshooting { #troubleshooting }

- **`make lint` cannot read the configuration.** Check the version of golangci-lint. The configuration is in the v2 format, which v1 cannot read.
- **The last step of `make verify` fails.** The step runs `./scripts/harness plan lint`. The first time, the script builds the tool from `tools/harness` into `.harness/bin/harness`, so it needs a working Go. If it reports a problem in a file that you did not change, mention it in your pull request, and do not edit the file.
- **`go` tries to download a toolchain.** Your Go is older than the version in `go.mod`, and the default setting lets Go switch toolchains. Install Go 1.25 or later. To see the real error instead, set `GOTOOLCHAIN=local`, as CI does.
- **A test is skipped with "no reference checkout".** Run `make ref`.
- **`make verify` fails while it downloads modules.** `make vet-module` and `make examples-modules` need the network on the first run.
