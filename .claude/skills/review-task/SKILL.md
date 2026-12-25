---
name: review-task
description: Has fa-reviewer, which is independent of the author, review read-only the diff of the specified task (by default the uncommitted changes in the working tree, or a revision range), and return the result as a harness-report (review format). Use only when the user explicitly starts it with /review-task.
argument-hint: "<task-id> [rev-range] [focus...]"
disable-model-invocation: true
context: fork
agent: fa-reviewer
background: false
---

# Independent review of task $0

You review the diff of task `$0` in PLAN.md independently, as an instance separate from the author. The author's conclusions and self-reports are not passed to you. Judge only from the diff and the primary sources (the task's DoD, the reference implementation, and the tests). Do not edit files.

- Arguments at startup: `$ARGUMENTS`
  - The first word is the task ID. If it is not in the form `P1-03` or `PH-07`, do not review. Reply only with "Please specify a task ID (e.g. /review-task P2-25)" and end.
  - If any word contains `..` (such as `HEAD~1..HEAD` or `main..topic`), that is the revision range to review. If there is none, review the uncommitted changes in the working tree.
  - The remaining words are the focus points specified by the requester, and are treated as such.
- Main working tree: `${CLAUDE_PROJECT_DIR}`
- Reference implementation: `${CLAUDE_PROJECT_DIR}/.ref` (read-only. If a path injected by the SubagentStart hook exists, use that one)

## 1. Read the task

- Use `./scripts/harness plan show $0` to read the title, content, DoD, deps, and reference locations.
- The notes at the end of the task line (completion date and memo), and past reports viewable with `./scripts/harness report show`, contain the author's conclusions. Do not read them, so that they are not the basis of your judgment.

## 2. Collect the diff

- When there is a revision range: `git log --stat <range>` and `git diff <range>`.
- When there is none: `git status --porcelain` and `git diff HEAD`. Read untracked (`??`) files in full with Read.
- When changes of other tasks are mixed into the working tree, limit the review to the files related to the DoD and the reference locations. If you cannot tell which changes belong to this task, say so in the findings.

## 3. Check

The viewpoints follow the order in the definition of fa-reviewer (correctness, compatibility, concurrency safety, conventions, tests, facts in docs). If the requester specified focus points, give them priority.

- Check compatibility against the original sources and tests in `.ref/`, and for any discrepancy write the relevant file:line in `ref`.
- Only read-only and verification commands may be run. Examples: `go test -race -count=1 <pkg>`, `go vet <pkg>`, `./scripts/verify-quick <files...>`, `gofmt -l <files...>`, `golangci-lint run <pkg>`. Do not run full test runs, long fuzzing, or benchmarks.
- For each finding, give the relevant file:line, the problem, and a failing scenario (input → wrong result). Findings that are only speculation or matters of taste are kept to `nit`.

## 4. Report

- Write the list of findings (severity: blocker / major / minor / nit) and the overall conclusions.
- Finally, output one `harness-report` block (the review format of CLAUDE.md §16.6). `task` is `"$0"`, and `role` is `"review"`. If there is at least one blocker or major, `verdict` is `request_changes`; otherwise `approve`.

```harness-report
{"task":"$0","role":"review","verdict":"approve|request_changes",
 "findings":[{"severity":"major","file":"path/to/file.go","line":42,
              "summary":"…","failure_scenario":"…","ref":".ref/…"}]}
```
