---
name: handoff
description: Writes the handoff for the next session to .harness/handoff.md (tasks in progress and the next step, uncommitted changes, the last T3, decisions awaiting the user, and cautions). The SessionStart hook of the next session shows it. Use only when the user explicitly starts it with /handoff.
argument-hint: "[note]"
disable-model-invocation: true
---

# /handoff: handoff to the next session

Rewrites `.harness/handoff.md` (`docs/harness/design.md` §16.10). This file is local only (`.harness/` is gitignored), and when the next session starts, the SessionStart hook shows only its first 4,000 bytes.

## Rules to keep

- Write only `.harness/handoff.md`. Do not change `PLAN.md`, `docs/plan/**`, or code. Do not commit.
- **Do not write decisions that should be kept permanently.** They belong in the decision log (`docs/plan/decisions.md`). What goes here is only the temporary context the next session needs to resume work. If the conversation contains a decision that is not recorded in the decision log, confirm with the user whether to record it before writing the handoff.
- Do not copy what is already written in the plan (task content, DoD, the list of completed tasks). Refer to them by ID.
- **Within 3,500 bytes** (roughly 1,100 characters in Japanese). Write the most important items first. Anything beyond the limit is not shown.

## State when the skill starts

!`./scripts/harness plan list --status doing`

!`git status --short --branch`

!`git log --oneline -n 10`

## Steps

1. If there is an existing `.harness/handoff.md`, Read it, carry over the items that are still valid, and drop the items that are finished.
2. For each task in progress, look at `./scripts/harness metrics --task <ID>` to confirm the steps that have advanced. Decide the "next step" together with the context of the conversation (what was asked of the owner, review findings, decisions being awaited).
3. Confirm the last T3 (batch regression). Read `./scripts/harness report show REG-<n>` for the latest number in `.harness/runs/REG-*`, and pick up the target commit and the result.
4. If the arguments (`$ARGUMENTS`) contain a supplementary note, put it under "Cautions".
5. Rewrite `.harness/handoff.md` in the format below (Write). After writing, show its contents to the user.

## Format

```markdown
# Handoff (YYYY-MM-DD HH:MM, HEAD <short hash>, <n> commits not pushed)

## In progress
- <ID> (<owner>): <steps advanced>. Next: <next step>. <related files, and where the agent's report is>

## Uncommitted changes
- <path>: <which task it belongs to, and what to do with it>
- The user's personal files (.vscode/, IDEATION.md) are not committed

## Last T3
- REG-<n> (<commit>): <key points of the result>. Next T3 guideline: <when>

## Awaiting the user's decision
- <point> (<ID> / proposed D-xxx)

## Cautions
- <broken tests, flaky tests, harness trouble, environment assumptions, etc.>

## Next candidates
- <ID>: <reason> (start with /task or /batch)
```

Omit any section for which there is no content.
