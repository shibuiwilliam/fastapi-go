# Operation of development with sub-agents (originally CLAUDE.md §11 second half and §15)

This document moves, verbatim in PH-09 (2026-12-23), the summary of the structure at the top of the original `CLAUDE.md`, "How one task is run" in §11, and §15.2 to §15.4. The command list in §11 and the structure and model assignment in §15.1 are needed by everyone, so they stay in `CLAUDE.md`.

- **Section numbers are the same as in the original `CLAUDE.md`.** A reference such as "CLAUDE.md §15.4" points to §15.4 of this document.
- **When to read**: when the orchestrator (main session) runs tasks, when writing a brief or supplementing the output of `brief`, and when running in parallel (worktree). Also when a sub-agent wants to check the steps before and after its own step.
- "§N" in the text refers to the section numbers of the original `CLAUDE.md`. §13, §15.1, and §16.6 are in `CLAUDE.md`. The rest of §16 is in [`design.md`](design.md).

---

## 0. Summary of the structure (originally at the top of CLAUDE.md)

**Development proceeds with Claude Code sub-agents.** The main session acts as the orchestrator and assigns a model according to the category of the task.
- Design: **Opus 5.5**
- Development, implementation, review, and testing: **Sonnet 5.5**
- Documentation writing: **Haiku 5.5**

For operating details, see §15. For the design of the development harness that supports it (agent definitions, hooks, skills, harness CLI), see §16.

## 11. Development workflow (second half: how one task is run)

The first half, the "commands", stays in `CLAUDE.md` §11.

### How one task is run
The owner of each step (orchestrator / sub-agent) and the model assignment follow §15.

1. **Orchestrator**: selects a task from `PLAN.md` and marks it `[~]` (start).
   - Checks that the dependency tasks are complete.
   - Reads the task's `agent:` and decides which sub-agent and model to start.
2. **Owner sub-agent**: reads the corresponding reference implementation (`.ref/`) and research notes (`docs/reference/`). When the behavior is unclear, reads the tests of the reference implementation.
3. **impl / test (Sonnet)**: **Writes the compatibility tests first.**
   - Derives the expected values from the behavior of the reference implementation.
   - Uses golden files in `compat/` if possible.
   - For a feature equivalent to a tutorial, adds a sample to `examples/` and writes its test too.
4. **impl (Sonnet)**: implements. Writes godoc for public APIs and states the corresponding FastAPI API name.
5. **impl (Sonnet)**: runs **only the task-level verification (T1)** (§15.5). `gofmt`, `go vet`, and `go test -race -count=1` for the changed packages (new tests up to `-count=3`), and `golangci-lint run <changed packages>`. Full test runs, long fuzzing, repetitions with `-count=20` or more, and benchmark comparisons are **not done here** (they are done in the batch regression (T3)).
6. **review (Sonnet. A different instance from the author)**: **only tasks whose risk class is R2 in the table of §15.5** are reviewed independently (R1 is checked by the orchestrator against the diff; R0 has no review). **Only blocker and major findings are sent back for fixes.** Minor and nit findings go into `docs/plan/backlog.md` and are cleaned up together. Re-review after a fix happens only when a major finding of R2 has been fixed (the same reviewer confirms again; the scope is only the locations of the findings).
7. **Orchestrator**: **wave-level verification (T2)**: `go build ./...`, `go vet ./...`, `facadegen -check`, and the tests of the changed packages, for the changed scope. When it passes, commits immediately and merges into main (push comes after the batch regression). For the sub-agent's report, only the failed items and compile errors outside the scope are checked.
8. **docs (Haiku)**: if needed, updates `docs/compat.md` (record of incompatibilities) and the user documentation. The orchestrator records design decisions in the decision log in `PLAN.md`.
9. **Orchestrator**: marks the task in `PLAN.md` as `[x]` and writes the completion date. Also updates the progress summary. Adds newly found tasks.
10. **Orchestrator**: commits in small units (Conventional Commits: `feat(schema): ...`, `fix(uvicorn): ...`).

## 15. Sub-agent operation

### 15.1 Structure and model assignment

It is in `CLAUDE.md` §15.1 (not moved).

### 15.2 Rules

**How to start**
- **Start with the defined sub-agents.** Specify `fa-designer` / `fa-implementer` / `fa-tester` / `fa-reviewer` / `fa-docwriter` as the `subagent_type` of the Agent tool (the definitions are in §16.3).
- **Do not pass the `model` parameter of the Agent tool.**
  - The model is pinned to its full ID in the frontmatter of the definition file.
  - A `model` given at call time overrides the frontmatter. Moreover, the `opus` / `sonnet` aliases may resolve to a newer version (such as the 5.6 series), so a model different from the one specified may run.
  - Enforced by a deny in permissions (§16.9).
- **Order of startup.** Before PH-01, which creates the agent definitions, no sub-agent is started. PH-01 and PH-02 are done directly by the orchestrator.
- **Definitions are loaded at session start.** After adding or changing a definition in `.claude/agents/`, it cannot be used as a `subagent_type` until Claude Code is restarted (or reloaded with `/agents`); otherwise you get `Agent type not found`. Until the restart is done, do not start a general-purpose agent with a specified model in place of `fa-*` (it is denied, and the pinning breaks).
- **Do not start too many.** Work that takes only a few tool calls (updating `PLAN.md`, a one-line fix, a run to confirm something) is done directly by the orchestrator.

**Division of roles**
- **Test first.** For features where compatibility matters, the test / impl agents derive the expected values from the reference implementation and write the failing tests first.
  - For a small task, one impl agent may handle both the tests and the implementation.
  - For a large task, test writing (test) and implementation (impl) may be split between different agents.
- **Review is done by a separate instance.** The review agent is not given the author's conclusions. Only the following is given.
  - The diff
  - The task's DoD
  - The reference locations
- Fixes for findings are made either by the original impl agent (continued with SendMessage) or by a new impl agent.

**Escalation and verification**
- **Escalate design ambiguities.** When an impl / test agent meets a spec ambiguity or a point that needs a design decision, have it report instead of guessing.
  - The orchestrator either decides itself, or has the design (Opus) agent examine it.
  - Record what is decided in the decision log.
  - Major decisions that involve the public API or the compatibility policy are confirmed with the user.
- **Fact checking of documents.** The orchestrator gives the docs (Haiku) agent the facts in the brief, such as API signatures, default values, and behavior. Documents that explain API behavior go through review (Sonnet).
- **Verification is the orchestrator's responsibility.** Do not take a sub-agent's report at face value. Before judging a task complete, run `make test lint` yourself (`make compat` and `make bench` if needed).

**Parallel execution and state management**
- **Unit of parallelism.** Tasks that do not depend on each other (different packages) are run in parallel by starting sub-agents at the same time.
  - When several agents edit the same working tree at once, use `isolation: "worktree"`.
  - The orchestrator does the merging.
- **Notes on worktrees.**
  - A worktree does not have `.ref/`, which is gitignored. The SubagentStart hook injects the absolute path of `.ref/` in the main working tree (§16.7).
  - Worktrees are set to be created from the current HEAD (`worktree.baseRef: "head"`). Uncommitted changes do not enter a worktree, so commit before running in parallel.
  - A sub-agent inside a worktree reads the CLAUDE.md of the main working tree, not the one on the worktree side.
- **Centralized state management.** Only the orchestrator handles `PLAN.md`, the decision log, and commits. Sub-agents may edit files, but they do not edit `PLAN.md` or `docs/plan/`, and they do not commit.

### 15.3 Standard pipeline for each task

```
design : design(Opus) ─→ orchestrator confirms ─→ reflected in decision log / docs/design (major decisions are confirmed with the user)
impl   : impl(Sonnet: test first + implementation + T1) ─→ [review(Sonnet) only for R2] ─→ [fix blocker/major] ─→ T2 ─→ commit ─→ [docs(Haiku)]
test   : test(Sonnet: T1) ─→ T2 ─→ commit (golden files come from the real FastAPI, so review is skipped. R2 only when harness changes are included)
docs   : docs(Haiku) ─→ [review(Sonnet): only when the source of a fact is outside the brief] ─→ docscheck ─→ commit
batch  : T3 (batch regression) over several waves at once ─→ failures go back to fixes per task ─→ push
```

### 15.5 Verification tiers and whether review is needed (D-084)

For speed, verification is split into three tiers, and **for each task only the minimum necessary verification and review is done**. Regression tests and full test runs are done together in the batch regression (T3).

| Tier | Who and when | Content | Not done |
|---|---|---|---|
| **T1 task** | Owner sub-agent. Before the task is complete | `gofmt -l`, `go vet <pkg>`, `go test -race -count=1 <pkg>` (new tests up to `-count=3`), and `golangci-lint run <pkg>` for the changed packages. Golden tests and mutation tests (a few boundary values). Check hello's allocs only when the hot path is touched | Full `go test ./...`, lint for the whole repo, fuzzing (anything over 10 seconds), `-count=10` or more, combinations of `-cpu`, benchmark comparisons, verification of other agents' packages |
| **T2 wave** | Orchestrator. At the end of a wave (several tasks run in parallel) | `go build ./...`, `go vet ./...`, `go run ./tools/facadegen -check`, `plan lint`, and the tests of the changed packages. If they pass, commit (push comes after T3) | Full test runs, full lint |
| **T3 batch regression** | The orchestrator asks the dedicated test owner (`fa-tester`) and runs it in parallel. **Every 2 to 3 waves, at phase boundaries, at milestones, and before push** | `make verify` (gofmt, vet, build, `go test -race ./...`, `golangci-lint run ./...`, plan lint), `make compat` / `compat-ref`, short fuzzing (20 seconds each), repetitions of concurrent tests (`-count=20`, `-cpu 1,2,4,8`), benchmark comparison (thresholds in `docs/benchmarks.md`), and finding flaky tests | — |

**Whether review is needed (risk class)**

| Class | Target | Review |
|---|---|---|
| **R0** | test tasks (those compared with golden files from the real FastAPI), porting of examples, docs (those that docscheck is enough for), updates to plan and design documents, cleanup of minor/nit review findings, mechanical refactoring | None (T1 and T2 only) |
| **R1** | Ordinary impl (feature addition or bug fix in line with the existing design) | **The orchestrator checks the diff and the report.** No independent review is set up |
| **R2** | **Security-related items** (authentication, authorization, signing, cryptography, parsers of untrusted input, injection through headers, logs, SSE, and so on), **concurrency foundations** (goroutines, locks, semaphores, caches, lifecycles), **additions or changes to the public API**, and new implementation of behavior that is important for compatibility | **Set up one independent `fa-reviewer`.** Write only the focus points in the brief (do not have it cover every item) |

- Only **blocker and major** findings are sent back for fixes. Minor and nit findings go into `docs/plan/backlog.md` and are fixed together in one cleanup task (R0) just before the batch regression. However, **minor findings on security are fixed immediately**.
- Re-review after a fix: when a major finding of R2 has been fixed, the same reviewer re-checks only the locations of the findings. Otherwise T1 and T2 are enough.
- Tasks run in parallel in one wave must have file scopes that do not overlap (as before).
- T3 runs against a committed snapshot. (The harness guard rejects `git worktree` and a symlink to `.ref`, so write it out with `git archive <commit> | tar -x -C <scratchpad>/reg`, pass `FASTAPI_REF=<main>/.ref/fastapi` as an environment variable, and delete it when finished.) It is not affected by changes of the next wave that is running in the main working tree.
  - The snapshot has no `.git`, so `fmt-check` of `make verify` (which uses `git ls-files`) passes without checking anything. T3 runs `gofmt -l .` and each step (vet, build, `go test -race ./...`, lint, `make vet-module`, `make examples-modules`, docs-check, plan lint) separately (`.claude/skills/batch/t3-brief.md`).
- If T3 fails, send it back to the owner of the task that caused it. The purpose of T3 is to **detect regressions**. Verification of new features is done in T1 and T2.

### 15.4 Brief template

Sub-agents read CLAUDE.md automatically, but they do not have the conversation context. The brief must always include the following items.
Once the harness is running, `./scripts/harness brief <ID> --role <role>` generates a brief that fills in this template (the template is in `tools/harness/templates/`). The orchestrator checks it, adds the necessary facts, and then passes it on.

```
## Task
PLAN.md <ID>: <title> (agent: <owner role>)

## Purpose and DoD
<Write the content and DoD of PLAN.md as they are, or made more specific>

## References
- Reference implementation: <absolute path>/.ref/<repo>/<file>:<function name>
- Research notes: docs/reference/<file>.md §<section>
- Related design: CLAUDE.md §<section>, docs/design/<file>.md

## Scope
- Files / packages that may be edited: <...>
- Not to be touched: PLAN.md and docs/plan/, packages outside the scope, commits

## Constraints
- Follow §3 (design principles), §10 (compatibility), and §12 (conventions and dependency policy) of CLAUDE.md.
- If a design decision is needed, stop and report it instead of guessing.

## What to report
- List of changed files and key points
- Test commands run and their results (include output if there are failures)
- Unresolved points, points where a decision was held, and compatibility differences (those that should be recorded in docs/compat.md)
- Finally, the harness-report block (CLAUDE.md §16.6)
```
