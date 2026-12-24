---
name: next
description: 次に着手できるタスク（deps が完了した未着手のもの）と、その担当・リスク区分・編集範囲を示し、範囲が重ならない並列実行の組（ウェーブ）を提案する。「次は何をやる」「着手できるタスク」「並列にできるタスク」を聞かれたときに使う。読み取り専用で、計画もファイルも変えない。
argument-hint: "[--agent design|impl|test|docs|main] [件数]"
disable-model-invocation: false
---

# /next: 着手できるタスクと並列化の提案

**読み取り専用。** `plan set` を実行しない、ファイルを編集しない、サブエージェントを起動しない。提案だけを返し、実行はユーザーが `/task` か `/batch` で行う。

## 現在の計画（スキルの起動時点）

!`./scripts/harness plan next`

## 手順

1. 引数（`$ARGUMENTS`）に担当（`--agent impl` など）や件数の指定があれば、`./scripts/harness plan next --agent <担当> --limit <件数>` を実行し直して、その結果を使う。
2. 上の `ready` の各タスクについて `./scripts/harness plan show <ID>` を読み、次を見積もる。
   - 担当: `agent:` と起動する `subagent_type`（design → `fa-designer`、impl → `fa-implementer`、test → `fa-tester`、docs → `fa-docwriter`。ただし `site/docs/**` の本文は D-088 により `fa-implementer`。main → オーケストレータ自身）
   - リスク区分（`docs/harness/orchestration.md` §15.5）: R0（test・example の移植・docs・plan と設計書・掃除）、R1（通常の impl）、R2（セキュリティ、並行性の基盤、公開 API、互換性に重要な新規実装）
   - 編集範囲: タスクの本文に出てくるパッケージとファイルから glob で見積もる
3. `in progress` のタスクの範囲も確かめる。`.harness/runs/<ID>/` の最新の `NNN-<role>-brief.json` の `scope` に書かれている（無ければ本文から見積もる）。着手中のタスクと範囲が重なる候補は、並列の組に入れない。
4. 並列の組を作る。`plan next` の `parallel candidates` はフェーズごとに 1 つ選ぶだけの目安なので、次の規則で確かめ直す。
   - 編集範囲の glob が重ならない。
   - 共有ファイルを 2 つ以上のタスクが触らない。共有ファイルとは `tools/facadegen/api.txt`・`surface.txt`、ルートの生成ファイル（`app.go`・`di.go`・`requests.go`・`responses.go`）、`go.mod`・`go.sum`、`Makefile`、`.golangci.yml`、`docs/compat.md`、`docs/design/api.md`、`site/mkdocs.yml` などのサイト設定、`site/docs/en/reference/` を指す。
   - 共有の作業ツリーで並べるなら、あるタスクが編集するパッケージを、別のタスクのパッケージが import しない（`core/`・`internal/`・`schema/` を変えるタスクと、ルート `fastapi` を使う側のタスクを同じウェーブにしない）。依存の向きは `docs/design/layout.md` §3 で判断し、迷えば `go list -deps <pkg>` で確かめる。
   - `agent: main` のタスクは並列にしない。
   - 1 つのウェーブは 4 タスクまでを目安にする。
5. `ready` が空なら、着手中のタスクのうち手当てが要るもの（レポートが無い、`needs_design` のまま、など。`./scripts/harness report show <ID>`）と、未着手のタスクを止めている deps を示す。

## 出力

日本語で短く次を返す。

| ID | タイトル | 担当（subagent_type） | 区分 | 想定範囲 | 並列の組 |
|---|---|---|---|---|---|

- 推奨: 単独なら `/task <ID>`、並列なら `/batch <ID> <ID> ...`（範囲を分けられず worktree で隔離したいときは `/batch --worktree ...`）。
- 衝突する組と理由（重なる範囲、共有ファイル、import の向き）。
- 着手中のタスクで気になる点（あれば）。
