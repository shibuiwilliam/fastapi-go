# PLAN.md — FastAPI Go 開発計画・タスク管理

本ファイルで計画・タスク・進捗・設計判断を管理する。運用ルールは `CLAUDE.md` §13 を参照。

- 状態マーカー: `[ ]` 未着手 / `[~]` 着手中 / `[x]` 完了 / `[!]` ブロック中 / `[-]` 取りやめ
- 各タスクの書式: **ID** タイトル — `deps:` 依存タスク — `agent:` 担当区分。続く行に内容と DoD（完了条件）、ref（参照箇所）を書く。
- 最終更新: 2026-12-23（P0-01・P0-02・PH-01・PH-02・PH-03・P0-03・P0-07・P0-08・PH-04・PH-06・P1-11・P1-09・P0-05・P0-06・P9-01・PH-09・P2-01・P1-01・P1-12・P4-01・P2-02・P9-02・PH-05・P1-02 完了）

### 担当区分（`agent:`）とモデル

開発は Claude Code のサブエージェントで進める。手順は `CLAUDE.md` §15、開発ハーネスの設計は §16 を参照。

- サブエージェントは定義済みの `subagent_type`（下表）で起動する。
- Agent ツールの `model` パラメータは**渡さない**。モデルは定義ファイルでフル ID にピン留めしてあり、呼び出し時の指定はそれを上書きしてしまうため。

| agent | 役割 | モデル（ピン留め） | `subagent_type` | 標準パイプライン |
|---|---|---|---|---|
| `design` | 設計: API / アーキテクチャ、設計ドキュメント、ADR、参照実装の仕様化、互換性の判断 | Opus 5.5（`claude-opus-5-5`） | `fa-designer` | design → オーケストレータが確認して決定ログに記録 |
| `impl` | 開発・実装: テストを先に書いて実装し、godoc も書く | Sonnet 5.5（`claude-sonnet-5-5`） | `fa-implementer` | impl → review → 修正 → オーケストレータが検証 |
| `test` | テスト: 互換テスト、golden、ベンチマーク、fuzz、適合性テスト | Sonnet 5.5（`claude-sonnet-5-5`） | `fa-tester` | test → review → オーケストレータが検証 |
| `review` | レビュー: すべての `impl` / `test` 成果物と、技術的な内容を含む `docs` 成果物 | Sonnet 5.5（`claude-sonnet-5-5`） | `fa-reviewer` | 各パイプラインの中で、作成者とは別のインスタンスで実行する |
| `docs` | ドキュメント執筆: README、ユーザーガイド、`docs/compat.md`、CHANGELOG | Haiku 5.5（`claude-haiku-5-5`） | `fa-docwriter` | docs →（技術的な記述があれば）review → オーケストレータが確認 |
| `main` | オーケストレータ（メインセッション）が直接行う作業 | メインセッションのモデル（`/model` で変わる。2026-12-23 時点は Sonnet 5.5） | — | — |

- `review` は各タスクの標準パイプラインに必ず含まれる工程なので、タスクごとの `agent:` には書かない。
- `impl→docs` は、実装（Sonnet）の後にドキュメント（Haiku）を書くことを表す。
- `PLAN.md` の更新はオーケストレータだけが行う。サブエージェントは編集しない。

---

## 0. 進捗サマリ

| Phase | 名称 | Milestone | 完了 / 総数 | 状態 |
|---|---|---|---|---|
| P0 | プロジェクト基盤 | M0 | 7 / 8 | 着手中 |
| PH | 開発ハーネス（サブエージェント開発の基盤） | M0 | 7 / 13 | 着手中 |
| P1 | 基盤ライブラリ（schema / routing / internal） | M1 | 5 / 14 | 着手中 |
| P2 | コア: App・Router・パラメータ・レスポンス | M1–M2 | 2 / 16 | 着手中 |
| P3 | 依存性注入 | M2 | 0 / 10 | 未着手 |
| P4 | OpenAPI・ドキュメント UI | M1–M2 | 1 / 8 | 着手中 |
| P5 | リクエスト / レスポンス拡張（form・file・stream・SSE） | M3 | 0 / 10 | 未着手 |
| P6 | セキュリティ | M3 | 0 / 6 | 未着手 |
| P7 | ミドルウェア・静的ファイル・テンプレート・lifespan | M3 | 0 / 12 | 未着手 |
| P8 | uvicorn サーバ | M4 | 0 / 13 | 未着手 |
| P9 | WebSocket | M3 | 2 / 8 | 着手中 |
| P10 | GraphQL | M5 | 0 / 10 | 未着手 |
| P11 | gRPC | M6 | 0 / 10 | 未着手 |
| P12 | オブザーバビリティ・CLI・DX | M7 | 0 / 6 | 未着手 |
| P13 | 品質・性能・リリース | M8 | 0 / 8 | 未着手 |
| **合計** | | | **24 / 152** | |

### 現在のフォーカス
まず開発ハーネスを立ち上げ、その後の P0 タスクをハーネス経由で進める。

0. （完了）fa-* エージェントのロードと PH-01 スモークテスト。
1. **PH-03 → PH-04 → PH-06 → PH-05 → PH-07**（`impl` / `design`）: ハーネス CLI、Makefile の検証ターゲット、フック、スキル。
2. **PH-11 パイロット**: P0-03（impl）、P0-07（docs）、P0-08（design）を `/task` で通し、ハーネスを調整する。
3. その後、**P0-05**（API スパイク、`design` / Opus）へ進む。

---

## 1. マイルストーン

| ID | 名称 | 完了条件（Exit Criteria） |
|---|---|---|
| M0 | 基盤整備 | 次の 4 つが揃っている。<br>・`go test ./...` と lint が CI で通る<br>・API 設計（`docs/design/api.md`）が確定している<br>・compat ハーネスの雛形が動く<br>・開発ハーネス（PH-01〜PH-07、PH-10）が稼働していて、パイロット（PH-11）を終えている |
| M1 | Hello FastAPI Go | 次の 4 点を満たす。<br>・`fastapi.Get` と path / query パラメータの検証、JSON レスポンス、422 エラーが FastAPI と一致する<br>・`/openapi.json` と `/docs` が出る<br>・`uvicorn.Run` で起動できる<br>・TestClient でテストできる |
| M2 | コア REST パリティ | 次の 2 点を満たす。<br>・body、全種類のパラメータ、DI（yield / scope / override）、例外、include_router、OpenAPI golden が一致する<br>・P2・P3・P4 のチュートリアル互換テストがすべて通る |
| M3 | REST フルパリティ | 次の機能がチュートリアル互換で動く。<br>・form / file、streaming / JSONL / SSE、background tasks<br>・security、middleware、静的ファイル、テンプレート、lifespan<br>・WebSocket |
| M4 | uvicorn パリティ | 次の項目が `docs/reference/uvicorn.md` と同等に動く。<br>・全 CLI オプション、graceful shutdown、limits、TLS / HTTP/2、ログ形式<br>・workers、reload |
| M5 | GraphQL 標準搭載 | 次の機能が REST と同じ DI と検証で動く。<br>・コードファーストのスキーマ、並列実行、DataLoader<br>・subscriptions、GraphiQL |
| M6 | gRPC 標準搭載 | 次の 5 点を満たす。<br>・標準サービスを同一ポートで配信できる<br>・コードファーストのサービスを定義できる<br>・reflection と health サービスがある<br>・status へのマッピングが動く<br>・統一ハンドラのサンプルがある |
| M7 | オブザーバビリティと DX | 次の 3 つが揃っている。<br>・OpenTelemetry 統合<br>・`fastapi-go` CLI（dev / run / openapi / proto / sdl / new）<br>・vet アナライザ |
| M8 | v0.1.0 リリース | 次の 4 点を満たす。<br>・ベンチマークを公開している<br>・fuzz テストがある<br>・互換マトリクスと docs / examples が揃っている<br>・タグを打っている |

依存関係の大枠は次のとおり。

```
PH-01/02 → P0-01/02 → PH-03〜07 → PH-11（パイロット）→ 以降の全タスクはハーネス経由
P0 → P1 → P2 ─┬→ P3 ─┬→ P5 → P6
               ├→ P4 ─┘    ├→ P7
               └→ P8(最小は P2-14 で先行)   P9(P1-*, P2, P3)
P3/P4/P9 → P10, P11 → P12 → P13
```

---

## 2. タスク一覧

### P0 プロジェクト基盤（M0）

- [x] **P0-01** go.mod とディレクトリ骨格 — deps: なし — agent: `impl`（2026-12-23 完了。fa-* が未ロードのためオーケストレータが直接実施）
  - 内容:
    - `module github.com/shibuiwilliam/fastapi-go`、`go 1.25`
    - CLAUDE.md §4.2 のパッケージ骨格と、各パッケージの `doc.go`（パッケージの責務と対応する FastAPI / Starlette / uvicorn の範囲を英語で記述）
  - DoD: `go build ./...` と `go vet ./...` が通る。
- [x] **P0-02** Makefile — deps: P0-01 — agent: `impl`（2026-12-23 完了。`compat` ターゲットは P0-06 まで未実装で、メッセージを出して失敗する。`make ref` は空のディレクトリからの取得と再実行を確認済み）
  - 内容: `test`、`lint`、`bench`、`cover`、`fmt`、`ref`（CLAUDE.md §2 の固定 commit で `.ref/` に clone または更新）、`compat` の各ターゲット。
  - DoD: すべてのターゲットが動き、`make ref` を繰り返し実行しても壊れない。
- [x] **P0-03** golangci-lint 設定 — deps: P0-01 — agent: `impl`（2026-12-23 完了）
  - 内容:
    - `.golangci.yml` を置く。有効にするのは govet、staticcheck、errcheck、revive、gocritic、**depguard**（コアパッケージは stdlib のみ。CLAUDE.md §12）。
    - `.editorconfig` を置く。
  - DoD: `make lint` が通る。depguard の違反を検出できることを確認する。
- [~] **P0-04** GitHub Actions CI — deps: P0-02, P0-03 — agent: `impl`
  - 内容:
    - Go 1.25 と 1.26 のマトリクスで `make test lint` を実行する（`-race` 付き）。
    - カバレッジを成果物として保存する。
    - Python と uv を使う compat ジョブを追加する（任意実行、P0-06 の後）。
  - DoD: PR で CI が緑になる。
- [x] **P0-05** API 設計スパイクと API 確定 — deps: P0-01 — agent: `design`（2026-12-23 完了。ユーザー承認: C-1/C-2/C-3/C-13 は推奨案。決定 D-028〜D-032）
  - 内容:
    - CLAUDE.md §5 の API でスタブ実装（型とシグネチャだけ）を作る。
    - 代表的なチュートリアル 6 本を `examples/` に書き、コンパイルを通す: first-steps、query-params-str-validations、body-multiple-params、dependencies-with-yield、security/oauth2-jwt、bigger-applications。
    - 次の点を検証する。
      - ジェネリクスの推論
      - タグの書き味
      - 型をキーにした DI
      - オプション型の分離
      - 統一ハンドラ（REST / GraphQL / gRPC）の成立性
    - 結果を `docs/design/api.md` にまとめる。
  - DoD: `docs/design/api.md` が確定し、CLAUDE.md §5 を更新し、変更点を決定ログに記録している。
- [x] **P0-06** compat 差分テストハーネスの雛形 — deps: P0-02 — agent: `impl`（2026-12-23 完了。make compat で golden 生成と比較が通ることを確認。Go 側アプリの登録は fastapi 実装後）
  - 内容:
    - `compat/` に次の 2 つを置く。
      - Python（uv、`fastapi==0.168.4` を固定）のスクリプト: FastAPI アプリにシナリオ（リクエスト列）を流し、`testdata/golden/<case>/` に status、headers（正規化済み）、body、openapi.json を記録する。
      - Go 側の比較ヘルパー `compat/golden`: JSON を意味的に比較し、OpenAPI はキー順の比較も行う。
    - 最初のケースとして first-steps を通す。
  - DoD: `make compat` で 1 ケースの golden 生成と比較が通る。
- [x] **P0-07** ドキュメント骨格 — deps: P0-01 — agent: `docs`（2026-12-23 完了。未割当 5 ページと pydantic v1 移行ページ（非目標）の扱いは compat.md で後続判断）
  - 内容:
    - `docs/compat.md` を作る。チュートリアルと advanced の全ページ一覧と対応タスクのマトリクス、および意図的な非互換の一覧。
    - `docs/design/README.md` を作る。
    - `NOTICE` を作る。FastAPI / Starlette / uvicorn を設計の参照元として記載する。
    - `README.md` の初版を書く。
  - DoD: 互換マトリクスに `.ref/fastapi/docs/en/docs/{tutorial,advanced,how-to}` の全ページが載っている。
- [x] **P0-08** pydantic / pydantic-core の参照取得と調査 — deps: P0-02 — agent: `design`（2026-12-23 完了。決定 D-024〜D-027。外部 crate（speedate/uuid/jiter/url）のソースを .ref に置くかは未決）
  - 内容:
    - `.ref/pydantic` と `.ref/pydantic-core` を固定 commit で clone する（`make ref` にも追加）。
    - 次の 3 点を `docs/reference/pydantic.md` にまとめる。
      - エラー型と msg テンプレートの一覧（`src/errors/types.rs`）
      - lax モードの型変換規則（bool / int / float / str / datetime / uuid ほか）
      - JSON Schema 生成規則（title、anyOf null、`$defs` の命名、generics、Input / Output の分離）
  - DoD: 調査ノートがあり、P1-03・P1-05・P1-07 から参照できる。

### PH 開発ハーネス（M0）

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
- [ ] **PH-07** スキル — deps: PH-05, PH-06 — agent: `design`
  - 内容:
    - `.claude/skills/` に `/task`、`/next`、`/batch`、`/review-task`、`/plan-status`、`/handoff` を作る（§16.8）。
    - 副作用のあるスキルには `disable-model-invocation: true` を付ける。
  - DoD: `/task P0-03` でパイプラインが最後まで通る（PH-11 の最初のケース）。
- [ ] **PH-08** 保存済みワークフローの検証と作成 — deps: PH-07 — agent: `design`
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

- [ ] **PH-13** harness の PLAN 分割対応（マルチファイル化） — deps: PH-05, PH-09 — agent: `impl`
  - 内容:
    - PLAN.md を「索引（進捗サマリ・現在のフォーカス・マイルストーン・フェーズ一覧）」と `docs/plan/` 配下に分割する設計（`docs/design/doc-structure.md`、PH-09 で作成）に、harness CLI を対応させる。
    - `plan` サブコマンドが PLAN.md と `docs/plan/*.md`（フェーズ別のタスク、決定ログ、リスク）を横断して読み、`set` は該当タスクのあるファイルを更新し、進捗サマリと最終更新は PLAN.md を更新する。
    - フック（PH-05）のサブエージェント保護と scope check の保護対象に `docs/plan/**` を加える。fa-docwriter の書き込み許可から `docs/plan/**` を除く。
    - 分割の実施（PLAN.md の物理的な分割）はオーケストレータが、この対応が入った後にスクリプトで行う（欠落がないことを `plan lint` と全タスク ID の突き合わせで確認する）。
  - DoD: 分割後の PLAN.md 群で `plan lint` が通る。タスク数・決定ログ数・リスク数が分割前と一致する。`make verify` が通る。

### P1 基盤ライブラリ（M1）

- [x] **P1-01** `internal/reflectx`: タグ解析と名前変換 — deps: P0-05 — agent: `impl`（2026-12-23 完了。schema 側の課題: json タグ無し body メンバの既定名（P1-02）、クロージャ既定名（P2 登録））
  - 内容:
    - source タグ（path / query / header / cookie / body / form / file / depends / security）とオプションの解析。
    - 制約タグの解析。
    - 名前変換: snake_case、kebab-case、Python の `str.title()` 互換の Title 化（`item2x` → `Item2X`）、`re.sub(r"\W","_")` 互換の処理。
    - Go 関数名から name を導出する処理（`readItem` → `read_item`、クロージャの判定）。
  - DoD: テーブルテストで、FastAPI の summary と operationId の導出と一致する。
- [x] **P1-02** `schema`: 型モデルとコンパイルキャッシュ — deps: P1-01 — agent: `impl`（2026-12-23 完了。CompileWith/CompileField/Builder を追加。要素への制約タグ（list[Annotated[int, Field(ge=1)]] 相当）は P2-05 の設計課題）
  - 内容:
    - `Compile(reflect.Type)` を作り、`sync.Map` にキャッシュする。
    - 対応する型:
      - スカラー: bool、int / uint 系、float 系、string、`[]byte`
      - 時刻: `time.Time`、`time.Duration`
      - `schema.UUID`（stdlib に uuid がないので自前で用意する）、`netip.Addr` / `Prefix`、`url.URL`
      - enum（`enum` タグ、または列挙インタフェース）
      - コンテナ: slice / array / map、ネストした struct、埋め込み struct、ポインタ
      - ジェネリック型、`Opt[T]`、`any`
    - 再帰型を扱えるようにする。
  - DoD: 全型のコンパイルテストが通り、再帰型でも無限ループしない。
- [ ] **P1-03** `schema`: 文字列からの lax 型変換 — deps: P1-02, P0-08 — agent: `impl`
  - 内容:
    - path / query / header / cookie / form の文字列を対象の型へ変換する。Pydantic の lax 規則に従う（例: bool は `true/1/yes/on/t/y` などを受け付ける）。
    - 失敗時のエラー型は `int_parsing`、`bool_parsing`、`float_parsing`、`uuid_parsing`、`datetime_parsing` など。
  - DoD: pydantic-core の規則表と一致するテーブルテストが通る。
- [ ] **P1-04** `schema`: JSON デコードとエラー集約 — deps: P1-02 — agent: `impl`
  - 内容:
    - JSON から対象の型へデコードする。エラーは fail-fast にせず全件集める。
    - loc 配列（`["body","items",0,"price"]`）を作る。
    - 「欠損」と「ゼロ値」を区別する。
    - エラー型: `missing`、`extra_forbidden`、型エラー各種、`json_invalid`（`ctx.error` を含む）、`model_attributes_type`。
    - 最初は 2 パス方式（トークナイズしてから代入）で実装し、最適化は P13-02 で行う。
  - DoD: エラーの loc / type / msg / input が Pydantic と一致する。
- [ ] **P1-05** `schema`: 制約の検証と Pydantic 互換のエラー文言 — deps: P1-04, P0-08 — agent: `impl`
  - 内容:
    - 制約: gt、ge、lt、le、multiple_of、min_length / max_length（文字列とシーケンス）、pattern、enum。
    - エラーの `ctx` を付ける。
    - メッセージ表を一元管理する（例: `greater_than_equal` → "Input should be greater than or equal to 1"）。
  - DoD: 全エラー型について文言が一致する（golden）。
- [ ] **P1-06** `schema`: モデルのフック — deps: P1-04 — agent: `impl`
  - 内容:
    - `Validate() error`（after validator）。エラーは `value_error` として loc を付ける。
    - `encoding.TextUnmarshaler`、`json.Unmarshaler` / `Marshaler` を尊重する。
    - JSON Schema をカスタマイズするフックのインタフェースを定義する。
  - DoD: 各フックのテストが通る。
- [ ] **P1-07** `schema`: JSON Schema 2020-12 の生成（Pydantic 互換） — deps: P1-05, P0-08 — agent: `impl`
  - 内容:
    - title の導出（モデル名、フィールド名の `"item_id"` → `"Item Id"`）。
    - 任意型の `anyOf: [T, {"type":"null"}]` 表現。
    - `$defs` / `$ref` の命名と重複解消（同名で別パッケージの型を区別する。generics は `Page_Item_`）。
    - validation モードと serialization モードを分け、差分があれば `-Input` / `-Output` に分ける。
    - enum、examples、description、format（uuid、date-time ほか）、`contentMediaType` / binary。
  - DoD: P0-06 の golden（FastAPI が生成した components.schemas）と一致する。
- [ ] **P1-08** `schema`: シリアライザと JSONableEncoder — deps: P1-02 — agent: `impl`
  - 内容:
    - `json` タグ、`omitempty` / `omitzero` を扱う。
    - `exclude_none` / `exclude_unset`（`Opt[T]`）/ `exclude_defaults`、include / exclude 集合、by_alias。
    - jsonable_encoder の規則を再現する: 時刻 → ISO8601、Duration → 秒（float）、enum → 値、`[]byte` → 文字列化の規則、map のキーのエンコード。
  - DoD: `docs/reference/fastapi-core.md` §8 の各規則に対応するテストが通る。
- [x] **P1-09** `internal/jsonx`: JSON 層 — deps: P0-01 — agent: `impl`（2026-12-23 完了。4300 桁制限を実装。互換差分（surrogatepass、UTF-16/32、float 書式）は docs/compat.md へ要記録）
  - 内容:
    - コーデックの抽象を定義する。
    - compact 形式で HTML エスケープしない（Starlette の JSONResponse と同じ）。NaN / Inf はエラーにする。
    - キー順を保持するオブジェクト型を用意する（OpenAPI 用）。
    - null の再帰的除去を行うエンコーダ。
  - DoD: 出力がバイト単位で期待どおりになる。ベンチマークがある。
- [ ] **P1-10** `internal/routing`: パスのコンパイルとマッチャ — deps: P1-01 — agent: `impl`
  - 内容:
    - Starlette の `compile_path` 互換にする。
      - convertor: str、path、int、float、uuid、および独自登録。
      - 1 セグメントに複数のパラメータを置ける（RE2 に lookahead がないので、自前のセグメントマッチャにする）。
      - パラメータ名の重複はエラーにする。
    - **登録順を優先**して FULL / PARTIAL を判定する（trie で候補を絞り、最小の登録インデックスを採用する）。
    - Host パターン、`url_path_for`（パラメータ集合が完全一致すること、`to_string` の検証）を実装する。
  - DoD: Starlette の routing テスト相当が通る。マッチのベンチマークで 0 alloc を目指す。
- [x] **P1-11** `internal/exitstack`: LIFO クリーンアップスタック — deps: P0-01 — agent: `impl`（2026-12-23 完了）
  - 内容: エラーを後続のクリーンアップに伝播し、クリーンアップ内で起きたエラーを集約する。panic 時にも実行する。
  - DoD: 順序・エラー伝播・panic 時の挙動をテストで確認する。
- [x] **P1-12** `internal/multipart`: 制限付き form パーサ — deps: P0-01 — agent: `impl`（2026-12-23 完了。python-multipart 0.0.37 対象（D-037）。fd 保持は max_files まで（doc 明記）。fastapi 層で *Error→400、form_limits の per-key マージ）
  - 内容:
    - multipart と urlencoded の両方をストリーミングで処理する。
    - max_fields / max_files / max_part_size を守る。エラー文言は Starlette 互換（例: "Too many fields. Maximum number of fields is N."）。
    - ファイルは 1 MiB までメモリに置き、超えたら一時ファイルに退避する。
    - 名前は UTF-8 でデコードし、失敗したら latin-1 にフォールバックする。
  - DoD: Starlette の formparsers テスト相当と fuzz テストが通る。
- [ ] **P1-13** 基盤のベンチマーク — deps: P1-04, P1-10 — agent: `test`
  - 内容: schema のデコードと検証、およびルーティングのベンチマークを用意し、ベースラインを `docs/benchmarks.md` に記録する。
  - DoD: `make bench` で計測でき、ベースラインが記録されている。
- [ ] **P1-14** 名前付き型・generics・埋め込み struct の schema 命名規則の決定 — deps: P1-07 — agent: `design`
  - 内容: Go の型名（パッケージ名、型引数、無名 struct）から OpenAPI の component 名への写像規則を決め、衝突を解決する。
  - DoD: 規則を `docs/design/schema-naming.md` に記録し、テストで確認する。

### P2 コア: App・Router・パラメータ・レスポンス（M1–M2）

- [x] **P2-01** Request とデータ構造 — deps: P1-09 — agent: `impl`（2026-12-23 完了。multipart 接続は P5、WebSocket 側の HTTPConnection 実装は P9-04）
  - 内容:
    - `Request` / `HTTPConnection` に次のものを持たせる。
      - `URL()`（Starlette の URL 構築規則）、`BaseURL()`
      - `Headers()`、`QueryParams()`（get は最後の値を返す）、`Cookies()`（寛容なパーサ）
      - `Client()`、`State()`、`PathParams()`
      - `Body()` / `JSON()` / `Form()`（キャッシュする）、`Stream()`、`IsDisconnected()`（ctx を使う）
    - データ構造: `Headers`、`QueryParams`、`URL`、`Address`、`State`、`FormData`、`UploadFile`。
  - DoD: Starlette の requests / datastructures テスト相当が通る。
- [x] **P2-02** Responder とレスポンスクラス — deps: P1-09 — agent: `impl`（2026-12-23 完了。compat 記録待ち: 205 空ボディ、status 検証、Cookie の差、JSON の float/キー順。BackgroundError は App 層で log のみ）
  - 内容:
    - `Responder` インタフェースを定義する。
    - レスポンスクラス: `Response`、`JSONResponse`、`HTMLResponse`、`PlainTextResponse`、`RedirectResponse`（URL の quote 規則、307）。
    - ヘッダ初期化の規則: content-length を付けない条件（status < 200、204、304）、`text/*` には charset を付ける。
    - `SetCookie` / `DeleteCookie`: SimpleCookie 互換の書式（属性をソートし、特殊文字があればクォートする）、`samesite`、`partitioned`。
  - DoD: Starlette の responses テスト相当（FileResponse と Streaming 以外）が通る。
- [ ] **P2-03** App と AppOption — deps: P2-01, P2-02 — agent: `impl`
  - 内容:
    - `fastapi.New` で FastAPI の全コンストラクタ引数に対応する（deprecated なものは除く）。
    - `Build()`: 定義エラーを集約し、冪等にする。初回の `ServeHTTP` で自動実行する。
    - `ServeHTTP`、`App.State`、debug フラグ。
  - DoD: 全オプションの単体テストが通る。
- [ ] **P2-04** APIRouter とルート登録 — deps: P2-03, P1-10 — agent: `impl`
  - 内容:
    - `NewRouter(RouterOption...)`。
    - 登録関数: `Get` / `Post` / `Put` / `Patch` / `Delete` / `Options` / `Head` / `Trace` / `APIRoute(methods)`（ジェネリクス）。
    - RouteOption を全部実装する: response_model 関連、status_code、tags、summary、description、response_description、responses、deprecated、operation_id、include_in_schema、response_class、name、callbacks、openapi_extra、generate_unique_id、max_body_size、form_limits、strict_content_type。
    - name と unique_id を導出する。
  - DoD: 登録とメタデータ導出のテストが通る。
- [ ] **P2-05** パラメータ解析（`analyze_param` 相当） — deps: P2-04, P1-02 — agent: `impl`
  - 内容:
    - 入力 struct を解析して Dependant を作る（path / query / header / cookie / body / form / file / 特殊型）。
    - 登録時に検出するエラー: path の不一致、path パラメータが非スカラー、不正なタグの組み合わせ。
    - param model（query / header / cookie / form）を扱う。
  - DoD: 分類規則のテーブルテストが通る。エラーメッセージで原因のフィールドを特定できる。
- [ ] **P2-06** パラメータの抽出と検証 — deps: P2-05, P1-03, P1-05 — agent: `impl`
  - 内容:
    - `request_params_to_args` 相当を実装する。
      - 複数値（getlist）を扱う。header は大文字小文字を区別しない。
      - form では空文字を欠損として扱う。
    - param model では extra（`extra_forbidden`）を判定し、loc を書き換える（header は実際のヘッダ名にする）。
    - 必須 / 任意 / 既定値の規則（CLAUDE.md §5.2）を実装する。
  - DoD: 422 の detail が FastAPI と一致する（golden）。
- [ ] **P2-07** body の処理 — deps: P2-06, P1-04 — agent: `impl`
  - 内容:
    - `strict_content_type` を実装する（Content-Type がなければ JSON としてパースしない）。
    - JSON とみなす Content-Type は `application/json` と `application/*+json`。それ以外は生のバイト列として扱う。
    - 埋め込み規則（`_should_embed_body_fields`）。
    - エラー:
      - JSON の構文エラー → `json_invalid`
      - パースの失敗 → 400 "There was an error parsing the body"
      - body が object でない場合の `missing`
  - DoD: body 系の golden が一致する。
- [ ] **P2-08** リクエストハンドラのパイプライン — deps: P2-07 — agent: `impl`
  - 内容:
    - ハンドラを実行し、シリアライズする（response model、Responder の素通し、`any`）。
    - ステータスの優先順位と、注入した `*Response` のヘッダと Cookie のマージを実装する。
    - 1xx / 204 / 205 / 304 ではボディを空にする。
    - 制約タグがある型では戻り値を検証し、違反は `ResponseValidationError` にする。
    - 制約がない型では検証を省いてコストをゼロにする。
  - DoD: response-model と response-status-code の互換テストが通る。
- [ ] **P2-09** 例外とハンドラ — deps: P2-08 — agent: `impl`
  - 内容:
    - 例外型: `HTTPException`（detail の既定値は reason phrase、headers）、`RequestValidationError`（422）、`ResponseValidationError`（500）、`WebSocketException`、`FastAPIError`、`DependencyScopeError`。
    - `ExceptionHandler[E]` の照合順: ステータス別 → 型別。
    - 既定のハンドラ。
    - ServerError 層: panic の回収、500 ハンドラ、debug 時のトレースバック（HTML またはプレーンテキスト。Accept で切り替える）。
  - DoD: handling-errors の互換テストが通る。
- [ ] **P2-10** ルータのディスパッチ意味論 — deps: P2-04 — agent: `impl`
  - 内容:
    - FULL を優先し、PARTIAL なら 405 を返す（`Allow` はソート済み、JSON の detail を付ける）。
    - redirect_slashes: 絶対 URL への 307。クエリは維持する。
    - 404 の JSON を返す。
    - API ルートでは HEAD を自動追加しない（FastAPI と同じ）。
    - 低レベルの `app.AddRoute(path, http.Handler)` を用意する（Starlette の Route 相当で、こちらは HEAD を自動追加する）。
  - DoD: Starlette の routing と FastAPI の 405 / 307 のテスト相当が通る。
- [ ] **P2-11** include_router のマージ — deps: P2-10 — agent: `impl`
  - 内容:
    - prefix、tags、dependencies、responses、callbacks をマージする。
    - deprecated は OR、include_in_schema は AND で合成する。
    - response_class、unique id 関数、strict_content_type、max_body_size、form_limits の優先順位チェーンを実装する。
    - 循環を検出する。
    - live inclusion: 子ルータにルートを後から追加しても反映する（routes version とコピーオンライトの atomic 差し替え）。
  - DoD: `docs/reference/fastapi-core.md` §2 の各規則に対応するテストが通る。
- [ ] **P2-12** Mount・Host・URL 生成 — deps: P2-10 — agent: `impl`
  - 内容:
    - `app.Mount(path, http.Handler)`: `/sub` は 307 で `/sub/` にリダイレクトする。root_path と app_root_path を伝播する。
    - Host ルーティング。
    - 名前付きの `URLPathFor` / `Request.URLFor`。名前は `mount:child` の階層形式にする。
  - DoD: Starlette の Mount / Host テスト相当が通る。
- [ ] **P2-13** TestClient（基本） — deps: P2-08 — agent: `impl`
  - 内容:
    - `fastapitest.New(t, app)`: in-process の RoundTripper で動かす。
    - base_url `http://testserver`、Cookie の保持、follow_redirects、サーバ例外の再送出、ストリーミングボディ。
    - アサーション用のヘルパー。
  - DoD: 以降の全互換テストの基盤として使える。
- [ ] **P2-14** 最小の `uvicorn.Run` — deps: P2-03 — agent: `impl`
  - 内容: `http.Server` を起動し、SIGINT / SIGTERM で基本的な graceful shutdown を行い、起動ログを出す。本実装は P8 で行う。
  - DoD: `go run ./examples/first-steps` が動く。
- [ ] **P2-15** チュートリアル互換テスト（バッチ 1） — deps: P2-09, P2-11, P2-13, P0-06 — agent: `test`
  - 内容: 次のページを `examples/` に移植し、golden と比較する。
    - first-steps、path-params、query-params
    - query-params-str-validations、path-params-numeric-validations
    - body、body-multiple-params、body-fields、body-nested-models、body-updates
    - extra-data-types、extra-models
    - header-params、header-param-models、cookie-params、cookie-param-models、query-param-models
    - response-model、response-status-code、handling-errors、path-operation-configuration
    - encoder、metadata、bigger-applications
  - DoD: 全ページの golden が一致し、`docs/compat.md` のマトリクスを更新している。
- [ ] **P2-16** `fastapi.Opt[T]` と部分更新 — deps: P1-08, P2-07 — agent: `impl`
  - 内容: 三状態の値（unset / null / value）を body-updates（PATCH）と `response_model_exclude_unset` で使えるようにする。
  - DoD: body-updates の互換テストが通る。

### P3 依存性注入（M2）

- [ ] **P3-01** プロバイダのレジストリ — deps: P2-05 — agent: `impl`
  - 内容:
    - `Provide(r, fn, opts...)`: シグネチャ（`(T, error)` / `(T, Cleanup, error)`）を検証する。
    - 型をキーに解決する。順序は overrides → ルータ → app → struct 依存。
    - struct 依存の `Resolve` / `Cleanup` フックを呼ぶ。
  - DoD: 解決順序のテストが通る。不足しているプロバイダは `Build()` のエラーにまとめて出る。
- [ ] **P3-02** Dependant グラフの構築 — deps: P3-01 — agent: `impl`
  - 内容:
    - サブ依存を再帰的にたどる。
    - route / router / include / app の各レベルの `Dependencies(Dep[T]())` を、名前なしで先頭に挿入する。
    - 循環を検出する。
    - スコープの検証（`DependencyScopeError` の規則）。
  - DoD: グラフ構築と検証エラーのテストが通る。
- [ ] **P3-03** ソルバ — deps: P3-02, P2-06 — agent: `impl`
  - 内容:
    - リクエスト単位のキャッシュ（キーは型、scopes、scope）と `nocache`。
    - エラーは全件集約する。キャッシュ済みの依存のエラーを重複して報告する FastAPI の挙動を再現するかは Q-02 で決める。
    - 特殊な値の注入。
  - DoD: dependencies/index・sub-dependencies の互換テストが通る。
- [ ] **P3-04** yield 依存のクリーンアップ — deps: P3-03, P1-11 — agent: `impl`
  - 内容:
    - `Cleanup` にハンドラのエラーを渡す。
    - function スコープは送信前、request スコープは送信後に実行する。
    - クリーンアップの順序（LIFO）と、例外の可視性・置き換えの規則。
  - DoD: dependencies-with-yield の全ケースが一致する（順序ログで検証する）。
- [ ] **P3-05** lifespan スコープの依存 — deps: P3-04, P7-10 — agent: `impl`
  - 内容:
    - 起動時に全ルート（include 先を含む）から lifespan の依存ノードを集め、並列に解決する。
    - 停止時に逆順でクリーンアップする。
    - 起動前に設定した overrides を適用する。
  - DoD: スコープ違反のエラーと共有を検証するテストが通る。
- [ ] **P3-06** 特殊型の注入 — deps: P3-03 — agent: `impl`
  - 内容:
    - `*Request`、`*WebSocket`、`HTTPConnection`、`*Response`（一時レスポンス）、`*BackgroundTasks`（遅延生成し、グラフ全体で共有する）、`SecurityScopes`（親から子へ蓄積し、重複を除き、順序を保つ）。
  - DoD: 各型の共有と分離のテストが通る。
- [ ] **P3-07** dependency overrides — deps: P3-03 — agent: `impl`
  - 内容: `Override[T]`、`ClearOverrides`。リクエストごとに置き換えるときの意味論は FastAPI に合わせる（親の scopes を継承する）。
  - DoD: testing-dependencies の互換テストが通る。
- [ ] **P3-08** max_concurrency — deps: P3-03 — agent: `impl`
  - 内容:
    - プロバイダごとにセマフォを持たせる。獲得は ctx 対応にする。
    - yield 依存ではクリーンアップまで保持する。キャッシュヒットではカウントしない。
  - DoD: 並行上限のテストが通る（`synctest`）。
- [ ] **P3-09** 依存の並列解決（オプトイン） — deps: P3-04 — agent: `impl`
  - 内容:
    - DAG の兄弟ノードを errgroup で並行に解決し、singleflight でキャッシュする。
    - エラーとクリーンアップの順序は宣言順で決める。
    - 逐次実行と並列実行をベンチマークで比べる。
  - DoD: 決定性のテスト（エラー順序とクリーンアップ順序）が通る。ベンチマークの結果を記録し、Q-03 に結論を書く。
- [ ] **P3-10** チュートリアル互換テスト（DI） — deps: P3-07 — agent: `test`
  - 内容: dependencies/*（index、classes-as-dependencies、sub-dependencies、dependencies-in-path-operation-decorators、global-dependencies、dependencies-with-yield）、advanced-dependencies、testing-dependencies。
  - DoD: golden が一致する。

### P4 OpenAPI・ドキュメント UI（M1–M2）

- [x] **P4-01** OpenAPI モデル — deps: P1-09 — agent: `impl`（2026-12-23 完了。Schema の文字列は *string。生成器(P4-02)は raw *Map[any] + DocumentFromMap を推奨。EmailStr/AnyUrl 検証・lax 強制は未実装（compat 記録））
  - 内容:
    - `openapi/models.go`: フィールド順を保持する。`x-` などの拡張キーを保持する。null を除去する。
    - 全オブジェクトを用意する: Info、Server、PathItem、Operation、Parameter、RequestBody、MediaType、Response、Components、SecurityScheme 群、OAuthFlows、Tag、ExternalDocumentation、Example、Link、Header、Encoding、Schema。
  - DoD: シリアライズの golden が一致する。
- [ ] **P4-02** 生成器（パスとオペレーション） — deps: P4-01, P1-07, P2-11 — agent: `impl`
  - 内容:
    - operation の metadata（tags、summary、description、operationId と重複時の警告、deprecated）。
    - parameters: path → query → header → cookie の順。重複は `(in, name)` で除去し、required を優先する。examples。
    - requestBody: メディアタイプ、`Body_<unique_id>` の合成。
    - responses:
      - メインのレスポンス。
      - 追加の responses のマージ（`NXX`、`default` の説明文の規則）。
      - 既定の 422 と ValidationError / HTTPValidationError の schema。
    - callbacks、webhooks、openapi_extra（deep merge。リストは連結する）。
    - servers と root_path_in_servers。
    - components はソートする。
  - DoD: P2-15 の全ページで OpenAPI の golden が一致する。
- [ ] **P4-03** ストリームと特殊な schema — deps: P4-02, P5-05, P5-06 — agent: `impl`
  - 内容: JSONL の `itemSchema`、SSE の itemSchema（data / event / id / retry、型付きの場合は contentSchema）、file / binary の schema。
  - DoD: stream-json-lines と server-sent-events の OpenAPI golden が一致する。
- [ ] **P4-04** ドキュメント UI — deps: P4-02 — agent: `impl`
  - 内容:
    - Swagger UI: 既定の CDN、`swagger_ui_parameters` のマージ、HTML 安全な JSON、init_oauth、oauth2-redirect ページ（swagger-ui 由来の資産なので NOTICE に記載する）。
    - ReDoc（Google Fonts の有無を選べる）。
    - root_path を前置する。URL を空にすると無効になる。
  - DoD: HTML の golden が一致する。configure-swagger-ui と custom-docs-ui-assets の互換テストが通る。
- [ ] **P4-05** OpenAPI のキャッシュと拡張 — deps: P4-02 — agent: `impl`
  - 内容:
    - 生成済みの JSON バイト列をキャッシュし、ルートが変わったら再生成する。
    - `app.SetOpenAPIFunc` で生成処理を差し替えられるようにする（extending-openapi）。
    - conditional-openapi に対応する。
  - DoD: how-to の互換テストが通る。
- [ ] **P4-06** separate_input_output_schemas — deps: P4-02 — agent: `impl`
  - 内容: `-Input` / `-Output` の分離と、False のときの挙動。
  - DoD: separate-openapi-schemas の golden が一致する。
- [ ] **P4-07** OpenAPI golden の一括比較 — deps: P4-02, P3-10 — agent: `test`
  - 内容: P2・P3 の全チュートリアルについて、FastAPI が生成した openapi.json とバイト単位（キー順を含む）で一致することを CI で検証する。
  - DoD: CI で全ケースが通る。
- [ ] **P4-08** generate-clients 互換の確認 — deps: P4-07 — agent: `test`
  - 内容: openapi-generator など代表的なクライアント生成ツールに通し、unique id 関数をカスタマイズした例を用意する。
  - DoD: advanced/generate-clients 相当のサンプルがある。

### P5 リクエスト / レスポンス拡張（M3）

- [ ] **P5-01** form と file — deps: P2-07, P1-12 — agent: `impl`
  - 内容:
    - Form フィールドと form model（extra、form model の union）。
    - `*UploadFile` / `[]*UploadFile` / `[]byte`。空のファイル入力は欠損として扱う。
    - ExitStack で close する。
    - form_limits の継承（キーごとに独立して継承する）。
    - 制限を超えたら 400。
  - DoD: request-forms、request-files、request-forms-and-files、request-form-models が一致する。
- [ ] **P5-02** body limits — deps: P2-11 — agent: `impl`
  - 内容:
    - max_body_size を app / router / include / route で指定できる。最も内側の指定が勝つ。
    - Content-Length で早期に拒否する。chunked の場合は読んだバイト数で判定する。
    - ハンドラが body を読まなかった場合でも、送信開始時に 413 へ差し替える。
    - 413 の JSON を返す。マウント先のアプリも制限を継承する。
  - DoD: request-body-limits の全ケースが一致する。
- [ ] **P5-03** StreamingResponse — deps: P2-02 — agent: `impl`
  - 内容: `iter.Seq[[]byte]` や `io.Reader` を受け付け、チャンクごとに Flush する。切断は ctx で検知して停止する。
  - DoD: stream-data の互換テストが通る。
- [ ] **P5-04** FileResponse — deps: P2-02 — agent: `impl`
  - 内容:
    - ヘッダ: `etag`（mtime と size の md5）、`last-modified`、RFC 5987 の content-disposition、`accept-ranges`。
    - Range: 単一範囲と複数範囲（`multipart/byteranges`）、マージ、上限 100、416 / 400 の各条件、If-Range（弱い ETag は無効）、GET / HEAD のみ対象、status=200 のときのみ。
    - `http.ServeContent` は挙動が異なるので使わない。
  - DoD: Starlette の FileResponse テスト相当と、Range ヘッダの fuzz テストが通る。
- [ ] **P5-05** JSON Lines のストリーミング — deps: P2-08 — agent: `impl`
  - 内容:
    - `iter.Seq[T]` / `iter.Seq2[T, error]` / `<-chan T` を受け付ける。
    - 型付きのアイテムは compact で出す。型なしは jsonable で、Python の `json.dumps` 互換の区切り文字にし、NaN は null にする。
    - アイテムごとに Flush し、producer goroutine で背圧をかける。
  - DoD: stream-json-lines が一致する。
- [ ] **P5-06** Server-Sent Events — deps: P5-05 — agent: `impl`
  - 内容:
    - `EventSourceResponse`、`ServerSentEvent`（event / id の単一行検証、retry ≥ 0、data と raw_data は排他）、`FormatSSEEvent`。
    - keepalive: 15 秒ごとに `": ping\n\n"` を送る。
    - バッファ 1 の channel で背圧をかける。ヘッダは `Cache-Control: no-cache` と `X-Accel-Buffering: no`。
  - DoD: server-sent-events が一致する（ワイヤ形式の golden）。
- [ ] **P5-07** BackgroundTasks — deps: P2-08 — agent: `impl`
  - 内容:
    - レスポンス完了後に逐次実行する。途中でエラーが起きたら残りのタスクを止めてログを出す。
    - ctx は `context.WithoutCancel` でリクエストから切り離す。
    - app のタスクレジストリで追跡し、shutdown 時に完了を待つ（P8-04 と連携）。
    - 上限付きワーカープールをオプションで用意する。
  - DoD: background-tasks が一致する。shutdown 時に待機することをテストで確認する。
- [ ] **P5-08** レスポンス操作 — deps: P2-08 — agent: `impl`
  - 内容:
    - 注入した `*Response` で Cookie・ヘッダ・ステータスを変更する。
    - additional-status-codes、response-directly。
    - custom-response: default_response_class、HTMLResponse などで非 Responder の値を描画する。
  - DoD: 各 advanced ページが一致する。
- [ ] **P5-09** チュートリアル互換テスト（バッチ 2） — deps: P5-01〜P5-08 — agent: `test`
  - 内容: 次のページを `examples/` に移植し、golden と比較する。
    - request-forms、request-files、request-forms-and-files、request-form-models
    - background-tasks、stream-json-lines、server-sent-events
    - custom-response、response-cookies、response-headers、response-change-status-code
    - request-body-limits、strict-content-type、stream-data、json-base64-bytes
  - DoD: golden が一致する。
- [ ] **P5-10** `[]byte` の base64 JSON 表現 — deps: P1-08 — agent: `impl`
  - 内容: Pydantic の `val_json_bytes` / `ser_json_bytes` に相当するタグ（`format:"base64"`）を実装し、schema に `contentEncoding` を出す。
  - DoD: json-base64-bytes が一致する。

### P6 セキュリティ（M3）

- [ ] **P6-01** セキュリティ基盤 — deps: P3-03 — agent: `impl`
  - 内容: OpenAPI の scheme メタデータを持つプロバイダ（scheme_name、description、auto_error）と、`get_authorization_scheme_param` 相当の関数。
  - DoD: OpenAPI の securitySchemes と operation の security に反映される。
- [ ] **P6-02** APIKey — deps: P6-01 — agent: `impl`
  - 内容: APIKeyQuery / Header / Cookie。空文字は欠損として扱う。失敗時は 401 と `WWW-Authenticate: APIKey`。
  - DoD: 挙動のテストが通る。
- [ ] **P6-03** HTTP スキーム — deps: P6-01 — agent: `impl`
  - 内容:
    - HTTPBasic: realm を付けられる。base64 は寛容にデコードする。デコードに失敗したら auto_error=False でも 401。
    - HTTPBearer、HTTPDigest。
    - 認証情報の型。
  - DoD: http-basic-auth の互換テストが通る。
- [ ] **P6-04** OAuth2 / OpenID Connect — deps: P6-01 — agent: `impl`
  - 内容:
    - OAuth2、OAuth2PasswordBearer（scheme が bearer でなければ 401、`Bearer` だけなら空文字を返す）、OAuth2AuthorizationCodeBearer、OpenIdConnect。
    - SecurityScopes の蓄積。
    - OAuth2PasswordRequestForm と Strict 版（form model として実装する）。
  - DoD: security/* と oauth2-scopes の互換テストが通る。
- [ ] **P6-05** security と OpenAPI の統合 — deps: P6-04, P4-02 — agent: `impl`
  - 内容: DFS で scheme を収集し、scopes をマージ・重複除去して、operation ごとに security を出す。
  - DoD: OpenAPI の golden が一致する。
- [ ] **P6-06** チュートリアル互換テスト（security） — deps: P6-05 — agent: `test`
  - 内容: security/first-steps、get-current-user、simple-oauth2、oauth2-jwt（JWT ライブラリは examples 側の go.mod に置く）、advanced/security/*、how-to/authentication-error-status-code。
  - DoD: golden が一致する。

### P7 ミドルウェア・静的ファイル・テンプレート・lifespan（M3）

- [ ] **P7-01** ミドルウェア基盤 — deps: P2-09 — agent: `impl`
  - 内容:
    - `AddMiddleware`（後から追加したものほど外側）。
    - スタックの構成順は CLAUDE.md §4.3 のとおり。
    - `HTTPMiddleware`（BaseHTTPMiddleware 相当）: call_next、body キャッシュの意味論、レスポンスが無いときのエラー。
  - DoD: tutorial/middleware と advanced/middleware が一致する。
- [ ] **P7-02** CORS — deps: P7-01 — agent: `impl`
  - 内容:
    - preflight の判定と、失敗理由を集めて返す 400。
    - `Vary` の規則。credentials が有効なときはオリジンを明示的に返す。
    - `allow_origin_regex`（完全一致）、`allow_private_network`、`*` の展開（QUERY メソッドを含む）。
  - DoD: Starlette の CORS テスト相当が通る。
- [ ] **P7-03** GZip — deps: P7-01 — agent: `impl`
  - 内容:
    - minimum_size、圧縮レベル、除外する Content-Type の既定リスト。
    - 206 と既存の Content-Encoding は素通しする。
    - ストリーミングではチャンクごとに sync flush し、`Vary` を付ける。
  - DoD: Starlette の GZip テスト相当が通る。
- [ ] **P7-04** TrustedHost / HTTPSRedirect — deps: P7-01 — agent: `impl`
  - 内容: 厳密な Host パース、www へのリダイレクト、307 の規則。
  - DoD: テストが通る。
- [ ] **P7-05** Sessions / Authentication — deps: P7-01 — agent: `impl`
  - 内容:
    - itsdangerous 互換の TimestampSigner（Starlette の Cookie と相互運用できること）。
    - accessed / modified の追跡と `Vary: Cookie`。
    - AuthenticationMiddleware と `Requires`（scopes、redirect）。
  - DoD: Starlette で生成した Cookie を検証できる。
- [ ] **P7-06** ProxyHeaders ミドルウェア — deps: P7-01 — agent: `impl`
  - 内容: uvicorn の意味論を再現する（`docs/reference/uvicorn.md` §6）。対象は信頼するアドレス（IP、CIDR、リテラル、`*`）、XFF を右から走査する処理、X-Forwarded-Proto。uvicorn パッケージと共用する。
  - DoD: uvicorn の proxy_headers テスト相当が通る。
- [ ] **P7-07** StaticFiles — deps: P5-04 — agent: `impl`
  - 内容:
    - `fs.FS` / `embed.FS` / ディレクトリを配信できる。
    - html モード（index.html、末尾スラッシュへの 307、404.html）。
    - 条件付き GET（304）。
    - パストラバーサルを防ぐ。シンボリックリンクの扱いを選べる。
  - DoD: Starlette の staticfiles テスト相当と static-files の互換テストが通る。
- [ ] **P7-08** `app.Frontend()`（SPA 配信） — deps: P7-07 — agent: `impl`
  - 内容: fallback（`404.html` / `index.html` / `auto` / なし）、Accept による判定、優先度の低いルート、ルータの依存の実行。
  - DoD: tutorial/frontend が一致する。
- [ ] **P7-09** templating — deps: P2-02 — agent: `impl`
  - 内容: `html/template` を使う。`TemplateResponse`、`url_for` 関数、context processor。TestClient から template と context を検査できるようにする。
  - DoD: advanced/templates 相当が通る。
- [ ] **P7-10** lifespan と sub-applications — deps: P2-03 — agent: `impl`
  - 内容:
    - `Lifespan` オプション、State をリクエストへ shallow copy で渡す処理、ルータの lifespan のマージ（親のキーが優先）、起動失敗の扱い。
    - `uvicorn.Lifespan` インタフェースを実装する。
    - sub-applications: マウントしたアプリが独自の docs を持てるようにする。
  - DoD: lifespan、sub-applications、testing-lifespan が一致する。
- [ ] **P7-11** settings パッケージ — deps: P1-03 — agent: `impl`
  - 内容: `settings.Load[T]()`。環境変数と `.env` から読み込み、prefix を付けられる。検証は schema を使う。Starlette の Config の `.env` 規則に合わせる。
  - DoD: advanced/settings 相当が通る。
- [ ] **P7-12** チュートリアル互換テスト（バッチ 3） — deps: P7-01〜P7-11 — agent: `test`
  - 内容: cors、static-files、templates、behind-a-proxy、using-request-directly、wsgi（http.Handler のマウントで代替）、how-to/custom-request-and-route（ルートクラスによる拡張の代替手段を設計して記録する）、how-to/general。
  - DoD: golden が一致し、代替した箇所を compat.md に記録している。

### P8 uvicorn サーバ（M4）

- [ ] **P8-01** Config とプログラムから使う API — deps: P2-14 — agent: `impl`
  - 内容: `uvicorn.Config` に全オプションを持たせ、既定値を uvicorn と同じにし、検証する。`Run` / `NewServer` / `Server.Serve(ctx)` を用意する。
  - DoD: 既定値の表が `docs/reference/uvicorn.md` §1 と一致する。
- [ ] **P8-02** CLI フラグと環境変数 — deps: P8-01 — agent: `impl`
  - 内容:
    - `uvicorn.Main(handler)` でフラグ名を uvicorn と揃える。
    - 環境変数: `UVICORN_<PARAM>`、`WEB_CONCURRENCY`、`FORWARDED_ALLOW_IPS`。
    - `--env-file`、`--version`。
    - 優先順位は CLI → 環境変数 → 既定値。
  - DoD: フラグの網羅テストが通る。
- [ ] **P8-03** Listener — deps: P8-01 — agent: `impl`
  - 内容: host / port（IPv6、ポート 0）、uds（0666、終了時に削除）、fd、backlog（ListenConfig）、systemd のソケットアクティベーション（拡張機能）。
  - DoD: 各方式で起動と停止を確認するテストが通る。
- [ ] **P8-04** ライフサイクル — deps: P8-03, P7-10 — agent: `impl`
  - 内容:
    - lifespan は bind の前に実行する（auto / on / off）。
    - 起動ログを出す。起動に失敗したら終了コード 3。
    - シグナル処理: 2 回目の SIGINT で強制終了する。終了後にシグナルを再送出する。
    - graceful shutdown を次の順で行う。
      1. lame duck
      2. accept を停止する
      3. idle な接続を close する
      4. in-flight のリクエスト、hijack 済みの WebSocket、バックグラウンドタスクの完了を待つ
      5. タイムアウトしたら ctx を cancel する
      6. lifespan の shutdown を実行する
  - DoD: シナリオテスト（synctest とプロセステスト）が通る。
- [ ] **P8-05** HTTP の挙動 — deps: P8-01 — agent: `impl`
  - 内容:
    - タイムアウトとサイズ制限: keep-alive（IdleTimeout）、ReadHeaderTimeout（意図的な非互換）、MaxHeaderBytes。
    - 既定のヘッダ: server、date、カスタムヘッダ。
    - 未処理の panic やレスポンスが無い場合の 500。
    - Content-Length の不一致を検出する。
  - DoD: 挙動のテストが通り、compat.md に記録している。
- [ ] **P8-06** 制限 — deps: P8-04 — agent: `impl`
  - 内容:
    - limit_concurrency を超えたら 503（ボディ "Service Unavailable"、`connection: close`）。
    - limit_max_requests とジッター。
    - limit_connection_max_age（HTTP/1.1 では `Connection: close`、HTTP/2 では GOAWAY）。
  - DoD: 各制限のテストが通る。
- [ ] **P8-07** TLS / HTTP/2 — deps: P8-03 — agent: `impl`
  - 内容:
    - ssl_* オプションを tls.Config に写像する（cert reqs、CA、ciphers、鍵のパスワード）。
    - ALPN による h2 のネゴシエーション。
    - `--http2` で h2c を prior knowledge 方式で有効にする（`http.Protocols`）。
    - early hints（103）と trailers。
    - アプリが HTTP/2 を必要とする場合（gRPC）は自動で有効にする。
  - DoD: TLS と h2c の結合テストが通る。
- [ ] **P8-08** ログ — deps: P8-01 — agent: `impl`
  - 内容:
    - slog のハンドラで uvicorn の形式を再現する。
      - 9 文字のレベル接頭辞、色、TRACE レベル
      - ロガー名 `uvicorn.error` と `uvicorn.access`
      - アクセスログは stdout、それ以外は stderr
    - アクセスログはレスポンス開始時に出す。
    - `--log-config`（JSON）、`--no-access-log`、`--use-colors`。
    - TRACE レベルではメッセージを追跡して出力する。
  - DoD: 出力形式の golden が一致する。
- [ ] **P8-09** proxy headers と root_path の統合 — deps: P7-06, P8-01 — agent: `impl`
  - 内容: `--proxy-headers`、`--forwarded-allow-ips`、`--root-path` を、アプリ側の root_path の意味論と整合させる。
  - DoD: behind-a-proxy のシナリオが通る。
- [ ] **P8-10** マルチプロセスの supervisor — deps: P8-04 — agent: `impl`
  - 内容:
    - 親プロセスが bind し、子プロセスを自分自身の再 exec と ExtraFiles による fd 渡しで起動する。
    - パイプで health ping を送る。
    - 死んだ子は再起動する。子が終了コード 3 を返したら supervisor を停止する。
    - SIGHUP でローリング再起動、TTIN / TTOU でワーカー数を増減する。
  - DoD: プロセスレベルの結合テストが通る。
- [ ] **P8-11** リロード（開発用） — deps: P8-10 — agent: `impl`
  - 内容:
    - ファイル監視: stdlib のポーリング、include / exclude の glob、delay。
    - 変更を検知したら再ビルドし、listener を保持したまま子プロセスを再起動する。
    - `fastapi-go dev` から使う。
  - DoD: ファイルを変更すると再起動し、その間も接続が拒否されない。
- [ ] **P8-12** サーバの適合性と負荷テスト — deps: P8-07 — agent: `test`
  - 内容: h2spec（任意）、slowloris の確認、graceful shutdown の負荷下テスト。
  - DoD: 結果を記録している。
- [ ] **P8-13** uvicorn 互換性ドキュメント — deps: P8-11 — agent: `docs`
  - 内容: CLI オプションの対応表と、非互換（`--loop`、`--http`、`--interface` などは Go には不要）を compat.md に記録する。
  - DoD: ドキュメントを公開している。

### P9 WebSocket（M3）

- [x] **P9-01** `internal/wsproto`: RFC 6455 — deps: P1-11 — agent: `impl`（2026-12-23 完了。RFC 6455 のみ。permessage-deflate・Autobahn は別タスク。1005/1006 の対応は上位層で）
  - 内容:
    - サーバ側のハンドシェイク、フレーミング、フラグメンテーション、制御フレーム。
    - UTF-8 の検証（違反は 1007）、最大サイズ（超過は 1009）。
    - close ハンドシェイク（エコーを 10 秒待つ）。
  - DoD: 単体テストと fuzz テスト（フレームパーサ）が通る。
- [x] **P9-02** permessage-deflate（RFC 7692） — deps: P9-01 — agent: `impl`（2026-12-23 完了。Autobahn 12/13 は別タスク。window bits の方針は D-039。compat 記録待ち）
  - 内容: ネゴシエーションを実装する。stdlib の flate は窓サイズを指定できないので、その制約に対応し、compat.md に記録する。
  - DoD: Autobahn の 12.* / 13.* 相当が通る。
- [ ] **P9-03** keepalive と shutdown — deps: P9-01 — agent: `impl`
  - 内容:
    - ping の間隔（RTT を考慮）と timeout（超過は 1011）。
    - shutdown 時に 1012 を送る。
    - hijack 済み接続のレジストリ（P8-04 と連携）。
  - DoD: synctest のテストが通る。
- [ ] **P9-04** `fastapi.WebSocket` API — deps: P9-01, P2-01 — agent: `impl`
  - 内容:
    - 状態（CONNECTING / CONNECTED / RESPONSE / DISCONNECTED）。
    - Accept（サブプロトコル、ヘッダ）。
    - Receive / Send（text / bytes / json。mode は text または binary）。
    - `IterText` などのイテレータ（`iter.Seq2`）、Close。
    - accept 前に HTTP レスポンスを返す denial response。
    - `WebSocketDisconnect` と、切断後の誤用を示すエラー。
  - DoD: Starlette の websockets テスト相当が通る。
- [ ] **P9-05** WebSocket ルートと DI — deps: P9-04, P3-06 — agent: `impl`
  - 内容:
    - `WebSocketRoute(r, path, h)` で path / query / header / cookie / depends / security を使えるようにする。
    - `WebSocketRequestValidationError`: 1008 で close し、reason は JSON で 123 バイト以内に収める。
    - `WebSocketException` を扱う。
  - DoD: advanced/websockets が一致する。
- [ ] **P9-06** TestClient の `WebSocketConnect` — deps: P9-05, P2-13 — agent: `impl`
  - 内容: in-memory の接続で動かす。send / receive の各メソッド、denial response の検査、close を用意する。
  - DoD: testing-websockets が一致する。
- [ ] **P9-07** Autobahn TestSuite — deps: P9-02 — agent: `test`
  - 内容: docker で動かす CI ジョブを追加する（任意実行）。
  - DoD: fuzzingclient のレポートで全項目が OK（または non-strict）になる。
- [ ] **P9-08** WebSocket と uvicorn 設定の連携 — deps: P9-03, P8-01 — agent: `impl`
  - 内容: ws_max_size、ws_ping_interval / timeout、ws_per_message_deflate を、サーバ情報としてリクエストの context 経由でアプリに渡す（素の net/http で動かすときは既定値を使う）。
  - DoD: 設定が反映されることを確認するテストが通る。

### P10 GraphQL（M5）

- [ ] **P10-01** GraphQL の設計を確定する — deps: P3-10, P0-05 — agent: `design`
  - 内容: `docs/design/graphql.md` に API、型の対応表、実行モデル、トランスポートを書く。gqlparser を採用する理由を ADR として残す。
  - DoD: 設計を確定し、決定ログ D-007 を更新している。
- [ ] **P10-02** スキーマビルダ — deps: P10-01, P1-02 — agent: `impl`
  - 内容:
    - Go の型を GraphQL の型に写像する: object、input、enum、scalar（ID、DateTime、JSON、Upload）、interface、union。
    - nullability の規則、description、deprecation。
    - SDL を生成し、gqlparser でロードする。
  - DoD: SDL の golden が一致する。
- [ ] **P10-03** リゾルバの登録 — deps: P10-02 — agent: `impl`
  - 内容:
    - Query / Mutation / Subscription のルートフィールドを、引数 struct（`arg` タグ、制約タグ、`depends`）で定義できるようにする。
    - フィールドリゾルバ（メソッドまたは `Field[T]`）。
  - DoD: 登録時の検証テストが通る。
- [ ] **P10-04** 実行器 — deps: P10-03 — agent: `impl`
  - 内容:
    - CollectFields、フラグメント、ディレクティブ（@skip / @include / @deprecated）、変数の型変換、null 伝播、エラーの path / locations / extensions。
    - クエリは上限付きで並列実行し、mutation は直列に実行する。
  - DoD: 仕様の例（graphql-js の主要テスト相当）が通る。
- [ ] **P10-05** DI と検証の統合 — deps: P10-04, P3-04 — agent: `impl`
  - 内容: operation 単位のリクエストスコープのキャッシュ、`*Request` へのアクセス、security。制約違反は `BAD_USER_INPUT` にする。
  - DoD: REST と同じ依存を GraphQL でも使える。
- [ ] **P10-06** DataLoader — deps: P10-05 — agent: `impl`
  - 内容: `NewLoader[K, V]`。batch window、リクエスト単位のキャッシュ、エラーの個別伝播。
  - DoD: N+1 が解消することをテストで確認する。
- [ ] **P10-07** introspection・GraphiQL・SDL のエクスポート — deps: P10-04 — agent: `impl`
  - 内容: GraphiQL は CDN から読み込む。SDL はエンドポイントと CLI でエクスポートできるようにする。
  - DoD: introspection の golden が一致する。
- [ ] **P10-08** HTTP トランスポート — deps: P10-04 — agent: `impl`
  - 内容:
    - GraphQL over HTTP 仕様: GET / POST、`application/graphql-response+json`、ステータスコードの規則。
    - 深さと複雑度の制限。
    - APQ とバッチ処理はオプションにする。
  - DoD: 仕様に準拠していることをテストで確認する。
- [ ] **P10-09** Subscriptions — deps: P10-08, P9-05, P5-06 — agent: `impl`
  - 内容: WebSocket 上の graphql-transport-ws と、graphql-sse。
  - DoD: プロトコルテストが通る。
- [ ] **P10-10** telemetry・サンプル・ベンチマーク — deps: P10-09 — agent: `impl`
  - 内容: telemetry のフック、`examples/graphql`、ベンチマーク（並列解決の効果を測る）。
  - DoD: 結果を記録している。

### P11 gRPC（M6）

- [ ] **P11-01** gRPC の設計を確定する — deps: P3-10, P0-05 — agent: `design`
  - 内容: `docs/design/grpc.md` に標準モード、コードファースト、同一ポートと専用ポートの選択、status への写像表を書く。
  - DoD: 設計を確定し、決定ログ D-008 を更新している。
- [ ] **P11-02** 標準サービスのマウント — deps: P11-01, P8-07 — agent: `impl`
  - 内容:
    - `grpcx.Register(app, pb.RegisterXServer, impl)` を用意する。
    - Content-Type で振り分け、専用ポートでの配信も選べるようにする。
    - h2c を自動で有効にする。
  - DoD: grpc-go のクライアントで結合テストが通る。
- [ ] **P11-03** コードファーストの記述子生成 — deps: P11-01, P1-02 — agent: `impl`
  - 内容:
    - Go の struct から FileDescriptorProto を作る。
      - `pb` タグは必須とする。
      - スカラー、repeated、map、ネスト、enum、oneof、well-known types（Timestamp、Duration、Empty、wrappers）に対応する。
    - `.proto` テキストをエクスポートする。
  - DoD: 生成した記述子が `protodesc` の検証を通る。.proto の golden が一致する。
- [ ] **P11-04** コーデック — deps: P11-03 — agent: `impl`
  - 内容: struct と protobuf ワイヤ形式を相互変換する（protowire を使い、コンパイル済みのプランで処理する）。
  - DoD: `proto.Marshal` と相互運用できることをテストで確認する。fuzz テストがある。
- [ ] **P11-05** メソッドの種類 — deps: P11-04 — agent: `impl`
  - 内容: unary、server-stream（`iter.Seq2`）、client-stream、bidi。
  - DoD: 全種類の結合テストが通る。
- [ ] **P11-06** DI・metadata・エラーの写像 — deps: P11-05, P3-04 — agent: `impl`
  - 内容:
    - `metadata:"..."` タグ、`depends`、interceptor チェーン、deadline を ctx に反映する。
    - HTTPException と検証エラーを status に写像する（`google.rpc.BadRequest` を付ける）。
  - DoD: 写像表のテストが通る。
- [ ] **P11-07** reflection・health・`.proto` の配信 — deps: P11-03 — agent: `impl`
  - 内容: grpcurl で動くことを確認する。`/proto` のエンドポイントと CLI でのエクスポート。
  - DoD: grpcurl でのシナリオが通る。
- [ ] **P11-08** telemetry とログの interceptor — deps: P11-06, P12-01 — agent: `impl`
  - 内容: OTel の rpc 系セマンティック規約に従う。
  - DoD: span と属性をテストで確認する。
- [ ] **P11-09** 統一ハンドラのサンプル — deps: P11-06, P10-05 — agent: `impl`
  - 内容: 同じハンドラを REST・gRPC・GraphQL で配信する `examples/unified`。
  - DoD: 3 つのプロトコルすべてで e2e テストが通る。
- [ ] **P11-10** gRPC-Web / Connect（ストレッチ目標） — deps: P11-05 — agent: `design`
  - 内容: ブラウザ向けの gRPC-Web と Connect プロトコルに対応するかを検討し、必要なら実装する。
  - DoD: 判断を決定ログに記録している。

### P12 オブザーバビリティ・CLI・DX（M7）

- [ ] **P12-01** telemetry — deps: P5-07, P9-05 — agent: `impl`
  - 内容:
    - コアには `Instrumentation` インタフェースだけを置く（依存ゼロ）。
    - `telemetry` パッケージで OTel を実装する。
      - server span: 名前は `"{METHOD} {http.route}"`、属性、URL クエリの機密値を伏せる。
      - operation span: dependencies、endpoint、serialization、background_task。
      - メトリクス: duration のヒストグラム、active requests。
      - ログ: validation.failed、exception。
    - 環境変数 `FASTAPI_OTEL_AUTO_CONFIGURE` による自動設定、exclude、`GetTelemetryData`。
  - DoD: advanced/opentelemetry 相当が通る（in-memory exporter で検証する）。
- [ ] **P12-02** `cmd/fastapi-go` — deps: P8-11, P4-05 — agent: `impl`
  - 内容:
    - サブコマンド: `dev`（リロード、debug、127.0.0.1）、`run`、`openapi`（エクスポート）、`proto`、`sdl`、`new`（雛形生成）。
    - アプリ側には、隠しフラグでエクスポートする仕組みを用意する。
  - DoD: 各サブコマンドの e2e テストが通る。fastapi-cli の対応表を docs に書いている。
- [ ] **P12-03** `fastapi-go vet` アナライザ — deps: P2-05 — agent: `impl`
  - 内容: go/analysis を使う。タグの typo、path パラメータの不一致、制約タグの型不整合、`pb` タグの欠落を検出する。
  - DoD: analysistest が通る。
- [ ] **P12-04** debug モードの開発体験 — deps: P2-09 — agent: `impl`
  - 内容: トレースバックページ、起動時のルート一覧表示、定義エラーの読みやすい整形。
  - DoD: 目視確認と golden で確認する。
- [ ] **P12-05** debugging と testing のドキュメント — deps: P2-13 — agent: `docs`
  - 内容: tutorial/debugging と testing、advanced/async-tests の Go 版ガイドを書く（Delve の使い方など）。
  - DoD: ドキュメントを公開している。
- [ ] **P12-06** SQL データベースのガイド — deps: P3-05 — agent: `impl→docs`
  - 内容: tutorial/sql-databases 相当。database/sql と lifespan / yield 依存を組み合わせる。examples 側に独立した go.mod を置く。
  - DoD: サンプルとテストがある。

### P13 品質・性能・リリース（M8）

- [ ] **P13-01** 比較ベンチマーク — deps: M3 — agent: `test`
  - 内容: FastAPI + uvicorn と比べる。シナリオは hello、パス / クエリの検証、ネストした body、DI 3 段、JSONL、静的ファイル。計測には oha / wrk を使う。
  - DoD: 結果と再現手順を `docs/benchmarks.md` に公開している。
- [ ] **P13-02** プロファイリングと最適化 — deps: P13-01 — agent: `impl`
  - 内容: allocation の削減、デコーダの単一パス化、バッファのプール化、ルートマッチの高速化。
  - DoD: 目標（Q-05）を達成するか、達成できない理由を記録している。
- [ ] **P13-03** fuzz テストの拡充 — deps: P9-01, P5-04 — agent: `test`
  - 内容: ルーティング、multipart、JSON、WebSocket フレーム、Range、Cookie、GraphQL、protobuf。
  - DoD: CI で短時間の fuzz を回している。
- [ ] **P13-04** 互換マトリクスの完成 — deps: P12-* — agent: `docs`
  - 内容: `docs/compat.md` で全ページの状態を確定させる。
  - DoD: 全ページが「互換」「代替」「非対応（理由付き）」のいずれかになっている。
- [ ] **P13-05** ユーザードキュメント — deps: P13-04 — agent: `docs`
  - 内容: README、`docs/` のユーザーガイド、godoc の Example 関数。
  - DoD: 公開 API のすべてに godoc がある。
- [ ] **P13-06** examples の完成 — deps: P13-04 — agent: `impl`
  - 内容: チュートリアル各ページのサンプルと、総合サンプル（todo + DB、チャット（WebSocket）、GraphQL + gRPC）。
  - DoD: 全サンプルのテストが通る。
- [ ] **P13-07** API レビューと安定化 — deps: P13-05 — agent: `design`
  - 内容: 公開 API を見直し（命名、オプション、エラー型）、破壊的変更をまとめて行う。
  - DoD: 決定ログに記録している。
- [ ] **P13-08** v0.1.0 リリース — deps: P13-07 — agent: `main`
  - 内容: CHANGELOG を書き、タグを打ち、pkg.go.dev での表示を確認する。
  - DoD: リリースを公開している。

---

## 3. 決定ログ（Decision Log）

| ID | 日付 | 決定 | 理由 / 備考 |
|---|---|---|---|
| D-001 | 2026-12-23 | モジュールパスを `github.com/shibuiwilliam/fastapi-go`、ルートパッケージ名を `fastapi` にする | origin のリモートに合わせた。利用者は `fastapi.Get(...)` と書ける |
| D-002 | 2026-12-23 | 入力は「struct + タグ」で宣言し、ハンドラは `func(ctx, In) (Out, error)` のジェネリクスにする | Go の反射では関数の引数名が取れない。struct のフィールド名とタグは取れて、型安全と OpenAPI 生成を両立できる。P0-05 で検証する |
| D-003 | 2026-12-23 | DI は型をキーに解決する（プロバイダ関数と struct 依存の 2 種類） | Go では関数値をフィールドに結び付けられない。型キーにすると overrides とキャッシュのキーが自然に決まる。同じ型で意味が異なる依存は名前付き型で区別する |
| D-004 | 2026-12-23 | ASGI の代わりに `net/http` の `http.Handler` を境界にする | エコシステムと互換になる。HTTP/1.1・HTTP/2・h2c（Go 1.24 以降の `http.Protocols`）を stdlib で扱える |
| D-005 | 2026-12-23 | WebSocket は自前で実装する（`internal/wsproto`） | コアの依存をゼロにでき、uvicorn の意味論（denial response、ping の RTT、1012、close 待ち）を細かく制御できる。Autobahn で品質を担保する |
| D-006 | 2026-12-23 | コアは標準ライブラリのみにし、拡張パッケージだけ限定的に依存を許す | CLAUDE.md §12 の依存ポリシーを参照。depguard で強制する |
| D-007 | 2026-12-23 | GraphQL のパースとバリデーションは gqlparser に任せ、実行器は自前で実装する（暫定） | 仕様準拠のパーサとバリデータは実績のあるものを使い、並列実行と DI 統合は自前で作る。P10-01 で確定する |
| D-008 | 2026-12-23 | gRPC は grpc-go と protobuf-go を使い、コードファーストの記述子を動的に生成する（暫定） | プロトコルを再実装する価値は低い。FastAPI 流の「型からスキーマ」を protobuf に適用する。P11-01 で確定する |
| D-009 | 2026-12-23 | `encoding/json/v2` は使わない | Go 1.26 でも GOEXPERIMENT のまま。`internal/jsonx` で抽象化しておき、将来差し替えられるようにする |
| D-010 | 2026-12-23 | ミドルウェアの順序は FastAPI に合わせる（`AddMiddleware` で後から追加したものほど外側） | FastAPI のパリティを優先する。混乱を避けるため `Use` は提供しない |
| D-011 | 2026-12-23 | API ルートでは HEAD を自動追加しない（405 を返す）。`AddRoute`（Starlette 相当）では追加する | FastAPI の実挙動に合わせた（検証済み） |
| D-012 | 2026-12-23 | Go の最小バージョンを 1.25 にする | Go がサポートする最新 2 リリースに合わせた。iter、`omitzero`、`http.Protocols`、`WaitGroup.Go`、`synctest` を使える |
| D-013 | 2026-12-23 | ルートマッチは登録順を優先する（trie は候補の絞り込みにだけ使う） | Starlette の意味論（先に登録したものが勝つ）を保ちつつ高速化する |
| D-014 | 2026-12-23 | 参照実装を固定 commit で `.ref/` に置き、調査ノートを `docs/reference/` に置く | 再現性を確保し、将来のセッションでも知識を引き継げるようにする |
| D-015 | 2026-12-23 | `uvicorn --reload` は `fastapi-go dev`（再ビルドと再起動、listener の fd を引き継ぐ）で提供する | Go はコンパイル言語なので import string によるリロードが成立しない |
| D-016 | 2026-12-23 | 開発はサブエージェントで進め、モデルを次のように割り当てる。<br>・設計: Opus 5.5<br>・開発・実装・レビュー・テスト: Sonnet 5.5<br>・ドキュメント執筆: Haiku 5.5<br>メインセッションがオーケストレータを務め、`PLAN.md` を更新する | ユーザーの指示による。運用手順は CLAUDE.md §15 を参照。各タスクの担当は `agent:` で示す |
| D-017 | 2026-12-23 | サブエージェント開発のための開発ハーネスを、次の 4 層で作る。<br>・エージェント定義<br>・スキル<br>・フック<br>・ハーネス CLI（`tools/harness`、Go・stdlib のみ） | ユーザーの指示による。決定的な処理（PLAN.md の更新、依頼文の生成、レポートの検証、スコープ検査、品質ゲート）をコードに寄せ、規則はフックと権限で強制する。設計は CLAUDE.md §16 |
| D-018 | 2026-12-23 | モデルはエージェント定義の frontmatter でフル ID にピン留めし、呼び出し時の `model` は permissions（`Agent(model:…)` の deny）で禁止する | 公式ドキュメントを確認した結果（2026-12-23）による。<br>・エイリアス `opus` / `sonnet` は 5.6 系に解決されうる<br>・呼び出し時の `model` は frontmatter を上書きする<br>これで「Opus 5.5 / Sonnet 5.5 / Haiku 5.5」を確実に守る。ID の有効性は PH-01 で確認する |
| D-019 | 2026-12-23 | PLAN.md の保護は permissions ではなく PreToolUse フック（`agent_id` / `agent_type` で判定）で行う | permissions はオーケストレータにも効いてしまうため。サブエージェントの呼び出しにはフック入力で役割の情報が付く |
| D-020 | 2026-12-23 | フックは Go（`harness hook <event>`）で実装し、fail-open にする | jq などの外部コマンドに依存しないため。ハーネス自体の不具合で開発が止まるのを避けるため |
| D-021 | 2026-12-23 | 実行記録は `.harness/`（gitignore）に置き、永続的な判断は決定ログに書く | 記録でリポジトリが肥大化するのを避けつつ、セッションをまたいだ引き継ぎ（handoff）を可能にする |
| D-022 | 2026-12-23 | フル ID（`claude-opus-5-5` / `claude-sonnet-5-5` / `claude-haiku-5-5`）でのピン留めは有効。代替方法は不要 | PH-01 のスモークテストで、5 種すべてがシステムプロンプト上で意図どおりのモデルとして動くことを確認した（R-11 の確認項目を消化） |
| D-023 | 2026-12-23 | harness の `plan` の解釈規則を次のとおり定める。<br>・`deps:` の `Mn` は、最後のマイルストーンが Mn 以下のフェーズの全タスクが完了したら満たされたとみなす<br>・`[-]`（取りやめ）のタスクは進捗サマリの総数から除き、依存元からは満たされたものとして扱う<br>・完了日は行末の備考の先頭（`（YYYY-MM-DD 完了。…）`）に置く | PH-03 の実装とレビューで確認した。CLAUDE.md §13 に規定がなかったため明文化する |
| D-024 | 2026-12-23 | pydantic の参照版を v2.14.4（`1642a81`、pydantic-core 2.50.5）に固定する。pydantic-core は pydantic リポジトリ内のサブツリーで、`.ref/pydantic-core` はそこへの symlink とする | FastAPI 0.168.4 の `uv.lock` が固定している版に合わせた（P0-08） |
| D-025 | 2026-12-23 | `schema/` は pydantic の Python モード（`validate_python(value, from_attributes=True)`、lax）の意味論と文言を再現する。モデルの型エラーは常に `model_attributes_type` とする | FastAPI が実際にそう呼んでいるため。JSON 用の文言を使うと 422 が一致しない |
| D-026 | 2026-12-23 | 全モデルについて validation 用と serialization 用の 2 つのスキーマを生成し、pydantic と同じ名前割り当て（候補を順に試し、スキーマ等価で `-Input` / `-Output` を決める）に従う（Q-07 への回答案） | 差が出る条件を個別に判定する仕組みを作るより、pydantic の挙動をそのまま再現するほうが確実 |
| D-027 | 2026-12-23 | **【暫定・ユーザー確認待ち】** 互換方針の 4 点を、P0-08 の推奨案で暫定採用する。<br>・D1: Go の固定長整数と float32 の範囲外は、型の上限・下限を ctx にした `less_than_equal` / `greater_than_equal` で報告し、JSON Schema に暗黙の上限・下限は出さない<br>・D2: `enum:"a,b"` タグは Literal 相当（`literal_error`、インライン `enum`）、列挙インタフェースを実装した名前付き型は Enum 相当（`enum` エラー、`$defs` + `$ref`）<br>・D3: JSON body の `NaN` / `Infinity` / `-Infinity` は再現せず `json_invalid` にする（`1e400` は ±Inf として受理）。`docs/compat.md` に記録する<br>・D4: `pattern` の `\d` `\w` `\s` はコンパイル時に Unicode クラスへ置き換える（ctx と OpenAPI には元の文字列を出す） | 詳細は `docs/reference/pydantic.md` と P0-08 の報告。P1-03 / P1-05 / P1-07 の着手前にユーザーへ確認する |
| D-028 | 2026-12-23 | P0-05 で公開 API を `docs/design/api.md` のとおり確定する（ハンドラ `func(ctx, In) (Out, error)`、タグ仕様、DI 規則、レスポンス、例外、オプション型）。CLAUDE.md §5 の変更点 C-1〜C-14 は api.md §11 を正とする | スタブ実装と examples 6 本のコンパイルで検証済み。C-1・C-2・C-3・C-13 はユーザーが推奨案を承認（2026-12-23）。残りは api.md の案どおり |
| D-029 | 2026-12-23 | 複数レベルのオプションは封印インタフェースと合成インタフェース（`Option` / `GroupOption` / `DocOption`）で表す | 誤ったレベルへの指定がコンパイルエラーになることを確認した（C-4〜C-6） |
| D-030 | 2026-12-23 | プロバイダ登録は `Provide`（T, error）/ `ProvideWithCleanup`（T, Cleanup, error）/ `ProvideValue` / `ProvideSecurity`、override は `Override` / `OverrideWithCleanup` / `OverrideValue` / `ClearOverride` とする。セキュリティスキームは `SecurityScheme[T]` を実装して `ProvideSecurity` で登録する | Go では戻り値が 2 値の関数と 3 値の関数を 1 つの登録関数で型推論できないため。ユーザー承認済み（C-1、C-2） |
| D-031 | 2026-12-23 | `Cleanup` は nil で現在のエラーを保ち、非 nil で置き換える。握りつぶしは提供しない。`docs/compat.md` に「yield 依存で例外を握りつぶした場合のログの違い」を記録する | FastAPI でも握りつぶすと 500 になる。ユーザー承認済み（C-3） |
| D-032 | 2026-12-23 | 統一ハンドラは成立する。共通の `name` タグは設けず、`Out` の最上位ポインタは REST では `T` として文書化する。`Responder` は `WriteResponse(w, r) error`、`Request` は `*http.Request` を埋め込む | Q-04 を閉じる（C-12〜C-14）。ユーザー承認済み（C-13） |
| D-033 | 2026-12-23 | `CLAUDE.md` をスタブ方式で分割する。番号付きの見出しをすべて残し、移動した節は要点と移動先へのリンクにする。移動先も元の節番号を使い、本文は逐語で移す。`CLAUDE.md` の上限は 300 行とする | サブエージェントが毎回全文を読むコストを下げつつ、既存の「CLAUDE.md §N」参照を壊さないため。PH-09 で 1,018 行 → 296 行。欠落がないことは行単位・ブロック単位で機械的に確認した（本書 §4.4）。Q-08 を閉じ、R-12 に対応する |
| D-034 | 2026-12-23 | 文書の入口を `docs/README.md` とし、`@` インポートは使わない。読む順序は「CLAUDE.md（自動）→ 依頼文の参照 → `docs/README.md` §1 → 該当ファイルの該当節」とする | `@` は全文を毎回読み込むので分割の意味がなくなる。作業の種類ごとの必読の表は `docs/README.md` §1 だけに置き、食い違いを防ぐ |
| D-035 | 2026-12-23 | 移動先を次のとおりとする。§1 の全文・§4・§6・§7 → `docs/design/architecture.md`、§5 → `docs/design/api.md` 付録 A、§8 → `docs/design/graphql.md`、§9 → `docs/design/grpc.md`、§2 の後半 → `docs/README.md` §2、冒頭の体制の要約・§11 の後半・§15.2〜§15.4 → `docs/harness/orchestration.md`、§16（§16.6 以外）→ `docs/harness/design.md` | 読む人と時期で分けた（設計・実装は design/、オーケストレータとハーネスは harness/）。§16.6・§15.1・§3・§10・§12〜§14 は全員が毎回必要なので残した。PLAN.md の PH-09 にあった案（§15〜§16 → `docs/harness/README.md`）からは、運用ガイド（PH-12）と分けるために変えた |
| D-036 | 2026-12-23 | PLAN.md を索引と `docs/plan/`（`tasks-<Phase>.md`、`decisions.md`、`risks.md`）に分ける構造と、harness・フック・scope の要件を本書 §5 のとおりとする。`docs/plan/**` は `PLAN.md` と同じくオーケストレータだけが編集し、fa-docwriter の許可からも除く。決定ログは追記専用とし、暫定の決定の確定・撤回は新しい ID で記録する。物理的な分割は PH-13 で harness が対応してから行う | 普段の作業に要るのは索引と担当タスクだけで、ID からファイルが決まるフェーズ単位の分割がもっとも単純。harness の単一ファイル形式との両対応で、移行を 1 コミットで安全に行える |
| D-037 | 2026-12-23 | `internal/multipart` と compat の対象とする python-multipart の版を 0.0.37（`compat/python/uv.lock` の固定版）とする | 挙動は版によって変わる（0.0.20 / 0.0.27 / 0.0.36 とはコーパスの 100 件超で差が出る）。golden は実物の Starlette + python-multipart から生成している（P1-12） |
| D-038 | 2026-12-23 | SubagentStop ゲートの検査対象は、そのエージェントがレポートの `files_changed` に書いたファイルに限る（ツリー全体の差分は見ない）。手動の `scope check` は従来どおり全体を検査する | 共有ツリーで並列に動く他のエージェントの変更を誤検出して差し戻す問題が実運用で発生したため（PH-05）。自己申告に依存するので、全体検査とレビュー工程で補う |
| D-039 | 2026-12-23 | サブエージェントは `.claude/settings.json`・`.claude/settings.local.json`・`.claude/agents/**`・`.claude/skills/**`・`.claude/workflows/**`・`.git/**` を編集できない（PreToolUse ガードと SubagentStop のスコープ検査で拒否）。`.claude/worktrees/**` は対象外。これらの編集が必要なタスクはオーケストレータ（`main`）が行う | フックの配線とエージェント定義の改変は、ガード自身の無効化につながるため（PH-05 のレビューで指摘）。ガードは「協調的なエージェントの事故」を防ぐ層であり、敵対的回避は permissions.deny・スコープ検査・レビューとの三層で補う |
| D-040 | 2026-12-23 | permessage-deflate の window bits は、`server_max_window_bits=N`（N<15）を「文脈なしで 2^N バイト以下のメッセージだけ圧縮し、それ以外は非圧縮」で守り、`client_max_window_bits` は受け入れて応答に含めない。不正・未知のパラメータはそのオファーを拒否して次を試す | stdlib の `compress/flate` は窓サイズを指定できない。RFC 7692 §7.1.2 の範囲内で安全（P9-02） |
| D-041 | 2026-12-23 | `openapi.Schema` の任意文字列（title、description、pattern、format ほか）は `*string`（nil=省略、空文字=`""` を出力）。それ以外のモデルは `string`（空=省略）。生成器（P4-02）は raw の `*Map[any]` で組み立てて `DocumentFromMap` を使うことを基本とする | FastAPI は `Field(description="")` で `components.schemas` に空文字を出す一方、ルート単位の空 summary/description は落とす（P4-01 で実測） |
| D-042 | 2026-12-23 | compat の Python 側 Starlette は、参照 commit（`a82d635`）に合わせる。現状の `compat/python/uv.lock` は 1.10.0 の wheel で、重複 `Content-Disposition` の検査が無い | `internal/multipart` の golden は参照 commit のソースから生成しているため。揃える作業は P2-15（チュートリアル互換テスト）の準備で行う |

---

## 4. Open Questions / Risks

### Open Questions
| ID | 質問 | 決める時期 | 現時点の方針 |
|---|---|---|---|
| Q-01 | `server` ヘッダの既定値（`uvicorn` にするか、`fastapi-go` にするか） | P8-05 | パリティより正確さを重視して `fastapi-go` に傾いている。`--no-server-header` で消せるようにする |
| Q-02 | FastAPI の「キャッシュ済みの依存のパラメータエラーを重複して報告する」挙動を再現するか | P3-03 | 422 の detail 配列が観測可能なので、再現する方向で検討する |
| Q-03 | 依存の並列解決をデフォルトで有効にするか | P3-09 | まずオプトインで実装し、ベンチマークで決める |
| Q-04 | 統一ハンドラでタグが 3 種類（`path` / `pb` / `arg`）並ぶ記述性の問題 | P0-05 | 共通タグ（`name`）で名前を共有する案を検討する（D-032 で解決: 共通タグは設けない） |
| Q-05 | 性能目標の具体値（スループットの倍率、allocs/op） | P13-01 | 代表シナリオで FastAPI + uvicorn の 10 倍以上、hello world で 10 allocs/op 以下 |
| Q-06 | `include_router` の live inclusion をどこまで再現するか（Build 後のルート追加） | P2-11 | atomic 差し替えで対応する。コストが大きければ「Build 前のみ」に縮める |
| Q-07 | Pydantic の `-Input` / `-Output` 分離の判定を Go でどう再現するか（computed fields がない） | P1-07 | `omitempty` やシリアライザのカスタマイズが validation モードと serialization モードで差を生む場合だけ分離する（D-026 で回答案を記録。P1-07 で確定） |
| Q-08 | （解決済み: D-033。2026-12-23 にユーザーが指示）CLAUDE.md を分割してスリムにするか（サブエージェントが毎回全文を読み込むコスト） | PH-09（P0-05 の後） | 分割する方向。**ユーザーの承認を得てから**実施する |
| Q-09 | 保存済みワークフローで fa-* エージェントとピン留めモデルを使えるか | PH-08 | 使えなければスキル（`/task`、`/batch`）だけで運用する |
| Q-10 | SubagentStop で差し戻したとき、連続差し戻しの上限やタイムアウトをどう扱うか | PH-05 / PH-11 | JSON の `decision: "block"` を使う。上限に達したらオーケストレータに委ね、パイロットで調整する |

### Risks
| ID | リスク | 影響 | 対策 |
|---|---|---|---|
| R-01 | Pydantic のエラー文言と JSON Schema を完全に一致させる作業量が大きい | M1・M2 の遅延 | P0-08 でメッセージ表を一元化し、compat の golden で自動検証する |
| R-02 | 反射によるオーバーヘッド | 性能目標を達成できない | コンパイル済みのプランを使い、ホットパスのベンチマークを常に監視する。必要ならコード生成をオプションで追加する |
| R-03 | grpc-go の `ServeHTTP` は性能が低い | gRPC の性能 | 専用ポートモードを用意する（P11-02） |
| R-04 | 自前の WebSocket 実装の品質 | 相互運用性の問題 | Autobahn、fuzz テスト、主要なクライアントでの結合テストで担保する |
| R-05 | スコープが巨大 | 未完成のまま終わる | マイルストーン順に進め、GraphQL と gRPC は M3 の後にする。各 M で動くものを維持する |
| R-06 | 参照実装の更新（FastAPI のリリースは頻繁） | 追従コスト | commit を固定し、更新は決定ログに記録して計画的に行う |
| R-07 | サブエージェントに渡す情報が不足する。報告を鵜呑みにしてしまう | 手戻り、品質の低下 | CLAUDE.md §15 の依頼テンプレートで情報を渡す。レビューは別インスタンスで行う。オーケストレータ自身が `make test lint` を実行して検証する |
| R-08 | Haiku が書いたドキュメントの技術的な不正確さ | 利用者の誤解 | API の挙動に触れる文書は Sonnet の review を必須にする。事実関係（シグネチャ、既定値）はオーケストレータが依頼文で与える |
| R-09 | 並列実装エージェント同士の編集の競合 | マージのコスト | 並列で実装するときは `isolation: "worktree"` を使い、依存しないパッケージ単位で分割する。マージはオーケストレータが行う |
| R-10 | ハーネス（フック）の不具合で開発が止まる、あるいは誤って通してしまう | 作業停止、または規則違反の見逃し | フックは fail-open にして警告を出す。判定ロジックはテーブルテストで担保する。PH-11 のパイロットで実地検証する |
| R-11 | モデル ID の無効化、エイリアスの解決先の変更 | 意図しないモデルで実行される | フル ID でピン留めし、呼び出し時の指定は deny する。PH-01 のスモークテストで実際のモデルを確認する。変更があれば決定ログに記録する |
| R-12 | CLAUDE.md が長大（800 行超）で、サブエージェントのたびにコンテキストを消費する | コストの増加、指示が埋もれる | PH-09 で分割した（D-033。1,018 行 → 296 行） |
