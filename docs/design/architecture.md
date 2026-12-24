# 目的とアーキテクチャ（元 CLAUDE.md §1・§4・§6・§7）

元 `CLAUDE.md` の §1（目的）、§4（アーキテクチャ）、§6（Python → Go 対応表）、§7（goroutine の活用方針）を、PH-09（2026-12-23）で逐語のまま移した文書である。`CLAUDE.md` の同じ番号の節には要点だけを残している。

- **節番号は元 `CLAUDE.md` の番号をそのまま使う。** 「CLAUDE.md §4.3」「CLAUDE.md §7」という参照は、本書の §4.3・§7 を指す。
- **いつ読むか**: パッケージの置き場所やリクエスト処理の層を決める・実装するとき（P1・P2・P3・P7 など）、goroutine を使う設計をするとき、Python の概念の Go での対応を確かめるとき、成功の定義や非目標の細部を確かめるとき。
- **正の所在**: 公開 API の正は [`api.md`](api.md)、設計判断の履歴は `PLAN.md` の決定ログ。本書と食い違う場合はそちらを正とし、本書を直す（直すときは `CLAUDE.md` の要点も合わせる）。§1 の冒頭の 1 文と「非目標」は `CLAUDE.md` §1 にも逐語で残しているので、変えるときは両方を直す。
- 本文中の「§N」は、特に断りがなければ元 `CLAUDE.md` の節番号である。§2・§3・§10〜§14 は `CLAUDE.md`（§2 の後半は [`../README.md`](../README.md) §2）、§5 は [`api.md`](api.md) 付録 A、§8・§9 は [`graphql.md`](graphql.md)・[`grpc.md`](grpc.md)、§15・§16 は [`../harness/`](../harness/) にある。

---

## 1. 目的

FastAPI Go は、Python の **FastAPI**（とその土台の Starlette・Pydantic）と ASGI サーバ **uvicorn** を Go で再実装した REST API フレームワークである。

- **FastAPI と同等の機能・拡張性・インターフェイス・開発体験**を提供する。型を宣言するだけで、次のものが手に入る。
  - リクエストのパースと検証
  - 依存性注入（DI）
  - OpenAPI 3.1 の自動生成
  - Swagger UI / ReDoc
- **Go の利点を最大限に活かす。**
  - GIL がないので goroutine で真に並列に処理できる。
  - 静的型とジェネリクスで型安全にする。
  - 起動時に全体をコンパイルし、リクエスト処理のオーバーヘッドを小さくする。
  - 単一バイナリで配布できる。
- **uvicorn 相当のサーバ**を `uvicorn` パッケージとして同梱する。設定項目、ライフサイクル、運用時の挙動を再現する。
  - 再現する運用挙動: graceful shutdown、proxy headers、ワーカー、リロード、アクセスログ。
- **GraphQL と gRPC を標準搭載する。** REST と同じモデル定義・同じ DI・同じ検証エンジンで動かす。

### 成功の定義
1. FastAPI 公式ドキュメント（`docs/en/docs/tutorial`、`advanced`）の各ページ相当のサンプルを FastAPI Go で書ける。同じリクエストに対して、次のものが一致する。
   - ステータスコード
   - JSON（バリデーションエラーの形式を含む）
   - 主要なヘッダ
   - 同等の OpenAPI ドキュメント
2. FastAPI + uvicorn と比べて、スループットとレイテンシが大幅に良い。代表的なベンチマークで 10 倍以上を目標にする。
3. Go 開発者にとって自然である。具体的には次の点を満たす。
   - `net/http` と互換
   - `context.Context` を受け取る
   - エラーは `error` で返す
   - 標準ツール（`go build` / `go test`）だけで完結する

### 非目標
- Python コードとのソース互換、および Python 実行環境との相互運用。
- ASGI プロトコルそのものの再現。Go では `http.Handler` が ASGI の役割を担う。
- Pydantic v1 互換。
- FastAPI / Starlette の deprecated API（`on_event`、`example=`、`regex=`、`ORJSONResponse`、`routes=` など）。
- Python 固有の実装上の工夫の模倣（threadpool、anyio、ContextVar のトリックなど）。

---

## 4. アーキテクチャ

### 4.1 レイヤ対応

```
 Python                          Go (FastAPI Go)
 ─────────────────────────────── ───────────────────────────────────────────────────────
 uvicorn (ASGI server)       →   uvicorn/        net/http.Server ベースのサーバ・CLI・supervisor
 ASGI (scope/receive/send)   →   net/http        http.Handler / ResponseWriter / Hijacker / context
 Starlette (toolkit)         →   core/（Request/WebSocket、レスポンス、データ構造）, internal/routing,
                                 middleware/, staticfiles/, templating/
 Pydantic                    →   schema/         検証・型変換・シリアライズ・JSON Schema
 FastAPI                     →   core/（App、APIRouter、DI、例外）, openapi/, security/, fastapitest/
                                 （公開名はすべてルート fastapi のファサード。fastapi/__init__.py と同じ役割。
                                  core/ の下への分割（datastructures、responses、exceptions、di）と internal/ への
                                  切り出し（conninfo、params、depgraph）は完了。配置は layout.md §3.2）
 (拡張)                      →   graphql/, grpcx/, telemetry/, settings/, cmd/fastapi-go/
```

### 4.2 ディレクトリ構成（目標）

```
fastapi-go/                      module github.com/shibuiwilliam/fastapi-go
├── doc.go                       package fastapi: 公開 API のファサード（手書きはパッケージ文書だけ）
├── app.go di.go requests.go     tools/facadegen が tools/facadegen/api.txt から生成する
│   responses.go                 型エイリアス・関数ラッパ（DO NOT EDIT）
├── core/                        実装パッケージ（公開だが互換性は保証しない。利用者は import しない）
│   ├── *.go                     package core: App, APIRouter, オプション, ルート登録・解決・include・Mount,
│   │                            Request, WebSocket, パイプライン, lifespan, 例外ハンドラ, Provide/Override,
│   │                            encoders, ルートの依存グラフの組み立て（di_graph.go）
│   ├── datastructures/          Headers, QueryParams, FormData, URL, URLPath, UploadFile, State（Starlette の datastructures）
│   ├── responses/               Responder、各レスポンスクラス、Cookie、BackgroundTasks、ストリーム（Starlette の responses・background）
│   ├── exceptions/              HTTPException ほかの例外型、BuildError（FastAPI の exceptions）
│   ├── di/                      DI の宣言型（Scope、Cleanup、Dependency、Dep、Security、ProvideOption ほか）
│   └── testdata/                golden（bind・response・mount）と生成スクリプト
├── schema/                      Pydantic 相当（公開パッケージ。単体でも使える）
├── openapi/                     OpenAPI 3.1 モデル（順序保持）・生成器・Swagger UI/ReDoc
├── security/                    APIKey*, HTTPBasic/Bearer/Digest, OAuth2*, OpenIDConnect
├── middleware/                  cors, gzip, trustedhost, httpsredirect, sessions,
│                                authentication, proxyheaders, bodylimit
├── staticfiles/  templating/    StaticFiles（fs.FS / embed.FS 対応）, html/template
├── fastapitest/                 TestClient（in-process, WebSocket, lifespan）
├── settings/                    pydantic-settings / Starlette Config 相当
├── telemetry/                   OpenTelemetry 統合（依存: go.opentelemetry.io/otel）
├── uvicorn/                     サーバ本体・Config・CLI フラグ・ログ・supervisor（workers/reload）
├── graphql/                     コードファースト GraphQL（依存: gqlparser）
├── grpcx/                       gRPC 統合（依存: google.golang.org/grpc, protobuf）
├── internal/
│   ├── conninfo/                接続ごとの情報（ASGI の scope 相当）と URL の導出
│   ├── params/                  入力 struct の解析（Dependant）と束縛（path・query・header・cookie・body）
│   ├── depgraph/                プロバイダ、override 表、依存グラフのコンパイル、プロバイダ不足の検査
│   ├── reflectx/                タグ解析・名前変換・フィールドプラン
│   ├── routing/                 パスコンパイル・convertor・マッチャ・url_path_for
│   ├── wsproto/                 RFC 6455 / RFC 7692 の実装
│   ├── multipart/               制限付きストリーミング form パーサ
│   ├── jsonx/                   JSON コーデック抽象・順序付きオブジェクト
│   ├── urlx/                    URL（分割と結合）
│   ├── respx/                   Cookie・quote などの部品
│   ├── srverr/                  server error（panic の回収）の部品
│   ├── afterresp/               送信後の処理（BackgroundTasks、cleanup）
│   └── exitstack/               LIFO クリーンアップスタック
├── cmd/fastapi-go/              CLI: dev / run / openapi / proto / sdl / new
├── examples/                    公式チュートリアル各ページの移植（1 ページ 1 ディレクトリ）
├── compat/                      Python FastAPI との差分テストハーネス（開発専用）
├── docs/                        design/, reference/, harness/, compat.md（意図的な非互換の一覧）
├── tools/facadegen/             ルートのファサードの生成器（api.txt から生成。公開面は surface.txt）
├── tools/harness/               開発ハーネスの CLI（stdlib のみ。§16）
├── scripts/harness              ハーネス CLI のラッパー（ビルドをキャッシュする）
├── .claude/                     agents/（fa-*）, skills/, workflows/, settings.json（§16）
├── .harness/                    ハーネスの実行記録と引き継ぎ（gitignore）
└── .ref/                        参照実装の clone（gitignore）
```

公開名はすべて `fastapi.*` で、Starlette 層を利用者向けの別パッケージにはしない。Go では `net/http` が Starlette の多くを担う。実装は `core/`（とその下の `core/datastructures`・`core/responses`・`core/exceptions`・`core/di`）と `internal/` に置き、ルートはそれを再公開するファサードにする（D-059・D-060）。`core/datastructures`・`core/responses`・`core/exceptions`・`core/di`（S2）と `internal/conninfo`・`internal/params`・`internal/depgraph`（S3〜S5）への分割は完了した。`internal/dispatch`（S6。任意）は未実施で、`dispatch.go`・`url_path.go`・`mount.go` は `core/` に残っている。配置と段階は [`layout.md`](layout.md) §3・§5・§6 にある。

### 4.3 リクエストの流れ

```
uvicorn.Server   接続追跡 / limit_concurrency / proxy headers / default headers / アクセスログ
 └→ App.ServeHTTP
     ServerError        panic 回収, 500 ハンドラ, debug 時はトレースバックページ（最外層）
     ExceptionTelemetry telemetry 有効時のみ
     AppBodyLimit       max_body_size（app レベル）
     user middlewares   AddMiddleware で後から追加したものほど外側（FastAPI と同じ）
     Exception          HTTPException / RequestValidationError / ExceptionHandler[E]
     ExitStack          UploadFile の close など
     Router             FULL 一致 → PARTIAL(405) → redirect_slashes(307) → frontend → 404
      └→ Route          BodyLimit(route) → request handler:
           body 読み取り → 依存解決（function / request スコープのクリーンアップスタック）
           → ハンドラ実行 → シリアライズ（response model / JSONL / SSE / Responder 素通し）
           → function スコープのクリーンアップ（送信前）→ レスポンス送信
           → BackgroundTasks → request スコープのクリーンアップ（送信後。タスクがあるときは最後のタスクの後。api.md §5.2.3）
```

---

## 6. Python → Go 対応表

| FastAPI / Starlette / Pydantic / uvicorn | FastAPI Go |
|---|---|
| `async def` / `def` エンドポイント | 通常の関数。リクエストごとに goroutine で動くので区別は不要 |
| threadpool（`run_in_threadpool`） | 不要（goroutine） |
| 型ヒント・`Annotated[...]` | struct タグ + ジェネリクス（`In` / `Out` 型パラメータ） |
| `BaseModel` / `Field()` | struct + タグ（`schema` パッケージ） |
| `model_validator` / `field_validator` | `Validate() error` / 独自型の `UnmarshalText` |
| `Depends(func)` / クラス依存 | `fastapi.Provide(r, fn)` / struct 依存（`depends:""`） |
| `yield` 依存 | `fastapi.Cleanup` / `Cleanup(ctx, err)` フック |
| `AsyncExitStack` | `internal/exitstack`（function / request の 2 段） |
| `app.dependency_overrides[f] = g` | `fastapi.Override[T](app, g)` |
| `raise HTTPException(...)` | `return ..., fastapi.NewHTTPException(...)` |
| `@app.exception_handler(E)` | `fastapi.ExceptionHandler[E](app, fn)` |
| ジェネレータ（`yield` で JSONL / SSE） | `iter.Seq[T]` / `iter.Seq2[T, error]` |
| ContextVar | `context.Context` |
| ASGI scope | `*http.Request` + context の値（route、root_path、state） |
| `lifespan` async context manager | `fastapi.Lifespan(func(...) (State, ShutdownFunc, error))` |
| `TestClient` | `fastapitest.New(t, app)` |
| `jsonable_encoder` | `fastapi.JSONableEncoder` |
| `UploadFile`（SpooledTemporaryFile） | `*fastapi.UploadFile`（1 MiB を超えたら一時ファイルへ退避） |
| `uvicorn main:app --port 80` | `uvicorn.Main(app)` + `go run . --port 80` |
| `uvicorn --reload` / `fastapi dev` | `fastapi-go dev` |
| WSGIMiddleware | 任意の `http.Handler` を `app.Mount` |

---

## 7. Goroutine の活用方針（Go ならではの価値）

1. **リクエストレベルの並列性。**
   - net/http は接続（HTTP/2 ではストリーム）ごとに goroutine を割り当てるので、1 プロセスで全コアを使える。
   - sync / async の区別や threadpool の上限（anyio の既定 40）による律速がない。
   - uvicorn の `--workers` は「マルチコア活用」のためではなく、プロセス分離や長時間稼働時のリサイクルのためのオプションになる。
2. **依存の並列解決（オプトイン）。**
   - 依存 DAG の中で互いに依存しない兄弟ノードを `errgroup` で並行に解決する。リクエスト単位のキャッシュは singleflight で 1 回だけ実行する。
   - エラーとクリーンアップの順序は**宣言順**で確定させ、決定性を保つ。
   - 有効にする方法は 2 つ。
     - app / router / route に `fastapi.ParallelDependencies(true)` を指定する（bool を取る。api.md §14 の R-5）。
     - プロバイダに `fastapi.Concurrent(true)` を付ける（I/O を伴う依存）。
   - **既定は逐次**（Q-03: ベンチマークで、依存が CPU だけのときは並列が不利になり、I/O を待つときだけ有利になることを確認した。オプトインにする）。詳細は api.md §5.2.6。
   - 並列にしてよいのは連続する兄弟の使用で、`*Response` / `*BackgroundTasks` を触る部分木、`nocache` を含む部分木、`max_concurrency` と cleanup を持つ使用は元の位置で逐次に解く。応答、422 の並び、報告されるエラー（辺の順で最初の失敗）、cleanup の順序（解決順の逆）は逐次と同じにする。
3. **lifespan 依存は起動時に並列で解決する**（DB プール、キャッシュクライアントなどの初期化を短縮する）。
4. **`max_concurrency`** は依存ごとのセマフォ（`chan struct{}`）で実装する。獲得は ctx 対応にする。
5. **BackgroundTasks**
   - レスポンス完了後に goroutine で実行する。1 リクエスト内の順序は FastAPI と同じく逐次にする。
   - app のタスクレジストリで追跡し、graceful shutdown で完了を待つ。
   - 上限付きワーカープールもオプションで用意する。
6. **ストリーミング**
   - producer goroutine とバッファ 1 の channel で背圧をかける。
   - SSE の keepalive には ticker を使う。
   - クライアントが切断したら ctx を cancel して、producer を確実に止める。
7. **GraphQL**: クエリの兄弟フィールドを並列に解決する（上限付き）。mutation は仕様どおり直列にする。N+1 は DataLoader の batch window で解消する。
8. **gRPC**: ストリームごとに goroutine を使う。REST と同じポートで HTTP/2 多重化する。
9. **並行安全のルール**
   - `Build()` 後の App は不変にする（ルート追加はコピーオンライトで atomic に差し替える）。
   - リクエスト状態は共有しない。
   - キャッシュは `sync.Map` / `atomic` を使う。
   - **すべての goroutine に所有者と終了経路を持たせる**。
   - CI では `-race` を必須とする。
