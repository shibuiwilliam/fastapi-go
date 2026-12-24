---
name: handoff
description: 次のセッションへの引き継ぎを .harness/handoff.md に書く（着手中のタスクと次の一手、未コミットの変更、最後の T3、ユーザーの判断待ち、注意点）。次のセッションの SessionStart フックが表示する。ユーザーが /handoff で明示的に起動したときだけ使う。
argument-hint: "[補足メモ]"
disable-model-invocation: true
---

# /handoff: 次のセッションへの引き継ぎ

`.harness/handoff.md` を書き直す（`docs/harness/design.md` §16.10）。このファイルはローカル専用（`.harness/` は gitignore）で、次のセッションの開始時に SessionStart フックが先頭の 4,000 バイトだけを表示する。

## 守ること

- 書くのは `.harness/handoff.md` だけ。`PLAN.md`・`docs/plan/**` やコードは変えない。コミットしない。
- **永続的に残すべき判断は書かない。** それは決定ログ（`docs/plan/decisions.md`）の役目で、ここに書くのは次のセッションが作業を再開するための一時的な文脈だけ。決定ログに記録していない判断が会話にあれば、引き継ぎに書く前にユーザーに記録するかを確かめる。
- 計画にすでに書いてあること（タスクの内容、DoD、完了したタスクの一覧）を写さない。ID で参照する。
- **3,500 バイト以内**（日本語でおよそ 1,100 文字）。大事なものから順に書く。超えた分は表示されない。

## スキルの起動時点の状態

!`./scripts/harness plan list --status doing`

!`git status --short --branch`

!`git log --oneline -n 10`

## 手順

1. 既存の `.harness/handoff.md` があれば Read で読み、まだ有効な項目を引き継ぎ、片付いた項目を落とす。
2. 着手中の各タスクについて `./scripts/harness metrics --task <ID>` を見て、進んだ工程を確かめる。会話の文脈（担当に何を頼んだか、レビューの指摘、待っている判断）と合わせて「次の一手」を決める。
3. 最後の T3（バッチ回帰）を確かめる。`.harness/runs/REG-*` の最新の番号について `./scripts/harness report show REG-<n>` を読み、対象のコミットと結果を拾う。
4. 引数（`$ARGUMENTS`）に補足メモがあれば、「注意」に入れる。
5. 下の形式で `.harness/handoff.md` を書き直す（Write）。書いたら、その内容をユーザーに示す。

## 形式

```markdown
# 引き継ぎ（YYYY-MM-DD HH:MM、HEAD <短いハッシュ>、push していないコミット <n> 件）

## 着手中
- <ID>（<担当>）: <進んだ工程>。次: <次の一手>。<関係するファイルや agent の報告の場所>

## 未コミットの変更
- <パス>: <どのタスクのものか、どうするか>
- ユーザーの個人ファイル（.vscode/、IDEATION.md）はコミットしない

## 最後の T3
- REG-<n>（<コミット>）: <結果の要点>。次の T3 の目安: <いつ>

## ユーザーの判断待ち
- <論点>（<ID> / D-xxx 案）

## 注意
- <壊れているテスト、flaky、ハーネスの不調、環境の前提など>

## 次の候補
- <ID>: <理由>（/task か /batch で始める）
```

当てはまる内容が無い節は省く。
