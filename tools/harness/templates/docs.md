## タスク
PLAN.md の {{.ID}}: {{.Title}}（agent: {{.TaskAgent}}）

担当: `{{.Subagent}}`（docs）。deps: {{.Deps}}

## 目的と DoD
{{.Body}}

## 参照
{{template "refs" .}}
## 範囲
{{template "scope" .}}
## 制約
{{template "constraints" .}}- API のシグネチャ・既定値・挙動などの事実は、この依頼文または既存のコード・文書に書かれたものだけを使う。推測で書かない。
- `docs/`・`README.md`・`CHANGELOG.md`・`NOTICE`・`examples/**/README.md` の外は編集しない。
- `CLAUDE.md`・`PLAN.md`・`docs/` は日本語で書く。

## 報告してほしいこと
{{template "report_author" .}}
