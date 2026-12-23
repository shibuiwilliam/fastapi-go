{{define "refs"}}{{range .Refs}}- {{.}}
{{end}}{{if not .Refs}}- （PLAN.md のタスクに参照箇所の記載なし。CLAUDE.md §2 の表と `docs/reference/*.md` から該当箇所を探すこと）
{{end}}- 参照実装のルート: {{.RefDir}}（読み取り専用）
- メイン作業ツリー: {{.Root}}
{{end}}
{{define "scope"}}- 編集してよいファイル / パッケージ:{{if .Scope}}
{{range .Scope}}  - `{{.}}`
{{end}}{{else}} 指定なし（タスクの内容から必要最小限に絞ること）
{{end}}- 触らないもの: PLAN.md と `docs/plan/`、`.ref/`、範囲外のパッケージ、コミットなどの git 履歴操作
{{end}}
{{define "constraints"}}- CLAUDE.md の §3（設計原則）、§10（互換性）、§12（規約・依存ポリシー）に従う。
- 設計判断が必要になったら、推測で進めずに止めて `status: needs_design` で報告する。
{{end}}
{{define "report_author"}}- 変更したファイルの一覧と要点
- 実行したテストのコマンドと結果（失敗があれば出力も）
- 未解決の点、判断を保留した点、互換性の差異（`docs/compat.md` に記録すべきもの）
- 最後に `harness-report` ブロック（CLAUDE.md §16.6。`role` は `"{{.Role}}"`、`task` は `"{{.ID}}"`）
{{end}}
