# Fuzzing, Race Detection, and synctest

This page explains the three tools that keep concurrent and parsing code safe: the race detector, fuzz tests, and `testing/synctest`. You learn when to use each one, and which commands to run.

## Race detector { #race-detector }

Always run tests with `-race`. A data race is a bug that often shows up only on a loaded machine.

```sh
go test -race -count=1 ./core/...
```

`make test` runs `go test -race ./...`. In CI, the test job runs `make cover`, which runs the tests with `-race` and the coverage profile in one pass. Do not write a test that passes only without `-race`.

The race detector makes code slower. A test that checks a time limit needs care. See [Timing-sensitive tests](index.md#timing-sensitive-tests).

## Fuzzing { #fuzzing }

Every parser needs a fuzz test. The parsers are:

- routing (`internal/routing`)
- multipart and form parsing (`internal/multipart`)
- JSON (`internal/jsonx`)
- WebSocket frames (`internal/wsproto`)
- `Range` headers and cookies (`core/responses`)
- GraphQL (`graphql`)

When you add or change a parser, add a `Fuzz*` function next to its tests.

To fuzz one target for a while, use the `go test` command directly:

```sh
go test ./internal/routing -run='^$' -fuzz='^FuzzName$' -fuzztime=30s
```

Go accepts exactly one fuzz target of one package for each `-fuzz` run. To run every target briefly, use the make target:

```sh
make fuzz-short
```

It runs each `Fuzz*` function for 5 seconds. These settings narrow or extend the run:

| Setting | Meaning |
|---|---|
| `FUZZTIME` | The time for each target, for example `FUZZTIME=20s`. |
| `PKGS` | The packages to run, for example `PKGS=./schema/...`. |
| `FUZZ_FILTER` | A regular expression that selects targets by name. |

For example:

```sh
make fuzz-short PKGS=./schema/... FUZZTIME=10s
```

To see the targets without running them, run the script with `-list`:

```sh
scripts/fuzz-short -list
```

The script finds the targets by scanning the test files, so a new `Fuzz*` function is picked up without any change to the script. It keeps going after a failure, prints a summary at the end, and exits with 1 if a target failed. `make fuzz-short` is not part of `make verify`.

When a target fails, Go writes the minimized input to `<package>/testdata/fuzz/<Name>/`. Fix the bug, and then commit that file with the fix. It becomes a regression seed, and the plain `go test` run replays it from then on.

CI runs the short fuzz job every week and on a manual dispatch. When a target fails there, the job uploads the new input files as an artifact so that you can commit them.

## testing/synctest { #testing-synctest }

Write a test that involves timers with `testing/synctest`, which is available from Go 1.25. Inside a `synctest.Test` bubble the clock is virtual. When every goroutine of the bubble is blocked, the clock moves forward at once. A test of a ten-second timeout then takes no real time, and it does not depend on how fast the machine is.

Inside a bubble, `time.Sleep` only moves the virtual clock, so it does not slow the test down. To wait until the other goroutines of the bubble are idle, call `synctest.Wait()`.

For examples, see these tests:

- [`core/sse_test.go`](https://github.com/shibuiwilliam/fastapi-go/blob/main/core/sse_test.go): server-sent events and their keep-alive timer.
- [`internal/wsproto/timers_test.go`](https://github.com/shibuiwilliam/fastapi-go/blob/main/internal/wsproto/timers_test.go): the close handshake and its timeout.
- [`core/di_parallel_test.go`](https://github.com/shibuiwilliam/fastapi-go/blob/main/core/di_parallel_test.go): parallel dependencies.

## Goroutine leaks { #goroutine-leaks }

Every goroutine needs an owner and a way to end. Tests check this. There is no shared leak checker. Each package has its own helper, which looks for the goroutines that the package starts.

In the tests of `core`:

- `streamLeakCheck` and `streamLeakCheckAll` in `core/stream_test.go` check the goroutines of streamed responses. Use `streamLeakCheck` in a parallel test, and `streamLeakCheckAll` in a test that is not parallel.
- `wsLeakCheck` in `core/websocket_helpers_test.go` checks the goroutines that a WebSocket connection starts. Call it first in the test.

These helpers register a cleanup that waits for up to 5 seconds for the goroutines to end, and fail the test if some are left.

When you add a goroutine, add a test that ends its work, by cancelling the context or by closing the connection, and then checks that the goroutine is gone. If your goroutine is not covered by an existing helper, write a small one in the same style for your package.

## Repeating concurrency tests { #repeating-concurrency-tests }

A race or a leak may appear in one run in a hundred. When your change touches concurrency (dependency resolution, streaming, WebSockets, or shutdown), repeat the tests of the package:

```sh
go test -race -count=20 -cpu 1,2,4,8 ./core/...
```

`-count=20` repeats each test. `-cpu 1,2,4,8` runs every test with `GOMAXPROCS` set to each of those values, so that a bug that needs one core or many shows up. The maintainers run these repeats on the whole repository before a release. A flaky test is a bug. Do not retry it until it passes. Find the cause.

## Where the rules live { #where-the-rules-live }

- [CLAUDE.md](https://github.com/shibuiwilliam/fastapi-go/blob/main/CLAUDE.md) (Japanese): the rules for concurrency (section 7) and for tests (section 12).
- [`scripts/fuzz-short`](https://github.com/shibuiwilliam/fastapi-go/blob/main/scripts/fuzz-short): the fuzz script and its options.
- [CI workflow](https://github.com/shibuiwilliam/fastapi-go/blob/main/.github/workflows/ci.yml): the test and fuzz jobs.
