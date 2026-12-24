#!/usr/bin/env bash
# Runs h2spec (https://github.com/summerwind/h2spec, via docker) against
# uvicorn.Run in cleartext HTTP/2 (prior knowledge) and over TLS (ALPN h2).
# Needs docker. Output goes to $H2SPEC_OUT.<mode>.txt (default: .harness/h2spec).
# Results are recorded in docs/conformance.md.
set -euo pipefail
cd "$(dirname "$0")/.."
command -v docker >/dev/null || { echo "docker is not installed" >&2; exit 2; }
docker info >/dev/null 2>&1 || { echo "docker is not running" >&2; exit 2; }
mkdir -p .harness
export H2SPEC_OUT="${H2SPEC_OUT:-$PWD/.harness/h2spec}"
exec go test -tags conformance -count=1 -run '^TestH2Spec$' -v -timeout 20m ./uvicorn/
