# 互換性ドキュメント（compat.md）

FastAPI Go が Python 版 FastAPI（とその土台の Starlette、uvicorn）とどこまで揃えるか、また意図的に揃えない点を記録する。
方針の正は `CLAUDE.md` §1・§10、計画は `PLAN.md` を参照する。

## 1. 対象の版

| 参照 | 版 | commit | 備考 |
|---|---|---|---|
| fastapi/fastapi | 0.168.4 | `7cc661e` | `.ref/fastapi/fastapi/__init__.py` の `__version__` で確認済み |
| Kludex/starlette | 1.10.x | `a82d635` | CLAUDE.md §2 の値 |
| Kludex/uvicorn | 0.54 以降 | `2a9369d` | CLAUDE.md §2 の値 |
| pydantic / pydantic-core | 2.14.4（pydantic-core 2.50.5） | `1642a81` | CLAUDE.md §2 の値。`schema/` の参照（`.ref/pydantic`） |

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

状態は P13-04 で全ページ分を確定した。「互換」「代替」「非対応（理由付き）」のいずれかで、未確定の行は「未着手」のまま残す（§3 の集計を参照）。
状態は挙動の互換性を示す。文書の有無は別の事実であり、公開ページが stub のものは備考に書く（`site/docs/en/` の `stub: true`）。
「対応タスク」は PLAN.md のタスク ID を指す。「未割当」は、PLAN.md のどのタスクにも対応づけていないページである。

## 3. 公式ドキュメントの互換マトリクス

対象は参照実装の `docs/en/docs/tutorial`、`advanced`、`how-to` の全ページである（`.ref/fastapi/docs/en/docs/` からの相対パスで示す）。
件数は tutorial 51、advanced 36、how-to 12 で、合計 99 ページである。
集計（P13-04 時点）: 互換 88、代替 10、非対応（理由付き） 1、未着手 0。「互換」は、同じ題材の example のテストが FastAPI と同じ結果を確かめている状態（golden があるものと、example のテストだけのものがある）。

### 3.1 tutorial（51 ページ）

| No | ページ | 対応タスク | 状態 | 備考 |
|---|---|---|---|---|
| 1 | `tutorial/background-tasks.md` | P5-07, P5-09 | 互換 | 001・002。応答後の実行と shutdown 時の待機を確認 |
| 2 | `tutorial/bigger-applications.md` | P2-15 | 互換 | 37 リクエスト。307 のリダイレクトと 404/405 を含む。status・headers・body・openapi が一致 |
| 3 | `tutorial/body-fields.md` | P2-15 | 互換 | 24 リクエスト。一致 |
| 4 | `tutorial/body-multiple-params.md` | P2-15 | 互換 | 001〜005、104 リクエスト。一致 |
| 5 | `tutorial/body-nested-models.md` | P2-15 | 互換 | 001〜009。`Set[string]`・`HTTPURL` で一致（既知の差なし。P2-27 で `Set` の default も解消） |
| 6 | `tutorial/body-updates.md` | P2-15, P2-16 | 互換 | 001・002 と旧 spec case（`body-updates-spec`）。存在しない id は Python の `KeyError` 同様に 500 |
| 7 | `tutorial/body.md` | P2-15 | 互換 | 001〜004、49 リクエスト。content-type の境界を含む。一致 |
| 8 | `tutorial/cookie-param-models.md` | P2-15 | 互換 | 001〜003、32 リクエスト。cookie の echo は `input` のキー順のみ緩和 |
| 9 | `tutorial/cookie-params.md` | P2-15 | 互換 | 22 リクエスト。一致 |
| 10 | `tutorial/cors.md` | P7-02, P7-12 | 互換 | 001（14 リクエスト）。simple・preflight・許可/不許可のオリジン・credentials・`Vary` |
| 11 | `tutorial/debugging.md` | P12-05 | 互換 | 001（3 リクエスト）。`uvicorn.run` の `__main__` はテスト対象外 |
| 12 | `tutorial/dependencies/classes-as-dependencies.md` | P3-10 | 互換 | 002〜004 と non-an（6 ケース、186 リクエスト） |
| 13 | `tutorial/dependencies/dependencies-in-path-operation-decorators.md` | P3-10 | 互換 | 006 と non-an（48 リクエスト） |
| 14 | `tutorial/dependencies/dependencies-with-yield.md` | P3-04, P3-10 | 互換 | 008b〜e・010b・007-db・008-chain・008e-scopes・010c（183 リクエスト）。cleanup と応答送信の順序を比較 |
| 15 | `tutorial/dependencies/global-dependencies.md` | P3-10 | 互換 | 012 と non-an（46 リクエスト） |
| 16 | `tutorial/dependencies/index.md` | P3-10 | 互換 | 001・001-02・001-non-an（105 リクエスト）。64 ビットを超える整数は 422（意図的な差） |
| 17 | `tutorial/dependencies/sub-dependencies.md` | P3-10 | 互換 | 005・100-error-order（70 リクエスト）。422 のエラー順序を全ソースで比較 |
| 18 | `tutorial/encoder.md` | P2-15 | 互換 | 11 リクエスト。一致 |
| 19 | `tutorial/extra-data-types.md` | P2-15 | 互換 | `TimeOfDay` で一致（skip と known diff なし）。naive/aware の `TypeError`（500）は再現 |
| 20 | `tutorial/extra-models.md` | P2-15 | 互換 | 001〜005（003 の union の response model を含む）。`Email` の検証も一致。005 の `dict` の順序のみ緩和（Go の map は順序不定） |
| 21 | `tutorial/first-steps.md` | P2-15, P2-14, P0-06 | 互換 | 001・003、8 リクエスト。一致 |
| 22 | `tutorial/frontend.md` | P7-08 | 互換 | 001〜008・001-with-404（約 400 リクエスト。実物の FastAPI の出力と一致）。D-089 |
| 23 | `tutorial/handling-errors.md` | P2-09, P2-15 | 互換 | 001〜006、32 リクエスト。一致 |
| 24 | `tutorial/header-param-models.md` | P2-15 | 互換 | 001〜004。`extra_forbidden` の順序は net/http が到着順を保たないため異なる（意図的な差）。004 の `missing` の `input` のキーはメンバー名で一致（P2-27） |
| 25 | `tutorial/header-params.md` | P2-15 | 互換 | 001〜003、34 リクエスト。一致 |
| 26 | `tutorial/index.md` | — | 互換 | 目次（実物の FastAPI のページは無い検証対象。各ページの状態は本表） |
| 27 | `tutorial/metadata.md` | P2-15 | 互換 | 29 リクエスト。docs と ReDoc の HTML も byte 一致 |
| 28 | `tutorial/middleware.md` | P7-01 | 互換 | 001（6 リクエスト）。`X-Process-Time` は存在のみ比較 |
| 29 | `tutorial/path-operation-configuration.md` | P2-15 | 互換 | 001〜006。`Set[string]` で一致（既知の差なし）。docstring は `Description(...)` で渡す |
| 30 | `tutorial/path-params-numeric-validations.md` | P2-15 | 互換 | 001〜006、94 リクエスト。一致 |
| 31 | `tutorial/path-params.md` | P2-15 | 互換 | 001〜005、31 リクエスト。Go の `int` は 64 ビットなので Python の巨大整数（`12345678901234567890`）は 422 になる（意図的な差） |
| 32 | `tutorial/query-param-models.md` | P2-15 | 互換 | 001〜004。`Date` で一致（blocked なし） |
| 33 | `tutorial/query-params-str-validations.md` | P2-15 | 互換 | 001〜015、150 リクエスト。015 の乱択は再現しない |
| 34 | `tutorial/query-params.md` | P2-15 | 互換 | 001〜006、45 リクエスト。一致 |
| 35 | `tutorial/request-files.md` | P5-01, P5-09 | 互換 | 001・001_02・001_03・002・003（274 リクエスト）。境界・欠落・巨大ファイル・バイナリを含む |
| 36 | `tutorial/request-form-models.md` | P5-01, P5-09 | 互換 | 001〜007 と non-an（判別 union の form model を含む）。`UploadFile` の repr がエラーの `input` に出る 4 リクエストは skip（Go に対応物なし） |
| 37 | `tutorial/request-forms-and-files.md` | P5-01, P5-09 | 互換 | 001（30 リクエスト）。`UploadFile` の repr の 1 リクエストは skip |
| 38 | `tutorial/request-forms.md` | P5-01, P5-09 | 互換 | 001・002（52 リクエスト）。`UploadFile` の repr の 1 リクエストは skip |
| 39 | `tutorial/response-model.md` | P2-08, P2-15 | 互換 | 001〜006。`Email` で一致。003_04 は Python が起動時に FastAPIError になるため case なし |
| 40 | `tutorial/response-status-code.md` | P2-08, P2-15 | 互換 | 001・002、10 リクエスト。一致 |
| 41 | `tutorial/schema-extra-example.md` | P14-32 | 互換 | `compat/cases/schema-extra-example`（001〜005、non-an）と `examples/schema-extra-example`。公開ページは `stub: true`（P14-06 の region 待ち。状態は挙動の互換性） |
| 42 | `tutorial/security/first-steps.md` | P6-06 | 互換 | 001・non-an（22 リクエスト）。`Bearer` のみは 200 で空トークン（FastAPI と同じ） |
| 43 | `tutorial/security/get-current-user.md` | P6-06 | 互換 | 002・non-an（22 リクエスト） |
| 44 | `tutorial/security/index.md` | — | 互換 | 目次。個々のページの状態は本表 |
| 45 | `tutorial/security/oauth2-jwt.md` | P6-06 | 互換 | 004・non-an（38 リクエスト）。JWT は標準ライブラリの HS256 で PyJWT と byte 一致。**Argon2id は SHA-256 で代替**（scenario のパスワードは同じ判定になるものに限る） |
| 46 | `tutorial/security/simple-oauth2.md` | P6-04, P6-06 | 互換 | 003・non-an（38 リクエスト）。`grant_type`・空・欠落の 422、multipart のログイン |
| 47 | `tutorial/server-sent-events.md` | P5-06, P5-09 | 互換 | 001〜005。ワイヤ形式（chunk 境界）が byte 一致。`ResetID`・`EmptyData` は Go の拡張（§4.54） |
| 48 | `tutorial/sql-databases.md` | P12-06 | 代替 | SQLModel → `database/sql`。001・002 と non-an（146 リクエスト）は `examples/sql-databases` のメモリ上の fake `Session` で比較（14 リクエスト skip、24 リクエストはキー順を緩和）。実 DB は `examples/sql-databases-sqlite`（独立モジュール、`modernc.org/sqlite`）で、FastAPI + SQLModel の golden（002）と一致（P12-06） |
| 49 | `tutorial/static-files.md` | P7-07, P7-12 | 互換 | 001（40 リクエスト）。`//` を含むパスは 404（意図的な差。§4.64）。404・405・401 は app の例外ハンドラで JSON（P7-13） |
| 50 | `tutorial/stream-json-lines.md` | P5-05, P5-09 | 互換 | stream_json_lines の全エンドポイント。chunk 境界を比較（§4.50） |
| 51 | `tutorial/testing.md` | P2-13, P12-05 | 互換 | 001〜004・app-a・app-b（49 リクエスト）。アプリのみを比較（`TestClient` のコード自体がテスト。テストの書き方は `examples/testing` の Go のテスト）。参照ページに WebSocket の節は無い（WebSocket のテストは No. 33 の `advanced/testing-websockets.md`） |

### 3.2 advanced（36 ページ）

| No | ページ | 対応タスク | 状態 | 備考 |
|---|---|---|---|---|
| 1 | `advanced/additional-responses.md` | P4-02、P14-32 | 互換 | 001〜004（実物の FastAPI の golden と一致） |
| 2 | `advanced/additional-status-codes.md` | P5-08 | 互換 | 001 |
| 3 | `advanced/advanced-dependencies.md` | P3-10 | 互換 | 011・013・014（fake Session）。`max_concurrency` は逐次の再生では観測できないので core のテスト（P3-08） |
| 4 | `advanced/advanced-python-types.md` | P14-32 | 代替 | Go の型で代替（`examples/advanced-types`、29 リクエスト）。`TextUnmarshaler` は BeforeValidator ではなく、数値の JSON は `string_type`（slug-int を skip） |
| 5 | `advanced/async-tests.md` | P12-05 | 代替 | pytest と httpx の非同期テストの代わりに、Go の並列テスト（`t.Parallel`）・`WithT`・stream・`testing/synctest`・実サーバで検査する Go 版ガイド（`examples/async-tests`。golden は無し） |
| 6 | `advanced/behind-a-proxy.md` | P7-12, P8-09 | 互換 | `examples/behind-a-proxy` のテスト（root_path、`servers`、docs の OpenAPI URL、プロキシヘッダによる redirect の scheme を検査）。golden は無し |
| 7 | `advanced/custom-response.md` | P5-08, P5-09 | 互換 | 002〜010。`UJSONResponse`・`ORJSONResponse` は未ポート（deprecated） |
| 8 | `advanced/dataclasses.md` | 未割当 | 代替 | dataclass の代わりに素の struct を使う（ページが説明） |
| 9 | `advanced/generate-clients.md` | P4-08 | 互換 | P4-08。001〜003 の golden が一致。004 は `RemoveTagPrefix`（JS 版に従う） |
| 10 | `advanced/index.md` | — | 互換 | 目次 |
| 11 | `advanced/json-base64-bytes.md` | P5-10, P5-09 | 互換 | P5-10。example のテストと golden |
| 12 | `advanced/lifespan.md` | P7-10 | 互換 | events 001〜003（22 リクエスト）。`on_event` は lifespan に置き換え。`events/github` はネットワークが要るので無し |
| 13 | `advanced/middleware.md` | P7-01 | 互換 | advanced-middleware 001（HTTPSRedirect）・002（TrustedHost）・003（GZip）（30 リクエスト）。gzip の本文は展開して比較 |
| 14 | `advanced/openapi-callbacks.md` | P4-02、P14-32 | 互換 | P14-32。golden が一致（callbacks はサーブされず 404） |
| 15 | `advanced/openapi-webhooks.md` | P4-02、P14-32 | 互換 | P14-32。golden が一致（operationId も byte 一致） |
| 16 | `advanced/opentelemetry.md` | P12-01 | 互換 | `telemetry` パッケージと `examples/opentelemetry`（in-memory exporter で検証）。差異は §4.65 |
| 17 | `advanced/path-operation-advanced-configuration.md` | P2-04、P14-32 | 互換 | 001〜006。007（YAML の body）は標準ライブラリに YAML が無いため非対応（この 1 件だけの例外。残りは互換） |
| 18 | `advanced/request-body-limits.md` | P5-02, P5-09 | 互換 | 001・002（36 リクエスト）。413・400 の境界を比較。100 MiB+1 は未検証（メモリ）。`SafeLimits()` は Go の拡張（§4.50） |
| 19 | `advanced/response-change-status-code.md` | P5-08, P5-09 | 互換 | 001 |
| 20 | `advanced/response-cookies.md` | P5-08, P5-09 | 互換 | 001・002。`Set-Cookie` の属性を Starlette と比較 |
| 21 | `advanced/response-directly.md` | P5-08 | 互換 | 001・002 |
| 22 | `advanced/response-headers.md` | P5-08, P5-09 | 互換 | 001・002 |
| 23 | `advanced/security/http-basic-auth.md` | P6-03 | 互換 | 006・007 と non-an（各 40 リクエスト） |
| 24 | `advanced/security/index.md` | — | 互換 | 目次（挙動の対象外。個々のページの状態は本表） |
| 25 | `advanced/security/oauth2-scopes.md` | P6-04 | 互換 | 005・non-an（81 リクエスト）。`scope` が文字列でないと 500（FastAPI と同じ） |
| 26 | `advanced/settings.md` | P7-11 | 互換 | 001・app01〜app03 と non-an（30 リクエスト）。環境変数と `.env` の fixture |
| 27 | `advanced/stream-data.md` | P5-03, P5-09 | 互換 | 001・002（20 リクエスト） |
| 28 | `advanced/strict-content-type.md` | P2-07, P5-09 | 互換 | 001（14 リクエスト） |
| 29 | `advanced/sub-applications.md` | P7-10 | 互換 | 001（15 リクエスト）。サブアプリの `/openapi.json`・docs・マウントのリダイレクト |
| 30 | `advanced/templates.md` | P7-09, P7-12 | 代替 | 001・002（32 リクエスト）。`html/template` で同じ HTML を生成（URL 属性のコンテキストエスケープでパーセントエンコードされる 6 リクエストは skip） |
| 31 | `advanced/testing-dependencies.md` | P3-07, P3-10 | 互換 | 001・002-overrides（55 リクエスト）。override は呼び出し元と別のパラメータを検証し、OpenAPI は元の依存を文書化する |
| 32 | `advanced/testing-lifespan.md` | P7-10 | 代替 | 参照ページの例（`docs_src/events/github/test_main.py`）は GitHub の API に接続するので、Go 版は同じ題材を使わない。代わりに、lifespan で満たすストアを持つアプリで、`fastapitest.New` が既定で Startup・Shutdown を動かすこと、lifespan を使わない場合、複数のクライアントが lifespan を共有することを `examples/testing-events` のテストで示す（`Override` の順序の検査は `testing-dependencies` が扱う）。公開ページ `advanced/testing-lifespan.md` あり。
| 33 | `advanced/testing-websockets.md` | P9-06 | 互換 | `examples/testing-websockets`。参照ページの `docs_src/app_testing/tutorial002.py` の `test_websocket`（FastAPI の `tests/test_tutorial/test_testing/test_tutorial002.py`）を `fastapitest.WebSocketConnect` で再生。golden は無し |
| 34 | `advanced/using-request-directly.md` | P7-12 | 互換 | 001（5 リクエスト） |
| 35 | `advanced/websockets.md` | P9-05 | 互換 | `examples/websockets`。FastAPI の `tests/test_tutorial/test_websockets`（001〜003）の検査を、`uvicorn.Server` 上の実接続で再生。golden は無し |
| 36 | `advanced/wsgi.md` | P7-12 | 代替 | 001（9 リクエスト）。Go の `http.Handler` をマウント（Flask の 404・405 のページと `Allow` を再現） |

### 3.3 how-to（12 ページ）

| No | ページ | 対応タスク | 状態 | 備考 |
|---|---|---|---|---|
| 1 | `how-to/authentication-error-status-code.md` | P6-06 | 互換 | 001（22 リクエスト）。403 に `WWW-Authenticate` なし |
| 2 | `how-to/conditional-openapi.md` | P4-05 | 互換 | example のテスト（golden なし） |
| 3 | `how-to/configure-swagger-ui.md` | P4-04 | 互換 | example のテスト（golden なし） |
| 4 | `how-to/custom-docs-ui-assets.md` | P4-04 | 互換 | example のテスト（golden なし） |
| 5 | `how-to/custom-request-and-route.md` | P7-12 | 代替 | 001〜003（27 リクエスト）。ルートクラスは HTTP ミドルウェア（001・003）か例外ハンドラ（002）で代替。002 の text/plain の本文は Python が 500・Go が 422（1 リクエスト skip） |
| 6 | `how-to/extending-openapi.md` | P4-05 | 互換 | example のテスト（golden なし） |
| 7 | `how-to/general.md` | P7-12 | 代替 | リンク集 |
| 8 | `how-to/graphql.md` | P10-01〜P10-10 | 代替 | `graphql/` へ誘導する短いページ（実装は P10）。ページの例は Strawberry なので Go では別実装。`compat/cases/graphql/001` で Strawberry の応答と `/openapi.json` が一致（§4.67） |
| 9 | `how-to/index.md` | — | 互換 | 目次 |
| 10 | `how-to/migrate-from-pydantic-v1-to-pydantic-v2.md` | 未割当 | 非対応（理由付き） | CLAUDE.md §1 の非目標（Pydantic v1 互換）。Go に移行対象が無い理由をページに書いた |
| 11 | `how-to/separate-openapi-schemas.md` | P4-06 | 互換 | 001・002 の golden が一致。`SplitItem` で `-Input`/`-Output` の分離を示す |
| 12 | `how-to/testing-database.md` | P14-32 | 互換 | 001・002 の golden（`Override` とインメモリ DB） |

## 4. 意図的な非互換

ここに書く項目は、理由を付けて互換の対象から外したものである。

### 4.1 CLAUDE.md §10 に挙げられた例

| 項目 | FastAPI（参照実装）の挙動 | FastAPI Go の方針 | 理由 |
|---|---|---|---|
| 子ルータの `on_startup` | 子ルータの `on_startup` が 2 回実行される | 再現しない | CLAUDE.md §10 は、Go の都合または FastAPI 側のバグ的挙動による非互換として挙げている。個別の理由は要確認 |
| `ReadHeaderTimeout` | uvicorn にはヘッダ読み取りのタイムアウトが無い | 既定 10 秒で設定する（負の値で無効） | slowloris 対策（意図的な非互換）。詳細は §4.21 |

### 4.2 PLAN.md で記録すると定められた項目

| 項目 | 内容 | 出典 |
|---|---|---|
| uvicorn の CLI オプション | `--loop`、`--http`、`--interface` などは Go には不要なため非互換とする | PLAN P8-13 |
| permessage-deflate（RFC 7692） | stdlib の `compress/flate` は窓サイズを指定できない。その制約への対応を記録する | PLAN P9-02 |
| `wsgi` | WSGI は扱わず、任意の `http.Handler` のマウント（`app.Mount`）で代替する | PLAN P7-12 |
| `custom-request-and-route` | ルートクラスによる拡張の代替手段を設計して記録する | PLAN P7-12 |
| `server` ヘッダの既定値 | `fastapi-go`（決定。`--no-server-header` で消せる） | PLAN Q-01 → D-056（P8-05） |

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
| `-Input` / `-Output` の分離判定（PLAN Q-07） | P1-07（完了） | pydantic のアルゴリズムを移植し、validation / serialization の両モードで生成して等価なら 1 つにする。Go 固有の分離要因は無く、フックがモードで違うスキーマを返す場合と、両モードで使う再帰モデルだけが分離する（D-026） |

以下の 4.5 以降は、実装済みのパッケージごとの非互換・制限を記録する。項目の書式は「何が・Python / FastAPI / Starlette ではどうで・本プロジェクトではどうか・理由」である。理由が記録されていない項目には「（理由: 要確認）」と書く。

### 4.5 internal/jsonx（P1-09）

- **NaN / Infinity**: JSON 本文の `NaN`、`Infinity`、`-Infinity` は `json_invalid` で拒否する。Python の `json.loads` は受理する（理由: 決定 D-027 D3）。`1e400` は ±Inf として受理する（Python と同じ）。
- **単独サロゲート**: `\ud800` のような単独サロゲートのエスケープは U+FFFD にデコードする。（理由: 要確認）
- **文字コード**: UTF-16 / UTF-32 の本文は自動判定せず、UTF-8（BOM は許容）だけを受理する。Python は UTF-8 エンコード済みのサロゲート（surrogatepass）を受理するが、Go は `*UnicodeError` を返し、FastAPI 層で 400 になる。（理由: 要確認）
- **整数の桁数**: Python 3.11 以降の整数 4300 桁制限を再現する。超えると `ErrIntTooLarge` になり、上位で 400（`There was an error parsing the body`）になる。
- **ネストの深さ**: 上限は 10000（`ErrMaxDepth`）。（理由: 要確認）
- **float の書式**: `Marshal` の float は `encoding/json` の書式（`1.0` は `1`）になる。`jsonx.Object` の値と `AppendPyFloat` だけが Python の repr 書式（`1.0`）を使う。型付きモデルの出力の float 書式は P1-08 で決める（未決）。

### 4.6 internal/multipart（P1-12）

- **対象の版**: python-multipart 0.0.37 に合わせる（`compat/python/uv.lock` の固定版。決定 D-037）。0.0.20・0.0.27・0.0.36 とは、境界長・ヘッダ数の制限・padding・preamble の扱いで 100 件超の差が出る。
- **終端デリミタの無い本文**: エラーにしない。完了した part は返し、未完了の part は捨ててその一時ファイルを閉じる。Starlette は一時ファイルをリークする。デリミタがまったく見つからない場合だけ `Invalid multipart data.` とする。（理由: 要確認）
- **改行**: LF のみの改行は拒否する（python-multipart 0.0.37 と同じ）。
- **制限値**: part あたりのヘッダが 8 個を超える、ヘッダ行が 4224 バイトを超える、境界が 256 バイトを超える（または境界に CR / LF を含む）場合は `Invalid multipart data.` とする。（理由: 要確認）
- **上限の負値**: 無制限とする（Python は `float("inf")`）。0 は「許さない」。`WithSpoolMaxSize(n<=0)` は退避しない（Python の `max_size=0` と同じ）。
- **退避ファイル**: Unix では作成直後に unlink し、Close で削除する。1 つのリクエストは `max_files` 個までの fd を `Form.Close` まで保持しうる。`File` は書き込み位置と別の読み取りオフセットを持つので、`seek(0)` は不要。（理由: 要確認）
- **urlencoded の値**: latin-1 解釈の `unquote_plus` と同じ。生の UTF-8 バイトは文字化けし、`%XX` だけが UTF-8 としてデコードされる（不正な部分は U+FFFD）。（理由: 要確認）
- **重複する `Content-Disposition`**: Starlette の wheel 1.10.0 は検査しないが、参照 commit（a82d635）は検査する。golden は参照 commit のソースから生成する。（理由: 要確認）

### 4.7 internal/wsproto（P9-01、P9-02）

- **WebSocket over HTTP/2（RFC 8441）**: 非対応。uvicorn も同じ。
- **転送路の喪失**: close コード 1006 で報告する（uvicorn は handshake 後の切断を 1005 とする）。マッピングは上位層（`fastapi.WebSocket`）が行う。（理由: 要確認）
- **close コード 1015 と長さの非最小エンコード**: 受信した 1015 は 1002 で拒否する（RFC どおり。Python websockets は受理する）。長さの非最小エンコードも 1002 で拒否する。
- **close の応答待ち**: 10 秒（`ErrCloseTimeout`）。uvicorn は応答を待たずに黙って閉じる。（理由: 要確認）
- **keepalive タイムアウト**: close コード 1011、理由 `keepalive ping timeout` で閉じ、echo は待たない。（理由: 要確認）
- **`MaxQueue`**: 既定は 1。uvicorn の読み取り一時停止に相当し、遅い消費者は pong を遅らせる。（理由: 要確認）
- **permessage-deflate（RFC 7692）**: stdlib の `compress/flate` は窓サイズと memLevel を指定できないため、次のように扱う。
  - `server_max_window_bits=N`（N<15）は、文脈テイクオーバーなしで 2^N バイト以下のメッセージだけを圧縮して守る。それより大きいメッセージは非圧縮（RSV1 なし）とする。応答には `server_no_context_takeover` と `server_max_window_bits=N` を含める。
  - `client_max_window_bits` は受け入れるが、応答には含めない。
  - 不正・未知・重複のパラメータを含むオファーは拒否し、次のオファーを試す。
  - uvicorn の既定（sansio 実装のみ window 12/12・memLevel 5。legacy / wsproto 実装はライブラリ既定）と異なり、窓や memLevel は固定しない。
  - 文脈テイクオーバー有りでは、1 接続あたり約 1 MiB を使う。
  - 圧縮は書き込みロックの下で行うので、大きなメッセージは他の書き込み・pong・close を遅らせる。
  - 展開後のサイズは `MaxMessageSize` で打ち切り、close コード 1009 とする。

### 4.8 internal/reflectx（P1-01）

- **`PathParamNames`**: 初出順で返す（Python は集合）。
- **`Title()`**: Python 風の変換は Go の Unicode 15 の表に従う（Python 3.12 以降と同じ。CPython 3.11 は Unicode 14）。`Case_Ignorable` は近似で、影響は大文字シグマの隣が特殊な句読点の場合だけに限られる。
- **ヘッダモデルのエイリアス**: フィールド名から導出した名前だけ `_` を `-` に変換する。`json` タグで明示した名前は変更しない（FastAPI の `alias == name` 条件）。
- **入力 struct の検査**: FastAPI（Python）より厳しい。（理由: 要確認）
  - source タグが無いのに、制約・default・description などのタグがあるフィールドはエラー。
  - 未知のタグキーはエラーとし、「did you mean」を付ける（既知キーのタイポを検出する）。
  - `required` を非ポインタ・非 Opt の型に付けるとエラー。
  - `depends` / `security` のフィールドに制約タグを付けるとエラー。
  - `metadata:"…"` は gRPC のメソッド入力（`pb` / `arg` と同じ引数タグ）になったので、他のライブラリ由来の `metadata` タグ（以前は `foreignTagKeys` で無視）を REST の入力 struct・provider・struct 依存に残すと Build エラー（`ArgFieldsError`。P11-06・P11-13）。

### 4.9 internal/routing（P1-10）

- **一致の確認**: パターンのコンパイル・マッチ・Mount・Host・ルータ検索は、実物の Starlette（a82d635）と約 2.6 万件（別シードの約 28 万件）で一致を確認している。
- **作業予算**: マッチ 1 回の仕事量に上限（4096 + パス 1 バイトあたり 32 単位）がある。使い切ると「不一致」になる（Python は遅くても一致を返す）。DoS 対策。（理由: 要確認）
- **convertor への入力**: カスタム convertor に渡す 1 パラメータは 8 KiB まで。（理由: 要確認）
- **カスタム convertor の正規表現**: RE2 を使う。lookaround・後方参照・所有量指定子は登録時にエラーになる。候補は最長優先で、`\b`・`^`・`$` はパラメータ文字列の端を文字列端として扱う。選択肢の優先順位と lazy 量指定子の扱いは Python と異なる（詳細は要確認）。
- **Host の大文字小文字**: ASCII の大文字小文字だけを折り畳む（Python の `re.IGNORECASE` は Unicode の折り畳みも行う）。非 ASCII のリテラルを持つ Host パターンだけに影響する。（理由: 要確認）
- **`int` convertor**: 4300 桁を超えても `*big.Int` を返し、ハンドラは動く（Python 3.11 以降は ValueError になり 500）。（理由: 要確認）
- **`url_path_for` の値**: Python の `str()` / `int()` / `float()` と同じに扱う（bool は `True` / `False`、nil は `None`、float は repr、Unicode の数字とアンダースコアを受理）。`int` convertor に UUID を渡すと、Python は `int(UUID)` で成功するが、Go は `ParamError` になる（再現しない）。
- **リクエストメソッド**: そのまま比較する（小文字の `get` は 405）。API ルートでは HEAD を自動追加しない（決定 D-011）。

### 4.10 ルートパッケージ: Request・データ構造（P2-01）

- **`Headers`**: 順序は host を先頭に、残りは名前の昇順にする（net/http は到着順を保持しない）。値は latin-1 でデコードする。
- **`Stream()`**: 末尾の空チャンクは返さない。
- **`QueryParams().Get`**: 最後の値を返す。`url.Values` に変換すると最初の値になる。
- **`FormData` の `Get` / `Value`**: 最後の値を返す（Starlette / FastAPI と同じ）。
- **urlencoded の区切り**: `&` のみ。
- **`UploadFile.Size`**: 実際のファイルサイズ（Python は書き込み量の累積）。
- **unix ソケットの `Client()`**: 未知（ゼロ値）。
- **`JSON(*any)`**: NaN を拒否する（決定 D-027 D3）。
- **`AbsoluteURL`**: Host ヘッダに依存する。TrustedHost の併用を推奨する。（理由: 要確認）

### 4.11 ルートパッケージ: レスポンス（P2-02）

- **ステータス 205**: 空ボディと `Content-Length: 0` を送る（Starlette は本文と長さを送る）。
- **不正なステータス**: 100〜999 の範囲外、または 101 以外の 1xx は、何も書かずにエラーにする。
- **Cookie**:
  - `Partitioned` はどのランタイムでも許可する（Starlette は Python 3.14 未満で ValueError）。
  - U+00FF を超える値は UTF-8 のまま出力する（Starlette は UnicodeEncodeError）。
  - `MaxAge<0` は `Max-Age=0` とする。
  - `expires` は `time.Time` で指定する（整数オフセットは不可）。
  - `path=None` は表現できない（空の Path は `/` になる）。
  - Path / Domain に `;`・制御文字・非 ASCII があると、その属性を落とす（net/http と同じ）。
  - `SetCookie` / `DeleteCookie` は不正な名前で panic する（Starlette の `CookieError`）。
  - `DeleteCookie` は `CookieSecure(true)` などのオプションで secure / httponly / samesite / partitioned を指定できる。既定は samesite=lax。
- **`JSONResponse` のキー順と float 書式**: `internal/jsonx` に従う（`encoding/json` 準拠。キーは昇順、`1.0` は `1`）。Python の `json.dumps` は挿入順と `1.0` を使うので異なる。（理由: 要確認）
- **バックグラウンドタスクの失敗・panic**: `*BackgroundError` として返す。レスポンスは配信済みなので、App 層はログに残すだけで接続は中断しない。

### 4.12 ルートパッケージ: App（P2-03）

- **`AddMiddleware`**: Build 後に呼ぶと panic する（Starlette の RuntimeError と同じ）。
- **title / version の必須検査**: `New` の assert ではなく、Build の集約エラー（`*BuildError`）で報告する。
- **デバッグページ**: Python のトレースバックではなく Go のスタックを表示する（見た目も Starlette と異なる）。
- **500 のあとの報告**: Starlette は例外を再 raise するが、Go は `internal/srverr` の Reporter（無ければ slog）に報告する。（理由: 要確認）
- **レスポンス開始後の panic**: 接続を中断する（`http.ErrAbortHandler`）。
- **コンストラクタ引数**: `middleware=`・`exception_handlers=`・`routes=`・`on_startup=`・`on_shutdown=`・`root_path=` に対応するオプションは無い。前の 2 つは `AddMiddleware` / `ExceptionHandler` で扱う。残りは deprecated（`root_path=` の `RootPath(string)` は v0.2 以降の候補。api-review.md §4.3 の C3）。`telemetry=` に当たるのは `fastapi.Telemetry(inst)` で、OpenTelemetry の実装は `telemetry` パッケージが提供する。

### 4.13 openapi（P4-01）

- **任意の文字列（`Schema`）**: `*string` で表す。nil は省略し、空文字は `""` として出力する（FastAPI は `Field(description="")` で空文字を出す）。
- **任意の文字列（他のモデル）**: 空なら省略する。FastAPI の型付きモデルは空文字を保持するが、生成器はルート単位の空の summary / description を落とす。
- **型付きか原辞書のままか**: pydantic の smart union に従う（`paths`・`responses`・`callbacks`）。`parameters` を持つ path item、AnyUrl 文字列、`dependentRequired` は原辞書のまま通る。このため `"minimum": 1.0` への変換は、`components.schemas` など型付きの文脈でだけ起きる。
- **未実装**:
  - EmailStr の検証と正規化。
  - AnyUrl の検証（FastAPI は不正な URL で例外になるが、Go は受理する。出力の正規化は近似）。
  - pydantic の lax 強制（数値文字列から int、bool と int の相互変換、set の重複除去、巨大整数）。
  - 空の `$ref` の表現。
  - `dependentRequired` の複数要素の順序（Python は集合）。
- **`Document.Info == nil`**: 検証エラーにせず、省略する。
- **`OAuthFlow`**: 4 種のフローを 1 つの構造体で表す。

### 4.14 schema（P1-02）

- **メンバー名**: `json` タグの無い struct のメンバーは、`encoding/json` の Go 名ではなく snake_case にする（`api.md` §4.1）。
- **スライス・マップへの数値制約**: gt / ge / lt / le / multiple_of を付けると Build 時にエラーになる。pydantic はビルド時には受理し、リクエスト時に TypeError で 500 になる。（理由: 要確認）
- **制約タグの適用先**: コンテナ自身に適用し、要素には適用しない。（理由: 要確認）

### 4.15 StaticFiles（P7-07）

- **`..` と `//` のセグメント**: Starlette は `normpath` で正規化して配信する（`/a/../b.txt` は `b.txt`、`/static//a.css` は 200）。Go は `..`・中間の空セグメント・先頭の余分な `/`・NUL・バックスラッシュ・不正な UTF-8 を 404 にする（html モードなら `404.html`）。（理由: パストラバーサル対策を単純にし、検証しやすくするため。バックスラッシュを含むファイル名は配信できない）
- **シンボリックリンク**: 既定（`FollowSymlinks(false)`）は `os.Root` で root 外へ出るリンクを 404 にする。絶対パスのターゲットを持つリンクは、ターゲットが root 内でも 404 になる（相対ターゲットなら通る）。Starlette は realpath で判定するため、絶対パスでも root 内なら通す。`FollowSymlinks(true)` は `os.DirFS` を使うため、プロセスが読めるどこへでも公開しうる。（理由: パストラバーサル対策を `os.Root` の保証に寄せるため）
- **エラー応答**: 404 / 405 / 401 / 403 の扱いは §4.64 に従う（App にマウントされたときは `RaiseHTTPException` を通して App の `HTTPException` ハンドラが応答し、Starlette と同じ。App の外で素の `http.Handler` として配信するときだけ、handler が直接プレーンテキストで書く）。想定外の FS エラーは 500 を書かずに panic する（App の ServerError 層が 500 にする。素の net/http では接続が切断される）。
- **ゼロ mtime の FS**（`embed.FS`、`MapFS` など）: Last-Modified / ETag には Handler 生成時刻を使う。`ModTime` オプションで固定できる。複数レプリカではビルド時刻を `ModTime` で渡す。（理由: mtime がゼロのままだと Last-Modified が 0001 年になり、ETag がサイズだけで決まって、同じサイズの内容変更で古い内容の 304 を返しうるため）
- **ディレクトリの検査**: Starlette と同じく最初のリクエストで 1 回だけ検査する。以後に `Dir` が消えたら 404 になる。`CheckDir(false)` で最初から無いときはサーバエラーになる。`New` は構築時に失敗すると panic する（Starlette は `RuntimeError`）。`Open` は error を返す。（理由: Starlette の `check_config` に合わせ、デプロイ中のディレクトリ入れ替えで panic しないため。`New` の panic は CLAUDE.md §3.7 の登録時のプログラミングエラー）
- **html モードの 307**: Location は絶対 URL。`(*App).Mount` 配下ではマウント前の完全パスを使う。`http.StripPrefix` や他のルータの下ではプレフィックスが落ちる。（Starlette は scope からマウント前を含む完全 URL を作るので、差が出るのは `StripPrefix` などマウント機構の外で使った場合のみ。理由: `Request.AbsoluteURL()` がマウント前の完全パスを使うため）
- **パッケージ配信**（`packages=`）: Python 固有のため対応しない。代わりに `Union(...)` と `FS(embed.FS)` を使う。（理由: Python パッケージに依存する機能のため）

### 4.16 include_router と raw ルート（P2-11、P2-10）

- **include の循環**: FastAPI ではアサーションで検出する。Go では `Build()` がエラーを返す。ダイヤモンド（同じルータを複数の親の下に include）は循環とみなさない。（理由: CLAUDE.md §3.7 のとおり、循環は横断的な定義エラーとして `Build()` がまとめて `error` で返すため）
- **`on_startup` / `on_shutdown` / `lifespan` のマージ**: 対象外。（理由: FastAPI Go のルータにそれらのオプションが無いため）
- **include の拡張**: include に `StrictContentType`・`ParallelDependencies` を渡せる（優先順位は同じスロット）。Webhooks ルータは別ルータを include でき、webhook としてドキュメント化される。（理由: FastAPI には無い Go の拡張で、他のオプションと同じ優先順位に置くため）
- **`Responses` の順序**: Go の map は無順序のため、1 回の `Responses(...)` 内のキーはソート順になる。レベル間の順序（外側が先、キーは最初の挿入位置を保つ）は FastAPI の `{**a, **b}` と同じにする。（理由: Go の map は無順序のため。同一呼び出し内のキー順のみ差が出る）
- **raw ルート**（`AddRoute`。Starlette の `Route` 相当）: FastAPI の `APIRouter.add_route` は Starlette のものであり、`APIRouter.prefix` を前置しない。Go も前置しない（P2-10 の初期実装から変更）。include の prefix（includer ルータの prefix + include の `Prefix`）だけが適用される。ルータ / include / App の `Dependencies`・`Tags` などの既定値も raw ルートは継承しない。（理由: FastAPI の挙動に合わせた。`.ref/fastapi/fastapi/routing.py` の `add_route`（2903-2918 行）と include のコンテキスト（1815-1822 行）で確認済み）

### 4.17 DI のプロバイダ（P3-01）

- **依存の欠落**: FastAPI は依存を関数に束縛するため「依存の欠落」は起きない。Go は型で識別するため、プロバイダも override も struct 依存の形も無い型が要求されると Build エラーになる（要求するルート / フィールドを列挙し、5 件を上限とする）。（理由: Go は依存を型で識別するため）
- **重複登録**: 同じ型を同じルータまたは App に 2 回 `Provide` すると Build エラーになる（最初の登録を残す）。`Override` は後勝ち。（理由: 型がキーなので、どちらを使うかが曖昧になる定義を Build で検出するため）
- **キーの同一性**: キーは厳密な型で区別する。`T` と `*T`、interface と実装型、名前付き型はすべて別のキーになる。（理由: 型が唯一のキーなので、`T` から `*T` への暗黙の変換は曖昧さを生むため。回避策は名前付き型）
- **`Override` の有効範囲**: App 全体に効き、Build を無効化せず、次のリクエストから有効になる。Override だけで Build が通る型は、`ClearOverride` 後に実行時に未解決になりうる。（理由: `Override` はテスト用の機能で、実行中の差し替えを許すため）

### 4.18 settings（P7-11）

- **map 値の `max_length`**: 保存済みエントリ数が上限を超えたら `too_long` になる（pydantic と同じ）。ただし `Load` は map のキーをバイト順で走査する（Python はドキュメント順）ため、不正な入力でどのエントリが先に保存されるかが異なりうる。（理由: `jsonx.Parse` が順序を持たない map を返すため）
- **制約エラーの `ctx`**: 境界は float フィールドでは float になる（`gt:"0"` は `gt: 0.0`）。`field_type` は map の場合 `Dictionary` になる。（理由: pydantic の出力に合わせた。golden で確認済み）
- **正規表現の文字クラス**: Go の RE2 では `\w`・`\d`・`\s` は ASCII のみだが、`schema` は pattern タグの `\w`・`\d`・`\s` を Unicode クラスに読み替える。（理由: 決定 D-027 D4）
- **`Secret`**: JSON / テキストのラウンドトリップで値は戻らない（`MarshalText` がマスクを書く）。（理由: 秘密の値を平文に戻す経路を作らないため）
- **`loc`**: 環境変数名を使う（意図的）。（理由: 設定の誤りは環境変数名で示すのが運用上分かりやすいため）
- **`.env` の方言**: Starlette の方言に従い、インラインコメント・エスケープ・複数行を持つが、`${VAR}` の展開は無い。（理由: Starlette の `Config` が読む `.env` の方言に合わせたため）

### 4.19 Pydantic のユニオン（P1-16、暫定。詳細は `docs/design/union.md` §9）

- **候補の形**: 入れ子の union、null 許容・any のメンバー、重複メンバーは Build エラーになる（pydantic は平坦化する）。（理由: Go の型では平坦化された union を表現できず、曖昧になるため。`docs/design/union.md` §9）
- **判別子**: 外部名（json 名）1 つだけを使う。tag は string / 整数の Literal のみ。callable の判別子、`Tag` による独自ラベル、union 単位の `custom_error_*` は未対応。（理由: 初期実装の範囲外。`docs/design/union.md` §9）
- **制約付きメンバー**: Python の `Annotated[str, Field(max_length=2)]` に相当するメンバーは書けない。（理由: 初期実装の範囲外。`docs/design/union.md` §9）
- **候補数**: 候補は 8 個まで。（理由: 初期実装の範囲。拡張する場合は `docs/design/union.md` §12 の案 D で追加できる）

### 4.20 schema の制約検証（P1-05、P1-06）
- **Duration の範囲外の入力**: `time.Duration` の範囲（約 ±292 年）を超える入力のエラー（D-027 D1）は元の入力を `input` に載せる。pydantic の timedelta にはこの上限が無いので対応する挙動が無い。制約（`gt` など）違反の `input` は pydantic と同じく秒の float。（理由: Go の `time.Duration` が int64 ナノ秒であるため）
- **ctx の境界**: 整数の境界が uint64 を超えるときは `*big.Int`。型の範囲より緩い境界（`int8` に `le:"1000"`）は型の範囲（`le: 127`）で報告する。
- **定義エラー**: 制約タグの誤り（整数への小数の境界、変換できない境界、コンパイルできない pattern）は `Compile` / `CompileField` が返す（fail fast。pydantic はモデル定義時に例外）。
- **JSON Schema フック**: `JSONSchemaer` が `map[string]any` を返すと `properties` / `default` 配下のキー順が失われる。順序が要るときは `*schema.Object`（順序を保つ）を返す（P1-07 で対応）。

### 4.21 uvicorn（P8-01、P8-03、P8-05。参照: `.ref/uvicorn/uvicorn/`）
- **`Server` ヘッダ**: 既定は `fastapi-go`（uvicorn は `uvicorn`）。`--header Server:X` は既定を置き換え、`--no-server-header` でも残る（uvicorn と同じ）。（理由: 偽の `uvicorn` を名乗るのは不正確なため。D-056）
- **既定ヘッダとハンドラのヘッダ**: uvicorn は `server`/`date`/`--header` を先頭に付けるだけで重複排除しない（アプリが同名を付けると 2 回送られる）。Go はハンドラが付けた名前を優先し、既定ヘッダは未設定のときだけ追加する。ヘッダ名は net/http の正規形（uvicorn は小文字）。
- **`ReadHeaderTimeout`**: 既定 10 秒（負で無効）。（理由: slowloris 対策の意図的な非互換。uvicorn にはヘッダ読み取りのタイムアウトが無い）タイムアウトした部分的なリクエストには net/http が 400 か 408 で応えるか、黙って閉じる。
- **keep-alive**: `TimeoutKeepAlive`（既定 5 秒）は `http.Server.IdleTimeout` に対応し、レスポンス完了後から数える（uvicorn の `on_response_complete` のタイマーと同じ）。負の値（uvicorn の `--timeout-keep-alive 0`）は keep-alive を無効にして `Connection: close` を送る。
- **ヘッダサイズ上限**: `H11MaxIncompleteEventSize` は `MaxHeaderBytes` に対応する（実効上限は net/http の 4 KiB の余裕を含む）。超過は 431（uvicorn の h11 は 400）。0 のときの既定は net/http の 1 MiB（uvicorn の h11 は 16 KiB、httptools は実質無制限）。
- **不正なリクエスト**: net/http の 400（本文 `400 Bad Request`）。uvicorn は `Invalid HTTP request received.` と警告ログ。リスナーを包まないと変更できない。
- **panic と未応答の 500**: ハンドラの panic でレスポンス開始前なら 500 `Internal Server Error`（`text/plain; charset=utf-8`、`Connection: close`、`Content-Length` 付き。uvicorn は chunked）で、古いヘッダは消す。スタックは ERROR ログにだけ出し、レスポンスには出さない。開始後は接続を切る。`http.ErrAbortHandler` は黙って再 panic する。ハンドラが何も書かずに戻ったら 500 とエラーログ（uvicorn の `ASGI callable returned without starting response.` と同じ。素の net/http は空の 200）。`WriteHeader` のみ・`Flush`・Hijack・クライアント切断後は対象外。
- **`Content-Length` の不一致**: 宣言より長い本文は `Write` が `http.ErrContentLength` を返し超過分は送らない（`Response content longer than Content-Length` をログ）。短い場合はハンドラ終了時にログして接続を閉じる。HEAD・204・304・1xx・`Transfer-Encoding` あり・切断後は検査しない。
- **`--fd`**: ソケットを dup し、元の記述子は Go が閉じる。uvicorn の `socket.fromfd` は元を閉じない。0〜2 は閉じない。
- **UDS**: 作成後に mode 0666 にする（既存ファイルは据え置き。uvicorn と同じ）。古いソケットは置き換えるが、ソケット以外のファイルは置き換えない。
- **ホスト名**: IP リテラルでない `Host`（`localhost` など）は名前解決し、重複を除いた全アドレス（127.0.0.1 と ::1）で待ち受ける（asyncio の `create_server` と同じ）。ポート 0 のときは最初のアドレスのポートを全アドレスで共有する（asyncio はアドレスごとに別ポート）。bind できない IPv6 アドレス（`EAFNOSUPPORT` / `EADDRNOTAVAIL`、unix のみ）は、他のアドレスが使えれば警告してスキップする（asyncio は `socket()` の失敗だけをスキップし、bind の失敗は起動失敗）。それ以外の bind エラーは起動失敗で、開いたリスナーを閉じる。（理由: IPv6 を無効にしたコンテナで起動できなくならないようにするため）
- **`--header` の検証**: 名前が HTTP のトークンでない、または値に CR / LF / NUL を含むと起動時に `ConfigError`。uvicorn は受理して最初のレスポンスで失敗または不正な出力になる。（理由: fail fast）
- **UDS とシンボリックリンク**: 古いソケットの検査と mode のコピーは `Lstat` を使い、シンボリックリンクは辿らず削除もしない（bind は失敗する。uvicorn は辿る）。`chmod` は bind 後にまだソケットであることを確認してから行う。systemd の `LISTEN_PID` / `LISTEN_FDS` / `LISTEN_FDNAMES` は PID が一致しなくても unset する（`sd_listen_fds` と同じ）。
- **WebSocket と graceful shutdown**: 対応済み。shutdown の開始時に、開いている WebSocket へ close 1012 を送る（uvicorn と同じ）。詳細と差は §4.61 の「WebSocket」と「WebSocket の `Shutdown(ctx, …)`」を参照。

### 4.22 パラメータとボディの束縛（P2-06、P2-07。参照: `.ref/fastapi/fastapi/dependencies/utils.py`、`routing.py`）
- **header の param model の extra**: net/http はヘッダの到着順を保持しないので、`extra_forbidden` のエラーは名前順（`Host` が先）になる（Python は到着順）。query / form / cookie の model は FastAPI と同じ初出順。`loc` は同一。
- **header の param model の `missing`**: エラーの `input`（model の入力 object）のキーは、名前をフィールド名から導出したメンバーでは kebab-case のリクエスト名になる（Python はアンダースコアのフィールド名）。`loc` は同一。
- **NaN / Infinity を含む JSON ボディ**: Go は `json_invalid`（D-027 D3）。Python の `json.loads` は受理し、FastAPI は描画できず 500 になる。
- **ボディ読み取り中の切断**: `ErrClientDisconnect` はリクエストを中止する（FastAPI は 400 `There was an error parsing the body`。相手が切断済みなので観測できない）。`*http.MaxBytesError` は 413 のために透過する（P5-02）。
- **multipart**: `Request.FormData` は P5-01 で `internal/multipart` に接続するまで `multipart/form-data` を 400 `There was an error parsing the body` で応える（暫定）。束縛そのものは実物の FastAPI の multipart golden で検証済み。Starlette 1.10 は空のファイル名のパートを空ファイルでなくテキストの `""` にし、束縛はその出力に従う。
- **テキスト項目にファイル**: そのフィールド自身の型のエラー（`int_type`、`string_type` など）になる。FastAPI の `input` は UploadFile の `__dict__` のダンプで、再現しない（`*UploadFile` が入る）。
- **検証エラー件数**: 上限なし（FastAPI と同じ）。巨大な配列の全要素が不正なとき、エラーと 422 の本文のサイズが入力の数十倍になりうる。上限は P5-02 / P13 でデコーダ内に設ける（R-13）。

### 4.23 Mount・Host・URL 生成（P2-12。参照: `.ref/starlette/starlette/routing.py`）
- **`URLPathFor` の戻り値**: `(URLPath, error)`（Starlette の `url_path_for` は `URLPath`（`host`/`protocol` を持つ str のサブクラス）を返す）。文字列では host と protocol を運べないため。`NoMatchFound` のパラメータ名は、Go の map に順序が無いのでソートして並べる（Starlette は kwargs の順）。エラー文言は `%q` で、通常の名前では Python と同じ。
- **マウントされた `*App` が見る `r.URL.Path`**: 全体のまま（ルーティングは `ci.path` と `rootPath`）。それ以外の `http.Handler` は剥がしたパスのコピーを受け取る（`http.StripPrefix` 相当。`RawPath` はクリア。元のリクエストは変更しない）。Starlette はどちらも scope の `path`/`root_path` で渡す。
- **sub-app の定義エラー**: 親の `Build` がマウントされた `*App`（`Host` に渡したものも）を `Build` し、エラーをマウントパス付きで集約する（`mounted app at "/v1/s": ...`。FastAPI は sub-app を独立に扱い、エラーは最初のリクエスト時）。sub-app のルータの後からの登録も親の次の `Build` に反映される。親の `Build` は sub-app を凍結する（以後の `AddMiddleware` は panic）。自分自身へのマウント（直接・間接）は Build エラー。親の `Startup`/`Shutdown` は sub-app の lifespan を起動しない（Starlette の `Mount` と同じ。必要なら呼び出し側が `sub.Startup` を呼ぶ）。リクエストの state は親の lifespan state のコピー。
- **`Name("")`**: 「名前なし」として扱う（Starlette の `Mount(name="")` は空文字を名前に持つ）。**`Mount("users")`（`/` で始まらない）**: Starlette は assert、Go は Build エラー（CLAUDE.md §3.7）。**`int` convertor に非数値**を `url_path_for` に渡すと、Starlette は `ValueError`、Go は `PathParamError`。
- **sub-app 内ミドルウェアによるパスの書き換え**: Starlette では `scope["path"]` の書き換えがルーティングに効くが、マウントされた `*App` では最初の Mount で固定した `ci.path` を使うため効かない（マウントされていない App では効く）。対応は P2-08 の後に判断する。
- **未実装**: `MaxBodySize` の mount への継承（FastAPI の `wrap_app_with_body_limit`）は P5-02。OpenAPI の `servers` / docs の `root_path` は P4。`--root-path` の uvicorn 側は P8-09。

### 4.24 依存グラフ（P3-02。参照: `.ref/fastapi/fastapi/dependencies/utils.py`、`routing.py`）
- **循環**: FastAPI は依存の循環で無限に再帰する。Go は Build エラー（`dependency cycle: *A -> *B -> *A`。型名の昇順で開始点を決める）。
- **スコープ規則**: FastAPI の `DependencyScopeError` と同じ規則を、明示スコープ（使用箇所のタグ / `DepScope`、なければ `ProvideScope`）で判定する（FastAPI の `Depends(scope=...)` に相当）。`ProvideValue` / `OverrideValue` は「lifespan は lifespan にだけ依存」の規則の対象外（固定値は解決するものが無い）。`Override` が `ProvideScope` を宣言しなければ置き換え元のスコープを引き継ぐ（Go 固有）。`ProvideScope(ScopeFunction)` を request スコープの cleanup 付きの親の子に付けるとエラー（FastAPI にはプロバイダ単位のスコープが無いので、素の `Depends(f)` では起きない）。
- **Build 後の Override で再コンパイルが失敗**したとき（スコープ違反など）は、リクエスト時に 500 とログ（FastAPI は request 時に `DependencyScopeError`）。
- **キャッシュとエラーの重複**: FastAPI と同じく、依存は使用ごとに再帰解決し、キャッシュ済みでもサブ依存のパラメータエラーは使用ごとに報告される（Q-02 の方針）。

### 4.25 JSON Schema の生成（P1-07。参照: `.ref/pydantic/pydantic/json_schema.py`、`.ref/fastapi/fastapi/_compat/v2.py`）
- **`[]byte`**: pydantic は `{type: string, format: binary}`。FastAPI は `{type: string, contentMediaType: application/octet-stream}` に上書きする。`schema` は pydantic の形が既定で、`WithFastAPIBytes()` で FastAPI の形。`contentEncoding: base64` は出さない（Go のモデルでは選べない）。
- **固定長整数の範囲**: 既定ではスキーマに出さない（pydantic の `int` に範囲は無い）。`WithIntegerRanges()` で `minimum` / `maximum` を足す。デコーダは範囲外を拒否する（D-027 D1）。
- **固定長配列 `[N]T`**: pydantic の位置指定タプル（`prefixItems` + `minItems` / `maxItems`）。N が 1024 超、または N × 要素のノード数が 4096 超（入れ子）のときは `items` + `minItems` / `maxItems` に落とす（Go のみの逸脱。巨大な出力を防ぐ）。
- **`$defs` の名前**: pydantic の `get_defs_ref` と remapping の移植（規則の全体は [`design/schema-naming.md`](design/schema-naming.md)。P1-14 で確定）。名前の素は `DefaultNamer`: 型名そのまま（パッケージは付けない）、ジェネリクスの型引数は Python 風に表示する（`string`→`str`、`[]T`→`list[T]`、`*T` / `Opt[T]`→`Union[T, NoneType]`、`Set[T]`→`set[T]`、`time.Time`→`datetime`、`Date`→`date`、`TimeOfDay`→`time`、`Email`→`EmailStr`、`HTTPURL`→`HttpUrl`、`AnyURL`→`AnyUrl`、無名 struct→`struct`。関数内の型の `·N` は除く。P1-23）。修飾名は pydantic の module ではなく Go の import path（`main` パッケージは `main__Item`。pydantic は `__main____Item`）。pydantic と違って**型引数の import パスも修飾する**（`Page[a.Item]` と `Page[b.Item]` は登録順に依存せず固定の名前。pydantic は出会った順に `__1` / `__2`）。同名・同パス（関数内の型。reflect は宣言した関数を返さない）は pydantic と同じく出会った順に番号を振る。複数 body の `Body_<id>` は FastAPI と同じ module `fastapi._compat.v2` を持つ（unique id が重複して衝突したときの `fastapi___compat__v2__Body_x__1`）。差の一覧は schema-naming.md §6（D1〜D4）。
- **再帰する名前付きのスライス / 配列 / マップ**（`type Tree map[string]Tree`）: `$defs` の定義と `$ref` にする（pydantic の再帰型エイリアスと byte 一致）。再帰しない名前付きの非 struct 型はインライン。常に定義になるのは名前付き struct と Enum 型だけ。
- **description**: モデルの description は空フィールドの `description` タグから。Go のドキュメントコメントは実行時に読めないので、pydantic の docstring 由来の description は出ない。Enum 型にも description は付かない。
- **既定値**: `Opt[T]` と必須でない `*T` は pydantic と同じく `default: null`（FastAPI の出力段階が null を除去する。P4）。float フィールドの `default` タグは書かれた文字列で int / float を区別する（`default:"1"` は `1`、`"1.0"` は `1.0`）。整数フィールドの `ge:"1.0"` のような小数形の境界は書かれたまま（`minimum: 1.0`）出す。検証側は整数に正規化する。
- **両モードで使う再帰モデル**: 自己参照の名前が違うので `-Input` / `-Output` に分かれる（pydantic も同じ）。
- **`$ref` の書き換え**: 定義名を変えるとき、pydantic の `remap_json_schema` と同じく `$ref` の値と、それと等しい任意の文字列（判別子の `mapping` の値など）を置き換える（実装は `remapRefs`）。
- **フック**: `JSONSchemaer` / `JSONSchemaExtender` の panic は error にする（pydantic は伝播する）。フックが返す値の入れ子は 128 段まで。
- **FastAPI 固有の後処理**は P4: 数値キーワードの float 化、`\f` での description の切り詰め、パラメータ / body の title、None の除去、Schema モデルのキー順、`UploadFile` の `format: binary`。date / time / decimal の Kind は無く何も出力しない（Union は P1-21）。`include_in_schema=false` のモデルフィールドは未対応。

### 4.26 uvicorn の CLI（P8-02。参照: `.ref/uvicorn/uvicorn/main.py`、click 8.5.1）
- **APP 引数なし**: `uvicorn.Main(handler)` はハンドラを直接受け取るので、`APP` 引数と `UVICORN_APP` は無い。位置引数は `Got unexpected extra argument (...)`（終了コード 2）。`--help` の usage 行は `Usage: <prog> [OPTIONS]`。それ以外の `--help` の本文は実物の uvicorn と同じ（golden）。
- **`--version`**: `Running uvicorn 0.54 with Go <ver> on <OS>`（実物は `with CPython <ver>`）。`uvicorn` パッケージは `fastapi` を import できず、fastapi-go のバージョン定数がまだ無いので、uvicorn 相当のバージョンを出す。バージョン定数を `uvicorn` の外に置いた後で fastapi-go のバージョンを出す（followup）。
- **値の検査**: `Config.Validate` が `--port`・`--fd` などの範囲を検査し、終了コード 2 にする（実物の uvicorn は検査しない）。float オプションの `nan` / `inf`、`int` の範囲を超える整数、ASCII 以外の Unicode の数字は拒否する（click / Python は受理する）。整数・小数は Python 風（`1_000`、` 5 `、`+5`、`.5`、`1e2`）を受理し、`0x10` は拒否。
- **環境変数**: `WEB_CONCURRENCY=""` は未設定扱い（Python の `int("")` は例外）。`--env-file` は設定済みの変数を上書きしない（空でも。python-dotenv の `override=False`）。`--env-file` 内の `UVICORN_*` はオプションの解析に効かない（uvicorn は先に解析するため）。`--env-file` の方言は python-dotenv（`settings` の Starlette 方言とは別実装）。
- **受理して無視するフラグ**: `--loop`、`--http`、`--app-dir`、`--factory`、`--reset-contextvars`（Python 固有）。`--interface wsgi` は拒否。
- **未実装のオプション**: なし（P8-13 の時点。`--reload` は P8-11、`--workers` は P8-10、`--http2`・`--ssl-*`・`--timeout-lame-duck`・`--limit-*` は P8-07・P8-04・P8-06 で実装済み）。全オプションの対応表は §4.26b。`--reload --workers 2` は uvicorn と同じく reloader になり、`"workers" flag is ignored when reloading is enabled.` を警告する。
- **`--help` の本文は 3 つの説明だけ Go 用**（P8-14）: `--reload-include`・`--reload-exclude`（Go の既定の `*.go` `go.mod` `go.sum` `go.work` と `.*` `*_test.go` `.sw.*` `~*`。watchfiles の記述なし）と `--ssl-ciphers`（Go の `crypto/tls` の既定。OpenSSL の既定の記述なし）。残りは実物の uvicorn の文言のまま（golden。テストは `renderHelp(prog, true)` で uvicorn の文言と全文一致を検査し、`option.goHelp` が差の唯一の場所）。`--ssl-version`・`--ssl-cert-reqs` の「stdlib ssl module」などの Python 風の文言は残る。
- **`uvicorn.Main` の godoc**は P8-14 で直した（全オプション実装済み、Python 固有のフラグだけ受理して無視、PID 1 の終了コード）。

### 4.26a uvicorn のリロード（P8-11。参照: `.ref/uvicorn/uvicorn/supervisors/basereload.py`・`statreload.py`・`watchfilesreload.py`、`config.py:resolve_reload_patterns`）
- **再ビルドする**: コンパイル言語なので、変更を見つけたら `go build -o <tmp>/app-N .`（`ReloadTarget.Build` で差し替え）で作り直したバイナリを子にする（uvicorn は同じ Python コードを再 import するだけ）。ビルド中は古い子が配信を続け、ビルドが失敗したら古い子を残してコンパイラの出力をログに出す（uvicorn には無い）。unix のみ（Windows は `--reload` で `*ConfigError`）。`Config.Listener` とは併用できない（`--workers` と同じ）。
- **監視はポーリングのみ**: watchfiles（OS の通知）は使わない。ログの名前は uvicorn の StatReload と同じ（`using StatReload`）。ただし StatReload と違い、**追加・削除したファイルも変更**として扱う（watchfiles と同じ）。ポーリング間隔は `--reload-delay`（0.25 秒。最小 10ms）。変更が止まるまで（変更が無かったポーリングが 1 回あるまで）待ってから再起動する（watchfiles の debounce 相当）。大きなツリーでは毎回歩くので、`--reload-dir` で絞ること。
- **フィルタの既定値が Go 用**: include は `*.go` `go.mod` `go.sum` `go.work`（uvicorn は `*.py`）、exclude は `.*` `*_test.go` `.sw.*` `~*`（uvicorn は `.*` `.py[cod]` `.sw.*` `~*`）。テストファイルの変更では再起動しない（`--reload-include '*_test.go'` で戻せる）。隠しディレクトリ（`.git` など）と `node_modules` は歩かない（uvicorn / watchfiles は歩く）。
- **`--reload-exclude` のディレクトリ**は cwd からの相対でも効く（uvicorn は相対パスのまま絶対パスの `parents` と比べるので効かない）。`Path.match` の細部は `path.Match` で再現する（`[!seq]` は `[^seq]` に読み替える。`\` はエスケープになる。`**` は `*` と同じ。glob は `**` の再帰をしない）。
- **子が終了しても自動では再起動しない**（uvicorn と同じ）。終了コードをログに出して次の変更を待つ。待つ間もソケットは親が持つので、接続は拒否されずバックログに積まれる。
- **SIGHUP** は変更なしで再ビルド・再起動する（uvicorn の reloader にこの処理は無い。`--workers` の SIGHUP との対称）。
- **graceful shutdown の `freshGrace`**（`--workers` と `--reload` の子の入れ替えで、バックログに積まれた要求を落とさないための Go の追加。uvicorn には無い）: 停止はまずリスナーを閉じ、その後に、受け付け済みでまだ最初のリクエストを読み終えていない接続（net/http の `StateNew`。リクエストヘッダが全部届くまで）を**最大 250ms** 待つ。`StateNew` のまま何も送らない（またはヘッダを途中までしか送らない）接続が 1 本あると、停止が最大 250ms 遅れる。`--timeout-graceful-shutdown 0`（待たない指定）でも、この待ちは行う（強制終了、または 2 回目の SIGINT でだけ中断する）。通常の接続（リクエスト済み・キープアライブ待ち・閉じた接続）は待たない。
- **ビルドの出力先は `os.TempDir()`**（`fastapi-go-reload-*` ディレクトリ。終了時に消す）。`/tmp` が `noexec` のマウントだと子を起動できないので、`TMPDIR` で実行できるディレクトリに変える。
- **worker の中で `uvicorn.Reload` を呼ぶと `*ConfigError`**（reloader や supervisor が起動したプロセスから reloader を起動すると、再ビルドと再起動が連鎖するため。uvicorn に相当する状況は無い）。`Reload` は `Config.Reload` を自動で true にする（`ReloadDirs` だけ指定しても "will not reload" の警告は出ない。`Workers > 1` なら "workers flag is ignored" を出す）。

### 4.26b uvicorn の全 CLI オプションの対応表（P8-13。参照: `.ref/uvicorn/uvicorn/main.py`、`uvicorn/options.go` の `optionTable`）
`uvicorn.Main` / `ParseFlags` が受け付けるフラグは uvicorn 0.54 のものと同じ（`uvicorn --help` の golden と双方向に突き合わせる。`cli_test.go`）。環境変数は `UVICORN_<パラメータ名>`（`--reload-dir` は `UVICORN_RELOAD_DIRS`、`--header` は `UVICORN_HEADERS`）。公開ドキュメントは `site/docs/en/deployment/server-settings.md`。「同じ」は意味・既定値とも uvicorn と同じこと。

| uvicorn のオプション | Go での扱い（`Config` のフィールド） | 差異・備考 |
|---|---|---|
| `APP`（位置引数）、`UVICORN_APP` | なし | `uvicorn.Main(h)` はハンドラを直接受け取る。位置引数は `Got unexpected extra argument` で終了コード 2 |
| `--host` `--port` `--uds` `--fd` `--backlog` | `Host` `Port`（0 は `EphemeralPort`）`UDS` `FD *int` `Backlog` | 同じ。リスナの選択順は `Listener` > `FD` > `UDS` > `SystemdActivation` > `Host`/`Port`。`--fd` は dup して元を閉じる（§4.21） |
| `--reload` `--reload-dir` `--reload-include` `--reload-exclude` `--reload-delay` | `Reload` `ReloadDirs` `ReloadIncludes` `ReloadExcludes` `ReloadDelay` | 再ビルドして子を差し替える。ポーリングのみ（watchfiles なし）、Unix のみ、既定の include/exclude が Go 用（§4.26a） |
| `--workers`（`WEB_CONCURRENCY`） | `Workers` | 2 以上で supervisor（Unix のみ。§4.61）。`--reload` と併用すると警告して reloader |
| `--loop` | なし（受理して無視） | イベントループが無い。値は検査しない |
| `--http` | なし（受理して無視） | `net/http` なので h11・httptools・zttp の選択が無い。値は検査しない |
| `--http2` | `HTTP2` | `--http zttp` を要求しない。TLS は ALPN の h2、平文は prior knowledge の h2c。`Upgrade: h2c` は非対応（§4.32） |
| `--ws` | `WS` | `auto`・`none` と互換名（`websockets` `websockets-sansio` `wsproto`）。互換名はすべて Go の実装を指す。`none` はアップグレードを断る |
| `--ws-max-size` `--ws-max-queue` `--ws-ping-interval` `--ws-ping-timeout` `--ws-per-message-deflate` | `WSMaxSize` `WSMaxQueue` `WSPingInterval` `WSPingTimeout` `NoWSPerMessageDeflate` | ping の 0 は既定（20 秒）、負で無効（§4.61）。接続ごとに適用（P9-08） |
| `--lifespan` | `Lifespan` | 同じ（`auto` はハンドラが `Lifespan` を実装していれば on） |
| `--interface` | なし | `auto`・`asgi3` は受理して無視。`wsgi` は `ConfigError`（Go に WSGI は無い） |
| `--env-file` | `EnvFile` | python-dotenv 相当の独自実装。設定済みの変数は上書きしない（§4.26）。フラグ経由は存在するファイルのみ（`kPath`） |
| `--log-config` `--log-level` `--access-log` `--use-colors` | `LogConfig` `LogLevel` `NoAccessLog` `UseColors *bool` | `--log-config` は JSON のみ・`dictConfig` の部分集合（§4.49）。ログ形式は golden で一致 |
| `--proxy-headers` `--forwarded-allow-ips`（`FORWARDED_ALLOW_IPS`） | `NoProxyHeaders` `ForwardedAllowIPs` | 同じ。`*` はテキスト全体が `*` のときだけ全員を信頼（§4.61） |
| `--root-path` | `RootPath` | 同じ。`FastAPI(root_path=)` に当たる App オプションは無い（サーバ由来のみ） |
| `--server-header` `--date-header` `--header` | `NoServerHeader` `NoDateHeader` `Headers` | 既定の `Server` は `fastapi-go`。ハンドラが付けた同名ヘッダを優先して重複させない。`--header` は起動時に検証（§4.21） |
| `--limit-concurrency` `--limit-max-requests` `--limit-max-requests-jitter` `--limit-connection-max-age` | `LimitConcurrency` `LimitMaxRequests` `LimitMaxRequestsJitter` `LimitConnectionMaxAge` | 数え方が違う（リクエスト数。0 は無制限）。HTTP/2 の GOAWAY の送り方が違う（§4.49） |
| `--timeout-keep-alive` `--timeout-graceful-shutdown` `--timeout-lame-duck` `--timeout-worker-healthcheck` | `TimeoutKeepAlive` `TimeoutGracefulShutdown` `TimeoutLameDuck` `TimeoutWorkerHealthcheck` | 秒（`Config` は `Duration`。ゼロ値は既定、負は 0 秒）。graceful の 0 は、フラグでは待たない、`Config` では無期限（§4.43） |
| `--ssl-keyfile` `--ssl-certfile` `--ssl-keyfile-password` `--ssl-version` `--ssl-cert-reqs` `--ssl-ca-certs` `--ssl-ciphers` | `SSLKeyfile` `SSLCertfile` `SSLKeyfilePassword` `SSLVersion` `SSLCertReqs` `SSLCACerts` `SSLCiphers` | `crypto/tls` に写像。証明書なしの他の `--ssl-*` は `Validate` のエラー（uvicorn は無視して平文）。暗号スイートは Go の TLS 1.2 の部分集合（§4.32） |
| `--h11-max-incomplete-event-size` | `H11MaxIncompleteEventSize` | `MaxHeaderBytes`。0 は 1 MiB、超過は 431（§4.21） |
| `--app-dir` | なし（受理して無視） | import パスが無い |
| `--factory` | なし（受理して無視） | `main` がアプリを作る |
| `--reset-contextvars` | なし（受理して無視） | ContextVar が無い。リクエストごとに `context.Context` |
| `--version` `--help` | 同じ | `--version` は `Running uvicorn 0.54 with Go <ver> on <OS>`（§4.26） |

- **フラグを持たない Go の追加フィールド**: `ReadHeaderTimeout`（既定 10 秒。§4.21）、`Listener`、`SystemdActivation`、`Signals`、`LogWriter`、`AccessLogWriter`、`TLSConfigFactory`（`ssl_context_factory`）、`TimeoutNotify`・`CallbackNotify`（gunicorn のハートビート）。
- **Go に不要な uvicorn 側の項目**（コード・フラグとも）: `--loop`・`--http`・`--interface`・`--app-dir`・`--factory`・`--reset-contextvars`・`APP`。理由は表のとおりで、Python のプロセスモデル（イベントループ、HTTP パーサの選択、import 文字列、ContextVar）にだけ意味がある。
- **`fastapi-go dev` / `run`**（`docs/design/cli.md`）が `--` の後に渡すのは、この表のフラグ。

### 4.27 リクエストのパイプライン（P2-08。参照: `.ref/fastapi/fastapi/routing.py`）
- **204 / 304 / 205**: 204 と 304 はレスポンスクラスの `Content-Type`（JSON なら `application/json`）を出し、`Content-Length` は付けない（FastAPI の実際の挙動）。205 は本文を空にして `Content-Length: 0`（FastAPI は捨てた本文の元のサイズを `Content-Length` に残す）。
- **不正な UTF-8 の生本文**が 422 の `input` になるとき: Go は U+FFFD に置換して 422 を返す。FastAPI は `jsonable_encoder` が decode できず 500 になる（fuzz で発見）。
- **レスポンスの検証**（`respValidate`）: 制約タグ・enum タグ・`Validate` を持つ型は、JSON に書き出して decoder に通し直す。このため `Opt` の未設定や `omitempty` 付きの必須フィールドで誤検出の可能性がある。制約もフックも無く型が同じなら検証しない（コストゼロ）。
- **ステータス**: 100〜199（101 以外）、範囲外（< 100、> 999）は、書き込み前に 500。
- **`HTTPException` の既定 detail**は Python の `http.HTTPStatus` の phrase（413 `Content Too Large`、414、416、418 `I'm a Teapot`、422 `Unprocessable Content` は net/http と異なる）。
- **413**: 暫定で `{"detail":"Content Too Large"}`。本実装は P5-02。
- **`response_model` のオプション**（include / exclude / exclude_*）は、response model が無いときは無視される（FastAPI と同じ）。
- **本文が UTF-16 の BOM で始まる JSON**: Python は UTF-16 と判定して 422 `json_invalid`、Go は 400（`internal/params/bind_body.go` の対応が必要。followup）。
- **`iter.Seq` の結果**は未実装（P5-06）。現状は 500 とエラー報告。
- **`App.Shutdown` の順序**（P2-08 のレビュー対応）: 実行中の Background タスクの完了を待ってから lifespan の shutdown を実行する（uvicorn と同じ）。`Shutdown` の ctx の期限が来たらタスクを取り消す。
- **Enum 型の検証**: 結果が enum の定義外の値なら `ResponseValidationError`（500）。FastAPI はモデルのインスタンスを再検証しないが、Go の型は構築時に検証されないのでその分を補う。
- **`response_model_by_alias`** に相当するルートオプションは無い（followup）。
- **注入した `*Response` が `Content-Type` / `Content-Length` を持つ**とき、FastAPI は同名ヘッダを 2 本出す。Go は 1 本で、注入した側が優先する。
- **`NaN` を含む検証型**（制約・`Validate`・Enum を持つ型）は 500。FastAPI は NaN を通し null で出力する。
- **`omitempty` / `omitzero`**: 検証は `schema.ForValidation()`（これらを無視して全メンバーを書く）で行うので、ゼロ値の必須フィールドで誤検出しない。出力 JSON は従来どおりこれらのメンバーを省く（Python に無い Go の概念）。`Opt` の未設定は検証では未設定扱いで、必須タグ付きなら `missing`。
- **不正な最終ステータス**（`HTTPException` の 0、1xx（101 以外）、999 超）は、何も書く前に 500。
- **カスタム `Render`** に渡す content は順序を保つ `*schema.Object`（FastAPI の dict の挿入順）。
- **クライアント切断**: 書き込みの失敗（`EPIPE`、`ECONNRESET`、`net.ErrClosed`、`http.ErrAbortHandler`）は、リクエストの ctx がまだ生きていても切断として扱い、ServerError 層に報告しない。

### 4.28 依存のソルバ（P3-03。参照: `.ref/fastapi/fastapi/dependencies/utils.py`）
- **依存の順序**: FastAPI は app → include → ルータ → ルートの順（golden で確認）。Go のグラフも同じ。
- **Q-02（再現する）**: キャッシュ済みの共有依存でも、そのパラメータのエラーは使用ごとに報告される。検証エラーのある依存は実行しないが、その兄弟は実行する。プロバイダや `Resolve` フックの `error` は即座にリクエストを止め、先に集めた検証エラーより優先される（`*HTTPException` は通常のエラー応答）。パニックは捕捉せず ServerError 層へ伝播する。
- **lifespan スコープのノード**は、P3-05 までは通常のノードと同じくリクエストごとに解決する。Cleanup は保持するだけで、実行は P3-04。

### 4.29 form と file（P5-01。参照: `.ref/starlette/starlette/formparsers.py`、`requests.py`）
- ハンドラ内の `Request.FormData()` は、ルートに Form / File パラメータが無くても**ルートの `form_limits`** を使う（FastAPI の `request.form()` は既定値）。
- アップロードされたファイルは最後の Background タスクが終わるまで開いたまま（FastAPI の `file_stack` と同じ）。タスクが無ければハンドラの終了時に閉じる。
- `form_limits` は同じキーなら include の呼び出しよりルータ自身の値が勝つ（FastAPI と同じ。golden で確認）。
- `UploadFile` の退避の閾値: ちょうど 1 MiB はメモリ、1 MiB + 1 は一時ファイル（`SpooledTemporaryFile` と同じ）。

### 4.30 例外とハンドラ（P2-09。参照: `.ref/starlette/starlette/middleware/exceptions.py`、`errors.py`、`.ref/fastapi/fastapi/exception_handlers.py`）
- **`StatusExceptionHandler(app, 500, h)`** は `HTTPException(500)` だけを扱う（Starlette では key 500 は ServerError のハンドラ）。パニックと未処理のエラーは `ExceptionHandler[error]`。
- **型ハンドラの照合順**: 登録順（既定のハンドラが先）で `errors.As`（Starlette は MRO の最も特異なクラス）。ラップされたエラーと interface にも一致する。
- **204 / 304 のボディ**: カスタムハンドラが 204 / 304 にボディを返しても net/http は送れない（Python は送る）。
- **`HTTPException` のリテラル**は `Detail` が nil のまま（扱われるときに phrase になる）。`NewHTTPException` は Starlette の `__init__` と同じく phrase を入れる。
- **debug のトレースバック**は Go のスタック（HTML の構造と CSS は Starlette に合わせる）。`ExceptionHandler[error]` が受ける panic 値は、error でなければ `panic: ...` のエラーにする。
- **WebSocket の例外ハンドラ**のカスタム登録は P9-05 まで未対応（既定は接続を閉じる: accept 前は 403、後は code と reason）。
- **`RequestValidationError.Body`** は JSON オブジェクトなら `*schema.Object`（キー順を保つ）。
- **404 / 405 は例外層を通る**ため panic と recover になる（約 700〜850 ns、14〜17 allocs。以前の直接書き込みは約 100 ns）。hello は 8 allocs/op のまま。

### 4.31 レビュー対応の追記（P3-03、P5-01、P2-09）
- **ソルバ**: `SecurityScopes.Scopes` は依存ごとのコピーで、プロバイダが自由に変更してよい。キャッシュヒットは再 bind しない（エラーは出ないので観測できる出力は FastAPI と同じ）。interface 型のプロバイダが nil を返したときはフィールドをゼロ値のままにする。ソルバは `Authenticate` を暫定で呼ぶ（P6 まで）。Build 後の `Override` でグラフが壊れるとそのリクエストは 500（問題をログに出す）。`Override` を解除すれば次のリクエストから動く。
- **form**: ルートが例外で終わる（422、400 など）と、アップロードされたファイルは例外ハンドラが走る前に閉じられる（FastAPI はレスポンスの後に閉じる）。カスタムの `RequestValidationError` ハンドラは `Body`（`FormData`）の `UploadFile` を読めない（テキストのフィールドは読める）。P3-04 の「リクエスト終了時の cleanup」に統合して解消する。spool の I/O 失敗（ENOSPC、EMFILE）はクライアントには 400（FastAPI と同じ）だが、サーバ側にも報告する。ハンドラ内で `FormData()` を呼んだフォームも、Background タスクが終わるまで開いたまま。アップロードの資源（fd・メモリ・ディスク）の既定上限は FastAPI と同じ（1000 ファイル / 1000 フィールド / 1 MiB の text パート。1 ファイルのサイズ上限なし）で、フォームは依存（セキュリティを含む）より前に解析されるため、アップロードのルートには `MaxBodySize`（P5-02）の設定を勧める。
- **例外ハンドラ**: FastAPI の `HTTPException` と Starlette の `HTTPException` は Go では 1 つの型で、`ExceptionHandler[*HTTPException]` はルータ自身の 404 / 405 も扱う（FastAPI では `fastapi.HTTPException` のハンドラはルータの 404 / 405 に効かない）。ルータの 404 / 405 だけを変えるなら `StatusExceptionHandler(404 または 405)`。照合はエラーのチェーンを外側から 1 段ずつ辿り、各段で（ステータス別 → 型別の登録順）を型アサーションで調べて最初の一致（Starlette は例外自身のクラスの MRO）。広い interface を先に登録すると後の特異なハンドラが隠れる。`StatusExceptionHandler(app, 500, h)` は `HTTPException(500)` のハンドラであり、同時に server-error ハンドラでもある（panic や未処理のエラーでは合成した `HTTPException(500)` を受け取る）。404 / 405 の高速パス: 404 / 405 のステータス別ハンドラも `*HTTPException` のユーザーの型ハンドラも無いときは、既定ハンドラとバイト同一のレスポンスを直接書く。WebSocket の close の reason は 123 バイトに切り詰め、送れないコードは 1011 にフォールバックする。

### 4.32 TLS と HTTP/2（P8-07。参照: `.ref/uvicorn/uvicorn/config.py`）
- **`--ssl-ciphers`**: `crypto/tls` が配信できる TLS 1.2 以下の 17 スイートだけ選べる（DHE・CCM・ARIA・Camellia・PSK・RC4・3DES は不可）。TLS 1.3 のスイートは設定不可。Go は順序を無視する。`@SECLEVEL=n` は構文を検証するが効果なし。未知の名前は OpenSSL と同じく無視するが Go は警告も出す。1 つも選べなければ起動エラー。**指定しないときは Go の既定**（Python の既定は DHE や CBC-SHA256 を含む）。構文は OpenSSL 3.0.16（`ciphers(1)`）に合わせた（`uvicorn/testdata/ssl_ciphers.golden.json` に Python の `set_ciphers` との 100 件超の突き合わせ）。
- **`--ssl-version`**: 2 と 17（既定）は TLS 1.2 以上。3・4・5 は「その版だけ」（TLS 1.0/1.1/1.2）。16 は 17 と同じ扱いで、`--ssl-cert-reqs 0` との併用はエラー（Python と同じ）。
- **`--ssl-cert-reqs`**: 0/1/2 は `NoClientCert`/`VerifyClientCertIfGiven`/`RequireAndVerifyClientCert`。クライアント証明書は `--ssl-ca-certs` だけで検証する（無ければ空のプール。システムの CA は使わない）。
- **暗号化された鍵**（`--ssl-keyfile-password`）: PKCS#8 の PBES2/PBKDF2（HMAC-SHA1/224/256/384/512、AES-128/192/256-CBC・3DES-CBC）と従来の PEM 暗号化に対応（標準ライブラリのみ）。scrypt と PKCS#12 の PBES1 は起動エラー。パスワード無しの暗号化鍵はエラー（OpenSSL は端末で入力を求める）。暗号化されていない鍵のパスワードは無視（OpenSSL と同じ）。
- **TLS の設定エラー**は `Run` が `*ConfigError`（`--ssl-*`）を返す。`Main` は `Error: Invalid value for '--ssl-...'` と終了コード 1。証明書のホットリロード（SIGHUP）は対象外。
- **HTTP/2**: 既定はオフ（TLS でも。uvicorn と同じ）。`--http2` か `HTTP2Requirer`（D-063）で、TLS は ALPN の h2、平文は prior knowledge の h2c（Go の拡張。uvicorn は zttp 限定）。`Upgrade: h2c` は非対応。TLS が h2 を許さない設定では、`--http2` は警告して HTTP/1.1 に落ち、`HTTP2Requirer` は起動エラー。設定は `MaxConcurrentStreams` 250、`MaxReadFrameSize` 1 MiB、`SendPingTimeout` 30 秒、`PingTimeout` 15 秒（ping のタイムアウトは Go の追加）。`http.Hijacker` は HTTP/2 では使えない。
- **`httpguard` と HTTP/2**: `Content-Length` 超過は HTTP/1.1 と同じエラーとログ。500 に `Connection: close` を付けない（付けると接続が閉じる）。early hints（103）と trailers は 4 構成（h1、h2c、TLS-h1、TLS-h2）で確認済み。103 だけで戻ると 500。

### 4.33 OpenAPI の生成（P4-02。参照: `.ref/fastapi/fastapi/openapi/utils.py`）
- `Description` は最初の改ページ（`\f`）で切って strip する。components の定義の description も同様。
- Go の map に順序が無いので、`OpenAPIExtra` と `ResponseSpec` の `Content` / `Extra` のキーはソートする。順序が要るときは `*openapi.Map[any]` を渡す（FastAPI がパス項目をそのまま保つ箇所でだけ差が出る）。
- 複数メソッドのルートの operation は登録順（FastAPI は `set` なので順序は不定）。
- パラメータとボディの `style` / `explode` は未対応（タグが無い）。`openapi_examples`（名前付きの examples）は `BodyExamples`・`ParameterExamples` で指定する（`tutorial/schema-extra-example`）。multi-parameter のボディに含まれる form model は `$ref` のプロパティとして書く（FastAPI の `_apply_form_body_schema` は未移植）。`include_in_schema=false` のモデルフィールドは未対応。`ResponseClass[RedirectResponse]`（既定 307）は表現できない（`RedirectResponse` が `ResponseClassType` でない）。
- 生成は Build 時（`OpenAPIURL` が空でないとき）なので、生成できないスキーマは Build エラー（FastAPI は最初の `/openapi.json` で失敗）。`OpenAPIURL("")` のときは最初の `OpenAPI()` で遅延生成。
- `root_path` があり `servers` が無いとき、FastAPI はドキュメントの末尾に `servers` を足す。`openAPIForRootPath` が JSON のバイト列で同じ順序を再現する。
- コールバックのルートは 422 の定義と security scheme を落とし、隠したコールバックのルートも空のパス項目として残る（FastAPI と同じ）。header パラメータの title: 単独の header は `User-Agent` のようにハイフン付きの別名、param model のメンバーは snake_case の名前。フィールドのスキーマのキー順は pydantic に合わせて `default` を最後にする。
- 実物の FastAPI の 27 アプリ（キー順まで byte 一致）で検証。P2-15 の 24 ページ（152 バリアント）との比較は P2-15 で済み（`compat/cases/`）、一括比較は P4-07 で行う。

### 4.34 セキュリティの基盤（P6-01。参照: `.ref/fastapi/fastapi/security/`）
- Go にはサブクラスが無いので、`make_not_authenticated_error` の上書きは各スキームの `NotAuthenticatedError func() *HTTPException` フィールドで表す（403 に戻す how-to などを再現できる）。
- `DisableAutoError` のとき `APIKeyHeader` はゼロ値の `T`（`""`）を渡す（None の代わり）。FastAPI も空のヘッダを欠損として扱うので観測できる挙動は同じ。スキームの description が空文字（非 nil）のとき OpenAPI では省略する（Go は `""` と None を区別できない）。
- Authorization ヘッダの値は Go の文字列（バイト）として扱い、latin-1 でデコードしない。生の 0xA0 バイト（latin-1 の NBSP）は `GetAuthorizationSchemeParam` で strip されない（UTF-8 の NBSP などは Python と同じ）。
- OpenAPI の `security` と `securitySchemes` は、Override なしでコンパイルしたグラフから作る（FastAPI の文書は `dependency_overrides` を無視する）。同じスキーム名を 2 つの異なるスキーム（`reflect.DeepEqual` で異なる Object）が使うと **Build エラー**（FastAPI は黙って最後を採用。意図的な非互換。P6-05。同じ Object は FastAPI 同様にマージ。callback ルートは検査しない）。
- `core.SecuritySchemeObject` のエイリアス先は `map[string]any` から `openapi.SecurityScheme` に変わった（キー順のため）。

### 4.35 yield 依存のクリーンアップ（P3-04。参照: `.ref/fastapi/fastapi/dependencies/utils.py`、`routing.py`）
- **握りつぶせない（C-3）**: FastAPI は yield 依存が `HTTPException` を握りつぶすと `UnboundLocalError` で 500 になる。Go では握りつぶせないので元の `HTTPException` で応える（golden の `/y/swallow_http` は 404）。握りつぶした一般の例外は両方とも 500。
- **cleanup が受け取るもの**: 成功なら nil、失敗ならそのエラー（panic 値が error ならそのまま、それ以外は `*srverr.PanicError`）。クライアントの切断では `ErrClientDisconnect`。Background が失敗したら最初の失敗。**返したエラー**が別のものなら元のエラーを置き換える（例外層は新しいエラーだけを見る。メッセージには置き換えた元のエラーが残る）。nil か同じエラーなら何も変えない。
- **実行の時点**: function スコープは本文を書く直前、request スコープは書き込みと flush の後（Background があれば最後のタスクの後）。失敗時は `ServeHTTP` の defer で両方を、例外層が応答する前に実行する。アップロードされたファイルは request スコープの cleanup の後に閉じる（失敗時は例外ハンドラが応答した後。P5-01 レビューの項目を解消）。
- **Background が無いときの request スコープ**は、ハンドラの goroutine で同期的に実行する（flush は Content-Length のあるレスポンスだけ）。keep-alive の次のリクエストか chunked の終端はその cleanup を待つ（uvicorn はレスポンスが先に完了する）。
- 1 つの段の中で後の cleanup が見るのは `errors.Join(new, old)`（`errors.As` で古いエラーも見つかる）。Python では後の exit は最新の例外だけを見る。
- 送信後の request スコープ cleanup の失敗は報告・ログされ、接続は中止しない。書き込み中の切断では cleanup は nil を受け取る（uvicorn は切断後の送信を無視する）。lifespan スコープの依存は P3-05 まで、request スコープとして扱う。WebSocket ルートはまだ依存を解決しない。

### 4.36 TestClient（P2-13。参照: `.ref/starlette/starlette/testclient.py`）
- lifespan は `fastapitest.New` で**既定で動く**（Starlette は `with TestClient(app)` のときだけ）。`NoLifespan()` で止められる。同じ App のクライアントは lifespan を共有する（最初の `New` が起動、最後の `Close` が停止。`App.Startup` が二重呼び出しをエラーにするため）。
- サーバ例外は再送出でなく `t.Fatalf`（スタック付き）。テストの goroutine から呼ぶ必要がある。`RaiseServerExceptions(false)` なら 500 を返し `Response.ServerErrors` で見られる。
- Cookie の `Domain=testserver.local` は Go の cookiejar が拒否する（Python の `http.cookiejar` は RFC 2965 の `.local` 付加で受理）。`testserver` は受理し、`localhost` と `example.com` は拒否（Starlette と同じ）。
- マルチパートのヘッダ値のエスケープは httpx に合わせる（`"` は `%22`、`\` は `\\`、制御文字は `%XX`。ESC もエスケープする）。ハンドラが何も書かずに戻ると空の 200（Starlette は "did not receive any response" で失敗）。`Content-Length` と `Date` は自動で付けない。`Content-Type` は net/http と同じくスニッフする。
- `App.WaitBackground(ctx)`（新しい公開 API）は App 全体のタスクを待つ（Starlette はそのリクエスト自身のタスクだけ）。WebSocket のクライアントは P9-06 で `fastapitest.WebSocketConnect`（インメモリ）として実装した。
- **（P8-07 のレビュー対応）** ssl オプション（`--ssl-cert-reqs`、`--ssl-ca-certs`、`--ssl-ciphers`、`--ssl-version`（17 以外）、`--ssl-keyfile-password`）を証明書・鍵なしで指定すると `Validate` のエラー（uvicorn は `is_ssl` が偽になり、これらを黙って無視して平文で配信する）。`--ssl-version 16`（`PROTOCOL_TLS_CLIENT`）は常に起動エラー（Python 3.13 では `CERT_NONE` で `ValueError`、`CERT_OPTIONAL` / `CERT_REQUIRED` では起動するが全ハンドシェイクが `check_hostname requires server_hostname` で失敗する。実測）。`--ssl-version 3/4`（TLS 1.0/1.1）と、`--ssl-ciphers ALL/HIGH/DEFAULT` が `crypto/tls` の既定で無効なスイート（CBC-SHA256 系、前方秘匿性の無い静的 RSA）を選んだときは WARNING を出す（uvicorn は出さない）。`HTTP2Requirer` は `Unwrap() http.Handler` を最大 32 段たどって探し、HTTP/2 を有効にするだけ（`Config.HTTP2` は有効のまま）。`Unwrap` の無いラッパでは見えない。パスワードと復号した鍵はプロセスの存続中メモリに残る。HTTP/2 のセキュリティ修正（Rapid Reset、CONTINUATION flood）は Go のパッチ版に依存するので、CI とリリースは最新の 1.25.x / 1.26.x を使う（CI は `setup-go` が最新パッチを入れる。リリースのワークフローは未作成）。

### 4.37 レビュー対応後の確定事項（P3-04、P2-13、P4-02、P6-01）
- **request スコープの cleanup（D-066 を更新）**: Background の有無にかかわらず、**レスポンスの完了後に追跡付きの goroutine で実行する**（uvicorn はレスポンスが先に完了する）。HTTP/1.1 の keep-alive の次のリクエスト、chunked の終端、HTTP/2 の END_STREAM は cleanup を待たない（実サーバのテストで確認）。`Shutdown` と `App.WaitBackground` が待つ。`fastapitest` は毎リクエストの後に待つので影響しないが、素の `httptest` では request スコープの cleanup の効果を検査する前に `App.WaitBackground` を呼ぶ。失敗したリクエストの cleanup は、例外ハンドラが応答する前に同期的に実行する（FastAPI の順序）。cleanup の goroutine は request スコープの cleanup を持つルートだけが作る（+10 allocs/op）。
- cleanup は、ハンドラが `runtime.Goexit` したときはエラー（`errGoexit`）を受け取り、nil ではない（nil で commit する cleanup が commit しない）。書き込み中に送信が失敗したとき（クライアントの切断）、Python の request スコープの exit は raising send が出した `OSError` を受け取るが、uvicorn（切断後の送信を無視）と Go の cleanup は nil を受け取る。cleanup が受け取ったエラーと同じものを返しても失敗としない。比較が panic するエラーは「同じでない」。
- **TestClient**: 明示した `Host` ヘッダは `http.Request.Host` になり（同一オリジンのリダイレクトで保つ）、サブテストでは `(*Client).WithT(t)` を使う（jar・transport・lifespan を共有し、`t` だけが違う）。Cookie は自前の jar（Python の `http.cookiejar` の Netscape 規則）で、引用符付きの値（`"a\073b"`）が往復し、`Domain=testserver.local` は受理する（`Domain=testserver` は保持するが送り返さない。Python と同じ）。ホストだけの cookie は正確な実効ホストにだけ送る（Python はサブドメインにも送る）。`Query` はパスのクエリ文字列を置き換える（httpx の `params=`。`AddQuery` は無い）。`BasicAuth` は明示した `Authorization` ヘッダより優先。リダイレクトは httpx の規則（GET に変わるとき `Content-Length` と `Transfer-Encoding` を落とし `Content-Type` は残す。`Authorization` は別オリジンで落とすが、同一ホストの http → https（既定ポート）では保つ）。`Truncated` は `http.ErrAbortHandler` のときだけで、壊れた gzip は `t.Fatalf`。Close 後のリクエストはエラー。クライアントレベルの `Cookie` はどのホストにも送る（httpx と同じ）。
- **OpenAPI**: `ValidationError` / `HTTPValidationError` の名前のユーザーのモデルは、422 が必要なとき FastAPI と同じく FastAPI の定義で上書きする。nullable な form model と、form model を含む複数 body は `Body_<id>`（`_apply_form_body_schema` を移植）。`RedirectResponse`・`FileResponse` は `ResponseClassType` を実装し、`ResponseClassInfo.StatusCode`（レスポンスクラスの既定ステータス。0 は 200）が OpenAPI の既定ステータスになる（リダイレクトは 307 で content 無し、`FileResponse` は content 無し: Starlette は `media_type` をインスタンスに設定する）。`openapi_examples` は `ParameterExamples(in, name, *openapi.Map[*openapi.Example])` と `BodyExamples(...)`（単一フィールドの body だけ。FastAPI と同じ）。`style` / `explode` は FastAPI の `params.py` に無いので対応不要。遅延生成の panic は `*BuildError` として保持する。残る差: `include_in_schema=false` のモデルフィールド、form model の `validation_alias`、複数メソッドの operation 順は登録順（FastAPI は set）。**公開 API の暫定**: 上の `ParameterExamples`/`BodyExamples` と `ResponseClassInfo.StatusCode`（ユーザー確認待ち。`openapi_examples` のタグ案は api.md §4.2・§8.3）。
- **セキュリティ**: Authorization ヘッダは latin-1 でデコードされる（Starlette と同じ。`Bearer tok\xa0` の U+00A0 は strip され、UTF-8 の `Bearer é` の credentials は `Ã©` になる。実物の FastAPI に生のバイトで ASGI を直接呼んで確認。Starlette の TestClient はヘッダ値を UTF-8 で再エンコードするので使えない）。これは §4.34 の「バイトのまま扱う」の記述を置き換える。`DisableAutoError` で欠損のとき `APIKeyHeader[string]` は `""` を渡す（FastAPI は None。`""` は未認証を表すので、`in.Key != "" && ...` で判定する）。`APIKeyHeader` の `Name` が空なら常に未認証（fail closed）。`NotAuthenticatedError` が nil を返したら既定の 401（`WWW-Authenticate` 付き）。`security:"scope"` は宣言であり、スコープの強制は `SecurityScopes` を受け取る依存（利用者）の責務（FastAPI と同じ）。

### 4.38 ドキュメント UI と OpenAPI の拡張（P4-04、P4-05。参照: `.ref/fastapi/fastapi/openapi/docs.py`、`applications.py`）
- HTML に書くタイトルと URL は文脈に合わせてエスケープする（FastAPI は生のまま貼り付けるので `</title><script>` のようなタイトルで注入できる）。通常の文字列ではバイト単位で一致する。`/docs`・`/redoc`・`/docs/oauth2-redirect`・`/openapi.json` は実物の FastAPI 0.168.4 と 13 アプリ・59 リクエスト（`root_path` 違いを含む）でバイト一致。
- `swagger_ui_parameters` と `init_oauth` に Go の `map[string]any` を渡すとキーに順序が無い: FastAPI の順序の既定を先に（指定した既定値は元の位置）、他のキーはソート順。入れ子の順序は `*openapi.Map[any]` で指定する。JSON にできない値は Build エラー（FastAPI はリクエスト時に失敗）。
- `root_path` は `Request.RootPath()`（サーバの `--root-path`、mount のプレフィックス、`fastapitest.RootPath`）だけから取る。`X-Forwarded-Prefix` などのリクエストヘッダは読まない（P8 のプロキシヘッダ処理が `conninfo.RootPath` に反映するまで）。値は `servers`、docs の `openapi_url`、oauth2 のリダイレクト URL に入る。
- docs のルート（`/openapi.json`・`/docs`・`/docs/oauth2-redirect`・`/redoc`）は `App.Routes()` に出ない（FastAPI の `app.routes` には含まれる）。dispatcher の項目としてアプリのルートより先に置かれるので、同じパスのユーザールートより優先される（FastAPI と同じ）。`OpenAPIURL("")` で全て無効、`DocsURL("")` で `/docs` と redirect、`RedocURL("")` で `/redoc` が無効。
- `OpenAPIJSON()` はキャッシュしたバイト列のコピーを返す（`root_path` ごとの変種は Build ごとに最大 32 個）。`SetOpenAPIFunc` の関数は Build ごとに 1 回実行され（結果をキャッシュ）、その中で `App.OpenAPI` を呼ぶとデッドロックでなくエラー。ReDoc の `with_google_fonts` は `ReDocConfig.DisableGoogleFonts`（既定でフォントあり。FastAPI と同じ）。oauth2-redirect のページは swagger-ui v4.14.0 の資産で `NOTICE` に記載。

### 4.39 `Opt[T]` と部分更新（P2-16。参照: `.ref/fastapi/docs_src/body_updates/`）
- **`Opt[T]` の `default` タグ**: null でない default を持つ `Opt[T]` は null 不可（JSON Schema は `T` + `default`、null は `float_type` などの 422）。FastAPI の `x: T = d` に合わせた。default なし、または `default:"null"` は `T | None`。default を持つ `Opt` は値を保持するが `IsSet()` は false（pydantic の `model_fields_set` に default は入らない）。`exclude_unset`・`FieldsSet`・`ApplyPatch` は無視するが、`exclude_unset` なしの出力には値が出る。
- `exclude_unset`・`FieldsSet`・`ApplyPatch` が追跡するのは `Opt[T]` のメンバーだけ（素の値とポインタは常に出力され、パッチでコピーされない）。`ApplyPatch` は `model_copy(update=...)` と同じく浅い（入れ子のモデルとスライスは置き換え）。トップレベルの query/header/cookie の `Opt` + `default` は従来どおり `Some`（default 状態は struct のメンバーだけ）。例は未知の item に 404（Python のチュートリアルは `KeyError` で 500）。
- **公開 API（暫定。ユーザー確認待ち）**: `fastapi.Some`・`Null`・`FieldsSet`・`ApplyPatch`・`ApplyPatchFrom`（`Patch` は PATCH のルート登録関数なので `ApplyPatch`）と、`schema.FieldsSet`・`ApplyPatch`・`ApplyPatchFrom`。

### 4.40 ユニオン型の実装メモ（P1-17。暫定。`docs/design/union.md` 付録 B）
- ユニオンのノードの `Name` は空（`$defs` の部品にならない）。`Page[Union[int,str]]` の名前は P1-14 が `TypeName.Args` から作る。`union_mode` 単独でメンバーに判別子の印がある union に付けると Build エラー（`discriminator:"-"` を足す）。`discriminator:"name"` と `union_mode` の併用もエラー。`UnionN.UnmarshalJSON(null)` は何もしない。`UnmarshalJSON`（encoding/json 経路）は使用箇所のタグを見ない。union のデコーダは P1-19 まで未実装で、`Decoder()` は明確なエラーを返す。union の `query:""` は通常のパラメータとして扱う（union.md §4.4 と食い違い。P2-17 で確定）。

### 4.41 lifespan とミドルウェアと body limits（P7-10、P7-01、P5-02）
- **lifespan（P7-10。参照: `.ref/fastapi/fastapi/routing.py` の `_merge_lifespan_context`）**: App の lifespan と include したルータの lifespan は 1 つのチェーンとして **`Startup` の時点で読む**（FastAPI は `include_router` 時のスナップショット）。順序は App → include 順に深さ優先、state は新しい map にマージして親のキーが優先、`Shutdown` は逆順で全ての `ShutdownFunc` を実行してエラーを `errors.Join` する。起動失敗では、すでに起動した lifespan を逆順で停止する（失敗した lifespan の shutdown は実行しない。unwind は `context.WithoutCancel`）。**起動した lifespan の `ShutdownFunc` は、内側の lifespan が失敗しても必ず実行する**（FastAPI は `try/finally` を書かないと外側の yield の後を実行しない）。複数の失敗は全て報告する（FastAPI は最後の例外だけ）。同じルータを 2 回 include すると lifespan も 2 回実行（FastAPI と同じ）。`on_startup`/`on_shutdown`/`on_event` は提供しない（非目標）。sub-app は親の lifespan state を継承し、親に state が無いときは自分の起動済み lifespan の state を使う（P2-12 の拡張。Starlette は空）。
- **HTTPMiddleware（P7-01。参照: `.ref/starlette/starlette/middleware/base.py`）**: 下流が何も書かなかったときは net/http と同じ空の 200（Starlette は ASGI の `RuntimeError: No response returned.`）。`next` は 1 回だけ呼べる（2 回目はエラー）。下流の `ResponseWriter` は `Flush`/`FlushError` を持つが `Hijacker`・`ReaderFrom`・`Unwrap` を持たない。Background は、ルートのハンドラが戻った時点で別の goroutine として起動され（request スコープの cleanup は最後のタスクの後）、HTTPMiddleware の関数が戻った後に動く。標準の `func(http.Handler) http.Handler` ミドルウェアの応答側（`next.ServeHTTP` の後の処理）とは並行に動き、順序は保証されない（FastAPI は route を包む ASGI ミドルウェアの内側で順序が決まる）。標準ミドルウェアが `next.ServeHTTP` の後で閉じる資源を Background のタスクが使ってはいけない。ミドルウェアをまたいで panic すると元の値は保たれるが、ServerError 層が報告するスタックはミドルウェアのもの。HTTPMiddleware は 1 層あたり約 2µs・22 allocs（標準の `func(http.Handler) http.Handler` は 0 層と同じ）。
- **body limits（P5-02。参照: `.ref/fastapi/fastapi/` の `wrap_app_with_body_limit`）**: 誠実な `Content-Length` が上限を超えるときは、レスポンス開始時にハンドラを中断して **プレーンテキスト `Content Too Large` の 413** に差し替える（FastAPI と同じ）。JSON の 413 `{"detail":"Content Too Large"}` は chunked か、`Content-Length` が実際より小さいときだけ。読み取りエラーは `*http.MaxBytesError` を包む `*limitError` で、`errors.As` は `*http.MaxBytesError` と `*HTTPException` の両方に使えるが、直接の型アサーション `err.(*http.MaxBytesError)` は使えない。`AddRoute` の `MaxBodySize` は Go の拡張（Starlette の `Route` には無い）。マウントした `*App` と include 下の raw ルート・mount は include の連鎖の上限を継承する。include したルータの既定の 404/405 ハンドラは include の上限で包まれない（FastAPI は包む）。`Content-Length` が不正な文字列のケースは net/http が先に拒否するので、golden の再生では `ContentLength` を直接設定する（`invalid` は長さ無しとして扱う）。`Body(media_type="application/octet-stream")` の `bytes` 本文（`/parse`）は golden から除外（Go に生の `[]byte` body の型が無い）。既定は無制限（FastAPI と同じ）。
- **`respValidate`（P2-16 で見つかった既存の差）**: FastAPI は、返された値がレスポンスモデル自身のクラスのインスタンスなら再検証しない（`model_construct(price=-1)` で `gt=0` でも 200）。Go は検証して 500 になる。判断待ち。

### 4.42 レビュー対応の確定事項（P4-04/05、P2-16、P1-17）
- **docs UI**: HTML のバイトが FastAPI と一致するのは `' " & < >` を含まない文字列のとき（`Tom's API` は `Tom&#x27;s API`、`&` は `&amp;`、JS リテラル内の `'` と `&` は `\u0027` と `\u0026`。描画されるページは同等）。docs のルートは `App.Routes()` に出ないが、名前（`openapi`、`swagger_ui_html`、`swagger_ui_redirect`、`redoc_html`）は `URLPathFor` と `Request.URLFor` で解決できる。`root_path` ごとの JSON のキャッシュは LRU で最大 32（Build ごと）。`GenerateOpenAPI()` は定義や他の文書と何も共有しない文書を返す（呼び出し側が自由に変更してよい）。`json.Number` は JSON の数値文法で検査する（`Inf`・`nan` は Build エラー。`1e400` はそのまま書く）。不正な UTF-8 は U+FFFD に置換する。
- **`Opt[T]`**: `default:"null"` は `Opt[T]` と `*T` で null（`x: T | None = None`）であり文字列 "null" ではない。null でない default を持つ未設定の `Opt` は、手で組み立てた値でも default の値を出力する（`IsSet()` は false のまま。`exclude_unset` は省き、`exclude_defaults`・`exclude_none` は default の値として扱う）。要素が null を受ける `Opt`（`Opt[any]`・`Opt[*T]`）への null は set の Null で、`ApplyPatch` がコピーする。default 状態の落とし穴: `IsSet` は false だが `Get` は ok=true、`IsZero` は false、`Some(default)` と `==`・`reflect.DeepEqual` で等しくない、encoding/json の往復で set になる。`ApplyPatch`・`ApplyPatchFrom` は浅く、ロックしない。
- **ユニオン型**: 判別子の印の検査は、`discriminator` タグ（名前または `-`）の無い使用だけで行う（使用箇所のタグがメンバーの印に勝つ）。印が不正な union と、そこへ至るポインタ・スライス・配列・map のノードはキャッシュしない。`UnionN` は比較できない（`_ [0]func()`。`==` と map のキーはコンパイルエラー。**暫定: Q-11**）。union の query/path/header/cookie/form パラメータは P2-17 まで Build エラー。スキーマのシリアライザは `errUnionEncode`（P1-20）、デコーダは `errUnionDecode`（P1-19）を返す。`UnionN.MarshalJSON`（encoding/json 経路）は動く。

### 4.43 uvicorn のライフサイクル（P8-04。参照: `.ref/uvicorn/uvicorn/server.py`、`main.py`）
- **シグナルの再送出**: `Main` だけが、最後に捕捉したシグナルが SIGTERM のときに再送出する（`signal.Reset` + `kill(getpid, SIGTERM)`）。`Run` は再送出せず nil を返す（ホストプログラムの `Run` 後のコードが動く）。SIGINT は再送出しない（uvicorn も Python が KeyboardInterrupt にして `run()` が握りつぶすので終了コード 0）。Windows と SIGTERM が無視されているときは 143 で終了。PID 1 では再送出しない（カーネルが捨てるため。終了コード 0。下記）。2 回目の SIGINT で強制終了する（2 回目の SIGTERM では強制しない）。
- **lame duck**（`TimeoutLameDuck > 0`）: その間は accept を続け、全レスポンスに `Connection: close`（HTTP/2 は GOAWAY）。2 回目の SIGINT で早期に終わる。uvicorn の `retire(within=lame/2)`（idle な接続を最初の半分のランダムな時点で閉じる）は再現しない: idle な接続は次のリクエストか keep-alive タイムアウトまで残る（idle を閉じるとリクエストの到着と競合するため）。ログの期間は `%s` 秒（`0.6`、`60`。uvicorn は `%d`）。
- **lifespan の起動中のシグナル**は、起動を終えてから lifespan の shutdown を含む graceful shutdown を行う（uvicorn も `started` なら `shutdown()` で `lifespan.shutdown()` を実行するので同じ。P8-04 のレビューで確認）。
- **hijack 済みの接続**（WebSocket）はサーバが閉じない。ハンドラは `uvicorn.ShuttingDown(ctx) <-chan struct{}`（lame duck の後、`http.Server.Shutdown` と同時に閉じる）を受け取り、graceful のタイムアウトで ctx がキャンセルされ、自分で接続を閉じる（uvicorn はトランスポートを閉じる）。`TimeoutGracefulShutdown: 0` で `ShuttingDown` も ctx も無視するハンドラは、2 回目の SIGINT か `ForceExit()` までシャットダウンをブロックする（godoc に警告）。WebSocket の実装（P9-04）は `ShuttingDown` で close フレーム 1012 を送って戻る。
- **ログ**: 起動のログ（`Started server process [pid]`、`Waiting for application startup.`、`Application startup complete.`、`Uvicorn running on ... (Press CTRL+C to quit)`）は uvicorn と同じ。`Waiting for connections to close` は in-flight のリクエストがあるときだけ（uvicorn は idle な接続も数えるが直ちに閉じる）。サーバを閉じた後の 0.1 秒の sleep は再現しない。起動失敗は終了コード 3。
- **`Server` の API**: `Serve(ctx)` は 1 回だけ。`Started() <-chan struct{}`（`Uvicorn running on` の後に閉じる。起動失敗では閉じない）、`Addr() net.Addr`（実際の bind アドレス）、`ForceExit()`（冪等）。
- **コンテナの PID 1**（P8-13・P8-14 で Docker で確認）: PID 1 は既定動作のシグナルを受け付けない（カーネルが捨てる）ので、再送出しても落ちない。Go のランタイムは自分のハンドラで `exit(2)` するので、P8-13 では終了コードが 2 だった。**uvicorn は 0**（`python:3.13-slim` で uvicorn の原典を PID 1 として `docker stop` して 0 を確認。`raise_signal` が戻り、通常終了する）。P8-14 で合わせた: `Main` は PID 1（`os.Getpid() == 1`。テストは内部変数 `isPID1` に注入）のとき再送出せず終了コード 0 で終わる。SIGINT は元から 0。`--workers 2` の supervisor は 0。`docker run --init` では 143（uvicorn も同じ）。標準的な 143 を PID 1 で返すには終了コードを自分で返す必要があるが、uvicorn と同じ 0 を選んだ（Docker・Kubernetes は 0 を成功として扱う）。実コンテナ（alpine:3.20、静的バイナリ）の結果: PID 1 の `docker stop` は 0、`--init` は 143、`--workers 2` は 0。
- **BackgroundTasks は graceful timeout で縛られる**（P8-14。P8-13 では対象外だった）: ハンドラが `WaitBackground(ctx) error` を持つとき（`*fastapi.App` は持つ）、サーバは lifespan の Shutdown の**前に別の段階として**それを呼ぶ。ctx は graceful のタイムアウト（lame duck の後、`srv.Shutdown` の直前から数える）で `uvicorn.ErrGracefulTimeout` を原因（`context.Cause`）に取り消され、強制終了（2 回目の SIGINT・`ForceExit`）では `uvicorn.ErrForcedExit`。`App.WaitBackground` は完了を待ち、ctx が終わるとタスクの ctx を同じ原因で取り消す（uvicorn の ASGI タスクの cancel に相当。uvicorn はバックグラウンドを ASGI タスクの一部として数え、同じタイムアウトで cancel する）。タイムアウト内に終わるタスクは切らずに完了を待つ。取り消しに応じて戻らないタスクは、取り消しから最大 1 秒（`cancelGrace`）待ち（戻ったタスクの request スコープ cleanup が lifespan の停止より前に終わるように）、まだ動いていれば待つのをやめて `fastapi: background task(s) did not return after the cancellation, not waiting for them` を slog に出す（goroutine はプロセスの終了まで残る。Go に goroutine の強制終了は無い）。そのタスクは `WaitBackground`（厳密な待ち）では数え続けるが、`Shutdown` の待ち（`waitLive`）は数えないので、続く `Shutdown` は止まらない。`TimeoutGracefulShutdown: 0`（無期限）では上限が無く、2 回目の SIGINT だけが終わらせる。実コンテナで 4 秒のタスクが `--timeout-graceful-shutdown 1` で約 1.1 秒で終わることを確認。リクエストの ctx のキャンセル原因も同じ（`ErrGracefulTimeout` / `ErrForcedExit`）。
- **lifespan の Shutdown は graceful timeout で縛られない**（P8-14 のレビューで修正。uvicorn も `lifespan.shutdown` はタスクの待ちの後で、`timeout_graceful_shutdown` の対象外）: `Lifespan.Shutdown` の ctx は強制終了（`ErrForcedExit`）でだけ終わる（P8-14 の初版は ctx をタイムアウトで終わらせ、`pool.Close(ctx)` が残り時間より長いと失敗した）。`*App` も他の `Lifespan` も ctx の扱いに注意が要らない。`Shutdown` が強制終了で返したエラー（`ErrForcedExit` を `%w` で包んだものも、強制終了後の `context.Canceled` も）は `Application shutdown aborted by a forced exit.`、それ以外の失敗は `Application shutdown failed. Exiting.`。
- **強制終了のタイミングごとの挙動**: lifespan の停止関数が始まる前（lame duck・リクエスト待ち・バックグラウンド待ち）に 2 回目の SIGINT が来ると、待ちは終わり、リクエストとバックグラウンドの ctx は `ErrForcedExit` で取り消され、停止関数は**実行しない**（uvicorn は `force_exit` で `lifespan.shutdown` を飛ばす）。実行中なら ctx が `ErrForcedExit` で取り消される（飛ばさない）。
- **ログ**: タイムアウトでバックグラウンドを取り消したときは `ERROR:    Cancel the application's background work, timeout graceful shutdown exceeded`（uvicorn の `Cancel N running task(s)` と違い、バックグラウンドの数は uvicorn のサーバ側では分からない。数は slog の `tasks` に出る）。この原因だけの失敗は `Application shutdown failed` にしない。
- **`freshGrace`**（§4.26a）は `Run` の graceful shutdown 全般にも効く: リスナを閉じた後、リクエストをまだ読んでいない接続を最大 250ms 待つ。

### 4.44 セキュリティのスキーム群（P6-02〜P6-04。参照: `.ref/fastapi/fastapi/security/`）
- `HTTPBasic` の `Realm` に引用符とバックスラッシュがあるとき、`WWW-Authenticate` ではエスケープする（FastAPI は生のまま出し、壊れたヘッダになる）。それらを含まない realm は同一。base64 は Python の `b64decode` の寛容な挙動を移植（空白・アルファベット外の文字は捨て、末尾のパディングは無視。51,000 件超の表で分岐ごとに検証）。デコードできない・ASCII でない・`:` が無い値は、`DisableAutoError` でも 401。スキーム名の比較は Python の `lower()` に合わせて ASCII のみ（`strings.EqualFold` でない）。
- `HTTPBearer[T]` と `HTTPDigest[T]` は資格情報の型を型パラメータにして `*T` を供給する（**Q-12 案 A、D-073**）。`T` は `security.HTTPCredentials`（`Scheme`・`Credentials`）を埋め込んだ構造体（制約 `security.HTTPCredentialsType = ~struct{ HTTPCredentials }`）で、既定は `security.HTTPAuthorizationCredentials`（`security.DefaultHTTPBearer`・`DefaultHTTPDigest` の型エイリアス、値は `NewHTTPAuthorizationCredentials`）。D-073 の文言の `~struct{Scheme, Credentials string}` でなく埋め込み基底型にしたのは、struct タグが型の同一性に含まれることと、`T` にメソッド（伏せ字）を載せられないため。FastAPI は関数で依存を同定するので 2 つの `HTTPBearer` が衝突しないが、Go は型で同定するので同じ `T` を 2 つの scheme に使えない（Build エラー。ヒント付き）。`DefaultHTTPBearer` と `DefaultHTTPDigest` は同じ型を供給するので 1 つの App に併存できない。
- `OAuth2PasswordRequestForm` と Strict は、form model でなくクラス風の struct 依存（`depends:""` + `form:"..."`。`api.md` §2.3 に従う）で、`scopes` 属性の代わりに `Scopes()` メソッドを持つ。OpenAPI の `Body_` スキーマと 422 の detail は FastAPI と一致（golden）。
- FastAPI と同じ挙動（再現）: `OAuth2PasswordBearer` と `OAuth2AuthorizationCodeBearer` は `Authorization: Bearer`（トークン無し）でエラーにせず空のトークンを返すので、依存側で空を拒否する。資格情報の比較は `crypto/subtle.ConstantTimeCompare`（godoc とサンプル）。`DisableAutoError` のとき文字列のスキームはゼロ値 `""` を渡す（None と区別できない）。
- 1706 リクエストの golden（全スキーム、フォームの 422 と `Body_` スキーマ、`security` のスコープ、変異させた base64 約 300 値）が実物の FastAPI 0.168.4 と一致。oauth2-scopes のチュートリアルは JWT が要るので P6-05/06。

### 4.45 セキュリティのスキーム群: レビュー後の追加（P6-02〜P6-04）
- **`DisableAutoError` の差（具体例）**: `OAuth2PasswordBearer` で `auto_error=False` のとき、FastAPI は `Authorization: Bearer`（トークン無し）で `""`、ヘッダ無しで `None` を返す。Go は両方ゼロ値 `""`。`is None` を直訳した依存側は挙動が異なるので、空文字を未認証として扱う。
- **`OAuth2Flow` は 4 つのフロークラスの統合**: FastAPI の `OAuthFlowImplicit`・`Password`・`ClientCredentials`・`AuthorizationCode` を 1 つの型にまとめたので、フローに属さない URL（`Implicit` の `TokenURL`、`Password`/`ClientCredentials` の `AuthorizationURL`）は FastAPI では表現できない。Go では `OAuth2Flows.Validate` が拒否する（OpenAPI 出力では黙って落ちるため）。
- **`security.Validate`（拡張）**: 各スキームの `Validate() error`（空の `Name`・`TokenURL`・`AuthorizationURL`・OIDC の URL、`Realm` の制御文字、無名のスコープ）と `security.Validate(scheme)`。FastAPI は引数を必須にして構築時に落とす。`ProvideSecurity` が自動で呼ぶ配線は P6-05。
- **秘密の伏せ字（拡張）**: `HTTPBasicCredentials`・`HTTPAuthorizationCredentials`（と `security.HTTPCredentials` を埋め込む `T`）・`OAuth2PasswordRequestForm`/`Strict` は `slog.LogValuer` と `fmt.Formatter`・`String`・`GoString` で秘密を `[REDACTED]` にする（FastAPI の repr は出す）。JSON とフィールドアクセスは不変。slog の JSON ハンドラはスライス・map・他の struct に含まれる資格情報を `encoding/json` で出すので伏せられない。
- **`subtle.ConstantTimeCompare` の落とし穴**: 空同士は 1 を返す。godoc と例は `in.Key != "" && subtle.ConstantTimeCompare(...) == 1` に統一し、設定値が空のときは起動時に失敗させることを推奨。
- ヘッダ値は latin-1 でデコードされるので、UTF-8 の非 ASCII の API キーは一致しない（FastAPI と同じ。fail closed）。

### 4.46 チュートリアル互換テスト（P2-15）の制約
- **テストの方式**: `compat/cases/<page>/<NNN>/scenario.json` の `source` が `.ref/fastapi/docs_src/<page>/tutorialNNN.py` を指し、`gen.py` が実物の FastAPI 0.168.4 でそれを import して TestClient で全リクエストを再生して golden にする（コピーなし）。Go 側は `examples/<page>/main.go` の `tutorials` と `golden.RunPage`。status・headers（`date`・`server`・`connection`・`keep-alive`・`transfer-encoding` を除く）・body（JSON のキー順まで）・`/openapi.json`（キー順まで）を比較する。実物の FastAPI のチュートリアルテスト 658 件も、golden を作る FastAPI で通る（`make compat-ref`）。
- **件数**（P2-15 時点。現在の件数は §4.60）: 153 ケース（チュートリアル 152 = 111 + `_non_an` の 41、spec case 1）、チュートリアル 1133 リクエスト + spec 19。印は skip 50 リクエスト、キー順の緩和 11（`unordered` 1、`unordered_paths` 10）。`known_openapi_diffs` は P2-15 時点の 12 ケース（葉のパスの完全一致のみ）だったが、P4-07 で 0 件になった（§4.60。`compat/cases/**/scenario.json` に使用は無い。仕組み `compat/golden/case.go` は残り、解消されたら失敗する）。
- **Go に対応する型が無く近似にしたもの**（P1-22）: `set[T]`（`[]string`。`uniqueItems` 欠落）、`date`・`time`（文字列 + `format`）、`EmailStr`（`format:"email"` のみ。検証なし）、`HttpUrl`（`url.URL`。スキーム検査・正規化・`url_too_long` なし）、union の response model（P1-19）。
- **意図的な差**: Go の `int` は 64 ビット（Python は無制限）。Go の `map` は順序を持たないので `response_model=dict[str, T]` はキーがソートされる（順序付きにするには `*schema.Object` か struct）。header model の `extra_forbidden` の順序は到着順でなく Host の後に名前順。docstring は OpenAPI の description にならないので `Description(...)`で渡す。Python の `set` はハッシュ順が不定なので、シナリオは 1 要素の set のみ。
- **未修正のバグ**（P2-27）: `*schema.Object` の値が `any` の結果で jsonable エンコードされない（`time.Time`・`Duration`・`*float64`）、header model の `missing` の `input` のキー、`*string` + `format` の `format` の位置。`max_length` が `url.URL` にかかったときのエラー型（`too_long`。P1-22）。
- **未対応**: `compat/python/uv.lock` は starlette 1.10.0（PyPI）を固定していて D-042 の commit `a82d635` と合わない。golden は FastAPI/Starlette の挙動が同一と確認済み（`make compat-ref`）。

### 4.47 lifespan スコープの依存・overrides・max_concurrency（P3-05〜P3-08。参照: `.ref/fastapi/fastapi/routing.py`、`dependencies/utils.py`、`tests/test_dependency_*`）
- **起動を並列にする**: 独立な lifespan 依存は並列に起動する（FastAPI は逐次）。cleanup の順序、失敗時の意味論、golden のイベント列は一致する。独立な依存の起動の観測順はタイミング次第で、どれかが失敗したとき、FastAPI の逐次なら起動していた宣言順で前の独立な依存が未起動のまま終わることがある。エラーは全件を `errors.Join` する（FastAPI は最初の 1 件）。
- **起動の対象はルートのある依存**: ルートの無い router・App の `Dependencies` は起動しない（FastAPI の `_iter_dependency_roots` は数える）。マウントした sub-app と webhook は含めない。WebSocket ルートは P9。
- **`Startup` 後の override の変更**は、その lifespan 依存を使うリクエストが 500（「`Startup` の前に override する」とログ）になる。FastAPI は lifespan の分岐を override より先に見るので、黙って起動時の値を返す。`Startup` を呼ばずに lifespan 依存を使うルートも 500。2 回目の `Startup` はエラー（FastAPI の `test_nested_lifespan_dependencies` は同じ app で TestClient を 2 重に入れる。非対応）。
- **リクエスト中に変えた override は次のリクエストから**効く（グラフはリクエストの開始時と override の世代ごとにコンパイルする）。FastAPI は依存ごとに `dependency_overrides` を読み直すので、先の依存が入れた override が後の依存にすぐ効く。
- **max_concurrency**: セマフォはすべて App 単位（プロバイダ単位は `ProvideMaxConcurrency`、struct フィールドの宣言単位はタグ、`Dep[T](DepMaxConcurrency(n))` は呼び出し単位）。override は置き換え元の上限を引き継ぎ、セマフォを共有する。自分が保持する単位を cleanup まで待つリクエストはエラー（FastAPI は永久に待つ）。リクエスト間の循環待ちは検出しない（ctx で解決）。待ちが `DeadlineExceeded` で終わると 500、`Canceled` はクライアント切断で無応答（FastAPI は取り消されるまで待つ）。lifespan 依存の**宣言単位**の `max_concurrency`（タグ・`DepMaxConcurrency`）は Build エラーで、プロバイダの `ProvideMaxConcurrency` を使う（FastAPI の `Depends(f, scope="lifespan", max_concurrency=n)` は未対応）。
- lifespan のノードは `NodeKey` だけで重複を除くので、ルートごとに struct 依存の子の解決先が違うときは最初に集めたものを共有する（FastAPI は関数で同定して同様に共有。実用上まれ）。
- 修正したバグ: リクエスト経路で `rr.routers` が設定されず、App とルートの間の router に登録したプロバイダが、入れ子の include で見えなかった（Build の検査は見えていた）。

### 4.48 標準ミドルウェア: CORS・GZip・TrustedHost・HTTPSRedirect（P7-02〜P7-04。参照: `.ref/starlette/starlette/middleware/`）
golden は `.ref/starlette` a82d635 の実物から（9029 リクエスト。pip の 1.10.0 とは TrustedHost のポート検査が異なる）。GZip は圧縮後のバイト列でなく、展開後の本文・`Content-Encoding`・`Vary`・`Content-Length` の有無・その他のヘッダを比較する。
- **CORS**: Origin や `Access-Control-Request-Headers` に制御文字を含む値は反射せず不許可として扱う（net/http は制御文字を含む値を配送しない）。`allow_origin_regex` は RE2 を `^(?:…)$` で包む（先読み・後方参照・`\Z` は不可。`\d \w \s` は ASCII のみ。不正な式は登録時に panic。不均衡な `a)|(b` は生のパターンを先にコンパイルして拒否）。ハンドラが何も書かずに戻る場合も CORS ヘッダを付ける。アプリ全体の body limit の 413 には CORS ヘッダが付かない（FastAPI も limit 層がユーザーのミドルウェアの外側）。静的なヘッダ値は 1 要素のスライスをレスポンス間で共有する（`Header.Add/Set/Del` は安全。要素の直接代入は不可）。
- **GZip**: 本文が空のレスポンス（`minimum_size=0` でも）と 204・304 は素通し（Starlette は空本文も gzip し、`Vary` を付ける）。`Trailer` を宣言したレスポンスは圧縮しない。`Content-Type` が無いときは平文の本文から推定して設定する（net/http は `Content-Encoding` があると推定しない）。`thread_minimum_size` は無い（イベントループが無い）。ストリーミングは「2 つ目の Write・Flush・ハンドラの終了」まで最初の断片を保持するので、ストリームを返すハンドラは断片ごとに Flush する。圧縮レベルは 0〜9 と -1 のみ（不正値は panic）。ハンドラが戻った後に `ResponseWriter` に書くと（writer はプールに戻る）nil 参照の panic になる。BREACH（秘密を含むレスポンスの圧縮）は Starlette と同じ。
- **TrustedHost**: `allowedHosts` が nil または空だと**登録時に panic**する（FastAPI の `None` は全許可、`[]` は全拒否。Go の nil と混同して fail-open になるのを避けるため。全許可は `[]string{"*"}`。D-070）。Host に 0x7f を超えるバイトがあれば無効（Go の `(?i)` は U+212A・U+017F を ASCII 文字に畳むが、Python は Latin-1 で読むので見えない）。`X-Forwarded-Host` は見ない（ProxyHeaders が前段に入る）。
- **HTTPSRedirect**: ポート 80/443 の IPv6 ホストでブラケットを保持する（Starlette は `https://::1/` という URL でないものを作る）。構文が不正な Host は Location にコピーせずサーバのアドレスにフォールバック。
- ProxyHeaders（P7-06）は TrustedHost・HTTPSRedirect より外側に置く（`r.Host` とスキームを読むため）。

### 4.49 uvicorn の制限とログ（P8-06・P8-08。参照: `.ref/uvicorn/uvicorn/`）
- **`limit_concurrency`**: Go は処理中のリクエスト（HTTP/1.1 は 1 リクエスト、HTTP/2 は 1 ストリーム）を数え、N 件までを受け付ける。uvicorn は接続（idle の keep-alive と自接続を含む）を数えるので上限 N だと最大 N-1 件で、1 だと単独のリクエストも 503。超えたときは 503（本文 `Service Unavailable`、`text/plain; charset=utf-8`、HTTP/1.1 は `Connection: close`）。uvicorn は ws プロトコルがあれば WebSocket のアップグレードに上限を適用しないが、Go はヘッダ 2 つだけで回避されてしまうので全リクエストに適用する（P9-04 で再検討）。`0`（`LimitConcurrency`・`LimitMaxRequests`）は無制限（uvicorn は `0` を実際の上限として即 503・即終了にする）。
- **`limit_max_requests`**: ハンドラが正常に戻った（または panic が 500 になった）応答を、クライアントがまだ接続しているときに数える（uvicorn は最終ボディの送信完了時。切断済みのクライアントは数えない。ハイジャックした接続は数えない）。上限に達すると即座に graceful 終了（uvicorn は 0.1 秒ごとに確認）。終了コードは 0、ログ `Maximum request limit of N exceeded. Terminating process.`。ジッターは `Server` ごとに 1 回（`intn(jitter+1)`）。
- **`limit_connection_max_age`**: 接続ごとに `now + age*uniform(0.9,1)` の期限を持ち、期限後に来たリクエストの応答に `Connection: close`（HTTP/2 は net/http が graceful な GOAWAY を送る）。idle の接続を期限で閉じない。uvicorn（zttp）は GOAWAY(last_stream_id=2^31-1) を応答の前と後に送るが、前の分は net/http に公開 API が無く送れない。HTTP/2 では 503 と guard の 500 に `Connection: close` を付けない（拒否のたびにクライアントが再接続して負荷が増えるため。uvicorn の zttp も外す）。lame duck と接続の期限が有効なときは 503/500 にも付く。
- **ログ**: `slog` の独自ハンドラで uvicorn の形式を再現（9 文字のレベル接頭辞、色、`TRACE`、`uvicorn.error`/`uvicorn.access`、アクセスログは stdout でレスポンス開始時）。実物の uvicorn の出力を golden（36 ケース）で比較。`NO_COLOR` は uvicorn と同じく見ない（自動の色は stdout の isatty）。`--use-colors` は既定の設定にだけ効く。ログのメッセージ内の制御文字（`\n`・`\t` 以外）と信頼できないテキスト（リクエストライン、panic 値、`ErrorLog`、クライアントのアドレス）はエスケープする（uvicorn はしない）。TRACE に ASGI の Receive は無い。HTTP/1.1 のステータス行の理由句は net/http のまま。
- **`--log-config`**: JSON のみ（YAML・ini は `ConfigError`）。`dictConfig` のサブセット（version 1、formatters、`StreamHandler`/`FileHandler`/`NullHandler`、loggers、root）。`incremental`・`filters`・`()` のファクトリは未対応。形式は読み込み時に検証する（Python は出力時に失敗）。`disable_existing_loggers` は `uvicorn.error` で再現する。`AccessFormatter` に access でないレコードが来ると既定の形式にフォールバック（Python は例外）。
- **書き込み**: ログの書き込みは同期で、出力先（writer）ごとに直列化する。アクセスログはリクエストの goroutine から書くので、遅い `AccessLogWriter` はリクエストを遅くする。
- **エラー終了**: listener が失敗すると graceful に停止して `*ExitError{Code:1}`（ログ済み。`Main` は二重に表示しない）。不正な `--log-config` は `Run` が `*ConfigError`（`Main` 経由で終了コード 1。click の usage エラーではない）。
- 追加した公開 API: `Config.AccessLogWriter`（既定 stdout）、`Server.WaitStarted(ctx)`、`Config.LogWriter`（既存）。

### 4.50 ストリーミング・BackgroundTasks・応答の操作（P5-05・P5-07・P5-08。参照: `.ref/fastapi/fastapi/routing.py`・`background.py`）
- **JSON Lines**: `iter.Seq[T]`・`iter.Seq2[T, error]`・`<-chan T` を返すと `application/jsonl` でアイテムごとに Flush する。型付きのアイテムは compact（pydantic の `dump_json`）、`iter.Seq[any]` は注釈の無い generator として Python の `json.dumps` 形式（`", "`・`": "`・ASCII エスケープ・NaN と Inf は null）。FastAPI の注釈付き `AsyncIterable[Any]` は compact だが、Go は注釈の有無を区別できない。明示した `ResponseModel` があるとアイテムは型なし（FastAPI と同じ）。イテレータは producer goroutine で動き、クライアントの切断で止まる。ステータス送信後のエラー・検証失敗・panic は接続を中断する（500 にしない）。FastAPI は generator の本体が注入した `Response` に加えた変更を失うが、Go はイテレータを返す前の変更を反映する（依存による変更は両方で有効）。raw の `StreamingResponse` は `[]byte`・`string` のチャンクを受け付け、`[]byte` はコピーする。SSE は P5-06 で実装済み（§4.54）。
- **`BackgroundWorkers(n)`（Go の拡張）**: 応答単位の背景タスクリストの同時実行数を制限する（応答内は逐次）。cleanup（request スコープ）は制限しない。`Shutdown` は待機中の応答も drain し、待機を断念した場合は cancelled な ctx で cleanup を実行する。
- **未ポート**: `UJSONResponse`・`ORJSONResponse`（deprecated）。
- **`SafeLimits()`（Go の拡張）**: `MaxBodySize` 100 MiB、`MaxFormFiles` 100、`MaxFormFields` 1000、`MaxFormPartSize` 1 MiB を、App が未設定の上限にだけ設定する（既定は FastAPI と同じ無制限）。100 MiB は JSON/urlencoded 本文のメモリ内バッファの上限でもある。`MaxFormPartSize` はファイルには効かない。`SafeLimits` の後に App レベルで無制限にするには `MaxBodySize(math.MaxInt64)`。
- **`ProvideSecurity` の `Validate`**: scheme が `Validate() error` を持てば自動で呼び、設定ミス（空の `Name`・`TokenURL`・フローに属さない URL）は Build エラー。

### 4.51 依存の並列解決（P3-09。Go の拡張）
`ParallelDependencies(bool)`（App・ルート）と `Concurrent(bool)`（プロバイダ）でオプトインする。既定は FastAPI と同じ逐次。並列にしても観測できる結果（応答・ヘッダ・エラー順序・cleanup 順序）は逐次と同じ（エラーは宣言順で最初に失敗した枝）で、プロバイダの副作用の開始順は不定、先行の枝が失敗した後でも後続の枝が既に走っていることがある（ctx はキャンセルされ cleanup される）。`*Response`・`*BackgroundTasks`・`nocache` を使う部分木と、`max_concurrency` と Cleanup を併せ持つプロバイダは逐次の位置に残る。分岐内の panic の元のスタックは debug ログ。ベンチ（I/O 待ちの兄弟 4 つで約 3.6 倍速、CPU のみでは約 7 倍遅い）から、**Q-03 の結論: 既定は逐次、I/O バウンドなプロバイダに `Concurrent(true)`**（D-076）。

### 4.52 ProxyHeaders・Sessions・Authentication（P7-06・P7-05。参照: `.ref/uvicorn/uvicorn/middleware/proxy_headers.py`、`.ref/starlette/starlette/middleware/sessions.py`・`authentication.py`）
golden は実物の uvicorn 2a9369d・itsdangerous 2.2.0・`.ref` の Starlette から（ProxyHeaders 39240 ケース、sessions は署名 275・検証 1456・リクエスト 932 で `Set-Cookie` が byte 一致）。
- **ProxyHeaders**: 信頼しないピアの `X-Forwarded-*` は無視する。`X-Forwarded-For` のホストは uvicorn と同じく文字列のまま通す（net/http が CR/LF と制御文字を拒否するのでヘッダ・ログインジェクションにならない）。ポートが int64 を超える値は「数値でない」。巨大な XFF の計算量は長さに比例（信頼するピアだけが起こせる。uvicorn の h11 はヘッダを約 64 KiB で打ち切るが Go の既定の `MaxHeaderBytes` は 1 MiB）。`internal/proxyheaders` は `middleware.ProxyHeaders` が使い、`uvicorn/forwarded.go`（netmask/hostmask・scope id に未対応の別実装）の置き換えは P8-09。TrustedHost・HTTPSRedirect より外側に置く。
- **Sessions**: cookie は Starlette と相互に検証でき、Go が出す `Set-Cookie` は Starlette と byte 一致。署名の base64 は URL-safe のみ（`+`・`/` は別名として受理）で、Python が黙って飛ばす余分な文字を Go は拒否する（Go の方が厳しい）。署名済みの payload が JSON オブジェクトでない・非有限の数を含むときは空のセッション（Starlette は 500）。`Session.Delete` で存在しないキーは変更と見なさない（Python は `KeyError`）。`Update(map)` の新規キーはソート順。値は JSON の型に正規化され、ネストしたオブジェクトのキーは出力でソートされる。`Session.Get` が返す map/slice は変更するとセッション自身が変わるので、変更後に `Set` し直す。空の `domain` は domain なし。**`SameSite=None` または `Partitioned` で `SessionHTTPSOnly(true)` が無いと登録時に panic**（Starlette は黙って受理するが、ブラウザが cookie を捨てるため。意図的な非互換）。空の secret・不正な cookie 名・path・domain も登録時に panic。ハンドラへの提供は `middleware.SessionOf(r)`・`SessionFromContext`（`Request.Session()` は core に足さない。D-083）。
- **Authentication**: `AuthenticationMiddleware` は WebSocket のハンドシェイクで `on_error` を呼ばず 403 で拒否する（Starlette は `on_error` を呼んで結果を捨てる）。`Requires` は例外ハンドラを通らず `{"detail": <Python の phrase>}` を直接書く（204・304 は本文なし）。ステータスの phrase は公開した `fastapi.StatusPhrase`（422 は "Unprocessable Content"）。バックエンドの panic と `AuthenticationError` でないエラーは 500（fail closed）。ルート単位のオプションは無く、ハンドラを包む／Mount する。

### 4.53 追加の値型・`items_`・bytes のモード（P1-15・P5-10・P1-22。参照: `.ref/pydantic`）
golden は実物の pydantic 2.14.4 から（items 約 3000 ケース、bytes 約 2000、types 約 2500）。
- **`items_*` タグ**: 要素（slice・array・set・map の値）への制約。**1 段のみ**（`items_items_*`・`items_format`・`items_discriminator` は Build エラー）。スカラー・`[]byte`・struct への `items_` は Build エラー。`ValidateValue` は要素制約を検査しない（Decoder と `SetFromStrings` は検査する）。
- **bytes**: `val_json_bytes`/`ser_json_bytes`（`utf8|base64|hex`）はブランクフィールド `_ struct{}` のタグ（pydantic の `model_config` に相当）で、ネストした struct には伝播しない。Go 拡張: メンバーの `format:"base64"|"hex"` は両方向の shorthand（JSON Schema の `format` としては出さない）。読み取りは URL-safe と標準の base64（パディング任意）、書き込みは URL-safe + パディング、または小文字の hex。`bytes_invalid_encoding` のメッセージとオフセットは Rust の base64・hex crate を再現。JSON Schema は FastAPI に合わせて `contentMediaType` と、base64 の方向に `contentEncoding: base64`（素の pydantic は `format: base64url`/`binary`）。`default` タグの bytes は生のバイト列。
- **`schema.Set[T]`**（`map[T]struct{}`）: 重複を落とし、`set_type` を報告し、`min`/`max_length` は重複を除いた個数（field_type "Set"）、出力はソート（Python は順序不定）、`uniqueItems: true`。`T` は値比較できる種別のみ（`Set[any]`・`Set[*T]`・`Set[[N]T]`・`Set[struct]` は Build エラー）。`type Tags schema.Set[string]` の定義型は map として扱われる。
- **`Date`・`TimeOfDay`**: `format: date`/`time`。ゼロ値や不正な日付・時刻（2020-02-30・hour 24 など）はエンコードエラー（pydantic はそもそも作れない）。`gt`/`ge`/`lt`/`le` は Build エラー（pydantic は date に許す）。数値入力の `TimeOfDay` は UTC。
- **`Email`**: email-validator 2.4 の stdlib 版。**再現しない**: Unicode の NFC 正規化（分解形の local part はそのまま）、idna パッケージの不正な Punycode ラベルのメッセージ（`a@xn--ab.com`）、全 Unicode 文字名。UTS 46 のマッピングは部分的（全角 ASCII U+FF01〜FF5E の ASCII 化、U+3002/U+FF0E/U+FF61 の `.` 化、U+00AD/200B/2060/FEFF の除去、小文字化。合字・丸数字などは未対応）。golden の 2 入力が `typesGoldenKnownDiffs`。
- **`HTTPURL`・`AnyURL`**（root の `URL` は Starlette の `datastructures.URL` なので別名）: WHATWG（Rust の url crate）に従い、`url_too_long`（2083 バイト。パース前の入力長で検査）・`url_scheme`・`url_parsing` と正規化（末尾 `/`・ホストの小文字化・既定ポートの除去）を再現。**検証は SSRF 対策ではない**（ループバック・リンクローカル・プライベート・`0x7f.1` などの省略表記も受理）。`AnyURL` に長さ制限は無い（pydantic と同じ）が、Punycode は O(N log N)。`max_length` を旧 `url.URL` につけた場合は `too_long`（field_type Value。pydantic の `Annotated[AnyUrl, Field(max_length=N)]` と同じ）で、`url_too_long` は `HTTPURL` が出す。

### 4.54 Server-Sent Events（P5-06。参照: `.ref/fastapi/fastapi/sse.py`・`routing.py`）
ワイヤ形式は実物の FastAPI の ASGI メッセージ（chunk 境界を含む）と byte 一致（golden 30 リクエスト）。`FormatSSEEvent` は `format_sse_event` と一致し、`data`・`raw_data`・`comment` は `\r`・`\n`・`\r\n` で行に分割して各行に接頭辞を付ける（インジェクションで別のフィールドやイベントを作れない）。
- **フィールドの検証**: `event`・`id` は単一行、`id` に NUL 無し、`retry` ≥ 0、`data` と `raw_data` は排他（メッセージは Python の文言に従うものと Go の文言のものがある）。フレームワークが各イベントの書き込み前に呼ぶ。`FormatSSEEvent` を直接使う場合は検証されない。VT・FF・U+0085・U+2028・U+2029 は許す（FastAPI・仕様と同じ。`splitlines` で行分割するクライアントでは行の切れ目に見える）。
- **空文字の `id`・`raw_data`**: FastAPI は `id=""` で `id: `（クライアントの Last-Event-ID をリセット）、`raw_data=""` で `data: ` を送る。Go は string のゼロ値と区別できないので、Go の拡張 `ServerSentEvent.ResetID`・`EmptyData` で送る。空の `Event` は送らない。`Data` が nil インタフェース・typed-nil ポインタ・nil map・nil slice のときは未設定（Python の `None`）、空の非 nil slice は `data: []`。
- **エラー時**: FastAPI は task group をキャンセルしてバッファ済みのイベントを失うことがあるが、Go は yield 済みのイベントをすべて配送してから中断する。FastAPI は応答の開始前に producer を始めて 2 イベントを prefetch するが、Go はヘッダを送ってから反復する。`ServerSentEvent.Data` が struct のときは compact（Python の dataclass は `json.dumps` 形式）。keepalive の間隔（15 秒）に公開オプションは無い（FastAPI も私的な定数のみ）。
- **Build エラー**: ストリーム用のレスポンスクラス（`StreamingResponse`・`EventSourceResponse`）で戻り値が struct・slice・map・スカラーのルートは Build エラー（FastAPI はリクエスト時に失敗）。

### 4.55 ユニオン型（P1-19・P1-20。参照: `.ref/pydantic-core/src/validators/union.rs`）
実物の pydantic 2.14.4 の golden（132 スペック・1571 ケースのデコード、47 ケースのエンコード）と一致する。smart の exactness とフィールド数の同点処理、left_to_right、判別 union（`union_tag_*`・`model_attributes_type`）、エラーの `loc` のメンバーラベル、`Optional`・ネストした union・default。
- **JSON モードは実装しない**（D-085）: FastAPI は本文を Python モードで検証する。`UnionN.UnmarshalJSON` も Python モード。
- `(*Type).SetFromString` は戻り値が 1 件なので、union では先頭のエラーだけを返す。全エラーは `SetFromStrings`（パラメータの束縛が使う）。空の `UnionN` のエンコードは `SerializationError`。
- 非対応（`docs/design/union.md` §9）: callable の discriminator・custom error・ネストした判別 union・`Literal` メンバー・制約付きメンバー・`set`/`any` メンバー（pydantic の挙動は参考として golden に記録）。

（§4.46 の更新: P1-15・P1-22・P5-10 で `Set`・`Date`・`TimeOfDay`・`Email`・`HTTPURL` が入り、P2-15 の近似はすべて外れた。当時の残る差は `Set` の `default` の JSON Schema・header model の `missing` の `input` のキー・`*schema.Object` の jsonable（P2-27）と、union の response model（`extra-models/003`）、union の form model（`request-form-models` 006・007。P2-17）だったが、いずれも後に対応済み（§4.59）。）

### 4.56 チュートリアル互換テスト バッチ 2・DI（P5-09・P3-10）
- 件数: P3-10 は 36 ケース・759 リクエスト、P5-09 は 8 ページ・36 ケース・585 リクエスト。実物の FastAPI の ASGI 出力（status・headers・body・`/openapi.json`）と比較する。`compat/golden` に `body_parts`（binary・大きな本文の生成）、HEAD の本文の扱い、flush したレスポンスの `Content-Length` なし、`WithSendLog`（イベント順序）を追加。
- **意図的な差**: Go の `int` は 64 ビットなので 64 ビットを超える整数は 422（Python は 200）。tutorial008c は Go の cleanup が例外を握りつぶせない（api.md §5.2.3）ので、ステータス・本文・ヘッダは FastAPI の 500 と一致するがログだけが異なる。エラーの `input` に Python の `UploadFile` の repr が出る 6 リクエストは skip。`json-base64-bytes` の不正な UTF-8 の 2 リクエストは skip。
- **未対応**（P5-09 時点。`request-form-models` 006・007 と `extra-models/003` は P2-17 で対応済み。§4.59）: `request-form-models` 006・007（判別 union の form model。P2-17）、`extra-models/003`（union の response model）、`request-body-limits` の 100 MiB+1（メモリのため未検証）、`golden.RunPage` が `Startup`/`Shutdown` を呼ばない（lifespan のあるページは port 側で起動）。

### 4.57 security のチュートリアル互換テスト（P6-06）
7 ページ・15 ケースが実物の FastAPI と status・headers・body・`/openapi.json` で一致（FastAPI 自身の `test_security`・`test_authentication_error_status_code` 129 件も golden を作る FastAPI で通る）。`gen.py` に `freeze_time`（チュートリアルモジュールの `datetime.now()` を固定）を追加して JWT を決定的にした。**意図的な差**: パスワードハッシュの Argon2id（pwdlib）は標準ライブラリで検証できないので Go の例は SHA-256 の代替を使い、scenario のパスワードは両者で同じ判定になるもの（`secret`・`secretalice`）に限る。JWT は標準ライブラリの最小の HS256 で、PyJWT のトークンと byte 一致し、既定のクレーム検証（`exp`/`nbf`/`iat` は整数、`sub`・`jti` は文字列、空でない `aud` と HS256 以外のアルゴリズムは拒否）を再現するが、`exp` の数値文字列（PyJWT は `int()` で受理）は受理しない。

### 4.58 ストリーム・特殊な schema・`-Input`/`-Output` の分離（P4-03・P4-06。参照: `.ref/fastapi/fastapi/openapi/utils.py`・`_compat/v2.py`）
JSONL・SSE の `itemSchema`、`response_model=None`、`Response` の直接返却、HEAD、204/205/304 の本文なし、カスタムクラスの media type、binary、`responses` の deep merge、`default`/`5XX`、アプリとルータの `default_response_class` は、実物の FastAPI の `openapi.json` と byte 一致（golden 17 ケース。生成器の変更なし）。`-Input`/`-Output` の分離は 13 ケースで一致する。
- **分離の既定**: tutorial001 の `Item`（default を持つフィールド）は**1 つのまま**（`json_schema_serialization_defaults_required` の既定が False のため）。how-to ページ（`separate-openapi-schemas.md`）と参照ドキュメントの「`Item-Input`/`Item-Output` に分かれる」という記述は古い。分離が出るのはモデル設定か computed field があるとき。
- **Go での表現**: computed field と `model_config` が無いので、出力側の差は `JSONSchemaExtender`（serialization モードで `required`・`properties` を返す）で宣言する（D-086）。`separate_input_output_schemas=False` のとき、FastAPI は computed field を持つモデルでは `-Input`/`-Output` を残す（`_has_computed_fields`）が、Go は常に validation スキーマで 1 つにする。フォームの `Body_` と 2 つの同名モデルの Python のモジュール修飾名（`__main____Body_...`）は再現しない。
- `*T` のストリームの item は `T` として文書化する（FastAPI の `AsyncIterable[Item | None]` は `anyOf [Item, null]`。未対応）。

### 4.59 `Request.State`・分岐 panic・form の union モデル・Object の jsonable（P2-27・P2-28・P2-17）
- **`Request.State()`** は mutex 付きの `*RequestState`（`request.state.user = u` は `Set("user", u)`）。FastAPI の `request.state` は任意の属性代入だが、Go は型で守る。`App.State()` と lifespan の `State` は従来どおり map。
- **並列分岐の panic**は、ユーザーのミドルウェアには内部型 `*PanicError` として届く（`errors.As`・`Unwrap` は有効。`http.ErrAbortHandler` は包まない）。サーバエラー層・例外ハンドラ・cleanup は元の値を見て、500 のレポートとデバッグページは分岐の元のスタックを出す。
- **form の union モデル**（`Form(discriminator=...)`）は `form` のみ。`Opt[Union]` は不可（ポインタを使う）。`ctx` のキー順は pydantic の宣言順（`union_tag_invalid`: `discriminator, tag, expected_tags`）に合わせる。
- **`*schema.Object`**（順序付き dict）の値が `any` の結果として返るとき、`map[string]any` と同じ jsonable の規則（`time.Time` は `+00:00`、`Duration` は秒、`*float64` は `0.0`）を通す。header model の `missing` の `input` のキーはメンバー名（`x_client_name`）。`Set` の `default` は JSON Schema に出る。

### 4.60 OpenAPI のバイト単位の検証（P4-07）
`compat/cases/` の 271 ケースすべてで `/openapi.json` を、実物の FastAPI 0.168.4 が返したバイト列と比較する（`gen.py` が FastAPI のレスポンスの SHA-256 を `openapi.sha256` に記録し、`golden.Check` が Go のレスポンスのバイト列の SHA-256 と比べる。キー順・数値の表記（`1` と `1.0`）・エスケープ・コンパクトな区切りまで）。`known_openapi_diffs` の一覧は空で、`openapi_path` は `metadata/002` のみ。`core` の横断ケースは 41 → 54（`prefixItems`、重複モデル、`servers`、enum の default、カスタム schema フィールド、union と判別 union の body、examples、6 段の `include_router`、5 段の `generate_unique_id_function`）。Swagger UI・ReDoc・`oauth2-redirect` の HTML もバイト比較済み。OpenAPI の出力に残る意図的な差は無い。出力以外の差: Go の `int` は 64 ビット、header model の `extra_forbidden` の順序、`UploadFile` の repr を `input` に出せない。Go の `*T` で `T` が独自の JSON Schema を持つときは `anyOf [T, null]`（pydantic の `WithJsonSchema` は `str | None` 全体を置き換える）。

### 4.61 マルチプロセス supervisor・proxy headers・WebSocket の shutdown（P8-10・P8-09・P9-03。参照: `.ref/uvicorn/uvicorn/supervisors/multiprocess.py`・`middleware/proxy_headers.py`）
- **supervisor（unix のみ）**: `--workers N`（N>1）と `WEB_CONCURRENCY`。親が bind して自分自身のイメージを再 exec し、`ExtraFiles` で listener（fd 3..）と ping・pong のパイプを渡す（`FASTAPI_GO_WORKER=<ppid>:<n>` で worker を識別。親 pid・パイプの型・listener の `SOCK_STREAM` と `SO_ACCEPTCONN` を検査し、環境変数は読んだら消す）。worker は import 文字列が無いのでプログラム自身を同じ引数・環境で再実行する。`Config.Listener` との併用と、`Server` 単体での `Workers>1` は `ConfigError`。Windows は非対応（`ConfigError`）。
- **uvicorn との差**: (1) worker が終了コード 3（起動失敗）で終わると supervisor も 3 で終わる（uvicorn の親は 0）。(2) **新しいバイナリを反映するには supervisor を再起動する**: Linux は `/proc/self/exe` で自分のイメージを exec するので deploy でバイナリが置き換わっても respawn と SIGHUP は壊れない（同じ版で作り直す）。それ以外の OS は起動時のパスを再実行し、device・inode・mtime の変化を spawn ごとに検出して警告する（新しいファイルが実行されうる）。(3) respawn は slot ごとに指数バックオフ（500 ms〜30 秒。60 秒生きたらリセット。終了コード 0 は即座に再起動）、起動失敗のログは間引く（uvicorn は 0.5 秒ごとに即再起動）。(4) INT・TERM は即時に効き、進行中の再起動・health check を中断する。2 回目の INT・TERM は worker に SIGINT を送って強制終了させる。(5) SIGTERM は SIGCONT と一緒に送り、graceful タイムアウト（0 のとき 30 秒）+ 5 秒後も残る worker は SIGKILL。supervisor が消えた孤児の worker も同じ期限で強制終了する（uvicorn は無期限に join）。(6) worker が ping に答えるのは `Run`/`Main` が呼ばれてから: `main` の初期化は `--timeout-worker-healthcheck`（既定 5 秒）より短くする。(7) SIGHUP のローリング再起動は、新 worker が ready になってから旧 worker を退役させる。TTIN・TTOU で増減（最小 1）。
- **proxy headers**: server は最外層（`httpguard`）で `internal/proxyheaders`（`middleware.ProxyHeaders` と共有）を適用し、アクセスログ・TRACE にも反映する。`*` と完全一致するときだけ全ピアを信頼（`" * "` は信頼しない）。UNIX ソケットのピアは `*` のみ。`--ws none` のときはアップグレードを断り、`X-Forwarded-Proto` に ws の形を与えない。`--root-path` は `path` と `raw_path` の前に付く（既にプレフィックスを持つリクエストは 404）。`Config.RootPath` の ASCII 検証はしない（uvicorn はリクエストごとに失敗する）。
- **WebSocket**: `--ws-max-size`・`--ws-max-queue`・`--ws-ping-interval`・`--ws-ping-timeout`・`--ws-per-message-deflate` を接続ごとに適用（`internal/wsconfig`）。shutdown では生きている接続に close 1012（理由なし）を送り、peer の close の echo を graceful タイムアウトと force exit を上限に待つ（uvicorn は transport を即座に落とす）。shutdown 開始後に受理された接続は即座に閉じる。101 のレスポンスにも既定のヘッダ（`Server`・`--header`）と `Date` が付く。
- **WebSocket の `Shutdown(ctx, code, reason)`（P13-10。設計: `docs/design/api-review.md` B5）**: close フレームは **ctx が切れていても必ず 1 回送る**。ctx が縛るのは、その後の「ピアの close の返答を待つ」部分だけで、ctx が先に終わると transport を落として ctx のエラーを返す（接続の `CloseTimeout` とのどちらか早い方）。アプリのハンドラに見える `WebSocketDisconnect` は、どちらの場合も呼び出した `code` / `reason`（1012）。uvicorn は graceful shutdown の context を渡す。`--timeout-graceful-shutdown 0`（`TimeoutGracefulShutdown: -1`）では context は最初から切れているので、返答は待たずに 1012 だけを送り、Run は返答を待たない。タイムアウトが切れてハンドラを取り消す前に、サーバは書き込みのために最大 1 秒（`wsFlushGrace`）だけ goodbye の終了を待つ（強制終了では待たない。uvicorn はタスクを取り消す前に同期的にフレームを書く）。`(*WebSocket).Close(ctx, …)` も同じ形になり、ctx が切れていてもフレームは送られる。
- **WebSocket の設定（P9-08）**: 設定はリクエストの context（`internal/wsconfig`）経由で `fastapi.WebSocket` に渡り、ルートの `AcceptConfig` が上書きできる。実サーバ（`uvicorn.Run`）の結合テストで、`--ws-max-size` の超過は close 1009、`--ws-ping-interval` / `--ws-ping-timeout` は pong の無いクライアントを 1011 `keepalive ping timeout` で切断し、`--ws-per-message-deflate` が偽なら 101 に `Sec-WebSocket-Extensions` が出ないことを確認した。**差**: (1) uvicorn を通さない素の `net/http`（`httptest.Server` と `fastapitest`）では `WebSocketConfig` のゼロ値（16 MiB・ping なし・圧縮なし）が既定で、uvicorn の既定（20 秒の ping と timeout・圧縮あり）とは異なる。(2) `AcceptConfig` はゼロ値を未設定として扱うので、ルートからサーバの ping や圧縮を無効にはできない。(3) `--ws-ping-interval` / `--ws-ping-timeout` の 0 は既定（20 秒）、負値が無効（uvicorn の `None`）。(4) **不具合の修正**: net/http はハイジャック後でも、自前の bufio.Reader 越しの read が失敗するとリクエストの context をキャンセルする。以前は相手の切断・keepalive 失敗の後に `ReadMessage(r.Context())` が close エラーではなく `context canceled` を返すことがあった（ルートはこれを未処理のエラーとして記録した）。`wsproto.Upgrade` は、すでに読み込み済みのバイトを先に返したうえで、素の `net.Conn` から読むようにした。

### 4.62 WebSocket ルート・Frontend（P9-05・P7-08。参照: `.ref/fastapi/fastapi/routing.py`・`exception_handlers.py`）
- **WebSocket ルート**: path・query・header・cookie・`depends`・`security` を HTTP と同じ束縛・検証・solver で解決する（lifespan 依存・`max_concurrency`・並列・`Override` が効く）。`WebSocketRequestValidationError` は close 1008 で、**reason は 123 バイトに収めた JSON 文字列**（FastAPI はエラーのリストをそのまま渡すが、フレームに入らない）: フル → `{type,loc,msg}` → `{type,loc}` → 先頭の何件か → `[]` の順に縮める（UTF-8 の途中で切らない）。accept 前の拒否は実サーバでは HTTP 403（FastAPI の TestClient は 1008 の切断として見せる）。accept 後の panic・通常のエラーは close フレームなしで切断する（uvicorn と同じ）。**`*WebSocketDisconnect` をハンドラが返すと静かに終了する**（FastAPI は未処理の例外としてサーバが記録する）。**ユーザーの `ExceptionHandler[E]` は WebSocket ルートに効かない**（`WebSocketException`・`WebSocketRequestValidationError` のハンドラの差し替えは未対応）。WebSocket ルートやその依存に `*Request`・`*BackgroundTasks` を置くと Build エラー（FastAPI は `BackgroundTasks` を注入するがタスクは実行されず、`Request` は埋まらない）。cleanup は接続の終了後に function スコープ → request スコープの順（`context.WithoutCancel` で最後まで走る）。
- **Frontend**（`App.Frontend`・`APIRouter.Frontend`）: 低優先度のルート（ルート・405・redirect_slashes の後、最長パス順）。fallback は `auto`・`index.html`・`404.html`・`none`、`Accept` による判定（q の細部は FastAPI と一致。ただし Python の `float()` が受理する Unicode の数字は非対応）。依存は GET と HEAD でだけ実行する。ファイル名は Starlette より厳格: `..`・`//`・NUL・バックスラッシュ・不正な UTF-8 は「無い」として fallback に回る（FastAPI は `normpath` で正規化して配信する）。`FrontendDir` はシンボリックリンクがディレクトリの外へ出るのを拒否する（`os.OpenRoot`）が、**`FrontendFS(os.DirFS(...))` は渡された FS を信頼してシンボリックリンクを辿る**。ドットファイルも配信される（FastAPI と同じ）。function スコープの cleanup は応答の書き出し前（FastAPI は両方の exit stack を応答全体に張る）。`FASTAPI_ENV=development` はディレクトリの存在検査をスキップする（警告のみ。他の挙動は変えない）。命名は D-089。

### 4.63 チュートリアル互換テスト バッチ 3（P7-12）
14 ページ・35 ケース・428 リクエストが、実物の FastAPI の status・headers・body・`/openapi.json`（バイト単位）と一致。ハーネスに `cwd`・`cwd_ref`・`cwd_tmp`・`env`・`volatile_headers`、絶対 URL のリクエスト、httpx 流のドットセグメントの除去、gzip の本文の展開、`PYTHONHASHSEED=0` の固定を追加。
- **代替**: ルートクラス → HTTP ミドルウェア（001・003）か `RequestValidationError` の例外ハンドラ（002。ミドルウェアは例外ハンドラの外側なので不正な gzip の本文には自分で 400 の JSON を返す）。WSGI → `http.Handler` のマウント。Jinja2 → `html/template`（コンテキストエスケープで URL 属性の値がパーセントエンコードされる）。`on_event` → lifespan。SQLModel と SQLite → メモリ上の fake `Session`（SQLModel の table model は入力を検証しないが Go は 422、`id` を最後にシリアライズするがスキーマは先頭に書く）。
- **比較の緩和**: `Last-Modified`・`ETag`・`X-Process-Time`・`X-Response-Time` は存在のみ、gzip の本文は展開して、multipart の `byteranges` の境界は Python がランダムなのでシナリオに入れない。
- **未対応**（P7-12 時点）: `events/github`（api.github.com にアクセスする）、`testing-lifespan`（P13-04 時点でも未作成。§3.2 の No. 32）。`testing` の WebSocket の部分は P9-06、`async-tests` は P12-05 で対応済み。
- **バグ（P7-13 で修正）**: マウントした `staticfiles.Handler` の 404・405 が text/plain（FastAPI は app の例外ハンドラによる JSON と `Allow: GET, HEAD`）。`GET /static//sample.txt` は Go が 404（Starlette は正規化して配信）: **後者は意図的な差**（`//` の拒否は Frontend と同じ厳格なルール。§4.62）。

### 4.64 マウントした StaticFiles のエラー応答（P7-13）
Starlette の `StaticFiles` は `HTTPException` を投げ、app の例外ハンドラが応答を書く。Go でも `fastapi.RaiseHTTPException(w, r, exc)` で同じにした（D-090）: App の中では panic して例外層が答える（status ハンドラ → `ExceptionHandler[*HTTPException]` → 既定の JSON `{"detail": ...}`。405 には `Allow: GET, HEAD`。外側のミドルウェアのヘッダが付く。マウントしたサブ App は自分のハンドラが先に答える）。`staticfiles.Handler` を App の外で単体の `http.Handler` として使うと Starlette の既定の text/plain。HTML モードの `404.html` と WebSocket アップグレードの 403 は Starlette と同じく通常の応答。**意図的な差**: `staticfiles.Handler`・`Frontend` は空のセグメントを含むパス（`GET /static//sample.txt`）を 404 にする（Starlette は正規化して配信する。`//` を許すとキャッシュやアクセス規則を迂回する別 URL ができるため。1 URL 1 ファイル）。

### 4.65 OpenTelemetry（P12-01。参照: `.ref/fastapi/fastapi/telemetry/_asgi.py`・`_api.py`・`_runtime.py`）

コアには `Instrumentation` インタフェースだけを置き（`fastapi.Telemetry(inst)`）、OTel の実装は `telemetry` パッケージにある。span 名・属性名・`fastapi.*` の operation span・メトリクス名と単位とバケット・ログイベント名・`FASTAPI_OTEL_AUTO_CONFIGURE`・`OTEL_SDK_DISABLED`・クエリの機密値の伏せ（`REDACTED`）は FastAPI に合わせた。意図的な差異:

- server span は**ハンドラが戻った時点**で終わる（FastAPI は ASGI の最後の body メッセージ）。dependencies の span には body の読み取りが含まれる（Go の binder がソルバの中で body を読むため）。
- `code.function.name` は Go の関数シンボル、`error.type` は `pkgpath.TypeName`、`exception.stacktrace` は Go のスタック。
- Go の OTel SDK は、既存の provider にメトリクスの reader やログの processor を足せない。自動設定は、グローバルの meter・logger provider が未設定のときだけ SDK の provider を作り、設定済みなら警告を出して触らない（TracerProvider には span processor を足せる）。自動設定のレジストリと flush はプロセス全体で、FastAPI の `atexit` の代わりに `Close` を呼ぶ（`Startup`・`Shutdown` は `App.Startup`・`App.Shutdown` に従う）。
- 既定の propagator は、グローバルの propagator に fields が無いときの TraceContext + Baggage。`OTEL_PROPAGATORS` は読まない。
- WebSocket のハンドシェイクを拒否した（検証失敗・accept 前の close）span に `http.response.status_code=403` が付く（FastAPI は `http.response.start` からだけ状態を読むので付かない）。
- 機密のクエリキーの集合は FastAPI と同じで大文字小文字を区別する（`X-Amz-Signature` など。`access_token` や `api_key` は伏せない）。
- `GetTelemetryData` の `TelemetryData` は同期的な processor（ログの record と同じ goroutine）からだけ読む。別 goroutine からの読み取りは同期されない（FastAPI と同じ注意）。


### 4.66 `fastapi-go` CLI（P12-02・P12-07。設計: `docs/design/cli.md`。D-104・D-105）
FastAPI の `fastapi` コマンド（fastapi-cli）に相当する。fastapi-cli の原典は `.ref/` に無いので、対応表の一部は未確認（`cli.md` §2.4）。
- **`dev` は debug を有効にする**: FastAPI の `fastapi dev` は debug を有効にしない（`FASTAPI_ENV=development` と reload だけ）。Go 版は P12-04 の開発体験（トレースバックのページ・ルート一覧）を `dev` で自動にするため、子に `FASTAPI_GO_DEBUG=1` を渡す（既にあれば尊重。`--no-debug` で止める）。`--host` が loopback 以外なら stderr に `debug pages are exposed on a non-loopback address` の警告を出す。
- **`FASTAPI_GO_DEBUG`**（FastAPI に無い）: 真（`1 true t yes y on`）なら `core.New` の debug の既定が true。`Debug(true|false)` オプションが常に優先する。**`fastapi-go run` は子の環境から取り除く**ので、開発者のシェルに残っていても本番で debug にならない。バイナリを直接起動するときは環境変数がそのまま効く（本番の環境に設定しない）。
- **隠しフラグ `--fastapi-go-export=SPEC` とマーカー `FASTAPI_GO_EXPORT=1`**（FastAPI に無い。`python -c 'print(json.dumps(app.openapi()))'` に相当する）: `uvicorn.Main` が処理し、`openapi`・`sdl`・`proto` のコマンドが使う。**環境変数 `FASTAPI_GO_EXPORT=1`（CLI が設定）があるときだけ**処理し、無ければ終了コード 2・stdout 空で、サーバも立てない（`Introspection(false)` などを argv の制御だけで迂回させないため。脅威モデルは `cli.md` §4.5・`graphql.md` §8.6.9）。`dev`・`run` はマーカーを子に渡さない。`uvicorn.Run` に自前の `Config` を渡す main は、このフラグを処理しない。
- **`dev` は Unix のみ**（リロードあり。`uvicorn.Reload` が Windows では `*ConfigError`）。`dev --no-reload`・`run`・エクスポート・`new` は Windows でも動くが CI では未検証。
- **非対応（fastapi-cli にあるもの）**: `--entrypoint module:app`・`--app`・`pyproject.toml` の `[tool.fastapi] entrypoint`（入口は main パッケージの `main()`。`PKG` で選ぶ）、`fastapi cloud`・`fastapi login` など。
- **子の孤児化**: CLI が SIGKILL で死ぬと `run`・`dev --no-reload` の子が残る（Linux は `Pdeathsig` で道連れにする。他の OS は既知の制限）。
- `new` は `--module`・`--version` を検証する（`go.mod` への directive の注入を防ぐ）。`proto -o` はシンボリックリンク経由を含め、出力ディレクトリの外へ書かない。

### 4.67 GraphQL（P10-02〜P10-10、P10-12。設計: `docs/design/graphql.md` §8.9。参照: Strawberry 0.345.3、graphql-js v16、graphql-core 3.2.7、GraphQL over HTTP 2024 年版）
FastAPI 自体は GraphQL を持たない。互換の対象は `how-to/graphql.md` の Strawberry の例（`POST /graphql` の応答と `/openapi.json` の `/graphql`）で、`compat/cases/graphql/001` の golden で検証する（成功の応答と openapi.json はバイト単位で一致）。意図的な差異:

- **DI と検証**: Strawberry は依存性注入を持たず（`info.context` で request を読む）、本プロジェクトは REST と同じ DI と制約タグを使う（検証の違反は `BAD_USER_INPUT` で、`extensions.detail` に REST の 422 と同じ配列が入る）。
- **応答の鍵の順**: エラーのある応答は `errors` → `data`（graphql-js v16 と同じ）。Strawberry（graphql-core）は `data` → `errors`。検証エラーと構文エラーの compat ケースはこのため `skip`（文言も graphql-js のもので、Strawberry の `extensions` 無しの文言と違う）。
- **HTTP のステータス**: GraphQL over HTTP の **2024 年版**（`Accept: application/graphql-response+json` なら実行できない要求は 400、`application/json` のみなら 200 と `errors`）。現行の作業草案の 422 / 294 は使わない。実行された要求（全フィールドが失敗でも）は常に 200。
- **変数の型変換の文言**: 値の表示は graphql-js の `inspect` ではなく compact な JSON。ただし `inspect` と同じく切り詰める（文字列 100 バイト、リストと object は先頭 10 件、3 段より深い入れ子は `[Array]` / `[Object]`、全体 512 バイト。エラーは最大 50 件）。メッセージに引用するクライアントの名前（未知のフィールド名、enum の値、パスのキー）も 100 バイトで切る。変数の `Int` は `1.0` のような整数の float を受ける（graphql-js と同じ）。
- **カスタムスカラー**: `DateTime` などの書式の誤りは、変数でも request error ではなくフィールドの `BAD_USER_INPUT`（pydantic の `detail` を載せるため。仕様は request error を求める）。
- **`@defer`**: 無視して通常どおり実行する（introspection の `directives` にも載せない）。`@stream`・カスタムディレクティブ・Federation・入力 union は無い。
- **`errors` の順**: 結果の位置の前順（graphql-js は発生順）。1 つの位置に記録するエラーは 1 つ。graphql-js の同期経路は Non-Null の失敗で後続の兄弟を実行しないが、本実装は並列なので兄弟のエラーも返す。
- **未知のエラーはマスク**: 既定で `Internal Server Error`（`MaskErrors` の既定は App が debug でないこと）にして、REST の 500 と同じ経路で報告する（Strawberry・graphql-js は `str(e)` を出す）。5xx の `HTTPException` も報告する（REST は `HTTPException` を報告しない）。
- **cleanup の失敗**: HTTP の 1 結果の operation で function スコープの cleanup が失敗すると、REST と同じく例外層の応答（500 など）になり、GraphQL の形にならない。
- **並列と cleanup の順序**: 並列のリゾルバが共有する依存の cleanup の順序は「解決を終えた順の逆」で、実行ごとに変わりうる（REST の並列解決は辺の順に揃える）。`MaxParallelism(1)` も位置順の実行は保証しない。決定的なのは `data` と `errors`。
- **出力の nil のスライス**は `[]`（型は `[T!]!`。`null` にするにはスライスへのポインタ）。
- **`isOneOf`**: introspection で入力 object は false、それ以外は null。**`__DirectiveLocation`** に `DIRECTIVE_DEFINITION` を含む（graphql-core 3.2.7 は持たない。gqlparser の prelude が新しい仕様）。組み込みスカラー `Int`・`Float`・`ID` は参照されたときだけ `types` と SDL に載る。
- **introspection のコスト（D-099）**: `MaxComplexity` を設定すると、ルートの `__schema` / `__type` 1 つにつきスキーマの型数（introspection の型を含む）を複雑度に足す（graphql-js は何も数えない）。`__schema` / `__type` は `MaxDepth` の外。`Introspection(false)` でも「Did you mean」の提案はスキーマの名前を漏らす（公開 API では introspection を切るだけでなく、フィールドごとの認可を resolver で行う）。GraphiQL のページは `X-Frame-Options: DENY` と `frame-ancestors 'none'` を付ける。
- **GraphiQL**: エンドポイントの URL はブラウザの `window.location` から作る（`Request.BaseURL()` を使わない。Host の偽装がページに入らない）。`GraphiQLAssets` は JS と CSS だけを差し替え、React は CDN のまま、差し替えたファイルには `integrity` が付かない。GraphiQL 3.x の fetcher は graphql-sse に未対応で、`WebSocketTransport(false)` では購読できない。
- **HTTP トランスポート**: 1 つの multipart パートを複数のパスにマップする `map` は 400（仕様と Strawberry は許す。`UploadFile` は並行使用できず、複製はメモリの増幅になる）。GET の重複するクエリパラメータは 400（Starlette は最後の値）。APQ は 64 KiB を超えるクエリを保存しない。HEAD は 405。GET の mutation は 405。multipart は `GraphQL-Require-Preflight` などのヘッダを要求する（`UploadCSRFPrevention`）。必須の `file` の引数は SDL では `Upload`（nullable）のままで、欠落と明示の `null` は `BAD_USER_INPUT`。
- **DataLoader**: `LoaderCache` はバッチ全体の失敗をキーごとにキャッシュする（graphql-js のキャッシュは消す）。
- **subscription**: graphql-sse は実行開始後の失敗がすべて 200 のストリーム、バッチを SSE で受けると 400。`connection_init` のタイムアウト（既定 3 秒）は ack までで、ping では延びない。旧 `graphql-ws` サブプロトコルと graphql-sse の single connection mode は未対応（4406）。`MaxOperationsPerConnection` 超過は close ではなく該当 id への `error`。
- **WebSocket の Origin（D-101）**: GraphQL の WebSocket ルートは、`Origin` ヘッダがあり `Host` と一致しないハンドシェイクを既定で 403 にする（Origin 無しの非ブラウザは通す）。ルート `fastapi` の WebSocket の既定（任意の Origin。uvicorn・Starlette と同じ）は変えない。許可を足すのは `WebSocketAllowedOrigins`、置き換えは `WebSocketCheckOrigin`。`RouteOptions`（`Dependencies` を含む）は WebSocket に効かず、認証は `OnConnect` で行う。
- **`SafeLimits()` の値**: 深さ・複雑度（5000。`DefaultListSize` は 10）・トークン数（15000）・`MaxOperationsPerConnection(32)`・`WebSocketMaxMessageSize(1 MiB)` などをまとめて設定する。opt-in（既定は Strawberry・graphql-js と同じく無制限）。`MaxComplexity` は list の見積もり（`ListSizeArg`、`DefaultListSize`）が実際の大きさと合っているときだけタスク数の上限になる。`Batching(n)` の制限は operation ごとに効く（n × `MaxComplexity`、n × `MaxParallelism`、n セッションを先に開く）。
- **隠しフラグ `--fastapi-go-export`（`fastapi-go sdl`）**は `Introspection(false)` を越えて SDL を出すので、マーカー `FASTAPI_GO_EXPORT=1` が無いと拒否する（§4.66。環境変数かバイナリを制御できる者は防げない）。
- **telemetry**: 分類は `WithErrorPresenter` の前のエラーを見る。クエリ文書は `GraphQLDocument(true)` のときだけ `graphql.document` に載せる。変数と引数の値は属性にもログにも載せないが、検証エラーの `input` は REST と同じく `TelemetryData.Errors` に入り、失敗した provider の `exception.message` にそのメッセージが入りうる。

### 4.68 ストリーミング応答の Flush とチャンクの境界（P13-02。参照: uvicorn の `h11_impl.py`・`httptools_impl.py`、Starlette の `StreamingResponse`）

- **差。** FastAPI + uvicorn は、`yield` した項目（ASGI の `http.response.body` メッセージ）ごとに 1 つの HTTP チャンクを送る。FastAPI Go（`StreamingResponse`、JSON Lines、SSE）は、生成側が待たずに次の項目を出すとき、**隣り合う項目が 1 回の `Flush`、つまり 1 つの HTTP チャンクを共有する**。`Flush` は、保留中のバイトが 16 KiB に達したとき、生成側が次の項目をすぐに出さないとき、ストリームが終わる前・失敗する前（生成側のエラーと panic、Content-Length の違反、deadline）に行う。
- **同じもの。** 本体のバイト列、行とイベントの区切り、`Content-Type`、ヘッダの先出し、切断時の挙動、ストリームの途中のエラー、バックプレッシャ、SSE のキープアライブ。バイト列は同一で、チャンクの切れ目だけが違う。
- **観測できるか。** HTTP のクライアントは `Transfer-Encoding: chunked` の切れ目を本体と区別しない（RFC 9112）ので、実クライアント（`EventSource`、curl、httpx、ブラウザの fetch）では観測できない。観測できるのは、チャンクの切れ目をそのまま見る生のソケットか、`Flush` ごとに記録するテスト用の `ResponseWriter` だけである。
- **待つ生成側。** I/O、sleep、チャンネルなどで次の項目が遅れるとき（生成側がプロセッサを譲って待つ約 250 µs / 32 回のあいだに次が来ないとき）は、**項目ごとに `Flush` される**。ライブのストリームは、項目が出た時点でクライアントに届く。
- **理由。** `jsonl`（1000 行）は 1 行ごとの `Flush`（`write` システムコール）で CPU の 99% を使っていた。バッチにして、1 リクエストの `write` が 1002 回から約 22 回になり、スループットは約 5.8 倍になった（`docs/benchmarks.md` 11.2）。
- **互換 golden を緩めた理由。** `core` の `TestStreamGolden` と `TestSSEGolden` は、FastAPI の ASGI メッセージの境界（項目ごと）を記録しており、`Flush` ごとのチャンクと比べていた。比較を「バイト列が同じで、`Flush` の境界が記録の境界のどれかである」（`coalescedEqual`、`coalescedPrefix`）に緩めた。切れ目の分割や、項目の並べ替えと欠落は、今までどおり失敗する。`TestSSEGoldenSlow` は、ping の個数が時間で変わるので、イベントに分けて連続する ping を 1 つにして比べる（以前も ping は 1 つにまとめていた）。

### 4.69 gRPC-Web（P11-10。設計: `docs/design/grpc.md` §9.16。参照: gRPC-Web の仕様（PROTOCOL-WEB.md）、grpc-go v1.84.1）
FastAPI 自体は gRPC-Web を持たない。互換の対象は gRPC-Web の仕様と、同じサービスを gRPC で配信したときの挙動（§9.9）である。意図的な差異と本実装の決定:

- **状態は常にトレーラフレーム**: 状態は、メッセージが 1 つも無くても本文末尾のフレーム（フラグ `0x80`、`name: value` の行）で返す。HTTP ステータスは常に 200。Trailers-Only のヘッダ形式は使わない。
- **`Grpc-Status` の写し**: 状態は HTTP トレーラにも `Grpc-Status` として写す（`http.TrailerPrefix`）。telemetry が状態を読むためで、ブラウザは無視する。
- **テキスト版の断片**: `-text` の応答は、flush ごとに保留分をパディング付きで書き切る base64 の断片の連結で、最後のトレーラの断片もパディング付きである。クライアントは全体を 1 回の `atob` ではなく断片ごとに復号する。
- **テキスト版のリクエスト**: base64 はパディング付きの断片の連結と CR / LF を受け付け、復号できた分を先に返す。不正または途中で切れた base64 は `Internal`。
- **HTTP/1.1 の制限**: HTTP/1.1 では client-stream と bidi のメソッドを `Unimplemented` にする（HTTP/2 では拒否しない。gRPC-Web のブラウザのクライアントはクライアントストリームを送れないので、実質は 1 メッセージのリクエストだけ。HTTP/2 での動作は専用のテストを持たない）。HTTP/1.1 では全二重を使えず、応答を書き始めると net/http が未読の本文を捨てるため。
- **読み取り期限**: HTTP/1.1 では `grpc-timeout`（とリクエストの ctx の期限の早いほう）を接続の読み取り期限にも設定し、本文を途中で止めるクライアントを `DeadlineExceeded` で切る。期限は `http.Server.ReadTimeout`（0 でなければ。`Accept` の時点から数える）を超えて延ばさない。`ReadTimeout` が呼び出しの期限より先に読み取りを切ったときの状態は `DeadlineExceeded` ではなく `Canceled`（i/o timeout）になる。
- **メタデータの除外（全トランスポート）**: 入力のメタデータから hop-by-hop ヘッダ（`Connection` に列挙されたものを含む）を落とし、出力のメタデータから hop-by-hop と `content-length` を落とす。この規則はプレーンな gRPC にも及ぶ。これらの名前の応答メタデータは、gRPC でも無視される。
- **CORS は 2 か所に設定する**: gRPC-Web の POST は App のミドルウェアより前で答えるので、CORS は App と `grpcx.WebMiddleware` の両方に置く。preflight（OPTIONS、Content-Type なし）は REST 側に流れるので、App の CORS が答える。
- **ミドルウェアの範囲**: `WebMiddleware` は gRPC-Web のリクエストにだけ掛かる。その中の panic は grpcx では回復しない。App のミドルウェア（認証を含む）は gRPC-Web にも掛からない（`docs/design/grpc.md` §9.2.2。認証は interceptor かサービスの中で行う）。
- **振り分け**: `application/grpc-web`・`+proto`・`-text`・`-text+proto` だけを gRPC-Web とする（`-text` の後は `+`・`;`・終端のみ）。`application/grpc-websocket` などは gRPC-Web ではなく、REST 側で 404。`GRPCWeb(false)` なら gRPC-Web の content type も REST 側で 404。`+json` など proto 以外は `Unimplemented`（`only proto is served`）。
- **Connect は未対応**: 見送った（理由は `docs/design/grpc.md` §9.16。JSON の写像が要る）。
- **検証**: テスト内の gRPC-Web クライアントで、4 つの content type × HTTP/1.1・h2c の unary と server-stream、エラー、メタデータ、コードファーストの検証エラー、CORS、gRPC と REST の同居、`GRPCWeb(false)`、`SamePort(false)`、`WebMiddleware` の範囲、server-stream の flush を確かめる。base64 の読み取りは `FuzzBase64Reader` で fuzz する。
