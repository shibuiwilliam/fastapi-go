---
name: plan-status
description: 計画の進捗を要約する（フェーズ別の進捗、着手中とブロック中のタスク、plan lint の結果、.harness の最近の実行記録、最近のコミット）。「進捗は」「今どうなっている」「計画の状態」を聞かれたときに使う。読み取り専用で、計画もファイルも変えない。
argument-hint: "[task-id]"
disable-model-invocation: false
---

# /plan-status: 進捗の要約

**読み取り専用。** `plan set` や `plan summary --write` を実行しない、ファイルを編集しない、サブエージェントを起動しない。

## スキルの起動時点の状態

フェーズ別の進捗:

!`./scripts/harness plan summary`

着手中:

!`./scripts/harness plan list --status doing`

ブロック中:

!`./scripts/harness plan list --status blocked`

最近のコミットと作業ツリー:

!`git log --oneline -n 8`

!`git status --short --branch`

## 手順

1. `./scripts/harness plan lint` を実行し、エラーの数と主な警告を拾う（終了コード 1 はエラーあり）。
2. `./scripts/harness metrics | tail -n 25` で、最近の実行記録（task、role、status / verdict、重大度別の指摘数、ゲートの差し戻し回数）と、役割別の合計を読む。
3. 着手中の各タスクについて `./scripts/harness metrics --task <ID>` を見て、どの工程まで進んだか（担当の報告の有無、レビューの verdict、`needs_design` のまま、など）を判断する。
4. 引数（`$ARGUMENTS`）にタスク ID があれば、そのタスクについて `./scripts/harness plan show <ID>` と `./scripts/harness report show <ID> --all` も読み、詳しく示す。
5. `.harness/handoff.md` があれば、前のセッションからの引き継ぎとして要点を 1〜3 行で添える（中身は SessionStart でも表示される）。

## 出力

日本語で短く次を返す。

- 全体: 完了数 / 総数と、着手中・完了でないフェーズ（表は進行中のフェーズだけでよい）
- 着手中のタスク: ID、担当、進んだ工程、次の一手
- ブロック中のタスクと理由
- `plan lint`: エラーと警告の数（エラーがあれば内容）
- 最近の実行: 差し戻しや `request_changes` の多いタスク、`needs_design` で止まっているもの
- 作業ツリー: 未コミットの変更の有無と、push していないコミットの数（ユーザーの個人ファイル `.vscode/`・`IDEATION.md` は対象外として扱う）
- 次の作業の提案は `/next` に任せ、ここでは 1 行で案内するだけにする
