# Benchmarks

This page shows what the project has measured against FastAPI with uvicorn, and how far you can trust the numbers. They come from one shared development machine, so read them as an indication, not as a promise.

## What to take from this page { #what-to-take-from-this-page }

- FastAPI Go does not claim a fixed speed-up over FastAPI. The ratio depends on the scenario, on the machine, and on the operating system.
- On one process and one core, FastAPI Go served more requests per second than FastAPI with uvicorn in every scenario that was measured. In the main measurement, with one process, the ratio was between 1.3 and 5.8. Only the `jsonl` scenario was higher after an optimization: 12.8 to 13.2 in short alternating runs. Do not take any of these ratios as fixed, because they depend on the environment.
- For the light scenarios, most of the time is spent in the operating system and in `net/http`, not in the framework. That is why the ratio over HTTP is smaller than the ratio of the framework alone.
- The runs were not done on a quiet Linux machine. Until they are, treat every ratio as accurate to one digit at most.

/// warning | These numbers are not final
The machine was busy during every run, and it ran macOS. The absolute numbers, and the ratios, will be different on your machine. To get a number that applies to you, run the comparison on your own hardware with the commands in [Reproduce the comparison](#reproduce-the-comparison).
///

## The test set-up { #the-test-set-up }

Both servers run the same application, and the same load generator calls them one at a time. The Python application uses `async def` for every function and dependency, which is the fastest way to write FastAPI for code that does not block. Documentation routes are turned off in both applications.

| Item | Value |
|---|---|
| Date of the main run | 2026-12-24 |
| CPU and OS | Apple M5 Max (18 cores), macOS 27.2.1 (arm64) |
| Go | go1.26.2 |
| Python and packages | Python 3.13.6, fastapi 0.168.4, starlette 1.10.0, pydantic 2.14.4, uvicorn 0.58.0, uvloop 0.24.0, httptools 0.9.0 |
| Load generator | `tools/bench/loadgen`, which is part of the repository |
| Load on the machine | Not quiet. The load average at the start of the 144 runs of the main run had a median of 34, a minimum of 13, and a maximum of 71 (18 cores). |

The scenarios are:

| Name | Request | What it does |
|---|---|---|
| `hello` | `GET /` | Returns `{"message":"hello"}` through a response model. |
| `validate` | `GET /items/42?q=foobar&limit=20` | Validates one path parameter and two query parameters, and returns a response model. |
| `nested` | `POST /orders` (a 465-byte body) | Validates a nested JSON body with constraints on strings and numbers, and returns a response model. |
| `di` | `GET /di?tenant=acme` | Resolves three levels of dependencies. |
| `jsonl` | `GET /jsonl` | Streams 1000 validated lines of `application/jsonl` (about 60 KB). |
| `static` | `GET /static/blob.txt` | Serves a 100 KB file with `StaticFiles`. |

Before it measures anything, the harness sends 17 requests to both servers and compares the status code, the media type, and the body. These include the six requests above, a 404, a 405, and the body of a 422 response. The measurement starts only if all of them match. In the main run, all 17 matched byte for byte.

Each measurement uses keep-alive connections that send one request at a time. The main run used 64 and 256 connections, and the tables on this page use 64. A measurement warms up for 3 seconds, measures for 30 seconds, and repeats three times. The tables show the median. The configuration `1p` is one process on one core: uvicorn with `--workers 1`, and FastAPI Go with `GOMAXPROCS=1`.

## Results on one core { #results-on-one-core }

This is the main run of 2026-12-24, with 64 connections. The columns `FastAPI` and `FastAPI Go` are FastAPI with uvicorn, and FastAPI Go. The ratio is the requests per second of FastAPI Go divided by those of FastAPI. No request failed in any scenario.

| Scenario | FastAPI req/s | FastAPI Go req/s | Ratio | FastAPI p50 ms | FastAPI Go p50 ms | FastAPI p99 ms | FastAPI Go p99 ms |
|---|---:|---:|---:|---:|---:|---:|---:|
| `hello` | 16,917 | 46,722 | 2.8 | 3.62 | 1.36 | 6.85 | 2.46 |
| `validate` | 12,425 | 46,683 | 3.8 | 4.93 | 1.33 | 9.34 | 2.78 |
| `nested` | 12,339 | 24,317 | 2.0 | 5.18 | 2.66 | 10.1 | 4.80 |
| `di` | 11,651 | 42,813 | 3.7 | 5.70 | 1.46 | 10.4 | 2.91 |
| `jsonl` | 62 | 137 | 2.2 | 1040 | 455 | 1082 | 926 |
| `static` | 950 | 3,615 | 3.8 | 58.9 | 17.2 | 199 | 59.9 |

The memory of the server process (the resident set) was between 21 and 28 MB for FastAPI Go, and between 53 and 69 MB for FastAPI with uvicorn, with 64 connections.

### The size of the noise { #the-size-of-the-noise }

The same set-up was run again for 15 seconds on the same day. The result for `nested` was 22,408 req/s for FastAPI and 29,961 req/s for FastAPI Go, a ratio of 1.3. In the main run, FastAPI had 12,339 req/s for the same scenario. A busy machine can move a number by that much.

Over the 48 series of the main run, the spread between the best and the worst of the three repeats had a median of 14 percent of the median result, and it reached 450 percent in the worst series. Do not compare two numbers that are closer than that.

### After the optimizations { #after-the-optimizations }

After the main run, three scenarios were changed in FastAPI Go: the streaming response writes fewer chunks, the body decoder reads JSON in one pass, and the file response reaches `sendfile` now. The table below is a later run on the same machine, with 64 connections, 8 seconds, and two repeats. It alternates between FastAPI and FastAPI Go, so each pair was measured in the same period. The results were recorded in the repository on 2026-12-25. Do not put these numbers next to the table above to compute a new ratio, because the machine load was different.

| Scenario | FastAPI req/s | FastAPI Go req/s | Ratio |
|---|---:|---:|---:|
| `hello` | 16.6k to 17.1k | 46.9k to 56.5k | 2.7 to 3.3 |
| `nested` | 11.4k to 11.6k | 30.4k | 2.6 |
| `jsonl` | 63 | 806 to 831 | 12.8 to 13.2 |
| `static` | 1.0k to 1.1k | 4.0k to 4.2k | 3.7 to 4.2 |

The `jsonl` ratio is large because the response changed. FastAPI Go used to call `write` once for each of the 1000 lines. It now writes in larger pieces and flushes when the producer waits. The bytes of the response did not change, but the HTTP chunk boundaries can differ from those of FastAPI. See [Compatibility differences](../compatibility/differences.md).

## Framework cost without the server { #framework-cost-without-the-server }

To see the cost of the framework alone, the harness calls the application directly, without a server and without a network. FastAPI is called as an ASGI app. FastAPI Go is called through `App.ServeHTTP` with a response writer that keeps nothing. The values are microseconds for one request.

| Scenario | FastAPI | FastAPI Go | FastAPI Go allocations per request |
|---|---:|---:|---:|
| `hello` | 20.9 | 0.90 | 8 |
| `validate` | 41.6 | 1.21 | 13 |
| `nested` | 46.4 | 15.2 | 343 |
| `di` | 56.5 | 1.59 | 21 |

The `nested` row is from before the one-pass decoder. After it, the same benchmark takes between 10.4 and 11.3 µs and 66 allocations per request. The numbers vary by tens of percent between times of day, so they show the order of magnitude only.

The difference over HTTP is smaller than this table suggests. A CPU profile of `hello` over HTTP shows 94 percent of the time in the `read` and `write` system calls, and the framework code is below one percent. FastAPI with uvicorn pays the same floor. On macOS, a loopback connection has a high cost for each `read` and `write`, which limits the ratio of the light scenarios. The ratio on Linux has not been measured.

## What is not shown { #what-is-not-shown }

- **All cores.** The `np` configuration (uvicorn with 18 workers against one FastAPI Go process) is not shown, because it measures the limit of the test set-up. A server that does nothing reached only 70 to 80 thousand req/s with the same load generator, and the four light scenarios were already close to that limit.
- **A quiet Linux machine.** This measurement has not been done. The load generator also runs on the same machine as the servers.
- **Other ways to run FastAPI.** The workers of uvicorn were not tuned, a process manager such as gunicorn was not tried, and a faster JSON library was not used. FastAPI ran with its default response handling.
- **Latency under overload.** The load generator sends the next request only after it receives the answer, so it hides the delay that a fixed request rate would cause. Read p50 and p99 as the values at that number of connections.

## Micro-benchmarks { #micro-benchmarks }

The repository also has Go benchmarks for the parts: routing, decoding and validation, encoding, multipart parsing, and WebSocket frames. They report time and allocations for each operation, and several of them include `encoding/json` as a rough reference. They are not a comparison with FastAPI. Run them with:

```sh
make bench
```

The benchmark record has the list of benchmarks, the baseline numbers, and how to read them. The text is in Japanese: [benchmark record](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/benchmarks.md) (Japanese).

## Reproduce the comparison { #reproduce-the-comparison }

You need Go, uv, and jq. The first command checks that both servers return the same answers. The second one runs the whole comparison, which takes about 90 minutes:

```sh
scripts/bench-compare verify
make bench-compare
```

To measure the limit of the test set-up itself, and the cost of the framework alone, run:

```sh
scripts/bench-compare ceiling
scripts/bench-compare inproc
```

The results are written to a new directory with a timestamp in its name. Set `OUT` to choose the directory. They are not committed. For the settings you can change, and for the structure of the result files, read the [benchmark record](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/benchmarks.md) (Japanese) and the [README of the bench directory](https://github.com/shibuiwilliam/fastapi-go/blob/main/bench/README.md).
