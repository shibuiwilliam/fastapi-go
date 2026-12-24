# 設計ドキュメント

このディレクトリには、API とアーキテクチャの設計を置く。設計の原則は `CLAUDE.md` §3 に、各論はこのディレクトリの文書に、設計判断の履歴は `PLAN.md` の決定ログ（D-xxx）にある。ドキュメント全体の索引（作業の種類ごとに読むもの）は [`../README.md`](../README.md) にある。
設計を変更したときは、本ファイルと `PLAN.md` の決定ログを同時に更新する（`CLAUDE.md` 冒頭）。

元 `CLAUDE.md` の §1・§4〜§9 は PH-09（2026-12-23）でこのディレクトリへ逐語で移した。移動先の文書は元の節番号をそのまま使うので、「CLAUDE.md §4.3」という参照は `architecture.md` §4.3 で引ける。移動の規則と対応表は [`doc-structure.md`](doc-structure.md) §4 にある。

## 作成済みの文書

| ファイル | 内容 | 作成したタスク | 状態 |
|---|---|---|---|
| `api.md` | 公開 API（ルート、入力 struct のタグ、DI、レスポンス、エラー、オプション型）の確定版。スタブ実装と `examples/` 6 本のコンパイルで検証した結果と、初期案からの変更点（C-1〜C-14）を含む。付録 A は元 `CLAUDE.md` §5 の本文 | P0-05（付録 A は PH-09） | 確定（D-028〜D-032） |
| `architecture.md` | 元 `CLAUDE.md` §1（目的の全文）、§4（レイヤ対応、ディレクトリ構成、リクエストの流れ）、§6（Python → Go 対応表）、§7（goroutine の活用方針） | PH-09 | 移動済み（内容は初期設計のまま） |
| `graphql.md` | GraphQL の設計（§8 の下に細目 §8.0〜§8.11）。公開 API（スキーマ、`Query` / `Mutation` / `Subscription`、`Field` / `Method`、型の登録、`Mount`、DataLoader、オプション）、Go 型 → GraphQL 型の対応表、実行モデル（並列実行とスケジューラ、null 伝播、エラーの順序とマスク、DataLoader の静止での発行、制限、introspection）、DI と検証の統合（core の橋 `ExtInputs` / `ExtSession`、BAD_USER_INPUT の写像）、トランスポート（GraphQL over HTTP、multipart、graphql-transport-ws、graphql-sse、GraphiQL）、パッケージ構成、gqlparser 採用の ADR、互換性、タスク分割の修正案。付録 B は元 `CLAUDE.md` §8 の本文 | PH-09（確定は P10-01） | 設計確定（P10-01。公開 API の判断 G-1〜G-5 は要確認。D-007 の更新と D-091〜D-095 は案） |
| `grpc.md` | gRPC（`grpcx/`）の設計。依存と版（grpc-go v1.84.1）、同一ポートは net/http 上の自前トランスポート・専用ポートは grpc-go ネイティブ、DI は GraphQL と同じ core の橋（`ExtInputs` / `ExtSession`）に gRPC 向けの拡張（ミドルウェアより前の振り分け `ExtProtocol` ほか）を足して共有、公開 API（`grpcx.Of`、標準モード、コードファーストの 4 種類のメソッド）、`In` の規則、Go 型 → protobuf の対応表、コーデック、実行モデル、status への写像表、reflection・health・`.proto`、interceptor・telemetry、統一ハンドラ、ファイルの配置、タスクの修正案、gRPC-Web / Connect の評価。付録 A は元 `CLAUDE.md` §9 の本文 | PH-09（設計は P11-01） | 設計（P11-01。D-008 の更新は案。公開 API と依存の判断 RPC-1〜RPC-5 は要確認） |
| `doc-structure.md` | 文書構造の設計（各文書の役割と読むタイミング、`CLAUDE.md` に残すものと移すもの、保守の規則）と、PLAN.md の分割仕様（PH-13） | PH-09 | 確定（§5 は PH-13 で実装） |
| `layout.md` | リポジトリのディレクトリ構成とルートパッケージの分割。ルートは公開 API のファサード（`doc.go` と、`tools/facadegen` が公開 API の一覧から生成する型エイリアス・関数ラッパの 4 ファイル）にする。ルートが再公開する型と関数は公開の実装パッケージ `core`・`core/datastructures`・`core/responses`・`core/exceptions`・`core/di` に置き（互換性は保証しない。利用者はルートだけを import する）、エンジン部分は `internal/`（`conninfo`、`params`、`depgraph`、任意で `dispatch`）に置く。現状の実測（ファイルの責務、ファイル間の参照、公開シグネチャの循環）、依存の層、godoc の見え方とその質の規則、層間の受け渡し（`export.go` と `//fastapi:internal`）、`facadegen` の検査、新しいコードの置き場所、移行の段階（S0〜S6）と実行タスク案（P2-19〜P2-26）、決定ログ案（D-059〜D-062）、CLAUDE.md・architecture.md・api.md・README・`.golangci.yml`・Makefile の差分案を含む | P2-18 | 改訂版（L-1〜L-4 は 2026-12-23 にユーザーが決定。L-5 は要確認） |
| `union.md` | ユニオン型（`int \| str`、`Union[A, B]`、判別 union）の表現（`schema.Union2`〜`Union8`）、`KindUnion` の型モデル、smart / left_to_right / 判別 union のデコード（exactness、エラーのラベル）、直列化、JSON Schema（`anyOf` / `oneOf` + `discriminator`）、実装タスクの分割案。pydantic 2.14.4 / FastAPI 0.168.4 の実測を付録に含む | P1-16 | 設計（公開 API の判断 U-1〜U-3 は要確認） |
| `schema-naming.md` | Go の型（名前付き型、generics、無名 struct、埋め込み struct）から JSON Schema の `$defs` / OpenAPI の `components.schemas` の定義名と title への写像規則。定義になる型、`schema.Namer` の 3 つの素、型引数の Python 風の表示、埋め込みの平坦化と設定の継承、名前の明示指定をしない理由、衝突の解決順序（pydantic の候補と remapping）、決定性の保証、pydantic との意図的な差、既存実装との差分（F1〜F7）、確認テスト、pydantic 2.14.4 の実測 | P1-14 | 確定案（差分 F1〜F4・F7 は実装待ち、F5 は要確認） |
| `telemetry.md` | OpenTelemetry 統合（`telemetry/`）の設計。コアの計装フック（`Instrumentation` / `RequestObserver` / `TelemetryData`、呼び出し点、無効時の確保ゼロ）、サーバスパン・operation スパン・メトリクス・ログ・`exclude`・`GetTelemetryData`・自動設定（OTLP/HTTP）、FastAPI との対応表と差 | P12-01 | 実装済み（D-092） |
| `contributing-docs.md` | コントリビューター向け文書の設計（公開サイトの `contributing/` の 28 ページの目次と事実の出典、ルート直下の公開ファイル（README は手書き + `docsmacro readme`）、GitHub の Issue・PR テンプレート、検査 C18〜C20 の定義、決定案 D-115〜D-119、確認待ちの OQ-1〜OQ-8）。`public-docs.md` §7 と付録 A.10 を詳細化する | P14-19 | 設計（OQ-1〜OQ-8 は要確認） |
| `api-review.md` | v0.1.0 に向けた公開 API の総点検。全公開パッケージの計測（識別子の数、godoc の欠落、頭字語、内部の型の漏れ）、命名と形の規則 R-1〜R-12、観点別の所見（命名、FastAPI との対応、オプション、エラー型、context、ファサードの線引き、不安定 API、拡張パッケージ、godoc、CLI と vet）、破壊的変更の候補（必須 A1〜A3、推奨 B1〜B9、v0.2 以降 C1〜C10、やらない D1〜D17）、互換性方針の案（v0.x の版、安定・実験トラック、`Deprecated:` の運用）、実装タスク案（P13-10〜P13-14）、決定ログ案 | P13-07 | 案（AR-1〜AR-3 は要確認） |

## 予定している文書

現在、予定している文書は無い。新しく予定するときは、ファイル・内容・作成するタスク・状態の表をここに置く。

## 関連する文書（設計以外）

| ファイル | 内容 | 状態 |
|---|---|---|
| `../README.md` | ドキュメント索引（作業の種類 → 読むもの）、参照実装と調査ノートの一覧、元 `CLAUDE.md` の節の移動先 | 作成済み |
| `../reference/fastapi-core.md` | FastAPI のコア（DI、パラメータ分類、リクエスト処理、SSE / JSONL、body limit、telemetry、include_router）の調査ノート | 作成済み |
| `../reference/fastapi-openapi-security-starlette.md` | OpenAPI 生成規則、Security クラス、Starlette の各モジュールの調査ノート | 作成済み |
| `../reference/uvicorn.md` | uvicorn の設定項目、ライフサイクル、HTTP / WebSocket の挙動、supervisor、ログ形式の調査ノート | 作成済み |
| `../reference/pydantic.md` | pydantic / pydantic-core のエラー型と文言、lax モードの型変換、JSON Schema の生成規則の調査ノート | 作成済み |
| `../compat.md` | 公式ドキュメントの互換マトリクスと意図的な非互換の一覧 | 作成済み |
| `../harness/orchestration.md` | サブエージェントによる開発の運用（元 `CLAUDE.md` の冒頭の体制の要約、§11 の後半、§15.2〜§15.4） | 作成済み |
| `../harness/design.md` | 開発ハーネスの設計（元 `CLAUDE.md` §16。§16.6 は `CLAUDE.md` に残した） | 作成済み |
| `../harness/README.md` | 開発ハーネスの運用ガイド | 予定（PH-12） |
| `../benchmarks.md` | 性能の計測結果と再現手順 | 予定（P1-13、P13-01） |

調査ノートは参照実装のソースを精読して作った要約である。挙動の細部を実装するときは、必ず `.ref/` の原典で確認する（`CLAUDE.md` §2）。
