# tools/bench

Development-only helpers for performance measurement (CLAUDE.md section 14: a
performance claim needs a benchmark result). The method and the recorded
baseline are in `docs/benchmarks.md`.

| path | purpose |
|---|---|
| `benchmedian/` | Summarises repeated `go test -bench` output as median / min..max (stdlib stand-in for `benchstat`) |
| `loadgen/` | Closed-loop HTTP load generator (stdlib), the fallback when `wrk`/`oha`/`hey` are not installed |
| `python/` | The reference FastAPI + uvicorn app and its uv-locked environment |
| `run.sh` | Starts a server, runs the scenarios against it, writes JSON to `.harness/bench/<timestamp>/` |

## Endpoint spec

The Python app (`python/app.py`) and the Go server (written in P13-01) must
serve exactly these:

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

# Both sides, once the Go server exists (P13-01)
GO_SERVER_CMD='go run ./examples/bench -port {port}' tools/bench/run.sh both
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
