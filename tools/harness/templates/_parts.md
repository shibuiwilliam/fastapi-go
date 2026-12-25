{{define "refs"}}{{range .Refs}}- {{.}}
{{end}}{{if not .Refs}}- (the PLAN.md task lists no references; find the relevant parts in the table of CLAUDE.md §2 and in `docs/reference/*.md`)
{{end}}- Root of the reference implementations: {{.RefDir}} (read-only)
- Main working tree: {{.Root}}
{{end}}
{{define "scope"}}- Files / packages you may edit:{{if .Scope}}
{{range .Scope}}  - `{{.}}`
{{end}}{{else}} not specified (keep it to the minimum the task needs)
{{end}}- Do not touch: PLAN.md and `docs/plan/`, `.ref/`, packages outside the scope, git history operations such as commit
{{end}}
{{define "constraints"}}- Follow CLAUDE.md §3 (design principles), §10 (compatibility) and §12 (conventions and dependency policy).
- If a design decision is needed, stop instead of guessing and report `status: needs_design`.
{{end}}
{{define "report_author"}}- The list of changed files and the key points
- The commands you ran for tests and their results (include the output of failures)
- Open points, decisions you deferred, and compatibility differences (anything that belongs in `docs/compat.md`)
- Finally, the `harness-report` block (CLAUDE.md §16.6; `role` is `"{{.Role}}"`, `task` is `"{{.ID}}"`)
{{end}}
