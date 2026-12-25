---
name: next
description: Shows the next tasks that can be started (not started, with deps complete), with their owner, risk class, and edit scope, and proposes groups that can run in parallel without overlapping scopes (waves). Use when asked "what should be done next", "which tasks can be started", or "which tasks can run in parallel". Read-only: does not change the plan or any files.
argument-hint: "[--agent design|impl|test|docs|main] [count]"
disable-model-invocation: false
---

# /next: tasks that can be started and parallel proposals

**Read-only.** Does not run `plan set`, does not edit files, and does not start sub-agents. It only returns proposals. The user runs them with `/task` or `/batch`.

## Current plan (at the time the skill starts)

!`./scripts/harness plan next`

## Steps

1. If the arguments (`$ARGUMENTS`) specify an owner (such as `--agent impl`) or a count, run `./scripts/harness plan next --agent <owner> --limit <count>` again, and use its result.
2. For each `ready` task above, read `./scripts/harness plan show <ID>` and estimate the following.
   - Owner: `agent:` and the `subagent_type` to start (design → `fa-designer`, impl → `fa-implementer`, test → `fa-tester`, docs → `fa-docwriter`. However, the body of `site/docs/**` is `fa-implementer` under D-088. main → the orchestrator itself)
   - Risk class (`docs/harness/orchestration.md` §15.5): R0 (test, porting examples, docs, plan and design documents, cleanup), R1 (ordinary impl), R2 (security, concurrency foundations, public API, new implementation important for compatibility)
   - Edit scope: estimate the glob from the packages and files that appear in the task body
3. Confirm the scope of tasks that are `in progress` too. It is written in the `scope` of the latest `NNN-<role>-brief.json` under `.harness/runs/<ID>/` (if there is none, estimate from the body). Candidates whose scope overlaps with an in-progress task are not put into a parallel group.
4. Make the parallel groups. The `parallel candidates` of `plan next` is only a guide that picks one per phase, so check again with the following rules.
   - The glob edit scopes do not overlap.
   - Two or more tasks do not touch a shared file. Shared files are `tools/facadegen/api.txt`, `surface.txt`, the root generated files (`app.go`, `di.go`, `requests.go`, `responses.go`), `go.mod`, `go.sum`, `Makefile`, `.golangci.yml`, `docs/compat.md`, `docs/design/api.md`, the site settings such as `site/mkdocs.yml`, and `site/docs/en/reference/`.
   - If the groups run in the shared working tree, a package that one task edits is not imported by a package of another task (do not put a task that changes `core/`, `internal/`, or `schema/` in the same wave as a task that uses the root `fastapi`). Judge the direction of dependencies by `docs/design/layout.md` §3, and if in doubt, check with `go list -deps <pkg>`.
   - Tasks with `agent: main` are not run in parallel.
   - One wave should have up to 4 tasks as a guideline.
5. If `ready` is empty, show the in-progress tasks that need attention (those with no report, those still at `needs_design`, and so on; check with `./scripts/harness report show <ID>`), and the deps that are holding back the tasks that have not started.

## Output

Return the following briefly, in the user's language:

| ID | Title | Owner (subagent_type) | Class | Expected scope | Parallel group |
|---|---|---|---|---|---|

- Recommendation: `/task <ID>` if alone, `/batch <ID> <ID> ...` if in parallel (`/batch --worktree ...` when the scopes cannot be split and you want isolation in a worktree).
- Groups that conflict, and the reasons (overlapping scopes, shared files, direction of imports).
- Points to watch in in-progress tasks (if any).
