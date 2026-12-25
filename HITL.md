# HITL — work that needs a human

This file lists the open work that the orchestrating agent cannot do alone, and the open work that is stalled. It is a snapshot of `PLAN.md` and `docs/plan/` as of 2026-12-25 (217 of 221 tasks done). The orchestrator keeps it current; a maintainer should tick items off or tell the orchestrator.

State of the project: the repository `github.com/shibuiwilliam/fastapi-go` is **public**, the site is **published** at https://shibuiwilliam.github.io/fastapi-go/, and **v0.1.0 is released** (tags `v0.1.0` and `cmd/fastapi-go-vet/v0.1.0`, a GitHub Release with CLI binaries, pkg.go.dev). See D-126.

Standing rules that apply to everything below:

- Pushing and tagging are **never** done without an explicit instruction in the same conversation. Each approval is for one push only.
- Published tags cannot be undone (the module proxy caches them). Fix mistakes in the next patch version (`docs/release.md` §6).
- Skills that start the pipeline (`/task`, `/batch`, `/review-task`, `/handoff`) are user-invoked only.

## 1. Needs a human

Ordered by what matters most now. Everything decided on 2026-12-25 is in section 4.

| # | Item | Why a human is needed | What to do | Unblocks |
|---|---|---|---|---|
| H-1 | **Run the harness pilot** (PH-11) | `/task` and `/batch` can only be started by a user | In an interactive session run `/task P0-03`, then `/task P0-07` and `/task P0-08` (one implementation, one docs, one design task), or `/batch` over a few small tasks. The orchestrator then records metrics, adjusts templates, and writes the decision-log entry | PH-12 |
| H-2 | **Re-measure performance on a quiet Linux machine** (Q-05, D-110) | The 10x goal is not met (1.3-5.8x per one process; jsonl about 13x). Needs hardware the orchestrator does not control | Run the benchmark suite described in `docs/benchmarks.md` on a quiet Linux host and share the output, or accept that no multiplier is claimed | Any performance claim; none is made until then |
| H-3 | **Confirm the language switch** | The base language of the project changed from Japanese to English (documents, `CLAUDE.md`, `PLAN.md`, harness vocabulary) | Review the commits titled `docs(i18n)`; tell the orchestrator about any term you want changed. The Japanese site (P14-29) stays a localization | — |
| H-4 | **Optional: branch protection for `main`** (Q-18 OQ-8) | Repository setting | The current policy is none for now, squash merge only. Settings, Branches, if you want required checks now that CI runs on every PR | — |
| H-5 | **Optional: check the Discussions categories** | Discussions is on with GitHub's default categories | Make sure a Q&A category exists (the issue forms send questions there) | — |

## 2. Work the orchestrator is doing or can start (no human decision needed)

| Task | State | Next step |
|---|---|---|
| P2-25 `internal/dispatch` split | **Done** (2026-12-25, user said "do it"). Public API unchanged; hot-path allocs/op unchanged. Not committed yet | Commit and push (needs the user's go-ahead) |
| Publication checks | Not run yet | `docscheck -release`, then the `docs-smoke-published` job once against `v0.1.0`; check the site search and links |
| First CI run | Waiting for the next push | The triggers of `ci.yml` and `autobahn.yml` are restored but not pushed yet. After the push check every job. The last full run failed on `test (go 1.26)` (timing; fixed locally); fix or explain a red job |
| PH-12 Harness operating guide | Stalled | Waits for PH-11 (H-1) |
| P14-29 Japanese site | Not started | Translate every page into `site/docs/ja/`; English is the source (D-072) |
| P14-33 Zensical evaluation | Not started | Evaluate and record a decision **before 2027-05-05** (mkdocs-material end of maintenance) |

Not stalled but worth knowing:

- Closed by D-127: the manual-only rule of D-124 for the workflows (the gate before a merge or a tag stays local `make verify`).
- The language switch to English is done (D-123): documents, `CLAUDE.md`, `PLAN.md`, harness vocabulary and tooling. Japanese remains only as test data and in the ja-site data.
- Follow-ups with no owner yet are in `docs/plan/backlog.md` (for example the `NOTICE` entry for pydantic, which has no version, commit or license yet; the larger chat sample P13-06; and checks of `features.md`, `install.md` and `reference/grpcx.md` against the gRPC-Web section).

## 3. Provisional decisions

All confirmed by the user on 2026-12-25 with the recommended options (D-127): Q-15 (G-1 to G-5), Q-16 (RPC-1 to RPC-6; `GRPCWeb` default true), Q-17 (AR-1 to AR-3), Q-18 (OQ-1 to OQ-8), D-101, D-107, D-108, D-110 to D-112, exit code 0 for PID-1, the compatibility policy in `api.md` §15, and the permissions of the `/task` and `/batch` skills (they pre-approve `git add` and `git commit`; `git push`, `-A`, `--amend` and `--no-verify` are not allowed). `graphql`, `grpcx` and `telemetry` stay on the experimental track in v0.1.0 (AR-3); moving them to the stable track is a later decision.

## 4. Decided and done on 2026-12-25

| Item | Result |
|---|---|
| Publication (D-126) | Repository public, Pages on (source GitHub Actions), site live, `v0.1.0` and `cmd/fastapi-go-vet/v0.1.0` tagged, GitHub Release with CLI binaries, pkg.go.dev serves the module |
| Repository settings (was H-1) | Private vulnerability reporting enabled, Discussions enabled, labels `compatibility` and `needs-triage` created (`bug`, `documentation`, `enhancement` already existed) |
| History that was published (was H-2; D-125, D-127) | Accepted as is: no rewrite, no new tag for it. The former author e-mail address and a local path in old commits stay public |
| Provisional decisions (was H-4; D-127) | Confirmed (section 3) |
| Actions triggers (was H-5; D-127) | `ci.yml` (push, pull request, weekly), `autobahn.yml` (weekly) and `docs.yml` run automatically again |
| P2-25 (was H-6; D-127) | Do it: done |
