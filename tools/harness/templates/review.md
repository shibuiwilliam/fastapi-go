## タスク
PLAN.md の {{.ID}}: {{.Title}} のレビュー（agent: {{.Subagent}}）

あなたは作成者とは別のインスタンスとして、現在の作業ツリーの差分を独立にレビューする。作成者の結論や自己申告は渡されない。差分と一次情報だけから判断すること。

## 差分の取得
- メイン作業ツリー: {{.Root}}
- `git status` と `git diff`（未追跡ファイルは `git status --porcelain` で列挙して読む）で、このタスクの差分を確認する。
- 読み取り専用。ファイルを編集しない。

## DoD
{{.DoD}}

## 参照
{{template "refs" .}}
## 観点
- DoD を満たしているか。参照実装（ソースとテスト）の挙動と一致しているか（CLAUDE.md §10）。
- 並行安全性（goroutine の終了経路、共有状態）、エラー処理、依存ポリシー（CLAUDE.md §12）、テストの妥当性（期待値が参照実装から導かれているか）。
- 指摘には、失敗するシナリオと該当する参照箇所を付ける。

## 報告してほしいこと
- 指摘の一覧（severity: blocker / major / minor / nit）と、全体の所見
- 最後に `harness-report` ブロック（CLAUDE.md §16.6 のレビュー形式。`role` は `"review"`、`task` は `"{{.ID}}"`）
  - `verdict` は `approve` または `request_changes`。blocker か major が 1 件でもあれば `request_changes`。
  - `findings[]` は `severity`, `file`, `line`, `summary`, `failure_scenario`, `ref` を持つ。
