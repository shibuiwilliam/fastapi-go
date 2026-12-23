# 設計ドキュメント

このディレクトリには、API とアーキテクチャの設計を置く。設計の原則は `CLAUDE.md` §3 に、各論はこのディレクトリの文書に、設計判断の履歴は `PLAN.md` の決定ログ（D-xxx）にある。ドキュメント全体の索引（作業の種類ごとに読むもの）は [`../README.md`](../README.md) にある。
設計を変更したときは、本ファイルと `PLAN.md` の決定ログを同時に更新する（`CLAUDE.md` 冒頭）。

元 `CLAUDE.md` の §1・§4〜§9 は PH-09（2026-12-23）でこのディレクトリへ逐語で移した。移動先の文書は元の節番号をそのまま使うので、「CLAUDE.md §4.3」という参照は `architecture.md` §4.3 で引ける。移動の規則と対応表は [`doc-structure.md`](doc-structure.md) §4 にある。

## 作成済みの文書

| ファイル | 内容 | 作成したタスク | 状態 |
|---|---|---|---|
| `api.md` | 公開 API（ルート、入力 struct のタグ、DI、レスポンス、エラー、オプション型）の確定版。スタブ実装と `examples/` 6 本のコンパイルで検証した結果と、初期案からの変更点（C-1〜C-14）を含む。付録 A は元 `CLAUDE.md` §5 の本文 | P0-05（付録 A は PH-09） | 確定（D-028〜D-032） |
| `architecture.md` | 元 `CLAUDE.md` §1（目的の全文）、§4（レイヤ対応、ディレクトリ構成、リクエストの流れ）、§6（Python → Go 対応表）、§7（goroutine の活用方針） | PH-09 | 移動済み（内容は初期設計のまま） |
| `graphql.md` | 元 `CLAUDE.md` §8（GraphQL の初期設計）。P10-01 で API、型の対応表、実行モデル、トランスポート、gqlparser 採用の ADR を追記して確定する | PH-09（確定は P10-01） | 初期設計（D-007） |
| `grpc.md` | 元 `CLAUDE.md` §9（gRPC の初期設計）。P11-01 で標準モード、コードファースト、同一ポートと専用ポートの選択、status への写像表を追記して確定する | PH-09（確定は P11-01） | 初期設計（D-008） |
| `doc-structure.md` | 文書構造の設計（各文書の役割と読むタイミング、`CLAUDE.md` に残すものと移すもの、保守の規則）と、PLAN.md の分割仕様（PH-13） | PH-09 | 確定（§5 は PH-13 で実装） |
| `layout.md` | リポジトリのディレクトリ構成とルートパッケージの分割。ルートは公開 API のファサード（`doc.go` と、`tools/facadegen` が公開 API の一覧から生成する型エイリアス・関数ラッパの 4 ファイル）にする。ルートが再公開する型と関数は公開の実装パッケージ `core`・`core/datastructures`・`core/responses`・`core/exceptions`・`core/di` に置き（互換性は保証しない。利用者はルートだけを import する）、エンジン部分は `internal/`（`conninfo`、`params`、`depgraph`、任意で `dispatch`）に置く。現状の実測（ファイルの責務、ファイル間の参照、公開シグネチャの循環）、依存の層、godoc の見え方とその質の規則、層間の受け渡し（`export.go` と `//fastapi:internal`）、`facadegen` の検査、新しいコードの置き場所、移行の段階（S0〜S6）と実行タスク案（P2-19〜P2-26）、決定ログ案（D-059〜D-062）、CLAUDE.md・architecture.md・api.md・README・`.golangci.yml`・Makefile の差分案を含む | P2-18 | 改訂版（L-1〜L-4 は 2026-12-23 にユーザーが決定。L-5 は要確認） |
| `union.md` | ユニオン型（`int \| str`、`Union[A, B]`、判別 union）の表現（`schema.Union2`〜`Union8`）、`KindUnion` の型モデル、smart / left_to_right / 判別 union のデコード（exactness、エラーのラベル）、直列化、JSON Schema（`anyOf` / `oneOf` + `discriminator`）、実装タスクの分割案。pydantic 2.14.4 / FastAPI 0.168.4 の実測を付録に含む | P1-16 | 設計（公開 API の判断 U-1〜U-3 は要確認） |

## 予定している文書

以下はまだ作成していない。作成するタスクを併記する。

| ファイル | 内容 | 作成するタスク | 状態 |
|---|---|---|---|
| `schema-naming.md` | Go の型名（パッケージ、型引数、無名 struct）から OpenAPI の component 名への写像規則 | P1-14 | 予定 |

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
