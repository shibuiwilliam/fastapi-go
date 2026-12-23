#!/usr/bin/env bash
# Load comparison driver (development only): FastAPI + uvicorn against a Go server.
#
#   tools/bench/run.sh python                 # Python FastAPI + uvicorn only
#   GO_SERVER_CMD='go run ./examples/bench -port {port}' tools/bench/run.sh go
#   GO_SERVER_CMD=... tools/bench/run.sh both
#
# The Go server does not exist yet (P13-01 builds it), so GO_SERVER_CMD has no
# default and "go"/"both" refuse to run without it. The command must serve the
# four endpoints of tools/bench/README.md on {port}.
#
# Environment (defaults in brackets):
#   CONNS [64]   concurrent connections        DURATION [10s]  measurement time
#   WARMUP [3s]  warm-up, not measured         WORKERS [1]     Python uvicorn --workers
#   PORT [18000] port for the server under test
#   OUT [.harness/bench/<timestamp>]  where the JSON results go
#
# Load tool: wrk if installed, else the Go load generator in tools/bench/loadgen.
# Run on a quiet machine, and never against a loaded CI runner: numbers taken
# while other processes compete for cores are not a baseline.
set -euo pipefail

target="${1:-}"
case "$target" in python | go | both) ;; *)
	echo "usage: $0 python|go|both" >&2
	exit 2
	;;
esac

root="$(cd "$(dirname "$0")/../.." && pwd)"
conns="${CONNS:-64}" duration="${DURATION:-10s}" warmup="${WARMUP:-3s}" workers="${WORKERS:-1}" port="${PORT:-18000}"
out="${OUT:-$root/.harness/bench/$(date +%Y%m%d-%H%M%S)}"
mkdir -p "$out"

if [[ "$target" != python && -z "${GO_SERVER_CMD:-}" ]]; then
	echo "GO_SERVER_CMD is not set. The Go server is a later task (P13-01); until then run: $0 python" >&2
	exit 2
fi
command -v uv >/dev/null || [[ "$target" == go ]] || { echo "uv is required for the Python server (https://docs.astral.sh/uv/)" >&2; exit 1; }

loadgen="$out/loadgen"
(cd "$root" && go build -o "$loadgen" ./tools/bench/loadgen)

pid=""
cleanup() { [[ -n "$pid" ]] && kill "$pid" 2>/dev/null && wait "$pid" 2>/dev/null || true; }
trap cleanup EXIT

wait_up() { # wait_up <url>: poll for up to 30s
	for _ in $(seq 60); do
		curl -fsS "$1" >/dev/null 2>&1 && return 0
		sleep 0.5
	done
	echo "server did not come up at $1" >&2
	return 1
}

# scenarios: name|method|path|body|expected status
scenarios=(
	'health|GET|/health||200'
	'item-get|GET|/items/42?q=abc||200'
	'items-list-100|GET|/items?limit=100||200'
	'item-create|POST|/items|{"name":"widget","price":12.5,"tags":["a","b"],"tax":0.5}|201'
	'item-422|GET|/items/abc||422'
)

run_scenarios() { # run_scenarios <label>
	local label="$1" s name method path body status
	for s in "${scenarios[@]}"; do
		IFS='|' read -r name method path body status <<<"$s"
		echo "== $label / $name" >&2
		"$loadgen" -name "$label/$name" -url "http://127.0.0.1:$port$path" -method "$method" -body "$body" \
			-status "$status" -c "$conns" -d "$duration" -warmup "$warmup" >"$out/$label-$name.json"
		cat "$out/$label-$name.json"
	done
}

start_python() {
	(cd "$root/tools/bench/python" && exec uv run --frozen uvicorn app:app --port "$port" --workers "$workers" --log-level warning --no-access-log) &
	pid=$!
	wait_up "http://127.0.0.1:$port/health"
}

start_go() {
	# shellcheck disable=SC2086
	(cd "$root" && exec ${GO_SERVER_CMD//\{port\}/$port}) &
	pid=$!
	wait_up "http://127.0.0.1:$port/health"
}

{
	echo "date: $(date -u +%FT%TZ)"
	echo "uname: $(uname -srm)"
	echo "go: $(go version)"
	echo "conns=$conns duration=$duration warmup=$warmup workers=$workers"
	(cd "$root/tools/bench/python" && uv run --frozen python -c 'import fastapi, uvicorn, sys; print("python", sys.version.split()[0], "fastapi", fastapi.__version__, "uvicorn", uvicorn.__version__)') 2>/dev/null || true
} >"$out/env.txt"

if [[ "$target" == python || "$target" == both ]]; then
	start_python
	run_scenarios python
	cleanup
	pid=""
fi
if [[ "$target" == go || "$target" == both ]]; then
	start_go
	run_scenarios go
	cleanup
	pid=""
fi
echo "results: $out" >&2
