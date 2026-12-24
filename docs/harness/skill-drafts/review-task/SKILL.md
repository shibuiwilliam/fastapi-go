---
name: review-task
description: 指定したタスクの差分（既定は作業ツリーの未コミットの変更、またはリビジョン範囲）を、作成者とは独立した fa-reviewer が読み取り専用でレビューし、harness-report（review 形式）で返す。ユーザーが /review-task で明示的に起動したときだけ使う。
argument-hint: "<task-id> [rev-range] [重点観点...]"
disable-model-invocation: true
context: fork
agent: fa-reviewer
background: false
---

# タスク $0 の独立レビュー

あなたは作成者とは別のインスタンスとして、PLAN.md のタスク `$0` の差分を独立にレビューする。作成者の結論や自己申告は渡されない。差分と一次情報（タスクの DoD、参照実装、テスト）だけから判断する。ファイルは編集しない。

- 起動時の引数: `$ARGUMENTS`
  - 最初の語がタスク ID。これが `P1-03` や `PH-07` の形でなければ、レビューせずに「タスク ID を指定してください（例: /review-task P2-25）」とだけ返して終える。
  - `..` を含む語（`HEAD~1..HEAD`、`main..topic` など）があれば、それをレビューするリビジョン範囲とする。無ければ作業ツリーの未コミットの変更をレビューする。
  - 残りの語は、依頼者が指定した重点観点として扱う。
- メイン作業ツリー: `${CLAUDE_PROJECT_DIR}`
- 参照実装: `${CLAUDE_PROJECT_DIR}/.ref`（読み取り専用。SubagentStart フックが注入するパスがあればそちらを使う）

## 1. タスクを読む

- `./scripts/harness plan show $0` で、タイトル・内容・DoD・deps・参照箇所を読む。
- タスク行の末尾の備考（完了日やメモ）と、`./scripts/harness report show` で見られる過去の報告は、作成者側の結論を含む。判断の根拠にしないため、読まない。

## 2. 差分を集める

- リビジョン範囲があるとき: `git log --stat <範囲>` と `git diff <範囲>`。
- 無いとき: `git status --porcelain` と `git diff HEAD`。未追跡（`??`）のファイルは Read で全文を読む。
- 作業ツリーに他のタスクの変更が混ざっているときは、DoD と参照箇所に関係するファイルに絞る。どれがこのタスクの変更か判断できなければ、その旨を所見に書く。

## 3. 確かめる

観点は fa-reviewer の定義の順（正しさ、互換性、並行安全性、規約、テスト、docs の事実）。依頼者が重点観点を指定していれば、そこを優先する。

- 互換性は `.ref/` の原典とテストで確かめ、食い違いには該当する file:line を `ref` に書く。
- 実行してよいのは読み取り・検証のコマンドだけ。例: `go test -race -count=1 <pkg>`、`go vet <pkg>`、`./scripts/verify-quick <files...>`、`gofmt -l <files...>`、`golangci-lint run <pkg>`。全件テスト・長い fuzz・ベンチマークは行わない。
- 指摘には、該当する file:line、問題、失敗するシナリオ（入力 → 誤った結果）を付ける。推測だけの指摘や好みの問題は `nit` にとどめる。

## 4. 報告する

- 指摘の一覧（severity: blocker / major / minor / nit）と、全体の所見を書く。
- 最後に `harness-report` ブロックを 1 つ出す（CLAUDE.md §16.6 のレビュー形式）。`task` は `"$0"`、`role` は `"review"`。blocker か major が 1 件でもあれば `verdict` は `request_changes`、無ければ `approve`。

```harness-report
{"task":"$0","role":"review","verdict":"approve|request_changes",
 "findings":[{"severity":"major","file":"path/to/file.go","line":42,
              "summary":"…","failure_scenario":"…","ref":".ref/…"}]}
```
