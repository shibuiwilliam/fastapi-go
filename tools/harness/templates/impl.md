## Task
{{.ID}} in PLAN.md: {{.Title}} (agent: {{.TaskAgent}})

Assignee: `{{.Subagent}}` (impl). deps: {{.Deps}}

## Goal and DoD
{{.Body}}

## References
{{template "refs" .}}
## Scope
{{template "scope" .}}
## Constraints
{{template "constraints" .}}- **Write the tests first.** Derive the expected values from the behaviour of the reference implementation (source and tests), confirm that they fail, then implement.
- Make `gofmt`, `go vet ./...` and `go test -race` pass for the target packages. Run benchmarks too for changes that affect performance.

## What to report
{{template "report_author" .}}
