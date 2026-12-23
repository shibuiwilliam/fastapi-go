## タスク
PLAN.md の {{.ID}}: {{.Title}}（agent: {{.TaskAgent}}）

担当: `{{.Subagent}}`（test）。deps: {{.Deps}}

## 目的と DoD
{{.Body}}

## 参照
{{template "refs" .}}
## 範囲
{{template "scope" .}}
## 制約
{{template "constraints" .}}- 期待値は参照実装（ソースとテスト）または golden から導く。実装側の挙動に合わせてテストを書き換えない。
- 失敗するテストの削除・無効化で通さない。実装の不具合は報告する。

## 報告してほしいこと
{{template "report_author" .}}
