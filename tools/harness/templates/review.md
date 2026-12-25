## Task
Review of {{.ID}} in PLAN.md: {{.Title}} (agent: {{.Subagent}})

You are a separate instance from the author and review the diff of the current working tree independently. You are not given the author's conclusions or self-assessment. Judge only from the diff and the primary sources.

## Getting the diff
- Main working tree: {{.Root}}
- Check the diff of this task with `git status` and `git diff` (list untracked files with `git status --porcelain` and read them).
- Read-only. Do not edit any file.

## DoD
{{.DoD}}

## References
{{template "refs" .}}
## Points to check
- Does it meet the DoD? Does it match the behaviour of the reference implementation (source and tests) (CLAUDE.md §10)?
- Concurrency safety (exit paths of goroutines, shared state), error handling, the dependency policy (CLAUDE.md §12), and the validity of the tests (are the expected values derived from the reference implementation?).
- Attach a failing scenario and the relevant reference location to each finding.

## What to report
- The list of findings (severity: blocker / major / minor / nit) and your overall assessment
- Finally, the `harness-report` block (the review format of CLAUDE.md §16.6; `role` is `"review"`, `task` is `"{{.ID}}"`)
  - `verdict` is `approve` or `request_changes`. If there is at least one blocker or major, use `request_changes`.
  - Each entry of `findings[]` has `severity`, `file`, `line`, `summary`, `failure_scenario` and `ref`.
