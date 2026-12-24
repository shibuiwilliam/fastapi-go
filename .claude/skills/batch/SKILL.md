---
name: batch
description: 編集範囲が重ならない複数のタスクを 1 ウェーブとして並列に実行し（既定は共有の作業ツリーで範囲を分ける。--worktree で worktree に隔離）、T2 検証とタスクごとのコミットまで行う。--t3 で T3 バッチ回帰（fa-tester、REG-n）も行う。PR は作らず push もしない。ユーザーが /batch で明示的に起動したときだけ使う。
argument-hint: "[--worktree] [--t3] <task-id>..."
disable-model-invocation: true
allowed-tools:
  - Bash(git add *)
  - Bash(git commit *)
disallowed-tools:
  - Bash(git push *)
  - Bash(git add -A*)
  - Bash(git add --all*)
  - Bash(git add -u*)
  - Bash(git add -f*)
  - Bash(git add --force*)
  - Bash(git add .)
  - Bash(git commit -a*)
  - Bash(git commit --all*)
  - Bash(git commit --amend*)
  - Bash(git commit --no-verify*)
---

# /batch: ウェーブの並列実行とバッチ回帰

- 引数: `$ARGUMENTS`
  - タスク ID（`P2-25`、`PH-10` の形）の並び: このウェーブで並列に進めるタスク
  - `--worktree`: 各担当を worktree に隔離する（既定は共有の作業ツリーで編集範囲を分ける）
  - `--t3`: ウェーブの後に T3（バッチ回帰）を行う。タスク ID なしで `--t3` だけなら、T3 だけを行う
  - タスク ID も `--t3` も無ければ、何もせずに `/next` を案内して止まる
- これはこのプロジェクトのスキルで、Claude Code に同梱の `/batch`（PR を作る）とは別物。**PR を作らない、push しない。**
- 1 タスクごとの工程（事前確認、担当とリスク区分の表、brief、報告の確認、status ごとの対応、レビュー、T2 のコマンド、記録、コミットの書き方）は `/task` スキル（`.claude/skills/task/SKILL.md`）と同じ。そのファイルを Read で読み、そこに書いた手順に従う（そのファイルの `$0` は各タスクの ID に読み替える。ただし `/task` の工程 5 の `scope check` と工程 8 の「着手前の状態」の比較は、この文書の工程 4・5 の書き方を優先する）。ここには並列化に固有の部分だけを書く。

## 常に守ること（途中で文脈が縮約されても守る）

1. **push しない。PR を作らない。** T3 が通ったら「push できる状態」とユーザーに伝えるだけにする。
2. 計画（`PLAN.md`・`docs/plan/**`）を編集するのはオーケストレータだけ。状態の変更は `./scripts/harness plan set` で行う。
3. サブエージェントは `subagent_type` に `fa-*` を指定して起動し、`model` を渡さない。汎用エージェントで代用しない。
4. コミットはタスクごとに分け、そのタスクのファイルだけを `git add -- <パス>...` で明示的にステージする。`-A`・`.`・`-u`・`-f` は使わない。`.vscode/`、`IDEATION.md`、`.harness/`、`.claude/settings.local.json`、秘密情報、着手前からあった変更はステージしない。
5. 履歴を書き換えない（amend・rebase・reset をしない）。`--no-verify` を使わない。
6. レビュアーに作成者の結論を渡さない。
7. 公開 API と互換性方針に関わる判断はユーザーに確認する。

## 1. 事前確認と組み合わせの検査

1. 各 ID について `./scripts/harness plan show <ID>` を読み、`/task` の工程 0 と同じく、状態（todo で deps が完了、または doing の再開）、担当、リスク区分、編集範囲の glob を決める。条件を満たさない ID は外し、理由を示す。
2. 組み合わせを検査する。
   - 編集範囲の glob が重ならない。
   - 共有ファイルを 2 つ以上のタスクが触らない。共有ファイルとは `tools/facadegen/api.txt`・`surface.txt`、ルートの生成ファイル（`app.go`・`di.go`・`requests.go`・`responses.go`）、`go.mod`・`go.sum`、`Makefile`、`.golangci.yml`、`docs/compat.md`、`docs/design/api.md`、`site/mkdocs.yml` などのサイト設定、`site/docs/en/reference/` を指す。
   - 共有の作業ツリーでは、あるタスクが編集するパッケージを、別のタスクのパッケージが import しない（片方の作りかけの変更で、もう片方のビルドやテストが壊れるため）。依存の向きは `docs/design/layout.md` §3 で判断し、迷えば `go list -deps <pkg>` で確かめる。
   - `agent: main` のタスクは並列にしない（ウェーブの前後に逐次で行う）。
   - 1 つのウェーブは 4 タスクまでを目安にする。
3. 衝突があれば、ウェーブを分けるか、`--worktree` を使うかをユーザーに提案して確かめる。衝突が無ければ確認なしで進めてよい。

## 2. 準備

- `git status --porcelain` を「着手前の状態」として控える。
- `--worktree` のとき: worktree は現在の HEAD から作られ（`worktree.baseRef: "head"`）、未コミットの変更は入らない。タスクが前提とする未コミットの変更があれば、先にコミットするかユーザーに確かめる。
- 各タスクについて次を行う。
  1. `./scripts/harness plan set <ID> doing`
  2. `./scripts/harness brief <ID> --role <role> --scope <glob> [--scope <glob>...]`。**範囲の指定は必須**（SubagentStop ゲートが、報告された `files_changed` を brief の範囲で検査する。D-038）。
  3. 必要なら `/task` の工程 2 のとおり補足を足す。
- 共有の作業ツリーでは `scope snapshot` を取らない（他の担当の変更が混ざるので、検査は工程 4 の `--reported` で行う）。

## 3. 並列に起動する

- 1 つのメッセージで、タスクの数だけ Agent ツールを呼ぶ。`subagent_type` は担当の表のとおり、`description` は `<ID> <role>`、`prompt` は brief と補足。`model` は渡さない。
- `--worktree` のときだけ、各呼び出しに `isolation: "worktree"` を付ける。
- すべての完了の通知を待つ。待つ間に、終わったタスクから工程 4 を進めてよい。

## 4. タスクごとの結果の処理

終わったタスクから順に、`/task` の工程 3（報告の確認と status ごとの対応）と工程 4（区分ごとのレビュー）を行う。並列に固有の注意は次のとおり。

- **共有の作業ツリー**
  - `./scripts/harness scope check <ID> --reported --role <role>` で、担当が報告したファイルが brief の範囲内かを確かめる。共有の作業ツリーでは他の担当の変更が混ざるので、スナップショットとの全体比較は使わない。報告漏れは T2 の前に `git status --porcelain` を着手前の状態と比べ、どのタスクの変更でもないファイルが無いかで確かめる。
  - R1 の確認と R2 のレビューは、そのタスクの `files_changed` に絞る。R2 の brief には「このタスクの差分は次のファイルに限る。ほかの変更は別のタスクのものなので見ない」としてパスを列挙する。
- **worktree**
  1. 担当の結果に worktree のパスとブランチが返る（変更が無ければ worktree は自動で消える）。`git -C <worktree> status --porcelain` で、変更が報告の `files_changed` と一致するかを確かめる。
  2. R1 の確認と R2 のレビューは worktree の中の差分で行う（R2 の brief に worktree のパスを書き、`git -C <worktree> diff` を使わせる）。
  3. 取り込み: `git -C <worktree> add -- <files_changed...>`、`git -C <worktree> commit -m "wip(<ID>): import"`（worktree のブランチだけのコミット）の後、メインの作業ツリーで `git cherry-pick --no-commit <そのコミット>`。衝突したら止め、解消するか、そのタスクを逐次でやり直すかをユーザーに確かめる。
  4. そのタスクをコミットした後（工程 5）、`git worktree remove <worktree>`（ロックされていれば先に `git worktree unlock <worktree>`）と `git branch -D <ブランチ>` で片付ける。

## 5. T2 とコミット

1. ウェーブのすべてのタスクの変更をまとめて、`/task` の工程 5 の T2 を実行する（`scripts/verify-quick` にはウェーブ全体の Go 関係のファイルを渡す）。失敗したら原因のタスクを特定し、その担当に SendMessage で返すか、小さなものは自分で直してからやり直す。
2. タスクごとに順に、`/task` の工程 6（記録）、工程 7（`plan set <ID> done` と `plan lint`）、工程 8（コミット）を行う。コミットはタスクごとに分ける。計画のファイルには他のタスクの状態の変化も入るが、オーケストレータの記録なのでそのまま含めてよい。

## 6. T3（バッチ回帰）

行う時期: `--t3` の指定があったとき。指定が無くても、このウェーブでフェーズかマイルストーンが完了したとき（`./scripts/harness plan summary`）、前回の T3 から 2〜3 ウェーブたったとき、push の前には、行うことをユーザーに勧める。

1. 対象は、ウェーブのコミットを終えた後の `HEAD`（コミット済みのスナップショット）。
2. ラベルは `REG-<n>`。`.harness/runs/REG-*` の最大の番号に 1 を足す（Glob で探す）。
3. `${CLAUDE_SKILL_DIR}/t3-brief.md` を Read で読み、`<REG-ID>`、`<COMMIT>`、`<MAIN>`（メイン作業ツリーの絶対パス）、`<SCRATCH>`（このセッションの scratchpad の絶対パス）を埋める。
4. `subagent_type: "fa-tester"` で起動する（`model` は渡さない）。バックグラウンドで走らせ、その間に次の作業を進めてよい。
5. 結果: 報告が `.harness/runs/REG-<n>/` に記録されたことを `./scripts/harness report show REG-<n>` で確かめる。失敗は原因のコミット（`git log`・`git blame`）とタスクを特定し、修正を `fa-implementer` に頼む（brief は元のタスクの ID で `--role impl`、補足に T3 の失敗と再現コマンド）。修正は T2 を通して `fix(...)` でコミットする。flaky や既存の問題は `docs/plan/backlog.md` か新しいタスクに記録する。
6. 通ったら（または既知の問題だけなら）、「push できる状態」とユーザーに伝える。push はしない。

## 7. ユーザーへの報告

- タスクごとの結果（コミットのハッシュと件名、区分、レビューの verdict）と、T2 の結果
- 外したタスク、衝突、ユーザーの判断が要る点
- T3 を行ったなら `REG-<n>` の結果、行っていないなら次に行う時期
- 計測（PH-11）: タスクごとのゲートの差し戻し回数（`./scripts/harness metrics --task <ID>`）、レビューの往復、オーケストレータが手で補正した箇所、取り込みの衝突
