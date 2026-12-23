# 互換性ドキュメント（compat.md）

FastAPI Go が Python 版 FastAPI（とその土台の Starlette、uvicorn）とどこまで揃えるか、また意図的に揃えない点を記録する。
方針の正は `CLAUDE.md` §1・§10、計画は `PLAN.md` を参照する。

## 1. 対象の版

| 参照 | 版 | commit | 備考 |
|---|---|---|---|
| fastapi/fastapi | 0.168.4 | `7cc661e` | `.ref/fastapi/fastapi/__init__.py` の `__version__` で確認済み |
| Kludex/starlette | 1.10.x | `a82d635` | CLAUDE.md §2 の値 |
| Kludex/uvicorn | 0.54 以降 | `2a9369d` | CLAUDE.md §2 の値 |
| pydantic / pydantic-core | 未定 | 未定 | P0-08 で取得予定 |

互換性の確認は 2 段で行う（CLAUDE.md §10）。

1. Go の単体・結合テスト。期待値は参照実装から導く。
2. `compat/` の差分テスト。同じ仕様の Python FastAPI アプリから golden（ステータス、ヘッダ、ボディ、openapi.json）を生成して比較する（P0-06）。

優先順位は次のとおり。

1. HTTP ステータス
2. レスポンス JSON（特に 422 の `detail`）
3. ヘッダ
4. OpenAPI JSON
5. ログ形式

## 2. 状態の凡例

| 状態 | 意味 |
|---|---|
| 未着手 | まだ実装もテストもしていない |
| 互換 | 対応するチュートリアル互換テストが通る |
| 代替 | Go の流儀で同じ目的を果たす別の方法で対応する（理由と代替手段を備考に書く） |
| 非対応（理由付き） | 対応しない。理由を §4 に書く |

現時点では全ページが「未着手」である。最終的な状態は P13-04 で確定する。
「対応タスク」は PLAN.md のタスク ID を指す。「未割当」は、PLAN.md のどのタスクにも対応づけていないページである。
「（推定）」は、タスクの記述から対応先を推測したものである。確定させるときに PLAN.md の記述を読み直すこと。

## 3. 公式ドキュメントの互換マトリクス

対象は参照実装の `docs/en/docs/tutorial`、`advanced`、`how-to` の全ページである（`.ref/fastapi/docs/en/docs/` からの相対パスで示す）。
件数は tutorial 51、advanced 36、how-to 12 で、合計 99 ページである。

### 3.1 tutorial（51 ページ）

| No | ページ | 対応タスク | 状態 | 備考 |
|---|---|---|---|---|
| 1 | `tutorial/background-tasks.md` | P5-07, P5-09 | 未着手 | |
| 2 | `tutorial/bigger-applications.md` | P2-15 | 未着手 | |
| 3 | `tutorial/body-fields.md` | P2-15 | 未着手 | |
| 4 | `tutorial/body-multiple-params.md` | P2-15 | 未着手 | |
| 5 | `tutorial/body-nested-models.md` | P2-15 | 未着手 | |
| 6 | `tutorial/body-updates.md` | P2-15, P2-16 | 未着手 | 三状態の値（`Opt[T]`）を使う |
| 7 | `tutorial/body.md` | P2-15 | 未着手 | |
| 8 | `tutorial/cookie-param-models.md` | P2-15 | 未着手 | |
| 9 | `tutorial/cookie-params.md` | P2-15 | 未着手 | |
| 10 | `tutorial/cors.md` | P7-02, P7-12 | 未着手 | |
| 11 | `tutorial/debugging.md` | P12-05 | 未着手 | P12-04（debug モード）も関連 |
| 12 | `tutorial/dependencies/classes-as-dependencies.md` | P3-10 | 未着手 | |
| 13 | `tutorial/dependencies/dependencies-in-path-operation-decorators.md` | P3-10 | 未着手 | |
| 14 | `tutorial/dependencies/dependencies-with-yield.md` | P3-04, P3-10 | 未着手 | |
| 15 | `tutorial/dependencies/global-dependencies.md` | P3-10 | 未着手 | |
| 16 | `tutorial/dependencies/index.md` | P3-10 | 未着手 | |
| 17 | `tutorial/dependencies/sub-dependencies.md` | P3-10 | 未着手 | |
| 18 | `tutorial/encoder.md` | P2-15 | 未着手 | |
| 19 | `tutorial/extra-data-types.md` | P2-15 | 未着手 | |
| 20 | `tutorial/extra-models.md` | P2-15 | 未着手 | |
| 21 | `tutorial/first-steps.md` | P2-15, P2-14, P0-06 | 未着手 | P0-06 の最初の golden ケース |
| 22 | `tutorial/frontend.md` | P7-08 | 未着手 | |
| 23 | `tutorial/handling-errors.md` | P2-09, P2-15 | 未着手 | |
| 24 | `tutorial/header-param-models.md` | P2-15 | 未着手 | |
| 25 | `tutorial/header-params.md` | P2-15 | 未着手 | |
| 26 | `tutorial/index.md` | — | 未着手 | 目次 |
| 27 | `tutorial/metadata.md` | P2-15 | 未着手 | |
| 28 | `tutorial/middleware.md` | P7-01 | 未着手 | |
| 29 | `tutorial/path-operation-configuration.md` | P2-15 | 未着手 | |
| 30 | `tutorial/path-params-numeric-validations.md` | P2-15 | 未着手 | |
| 31 | `tutorial/path-params.md` | P2-15 | 未着手 | |
| 32 | `tutorial/query-param-models.md` | P2-15 | 未着手 | |
| 33 | `tutorial/query-params-str-validations.md` | P2-15 | 未着手 | |
| 34 | `tutorial/query-params.md` | P2-15 | 未着手 | |
| 35 | `tutorial/request-files.md` | P5-01, P5-09 | 未着手 | |
| 36 | `tutorial/request-form-models.md` | P5-01, P5-09 | 未着手 | |
| 37 | `tutorial/request-forms-and-files.md` | P5-01, P5-09 | 未着手 | |
| 38 | `tutorial/request-forms.md` | P5-01, P5-09 | 未着手 | |
| 39 | `tutorial/response-model.md` | P2-08, P2-15 | 未着手 | |
| 40 | `tutorial/response-status-code.md` | P2-08, P2-15 | 未着手 | |
| 41 | `tutorial/schema-extra-example.md` | 未割当 | 未着手 | `examples` は P1-07・P4-02 の範囲に含まれるが、このページへの割当はない |
| 42 | `tutorial/security/first-steps.md` | P6-06 | 未着手 | |
| 43 | `tutorial/security/get-current-user.md` | P6-06 | 未着手 | |
| 44 | `tutorial/security/index.md` | — | 未着手 | 目次 |
| 45 | `tutorial/security/oauth2-jwt.md` | P6-06 | 未着手 | JWT ライブラリは `examples/` 側の `go.mod` に置く |
| 46 | `tutorial/security/simple-oauth2.md` | P6-04, P6-06 | 未着手 | |
| 47 | `tutorial/server-sent-events.md` | P5-06, P5-09 | 未着手 | |
| 48 | `tutorial/sql-databases.md` | P12-06 | 未着手 | |
| 49 | `tutorial/static-files.md` | P7-07, P7-12 | 未着手 | |
| 50 | `tutorial/stream-json-lines.md` | P5-05, P5-09 | 未着手 | |
| 51 | `tutorial/testing.md` | P2-13, P12-05 | 未着手 | |

### 3.2 advanced（36 ページ）

| No | ページ | 対応タスク | 状態 | 備考 |
|---|---|---|---|---|
| 1 | `advanced/additional-responses.md` | P4-02（推定） | 未着手 | `responses` のマージ |
| 2 | `advanced/additional-status-codes.md` | P5-08 | 未着手 | |
| 3 | `advanced/advanced-dependencies.md` | P3-10 | 未着手 | |
| 4 | `advanced/advanced-python-types.md` | 未割当 | 未着手 | Python 固有の型ヒントの話題。対応方針は要判断 |
| 5 | `advanced/async-tests.md` | P12-05 | 未着手 | Go 版ガイドを書く |
| 6 | `advanced/behind-a-proxy.md` | P7-12, P8-09 | 未着手 | |
| 7 | `advanced/custom-response.md` | P5-08, P5-09 | 未着手 | |
| 8 | `advanced/dataclasses.md` | 未割当 | 未着手 | 対応方針は要判断 |
| 9 | `advanced/generate-clients.md` | P4-08 | 未着手 | |
| 10 | `advanced/index.md` | — | 未着手 | 目次 |
| 11 | `advanced/json-base64-bytes.md` | P5-10, P5-09 | 未着手 | |
| 12 | `advanced/lifespan.md` | P7-10 | 未着手 | |
| 13 | `advanced/middleware.md` | P7-01 | 未着手 | |
| 14 | `advanced/openapi-callbacks.md` | P4-02（推定） | 未着手 | `callbacks` の OpenAPI 出力 |
| 15 | `advanced/openapi-webhooks.md` | P4-02（推定） | 未着手 | `webhooks` の OpenAPI 出力 |
| 16 | `advanced/opentelemetry.md` | P12-01 | 未着手 | |
| 17 | `advanced/path-operation-advanced-configuration.md` | P2-04（推定） | 未着手 | `openapi_extra` など |
| 18 | `advanced/request-body-limits.md` | P5-02, P5-09 | 未着手 | |
| 19 | `advanced/response-change-status-code.md` | P5-08, P5-09 | 未着手 | |
| 20 | `advanced/response-cookies.md` | P5-08, P5-09 | 未着手 | |
| 21 | `advanced/response-directly.md` | P5-08 | 未着手 | |
| 22 | `advanced/response-headers.md` | P5-08, P5-09 | 未着手 | |
| 23 | `advanced/security/http-basic-auth.md` | P6-03 | 未着手 | |
| 24 | `advanced/security/index.md` | — | 未着手 | 目次 |
| 25 | `advanced/security/oauth2-scopes.md` | P6-04 | 未着手 | |
| 26 | `advanced/settings.md` | P7-11 | 未着手 | |
| 27 | `advanced/stream-data.md` | P5-03, P5-09 | 未着手 | |
| 28 | `advanced/strict-content-type.md` | P2-07, P5-09 | 未着手 | |
| 29 | `advanced/sub-applications.md` | P7-10 | 未着手 | |
| 30 | `advanced/templates.md` | P7-09, P7-12 | 未着手 | |
| 31 | `advanced/testing-dependencies.md` | P3-07, P3-10 | 未着手 | |
| 32 | `advanced/testing-lifespan.md` | P7-10 | 未着手 | |
| 33 | `advanced/testing-websockets.md` | P9-06 | 未着手 | |
| 34 | `advanced/using-request-directly.md` | P7-12 | 未着手 | |
| 35 | `advanced/websockets.md` | P9-05 | 未着手 | |
| 36 | `advanced/wsgi.md` | P7-12 | 未着手 | 代替: `app.Mount` で任意の `http.Handler` をマウントする（PLAN P7-12） |

### 3.3 how-to（12 ページ）

| No | ページ | 対応タスク | 状態 | 備考 |
|---|---|---|---|---|
| 1 | `how-to/authentication-error-status-code.md` | P6-06 | 未着手 | |
| 2 | `how-to/conditional-openapi.md` | P4-05 | 未着手 | |
| 3 | `how-to/configure-swagger-ui.md` | P4-04 | 未着手 | |
| 4 | `how-to/custom-docs-ui-assets.md` | P4-04 | 未着手 | |
| 5 | `how-to/custom-request-and-route.md` | P7-12 | 未着手 | ルートクラスによる拡張の代替手段を設計して記録する（PLAN P7-12） |
| 6 | `how-to/extending-openapi.md` | P4-05 | 未着手 | |
| 7 | `how-to/general.md` | P7-12 | 未着手 | |
| 8 | `how-to/graphql.md` | P10-01〜P10-10（推定） | 未着手 | GraphQL 全体に対応する |
| 9 | `how-to/index.md` | — | 未着手 | 目次 |
| 10 | `how-to/migrate-from-pydantic-v1-to-pydantic-v2.md` | 未割当 | 未着手 | CLAUDE.md §1 の非目標（Pydantic v1 互換）に該当する。対応の要否は要判断 |
| 11 | `how-to/separate-openapi-schemas.md` | P4-06 | 未着手 | |
| 12 | `how-to/testing-database.md` | 未割当 | 未着手 | P12-06（SQL データベースのガイド）と関連する可能性がある。要確認 |

## 4. 意図的な非互換

ここに書く項目は、理由を付けて互換の対象から外したものである。

### 4.1 CLAUDE.md §10 に挙げられた例

| 項目 | FastAPI（参照実装）の挙動 | FastAPI Go の方針 | 理由 |
|---|---|---|---|
| 子ルータの `on_startup` | 子ルータの `on_startup` が 2 回実行される | 再現しない | CLAUDE.md §10 は、Go の都合または FastAPI 側のバグ的挙動による非互換として挙げている。個別の理由は要確認 |
| `ReadHeaderTimeout` | 参照実装の既定値は未確認 | 既定で設定する | slowloris 対策。uvicorn との差は P8-05 で `.ref/` を確認して記録する（要確認） |

### 4.2 PLAN.md で記録すると定められた項目

| 項目 | 内容 | 出典 |
|---|---|---|
| uvicorn の CLI オプション | `--loop`、`--http`、`--interface` などは Go には不要なため非互換とする | PLAN P8-13 |
| permessage-deflate（RFC 7692） | stdlib の `compress/flate` は窓サイズを指定できない。その制約への対応を記録する | PLAN P9-02 |
| `wsgi` | WSGI は扱わず、任意の `http.Handler` のマウント（`app.Mount`）で代替する | PLAN P7-12 |
| `custom-request-and-route` | ルートクラスによる拡張の代替手段を設計して記録する | PLAN P7-12 |
| `server` ヘッダの既定値 | `uvicorn` にするか `fastapi-go` にするかは未決（`--no-server-header` で消せるようにする方向） | PLAN Q-01（P8-05 で決定） |

### 4.3 CLAUDE.md §1 の非目標

次の項目は互換の対象外とする。

- Python ソースとの互換、および Python 実行環境との相互運用
- ASGI プロトコルそのものの再現（Go では `http.Handler` が ASGI の役割を担う）
- Pydantic v1 互換
- FastAPI / Starlette の deprecated API: `on_event`、`example=`、`regex=`、`ORJSONResponse`、`routes=` など
- Python 固有の実装上の工夫の模倣: threadpool、anyio、ContextVar のトリックなど

### 4.4 未決事項（決定後にここへ移す）

| 項目 | 決める時期 | 方針の現状 |
|---|---|---|
| 依存のキャッシュ済みエラーの重複報告を再現するか（PLAN Q-02） | P3-03 | 422 の detail が観測可能なので、再現する方向で検討する |
| `include_router` の live inclusion の範囲（PLAN Q-06） | P2-11 | atomic 差し替えで対応する。コストが大きければ Build 前のみにする |
| `-Input` / `-Output` の分離判定（PLAN Q-07） | P1-07 | 差が生じる場合だけ分離する |
