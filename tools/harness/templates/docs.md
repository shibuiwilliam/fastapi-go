## Task
{{.ID}} in PLAN.md: {{.Title}} (agent: {{.TaskAgent}})

Assignee: `{{.Subagent}}` (docs). deps: {{.Deps}}

## Goal and DoD
{{.Body}}

## References
{{template "refs" .}}
## Scope
{{template "scope" .}}
## Constraints
{{template "constraints" .}}- Use only facts (API signatures, default values, behaviour) that appear in this brief or in existing code and documents. Do not guess.
- Do not edit anything outside `docs/`, `README.md`, `CHANGELOG.md`, `NOTICE` and `examples/**/README.md`.
- Write `CLAUDE.md`, `PLAN.md` and `docs/` in English.

## What to report
{{template "report_author" .}}
