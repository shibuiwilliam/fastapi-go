# bench

Development-only apps and data for the load comparison of FastAPI Go with
FastAPI + uvicorn (PLAN P13-01). The results and how to read them are in
[`docs/benchmarks.md`](../docs/benchmarks.md) section 10.

| path | what |
|---|---|
| `scenarios.tsv` | The six scenarios (`kind=bench`) and the extra requests that only the verify step compares (`kind=check`: 404, 405, 422 bodies, defaults). Read by `scripts/bench-compare` and `tools/bench/verify`. |
| `python/` | The FastAPI app (`app.py`), the in-process driver (`inproc.py`), and the uv environment (`pyproject.toml`, `uv.lock`: fastapi 0.168.4, starlette 1.10.0, pydantic 2.14.4, uvicorn 0.58.0, uvloop 0.24.0, httptools 0.9.0). |
| `go/` | The FastAPI Go app (package `main` of the root module, one file per scenario). Started with uvicorn's flags: `--port`, `--log-level`, `--no-access-log`. |

The root module's `go build ./...` builds `bench/go` too. Its tests check that each
scenario answers as specified and that the constraints are enforced; `go test
./bench/go -bench Scenarios -benchmem` gives the in-process cost and allocs/op;
`scripts/bench-compare verify` compares it with the real FastAPI.

## The scenarios

| name | request | what it exercises |
|---|---|---|
| `hello` | `GET /` | The floor: routing and a one-field response model. |
| `validate` | `GET /items/42?q=foobar&limit=20` | `Path(ge=1)`, `Query(min_length=3, max_length=50)`, `Query(ge=1, le=100)` with a default, response model. |
| `nested` | `POST /orders` (a 465-byte body) | A nested JSON body (customer, address, 5 line items, optional note) with string, pattern and numeric constraints, validated, then returned through a response model. |
| `di` | `GET /di?tenant=acme` | Three levels of dependencies (service, repo, tenant), no cleanup, one of them also asked for by the handler (resolved once per request). |
| `jsonl` | `GET /jsonl` | A stream of 1000 validated rows as `application/jsonl` (about 60 KB). |
| `static` | `GET /static/blob.txt` | `StaticFiles` serving a 100 KB file. |

Both apps use the same names, constraints and response models. The Python
handlers and dependencies are `async def`, the fastest way to write FastAPI
for code that does not block (a plain `def` is moved to a thread pool).
Documentation routes are disabled on both sides.

## Running

```sh
scripts/bench-compare verify     # do both servers answer the same? (about 20 s)
scripts/bench-compare run        # verify, then measure; writes .harness/bench/<timestamp>/
make bench-compare               # the same as `run`
scripts/bench-compare report DIR # tables from the JSON files of an earlier run
scripts/bench-compare ceiling    # what the setup itself can do (loadgen against a trivial server)
scripts/bench-compare inproc     # the framework alone: one request through the ASGI app / App.ServeHTTP, no server
scripts/bench-compare profile nested   # CPU and allocation profile of the Go server under load
```

Needs `go`, [`uv`](https://docs.astral.sh/uv/) (it installs the pinned Python
packages into `.harness/bench/venv`) and `jq`. `wrk` and `oha` are not needed:
the load generator is `tools/bench/loadgen` (standard library only; see below).

Knobs (environment variables; defaults match the published results):

| variable | default | meaning |
|---|---|---|
| `CONNS` | `64 256` | concurrent keep-alive connections, one series each |
| `DURATION` | `30s` | measured time of one run |
| `WARMUP` | `3s` | traffic before each run that is not recorded |
| `RUNS` | `3` | runs per series (the report shows the median) |
| `CONFIGS` | `1p np` | `1p`: one process on one core (uvicorn `--workers 1`, `GOMAXPROCS=1`). `np`: all cores (uvicorn `--workers $CORES`; Go with its default `GOMAXPROCS`) |
| `CORES` | CPU count | uvicorn workers in the `np` configuration |
| `SCENARIOS` | all six | for example `"hello jsonl"` |
| `PORT` | `39000` | base port (Go `PORT`, FastAPI `PORT+1`, calibration `PORT+3`) |
| `OUT` | `.harness/bench/<timestamp>` | results directory |

A full run (2 configurations, 6 scenarios, 2 servers, 2 concurrencies, 3 runs
of 33 s) takes about 90 minutes. For a quick look:
`DURATION=5s RUNS=1 CONNS=64 CONFIGS=1p make bench-compare`.

The results directory holds `env.txt` (machine, versions, settings, load
average), `verify.txt`, one JSON file per run (the loadgen result plus `impl`,
`config`, `scenario`, `run`, `rss_kb`, `rss_idle_kb`, `load1`),
`ceiling.*.json`, `cpu.<impl>.<config>.<scenario>.json` (CPU time of the whole life of each server), `time.*.txt`, and `report.md`.

## Fairness

- Same machine, one server at a time, the same load generator, the same
  requests. `verify` checks first that both servers return the same status,
  media type, and body (JSON as values, JSONL line by line, other bodies byte
  for byte) for every request of `scenarios.tsv`; the run stops if they do not.
- `1p` compares one process on one core on each side (Go with `GOMAXPROCS=1`).
  `np` compares all cores: uvicorn with one worker per core (the usual way to
  use a multi-core machine with uvicorn), Go with one process.
- uvicorn runs with uvloop and httptools (what `uvicorn[standard]` installs),
  access log off, log level warning. The Go server runs with the same flags.
- Memory is the resident set size of the whole server process tree (all
  uvicorn workers), sampled after each run.

## The load generator

`tools/bench/loadgen` opens `-c` keep-alive connections, each with one
request in flight, speaks HTTP/1.1 directly on `net.Conn` (so that it costs a
few microseconds a request), and prints one JSON object: requests per second,
mean, min, p50, p90, p99, p99.9, max (from a log-linear histogram with at most
1.6% error), error count, and the count of responses with an unexpected status.

```sh
go run ./tools/bench/loadgen -url http://127.0.0.1:8000/ -c 64 -d 10s -warmup 2s
go run ./tools/bench/loadgen -url http://127.0.0.1:8000/orders -method POST -body '{"a":1}' -status 201
```

It is **closed-loop**: each connection sends the next request when the last one
is answered, so under overload the latency is understated (coordinated
omission). Read the percentiles as "at this concurrency". It also shares the
machine with the server, which sets a ceiling on the rate it can drive:
`scripts/bench-compare ceiling` measures that ceiling with a server that does
nothing (`tools/bench/ceiling`). Results near the ceiling say that the setup
was the limit, not the server.
