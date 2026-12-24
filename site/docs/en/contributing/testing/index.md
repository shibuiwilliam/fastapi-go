# Testing

This page explains how FastAPI Go is tested, which commands to run while you work, and which checks to run before you open a pull request.

## Testing policy { #testing-policy }

The observable behavior of FastAPI is the reference. When a change affects status codes, JSON bodies, headers, or OpenAPI, write the test first. Derive the expected values from the source and the tests of the reference implementations in `.ref/` (see [Development setup](../setup.md)), not from the documentation or from memory.

Behavior is checked in two stages:

1. Go unit and integration tests, with expected values taken from the reference implementation.
2. Differential tests in `compat/`. They run the same specification against Python FastAPI and compare the answers. See [Compatibility tests](compat.md).

The following results must match FastAPI exactly:

- The `detail` array of a 422 response: `type`, `loc`, `msg`, `input`, and `ctx`.
- The JSON bodies of 404, 405, and 413 responses.
- The `Allow` header.
- The 307 redirect of `redirect_slashes`.
- The status code and the `WWW-Authenticate` header of each security class.

The OpenAPI document must be comparable with the one that FastAPI produces. The rules are in [Compatibility tests](compat.md#why-differential-tests).

## Kinds of tests { #kinds-of-tests }

| Kind | Where it lives | How to run it |
|---|---|---|
| Unit and integration tests | `*_test.go` next to the code. Write them as table-driven tests, and add `t.Parallel()` when it is safe. | `go test -race ./schema/...` |
| Golden files | `testdata/` of the package. Update them with the `-update` flag of the test. | `go test ./<package> -update` |
| Example tests | Every directory in `examples/` has tests. The documentation site includes code from these examples, so the code on the site is code that runs. | `go test -race ./examples/<name>/...` |
| Differential tests | `compat/` | `go test ./compat/...`, `make compat` |
| Fuzz tests | `Fuzz*` functions in the parser packages | `make fuzz-short`. See [Fuzzing, race detection, and synctest](fuzz-race-synctest.md). |
| Race detector | Every test run | `go test -race`. See [Fuzzing, race detection, and synctest](fuzz-race-synctest.md#race-detector). |
| Timer tests | Tests that use `testing/synctest` | `go test -race ./core/...` |
| Benchmarks | `*_bench_test.go` | `make bench`. See [Benchmarks](benchmarks.md). |
| WebSocket conformance | Autobahn TestSuite (needs Docker) | `make autobahn` |
| HTTP/2 conformance | h2spec (needs Docker) | `scripts/h2spec.sh` |

The results of the conformance runs are recorded in [Server conformance](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/conformance.md) (Japanese) and [WebSocket conformance](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/conformance-websocket.md) (Japanese). They are not part of `make verify`.

## Running tests { #running-tests }

Run the tests of the package you changed, with the race detector:

```sh
go test -race -count=1 ./schema/...
```

These `make` targets run larger sets:

| Command | What it runs |
|---|---|
| `make test` | `go test -race ./...` for the root module. |
| `make verify-quick` | The checks of the packages that you changed (see the next section). |
| `make verify` | The full verification (see the next section). |
| `make lint` | `golangci-lint run ./...`. |

Some code lives in modules of its own, which `go test ./...` of the root module skips. Two targets check them:

```sh
make vet-module
make examples-modules
```

`make vet-module` vets, tests, and lints `cmd/fastapi-go-vet`. `make examples-modules` does the same for every example that has its own `go.mod`. The first run needs the module cache or network access.

## Levels of checks { #levels-of-checks }

Run the checks in three levels. You do the first two. The maintainers do the third.

1. **While you work.** For every package you changed, run `gofmt`, `go vet`, `go test -race -count=1`, and `golangci-lint run <package>`. `make verify-quick` runs a quick version of this for the packages that `git` reports as changed.
2. **Before you open a pull request.** Run `make verify`. It runs the format check, the check of the generated facade, `make docs-check`, `go vet`, `go build`, `go test -race ./...`, `golangci-lint run ./...`, `make vet-module`, `make examples-modules`, and the plan lint.
3. **Periodically and before a release.** The maintainers run `make compat` and `make compat-ref`, the short fuzz run (`make fuzz-short`, also scheduled weekly in CI), repeated runs of the concurrency tests, and the comparison of benchmarks. If your change touches concurrency or a hot path, run the relevant part of this level too. See [Fuzzing, race detection, and synctest](fuzz-race-synctest.md#repeating-concurrency-tests) and [Benchmarks](benchmarks.md).

The CI workflow runs the tests with the race detector and coverage (`make cover`) on two Go versions, the linters, the documentation checks, and the harness tests. The fuzz job and the compat job run only on a schedule or on a manual dispatch.

## Timing-sensitive tests { #timing-sensitive-tests }

The race detector slows CPU-bound code by 5 to 20 times. A time limit that is tight without `-race` can fail with `-race`, and that failure is not a bug.

Write a timing test in one of these two ways:

- Compare the time at two input sizes, and check the ratio. The ratio does not depend on the machine. This is the precise check for quadratic behavior.
- Use `racecheck.Scale` from `internal/racecheck` for an absolute limit. It returns the duration you give it, multiplied by 10 when the race detector is on.

Use `racecheck.Scale` only as a backstop. For an example, see the attack tests of `internal/routing` in [`budget_test.go`](https://github.com/shibuiwilliam/fastapi-go/blob/main/internal/routing/budget_test.go).

## Where the rules live { #where-the-rules-live }

- [CLAUDE.md](https://github.com/shibuiwilliam/fastapi-go/blob/main/CLAUDE.md) (Japanese): the compatibility policy (section 10), the workflow (section 11), and the coding rules for tests (section 12).
- [Makefile](https://github.com/shibuiwilliam/fastapi-go/blob/main/Makefile): the commands.
- [CI workflow](https://github.com/shibuiwilliam/fastapi-go/blob/main/.github/workflows/ci.yml): what CI runs.
- [Server conformance](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/conformance.md) (Japanese) and [WebSocket conformance](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/conformance-websocket.md) (Japanese).
