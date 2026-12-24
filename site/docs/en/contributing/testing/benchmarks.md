# Benchmarks

This page explains how to measure the performance of a change, how to compare it with the code before the change, and how to run the load comparison with FastAPI. It also says how to report a number.

## Micro-benchmarks { #micro-benchmarks }

Micro-benchmarks live in `*_bench_test.go` files next to the code. Write them with `b.Loop()`, and read `allocs/op` as well as `ns/op`. The hot path of a request keeps its allocations low, so a rise in `allocs/op` is a regression even when `ns/op` does not change.

These make targets run the benchmarks:

| Command | What it does |
|---|---|
| `make bench` | Runs every benchmark with the default settings and `-benchmem`. It takes several minutes. |
| `make bench-quick` | Runs every benchmark for 100 iterations. It checks that every benchmark still runs, and takes about 15 seconds. It does not give numbers that you can compare. |
| `make bench-median` | Runs every benchmark six times (`-count=6`) and prints the median and the `min..max` range of each, with `tools/bench/benchmedian`. |

To measure one package, run it directly:

```sh
go test -run='^$' -bench=. -benchmem -count=6 ./schema/ > schema.txt
go run ./tools/bench/benchmedian schema.txt
```

`benchmedian` reads one or more files, or standard input, and prints a Markdown table.

## Comparing a change { #comparing-a-change }

Measure before and after your change, on the same machine, with nothing else running. A single run is not evidence, because the noise of a shared machine can be as large as a factor of two.

1. Check out the code without your change, and run the benchmark with `-count=5` or more. Save the output to `old.txt`.
2. Apply your change, and run the same command again. Save the output to `new.txt`.
3. Compare the medians:

```sh
go run ./tools/bench/benchmedian old.txt
go run ./tools/bench/benchmedian new.txt
```

If you have `benchstat` installed, `benchstat old.txt new.txt` compares the two files directly.

Read the result with these rules:

- Look at `allocs/op` and `B/op` first. They are stable, and they do not depend on the noise of the machine.
- A row with a wide `min..max` range is noisy. Do not draw a conclusion from its difference.
- `ns/op` of a parallel benchmark is the wall-clock time for one operation across all goroutines. Do not compare it with a sequential benchmark.
- A benchmark that includes an `encoding/json` case is a rough guide. That case does not validate or collect errors, so it is not a like-for-like comparison.

The method is described in sections 2, 5, and 6 of [the benchmark notes](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/benchmarks.md) (Japanese).

## Comparison with FastAPI { #comparison-with-fastapi }

The load comparison runs the same six scenarios against FastAPI with uvicorn and against FastAPI Go, one after the other on the same machine. The scenarios are `hello`, `validate`, `nested`, `di`, `jsonl`, and `static`.

```sh
make bench-compare
```

You need `go`, [uv](https://docs.astral.sh/uv/), and `jq`. With the default settings the run takes more than an hour, so run it only when you work on performance.

The target calls `scripts/bench-compare`, which has more commands:

```sh
scripts/bench-compare verify
scripts/bench-compare ceiling
scripts/bench-compare inproc
scripts/bench-compare profile nested
```

| Command | What it does |
|---|---|
| `verify` | Sends the requests of `bench/scenarios.tsv` to both servers and checks that they answer the same. `make bench-compare` runs it before it measures. It takes about 20 seconds. |
| `ceiling` | Runs the load generator against a server that does nothing, to find the limit of the measuring setup itself. |
| `inproc` | Measures the framework alone: one request through the app, with no server and no socket. |
| `profile NAME` | Takes a CPU and allocation profile of the Go server under load, for the scenario `NAME`. |

You can change the run with environment variables: `CONNS`, `DURATION`, `RUNS`, `CONFIGS`, and `SCENARIOS`. For example, `SCENARIOS="hello jsonl" DURATION=10s make bench-compare` measures two scenarios for 10 seconds each. The results go to `.harness/bench/<timestamp>/`, which Git ignores.

The applications are in [`bench/`](https://github.com/shibuiwilliam/fastapi-go/tree/main/bench), and the helper programs (the load generator, the verifier, and the report writer) are in [`tools/bench/`](https://github.com/shibuiwilliam/fastapi-go/tree/main/tools/bench). The load generator is written for this project and uses only the standard library, so you do not need `wrk` or `hey`. It is closed-loop, so quote its latencies only "at this concurrency".

## Reporting numbers { #reporting-numbers }

A claim about performance needs a benchmark result as evidence. When you report a number in a pull request, an issue, or a document:

- Give the machine (CPU, operating system, and Go version), the command, and the date.
- Say whether the machine was quiet. Record the load average if it was not.
- Report the median of several runs, not the best run.
- Do not write a factor such as "N times faster" in the README or on the documentation site. The load comparison has not been repeated on a quiet Linux machine yet, so a factor from a shared development machine would mislead the reader. Link to the results page instead.

## Results { #results }

The recorded results, with the environment and the date of each measurement, are on the page [Benchmarks](../../about/benchmarks.md) of the documentation. The full notes, which also list every micro-benchmark, are in [the benchmark notes](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/benchmarks.md) (Japanese).

## Where the rules live { #where-the-rules-live }

- [Benchmark notes](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/benchmarks.md) (Japanese): the benchmark list, how to read the numbers, and the load comparison.
- [`bench/README.md`](https://github.com/shibuiwilliam/fastapi-go/blob/main/bench/README.md): the scenarios and the settings of the load comparison.
- [`tools/bench/README.md`](https://github.com/shibuiwilliam/fastapi-go/blob/main/tools/bench/README.md): the helper programs.
- [Makefile](https://github.com/shibuiwilliam/fastapi-go/blob/main/Makefile): the targets.
