#!/usr/bin/env bash
# Runs the Autobahn TestSuite (fuzzingclient) against the echo server of
# compat/autobahn and fails unless every case is OK, NON-STRICT or
# INFORMATIONAL (docs/conformance-websocket.md).
#
# Needs docker. The echo server is cross-compiled for the docker host's
# architecture and runs in a container on a private docker network next to the
# testsuite container (crossbario/autobahn-testsuite), which reaches it as
# ws://echo:9001. Both containers on one network, not the host's port: Docker
# Desktop's port forwarding between a container and the host drops connections
# at random during a long run ("User timeout caused connection failure"), and
# the same on Linux costs nothing.
#
# Environment:
#   AUTOBAHN_SPEC          "full" (default: cases 1-10, 12, 13) or "quick" (the
#                          spec without case 9 and the long 12.* / 13.* series)
#   AUTOBAHN_REPORTS       report directory (default compat/autobahn/reports)
#   AUTOBAHN_IMAGE         the testsuite image (default crossbario/autobahn-testsuite)
#   AUTOBAHN_PLATFORM      its platform (default linux/amd64: the image has no
#                          arm64 build and runs under emulation on arm64 hosts)
#   AUTOBAHN_SERVER_IMAGE  the image the echo binary runs in (default alpine:3.20)
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

SPEC="${AUTOBAHN_SPEC:-full}"
REPORTS="${AUTOBAHN_REPORTS:-compat/autobahn/reports}"
IMAGE="${AUTOBAHN_IMAGE:-crossbario/autobahn-testsuite}"
PLATFORM="${AUTOBAHN_PLATFORM:-linux/amd64}"
SERVER_IMAGE="${AUTOBAHN_SERVER_IMAGE:-alpine:3.20}"

case "$SPEC" in
full) SPEC_FILE=fuzzingclient.json ;;
quick) SPEC_FILE=fuzzingclient-quick.json ;;
*) echo "autobahn: AUTOBAHN_SPEC must be full or quick, got '$SPEC'" >&2; exit 2 ;;
esac
command -v docker >/dev/null || { echo "autobahn: docker is required" >&2; exit 1; }

case "$(docker info --format '{{.Architecture}}')" in
x86_64 | amd64) GOARCH=amd64 ;;
aarch64 | arm64) GOARCH=arm64 ;;
*) echo "autobahn: unsupported docker architecture '$(docker info --format '{{.Architecture}}')'" >&2; exit 1 ;;
esac

WORK="$(mktemp -d)"
NET="fastapi-go-autobahn-$$"
SERVER="$NET-echo"
cleanup() {
	docker rm -f "$SERVER" >/dev/null 2>&1 || true
	docker network rm "$NET" >/dev/null 2>&1 || true
	rm -rf "$WORK"
}
trap cleanup EXIT

echo "autobahn: building the echo server (linux/$GOARCH)"
CGO_ENABLED=0 GOOS=linux GOARCH="$GOARCH" go build -o "$WORK/echo" ./compat/autobahn
chmod 755 "$WORK" "$WORK/echo"

docker network create "$NET" >/dev/null
docker run -d --name "$SERVER" --network "$NET" --network-alias echo \
	-v "$WORK:/app:ro" "$SERVER_IMAGE" /app/echo -host 0.0.0.0 -port 9001 >/dev/null
for _ in $(seq 1 100); do
	if docker logs "$SERVER" 2>&1 | grep -q "Uvicorn running on"; then break; fi
	[ "$(docker inspect -f '{{.State.Running}}' "$SERVER")" = true ] || {
		echo "autobahn: the echo server exited:" >&2
		docker logs "$SERVER" >&2
		exit 1
	}
	sleep 0.1
done
echo "autobahn: echo server is up"

rm -rf "$REPORTS"
mkdir -p "$REPORTS"
REPORTS_ABS="$(cd "$REPORTS" && pwd)"

echo "autobahn: running fuzzingclient ($SPEC_FILE)"
# The suite exits 0 whatever the results are (and stops at a connection failure);
# check/ decides, knowing how many cases were to run.
set +e
docker run --rm --platform "$PLATFORM" --network "$NET" \
	-v "$ROOT/compat/autobahn/$SPEC_FILE:/config/fuzzingclient.json:ro" \
	-v "$REPORTS_ABS:/reports" \
	"$IMAGE" wstest -m fuzzingclient -s /config/fuzzingclient.json 2>&1 | tee "$WORK/wstest.log"
RC=${PIPESTATUS[0]}
set -e
[ "$RC" = 0 ] || { echo "autobahn: wstest exited with $RC" >&2; exit 1; }

echo "autobahn: server log:"
docker logs "$SERVER" 2>&1 | sed 's/^/  /'

# "Cases = ['1.1.1', ...]" is the list the suite was asked to run.
EXPECTED="$(grep -m1 '^Cases = ' "$WORK/wstest.log" | grep -o "'[0-9][0-9.]*'" | wc -l | tr -d ' ')"
go run ./compat/autobahn/check -expected "$EXPECTED" "$REPORTS/clients/index.json"
echo "autobahn: HTML report: $REPORTS/clients/index.html"
