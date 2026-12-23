# 設計ドキュメント

このディレクトリには、API とアーキテクチャの設計を置く。設計の方針は `CLAUDE.md` §3〜§9 に、設計判断の履歴は `PLAN.md` の決定ログ（D-xxx）にある。
設計を変更したときは、本ファイルと `PLAN.md` の決定ログを同時に更新する（`CLAUDE.md` 冒頭）。

## 作成済みの文書

| ファイル | 内容 | 作成したタスク | 状態 |
|---|---|---|---|
| `api.md` | 公開 API（ルート、入力 struct のタグ、DI、レスポンス、エラー、オプション型）の確定版。スタブ実装と `examples/` 6 本のコンパイルで検証した結果と、`CLAUDE.md` §5 からの変更点（C-1〜C-14）を含む | P0-05 | 確定（§11 の変更点はユーザー確認待ち） |

## 予定している文書

以下はまだ作成していない。作成するタスクを併記する。

| ファイル | 内容 | 作成するタスク | 状態 |
|---|---|---|---|
| `schema-naming.md` | Go の型名（パッケージ、型引数、無名 struct）から OpenAPI の component 名への写像規則 | P1-14 | 予定 |
| `graphql.md` | GraphQL の API、型の対応表、実行モデル、トランスポート。gqlparser 採用の ADR を含む | P10-01 | 予定 |
| `grpc.md` | gRPC の標準モード、コードファースト、同一ポートと専用ポートの選択、status への写像表 | P11-01 | 予定 |
| `architecture.md` | `CLAUDE.md` のアーキテクチャ部分（§6 の Python → Go 対応表、§7 の goroutine の方針など）の移動先案。§8・§9 は `graphql.md`・`grpc.md` へ移す | PH-09 | 承認待ち（ユーザーの承認後に作成する） |

## 関連する文書（設計以外）

| ファイル | 内容 | 状態 |
|---|---|---|
| `../reference/fastapi-core.md` | FastAPI のコア（DI、パラメータ分類、リクエスト処理、SSE / JSONL、body limit、telemetry、include_router）の調査ノート | 作成済み |
| `../reference/fastapi-openapi-security-starlette.md` | OpenAPI 生成規則、Security クラス、Starlette の各モジュールの調査ノート | 作成済み |
| `../reference/uvicorn.md` | uvicorn の設定項目、ライフサイクル、HTTP / WebSocket の挙動、supervisor、ログ形式の調査ノート | 作成済み |
| `../compat.md` | 公式ドキュメントの互換マトリクスと意図的な非互換の一覧 | 作成済み |
| `../benchmarks.md` | 性能の計測結果と再現手順 | 予定（P1-13、P13-01） |
| `../harness/README.md` | 開発ハーネスの運用ガイド | 予定（PH-12） |

調査ノートは参照実装のソースを精読して作った要約である。挙動の細部を実装するときは、必ず `.ref/` の原典で確認する（`CLAUDE.md` §2）。
