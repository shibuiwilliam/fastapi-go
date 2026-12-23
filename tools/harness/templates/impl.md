## タスク
PLAN.md の {{.ID}}: {{.Title}}（agent: {{.TaskAgent}}）

担当: `{{.Subagent}}`（impl）。deps: {{.Deps}}

## 目的と DoD
{{.Body}}

## 参照
{{template "refs" .}}
## 範囲
{{template "scope" .}}
## 制約
{{template "constraints" .}}- **テストを先に書く。** 期待値は参照実装（ソースとテスト）の挙動から導き、失敗を確認してから実装する。
- `gofmt`、`go vet ./...`、`go test -race` を対象パッケージで通す。性能に関わる変更はベンチマークも実行する。

## 報告してほしいこと
{{template "report_author" .}}
