# 公開 API 設計（P0-05 確定版）

- 対象: ルートパッケージ `fastapi`、`schema`、`security`、`fastapitest`、`uvicorn` の公開 API。`openapi` 以降のパッケージは §2.6 で方針だけを示す。
- 根拠: CLAUDE.md §3・§5 の初期案をスタブ実装（`go build` / `go vet` / `golangci-lint` が通る）と `examples/` の 6 本のチュートリアル移植で検証した結果。
- 状態: **確定（ただし §11 の変更点はユーザー確認待ち）**。確認の結果で変える場合は、本書・CLAUDE.md §5・`examples/` を同時に直し、決定ログに記録する（CLAUDE.md §14）。
- スタブの本体は `panic("…: not implemented (P0-05 API stub)")` である。本書のシグネチャが正であり、実装タスク（P1 以降）はこれに従う。内部の config 構造体などの非公開部分は実装タスクで自由に変えてよい。

---

## 1. スパイクの検証結果

検証に使ったもの:

| 対象 | 場所 | 結果 |
|---|---|---|
| スタブ | `*.go`（ルート）、`schema/`、`security/`、`fastapitest/`、`uvicorn/` | `go build ./... && go vet ./...` が通る。`golangci-lint run` も 0 件 |
| チュートリアル移植 | `examples/first-steps`、`query-params-str-validations`、`body-multiple-params`、`dependencies-with-yield`、`security-oauth2-jwt`、`bigger-applications` | すべてコンパイルできる。examples は同一モジュール（go.mod なし）で、依存は標準ライブラリのみ |
| 推論・誤用・統一ハンドラ | セッションの scratchpad（リポジトリ外。コードは §1.5 に要点を載せた） | 下記のとおり |

### 1.1 ジェネリクスの推論

- `fastapi.Get(app, path, handler)` で `In` / `Out` は推論される。名前付き関数、クロージャ、無名 struct の `In`、`Out` が `any` / `iter.Seq[T]` / `*T` のいずれでも成立した。
- 部分的な型引数も使える。`fastapi.Override[CurrentUser](app, fake)` は `T` を明示し、`In` を推論する（`T` も推論できるので、明示は「型の確認」として働く）。
- インタフェースのメソッドを通した推論（Go 1.21 以降）が効く。`fastapi.ProvideSecurity(app, security.OAuth2PasswordBearer[BearerToken]{TokenURL: "token"})` で `T = BearerToken` が推論される。
- **推論できないもの**: 戻り値の数が異なる 2 種類の関数型（`(T, error)` と `(T, Cleanup, error)`）を 1 つの型パラメータで受けること。union 制約にはコア型がないので `In` と `T` を推論できない。→ `Provide` と `ProvideWithCleanup` に分けた（§11 C-1）。
- 引数の型を間違えるとコンパイルエラーになる。`Provide` に 3 値を返す関数を渡す、`Override[Token]` に `User` を返す関数を渡す、などはいずれも型推論エラーで止まる。
- 書き味の課題:
  - 入力がないハンドラも `_ struct{}` を書く必要がある（許容する）。
  - クロージャは関数名を取れないので `fastapi.Name("read_items")` が要る（query-params-str-validations で 10 回書いた）。名前付き関数 + 名前付き `In` 型（body-multiple-params の `typed`）なら不要。

### 1.2 タグの書き味

- 単純なパラメータは短く書ける（`Q *string `query:"q" max_length:"50"``）。
- 制約が多いと 1 行が長くなる（tutorial010 は約 200 文字）。gofmt は崩さないので許容する。
- 書きにくい点と対処:

| ケース | Go の書き方 | 評価 |
|---|---|---|
| 必須だが None を許す（`q: str \| None` に default なし） | `Q *string `query:"q" required:""`` | ポインタは任意が既定なので、明示のタグが要る |
| 任意のリスト（`list[str] \| None = None`） | `Q *[]string `query:"q"`` | `[]string` だけだと必須のリストになる（FastAPI と同じ規則を保つため） |
| リストの既定値（`= ["foo", "bar"]`） | `default:"[\"foo\",\"bar\"]"` | 合成型の default は JSON。エスケープが醜いが頻度は低い |
| 独自のバリデータ（`AfterValidator`） | 名前付き型 + `Validate() error` | 自然。ただし利用者向けの英文メッセージは staticcheck ST1005（先頭大文字）に当たるので `//nolint` が要る（§12） |

### 1.3 型をキーにした DI

- 名前付き型による区別は自然に書けた。例: `BearerToken`（スキームが供給）→ `CurrentUser`（`getCurrentUser`）→ `ActiveUser`（`getCurrentActiveUser`）。`type ActiveUser User` なので `User(in.User)` の変換が 1 回要る。
- 副作用だけの依存（`dependencies=[Depends(get_token_header)]`）は、`Resolve` を持つ struct 依存にすると短い（bigger-applications の `dependencies.TokenHeader`）。パッケージをまたいでも同じ型なので、リクエスト内のキャッシュも 1 つになる（FastAPI の「同じ関数は 1 回だけ実行」と同じ）。
- yield 依存は `Cleanup` を返すプロバイダで素直に書ける。tutorial008b（例外を `HTTPException` に変換）、008e（`scope=function`）、010b（`scope=lifespan`）を移植できた。

### 1.4 オプション型の分離

- 封印したインタフェース（非公開メソッド）4 種と、複数レベル用の合成インタフェース 3 種でコンパイルが通る（§8）。
- 誤ったレベルに渡すとコンパイルエラーになることを確認した: `NewRouter(Title(...))`、`New(Prefix(...))`、`Get(..., Prefix(...))`、`IncludeRouter(r, Status(201))`。メッセージは `fastapi.AppOption does not implement fastapi.RouterOption (missing method applyRouter)` の形になる。
- revive の `unexported-return` に当たらない（関数はすべて公開インタフェース型を返す）。

### 1.5 統一ハンドラ（REST / GraphQL / gRPC）

`graphql.Query` / `grpcx.Unary` を CLAUDE.md §8・§9 のシグネチャ（`func[In, Out any](reg, name, fn func(context.Context, In) (Out, error))`）で模したパッケージを作り、同じ関数を 3 つに渡した。

```go
type GetItemIn struct {
	ItemID int         `path:"item_id" pb:"1" ge:"1"` // GraphQL の引数名は itemId（導出）
	User   CurrentUser `depends:""`
}
type Item struct {
	Name  string  `json:"name" pb:"1"`
	Price float64 `json:"price" pb:"2" gt:"0"`
}
func getItem(ctx context.Context, in GetItemIn) (*Item, error)

fastapi.Get(app, "/items/{item_id}", getItem)
graphql.Query(schema, "item", getItem)
grpcx.Unary(svc, "GetItem", getItem)
```

- **成立する**。3 つとも同じ型推論で `In = GetItemIn`、`Out = *Item` になる。タグは `reflect.StructTag` で独立に読めるので共存に問題はない。
- 統一ハンドラに課す制約（P10-01 / P11-01 で確定する）:
  - `Out` は struct へのポインタにする（GraphQL の nullable、protobuf の message）。REST では最上位のポインタを外して `T` として文書化する（§6）。
  - HTTP 固有の注入型（`*Request`、`*Response`、`*BackgroundTasks`、`HTTPConnection`）を含む `In` を GraphQL / gRPC に登録したら Build エラーにする。
  - 依存はトランスポートに依存しないプロバイダで供給する。
- **Q-04 への回答**: 共通の `name` タグは設けない。名前は各トランスポートの規約で導出する。
  - REST: ソースタグ（`path` / `query` …）の名前、省略時は snake_case。
  - GraphQL: `arg` タグ → なければフィールド名の lowerCamel（`ItemID` → `itemId`）。
  - gRPC: フィールド名は snake_case、番号は `pb:"N"` で**明示必須**（CLAUDE.md §9 のとおり）。
  - 典型的な統一フィールドはタグ 2 つ（`path:"item_id" pb:"1"`）で済む。3 つ並ぶのは GraphQL の引数名を変えたいときだけである。

---

## 2. パッケージと公開シンボル

### 2.1 `fastapi`（ルートパッケージ）

| 分類 | シンボル | ファイル |
|---|---|---|
| アプリ | `App`、`New`、`(*App).ServeHTTP / Build / Startup / Shutdown / IncludeRouter / Mount / AddRoute / AddMiddleware / Webhooks / ClearOverrides / State / URLPathFor / Routes / OpenAPIJSON` | `app.go` |
| ルータ | `APIRouter`、`NewRouter`、`Registrar`、`(*APIRouter).IncludeRouter / Mount / AddRoute` | `router.go` |
| ルート登録 | `Get`、`Post`、`Put`、`Patch`、`Delete`、`Head`、`Options`、`Trace`、`APIRoute`、`WebSocketRoute` | `routes.go` |
| DI | `Provide`、`ProvideWithCleanup`、`ProvideValue`、`ProvideSecurity`、`Override`、`OverrideWithCleanup`、`OverrideValue`、`ClearOverride`、`Dep`、`Security`、`Dependency`、`DepOption`、`UseCache`、`DepScope`、`ProvideOption`、`ProvideScope`、`MaxConcurrency`、`Concurrent`、`Scope`（`ScopeFunction` / `ScopeRequest` / `ScopeLifespan`）、`Cleanup`、`ResolveHook`、`CleanupHook`、`SecurityScheme[T]`、`SecuritySchemeObject`、`SecurityScopes` | `di.go` |
| オプション | `AppOption`、`RouterOption`、`RouteOption`、`IncludeOption`、`Option`、`GroupOption`、`DocOption` と各オプション関数（§8）、`ResponseSpec`、`RouteContext` | `options.go` |
| リクエスト | `Request`、`HTTPConnection`、`State`、`Address`、`FormData`、`UploadFile` | `request.go` |
| レスポンス | `Responder`、`ResponderFunc`、`ResponseClassType`、`ResponseClassInfo`、`Response`、`JSONResponse`、`HTMLResponse`、`PlainTextResponse`、`RedirectResponse`、`StreamingResponse`、`FileResponse`、`EventSourceResponse`、`ServerSentEvent`、各 `New…Response` | `response.go` |
| 例外 | `HTTPException`、`NewHTTPException`、`WebSocketException`、`NewWebSocketException`、`RequestValidationError`、`WebSocketRequestValidationError`、`ResponseValidationError`、`DependencyScopeError`、`BuildError`、`EndpointContext`、`ExceptionHandler`、`StatusExceptionHandler`、`HTTPExceptionHandler`、`RequestValidationExceptionHandler` | `exceptions.go` |
| ミドルウェア | `Middleware`（= `func(http.Handler) http.Handler` の別名）、`HTTPMiddleware`、`CallNext` | `middleware.go` |
| その他 | `BackgroundTasks`、`NewBackgroundTasks`、`LifespanFunc`、`ShutdownFunc`、`WebSocket`、`WebSocketState`、`WebSocketDisconnect`、`AcceptOption`、`AcceptSubprotocol`、`AcceptHeaders`、`JSONableEncoder`、`Opt[T]`（= `schema.Opt[T]`） | `background.go`、`lifespan.go`、`websocket.go`、`encoders.go` |

### 2.2 `schema`

`Opt[T]`（`Some` / `Null` / `IsSet` / `IsNull` / `Get` / `IsZero` / JSON）、`Loc`、`ErrorDetail`、`ValidationError`、`NewValidationError`、`CustomError`、`NewCustomError`、`Validator`、`Enum`、`Mode`（`ModeValidation` / `ModeSerialization`）、`DumpOption`（`ExcludeUnset` / `ExcludeDefaults` / `ExcludeNone` / `Include` / `Exclude`）、`TypeAdapter[T]`（`NewTypeAdapter` / `Validate` / `ValidateJSON` / `DumpJSON` / `JSONSchema`）。

- `Opt[T]` は `IsZero` を持つので、`json:"x,omitzero"`（Go 1.24 以降）で未設定を省ける。
- `ErrorDetail.Ctx` は `map[string]any` にした。ctx のキー順は JSON の意味に影響しないが、バイト一致まで求めるかは P1-03 で決める（§12）。

### 2.3 `security`

| 型 | 供給する型 | FastAPI |
|---|---|---|
| `OAuth2PasswordBearer[T ~string]` | `T` | `OAuth2PasswordBearer` |
| `OAuth2AuthorizationCodeBearer[T ~string]` | `T` | `OAuth2AuthorizationCodeBearer` |
| `APIKeyHeader[T ~string]` / `APIKeyQuery[T]` / `APIKeyCookie[T]` | `T` | `APIKeyHeader` / `APIKeyQuery` / `APIKeyCookie` |
| `OpenIDConnect[T ~string]` | `T` | `OpenIdConnect`（scheme 名の既定は `"OpenIdConnect"` のまま） |
| `HTTPBasic` | `*HTTPBasicCredentials` | `HTTPBasic` |
| `HTTPBearer` / `HTTPDigest` | `*HTTPAuthorizationCredentials` | `HTTPBearer` / `HTTPDigest` |
| `OAuth2PasswordRequestForm` / `OAuth2PasswordRequestFormStrict` | struct 依存（`depends:""` で使う） | 同名 |
| `OAuth2Scope`、`GetAuthorizationSchemeParam` | — | `scopes=` の要素、`get_authorization_scheme_param` |

- すべて struct リテラルで構成する（`security.OAuth2PasswordBearer[Token]{TokenURL: "token"}`）。
- `auto_error=False` は `DisableAutoError: true`（`http.Transport.DisableKeepAlives` と同じ流儀の否定形。既定値 true を Go のゼロ値で表すため）。このとき資格情報がなければゼロ値（文字列型）または nil（ポインタ型）を供給する。
- OAuth2 の scopes は OpenAPI の出力順を保つため `[]OAuth2Scope` にした（map ではない）。
- 文字列を返すスキームは利用者が型名を選ぶ（`[T ~string]`）。同じアプリで複数のスキームを併用でき、型キーが衝突しない。

### 2.4 `fastapitest`

`Client`、`New(t, h, opts...)`、`Option`（`WithLifespan` / `BaseURL` / `RaiseServerExceptions`）、`(*Client).Get / Post / Put / Patch / Delete / Head / Options / Request / WebSocketConnect`、`RequestOption`（`Query` / `Header` / `Cookie` / `JSON` / `Form` / `File` / `Body` / `BasicAuth`）、`Response`（`StatusCode` / `Header` / `Body` / `Text` / `JSON` / `AssertStatus` / `AssertJSON` / `AssertHeader`）、`WebSocketSession`、`Lifespan`。

- 任意の `http.Handler` を受ける。`Build() error` を持てば `New` が呼び、失敗したらテストを落とす。
- Starlette と同じく、未処理のエラーは既定でテストを落とす（`RaiseServerExceptions(false)` で 500 を受け取る）。
- 失敗は `t` 経由で報告するので、戻り値のエラー検査は不要（`c.Get("/").AssertStatus(200).AssertJSON(...)`）。

### 2.5 `uvicorn`

`Config`、`Run(h, cfg) error`、`Main(h)`、`ParseFlags(args) (Config, error)`、`Server`、`NewServer`、`(*Server).Serve(ctx)`、`Lifespan`、`ExitError`。

- `uvicorn` は `fastapi` を import しない。`Lifespan` は構造的なインタフェースで、`*fastapi.App` が満たす。
- `Config` は「各フィールドのゼロ値 = uvicorn の既定値」とする。uvicorn で既定が true のブール値は、CLI のフラグ名に合わせた否定形（`NoAccessLog`、`NoProxyHeaders`、`NoServerHeader`、`NoDateHeader`）にする（§11 C-11）。全項目は P8 で `docs/reference/uvicorn.md` に沿って揃える。

### 2.6 後続パッケージの方針（本タスクではスタブを作っていない）

- `openapi`: OpenAPI モデル（`openapi.Contact`、`License`、`Server`、`Tag`、`ExternalDocumentation`、`SecurityScheme`、`Example`、`Document`）を置く。`fastapi` が import する。
  - それに合わせて AppOption の `Contact(openapi.Contact)`、`License(openapi.License)`、`Servers(...openapi.Server)`、`OpenAPITags(...openapi.Tag)`、`OpenAPIExternalDocs(...)` と、`(*App).OpenAPI() (*openapi.Document, error)` を追加する。
  - `fastapi.SecuritySchemeObject` は今は `map[string]any` の別名である。`openapi.SecurityScheme` ができたら別名の向き先を変える（影響はスキームの実装側だけ）。
- `middleware/*`: 各ミドルウェアは `fastapi.Middleware` を返すコンストラクタにする（例: `cors.New(cors.AllowOrigins(...)) fastapi.Middleware`）。
- `telemetry`: otel への依存をコアに入れないため、コア側に計装フック（インタフェース）を設け、`telemetry` パッケージがそれを実装する。フックの形は P12 で設計する。
- `graphql` / `grpcx`: §1.5 の制約で P10-01 / P11-01 が設計する。

---

## 3. ハンドラとルート登録

```go
func Get[In, Out any](r Registrar, path string, h func(ctx context.Context, in In) (Out, error), opts ...RouteOption)
// Post, Put, Patch, Delete, Head, Options, Trace も同形
func APIRoute[In, Out any](r Registrar, path string, methods []string, h func(ctx context.Context, in In) (Out, error), opts ...RouteOption)
func WebSocketRoute[In any](r Registrar, path string, h func(ctx context.Context, ws *WebSocket, in In) error, opts ...RouteOption)

func (a *App) AddRoute(path string, methods []string, h http.Handler, opts ...RouteOption) // Starlette の add_route
func (a *App) Mount(path string, h http.Handler, opts ...RouteOption)                      // Name だけ受け付ける
```

- `Registrar` は `*App` と `*APIRouter` が実装する封印インタフェースである。Go にはジェネリックなメソッドがないので、登録関数はパッケージ関数にした。
- `In` は struct（値型）とする。ポインタや struct 以外は Build エラー。入力がなければ `struct{}`。
- **名前の導出**: 関数名を snake_case にする（`readItem` → `read_item`、メソッド値 `(*H).readItem-fm` → `read_item`）。summary は `Read Item`、operationId は FastAPI と同じく `re.sub(r"\W", "_", name + path) + "_" + method`（`read_item_items__item_id__get`）。クロージャは `fastapi.Name` で名前を与える（与えないときの既定名は §12 の未決事項）。
- **検査の分担**（CLAUDE.md §3.7）: タグの構文エラーなど登録時に局所的に分かる誤りは panic。パスパラメータと `{name}` の不一致、プロバイダ不足、循環、スコープ違反は `Build()` が `*BuildError` にまとめて返す（依存の `In` にもパスパラメータが現れるので、パスの照合は Build でまとめて行う）。
- API ルートは GET に HEAD を自動で付けない（D-011）。`AddRoute` は Starlette と同じく付ける。`AddRoute` の handler には `(*http.Request).PathValue` でパスパラメータが見える。

---

## 4. 入力 struct のタグ仕様

### 4.1 ソースタグ（1 フィールドに 1 つ）

| タグ | FastAPI | 型 | 名前を省略したとき |
|---|---|---|---|
| `path:"name"` | `Path()` | スカラー | snake_case。常に必須（ポインタや default は panic） |
| `query:"name"` | `Query()` | スカラー / スライス（キーの繰り返し）/ struct（query param model） | snake_case |
| `header:"name"` | `Header()` | 同上 | snake_case を kebab-case に（`XToken` → `x-token`）。明示した名前はそのまま使う（照合は大文字小文字を区別しない）。`convert_underscores=False` は `header:"x_token"` と明示する |
| `cookie:"name"` | `Cookie()` | スカラー / struct（cookie param model） | snake_case |
| `body:"name,embed"` | `Body()` | 任意 | snake_case。body フィールドが複数ある、`embed` が付く、などの条件（FastAPI の `_should_embed_body_fields`）で `{"name": ...}` に埋め込む |
| `form:"name"` | `Form()` | スカラー / スライス / struct（form model） | snake_case |
| `file:"name"` | `File()` / `UploadFile` | `*UploadFile` / `[]*UploadFile` / `[]byte` / `[][]byte` | snake_case |
| `depends:"opts"` | `Depends()` | 任意（§5） | — |
| `security:"s1 s2,opts"` | `Security(scopes=[...])` | 任意（§5） | — |

- `depends` / `security` のオプションはカンマ区切りで `nocache`、`scope=function|request|lifespan`、`max_concurrency=N`。`security` はスコープを空白で区切り、その後ろにカンマでオプションを続ける。
- **param model**（名前を空にした `query:""` / `header:""` / `cookie:""` / `form:""` の struct）のメンバー名は、`json` タグの名前、なければ snake_case とする（pydantic のフィールド alias に相当）。header model はメンバー名の `_` を `-` に変える。
- **ソースタグのないフィールド**は値を設定しない（struct 依存の `Resolve` が埋める出力用など）。例外は次の 2 つ。
  - 注入型（下表）は型で判定して注入する。
  - タグのない**埋め込み struct**（匿名フィールド）は展開し、そのフィールドを親のものとして扱う（入力の共通部分の再利用。encoding/json の埋め込みと同じ考え方）。

| 注入型 | FastAPI |
|---|---|
| `*fastapi.Request` | `Request` |
| `*fastapi.WebSocket` | `WebSocket` |
| `fastapi.HTTPConnection` | `HTTPConnection` |
| `*fastapi.Response` | `Response`（一時レスポンス。ステータス・ヘッダ・Cookie を最終レスポンスに反映する） |
| `*fastapi.BackgroundTasks` | `BackgroundTasks` |
| `fastapi.SecurityScopes` | `SecurityScopes` |

`context.Context` はフィールドではなくハンドラの第 1 引数で受ける。

### 4.2 制約・メタデータのタグ（パラメータと body モデルの両方で使える）

| タグ | pydantic / FastAPI | 備考 |
|---|---|---|
| `gt` `ge` `lt` `le` `multiple_of` | 同名 | 数値 |
| `min_length` `max_length` | 同名 | 文字列・スライス・map |
| `pattern` | `pattern` | RE2。`\d` `\w` `\s` は D-027 D4 に従う |
| `enum:"a,b"` | `Literal["a","b"]` | D-027 D2 |
| `format` | `json_schema_extra={"format": ...}` 相当 | OpenAPI の format 注記（`password` など） |
| `default` | `= value` | スカラーは入力と同じテキスト表現、合成型は JSON |
| `required` | default なし | ポインタ / `Opt[T]` を必須にする（下表） |
| `title` `description` | 同名 | |
| `examples` | `examples=` | JSON 配列 |
| `deprecated` | `deprecated=True` | ブール |
| `hidden` | `include_in_schema=False` | ブール |

- **ブール値のタグ**は、値が `""` か `"true"` なら真、`"false"` なら偽、それ以外は panic。`deprecated:""` のように存在だけで真になる。
- **必須かどうか**:

| Go の型 | `default` | `required` | 必須 | スキーマ |
|---|---|---|---|---|
| `T`（ポインタでない。スライスを含む） | なし | — | 必須 | `T` |
| `T` | あり | — | 任意 | `T` + `default` |
| `*T` | なし | なし | 任意（nil） | `anyOf: [T, null]`（`default: null` は FastAPI が除去） |
| `*T` | なし | あり | 必須（null 可） | `anyOf: [T, null]` |
| `*T` | あり | — | 任意 | `anyOf: [T, null]` + `default` |
| `Opt[T]` | なし | なし | 任意（未設定 / null / 値） | `*T` と同じ |

### 4.3 モデル単位の設定

モデル（body の struct、param model）全体の設定は、ブランク識別子のフィールドにタグで書く。Go には docstring も `model_config` もないため、宣言 1 か所で済むこの形にした。

```go
type FilterParams struct {
	_     struct{} `extra:"forbid" description:"Filters for the item list"`
	Limit int      `json:"limit" default:"100" gt:"0" le:"100"`
}
```

- 使えるキー: `extra:"forbid|allow|ignore"`（`model_config["extra"]`）、`title`、`description`（docstring）、`examples`。
- encoding/json はブランクフィールドを無視するので、シリアライズに影響しない。

### 4.4 フック

| インタフェース | 用途 | pydantic |
|---|---|---|
| `schema.Validator`（`Validate() error`） | モデルや名前付きスカラーの事後検証。素の error は `value_error`（`"Value error, <msg>"`）、`*schema.CustomError` は独自の type / msg | `model_validator(mode="after")`、`AfterValidator` |
| `encoding.TextUnmarshaler` | 文字列から独自スカラーを作る | `BeforeValidator` 相当 |
| `json.Marshaler` / `json.Unmarshaler` | 尊重する | — |
| `schema.Enum`（`EnumValues() []any`） | Enum 型（`$defs` に入る） | `Enum` |

JSON Schema をカスタマイズするフックは P1-07 で `schema` に追加する。

---

## 5. 依存性注入

### 5.1 登録

```go
func Provide[In, T any](r Registrar, fn func(ctx context.Context, in In) (T, error), opts ...ProvideOption)
func ProvideWithCleanup[In, T any](r Registrar, fn func(ctx context.Context, in In) (T, Cleanup, error), opts ...ProvideOption)
func ProvideValue[T any](r Registrar, v T)
func ProvideSecurity[T any](r Registrar, s SecurityScheme[T], opts ...ProvideOption)

type Cleanup func(ctx context.Context, err error) error

func ProvideScope(s Scope) ProvideOption   // 既定のスコープ
func MaxConcurrency(n int) ProvideOption   // プロバイダ単位のセマフォ
func Concurrent(enabled bool) ProvideOption // 兄弟との並列解決を許す（CLAUDE.md §7）

func Override[T, In any](app *App, fn func(ctx context.Context, in In) (T, error))
func OverrideWithCleanup[T, In any](app *App, fn func(ctx context.Context, in In) (T, Cleanup, error))
func OverrideValue[T any](app *App, v T)
func ClearOverride[T any](app *App)
func (a *App) ClearOverrides()
```

- プロバイダの `In` はハンドラの `In` と同じ規則で解決する。プロバイダもパラメータ・body・他の依存を受け取れる。
- struct 依存（`Resolve(ctx) error` / `Cleanup(ctx, err) error` を任意で実装）は登録不要。
- override はいつでも（Build の後でも）変更でき、次のリクエストから効く（FastAPI は毎リクエスト `dependency_overrides` を読む）。実装は override の世代ごとにプランをキャッシュする。

### 5.2 解決の規則

型 `T` のフィールド（`depends` / `security`）は次の順で解決する。

1. `Override[T]` で登録した override（app 全体）。
2. ルートを所有する最も内側のルータの `Provide`、その外側のルータ…、app の `Provide`。
3. `T` が struct 依存なら `T` 自身。struct 依存とは、タグ付きフィールドか注入型のフィールドを持つ struct（またはそのポインタ）、あるいは `ResolveHook` / `CleanupHook` を実装する struct である。
4. どれにも当たらなければ Build エラー。

- 同じ Go の型で意味が違う依存は名前付き型で区別する（`type ActiveUser User`）。`Annotated` エイリアスの代わりである。
- **実行順**: フィールドの宣言順。サブ依存を先に解決してから自分のパラメータを検証する（FastAPI と同じ）。パラメータの検証エラーは集約して最後に 422 にする。プロバイダが返した error はその場でリクエストを止める（FastAPI の「依存が送出した例外」と同じ）。
- **キャッシュ**: リクエスト単位で `(T, スコープを使うならソート済みの security scopes, 計算済みスコープ)` をキーにする。`depends:"nocache"` / `UseCache(false)` は参照を飛ばす（結果は未登録のときだけ保存。FastAPI と同じ）。
- **スコープ**: 実効スコープは「使用箇所のタグ / `DepScope`」→「`ProvideScope`」→「計算値（Cleanup を返すなら request、それ以外はなし）」の順。検証規則（Build エラー）は FastAPI の `DependencyScopeError` と同じ。
  - lifespan の依存は lifespan の依存だけに依存できる（リクエストのパラメータも不可）。
  - request スコープの yield 依存は function スコープの依存に依存できない。
  - lifespan と nocache は併用できない。`max_concurrency` は 1 以上。
- **max_concurrency**: `MaxConcurrency(n)` はプロバイダ単位（全ルートで 1 つのセマフォ）。タグの `max_concurrency=N` はフィールド宣言単位（struct 型 + フィールド番号で 1 つ）。FastAPI の「`Depends` オブジェクト単位」に対して、タグの宣言 1 か所が `Annotated` エイリアス 1 つに当たる。
- **Cleanup の意味論**: `err` は現在のエラー（成功なら nil）。非 nil を返すとそれが現在のエラーを置き換える（例: ドメインエラーを `*HTTPException` に変える）。nil を返しても現在のエラーは変わらない（**エラーを握りつぶせない**）。function スコープは送信前、request スコープは送信後に LIFO で実行する。送信後のクリーンアップのエラーはレスポンスを変えられないのでログに出す。

### 5.3 副作用だけの依存

```go
func Dependencies(deps ...Dependency) Option // App / Router / Include / Route のどこでも
func Dep[T any](opts ...DepOption) Dependency
func Security[T any](scopes ...string) Dependency
func UseCache(enabled bool) DepOption
func DepScope(s Scope) DepOption
```

実行順は app → 親ルータ → include → ルータ → ルート（FastAPI の `dependencies` のマージ順）。

### 5.4 セキュリティ

```go
type SecurityScheme[T any] interface {
	Authenticate(ctx context.Context, conn HTTPConnection) (T, error)
	SecuritySchemeName() string
	OpenAPISecurityScheme() SecuritySchemeObject
}
```

- `ProvideSecurity` で登録したスキームに（直接または間接に）依存するルートは、OpenAPI の `security` にそのスキームを載せる。`security:"me"` で付けたスコープは依存の辺に沿って伝播し、`SecurityScopes` の注入値と OpenAPI のスコープになる。
- `Authenticate` は `HTTPConnection` を受けるので WebSocket でも動く（FastAPI 0.168 と同じ）。

---

## 6. レスポンス

| ハンドラの `Out` | 挙動 |
|---|---|
| struct / slice / map / スカラー | response model。schema コーデックで検証・直列化し、OpenAPI に schema を出す。違反は `ResponseValidationError`（500） |
| 最上位の `*T` | `T` として文書化する。nil を返すと `ResponseValidationError`（FastAPI で非 Optional のモデルに None を返したときと同じ）。統一ハンドラのための規則 |
| `any` | response model なし（OpenAPI の schema は `{}`）。jsonable encoder で変換 |
| `Responder` の実装 | そのまま書き出す。注入した `*Response` のヘッダ・ステータスはマージしない |
| `iter.Seq[T]` / `iter.Seq2[T, error]` | JSON Lines。`ResponseClass[EventSourceResponse]()` なら SSE、`ResponseClass[StreamingResponse]()` なら生のチャンク |

```go
type Responder interface {
	WriteResponse(w http.ResponseWriter, r *http.Request) error
}
type ResponderFunc func(w http.ResponseWriter, r *http.Request) error
```

- レスポンス型（`Response`、`JSONResponse`、`HTMLResponse`、`PlainTextResponse`、`RedirectResponse`、`StreamingResponse`、`FileResponse`）は公開フィールドを持つ struct で、`WriteResponse` はポインタレシーバ。短い構築用に `NewJSONResponse(status, content)` などを用意する。ヘッダは `http.Header`、バックグラウンドタスクは `Background *BackgroundTasks` フィールドで渡す。
- `WriteResponse` は最初の書き込みの前に失敗を判断する。最初の書き込み前に返したエラーはハンドラのエラーと同じに扱い（500 など）、書き込み後のエラーはログに出して接続を中断する。
- **レスポンスクラス**は型引数で指定する: `ResponseClass[HTMLResponse]()`。制約 `ResponseClassType` は値レシーバの `ResponseClass() ResponseClassInfo`（メディアタイプと、結果をレスポンスに変える関数）である。利用者定義のクラス（FastAPI のカスタムレスポンスクラス）も同じメソッドを実装すればよい。`ResponseClassInfo` の詳細は P6 で詰める。
- **ステータスの優先順位**: 注入した `*Response` の `StatusCode`（0 以外）→ `Status(n)` → レスポンスクラスの既定値。1xx / 204 / 205 / 304 はボディを空にする。

---

## 7. エラーと例外ハンドラ

```go
type HTTPException struct {
	StatusCode int
	Detail     any               // nil ならステータスのフレーズ
	Headers    map[string]string // FastAPI の headers= と同じ dict
}
func NewHTTPException(status int, detail any) *HTTPException

func ExceptionHandler[E error](app *App, h func(ctx context.Context, r *Request, err E) (Responder, error))
func StatusExceptionHandler(app *App, status int, h func(ctx context.Context, r *Request, err *HTTPException) (Responder, error))
func HTTPExceptionHandler(ctx context.Context, r *Request, err *HTTPException) (Responder, error)                       // 既定ハンドラ
func RequestValidationExceptionHandler(ctx context.Context, r *Request, err *RequestValidationError) (Responder, error) // 既定ハンドラ
```

- ヘッダ付きの例外は struct リテラルで書く: `&fastapi.HTTPException{StatusCode: 401, Detail: "Not authenticated", Headers: map[string]string{"WWW-Authenticate": "Bearer"}}`。
- **照合順**: `*HTTPException` はステータス別ハンドラを先に見る。次に型別ハンドラを登録順に `errors.As` で照合し、最初に一致したものを使う。`*HTTPException` / `*RequestValidationError` / `*WebSocketRequestValidationError` の既定ハンドラは、同じ型を登録すると置き換わる。
- `ExceptionHandler[error]`（すべての error に一致）は server error ハンドラ（FastAPI の `Exception` / 500 ハンドラ）として ServerError 層に置き、常に最後に照合する。回収した panic もここに来る。
- 例外ハンドラが error を返したら、それを server error として扱う。
- `RequestValidationError.Errors()` は `[]schema.ErrorDetail` を返す。422 のボディは `{"detail": Errors()}`。

---

## 8. オプション型の設計

### 8.1 型

```go
type AppOption     interface{ applyApp(*appConfig) }
type RouterOption  interface{ applyRouter(*routerConfig) }
type RouteOption   interface{ applyRoute(*routeConfig) }
type IncludeOption interface{ applyInclude(*includeConfig) }

type Option      interface{ AppOption; RouterOption; RouteOption; IncludeOption } // 全レベル
type GroupOption interface{ RouterOption; IncludeOption }                         // Prefix
type DocOption   interface{ AppOption; RouteOption }                              // Summary, Description
```

- 非公開メソッドで封印しているので、利用者は独自のオプションを作れない（設定構造体を後から自由に変えられる）。
- 複数レベルで使えるオプションは「その組み合わせの合成インタフェース」を返す。実装は共通設定（`commonConfig`）への関数 1 つを 4 つのメソッドで包む（`options.go` の `commonOption`）。connect-go の `Option`（`ClientOption` + `HandlerOption`）と同じ流儀である。
- 組み合わせの数を抑えるため、FastAPI にないレベルでも意味が明確なものは全レベルで受ける（`Tags` を app に、`StrictContentType` を include に）。

### 8.2 一覧

| オプション | 型 | FastAPI |
|---|---|---|
| `Tags(...string)` | `Option` | `tags=`（app は拡張） |
| `Dependencies(...Dependency)` | `Option` | `dependencies=` |
| `Responses(map[string]ResponseSpec)` | `Option` | `responses=`（キーは `"404"` / `"4XX"` / `"default"`） |
| `Callbacks(...*APIRouter)` | `Option` | `callbacks=` |
| `Deprecated(bool)` | `Option` | `deprecated=`（OR で合成） |
| `IncludeInSchema(bool)` | `Option` | `include_in_schema=`（AND で合成） |
| `StrictContentType(bool)` | `Option` | `strict_content_type=`（include は拡張） |
| `MaxBodySize(int64)` | `Option` | `max_body_size=` |
| `MaxFormFields(int)` / `MaxFormFiles(int)` / `MaxFormPartSize(int64)` | `Option` | `form_limits=` の各キー（キーごとに独立して継承） |
| `ResponseClass[R]()` | `Option` | ルートでは `response_class=`、それ以外では `default_response_class=` |
| `GenerateUniqueID(func(RouteContext) string)` | `Option` | `generate_unique_id_function=` |
| `ParallelDependencies(bool)` | `Option` | （拡張。CLAUDE.md §7） |
| `Prefix(string)` | `GroupOption` | `prefix=` |
| `Summary(string)` / `Description(string)` | `DocOption` | app: info、ルート: operation |
| `Title` / `Version` / `TermsOfService` / `OpenAPIURL` / `DocsURL` / `RedocURL` / `SwaggerUIOAuth2RedirectURL` / `SwaggerUIInitOAuth` / `SwaggerUIParameters` / `Debug` / `RedirectSlashes` / `RootPathInServers` / `SeparateInputOutputSchemas` / `Lifespan` | `AppOption` | 同名の引数。URL を `""` にすると無効（FastAPI の `None`） |
| `Name` / `OperationID` / `Status` / `ResponseDescription` / `OpenAPIExtra` / `ResponseModel[T]()` / `ResponseModelExcludeUnset` / `ResponseModelExcludeDefaults` / `ResponseModelExcludeNone` / `ResponseModelInclude` / `ResponseModelExclude` | `RouteOption` | 同名の引数 |

- ブール値のオプションはすべて `bool` を引数に取る（`Deprecated(true)`、`Debug(cfg.Debug)`）。設定値をそのまま渡せ、既定値が将来変わっても書き方が変わらない。
- `WebSocketRoute` と `Mount` は `RouteOption` を受けるが、意味のあるもの（WebSocket: `Name` / `Dependencies`、Mount: `Name`）以外は登録時に panic する。
- `ResponseSpec{Description, Model reflect.Type, Content, Extra}`。`Model` は `reflect.TypeFor[Message]()` で渡す。

---

## 9. ミドルウェア・lifespan・BackgroundTasks・WebSocket

```go
type Middleware = func(http.Handler) http.Handler
type CallNext func(ctx context.Context, r *Request) (*StreamingResponse, error)
func HTTPMiddleware(fn func(ctx context.Context, r *Request, next CallNext) (Responder, error)) Middleware
func (a *App) AddMiddleware(mw Middleware) // 後から追加したものほど外側（D-010）

type LifespanFunc func(ctx context.Context, app *App) (State, ShutdownFunc, error)
type ShutdownFunc func(ctx context.Context) error
func Lifespan(fn LifespanFunc) AppOption

func (b *BackgroundTasks) AddTask(fn func(ctx context.Context) error)
```

- `Middleware` は型の別名なので、任意の `func(http.Handler) http.Handler` をそのまま渡せる。
- `HTTPMiddleware` の `next` は下流のボディをストリームのまま持つ `*StreamingResponse` を返す。ステータスとヘッダを変えて返せる（Starlette の `call_next`）。
- `AddTask` はクロージャで引数を束ねる（`in.BG.AddTask(func(ctx context.Context) error { return sendEmail(ctx, addr) })`）。タスクの ctx はリクエストと独立で、graceful shutdown のタイムアウトで cancel される。1 リクエスト内は逐次実行で、エラーはログに出して残りを止める（FastAPI と同じ）。
- `Request` は `*http.Request` を埋め込む。`Method`、`URL`、`Header`、`Context()`、`Cookie()`、`PathValue()` などをそのまま使える。Starlette の名前と衝突するものは改名した: `body()` → `BodyBytes()`、`json()` → `JSON(v)`、`form()` → `FormData()`、`stream()` → `Stream()`。Request の読み取り系メソッドは ctx を取らない（`r.Context()` が支配する。net/http の流儀）。
- `WebSocket` の I/O メソッドは ctx を取る（`Accept(ctx, opts...)`、`ReceiveText(ctx)`、`SendJSON(ctx, v)`、`IterText(ctx) iter.Seq2[string, error]` など）。Starlette の `client_state` / `application_state` は `ClientState()` / `ApplicationState()`（`State()` は HTTPConnection の state）。

---

## 10. テストクライアントとサーバ

```go
c := fastapitest.New(t, newApp(), fastapitest.WithLifespan())
c.Get("/items/1", fastapitest.Query("q", "x"), fastapitest.Header("X-Token", "t")).
	AssertStatus(http.StatusOK).
	AssertJSON(`{"name":"Foo"}`)

func main() { uvicorn.Main(newApp()) } // --host/--port/... と UVICORN_* を解釈し、終了コードで exit
uvicorn.Run(app, uvicorn.Config{Host: "0.0.0.0", Port: 8000, TimeoutGracefulShutdown: 30 * time.Second})
```

examples の各 main は `newApp()`（または `tutorialNNN()`）でアプリを組み、`main` は `uvicorn.Main` を呼ぶだけにする。テストは `newApp()` を使う。`examples/first-steps/main_test.go` は、スタブの間は `t.Skip` で止めてある。

---

## 11. CLAUDE.md §5 からの変更点と理由

| ID | 変更 | 理由 | 主な代替案（不採用） |
|---|---|---|---|
| C-1 | プロバイダ登録を `Provide`（2 値）と `ProvideWithCleanup`（3 値）に分け、`ProvideValue`・`ProvideSecurity` を追加 | §1.1 のとおり、1 つの型パラメータでは 2 種類の関数型を推論できない | `Provide(r, fn any)` を反射で検査する（コンパイル時の型検査を失う） |
| C-2 | セキュリティスキームは `fastapi.ProvideSecurity` で登録し、`SecurityScheme[T]` を実装する | struct 値は関数ではないので `Provide` に渡せない。インタフェース経由で `T` が推論される | `security.Provide(app, s)`、スキームのメソッド値を `Provide` に渡す（OpenAPI の情報が失われる） |
| C-3 | `Cleanup` の戻り値: nil は「エラーを変えない」、非 nil は置き換え。握りつぶしは不可 | `finally` 相当（大多数）で `return err` を書き忘れても安全。FastAPI でも握りつぶすと 500 になるので、HTTP の観測結果は同じ（ログの内容だけが異なる） | 戻り値をそのまま新しいエラーにする（`return nil` で握りつぶし → Go では 500 を作るために特別な状態が要る） |
| C-4 | 合成オプション型 `Option` / `GroupOption` / `DocOption` を導入。`DefaultResponseClass` を `ResponseClass` に統合。`Tags`（app）と `StrictContentType`（include）を拡張として受ける | 複数レベルのオプションをコンパイル時に検査しつつ、型の数を抑える | オプションごとに公開の具象型（型が十数個増える）、単一の `Option` 型 + 実行時検査 |
| C-5 | `ResponseClass(fastapi.EventSourceResponse)` を `ResponseClass[fastapi.EventSourceResponse]()` に変更 | `EventSourceResponse` などは型なので値として渡せない。型引数にすると利用者定義のクラスも同じ形で書ける | クラスを表す値（`fastapi.HTMLClass` など）を別に用意する |
| C-6 | ブール値のオプションは `bool` を取る（`Deprecated(true)`、`ParallelDependencies(true)`）。`form_limits` は 3 つのオプションに分割 | 設定値をそのまま渡せる。0 が有効値の上限（`max_files=0`）と「未設定」を区別できる | 引数なしのオプション、ポインタフィールドの struct |
| C-7 | `WithHeaders` オプションを廃止し、`HTTPException` は公開フィールドの struct（`NewHTTPException(status, detail)` は残す） | ヘッダのためだけに「レスポンス + 例外」の合成オプション型が要らなくなる。`url.Error` などと同じ Go の流儀 | `WithHeaders` を合成型で残す |
| C-8 | `BackgroundTasks.AddTask(fn func(ctx) error)`（可変長の任意引数は取らない） | 型安全。引数はクロージャで束ねる | 反射で `AddTask(fn any, args ...any)` を呼ぶ |
| C-9 | `HTTPMiddleware` の関数とハンドラは ctx を第 1 引数に取り、`CallNext` は `*StreamingResponse` を返す | ハンドラ・例外ハンドラと形を揃える（CLAUDE.md §12 の context 規約）。下流のヘッダを書き換えられる | `func(r, next)`（CLAUDE.md の案） |
| C-10 | `query:",forbid"` を廃止し、モデル単位の設定をブランクフィールド（`_ struct{} `extra:"forbid"``）に置く。`required:""` タグ、ブール値タグの規則、合成型の default は JSON、タグのない埋め込み struct の展開を追加 | extra の禁止はモデルの性質で、body のモデルにも必要。docstring（モデルの description）も同じ場所に書ける | 使用箇所のタグオプション、`ModelConfig()` メソッド |
| C-11 | `uvicorn.Config` の、uvicorn で既定が true のブール値は否定形（`NoProxyHeaders` など）。CLAUDE.md の例から `ProxyHeaders: true` を除く | ゼロ値の `Config{}` が uvicorn の既定と一致する。名前が CLI のフラグ（`--no-proxy-headers`）と一致する | `*bool`、`DefaultConfig()` で作ってから変更する |
| C-12 | `Out` の最上位のポインタは REST では `T` として文書化する | 統一ハンドラ（§1.5）で `*Item` を返しても REST の OpenAPI が `anyOf null` にならない | ポインタを Optional として文書化する（統一ハンドラの OpenAPI が FastAPI と食い違う） |
| C-13 | `Request` は `*http.Request` を埋め込み、Starlette の名前と衝突するメソッドは改名。`Responder` のメソッドは `WriteResponse(w, r) error` | net/http の資産と知識をそのまま使える。書き込み前の失敗をエラーで返せる | `http.Handler` をそのまま Responder にする（エラーを返せず、ミドルウェアがヘッダを触れない） |
| C-14 | Q-04: 共通の `name` タグは設けない（§1.5） | 名前は各トランスポートの規約から導出でき、統一フィールドのタグは 2 つで済む | 共通タグ `name:"..."` |

---

## 12. 未解決の論点

| 論点 | 決める時期 | 現時点の案 |
|---|---|---|
| クロージャ（匿名関数）の既定のルート名 | P2（ルート登録） | `Name` を推奨する。未指定時は FastAPI の `<lambda>` に倣った固定名にするか、Build エラーにするかを決める |
| ルータ単位の lifespan（FastAPI の `APIRouter(lifespan=)`） | P5 以降 | 今回は `Lifespan` を `AppOption` のみにした。必要なら `RouterLifespan` を `RouterOption` として追加する |
| `openapi` のモデル型と、それを使う AppOption（`Contact`、`License`、`Servers`、`OpenAPITags`、`OpenAPIExternalDocs`）、`(*App).OpenAPI()` | P5 | §2.6。`SecuritySchemeObject` の別名の向き先もここで変える |
| `HTTPBearer` と `HTTPDigest` がどちらも `*HTTPAuthorizationCredentials` を供給する | P7（security） | 同じスコープで併用すると型キーが衝突する。必要ならジェネリックな版を追加する |
| `ResponseClassInfo` の詳細（ストリーム系クラス、既定ステータス、カスタムクラスの render） | P6 | §6 |
| `ErrorDetail.Ctx` のキー順（map で足りるか） | P1-03 | 意味比較なら map で足りる。バイト一致を求めるなら順序付きの型にする |
| float の default の書式（`default:"1"` と `1.0` の区別） | P1-07 | docs/reference/pydantic.md §4.8 |
| 利用者向けの検証メッセージと staticcheck ST1005 | P1-06 | `schema.ValueError(msg) error` のようなヘルパーを用意して `//nolint` を不要にするか |
| `io.Reader` から `StreamingResponse` を作るヘルパー | P6 | `iter.Seq2[[]byte, error]` へのアダプタを用意する |
| コアの計装フック（telemetry） | P12 | §2.6 |
| `app.Frontend(path, fs.FS, ...)` | P7 | FastAPI の `app.frontend()` |
| 例外ハンドラの照合順（登録順の `errors.As`） | P4 | FastAPI の MRO 順に相当する規則として妥当か、実装時に確認する |

---

## 13. 決定ログへの追記案

（オーケストレータが PLAN.md に転記する。番号は転記時に空きに合わせる。§11 の C-1〜C-14 はユーザー確認の対象。）

| 案 | 決定 |
|---|---|
| D-028 | P0-05 で公開 API を本書のとおり確定する（ハンドラ `func(ctx, In) (Out, error)`、`Registrar`、タグ仕様 §4、DI 規則 §5、レスポンス §6、例外 §7、オプション型 §8） |
| D-029 | 複数レベルのオプションは封印インタフェースと合成インタフェース（`Option` / `GroupOption` / `DocOption`）で表す（C-4〜C-6） |
| D-030 | プロバイダ登録は `Provide` / `ProvideWithCleanup` / `ProvideValue` / `ProvideSecurity`、override は `Override` / `OverrideWithCleanup` / `OverrideValue` / `ClearOverride` とする（C-1、C-2） |
| D-031 | `Cleanup` は nil で現在のエラーを保ち、非 nil で置き換える。握りつぶしは提供しない。`docs/compat.md` に「yield 依存で例外を握りつぶした場合のログの違い」を記録する（C-3） |
| D-032 | 統一ハンドラは成立する。共通の `name` タグは設けず、`Out` の最上位ポインタは REST では `T` とする（Q-04 を閉じる。C-12、C-14） |
