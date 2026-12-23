# CLAUDE.md — FastAPI Go

このファイルは本リポジトリで作業する Claude（および人間の開発者）向けの指針である。
プロジェクトの目的・設計・規約・作業手順を定める。**計画・タスク・進捗は `PLAN.md` で管理する**（本ファイルに進捗は書かない）。
設計を変更した場合は、本ファイルと `PLAN.md` の決定ログ（Decision Log）を同時に更新すること。

**開発は Claude Code のサブエージェントで進める。** メインセッションがオーケストレータを務め、タスクの区分に応じてモデルを割り当てる。
- 設計: **Opus 5.5**
- 開発・実装・レビュー・テスト: **Sonnet 5.5**
- ドキュメント執筆: **Haiku 5.5**

運用の詳細は §15、そのための開発ハーネス（エージェント定義、フック、スキル、ハーネス CLI）の設計は §16 を参照。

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

## 2. 参照実装

実装の正（authority）は **ドキュメントではなく参照実装のソースコードとテスト**とする。

| 参照 | バージョン | commit | 主に対応する本プロジェクトの部分 |
|---|---|---|---|
| fastapi/fastapi | 0.168.4 | `7cc661e` (2026-12-22) | ルートパッケージ `fastapi`、`openapi/`、`security/`、`fastapitest/` |
| Kludex/starlette | 1.10.x | `a82d635` (2026-12-19) | `internal/routing`、Request/Response、`middleware/`、`staticfiles/`、`templating/` |
| Kludex/uvicorn | 0.54 以降 | `2a9369d` (2026-12-19) | `uvicorn/` |
| pydantic/pydantic（pydantic-core は同リポジトリの `pydantic-core/` サブツリー。`.ref/pydantic-core` はそこへの symlink） | 2.14.4（pydantic-core 2.50.5） | `1642a81` (2026-11-19) | `schema/`（エラー型・メッセージ、JSON Schema 生成） |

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

---

## 3. 設計原則

1. **観測可能な挙動は FastAPI 互換、API の形は Go らしく。**
   - 互換性の優先順位は次のとおり。
     1. HTTP ステータス
     2. レスポンス JSON（特に 422 の `{"detail":[{"type","loc","msg","input","ctx"}]}`）
     3. ヘッダ
     4. OpenAPI JSON
     5. ログ形式
   - API は Go の慣習に従う。違反しない範囲で FastAPI の名前（`APIRouter`、`HTTPException`、`BackgroundTasks`、`UploadFile` など）を使う。
2. **型が唯一の真実（Single Source of Truth）。** Go の struct とタグの宣言 1 つから、次のものを生成する。
   - 入力の抽出と検証
   - シリアライズ
   - JSON Schema / OpenAPI
   - DI グラフ
   - GraphQL スキーマ
   - protobuf 記述子
3. **起動時にすべてを解決し、ホットパスでは反射を最小にする。**
   - `App.Build()`（初回リクエスト時、`uvicorn.Run`、TestClient、OpenAPI 出力のいずれかで自動実行）で次のものをコンパイルする。
     - ルートテーブル
     - 依存グラフ
     - コーデック
     - OpenAPI
   - 定義の誤りは起動時にまとめて報告する（fail fast）。
4. **net/http ネイティブ。**
   - `*fastapi.App` は `http.Handler` を実装する。
   - 任意の `http.Handler`（chi、gin、既存資産）をマウントできる。
   - 任意の `func(http.Handler) http.Handler` ミドルウェアを使える。
   - `uvicorn` は任意の `http.Handler` を配信できる。
5. **意味論はデフォルトで決定的に、並列化は明示的に。**
   - デフォルトの実行順序・エラー順序・クリーンアップ順序は FastAPI と同じにする。
   - goroutine による並列化は、効果が明確な箇所でオプトインまたは自動的に行う（§7）。
6. **依存は最小にする。** コア（ルートパッケージと `internal/`、`schema/`、`openapi/`、`security/`、`middleware/`、`uvicorn/` ほか）は**標準ライブラリのみ**とする（§12）。
7. **エラーは値で返す。**
   - ハンドラとプロバイダは `error` を返す。
   - リクエスト処理中の panic は ServerError 層で回収して 500 にする。
   - panic を使うのは、登録時に局所的に判明するプログラミングエラー（不正なタグなど。`regexp.MustCompile` と同じ考え方）だけにする。
   - 横断的な定義エラー（プロバイダ不足、循環、スコープ違反）は `Build()` がまとめて `error` で返す。

---

## 4. アーキテクチャ

### 4.1 レイヤ対応

```
 Python                          Go (FastAPI Go)
 ─────────────────────────────── ───────────────────────────────────────────────────────
 uvicorn (ASGI server)       →   uvicorn/        net/http.Server ベースのサーバ・CLI・supervisor
 ASGI (scope/receive/send)   →   net/http        http.Handler / ResponseWriter / Hijacker / context
 Starlette (toolkit)         →   internal/routing, fastapi(Request/Response/WebSocket),
                                 middleware/, staticfiles/, templating/
 Pydantic                    →   schema/         検証・型変換・シリアライズ・JSON Schema
 FastAPI                     →   fastapi (root), openapi/, security/, fastapitest/
 (拡張)                      →   graphql/, grpcx/, telemetry/, settings/, cmd/fastapi-go/
```

### 4.2 ディレクトリ構成（目標）

```
fastapi-go/                      module github.com/shibuiwilliam/fastapi-go
├── *.go                         package fastapi: App, APIRouter, ルート登録, DI, Request/Response,
│                                例外, encoders, BackgroundTasks, SSE/JSONL, WebSocket API, lifespan
├── schema/                      Pydantic 相当（公開パッケージ。単体でも使える）
├── openapi/                     OpenAPI 3.1 モデル（順序保持）・生成器・Swagger UI/ReDoc
├── security/                    APIKey*, HTTPBasic/Bearer/Digest, OAuth2*, OpenIdConnect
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
│   ├── reflectx/                タグ解析・名前変換・フィールドプラン
│   ├── routing/                 パスコンパイル・convertor・マッチャ・url_path_for
│   ├── wsproto/                 RFC 6455 / RFC 7692 の実装
│   ├── multipart/               制限付きストリーミング form パーサ
│   ├── jsonx/                   JSON コーデック抽象・順序付きオブジェクト
│   └── exitstack/               LIFO クリーンアップスタック
├── cmd/fastapi-go/              CLI: dev / run / openapi / proto / sdl / new
├── examples/                    公式チュートリアル各ページの移植（1 ページ 1 ディレクトリ）
├── compat/                      Python FastAPI との差分テストハーネス（開発専用）
├── docs/                        design/, reference/, harness/, compat.md（意図的な非互換の一覧）
├── tools/harness/               開発ハーネスの CLI（stdlib のみ。§16）
├── scripts/harness              ハーネス CLI のラッパー（ビルドをキャッシュする）
├── .claude/                     agents/（fa-*）, skills/, workflows/, settings.json（§16）
├── .harness/                    ハーネスの実行記録と引き継ぎ（gitignore）
└── .ref/                        参照実装の clone（gitignore）
```

Starlette 層は独立パッケージにしない。Go では `net/http` が Starlette の多くを担うので、ルートパッケージと `internal/routing`・`middleware/` に統合する。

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
           → request スコープのクリーンアップ（送信後）→ BackgroundTasks
```

---

## 5. コア API 設計

> P0-05（API スパイク）でスタブ実装と `examples/` のコンパイルにより検証し、`docs/design/api.md` で確定した（公開シンボルの全一覧、タグ仕様、DI 規則、初期案からの変更点 C-1〜C-14 は同書）。以下はその要約である。変更する場合は決定ログに記録し、`docs/design/api.md` と `examples/` を同時に更新する。

### 5.1 アプリとルート

```go
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

type Item struct {
	Name  string   `json:"name" min_length:"1" description:"商品名"`
	Price float64  `json:"price" gt:"0"`
	Tax   *float64 `json:"tax,omitempty"`
}

type ReadItemIn struct {
	ItemID int     `path:"item_id" ge:"1"`
	Q      *string `query:"q" max_length:"50"`
}

func readItem(ctx context.Context, in ReadItemIn) (Item, error) {
	if in.ItemID > 100 {
		return Item{}, fastapi.NewHTTPException(404, "Item not found")
	}
	return Item{Name: "Foo", Price: 1.5}, nil
}

func main() {
	app := fastapi.New(fastapi.Title("Items API"), fastapi.Version("1.0.0"))
	fastapi.Get(app, "/items/{item_id}", readItem, fastapi.Tags("items"))
	uvicorn.Main(app) // uvicorn 互換の CLI フラグ（--host/--port/--workers ...）と UVICORN_* 環境変数
}
```

- ハンドラの正準シグネチャは `func(ctx context.Context, in In) (Out, error)` である。
  - Go にはジェネリックなメソッドがないので、登録関数はパッケージ関数にする（`fastapi.Get(app, ...)`）。
  - `In` と `Out` は型推論される。
  - 入力がない場合は `In` に `struct{}` を使う。
- **`Out` が response model になる**（FastAPI の戻り値型アノテーションに相当）。
- 関数名から operation 名を導出する。例えば `readItem` は次のようになる。
  - name: `read_item`
  - summary: `Read Item`
  - operationId: `read_item_items__item_id__get`
  - クロージャのように名前を取れない場合は `fastapi.Name("read_item")` を推奨する。
- オプションは関数オプションで渡す。
  - `AppOption` / `RouterOption` / `RouteOption` / `IncludeOption` は別々の封印インタフェースで、誤ったレベルに渡すとコンパイルエラーになる。
  - 複数のレベルで使えるオプションは合成インタフェースを返す。
    - `Option`（全レベル）: `Tags`、`Dependencies`、`Responses`、`Callbacks`、`Deprecated`、`IncludeInSchema`、`StrictContentType`、`MaxBodySize`、`MaxFormFields` / `MaxFormFiles` / `MaxFormPartSize`（`form_limits`）、`ResponseClass[R]()`（ルートでは `response_class`、他では `default_response_class`）、`GenerateUniqueID`、`ParallelDependencies`
    - `GroupOption`（router と include）: `Prefix`
    - `DocOption`（app と route）: `Summary`、`Description`
  - ブール値のオプションは `bool` を引数に取る（`fastapi.Deprecated(true)`）。

### 5.2 入力 struct（関数シグネチャの代替）

Go の反射では関数の引数名が取れない。そのため、FastAPI の「関数パラメータ + `Annotated[..., Query()]`」を **struct フィールド + タグ**で表現する。

| タグ | FastAPI | 説明 |
|---|---|---|
| `path:"name"` | `Path()` | パス中の `{name}` との不一致は `Build()` エラー |
| `query:"name"` | `Query()` | スライスなら複数値。struct なら query param model（メンバー名は json タグ） |
| `header:"name"` | `Header()` | 名前を省略すると kebab-case（convert_underscores 相当）。スライスなら複数値 |
| `cookie:"name"` | `Cookie()` | struct なら cookie param model |
| `body:""` / `body:"name,embed"` | `Body()` | body フィールドが複数あるか `embed` を付けると `{"name": ...}` に埋め込む |
| `form:"name"` | `Form()` | struct なら form model |
| `file:"name"` | `File()` / `UploadFile` | 型は `*fastapi.UploadFile` / `[]*fastapi.UploadFile` / `[]byte` |
| `depends:""` | `Depends()` | 指定できるオプション: `nocache`, `scope=function\|request\|lifespan`, `max_concurrency=N` |
| `security:"s1 s2"` | `Security(scopes=[...])` | OAuth2 スコープ付きの依存（スコープは空白区切り。`depends` のオプションはカンマの後に続ける） |

- **名前を省略した場合**はフィールド名から導出する（snake_case。header は kebab-case）。
- **制約タグ**（Pydantic `Field()` 相当。パラメータと body モデルの両方で使える）は次のとおり。
  - `gt`, `ge`, `lt`, `le`, `multiple_of`
  - `min_length`, `max_length`（文字列とスライス）
  - `pattern`, `enum`, `format`
  - `default`（スカラーはテキスト、合成型は JSON）, `required`, `title`, `description`, `examples`, `deprecated`
  - `hidden`（include_in_schema=False 相当）
  - ブール値のタグは `""` か `"true"` で真になる（`deprecated:""`）。
- **必須かどうかの規則**は次のとおり。
  - ポインタでなく `default` もない → 必須。
  - ポインタ → 任意（無ければ nil）。`required:""` を付けると必須（null 可。`x: str | None` に default がない場合）。
  - `default:"..."` あり → 任意で既定値を持つ。
  - `fastapi.Opt[T]`（= `schema.Opt[T]`）→ unset / null / value の三状態を持つ。`exclude_unset` や PATCH による部分更新に使う。
- **タグなしで型から注入する特殊型**: `*fastapi.Request`、`*fastapi.WebSocket`、`fastapi.HTTPConnection`、`*fastapi.Response`（ヘッダ・Cookie・ステータス変更用）、`*fastapi.BackgroundTasks`、`fastapi.SecurityScopes`。
- **source タグのないフィールドは、フレームワークが値を設定しない**（struct 依存の `Resolve` が埋める出力フィールドなどに使う）。ただしタグのない埋め込み struct は展開する。
- **モデル単位の設定**（`model_config["extra"]`、docstring など）はブランクフィールドに書く: `_ struct{} `extra:"forbid" description:"..."``。
- **モデルのフック**は次のとおり。
  - `Validate() error` — model_validator(after) 相当。
  - `encoding.TextUnmarshaler` — 文字列から独自スカラーを生成する。
  - `json.Marshaler` / `json.Unmarshaler` を尊重する。
  - JSON Schema をカスタマイズするフックも用意する（`schema` パッケージで定義する）。

### 5.3 依存性注入（DI）

**依存は「型」で識別する。** Go では関数値を struct フィールドに結び付けられないので、型をキーに解決する（fx / wire と同じ流儀）。この方式だとテスト時のオーバーライドも型で指定できる。

**(a) struct 依存**（FastAPI の classes as dependencies）

```go
type Pagination struct {
	Skip  int `query:"skip" default:"0" ge:"0"`
	Limit int `query:"limit" default:"100" le:"1000"`
}

type ListItemsIn struct {
	Page Pagination `depends:""`
}
```
フィールドは再帰的に解決する（サブ依存）。その後、任意のフックを呼ぶ。
- `Resolve(ctx context.Context) error` — 値が揃った後の処理。
- `Cleanup(ctx context.Context, err error) error` — yield 依存の後処理に相当する。`err` にはハンドラ側のエラーが渡る。非 nil を返すとそのエラーで置き換え（例: `*HTTPException` に変換）、nil を返すと元のエラーを保つ（握りつぶしはできない。FastAPI でも握りつぶすと 500 になる）。

**(b) プロバイダ関数**（function dependencies。自分で定義していない型、例えば `*sql.DB` などに使う）

```go
func getTx(ctx context.Context, in struct {
	DB *sql.DB `depends:""` // lifespan スコープのプロバイダから供給される
}) (*sql.Tx, fastapi.Cleanup, error) {
	tx, err := in.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	return tx, func(ctx context.Context, err error) error { // yield 以降の処理に相当
		if err != nil {
			return tx.Rollback()
		}
		return tx.Commit()
	}, nil
}

fastapi.ProvideWithCleanup(app, openDB, fastapi.ProvideScope(fastapi.ScopeLifespan)) // 起動時に 1 回だけ解決
fastapi.ProvideWithCleanup(app, getTx)                                               // *sql.Tx を要求するフィールドに注入
```

登録関数は戻り値の形で分ける（Go の型推論は 2 種類の関数型を 1 つの型パラメータで受けられないため）。

- `fastapi.Provide(r, fn)` — `func(ctx context.Context, in In) (T, error)`
- `fastapi.ProvideWithCleanup(r, fn)` — `func(ctx context.Context, in In) (T, fastapi.Cleanup, error)`
- `fastapi.ProvideValue(r, v)` — 固定値（main で作ったシングルトンなど）
- `fastapi.ProvideSecurity(r, scheme)` — セキュリティスキーム（下記）

`fastapi.Cleanup` は `func(ctx context.Context, err error) error` で、意味論は struct 依存の `Cleanup` と同じである。

解決の規則は次のとおり。

- **解決順序**: overrides → 最も内側のルータの `Provide` → app の `Provide` → struct 依存（タグを持つ struct、または `Resolve` を実装する struct）。いずれにも当たらなければ `Build()` エラー。
- **同じ型で意味が違う依存**は名前付き型で区別する（例: `type AdminUser struct{ User }`）。これが `Annotated` エイリアスの代わりになる。
- **キャッシュ**: リクエスト単位で `(型, security scopes, scope)` をキーにする。`depends:"nocache"` で無効にできる。
- **スコープ**は FastAPI と同じ意味論・同じ検証規則（`DependencyScopeError`）に従う。
  - `function` — ハンドラが返った後、レスポンス送信前にクリーンアップする。
  - `request` — Cleanup を返す依存の既定。レスポンス送信後にクリーンアップする。
  - `lifespan` — 起動時に解決して全リクエストで共有し、停止時にクリーンアップする。
- **副作用のためだけの依存**は route / router / include / app の各レベルで指定できる: `fastapi.Dependencies(fastapi.Dep[VerifyToken]())`。
- **テスト用のオーバーライド**: `fastapi.Override[T](app, provider)`、`fastapi.OverrideWithCleanup`、`fastapi.OverrideValue[T](app, v)`、`fastapi.ClearOverride[T](app)`、`app.ClearOverrides()`。
- **エラーの扱い**: すべてのパラメータと依存のエラーを集約してから 422 を返す（fail-fast にしない。FastAPI と同じ）。

**セキュリティスキーム**は、プロバイダに OpenAPI の securitySchemes メタデータを付けたものとして表現する。スキームは `fastapi.SecurityScheme[T]` を実装し、`fastapi.ProvideSecurity` で登録する（`auto_error=False` は `DisableAutoError: true`）。

```go
type Token string
fastapi.ProvideSecurity(app, security.OAuth2PasswordBearer[Token]{TokenURL: "token"})

type CurrentUser struct{ User }

func getCurrentUser(ctx context.Context, in struct {
	Token  Token `security:"me"` // Security(oauth2_scheme, scopes=["me"])
	Scopes fastapi.SecurityScopes
}) (CurrentUser, error) { /* ... */ }
```

### 5.4 レスポンス

| ハンドラの `Out` | 挙動 |
|---|---|
| struct / slice / map / スカラー | response model として JSON 化する（schema コーデック）。OpenAPI に schema を出す。制約タグがあれば戻り値を検証する（違反は `ResponseValidationError` → 500）。最上位の `*T` は `T` として文書化する（nil は `ResponseValidationError`） |
| `fastapi.Responder` の実装（`JSONResponse`, `HTMLResponse`, `PlainTextResponse`, `RedirectResponse`, `StreamingResponse`, `FileResponse` ほか） | そのまま返す。注入した `*Response` のヘッダ・ステータスはマージしない（FastAPI と同じ） |
| `iter.Seq[T]` / `iter.Seq2[T, error]` | JSON Lines（`application/jsonl`）でストリーミングする |
| 上と同じ型 + `fastapi.ResponseClass[fastapi.EventSourceResponse]()` | SSE で送る。15 秒の keepalive `: ping`、`Cache-Control: no-cache`、`X-Accel-Buffering: no` を付ける |
| `any` | jsonable encoder で変換する。schema は出さない |

- **ステータスの優先順位**: 注入した `*fastapi.Response` のステータス → `fastapi.Status(201)` → レスポンスクラスの既定値。
- **ボディを持たないステータス**: 1xx / 204 / 205 / 304 ではボディを空にする。

### 5.5 エラー

```go
return Item{}, fastapi.NewHTTPException(404, "Item not found")
return Item{}, &fastapi.HTTPException{StatusCode: 404, Detail: "Item not found", Headers: map[string]string{"X-Error": "1"}}

fastapi.ExceptionHandler(app, func(ctx context.Context, r *fastapi.Request, err *UnicornError) (fastapi.Responder, error) {
	return fastapi.NewJSONResponse(418, map[string]string{"message": err.Name + " did something"}), nil
})
```
- **ハンドラの照合順**: `HTTPException` はステータスコード別ハンドラ（`fastapi.StatusExceptionHandler`）を優先する。その後、登録したエラー型を登録順に `errors.As` で照合する。`fastapi.ExceptionHandler[error]` は server error（500）ハンドラになる。
- **未処理のエラー**: 未処理の `error` と panic は 500 になる。debug モードではスタックトレースのページを返す。
- **422 の形式は Pydantic v2 と完全一致させる**（`type`、`loc`、`msg`、`input`、`ctx`）。

### 5.6 ルータ・マウント・その他

```go
users := fastapi.NewRouter(fastapi.Prefix("/users"), fastapi.Tags("users"),
	fastapi.Dependencies(fastapi.Dep[VerifyToken]()))
fastapi.Get(users, "/me", readMe)
app.IncludeRouter(users, fastapi.Prefix("/v1"))

app.Mount("/static", staticfiles.New(staticfiles.FS(embeddedFS), staticfiles.HTML(true))) // 任意の http.Handler
app.AddMiddleware(cors.New(cors.AllowOrigins("https://example.com")))                    // func(http.Handler) http.Handler
app.AddMiddleware(fastapi.HTTPMiddleware(func(ctx context.Context, r *fastapi.Request, next fastapi.CallNext) (fastapi.Responder, error) {
	return next(ctx, r) // @app.middleware("http") 相当。next は *StreamingResponse を返す
}))

fastapi.WebSocketRoute(app, "/ws/{client_id}", func(ctx context.Context, ws *fastapi.WebSocket, in WSIn) error {
	if err := ws.Accept(ctx); err != nil {
		return err
	}
	for msg, err := range ws.IterText(ctx) { /* ... */ }
	return nil
})

app := fastapi.New(fastapi.Lifespan(func(ctx context.Context, app *fastapi.App) (fastapi.State, fastapi.ShutdownFunc, error) {
	// startup。State は各リクエストに shallow copy で渡る
}))

func endpoint(ctx context.Context, in struct{ BG *fastapi.BackgroundTasks }) (Msg, error) {
	in.BG.AddTask(func(ctx context.Context) error { return sendEmail(ctx, "a@example.com") }) // レスポンス送信後に順番に実行
	return Msg{"ok"}, nil
}
```

テストは次のように書く。

```go
func TestReadItem(t *testing.T) {
	app := newApp()
	fastapi.Override[CurrentUser](app, fakeCurrentUser)
	c := fastapitest.New(t, app) // in-process。lifespan を動かす場合は fastapitest.WithLifespan()
	res := c.Get("/items/1", fastapitest.Query("q", "x"))
	res.AssertStatus(200)
	var it Item
	res.JSON(&it)
}
```

### 5.7 サーバ（uvicorn パッケージ）

```go
uvicorn.Run(app, uvicorn.Config{Host: "0.0.0.0", Port: 8000, TimeoutGracefulShutdown: 30 * time.Second})
uvicorn.Main(app) // CLI: --host --port --uds --fd --workers --http2 --ssl-* --log-level ... と UVICORN_* 環境変数
```
- **対象**: 任意の `http.Handler` を配信できる。
- **Config**: 各フィールドのゼロ値が uvicorn の既定値になる。uvicorn で既定が true のブール値は CLI のフラグ名に合わせた否定形にする（`NoProxyHeaders`、`NoAccessLog`、`NoServerHeader`、`NoDateHeader`）。
- **lifespan**: ハンドラが `uvicorn.Lifespan` インタフェース（`Startup(ctx)` / `Shutdown(ctx)`）を実装していれば、`--lifespan auto|on|off` の意味論で呼ぶ。
- **uvicorn と挙動を揃える**項目は次のとおり（詳細は `docs/reference/uvicorn.md`）。
  - 起動時失敗の終了コード 3
  - 2 回目の SIGINT で強制終了
  - graceful shutdown の順序（lame duck → accept 停止 → idle を close → in-flight / WebSocket / バックグラウンドタスクを待機 → タイムアウトしたら context を cancel → lifespan shutdown）
  - limit_concurrency 超過時の 503
  - アクセスログの形式
- **リロード**: Go はコンパイル言語なので `--reload` は `fastapi-go dev`（再ビルドと再起動。listener の fd を引き継ぐ）で提供する。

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
     - app / router / route に `fastapi.ParallelDependencies()` を指定する。
     - プロバイダに `fastapi.Concurrent()` を付ける（I/O を伴う依存）。
   - 既定値はベンチマーク結果を見て決める（PLAN の Q-03）。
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

---

## 8. GraphQL の設計（`graphql/`）

- **コードファースト**（Strawberry 流）。Go の型からスキーマを生成し、REST と同じモデル struct を共有する。
  ```go
  s := graphql.NewSchema()
  graphql.Query(s, "item", func(ctx context.Context, in struct {
  	ID   int         `arg:"id" ge:"1"`
  	User CurrentUser `depends:""` // REST と同じ DI
  }) (*Item, error) { /* ... */ })
  graphql.Mutation(s, "createItem", createItem)
  graphql.Subscription(s, "itemAdded", func(ctx context.Context, in Args) (iter.Seq2[*Item, error], error) { /* ... */ })
  graphql.Mount(app, "/graphql", s) // POST/GET、GraphiQL、WebSocket（graphql-transport-ws）、SSE
  ```
- **型の対応**
  - フィールド名は `graphql` タグ → `json` タグ → lowerCamel の順に決める。
  - ポインタとスライスは nullable、値型は Non-Null にする。
  - `enum` は enum 型、interface / union は Go の interface + 実装の登録で表す。
  - 組み込みスカラー: `graphql.ID`、DateTime、JSON、Upload。
- **フィールドリゾルバ**: メソッド（`func (i *Item) Owner(ctx context.Context) (*User, error)`）、または `graphql.Field[Item](s, "owner", fn)` で定義する。
- **エンジン**
  - パースとバリデーションは `github.com/vektah/gqlparser/v2` に任せる。Go 型から SDL を生成してロードする。
  - **実行器は自前で実装する**。並列フィールド解決、null 伝播、`errors[].path/locations/extensions` を扱う。
  - 制約タグの違反は `extensions.code=BAD_USER_INPUT` とし、loc を付ける。
- **そのほかの機能**
  - introspection
  - DataLoader（`graphql.NewLoader[K, V]`）
  - 深さ・複雑度の制限
  - GraphQL over HTTP 仕様への準拠
  - SDL のエクスポート（エンドポイントと CLI）

## 9. gRPC の設計（`grpcx/`）

- **標準モード**: protoc で生成したサービスを `grpcx.Register(app, pb.RegisterGreeterServer, impl)` で登録する。
  - REST と**同じポート**で配信する（HTTP/2。`Content-Type: application/grpc*` で振り分ける）。
  - 性能が必要な場合は専用ポートでの配信も選べる。
  - uvicorn は gRPC を含むアプリを検知すると h2c を自動で有効にする。
- **コードファースト**（FastAPI 流）: Go の struct から protobuf 記述子を動的に生成する。
  - フィールド番号は `pb:"1"` タグで**明示必須**にする（互換性を保つため、自動採番はしない）。
  - unary / server-stream（`iter.Seq2`）/ client-stream / bidi に対応する。
  ```go
  svc := grpcx.NewService("items.v1.ItemService")
  grpcx.Unary(svc, "GetItem", getItem) // func(ctx, GetItemIn) (*Item, error)
  grpcx.Mount(app, svc)
  ```
- **共通基盤**
  - `metadata:"x-token"` タグを使える（header に相当）。
  - DI・制約タグ・telemetry は REST と共有する。
  - エラーを gRPC status に写像する: HTTPException → 標準の HTTP↔gRPC コード対応、検証エラー → `InvalidArgument` + `google.rpc.BadRequest`。
  - server reflection（grpcurl 対応）、health service、`.proto` のエクスポートを提供する。
- **統一ハンドラ**: 同じ `func(ctx, In) (Out, error)` を REST（`fastapi.Get`）・gRPC（`grpcx.Unary`）・GraphQL（`graphql.Query`）に登録できるようにする。タグは 1 つの struct に共存させる（例: `` `path:"item_id" pb:"1" arg:"id"` ``）。

---

## 10. 互換性ポリシー

- **観測可能な挙動の正は FastAPI の実際の動作**（ソースとテスト）とする。
- 次の項目は**厳密に一致**させる。
  - 422 の `detail` 配列（`type`、`loc`、`msg`、`input`、`ctx`）
  - 404 / 405 / 413 の JSON 形式
  - `Allow` ヘッダ
  - redirect_slashes の 307
  - 各 Security クラスのステータスと `WWW-Authenticate` ヘッダ
- エラーの `type` / `msg` 文字列は Pydantic v2（pydantic-core）の文言を再現する。メッセージ表は `schema/` で一元管理する。
- **OpenAPI** は FastAPI と比較可能な出力にする。そのために次を再現する。
  - キー順（例えばトップレベルは `openapi, info, ..., paths, webhooks, components, ...`）
  - null を持つキーの再帰的な除去
  - components のソート
  - operationId / summary の導出規則
- 意図的な非互換（Go の都合、あるいは FastAPI 側のバグ的挙動）は **`docs/compat.md` に理由付きで記録する**。
  - 例: 子ルータの `on_startup` が 2 回実行される挙動は再現しない。
  - 例: slowloris 対策として `ReadHeaderTimeout` を既定で設定する。
- 検証は 2 段で行う。
  1. Go の単体・結合テスト（期待値は参照実装から導く）。
  2. `compat/` の差分テスト。同じ仕様の Python FastAPI アプリから golden（ステータス、ヘッダ、ボディ、openapi.json）を生成して比較する。

---

## 11. 開発ワークフロー

### コマンド（Makefile は P0-02 で作成）
```sh
make test     # go test -race ./...
make lint     # golangci-lint run（depguard でコアの依存を制限）
make bench    # go test -run=^$ -bench=. -benchmem ./...
make cover    # カバレッジ
make ref      # 参照実装を .ref/ に clone（固定 commit）
make compat   # Python FastAPI との差分テスト（uv が必要。開発専用）
make fmt      # gofmt / goimports
make verify        # 完了判定用の検証一式（gofmt チェック、vet、build、test -race、lint、plan lint）（PH-06）
make verify-quick  # 変更のあるパッケージだけを対象にした高速検証（SubagentStop のゲートで使う）（PH-06）
./scripts/harness plan next      # 着手可能なタスク（ハーネス CLI の詳細は §16.5）
./scripts/harness plan set <ID> done
```

### 1 タスクの進め方
各工程の担当（オーケストレータ / サブエージェント）とモデルの割り当ては §15 に従う。

1. **オーケストレータ**: `PLAN.md` からタスクを選び、`[~]`（着手）にする。
   - 依存タスクが完了しているかを確認する。
   - タスクの `agent:` を見て、起動するサブエージェントとモデルを決める。
2. **担当サブエージェント**: 対応する参照実装（`.ref/`）と調査ノート（`docs/reference/`）を読む。挙動が曖昧なときは参照実装のテストを見る。
3. **impl / test（Sonnet）**: **互換テストを先に書く。**
   - 期待値は参照実装の挙動から導く。
   - 可能なら `compat/` の golden を使う。
   - チュートリアル相当の機能なら `examples/` にサンプルを追加し、そのテストも書く。
4. **impl（Sonnet）**: 実装する。公開 API には godoc を書き、対応する FastAPI の API 名を明記する。
5. **impl（Sonnet）**: `make fmt test lint` を通す。性能に関わる変更なら `make bench` も実行する。
6. **review（Sonnet。作成者とは別のインスタンス）**: 差分、DoD、参照実装と照合してレビューする。指摘があれば impl エージェントが修正する。
7. **オーケストレータ**: 自分で `make test lint` を実行して結果を検証する（サブエージェントの報告を鵜呑みにしない）。
8. **docs（Haiku）**: 必要なら `docs/compat.md`（非互換の記録）とユーザードキュメントを更新する。設計判断はオーケストレータが `PLAN.md` の決定ログに記録する。
9. **オーケストレータ**: `PLAN.md` のタスクを `[x]` にし、完了日を書く。進捗サマリも更新する。新しく見つかったタスクは追加する。
10. **オーケストレータ**: 小さな単位でコミットする（Conventional Commits: `feat(schema): ...`、`fix(uvicorn): ...`）。

---

## 12. コーディング規約

- **Go のバージョン**: `go.mod` の `go 1.25`（最新 2 リリースをサポート）。CI では 1.25 と 1.26 の両方で回す。
  - 使える機能: `iter`、range-over-func、ジェネリック型エイリアス、`omitzero`、`http.Protocols`（h2c）、`sync.WaitGroup.Go`、`testing/synctest`、`b.Loop()`。
  - `encoding/json/v2` は GOEXPERIMENT なので**使わない**。JSON は `internal/jsonx` で抽象化しておく。
- **フォーマットと静的解析**: gofmt / goimports、`go vet`、golangci-lint（設定はリポジトリに置く）。
- **命名**
  - Go の頭字語規則（`HTTP`、`JSON`、`URL`、`ID`）に従う。
  - FastAPI の名前は Go の慣習に反しない範囲で踏襲する（`APIRouter`、`HTTPException`、`JSONResponse`、`UploadFile`）。
  - ステータスコードは `net/http` の `http.StatusXxx` を使う。
- **context**: I/O を伴う関数は第 1 引数に `context.Context` を取り、キャンセルを尊重する。
- **グローバル状態**: 可変なグローバル状態は持たない。プロバイダやハンドラはすべて App スコープにして、テストを分離できるようにする。例外は convertor の登録など、明示的に保護したレジストリだけ。
- **反射**: 反射の使用は解析・コンパイルの段階（`internal/reflectx`、`schema`）に閉じ込める。ホットパスではコンパイル済みのプランを使う。ホットパスにはベンチマークを置き、allocs/op を監視する。
- **並行性**
  - goroutine には必ず終了経路を持たせ、ctx を渡す。
  - リークの検査は自前のヘルパーで行う。
  - タイマーを含むテストは `testing/synctest` で書く。
- **テスト**
  - テーブル駆動で書き、安全な場合は `t.Parallel()` を付ける。
  - golden ファイルは `testdata/` に置き、`-update` フラグで更新する。
  - パーサ（ルーティング、multipart、JSON、WebSocket フレーム、Range、Cookie、GraphQL）には fuzz テストを用意する。
- **言語**
  - コード・コメント・godoc・コミットメッセージは英語で書く。
  - `CLAUDE.md`・`PLAN.md`・`docs/` は日本語で書く。
- **ライセンス**
  - 本プロジェクトは Apache-2.0 である。
  - 参照実装（MIT / BSD-3）のコードを逐語的にコピーせず、挙動を移植する。
  - 例外的に移植する資産（Swagger UI の oauth2-redirect ページなど）は、出典とライセンスを `NOTICE` に記載する。

### 依存ポリシー
| 範囲 | 許可する依存 |
|---|---|
| コア（ルートパッケージ、`schema`、`openapi`、`security`、`middleware`、`staticfiles`、`templating`、`fastapitest`、`settings`、`uvicorn`、`internal/*`） | **標準ライブラリのみ**（`golang.org/x/*` も原則使わない） |
| `graphql/` | `github.com/vektah/gqlparser/v2` |
| `grpcx/` | `google.golang.org/grpc`、`google.golang.org/protobuf` |
| `telemetry/` | `go.opentelemetry.io/otel` 系 |
| `cmd/fastapi-go` | 必要最小限（ファイル監視はまず stdlib のポーリングで実装する） |
| `tools/harness`（開発ハーネス） | **標準ライブラリのみ** |
| `examples/` | 個別の `go.mod` を持ってよい（JWT ライブラリや DB ドライバなど） |

新しい依存を追加するときは、**事前に `PLAN.md` の決定ログに理由を記録する**。

---

## 13. PLAN.md の運用ルール

- **状態マーカー**: `[ ]` 未着手、`[~]` 着手中、`[x]` 完了、`[!]` ブロック中（理由を併記）、`[-]` 取りやめ（理由を併記）。
- **タスク ID**: `P<フェーズ番号>-<連番>`（例: `P3-04`）。開発ハーネスのタスクは `PH-<連番>`。ID は変更しない。完了したタスクも削除しない。
- **着手時と完了時に必ず更新する。** 完了時には完了日（YYYY-MM-DD）を記入し、フェーズ別の進捗サマリを更新する。
  - ハーネスが稼働した後は `./scripts/harness plan set <ID> <状態>` で更新する。マーカー、完了日、進捗サマリ、最終更新がまとめて直る。
  - 手で編集した場合は `plan lint` で形式を検査する（PostToolUse フックが自動で実行する）。
- **新しく見つかったタスク**は該当するフェーズの末尾に追加する（連番を続ける）。追加時には `agent:`（`design` / `impl` / `test` / `docs` / `main`）を必ず付ける。
- **`PLAN.md` を編集するのはオーケストレータ（メインセッション）だけ。** サブエージェントは結果を報告し、オーケストレータが反映する。
- **設計判断**は決定ログ（`D-xxx`）に追記する。**未決事項とリスク**は「Open Questions / Risks」で管理する。
- **作業の順序**: 依存（`deps:`）が完了していないタスクには着手しない。

## 14. 注意事項

- `.ref/` はコミットしない。参照実装を更新する場合は、commit を決定ログに記録し、本ファイル §2 の表を更新する。
- FastAPI の挙動が奇妙に見えても、まず参照実装のテストで意図を確認する。再現するかしないかを判断した場合は `docs/compat.md` に記録する。
- 公開 API を変えるときは、`examples/` と `docs/design/api.md` を同時に更新する。
- 性能を主張するときは、必ずベンチマーク結果を根拠にする（`docs/benchmarks.md`）。

---

## 15. サブエージェント運用

### 15.1 体制とモデルの割り当て

| 担当（`PLAN.md` の `agent:`） | 主な作業 | モデル（フル ID でピン留め） | `subagent_type`（§16.3） |
|---|---|---|---|
| オーケストレータ（`main`） | 次の作業を担う。<br>・タスクの選定と分割、サブエージェントへの依頼<br>・成果物の統合と検証（`make test lint`）<br>・`PLAN.md` の更新と決定ログの記録、コミット<br>・軽微な修正 | メインセッションのモデル（`/model` で変わる） | —（メインセッション） |
| 設計（`design`） | 次の作業を担う。<br>・API / アーキテクチャの設計、`docs/design/*`、ADR<br>・参照実装の精読と仕様化（`docs/reference/*`）<br>・互換性の判断（再現するか、非互換にするか）<br>・公開 API のレビュー | **Opus 5.5**（`claude-opus-5-5`） | `fa-designer` |
| 開発・実装（`impl`） | 次の作業を担う。<br>・テストを先に書いてからの実装、リファクタリング、バグ修正<br>・godoc<br>・`examples/` のコード | **Sonnet 5.5**（`claude-sonnet-5-5`） | `fa-implementer` |
| テスト（`test`） | 次の作業を担う。<br>・互換テストと golden の生成・比較<br>・ベンチマーク、fuzz、適合性テスト（Autobahn、h2spec ほか） | **Sonnet 5.5**（`claude-sonnet-5-5`） | `fa-tester` |
| レビュー（`review`） | 次の作業を担う。<br>・`impl` / `test` 成果物のコードレビュー（正しさ、互換性、並行安全性、規約）<br>・技術的な内容を含む `docs` 成果物の事実確認 | **Sonnet 5.5**（`claude-sonnet-5-5`） | `fa-reviewer` |
| ドキュメント（`docs`） | 次の作業を担う。<br>・README、`docs/` のユーザーガイド<br>・`docs/compat.md` の更新、CHANGELOG<br>・examples の説明文 | **Haiku 5.5**（`claude-haiku-5-5`） | `fa-docwriter` |

### 15.2 規則

**起動のしかた**
- **定義済みのサブエージェントで起動する。** Agent ツールの `subagent_type` に `fa-designer` / `fa-implementer` / `fa-tester` / `fa-reviewer` / `fa-docwriter` を指定する（定義は §16.3）。
- **Agent ツールの `model` パラメータは渡さない。**
  - モデルは定義ファイルの frontmatter でフル ID にピン留めしてある。
  - 呼び出し時の `model` は frontmatter を上書きする。しかも `opus` / `sonnet` のエイリアスは新しい版（5.6 系など）に解決されることがあり、指定したモデルと違うものが動いてしまう。
  - permissions で deny して強制する（§16.9）。
- **起動の順序。** エージェント定義を作る PH-01 より前は、サブエージェントを起動しない。PH-01 と PH-02 はオーケストレータが直接行う。
- **定義はセッション起動時に読み込まれる。** `.claude/agents/` に定義を追加・変更したら、Claude Code を再起動（または `/agents` で再読み込み）しないと `subagent_type` として使えない（`Agent type not found` になる）。再起動を済ませるまで、`fa-*` の代わりに汎用エージェントをモデル指定で起動してはならない（deny されるうえ、ピン留めが崩れる）。
- **起動しすぎない。** 数回のツール呼び出しで済む作業（`PLAN.md` の更新、1 行の修正、確認のための実行）は、オーケストレータが直接行う。

**役割の分担**
- **テスト先行。** 互換性が重要な機能では、test / impl エージェントが参照実装から期待値を導き、失敗するテストを先に書く。
  - 小さなタスクでは、1 つの impl エージェントがテストと実装を両方担当してよい。
  - 大きなタスクでは、テスト作成（test）と実装（impl）を別のエージェントに分けてもよい。
- **レビューは別インスタンスで行う。** review エージェントには作成者の結論を渡さず、次のものだけを渡す。
  - 差分
  - タスクの DoD
  - 参照箇所
- 指摘への修正は、元の impl エージェント（SendMessage で継続）か、新しい impl エージェントが行う。

**エスカレーションと検証**
- **設計上の曖昧さは上に上げる。** impl / test エージェントが仕様の曖昧さや設計判断が必要な箇所に当たったら、推測で進めずに報告させる。
  - オーケストレータは自分で判断するか、design（Opus）エージェントに検討させる。
  - 決めたことは決定ログに記録する。
  - 公開 API や互換性方針に関わる大きな判断はユーザーに確認する。
- **ドキュメントの事実確認。** docs（Haiku）エージェントには、API のシグネチャ・既定値・挙動といった事実をオーケストレータが依頼文で渡す。API の挙動を説明する文書には review（Sonnet）を通す。
- **検証はオーケストレータの責任。** サブエージェントの報告を鵜呑みにせず、完了と判断する前に `make test lint`（必要なら `make compat`、`make bench`）を自分で実行する。

**並列実行と状態の管理**
- **並列化の単位。** 互いに依存しないタスク（別パッケージ）は、サブエージェントを同時に起動して並列で進める。
  - 同じ作業ツリーを同時に編集させる場合は `isolation: "worktree"` を使う。
  - マージはオーケストレータが行う。
- **worktree の注意点。**
  - worktree には gitignore 済みの `.ref/` が存在しない。SubagentStart フックがメイン作業ツリーの `.ref/` の絶対パスを注入する（§16.7）。
  - worktree は現在の HEAD から作る設定にする（`worktree.baseRef: "head"`）。未コミットの変更は worktree に入らないので、並列実行の前にコミットしておく。
  - worktree 内のサブエージェントは、worktree 側ではなくメイン作業ツリーの CLAUDE.md を読み込む。
- **状態の一元管理。** `PLAN.md`・決定ログ・コミットはオーケストレータだけが扱う。サブエージェントはファイルを編集してよいが、`PLAN.md` は編集せず、コミットもしない。

### 15.3 タスクごとの標準パイプライン

```
design : design(Opus) ─→ オーケストレータが確認 ─→ 決定ログ / docs/design に反映（大きな判断はユーザーに確認）
impl   : impl(Sonnet: テスト先行 + 実装) ─→ review(Sonnet) ─→ 修正 ─→ オーケストレータが検証 ─→ [docs(Haiku)]
test   : test(Sonnet) ─→ review(Sonnet) ─→ オーケストレータが検証
docs   : docs(Haiku) ─→ [review(Sonnet): 技術的な記述がある場合] ─→ オーケストレータが確認
```

### 15.4 依頼テンプレート

サブエージェントは CLAUDE.md を自動で読み込むが、会話の文脈は持たない。依頼文には次の項目を必ず含めること。
ハーネスが稼働した後は `./scripts/harness brief <ID> --role <役割>` がこのテンプレートを埋めた依頼文を生成する（テンプレートは `tools/harness/templates/` に置く）。オーケストレータはそれを確認し、必要な事実を補ってから渡す。

```
## タスク
PLAN.md の <ID>: <タイトル>（agent: <区分>）

## 目的と DoD
<PLAN.md の内容と DoD をそのまま、または具体化して書く>

## 参照
- 参照実装: <絶対パス>/.ref/<repo>/<file>:<関数名>
- 調査ノート: docs/reference/<file>.md §<節>
- 関連する設計: CLAUDE.md §<節>、docs/design/<file>.md

## 範囲
- 編集してよいファイル / パッケージ: <...>
- 触らないもの: PLAN.md、範囲外のパッケージ、コミット

## 制約
- CLAUDE.md の §3（設計原則）、§10（互換性）、§12（規約・依存ポリシー）に従う。
- 設計判断が必要になったら、推測で進めずに止めて報告する。

## 報告してほしいこと
- 変更したファイルの一覧と要点
- 実行したテストのコマンドと結果（失敗があれば出力も）
- 未解決の点、判断を保留した点、互換性の差異（docs/compat.md に記録すべきもの）
- 最後に harness-report ブロック（CLAUDE.md §16.6）
```

---

## 16. 開発ハーネス

サブエージェントによる開発を、再現でき、検証でき、低コストに回すための仕組みである。計画とタスクは `PLAN.md` の PH フェーズで管理する。

### 16.1 原則
1. **決定的な処理はコードで行い、判断はエージェントに任せる。**
   - 次の処理は `tools/harness`（Go）で行う。
     - PLAN.md の解析と更新
     - 依頼文の生成
     - レポートの検証
     - 差分のスコープ検査
     - 品質ゲート
   - エージェントには判断と実装だけを任せる。
2. **破ってはいけない規則は、フックと権限で機械的に強制する。** CLAUDE.md の記述は指針でしかない。次の規則はフックと権限で強制する。
   - PLAN.md の保護
   - `.ref/` を読み取り専用にすること
   - モデルのピン留め
   - git 操作の制限
3. **完了は客観的に判定する。** サブエージェントの自己申告ではなく、`make verify`、互換 golden、構造化レポートで判定する。
4. **状態は 1 か所で管理する。** 計画と進捗は PLAN.md、実行記録は `.harness/` に置く。PLAN.md を更新するのはオーケストレータだけ。
5. **権限は最小にする。**
   - レビュアーはファイルを書き換えられない。
   - ドキュメント担当は docs 配下だけを書ける。
   - サブエージェントはサブエージェントを起動できない。
6. **ハーネスが壊れても開発を止めない。** ハーネス自体の不具合（ビルド失敗など）で作業が止まらないよう、フックは fail-open にして警告だけを出す。ただし判定ロジックはテストで担保する。
7. **コストを意識する。**
   - 小さな作業はオーケストレータが直接行う。
   - レビューの往復は最大 3 回までにする。
   - 依頼文は必要十分にする。

### 16.2 構成

```
.claude/
├── agents/          fa-designer / fa-implementer / fa-tester / fa-reviewer / fa-docwriter
├── skills/          task / next / batch / review-task / plan-status / handoff
├── workflows/       task-pipeline.js / batch.js（PH-08 で実現性を検証してから作る）
└── settings.json    permissions / hooks / worktree 設定（共有。個人設定は settings.local.json）
tools/harness/       ハーネス CLI（package main、stdlib のみ）
                     plan / brief / report / scope / hook / metrics、templates/（embed）
scripts/harness      CLI のラッパー（.harness/bin にビルドしてキャッシュする。ビルドに失敗したら警告して exit 0）
.harness/            gitignore。runs/<task>/（brief、report、review、scope、verify のログ）、
                     metrics.jsonl、handoff.md、bin/
Makefile             verify / verify-quick / harness
```

### 16.3 サブエージェント定義（`.claude/agents/*.md`）

| name | model（フル ID でピン留め） | tools | 書き込みの制限（フックで強制） | 終了時（SubagentStop）のゲート |
|---|---|---|---|---|
| `fa-designer` | `claude-opus-5-5` | Read, Grep, Glob, Edit, Write, Bash, WebFetch | 共通制限のみ | レポートの検証 |
| `fa-implementer` | `claude-sonnet-5-5` | Read, Grep, Glob, Edit, Write, Bash | 共通制限のみ | レポートの検証 + verify-quick + スコープ検査 |
| `fa-tester` | `claude-sonnet-5-5` | Read, Grep, Glob, Edit, Write, Bash | 共通制限のみ | レポートの検証 + verify-quick + スコープ検査 |
| `fa-reviewer` | `claude-sonnet-5-5` | Read, Grep, Glob, Bash | ファイル編集は禁止。Bash は読み取り系コマンドの allowlist のみ | レビューレポートの検証 |
| `fa-docwriter` | `claude-haiku-5-5` | Read, Grep, Glob, Edit, Write | `docs/**`、`README.md`、`CHANGELOG.md`、`NOTICE`、`examples/**/README.md` のみ | レポートの検証 |

- **共通制限**
  - `PLAN.md` と `.ref/**` は編集禁止。
  - 履歴や作業ツリーを変える git 操作は禁止（`commit`、`push`、`reset`、`rebase`、`checkout --`、`clean` など）。
  - `Agent` は `disallowedTools` で外し、サブエージェントの入れ子を禁止する。
- **モデルのピン留め**
  - `model` はフル ID で指定する。
  - エイリアス（`opus` / `sonnet`）は新しい版（5.6 系など）に解決されることがあるので使わない。
  - 呼び出し時の `model` パラメータは frontmatter を上書きするので渡さない（§16.9 で deny する）。
  - 環境変数 `CLAUDE_CODE_SUBAGENT_MODEL` / `CLAUDE_CODE_SUBAGENT_MODEL_FORCE` は設定しない。
- **本文（システムプロンプト）**
  - 書く内容: 役割、必読箇所、禁止事項、手順（テスト先行など）、報告契約（§16.6）。
  - CLAUDE.md はサブエージェントにも自動で読み込まれるので、本文で CLAUDE.md の内容を繰り返さず、役割固有の内容に絞る。
- **調整**: `maxTurns` と `effort` はパイロット（PH-11）の結果を見て調整する。

### 16.4 タスクパイプライン（状態遷移）

```
          plan set doing        brief 生成 + scope snapshot
 [ ] ready ────────────→ [~] ─────────────────────────────→ 担当エージェントを実行
                                                              │ SubagentStop: レポート検証 / verify-quick / スコープ検査
                                                              │   （不合格なら差し戻して作業を続けさせる）
                     ┌──────── status = blocked / needs_design ┤
                     ↓                                         │ status = done
     オーケストレータが判断する、または fa-designer で検討する    ↓
     （大きな判断はユーザーに確認）→ 決定ログ → 再開         fa-reviewer（別インスタンス）
                                                              │ request_changes（blocker / major）→ 修正 → 再レビュー
                                                              │   （最大 3 往復。超えたらエスカレーション）
                                                              ↓ approve
                                    オーケストレータが make verify（必要なら make compat）
                                                              ↓
                                    [docs] fa-docwriter →（技術的な記述があれば）fa-reviewer
                                                              ↓
                                    plan set done → 決定ログ → コミット → [x]
```

### 16.5 harness CLI（`./scripts/harness <command>`）

| コマンド | 用途 |
|---|---|
| `plan list [--phase P1] [--status todo\|doing\|done] [--agent impl]` | タスクの一覧 |
| `plan show <ID>` | タスクの全文 |
| `plan next [--limit N]` | 着手できるタスク（deps が完了していて未着手のもの）と、並列化できる組み合わせ |
| `plan set <ID> <todo\|doing\|done\|blocked\|dropped> [--note "..."]` | 状態を更新する。完了日、進捗サマリ、最終更新もまとめて直す |
| `plan lint` | 形式の検査: ID の一意性、deps の存在、循環、agent の妥当性、進捗サマリとの整合 |
| `brief <ID> --role <design\|impl\|test\|review\|docs> [--scope <glob>...]` | 依頼文を生成する（§15.4 のテンプレート）。review 用には実装者の結論を含めない |
| `scope snapshot <ID>` / `scope check <ID> [--allow <glob>...]` | 差分のスコープ検査 |
| `report record\|show\|validate` | 構造化レポートの記録・表示・検証 |
| `hook <event>` | フックの実体（§16.7） |
| `metrics [--task <ID>]` | 実行記録の集計 |

### 16.6 報告契約

すべてのサブエージェントは、最終メッセージの末尾に、言語名を `harness-report` にしたフェンスブロックで JSON を 1 つ出す。
SubagentStop フックがこれを抽出・検証して `.harness/runs/` に記録する。ブロックが無い場合や壊れている場合は差し戻す。

作成系（design / impl / test / docs）:
```json
{
  "task": "P1-03", "role": "impl",
  "status": "done",
  "summary": "…",
  "files_changed": ["schema/coerce.go", "schema/coerce_test.go"],
  "tests": [{"cmd": "go test ./schema/...", "result": "pass"}],
  "compat_notes": [], "decisions_needed": [], "followups": []
}
```
- `status` は `done` / `blocked` / `needs_design` / `failed` のいずれか。
- `decisions_needed` が空でなければ `needs_design` にする。

レビュー（review）:
```json
{
  "task": "P1-03", "role": "review",
  "verdict": "request_changes",
  "findings": [{"severity": "major", "file": "schema/coerce.go", "line": 42,
                "summary": "…", "failure_scenario": "…", "ref": ".ref/…"}]
}
```
- `severity` は `blocker` / `major` / `minor` / `nit` のいずれか。
- blocker か major が 1 件でもあれば `request_changes` にする。

### 16.7 フック

すべて `scripts/harness hook <event>` として Go で実装する（jq などの外部コマンドに依存しない）。
サブエージェント内のツール呼び出しには、フック入力に `agent_id` / `agent_type` が付く。これで役割を判定する。

| イベント | matcher / 条件 | 処理 | 失敗時 |
|---|---|---|---|
| SessionStart | — | 着手中のタスク、着手できるタスク、`.harness/handoff.md` を短く出力する（文脈に入る） | 何も出さずに続行 |
| SubagentStart | `fa-.*` | メイン作業ツリーの `.ref/` の絶対パスと、役割固有の注意を `additionalContext` で注入する（worktree 対策） | 続行 |
| PreToolUse | `Edit\|Write\|Bash` | ガード。次を検査し、違反は exit 2 で拒否する。<br>・共通制限<br>・fa-reviewer の書き込み禁止と Bash allowlist<br>・fa-docwriter の書き込み範囲 | 判定自体に失敗したら警告して通す（fail-open） |
| PostToolUse | `Edit\|Write` かつ `if: Edit(*.go)` | `gofmt -w` を適用する | 警告のみ |
| PostToolUse | `Edit\|Write` かつ `if: Edit(/PLAN.md)` | `plan lint` を実行し、問題があれば Claude に返す | 警告のみ |
| SubagentStop | `fa-.*` | 次を順に行い、不合格なら差し戻す。<br>(1) `harness-report` の抽出・検証・記録<br>(2) impl / test で Go の変更があれば verify-quick<br>(3) brief にスコープがあればスコープ検査<br>`status` が blocked / needs_design のときはゲートを省く | 判定自体に失敗したら警告して通す |

- **差し戻しの方式**: 公式に記述のある JSON 方式（`decision: "block"` + `reason`）を使う。連続差し戻しの上限に達したら打ち切り、オーケストレータに委ねる。
- **前提**: フック設定は、ワークスペースを信頼（trust）した後でなければ動かない。

### 16.8 スキルとワークフロー

| スキル | 起動するのは | 内容 |
|---|---|---|
| `/task <ID>` | ユーザー（`disable-model-invocation: true`） | §16.4 のパイプラインをメインセッションで実行する。最後に PLAN.md を更新してコミットする（push はしない） |
| `/next` | ユーザー / モデル | 着手できるタスク、担当、並列化の候補を示す |
| `/batch <ID...>` | ユーザー | 独立したタスクを `isolation: "worktree"` で並列に実行し、オーケストレータがマージする |
| `/review-task <ID>` | ユーザー | `context: fork` + `agent: fa-reviewer` で、現在の差分を独立にレビューする（スキルに `model` は書かない） |
| `/plan-status` | ユーザー / モデル | 進捗サマリと `plan lint` の結果 |
| `/handoff` | ユーザー | 次のセッション向けの引き継ぎを `.harness/handoff.md` に書く（SessionStart で表示される） |

- ユーザーが `/task` を起動した場合、そのタスクについてパイプライン全体（コミットまで）の実行を依頼されたものとして扱う。
- 保存済みワークフロー（`.claude/workflows/*.js`。`/<name> [json]` で起動）は、`agent()` で fa-* エージェントとピン留めしたモデルを使えることを PH-08 で確認してから採用する。

### 16.9 権限（`.claude/settings.json`）

- **allow**: `go`、`gofmt`、`make`、`golangci-lint`、`./scripts/harness`、読み取り系の git（status / diff / log / show）。
- **ask**: `git push`。
- **deny**:
  - `Edit(/.ref/**)` — 参照実装は読み取り専用。
  - `Agent(model:opus)`、`Agent(model:sonnet)`、`Agent(model:haiku)`、`Agent(model:fable)` — 呼び出し時のモデル指定を禁止し、定義のピン留めを守らせる。
- **PLAN.md の保護**: PLAN.md はオーケストレータが編集するので permissions では禁止しない。PreToolUse フックでサブエージェントの編集だけを拒否する。
- **worktree**: `worktree.baseRef: "head"`。

### 16.10 記録と引き継ぎ

| 場所 | 内容 |
|---|---|
| `.harness/runs/<ID>/` | `NNN-<role>-brief.md`、`NNN-<role>-report.json`、`scope-*.json`、`verify-*.log` |
| `.harness/metrics.jsonl` | 1 実行 1 行（task、role、status / verdict、重大度別の指摘数、ゲートによる差し戻し回数、日時） |
| `.harness/handoff.md` | `/handoff` で書き、次のセッションの SessionStart で表示される |

`.harness/` はローカル専用でコミットしない。永続的に残すべき判断は PLAN.md の決定ログに書く。

### 16.11 ハーネス自体の品質
- `tools/harness` には単体テスト（PLAN.md パーサの golden、フックのテーブルテスト）を用意し、CI で回す。
- ハーネスの変更も通常のタスクと同じく PLAN.md の PH タスクとして扱う。
- パイロット（PH-11）の計測結果に基づいて改善する。
