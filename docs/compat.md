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
  - `DeleteCookie` は `CookieSecure()` などのオプションで secure / httponly / samesite / partitioned を指定できる。既定は samesite=lax。
- **`JSONResponse` のキー順と float 書式**: `internal/jsonx` に従う（`encoding/json` 準拠。キーは昇順、`1.0` は `1`）。Python の `json.dumps` は挿入順と `1.0` を使うので異なる。（理由: 要確認）
- **バックグラウンドタスクの失敗・panic**: `*BackgroundError` として返す。レスポンスは配信済みなので、App 層はログに残すだけで接続は中断しない。

### 4.12 ルートパッケージ: App（P2-03）

- **`AddMiddleware`**: Build 後に呼ぶと panic する（Starlette の RuntimeError と同じ）。
- **title / version の必須検査**: `New` の assert ではなく、Build の集約エラー（`*BuildError`）で報告する。
- **デバッグページ**: Python のトレースバックではなく Go のスタックを表示する（見た目も Starlette と異なる）。
- **500 のあとの報告**: Starlette は例外を再 raise するが、Go は `internal/srverr` の Reporter（無ければ slog）に報告する。（理由: 要確認）
- **レスポンス開始後の panic**: 接続を中断する（`http.ErrAbortHandler`）。
- **コンストラクタ引数**: `middleware=`・`exception_handlers=`・`telemetry=`・`routes=`・`on_startup=`・`on_shutdown=`・`root_path=` に対応するオプションは無い。前の 2 つは `AddMiddleware` / `ExceptionHandler`、telemetry は `telemetry` パッケージで扱う。残りは deprecated。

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
