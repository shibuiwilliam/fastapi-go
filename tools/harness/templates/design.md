## Task
{{.ID}} in PLAN.md: {{.Title}} (agent: {{.TaskAgent}})

Assignee: `{{.Subagent}}` (design). deps: {{.Deps}}

## Goal and DoD
{{.Body}}

## References
{{template "refs" .}}
## Scope
{{template "scope" .}}
## Constraints
{{template "constraints" .}}- Check the details of behaviour in the originals under `.ref/`. The research notes are only summaries.
- For a decision that affects the public API or the compatibility policy, state the options, the trade-offs and a recommendation, and list it in `decisions_needed`.
- Recording in the decision log is done by the orchestrator, who can edit `PLAN.md`.

## What to report
{{template "report_author" .}}
