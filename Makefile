.DEFAULT_GOAL := help
SHELL := /bin/bash

# Pinned reference implementations (see CLAUDE.md section 2).
FASTAPI_SHA   := 7cc661ea2f63568045e62e654fb1f5dc7beabc71
STARLETTE_SHA := a82d6354056b4a4e6454d95868677077b7fbb60d
UVICORN_SHA   := 2a9369d442e16d565f51f70d3520dfd7cfcbc87b
# pydantic v2.14.4 (bundles pydantic-core 2.50.5 under pydantic-core/).
PYDANTIC_SHA  := 1642a816171707dd8c58da6fff8061a59348402c

.PHONY: vet-module examples-modules help test lint bench bench-quick bench-median cover fmt ref compat compat-ref generate facade-check fmt-check verify verify-quick fuzz-short harness docs docs-serve docs-lock docs-screenshots docs-check docs-ref docs-smoke

help: ## Show targets
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-13s %s\n", $$1, $$2}'

test: ## go test -race ./...
	go test -race ./...

lint: ## golangci-lint run
	golangci-lint run ./...

fuzz-short: ## Fuzz every Fuzz* target for FUZZTIME (default 5s) each; PKGS=./schema/... limits it, FUZZ_FILTER=regexp selects names (not part of verify)
	FUZZTIME=$(or $(FUZZTIME),5s) ./scripts/fuzz-short $(or $(PKGS),./...)

bench: ## Run benchmarks
	go test -run='^$$' -bench=. -benchmem ./...

bench-quick: ## Run every benchmark once-ish (smoke test, ~15s)
	go test -run='^$$' -bench=. -benchmem -benchtime=100x ./...

bench-median: ## Median of -count=6 runs (go run ./tools/bench/benchmedian)
	go test -run='^$$' -bench=. -benchmem -count=6 ./... | go run ./tools/bench/benchmedian

.PHONY: bench-compare
bench-compare: ## Load comparison with FastAPI + uvicorn (needs uv, jq; ~80 min; see docs/benchmarks.md section 10; knobs: CONNS DURATION RUNS CONFIGS SCENARIOS)
	./scripts/bench-compare run

cover: ## Coverage report (coverage.out, coverage.html)
	go test -race -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out -o coverage.html

fmt: ## gofmt (and goimports when installed)
	gofmt -w .
	@if goimports -h >/dev/null 2>&1; then goimports -w .; else echo 'goimports unavailable; skipped'; fi

ref: ## Clone/update reference implementations into .ref/ at pinned commits
	@set -e; \
	sync() { dir=".ref/$$1"; url="$$2"; sha="$$3"; \
	  if [ ! -d "$$dir/.git" ]; then git init -q "$$dir"; git -C "$$dir" remote add origin "$$url"; fi; \
	  if [ "$$(git -C "$$dir" rev-parse HEAD 2>/dev/null)" != "$$sha" ]; then \
	    git -C "$$dir" fetch -q --depth 1 origin "$$sha"; git -C "$$dir" checkout -q --detach FETCH_HEAD; fi; \
	  echo "$$1 @ $$(git -C "$$dir" rev-parse --short HEAD)"; }; \
	mkdir -p .ref; \
	sync fastapi   https://github.com/fastapi/fastapi.git   $(FASTAPI_SHA); \
	sync starlette https://github.com/Kludex/starlette.git  $(STARLETTE_SHA); \
	sync uvicorn   https://github.com/Kludex/uvicorn.git    $(UVICORN_SHA); \
	sync pydantic  https://github.com/pydantic/pydantic.git $(PYDANTIC_SHA); \
	if [ ! -e .ref/pydantic-core ]; then ln -s pydantic/pydantic-core .ref/pydantic-core; fi; \
	echo "pydantic-core -> $$(readlink .ref/pydantic-core)"

compat: ## Regenerate goldens with Python FastAPI (needs uv), then go test ./compat/...
	@command -v uv >/dev/null || { echo "uv is required for 'make compat' (https://docs.astral.sh/uv/)" >&2; exit 1; }
	cd compat/python && uv run --frozen python -I gen.py
	go test -race -count=1 ./compat/...

compat-ref: ## Run FastAPI's own tests/test_tutorial (from .ref) for the pages in compat/cases against the FastAPI that makes the goldens (needs uv and make ref)
	@command -v uv >/dev/null || { echo "uv is required for 'make compat-ref' (https://docs.astral.sh/uv/)" >&2; exit 1; }
	cd compat/python && uv run --frozen --group ref-tests python -I check_ref_tests.py

generate: ## Regenerate generated sources (schema's UnionN first, then the root facade and tools/facadegen/surface.txt)
	go generate ./schema
	go generate .

facade-check: ## Fail if the root facade, the root file set or the API surface snapshot is stale
	go run ./tools/facadegen -check

fmt-check: ## Fail if a Go file is not gofmt-formatted (does not rewrite)
	@./scripts/fmt-check

vet-module: ## Vet, test and lint the nested module cmd/fastapi-go-vet (D-093)
	cd cmd/fastapi-go-vet && go vet ./... && go test -race -count=1 ./... && golangci-lint run --config ../../.golangci.yml ./...

# Examples that need a driver or another dependency have a go.mod of their own (CLAUDE.md
# section 12), so "go test ./..." of the root module skips them. Each one is checked in
# its own module. The first run needs the module cache (or the network).
examples-modules: ## Vet, test and lint every example that has its own go.mod (examples/*/go.mod)
	@set -e; for mod in examples/*/go.mod; do \
	  [ -e "$$mod" ] || continue; \
	  dir=$$(dirname "$$mod"); echo "== $$dir"; \
	  (cd "$$dir" && test -z "$$(gofmt -l .)" && go vet ./... && go test -race -count=1 ./... && golangci-lint run --config ../../.golangci.yml ./...); \
	done

verify: fmt-check facade-check docs-check ## Full verification: gofmt check, facade check, docs check, vet, build, test -race, lint, plan lint
	go vet ./...
	go build ./...
	go test -race ./...
	golangci-lint run ./...
	$(MAKE) vet-module
	$(MAKE) examples-modules
	./scripts/harness plan lint

verify-quick: ## Fast verification of changed packages only (gofmt, vet, build, test)
	@./scripts/verify-quick

harness: ## Build the harness CLI into .harness/bin/harness
	@mkdir -p .harness/bin
	go build -o .harness/bin/harness ./tools/harness

# Documentation site (docs/design/public-docs.md section 3.4). docs-check needs
# only Go and is part of verify. The others need uv (https://docs.astral.sh/uv/)
# and network access for the first "uv sync"; like "make compat" they are for
# development and CI, not for verify.
DOCS_LANG ?= en

docs-check: ## Check the documentation sources (docsref: the API index of reference/ is current; docscheck: includes, links, nav, pages, compatibility matrix, README code blocks, internal IDs, make targets; Go only)
	go run ./tools/docsref -check
	go run ./tools/docscheck

docs-ref: ## Regenerate the API index of site/docs/en/reference/<package>.md from godoc (run after changing a doc comment or the public API)
	go run ./tools/docsref

docs-smoke: ## Run the steps of the public pages in a new empty module (Quick Start, First Steps, setup and workflow commands, examples tests); DOCS_SMOKE_NETWORK=1 adds the published-module checks (scripts/docs-smoke; needs Go, curl, make)
	./scripts/docs-smoke

docs: docs-check ## Build the site into site/build/html with MkDocs --strict, one build per language (needs uv)
	@command -v uv >/dev/null || { echo "uv is required for 'make docs' (https://docs.astral.sh/uv/)" >&2; exit 1; }
	cd site && uv sync --locked
	go run ./tools/docsmacro stage
	@set -e; for lang in $$(go run ./tools/docsmacro langs); do \
	  echo "mkdocs build ($$lang)"; \
	  (cd site && uv run --locked mkdocs build --strict -f build/stage/$$lang/mkdocs.yml); \
	done

docs-serve: ## Serve the site with live reload on 127.0.0.1:8008; DOCS_LANG=ja for another language (needs uv)
	@command -v uv >/dev/null || { echo "uv is required for 'make docs-serve' (https://docs.astral.sh/uv/)" >&2; exit 1; }
	cd site && uv sync --locked
	@mkdir -p site/build
	go build -o site/build/docsmacro ./tools/docsmacro
	site/build/docsmacro stage -lang $(DOCS_LANG)
	@set -e; site/build/docsmacro stage -lang $(DOCS_LANG) -watch >site/build/stage-watch.log 2>&1 & watcher=$$!; \
	trap 'kill $$watcher 2>/dev/null' EXIT INT TERM; \
	cd site && uv run --locked mkdocs serve -f build/stage/$(DOCS_LANG)/mkdocs.yml --dev-addr 127.0.0.1:8008

docs-lock: ## Re-resolve site/uv.lock (first update exclude-newer and the == pins by the 14-day rule, public-docs.md section 3.2; then make docs)
	@command -v uv >/dev/null || { echo "uv is required for 'make docs-lock' (https://docs.astral.sh/uv/)" >&2; exit 1; }
	cd site && uv lock

docs-screenshots: ## Regenerate the screenshots of PAGE=<page> (all when empty; needs uv and a Playwright browser; not run in CI)
	@command -v uv >/dev/null || { echo "uv is required for 'make docs-screenshots' (https://docs.astral.sh/uv/)" >&2; exit 1; }
	uv run --project site --locked --group screenshots python -I site/screenshots/run.py $(PAGE)

.PHONY: autobahn
autobahn: ## Run the Autobahn TestSuite (fuzzingclient) against the WebSocket echo server (needs docker; AUTOBAHN_SPEC=quick skips the long cases; not part of verify)
	./scripts/autobahn.sh
