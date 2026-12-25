# CLAUDE.md - FastAPI Go

This file is guidance for Claude (and human developers) working in this repository.
It sets out the project's purpose, design, conventions, and working procedures. **Plans, tasks, and progress are managed in `PLAN.md`** (this file does not record progress).
When the design changes, update this file and the decision log in `PLAN.md` at the same time.

**Development is done with Claude Code sub-agents.** The main session acts as the orchestrator and assigns models according to the task category (assignment: §15.1, operation: §15, development harness: §16).

## How to read the documents

This file is read automatically by every agent on every run, so it holds **only the rules that are always needed**. For anything else, first read the sections listed under "Reference" in the brief. If that is not enough, search the table below and the index [`docs/README.md`](docs/README.md), and read **only the relevant section of the relevant file** (full-text `@` imports are not used. For the structure design, see [`docs/design/doc-structure.md`](docs/design/doc-structure.md)).
Sections §1, §2, §4 to §9, §11, §15, and §16 have been moved, and only **headings with the same numbers and their key points** are kept here. The destinations also use the original section numbers, so a reference such as "CLAUDE.md §16.7" can be looked up at the same number in the destination.

| When | Read first |
|---|---|
| Public API, tags, DI, responses, errors | `docs/design/api.md` (authority), the matching sections of `docs/reference/*.md`, and the original source in `.ref/` |
| Package layout, processing layers, goroutines | `docs/design/architecture.md` §4, §7 |
| Where files go, layers of implementation packages (`core/…`), facade generation | `docs/design/layout.md` §2.4, §3.2, §3.6, §4 |
| `schema/` (validation, error messages, JSON Schema) | `docs/reference/pydantic.md` §0.3 (reference points by task) |
| uvicorn / GraphQL / gRPC | `docs/reference/uvicorn.md`, `docs/design/graphql.md`, `docs/design/grpc.md` |
| Task operation, changes to the harness | `docs/harness/orchestration.md`, `docs/harness/design.md` |

## 1. Purpose

FastAPI Go is a REST API framework that re-implements in Go Python's **FastAPI** (and its base Starlette and Pydantic) and the ASGI server **uvicorn**.
It keeps the features, extensibility, and developer experience of FastAPI, where declaring types alone gives you validation, DI, OpenAPI 3.1, and Swagger UI / ReDoc, and combines them with Go's strengths (true parallelism with goroutines, static types and generics, compilation at startup, and a single binary). It includes a uvicorn-equivalent server (the `uvicorn` package), and GraphQL and gRPC that run on the same model, DI, and validation as REST. For the full text, see [`docs/design/architecture.md`](docs/design/architecture.md) §1.

**Definition of success**: (1) Code equivalent to each page of the official FastAPI documentation (tutorial, advanced) can be written, and for the same request the status, the JSON (including 422), the main headers, and the OpenAPI match. (2) Throughput and latency are much better than FastAPI + uvicorn (the target is 10 times or more in representative benchmarks). (3) It is natural for Go developers (`net/http` compatible, `context.Context`, `error`, and complete with only `go build` / `go test`).

### Non-goals
- Source compatibility with Python code, and interoperability with Python runtime environments.
- Reproducing the ASGI protocol itself. In Go, `http.Handler` plays the role of ASGI.
- Pydantic v1 compatibility.
- Deprecated FastAPI / Starlette APIs (`on_event`, `example=`, `regex=`, `ORJSONResponse`, `routes=`, etc.).
- Imitating Python-specific implementation tricks (threadpool, anyio, ContextVar tricks, etc.).

## 2. Reference implementations

The authority for implementation is **the source code and tests of the reference implementations, not the documents**.

| Reference | Version | commit | Main corresponding part of this project |
|---|---|---|---|
| fastapi/fastapi | 0.168.4 | `7cc661e` (2026-12-22) | Root package `fastapi`, `openapi/`, `security/`, `fastapitest/` |
| Kludex/starlette | 1.10.x | `a82d635` (2026-12-19) | `internal/routing`, Request/Response, `middleware/`, `staticfiles/`, `templating/` |
| Kludex/uvicorn | 0.54 or later | `2a9369d` (2026-12-19) | `uvicorn/` |
| pydantic/pydantic (pydantic-core is the `pydantic-core/` subtree of the same repository; `.ref/pydantic-core` is a symlink to it) | 2.14.4 (pydantic-core 2.50.5) | `1642a81` (2026-11-19) | `schema/` (error types and messages, JSON Schema generation) |

- **Reference sources** are placed in `.ref/` (ignored by git, **read-only**. Obtain and update with `make ref`). **Research notes** (`docs/reference/*.md`) are convenient summaries. **When implementing details of behavior, always re-check against the original source in `.ref/`.** For the scope of each note and the older procedure for obtaining them, see [`docs/README.md`](docs/README.md) §2.
- The current version of FastAPI differs greatly from older knowledge (lazy include_router, `Depends(scope=..., max_concurrency=...)`, body limit, JSONL / SSE, and others). For the differences, see `docs/reference/fastapi-core.md` §0.

## 3. Design principles

1. **Observable behavior matches FastAPI; the shape of the API is Go-like.**
   - The priority order for compatibility is as follows.
     1. HTTP status
     2. Response JSON (especially the 422 `{"detail":[{"type","loc","msg","input","ctx"}]}`)
     3. Headers
     4. OpenAPI JSON
     5. Log format
   - The API follows Go conventions. Where this does not conflict, it uses FastAPI names (`APIRouter`, `HTTPException`, `BackgroundTasks`, `UploadFile`, etc.).
2. **The type is the single source of truth.** From one declaration of a Go struct and its tags, the following are generated.
   - Input extraction and validation
   - Serialization
   - JSON Schema / OpenAPI
   - DI graph
   - GraphQL schema
   - protobuf descriptors
3. **Resolve everything at startup, and keep reflection to a minimum on the hot path.**
   - Compile the following in `App.Build()` (it runs automatically on the first request, in `uvicorn.Run`, in TestClient, or on OpenAPI output).
     - Route table
     - Dependency graph
     - Codecs
     - OpenAPI
   - Report definition errors together at startup (fail fast).
4. **Native to net/http.**
   - `*fastapi.App` implements `http.Handler`.
   - Any `http.Handler` (chi, gin, existing code) can be mounted.
   - Any `func(http.Handler) http.Handler` middleware can be used.
   - `uvicorn` can serve any `http.Handler`.
5. **Semantics are deterministic by default, and parallelism is explicit.**
   - The default order of execution, order of errors, and order of cleanup are the same as FastAPI.
   - Parallelization with goroutines is done opt-in or automatically, where its effect is clear (§7).
6. **Keep dependencies minimal.** The core (the root package and `core/`, `internal/`, `schema/`, `openapi/`, `security/`, `middleware/`, `uvicorn/`, and others) uses **only the standard library** (§12).
7. **Return errors as values.**
   - Handlers and providers return `error`.
   - Panics during request handling are recovered at the ServerError layer and turned into 500.
   - Use panic only for programming errors that are locally detected at registration time (such as an invalid tag; the same idea as `regexp.MustCompile`).
   - Cross-cutting definition errors (missing providers, cycles, scope violations) are returned together as `error` by `Build()`.

## 4. Architecture

The full text (including diagrams) is in [`docs/design/architecture.md`](docs/design/architecture.md) §4 (same section number). Key points:
### 4.1 Layer mapping
uvicorn → `uvicorn/`, ASGI → `net/http` (`http.Handler`), Starlette → `core` (Request/WebSocket), `core/datastructures`, `core/responses`, `internal/routing`, `middleware/`, `staticfiles/`, `templating/`, Pydantic → `schema/`, FastAPI → `core`, `core/di`, `core/exceptions`, `internal/params`, `internal/depgraph`, `openapi/`, `security/`, `fastapitest/`. All public names are provided by the facade in the root `fastapi` (`core/…` are implementation packages).
### 4.2 Directory layout (target)
The root package `fastapi` is the facade for the public API. It contains only `doc.go` and the four files generated by `tools/facadegen` from `tools/facadegen/api.txt` (type aliases and function wrappers). Do not add hand-written Go files or tests to the root (D-059, D-061). The types and functions that the root re-exports are placed in the public implementation packages `core` (App, APIRouter, options, route registration, resolution, and Mount, Request/WebSocket, the pipeline, lifespan) and `core/datastructures`, `core/responses`, `core/exceptions`, and `core/di`. The engine parts are placed in `internal/` (`conninfo`, `params`, `depgraph`. `dispatch` is optional in S6 and not yet done). For the layers and the direction of dependencies, see [`docs/design/layout.md`](docs/design/layout.md) §3. `core/…` is an implementation package with no compatibility guarantee. Users and packages such as `security/` import only the root (D-060; depguard). When adding a public API, write it in an implementation package, add it to the list, and run `make generate` (the root, after the generation of `schema`). Core: `schema/`, `openapi/`, `security/`, `middleware/`, `staticfiles/`, `templating/`, `fastapitest/`, `settings/`, `uvicorn/`, `core/`, `internal/` (the above, plus `reflectx`, `routing`, `wsproto`, `multipart`, `jsonx`, `exitstack`, and others). Extensions: `telemetry/`, `graphql/`, `grpcx/`, `cmd/fastapi-go/`. For development: `examples/` (one directory per tutorial page), `compat/`, `docs/`, `tools/harness/`, `tools/facadegen/`, `scripts/harness`, `.claude/`. Public documentation: `site/` (Markdown, multiple languages, mkdocs configuration. `site/build/` is gitignored. English first, with Japanese added. D-072), `tools/docsmacro/` (expansion of staging and inclusion), `tools/docscheck/` (machine checks C01 to C17), `tools/docsref/` (generates an index of identifiers in `reference/` from godoc. `make docs-ref`. Regenerate when the public API or doc comments change. D-114), `tools/internal/docsfmt/` (shared parser). `.harness/` and `.ref/` are gitignored.
### 4.3 Request flow
uvicorn.Server → ServerError (outermost) → ExceptionTelemetry → AppBodyLimit → user middlewares (middlewares added later are more outer) → Exception → ExitStack → Router → Route (body → dependency resolution → handler → serialization → cleanup at function scope → send → BackgroundTasks → cleanup at request scope (api.md §5.2.3)).

## 5. Core API design

**The authority is [`docs/design/api.md`](docs/design/api.md)** (decided in P0-05; D-028 to D-032). The text of the original §5.1 to §5.7 was moved word for word to Appendix A.1 to A.7 of that document. When changing the public API, update api.md, `examples/`, and the decision log at the same time (§14). Key points: a handler is `func(ctx context.Context, in In) (Out, error)`, and registration is done by package functions (`fastapi.Get(app, path, h, opts...)`). Inputs are declared with the fields and tags of a struct, and `Out` becomes the response model. Dependencies are identified by type.
### 5.1 App and routes → api.md §3, §8, Appendix A.1
### 5.2 Input struct (alternative to function signatures) → api.md §4, Appendix A.2
### 5.3 Dependency injection (DI) → api.md §5, Appendix A.3
### 5.4 Responses → api.md §6, Appendix A.4
### 5.5 Errors → api.md §7, Appendix A.5
### 5.6 Routers, mounting, and other → api.md §9, §10, Appendix A.6
### 5.7 Server (uvicorn package) → api.md §2.5, §10, Appendix A.7, `docs/reference/uvicorn.md`

## 6. Python to Go mapping

`async def` → plain function, `Depends` → `Provide` / struct dependency, `yield` dependency → `Cleanup`, `dependency_overrides` → `Override[T]`, ContextVar → `context.Context`, etc. The full table is in [`docs/design/architecture.md`](docs/design/architecture.md) §6.

## 7. Use of goroutines (value specific to Go)

Full text in [`docs/design/architecture.md`](docs/design/architecture.md) §7. Rules that always apply: the default order of execution, order of errors, and order of cleanup match FastAPI (declaration order), and parallelization (`ParallelDependencies` / `Concurrent`) is opt-in (§3, item 5). Every goroutine has an owner and an exit path, and receives a ctx. An App is immutable after `Build()`, and request state is not shared. `-race` is required in CI.

## 8. GraphQL design (`graphql/`)

Code-first. It uses the same model, DI, and validation engine as REST. Parsing and validation use gqlparser; the executor is our own (D-007). Full text: [`docs/design/graphql.md`](docs/design/graphql.md).

## 9. gRPC design (`grpcx/`)

It uses grpc-go (pinned to v1.84.1) and protobuf-go, and serves on the same port as REST (our own transport on top of net/http) as well as on a dedicated port (native) (D-008, D-095). Standard mode is `pb.RegisterXServer(grpcx.Of(app), impl)`. In code-first, field numbers must be given explicitly with `pb:"N"`. Full text: [`docs/design/grpc.md`](docs/design/grpc.md).

## 10. Compatibility policy

- **The authority for observable behavior is the actual behavior of FastAPI** (its source and tests).
- The following items must **match exactly**.
  - The `detail` array of 422 (`type`, `loc`, `msg`, `input`, `ctx`)
  - The 404 / 405 JSON format, and the 413 format (when Content-Length exceeds the limit, plain text `Content Too Large`; when the limit is exceeded while reading, JSON. As in the reference implementation. `docs/compat.md` §4.41)
  - `Allow` header
  - 307 for redirect_slashes
  - Status and `WWW-Authenticate` header of each Security class
- The `type` / `msg` strings of errors reproduce the wording of Pydantic v2 (pydantic-core). The message table is managed in one place in `schema/`.
- **OpenAPI** output is comparable with FastAPI's. To do this, the following are reproduced.
  - Key order (for example, the top level is `openapi, info, ..., paths, webhooks, components, ...`)
  - Recursive removal of keys that have null
  - Sorting of components
  - Rules for deriving operationId / summary
- Intentional incompatibilities (because of Go, or because of FastAPI behavior that is effectively a bug) are **recorded with reasons in `docs/compat.md`**.
  - Example: the behavior where a child router's `on_startup` runs twice is not reproduced.
  - Example: `ReadHeaderTimeout` is set by default as a countermeasure against slowloris.
- Verification is done in two stages.
  1. Go unit and integration tests (expected values are derived from the reference implementation).
  2. Diff tests in `compat/`. Golden files (status, headers, body, openapi.json) are generated from a Python FastAPI app with the same spec, and compared.

## 11. Development workflow

### Commands (Makefile created in P0-02)
```sh
make test     # go test -race ./...
make lint     # golangci-lint run (restricts core dependencies with depguard)
make bench    # go test -run=^$ -bench=. -benchmem ./...
make cover    # coverage
make ref      # clone the reference implementations into .ref/ (fixed commits)
make compat   # diff tests against Python FastAPI (needs uv; development only)
make fmt      # gofmt / goimports
make verify        # full verification set for completion checks (gofmt check, vet, build, test -race, lint, plan lint) (PH-06)
make verify-quick  # fast verification limited to the packages that have changes (used as the SubagentStop gate) (PH-06)
make docs-check    # machine checks of the public documentation (Go only; included in verify)
make docs          # build the public site (site/build/html; needs uv)
make docs-serve    # serve the site locally (DOCS_LANG=ja)
make docs-lock     # update site/uv.lock
./scripts/harness plan next      # tasks that can start (for harness CLI details, see §16.5)
./scripts/harness plan set <ID> done
```

### How to work on one task
The owner and model for each step follow §15. The full text (10 steps) is in [`docs/harness/orchestration.md`](docs/harness/orchestration.md) §11. Key points:
1. The orchestrator sets the task in `PLAN.md` to `[~]` (checks that its deps are done, and decides the owner with `agent:`).
2. The owner reads the original in `.ref/` and `docs/reference/`. impl and test **write compatibility tests first** (expected values come from the reference implementation; where possible, the `compat/` golden files, and for tutorial-equivalent cases, also `examples/`), implement, write godoc (with the corresponding FastAPI API name) for the public API, and pass **per-task verification (T1: gofmt, vet, `go test -race -count=1`, and lint for only the changed packages)**.
3. **Review is done independently only for risk category R2 (security, the foundation of concurrency, and the public API)**, and only blocker and major findings are sent back for fixes (minor and nit go to `docs/plan/backlog.md`). The orchestrator verifies and commits per wave (T2: build, vet, facadegen, and tests of the changed packages). **Full test runs, all lint, fuzz, repeated runs, and benchmarks are done together in a batch regression (T3: `make verify` and others) every few waves**, and then pushed. For details, see `docs/harness/orchestration.md` §15.5 (D-084). Mark `PLAN.md` as `[x]`, record the decision log, and commit in small units (Conventional Commits).

## 12. Coding conventions

- **Go version**: `go 1.25` in `go.mod` (the latest two releases are supported). Both 1.25 and 1.26 are supported and tested; the workflows run both on every push and pull request (D-127, which restored the triggers turned off by D-124). The gate before a merge or a tag is still `make verify` locally.
  - Usable features: `iter`, range-over-func, generic type aliases, `omitzero`, `http.Protocols` (h2c), `sync.WaitGroup.Go`, `testing/synctest`, `b.Loop()`.
  - Do **not** use `encoding/json/v2`, because it is behind GOEXPERIMENT. Put JSON behind an abstraction in `internal/jsonx`.
- **Formatting and static analysis**: gofmt / goimports, `go vet`, golangci-lint (configuration is kept in the repository).
- **Naming**
  - Follow Go's initialism rules (`HTTP`, `JSON`, `URL`, `ID`).
  - Follow FastAPI names where they do not conflict with Go conventions (`APIRouter`, `HTTPException`, `JSONResponse`, `UploadFile`).
  - Status codes use `http.StatusXxx` from `net/http`.
- **context**: Functions that do I/O take a `context.Context` as the first argument and respect cancellation.
- **Global state**: Do not keep mutable global state. Make all providers and handlers App-scoped so that tests can be isolated. The only exceptions are explicitly protected registries, such as the registration of convertors.
- **Reflection**: Confine the use of reflection to the analysis and compilation stages (`internal/reflectx`, `schema`). Use compiled plans on the hot path. Put benchmarks on the hot path, and watch allocs/op.
- **Concurrency**
  - Every goroutine must have an exit path and receive a ctx.
  - Check for leaks with our own helpers.
  - Write tests that involve timers with `testing/synctest`.
- **Tests**
  - Write table-driven tests, and add `t.Parallel()` where it is safe.
  - Put golden files in `testdata/`, and update them with the `-update` flag.
  - Provide fuzz tests for parsers (routing, multipart, JSON, WebSocket frames, Range, Cookie, GraphQL).
- **Language**
  - Code, comments, godoc, and commit messages are written in English.
  - `CLAUDE.md`, `PLAN.md`, `HITL.md`, and `docs/` are written in English too, and so are the harness vocabulary and the prompts of sub-agents (D-123). Talk to the user in the user's language; every written artifact stays in English.
  - The public documentation site (`site/`) is English first (`site/docs/en/`), and a Japanese version (`site/docs/ja/`) is added (D-072, P14). The Japanese version is a localization of the English pages, not a source. `docs/` stays internal documentation, in English.
- **License**
  - This project is licensed under Apache-2.0.
  - Do not copy the code of the reference implementations (MIT / BSD-3) verbatim. Port the behavior instead.
  - Assets that are ported as exceptions (such as the Swagger UI oauth2-redirect page) have their source and license recorded in `NOTICE`.

### Dependency policy
| Scope | Allowed dependencies |
|---|---|
| Core (root package, `core`, `core/*`, `schema`, `openapi`, `security`, `middleware`, `staticfiles`, `templating`, `fastapitest`, `settings`, `uvicorn`, `internal/*`) | **Standard library only** (in principle, `golang.org/x/*` is not used either). Checked by the depguard `core` rule |
| `graphql/` | `github.com/vektah/gqlparser/v2` |
| `grpcx/` | `google.golang.org/grpc` (pinned to v1.84.1. D-095), `google.golang.org/protobuf`, `google.golang.org/genproto/googleapis/rpc` |
| `telemetry/` | `go.opentelemetry.io/otel` family |
| `cmd/fastapi-go` | Minimum needed (file watching is first implemented by polling with the standard library) |
| `cmd/fastapi-go-vet` (separate module. D-093) | `golang.org/x/tools` (go/analysis). Not added to the root go.mod |
| `tools/harness` (development harness), `tools/facadegen` (facade generation), `tools/docsmacro`, `tools/docscheck`, `tools/internal/docsfmt` (public documentation) | **Standard library only**. The Python packages for `site/` (mkdocs==1.6.1, mkdocs-material==9.8.2) are for development only (uv; pinned to versions published 14 or more days earlier. D-079) |
| `examples/` | May have its own `go.mod` (for example, a JWT library or a DB driver) |

`security/`, `middleware/`, `staticfiles/`, `templating/`, `fastapitest/`, `settings/`, `uvicorn/`, `examples/`, and `compat/` do not import `core/…` (they use the root `fastapi`. depguard `facade-only` rule).

When adding a new dependency, **first record the reason in the decision log in `PLAN.md`**.

## 13. PLAN.md operating rules

- **State markers**: `[ ]` not started, `[~]` in progress, `[x]` done, `[!]` blocked (give the reason), `[-]` dropped (give the reason).
- **Task ID**: `P<phase number>-<sequence number>` (for example, `P3-04`). Tasks of the development harness use `PH-<sequence number>`. Do not change IDs. Do not delete done tasks either.
- **Always update when starting and when done.** When a task is done, enter the completion date (YYYY-MM-DD) and update the per-phase progress summary.
  - After the harness is running, update with `./scripts/harness plan set <ID> <state>`. The marker, completion date, progress summary, and last-updated line are all fixed together.
  - If you edit by hand, check the format with `plan lint` (the PostToolUse hook runs it automatically).
- **New tasks found along the way** are added at the end of the relevant phase (continue the sequence numbers). When adding one, always give it an `agent:` (`design` / `impl` / `test` / `docs` / `main`).
- **Only the orchestrator (main session) edits `PLAN.md`.** Sub-agents report results, and the orchestrator applies them.
- **Design decisions** are appended to the decision log (`D-xxx`). **Open items and risks** are managed under "Open Questions / Risks".
- **Order of work**: Do not start a task whose dependencies (`deps:`) are not done.
- **Current structure (split in PH-13)**: `PLAN.md` is an index (key points of operation, owner roles, progress summary, current focus, milestones, list of phases). Tasks are in `docs/plan/tasks-<phase>.md`, the decision log is in `docs/plan/decisions.md` (append-only), and Open Questions / Risks are in `docs/plan/risks.md`. `docs/plan/**` is edited only by the orchestrator, as is `PLAN.md`, and "`PLAN.md`" in this section refers to all of them. The harness CLI can also read a single-file PLAN.md (both formats are supported). For the specification, see [`docs/design/doc-structure.md`](docs/design/doc-structure.md) §5.

## 14. Notes

- Do not commit `.ref/`. When updating the reference implementations, record the commit in the decision log and update the table in §2 of this file.
- If FastAPI behavior looks strange, first check the intent in the tests of the reference implementation. If you decide whether to reproduce it or not, record it in `docs/compat.md`.
- When changing the public API, update `examples/` and `docs/design/api.md` at the same time. The public API is written with docs in `core/…`, added to `tools/facadegen/api.txt`, and `make generate` is run (the root, after the generation of `schema`). The generated files in the root and `tools/facadegen/surface.txt` are committed together (`layout.md` §2.4). `examples/` imports only the root `fastapi` (do not write examples that use `core/…`).
- When claiming performance, always base it on benchmark results (`docs/benchmarks.md`).

## 15. Sub-agent operations
### 15.1 Structure and model assignment

| Owner (`agent:` in `PLAN.md`) | Main work | Model (pinned to the full ID) | `subagent_type` (§16.3) |
|---|---|---|---|
| Orchestrator (`main`) | Does the following work.<br>- Selects and splits tasks, and asks sub-agents<br>- Integrates and verifies deliverables (`make test lint`)<br>- Updates `PLAN.md`, records the decision log, and commits<br>- Minor fixes | The main session's model (changes with `/model`) | — (main session) |
| Design (`design`) | Does the following work.<br>- Designs the API and architecture, `docs/design/*`, ADRs<br>- Close reading and specification of the reference implementation (`docs/reference/*`)<br>- Compatibility decisions (reproduce or make incompatible)<br>- Review of the public API | **Opus 5.5** (`claude-opus-5-5`) | `fa-designer` |
| Development and implementation (`impl`) | Does the following work.<br>- Implementation after writing tests first, refactoring, bug fixes<br>- godoc<br>- Code in `examples/` | **Sonnet 5.5** (`claude-sonnet-5-5`) | `fa-implementer` |
| Test (`test`) | Does the following work.<br>- Compatibility tests, and generation and comparison of golden files<br>- Benchmarks, fuzz, conformance tests (Autobahn, h2spec, and others) | **Sonnet 5.5** (`claude-sonnet-5-5`) | `fa-tester` |
| Review (`review`) | Does the following work.<br>- Code review of `impl` / `test` deliverables (correctness, compatibility, concurrency safety, conventions)<br>- Fact checks of `docs` deliverables that contain technical content | **Sonnet 5.5** (`claude-sonnet-5-5`) | `fa-reviewer` |
| Documentation (`docs`) | Does the following work.<br>- README, user guides in `docs/`<br>- `docs/compat.md` updates, CHANGELOG<br>- Descriptions for examples | **Haiku 5.5** (`claude-haiku-5-5`) | `fa-docwriter` |

### 15.2 Rules
Full text in [`orchestration.md`](docs/harness/orchestration.md) §15.2. Key points that also apply to sub-agents:
- Start with the `subagent_type` of `fa-*`, and do not pass the `model` parameter of the Agent tool (this would override the model pinned in the definition. Denied in §16.9).
- Test-first for features where compatibility matters. Review is done by an instance separate from the author, looking only at the diff, the DoD, and the reference points. Do not proceed by guessing about specification ambiguities or design decisions. Report them. For major decisions about the public API or compatibility policy, ask the user. Only the orchestrator handles `PLAN.md`, the decision log, and commits. A worktree has no `.ref/`, so use the absolute path of the injected main working tree.
### 15.3 Standard pipeline per task → [`orchestration.md`](docs/harness/orchestration.md) §15.3
### 15.4 Brief template → [`orchestration.md`](docs/harness/orchestration.md) §15.4 (filled in by `./scripts/harness brief <ID> --role <role>`)

## 16. Development harness

The full text is in [`docs/harness/design.md`](docs/harness/design.md) (sections are moved with the same numbers, except §16.6). Rules that must not be broken are enforced mechanically by hooks and permissions, and completion is judged objectively by `make verify`, compatibility golden files, and structured reports. Common restrictions for sub-agents: no editing of `PLAN.md` and `.ref/**`; `docs/plan/**`, `.claude/settings.json`, `.claude/settings.local.json`, `.claude/agents/**`, `.claude/skills/**`, `.claude/workflows/**`, and `.git/**` cannot be edited by sub-agents (the orchestrator does it. D-039); git operations that change history or the working tree (such as `commit`, `push`, `reset`, `rebase`, `checkout --`, and `clean`) are prohibited; sub-agents may not nest.
### 16.1 Principles → design.md §16.1
### 16.2 Structure → design.md §16.2
### 16.3 Sub-agent definitions (`.claude/agents/*.md`) → design.md §16.3
### 16.4 Task pipeline (state transitions) → design.md §16.4
### 16.5 harness CLI (`./scripts/harness <command>`) → design.md §16.5

### 16.6 Report contract

Every sub-agent outputs one JSON object at the end of its final message, in a fenced block whose language name is `harness-report`.
The SubagentStop hook extracts and checks this block and records it in `.harness/runs/`. If the block is missing or broken, send it back.

Authoring roles (design / impl / test / docs):
```json
{
  "task": "P1-03", "role": "impl",
  "status": "done",
  "summary": "…",
  "files_changed": ["schema/coerce.go", "schema/coerce_test.go"],
  "tests": [{"cmd": "go test ./schema/...", "result": "pass"}],
  "compat_notes": [], "decisions_needed": [], "followups": []
}
```
- `status` is one of `done` / `blocked` / `needs_design` / `failed`.
- If `decisions_needed` is not empty, set `needs_design`.

Review (review):
```json
{
  "task": "P1-03", "role": "review",
  "verdict": "request_changes",
  "findings": [{"severity": "major", "file": "schema/coerce.go", "line": 42,
                "summary": "…", "failure_scenario": "…", "ref": ".ref/…"}]
}
```
- `severity` is one of `blocker` / `major` / `minor` / `nit`.
- If there is at least one blocker or major, set `request_changes`.

### 16.7 Hooks → design.md §16.7
### 16.8 Skills and workflows → design.md §16.8
### 16.9 Permissions (`.claude/settings.json`) → design.md §16.9
### 16.10 Records and handover → design.md §16.10
### 16.11 Quality of the harness itself → design.md §16.11
