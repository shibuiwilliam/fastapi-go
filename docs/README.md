# Documentation index

This is the entry point to the FastAPI Go documentation. It shows **when to read what**. The design of the structure and the maintenance rules are in [`design/doc-structure.md`](design/doc-structure.md).

- `CLAUDE.md` at the top of the repository is read automatically by all agents on every run. It holds only the rules that are always needed. For details, read from this index **only the relevant section of the relevant file, when needed**.
- Sections listed under "Reference" in the brief take priority. When they are not enough, search the table in §1.
- Research notes (`reference/`) are summaries. Always confirm the details of behavior against the original source in `.ref/` (source and tests) (`CLAUDE.md` §2).
- Documents that took over sections of the original `CLAUDE.md` keep the original section numbers. For a reference "CLAUDE.md §N", look up the new location in the table in §3.

## 1. Type of work → what to read

"Required" means read before starting. "As needed" means read when you are unsure or when working on the related feature. Paths are relative to `docs/`.

### 1.1 Minimum set per role

| Role | Required | As needed |
|---|---|---|
| All | `CLAUDE.md` (automatic), the brief and the sections listed under its "Reference" | This index |
| design (Opus) | The reference points in the brief, [`design/api.md`](design/api.md) (the authority for the public API), the sections of `reference/*.md` for the target feature and the original source in `.ref/` | [`design/architecture.md`](design/architecture.md), [`compat.md`](compat.md) |
| impl (Sonnet) | The reference points in the brief, the row for the target feature in §1.2 | The relevant section of `design/api.md`, `design/architecture.md` §4.3, §7 |
| test (Sonnet) | The reference points in the brief, `CLAUDE.md` §10, [`compat.md`](compat.md), the golden files in `compat/` | The row for the target feature in §1.2 |
| review (Sonnet) | The DoD and reference points in the brief, `CLAUDE.md` §3, §10, §12 | The row for the target feature in §1.2 (used to check against the reference implementation) |
| docs (Haiku) | The facts written in the brief (signatures, default values, behavior) | [`compat.md`](compat.md), `design/api.md` (used only to confirm facts) |
| Orchestrator | `PLAN.md`, [`harness/orchestration.md`](harness/orchestration.md) | [`harness/design.md`](harness/design.md) §16.4, §16.5, `design/doc-structure.md` |

### 1.2 Materials per target feature

| Target (main tasks) | Required | As needed |
|---|---|---|
| Public API design and changes | `design/api.md` (main text and Appendix A), `CLAUDE.md` §3, §14 | `design/architecture.md` §6 |
| Package layout and file locations (all tasks) | `design/layout.md` §3.2, §3.6 | `design/layout.md` §2.4, §4 (when adding public API or passing data between layers) |
| `internal/reflectx` (tag parsing and name conversion; P1-01, P1-02) | `design/api.md` §3, §4, `reference/fastapi-core.md` §3, §4 | `reference/fastapi-openapi-security-starlette.md` §A (operationId of `get_openapi_path`) |
| `schema/`: type conversion, validation, error messages (P1-03 to P1-06) | `reference/pydantic.md` §0.3 (reference points by task), §1 to §3, `design/api.md` §2.2, §4 | `reference/pydantic.md` §5 (open items) |
| `schema/`: JSON Schema and naming (P1-07, P1-14) | `reference/pydantic.md` §4, `design/api.md` §4 | `design/schema-naming.md` (created in P1-14) |
| `internal/routing` and URLs (P1) | `reference/fastapi-openapi-security-starlette.md` §D (routing.py) | `design/architecture.md` §4.3 |
| `internal/multipart`, form, file (P1, P5) | `reference/fastapi-openapi-security-starlette.md` §D (formparsers.py, datastructures.py), `reference/fastapi-core.md` §6 | `reference/fastapi-core.md` §2 (merging of form_limits) |
| `internal/jsonx` and encoder | `reference/fastapi-core.md` §8, `reference/pydantic.md` Appendix A | `CLAUDE.md` §12 (do not use `encoding/json/v2`) |
| `internal/wsproto` and WebSocket (P1, P9) | `reference/uvicorn.md` §4, `reference/fastapi-openapi-security-starlette.md` §D (websockets.py) | `design/api.md` §9 |
| App, Router, parameters, responses, exceptions (P2) | `reference/fastapi-core.md` §1 to §4, §6, §7, §10, `design/api.md` §3, §4, §6 to §8, `design/architecture.md` §4.3 | `reference/fastapi-openapi-security-starlette.md` §D |
| Dependency injection (P3) | `reference/fastapi-core.md` §5, `design/api.md` §5 | `design/architecture.md` §7 (parallel resolution) |
| OpenAPI and documentation UI (P4) | `reference/fastapi-openapi-security-starlette.md` §A, §B, `CLAUDE.md` §10 | `design/api.md` §2.6 |
| Streaming, JSONL, SSE, body limit (P5) | `reference/fastapi-core.md` §2, §6, `design/api.md` §6 | `design/architecture.md` §7 |
| Security (P6) | `reference/fastapi-openapi-security-starlette.md` §C, `design/api.md` §2.3, §5.4 | |
| Middleware, static files, templates, lifespan (P7) | `reference/fastapi-openapi-security-starlette.md` §D (Middleware, staticfiles.py, templating.py), `reference/fastapi-core.md` §10, `design/architecture.md` §4.3, `design/api.md` §9 | |
| uvicorn (P8) | `reference/uvicorn.md`, `design/api.md` §2.5, §10, the table of all CLI options is in `compat.md` §4.26b | `design/api.md` Appendix A.7, `conformance.md` (h2spec, load), `design/cli.md` (`fastapi-go dev` / `run`). The user-facing guide is in `site/docs/en/deployment/` on the public site (P8-13, P14-13) |
| GraphQL (P10) / gRPC (P11) | [`design/graphql.md`](design/graphql.md) / [`design/grpc.md`](design/grpc.md), `design/api.md` §1.5 | `design/architecture.md` §7 |
| telemetry, CLI (P12) | `reference/fastapi-core.md` §9, `reference/fastapi-openapi-security-starlette.md` §E | `design/api.md` §2.6 |
| Compatibility tests, golden files, benchmarks (P13 and others) | `CLAUDE.md` §10, `compat.md`, `compat/` | `benchmarks.md` (created in P1-13) |
| Harness (PH) | [`harness/design.md`](harness/design.md), `design/doc-structure.md` §5 (splitting of PLAN) | `harness/orchestration.md` |
| Public documentation (P14) | [`design/public-docs.md`](design/public-docs.md) (site structure, import, `docscheck`, writing rules, page designs in Appendix A) | [`design/contributing-docs.md`](design/contributing-docs.md) (chapters of `contributing/`, publication scope of internal documents, public files at the root and GitHub templates) |

## 2. Reference implementations and research notes

This is the full text of the second half of the original `CLAUDE.md` §2 (the locations of the reference sources and the list of research notes). The first half (the table of reference implementations, and the rule that the source code and tests of the reference implementations are the authority) remains in `CLAUDE.md` §2. When changing a version or commit, update the table in `CLAUDE.md` §2 (`CLAUDE.md` §14). The clone steps below are from before P0-02. Currently, get them with `make ref` (which includes pydantic).

The locations of the reference sources and the materials to read in advance are as follows.

- **Reference sources** are cloned into `.ref/` (ignored by git). Get them with `make ref` (planned for P0-02). Until then, run the following.
  ```sh
  git clone https://github.com/fastapi/fastapi.git .ref/fastapi   && git -C .ref/fastapi checkout 7cc661e
  git clone https://github.com/Kludex/starlette.git .ref/starlette && git -C .ref/starlette checkout a82d635
  git clone https://github.com/Kludex/uvicorn.git .ref/uvicorn   && git -C .ref/uvicorn checkout 2a9369d
  ```
- **Research notes** (detailed specifications written after close reading of the source). Always read the relevant part before implementing.
  - `docs/reference/fastapi-core.md` — covers the following items.
    - DI algorithm
    - Parameter classification
    - Request processing pipeline
    - SSE / JSONL
    - body limit
    - telemetry
    - include_router merge rules
  - `docs/reference/fastapi-openapi-security-starlette.md` — covers the following items.
    - OpenAPI generation rules
    - Security classes
    - Starlette modules
  - `docs/reference/uvicorn.md` — covers the following items.
    - All configuration items
    - Lifecycle
    - Behavior of HTTP/1.1, HTTP/2, and WebSocket
    - supervisor
    - Log format
- Research notes are convenient summaries. **When implementing details of behavior, always re-check against the original source in `.ref/`.**
- The current version of FastAPI differs greatly from older knowledge. For the differences, see `docs/reference/fastapi-core.md` §0. The main differences are as follows.
  - lazy include_router
  - `Depends(scope=..., max_concurrency=...)`
  - `max_body_size` / `form_limits`
  - `strict_content_type`
  - JSONL / SSE streaming
  - Built-in OpenTelemetry
  - `app.frontend()`

## 3. Document list, and where the sections of the original CLAUDE.md moved

| Document | Contents | Section of the original `CLAUDE.md` |
|---|---|---|
| `../CLAUDE.md` | Summary of the purpose, the table of reference implementations, design principles, compatibility policy, development workflow (commands), coding conventions and dependency policy, PLAN.md operating rules, notes, structure and model assignment, report contract | §1 (summary), §2 (first half), §3, §10, §11 (first half), §12 to §14, §15.1, §16.6, and the headings and key points of all sections |
| [`design/architecture.md`](design/architecture.md) | The full text of the purpose, layer mapping, directory layout, request flow, Python to Go mapping table, policy for using goroutines | §1, §4, §6, §7 |
| [`design/api.md`](design/api.md) | The final version of the public API (P0-05). Appendix A is the text of the original §5 | §5 (Appendix A.1 to A.7 = §5.1 to §5.7) |
| [`design/graphql.md`](design/graphql.md) | Initial design of GraphQL (decided in P10-01) | §8 |
| [`design/grpc.md`](design/grpc.md) | Initial design of gRPC (decided in P11-01) | §9 |
| [`design/cli.md`](design/cli.md) | CLI `fastapi-go` (dev, run, openapi, proto, sdl, vet, new), how export works, mapping table to fastapi-cli (P12-02) | |
| [`harness/orchestration.md`](harness/orchestration.md) | Summary of the structure, how to work on one task, operating rules, standard pipeline, brief templates | The opening (summary of the structure), §11 (second half), §15.2 to §15.4 |
| [`harness/design.md`](harness/design.md) | Principles, structure, agent definitions, pipeline, CLI, hooks, skills, permissions, records, and quality of the development harness | §16.1 to §16.5, §16.7 to §16.11 |
| This document (`README.md`) | Index, list of reference implementations and research notes | §2 (second half) |
| [`design/doc-structure.md`](design/doc-structure.md) | Design of the document structure, maintenance rules, PLAN.md splitting spec (PH-13) | — |
| [`design/layout.md`](design/layout.md) | Repository layout and split of the root package (the root is a facade, implementation is in `core/`, engine parts are in `internal/`), dependency layers, migration stages (revised version of P2-18) | — |
| [`design/README.md`](design/README.md) | Table of contents of the design documents | — |
| [`design/public-docs.md`](design/public-docs.md) | Design of the public documentation site (structure and nav, multiple languages, build and publication, import of code and output, `docscheck`, writing rules, page designs in Appendix A) (P14-01) | — |
| [`design/contributing-docs.md`](design/contributing-docs.md) | Design of documents for contributors (table of contents of each page in `contributing/` and sources of facts, publication scope of internal documents, rule against writing internal IDs, drafts of README, CONTRIBUTING, CODE_OF_CONDUCT, SECURITY, CHANGELOG, and templates) (P14-19) | — |
| [`compat.md`](compat.md) | Compatibility matrix for the official documentation, and the list of intentional incompatibilities | — |
| `reference/*.md` | Research notes on the reference implementations (see §2) | — |
| `harness/README.md` | Operations guide for the harness | — (planned for PH-12) |
| `benchmarks.md` | Performance measurement results and reproduction steps | — (planned for P1-13, P13-01) |
| `conformance.md` | Results of server conformance and load tests (h2spec, slowloris, graceful shutdown under load) and reproduction steps. The public site's `deployment/https.md`, `limits-and-timeouts.md`, and `graceful-shutdown.md` carry summaries | — (P8-12) |
| `release.md` | Release procedure (correspondence of modules and tags, tag order = root → `cmd/fastapi-go-vet`, steps to remove `replace`, checking `go install` after publication, what to do on failure). `CHANGELOG.md` is the change history for users | — (P13-14) |
| `plan/` | Tasks by phase, decision log, and risks of PLAN.md | — (created (PH-13). `design/doc-structure.md` §5) |
