.DEFAULT_GOAL := help
SHELL := /bin/bash

# Pinned reference implementations (see CLAUDE.md section 2).
FASTAPI_SHA   := 7cc661ea2f63568045e62e654fb1f5dc7beabc71
STARLETTE_SHA := a82d6354056b4a4e6454d95868677077b7fbb60d
UVICORN_SHA   := 2a9369d442e16d565f51f70d3520dfd7cfcbc87b
# pydantic v2.14.4 (bundles pydantic-core 2.50.5 under pydantic-core/).
PYDANTIC_SHA  := 1642a816171707dd8c58da6fff8061a59348402c

.PHONY: help test lint bench cover fmt ref compat

help: ## Show targets
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-10s %s\n", $$1, $$2}'

test: ## go test -race ./...
	go test -race ./...

lint: ## golangci-lint run
	golangci-lint run ./...

bench: ## Run benchmarks
	go test -run='^$$' -bench=. -benchmem ./...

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

compat: ## Differential tests against Python FastAPI (not yet available: P0-06)
	@echo "compat harness is not implemented yet (PLAN.md P0-06)" >&2; exit 1
