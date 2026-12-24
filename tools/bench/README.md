# tools/bench

Development-only helpers for performance measurement (CLAUDE.md section 14: a
performance claim needs a benchmark result). The method and the recorded
baseline are in `docs/benchmarks.md`.

| path | purpose |
|---|---|
| `benchmedian/` | Summarises repeated `go test -bench` output as median / min..max (stdlib stand-in for `benchstat`) |
| `loadgen/` | Closed-loop HTTP/1.1 load generator (stdlib; raw `net.Conn`, log-linear latency histogram with p50/p90/p99/p99.9, error counts, warm-up). Used when `wrk`/`oha`/`hey` are not installed, which is the case on the development machine. Usage in `bench/README.md` |
| `verify/` | Sends the requests of `bench/scenarios.tsv` to two servers and compares status, media type and body |
| `benchreport/` | Turns the JSON results of a comparison run into Markdown tables (median over runs, go / py ratio) |
| `ceiling/` | A server that does nothing but write a fixed response: the ceiling of the load generator and loopback |
| `python/`, `run.sh` | The first, smaller harness (5 scenarios, Python side only). **Superseded** by `bench/` and `scripts/bench-compare` (P13-01), which run the six scenarios on both servers; kept because `run.sh` is still a handy way to start only the Python app |

## Endpoint spec

This section describes the first harness (`python/app.py`, `run.sh`). The
current comparison (P13-01) is in `bench/` (`bench/README.md`,
`bench/scenarios.tsv`); it supersedes this one.

The Python app (`python/app.py`) serves exactly these:

| scenario | request | response |
|---|---|---|
| `health` | `GET /health` | 200 `{"status":"ok"}` |
| `item-get` | `GET /items/42?q=abc` | 200 `Item` (`id:int`, `name`, `price:float`, `tags:[str]`, `tax:float\|null`); `item_id` int path param, `q` optional string with `max_length=50` |
| `items-list-100` | `GET /items?limit=100` | 200 list of 100 `Item`; `limit` int, `ge=1`, `le=1000`, default 100 |
| `item-create` | `POST /items` with `{"name":"widget","price":12.5,"tags":["a","b"],"tax":0.5}` | 201 `Created` (the fields plus `total = price + (tax or 0)`); `name` length 1..50, `price > 0` |
| `item-422` | `GET /items/abc` | 422 `{"detail":[{"type":"int_parsing","loc":["path","item_id"],...}]}` |

## Running

```sh
# Python side only (works today; needs uv, fetches packages on first use)
tools/bench/run.sh python

# The comparison of both sides: scripts/bench-compare (see bench/README.md)
```

Knobs are environment variables (`CONNS`, `DURATION`, `WARMUP`, `WORKERS`,
`PORT`, `OUT`); see the header of `run.sh`. For a fair comparison:

- run on a quiet machine, the same machine for both servers, one after the other;
- give Python the same number of cores as Go (`WORKERS`), and say so in the result;
- use the same connection count and keep-alive behaviour on both sides;
- repeat the run and report the median.

`loadgen` is closed-loop: the offered load follows the server, so it understates
latency under overload (coordinated omission). Quote its percentiles only as
"at this concurrency". For tail-latency claims use a fixed-rate tool.

## Benchmark medians

```sh
go test -run='^$' -bench=. -benchmem -count=6 ./schema/ > /tmp/schema.txt
go run ./tools/bench/benchmedian /tmp/schema.txt
```
