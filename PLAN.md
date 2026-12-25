# PLAN.md - FastAPI Go development plan and task management

This file manages the plan, tasks, progress, and design decisions. For the operating rules, see `CLAUDE.md` §13.

- State markers: `[ ]` not started / `[~]` in progress / `[x]` done / `[!]` blocked / `[-]` dropped
- Format of each task: **ID** title — `deps:` dependencies — `agent:` owner role. On the following lines, write the content, the DoD (completion criteria), and the ref (reference locations).
- Last updated: 2026-12-25 (P0-04, PH-10, P14-28, P13-08 done; repository public, site published, v0.1.0 released)

### Owner roles (`agent:`) and models

Development is done with Claude Code sub-agents. For the procedure, see `CLAUDE.md` §15. For the design of the development harness, see §16.

- Sub-agents are started with their defined `subagent_type` (table below).
- Do **not** pass the `model` parameter of the Agent tool. The model is pinned to the full ID in the definition file, and specifying it at call time would override that pin.

| agent | Role | Model (pinned) | `subagent_type` | Standard pipeline |
|---|---|---|---|---|
| `design` | Design: API / architecture, design documents, ADRs, specification of the reference implementation, compatibility decisions | Opus 5.5 (`claude-opus-5-5`) | `fa-designer` | design → the orchestrator checks and records it in the decision log |
| `impl` | Development and implementation: write the tests first, implement, and also write godoc | Sonnet 5.5 (`claude-sonnet-5-5`) | `fa-implementer` | impl → review → fixes → the orchestrator verifies |
| `test` | Testing: compatibility tests, golden files, benchmarks, fuzz, conformance tests | Sonnet 5.5 (`claude-sonnet-5-5`) | `fa-tester` | test → review → the orchestrator verifies |
| `review` | Review: all `impl` / `test` deliverables, and `docs` deliverables that contain technical content | Sonnet 5.5 (`claude-sonnet-5-5`) | `fa-reviewer` | Runs within each pipeline, in an instance separate from the author |
| `docs` | Documentation: README, user guides, `docs/compat.md`, CHANGELOG | Haiku 5.5 (`claude-haiku-5-5`) | `fa-docwriter` | docs → review (if there is technical content) → the orchestrator checks |
| `main` | Work done directly by the orchestrator (main session) | The main session's model (changes with `/model`; Sonnet 5.5 as of 2026-12-23) | — | — |

- `review` is always a step in each task's standard pipeline, so it is not written in each task's `agent:`.
- `impl→docs` means that documentation (Haiku) is written after the implementation (Sonnet).
- Only the orchestrator updates `PLAN.md`. Sub-agents do not edit it.

---

## 0. Progress summary

| Phase | Name | Milestone | Done / Total | Status |
|---|---|---|---|---|
| P0 | Project foundation | M0 | 8 / 8 | Done |
| PH | Development harness (foundation for sub-agent development) | M0 | 10 / 12 | In progress |
| P1 | Foundation libraries (schema / routing / internal) | M1 | 23 / 23 | Done |
| P2 | Core: App, Router, parameters, responses | M1-M2 | 27 / 28 | In progress |
| P3 | Dependency injection | M2 | 10 / 10 | Done |
| P4 | OpenAPI and documentation UI | M1-M2 | 8 / 8 | Done |
| P5 | Request / response extensions (form, file, stream, SSE) | M3 | 11 / 11 | Done |
| P6 | Security | M3 | 7 / 7 | Done |
| P7 | Middleware, static files, templates, lifespan | M3 | 13 / 13 | Done |
| P8 | uvicorn server | M4 | 14 / 14 | Done |
| P9 | WebSocket | M3 | 8 / 8 | Done |
| P10 | GraphQL | M5 | 12 / 12 | Done |
| P11 | gRPC | M6 | 13 / 13 | Done |
| P12 | Observability, CLI, DX | M7 | 7 / 7 | Done |
| P13 | Quality, performance, release | M8 | 13 / 13 | Done |
| P14 | Public documentation | M8 | 32 / 34 | In progress |
| **Total** | | | **216 / 221** | |

### Current focus

**The repository is public, the site is published, and v0.1.0 is released (2026-12-25; D-126).** Implementation and the public documentation are complete, and the project language is English (D-123). What remains is a short list of items that need the user's actions or decisions, plus follow-up work; the full list is in [`HITL.md`](HITL.md). `make verify` is green locally (the gate; D-124).

- Site: https://shibuiwilliam.github.io/fastapi-go/ (GitHub Pages, source GitHub Actions; `docs.yml` deploys on every push to `main` that touches the documentation paths).
- Release: tags `v0.1.0` (root) and `cmd/fastapi-go-vet/v0.1.0`; GitHub Release with CLI binaries and `SHA256SUMS`; the module is on proxy.golang.org and pkg.go.dev. `go install` of both commands from the tags was checked.

Open items:

1. **Settings the user must change (P14-28 leftovers)**: enable private vulnerability reporting and Discussions (`SECURITY.md` and the issue forms point to them), and create the labels `compatibility` and `needs-triage` (the others exist). Then run the `docs-smoke-published` job once against `v0.1.0`.
2. **Privacy of the history (D-125, D-126)**: the history was published without the rewrite. The former author e-mail address and a local path (the deleted `unified` binary and an early `.pyc`) are visible, and `v0.1.0` is cached by the module proxy, so a rewrite would no longer be clean. `HITL.md` H-3 asks the user to accept this or to choose a remedy.
3. **PH-11 / PH-12 (pilot operation and operations guide)**: the user needs to start `/task` or `/batch` (`disable-model-invocation`). PH-12 comes after PH-11.
4. **P14-29 (Japanese site)** and **P14-33 (Zensical evaluation, decide before 2027-05-05)** are now unblocked.
5. **Workflows**: only `docs.yml` has its triggers restored. `ci.yml` and `autobahn.yml` are still manual-only; restore them if the user wants Actions results (`HITL.md` H-10). The last full CI run failed on `test (go 1.26)` and has not been re-run on the tagged commit.
6. **Provisional decisions not yet confirmed** (v0.1.0 shipped with them): Q-15 (G-1 to G-5), Q-16 (RPC-1 to RPC-6; `GRPCWeb` defaults to true), Q-17 (AR-1 to AR-3), Q-18 (OQ-1 to OQ-8), D-101, D-107, D-108, D-110 to D-112, exit code 0 for PID-1, and `api.md` §14 and §15 (still marked provisional). The `/task` and `/batch` skills pre-approve `git add` and `git commit` (push, `-A`, `--amend`, and `--no-verify` are not allowed).
7. **P2-25** (splitting out `internal/dispatch`) is optional, and it is deliberately skipped.
8. **Performance claims**: Q-05 (10 times) is not achieved (D-110). Do not write a multiplier in the documentation (`docs/release.md` §2).

---

## 1. Milestones

| ID | Name | Exit Criteria |
|---|---|---|
| M0 | Foundation setup | The following four are in place.<br>- `go test ./...` and lint pass in CI<br>- The API design (`docs/design/api.md`) is decided<br>- The compat harness skeleton runs<br>- The development harness (PH-01 to PH-07, PH-10) is running and the pilot (PH-11) is finished |
| M1 | Hello FastAPI Go | The following four points are met.<br>- `fastapi.Get`, path and query parameter validation, JSON responses, and 422 errors match FastAPI<br>- `/openapi.json` and `/docs` are served<br>- It can start with `uvicorn.Run`<br>- It can be tested with TestClient |
| M2 | Core REST parity | The following two points are met.<br>- Body, all kinds of parameters, DI (yield / scope / override), exceptions, include_router, and the OpenAPI golden files match<br>- All tutorial compatibility tests for P2, P3, and P4 pass |
| M3 | Full REST parity | The following features work compatibly with the tutorials.<br>- form / file, streaming / JSONL / SSE, background tasks<br>- security, middleware, static files, templates, lifespan<br>- WebSocket |
| M4 | uvicorn parity | The following items work on par with `docs/reference/uvicorn.md`.<br>- All CLI options, graceful shutdown, limits, TLS / HTTP/2, log format<br>- workers, reload |
| M5 | GraphQL built in | The following features work with the same DI and validation as REST.<br>- Code-first schema, parallel execution, DataLoader<br>- subscriptions, GraphiQL |
| M6 | gRPC built in | The following five points are met.<br>- Standard services can be served on the same port<br>- Code-first services can be defined<br>- There are reflection and health services<br>- Mapping to status works<br>- There is a sample of a unified handler |
| M7 | Observability and DX | The following three are in place.<br>- OpenTelemetry integration<br>- `fastapi-go` CLI (dev / run / openapi / proto / sdl / new)<br>- vet analyzer |
| M8 | v0.1.0 release | The following four points are met.<br>- Benchmarks are published<br>- Fuzz tests exist<br>- The compatibility matrix and examples are in place<br>- The public documentation (P14: for users and for contributors) is published<br>- A tag is created |

The overall dependencies are as follows.

```
PH-01/02 → P0-01/02 → PH-03 to 07 → PH-11 (pilot) → all later tasks go through the harness
P0 → P1 → P2 ─┬→ P3 ─┬→ P5 → P6
               ├→ P4 ─┘    ├→ P7
               └→ P8 (minimum version first, via P2-14)   P9(P1-*, P2, P3)
P3/P4/P9 → P10, P11 → P12 → P13
P14: after the foundation (P14-01 to 03), write chapters in parallel as each feature and its compatibility tests are completed → cross-cutting review (P14-26) → publish (P14-28) → P13-08
```

---

## 2. Task list

| Phase | Name | File |
|---|---|---|
| P0 | Project foundation (M0) | [`docs/plan/tasks-P0.md`](docs/plan/tasks-P0.md) |
| PH | Development harness (M0) | [`docs/plan/tasks-PH.md`](docs/plan/tasks-PH.md) |
| P1 | Foundation libraries (M1) | [`docs/plan/tasks-P1.md`](docs/plan/tasks-P1.md) |
| P2 | Core: App, Router, parameters, responses (M1-M2) | [`docs/plan/tasks-P2.md`](docs/plan/tasks-P2.md) |
| P3 | Dependency injection (M2) | [`docs/plan/tasks-P3.md`](docs/plan/tasks-P3.md) |
| P4 | OpenAPI and documentation UI (M1-M2) | [`docs/plan/tasks-P4.md`](docs/plan/tasks-P4.md) |
| P5 | Request / response extensions (M3) | [`docs/plan/tasks-P5.md`](docs/plan/tasks-P5.md) |
| P6 | Security (M3) | [`docs/plan/tasks-P6.md`](docs/plan/tasks-P6.md) |
| P7 | Middleware, static files, templates, lifespan (M3) | [`docs/plan/tasks-P7.md`](docs/plan/tasks-P7.md) |
| P8 | uvicorn server (M4) | [`docs/plan/tasks-P8.md`](docs/plan/tasks-P8.md) |
| P9 | WebSocket (M3) | [`docs/plan/tasks-P9.md`](docs/plan/tasks-P9.md) |
| P10 | GraphQL (M5) | [`docs/plan/tasks-P10.md`](docs/plan/tasks-P10.md) |
| P11 | gRPC (M6) | [`docs/plan/tasks-P11.md`](docs/plan/tasks-P11.md) |
| P12 | Observability, CLI, DX (M7) | [`docs/plan/tasks-P12.md`](docs/plan/tasks-P12.md) |
| P13 | Quality, performance, release (M8) | [`docs/plan/tasks-P13.md`](docs/plan/tasks-P13.md) |
| P14 | Public documentation: for users and for contributors (M8) | [`docs/plan/tasks-P14.md`](docs/plan/tasks-P14.md) |

---

## 3. Decision log

[`docs/plan/decisions.md`](docs/plan/decisions.md) (from D-001. Append-only)

---

## 4. Open Questions / Risks

[`docs/plan/risks.md`](docs/plan/risks.md)
