# HITL — work that needs a human

This file lists the open work that the orchestrating agent cannot do alone, and the open work that is stalled. It is a snapshot of `PLAN.md` and `docs/plan/` as of 2026-12-25 (214 of 221 tasks done). The orchestrator keeps it current; a maintainer should tick items off or tell the orchestrator.

Standing rules that apply to everything below:

- Pushing and tagging are **never** done without an explicit instruction in the same conversation. Each approval is for one push only.
- The repository `github.com/shibuiwilliam/fastapi-go` is private and has no tag yet.
- Skills that start the pipeline (`/task`, `/batch`, `/review-task`, `/handoff`) are user-invoked only.

## 1. Needs a human

Ordered by what unblocks the most.

| # | Item | Why a human is needed | What to do | Unblocks |
|---|---|---|---|---|
| H-1 | **Approve a push** of the local commits (the language switch and the privacy work are local only) | Standing rule: no push without an instruction | Say "push" in the session, or run `git push origin main`. If H-3 is approved, the push is a force push of the rewritten history instead | H-2 |
| H-2 | **Publish the site and make the repository public** (P14-28) | Changes repository settings and visibility; irreversible in practice (copies and caches) | Do the steps in section 1.1 below | P14-29, P14-33, P13-08 |
| H-3 | **Approve the history rewrite for privacy** (D-125) | Every commit carries the maintainer's personal e-mail address as the author address, and the history holds a local absolute path (a home-directory path) inside the deleted 25 MB `unified` binary (commit `3901dae`) and an early `.pyc` file. The working tree is clean. A rewrite changes every commit hash and needs `git push --force`; nobody else has cloned the private repository as far as the orchestrator knows | The orchestrator rehearsed it in a scratch clone: `git filter-repo --mailmap <map> --path unified --path-glob "**/__pycache__/*" --path-glob "*.pyc" --invert-paths` with the mailmap `Name <id+handle@users.noreply.github.com> <old address>`. Result: no old address, no local path, 0 matches in all revisions, 142 commits kept. Approve with "apply the history rewrite and force-push". Alternatively accept the exposure (not recommended before H-2). Also decide whether the GitHub handle `shibuiwilliam` (it is the module path, so it cannot be hidden) is acceptable | H-2 |
| H-4 | **Run the harness pilot** (PH-11) | `/task` and `/batch` can only be started by a user | In an interactive session run `/task P0-03`, then `/task P0-07` and `/task P0-08` (one implementation, one docs, one design task), or `/batch` over a few small tasks. The orchestrator then records metrics, adjusts templates, and writes the decision-log entry | PH-12 |
| H-5 | **Confirm the provisional decisions** (section 3) | Public-API and policy decisions were taken with the recommended option and recorded as open questions | Reply per item: accept, or change. Accepted items are closed in `docs/plan/risks.md`; `api.md` §14/§15 lose the word "provisional" | P13-08 |
| H-6 | **Cut the first release, v0.1.0** (P13-08) | Tagging and pushing a tag cannot be undone (the module proxy caches it) | After H-2 and H-5, tell the orchestrator to follow `docs/release.md` | — |
| H-7 | **Decide whether to do P2-25** (`internal/dispatch` split) | Optional refactor that was skipped on purpose | Answer "do it" or "drop it". If dropped, the orchestrator marks the task dropped | — |
| H-8 | **Re-measure performance on a quiet Linux machine** (Q-05, D-110) | The 10x goal is not met (1.3-5.8x per one process; jsonl about 13x). Needs hardware the orchestrator does not control | Run `make bench` / the benchmark suite described in `docs/benchmarks.md` on a quiet Linux host and share the output, or accept that no multiplier is claimed | The release notes; no claim until then |
| H-10 | **Restore the Actions triggers after publication** | All three workflows are manual-only since the Actions quota of the private repository is nearly used (D-124) | After H-2, restore `push`, `pull_request` and `schedule` as the comments in `.github/workflows/*.yml` say (public repositories have free minutes), or keep them manual | — |
| H-9 | **Confirm the language switch** | The base language of the project changed from Japanese to English (documents, `CLAUDE.md`, `PLAN.md`, harness vocabulary) | Review the commits titled `docs(i18n)`; tell the orchestrator about any term you want changed. The Japanese site (P14-29) stays a localization | — |

### 1.1 The steps of H-2 (P14-28)

1. Decide H-3 first.
2. In the repository settings: change visibility to public.
3. Settings, Pages: set the source to **GitHub Actions**.
4. Settings, Code security: enable **private vulnerability reporting** (the `SECURITY.md` policy points to it).
5. Settings, General: enable **Discussions** (the issue forms link to it).
6. Create the labels `bug`, `compatibility`, `enhancement`, `documentation`, `needs-triage` (the issue templates use them).
7. Tell the orchestrator. It then removes `&& false` from the `deploy` job in `.github/workflows/docs.yml`, runs `docscheck -release` and the `docs-smoke-published` job once, and checks the public URL (`https://shibuiwilliam.github.io/fastapi-go/`), the search, the links, and pkg.go.dev.
8. Optional (Q-18, OQ-8): branch protection for `main`. The current policy is none for now, squash merge only.

## 2. Stalled work (no human decision needed, waiting on something else)

| Task | State | Waiting on | Next step |
|---|---|---|---|
| graphql DataLoader hang (`TestLoaderFanOutInOneResolverWithOneSlot`, failed once on Go 1.26 in CI) | A real executor bug (two `Reacquire` calls of one task could both wait for a slot) was found and fixed locally with a regression test; an independent review is running | The review | Commit after approval. Not pushed |
| PH-12 Harness operating guide | Not started | PH-11 (H-4) | Write `docs/harness/README.md` from the pilot results |
| P14-29 Japanese site | Not started | P14-28 (H-2) | Translate every page into `site/docs/ja/` |
| P14-33 Zensical evaluation | Not started | P14-28 (H-2) | Evaluate and record a decision **before 2027-05-05** (mkdocs-material end of maintenance) |
| P13-08 v0.1.0 | Not started | P14-28 (H-2) and H-5, H-6 | See `docs/release.md` |

Not stalled but worth knowing:

- Closed by D-124: P0-04 (CI) and PH-10 (harness self-test in CI). GitHub Actions results are not required; the gate is local `make verify`.
- The language switch to English is done (D-123): documents, `CLAUDE.md`, `PLAN.md`, harness vocabulary and tooling. Japanese remains only as test data and in the ja-site data.
- Follow-ups with no owner yet are in `docs/plan/backlog.md` (for example the larger chat sample P13-06, and checks of `features.md`, `install.md` and `reference/grpcx.md` against the gRPC-Web section).

## 3. Provisional decisions that need your confirmation

These were decided with the recommended option so that work could continue. Each is recorded in `docs/plan/risks.md` (Open Questions) or in the decision log.

| ID | Subject | Provisional choice |
|---|---|---|
| Q-15 (G-1 to G-5) | GraphQL public API | Injected types limited to `HTTPConnection` and `SecurityScopes`; resolver methods registered explicitly; camelCase and `[T!]!`; `//fastapi:internal` allowed in `core/export*.go`; GraphQL over HTTP 2024 status codes |
| Q-16 (RPC-1 to RPC-6) | gRPC public API and dependencies | Shared bridge with `core`; `grpcx.Of(app)` registration; grpc-go pinned to v1.84.1; injected types as in GraphQL; unhandled errors map to `Unknown`; **gRPC-Web is on by default** (`GRPCWeb(true)`) on the app's own port |
| Q-17 (AR-1 to AR-3) | Compatibility policy and the pre-0.1.0 breaking-change batch | v0.x may break in a minor version; stable and experimental tracks; `graphql`, `grpcx`, `telemetry` and the engine API of `schema` are experimental in v0.1.0 |
| Q-18 (OQ-1 to OQ-8) | Contributor and public files | Contributor Covenant 3.0 with GitHub-only reporting; security response target 7 days best effort; Discussions on; no CLA or DCO; root files in English only; AI-use disclosure optional; squash merge only; no branch protection yet |
| D-101 | WebSocket `Origin` check | Default behaviour as recorded in the decision log |
| D-107, D-108, D-111 | Graceful shutdown and the 1012 close frame | As recorded |
| D-110, D-112 | Performance claims and stream chunk coalescing | No multiplier is written anywhere; HTTP chunk boundaries of fast streams are coalesced (bytes identical) |
| PID-1 | Exit code of the server as PID 1 | 0 on a graceful stop |
| `api.md` §14, §15 | Compatibility promise text | Marked provisional until Q-15 to Q-17 are answered |
| `/task`, `/batch` skills | Permissions | They pre-approve `git add` and `git commit`; `git push`, `-A`, `--amend` and `--no-verify` are not allowed |
