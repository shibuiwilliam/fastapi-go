## Task
{{.ID}} in PLAN.md: {{.Title}} (agent: {{.TaskAgent}})

Assignee: `{{.Subagent}}` (test). deps: {{.Deps}}

## Goal and DoD
{{.Body}}

## References
{{template "refs" .}}
## Scope
{{template "scope" .}}
## Constraints
{{template "constraints" .}}- Derive the expected values from the reference implementation (source and tests) or from golden files. Do not rewrite a test to match the behaviour of the implementation.
- Do not make tests pass by deleting or disabling failing ones. Report defects in the implementation.

## What to report
{{template "report_author" .}}
