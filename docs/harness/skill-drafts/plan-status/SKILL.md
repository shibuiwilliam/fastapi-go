---
name: plan-status
description: Summarizes the progress of the plan (progress by phase, tasks in progress and blocked, the result of plan lint, recent execution records in .harness, recent commits). Use when asked "how is the progress", "where do things stand now", or "what is the state of the plan". Read-only: does not change the plan or files.
argument-hint: "[task-id]"
disable-model-invocation: false
---

# /plan-status: summary of progress

**Read-only.** Does not run `plan set` or `plan summary --write`, does not edit files, and does not start sub-agents.

## State when the skill starts

Progress by phase:

!`./scripts/harness plan summary`

In progress:

!`./scripts/harness plan list --status doing`

Blocked:

!`./scripts/harness plan list --status blocked`

Recent commits and the working tree:

!`git log --oneline -n 8`

!`git status --short --branch`

## Steps

1. Run `./scripts/harness plan lint`, and pick up the number of errors and the main warnings (exit code 1 means there are errors).
2. Run `./scripts/harness metrics | tail -n 25` to read the recent execution records (task, role, status / verdict, number of findings by severity, number of gate send-backs), and the totals by role.
3. For each task in progress, look at `./scripts/harness metrics --task <ID>` and judge how far it has advanced (whether the owner has reported, the review verdict, whether it is still at `needs_design`, and so on).
4. If there is a task ID in the arguments (`$ARGUMENTS`), also read `./scripts/harness plan show <ID>` and `./scripts/harness report show <ID> --all` for that task, and show it in detail.
5. If `.harness/handoff.md` exists, add its key points as the handoff from the previous session, in one to three lines (its contents are also shown by SessionStart).

## Output

Return the following briefly, in the user's language:

- Overall: number of completed / total, and the phases that are in progress or not complete (the table may cover only the phases in progress)
- Tasks in progress: ID, owner, steps advanced, next step
- Blocked tasks and their reasons
- `plan lint`: number of errors and warnings (the content if there are errors)
- Recent runs: tasks with many send-backs or `request_changes`, and those stopped at `needs_design`
- Working tree: whether there are uncommitted changes, and the number of commits not pushed (the user's personal files `.vscode/` and `IDEATION.md` are treated as outside the scope)
- Next work: leave the proposals to `/next`, and only guide the user here in one line
