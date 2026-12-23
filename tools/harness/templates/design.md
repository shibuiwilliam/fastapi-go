## タスク
PLAN.md の {{.ID}}: {{.Title}}（agent: {{.TaskAgent}}）

担当: `{{.Subagent}}`（design）。deps: {{.Deps}}

## 目的と DoD
{{.Body}}

## 参照
{{template "refs" .}}
## 範囲
{{template "scope" .}}
## 制約
{{template "constraints" .}}- 挙動の細部は `.ref/` の原典で確認する。調査ノートは要約でしかない。
- 公開 API や互換性方針に関わる判断は、選択肢・トレードオフ・推奨を明記し、`decisions_needed` に挙げる。
- 決定ログへの記録は `PLAN.md` を編集できるオーケストレータが行う。

## 報告してほしいこと
{{template "report_author" .}}
