# HITL — work that needs a human

This file lists the open work that the orchestrating agent cannot do alone, and the open work that is stalled. It is a snapshot of `PLAN.md` and `docs/plan/` as of 2026-12-25 (216 of 221 tasks done). The orchestrator keeps it current; a maintainer should tick items off or tell the orchestrator.

State of the project: the repository `github.com/shibuiwilliam/fastapi-go` is **public**, the site is **published** at https://shibuiwilliam.github.io/fastapi-go/, and **v0.1.0 is released** (tags `v0.1.0` and `cmd/fastapi-go-vet/v0.1.0`, a GitHub Release with CLI binaries, pkg.go.dev). See D-126.

Standing rules that apply to everything below:

- Pushing and tagging are **never** done without an explicit instruction in the same conversation. Each approval is for one push only.
- Published tags cannot be undone (the module proxy caches them). Fix mistakes in the next patch version (`docs/release.md` §6).
- Skills that start the pipeline (`/task`, `/batch`, `/review-task`, `/handoff`) are user-invoked only.

## 1. Needs a human

Ordered by what matters most now.

| # | Item | Why a human is needed | What to do | Unblocks |
|---|---|---|---|---|
| H-1 | **Repository settings left from the publication (P14-28)** | They change repository settings, which the orchestrator does not do on its own | Section 1.1 below | A working security policy and issue forms |
| H-2 | **Decide about the history that was published (D-125, D-126)** | The history was made public **without** the rewrite. All but nine commits carry the former author e-mail address, and a local absolute path (a home-directory path) is in the deleted 25 MB `unified` binary (commit `3901dae`) and an early `.pyc` file. `v0.1.0` is now cached by the module proxy, so a rewrite plus force push would change the tagged commits and break the checksum of that version. The tree itself is clean | Choose one: **(a) accept the exposure** (the orchestrator records it and closes this item); **(b) rewrite anyway** (rehearsed with `git filter-repo`; needs a force push, a new tag such as `v0.1.1` on the rewritten history, and the understanding that clones, forks and caches may keep the old data; changing the e-mail address on GitHub does not remove it from history); **(c) rotate**: stop using the address for commits from now on (already done; commits use the noreply address) and treat the old address as public. Also confirm that the GitHub handle `shibuiwilliam` is acceptable (it is the module path) | — |
| H-3 | **Run the harness pilot** (PH-11) | `/task` and `/batch` can only be started by a user | In an interactive session run `/task P0-03`, then `/task P0-07` and `/task P0-08` (one implementation, one docs, one design task), or `/batch` over a few small tasks. The orchestrator then records metrics, adjusts templates, and writes the decision-log entry | PH-12 |
| H-4 | **Confirm the provisional decisions** (section 3) | Public-API and policy decisions were taken with the recommended option and recorded as open questions. v0.1.0 shipped with them | Reply per item: accept, or change. Accepted items are closed in `docs/plan/risks.md`; `api.md` §14/§15 lose the word "provisional". A change to a public API now needs a minor version (v0.x rules, `docs/release.md` §5) | Removing "provisional" from the compatibility promise |
| H-5 | **Decide about the Actions triggers** | Only `docs.yml` has its triggers restored (it deploys the site). `ci.yml` and `autobahn.yml` are still manual-only (D-124). Public repositories have free minutes | Say "restore" and the orchestrator re-enables `push`, `pull_request` and `schedule` as the comments in the workflow files say; or keep them manual. Either way run `ci.yml` once by hand on the tagged commit: the last full run failed on `test (go 1.26)` (a timing problem that was fixed locally) | A CI badge and checks on PRs |
| H-6 | **Decide whether to do P2-25** (`internal/dispatch` split) | Optional refactor that was skipped on purpose | Answer "do it" or "drop it". If dropped, the orchestrator marks the task dropped | — |
| H-7 | **Re-measure performance on a quiet Linux machine** (Q-05, D-110) | The 10x goal is not met (1.3-5.8x per one process; jsonl about 13x). Needs hardware the orchestrator does not control | Run the benchmark suite described in `docs/benchmarks.md` on a quiet Linux host and share the output, or accept that no multiplier is claimed | Any performance claim; none is made until then |
| H-8 | **Confirm the language switch** | The base language of the project changed from Japanese to English (documents, `CLAUDE.md`, `PLAN.md`, harness vocabulary) | Review the commits titled `docs(i18n)`; tell the orchestrator about any term you want changed. The Japanese site (P14-29) stays a localization | — |

### 1.1 Settings left from the publication (H-1)

Done by the orchestrator on 2026-12-25: the repository is public (by the user), Pages is enabled with source **GitHub Actions**, `docs.yml` deploys on push to `main`, the site answers with HTTP 200, `v0.1.0` is tagged and released, and pkg.go.dev serves the module.

Still to do:

1. Settings, Code security: enable **private vulnerability reporting** (currently off; `SECURITY.md` points to it).
2. Settings, General: enable **Discussions** (currently off; the issue forms link to it).
3. Create the labels `compatibility` and `needs-triage` (the issue templates use them; `bug`, `documentation` and `enhancement` already exist).
4. Tell the orchestrator. It then runs `docscheck -release` and the `docs-smoke-published` job once against `v0.1.0`, and checks the site search and links.
5. Optional (Q-18, OQ-8): branch protection for `main`. The current policy is none for now, squash merge only.

## 2. Stalled work (no human decision needed, waiting on something else)

| Task | State | Waiting on | Next step |
|---|---|---|---|
| PH-12 Harness operating guide | Not started | PH-11 (H-3) | Write `docs/harness/README.md` from the pilot results |

Ready to start (unblocked by the publication; no human decision needed, only a go-ahead on priority):

| Task | State | Next step |
|---|---|---|
| P14-29 Japanese site | Not started | Translate every page into `site/docs/ja/`; English is the source (D-072) |
| P14-33 Zensical evaluation | Not started | Evaluate and record a decision **before 2027-05-05** (mkdocs-material end of maintenance) |

Not stalled but worth knowing:

- Closed by D-124: P0-04 (CI) and PH-10 (harness self-test in CI). GitHub Actions results are not required; the gate is local `make verify`.
- Done with the publication: P14-28 (site) and P13-08 (v0.1.0); the graphql DataLoader fix is committed and pushed.
- The language switch to English is done (D-123): documents, `CLAUDE.md`, `PLAN.md`, harness vocabulary and tooling. Japanese remains only as test data and in the ja-site data.
- Follow-ups with no owner yet are in `docs/plan/backlog.md` (for example the `NOTICE` entry for pydantic, which has no version, commit or license yet; the larger chat sample P13-06; and checks of `features.md`, `install.md` and `reference/grpcx.md` against the gRPC-Web section).

## 3. Provisional decisions that need your confirmation

These were decided with the recommended option so that work could continue, and v0.1.0 shipped with them. Each is recorded in `docs/plan/risks.md` (Open Questions) or in the decision log.

| ID | Subject | Provisional choice |
|---|---|---|
| Q-15 (G-1 to G-5) | GraphQL public API | Injected types limited to `HTTPConnection` and `SecurityScopes`; resolver methods registered explicitly; camelCase and `[T!]!`; `//fastapi:internal` allowed in `core/export*.go`; GraphQL over HTTP 2024 status codes |
| Q-16 (RPC-1 to RPC-6) | gRPC public API and dependencies | Shared bridge with `core`; `grpcx.Of(app)` registration; grpc-go pinned to v1.84.1; injected types as in GraphQL; unhandled errors map to `Unknown`; **gRPC-Web is on by default** (`GRPCWeb(true)`) on the app's own port |
| Q-17 (AR-1 to AR-3) | Compatibility policy and the pre-0.1.0 breaking-change batch | v0.x may break in a minor version; stable and experimental tracks; `graphql`, `grpcx`, `telemetry` and the engine API of `schema` are experimental in v0.1.0 |
| Q-18 (OQ-1 to OQ-8) | Contributor and public files | Contributor Covenant 3.0 with GitHub-only reporting; security response target 7 days best effort; Discussions on (not enabled yet, H-1); no CLA or DCO; root files in English only; AI-use disclosure optional; squash merge only; no branch protection yet |
| D-101 | WebSocket `Origin` check | Default behaviour as recorded in the decision log |
| D-107, D-108, D-111 | Graceful shutdown and the 1012 close frame | As recorded |
| D-110, D-112 | Performance claims and stream chunk coalescing | No multiplier is written anywhere; HTTP chunk boundaries of fast streams are coalesced (bytes identical) |
| PID-1 | Exit code of the server as PID 1 | 0 on a graceful stop |
| `api.md` §14, §15 | Compatibility promise text | Marked provisional until Q-15 to Q-17 are answered |
| `/task`, `/batch` skills | Permissions | They pre-approve `git add` and `git commit`; `git push`, `-A`, `--amend` and `--no-verify` are not allowed |
