---
name: batch
description: Runs several tasks whose edit scopes do not overlap as one wave, in parallel (by default the scopes are split in the shared working tree; --worktree isolates each one in a worktree), and goes through T2 verification and a commit per task. --t3 also runs the T3 batch regression (fa-tester, REG-n). Does not create PRs and does not push. Use only when the user explicitly starts it with /batch.
argument-hint: "[--worktree] [--t3] <task-id>..."
disable-model-invocation: true
allowed-tools:
  - Bash(git add *)
  - Bash(git commit *)
disallowed-tools:
  - Bash(git push *)
  - Bash(git add -A*)
  - Bash(git add --all*)
  - Bash(git add -u*)
  - Bash(git add -f*)
  - Bash(git add --force*)
  - Bash(git add .)
  - Bash(git commit -a*)
  - Bash(git commit --all*)
  - Bash(git commit --amend*)
  - Bash(git commit --no-verify*)
---

# /batch: parallel execution of a wave and batch regression

- Arguments: `$ARGUMENTS`
  - A sequence of task IDs (in the form `P2-25` or `PH-10`): the tasks to advance in parallel in this wave
  - `--worktree`: isolate each owner in a worktree (by default, the scopes are split in the shared working tree)
  - `--t3`: run T3 (batch regression) after the wave. If only `--t3` is given with no task IDs, run only T3
  - If there is neither a task ID nor `--t3`, do nothing, guide the user to `/next`, and stop
- This is this project's skill, and it is different from the `/batch` bundled with Claude Code (which creates PRs). **Do not create PRs. Do not push.**
- The steps for each task (pre-check, the table of owners and risk classes, the brief, checking reports, the response for each status, review, the T2 commands, recording, and the commit message style) are the same as in the `/task` skill (`.claude/skills/task/SKILL.md`). Read that file with Read and follow the steps written there (read `$0` in that file as each task's ID. However, for the `scope check` in step 5 of `/task` and the comparison of the "state before starting" in step 8, the way steps 4 and 5 of this document are written takes precedence). Only the parts specific to parallelism are written here.

## Always observe (keep even if the context is compacted)

1. **Do not push. Do not create PRs.** When T3 passes, only tell the user that it is "ready to push".
2. Only the orchestrator edits the plan (`PLAN.md`, `docs/plan/**`). Change states with `./scripts/harness plan set`.
3. Start sub-agents with `subagent_type` set to `fa-*`, and do not pass `model`. Do not substitute a general-purpose agent.
4. Split commits by task, and stage only that task's files explicitly with `git add -- <paths>...`. Do not use `-A`, `.`, `-u`, or `-f`. Do not stage `.vscode/`, `IDEATION.md`, `.harness/`, `.claude/settings.local.json`, secrets, or changes that existed before starting.
5. Do not rewrite history (no amend, rebase, or reset). Do not use `--no-verify`.
6. Do not pass the author's conclusions to the reviewer.
7. Confirm with the user any judgment that concerns the public API and the compatibility policy.

## 1. Pre-check and combination check

1. For each ID, read `./scripts/harness plan show <ID>`, and as in step 0 of `/task`, decide the state (todo with deps complete, or doing to resume), the owner, the risk class, and the glob of the edit scope. Remove IDs that do not meet the conditions, and state the reason.
2. Check the combination.
   - The glob edit scopes do not overlap.
   - Two or more tasks do not touch a shared file. Shared files are `tools/facadegen/api.txt`, `surface.txt`, the root generated files (`app.go`, `di.go`, `requests.go`, `responses.go`), `go.mod`, `go.sum`, `Makefile`, `.golangci.yml`, `docs/compat.md`, `docs/design/api.md`, the site settings such as `site/mkdocs.yml`, and `site/docs/en/reference/`.
   - In the shared working tree, a package that one task edits is not imported by a package of another task (because a half-finished change in one would break the build or tests of the other). Judge the direction of dependencies by `docs/design/layout.md` §3, and if in doubt, check with `go list -deps <pkg>`.
   - Tasks with `agent: main` are not run in parallel (they are run serially before or after the wave).
   - One wave should have up to 4 tasks as a guideline.
3. If there is a conflict, ask the user whether to split the waves or to use `--worktree`. If there is no conflict, proceed without confirmation.

## 2. Preparation

- Record `git status --porcelain` as the "state before starting".
- For `--worktree`: a worktree is created from the current HEAD (`worktree.baseRef: "head"`), so uncommitted changes do not enter it. If a task depends on uncommitted changes, first commit them or ask the user.
- For each task, do the following.
  1. `./scripts/harness plan set <ID> doing`
  2. `./scripts/harness brief <ID> --role <role> --scope <glob> [--scope <glob>...]`. **Specifying the scope is required.** (The SubagentStop gate checks the reported `files_changed` against the brief's scope. D-038.)
  3. If needed, add supplements as in step 2 of `/task`.
- In the shared working tree, do not take a `scope snapshot` (other owners' changes would be mixed in, so the check is done with `--reported` in step 4).

## 3. Start in parallel

- In one message, call the Agent tool once per task. `subagent_type` follows the table of owners, `description` is `<ID> <role>`, and `prompt` is the brief plus supplements. Do not pass `model`.
- Only with `--worktree`, add `isolation: "worktree"` to each call.
- Wait for the completion notifications of all of them. While waiting, step 4 may proceed for the tasks that have finished.

## 4. Handling results for each task

From the finished tasks in order, do step 3 of `/task` (checking reports and the response for each status) and step 4 (review for each risk class). Points specific to parallelism are as follows.

- **Shared working tree**
  - Use `./scripts/harness scope check <ID> --reported --role <role>` to confirm that the files the owner reported are within the brief's scope. In the shared working tree, other owners' changes are mixed in, so the whole-snapshot comparison is not used. For missing reports, before T2, compare `git status --porcelain` with the state before starting, and confirm that no file exists that belongs to no task.
  - The R1 check and the R2 review are limited to that task's `files_changed`. The R2 brief lists the paths and says: "The diff of this task is limited to the following files. Other changes belong to other tasks, so do not look at them."
- **Worktree**
  1. The owner's result returns the worktree path and branch (if there are no changes, the worktree is removed automatically). Use `git -C <worktree> status --porcelain` to confirm that the changes match the reported `files_changed`.
  2. The R1 check and the R2 review are done on the diff inside the worktree (the R2 brief gives the worktree path and has the reviewer use `git -C <worktree> diff`).
  3. Import: `git -C <worktree> add -- <files_changed...>`, then `git -C <worktree> commit -m "wip(<ID>): import"` (a commit only on the worktree's branch), and then in the main working tree `git cherry-pick --no-commit <that commit>`. If there is a conflict, stop, and ask the user whether to resolve it or to redo that task serially.
  4. After that task is committed (step 5), clean up with `git worktree remove <worktree>` (if it is locked, `git worktree unlock <worktree>` first) and `git branch -D <branch>`.

## 5. T2 and commits

1. Gather the changes of all tasks in the wave, and run T2 of step 5 of `/task` (pass the wave's Go-related files to `scripts/verify-quick`). If it fails, identify the cause task, send it back to its owner with SendMessage, or, for small ones, fix it yourself and retry.
2. For each task in order, do step 6 (recording), step 7 (`plan set <ID> done` and `plan lint`), and step 8 (commit) of `/task`. Split commits by task. The plan files also include state changes of other tasks, but since they are the orchestrator's record, they may be included as they are.

## 6. T3 (batch regression)

When to run it: when `--t3` is given. Even without it, when a phase or milestone is completed in this wave (`./scripts/harness plan summary`), or 2 to 3 waves after the previous T3, or before a push, recommend to the user that T3 be run.

1. The target is the `HEAD` after the wave's commits (a committed snapshot).
2. The label is `REG-<n>`. Add 1 to the largest number in `.harness/runs/REG-*` (search with Glob).
3. Read `${CLAUDE_SKILL_DIR}/t3-brief.md` with Read, and fill in `<REG-ID>`, `<COMMIT>`, `<MAIN>` (the absolute path of the main working tree), and `<SCRATCH>` (the absolute path of this session's scratchpad).
4. Start it with `subagent_type: "fa-tester"` (do not pass `model`). Run it in the background, and proceed with other work in the meantime.
5. Result: confirm with `./scripts/harness report show REG-<n>` that the report was recorded in `.harness/runs/REG-<n>/`. For a failure, identify the cause commit (with `git log` and `git blame`) and the task, and ask `fa-implementer` for the fix (the brief uses the original task's ID with `--role impl`, and the supplement includes the T3 failure and the reproduction commands). Pass the fix through T2 and commit it as `fix(...)`. Record flaky tests and existing problems in `docs/plan/backlog.md` or as a new task.
6. If it passes (or only known problems remain), tell the user that it is "ready to push". Do not push.

## 7. Report to the user

- The result of each task (commit hash and subject, risk class, and review verdict), and the result of T2
- Tasks that were removed, conflicts, and points that need the user's decision
- If T3 was run, the result of `REG-<n>`; if not, when it should next be run
- Measurements (PH-11): the number of gate send-backs per task (`./scripts/harness metrics --task <ID>`), review round trips, places where the orchestrator corrected things by hand, and import conflicts
