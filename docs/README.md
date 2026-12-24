# ドキュメント索引

FastAPI Go のドキュメントの入口である。**いつ・何を読むか**を示す。構造の設計と保守の規則は [`design/doc-structure.md`](design/doc-structure.md) にある。

- リポジトリ直下の `CLAUDE.md` は全エージェントが毎回自動で読む。常に必要な規則だけを置き、詳細は本索引から**必要なときに該当ファイルの該当節だけ**を読む。
- 依頼文の「参照」に挙がった節が最優先。足りないときに §1 の表で探す。
- 調査ノート（`reference/`）は要約である。挙動の細部は必ず `.ref/` の原典（ソースとテスト）で確かめる（`CLAUDE.md` §2）。
- 元 `CLAUDE.md` の節を移した文書は、元の節番号をそのまま使う。「CLAUDE.md §N」という参照は §3 の表で移動先を引ける。

## 1. 作業の種類 → 読むもの

「必読」は着手前に読む。「必要に応じて」は判断に迷ったとき・該当する機能を扱うときに読む。パスは `docs/` からの相対。

### 1.1 役割ごとの最小セット

| 役割 | 必読 | 必要に応じて |
|---|---|---|
| すべて | `CLAUDE.md`（自動）、依頼文と、その「参照」に挙がった節 | 本索引 |
| design（Opus） | 依頼文の参照箇所、[`design/api.md`](design/api.md)（公開 API の正）、対象機能の `reference/*.md` の節と `.ref/` の原典 | [`design/architecture.md`](design/architecture.md)、[`compat.md`](compat.md) |
| impl（Sonnet） | 依頼文の参照箇所、§1.2 の対象機能の行 | `design/api.md` の該当節、`design/architecture.md` §4.3・§7 |
| test（Sonnet） | 依頼文の参照箇所、`CLAUDE.md` §10、[`compat.md`](compat.md)、`compat/` の golden | §1.2 の対象機能の行 |
| review（Sonnet） | 依頼文の DoD と参照箇所、`CLAUDE.md` §3・§10・§12 | §1.2 の対象機能の行（参照実装との照合に使う） |
| docs（Haiku） | 依頼文に書かれた事実（シグネチャ・既定値・挙動） | [`compat.md`](compat.md)、`design/api.md`（事実の確認だけに使う） |
| オーケストレータ | `PLAN.md`、[`harness/orchestration.md`](harness/orchestration.md) | [`harness/design.md`](harness/design.md) §16.4・§16.5、`design/doc-structure.md` |

### 1.2 対象機能ごとの資料

| 対象（主なタスク） | 必読 | 必要に応じて |
|---|---|---|
| 公開 API の設計・変更 | `design/api.md`（本文と付録 A）、`CLAUDE.md` §3・§14 | `design/architecture.md` §6 |
| パッケージ構成・ファイルの置き場所（全タスク） | `design/layout.md` §3.2・§3.6 | `design/layout.md` §2.4・§4（公開 API や層間の受け渡しを足すとき） |
| `internal/reflectx`（タグ解析・名前変換。P1-01、P1-02） | `design/api.md` §3・§4、`reference/fastapi-core.md` §3・§4 | `reference/fastapi-openapi-security-starlette.md` §A（`get_openapi_path` の operationId） |
| `schema/`: 型変換・検証・エラー文言（P1-03〜P1-06） | `reference/pydantic.md` §0.3（タスク別の参照先）・§1〜§3、`design/api.md` §2.2・§4 | `reference/pydantic.md` §5（未確定事項） |
| `schema/`: JSON Schema と命名（P1-07、P1-14） | `reference/pydantic.md` §4、`design/api.md` §4 | `design/schema-naming.md`（P1-14 で作成） |
| `internal/routing`・URL（P1） | `reference/fastapi-openapi-security-starlette.md` §D（routing.py） | `design/architecture.md` §4.3 |
| `internal/multipart`・form・file（P1、P5） | `reference/fastapi-openapi-security-starlette.md` §D（formparsers.py、datastructures.py）、`reference/fastapi-core.md` §6 | `reference/fastapi-core.md` §2（form_limits のマージ） |
| `internal/jsonx`・encoder | `reference/fastapi-core.md` §8、`reference/pydantic.md` 付録 A | `CLAUDE.md` §12（`encoding/json/v2` を使わない） |
| `internal/wsproto`・WebSocket（P1、P9） | `reference/uvicorn.md` §4、`reference/fastapi-openapi-security-starlette.md` §D（websockets.py） | `design/api.md` §9 |
| App・Router・パラメータ・レスポンス・例外（P2） | `reference/fastapi-core.md` §1〜§4・§6・§7・§10、`design/api.md` §3・§4・§6〜§8、`design/architecture.md` §4.3 | `reference/fastapi-openapi-security-starlette.md` §D |
| 依存性注入（P3） | `reference/fastapi-core.md` §5、`design/api.md` §5 | `design/architecture.md` §7（並列解決） |
| OpenAPI・ドキュメント UI（P4） | `reference/fastapi-openapi-security-starlette.md` §A・§B、`CLAUDE.md` §10 | `design/api.md` §2.6 |
| ストリーミング・JSONL・SSE・body limit（P5） | `reference/fastapi-core.md` §2・§6、`design/api.md` §6 | `design/architecture.md` §7 |
| セキュリティ（P6） | `reference/fastapi-openapi-security-starlette.md` §C、`design/api.md` §2.3・§5.4 | |
| ミドルウェア・静的ファイル・テンプレート・lifespan（P7） | `reference/fastapi-openapi-security-starlette.md` §D（Middleware、staticfiles.py、templating.py）、`reference/fastapi-core.md` §10、`design/architecture.md` §4.3、`design/api.md` §9 | |
| uvicorn（P8） | `reference/uvicorn.md`、`design/api.md` §2.5・§10、全 CLI オプションの対応表は `compat.md` §4.26b | `design/api.md` 付録 A.7、`conformance.md`（h2spec・負荷）、`design/cli.md`（`fastapi-go dev`/`run`）。利用者向けの解説は公開サイトの `site/docs/en/deployment/`（P8-13・P14-13） |
| GraphQL（P10）/ gRPC（P11） | [`design/graphql.md`](design/graphql.md) / [`design/grpc.md`](design/grpc.md)、`design/api.md` §1.5 | `design/architecture.md` §7 |
| telemetry・CLI（P12） | `reference/fastapi-core.md` §9、`reference/fastapi-openapi-security-starlette.md` §E | `design/api.md` §2.6 |
| 互換テスト・golden・ベンチマーク（P13 ほか） | `CLAUDE.md` §10、`compat.md`、`compat/` | `benchmarks.md`（P1-13 で作成） |
| ハーネス（PH） | [`harness/design.md`](harness/design.md)、`design/doc-structure.md` §5（PLAN の分割） | `harness/orchestration.md` |
| 公開ドキュメント（P14） | [`design/public-docs.md`](design/public-docs.md)（サイトの構成、取り込み、`docscheck`、執筆規約、付録 A のページ設計書） | [`design/contributing-docs.md`](design/contributing-docs.md)（`contributing/` の章、内部文書の公開範囲、ルートの公開ファイルと GitHub のテンプレート） |

## 2. 参照実装と調査ノート

元 `CLAUDE.md` §2 の後半（参照ソースの置き場所と調査ノートの一覧）の全文である。前半（参照実装の表と、実装の正は参照実装のソースとテストとする規則）は `CLAUDE.md` §2 に残している。版や commit を変えるときは `CLAUDE.md` §2 の表を直す（`CLAUDE.md` §14）。なお、下の clone の手順は P0-02 より前のもので、現在は `make ref` で取得する（pydantic を含む）。

参照ソースの置き場所と、事前に読む資料は次のとおり。

- **参照ソース**は `.ref/` に clone する（gitignore 済み）。取得は `make ref` で行う（P0-02 で作成予定）。それまでは次を実行する。
  ```sh
  git clone https://github.com/fastapi/fastapi.git .ref/fastapi   && git -C .ref/fastapi checkout 7cc661e
  git clone https://github.com/Kludex/starlette.git .ref/starlette && git -C .ref/starlette checkout a82d635
  git clone https://github.com/Kludex/uvicorn.git .ref/uvicorn   && git -C .ref/uvicorn checkout 2a9369d
  ```
- **調査ノート**（ソースを精読して作成した詳細仕様）。実装前に必ず該当箇所を読むこと。
  - `docs/reference/fastapi-core.md` — 次の項目を扱う。
    - DI アルゴリズム
    - パラメータ分類
    - リクエスト処理パイプライン
    - SSE / JSONL
    - body limit
    - telemetry
    - include_router のマージ規則
  - `docs/reference/fastapi-openapi-security-starlette.md` — 次の項目を扱う。
    - OpenAPI 生成規則
    - Security クラス
    - Starlette の各モジュール
  - `docs/reference/uvicorn.md` — 次の項目を扱う。
    - 全設定項目
    - ライフサイクル
    - HTTP/1.1・HTTP/2・WebSocket の挙動
    - supervisor
    - ログ形式
- 調査ノートは便宜的な要約である。**挙動の細部を実装する際は必ず `.ref/` の原典で再確認する。**
- FastAPI の現行版は古い知識と大きく異なる。差分は `docs/reference/fastapi-core.md` §0 を参照。主な違いは次のとおり。
  - lazy な include_router
  - `Depends(scope=..., max_concurrency=...)`
  - `max_body_size` / `form_limits`
  - `strict_content_type`
  - JSONL / SSE ストリーミング
  - OpenTelemetry の内蔵
  - `app.frontend()`

## 3. 文書の一覧と、元 CLAUDE.md の節の移動先

| 文書 | 内容 | 元 `CLAUDE.md` の節 |
|---|---|---|
| `../CLAUDE.md` | 目的の要約、参照実装の表、設計原則、互換性ポリシー、開発ワークフロー（コマンド）、コーディング規約と依存ポリシー、PLAN.md の運用ルール、注意事項、体制とモデルの割り当て、報告契約 | §1（要約）、§2（前半）、§3、§10、§11（前半）、§12〜§14、§15.1、§16.6 と、全節の見出しと要点 |
| [`design/architecture.md`](design/architecture.md) | 目的の全文、レイヤ対応、ディレクトリ構成、リクエストの流れ、Python → Go 対応表、goroutine の活用方針 | §1、§4、§6、§7 |
| [`design/api.md`](design/api.md) | 公開 API の確定版（P0-05）。付録 A は元 §5 の本文 | §5（付録 A.1〜A.7 = §5.1〜§5.7） |
| [`design/graphql.md`](design/graphql.md) | GraphQL の初期設計（P10-01 で確定） | §8 |
| [`design/grpc.md`](design/grpc.md) | gRPC の初期設計（P11-01 で確定） | §9 |
| [`design/cli.md`](design/cli.md) | CLI `fastapi-go`（dev・run・openapi・proto・sdl・vet・new）、エクスポートの仕組み、fastapi-cli との対応表（P12-02） | |
| [`harness/orchestration.md`](harness/orchestration.md) | 体制の要約、1 タスクの進め方、運用の規則、標準パイプライン、依頼テンプレート | 冒頭（体制の要約）、§11（後半）、§15.2〜§15.4 |
| [`harness/design.md`](harness/design.md) | 開発ハーネスの原則、構成、エージェント定義、パイプライン、CLI、フック、スキル、権限、記録、品質 | §16.1〜§16.5、§16.7〜§16.11 |
| 本書（`README.md`） | 索引、参照実装と調査ノートの一覧 | §2（後半） |
| [`design/doc-structure.md`](design/doc-structure.md) | 文書構造の設計、保守の規則、PLAN.md の分割仕様（PH-13） | — |
| [`design/layout.md`](design/layout.md) | リポジトリ構成とルートパッケージの分割（ルートはファサード、実装は `core/`、エンジン部分は `internal/`）、依存の層、移行の段階（P2-18 の改訂版） | — |
| [`design/README.md`](design/README.md) | 設計文書の目次 | — |
| [`design/public-docs.md`](design/public-docs.md) | 公開ドキュメントサイトの設計（構成と nav、多言語、ビルドと公開、コードと出力の取り込み、`docscheck`、執筆規約、付録 A のページ設計書）（P14-01） | — |
| [`design/contributing-docs.md`](design/contributing-docs.md) | コントリビューター向け文書の設計（`contributing/` の各ページの目次と事実の出典、内部文書の公開範囲、内部 ID を書かない規則、README・CONTRIBUTING・CODE_OF_CONDUCT・SECURITY・CHANGELOG・テンプレートの草案）（P14-19） | — |
| [`compat.md`](compat.md) | 公式ドキュメントの互換マトリクスと、意図的な非互換の一覧 | — |
| `reference/*.md` | 参照実装の調査ノート（§2 を参照） | — |
| `harness/README.md` | ハーネスの運用ガイド | —（PH-12 で作成予定） |
| `benchmarks.md` | 性能の計測結果と再現手順 | —（P1-13、P13-01 で作成予定） |
| `conformance.md` | サーバの適合性と負荷テストの結果（h2spec・slowloris・負荷下の graceful shutdown）と再現手順。公開サイトの `deployment/https.md`・`limits-and-timeouts.md`・`graceful-shutdown.md` が要約を載せる | —（P8-12） |
| `release.md` | リリース手順（モジュールとタグの対応、タグの順序＝ルート → `cmd/fastapi-go-vet`、`replace` を外す手順、公開後の `go install` の確認、失敗したとき）。`CHANGELOG.md` は利用者向けの変更履歴 | —（P13-14） |
| `plan/` | PLAN.md のフェーズ別タスク、決定ログ、リスク | —（作成済み（PH-13）。`design/doc-structure.md` §5） |
