# PH 開発ハーネス（M0）

索引は [`PLAN.md`](../../PLAN.md)。書式と運用ルールは `CLAUDE.md` §13。このファイルはオーケストレータだけが編集する。

サブエージェント開発のためのハーネスを作る。設計は CLAUDE.md §16。
PH-01 と PH-02 はハーネスがまだ無い段階で行うため、オーケストレータ（メインセッション、Opus 5.5）が直接行う。
PH-03 以降は、PH-01 で作ったエージェントを使い、CLAUDE.md §15 の手順で進める（スキルができるまでは手動で起動する）。

- [x] **PH-01** サブエージェント定義 5 種 — deps: なし — agent: `main`（2026-12-23 完了。5 種すべてのスモークテストで、システムプロンプト上のモデル ID がピン留めどおり（designer=`claude-opus-5-5`、implementer / tester / reviewer=`claude-sonnet-5-5`、docwriter=`claude-haiku-5-5`）で、有効な `harness-report` を返すことを確認）
  - 内容:
    - `.claude/agents/` に fa-designer / fa-implementer / fa-tester / fa-reviewer / fa-docwriter を作る（CLAUDE.md §16.3 の表に従う）。
    - frontmatter:
      - `name`
      - `description`（オーケストレータが選びやすい書き方にする）
      - `model`（フル ID でピン留め）
      - `tools`
      - `disallowedTools: Agent`（入れ子の禁止）
    - 本文:
      - 役割と必読箇所（CLAUDE.md の該当節、調査ノート）
      - 禁止事項
      - 手順: impl / test はテスト先行、review はレビュー観点（正しさ、互換性、並行安全性、規約、DoD）
      - 報告契約（§16.6 の `harness-report` ブロック）
  - DoD:
    - 各エージェントのスモークテストで、次の 2 点を確認する。
      1. 指定したモデルで動いている（システムプロンプト上のモデル名を報告させる）。
      2. 有効な `harness-report` を返す。
    - モデル ID が無効だった場合は代替のピン留め方法に切り替え、決定ログに記録する。
- [x] **PH-02** プロジェクト設定（settings.json と gitignore） — deps: PH-01 — agent: `main`（2026-12-23 完了。`Agent(model:haiku)` の呼び出しと `.ref/` への書き込みが拒否されることを確認済み）
  - 内容:
    - `.claude/settings.json` に permissions（CLAUDE.md §16.9）と `worktree.baseRef: "head"` を書く。フックの配線は PH-05 で追加する。
    - `.gitignore` に `.harness/`、`.claude/worktrees/`、`.claude/settings.local.json` を追加する。
  - DoD: `Agent(model:…)` の deny が効くこと、`.ref/` の編集が拒否されることを確認する。
- [x] **PH-03** harness CLI の基盤と `plan` サブコマンド — deps: P0-01 — agent: `impl`（2026-12-23 完了）
  - 内容:
    - `tools/harness`（package main、stdlib のみ）と `scripts/harness`（ビルドをキャッシュするラッパー）を作る。
    - PLAN.md のパーサ: タスク行（ID、状態、deps、agent）、内容と DoD、決定ログ、進捗サマリ表を読む。
    - サブコマンド `plan list / show / next / set / lint / summary`（§16.5）。
      - `set` は状態マーカー・完了日・進捗サマリ・最終更新をまとめて更新する。
      - `next` は deps を解決し、並列化できる候補を示す。
  - DoD: 現在の PLAN.md で `plan lint` が通る。パーサと `set` の golden テストがある。
- [x] **PH-04** `brief`・`report`・`scope`・`metrics` サブコマンド — deps: PH-03 — agent: `impl`（2026-12-23 完了）
  - 内容:
    - `brief`: ロール別のテンプレート（`tools/harness/templates/*.md` を embed）に、次の情報を差し込む。生成した依頼文は `.harness/runs/<ID>/` に保存する。
      - タスクの内容と DoD
      - 参照箇所
      - スコープ
      - メイン作業ツリーの絶対パス
    - `report`: エージェントの出力から `harness-report` ブロックを抽出し、スキーマを検証して記録する。
    - `scope`: スナップショットを取り、差分を検査する。許可 glob の外の変更と、PLAN.md・`.ref/` の変更を検出する。
    - `metrics`: `.harness/metrics.jsonl` を集計する。
  - DoD: 各サブコマンドのテストが通る。review 用の依頼文に実装者の結論が含まれないことをテストで確認している。
- [x] **PH-05** フック — deps: PH-02, PH-04 — agent: `impl`（2026-12-23 完了。実機確認: PLAN.md 編集・git commit・.claude/settings.json 編集の拒否、レポート欠落の差し戻し、gofmt 自動適用。verify-quick 失敗の差し戻しはテストで確認。D-038/D-039）
  - 内容:
    - `harness hook <event>` として Go で実装する（§16.7）。対象のイベントは次のとおり。
      - session-start
      - subagent-start
      - pre-tool（ガード）
      - post-edit（gofmt / plan lint）
      - subagent-stop（レポート検証、品質ゲート、スコープ検査）
    - `.claude/settings.json` に配線する。
    - ハーネス自体が壊れていても作業を止めない（fail-open）。ただしガードの判定ロジックはテストで担保する。
  - DoD:
    - サンプル JSON 入力によるテーブルテストが通る。
    - 実際のセッションで次の 3 点を確認する。
      1. サブエージェントによる PLAN.md の編集と `git commit` が拒否される。
      2. レポートが無いか壊れている場合、または verify-quick が失敗した場合に、SubagentStop で差し戻される。
      3. gofmt が自動で適用される。
- [x] **PH-06** Makefile の検証ターゲット — deps: P0-02, PH-03 — agent: `impl`（2026-12-23 完了）
  - 内容:
    - `verify`: gofmt チェック、vet、build、`test -race`、lint、`plan lint`。
    - `verify-quick`: 変更のあるパッケージだけを対象に gofmt / vet / build / test を行う。
    - `harness`: CLI をビルドする。
  - DoD: 各ターゲットが動く。小さな変更なら `verify-quick` が数秒で終わる。
- [x] **PH-07** スキル — deps: PH-05, PH-06 — agent: `design`（2026-12-25 完了。6 スキルを `.claude/skills/` に配置。D-116。`/task P0-03` は完了済みなので `rehearsal` で DoD を満たす。フォークしたスキルでフックが動くかは `/review-task` の最初の実行で確認）（2026-12-25 完了）
  - 内容:
    - `.claude/skills/` に `/task`、`/next`、`/batch`、`/review-task`、`/plan-status`、`/handoff` を作る（§16.8）。
    - 副作用のあるスキルには `disable-model-invocation: true` を付ける。
  - DoD: `/task P0-03` でパイプラインが最後まで通る（PH-11 の最初のケース）。
- [-] **PH-08** 保存済みワークフローの検証と作成 — deps: PH-07 — agent: `design`（取りやめ: Workflow ツールはユーザーの明示がないと呼べず検証できない。/task と /batch のスキルで代替（D-122））
  - 内容:
    - Workflow の `agent()` で、カスタムサブエージェント（fa-*）とピン留めしたモデルを使えるかを検証する。
    - 使える場合: `.claude/workflows/task-pipeline.js`（impl → review → 修正のループ、スキーマ付き）と `batch.js`（独立タスクの並列実行）を作る。
    - 使えない場合: このタスクを `[-]` にし、`/task` と `/batch` のスキルで代替する理由を決定ログに記録する。
  - DoD: 判断を記録している。作成した場合は、パイロットで 1 タスクを通している。
- [x] **PH-09** CLAUDE.md の分割（スリム化） — deps: P0-05 — agent: `design`（2026-12-23 完了。ユーザー指示（2026-12-23）により承認済み。CLAUDE.md と PLAN.md を分割する。CLAUDE.md 1,018→296 行。PLAN.md の分割は PH-13）
  - 内容:
    - サブエージェントは起動するたびに CLAUDE.md 全体を読み込む（公式は 200 行程度を推奨）。そこで CLAUDE.md を目的・原則・規約・運用の要点（目安 250 行以内）にとどめ、詳細は別ファイルに移す。
    - 移動先の案:
      - §5 → `docs/design/api.md`
      - §6〜§9 → `docs/design/architecture.md`、`graphql.md`、`grpc.md`
      - §15〜§16 の詳細 → `docs/harness/orchestration.md`、`docs/harness/design.md`（D-035。運用ガイドの `README.md` は PH-12）
    - 実施前の承認（Q-08）は、2026-12-23 のユーザーの指示で得た。
  - DoD: 承認を得たうえで分割している。リンク切れが無い。
- [ ] **PH-10** ハーネスの自己テストと CI — deps: PH-05, P0-04 — agent: `test`
  - 内容: `go test ./tools/harness/...`、`plan lint`、フックのテーブルテストを CI に組み込む。
  - DoD: CI が緑になる。
- [ ] **PH-11** パイロット運用と改善 — deps: PH-07 — agent: `main`
  - 内容:
    - 種類の異なる 3 つのタスクを `/task` で通す: P0-03（impl）、P0-07（docs）、P0-08（design）。
    - 次の項目を計測する。
      - レビューの往復回数
      - 重大度別の指摘数
      - ゲートによる差し戻しの回数
      - verify の失敗
      - オーケストレータが手で補正した箇所
    - 結果をもとに、テンプレート、エージェント定義、フック、`maxTurns` / `effort` を調整する。
  - DoD: 計測結果と改善内容を決定ログに記録している。
- [ ] **PH-12** ハーネスの運用ガイド — deps: PH-11 — agent: `docs`
  - 内容: `docs/harness/README.md` に使い方、各スキルの説明、トラブルシュート（フックの無効化、fail-open 時の確認、worktree の扱い）を書く。
  - DoD: 新しいセッションがガイドだけを見てパイプラインを回せる。

- [x] **PH-13** harness の PLAN 分割対応（マルチファイル化） — deps: PH-05, PH-09 — agent: `impl`（2026-12-23 完了。PLAN.md を索引 + docs/plan/ に分割（152 タスク・42 決定・10 質問・12 リスクが一致）。docs 更新（CLAUDE.md §13、docs/harness/*）は docs 担当）
  - 内容:
    - PLAN.md を「索引（進捗サマリ・現在のフォーカス・マイルストーン・フェーズ一覧）」と `docs/plan/` 配下に分割する設計（`docs/design/doc-structure.md`、PH-09 で作成）に、harness CLI を対応させる。
    - `plan` サブコマンドが PLAN.md と `docs/plan/*.md`（フェーズ別のタスク、決定ログ、リスク）を横断して読み、`set` は該当タスクのあるファイルを更新し、進捗サマリと最終更新は PLAN.md を更新する。
    - フック（PH-05）のサブエージェント保護と scope check の保護対象に `docs/plan/**` を加える。fa-docwriter の書き込み許可から `docs/plan/**` を除く。
    - 分割の実施（PLAN.md の物理的な分割）はオーケストレータが、この対応が入った後にスクリプトで行う（欠落がないことを `plan lint` と全タスク ID の突き合わせで確認する）。
  - DoD: 分割後の PLAN.md 群で `plan lint` が通る。タスク数・決定ログ数・リスク数が分割前と一致する。`make verify` が通る。
