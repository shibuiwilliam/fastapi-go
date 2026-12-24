# 公開 API 設計（P0-05 確定版）

- 対象: ルートパッケージ `fastapi`、`schema`、`security`、`fastapitest`、`uvicorn` の公開 API。`openapi` 以降のパッケージは §2.6 で方針だけを示す。
- 根拠: CLAUDE.md §3・§5 の初期案をスタブ実装（`go build` / `go vet` / `golangci-lint` が通る）と `examples/` の 6 本のチュートリアル移植で検証した結果。
- 状態: **確定**（D-028。§11 の C-1・C-2・C-3・C-13 は 2026-12-23 にユーザーが承認、残りは本書の案どおり）。変更する場合は、本書（付録 A を含む）・CLAUDE.md §5 の要点・`examples/` を同時に直し、決定ログに記録する（CLAUDE.md §14）。付録 A は元 CLAUDE.md §5 の本文（PH-09 で移動）。
- スタブの本体は `panic("…: not implemented (P0-05 API stub)")` である。本書のシグネチャが正であり、実装タスク（P1 以降）はこれに従う。内部の config 構造体などの非公開部分は実装タスクで自由に変えてよい。
- 公開 API はルートパッケージ `fastapi` だけである。型と関数の定義元は実装パッケージ `core/…` で、ルートはそれを型エイリアスと関数ラッパで再公開する（D-059）。`core/…` は互換性を保証せず、利用者は import しない（D-060）。メソッドとフィールドの godoc は `core/…` のページにある。§2.1 の表の「ファイル」列は定義元のファイルで、`core/` 直下のほか `core/datastructures`・`core/responses`・`core/exceptions`・`core/di` にある（S2 で分割済み。`internal/` の `conninfo`・`params`・`depgraph` は S3〜S5 で分割済みの内部パッケージで、利用者は import しない。配置と経緯は [`layout.md`](layout.md) §3.2・§6）。

---

## 1. スパイクの検証結果

検証に使ったもの:

| 対象 | 場所 | 結果 |
|---|---|---|
| スタブ | `*.go`（P0-05 当時のルート。現在は `core/…` とルートのファサード）、`schema/`、`security/`、`fastapitest/`、`uvicorn/` | `go build ./... && go vet ./...` が通る。`golangci-lint run` も 0 件 |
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
- 誤ったレベルに渡すとコンパイルエラーになることを確認した: `NewRouter(Title(...))`、`New(Prefix(...))`、`Get(..., Prefix(...))`、`IncludeRouter(r, Status(201))`。メッセージは `fastapi.AppOption does not implement fastapi.RouterOption (missing method applyRouter)` の形になる。ルートのファサード化（D-059）の後は、後半が定義元の名前で出る見込みである（`… fastapi.RouterOption value …: fastapi.AppOption does not implement core.RouterOption`。根拠は [`layout.md`](layout.md) §2.1 の検証）。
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

§2.1 のシンボルはすべて `fastapi.` で使う。`core/…` の import パスは公開 API ではない。

### 2.1 `fastapi`（ルートパッケージ）

| 分類 | シンボル | ファイル |
|---|---|---|
| アプリ | `App`、`New`、`(*App).ServeHTTP / Startup / Shutdown / IncludeRouter / AddRoute / AddMiddleware / Webhooks / ClearOverrides / State / Routes`、`(*App).Build` | `core/app.go`（`Build` は `core/app_build.go`） |
| OpenAPI | `(*App).OpenAPI() (*openapi.Document, error)`、`(*App).OpenAPIJSON() ([]byte, error)` | `core/openapi.go`（生成器は `core/openapi_gen.go`、`core/openapi_raw.go`） |
| マウント・URL 生成 | `(*App).Mount / Host / URLPathFor`、`(*APIRouter).Mount / Host`、`URLPath`、`NoMatchFoundError`、`PathParamError`、`(*Request).RootPath`、`(*WebSocket).RootPath` | `core/mount.go`（Mount / Host）、`core/url_path.go`（`URLPathFor`）、`core/datastructures/url_path.go`（`URLPath`、`NoMatchFoundError` と `PathParamError` は `internal/routing` の型の別名）、`core/request.go`、`core/websocket.go` |
| ルータ | `APIRouter`、`NewRouter`、`Registrar`、`(*APIRouter).IncludeRouter / Mount / AddRoute` | `core/router.go`（`APIRouter`、`NewRouter`、`Registrar`、`AddRoute`）、`core/include.go`（`IncludeRouter`）、`core/mount.go`（`Mount`） |
| ルート登録 | `Get`、`Post`、`Put`、`Patch`、`Delete`、`Head`、`Options`、`Trace`、`APIRoute`、`WebSocketRoute` | `core/routes.go` |
| フロントエンド配信（P7-08） | `(*App).Frontend`、`(*APIRouter).Frontend`、`FrontendSource`、`FrontendDir`、`FrontendFS`、`FrontendFallback`（`FallbackAuto` / `FallbackIndexHTML` / `Fallback404HTML` / `FallbackNone`）、`FrontendOption`、`WithFrontendFallback`、`WithFrontendCheckDir` | `core/frontend.go`（パスの規則は `internal/fspath`） |
| DI | `Provide`、`ProvideWithCleanup`、`ProvideValue`、`ProvideSecurity`、`Override`、`OverrideWithCleanup`、`OverrideValue`、`ClearOverride`、`Dep`、`Security`、`Dependency`、`DepOption`、`UseCache`、`DepScope`、`ProvideOption`、`ProvideScope`、`ProvideMaxConcurrency`、`Concurrent`、`Scope`（`ScopeFunction` / `ScopeRequest` / `ScopeLifespan`）、`Cleanup`、`ResolveHook`、`CleanupHook`、`SecurityScheme[T]`、`SecuritySchemeObject`、`SecurityScopes` | `core/di.go`（`Provide` 系、`Override` 系、`SecurityScheme[T]`、`SecuritySchemeObject`）、`core/di/di.go`（それ以外の宣言型と関数） |
| オプション | `AppOption`、`RouterOption`、`RouteOption`、`IncludeOption`、`Option`、`GroupOption`、`DocOption` と各オプション関数（§8）、`ResponseSpec`、`RouteContext` | `core/options.go` |
| リクエスト | `Request`、`NewRequest`、`HTTPConnection`、`State`、`Address`、`Headers`、`QueryParams`、`KeyValue`、`URL`、`URLReplace`、`FormData`、`FormItem`、`UploadFile`、`UploadFileOption`（`UploadSpoolMax` / `UploadSpoolDir`）、`ErrClientDisconnect`、`ErrStreamConsumed` | `core/request.go`（`Request`、`NewRequest`、`HTTPConnection`、`ErrStreamConsumed`）、`core/datastructures/datastructures.go`（`State`、`Address`、`Headers`、`QueryParams`、`KeyValue`、`FormData`、`FormItem`）、`core/datastructures/url.go`（`URL`、`URLReplace`）、`core/datastructures/uploadfile.go`（`UploadFile`、`UploadFileOption`、`UploadSpoolMax`、`UploadSpoolDir`）、`core/responses/response_stream.go`（`ErrClientDisconnect`） |
| レスポンス | `Responder`、`ResponderFunc`、`ResponseClassType`、`ResponseClassInfo`、`Response`、`JSONResponse`、`HTMLResponse`、`PlainTextResponse`、`RedirectResponse`、`StreamingResponse`、`FileResponse`（+ `NewFileResponseFS`、`FileETag` / `FileLastModified` / `IsNotModified` / `NewNotModifiedResponse`）、`EventSourceResponse`、`ServerSentEvent`、`BackgroundError`、ストリーム用アダプタ（`StreamChunks` / `StreamChunksErr` / `StreamReader`（+ `StreamReaderKeepOpen`）/ `StreamChan`）、各 `New…Response`、`CookieOption`（`CookieSecure` / `CookieHTTPOnly` / `CookieSameSite` / `CookiePartitioned`）、`ValidCookieName` | `core/responses/response.go`（型と `New…Response`）、`core/responses/response_file_cond.go`（`FileETag` ほか）、`core/responses/response_write.go`（`BackgroundError`）、`core/responses/response_stream_adapters.go`（ストリーム用アダプタ）、`core/responses/cookie.go`（Cookie） |
| 例外 | `HTTPException`、`NewHTTPException`、`WebSocketException`、`NewWebSocketException`、`RequestValidationError`、`WebSocketRequestValidationError`、`ResponseValidationError`、`DependencyScopeError`、`BuildError`、`EndpointContext`、`ExceptionHandler`、`StatusExceptionHandler`、`HTTPExceptionHandler`、`RequestValidationExceptionHandler` | `core/exceptions/exceptions.go`（例外の型）、`core/exception_handlers.go`（ハンドラ） |
| ミドルウェア | `Middleware`（= `func(http.Handler) http.Handler` の別名）、`HTTPMiddleware`、`CallNext` | `core/middleware.go` |
| その他 | `BackgroundTasks`、`NewBackgroundTasks`、`LifespanFunc`、`ShutdownFunc`、`LifespanOption`、`WebSocket`、`NewWebSocket`、`WebSocketState`、`WebSocketDisconnect`、`WebSocketMode`（`WebSocketModeText` / `WebSocketModeBinary`）、`IterJSON[T]`、`ErrWebSocketDisconnected` / `ErrWebSocketUsage` / `ErrWebSocketMessageType`、`WebSocketConfig`（`Validate`）、`WebSocketDeflate`、`WithWebSocketConfig`、`AcceptOption`、`AcceptSubprotocol`、`AcceptHeaders`、`AcceptConfig`、`JSONableEncoder`、`Opt[T]`（= `schema.Opt[T]`） | `core/responses/background.go`（`BackgroundTasks`、`NewBackgroundTasks`）、`core/lifespan.go`、`core/websocket.go`、`core/encoders.go`（`JSONableEncoder`、`Opt`） |

- 「ファイル」列は、そのシンボルを宣言しているファイルである。`NoMatchFoundError` と `PathParamError` は `internal/routing` の型の別名、`Opt` は `schema.Opt` の別名である。

### 2.2 `schema`

`Opt[T]`（`Some` / `Null` / `IsSet` / `IsNull` / `Get` / `IsZero` / JSON）、`Loc`、`ErrorDetail`、`ValidationError`、`NewValidationError`、`CustomError`、`NewCustomError`、`Validator`、`Enum`、`Mode`（`ModeValidation` / `ModeSerialization`）、`DumpOption`（`ExcludeUnset` / `ExcludeDefaults` / `ExcludeNone` / `Include` / `Exclude`）、`TypeAdapter[T]`（`NewTypeAdapter` / `Validate` / `ValidateJSON` / `DumpJSON` / `JSONSchema`）、JSON Schema の生成（P1-07: `JSONSchema` / `SchemaGenerator`（`NewSchemaGenerator` / `Add` / `AddField` / `Definitions`）/ `SchemaOption`（`WithRefTemplate` / `WithNamer` / `WithFastAPIBytes` / `WithIntegerRanges`）/ `DefaultRefTemplate` / `Namer` / `DefaultNamer` / `Object`（`Clone` を持つ）/ `Member` / `NewObject`）、デコーダ（P1-04: `(*Type).Decoder` / `Decoder` / `(*Decoder).Decode` / `ParseJSON` / `JSONParseError`）。

- `Opt[T]` は `IsZero` を持つので、`json:"x,omitzero"`（Go 1.24 以降）で未設定を省ける。
- **ユニオン（P1-16 で設計、P1-17 で型・`Compile`・タグを実装。公開 API は Q-11 の確認待ちで暫定）**: `Union2[A, B]`〜`Union8`（`Value` / `GetN` / `SetN` / `IsZero` / `MarshalJSON` / `UnmarshalJSON`。`schema/union_gen.go`、生成は `schema/gen_union.go`）、`KindUnion`、`Type.Members` / `Discriminator` / `UnionMode`、`Discriminator` / `DiscriminatorChoice` / `UnionMode`（`UnionSmart` / `UnionLeftToRight`）、`Field.DiscriminatorMark`。デコーダ・エンコーダ・JSON Schema は P1-19〜P1-21。`fastapi.Union2`〜`Union8` は `schema.UnionN` のジェネリック型エイリアス（ファサードが `schema` から直接生成する）。詳細は [`union.md`](union.md)。
- **型モデル（P1-02）**:
  - `Compile(reflect.Type) (*Type, error)` / `CompileFor[T]()`: 型をコンパイルして `reflect.Type` 単位でキャッシュする（キャッシュヒットは lock-free・0 alloc）。再帰型のノードは自分自身を指す。
  - `CompileWith(t, src Source) (*Type, error)`: struct を `src` のモデルとしてコンパイルする。メンバー名は json タグ、なければ snake_case。`SourceHeader` は kebab-case。キャッシュのキーは (型, source)。`Compile(t)` は `SourceBody` に相当する。
  - `CompileField(reflect.StructField) (*Field, error)`: 入力 struct の 1 フィールド（例: `` ItemID int `path:"item_id" ge:"1"` ``）から、制約タグを適用した派生ノード（`Field.Type`。`Base` が共有ノード）と名前・必須・Meta・Source を得る。パラメータコンパイラ（P2-05）が使う入口。ソースを持たないフィールドは body モデルのメンバーとして扱う。
  - 型: `Type`（`Kind`、`GoType`、`Name TypeName`、`Elem` / `Key`、`Fields`、`Config`、`Enum`、`Constraints`、`Literal`、`Hooks`、`Base`）、`Field`（`Value(root, alloc)` を持つ）、`Source`（= `reflectx.Source` の別名と定数）、`CompileError`。
  - ステージ別の成果物（decoder / encoder / schema）は `Builder[T]`（`NewBuilder(stage, fill)` / `Build(*Type)`）と `Session[T]`（fill 関数内の `Build`）で作る。再帰型は構築中の `*T` を参照する 2 相構築で、`Builder.Build` が返す成果物は常に完成している。fill の panic はエラーとして返り、その呼び出しで確保した成果物はすべて破棄される。
  - 制約タグは pydantic の `constraint_schema_pairings` に従って型に付けられる（数値: 全部、datetime: gt/ge/lt/le、timedelta: 数値、文字列: 長さと pattern、bytes / slice / map: 長さ、URL: max_length）。slice / map への数値制約は Build 時エラー。要素への制約は `items_` タグ（§4.2、P1-15）。
- **文字列からの lax 変換とエラーカタログ（P1-03）**（pydantic の Python モード・lax。D-025。pydantic-core 2.50.5 の文言。実物の pydantic から作った golden で検証）:
  - `(*Type).SetFromString(dst reflect.Value, s string) *ErrorDetail`: path / query / header / cookie / form の 1 文字列を型に変換して `dst` に入れる。失敗時は `dst` を変えず、Loc 空・Input が `s` の `ErrorDetail` を返す。bool / int / uint / float / string / `[]byte` / `time.Time` / `time.Duration` / `UUID` / `netip.Addr` / `netip.Prefix` / `url.URL` / Enum / `enum` タグ（Literal）/ `*T` / `Opt[T]` / `encoding.TextUnmarshaler` / `any` に対応する。`*T` と `Opt[T]` では空文字や `"null"` は nil ではなく T として変換する。範囲外の固定長整数と float32 は D-027 D1（`less_than_equal` / `greater_than_equal` に型の上限・下限を ctx で渡す。NaN / Inf は float32 でも受理）。
  - `(*Type).SetFromStrings(dst reflect.Value, ss []string) []ErrorDetail`: 繰り返しパラメータ。スライス / 配列は要素ごとに変換し、全エラーを `Loc{index}` 付きで返す。固定長配列は不足を `missing`、超過を `too_long`（`Tuple`）で返す。スカラー型に複数値が来たら**最後の値**（Starlette の `QueryParams.get`。ヘッダは先頭の値なので呼び出し側が `ss[:1]` を渡す）。値が無い場合の既定値や必須判定は呼び出し側の責任。
  - **`NaiveLocation`**（`*time.Location`）/ `IsNaive(t)`: タイムゾーンなしの datetime（Python の `tzinfo=None`）を表す番兵。lax 変換はタイムゾーンなしの文字列と日付のみの文字列を `NaiveLocation` の `time.Time`（壁時計時刻）にする。`Z` は `time.UTC`、オフセットは固定ゾーン、エポック数値は UTC。`AppendJSON` / `AppendJSONable` は naive にオフセットを付けずに出す（`2024-01-01T00:00:00`）。`Equal` / `Sub` などでは UTC として扱われる。
  - エラーカタログ: `ErrorMessage(typ, ctx)`（pydantic-core のメッセージ展開。`{expected_plural}`、Rust の数値表記）、`NewErrorDetail(typ, input, ctx)`、`ErrorCtxKeys(typ)`（pydantic の ctx キー順）。カタログは pydantic-core の 112 型と Python 層の `ip_*` 9 型。**安定化前**（制約のメッセージは P1-05 で golden 検証済み）。
  - `(*Type).LiteralNeverMatchesString() bool`: 非 string の `enum` タグ（上記 §4.2 の注）。
  - `ValidationError.Error()` は `str(ValidationError)` 形式（"for <title>" なし。ドキュメント URL 行は pydantic-core の型にだけ付く）、`CustomError.Error()` は `PydanticCustomError` のメッセージ展開。
  - 後続タスクで追加する予定の Kind: `Decimal` 相当（lax 変換の関数は内部にあるが Kind が無いので到達できない）。`Date` / `TimeOfDay` は P1-22 で追加した（次の項）。
- **追加の値型（P1-22。`schema/set.go`、`datetime_types.go`、`email.go`、`url_types.go`。実物の pydantic から作った golden `schema/testdata/types_golden.json.gz`（約 2500 件）で検証。ルートの `fastapi` からも同じ名前で使える）**:
  - `Set[T comparable]`（= `map[T]struct{}`。`NewSet` / `Add` / `Has`。`KindSet`）: pydantic の `set[T]`。JSON の配列を読み、要素ごとに検証して重複を落とす（重複はエラーにならない）。配列でない入力は `set_type`。`min_length` / `max_length` は**重複を除いた要素数**に効き、エラーは `too_long` / `too_short`（`field_type: "Set"`。`max_length` 超過は検証をそこで打ち切り、それまでの要素のエラーを捨てて `actual_length: null`。`min_length` は要素にエラーが無いときだけ）。`items_` タグが要素に効く。出力は要素をソートする（数値は値順、文字列はバイト順、それ以外は JSON 文字列順。Python の set の順序は不定なので Go では固定する）。JSON Schema は `{"type":"array","items":…,"uniqueItems":true}`。繰り返しクエリパラメータ（`Set[string]`）にも使える。`Set` そのものを宣言する（`type Tags schema.Set[string]` のような定義型は `Set` と認識されず、ただの `map[string]struct{}` として扱われる）。要素の型は map のキーと同じく値で比較できるもの（文字列・数値・bool・enum・UUID・`Date`・`TimeOfDay`・`Email`・`HTTPURL` / `AnyURL`）に限り、`Set[any]`・`Set[*T]`・`Set[[2]int]`・`Set[struct{…}]` は `Build()` エラー。
  - `Date{Year, Month, Day}`（`KindDate`）: pydantic の `datetime.date`。`"2006-01-02"`、時刻がちょうど 0 の datetime 文字列、1 日ちょうどの Unix タイムスタンプ（int / float。2e10 超はミリ秒）を読む。エラーは `date_parsing` / `date_from_datetime_parsing` / `date_from_datetime_inexact` / `date_type`。出力は `"2006-01-02"`。JSON Schema は `{"type":"string","format":"date"}`。`DateOf(time.Time)` / `(Date).Time(loc)` / `Compare` / `ParseDate`。制約タグ（`gt` / `ge` / `lt` / `le`。pydantic は date の比較を許す）は付けられない（`Build()` エラー）。ゼロ値や 2020-02-30 のような暦にない値を書き出すと**エラー**（レスポンスの検証失敗として 500）で、`TimeOfDay`（24 時、負の値など）も同じ。
  - `TimeOfDay{Hour, Minute, Second, Microsecond, HasOffset, Offset}`（`KindTimeOfDay`）: pydantic の `datetime.time`。`"15:04:05"`（小数は 6 桁まで）に `Z` / `±HH:MM` を付けてよい。数値は 0〜86399 秒で、**タイムゾーンは UTC になる**（pydantic と同じ）。エラーは `time_parsing` / `time_type`。出力は `isoformat()` 相当（小数があれば 6 桁、UTC は `Z`。`model_dump_json` も `jsonable_encoder` も同じ）。JSON Schema は `{"type":"string","format":"time"}`。
  - `Email`（`type Email string`。`KindEmail`）: pydantic の `EmailStr`。email-validator 2.4（pydantic が使うオプション: `check_deliverability=False`、SMTPUTF8 可、引用符つきローカル部・ドメインリテラル・表示名は不可）を標準ライブラリだけで移植した。`Name <addr>` は名前を捨てる。ドメインは UTS 46 の主な互換マッピング（全角 ASCII U+FF01〜FF5E の ASCII 化、U+3002 / U+FF0E / U+FF61 の `.` 化、U+00AD / U+200B / U+2060 / U+FEFF の削除、小文字化）にかける（`HTTPURL` / `AnyURL` のホストも同じ）。RFC 2142 の役割名（postmaster など）のローカル部は小文字化。エラーは `value_error`（メッセージ `value is not a valid email address: <理由>`、`ctx.reason`）、文字列でない入力は `string_type`。JSON Schema は `{"type":"string","format":"email"}`。**再現しないもの**: Unicode NFC 正規化（分解形のローカル部がそのまま残る）、IDNA 2008 の表（`idna` パッケージの文言は、ラベルに使えない文字を含む最も普通の場合だけ再現）、文字名（`unicodedata.name`）は主なものだけ。docs/compat.md に記録する。
  - `HTTPURL` / `AnyURL`（`type HTTPURL string`。`KindWebURL`）: pydantic の `HttpUrl`（http / https のみ、入力が 2083 バイトまで）と `AnyUrl`（任意のスキーム）。値は正規化した文字列（WHATWG URL の規則。pydantic-core の url crate と同じ: ホストの小文字化と Punycode、IPv4 の数値表記、IPv6 の圧縮、既定ポートの削除、パスの `.` / `..`、空パスは `/`、パスとクエリとフラグメントの percent-encode）。エラーの順序は `url_too_long`（入力の長さ）→ `url_parsing`（`ctx.error` は url crate の文言: `relative URL without a base`、`empty host`、`invalid port number`、`invalid IPv4 address`、`invalid IPv6 address`、`invalid international domain name`、`invalid domain character`、`input is empty`）→ `url_scheme`（`URL scheme should be 'http' or 'https'`）。文字列でない入力は `url_type`。JSON Schema は `{"type":"string","format":"uri","minLength":1}`（`HTTPURL` は `maxLength: 2083` も）。`(HTTPURL).URL()` は `*url.URL` を返す。**検証は SSRF 対策ではない**（ループバック・リンクローカル・プライベートアドレス・`localhost`・`http://0x7f.1/` のような IPv4 の省略表記も受理する）。`AnyURL` は pydantic の `AnyUrl` と同じく長さに上限が無い（Punycode は O(N log N) で、30 万字のホストも 1 秒以内）。`url.URL` を使う従来の型（`AnyUrl` の近似）は残る: こちらに `max_length` を付けたときの `too_long`（`field_type: "Value"`）は pydantic の `Annotated[AnyUrl, Field(max_length=N)]` と同じで、`url_too_long` になるのは `HttpUrl` のように URL 型自身が上限を持つとき（`HTTPURL`）である。
- **制約の検証（P1-05）**（pydantic-core の constrained validator と同じ検査順・エラー型・ctx。実物の pydantic から作った golden `schema/testdata/constraint_golden.json.gz`（約 7000 件）で検証）:
  - 検査は `Decoder.Decode` の中（JSON の入力）と `SetFromString` / `SetFromStrings`（path・query・header・cookie・form の文字列）の**両方**で、同じ実装（`schema/constraint*.go` の `constraintPlan`）が行う。変換後の値に対して検査し、エラーの `input` は元の入力（文字列ならその文字列）。
  - 検査順は pydantic-core どおり: int / float / Duration は `multiple_of` → `le` → `lt` → `ge` → `gt`、datetime は `le` → `lt` → `ge` → `gt`、string は `min_length` → `max_length` → `pattern`、bytes は `min_length` → `max_length`。float は `|x − round(x/m)·m| > 1e-9` で `multiple_of` を判定し、NaN はどの比較にも違反する。長さは string が文字数（rune）、`[]byte` がバイト数、slice / map が要素数。
  - **固定長整数と `float32` の範囲は制約の一部**（D-027 D1）。`int8` に `ge:"1"` を付けると、`-200` は `ge: 1` のエラー、`200` は `le: 127` のエラーになる（`Annotated[int, Field(ge=-128, le=127), Field(ge=1)]` と同じ。型の範囲とタグの境界は厳しい方を使う）。
  - slice / map の長さ: `max_length` を超えたら**要素のエラーを捨てて `too_long` だけ**を返す（pydantic は要素を数えながら検証し、超えた時点で打ち切る）。`min_length` は要素のエラーが無いときだけ検査する。map の `too_long` は `actual_length: null`（文言は "not more"）。
  - `pattern` は `regexp` で**探索**する（位置は固定しない）。`\d \w \s` は Unicode クラスに読み替える（D-027 D4）。正規表現は `schema/constraint.go` のキャッシュに 1 回だけコンパイルする。
  - datetime の境界タグは Unix 秒（2e10 より大きければミリ秒）、Duration の境界タグは秒で、ctx は pydantic と同じ文字列（`2020-01-01T00:00:00Z`、`1 day and 1 hour`）。naive な datetime は UTC として比較する。**Duration の制約違反の `input` は秒の数値**（pydantic は timedelta オブジェクトを載せ、FastAPI の JSON では `total_seconds()` の float になる。入力が文字列でも数値でも同じ）。Go の `time.Duration` の範囲を超える入力のエラー（D-027 D1）は従来どおり元の入力を載せる。
  - **既定値は検査しない**（pydantic の `validate_default=False`）。`default` タグの値は型変換だけして、制約タグと `Validate` フックは通さない。
  - URL の `max_length` は pydantic と同じく `too_long`（`field_type: "Value"`）で、長さは正規化した URL の文字数。`net/url` は正規化しないので、空パスの `/` の補完と既定ポートの削除だけを行う近似（punycode 化はしない）。
  - 定義の誤り（整数フィールドへの小数の境界、変換できない datetime / Duration の境界、コンパイルできない pattern）は**`Compile` / `CompileField` が `*CompileError`（メンバー名付き。複数あればまとめて）で返す**（fail fast。検査用のプランは制約を適用したノードに持たせる）。整数の `multiple_of` が 0 以下などはタグの解析が先に拒否する。整数の境界は int64 / uint64 を超えてもよい（pydantic の int は無限精度。型の範囲の方が厳しければそちらが使われる。ctx は int64、uint64、さらに大きければ `*big.Int`）。
  - 公開 API（**安定化前**）: `(*Type).ValidateValue(v reflect.Value, input any, loc Loc) []ErrorDetail`（変換済みの Go 値 1 つに、そのノードの制約タグと `Validate` フックを適用する。`*T` / `Opt[T]` は look through し、nil / 未設定は通す。制約タグはそのノードだけ。**`Validate` は slice / 配列の要素へ降りて `Loc{..., i}` で呼ぶ**が、struct のメンバーと map の値には降りない）、`(*Type).ValidateHook(...)`（フックだけ。要素 → 自身の順で、要素にエラーがあれば自身の `Validate` は呼ばない。`input` が `[]string` / `[]any` なら要素のエラーの input は `input[i]`。`SetFromStrings` は要素の制約を検査するが `Validate` は呼ばないので、繰り返しパラメータは `SetFromStrings` の後に `ValidateHook` を呼ぶ。制約は二重に検査しない）、`(*Type).SetFromStringUnchecked(dst, s)`（制約を検査しない変換。既定値用）。`SetFromString` は制約を検査するようになった。
  - 拡張パッケージ向けの補助 API（P11-12。`schema/access.go`・`schema/check.go`。**不安定**。grpc.md §9.15）: `Opt` の読み書き（`OptStateOf`・`OptInner`・`OptSetValue`・`OptSetNull`・`OptClear`・`OptMarkDefault`。`OptState` は未設定 / null / 値 / 既定値）、`UnionN` の読み書き（`UnionHeld`・`UnionSet`。メンバーは 0 始まり）、`(*Type).CheckValue(v, input, loc)`（そのノードの制約タグ・`enum` タグ（`literal_error`）・Enum の所属（`enum`）だけを検査する。再帰も `Validate` も無し。エラーは `Decoder` と同じ type・msg・ctx）、`(*Type).CallHook(v, input, loc)`（その型自身の `Validate` だけ。要素には降りない）、`(*Decoder).FieldDefault(f)`（struct のメンバーの変換済みの既定値を格納する関数。`Opt` は「既定値」の状態になる）。ルートの `fastapi` には再公開しない（`schema` は公開サブパッケージ）。
- **モデルのフック（P1-06）**:
  - `Validate() error`（`Validator`）は `model_validator(mode="after")` / `AfterValidator` 相当。値レシーバでもポインタレシーバでもよい。**値とその内側にエラーが 1 つも無いときだけ**、制約の検査の後に 1 回呼ぶ。既定値には呼ばない。
  - 戻り値の写像: 通常の `error` は `value_error`（`Value error, <msg>`、`ctx.error` はそのエラー値。FastAPI の JSON では `{}`）、`*CustomError` は独自の type / msg / ctx（`PydanticCustomError`）、`*ValidationError` は内側のエラーをそのまま（loc は値の loc の下）。`errors.Join`（と複数 `%w` の `fmt.Errorf`）は各エラーを順に別のエラーにする。`%w` で包んだエラーは中身として扱う。エラーの `loc` は**値自身のパス**（モデルなら `("body",)` や `("body", "items", 0)`。フィールドの loc ではない）、`input` は値の入力。
  - `Validate` の panic は握りつぶさない（pydantic も `ValueError` / `AssertionError` 以外の例外は伝播させる）。ServerError 層が 500 にする。
  - `json.Unmarshaler` / `encoding.TextUnmarshaler` は P1-04 から尊重する（エラーは `value_error`、`Validate` はその後に成功時だけ）。`json.Marshaler` / `encoding.TextMarshaler` は P1-08 のシリアライザが尊重する。
  - **JSON Schema のフック**（P1-07 で接続済み）: `JSONSchemaer`（`JSONSchema(mode Mode) map[string]any`: 型のスキーマを丸ごと置き換える。`__get_pydantic_json_schema__` / `WithJsonSchema` 相当。struct と Enum では `$defs` の本体になる）、`JSONSchemaExtender`（`JSONSchemaExtra(mode Mode) map[string]any`: 生成したスキーマにキーワードを足す。`json_schema_extra` 相当で、既存のキーは置き換え、新しいキーは追加する。`JSONSchemaer` も実装していればその結果に足す）。キー順は pydantic の `GenerateJsonSchema.sort()` と同じく、最後に全オブジェクトのキーをアルファベット順に並べる（`properties` と `default` の直下だけ順序を保つ）ので、返す `map` のキー順は意味を持たない。**順序が要る値（`properties`、`default`）は `*schema.Object`（`schema.NewObject(schema.Member{...})`。`internal/jsonx.Object` の別名）で返す**。`map[string]any` の値は（ネストしていても）キーをソートして取り込む。ゼロ値に対して呼ぶので、フィールドに依存してはいけない。`settings.Secret` は `JSONSchemaExtra` で `{"format": "password", "writeOnly": true}` を返す。
- **シリアライザ（P1-08）**:
  - 関数: `AppendJSON` / `DumpJSON`（pydantic の `dump_json`）、`AppendJSONable` / `DumpJSONable` / `JSONable`（`jsonable_encoder` + `JSONResponse` の `json.dumps`）。`Encoder[T]`（`NewEncoder[T]()`、`Append` / `Dump`）は型を 1 回コンパイルして繰り返し使う入口。
  - オプション: `ByAlias(bool)`（既定 true。false は Go 名の snake_case）、`ExcludeUnset(bool)` / `ExcludeDefaults(bool)` / `ExcludeNone(bool)`（R-5。§14）、`PythonFloats()`、`DumpSettings`（`NewDumpSettings(opts...)`。include / exclude を事前コンパイルし、単独で渡すとオプション処理が alloc なし）。`Include` / `Exclude` はドット区切りの出力名（リスト要素は添字か `*` / `__all__`）。エラーは `*SerializationError{Loc, Err}`。
  - **3 つの経路の使い分け**（FastAPI `serialize_response`）:

    | 条件 | 呼ぶ関数 | float 書式 |
    |---|---|---|
    | response_model あり、response_class 未指定（fast path） | `AppendJSON` | pydantic-core（`0.00001`、`1e-6`、NaN / Inf は `null`） |
    | response_model なし（`jsonable_encoder`） | `AppendJSONable` | Python repr（`1e-05`、NaN / Inf はエラー） |
    | response_model あり + 明示的な response_class（`field.serialize` → `json.dumps`） | `AppendJSON(..., PythonFloats())` | Python repr |

    時刻と Duration は struct の内側では pydantic の形式（`Z`、ISO 8601 の期間）、`jsonable` 経路の struct の外側では `isoformat()`（`+00:00`）と秒の float。
  - `TypeAdapter[T].DumpJSON`（stub）と `Encoder[T]` の関係: `Encoder[T]` が正。`TypeAdapter.DumpJSON` は P1-04 で `Encoder[T]` に接続する（`TypeAdapter` に `*Encoder[T]` を持たせる）。
  - 規則の詳細（nil スライスは `[]`、マップのキー順、`exclude_unset` は `Opt[T]` のみ、など）は `AppendJSON` / `AppendJSONable` の godoc と `docs/compat.md`。
- `fastapi.JSONableEncoder` は `schema.JSONable` を呼ぶ（戻り値はキー順を持たない `map[string]any` など。バイト順が要る場合は `schema.AppendJSONable`）。
- `ErrorDetail.Ctx` は `map[string]any` にした。ctx のキー順は JSON の意味に影響しないので map のままにした（P1-03 の決定）。pydantic と同じキー順が必要なエンコーダは `schema.ErrorCtxKeys(type)` を使う。

### 2.3 `security`

| 型 | 供給する型 | FastAPI |
|---|---|---|
| `OAuth2[T ~string]` | `T`（`Authorization` ヘッダ全体） | `OAuth2`（`Flows *OAuth2Flows`） |
| `OAuth2PasswordBearer[T ~string]` | `T`（`Bearer ` を除いたトークン） | `OAuth2PasswordBearer` |
| `OAuth2AuthorizationCodeBearer[T ~string]` | `T`（同上） | `OAuth2AuthorizationCodeBearer` |
| `APIKeyHeader[T ~string]` / `APIKeyQuery[T]` / `APIKeyCookie[T]` | `T` | `APIKeyHeader` / `APIKeyQuery` / `APIKeyCookie` |
| `OpenIDConnect[T ~string]` | `T`（`Authorization` ヘッダ全体） | `OpenIdConnect`（scheme 名の既定は `"OpenIdConnect"` のまま） |
| `HTTPBasic` | `*HTTPBasicCredentials` | `HTTPBasic` |
| `HTTPBearer[T HTTPCredentialsType]` | `*T`（既定は `*HTTPAuthorizationCredentials`。Q-12 案 A、D-073） | `HTTPBearer` |
| `HTTPDigest[T HTTPCredentialsType]` | `*T`（同上） | `HTTPDigest` |
| `OAuth2PasswordRequestForm` / `OAuth2PasswordRequestFormStrict` | struct 依存（`depends:""` で使う。`Scopes()` メソッドが `scope` を空白で分けた `[]string`） | 同名（`form.scopes`） |
| `OAuth2Scope`、`OAuth2Flows` / `OAuth2Flow`、`GetAuthorizationSchemeParam` | — | `scopes=` の要素、`OAuthFlows` と各フロー、`get_authorization_scheme_param` |

- すべて struct リテラルで構成する（`security.OAuth2PasswordBearer[Token]{TokenURL: "token"}`）。
- `auto_error=False` は `DisableAutoError: true`（`http.Transport.DisableKeepAlives` と同じ流儀の否定形。既定値 true を Go のゼロ値で表すため）。このとき資格情報がなければゼロ値（文字列型）または nil（ポインタ型）を供給する。
- OAuth2 の scopes は OpenAPI の出力順を保つため `[]OAuth2Scope` にした（map ではない）。
- 文字列を返すスキームは利用者が型名を選ぶ（`[T ~string]`）。同じアプリで複数のスキームを併用でき、型キーが衝突しない。
- **基盤（P6-01）**: `security.Base`（`SecuritySchemeName()` と `OpenAPISecurityScheme()`。FastAPI の `SecurityBase` の `scheme_name` / `model`）は、資格情報の型に依存しないスキームの共通部分。スキーム名の既定は FastAPI のクラス名（`HTTPBearer`、`APIKeyHeader` など）。`SecuritySchemeObject`（`fastapi.SecuritySchemeObject`）は `openapi.SecurityScheme` の別名で、スキームは `*openapi.HTTPBearer`、`*openapi.APIKey` などを返す（キー順は FastAPI のモデルどおり）。
- **`auto_error` の失敗**は `*fastapi.HTTPException`: 401、`{"detail":"Not authenticated"}`、`WWW-Authenticate`（HTTPBearer は `Bearer`、APIKey 系は `APIKey`）。`make_not_authenticated_error` をサブクラスで差し替える代わりに、各スキームの `NotAuthenticatedError func() *fastapi.HTTPException` フィールドで差し替える（how-to「古い 403 の認証エラー」は `NotAuthenticatedError: func() *fastapi.HTTPException { return fastapi.NewHTTPException(403, "Not authenticated") }`）。既定のエラーは `MakeNotAuthenticatedError()` が毎回新しく作る。
- **`components.securitySchemes` のキーの衝突（P6-05。FastAPI にない検査）**: 同じ `SchemeName` に**内容の異なる** Scheme Object が付くと、FastAPI は最後のものだけを黙って文書化し、先のスキームを使うルートの文書が間違う。Go では OpenAPI の生成（`Build` が `openapi_url` ありで行う）がエラーにする（「give each scheme its own SchemeName」）。内容が同じなら同じスキームとして 1 つにまとめる（FastAPI と同じ）。型パラメータ違いの `HTTPBearer[A]{}` と `HTTPBearer[B]{}` は既定の名前がどちらも `HTTPBearer` で内容も同じなので衝突しないが、`BearerFormat` などが違えば `SchemeName` を付ける。
- **`DisableAutoError` の落とし穴**: FastAPI の `None` は、文字列型のスキーム（`APIKeyHeader[T]` など）ではゼロ値 `""` になる（`APIKeyHeader` の既定の型をポインタにすると API が変わるので採らない）。`""` は「未認証」を表すので、`in.Key == Key(cfg.APIKey)` と書くと、`cfg.APIKey` が空のときにヘッダのないリクエストが認証済みになる。`in.Key != "" && subtle.ConstantTimeCompare([]byte(in.Key), []byte(cfg.APIKey)) == 1` のように空でないことを先に確かめる（`security.ExampleAPIKeyHeader_optional`）。`subtle.ConstantTimeCompare` は空同士でも 1 を返すので、空チェックは必須で、`cfg.APIKey` が空（未設定）のまま起動しないよう起動時にも検出する。ヘッダ値は latin-1 でデコードされるので、UTF-8 の非 ASCII のキーは設定値と一致しない（FastAPI と同じ。fail closed）。`Name` が空の `APIKeyHeader` はキーを見つけられず、常に未認証（fail closed）。
- `NotAuthenticatedError` が nil、または nil を返したときは、既定の 401（`WWW-Authenticate` 付き）に落とす（`*HTTPException` の nil を `error` に入れると nil にならないため）。
- **ヘッダの文字コード**: `Headers()` は全バイトを latin-1 でデコードする（Starlette と同じ）。`Authorization: Bearer tok\xa0` の `\xa0` は U+00A0 になり、`GetAuthorizationSchemeParam` が削る。UTF-8 の `Bearer é` の credentials は `"Ã©"`（FastAPI と同じ mojibake）。
- **スコープは宣言であって強制ではない**: `security:"scope"`（`Security[T]("scope")`）は OpenAPI のスコープと `SecurityScopes` の注入値になるだけで、スコープの検査はしない。検査は `SecurityScopes` を受け取る依存（利用者のコード）の責務で、FastAPI と同じ。`SecurityScopes` を受けて必要なスコープをトークンの許可と比べ、足りなければ 401 を返す最小例が `security.Example_scopes`（`core/di.SecurityScopes` の godoc にもある）:

  ```go
  func currentUser(ctx context.Context, in struct {
  	Creds  *security.HTTPAuthorizationCredentials `security:""`
  	Scopes fastapi.SecurityScopes
  }) (User, error) {
  	granted := scopesOf(in.Creds)
  	for _, s := range in.Scopes.Scopes {
  		if !slices.Contains(granted, s) {
  			e := fastapi.NewHTTPException(401, "Not enough permissions")
  			e.Headers = map[string]string{"WWW-Authenticate": `Bearer scope="` + in.Scopes.ScopeStr() + `"`}
  			return User{}, e
  		}
  	}
  	return userOf(in.Creds), nil
  }
  ```

  スコープを受ける依存がなければ、ルートは「スコープが要る」と文書化されるが、有効な資格情報ならすべて通る。`SecurityScopes` に入るのは**その依存を要求した側**のスコープ（`security:"items read"` を付けた使用箇所のスコープ）で、依存が持つ `Creds` フィールドのタグは子のスキームのスコープ。
- **設定の検査（`security.Validate`）**: `Name` が空の `APIKeyHeader` / `APIKeyQuery` / `APIKeyCookie`、`TokenURL` が空の `OAuth2PasswordBearer`、`AuthorizationURL` / `TokenURL` が空の `OAuth2AuthorizationCodeBearer`、URL が空の `OpenIDConnect` は、FastAPI ではコンストラクタの必須引数なので書けないが、Go の struct リテラルでは黙って受理される。各スキームの `Validate() error`（任意のインタフェース `security.Validator`）と公開ヘルパ `security.Validate(scheme any) error` で検出する。`OAuth2Flow` は FastAPI の 4 つのフロークラス（`OAuthFlowImplicit` ほか）を 1 つにまとめたものなので、**フローに属さない URL（`Implicit` の `TokenURL`、`Password` / `ClientCredentials` の `AuthorizationURL`）と、必須の URL の欠落、名前のないスコープを `OAuth2Flows.Validate` が拒否する**（OpenAPI の出力では黙って捨てられるため）。`HTTPBasic` は `Realm` の制御文字を拒否する。**`fastapi.ProvideSecurity` が `Validate() error` を持つスキームを自動で検査し（P6-05。`core` が `security` を import しないよう、メソッドの有無で判定する）、設定の誤りは `Build` のエラーになる**（メッセージはスキームの型と問題をすべて挙げる）。`security.Validate` は、登録前に設定を早く検査したいとき、登録しないスキームを検査したいときに使う。
- **秘密の伏せ字**: `HTTPBasicCredentials`（`Password`）、`HTTPCredentials` とそれを埋め込む型（`HTTPAuthorizationCredentials`、`HTTPBearer[T]` / `HTTPDigest[T]` の `T`。`Credentials`）、`OAuth2PasswordRequestForm` / `Strict`（`Password`・`ClientSecret`）は `slog.LogValuer` と `fmt.Formatter` / `String` / `GoString` を実装し、`%v`・`%+v`・`%#v`・slog で `[REDACTED]` を出す（空の秘密は空のまま）。JSON のエンコード/デコードとフィールドのアクセスは変えない。slog の JSON ハンドラはスライス・map・struct の中身を `encoding/json` で出すので伏せ字にならない（資格情報の値そのものをログに渡す）。
- **APIKey 系（P6-02）**: `APIKeyQuery[T]`（クエリ。同じキーが複数あれば**最後**の値。Starlette の `query_params.get`）、`APIKeyCookie[T]`（Cookie。`request.cookies` と同じ解析で、`Cookie` が複数あれば最後）、`APIKeyHeader[T]`。空文字は欠損。失敗は 401 と `WWW-Authenticate: APIKey`。`Name` が空のスキームは常に未認証。キーの比較は `crypto/subtle.ConstantTimeCompare`（godoc に書いた）。
- **HTTPBasic（P6-03）**: `scheme.lower() == "basic"` でなければ（またはヘッダがなければ）`auto_error` に従う。資格情報の復号は Python の `b64decode(param).decode("ascii")` と同じ（`security/http.go` の `pyB64Decode`。`binascii.a2b_base64` の非 strict モードで、アルファベット外の文字（空白・改行を含む）を捨て、完結したグループの後ろの `=` を無視し、完結させる `=` で終わり、グループの途中で終わると失敗）。**復号に失敗する値・ASCII でない値・`:` のない値は `DisableAutoError` でも 401**（FastAPI は復号の失敗を `auto_error` と無関係に送出する）。`:` は最初の 1 つでユーザー名を区切る（パスワードは `:` を含んでよい）。UTF-8 や latin-1 のユーザー名・パスワードは FastAPI と同じく 401。`Realm` があれば `WWW-Authenticate: Basic realm="..."`（`"` と `\` はエスケープする。FastAPI はそのまま出力して壊れたヘッダになる）。scheme の比較は ASCII 英字だけを小文字にして行う（Python の `lower()` と同じで、`strings.EqualFold` の Unicode 畳み込みは使わない）。
- **HTTPBearer / HTTPDigest の資格情報は型パラメータ（P6-07、Q-12 案 A、D-073）**: 依存は型で識別するので、`HTTPBearer` と `HTTPDigest` が同じ `*HTTPAuthorizationCredentials` を返すと、同じ App に併用できず、スキーム名違いの bearer も 2 つ置けない（`Build` が「provided more than once」で拒否する）。そこで `HTTPBearer[T]`・`HTTPDigest[T]` が `*T` を供給する。`T` は `security.HTTPCredentials`（`Scheme`・`Credentials` の 2 つの string フィールド）**だけを埋め込んだ struct**（制約は `security.HTTPCredentialsType` = `~struct{ HTTPCredentials }`）。Go には型引数の既定がないので、既製の `security.HTTPAuthorizationCredentials`（`struct{ HTTPCredentials }`。FastAPI の同名のモデル）を 1 つ目に使う。型引数の既定がないので、型エイリアス `security.DefaultHTTPBearer` / `security.DefaultHTTPDigest`（`HTTPBearer[HTTPAuthorizationCredentials]` / `HTTPDigest[HTTPAuthorizationCredentials]`）を主たる書き方にする。この 2 つは同じ `*HTTPAuthorizationCredentials` を供給するので同じ App には 1 つだけ置ける（併用するなら一方を自分の型にする）:

  ```go
  type AdminToken struct{ security.HTTPCredentials }

  fastapi.ProvideSecurity(app, security.DefaultHTTPBearer{}) // security.HTTPBearer[security.HTTPAuthorizationCredentials]{} と同じ
  fastapi.ProvideSecurity(app, security.HTTPBearer[AdminToken]{SchemeName: "Admin"})
  fastapi.ProvideSecurity(app, security.HTTPDigest[DigestCreds]{}) // type DigestCreds struct{ security.HTTPCredentials }
  ```

  制約を `~struct{ Scheme, Credentials string }`（D-073 の当初案）にしなかった理由: (1) 型の同一性にはタグも含まれるので、`json:"scheme"` を付けた型と付けない型を同時に満たせない。(2) `T` がメソッドを持てず、利用者が定義する型で**秘密の伏せ字**（`LogValue`・`Format`・`String`・`GoString`）が働かない。`HTTPCredentials` を埋め込めば、伏せ字と JSON（`{"scheme":..,"credentials":..}`）がそのまま昇格する。代償は、既製の型のリテラルが `HTTPAuthorizationCredentials{HTTPCredentials: HTTPCredentials{Scheme: ..., Credentials: ...}}` になること（コンストラクタ `security.NewHTTPAuthorizationCredentials(scheme, credentials)` を用意した。フィールドの読み出しは `creds.Credentials` のまま）。`%#v` は `HTTPCredentials` を埋め込んだ型の名前を出せず `security.HTTPCredentials{...}` と表示する（仕様。`%v`・`%+v`・slog は影響しない）。同じ `T` を 2 つのスキームに使うと「provided more than once」の Build エラーになり、`ProvideSecurity` が「別の型を使う。`HTTPBearer`・`HTTPDigest` なら `security.HTTPCredentials` を埋め込んだ型」のヒントを添える。`HTTPDigestCredentials`（案 B）は削除した。`security.Validate` は `T` に関係なく通る（設定する項目がない）。

- **OAuth2 系（P6-04）**: `OAuth2PasswordBearer` / `OAuth2AuthorizationCodeBearer` は `authorization` が空か scheme が `bearer` でなければ未認証で、**`Authorization: Bearer`（トークンなし）はエラーではなく空のトークン**を渡す（FastAPI のまま。godoc に、依存側で空を無効として扱う旨を書いた）。`OAuth2` と `OpenIDConnect` はヘッダ全体（scheme 付き）を渡し、何も検査しない。`WWW-Authenticate` はすべて `Bearer`。フローは `OAuth2Flows`（`Implicit` / `Password` / `ClientCredentials` / `AuthorizationCode` の `*OAuth2Flow`）で、`OAuth2PasswordBearer` などの `TokenURL` / `RefreshURL` / `Scopes` を `openapi.OAuthFlows` に写像する（`scopes` は常に出力、`refreshUrl` は空なら省略）。
- **`OAuth2PasswordRequestForm`（P6-04）**: FastAPI と同じく**クラス依存**（`depends:""` の struct 依存で、`form:"..."` フィールドを持つ）。form model（`form:""`）にしないのは、OpenAPI の requestBody が FastAPI と同じ `Body_<operationId>`（`grant_type` の `pattern`、`password` の `format: password` ほか）になり、422 の `loc` が `["body", "username"]` になるため（golden で一致を確認）。`grant_type` は省略可で、あれば `^password$` に一致（`password\n` は不一致）、`Strict` は必須で `password` / `client_secret` に `format: password` がない。`Scopes()` は `scope.split()` で、U+00A0・U+3000・U+001C〜U+001F も区切り。
- `GetAuthorizationSchemeParam` は `get_authorization_scheme_param` と同じ（最初の空白で分け、後半を Python の `str.strip` で削る。U+001C〜U+001F も空白）。Authorization の値は `fastapi.HTTPConnection` の `Headers().Get`（最初の値）から取る。

### 2.4 `fastapitest`

`Client`、`New(t, h, opts...)`、`Option`（`WithLifespan` / `NoLifespan` / `BaseURL` / `RaiseServerExceptions` / `RootPath` / `ClientAddr` / `WebSocketTimeout`）、`(*Client).Get / Post / Put / Patch / Delete / Head / Options / Request / Stream / WebSocketConnect / WithT / Cookies / Transport / HTTPClient / Close`、`RequestOption`（`Query` / `JSON` / `Form` / `File` / `Body` / `Context` / `WebSocketSubprotocols`）、`SharedOption`（`Header` / `Cookie` / `BasicAuth` / `FollowRedirects`。`New` に渡すとクライアントの既定値、リクエストに渡すとそのリクエストだけに効く）、`Response`、`StreamResponse`、`WebSocketSession`・`WebSocketDenialError`・`WebSocketCloseError`・`MessageType`、`Lifespan`。

- 任意の `http.Handler` を受ける。`Build() error` を持てば `New` が呼び、失敗したらテストを落とす。`Startup` / `Shutdown`（`Lifespan`）を持てば、**`New` が `Startup` を実行し、`t.Cleanup`（`Close`）が `Shutdown` を実行する**（Starlette の `with TestClient(app)`）。Starlette では `with` を使わなければ lifespan が動かないが、Go では `t.Cleanup` があって後始末を忘れないので既定で動かす。動かしたくないときは `NoLifespan()`（`WithLifespan()` は既定値を明示するだけ）。同じ App の複数のクライアントは lifespan を共有する（`App.Startup` は 2 回続けて呼べないため。最初の `New` が起動し、最後の `Close` が停止する）。
- **in-process の `http.RoundTripper`**（`Client.Transport()`）がハンドラをゴルーチンで呼ぶ。ネットワークは使わない。ハンドラが見るのは net/http サーバと同じ形のリクエスト（`RequestURI`、`Host`、`RemoteAddr`、本文、キャンセルされる ctx）。応答は pipe で流す。ヘッダが確定した時点（最初の `Write` / `Flush`、またはハンドラの復帰）で `RoundTrip` が戻り、本文は逐次読める。読み手が遅ければハンドラの `Write` は待たされる（背圧）。`Stream` は本文を読む前に戻り、`Close` が未読なら ctx をキャンセルしてハンドラの終了を待つ。
- 既定値は Starlette / httpx に合わせる。`base_url` は `http://testserver`、クライアントは `testclient:50000`、ヘッダは `User-Agent: testclient`・`Accept: */*`・`Accept-Encoding: gzip, deflate`（応答は gzip / deflate を復号する）・`Connection: keep-alive`。Cookie は jar に保持する（下記）。リダイレクトは既定で追従し（最大 20、`FollowRedirects(false)` で無効）、メソッドと本文の扱いは httpx と同じ（303 / 302 は GET、301 は POST のみ GET、307 / 308 は維持。メソッドが変わると本文と `Content-Length` は落とすが `Content-Type` は残す。別オリジンへは `Authorization` を送らない。ただし同じホストの http から https へのアップグレードでは送る）。
- Starlette と同じく、未処理のエラー（panic、例外ハンドラのないエラー、Background タスクの失敗）は既定でテストを落とす（`RaiseServerExceptions(false)` で 500 を受け取り、`Response.ServerErrors` で見る）。サーバエラー層は `internal/srverr` の `Reporter` を通じて報告するので、テストクライアントはそれを集めて `t.Fatalf` にする（スタック付き）。
- **1 リクエストごとに** 本文を読み切り、ハンドラの復帰を待ち、`App.WaitBackground(ctx)` で BackgroundTasks の完了を待ってから戻る（D-043。Starlette の TestClient がアプリのタスクの完了を待つのと同じ）。
- `templating.DebugReceiver` を実装し、`Response.TemplateName` / `Template` / `Context` で TemplateResponse の中身を見られる（Starlette の `response.template` / `response.context`）。
- 失敗は `t` 経由で報告するので、戻り値のエラー検査は不要（`c.Get("/").AssertStatus(200).AssertJSON(...)`）。`t.Fatalf` を使うので、**そのテストを実行しているゴルーチンから呼ぶこと**。親テストで作ったクライアントをサブテストで使うときは `(*Client).WithT(t)`（jar・transport・lifespan を共有し、失敗の報告先 `t` だけを差し替えたビュー）を使う。これを忘れると、サブテストのゴルーチンから親の `t.Fatalf` が呼ばれてテストランナーが壊れる。
  ```go
  c := fastapitest.New(t, app)
  for _, tc := range cases {
  	t.Run(tc.name, func(t *testing.T) {
  		t.Parallel()
  		c := c.WithT(t) // 失敗はこのサブテストだけを落とす
  		c.Get(tc.path).AssertStatus(tc.status)
  	})
  }
  ```
- **`Host` ヘッダ**: `Header("Host", x)` は net/http の `http.Request.Host` になり（ヘッダのマップには入らない）、ハンドラの Host（Host ルーティング、TrustedHost）はそれを見る。Starlette の `headers={"host": ...}` と同じ。リダイレクトで別オリジンへ行くときは新しい URL の Host に戻る。
- **Cookie jar は自前**（`net/http/cookiejar` ではない）。Python の `http.cookiejar`（httpx が使う）と同じく、Starlette の `set_cookie` が出す引用符付きの値（`k="a\073b"`）を**そのまま保持して再送**する（net/http の jar は値にバックスラッシュがあると捨てる）。Domain 属性の規則も `http.cookiejar` の Netscape cookie と同じ（ドットのないホストは `<host>.local` として扱い、`Domain=testserver.local` を受理する）。`New` に渡した `Cookie` は domain なしで、どのホストにも送る（httpx の `Cookies.set(name, value)`）。`Client.Cookies()` は保持している全部を返す。
- **`Query`** は httpx の `params=` と同じく、パスのクエリ文字列を**置き換える**（`Get("/p?a=1", Query("a", "2"))` は `a=2`）。足したいときはパスに書く。
- `Close` 済みのクライアントへのリクエストは `t.Fatalf`（`Transport` は error）で、exchange を残さない。
- **WebSocket セッション（P9-06）**: `c.WebSocketConnect(path, opts...)` は Starlette の `websocket_connect` と `with` ブロック（`*WebSocketSession` を返し、`t.Cleanup` が `Close()` する）。**ネットワークは使わない**: `net.Pipe` を作り、ハンドシェイクのリクエストを通常のリクエストと同じ goroutine でハンドラに渡す。ハンドラには `Hijack` できる `ResponseWriter` を渡し、`wsproto.Upgrade` が書く 101 をクライアント側（`wsproto.RoleClient`。マスクされたフレーム、本物の close ハンドシェイク）が読む。リクエストは GET に `Connection: Upgrade`・`Upgrade: websocket`・`Sec-WebSocket-Version: 13`・`Sec-WebSocket-Key`（有効な鍵）を足したもの（Starlette の `headers.setdefault` と同じく、同名の `Header` があればそれが勝つ）で、Cookie jar と `Header`・`Cookie` の既定値は通常のリクエストと同じ。ハンドラが見る scheme は `ws`（ベース URL が https なら `wss`）。`ws://`・`wss://` の絶対 URL も渡せる。
  - **送受信**: `SendText` / `SendBytes` / `SendJSON` / `SendJSONBinary`（Starlette の `send_json(mode=)`。JSON はコンパクトで HTML エスケープなし）、`ReceiveText` / `ReceiveBytes` / `ReceiveJSON(&v)` / `ReceiveJSONBinary(&v)`、低レベルの `Receive() (MessageType, []byte, error)` と `ReceiveClose() *WebSocketCloseError`。サーバが close したあとの受信メソッドはテストを落とし（Starlette は `WebSocketDisconnect` を送出）、`Receive` と `ReceiveClose` は `*WebSocketCloseError{Code, Reason}` を返す（close フレームが無ければ 1005、ハンドラが close せずに戻ったときは 1006。何度呼んでも同じ）。型違い（`ReceiveText` で binary を受けるなど）と JSON のデコード失敗もテストを落とす。`Subprotocol()`（`accepted_subprotocol`）と `Header()`（101 のヘッダ。`extra_headers`）。
  - **ハンドシェイクの拒否**: 受理されないとき、`WebSocketConnect` はテストを落とし（Starlette は `WebSocketDisconnect` / `WebSocketDenialResponse` を `__enter__` で送出）、`TryWebSocketConnect(path, opts...) (*WebSocketSession, error)` は `*WebSocketDenialError` を返す（`errors.As`）。`Denial.Response` は HTTP の応答（denial response の status・ヘッダ・本文）。アプリが accept 前に `Close` した場合は `Closed=true` で、**`Code` と `Reason` がアプリの指定のまま入る**（実サーバは 403 にして捨てるが、サーバ設定の `Refused` フック（`internal/wsconfig`）で in-memory クライアントだけが受け取る。Starlette の `WebSocketDisconnect(code, reason)` と同じ）。どの WebSocket ルートにも一致しない path は code 1000 の close。検証エラーは 1008 と JSON の reason。
  - **終了**: `Close()`（code 1000）/ `CloseWith(code, reason)` は close フレームを送り、サーバの応答を待ち、**ハンドラが戻ってバックグラウンドタスクが終わるまで待つ**（Starlette の `fut.result`）。ハンドラの panic・error は `RaiseServerExceptions(true)`（既定）ならテストを落とす。二度目以降は何もしない。`Client.Close` は開いているセッションを切って（パイプを閉じ、リクエストの ctx を取り消し）ハンドラの終了を待つ。セッションのハンドラの ctx は `t.Context()` から切り離してある（テスト本体が終わった時点では切断にしない）。`Context(ctx)` を渡せばそれが使われる。
  - **タイムアウト**: 1 回の操作（受信、送信、close の応答、ハンドラの終了）は既定 30 秒で、超えるとテストを落とす（Starlette は永久に待つ）。`WebSocketTimeout(d)`。
  - **制約**: パイプは同期（バッファなし）で、サーバ側のリーダは先読みを 1 メッセージ程度しか持たない（`MaxQueue` の既定）ので、読まないハンドラへ何通も送ると `SendText` はハンドラが読むまで待つ（タイムアウトまで）。クライアント側の受信キューは 1024 通。リダイレクトは追わない。Starlette の純 ASGI ミドルウェア（`scope["type"]` を見るもの）に相当するものは無い。

### 2.5 `uvicorn`

`Config`、`Run(h, cfg) error`、`Main(h)`、`ParseFlags(args) (Config, error)`、`Server`、`NewServer`、`(*Server).Serve(ctx)`・`Started()`・`WaitStarted(ctx)`・`Addr()`・`ForceExit()`、`ShuttingDown(ctx)`、`Lifespan`、`HTTP2Requirer`、`ExitError`。

- `uvicorn` は `fastapi` を import しない。`Lifespan` は構造的なインタフェースで、`*fastapi.App` が満たす。
- `Config` は「各フィールドのゼロ値 = uvicorn の既定値」とする。uvicorn で既定が true のブール値は、CLI のフラグ名に合わせた否定形（`NoAccessLog`、`NoProxyHeaders`、`NoServerHeader`、`NoDateHeader`、`NoWSPerMessageDeflate`）にする（§11 C-11）。`DefaultConfig()` は既定値を明示した `Config`、`(Config).Validate() error` は uvicorn の `Config.__init__` / click と同じ条件・文言（`*ConfigError`）で検証する。
- 全項目（P8-01 で確定。`docs/reference/uvicorn.md` §1 の表 1 行 = 1 フィールド。対応表は `uvicorn/config_test.go` の `optionRows`）:

| 区分 | フィールド（対応する uvicorn のオプション） |
|---|---|
| ソケット | `Host`, `Port`, `EphemeralPort`（`--port 0`）, `UDS`, `FD *int`, `Backlog`, `SystemdActivation`（uvicorn にない Go の追加。API のみ） |
| 実装 | `HTTP2`, `WS`（`auto` / `none` / 互換名）, `Lifespan` |
| プロトコル上限 | `WSMaxSize`, `WSMaxQueue`, `WSPingInterval`, `WSPingTimeout`, `NoWSPerMessageDeflate`, `H11MaxIncompleteEventSize`, `LimitConcurrency`, `LimitMaxRequests`, `LimitMaxRequestsJitter`, `LimitConnectionMaxAge` |
| タイムアウト | `TimeoutKeepAlive`, `TimeoutGracefulShutdown`, `TimeoutLameDuck`, `TimeoutWorkerHealthcheck`, `TimeoutNotify` と `CallbackNotify`（API のみ） |
| ログ | `LogConfig`, `LogLevel`, `NoAccessLog`, `UseColors *bool` |
| プロキシ・ヘッダ | `NoProxyHeaders`, `ForwardedAllowIPs`, `RootPath`, `NoServerHeader`, `NoDateHeader`, `Headers` |
| TLS | `SSLKeyfile`, `SSLCertfile`, `SSLKeyfilePassword`, `SSLVersion`, `SSLCertReqs`, `SSLCACerts`, `SSLCiphers`, `TLSConfigFactory`（`ssl_context_factory`。API のみ） |
| リロード・ワーカー | `Reload`, `ReloadDirs`, `ReloadIncludes`, `ReloadExcludes`, `ReloadDelay`, `Workers`, `EnvFile` |
| Go の追加 | `ReadHeaderTimeout`, `Listener`, `Signals`, `LogWriter`（`ext://sys.stderr`）, `AccessLogWriter`（`ext://sys.stdout`。既定 `os.Stdout`） |

- ゼロ値が有効な設定値と衝突する項目: `Port`（0 = 8000。`--port 0` は `EphemeralPort`）、`FD`（0 が有効なので `*int`）、`UseColors`（auto / true / false なので `*bool`）、0 が実値の秒数（`TimeoutKeepAlive` ほか。ゼロ値 = 既定、**負の値 = 0 秒**）、`WSPingInterval` / `WSPingTimeout`（負の値 = 無効）、`LimitConcurrency` / `LimitMaxRequests`（0 = 無制限）。
- **リスナの選択順**（P8-03）: `Listener` → `FD` → `UDS` → `SystemdActivation` → `Host` / `Port`。`FD` > `UDS` > `Host` / `Port` は uvicorn と同じでエラーにしない。`SystemdActivation` は `UDS` / `FD` と併用するとエラー（`Validate`）。`Host` に `:` があれば IPv6（`::` は OS が許せばデュアルスタック）、IPv4 リテラルは IPv4 のみ。`UDS` は古いソケットファイルを置き換え、mode は 0666（既存ファイルがあればその mode）、停止時に削除する。`FD` は dup して元の fd を閉じる（0〜2 を除く）。`Backlog` は `net.Listen` 後に `listen(2)` を呼び直して設定する（カーネルの上限で頭打ち）。
- Python 固有の `--loop`、`--http`、`--interface`、`--app-dir`、`--factory`、`--reset-contextvars` は CLI で受理して無視し（`--interface wsgi` は拒否）、フィールドは持たない。
- `ParseFlags` / `Main` は click と同じ構文・エラー文言・`--help` の形式（`--flag/--no-flag`、`UVICORN_<パラメータ名>`、フラグ > 環境変数 > 既定値、未知のフラグは終了コード 2）。`WEB_CONCURRENCY` と `FORWARDED_ALLOW_IPS` は `Config` が `--env-file` の読み込み後に読む。

**CLI（P8-02。`uvicorn.Main(h)` / `ParseFlags(args)`。表は `uvicorn/options.go` の `optionTable` で、`--help` の文言と `UVICORN_*` の名前もここから作る。実物の `uvicorn --help` を `uvicorn/testdata/help_uvicorn.golden.txt` に取り、`cli_test.go` がフラグ名を双方向に突き合わせる）**

- 構文: click と同じ。`--name value`、`--name=value`、`--flag/--no-flag`、繰り返せる項目（`--header`、`--reload-dir` ほか。最後の値でなくすべて集める）、`--` 以降は位置引数（= エラー。Go には `APP` がない）。短いオプションはない（`-h` もなく、`--help` のみ。click と同じ）。
- 優先順位: **フラグ > `UVICORN_<パラメータ名>` > 既定値**。変数名は**パラメータ名**から作る（`--reload-dir` は `UVICORN_RELOAD_DIRS`、`--header` は `UVICORN_HEADERS`、`--access-log/--no-access-log` は `UVICORN_ACCESS_LOG`）。空の変数は未設定とみなす。複数値の項目は空白で分割する。真偽値の変数は `1/true/t/yes/y/on` と `0/false/f/no/n/off/""`。
- `--env-file` は uvicorn と同じく、コマンドラインを読んだ**後**に `Config` の準備段階で読み込む（python-dotenv の `load_dotenv(override=False)` 相当）。実環境の変数は上書きしない。ファイル内の `UVICORN_*` はもうパーサに届かない。効くのは `WEB_CONCURRENCY`・`FORWARDED_ALLOW_IPS` とアプリが読む変数。`--workers` の既定は `WEB_CONCURRENCY`（なければ 1。`--workers 0` は 1）、`--forwarded-allow-ips` の既定は `FORWARDED_ALLOW_IPS`（なければ `127.0.0.1,::1`）。
- エラー: click の文言と終了コード 2（`Usage: ...` / `Try '... --help' for help.` / 空行 / `Error: Invalid value for '--port': 'abc' is not a valid integer.`）。未知の長いオプションには `Did you mean ...?` が付く（difflib 相当）。`requires an argument` と `does not take a value` は click と同じく Usage 行なしで `Error:` だけを出す。`Config.Validate` のエラー（範囲・組合せ）も同じ形式の終了コード 2。
- `--version` と `--help` は eager（他の値の検査より先に処理して終了コード 0）。`--version` は `Running uvicorn <版> with Go <版> on <OS>`。

| 区分 | フラグ（環境変数は `UVICORN_` + 大文字のパラメータ名） | 型・選択肢・既定値 | 扱い |
|---|---|---|---|
| ソケット | `--host` `--port` `--uds` `--fd` `--backlog` | TEXT `127.0.0.1` / INTEGER `8000`（0 = 空きポート）/ TEXT / INTEGER / INTEGER | `Config` の同名フィールド。選択順は §2.5 の「リスナの選択順」 |
| ログ | `--log-level` `--log-config` `--access-log/--no-access-log` `--use-colors/--no-use-colors` | `critical error warning info debug trace` / PATH / 真偽 / 真偽 | `--log-config` は JSON のみ（下の「ログ」）。YAML・ini は非対応 |
| プロキシ・ヘッダ | `--proxy-headers/--no-proxy-headers` `--forwarded-allow-ips` `--root-path` `--server-header/--no-server-header` `--date-header/--no-date-header` `--header Name:Value` | 真偽 / TEXT / TEXT / 真偽 / 真偽 / TEXT（繰り返し） | `--header` は `Name:Value` 形式必須（値は strip しない） |
| タイムアウト・上限 | `--timeout-keep-alive`（5）`--timeout-graceful-shutdown` `--timeout-lame-duck`（0）`--timeout-worker-healthcheck`（5）`--limit-concurrency` `--limit-max-requests` `--limit-max-requests-jitter`（0）`--limit-connection-max-age` `--h11-max-incomplete-event-size` | INTEGER（`jitter` 以下の `x>=0` は INTEGER RANGE） | 秒は `time.Duration`（0 秒は負の値で表す。§2.5） |
| WebSocket | `--ws` `--ws-max-size`（16777216）`--ws-max-queue`（32）`--ws-ping-interval`（20.0）`--ws-ping-timeout`（20.0）`--ws-per-message-deflate`（True） | `--ws` は TEXT（`auto`/`none`/互換名）、`--ws-ping-*` は FLOAT | |
| TLS | `--ssl-keyfile` `--ssl-certfile` `--ssl-keyfile-password` `--ssl-version`（17）`--ssl-cert-reqs`（0）`--ssl-ca-certs` `--ssl-ciphers` | TEXT / INTEGER | `tls.Config` に写像する（P8-07。下の「TLS と HTTP/2」）。ファイルの不備は起動時の `*ConfigError`（リスナを開く前） |
| 実行 | `--lifespan` `--http2` `--env-file` `--reload` `--reload-dir` `--reload-include` `--reload-exclude` `--reload-delay`（0.25）`--workers` | `auto on off` / 真偽 / PATH ほか | `--reload` は P8-11 で実装済み（下の「リロード」）。`--workers` が 2 以上は P8-10 で実装済み（下の「マルチプロセス（supervisor）」）。上限（`--limit-concurrency` ほか）は P8-06 で実装済み（下の「制限」）。`--http2` は P8-07 で実装済み（下の「TLS と HTTP/2」） |
| 受理して無視 | `--loop` `--http` `--app-dir` `--factory` `--reset-contextvars` `--interface`（`wsgi` は拒否） | `--loop`/`--http` は TEXT。`--interface` は `auto asgi3 wsgi` | Python 実装だけの項目。値は検査しない（`--interface` を除く） |
| 情報 | `--help` `--version` | | |

**プロキシ・ヘッダと root_path（P8-09。`uvicorn/proxy.go`・`examples/behind-a-proxy`）**

- `--proxy-headers`（既定 true）が有効なとき、`--forwarded-allow-ips`（既定 `127.0.0.1,::1`。`FORWARDED_ALLOW_IPS`）に入る相手の `X-Forwarded-For` / `X-Forwarded-Proto` を `internal/proxyheaders`（`middleware.ProxyHeaders` と同じロジック）で解釈し、ハンドラが見るスキームとクライアント（`Request.Client()`・`AbsoluteURL()`）、アクセスログの client、TRACE の scope に反映する。`*` は**テキスト全体が `*`** のときだけ全員を信頼する（`" * "` は信頼しないリテラル）。
- `--root-path`: ハンドラのスコープのパスは `root_path + パス`（uvicorn の `scope["path"]`）で、`*fastapi.App` が root_path を取り除いてルーティングする。`Request.RootPath()`・`/openapi.json` の `servers`・`/docs` の `openapi_url` に効く。プレフィックスを付けたまま転送するプロキシには使えない（404）。`FastAPI(root_path=)` に相当する App オプションは無い（サーバ由来のみ）。
- `--ws none` のとき WebSocket のアップグレードは断り（ハンドラは Upgrade ヘッダの無い通常のリクエストを受ける）、`X-Forwarded-Proto` も `ws` 形にしない。

**マルチプロセス（supervisor。P8-10。`uvicorn/supervisor_unix.go`）**

- `--workers N`（N>1、`WEB_CONCURRENCY`）で `Run` / `Main` のプロセスは supervisor になる（unix のみ。Windows は `*ConfigError`。`Server` は対象外。`Config.Listener` とも併用できない）。親がソケットを bind し、**親自身のイメージ**を同じ引数・環境で再実行して worker にする（`ExtraFiles` に fd 3.. のリスナ、続いて ping・pong のパイプ）。worker の `main` が `Run` / `Main` を呼ぶと、環境変数 `FASTAPI_GO_WORKER=<親 pid>:<n>` で worker と判断して渡されたソケットで serve する（親 pid の検査、パイプの `Fstat`、リスナが `SOCK_STREAM` かつ `SO_ACCEPTCONN` であることの検査。変数は読んだら環境から消す）。
- 親はパイプで ping し、応答しない worker は SIGKILL して再起動する。死んだ worker は再起動（短時間で死に続けるものは 500ms から最大 30 秒の指数バックオフ。60 秒生きたらリセット。終了コード 0 は対象外）。終了コード 3 の worker は起動失敗として supervisor を止め、**自身も 3 で終了する**（uvicorn は 0）。SIGHUP はローリング再起動、SIGTTIN / SIGTTOU は worker の増減（最小 1）。親が死ぬと（SIGKILL でも）ping パイプが閉じ、worker は graceful に止まる。停止は SIGTERM（と SIGCONT）で、graceful タイムアウト（0 は 30 秒）+ 5 秒後に SIGKILL。
- **worker は supervisor 自身のイメージを実行する。** Linux は `/proc/self/exe` を使うので、デプロイで実行ファイルが置き換わっても respawn と SIGHUP は**同じ版**の worker を作り直す。**新しいバイナリを反映するには supervisor を再起動する**。Linux 以外では起動時のパスを再実行するので、置き換えを検出したら（デバイス・inode・更新時刻）警告を出し、worker は置き換え後のバイナリになりうる。
- `Run` の前の初期化（`main` が `Run` / `Main` を呼ぶまで）は `--timeout-worker-healthcheck`（既定 5 秒）より短くすること（その間は ping に答えられず、worker は kill される）。

**リロード（開発用。P8-11。`uvicorn/reload.go`・`reload_unix.go`・`reload_watch.go`）**

- `Config.Reload`（`--reload`）で `Run` / `Main` のプロセスは reloader になる（unix のみ。Windows は `*ConfigError`。`Server` は対象外で `*ConfigError`。`Config.Listener` とも併用できない。`Workers` は無視）。親がソケットを bind して**保持し続け**（accept しない）、プログラム自身を supervisor の worker と同じ仕組み（`FASTAPI_GO_WORKER`、fd 3.. のリスナとパイプ。`spawnProgram`）で 1 つ子として起動する。再起動の間もソケットは親が持つので、接続は**拒否されず**カーネルのバックログに積まれて次の子が受ける。
- 監視は stdlib のポーリング（`ReloadDelay` ごとに監視ディレクトリを歩き、フィルタを通ったファイルの更新時刻とサイズを比べる。追加・削除も変更。最小 10ms）。変更を見つけたら、以降のポーリングで変更が止まるまで待ってから（エディタの一括保存・整形で 1 回にまとめる）再起動する。フィルタは uvicorn の `FileFilter`（`Path.match` の意味、`str(path).endswith(include)` の早期 true を含む）と `resolve_reload_patterns`（ディレクトリを指すパターンは監視 / 除外ディレクトリに加わる。入れ子は除く。除外ディレクトリ配下の監視ディレクトリは外す。何も残らなければ cwd）に従う。既定の include は `*.go` `go.mod` `go.sum` `go.work`、exclude は `.*` `*_test.go` `.sw.*` `~*`。隠しディレクトリと `node_modules` は歩かない。
- 再起動: `go build -o <一時ディレクトリ>/app-N .`（`ReloadTarget.Build` で差し替え可。`GoBuild(pkg, args...)`）→ 成功したら古い子を SIGTERM（graceful。`graceful timeout + 5s` で SIGKILL）で止め、新しい子を起動する。**ビルド中は古い子が配信を続け**、失敗したら古い子を残してコンパイラの出力をログに出す（uvicorn には無い Go の要素）。子が終了しても（クラッシュ・終了コード 3 を含む）自動では再起動せず、次の変更を待つ（uvicorn と同じ）。SIGHUP は変更なしで再ビルド・再起動する。ログは uvicorn と同じ `Started reloader process [pid] using StatReload`、`StatReload detected changes in 'a.go'. Reloading...`（WARNING）、`Will watch for changes in these directories: [...]`、`Stopping reloader process [pid]`。
- 最初の子は実行中のプログラムそのもの（ビルドしない）。`uvicorn.Reload(cfg, ReloadTarget{Build, Path, Args})` は `fastapi-go dev`（P12-02）が別の main をビルドして走らせるための入口（`Run` は零値の `ReloadTarget`）。子は `Run` / `Main` を呼ぶプログラムであること（呼ばれた時点で worker と判断する）。

**TLS と HTTP/2（P8-07。`uvicorn/tls.go`・`tls_ciphers.go`・`tls_key.go`・`http2.go`）**

- **証明書と鍵**: `SSLCertfile` は PEM の証明書チェーン（先頭が leaf）。鍵は `SSLKeyfile`、なければ `SSLCertfile` から読む（uvicorn の `load_cert_chain`）。暗号化された鍵は `SSLKeyfilePassword` で復号する: PKCS#8 の `ENCRYPTED PRIVATE KEY`（PBES2 + PBKDF2、AES-128/192/256-CBC と 3DES-CBC。標準ライブラリだけで実装）と、従来の PEM 暗号化（`Proc-Type: 4,ENCRYPTED`）。scrypt と PKCS#12 の PBES1 は未対応で、そう言うエラーにする。パスワード無しで暗号化鍵を渡されたとき OpenSSL は端末で入力を求めるが、Go ではエラーにする。パスワード（`Config.SSLKeyfilePassword`）と復号した鍵（`*tls.Config` 内）はプロセスの存続中メモリに残る（消去しない）。
- **起動時の fail fast**: ファイルが読めない・PEM が不正・鍵と証明書が合わない・CA が空・暗号スイートが 1 つも選べない、**証明書・鍵のファイルが無いのに他の `ssl_*`（`--ssl-cert-reqs`・`--ssl-ca-certs`・`--ssl-ciphers`・`--ssl-version`・`--ssl-keyfile-password`）を指定した**（uvicorn は `is_ssl` が偽になり、それらを無視して平文で配信する。mTLS を期待して平文を公開する事故を防ぐため Go では `Validate` のエラー。`TLSConfigFactory` があれば TLS 有効とみなす）、は `*ConfigError`（`Option` に `--ssl-*`）で、リスナを開く前（`Build()` より前）に返す。証明書の再読み込み（SIGHUP）は対象外。
- **`--ssl-version`**（Python の `ssl.PROTOCOL_*` の番号）: 2・17（既定）は TLS 1.2 以上、3・4・5 は**その版だけ**（Python の版固有メソッドと同じ。`PROTOCOL_TLSv1_2` は 1.2 のみ）、3・4（TLS 1.0・1.1）は uvicorn 互換のために許すが、起動時に非推奨で安全でない旨の WARNING を出す。16（`PROTOCOL_TLS_CLIENT`）は**常に起動エラー**（実物の Python 3.13 では `--ssl-cert-reqs 0` は `check_hostname` との矛盾で ValueError、1・2 はサーバが起動しても全ハンドシェイクが `check_hostname requires server_hostname` で失敗する）。
- **`--ssl-cert-reqs`**: 0 = `NoClientCert`、1 = `VerifyClientCertIfGiven`、2 = `RequireAndVerifyClientCert`。クライアント証明書は `--ssl-ca-certs` だけで検証する（CA を読まなかった Python のサーバ文脈と同じく、無ければ何も信頼しない。システムの CA は使わない）。
- **`--ssl-ciphers`**（OpenSSL の文字列）: `ciphers(1)` の文法（`:` ` ` `;` `,` 区切り、`!` `-` `+`、`A+B` の積、`ALL` `DEFAULT` `HIGH` `ECDHE` `AESGCM` `kRSA` `aECDSA` `TLSv1.2` ほかの別名、`@STRENGTH`、`@SECLEVEL=n`）を解釈し、`crypto/tls` が実装する TLS 1.2 以下の 17 スイートの部分集合に写す。結果は実物の Python（OpenSSL）の `set_ciphers` と突き合わせて検証する（`testdata/ssl_ciphers.golden.json`、生成は `testdata/gen_ssl_ciphers.py`）。DHE・CCM・ARIA・Camellia・PSK・RC4・3DES など Go が配信できないスイートと未知の名前は無視して警告し（OpenSSL も未知の名前は無視する）、1 つも残らなければエラー。`ALL` `HIGH` `DEFAULT` などで `crypto/tls` が既定で無効にするスイート（`tls.InsecureCipherSuites` の CBC-SHA256 系と、前方秘匿性の無い静的 RSA 鍵交換）が選ばれたときは、その名前を列挙して WARNING を出す。TLS 1.3 のスイートは Go が設定させないので指定できない（TLS 1.3 名は無視して警告）。Go は順序を無視する。
- **`TLSConfigFactory`**（`ssl_context_factory`）: `def()` が上のオプションから作る `*tls.Config`。`SSLCertfile` が無いと `def()` はエラー。返された設定はそのまま使う（ALPN は net/http が足す）。
- **HTTP/2**: 既定は HTTP/1.1 のみ（uvicorn と同じ。TLS でも h2 を ALPN に出さない）。`Config.HTTP2`（`--http2`）か、ハンドラが `HTTP2Requirer`（`RequiresHTTP2() bool`）を実装して true を返すと有効になる（`Build()` の後に問い合わせる。gRPC を載せたアプリが自動で有効にする仕組み）。マーカーは渡されたハンドラと、`Unwrap() http.Handler` をたどって（最大 32 段）包まれたハンドラから探す。`Unwrap` を持たないラッパの内側は見えないので、そのときは `Config.HTTP2` を明示する。マーカーは HTTP/2 を**有効にするだけ**で、`Config.HTTP2` が真ならマーカーが false でも有効のまま。TLS では ALPN で `h2` と `http/1.1`、平文では prior knowledge の h2c（`http.Protocols.SetUnencryptedHTTP2`）で HTTP/1.1 と同じポートに載る。`Upgrade: h2c` は uvicorn と同じく非対応（HTTP/1.1 として処理する）。TLS の設定が h2 を許さない（`--ssl-ciphers` に ECDHE の AES-128-GCM が無い、`--ssl-version` が TLS 1.2 未満）ときは、`--http2` なら警告して HTTP/1.1 で配信、`HTTP2Requirer` ならエラーで起動しない。
- **HTTP/2 の設定**: `MaxConcurrentStreams` 250、`MaxReadFrameSize` 1 MiB（どちらも net/http の既定を明示）、`SendPingTimeout` 30s / `PingTimeout` 15s（無音の接続に ping して死んだ相手を検出する。net/http の既定は無効）。オプションにはしない。
- **early hints と trailers**: ハンドラの `w.WriteHeader(103)`（`Link` ヘッダを付けておく）と `Trailer` / `http.TrailerPrefix` はそのまま通る。`httpguard` は 1xx を「レスポンス開始」と数えない（103 だけで戻ったら 500、`Content-Length` の検査は最終応答に対して行う）。HTTP/2 では `Connection: close` を付けずに 500 を返し（接続は他のストリームのために残す）、`Content-Length` 超過は HTTP/1.1 と同じ `http.ErrContentLength` とログにする。`http.Hijacker` は HTTP/2 のライタに無いので提供しない（WebSocket は HTTP/1.1 の接続で行う）。
- 起動ログは TLS なら `Uvicorn running on https://...`。
- **Go のパッチ版**: HTTP/2 のセキュリティ修正（Rapid Reset、CONTINUATION flood など）は標準ライブラリの Go のパッチ版に依存する。`go.mod` の `go 1.25` は言語の最低版であって、ビルドに使う Go は最新の 1.25.x / 1.26.x にする。CI とリリースも最新のパッチ版を使うこと。

**ライフサイクルとシャットダウン（P8-04。`uvicorn/serve.go`・`server.go`・`signal_*.go`。原典は `uvicorn/server.py` の `serve` / `startup` / `shutdown` / `capture_signals`）**

- **起動の順序**: 設定の検査（TLS ファイルを含む）→ `Build()` → `Started server process [pid]` → lifespan の startup（`Waiting for application startup.` → `Application startup complete.`）→ **リスナを開く** → `Uvicorn running on <http|https>://host:port (Press CTRL+C to quit)`（UDS は `unix socket <path>`）→ `Server.Started()` を閉じる。lifespan は bind より前（bind に失敗すると lifespan の shutdown を実行して終了コード 3）。`--lifespan auto` はハンドラが `Lifespan` を実装していれば on、なければ off（`ASGI 'lifespan' protocol appears unsupported.`）。`on` で実装がなければ起動失敗。`off` は何も実行せず、何もログに出さない。起動の失敗（startup が error / panic、`Build()` の失敗、bind の失敗、`lifespan=on` で未実装）は `*ExitError{Code: 3}` で、`Application startup failed. Exiting.`（lifespan の失敗時）を出す。startup 中に受けたシグナルは startup を中断せず、終わってから graceful shutdown に入る（lifespan の shutdown も実行する。uvicorn も同じで、`_serve` は `started` なら `shutdown()` を呼び、`force_exit` でなければ `lifespan.shutdown()` も実行する。差ではない）。
- **シグナル**: `Run` は SIGINT / SIGTERM を捕まえる（Windows では Go のランタイムが Ctrl+C と Ctrl+Break（uvicorn の SIGBREAK）を SIGINT、コンソールを閉じる操作を SIGTERM として届けるので追加の登録は要らない）。**最初のシグナル**が graceful shutdown、**以降の SIGINT** が `force_exit`（待機を打ち切り、リクエストの ctx を cancel し、lifespan の shutdown を飛ばす）。以降の SIGTERM は何も変えない。`Server` を直接使うとき（シグナルは扱わない）は `Serve(ctx)` の ctx の cancel が最初のシグナル、`ForceExit()` が 2 回目の SIGINT に当たる。
- **シグナルの再送出**: uvicorn は shutdown の後に捕まえたシグナルを LIFO で `raise_signal` する。SIGTERM はプロセスを終了させ（親は「シグナルで死んだ」と見る）、SIGINT は `KeyboardInterrupt` として `run()` が握りつぶして終了コード 0 になる。Go では `uvicorn.Main` が、**最後に捕まえたシグナル**が SIGTERM のとき、`signal.Reset` して `kill(getpid, SIGTERM)` で再送出する（SIGINT のあとに SIGTERM を捕まえたときも同じ。SIGTERM のあとに SIGINT を捕まえたら、LIFO の最初が SIGINT なので終了コード 0）。Windows と、シグナルが無視されている環境では再送出できないので終了コード 143 で終わる。ライブラリの `Run` は再送出しない（呼び出し側のコードを走らせるため）。
- **shutdown の順序**: (1) `Shutting down` (2) **lame duck**（`TimeoutLameDuck > 0` のとき `Lame duck for N seconds`。リスナは開いたまま、期間中のすべてのレスポンスに `Connection: close`（HTTP/2 は net/http が GOAWAY にする）。期間は 2 回目の SIGINT で終わる。uvicorn が期間の前半でアイドル接続をランダムな時刻に閉じる `retire(within)` は再現せず、アイドル接続は次のリクエストか keep-alive タイムアウトまで残る）(3) `ShuttingDown` の通知を閉じる (4) `http.Server.Shutdown`（accept を止める、アイドルの接続を閉じる、実行中のリクエストの完了を待つ。待つものがあれば `Waiting for connections to close. (CTRL+C to force quit)`）(5) 実行中のハンドラ（hijack 済みの接続のハンドラを含む）が 0 になるまで待つ（`Waiting for background tasks to complete. (CTRL+C to force quit)`）(6) `TimeoutGracefulShutdown` を超えたら `Cancel N running task(s), timeout graceful shutdown exceeded`（ERROR）を出し、リクエストの ctx を cancel して残った接続を閉じる (7) `force_exit` でなければ lifespan の shutdown（`*fastapi.App` は Background の完了を待ってから lifespan の stop。P2-08）(8) `Finished server process [pid]`。(4)〜(5) は `TimeoutGracefulShutdown` の 1 つの期限の下にある（0 = 無期限、負 = 0 秒）。
- **hijack 済み接続（WebSocket）への通知の接点**: net/http は hijack した接続を追跡せず、`Shutdown` は閉じも待ちもしない。そこで次の契約にする。サーバはリクエストの ctx（`BaseContext`）に shutdown の状態を持たせ、**`uvicorn.ShuttingDown(ctx) <-chan struct{}`** で取れる。チャネルは lame duck の後、accept を止めるのと同時に閉じる（uvicorn が `connection.shutdown()` を呼ぶ時点）。hijack したハンドラは、これを待ってクローズフレーム 1012（Service Restart）を送り、戻る。サーバは**ハンドラの return を待つ**（実行中のハンドラの数は、サーバが渡されたハンドラの外側に挟むラッパが数える）。戻らないハンドラは `TimeoutGracefulShutdown` の後にリクエストの ctx の cancel で通知される。`uvicorn` 以外の ctx（`fastapitest` など）では `nil` を返す（`select` で永久に待つので、通知なしと同じに扱える）。P9-04 の WebSocket 実装は、`ShuttingDown` を受けたらクローズフレーム 1012 を送ってハンドラを終える。**`TimeoutGracefulShutdown: 0` では、`ShuttingDown` を見ず ctx も見ないハンドラが 2 回目の SIGINT まで shutdown を止める**（P8-05 の followup）ため、`Config.TimeoutGracefulShutdown` の godoc に警告を置いた。サーバは hijack 済みの接続そのものを閉じない（登録簿の掃除に終了経路が無いため）。ハンドラが閉じる。
- **リスナの失敗**: Serve 中に `Accept` が一時的でないエラーを返したら、そのエラーをログに出し（`ERROR:    <err>`）、受け付けは止まったが実行中のリクエストの graceful shutdown は行う（`ShuttingDown` の通知、完了待ち、タイムアウト、lifespan の shutdown、`Finished server process`。lame duck は省く）。戻り値は `*ExitError{Code: 1}` で、すでにログに出したので `Main` は `Error: ...` を重ねて表示しない。
- **`Server` の API**: `Serve(ctx)`（1 回だけ呼べる）、`Started() <-chan struct{}`（リスナを開き `Uvicorn running on` を出した後に閉じる。起動に失敗したら閉じないので、`Serve` の戻りも待つ。`WaitStarted(ctx) error` は Started と `Serve` の結果のうち早い方（起動したら nil、`Serve` が先に終わったらその結果、ctx が先ならその error）を返す）、`Addr() net.Addr`（実際に bind したアドレス。`Port: 0` の確認に使う）、`ForceExit()`（`force_exit`）。

**制限（P8-06。`uvicorn/limits.go`。原典は `h11_impl.py`・`httptools_impl.py`・`zttp_h2_impl.py` の `limit_concurrency` と `deadline`、`server.py` の `limit_max_requests` と `on_tick`）**

- **`LimitConcurrency`**（`--limit-concurrency`）: 処理中のリクエスト（HTTP/1.1 は 1 リクエスト、HTTP/2 は 1 ストリーム）が上限に達しているときに来た新しいリクエストへ **503**（`content-type: text/plain; charset=utf-8`、`content-length: 19`、ボディ `Service Unavailable`、HTTP/1.1 では `Connection: close`）を返し、ハンドラは呼ばない。既定のヘッダとアクセスログは通常の応答と同じ層（httpguard）の内側で付く。`WARNING:  Exceeded concurrency limit.` を 1 リクエストごとにログに出す。HTTP/2 の 503 には `Connection: close` を付けない（uvicorn の HTTP/2 実装もヘッダを落とす。net/http はそれを GOAWAY（graceful）にするので、拒否のたびにクライアントが接続を張り直し、負荷を抑えたい場面で逆に増やすため。lame duck 中と `LimitConnectionMaxAge` を過ぎた接続では、503 も他の応答と同じく guard が `Connection: close` を付ける）。カウントはハンドラが戻るまで（hijack 済みの接続のハンドラも戻るまで）。**WebSocket の upgrade を要求するリクエストも免除せず、数えて、上限なら 503 にする**（uvicorn は免除する。ヘッダ 2 つ（`Connection: upgrade`・`Upgrade: websocket`）で決めると、どのクライアントも通常のルートにそれを付けて上限を回避できるため。upgrade が実際に起きたかを知る WebSocket 実装（P9-04）で再検討する）。**uvicorn との差**（`docs/compat.md` に記録）: uvicorn は「接続数（アイドルの keep-alive を含む）か task 数が上限以上」で拒否し、接続数に当該リクエストの接続自身を含むので、`--limit-concurrency 1` では 1 本の接続の最初のリクエストも 503 になる（uvicorn の `test_max_concurrency` はこれを前提にしている）。Go ではリクエスト数だけを数え、上限 N なら N 本まで処理する。アイドル接続は数えない。
- **`LimitMaxRequests`**・**`LimitMaxRequestsJitter`**: 応答が完了するたび（panic を 500 にした応答を含む。hijack したもの、ハンドラが戻る時点でクライアントが切断済み（`r.Context().Err() != nil`）のものは含まない。uvicorn は最終ボディの送信完了だけを数える）に数え、上限に達したら `INFO:     Maximum request limit of N exceeded. Terminating process.` を出して通常の graceful shutdown に入る（`Serve` は nil、`Main` の終了コードは 0。再起動は supervisor が行う）。uvicorn は 0.1 秒ごとの tick で見るが、Go は達した時点で止める。N は `LimitMaxRequests + rand(0..jitter)` で、`Server` ごとに 1 回だけ決める（`Server.limit_max_requests` の cached_property）。上限に達したとき処理中だったリクエストは完了まで待つ（`test_request_than_limit_max_requests_warn_log`）。
- **`LimitConnectionMaxAge`**（`--limit-connection-max-age`）: 接続ごとに `ConnContext` で期限 `now + age * uniform(0.9, 1)` を記録し、リクエストが来た時点で期限を過ぎていれば、**その応答**に `Connection: close` を付ける（アイドル接続は年齢では閉じない。年齢 0 は最初の応答で閉じる）。ハンドラが自分で付けた `Connection` ヘッダは `close` に正規化して上書きする（lame duck と同じ。net/http の HTTP/2 は完全一致の `close` だけを GOAWAY にするため）。**HTTP/2**: net/http に GOAWAY を直接送る公開 API は無く（`http.ResponseController` にもない）、`Connection: close` を付けた応答の後で net/http が GOAWAY（NO_ERROR、最後に処理したストリーム ID）を送り、ストリームが終わった接続を閉じる。クライアントは新しい接続に移る。uvicorn（zttp）は期限後の最初のリクエストの時点で、応答の前に GOAWAY（last_stream_id=2^31-1）を送り、応答の後でもう一度送る。Go では先に告知する 1 回目が無い（差。`docs/compat.md`）。クロックと乱数は `limitRuntime`（テストが差し替える）。

**ログ（P8-08。`uvicorn/log.go`・`logfmt.go`・`logconfig.go`。原典は `uvicorn/logging.py`・`config.py` の `LOGGING_CONFIG` と `configure_logging`。期待値は実物の uvicorn の出力を `testdata/gen_log_golden.py` で記録した `testdata/log_golden.json`）**

- **構成**: ロガーは Python と同じ木（`root` ← `uvicorn` ← `uvicorn.error`・`uvicorn.access`・`uvicorn.asgi`）で、各ロガーは `*slog.Logger` と、それを裏打ちする自前の `slog.Handler`（レベル判定と Python の `callHandlers` 相当の propagate・ハンドラ列・`lastResort`）。slog のレベルは TRACE=-8、DEBUG=-4、INFO=0、WARN=4、ERROR=8、CRITICAL=12。サーバのログ（`uvicorn.error`）は `Config.LogWriter`（既定 stderr）、アクセスログ（`uvicorn.access`）は `Config.AccessLogWriter`（既定 stdout）。
- **書き込み**: 書き込み先（`io.Writer`）ごとに 1 つのロックを共有する（`LogWriter` と `AccessLogWriter` に同じ writer を渡しても、`--log-config` の複数ハンドラが同じ `ext://sys.stderr` に書いても、`logging.lastResort` でも、行は混ざらず競合しない。キーにできない型の writer は共有できず専用のロックになる）。書き込みは**同期**で、アクセスログはリクエストの goroutine が書くので、遅い writer はリクエストを遅くする。アクセスログは既定で有効なので、`slog.Record` を作らずにハンドラへ直接渡し、時刻は書式が `asctime` を使うときだけ読む。
- **クライアントアドレスの差し替え**（P8-09 向けの内部拡張点。公開 API ではない）: アクセスログとアクセス・TRACE の `client_addr` は、guard が受け取った `r.RemoteAddr`。guard は最外層で元の `r` を持ち続けるので、内側の層（proxy headers）が `r` を差し替えても見えない。内側の層は `setClientAddr(w, "host:port")`（`w` から `Unwrap` をたどって guard を探す）で伝える。リクエストごとのコンテキスト値やリクエストの複製は作らない（guard の割り当てを増やさないため）。
- **形式**: `"%(levelprefix)s %(message)s"`。`levelprefix` は `LEVEL:` を 9 文字幅（`INFO:     `。8 文字の `CRITICAL:` は後ろに空白なし）。アクセスは `%(levelprefix)s %(client_addr)s - "%(request_line)s" %(status_code)s` で、`client_addr` は `host:port`（IPv6 に角括弧なし、Unix ソケットは空）、`request_line` は `METHOD <raw path>[?query] HTTP/<1.0|1.1|2>`（`"` は `%22`、バイトは latin-1 として表示）、`status_code` は Python の `http.HTTPStatus` の phrase を付けた `200 OK`（net/http の `StatusText` とは 413・414・416・418・422 などで異なるので、表 `httpstatus.go` を実物から生成して持つ。未知のコードは phrase が空）。**アクセスログは応答の開始時**（`WriteHeader` か最初の `Write` / `Flush`）に 1 回出す。101（WebSocket の握手）は WebSocket 側が出す（P9-04）。
- **色**: `--use-colors` / `--no-use-colors` が優先、未指定なら `stdout` が端末のとき（`isatty(3)`。`/dev/null` は端末ではない。**`NO_COLOR` は uvicorn と同じく見ない**）。レベル名 TRACE=青、DEBUG=シアン、INFO=緑、WARNING=黄、ERROR=赤、CRITICAL=明るい赤。ステータスは 1xx 明るい白、2xx 緑、3xx 黄、4xx 赤、5xx 明るい赤、request line は太字。`Started server process [pid]`（pid がシアン）・`Uvicorn running on <addr>`（addr が太字。`http(s)` のときだけ）・`Finished server process [pid]` は色付きの代替文（`color_message`）を使う。`--use-colors` は**既定の設定にだけ**効く（uvicorn は `log_config` が dict のときだけ上書きする）。
- **`--log-level`**: `critical error warning info debug trace`。指定したときだけ `uvicorn.error`・`uvicorn.access`・`uvicorn.asgi` のレベルを上書きする（指定しなければ設定ファイルのレベルが生きる）。`--no-access-log` は `uvicorn.access` のハンドラを空にして propagate を切る。
- **TRACE**: `uvicorn.error` に `<host:port> - HTTP connection made` / `HTTP connection lost`（`ConnState`）、`uvicorn.asgi` に `<host:port> - ASGI [N] Started scope={...}`・`Send {'type': 'http.response.start', 'status': 200, 'headers': '<...>'}`・`Send {'type': 'http.response.body', 'body': '<N bytes>', 'more_body': True}`（`Write` ごと）と最後の `<0 bytes>` / `False`・`Completed` / `Raised exception`。ASGI の `Receive` に当たる本文の読み取りは追跡しない。TRACE が無効なときの費用は判定 1 回。
- **`--log-config`（JSON のみ。`dictConfig` の部分集合。`.yaml` / `.yml` と `.ini`（`fileConfig`）は `*ConfigError`）**:

| `dictConfig` のキー | 対応 |
|---|---|
| `version` | 必須、1 のみ。`incremental: true`・`filters`（空でないもの）はエラー。`disable_existing_loggers`（既定 true）は `uvicorn.error` にだけ効く（実行時点で存在する uvicorn のロガーはそれだけ。`loggers` に `uvicorn` か `uvicorn.error` が無く true だと `uvicorn.error` は無効になり、サーバのログが出なくなる。Python と同じ） |
| `formatters` | `format` / `fmt`（`%(name)s` 形式。フラグ `- + 空白 0`・幅・精度・変換 `s` `d`。フィールド: `asctime levelname levelno levelprefix message msg name process processName client_addr request_line status_code`）、`datefmt`（`%Y %y %m %d %H %M %S %I %p %j %a %A %b %B %z %Z %%`）、`style`（`%` のみ）。`class` / `"()"` は `logging.Formatter` と `uvicorn.logging.{Colourized,Default,Access}Formatter`（`"()"` では `fmt` `datefmt` `style` `use_colors` だけを受ける。`format` は Python と同じくエラー）。`use_colors` は `"()"` のときだけ |
| `handlers` | `class`: `logging.StreamHandler`（`stream`: `ext://sys.stderr` → `LogWriter`、`ext://sys.stdout` → `AccessLogWriter`）、`logging.FileHandler`（`filename`・`mode` `a` / `w`・`delay`・`encoding`、`errors` は無視。追記で開き、サーバ終了時に閉じる）、`logging.NullHandler`。`level`・`formatter`。その他のクラス・`"()"`・未知のキーはエラー |
| `loggers` / `root` | `level`（名前は大文字: `CRITICAL ERROR WARNING INFO DEBUG TRACE NOTSET` ほか、または整数）、`handlers`、`propagate`。名前が `uvicorn`・`uvicorn.error`・`uvicorn.access`・`uvicorn.asgi` のものだけが使われ、他の名前（アプリのロガー）は受理して使わない。`root` の既定レベルは WARNING。ハンドラが 1 つも見つからない記録は WARNING 以上を stderr に素のメッセージで出す（`logging.lastResort`） |

  参照先（ハンドラ名・フォーマッタ名）が無い、未知のフィールド、`%(...)` の無い `format` などは起動時（リスナを開く前）に `*ConfigError{Option: "--log-config"}`。AccessFormatter が access でない記録を受けたときは（Python は書式エラー）`%(levelprefix)s %(message)s` にフォールバックする。
- **ログインジェクション対策**: 利用者が制御できるテキスト（リクエストライン、panic の値、`ErrorLog` の本文、プロキシが付けるクライアントアドレス）は、制御文字（C0・DEL・C1）・U+2028/2029・不正な UTF-8 を `\n` `\r` `\t` `\xNN` `\uNNNN` にして 1 行に収めてから出す。メッセージ全体も `\n` と `\t` 以外の制御文字（ESC など）はエスケープする（トレースバックのような複数行は保つ）。

### 2.6 後続パッケージの方針（本タスクではスタブを作っていない）

- `openapi`: OpenAPI モデル（`openapi.Contact`、`License`、`Server`、`Tag`、`ExternalDocumentation`、`SecurityScheme`、`Example`、`Document`）を置く。`fastapi` が import する。
  - それに合わせて AppOption の `Contact(openapi.Contact)`、`License(openapi.License)`、`Servers(...openapi.Server)`、`OpenAPITags(...openapi.Tag)`、`OpenAPIExternalDocs(...)` と、`(*App).OpenAPI() (*openapi.Document, error)` を追加する。
  - `fastapi.SecuritySchemeObject` は `openapi.SecurityScheme` の別名である（P6-01 で `map[string]any` から向き先を変えた。キー順を保つため）。
- `middleware/*`: 各ミドルウェアは `fastapi.Middleware` を返すコンストラクタにする（例: `middleware.CORS(middleware.CORSAllowOrigins(...))`。P7-02〜04 で実装。§9）。
- `telemetry`: otel への依存をコアに入れないため、コア側に計装フック（`fastapi.Instrumentation` と `fastapi.RequestObserver`。`fastapi.Telemetry(inst)` が AppOption）を設け、`telemetry` パッケージ（`telemetry.New(opts...)`、`GetTelemetryData`）がそれを実装する。設計は [`telemetry.md`](telemetry.md)（P12-01、D-092）。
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
func (a *App) Host(pattern string, h http.Handler, opts ...RouteOption)                    // Starlette の Host。Name だけ受け付ける
func (a *App) URLPathFor(name string, params map[string]string) (URLPath, error)           // Starlette の url_path_for
```

- `Registrar` は `*App` と `*APIRouter` が実装する封印インタフェースである。Go にはジェネリックなメソッドがないので、登録関数はパッケージ関数にした。
- `In` は struct（値型）とする。ポインタや struct 以外は Build エラー。入力がなければ `struct{}`。
- **名前の導出**: 関数名を snake_case にする（`readItem` → `read_item`、メソッド値 `(*H).readItem-fm` → `read_item`）。summary は `Read Item`、operationId は FastAPI と同じく `re.sub(r"\W", "_", name + pathFormat) + "_" + method`（`read_item_items__item_id__get`。`pathFormat` は convertor を除いたパス）。クロージャ（匿名関数）は名前を取れないので `fastapi.Name` が必須で、与えないと `Build()` エラーになる（メッセージに `use fastapi.Name` を含む。D-048）。
- **`RouteContext`**: `GenerateUniqueID` が受け取る有効なルート情報。`Path` は prefix 込みで convertor を含む（`/files/{file_path:path}`）、`PathFormat` は convertor を除いたもの（`/files/{file_path}`。FastAPI の `route.path_format`）、`Methods` は大文字で先頭が既定の operationId に使われる。`OperationID` は `OperationID` オプションが無いときだけ生成関数が呼ばれるので、関数には空で渡る。
- **ルート登録時の検査**（すべて `Build()` が `*BuildError` にまとめて返す。panic は WebSocket が受け付けないオプションと nil ハンドラ・nil `Registrar` だけ）:
  - パスは FastAPI の `APIRoute` と同じく登録時には `/` で始まることを要求しない。`""`（include の prefix が補う）、Webhooks の名前、callback の式（`{$callback_url}/invoices/{$request.body.id}`）を許す。`/` で始まることは、include の prefix を付けた後に**ルーティングテーブルへ入るルート**にだけ要求する（Starlette の `Routed paths must start with '/'`）。include の prefix もルートのパスも空のときは include 時のエラーになる（FastAPI の `FastAPIError`）。
  - `Status(n)` は 100〜999。ボディを持てないステータス（1xx / 204 / 205 / 304）に response model があるとエラー（`Status code N must not have a response body`）。`Out` が名前なしの空 struct `struct{}` のときは「ボディなし」（FastAPI の `-> None`）として扱い、ボディ不可のステータスでもエラーにならない。名前付きの空 struct は空オブジェクトのモデルである。
  - `Responses` のキーは `"404"` などの 3 桁、`"4XX"`、`"default"` だけ。`Model` 付きでボディ不可のキーはエラー。
  - `In` が struct でない、`Out` が `iter.Seq` / `iter.Seq2[T, error]` 以外の func や chan、HTTP メソッドが token でない、上限値が負、はエラー。
  - 同じ operationId が複数あると `Build()` が警告ログを出す（エラーにはしない。FastAPI は OpenAPI 生成時に警告する）。
- **検査の分担**（CLAUDE.md §3.7）: タグの構文エラーなど登録時に局所的に分かる誤りは panic。パスパラメータと `{name}` の不一致、プロバイダ不足、循環、スコープ違反は `Build()` が `*BuildError` にまとめて返す（依存の `In` にもパスパラメータが現れるので、パスの照合は Build でまとめて行う）。
- API ルートは GET に HEAD を自動で付けない（D-011）。`AddRoute` は Starlette と同じく付ける。`AddRoute` で methods が nil のときは、`http.HandlerFunc` なら GET（と HEAD）、それ以外の `http.Handler` なら全メソッド、空スライスも全メソッド（D-050）。`AddRoute` は `Name`・`IncludeInSchema`・`MaxBodySize`（Go の拡張。Starlette の `Route` に上限は無い）だけを受け付ける。`AddRoute` の handler には `(*http.Request).PathValue` でパスパラメータが見える。`AddRoute` は Starlette の `add_route` と同じく、ルータ自身の `Prefix` を前置しない。include 側の prefix（include の `Prefix` と、include する側ルータの `Prefix`）だけが付く。raw ルートはルータ・include の `Dependencies`・`Tags` などを継承しない（FastAPI の include は Starlette `Route` を prefix 付きパス・name・include_in_schema だけでコピーする）。

- **Mount と Host**（P2-12）。ルートと同じ登録順に並ぶ（D-013）。
  - `Mount(path, h)` の `path` は `""` か `/` で始まるもの（パラメータ可）。末尾の `/` は取り除く（`"/"` は `""` と同じでルートへのマウント）。`/sub` は 307 で `/sub/` へ（`RedirectSlashes` が有効なとき）。`h` はプレフィックスを剥がしたパスを見る（`r.URL.Path`。`http.StripPrefix` と同じく、`r` と URL のコピーを渡し、外側の層の `r` は変えない）。マウント前の完全なパスは `Request.AbsoluteURL()` に残り、`Request.RootPath()` にプレフィックスが加わる（ASGI の `scope["root_path"]`。`app_root_path` は最初のマウントが一度だけ決め、`BaseURL()` に使われる）。`h` が `*App`（sub-application）のときは `r` をそのまま渡す。`*App` は完全なパスと root path でルーティングし、ミドルウェア・例外ハンドラ・OpenAPI は親と独立。`*App` 以外の `h` には `PathValue` でマウントパスのパラメータが見える。
  - **sub-application の Build と lifespan**: 親の `Build()` はマウントされた `*App`（`Host` の `h` も同じ）の `Build()` も呼び、定義エラーをマウントパス付き（`mounted app at "/s": ...`）で集約して返す（fail fast。sub-app 自体は独立で、親はその Build 結果を参照するだけ）。親は sub-app のルータ（include 先を含む。入れ子の sub-app も）を購読するので、後から sub-app に登録すると親の次の `Build` / リクエストが再コンパイルする（callback ルータは購読しない）。自分自身のマウント、および自分がマウントした App 経由での循環は Build エラー。型付き nil の `*App` は panic。**親の `Startup` / `Shutdown` は sub-app の lifespan を起動しない**（Starlette の Mount と同じ）ので、必要なら呼び出し側が `sub.Startup(ctx)` / `sub.Shutdown(ctx)` を呼ぶ。リクエストの `State` は親の lifespan state のコピーで、親に state が無いときだけ sub-app 自身の lifespan state が使われる。
  - `Host(pattern, h)` は Host ヘッダ（ポート除去、ASCII の大文字小文字を無視、不正な値は不一致）で選ぶ。パスは見ず、`h` は `r` をそのまま受け取る。パターンのパラメータは path parameter になる。
  - `Mount` / `Host` は `Name` だけを受け付ける。ルータの `Prefix` は付かず（Starlette の `router.mount` と同じ）、include 側の prefix だけが付く。include の prefix 付きの `Host` は、FastAPI と同じく、prefix に `h` をマウントしたルータで配信する。
  - 不正なパス・ホスト、パラメータ名の重複、未知の convertor は `Build()` のエラー。nil ハンドラと `Name` 以外のオプションは panic。
- **URL 生成**（P2-12）。`URLPathFor(name, params)` は登録順に最初に一致したものを返す。名前はルートの名前（`Name` か導出名）で、パラメータはパスのパラメータと**完全に一致**しなければならず、値は convertor が検査・整形する（拒否は `*PathParamError`）。名前付きマウント `m` は `"m"`（パラメータ `path` にマウント以下のパス）と `"m:child"`（`h` が `*App` のとき、その中を探す）を受け付け、名前なしのマウントは名前をそのまま通す。Host は同様に、パターンから作ったホストを `URLPath.Host` に入れる。見つからないときは `*NoMatchFoundError`（メッセージは Starlette と同じ。パラメータ名は map に順序がないのでソートして並べる）。戻り値の `URLPath`（Starlette の `URLPath`）は `Path`、`Host`、`Protocol`（`"http"` / `"websocket"` / `""`）を持ち、`MakeAbsoluteURL(base URL)` で絶対 URL にする。`Request.URLFor` / `WebSocket.URLFor` は Host ヘッダ由来の URL を作るので（Starlette と同じ）、外へ出す URL には `TrustedHost` ミドルウェアを併用する。名前は、リクエストが最初に入ったルータ（Starlette の `scope["router"]`）で名前を探し、トップレベルの app の root path の `BaseURL()` に連結する。このため sub-application のルートは、その中のハンドラからも `"mount:name"` で引く。`Name("")` は名前なしと同じ（Starlette の `Mount(name="")` は空文字列という名前を持つ。docs/compat.md）。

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
| `file:"name"` / `file:"name,optional"` | `File()` / `UploadFile` | `*UploadFile` / `[]*UploadFile` / `[]byte` / `[][]byte` | snake_case。**既定で必須**（FastAPI の `file: UploadFile`）。`,optional` で任意（`UploadFile \| None = None`）。`*[]byte` のようなスライスへのポインタは §4.2 のとおり任意（D-049） |
| `depends:"opts"` | `Depends()` | 任意（§5） | — |
| `security:"s1 s2,opts"` | `Security(scopes=[...])` | 任意（§5） | — |

- `depends` / `security` のオプションはカンマ区切りで `nocache`、`scope=function|request|lifespan`、`max_concurrency=N`。`security` はスコープを空白で区切り、その後ろにカンマでオプションを続ける。
- **form の union モデル**（P2-17。FastAPI 0.168 の `Annotated[Person | Company | None, Form(discriminator="kind")]`）: `form:""`（名前なし）で型が struct 2 つ以上の `fastapi.UnionN`（`*` で省略可）のフィールドは、フォームの中から自分のフィールドで読み直して選ぶ form model になる。``Contact *fastapi.Union2[Person, Company] `form:"" discriminator:"kind"` ``。判別子なしなら smart（エラーの loc はモデルの型名）。null 可のとき、どのモデルのフィールドも送られていなければ nil。複数あるとき、普通の form フィールドと同居できる。詳細は union.md 付録 E。
- **param model**（名前を空にした `query:""` / `header:""` / `cookie:""` / `form:""` の struct）のメンバー名は、`json` タグの名前、なければ snake_case とする（pydantic のフィールド alias に相当）。header model のメンバー名は、フィールド名から導出した名前（`json` タグがないとき）にだけ `_` を `-` に変える。`json` タグで明示した名前は変更しない（FastAPI の `alias == name` のときだけ `convert_underscores` が効く条件に対応する）。
- **`arg` タグ**（GraphQL / gRPC の入力。graphql.md §8.2.6）は REST では読まない。ソースタグと併記したフィールド（`query:"first" arg:"first"`）は REST では `query` として働く。**ソースタグなしの `arg` フィールド**（制約タグを付けてよい）は GraphQL・gRPC の引数で、REST のルート・WebSocket ルート・プロバイダの `In`・struct 依存にあると Build エラー（`the arg tag is only valid in GraphQL and gRPC inputs`）。REST と共有するなら `query` などを併記する。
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
| `enum:"a,b"` | `Literal["a","b"]` | D-027 D2。**文字列ソース（path / query / header / cookie / form）の値は pydantic では `str` なので、`Literal[1]` は `"1"` を受け付けない。** int / uint / float / bool に `enum` を付けた型を文字列ソースのパラメータに使うと常に `literal_error` になる（pydantic と同じ挙動）。P2-06 のパラメータコンパイラは `(*schema.Type).LiteralNeverMatchesString()` でこれを検出し、Build 時に診断を出す（body の JSON 値には影響しない） |
| `items_gt` `items_ge` `items_lt` `items_le` `items_multiple_of` `items_min_length` `items_max_length` `items_pattern` `items_enum` | `list[Annotated[int, Field(ge=1)]]`、`list[Literal["a","b"]]`、`dict[str, Annotated[int, Field(gt=0)]]` | 上の制約キーに `items_` を付けると、スライス・配列の**要素**、map の**値**にかかる（P1-15）。`[]*int` / `[]Opt[int]` のポインタ・`Opt` は透過する。`items_enum:"a,b"` は要素の `Literal`。1 段だけ（`items_items_gt` は `Build()` エラー。要素の要素に制約が要るときは、内側の型に名前を付けて `Validate` を持たせる）。スライス / 配列 / map 以外（スカラー、`[]byte`、struct）に付けると `Build()` エラー。要素の型に合わない制約（`[]string` に `items_gt`）も同じ。自身の長さ（`min_length` / `max_length`）と併用でき、リスト自身の検査が先、要素のエラーは `loc` に添字（map は値のキー）が付く。JSON Schema は `items`（map は `additionalProperties`）に出る。`items_discriminator` は無い（union のメンバーの印で足りる。D-055）。繰り返しクエリパラメータにも効く（`[]int` に `items_ge:"1"` なら `?n=0` が `greater_than_equal` で `loc` は `("query","n",0)`）。非 string の `items_enum` を文字列ソースのパラメータに付けると、`enum` と同じく `LiteralNeverMatchesString` で `Build()` エラー |
| `format` | `json_schema_extra={"format": ...}` 相当 | OpenAPI の format 注記（`password` など）。**`[]byte`（ポインタ・`Opt`・スライス・map の値を含む）に付けた `format:"base64"` / `format:"hex"` は format 注記ではなく（JSON Schema の `format` としては出さない）、そのメンバーの bytes の JSON 表現（pydantic の `val_json_bytes` と `ser_json_bytes` を両方向に同じ値で設定したもの。P5-10）**。メンバー単位の指定で、モデル全体には §4.3 の `val_json_bytes` / `ser_json_bytes` を使う。bytes を含まない型では普通の format 注記のまま |
| `default` | `= value` | スカラーは入力と同じテキスト表現、合成型は JSON |
| `required` | default なし | ポインタ / `Opt[T]` を必須にする（下表） |
| `title` `description` | 同名 | |
| `examples` | `examples=` | JSON 配列 |
| `deprecated` | `deprecated=True` | ブール |
| `hidden` | `include_in_schema=False` | ブール |
| `openapi_examples`（**提案・未実装**） | `openapi_examples=` | 名前 → Example の JSON オブジェクト。当面は `ParameterExamples` / `BodyExamples` オプション（§8.3） |

- **ブール値のタグ**は、値が `""` か `"true"` なら真、`"false"` なら偽、それ以外は panic。`deprecated:""` のように存在だけで真になる。
- **ユニオンのタグ（P1-17 で実装。要確認 Q-11）**: `discriminator:"pet_type"`（使用箇所）、`discriminator:""`（メンバー側の判別フィールドの印。`enum` タグが必須）、`discriminator:"-"`、`union_mode:"left_to_right"`（`smart` は既定の明示）。union のフィールドに制約タグは付けられない（`Build()` エラー）。`UnionN` は値型なので必須かどうかは既存の行（`T`）に従い、`*UnionN` / `Opt[UnionN]` は null 許容。詳細は [`union.md`](union.md) §3.2。
- **必須かどうか**:

| Go の型 | `default` | `required` | 必須 | スキーマ |
|---|---|---|---|---|
| `T`（ポインタでない。スライスを含む） | なし | — | 必須 | `T` |
| `T` | あり | — | 任意 | `T` + `default` |
| `*T` | なし | なし | 任意（nil） | `anyOf: [T, null]`（`default: null` は FastAPI が除去） |
| `*T` | なし | あり | 必須（null 可） | `anyOf: [T, null]` |
| `*T` | あり | — | 任意 | `anyOf: [T, null]` + `default` |
| `Opt[T]` | なし | なし | 任意（未設定 / null / 値） | `*T` と同じ |
| `Opt[T]` | あり（null でない） | — | 任意（未設定は既定値を持つ。未設定 / null / 値のうち null は不可） | `T` + `default`（Python の `x: T = d` と同じ。null は 422） |

- **`Opt[T]` と部分更新（P2-16。FastAPI の "Body - Updates"）**: 未設定 / null / 値を区別して束縛する（JSON のキーが無い = 未設定、`null` = null、値 = 値。ネストした struct、`[]T`、`*T`、`map` の中の `Opt` も同じ）。`default` タグを持つ `Opt` は、入力にキーが無いと既定値を持つが**セットされない**（`IsSet()` が偽、`Get()` は既定値と true を返す。pydantic の `model_fields_set` に既定値は入らない）。この「既定値を持つが未設定」の状態は `exclude_unset` で省かれ、`FieldsSet` に載らず、`ApplyPatch` でコピーされない。`default` が null でない `Opt` は null を受け付けない（`tax: float = 10.5` は `float_type` の 422）。`default:"null"`（`*T` も同じ）か `default` なしの `Opt` は `T | None` で、null がデフォルトである。未設定で null でない `default` を持つ `Opt` は、Go で組み立てた値でもシリアライザが default の値を出す（`Item{Name: Some("x")}` は pydantic の `Item(name="x")` と同じ出力）。要素の型が null を受ける `Opt`（`Opt[any]`、`Opt[*T]`）は、default があっても null を null として set にする。
- **default 状態の落とし穴**: `IsSet()` は false だが `Get()` は ok=true で default を返し、`IsZero()` は false である。default 状態の `Opt[float64]` と `Some(10.5)` は `==` / `reflect.DeepEqual` で等しくない（状態が違う）。値は `Get()` で比べる。default 状態の値を encoding/json で出力して読み戻すと set になる（JSON では区別できない）。`ApplyPatch` は浅いコピーで（dst は src のスライス・マップ・ポインタを共有する）、ロックもしない。共有ストアには呼び出し側がロックをかける。`Null` は型引数を推論できない（`fastapi.Null[string]()`）。
- `fastapi.Some` / `fastapi.Null` / `fastapi.FieldsSet(v)`（`model_fields_set` 相当。`Opt` のメンバーだけを追跡する）/ `fastapi.ApplyPatch(&stored, patch)`（`stored.model_copy(update=patch.model_dump(exclude_unset=True))` 相当。セットされた `Opt` を浅くコピーし、それ以外は変えない）/ `fastapi.ApplyPatchFrom(&dst, src)`（型が違うモデルへ、名前で対応づけて適用する。null は nil / ゼロ値）。`Patch` はルート登録の名前なので `ApplyPatch` にした（`schema.ApplyPatch` / `schema.ApplyPatchFrom` は同じ関数）。`response_model_exclude_unset` は `Opt` のメンバーだけを省く（それ以外のメンバーは常に出力する）。

### 4.3 モデル単位の設定

モデル（body の struct、param model）全体の設定は、ブランク識別子のフィールドにタグで書く。Go には docstring も `model_config` もないため、宣言 1 か所で済むこの形にした。

```go
type FilterParams struct {
	_     struct{} `extra:"forbid" description:"Filters for the item list"`
	Limit int      `json:"limit" default:"100" gt:"0" le:"100"`
}
```

- 使えるキー: `extra:"forbid|allow|ignore"`（`model_config["extra"]`）、`title`、`description`（docstring）、`examples`、`val_json_bytes:"utf8|base64|hex"` / `ser_json_bytes:"utf8|base64|hex"`（`model_config["val_json_bytes"]` / `["ser_json_bytes"]`。P5-10）。
- **bytes の JSON 表現（P5-10。FastAPI の "JSON with Bytes as Base64"。`examples/json-base64-bytes`）**: `[]byte` は既定では JSON 文字列の UTF-8 バイト列（`utf8`。UTF-8 でないバイト列の出力はエラー）。`val_json_bytes:"base64"` なら入力の文字列を base64 として読み、`ser_json_bytes:"base64"` なら出力を base64 にする（`hex` も同様）。モデルの `[]byte` メンバー（`*[]byte`、`Opt`、`[][]byte`、`map[string][]byte` の中も）に効き、メンバーの型が struct なら**入らない**（その struct のモデル設定に従う。pydantic と同じ）。出力は URL-safe base64（`-` `_`、パディングあり）、小文字の hex。読むときは URL-safe と標準の両アルファベットを受け付け、パディングは省略してよい（pydantic-core の `base64` クレートの `Indifferent`）。読めない文字列は 422 `bytes_invalid_encoding`（`Data should be valid base64: Invalid symbol 32, offset 3.` のように、Rust の `base64` / `hex` クレートの文言と offset をそのまま再現する。offset は UTF-8 のバイト位置）。`min_length` / `max_length` は**デコード後**のバイト数にかかる。JSON Schema は FastAPI の `GenerateJsonSchema.bytes_schema` どおり、`{"type":"string","contentMediaType":"application/octet-stream"}` に、リクエスト（validation）スキーマでは `val_json_bytes` が base64 のとき、レスポンス（serialization）スキーマでは `ser_json_bytes` が base64 のときだけ `"contentEncoding":"base64"` を足す（hex では足さない）。素の pydantic 側（`WithFastAPIBytes` なし）は `ser_json_bytes` が base64 なら `format: base64url`、それ以外は `binary`。`default` タグの値は bytes そのもの（モードに関係なく base64 や hex として読まない）。
- encoding/json はブランクフィールドを無視するので、シリアライズに影響しない。

### 4.4 フック

| インタフェース | 用途 | pydantic |
|---|---|---|
| `schema.Validator`（`Validate() error`） | モデルや名前付きスカラーの事後検証。素の error は `value_error`（`"Value error, <msg>"`）、`*schema.CustomError` は独自の type / msg | `model_validator(mode="after")`、`AfterValidator` |
| `encoding.TextUnmarshaler` | 文字列から独自スカラーを作る | `BeforeValidator` 相当 |
| `json.Marshaler` / `json.Unmarshaler` | 尊重する | — |
| `schema.Enum`（`EnumValues() []any`） | Enum 型（`$defs` に入る） | `Enum` |

JSON Schema をカスタマイズするフック（`schema.JSONSchemaer` / `schema.JSONSchemaExtender`）は §2.2 のとおり。

**JSON Schema の生成**（`schema.JSONSchema(t, mode, opts...)`、`schema.NewSchemaGenerator(opts...)`）は pydantic の `GenerateJsonSchema` と同じ構造・同じキー順を出す。`JSONSchema` は 1 つの型の自己完結したスキーマ（`$defs` 付き、全キーソート）、`SchemaGenerator` は FastAPI の `get_definitions` と同じく複数の (型, モード) を 1 つの生成器に渡して `$defs` を共有する。`Add` が返すスキーマの `$ref` は `Definitions()` が最終的な名前に書き換える。**全ての `Add` の後に `Definitions()` を呼び、その後でルートを読む・加工する**（加工には `Object.Clone()` で深いコピーを取る。`Definitions()` の前に加工したものは正しく書き換わらないことがある）。`Add` / `Definitions` が一度失敗した生成器は未定義の状態なので、以後は最初のエラーを返して何も受け付けない（破棄して作り直す）。

- 整数フィールドの `ge:"1.0"` のような小数形の境界は、pydantic と同じく書かれたまま（`minimum: 1.0`）出す。検証側は整数に正規化する。
- `$defs` の名前は pydantic のアルゴリズムの移植で決まる（規則の全体は [`schema-naming.md`](schema-naming.md)。P1-14 で確定）。名前の素（`Title` / `ShortName` / `QualifiedName`）だけを `schema.Namer` で差し替えられる（既定は `DefaultNamer`: 型名、generics は `Page[Item]` → `Page_Item_`（型引数は Python 風に表示）、同名は import path で修飾（型引数の型も修飾するので、`Page[a.Item]` と `Page[b.Item]` の番号は出会う順に依存しない）、同名同パスは出現順の `__1`、`__2`）。
- validation と serialization でスキーマが異なる型だけが `Item-Input` / `Item-Output` に分かれる。組み込みの型では差が出ず（pydantic の差の原因である Decimal / computed field / `PlainSerializer` などが Go に無い）、**差を生むのは `JSONSchemaer` / `JSONSchemaExtender` がモードで返す値を変えたとき**、および再帰型を両モードで使うとき（自己参照の名前が違うため pydantic でも分かれる）である。判定は個別の規則ではなく、pydantic と同じく全定義の等価比較で行う。
- `*T` / `Opt[T]` は `anyOf: [T, {"type":"null"}]`、必須でない `*T` は `default: null`（FastAPI の出力段が除去する）。名前付き struct と Enum は `$defs` に入り、フィールドは `$ref`（+ `default` などの兄弟キー）。名前のない struct はその場に展開する。名前付きの slice / map / 配列が自分自身を含む（`type Tree map[string]Tree`）ときは、再帰モデルと同じく `$defs` に入れて `$ref` にする（pydantic の再帰型エイリアスと同じで、定義に title は付かない）。`[N]T` は `prefixItems` + `minItems` / `maxItems`（N が 1024 を超える、または入れ子を含めたスキーマの大きさ（N × 要素のノード数）が 4096 を超えると `items` + `minItems` / `maxItems`）。
- `default:"1"` を付けた float フィールドの default は、タグの文字が整数なら整数（Python の `x: float = 1` と同じ `1`）、`1.0` なら `1.0`。
- `[]byte` は pydantic の `{"type":"string","format":"binary"}`。FastAPI の `{"type":"string","contentMediaType":"application/octet-stream"}` にするには `WithFastAPIBytes()`。固定幅整数の範囲は既定では出さない（Python の int に範囲はない）。`WithIntegerRanges()` で `minimum` / `maximum` を出す。
- FastAPI 固有の後処理（数値の float 化、`description` の `\f` 切り詰め、パラメータ最上位の title、`None` の除去、`Schema` モデルのキー順）は `openapi` の段で行う。

### 4.5 リクエストのバインド（P2-06 / P2-07。実装は `internal/params/bind*.go`。P2-23 で移した）

入力 struct の構築は FastAPI の `request_params_to_args` / `request_body_to_args` と同じ規則で行う。期待値は実物の FastAPI から作った golden（`core/testdata/bind_golden.json.gz`、生成は `core/testdata/gen_bind_golden.py`。2925 リクエスト）で検証している。

- **エラーは集約**し、順序は path → query → header → cookie → body（宣言順）。`missing` の `input` は null（param model のメンバーだけは、モデルの入力 object）。
- **値の選び方**: query / form は最後の値、header は先頭の値、スライスは全部。form では空文字と空のファイル入力（ファイル名なし・サイズ 0）を「無い」として扱う（必須なら `missing`、そうでなければ既定値）。path / query / header / cookie の値が `""` でも「ある」（form だけが違う）。
- **param model**: メンバーの値とリクエストの残りのキー（extras。FastAPI と同じく**兄弟パラメータの名前も extras に数える**）を 1 つの順序付き object にして struct デコーダで検証する。`extra:"forbid"` は `extra_forbidden`（loc は実際のヘッダ名・キー）。`*Model` は、リクエストがメンバーの名前を含むか、モデルが extra を許す（allow / forbid）ときリクエストに何か含まれるときだけ作る。header model のエラーの順序は、net/http がヘッダの到着順を保たないため、Host の次に名前順になる（`docs/compat.md`）。
- **body**: 空の body は「未定義」。`application/json` と `application/*+json`（`email.message` と同じ型の読み方）は JSON として解析し、それ以外は生のバイト列（`[]byte` / `string` の body パラメータはそれを受ける）。Content-Type が無い（または空）ときは `strict_content_type`（既定 true）なら解析せず、false なら JSON として解析する。JSON の構文エラーは 422 の `json_invalid`（`loc: ["body", 文字位置]`）を**他の検証より前に 1 件だけ**返し、UTF-8 でない・深すぎる・巨大整数は 400 `There was an error parsing the body`。
- **埋め込み**: body パラメータが 1 つで埋め込みでなければ body 全体が値。複数、`embed`、またはルートが埋め込む（`embedBody`）なら body は object で、各パラメータは自分の名前のメンバーを取る。object でない body（null、配列、文字列、数値）はすべてのパラメータが `missing`。
- **失敗の分類**（`params.BindInput` の戻り値）: `*params.BodyJSONError`（422、1 件）、`*HTTPException` 400（解析できない body、form の上限超過は Starlette の文言）、`*http.MaxBytesError`（413。P5-02 で `MaxBodySize` が仕込む `*limitError`。`errors.As` で `*http.MaxBytesError` が取れ、`HTTPException(413)` を包む）、`ErrClientDisconnect` を包んだエラー（リクエストを中止）。multipart/form-data は `internal/multipart` で解析する（P5-01。下の「form と file」）。
- **form と file（P5-01）**: 期待値は実物の FastAPI の golden（`core/testdata/form_golden.json.gz`、生成は `core/testdata/gen_form_golden.py`。482 リクエスト（複数の ASGI メッセージにまたがる本文を含む））と、multipart を本物の `Request.FormData` に通す `bind_golden`。`Request.FormData()` が urlencoded と multipart の両方を `internal/multipart`（python-multipart の状態機械の移植）でストリーム解析する。上限は App → ルータ → include → ルートの各レベルの `MaxFormFields` / `MaxFormFiles` / `MaxFormPartSize` を**キーごとに独立して**内側優先で重ね（同じレベルの組では include の呼び出しよりルータ自身の指定が勝つ。FastAPI の `{**include, **router}` と同じ）、未設定は Starlette の既定（1000 / 1000 / 1 MiB）。超過・境界なし・不正な multipart は `HTTPException` 400 で、本文は Starlette の文言（`Too many fields. Maximum number of fields is N.`、`Too many files. ...`、`Part exceeded maximum size of NKB.`、`Field exceeded maximum size of NKB.`（N は `上限/1024` の整数除算）、`Missing boundary in multipart.`、`Invalid multipart data.`、`The Content-Disposition header field "name" must be provided.`）。`*UploadFile` は 1 MiB まで（ちょうど 1 MiB はメモリ）メモリ、超えると無名の一時ファイルに退避し、`Request.Close()` / リクエスト終了時（バックグラウンドタスクがあればその後）に閉じる。解析済みのファイルはコピーせずに `UploadFile` が引き取る。ファイル名とヘッダは Starlette と同じ（UTF-8、失敗したら latin-1。ヘッダ値は latin-1 読み）。`FormData()` は route が form パラメータを持たなくても route の上限を使う（FastAPI は `request.form()` の既定値）。
- **form と file の資源の予算（警告）**: フォームは依存（セキュリティを含む）の解決**より前**に解析されるので、未認証のクライアントでもサーバにアップロードを spool させられる（ファイル 1 つにつきメモリ最大 1 MiB、超えると一時ファイルと開いた fd を 1 つ。1 リクエストで最大 `MaxFormFiles` 個の fd とそのディスク）。既定は Starlette と同じ 1000 ファイル / 1000 フィールド / 1 MiB（テキスト part）で、ファイル 1 つの大きさには上限がない。アップロードを受けるルートでは `MaxFormFiles` / `MaxFormFields` を下げ、リクエスト全体を `MaxBodySize` で縛る（§9「リクエスト本文の上限」）。`MaxBodySize` の既定は FastAPI と同じ「無制限」のまま（D-073）。公開サーバ向けの安全な値は opt-in の `fastapi.SafeLimits()`（§9「`SafeLimits()`」）でまとめて設定できる。
- **form と file のエラーと後始末**: spool の I/O 失敗（一時ファイルを作れない、ディスクや fd の不足）はクライアントには 400 `There was an error parsing the body`（FastAPI と同じ）だが、原因は `srverr` の Reporter（無ければ slog）に報告する。クライアント由来の不正な multipart（`*multipart.Error`）は報告しない。ハンドラが自分で `FormData()` を呼んだフォームのファイルも、リクエストのものとして Background タスクの後に閉じる。例外（422 など）で終わるルートでも、ファイルは request スコープの cleanup の後、例外ハンドラが応答した**後**に閉じる（FastAPI と同じ。§5.2.3）ので、カスタムのハンドラは `RequestValidationError.Body` の `UploadFile` を読める。`UploadFile.Filename` はクライアント供給の信頼できない入力なので、パスにそのまま使わない（`examples/request-files` の `SaveUpload`）。
- **契約（P2-08 / P3）**: `params.BindInput` は 1 つの dependant の media・埋め込みで動く。依存ツリー全体の body パラメータから `media` と `shouldEmbedBody` を計算する処理は `depgraph.CompileGraph` が持つ（`Graph.Media`・`Graph.EmbedBody`。P2-24 で移した）。**本文はルートで 1 回だけ読み（`readBody` は `internal/params` の未公開関数）、依存ごとに `params.BindInputWith` を呼ぶ**のは P3-03（ソルバ）で結ぶ。FastAPI は本文を依存の解決より前に読むので、body の 400 / `json_invalid` が依存のエラー（401 など）より先に出る順序を P2-08 / P3-03 が守る。
- **本文は上限なしで全読みする**（`BodyBytes`）。`MaxBodySize`（P5-02。§9「リクエスト本文の上限」）を指定したアプリ・ルートでは、本文はリクエスト本文の差し替え（`*bodyLimiter`）を通して読まれるので、`BodyBytes`・`Stream`・`FormData`・`io.ReadAll(r.Body)` のすべてに上限が効く。指定が無いときは無制限なので、サーバ側（uvicorn の設定）かリバースプロキシで守る必要がある。
- **検証エラー数の上限は設けない**（FastAPI と同じ）。巨大な配列の全要素が不正なときのメモリは body の上限（`MaxBodySize`）とデコーダ側の対策（P5-02 / P13 で決める）に委ねる。
- **リスト要素**: `Validate()` フックは要素ごとに独立に実行する（`?ns=3&ns=x` は要素 0 のフック失敗と要素 1 の `int_parsing` の両方を報告。`Opt[[]T]` と固定長配列も同じ）。form のリスト値にファイルが混ざると、そのファイルは位置（`["body", name, idx]`）に型エラー（`int_type` / `string_type` など、フィールド型に応じた pydantic の `*_type`）になり、周りのテキスト値の変換エラーも同じ位置で報告する。ファイル名が空でサイズ 0 の入力は「無い」扱い（実際の multipart パーサは空のファイル名を空のテキスト値にする）。

---

## 5. 依存性注入

### 5.1 登録

```go
func Provide[T, In any](r Registrar, fn func(ctx context.Context, in In) (T, error), opts ...ProvideOption)
func ProvideWithCleanup[T, In any](r Registrar, fn func(ctx context.Context, in In) (T, Cleanup, error), opts ...ProvideOption)
func ProvideValue[T any](r Registrar, v T)
func ProvideSecurity[T any](r Registrar, s SecurityScheme[T], opts ...ProvideOption)

type Cleanup func(ctx context.Context, err error) error

func ProvideScope(s Scope) ProvideOption   // 既定のスコープ
func ProvideMaxConcurrency(n int) ProvideOption   // プロバイダ単位のセマフォ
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
- **キーは厳密な型である**（`reflect.Type` の一致）。`T` と `*T`、interface とその実装型、同じ基底型を持つ名前付き型はすべて別のキーで、暗黙には解決しない。`Provide` が `User` を返しているのにフィールドが `*User` だと、`no provider for type *User` の Build エラーになる。`Provide` が `*pgStore` を返しているのにフィールドが interface `Store` でも同じである。回避策は次のとおり。
  - フィールドの型に合わせた型を返す（interface を要求されるなら、interface 型を返す `Provide[Store, In]` を書く: `func(ctx, in) (Store, error)`）。
  - 別の意味の依存は名前付き型にする（`type AdminUser User`）。
  - 欠落エラーには「近い型」のヒントが付く（`T` ⇄ `*T`、interface ⇄ それを実装する登録済みの型、同じ基底型の名前付き型。最大 3 件）: `did you mean *pgStore? (registered: *pgStore; ...)`。
- **Override はテスト用**である。本番で登録しているプロバイダや struct 依存を差し替える用途に限り、プロバイダが無い型を Override だけで満たす使い方に頼らない。Build は Override を見て通すので、`ClearOverride` の後（または Override が無い環境）では実行時に未解決になり、リクエストは 500 になる（ログに型名を出す。実行は P3-03）。また Build の後に追加した Override の `In` が要求する型は Build では検査されず、リクエストで解決するときに初めて分かる。
- **実行順**: フィールドの宣言順。サブ依存を先に解決してから自分のパラメータを検証する（FastAPI と同じ）。パラメータの検証エラーは集約して最後に 422 にする。プロバイダが返した error はその場でリクエストを止める（FastAPI の「依存が送出した例外」と同じ）。
- **キャッシュ**: リクエスト単位で `(T, スコープを使うならソート済みの security scopes, 計算済みスコープ)` をキーにする。`depends:"nocache"` / `UseCache(false)` は参照を飛ばす（結果は未登録のときだけ保存。FastAPI と同じ）。
- **スコープ**: 実効スコープは「使用箇所のタグ / `DepScope`」→「`ProvideScope`」→「計算値（Cleanup を返すなら request、それ以外はなし）」の順。検証規則（Build エラー）は FastAPI の `DependencyScopeError` と同じ。
  - lifespan の依存は lifespan の依存だけに依存できる。パラメータ（path / query / header / cookie / body）と注入型（`*Request`、`SecurityScopes` など）も持てない（FastAPI の `get_dependant`: lifespan 依存の引数はすべて `scope="lifespan"` の Depends でなければならない）。`ProvideValue` / `OverrideValue` の値は解決するものがないので例外として許す。`ProvideSecurity` はリクエストを読むので lifespan にできない。
  - Cleanup を持つ依存（`ProvideWithCleanup`、`CleanupHook` を実装する struct 依存）の計算済みスコープが request のとき、**明示的に** function スコープ（使用箇所のタグ / `DepScope`、または依存側の `ProvideScope`）の依存には依存できない。計算値だけが function の依存（なし）は対象外（FastAPI は `Depends(scope=...)` の明示値だけを見る）。ハンドラ自身は function スコープで、何にでも依存できる。
  - lifespan と nocache は併用できない（`Depends(scope="lifespan")` は `use_cache=True` が必要）。`max_concurrency` は 1 以上（タグの構文エラー）。
  - `Override` は、置き換える `Provide` が宣言した `ProvideScope` を、自分で宣言しなければ引き継ぐ（lifespan の依存をテストで差し替えても lifespan のまま）。
- **max_concurrency**: `ProvideMaxConcurrency(n)` はプロバイダ単位（App ごとに全ルートで 1 つのセマフォ）。タグの `max_concurrency=N` はフィールド宣言単位（struct 型 + フィールド番号で 1 つ）、`Dep[T](DepMaxConcurrency(n))` は `Dep` 呼び出し単位。FastAPI の「`Depends` オブジェクト単位」に対して、タグの宣言 1 か所が `Annotated` エイリアス 1 つに当たる。
- **Cleanup の意味論**: `err` は現在のエラー（成功なら nil）。非 nil を返すとそれが現在のエラーを置き換える（例: ドメインエラーを `*HTTPException` に変える）。nil を返しても現在のエラーは変わらない（**エラーを握りつぶせない**）。function スコープは送信前、request スコープは送信後に LIFO で実行する。送信後のクリーンアップのエラーはレスポンスを変えられないのでログに出す。

### 5.2.1 コンパイル済みグラフ（P3-02。実装は `internal/depgraph/graph.go`。ルートからの入力は `core/di_graph.go`）

`depgraph.CompileGraph` はルートごとに依存グラフ `depgraph.Graph` を作る（FastAPI の `get_dependant` が作る `Dependant` の木に当たる。入力は `App.depRoute(rr)` が詰める `depgraph.Route`）。`Build()` は全ルートのグラフを**検査のためにコンパイルして捨てる**（`resolvedRoute.graph` に残るのは Build の検査用の `resolvedRoute` だけで、ディスパッチは自分の `resolvedRoute` を作るので request 経路では使えない）。request 経路はルート計画（`core/pipeline.go`）で自分の `rr` に対して `depgraph.CompileGraph(a.depRoute(rr))` を呼び、Override の世代（`OverrideStore.Generation()`）が変わったら作り直す。ソルバ（P3-03）は型の解決・タグの読み取り・スコープの判定をリクエストで行わず、このグラフをたどるだけにする。

- **ノード**（`depgraph.Node`。`Kind` は `NodeFunc` / `NodeValue` / `NodeSecurity` / `NodeStruct` / `NodeRoot`）は 1 つの依存: プロバイダ / override（`func`）、固定値、セキュリティスキーム、struct 依存、ルート自身（`NodeRoot`）。持つもの: 型キー（`Typ`）、`Dep`（`In` のパラメータ。`params.Dependant`）と `Edges`（サブ依存）、宣言スコープと計算済みスコープ（`Scope` / `Computed`）、Cleanup の有無（`Cleanup`）、`nocache` か（`UseCache` が false）、OAuth2 scopes（親から継承。`Scopes`）、キャッシュキー（`Key`）と密なキャッシュスロットの番号（`CacheSlot`）、`Concurrent` / `MaxConcurrency`。
- **辺**（`depgraph.Edge`）は 1 回の使用: `depends` / `security` フィールド、または `Dependencies(...)` の要素（値は捨てる）。持つもの: 行き先のノード（`To`）、フィールド（`Ref`。`params.DepRef`）、使用箇所のスコープ（`Scope`）・`nocache`（`NoCache`）・scopes（`Scopes`）・`max_concurrency`（`MaxConcurrency`。宣言単位のキーは `Limit`）。
- **ルートの辺の順序**: `Dependencies` の要素（app → 親ルータ → include → ルータ → ルートの順。FastAPI の `get_parameterless_sub_dependant` を先頭へ挿入）、次に入力 struct のフィールドの宣言順。`Graph.Nodes` は各ノードを 1 回ずつ、依存先が依存元より前に来る順（深さ優先・宣言順の後行順）に並べた**走査用の一覧**（lifespan ノードの収集、OpenAPI、検査用）で、実行計画ではない。
- **解決（ソルバの契約。Q-02）**: FastAPI は依存を**使用ごとに**再帰解決し、キャッシュ済みの依存でもそのパラメータを毎回 bind して検証エラーを使用ごとに報告する（`solve_dependencies`、`utils.py`）。ソルバは `Nodes` を 1 回ずつ走らせず、`Root` から**辺を深さ優先・使用ごとに**たどり、使用ごとに `Node.Dep` を `params.BindInputWith` で bind する。キャッシュは `Graph.CacheSlots` 個のスロットの配列で、`Node.CacheSlot` で引く（同じキーのノードは同じスロット）。キャッシュ済みノードはスロットが空なら実行して埋め、`nocache` ノード（同じキーの別ノード）は毎回実行してスロットが空のときだけ埋める。どのノードが先に空のスロットに当たるかは辺の使用順で決まり `Nodes` の添字では決まらないので、`Concurrent` で兄弟を並列に解決するときもスロットは 1 つの保護されたセルとして扱い、使用順は辺から取る。
- **共有**: キャッシュキー（型、提供元のプロバイダ、scopes を使う依存ならソート済み scopes、計算済みスコープ）が同じなら、どの経路から来ても 1 ノード。`nocache` の使用は同じキーを持つ別ノードになる。scopes を使う依存とは、自分が `security` タグを受ける、`SecurityScopes` を注入する、セキュリティスキームである、またはそれらに依存する依存（FastAPI の `_uses_scopes`）。scopes は親から子へ伝わり（親の scopes、続いて自分の scopes のうち未登録のもの）、`SecurityScopes` の注入値になる。
- **ルート全体の入力**: `Graph.Params` は全ノードの path / query / header / cookie（param model はメンバーに展開）と body を平坦化したもの（`get_flat_dependant`）。`Graph.EmbedBody`（`_should_embed_body_fields`）と body の種類 `Graph.Media` はここで決め、`(*Graph).BindOptions()` が `params.BindOptions` の `EmbedBody` / `LenientContentType`（`StrictContentType(false)`）を返す。body は 1 回だけ読み、全ノードの `Dep` に渡す。
- **検査**（すべて `Build()` がまとめて返す。同じ問題を複数のルートが踏んでも 1 件にまとめ、ルートを最大 5 件示す）: 提供元の無い型（P3-01）、**循環**（`dependency cycle: *A -> *B -> *A`。同じ循環はどこから入っても同じ文言）、スコープ違反（§5.2 のスコープ）、`Dependencies` に零値の `Dependency` を渡した、使用箇所の不正なスコープ、プロバイダの `In` を binder がコンパイルできない（`Dependant.Prepare` の失敗）。
- **キーに提供元を含める理由**: 同じ型でもルータごとに別のプロバイダに解決されうる（FastAPI のキーは関数なので提供元が違えば別キー）。lifespan の依存を全ルートにわたって集めて 1 回だけ起動する（P3-05）ときは、`Node.Key`（提供元を含む）で dedupe すれば、同じ型の別プロバイダが衝突しない。
- **override と再コンパイルの契約**: グラフはコンパイル時点の override を使う。override は Build の後でも変わるので、request 経路は `OverrideStore.Generation()` の値が変わるごとに `depgraph.CompileGraph` で作り直す。戻り値は 3 通り: `(graph, nil)` は完全なグラフ、`(nil, problems)` は定義エラー、`(nil, nil)` は依存グラフを持たないルート（raw ルート、または入力 struct の解析自体が失敗したルート。後者は Build が失敗する）だけ。Build の後の Override で `(nil, problems)` になったとき（Override の `In` が要求する型を提供する者がいない、スコープ規則違反、循環。Build は Override を後から追加されたものとしては見ない）、そのリクエストは **500 にして problems をログに出す**（FastAPI も request 時の `solve_dependencies` で `DependencyScopeError` を送出する）。422 でもパニックでもない。Override を戻せば次のリクエストから再び通る。
- コンパイルのコストは 1000 ルート（共有するプロバイダ 4 つ、struct 依存 1 つ）で約 5 ms（`BenchmarkCompileGraph`）。

### 5.2.2 ソルバ（P3-03。実装は `core/pipeline_solve.go`）

`routePlan.solve` が §5.2.1 のグラフをたどって入力 struct を作る（FastAPI の `solve_dependencies`）。型の解決・タグの読み取り・スコープ判定はしない。期待値は実物の FastAPI から作った golden（`core/testdata/di_golden.json.gz`、生成は `core/testdata/gen_di_golden.py`。88 リクエスト。ステータス・ヘッダ・本文と、どの依存とバックグラウンドタスクがどの順で走ったかのログを比べる）で検証している。

- **順序**: 本文はルートで 1 回だけ読む（`params.ReadBody`。`Graph.Media` / `Graph.Lenient`）。本文の 400 / `json_invalid` は依存のエラーより先に出る。続いて `Root` の辺を深さ優先・使用ごとにたどる。1 つの使用の処理は ①サブ依存を宣言順に解く（`Dependencies(...)` が先）、②自分の path / query / header / cookie / body と注入値を `params.BindInputWith` で束縛する（エラーはサブ依存のエラーの後ろに足す）、③サブ木に検証エラーが無ければ値を作る（キャッシュ済みならそれ、無ければ実行）。422 の `detail` は最も深い依存から順に並ぶ。
- **検証エラーと依存の例外**: 検証エラーのある依存は実行しないが、兄弟は実行する（エラーは全件集める）。プロバイダ（`Resolve` フック、セキュリティスキーム）が返した `error` はその場でリクエストを止め、それまでに集めた検証エラーより優先する（`*HTTPException` なら通常のエラー応答、`ErrClientDisconnect` なら何も書かない）。panic は捕まえず ServerError 層まで伝わる。
- **キャッシュ（Q-02）**: キャッシュ済みの依存でも使用ごとに `Dep` を束縛し、検証エラーを使用ごとに報告する（同じ依存を 2 回使い、そのクエリパラメータが欠けると、同じ `missing` が 2 件並ぶ。FastAPI と同じ）。スロットは `Node.CacheSlot` で引くリクエスト単位のスライスで、`nocache` の使用は毎回実行し、スロットが空のときだけ値を保存する（`nocache` が先に走れば、後続のキャッシュ付きの使用はその値を使う）。
- **注入値**: `*Request` / `HTTPConnection` はリクエスト、`*Response`（サブレスポンス）と `*BackgroundTasks` はハンドラと全依存で同じインスタンス（グラフのどこかが要求したときだけ作る。`planGraph.needResp` / `needBG`）、`SecurityScopes` はノードごとの `Node.Scopes` の**コピー**（グラフの配列は全リクエストで共有されるので、プロバイダが append / sort / 書き込みをしても他のリクエストに影響しない。`di.SecurityScopes.Scopes` は読み取り専用ではなく、受け取った側が自由に変えてよい）。
- **cleanup**: `Cleanup` を返すプロバイダと `CleanupHook` を持つ struct 依存の cleanup は、解決した順に `injectValues.cleanups`（`pendingCleanup`）へ積んで保持する（検証エラー、依存の失敗、後続の依存の panic で止まった場合も積んだ分は残る。`solve` が defer で `injectValues` に渡す）。呼ぶのは §5.2.3 の終了処理。
- **逐次実行**: 既定は宣言順の逐次解決（FastAPI と同じ）。`ParallelDependencies` / `Concurrent` を指定したルートだけ、互いに独立な兄弟を並行に解決する（§5.2.6。エラー・cleanup・スロットの使用順は辺の順のまま）。lifespan スコープのノードはリクエストで解かず、`Startup` が解決した値を読む（§5.2.4）。`ProvideMaxConcurrency` は §5.2.5。
- **性能**: 依存のないルートの割り当ては変わらない（hello world は 8 allocs/op）。`BenchmarkDI3Levels`（ハンドラ → L1 → L2 → L3 → DB。各層にクエリパラメータ 1 つ、L3 と DB はハンドラも使う）は約 900 ns・17 allocs/op（`-memprofile` で実測）。依存に由来する割り当ては 10（hello と共通の分は別。プロファイルの割り当て元で数えた）で、1 リクエストに 1 回の `cache` / `stack` スライス（グラフに依存があるときだけ。各 1）、`Request.QueryParams()` の解析（1 リクエスト 1 回、3 allocs。`Request` がキャッシュ済みで、ノードごとではない）、`BindInputWith` の入力 struct（`reflect.New`。入力を持つノード 1 つにつき 1。このベンチでは 4）、既定値付きパラメータの `schema.addressable`（1）。プロバイダの戻り値のボクシングは小さな整数や名前付き string では出ない。キャッシュ済みの依存の 2 回目以降の使用は、グラフが保証するので（キャッシュが埋まっている＝同じキーが検証エラーなしで走った＝同じリクエストの再束縛は同じ結果）再束縛せずにセルの値を返す（FastAPI がキャッシュ済みでも再報告するのは、エラーがあってセルが空のときだけ）。残りの `reflect.New` はプロバイダに `*In` を渡すために必要で、プール化はプロバイダが `In` を保持できる（クロージャが捕まえる）ので安全でなく、行わない。


### 5.2.3 yield 依存の終了処理（P3-04。実装は `core/pipeline_cleanup.go`）

FastAPI の `request_response`（routing.py）は `async with request_stack: async with function_stack: response = await f(request)`、続いて `await response(scope, receive, send)`（送信とバックグラウンドタスク）の順に走らせる。ルートレベルの例外ハンドラはその外側、`AsyncExitStackMiddleware`（フォームのファイル）はさらに外側にある。ソルバが保持した cleanup（§5.2.2）を、次の順で `internal/exitstack.Unwind`（`Stack.Close` と同じ規則。スタックを作らずに slice を 1 回閉じる）に渡して LIFO で実行する。期待値は実物の FastAPI から作った golden（`core/testdata/cleanup_golden.json.gz`、生成は `core/testdata/gen_cleanup_golden.py`。42 リクエスト。ステータス・ヘッダ・本文と、依存の開始と終了（受け取った例外のクラス名）・ハンドラ・送信・タスク・チャンクの実行順のログを比べる。ストリーミング中の例外、`FileResponse`、同じ依存の両スコープでの使用、cleanup の例外、本文の送信が失敗する ASGI 呼び出しを含む）で検証している。

| 段 | 対象 | 実行する場所 |
|---|---|---|
| function スコープ | `node.Computed == function` の cleanup | レスポンスを作り終えて**書き込む前**（`injectValues.beforeSend`）。ハンドラ・ソルバ・シリアライズが失敗したときは `ServeHTTP` の defer |
| request スコープ | それ以外の cleanup（lifespan スコープの cleanup はリクエストが保持せず、`Shutdown` が実行する。§5.2.4） | レスポンスを書いた後に、**追跡付きの goroutine** で実行する（D-043。cleanup を持つルートだけが goroutine を作る）。Background タスクがあるときは、そのタスクの goroutine で最後のタスクの後（`runAfter`）、無いときは `ServeHTTP` の最後に起動する goroutine（`App.finishRequest`）。失敗したリクエストでは `ServeHTTP` の defer で、例外層が応答する**前**（同期） |
| フォームのファイル | `Request.Close` | request スコープの後。失敗したときは例外層が応答した**後**（`trackedWriter.deferClose`。層が無い `ResponseWriter` なら即座） |

- **cleanup が受け取る `err`**: 成功なら nil。失敗したリクエストでは、そのエラー（ハンドラのエラー、422 の `*RequestValidationError`、`*ResponseValidationError`、プロバイダのエラー）。panic は値が `error` ならその値、そうでなければ `*srverr.PanicError`。クライアント切断（`ErrClientDisconnect`）で何も返さずに終わるリクエストにはそのエラー。Background タスクが失敗したときは最初の失敗（FastAPI も `await response(...)` の例外が request_stack の exit に届く）。内側の cleanup がエラーを返したあとは、その新しいエラーを先頭にした `errors.Join(新, 旧)`（`errors.As` は新しい方を先に見つける）。
- **戻り値の規則（C-3、D-031）**: nil、または渡された `err` そのものを返すと何も変わらない。それ以外の非 nil は現在のエラーを**置き換える**: 例外層が処理するのは新しいエラーだけ（`*replacedError`。`Unwrap` は新しい方だけを返し、メッセージには置き換えた元のエラーが残る。FastAPI で exit が送出した例外が処理中の例外を置き換え、元の例外が `__context__` に残るのと同じ）。握りつぶしは提供しない。cleanup が panic したときは `*exitstack.PanicError`（値が `error` ならそれに `Unwrap`）として同じに扱い、残りの cleanup は実行する。
- **応答への反映**: function スコープの cleanup のエラーは、書き込み前なのでそのまま応答になる（例外層が処理する。`HTTPException` なら 4xx/5xx、それ以外は 500）。request スコープの cleanup のエラーは、成功した応答の後なら応答を変えられないので `srverr.Reporter`（無ければ slog）に報告する（接続は中断しない）。失敗したリクエストでは例外層が応答する前なので、置き換えが応答に反映される（FastAPI と同じ）。
- **コンテキスト**: cleanup の `ctx` はリクエストの値を持ち、キャンセルを持たない（`context.WithoutCancel`）。クライアントが切断しても、リクエストがタイムアウトしても、cleanup は最後まで走る。ブロックする cleanup は呼び出し側の責任（Background タスクがあるとき、`Shutdown` は cleanup の完了も待つ）。
- **応答の完了を待たせない**: request スコープの cleanup は、Background タスクの有無にかかわらずハンドラが戻った後の goroutine で走る。net/http は HTTP/1.1 の keep-alive の次のリクエストと chunked 本文の終端、HTTP/2 の END_STREAM を、ハンドラが戻ってから送るので、ハンドラの goroutine で走らせると遅い cleanup（接続のロールバックなど）が応答の完了を遅らせる。FastAPI + uvicorn はレスポンスが先に完了するので、これと同じにする。goroutine は `App` の task registry が追跡し（`Shutdown` は cleanup の完了も待つ。`fastapitest` は 1 リクエストごとに `WaitBackground` で待つ）、ctx はリクエストの値と shutdown の合成でキャンセルを持たず（`WithoutCancel`）、cleanup の panic は `*exitstack.PanicError` として回収して報告する。実サーバ（HTTP/1.1・HTTP/2）で cleanup が止まっていても応答が完了することを `core/cleanup_server_test.go` で検証している。フォームのファイルだけを閉じるリクエスト（request スコープの cleanup なし）は goroutine を作らず、`ServeHTTP` の最後で閉じる。
- **goroutine が終わる場合**: ハンドラの goroutine が `runtime.Goexit` で終わるときは panic でも成功でもないが、cleanup には失敗（`errGoexit`）として渡す（`exitstack.Stack.Run` と同じ。commit-on-nil の cleanup が commit しない）。
- **確保量**: cleanup の無いルートは追加なし（hello は 8 allocs/op のまま）。function スコープの cleanup 1 個で +2 allocs（保持用の slice と `WithoutCancel`）、request スコープで追加の goroutine と closure の分が増える（実測は `core/cleanup_bench_test.go`）。
- **FastAPI との差**（`docs/compat.md` に記録）: cleanup は例外を握りつぶせない。FastAPI で握りつぶすと 500（Python 側で `UnboundLocalError`）になるが、Go では元のエラーがそのまま処理される（`HTTPException` を握りつぶした依存では、FastAPI の 500 に対して Go は元の 404）。例外の握りつぶしを含む tutorial008c の再現は「500 とログ」で、FastAPI のログ（`Response not awaited`）とは異なる。

### 5.2.4 lifespan スコープの依存（P3-05。実装は `core/lifespan_deps.go`）

FastAPI の `Depends(scope="lifespan")`、`APIRouter._lifespan_dependencies`（`routing.py`）、`solve_dependencies` の lifespan 分岐（`utils.py`）に当たる。期待値は `tests/test_dependency_lifespan.py` の各ケースから作った golden（`core/testdata/di_lifespan_golden.json`、生成は `core/testdata/gen_di_lifespan_golden.py`）で検証している。

- **解決のタイミング**: `App.Startup` が lifespan チェーンの関数を呼ぶ**前**に解決し、`Shutdown` が lifespan の `ShutdownFunc` を呼んだ**後**に逆順で cleanup する（FastAPI は `_lifespan_dependencies` を最も外側の lifespan context にマージする）。したがって lifespan 関数は依存が起動済みであることに頼ってよく、停止関数は依存がまだ生きていることに頼ってよい。チェーンが失敗したときは、起動した停止関数、続いて依存の cleanup を、その失敗をエラーとして渡して実行する。
- **何を集めるか**: App 自身のルートと、include したルータのルート（深さを問わない）。マウントした sub-application（別の App。親の `Startup` では起動しない。Starlette の `Mount` も lifespan を起動しない）と webhook（ドキュメント用で配信しない）は含めない。各ルートのグラフを**そのときの override で**コンパイルし、`Scope == lifespan` のノードを `Node.Key`（提供元を含む）で重複を除いて集める。非 lifespan の依存の子に lifespan の依存があれば起動する（FastAPI: "Its children may need startup"）。**起動前に設定した Override が効く**（override は置き換え元のスコープを引き継ぐ）。
- **並列に解決する**: 互いに依存しない lifespan 依存は同時に起動し（DB プール、キャッシュクライアントなどの初期化を最も遅いものに揃える。architecture.md §7）、依存するものは相手の完了を待つ。FastAPI は逐次なので、観測できる順序は次のとおり揃える。**cleanup は FastAPI の逐次解決順の逆**（`Graph.Nodes` の順: 深さ優先・宣言順）で実行する。**ある依存が失敗したら、それに依存するものは実行せず、まだ始まっていないものも始めない**（実行中のものは終わるのを待つ）。起動した分は、失敗を in-flight のエラーとして cleanup する。**エラーは全件を集めて `errors.Join` で返す**（1 件ならそのエラー自体）。panic は `Startup` のエラーにする（goroutine は回収する）。`ctx` はプロバイダにそのまま渡す（キャンセルを剥がさない）。ctx が終わっていたら `Startup` は ctx のエラーを返す。
- **リクエスト**: lifespan ノードを解かない。`solver.use` が `Startup` の結果（`lifespanRuntime.deps`、不変・atomic に差し替え）から `Node.Key` で値を引く。パラメータを持てないので束縛も検証もない。値は全ルート・全リクエストで同じインスタンス。依存を持たない App のコストは atomic load 1 回。
- **初期化されていないとき**: `Startup` を呼んでいない、`Shutdown` した後、または `Startup` の後に lifespan 依存の Override を変えた（キーが変わる）ときは、そのリクエストを 500 にして原因をログに出す（FastAPI: `DependencyScopeError`: `Lifespan dependency ... was not initialized`）。プロバイダは実行しない。Override の変更は `Startup` の前に行う（FastAPI は起動時に解決した値を黙って使い続けるが、ここは Override が効いていないことを知らせる）。
- **`Startup` の失敗**: lifespan 依存の起動が失敗したらチェーンの lifespan 関数は呼ばず、`Startup` はエラーを返す。App は起動していないので、`Shutdown` は何もせず、再度の `Startup` は許される。
- **重複除去とルートごとの解決先**: 集めた lifespan ノードは `Node.Key`（型、提供元、scopes、スコープ）だけで重複を除く。struct 依存のようにプロバイダを持たないノードで、同じ型がルートごとに（include 経路のルータの違いで）違う子に解決される場合は、最初に集めたものの子を共有する（FastAPI もキャッシュキーが呼び出し先なので同じ。実用上まれ）。
- **Startup / Shutdown とリクエストの並行**: 値の公開と取り下げは atomic な差し替えで、Shutdown は先に公開を取り下げてから停止関数と cleanup を実行する。Shutdown 中・後の新しいリクエストは 500（「初期化されていない」）になるだけで、競合しない。すでに値を持っているリクエストはその値で終わる（cleanup はその後ろで走るので、サーバはリクエストを先に排出する: uvicorn と `fastapitest` がそうする）。再 `Startup` は新しいインスタンスを作る。
- **FastAPI との差**（`docs/compat.md` に記録）: (a) 互いに依存しない lifespan 依存は並列に起動する（イベントの観測順はタイミング次第。cleanup の順は同じ）。(b) ルートを 1 つも持たないルータ・App の `Dependencies(...)` は起動しない（FastAPI は `_iter_dependency_roots` がルートの無いルータの `dependencies` も数える）。(c) Startup の後に Override を変えるとリクエストが 500 になる（FastAPI は起動時の値を黙って使う）。(d) 同じ App を 2 つの `TestClient` で同時に起動して別々の lifespan 依存を持つことはできない（`Startup` の二重呼び出しはエラー）。(e) WebSocket ルートの依存は HTTP ルートと同じソルバが解決する（§9.2）。

### 5.2.5 max_concurrency（P3-08。実装は `core/pipeline_limit.go`、`internal/depgraph/semaphore.go`）

FastAPI の `Depends(max_concurrency=N)`（`_DependencyConcurrency`、`solve_dependencies` / `_solve_generator` のセマフォ）に当たる。

- **誰のセマフォか**: `ProvideMaxConcurrency(n)` はプロバイダ（全ルートで 1 つ）、タグの `max_concurrency=N` はフィールド宣言（`FieldKey{struct 型, フィールド名}`）、`Dependencies(Dep[T](DepMaxConcurrency(n)))` は `Dep` の呼び出し 1 回ごとの宣言（FastAPI の `dependencies=[Depends(f, max_concurrency=1)]`。同じ `Dependency` 値を複数のルートに渡せば共有し、別の `Dep[T](...)` の呼び出しは別の宣言）。セマフォは **App ごと**に `LimitStore`（`App.limits`）が持つ（グラフを作り直しても同じセマフォ）。プロバイダは登録したルータに属するが、セマフォはプロバイダ自身には置かないので、1 つのルータを複数の App に include しても App 間で待ち合わない（テストごとの `newApp()`）。1 回の使用に両方があれば、**宣言、プロバイダの順で**常に取る（取る順を固定して、別のリクエストと逆順にならないようにする）。**Override は置き換え元のプロバイダの上限を引き継ぎ、そのセマフォを共有する**（FastAPI は宣言の上限を override にも適用する）。`Override` はオプションを受けないので、今は常に引き継ぐ。プロバイダ側に自分の `ProvideMaxConcurrency` を持つ override を登録できるようになれば、自分のものに置き換わる（`graph.go` はその優先順位で書いてある）。
- **lifespan 依存の宣言単位の上限は未対応**: lifespan 依存は `Startup` で 1 回解決するので、使用箇所（タグ、`Dependencies`）の `max_concurrency` は意味を持たない。黙って無視せず **Build エラー**にする（「a declaration limit of a lifespan dependency is not supported ... Give the provider ProvideMaxConcurrency instead」）。対象は `depends:"scope=lifespan,max_concurrency=N"`、lifespan のプロバイダを使う `depends:"max_concurrency=N"`、`Dep[T](DepScope(lifespan), DepMaxConcurrency(n))`。lifespan 依存にはプロバイダの `ProvideMaxConcurrency` を付ける（`Startup` から `Shutdown` まで保持する）。`DepMaxConcurrency(0)` は Build エラー。
- **何を数えるか**: 実行を数える。キャッシュヒットは数えない（その使用は `run` に来ない）。`nocache` の使用は毎回実行するので毎回 1 つ取る。通常の依存は関数の実行中だけ保持する。**cleanup を持つ依存は cleanup が終わるまで保持する**（`runLimited` が cleanup を包む。FastAPI は `_contextmanager_with_concurrency_limit` が exit まで保持する）。lifespan 依存は `Startup` から `Shutdown` まで保持する。
- **返す**: エラー、panic、後続の依存の検証エラー、ハンドラの失敗のどの出口でも返る（cleanup を保持する依存は cleanup の実行で、それ以外は `defer`）。
- **待つ**: `Acquire` は ctx 対応。待っているリクエストの ctx が `context.Canceled` で終わったら（切断）待ちをやめ、何も取らず、クライアント切断として終わる（`ErrClientDisconnect`。応答は書かない）。`context.DeadlineExceeded`（タイムアウト系のミドルウェア）で終わったら待ちをやめて**エラー（500、原因をログ）**にする。FastAPI は待ち続け、取り消されたときだけ止まる（`test_cancelled_waiter_does_not_leak_capacity`）。待ち行列は channel の送信待ちなので到着順（FIFO）で、待つ時間が長いリクエストが飢えない。
- **自分自身を待つ場合**: 1 リクエストが、cleanup まで保持するユニットを上限ぶん全部保持した状態でさらに取ろうとすると永遠に待つ（FastAPI でも同じ: 上限 1 の yield 依存を `nocache` で 2 回使う）。これは検出して 500（原因を示すエラー）にする。他のリクエストが絡む循環待ち（A→B と B→A の順で別々の上限付き yield 依存を取る）は検出しない。ctx のキャンセルや期限で解ける。
- **確保量**: 上限付きの依存 1 回あたりの追加割り当てはない（ロック無しの channel 送受信）。cleanup を持つ依存だけ cleanup を包む closure の分が増える。hello は 8、`BenchmarkDI3Levels` は 17 allocs/op のまま。

### 5.2.6 依存の並列解決（オプトイン。P3-09。実装は `core/pipeline_parallel.go`、計画は `internal/depgraph/parallel.go`）

FastAPI は依存を 1 つずつ `await` する（`solve_dependencies`）ので、並列解決に参照実装は無い。本プロジェクトの拡張で、**既定は逐次**（CLAUDE.md §3 の 5。Q-03 の結論: 既定にしない（理由は architecture.md §7））。公開 API は新設せず、既存の 2 つを使う。

> **注意（App 全体でオプトインする前に読む）**: 並行にした兄弟のプロバイダは別々の goroutine で走る。`Request.State()` は排他制御付きの `*RequestState` なので、2 つの兄弟が書いて（`req.State().Set("user", u)`）も落ちない（P2-28。以前の素の `map` では回復できない `fatal error: concurrent map writes` だった）。ただし値そのもの（共有するポインタが指す先）や独自の変数は利用者が同期する。`*Request` を受け取る依存が `BodyBytes` / `FormData` / `JSON` を呼ぶのも不可（本文を持たないルートでは遅延計算が競合する）。したがって **推奨は App 全体の `ParallelDependencies(true)` ではなく、I/O 待ちが支配的で `Request` の共有状態を使わないプロバイダにだけ `Concurrent(true)` を付けること**。`ParallelDependencies(false)` は `Concurrent(true)` のプロバイダを逐次に戻さない（並行にするかは「ルートのオプション **または** プロバイダの `Concurrent`」）。

```go
fastapi.New(fastapi.ParallelDependencies(true))           // App / Router / Include / Route（最も内側の指定が勝つ）
fastapi.Provide(r, fn, fastapi.Concurrent(true))          // プロバイダ単位
```

- **並行にしてよい範囲（`Node.Runs`）**: 1 つのノード（ハンドラ自身を含む）の辺のうち、**連続していて**互いに並行にしてよい使用が 2 つ以上あるまとまり。`ParallelDependencies(true)` のルートでは全ての使用が対象、そうでなければ `Concurrent(true)` のプロバイダ（`Override` は置き換え元の `Concurrent` を引き継ぐ）への使用だけが対象で、**連続する** `Concurrent` の使用が 1 つのまとまりになる。間に対象外の依存があればそこで切れ、その依存は元の位置で逐次に解決される。依存が兄弟同士で互いの値を受け取ることはない（辺は親から子への向きだけ）ので、兄弟が互いに待つことはない。共有する孫（ダイヤモンド）はキャッシュのセルで合流する。
- **元の位置で逐次に解く（`Node.Serial`。並行のまとまりに入れない）**: 順序が観測できる状態を触る部分木。(1) `*Response` / `*BackgroundTasks` を受け取る依存とそれに依存するもの（ヘッダ・タスクの追加順は辺の順）。(2) `nocache` / `UseCache(false)` の使用を含む部分木（キャッシュのセルを最初に埋めるのが誰かで値が変わる）。(3) `ProvideMaxConcurrency`（プロバイダまたは宣言）を持ち cleanup まで保持する依存の使用（§5.2.5 の「自分自身を待つ」検査を辺の順で行うため）。lifespan スコープの依存と固定値は何もしないのでまとまりの中に置けるが、それだけでは並行にならない（goroutine も作らない）。
- **実行**: まとまりの辺ごとに枝（branch）を 1 つ作り、最後の実作業の枝は呼び出し元の goroutine で走らせて残りを goroutine で走らせる。**全ての枝が終わってから**マージして戻る（goroutine は呼び出しより長生きしない）。枝は自分の `errs` / `stack` / `cleanups` / `holds` / `ctx` を持ち、共有するのはリクエストとキャッシュだけ。マージは辺の順。
- **エラー**: 返すのは**辺の順で最初に失敗した枝**のエラー（最初に失敗した時刻ではない。検証エラーは失敗ではなく、全枝の分を辺の順に集める）。ある枝が失敗（error か panic）したら、**それより後ろの枝だけ**の `ctx` をキャンセルする（前の枝は結果を決めうるので止めない）。panic は枝の goroutine で回収し、マージで**辺の順で最初の失敗が panic ならそれを再送出**する（値は元のまま。ServerError 層と cleanup が見るものは逐次の panic と同じ）。枝で回収した時点のスタックは `*srverr.PanicError` に載せ、再送出するのはこの `*PanicError`（値は `Value`、`errors.Unwrap` で元のエラーに届く）なので、ServerError 層の 500 のレポート（Reporter、ログ、debug の画面）には**枝の元のスタック**が出る（P2-28）。ServerError 層・Exception 層・cleanup は `*PanicError` を開いて元の値で逐次と同じに扱う（`http.ErrAbortHandler` は包まない）。再送出されない後ろの枝の panic は回収した時点で Error ログに残す。
- **キャッシュ（singleflight）**: キャッシュは 1 つのキーにつき 1 つのロック付きセル。最初に必要としたキーの枝が依存を実行し、他の枝は待って同じ値を共有する（`ctx` が終われば待つのをやめる）。検証エラーで実行されなかった依存はセルを空のままにし、使用ごとに再度束縛してエラーを報告する（Q-02、逐次と同じ）。エラーで失敗した依存はそのエラーを記憶して他の枝は再実行しない。キャンセルで打ち切られた実行は記憶せず、次に使う枝が実行する。
- **cleanup の順序**: **逐次解決のときと同じ**（解決順の逆）。共有する依存の cleanup は、実行した枝の位置ではなく**辺の順で最初に使った位置**に置く（枝は実行した依存の cleanup の代わりにセルへの参照を持ち、最上位の枝のマージで辺の順に展開する）。失敗したときは、実行した枝の cleanup も（失敗を in-flight のエラーとして）実行する。
- **`max_concurrency`**: セマフォの取得順（宣言 → プロバイダ）は枝の中でも変わらず、`holds`（cleanup まで保持するユニット）は枝ごとのコピーから始めてマージで足す。待つ枝の `ctx` は枝のものなので、前の枝の失敗とクライアント切断で待ちをやめる。
- **リクエストの遅延計算**: `Headers` / `QueryParams` / `CookieMap` / `PathParams` / `State` / `AbsoluteURL` / `BaseURL` は最初の枝を始める前に計算するので、枝は競合なしに読める。**`Request.State()` は排他制御付きで並行に読み書きできる。それ以外の、ユーザーのコードが共有する状態（`State` に入れた値が指す先、独自の変数、本文を持たないルートでの `BodyBytes` / `FormData`）は利用者が同期する**（並行にしたくなければ `Concurrent` を付けない）。
- **プロバイダの `ctx`**: 枝のプロバイダが受け取る `ctx` は**リクエストの終了まで生きる**（逐次と同じ。`db.BeginTx(ctx)`、`http.NewRequestWithContext` のストリーミング本文、`exec.CommandContext` などを run の後のハンドラと cleanup で使える）。キャンセルされるのは**先行する兄弟が失敗したときだけ**（ネストした run の枝も、外側の枝の `ctx` を引き継ぐので同じ）。成功した枝の `ctx` は、リクエストの cleanup が全て終わった後（cleanup リストの先頭の 1 件、LIFO で最後）にキャンセルして解放する。このため並行解決を使うリクエストは、request スコープの cleanup として追跡付き goroutine を 1 つ余分に作る。
- **逐次と変わること**: (a) プロバイダの副作用の**開始順**（並行なので不定）。(b) 辺の順で先の兄弟が失敗しても、後ろの兄弟は既に走っていることがある（その `ctx` だけがキャンセルされる。走った分は cleanup される）。(c) 実行時間は最も遅い枝に揃う。それ以外（応答、422 の `detail` の並び、報告されるエラー、cleanup の順序）は逐次と同じで、`core/di_parallel_test.go` と、ランダムなグラフの差分テスト（`core/di_parallel_fuzz_test.go`）で検証する。
- **コスト**: オプトインしなければ割り当ては変わらない（hello は 8、`BenchmarkDI3Levels` は 17 allocs/op）。オプトインしたルートは、リクエストごとにセルの配列（ロック付き）と、まとまりごとに枝の配列・`WithCancel`・goroutine を作る。CPU だけの軽い依存では逐次のほうが速く、I/O を待つ依存では兄弟の数に近い倍率で速くなる（`BenchmarkParallelSiblings`）。

### 5.3 副作用だけの依存

```go
func Dependencies(deps ...Dependency) Option // App / Router / Include / Route のどこでも
func Dep[T any](opts ...DepOption) Dependency
func Security[T any](scopes ...string) Dependency
func UseCache(enabled bool) DepOption
func DepScope(s Scope) DepOption
func DepMaxConcurrency(n int) DepOption // この宣言の上限（§5.2.5）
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
- `Authenticate` は `HTTPConnection` を受けるので WebSocket でも動く（FastAPI 0.168 と同じ）。`conn` が nil のとき（ソルバが渡すのは常に `*Request` / `*WebSocket` だが、利用者のコードが直接呼ぶ場合）でも panic しない実装にする。
- スキームは並行に呼ばれても安全で、名前とオブジェクトは呼ぶたびに同じにする。登録時（`ProvideSecurity`）に 1 度だけ読む。名前が空、オブジェクトが nil なら Build エラー。

**OpenAPI への接点**（P4-02 の生成器が読む。`core/security.go`、`internal/depgraph/security.go`）。FastAPI の `_get_openapi_dependency_data` / `_get_openapi_security_definitions` と同じ走査をグラフに対して行う。

```go
// package core（生成器から呼ぶ）。rr はルートの resolvedRoute。
func (a *App) routeSecurity(rr *resolvedRoute) (schemes *openapi.Map[openapi.SecurityScheme], security []openapi.SecurityRequirement)

// package depgraph
func (g *Graph) SecurityUses() []SecurityUse                   // FastAPI の security_dependencies
func (g *Graph) OpenAPISecurity() (*openapi.Map[openapi.SecurityScheme], []openapi.SecurityRequirement)
type SecurityUse struct { Node *Node; Name string; Scheme openapi.SecurityScheme; Scopes []string }
```

- `security` は operation の `security`（`Operation.Security`）にそのまま入れる。スキーム名ごとに 1 要素で、スコープは使用箇所をまたいで順序を保って重複を除いて併合する。スコープがなくても `[]`（省略しない）。ルートがスキームに届かなければ `nil`（キーを出さない）。
- `schemes` は `components.securitySchemes` に足す。ルートをまたいで名前が同じなら、あとのスキームが前のものを置き換え、位置は最初のまま（FastAPI の dict と同じ）。
- 走査は深さ優先で、Dependencies(...) が先、続いて入力 struct のフィールド順。キャッシュキー（型、提供元、スコープを使うならソート済みスコープ、スコープ種別）ごとに 1 度だけ訪ねる。同じスキームが違うスコープ集合で届けば別ノードで、スコープは併合される。
- **override の影響を受けない**: `routeSecurity` は override を外したグラフを作る（FastAPI は `route.dependant` からドキュメントを作り、`dependency_overrides` は見ない）。認証を `Override` で差し替えるテストでも、ドキュメントからスキームは消えない。

---

## 6. レスポンス

| ハンドラの `Out` | 挙動 |
|---|---|
| struct / slice / map / スカラー | response model。schema コーデックで検証・直列化し、OpenAPI に schema を出す。違反は `ResponseValidationError`（500） |
| 最上位の `*T` | `T` として文書化する。nil を返すと `ResponseValidationError`（FastAPI で非 Optional のモデルに None を返したときと同じ）。統一ハンドラのための規則 |
| `any` | response model なし（OpenAPI の schema は `{}`）。jsonable encoder で変換 |
| `Responder` の実装 | そのまま書き出す。注入した `*Response` のヘッダ・ステータスはマージしない |
| `iter.Seq[T]` / `iter.Seq2[T, error]` / `<-chan T` | JSON Lines（P5-05。下の「ストリーム」）。`ResponseClass[EventSourceResponse]()` なら SSE（P5-06。下の「Server-Sent Events」）、`ResponseClass[StreamingResponse]()` なら生のチャンク |

```go
type Responder interface {
	WriteResponse(w http.ResponseWriter, r *http.Request) error
}
type ResponderFunc func(w http.ResponseWriter, r *http.Request) error
```

- レスポンス型（`Response`、`JSONResponse`、`HTMLResponse`、`PlainTextResponse`、`RedirectResponse`、`StreamingResponse`、`FileResponse`）は公開フィールドを持つ struct で、`WriteResponse` はポインタレシーバ。短い構築用に `NewJSONResponse(status, content)` などを用意する。ヘッダは `http.Header`、バックグラウンドタスクは `Background *BackgroundTasks` フィールドで渡す。
- `WriteResponse` は最初の書き込みの前に失敗を判断する。最初の書き込み前に返したエラーはハンドラのエラーと同じに扱い（500 など）、書き込み後のエラーはログに出して接続を中断する。
  - 例外は `*BackgroundError`（`Unwrap` 付き）: 後述の sink が無いとき、レスポンスクラスは送信と flush の後に `Background` のタスクを実行し、タスクのエラーと panic（recover して包む）を `*BackgroundError` で返す。レスポンスは配信済みなので、App 層はログだけを出し、接続を中断しない。
  - **Background の実行時機（after-response sink。P5-03 の決定）**: HTTP/1.1 の chunked ボディと HTTP/2 は、ハンドラが復帰して初めてボディの終端が送られる。ハンドラ内でタスクを同期実行すると、クライアントがレスポンスの終わりを見るのがタスクの完了後になる（Starlette は終端を送ってからタスクを await する）。そのため `Responder` のインタフェースは変えず、`internal/afterresp` の `Sink`（`func(run func(ctx context.Context) error)`。`srverr.Reporter` と同じく ctx に載せる）で扱う。
    - レスポンスクラスの `WriteResponse` は、ctx に sink があれば Background のタスク列（コピー）を `run` として sink に渡して**即 return** する（nil）。sink が無ければ従来どおり flush して同期実行する（単体利用、httptest、`ResponseRecorder` への書き込み）。
    - **App 層（P2-08）の責務**: sink を ctx に注入し、ハンドラ復帰の直前に追跡付き goroutine（App のタスクレジストリ）で、`run` を逐次実行し、その後 request スコープのクリーンアップを実行する。タスクの ctx は `WithoutCancel(req.Context())` と App の shutdown ctx の合成。タスクの失敗（`run` が返す `*BackgroundError`）は `srverr.Reporter` / ログへ出し、`WriteResponse` の戻り値にはしない。fastapitest は 1 リクエストごとにレジストリの drain を待つ。
  - ステータスは 100..999 で、101 を除く 1xx は最終レスポンスとして不正（何も書かずにエラーを返す。Starlette は任意の値を通す）。
- `JSONResponse` / `HTMLResponse` / `PlainTextResponse` は `MediaType string` を持つ（Starlette の `media_type=`。`text/*` で charset が無ければ `; charset=utf-8` を付ける）。`RedirectResponse` は持たない。
- `StreamingResponse`（P5-03）:
  - `Content` は `iter.Seq2[[]byte, error]`。`iter.Seq` / `io.Reader` / `<-chan` からは `StreamChunks` / `StreamChunksErr` / `StreamReader(ctx, r, opts...)` / `StreamChan(ctx, ch)` で作る（`NewStreamingResponse(StreamReader(ctx, f), "video/mp4")`）。`StreamReader` は既定で `io.Closer` を終了時と ctx 取消時に Close する（`Close` は `Read` と並行に呼べること。`gzip.Reader` のような非対応の Reader は `StreamReaderKeepOpen()` で呼び出し側が閉じる）。各チャンクは専用のバッファ。
  - **ヘッダを先に送る**（flush してから `Content` を反復する。Starlette の `http.response.start` が先なのと同じ）。したがって `Content` のエラーと panic はすべて「書き込み後のエラー」である（panic は `PanicError` に包んで返す。`http.ErrAbortHandler` の panic も包まれる）。`Content` は producer goroutine で反復し、容量 1 の channel で背圧をかける。Flush は、保留中のバイトが 16 KiB に達したとき、生成側が次のチャンクをすぐに出さないとき（`runtime.Gosched` で最大 32 回・約 250 µs だけ待ってから Flush する）、ストリームが終わる前・失敗する前（正常終了、生成側のエラーと panic、Content-Length の違反、deadline）に行う（P13-02、D-110 のあと）。待つ生成側は 1 チャンクごとに Flush され、待たない生成側は隣り合うチャンクが 1 回の Flush を共有する（HTTP のチャンクの境界は `Content` のものと違うが、バイト列は同じ。FastAPI は ASGI メッセージごとに 1 チャンク）。Flush 非対応の writer ではバッファされる。チャンクの所有権は yield で移る（yield 後に再利用しない）。
  - 空チャンクは書かない。HEAD と 1xx / 204 / 205 / 304 はヘッダだけ送り、`Content` を反復しない。`Content-Length` は付けない（`Headers` で宣言すると net/http が強制する。超過は `http.ErrContentLength` をそのまま、不足で終わった場合もエラーを返す）。
  - 切断（ctx の取消か書き込み / flush の失敗）は `ErrClientDisconnect` を包んだエラーで返し、producer を止めて終了を待つ。**Background は切断後も実行する**（uvicorn は HTTP で ASGI spec 2.3 を渡し、Starlette の 2.3 の経路は stream をキャンセルしたあと background を await する）。producer のエラー / panic と Content-Length 違反では実行しない（Starlette: 例外が伝播する）。Go の producer は外から止められないので、ブロックする `Content` は `req.Context()` を見て自分で戻ること。
  - `SetCookie` / `DeleteCookie` を持つ。
- `FileResponse`（P5-04。原典は Starlette の `FileResponse`）:
  - フィールド: `Path`、`FS fs.FS`（非 nil なら `Path` は FS 内の名前。`embed.FS` 対応。`NewFileResponseFS(fsys, name)`）、`Filename`、`MediaType`、`StatusCode`、`Headers`、`Background`、`ContentDispositionType`（`attachment` 既定 / `inline`）、`Stat fs.FileInfo`（Starlette の `stat_result`。StaticFiles が持っている stat を渡す）。`Path` はそのまま開く（パストラバーサル対策は呼び出し側 = StaticFiles の責務。FS 内の名前は FS の外に出られない）。
  - ヘッダ: `Content-Type`（`MediaType`、無ければ `Filename` か `Path` の拡張子から Python の `mimetypes` の組み込み表で推測。OS の `mime.types` は読まない。既定 `application/octet-stream`）、`Accept-Ranges: bytes`、`Content-Disposition`（`quote(filename)` が元と違えば `filename*=utf-8''…` の RFC 5987、同じなら `filename="…"`）、`Content-Length` / `Last-Modified` / `ETag`（開いたファイルの fstat。ETag は mtime（Python の float 表記）と size の MD5）。`Headers` に同名があればそちらが勝つ（setdefault）。
  - Range（`http.ServeContent` は使わない）: GET / HEAD かつステータス 200 のときだけ。`If-Range` は ETag / Last-Modified と完全一致のときだけ有効（`W/` は無効）。複数範囲は昇順にマージ（隣接も）、100 超は無視して全体を 200。1 範囲は 206 + `Content-Range`、複数は `multipart/byteranges`（境界は 26 桁の 16 進）。不正は 400（text/plain の本文）、範囲外は 416 + `Content-Range: bytes */size`。400 / 416 ではファイルのヘッダは付かず、Background も実行されない。
  - 304 は `FileResponse` では行わない（Starlette と同じ）。StaticFiles 用に `IsNotModified(respHeader, reqHeader)`（`is_not_modified`）、`NewNotModifiedResponse(respHeader)`、`FileETag(info)`、`FileLastModified(info)` を公開する。
  - エラー: ファイル無し（`fs.ErrNotExist` を wrap）・ディレクトリなど通常ファイルでない・権限エラーは、何も書く前に `error` で返す（Starlette は `RuntimeError` = 500）。HEAD は open せず stat する。stat 後に縮んだファイルは書き込み後のエラー、伸びたファイルは stat のサイズで切る。
  - 切断（書き込み失敗か ctx 取消）は `ErrClientDisconnect` を包んで返し、Background は実行する（`StreamingResponse` と同じ）。コピーは `io.Copy` で、ResponseWriter が `io.ReaderFrom` を持ち（net/http の response は持つ）ファイルが `*os.File` なら sendfile になる。ラッパーを書くときは `ReadFrom` を転送すること。
- Cookie（`Response` / `JSONResponse` / `HTMLResponse` / `PlainTextResponse` / `RedirectResponse` / `StreamingResponse` / `FileResponse` 共通）:
  - `SetCookie(c *http.Cookie)`: SimpleCookie 互換の書式。空 `Path` は `/`、`SameSite` のゼロ値は `lax`、`http.SameSiteDefaultMode` は属性なし（Starlette の `samesite=None`）。`path=None` は表現できない。名前が不正（`ValidCookieName` が false）なら panic する（Starlette の `CookieError`）。`;`・制御文字・非 ASCII を含む `Path` / `Domain` は net/http と同様に属性ごと落とす。
  - `DeleteCookie(name, path, domain string, opts ...CookieOption)`: `Max-Age=0` と現在時刻の `expires`。既定は `SameSite=lax`。`CookieSecure(true)` / `CookieHTTPOnly(true)` / `CookieSameSite(http.SameSite)` / `CookiePartitioned(true)` で `delete_cookie` のその他の引数を指定する。
- **レスポンスクラス**は型引数で指定する: `ResponseClass[HTMLResponse]()`。制約 `ResponseClassType` は値レシーバの `ResponseClass() ResponseClassInfo`（メディアタイプと、結果をレスポンスに変える関数）である。利用者定義のクラス（FastAPI のカスタムレスポンスクラス）も同じメソッドを実装すればよい。`ResponseClassInfo` の詳細は P6 で詰める。
- **ステータスの優先順位**: 注入した `*Response` の `StatusCode`（0 以外）→ `Status(n)` → レスポンスクラスの既定値。1xx / 204 / 205 / 304 はボディを空にする。
- **実装（P2-08。`core/pipeline*.go`）**: ルートごとに `routePlan` を Build 時に組み立てる（`Out` の分類、response model、レスポンスクラス、dump オプション）ので、リクエスト時の反射は `params.BindInput` の分だけ。
  - 順序は FastAPI と同じ。本文を 1 回だけ読む → パラメータの束縛（422 / 400 / 413 / 切断はここで決まる）→ ハンドラ → 結果の検証と直列化 → 書き出し → Background。
  - **response model の検証**は 3 通り。`Out` がモデルと同じ型で制約タグ・enum タグ・`Validate` が無ければ検証しない（コストゼロ）。あれば結果を JSON にして decoder に通し直す（`respValidate`。検証用の dump は `schema.ForValidation()` で `omitempty` / `omitzero` を無視して全メンバーを書き、`Opt` の未設定だけ書かない。出力の JSON とは別物で、検証に通ったら出力は従来どおり）。enum 型（`schema.Enum`）も検証の対象で、定義外の値は `ResponseValidationError` になる。`ResponseModel[M]` で `Out` と型が違う（`any`、親モデル、`map`）ときは検証して M の値に変換してから直列化する（`respConvert`。FastAPI のデータフィルタ）。違反は loc が `["response", ...]` の `ResponseValidationError`（500。クライアントにはボディの詳細を出さず、server-error 層が報告する）。
  - response model が無い（`any`）とき、`ResponseModelInclude` などの dump オプションは無視する（FastAPI は `jsonable_encoder(response_content)` だけ）。明示したレスポンスクラスがあるときは、response model の JSON を Python の `json.dumps` の float 書式で書く。
  - **カスタムレスポンスクラス**（`ResponseClassInfo.Render`）に渡す `content` は、`nil` / `bool` / `string` / `int64`（範囲外は `*big.Int`）/ `float64` / `[]any` / `*schema.Object`（書き出した順を保つ。Python の dict の挿入順に相当）で作った JSON 互換の値。
  - 1xx / 204 / 205 / 304 のボディは空。`Content-Length` は 204 / 304 で付けず、205 は `0`。**`Content-Type` は FastAPI と同じくクラスのものを付ける**（204 でも `application/json`）。ボディの無いステータスで response model が無いときは結果を直列化しない。
  - 注入した `*Response` のヘッダと Cookie は、レスポンスクラス自身のヘッダの後ろに追加する（同名は重複する）。`Responder` を返したときはマージしない。リクエストの `BackgroundTasks` は、`Background` が nil の組み込みレスポンスに複製してから付ける（利用者が共有している値は書き換えない）。
  - **Background**: パイプラインは、タスクのあるレスポンスにだけ after-response sink を ctx に載せ、`WriteResponse` が戻ったら追跡付き goroutine で逐次実行する（D-043。タスクの ctx は `WithoutCancel` と App の shutdown の合成）。失敗は `srverr.Reporter` かログへ。`App.Shutdown` は、まず実行中のタスクを ctx の期限まで待ち（超えたら取り消す）、その後で lifespan の shutdown を実行する（uvicorn が実行中のリクエストタスクの完了を待ってから lifespan.shutdown を送る順序と同じ。タスクは lifespan が閉じるリソースを使える）。クライアントの切断後も実行する（D-044）。
  - 実装中の暫定: 例外ハンドラ層（P2-09）が入るまで、`*HTTPException`・422・413 はパイプラインが既定の形で書く（`routePlan.fail` が差し替え点）。`ResponseModelByAlias` に相当するオプションは無い（`schema.ByAlias` は dump 側にある。followup）。
  - **ストリーム**（P5-05。実装は `core/pipeline_stream.go`。FastAPI: ジェネレータのエンドポイント。`routing.py` の `is_json_stream` と、response class を明示したジェネレータの分岐）:
    - `Out` が `iter.Seq[T]` / `iter.Seq2[T, error]` / `<-chan T`（`chan T` も可。送信専用は Build エラー）なら、レスポンスは `StreamingResponse` で、イテレータは**その producer goroutine で反復**する（背圧、クライアント切断で停止と待機、は `StreamingResponse` の規則どおり）。ステータスは注入した `*Response` の `StatusCode`（0 以外）→ `Status(n)` → 200、ヘッダと Cookie は注入した `*Response` のものを付ける。リクエストの `BackgroundTasks` はストリームの後に走る。
    - **JSON Lines**（response class なし）: `Content-Type: application/jsonl`、1 アイテム 1 行（`\n` 終わり）、**生成側が待つときはアイテムごとに Flush**（待たない生成側では隣り合うアイテムが 1 回の Flush を共有する。上の StreamingResponse の規則）。`T` が型付き（`any` 以外）なら、アイテムを `T` に対して検証し（`stream_item_field.validate`。制約・`Validate`・`*T` の nil はここで違反になる。違反は loc が `["response", ...]` の `ResponseValidationError`）、pydantic の `dump_json` と同じ compact な JSON で書く（`ResponseModelInclude` / `Exclude` / `ExcludeNone` などの dump オプションが効く。`ResponseModel(...)` を明示したルートは FastAPI と同じくアイテムの検証をしない）。`T` が `any`（FastAPI の「戻り値の注釈がないジェネレータ」）なら jsonable encoder で変換して `json.dumps` の既定書式（区切りが `, ` と `: `、非 ASCII は `\uXXXX`、DEL も `\u007f`）で書き、NaN と無限大は `null` にする。**FastAPI の `AsyncIterable[Any]` と注釈ありの `Any` は pydantic の書式（compact）だが、Go では `iter.Seq[any]` を「注釈なし」として `json.dumps` 書式にする**（Go に注釈の有無は無い）。
    - **生のストリーム**（`ResponseClass[StreamingResponse]()`）: アイテムは `string` / `[]byte`（または動的にそれになる `any`。Build で `int` などは拒否、`any` の中身が違えばそのアイテムで失敗）で、そのまま送る。**`[]byte` は yield 時にコピーする**ので、イテレータはバッファを再利用してよい（コピーのコストは 1 アイテムあたり 1 alloc）。`StreamingResponse` を埋め込んだ利用者定義のクラスも生のストリームのクラスとして使える（`ResponseClass()` の MediaType が `Content-Type` になる）。`Content-Type` は付かない（`StreamingResponse` クラスの media type は空）。ほかの response class はストリームを描画できず Build エラー。
    - **エラー**: ストリームの開始時（ステータス行とヘッダ）は、`Out` を返すハンドラが復帰した後、イテレータを反復する**前**に送って flush する（Starlette の `http.response.start` が先なのと同じ）。したがって `iter.Seq2` が最初に返すエラー、アイテムの検証違反、イテレータの panic も含め、反復中の失敗はすべて「書き込み後のエラー」で、**500 にはならず**、`srverr` の Reporter / ログに報告して接続を中断する（クライアントは chunked の終端を受け取らず、本文の読み取りが失敗する）。panic は `*srverr.PanicError` に包んで報告する。イテレータが `yield` の `false` を無視して続けるのは禁止（range-over-func と同じ）で、`<-chan T` の送り手は `r.Context()` を見て終わること（読み側は ctx の取り消しで止まる）。nil の関数 / channel は空のストリーム。
    - **注入した `*Response` の変更はイテレータの外側（ハンドラが `Out` を返すまで）のものだけが効く**。FastAPI は、ジェネレータの本体がレスポンスの開始後に走るので、本体の中での `response.headers[...] = ...` と `status_code` の変更が失われる（依存関係のものは効く）。Go はハンドラ本体が先に走るので、`Out` を返す前の変更は効く。
    - `<-chan T` の読み取りはレスポンスが止まったとき（切断、書き込み失敗、`Content-Length` 違反）に止まる。producer が yield の外で待つ場合のために、レスポンスは `internal/streamstop` の stop 関数（リクエストの ctx に載る）を、producer の終了を待つ前に呼ぶ。送り手の goroutine が `r.Context()` を見て終わることは呼び出し側の責任。
    - **Server-Sent Events**（P5-06。実装は `core/pipeline_sse.go`、`core/responses/sse.go`。FastAPI: `routing.py` の `is_sse_stream` と `fastapi/sse.py`）: `ResponseClass[EventSourceResponse]()`（`EventSourceResponse` を埋め込んだ型も可。`Out` が struct・slice・map・スカラーのルートは Build エラー。`any` と `Responder` は可）と `iter.Seq[T]` / `iter.Seq2[T, error]` / `<-chan T` の `Out` で、任意の HTTP メソッド（POST も）に使える。
      - ヘッダは `Content-Type: text/event-stream; charset=utf-8`、`Cache-Control: no-cache`、`X-Accel-Buffering: no`、その後ろに注入した `*Response` のヘッダ。ステータスは JSON Lines と同じ規則。
      - アイテム 1 つが 1 イベントで、生成側が待つときは 1 イベントごとに Flush する（待たない生成側では隣り合うイベントが 1 回の Flush を共有する）。`ServerSentEvent`（値でもポインタでも。`T` が `ServerSentEvent` のとき `itemSchema` の `data` は `T` から作らない）は `T` に対する検証をせず、フィールドをそのまま書く。それ以外のアイテムは `data:` で、JSON Lines と同じ規則で直列化する（型付きは検証して compact、`any` は jsonable + `json.dumps` 書式。`ServerSentEvent.Data` は struct なら model として compact、それ以外は `json.dumps` 書式で、文字列は引用符付き）。`RawData` は JSON にせずそのまま `data:` に入れる。
      - ワイヤ形式は `FormatSSEEvent(SSEFields)`（`format_sse_event`）: コメント行（`: `）、`event:`、`data:`（値の行ごと。行の区切りは `\n`・`\r\n`・`\r` だけ）、`id:`、`retry:`、最後に空行。フィールドが 1 つも無いイベントは `\n`。**`ServerSentEvent.Validate()`** を書く前に呼ぶ（`Event` と `ID` は 1 行、`ID` に NUL なし、`Retry` ≥ 0、`Data` と `RawData` は排他）。違反はストリームのエラーで、その前のイベントは配信済み、接続を中断して報告する。改行入りの値がフィールドを注入するのを防ぐための検査。
      - イテレータは専用の goroutine で動き、容量 1 の channel でレスポンス側に渡す（FastAPI: producer のタスクと容量 1 のメモリストリーム）ので、遅いクライアントは数イベントで producer を止める。15 秒（`sseKeepAliveInterval`。FastAPI の `_PING_INTERVAL`）イベントが無いと `": ping\n\n"`（`SSEKeepAliveComment`）を送り、無音が続けば 15 秒ごとに送る。イベントのたびに計時をやり直す。間隔を変える公開オプションは無い（原典にも無い。テストは `testing/synctest` の仮想時計か `App` の非公開フィールド）。
      - 切断・書き込み失敗で止まったときは、イテレータの `yield` が false を返し、ctx が取り消され、その終了を待つ（`<-chan` の読み取りは `internal/streamstop` の停止で止まる）。イテレータの panic と `iter.Seq2` のエラー、検証違反は JSON Lines と同じく、送信済みのステータスのまま接続を中断して報告する。
      - **FastAPI との差**: (1) エラーのとき、FastAPI は task group をキャンセルするので、バッファにあったイベントを失う（配信されるのはエラーより前のイベントの一部）。Go はエラーより前のイベントをすべて配信する。(2) FastAPI の producer は応答の開始前から動き始める（先に 2 イベントを取り出す）。Go はヘッダを送ってから反復する。(3) 空文字列の `id`（`id: `。クライアントの最後のイベント ID をリセット）と `raw_data`（`data: `。空メッセージを dispatch）は、Go の文字列のゼロ値と区別できないので、**拡張のフィールド `ServerSentEvent.ResetID` / `EmptyData`** で送る（`ID` と `ResetID`、`Data` / `RawData` と `EmptyData` の併用は `Validate` のエラー）。空の `Event` は送らない（クライアントは `event: ` を名前なしと読むので、フィールドが無いのと同じ）。`Data` は nil・typed-nil ポインタ・nil の map / slice を「未設定」（Python の `None`）とし（`ServerSentEvent.HasData`）、空の非 nil スライスは `data: []`。(4) `ServerSentEvent.Data` の struct は model として compact に書く（Python の dataclass は `json.dumps` 書式）。
      - `Last-Event-ID` は、リクエストのヘッダとしてハンドラが `header:"last-event-id"` で読む（再接続時にクライアントが送る）。
    - 非有限の float を含む untyped アイテムは、通常の jsonable 経路が失敗したときだけ再試行する: map・slice・pointer の中の NaN / Inf を nil に置き換えて jsonable に通し直す（`schema` に null 書きのオプションが無いため）。struct の中の NaN は置き換えられないので、pydantic の writer（NaN は null）で書いて読み戻し、`json.dumps` の書式（float は repr）で書き直す。判定は `schema` が返すエラーの文言（`schema` は値も型も公開していない）。
    - OpenAPI の `itemSchema`（`application/jsonl`）は P4-03 が `rr.stream` と `rr.streamItem` から生成する。
    - 性能（`BenchmarkStreamJSONL`、M5 Max）: 型付きの 1 アイテムあたり約 0.84µs・約 4 allocs・約 220B（検証済みのアイテムを書き出して flush まで。反射の `MakeFunc` 経由の yield 1 回、`any` へのボクシング、チャンクの複製、チャネルの受け渡し）。
  - **BackgroundWorkers**（P5-07。Go の拡張）: `New(BackgroundWorkers(n))` は同時に実行する BackgroundTasks の応答数を `n` に制限する（`n <= 0` は無制限で既定。FastAPI は無制限）。1 応答のタスクは従来どおり追加順に逐次実行する。**制限の対象はタスクリスト（`runAfter`）だけで、タスクを持たない要求の request スコープ cleanup は対象外**（cleanup は接続プールなど他の要求が待つものを解放するので、遅いタスクの後ろに並べるとデッドロックしうる）。ワーカーが空くまで待つ応答のタスクと、その request スコープの cleanup は遅れる。`Shutdown` は待っている応答の分も待ち、待ちを諦めたときは、待機中のものが取り消し済みの ctx で開始する（cleanup が走るように）。実装は `taskRegistry` のセマフォ。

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

**実装（P2-09。`core/exception_handlers.go`、`core/app_stack.go`、`core/pipeline_error.go`）**

- **エラーの運び方**: エラーを起こす側（パイプライン、ルーター、プロバイダ）は、FastAPI の `raise` と同じく、そのエラーで panic する（`routePlan.fail`、`dispatcher.notFound` / `methodNotAllowed`）。最も内側の**例外層**（`ExceptionMiddleware` 相当）が recover して、ハンドラを探して応答する。ハンドラが無い、ハンドラが失敗した、`error` でない panic、`http.ErrAbortHandler`、WebSocket ハンドシェイクの場合は、同じ値でもう一度 panic し、最も外側の **ServerError 層**が 500 にする。ユーザーミドルウェアは両層の間にあるので、処理済みの例外は応答として見え、処理されない例外は panic として見える。
- **404 / 405** は `HTTPException` として例外層を通る（`StatusExceptionHandler(app, 404, …)` や `ExceptionHandler[*HTTPException]` で差し替えられる）。405 の `Allow` は `err.Headers["Allow"]`。`redirect_slashes` の 307 は例外ではなく応答。
- **`NewHTTPException(status, nil)` は Starlette の `__init__` と同じく `Detail` にステータスのフレーズを入れる**（ハンドラが見る値と、クライアントが受け取る値が同じになる）。struct リテラルで `Detail` が nil のままのものは、既定ハンドラと `Error()` がフレーズを使う。フレーズは Python の `http.client.responses`（`413 Content Too Large`、`418 I'm a Teapot`、`422 Unprocessable Content` など）で、未知のステータスは空。
- **`HTTPException.Error()`** は Starlette の `str()` と同じ `"404: Not Found"`。**`RequestValidationError` などの `Error()`** は FastAPI の `ValidationException.__str__`（`N validation error(s):` と pydantic のエラー dict、エンドポイント）。`ValidationException` は 3 つの検証エラーに共通のインタフェース（`Errors()`）で、`ExceptionHandler[ValidationException]` や `errors.As` に使える。`DependencyScopeError` は `Unwrap` で `*FastAPIError` を返す。`NewRequestValidationError(errs, body)` / `NewResponseValidationError` / `NewWebSocketRequestValidationError` で作れる（`Endpoint` は後から代入）。
- **`RequestValidationError.Body`** は、パース済みの JSON（`nil` / `bool` / `string` / `int64` / `float64` / `[]any` / `*schema.Object`）、フォーム、または JSON として不正なときはボディの文字列。
- **照合**: エラーのチェーンを**外側から 1 段ずつ**辿り（`Unwrap() error`、`Unwrap() []error` は順に深さ優先）、各段で、ステータス別（その段が `*HTTPException` のとき）→ 型別（登録順。既定の 2 つが先頭。同じ `E` の再登録はその位置で置き換え）を照合して、最初の一致を使う。型の照合は型アサーション（`E` が interface ならそれを実装する型すべてに一致）。Starlette は例外自身のクラスの MRO（最も特異なクラスが勝つ）だけを見るので、外側の型のハンドラが内側の `HTTPException` の既定ハンドラより優先される点は同じ。ラップされただけのエラーは外側に一致するものが無いとき内側で処理される。
- **ワイドな interface は先に登録すると後の特異なハンドラを隠す**: 登録順の最初の一致なので、`interface{ error; Timeout() bool }` を先に登録すると、後の `*MyTimeoutErr`（`Timeout` を持つ）のハンドラは呼ばれない。特異な型を先に登録する。`E = error`（`interface{ error }` も同一の型）は型ハンドラではなく server-error ハンドラになる。
- **`StatusExceptionHandler(app, 500, h)`** は、FastAPI（`applications.py` の `build_middleware_stack`: key が 500 か `Exception` のものが error handler）と同じく server-error ハンドラも兼ねる（`ExceptionHandler[error]` と後勝ち）。panic や未処理エラーには `*HTTPException`（チェーンにあればそれ、無ければ新しい `HTTPException(500)`）を渡して呼ぶ。エラー自体を見たいときは `ExceptionHandler[error]`。アプリが投げた `HTTPException(500)` は status の経路で `h` が答える。debug のときはトレースバックのページが先（Starlette と同じ）。
- **404 / 405 の高速パス**: ステータス 404 / 405 の status ハンドラも `*HTTPException` の型ハンドラも登録されていない（既定のまま）ときは、ルーターは例外を投げずに既定ハンドラとバイト同一のレスポンス（405 は `Allow` 付き）を直接書く（panic + recover を避ける。登録が変わると次の Build で経路も変わる）。それ以外は例外を投げる。
- ハンドラが error を返すか panic したら、それは server error になる（ハンドラの例外は再び例外層に入らない。`*HTTPException` を返しても 500）。ハンドラが `nil, nil` を返したら server error。レスポンス開始後に処理対象のエラーが起きたら、ハンドラは呼ばず（`Caught handled exception, but response already started.`）、接続を中断する。
- **ServerError 層**: debug のときはハンドラを呼ばずにトレースバックのページを返す（`Accept` に `text/html` を含めば Starlette と同じ構造と CSS の HTML、それ以外は Go のスタックのプレーンテキスト。先頭のフレームが panic の発生箇所）。debug でなく `ExceptionHandler[error]` があればそれを呼び、無ければ `text/plain` の `Internal Server Error`。どの場合も、応答を書いた後でエラーを `srverr.Reporter`（無ければログ）に渡す。ハンドラの失敗は記録して既定の 500 にする。
- **debug モードの開発支援（P12-04。`Debug(true)`。開発専用で、本番では有効にしない）**: トレースバックのページはパニック値・ファイルパス・ソースの抜粋を出すが、**リクエストのデータ（`Authorization` / `Cookie` などのヘッダ値、クエリ文字列）は出さない**（テストで固定）。そのほかに次の 2 つがある（Starlette にはない拡張）。(1) **`Startup` がルート一覧を `log/slog` の Info で出す**: 「debug モードで本番では使わない」という注意文に続けて、`N route(s):` と 1 行 1 ルート（メソッド（WebSocket は `WS`、`MOUNT`、`HOST`、`FRONTEND`）・パス（include の prefix を含む）・ルート名）。docs のルートが先頭で、並びはルーターの照合順。debug でなければ何も出さない。(2) **`Build()` が失敗したアプリへのリクエスト**: debug でなければ従来どおり text/plain の `Internal Server Error`（エラーはログにだけ出す）。debug のときは `*BuildError` の全文（`Build failed with N error(s):` と箇条書き）を、`Accept` に `text/html` を含めば HTML（`<pre>`、エスケープ済み）、それ以外は text/plain で 500 として返す（ログにも出す）。golden は `core/testdata/debug/`（`go test ./core -run Debug -update`）。
- **WebSocket**: ハンドシェイクのリクエストは例外層を素通しする。`*WebSocketException` / `*WebSocketRequestValidationError` は WebSocket ルートが `Close` で扱う（Accept 前は 403、後は与えたコードと理由。検証エラーは 1008 と、123 バイトに収めた有効な JSON の理由（§9.2）。送れないコードは理由なし、それも駄目なら 1011 で閉じる）。ユーザーの `ExceptionHandler` は WebSocket に効かない（§9.2）。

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
- 複数レベルで使えるオプションは「その組み合わせの合成インタフェース」を返す。実装は共通設定（`commonConfig`）への関数 1 つを 4 つのメソッドで包む（`core/options.go` の `commonOption`）。connect-go の `Option`（`ClientOption` + `HandlerOption`）と同じ流儀である。
- 組み合わせの数を抑えるため、FastAPI にないレベルでも意味が明確なものは全レベルで受ける（`Tags` を app に、`StrictContentType` を include に）。

### 8.2 一覧

| オプション | 型 | FastAPI |
|---|---|---|
| `Tags(...string)` | `Option` | `tags=`（app は拡張） |
| `Dependencies(...Dependency)` | `Option` | `dependencies=` |
| `Responses(map[string]ResponseSpec)` | `Option` | `responses=`（キーは `"404"` / `"4XX"` / `"default"`）。Go の map に順序はないので、1 回の呼び出しのキーはソート順にする。レベル間は外側が先（`{**app, **router, **include, **child, **route}` の挿入順）で、内側が同じキーを上書きしても位置は最初のまま。OpenAPI の `responses` はこの順序で出す |
| `Callbacks(...*APIRouter)` | `Option` | `callbacks=` |
| `Deprecated(bool)` | `Option` | `deprecated=`（OR で合成） |
| `IncludeInSchema(bool)` | `Option` | `include_in_schema=`（AND で合成） |
| `StrictContentType(bool)` | `Option` | `strict_content_type=`（include は拡張） |
| `MaxBodySize(int64)` | `Option` | `max_body_size=` |
| `MaxFormFields(int)` / `MaxFormFiles(int)` / `MaxFormPartSize(int64)` | `Option` | `form_limits=` の各キー（キーごとに独立して継承） |
| `SafeLimits()` | `AppOption` | （拡張。P5-11、D-073）`MaxBodySize` 100 MiB・`MaxFormFiles` 100・`MaxFormFields` 1000・`MaxFormPartSize` 1 MiB を、App が自分で指定していない分だけ設定する。§9「`SafeLimits()`」 |
| `ResponseClass[R]()` | `Option` | ルートでは `response_class=`、それ以外では `default_response_class=` |
| `GenerateUniqueID(func(RouteContext) string)` | `Option` | `generate_unique_id_function=` |
| `ParallelDependencies(bool)` | `Option` | （拡張。CLAUDE.md §7） |
| `Prefix(string)` | `GroupOption` | `prefix=` |
| `Summary(string)` / `Description(string)` | `DocOption` | app: info、ルート: operation |
| `Title` / `Version` / `TermsOfService` / `OpenAPIURL` / `DocsURL` / `RedocURL` / `SwaggerUIOAuth2RedirectURL` / `SwaggerUIInitOAuth` / `SwaggerUIParameters` / `Debug` / `RedirectSlashes` / `BackgroundWorkers`（P5-07。拡張。タスクリストだけを制限し cleanup は対象外）/ `RootPathInServers` / `SeparateInputOutputSchemas` | `AppOption` | 同名の引数。URL を `""` にすると無効（FastAPI の `None`） |
| `Lifespan(LifespanFunc)` | `LifespanOption`（`AppOption` と `RouterOption`） | `FastAPI(lifespan=)` と `APIRouter(lifespan=)`。§9 |
| `Name` / `OperationID` / `Status` / `ResponseDescription` / `OpenAPIExtra` / `ResponseModel[T]()` / `ResponseModelExcludeUnset` / `ResponseModelExcludeDefaults` / `ResponseModelExcludeNone` / `ResponseModelInclude` / `ResponseModelExclude` | `RouteOption` | 同名の引数 |

- ブール値のオプションはすべて `bool` を引数に取る（`Deprecated(true)`、`Debug(cfg.Debug)`）。設定値をそのまま渡せ、既定値が将来変わっても書き方が変わらない。
- `WebSocketRoute` と `Mount` は `RouteOption` を受けるが、意味のあるもの（WebSocket: `Name` / `Dependencies`、Mount: `Name`）以外は登録時に panic する。
- `ResponseSpec{Description, Model reflect.Type, Content, Extra}`。`Model` は `reflect.TypeFor[Message]()` で渡す。

### 8.3 OpenAPI の生成（P4-02。実装は `core/openapi*.go`）

`(*App).OpenAPI()` は FastAPI の `app.openapi()`（`get_openapi`）に当たる。`OpenAPIJSON()` は `json.dumps(app.openapi())` のバイト列（`GET /openapi.json` の本文。エンドポイントは §8.4）。

- **いつ生成するか**: `OpenAPIURL` が空でなければ `Build()` が 1 回生成する。他の定義検査が通った後に走り、**schema を作れない型は Build エラー**になる（FastAPI は最初の `/openapi.json` で初めて失敗する。起動時にまとめて報告する §3 の 3 に合わせた）。`OpenAPIURL("")` のアプリは `OpenAPI()` の初回呼び出しで生成する。結果は不変で共有する。後からルートを足すと次の `Build` で作り直す。
- **2 段階**: (1) 各ルートの依存グラフ（Override なし。FastAPI は `dependency_overrides` を文書に反映しない）を作り、パラメータ・body・response model・追加 `responses` の model・stream の item の schema を `schema.SchemaGenerator` に `Add` する。(2) `Definitions()` を取り、その後でルートを加工しながら、FastAPI のコードの挿入順で **順序付きの raw 木**（`openapi.Map[any]`）を組み、`openapi.DocumentFromMap` に渡す。FastAPI の最後の `OpenAPI(**output)` と同じく、型付けできるオブジェクトはモデルの順序・float 化を受け、`parameters` を持つ path item は FastAPI の挿入順のまま残る（P4-01 の文書を参照）。
- **parameters**: path → query → header → cookie の順。依存先のパラメータはルート自身の後に続く。`(in, name)` の重複は最初の位置を保ち、後の定義が入る。required な定義は optional より優先する。`hidden:"true"` のパラメータ（param model は親）は出さないが、422 の付与条件には数える。title は `title` タグ、なければ別名を Python の `str.title()` で整形したもの（`$ref` のときは付けない）。param model の `*Model` が必須でなければ、メンバーは required にならない。
- **requestBody**: `GET`・`HEAD`・`POST`・`PUT`・`DELETE`・`PATCH` だけ。body が 1 つで埋め込みでなければその schema、それ以外は `Body_<operationId>` モデル（`components.schemas`）への `$ref`。メディアタイプは JSON → `application/json`、form → `application/x-www-form-urlencoded`、file を含めば `multipart/form-data`。`UploadFile` は `{"type":"string","format":"binary","contentMediaType":"application/octet-stream"}`、`[]byte` の file は `contentMediaType` に `format: binary` を足したもの。
- **responses**: 主レスポンスのステータスは `Status`、なければクラスの既定（200）。本文を持てないステータス（1xx、204、205、304）には `content` を付けない。media type は response class のもの（`Response` と `StreamingResponse` は無し）。JSON クラスは response model の schema（なければ `{}`）、それ以外は `{"type":"string"}`。`iter.Seq` は JSON Lines なら `application/jsonl`、SSE なら `text/event-stream` の `itemSchema`。追加の `Responses` は挿入順（外側のレベルが先）に取り込み、キーは大文字化（`default` は小文字）、`content` は deep merge、description は「指定 → 既存 → `4XX` などの範囲名 → Python の `http.client.responses` の句 → `Additional Response`」。パラメータか body を持ち、`422`・`4XX`・`default` のいずれも無いときだけ、`422`（`HTTPValidationError`）と `ValidationError` / `HTTPValidationError` の定義を足す。
- **Input / Output の分離（P4-06。`SeparateInputOutputSchemas`、既定 true）**: 判定のための個別の規則は持たない（Q-07、D-026）。パラメータ・body は validation モード、response model・追加 `responses` の model・stream の item は serialization モードで同じ生成器に `Add` し、`Definitions()` が pydantic の名前割り当てと同じに、**両方のモードで使われ、スキーマが異なるモデルだけ**を `-Input` / `-Output` に分ける（片方のモードでしか使われないモデルは異なるスキーマでも 1 つの名前のまま。自己参照のモデルは両方で使うと分かれる）。分かれるモデルを参照するモデル（`Parent` → `Child-Input`）も、参照先が違うので分かれる。`false` のとき response 側も validation モードで生成する（`Item` 1 つ）。**差を生むのは** `JSONSchemaer` / `JSONSchemaExtender` が mode で返す値を変えたときだけで、Python のようにデフォルト値を持つフィールドが出力で `required` になることはない。`json_schema_serialization_defaults_required` の既定は False なので、`description: str | None = None` を持つ `Item` は FastAPI 0.168.4 でも `Item` 1 つである（how-to ページの `Item-Input` / `Item-Output` の説明は古い）。出力だけ全メンバーを `required` にしたいとき（`model_config = {"json_schema_serialization_defaults_required": True}` 相当）と、出力だけのメンバー（`@computed_field` 相当。`readOnly: true`）は、`JSONSchemaExtra(mode)` が serialization のときに `required` / `properties` を返して書く（`examples/separate-openapi-schemas` の `SplitItem`、`core/openapi_separate_test.go`）。`Opt[T]`・`*T` + `omitzero`・default 付きのメンバーは入出力でスキーマが同じなので分かれない。`Body_<operationId>` モデルと同名のアプリのモデルは、FastAPI と同じく両方に `-Input` / `-Output` が付く（body モデルは validation、アプリのモデルは serialization）。期待値は実物の FastAPI（`core/testdata/gen_openapi_separate_golden.py`。tutorial001・002、`tests/test_openapi_separate_input_output_schemas.py` のアプリ、入れ子・再帰・generics・Opt・form の 13 ケース）。**FastAPI との差**: `false` でも computed field を持つモデルは FastAPI では分けたままだが（`_has_computed_fields`）、Go に computed field は無いので `false` は常に validation だけで生成する。
- **その他**: `Description` は最初の `\f` までを `strip` して使い、モデルの description も `\f` で切る。`OpenAPIExtra` は deep merge（dict は再帰、list は連結、それ以外は置換）。Go の `map` には順序がないので、キーはソート順になる。順序を指定したいときは `*openapi.Map[any]`（または `*schema.Object`）を値に渡す。callbacks は `Callbacks(router...)` の各ルートを `{name: {path: operation}}` にする（`include_in_schema=false` のルートも空の path item として残る。FastAPI と同じ）。webhooks は `App.Webhooks()` のルート。`components.schemas` はキー順。`securitySchemes` と operation の `security` は `routeSecurity`（P6-01）。
- **servers と root_path**: `Servers` は `servers`。リクエストの `root_path`（末尾の `/` を除く）が空でなく `RootPathInServers` が有効で、まだ `servers` に無ければ、先頭に `{"url": root_path}` を足す（`servers` が無い文書では `servers` が文書の最後に付く。FastAPI は出来上がった dict を書き換える）。
- **form model**: body の先頭が `*FormModel`（null 可）のとき、または body が複数あって form model が混ざるときは、FastAPI の `_apply_form_body_schema` と同じく `Body_<operationId>` モデルを作り、フィールド名を `field_<index>` にして生成した後で定義を書き換える（`properties` に form model 以外、`allOf` に form model と、null 可のときの `not` / `maxProperties: 0` の条件）。
- **response class**: `RedirectResponse`（既定 307、content なし）と `FileResponse`（content なし）も `ResponseClass[...]()` に渡せる。`ResponseClassInfo.StatusCode` がクラスの既定ステータス（FastAPI: コンストラクタの `status_code` の既定値。0 は 200）で、`Render` はハンドラが返した文字列（URL / パス）を応答にする。Starlette の `FileResponse` はクラスに media type を持たない（インスタンスに付く）ので、OpenAPI にも content は出ない。
- **examples**: `examples` タグ（JSON 配列）は schema の `examples`。名前付きの `openapi_examples` は `ParameterExamples(in, name, *openapi.Map[*openapi.Example])` と `BodyExamples(...)`（ルートの `RouteOption`）で渡し、パラメータの `examples` と body の media type の `examples` になる（body は単一のフィールドのときだけ。埋め込みでは FastAPI も失う）。**提案（未実装）**: 宣言の隣に書ける `openapi_examples:"{\"normal\":{\"summary\":\"..\",\"value\":..}}"` タグ（値は名前 → `openapi.Example` の JSON オブジェクト。キー順は JSON の順）。`internal/reflectx` のタグ表の変更が要るので別タスクにする。FastAPI には `style` / `explode` の引数が無く（`params.py` に無い）、移植は要らない。
- **ValidationError という名前のモデル**: 422 の定義（`ValidationError`・`HTTPValidationError`）が要るときは、同名のアプリのモデルを FastAPI と同じく上書きする（`definitions.update`）。
- **応答の順序**: `Responses` の 1 回の呼び出しのキーはソート順。FastAPI の挿入順にしたいときは、キーごとに `Responses` を呼ぶ（呼び出しは順に適用され、同じキーの上書きは位置を保つ）。`ResponsesOrdered` のような専用の API は足さない。
- **未対応（FastAPI との差）**: `include_in_schema=false` のモデルフィールド、form model の別名（`validation_alias` の選択肢）による `_get_form_model_schema`。1 ルートに複数メソッドがあるときの operation の順は登録順（FastAPI は `set` なので不定）。


### 8.4 ドキュメント UI とキャッシュ・拡張（P4-04、P4-05。実装は `core/docs*.go`、`core/openapi.go`）

**ルート**（`FastAPI.setup`）: `New` が `OpenAPIURL`（`/openapi.json`）、`DocsURL`（`/docs`）、`SwaggerUIOAuth2RedirectURL`（`/docs/oauth2-redirect`）、`RedocURL`（`/redoc`）のルートを用意する。名前は FastAPI の関数名（`openapi`、`swagger_ui_html`、`swagger_ui_redirect`、`redoc_html`）、スキーマには出ない。`OpenAPIURL("")` で全部無効、`DocsURL("")` で `/docs` と redirect ページが無効、`RedocURL("")` で `/redoc` が無効。GET と HEAD に答える（Starlette の `Route`）。

- **App のルータには入れない**。ディスパッチャが App のルートより先に並べる（FastAPI は `__init__` で登録するので、利用者の同じパスのルートに勝つ）。そのため `App.Routes()` には出ない（FastAPI の `app.routes` には出る。差分）。名前（`openapi`、`swagger_ui_html`、`swagger_ui_redirect`、`redoc_html`）は `URLPathFor` / `Request.URLFor` で引ける。
- **root_path はサーバ由来の値だけ**: `Request.RootPath()`（`conninfo.RootPath`。uvicorn の `--root-path`、マウントの接頭辞、`fastapitest.RootPath`）の末尾の `/` を除いたもの。`X-Forwarded-Prefix` などのヘッダは見ない（P8 のプロキシヘッダ処理が `RootPath` に反映したものだけが効く）。`/openapi.json` の `servers`、docs ページの `openapi_url` と oauth2 redirect の URL に前置する。
- **HTML は FastAPI とバイト一致**（`core/testdata/gen_docs_golden.py` で実物の本文を記録。13 アプリ・89 リクエスト。HEAD・OPTIONS・POST の 405 と `Allow: GET, HEAD`、末尾スラッシュの 307 を含む）。例外は次の 2 点。(1) タイトルと URL は書く場所に合わせてエスケープする（text と属性は `html.escape` と同じ `&amp; &lt; &gt; &quot; &#x27;`、JavaScript の `'...'` の中は `\u0027` などの `\uXXXX`）。FastAPI は埋め込むだけで、`</title><script>` を含むタイトルで注入できる。`&`、`'`、`"`、`<`、`>` を含まない文字列ならバイトは同じ。含む場合はバイトが違う（`Tom's API` は `Tom&#x27;s API`、`&` は `&amp;`、JS リテラルの中の `'` と `&` は `\u0027` と `\u0026`）が、描画されるページは同等。(2) `swagger_ui_parameters` の値（`map[string]any`）は順序を持たないので、既定のキーの後ろにソート順で並べる。順序が要る値は `*openapi.Map[any]` で渡す。
- **HTML 安全な JSON**: パラメータと `init_oauth` は `json.dumps`（区切りは `, ` と `: `、`ensure_ascii`）の書式で書き、`<` `>` `&` を `\u003c` `\u003e` `\u0026` にする（U+2028 と U+2029 は ASCII 外なので `\uXXXX` になる）。`</script>` や `<!--` で閉じられない。書けない値（チャネルなど、JSON の文法に合わない `json.Number`）は `Build` のエラー（`SwaggerUIParameters` / `SwaggerUIInitOAuth`）。不正な UTF-8 は U+FFFD にする。fuzz（`FuzzDocsJSON`）が確かめる。

**公開 API**（`custom-docs-ui-assets` 用。FastAPI の `fastapi.openapi.docs`）:

| Go | FastAPI |
|---|---|
| `SwaggerUIHTML(SwaggerUIConfig) (*HTMLResponse, error)` | `get_swagger_ui_html`（`OpenAPIURL`、`Title`、`SwaggerJSURL`、`SwaggerCSSURL`、`SwaggerFaviconURL`、`OAuth2RedirectURL`、`InitOAuth`、`Parameters`） |
| `ReDocHTML(ReDocConfig) *HTMLResponse` | `get_redoc_html`（`OpenAPIURL`、`Title`、`ReDocJSURL`、`ReDocFaviconURL`、`DisableGoogleFonts` = `with_google_fonts=False`） |
| `SwaggerUIOAuth2RedirectHTML() *HTMLResponse` | `get_swagger_ui_oauth2_redirect_html` |
| `SwaggerUIDefaultParameters() map[string]any` | `swagger_ui_default_parameters`（コピー） |

文字列フィールドの空は FastAPI の既定値（jsDelivr の `swagger-ui-dist@5`、`redoc@2`、`https://fastapi.tiangolo.com/img/favicon.png`）。ハンドラは `*HTMLResponse` を返せる（`Out = *fastapi.HTMLResponse`）。`/docs/oauth2-redirect` の本文は swagger-ui v4.14.0 の固定の資産で、出典とライセンスは `NOTICE` にある。

**キャッシュ**: 文書 JSON のバイトは `Build` ごと、root_path ごとに 1 回だけ作る（`/openapi.json` は 2 回目以降、作ったバイトをそのまま返す）。root_path ごとのキャッシュは最近使った 32 個まで（LRU。パラメータ付きマウントの `/{tenant}/api` のようにクライアントが値を選べても、使われている root_path は押し出されず、メモリは有界）。`OpenAPIJSON()` は共有のバイトの**コピー**を返す。後からルートを足すと次の `Build` が文書とバイトを作り直す。

**拡張**（`extending-openapi`）: `app.SetOpenAPIFunc(func(*App) (*openapi.Document, error))` が生成を差し替える（FastAPI の `app.openapi = custom_openapi` と `app.openapi_schema` のキャッシュに当たる）。関数は `Build` ごとに 1 回だけ呼ばれ、結果が `OpenAPI()`・`OpenAPIJSON()`・`/openapi.json`・docs で使われる。組み込みの生成器は `app.GenerateOpenAPI()`（`get_openapi(routes=app.routes)`。毎回新しい文書を返し、入れ子の値もルート定義や他の文書と共有しないので、書き換えてよい）。関数の中で `App.OpenAPI()` を呼ぶとエラーになる（デッドロックしない）。エラー・nil の文書・panic は `Build` のエラー。`SetOpenAPIFunc(nil)` で戻す。

**条件付き**（`conditional-openapi`）: `OpenAPIURL(settings.OpenAPIURL)` に設定の値を渡す。空なら文書と docs が無効になる。

---

## 9. ミドルウェア・lifespan・BackgroundTasks・WebSocket

```go
type Middleware = func(http.Handler) http.Handler
type CallNext func(ctx context.Context, r *Request) (*StreamingResponse, error)
func HTTPMiddleware(fn func(ctx context.Context, r *Request, next CallNext) (Responder, error)) Middleware
func (a *App) AddMiddleware(mw Middleware) // 後から追加したものほど外側（D-010）

type LifespanFunc func(ctx context.Context, app *App) (State, ShutdownFunc, error)
type ShutdownFunc func(ctx context.Context) error
type LifespanOption interface{ AppOption; RouterOption }
func Lifespan(fn LifespanFunc) LifespanOption // New と NewRouter の両方に渡せる

func (b *BackgroundTasks) AddTask(fn func(ctx context.Context) error)
```

- **lifespan**（P7-10）: `Lifespan` は App にも `NewRouter` にも渡せる（FastAPI の `FastAPI(lifespan=)` と `APIRouter(lifespan=)`）。App と、`IncludeRouter` したルータ（別のルータ経由も）の lifespan は FastAPI の `_merge_lifespan_context` と同じく**1 本の連鎖**になる。
  - 起動は App → 含めたルータを include の順に深さ優先（ルータ、その子、次の兄弟）。停止は逆順で、停止が失敗しても残りは実行し、エラーは `errors.Join` で返す。
  - `State` は 1 つにマージする。同じキーは**先に起動した側（親）が勝つ**（`{**nested, **original}`）。リクエストにはマージ結果の shallow copy が渡る（`Request.State()`。ハンドラが書き換えても lifespan の State や他のリクエストに漏れない）。どの lifespan も State を返さなければ nil。
  - 起動に失敗したら、起動済みの lifespan を逆順で停止してから起動のエラー（停止のエラーがあれば Join）を返す。起動のエラーを返した lifespan の `ShutdownFunc` は実行しない。停止は呼び出し側の ctx が取り消されていても実行する（`WithoutCancel`）。`Startup` は `Build` の後に動く。`Build` が失敗したら lifespan は動かない。uvicorn は `Startup` のエラーで終了コード 3。
  - `Shutdown` はまず実行中の BackgroundTasks を待ち、その後で lifespan を停止する。待ちが ctx の期限切れで終わったときは、`ShutdownFunc` に ctx の値を引き継ぎ取り消しは引き継がない新しい ctx（期限は 5 秒。固定値で、オプションは無い）を渡す（期限切れの ctx では `pool.Shutdown(ctx)` などが即失敗するため）。`Shutdown` の戻り値は待ちのエラーと停止のエラーの Join。起動していなければ何もしない（冪等）。`Startup` を停止なしで 2 回呼ぶとエラー（`fastapitest` は同じ App のクライアントで共有する）。
  - 同じルータを 2 回 include すると lifespan も 2 回動く（FastAPI と同じ）。マウントした `*App`（sub-application）の lifespan は連鎖に入らず、親の `Startup` は起動しない（Starlette の `Mount` と同じ。呼び出し側が `sub.Startup` / `sub.Shutdown` を呼ぶ）。sub-app のリクエストの `State` は親のものを引き継ぐ。
  - `Startup` と `Shutdown` は App ごとに直列化され、lifespan 関数はそのロックを持ったまま動くので、lifespan の中から同じ App の `Startup` / `Shutdown` を呼ぶとデッドロックする。`Startup` の完了前に届いたリクエストは state 無しで処理される（準備完了のゲートは無い。uvicorn と fastapitest は起動後に受け付ける）。`Request.State()` の shallow copy は最初の呼び出しで 1 回だけ作る（読まないリクエストはコピーしない）。
  - FastAPI との差: 連鎖は `include_router` の時点のスナップショットではなく `Startup` 時に読む（include は live）。FastAPI は内側の lifespan が失敗すると、`try/finally` の無い外側の `yield` 以降を**実行しない**が、Go の `ShutdownFunc` は起動済みなら必ず実行する（`finally` と同じ）。`on_startup` / `on_shutdown` / `on_event` は対象外。
- `Middleware` は型の別名なので、任意の `func(http.Handler) http.Handler` をそのまま渡せる。
- **`HTTPMiddleware`**（P7-01。`BaseHTTPMiddleware` / `@app.middleware("http")` 相当）: `next` は下流のボディをストリームのまま持つ `*StreamingResponse` を返す。ステータス・ヘッダ（`Set-Cookie` などの複数値は `http.Header` のまま）・`Content` を変えて返せる（Starlette の `call_next`）。期待値は実物の FastAPI から作った golden（`core/testdata/middleware_golden.json.gz`、生成は `gen_middleware_golden.py`。248 リクエスト。順序・ヘッダの追加・差し替え・例外・ストリーミング・body 読み取り・マウント・body limit。ステータス・ヘッダ・本文と、ミドルウェア・ハンドラ・タスク・依存の終了の実行順のログを比べる）で検証している。
  - **位置**: スタックの中では ServerError 層の内側、例外層の外側（§4.3）。関数が返した error は例外ハンドラに渡らず ServerError 層が 500 にする（`*HTTPException` も同じ。Starlette と同じ）。エラーで答えたいときは `JSONResponse` などを返す。下流の例外（ハンドラの無い error や panic）は `next` の error として返る。そのまま返せば元の panic 値が ServerError 層に渡り（`http.ErrAbortHandler` も保たれる）、応答に置き換えれば握りつぶせる（Starlette の `try: await call_next(...) except`）。
  - **body のキャッシュ**: 関数が `BodyBytes`・`JSON`・`FormData` で読んだ本文は、下流も同じバイト列を読む（`r.Body` がキャッシュに差し替わる。2 回読んでもよい）。`Stream` を最後まで読むと下流の本文は空、途中までなら残りが下流に届く（`_CachedRequest`）。
  - **実装**: 下流は `iter.Pull` のコルーチンとして動く。書き込み（`WriteHeader`・`Write`）が `next` の応答（先頭）と本文のチャンクになり、取り出されるまで下流は止まっている（backpressure。goroutine は増やさず、`finish` が必ず最後まで走らせるので漏れない）。下流はキャンセルできる context（リクエストの ctx の子）で動き、関数が `next` の応答を最後まで取り出さずに終わったとき（別の応答を返した、読むのをやめた）は、下流がまだ終わっていなければ `finish` がそれを cancel する（Starlette: 応答を送り終えたので `receive` が `http.disconnect` を返し、StreamingResponse が止まる）。無限に流す下流も ctx を見れば終わる。見ないものは、放棄後に書いたバイト数が 1 MiB を超えると `Write` が error（`errAbandoned`。`context.Canceled` と `io.ErrClosedPipe` を包み、`isTransportError` が真）を返して終わる。それまでの `Write` は黙って捨てられるので、有限の下流（とその BackgroundTasks）は邪魔されない（Starlette の `send_no_error`）。関数が返した応答が `next` の応答そのもの（`Content` や状態・ヘッダを変えたものを含む。`Background` が無いもの）のときは、`StreamingResponse.WriteResponse` の goroutine と channel を通さず、リクエストの goroutine で本文を書く（`downstream.writeDirect`。反射は使わない）。性能（`BenchmarkHTTPMiddleware`、混んだマシンでの実測。幅がある）: 標準ミドルウェアは 1〜3 個でも 8 allocs/op のまま（+0）、`HTTPMiddleware` は 1 層で約 4〜5µs・39 allocs/op、1 層増えるごとに約 +4〜5µs・+30 allocs（`iter.Pull` のコルーチン、キャンセル可能な ctx、`NewRequest`、捕捉用の writer とヘッダの複製）。ミドルウェアが無いときは増えない（hello は 8 allocs）。
  - **差**: ① 何も書かずに戻った下流は 200 で本文なし（net/http の意味。Starlette の `RuntimeError: No response returned.` は ASGI 固有）。② `next` は 1 回だけ呼べる（2 回目は error）。③ 下流の `ResponseWriter` は `Hijacker`・`ReaderFrom`・`Unwrap` を持たない（書いたものはクライアントではなくミドルウェアに行く）。したがって `http.NewResponseController` の `SetWriteDeadline`・`SetReadDeadline`・`EnableFullDuplex` は `http.ErrNotSupported` を返し、WebSocket 以外の `Upgrade`（h2c など）が `HTTPMiddleware` を通ると `Hijacker` を失う（本物の接続を渡すと、書いたものがミドルウェアを迂回してしまうため）。`Flusher`・`FlushError` は持ち、1xx（early hints）はそのままクライアントへ送る。④ WebSocket のハンドシェイクは関数を通らない。⑤ BackgroundTasks と request スコープの cleanup は、関数が戻り本文を書き終える中で下流の最後の部分として走るので、ミドルウェアの `:out` より後（FastAPI と同じ順）。ただし ASGI ミドルウェア相当（標準の `func(http.Handler) http.Handler`）がルートの外側・例外層の外側にあるとき、そのミドルウェアの `:out` との前後は FastAPI と違う（FastAPI はルートを包む ASGI ミドルウェアの中でタスクが走り、ここは全スタックの後）。
- **リクエスト本文の上限**（P5-02。`MaxBodySize(n)`。`advanced/request-body-limits`）: app・router・include・route に指定でき、**最も内側の指定が勝つ**（`combineCommon`。route > router > include > 親の router > app）。`MaxBodySize(0)` は空の本文だけを許す。指定が無ければ無制限（FastAPI と同じ。D-073 で既定は変えないと確定。公開サーバ向けの値は `SafeLimits()`）。マウントした `*App` は親の上限を継承し、自分のを指定すればそれになる。include の上限の下にある `AddRoute` と `Mount` は include の上限を受ける（`wrap_app_with_body_limit`。`AddRoute` 自身の `MaxBodySize` は Go の拡張）。WebSocket と lifespan には効かない。
- **`SafeLimits()`（P5-11、D-073。FastAPI にない拡張）**: 既定（FastAPI と同じ無制限）は変えず、公開サーバ向けの値を opt-in で一括設定する `AppOption`。App が自分で指定した上限（`New(MaxBodySize(n), SafeLimits())` でも `New(SafeLimits(), MaxBodySize(n))` でも）はそのまま残り、router・include・route の指定は通常どおり内側が勝つ（本文の上限が要るルートは自分の `MaxBodySize` を指定する）。設定する値と、どの上限に効くか:

  | 上限 | 値 | Starlette / FastAPI の既定 | 何を守るか | 超えたときの応答 |
  |---|---|---|---|---|
  | `MaxBodySize` | 100 MiB | 無制限 | リクエスト全体（ファイルとフィールドの合計）。**ファイル 1 つの大きさには専用の上限がなく**、この値が唯一の上限 | `Content-Length` が超過: 平文の 413 `Content Too Large`。読みながら超過: 413 `{"detail":"Content Too Large"}` |
  | `MaxFormFiles` | 100 | 1000 | アップロードしたファイルは spool され、リクエストの終わりまで一時ファイルと開いた fd を 1 つずつ使う。フォームは依存（認証を含む）より前に解析されるので、未認証のクライアントでも 1 リクエストで最大この数の fd を握らせられる。1000 は典型的な Linux プロセスの fd 上限（1024）をほぼ使い切る | 400 `{"detail":"Too many files. Maximum number of files is 100."}` |
  | `MaxFormFields` | 1000 | 1000（同じ。明示するだけ） | ファイル以外のフィールドの数（小さなフィールドを大量に並べるフォームの CPU とメモリ） | 400 `{"detail":"Too many fields. Maximum number of fields is 1000."}` |
  | `MaxFormPartSize` | 1 MiB | 1 MiB（同じ。明示するだけ） | テキスト part 1 つの大きさ（メモリに保持する）。**ファイルには効かない** | 400 `{"detail":"Part exceeded maximum size of 1024KB."}` |

  **100 MiB は「アップロード向け」の値**: JSON や urlencoded の本文は全部メモリに読むので、同じ値が「1 リクエストがサーバにバッファさせられる量」にもなる（同時 100 本で最大約 10 GiB）。アップロードを受けないルート・ルータには小さい `MaxBodySize`（JSON API ならせいぜい数百 KiB）を自分で指定する（内側が勝つ）。`SafeLimits()` のあとで App レベルを実質無制限に戻すには `MaxBodySize(math.MaxInt64)` と書く（0 は空本文だけを許し、負の値は Build エラー。「未設定」に戻す書き方はない）。マウントした App は親の 100 MiB を継承し、自分の `MaxBodySize` があればそれになる（`core/safelimits_test.go`）。

  `MaxFormFiles` を 100 にした根拠は上の fd の予算で、通常の画面（複数ファイルの添付）は 100 に届かない。それ以上を受けるルートは、その router か route に `MaxFormFiles` を指定する。値は定数なので、ほかの値が要るときは `SafeLimits()` を使わず上限を個別に指定する。超過の応答は、同じ値を個別の上限として指定したときと**同じ形式**（`core/safelimits_test.go` が両方を比べる）。WebSocket と lifespan には効かない（`MaxBodySize` と同じ）。使い方は `examples/request-body-limits`（`safeLimits`）。
  - **数え方**: 上限を持つ最も外側の層が、リクエストごとに `*bodyLimiter` を 1 つ作り、`r.Body` をそれに差し替える（context にも入る）。内側の層（route・include・マウントした App）は新しく作らず、その上限を書き換える。すでに読んだバイト数が新しい上限を超えていれば 413（ミドルウェアが app の上限で読んだ本文を、route の小さい上限が改めて検査する）。読んだバイトを数え、Content-Length が上限を超えていれば 1 バイトも読まずに失敗する。失敗は `*http.MaxBytesError`（`errors.As`）で、`HTTPException(413)` を包むので、例外層が普通の例外として答える（`{"detail":"Content Too Large"}`）。`BodyBytes`・`Stream`・`FormData`・`io.ReadAll(r.Body)` のすべてに効く。
  - **応答の差し替え**: 宣言された Content-Length が現在の上限を超えているとき、**応答の開始時**に、ハンドラが何を返したか（本文を読まなかった場合、例外ハンドラの JSON 413 や 422 を含む）にかかわらず、`text/plain; charset=utf-8` の `Content Too Large`（413。長さ 17）に差し替える。ハンドラの副作用はそれまでに起きている。差し替えた後のハンドラの書き込みは `errReplaced`（`io.ErrClosedPipe` を包み、`isTransportError` が真）で失敗し、クライアントが切れたときと同じに扱われるのでハンドラは自分で終わる（FastAPI は例外でハンドラを打ち切る。panic にしないのは、chi の `Recoverer` のように panic を recover するミドルウェアが、本文が大きいだけのリクエストごとにスタックをログに出して 500 を書こうとするのを避けるため。応答の BackgroundTasks は FastAPI と同じく始まらず、依存の cleanup は走る）。差し替え後の応答にハンドラが付けたヘッダ（Cookie・ETag など）は残らず、外側の層が先に付けたヘッダ（CORS・request id）は、差し替えを行う writer が作られた時点のスナップショットから復元されるので残る（route 以下の上限は、ハンドラが走る前に例外層の writer のヘッダを保存する）。したがって、正直な Content-Length を送るクライアントは常にこの平文の 413 を受け取り、JSON の 413 を受け取るのは chunked か Content-Length が実際より小さい（嘘の）リクエストだけ。route 以下の上限では、この差し替えは例外層の `ResponseWriter` で行うので、例外ハンドラの応答も対象になる（FastAPI の route の上限は `request_response` の例外処理を包む）。
  - **ミドルウェア**: アプリの上限の外側にあるミドルウェアは、上限を持つ層の内側にあるので（§4.3）、`HTTPMiddleware` の関数が本文を読んで失敗し、その error をそのまま返すと、上限の層が平文の 413 にする（応答が始まっていなければ）。マウントした App の中のミドルウェアが同じ失敗をしたときは、その App の ServerError 層が JSON の 413 にする（FastAPI: その App の `AppBodyLimitMiddleware`）。
  - **実装上の注意と差**: ① golden で `Body(media_type="application/octet-stream")` の `bytes`（`/parse`）は対象外（Go に生の `[]byte` の body 型は無い。`/json` が binder を通す経路を覆う）。② include した router の既定の 404 / 405 の応答には、FastAPI が掛ける include の上限を掛けていない。 ③ 読み取りの失敗は sticky ではない: 内側の層が上限を上げると、すでに読んだバイト数が新しい上限以下なら以降の読み取りは成功する（Starlette の `receive_with_limit` は状態を持たない）。ただし失敗した読み取りが捨てたバイトは戻らない。④ `MaxBodySize` の失敗は `*limitError` で、`errors.As(err, &*http.MaxBytesError)` と `HTTPException` は通るが、`err.(*http.MaxBytesError)` の型アサーションは通らない。
- **標準ミドルウェア**（P7-02〜04。パッケージ `middleware/`。`fastapi.middleware.{cors,gzip,trustedhost,httpsredirect}` の再エクスポート元である Starlette の 4 つ）: どれも `fastapi.Middleware`（= `func(http.Handler) http.Handler`）を返すコンストラクタで、`fastapi` ルートだけを import する（`core/...` は import しない）。設定は関数オプション。
  - **API**: `CORS(opts ...CORSOption)`（`CORSAllowOrigins`・`CORSAllowOriginRegex`・`CORSAllowMethods`・`CORSAllowHeaders`・`CORSAllowCredentials`・`CORSAllowPrivateNetwork`・`CORSExposeHeaders`・`CORSMaxAge`）、`GZip(opts ...GZipOption)`（`GZipMinimumSize`・`GZipCompressLevel`・`GZipExcludeContentTypes`、`DefaultGZipExcludedContentTypes()`）、`TrustedHost(allowedHosts []string, opts ...TrustedHostOption)`（`TrustedHostWWWRedirect`。**nil でも空でも登録時に panic** する。全許可は `[]string{"*"}` と明示する。環境変数や設定ファイルから読んだ一覧が空だったときに黙って全 Host を許可（fail-open）しないため。Starlette の `None`＝全許可・`[]`＝全拒否はどちらも意図して書く設定ではない。意図的な非互換）、`HTTPSRedirect()`。既定値は Starlette と同じ（CORS: methods `GET`・max_age 600・origin なし、GZip: `minimum_size` 500・level 9、TrustedHost: `www_redirect` true）。使い方は `app.AddMiddleware(middleware.CORS(...))`（FastAPI の `app.add_middleware(CORSMiddleware, ...)`）。登録時に局所的に判明する誤り（コンパイルできない `allow_origin_regex`（包む前の生のパターンで検査するので `a)|(b` も panic）、範囲外の圧縮レベル（`-1`、`0`〜`9` 以外。`-2` も）、`*` の位置が不正な TrustedHost のパターン）は `regexp.MustCompile` と同じく panic にする。
  - **位置と WebSocket**: ユーザーミドルウェアなので例外層の外側にあり（§4.3）、404・405・422・処理済みの例外の応答にも CORS ヘッダと圧縮が付く（Starlette と同じ）。アプリの本文上限（`MaxBodySize`）はこれらの外側なので、その 413 には CORS ヘッダが付かない（FastAPI の `AppBodyLimitMiddleware` と同じ）。WebSocket のハンドシェイク（`Upgrade: websocket`）は CORS と GZip は素通し、TrustedHost と HTTPSRedirect は検査・リダイレクトする（Starlette の `scope["type"]`）。
  - **CORS**（`middleware/cors.go`）: ハンドラが戻った後に、渡された `ResponseWriter` へ書いてはいけない（writer はプールに戻る。`middleware` のパッケージ doc に書いた）。preflight は `OPTIONS` + `Origin` + `Access-Control-Request-Method`。ミドルウェアが 200 `OK` か 400 `Disallowed CORS origin, method, headers, private-network`（失敗した項目を順に列挙）で答え、下流は呼ばない。`Vary` は preflight が固定の 1 値、通常の応答は下流の `Vary` を全部まとめて `, Origin` を足した 1 値（`Origin` が無い要求や許可されない origin でも付く）。credentials が有効なときは `*` を返さず要求の `Origin` を返す。`allow_origin_regex` は `^(?:…)$` で包んで完全一致にする（`re.fullmatch`。RE2 なので ReDoS は起きない。先読み・後方参照・`\Z` は使えず `\d` `\w` は ASCII のみ）。`allow_headers` は大文字小文字を区別せず、前後の空白（Python の `str.strip` と同じ Latin-1 の空白）を取って比べ、空の要素（`""`、`a,,b`）は許可されない。`*` のメソッドは `DELETE, GET, HEAD, OPTIONS, PATCH, POST, PUT, QUERY`。応答ヘッダの値は 1 要素のスライスをリクエスト間で共有する（容量 1。`Header.Add` は再割り当てするので安全だが、要素の直接代入はしない）。何も書かずに戻ったハンドラも、`WriteHeader` だけ・`Flush` だけのハンドラも、応答に CORS ヘッダが付く（Starlette は `http.response.start` を必ず送る。ハンドラが戻った時点で未開始なら適用する。panic のときは付けず、外側の層が答える）。**硬化（Starlette との差）**: 制御文字を含む `Origin` と `Access-Control-Request-Headers`（net/http のサーバは届けない）は反映せず、許可しない扱いにする。
  - **GZip**（`middleware/gzip.go`）: 判定は Starlette と同じ（`Accept-Encoding` の最初のヘッダに部分文字列 `gzip`、`Content-Encoding` が既にある・206・除外する Content-Type の既定リスト `DEFAULT_EXCLUDED_CONTENT_TYPES` は素通し、`type/*` と `application/grpc+...`、パラメータと大文字小文字は無視）。`minimum_size` は 1 回の書き込みで終わる応答にだけ効き、ストリーム（2 回以上の `Write`、または `Flush`）はサイズに関係なく先頭から圧縮して `Content-Length` を消し、書き込みごとに sync flush して 1 回の下流の `Write` にする。net/http では「最後の書き込み」が分からないので、最初の書き込みは「次の書き込み・`Flush`・ハンドラの終了」まで保留する（`minimum_size` 未満の最初の書き込みは生のまま、以上は圧縮したバイトを保留。生のコピーを持たないのでメモリは圧縮後の大きさ）。`Vary: Accept-Encoding` は圧縮したとき、またはクライアントが gzip を受けないが小さくない応答のときに付く（小さい応答・素通しには付かない）。コンプレッサは `sync.Pool`（`GZip()` のインスタンスごと。レベルはインスタンスで固定）。**差**（`docs/compat.md`）: ① `Trailer` を宣言した応答は圧縮せず素通し（宣言したトレーラの値が先頭ヘッダに混ざらないようにするため）。② 何も書かなかった応答（本文なし）は `minimum_size=0` でも素通し（Starlette は空の gzip を作る。204・304 にも gzip 本文を付けてしまう）。③ `Content-Type` が無い応答は、net/http が `Content-Encoding` のあるとき嗅ぎ取らないので、圧縮前の本文から嗅ぎ取った型を付ける（`Content-Type: nil` の応答は付けない）。④ `thread_minimum_size` は無い（イベントループが無い）。BREACH（秘密と攻撃者が選べる文字列が同じ応答に載ると長さから漏れる）の対策は無い（Starlette と同じ。godoc に注意を書いた）。
  - **TrustedHost**（`middleware/trustedhost.go`）: Host は `r.Host` だけを見る（`X-Forwarded-Host` は信頼しない。プロキシの後ろでは先にプロキシヘッダの層を置く）。構文は `starlette._utils.parse_host_header`（`internal/urlx.ParseHostHeader`）と同じで、加えて ASCII でないバイトは無効（Python は Latin-1 で読むが、Go の正規表現は UTF-8 を読んで Unicode の大文字小文字畳み込みでケルビン記号を `k` と見てしまうため。この拒否は `internal/urlx.ParseHostHeader` が行うので、`request.url` の組み立てにも同じ効果がある）。ポートは 65535 まで。パターンは小文字化して比べ、`*.example.com` は apex を含まず、`*` が含まれていれば何も検査しない（Starlette の `allow_any`）。`www.` を付けて一致する場合は 307（`www_redirect`）。リダイレクト先は `URL(scope)` から作り、netloc の前に `www.` を付ける（大文字小文字・ポートはそのまま）。
  - **HTTPSRedirect**（`middleware/httpsredirect.go`）: スキームは接続のもの（TLS か否か、WebSocket か）で、プロキシヘッダの層が上書きしたものがあればそれ（`X-Forwarded-Proto` は読まない）。URL は `URL(scope)`（Host が有効ならそれ、無効ならサーバのアドレス、どちらも無ければ 400 `Invalid host header`）。ポートが 80 / 443 なら落とす（`:000080` も）。他のポートは翻訳しない（`http://x:8080` は `https://x:8080`）。**差**: Starlette は IPv6 アドレスにポート 80 / 443 が付くとブラケットを落として `https://::1/` という URL を作る。ここではブラケットを残す。
  - **検証**: 実物の Starlette（参照 commit `a82d635`。pip の 1.10.0 より少し先で、TrustedHost がポートの範囲を見る）から作った golden（`middleware/testdata/middleware_golden.json.gz`、生成は `gen_golden.py`。9231 リクエスト。表は CORS 14 設定、GZip 8 設定 × `Accept-Encoding` 10 種 × 応答の形、TrustedHost 13 設定 × Host 87 種、HTTPSRedirect）と、Starlette の `test_cors.py`・`test_gzip.py`・`test_trusted_host.py`・`test_https_redirect.py` と FastAPI の `test_tutorial/test_cors`・`test_advanced_middleware` の移植、fuzz（`FuzzCORS`・`FuzzTrustedHost`・`FuzzHTTPSRedirect`・`FuzzGZip`）、ベンチマーク（`BenchmarkLayer`。CORS・TrustedHost・HTTPSRedirect は許可される origin / host で追加の割り当て 0、GZip の素通しは 0）。
- **`ProxyHeaders`・`SessionMiddleware`・`AuthenticationMiddleware` / `Requires`**（P7-06・P7-05。パッケージ `middleware/`。どれも `fastapi.Middleware` を返し、`fastapi` ルートと `internal/*` だけを import する）。
  - **`ProxyHeaders(opts ...ProxyHeadersOption)`**（uvicorn の `ProxyHeadersMiddleware`。ロジックは `internal/proxyheaders` にあり、uvicorn パッケージの `--proxy-headers` も P8-09 でこれを使う）。接続の相手（`Request.Client`）が**信頼するアドレス**のときだけ、`X-Forwarded-Proto`（`http`・`https`・`ws`・`wss` のいずれか。最後の 1 本。WebSocket は `ws` 形に）で**スキーム**を、`X-Forwarded-For`（複数ヘッダは 1 つのリスト。**右から**走査して最初の信頼できない要素）で**クライアント**を上書きする。信頼しない相手のヘッダは無視する（偽装できない）。信頼するアドレスは `ProxyHeadersTrustedHosts(entries ...string)`（リスト形。カンマで分けない）か `ProxyHeadersForwardedAllowIPs(text)`（`--forwarded-allow-ips` のカンマ区切り形）で渡し、IP・CIDR（ネットマスク・ホストマスクの形も）・リテラル（unix ソケットのパスなど）・単独の `*` を取る。既定は `127.0.0.1` だけ。**`*` は任意のクライアントに自分のアドレスとスキームを決めさせる**ので、プロキシ以外から到達できないときだけ使う。上書きは `internal/conninfo.Info`（`Scheme`・`Client`）に書き、`Request.Client()`・`AbsoluteURL()`・`TrustedHost`・`HTTPSRedirect` に反映される（`http.Request` の `RemoteAddr` と `URL` は変えない）。**`TrustedHost`・`HTTPSRedirect` より外側**に置く（`AddMiddleware` は最後に足す）。`X-Forwarded-Host` は読まない（uvicorn と同じ）。
  - **`SessionMiddleware(secret string, opts ...SessionOption)`**（Starlette の `SessionMiddleware`）。cookie は itsdangerous の `TimestampSigner`（HMAC-SHA1、鍵は `sha1("itsdangerous.Signer" + "signer" + secret)`、`値.タイムスタンプ.署名`）で署名した、セッションの JSON（Python の `json.dumps` と同じバイト列）の base64 で、**Starlette が作った cookie を検証でき、ここで作った cookie を Starlette が検証できる**（実物の itsdangerous・Starlette から作った golden とバイト単位で一致）。オプションは `SessionCookieName`・`SessionMaxAge(d)`（既定 14 日。0 と負の値も有効）・`SessionNoMaxAge()`・`SessionPath`・`SessionSameSite`（`SameSiteLax`（既定）・`SameSiteStrict`・`SameSiteNone`）・`SessionHTTPSOnly`・`SessionDomain`・`SessionPartitioned`。**空の secret、不正な cookie 名・パス・ドメイン・SameSite は登録時に panic**（Set-Cookie への属性の注入を防ぐ）。cookie は常に `httponly`、既定は `path=/; samesite=lax` で Secure なし（Starlette と同じ。本番では `SessionHTTPSOnly(true)`）。署名はするが暗号化はしないので、中身はクライアントから読める。鍵の入れ替え（複数の secret）には対応しない。署名の検証は定数時間（`hmac.Equal`）。
  - **`Session` と取り出し**: `SessionOf(r *http.Request) *Session`（`request.session`。ミドルウェアが無ければ panic）、`SessionFromContext(ctx)`。`Session` は dict 相当で（キーは追加順）、`Get`・`Set`・`Delete`・`Pop`・`PopItem`・`Clear`・`Update`・`SetDefault`・`Len`・`Keys`・`All`・`Map`・`MarshalJSON`・`Accessed`・`Modified`。値は JSON（`nil`・`bool`・`string`・`int64`・`*big.Int`・`float64`・`[]any`・`map[string]any`）に正規化してコピーする（構造体は JSON の形の map になる。JSON にできない値は `Set` が error を返す）。`SessionOf` で取り出す・変更するとアクセス済みになり**応答に `Vary: Cookie`**、変更して空でなければ `Set-Cookie`（保存）、**有効な cookie から読んだセッションを空にしたときだけ** 削除の `Set-Cookie`（`null`、`expires=Thu, 01 Jan 1970 00:00:00 GMT`）、変更が無ければ送らない。cookie の読み出しと検証は初めて使ったときに行う（使わないリクエストは HMAC を計算しない）。不正な cookie（署名・期限・JSON・オブジェクトでない）は空のセッション。WebSocket のハンドシェイクは読めるが `Set-Cookie` は付かない。`Request.Session()` は `core` に無いので（このタスクの範囲外）`middleware.SessionOf(req.HTTPRequest())` を使う。
  - **`AuthenticationMiddleware(backend AuthenticationBackend, opts ...AuthenticationOption)`**（Starlette の `AuthenticationMiddleware`）。`AuthenticationBackend.Authenticate(ctx, conn *fastapi.Request) (*Authentication, error)` が `nil, nil` なら匿名（`UnauthenticatedUser` と空の `AuthCredentials`）、`*AuthenticationError`（`errors.As` で包んでも可）なら `AuthenticationOnError`（既定は 400 とメッセージの平文）、それ以外の error は panic で伝え ServerError 層が 500 にする（メッセージはクライアントに出ない）。WebSocket のハンドシェイクは 403（接続を accept 前に閉じる）。`User` インターフェース（`IsAuthenticated`・`DisplayName`・`Identity`）、`SimpleUser`・`UnauthenticatedUser`・`AuthCredentials`（`NewAuthCredentials`）。`UserOf(r)`・`AuthOf(r)`・`AuthFromContext(ctx)`・`HasRequiredScope(r, scopes...)`（`request.user` / `request.auth` / `has_required_scope`。ミドルウェアが無ければ panic）。
  - **`Requires(scopes []string, opts ...RequiresOption) fastapi.Middleware`**（`@requires`）。ハンドラを包むか `Mount` する。スコープが足りない要求は `RequiresStatus(code)`（既定 403。100〜599 以外は panic）で `{"detail":"<理由句>"}` の JSON、`RequiresRedirect(name)` なら `url_for(name)?next=<要求の URL>` への 303。ミドルウェアが直接書くので、App の例外ハンドラは通らない（ハンドラの中で FastAPI の `HTTPException` を使いたいときは `HasRequiredScope`）。ルート単位のミドルウェアのオプションは無い（今は `Mount` するか、`HasRequiredScope` を使う）。
  - **uvicorn との差・Starlette との差**: ① ProxyHeaders はクライアントを IP として検証せず、uvicorn と同じく文字列のまま通す（`X-Forwarded-For: unknown` はクライアント `unknown`。信頼するかどうかの判定だけが IP・ネットワーク・リテラルの完全一致）。② ProxyHeaders のポートは Python の `int()` と同じ書式（`+80`、`1_0`、空白）を読むが、`int64` を超える値は「数でない」扱い。③ Session の署名の base64 は URL セーフのアルファベットのみ（Python は範囲外の文字を読み飛ばす）。署名済みで中身が JSON のオブジェクトでない cookie は、Starlette は 500 だがここでは空のセッション。④ `Session.Delete`（`del session[k]`）は無いキーでは変更扱いにしない（Python は `KeyError`）。⑤ `AuthenticationMiddleware` は WebSocket で `on_error` を呼ばない（Starlette は呼んで結果を捨てる）。
  - **検証**: 実物の uvicorn（参照 commit `2a9369d`）の `proxy_headers.py` から作った golden（`middleware/testdata/proxyheaders_golden.json.gz`、生成は `gen_proxyheaders_golden.py`。信頼リスト 1188 組、`_parse_host_port`、XFF 648 組、scope 39240 組）と uvicorn の `test_proxy_headers.py` の全ケース、実物の itsdangerous 2.2.0 と Starlette から作った golden（`sessions_golden.json.gz`、生成は `gen_sessions_golden.py`。署名 275・検証 1456・`SessionMiddleware` 932 リクエスト。Set-Cookie をバイト単位で比べる）と Starlette の `test_session.py`・`test_authentication.py` の移植、fuzz（`FuzzParseHostPort`・`FuzzResolve`・`FuzzProxyHeaders`・`FuzzTimestampSigner`・`FuzzSessionCookie`・`FuzzSessionValues`）。使い方は `examples/proxy-headers`・`examples/sessions`・`examples/authentication`。
- `AddTask` はクロージャで引数を束ねる（`in.BG.AddTask(func(ctx context.Context) error { return sendEmail(ctx, addr) })`）。タスクの ctx はリクエストと独立で、graceful shutdown のタイムアウトで cancel される。1 リクエスト内は逐次実行で、エラーはログに出して残りを止める（FastAPI と同じ）。
- `Request` は `*http.Request` を埋め込む。`Method`、`URL`、`Header`、`Context()`、`Cookie()`、`PathValue()` などをそのまま使える。Request の読み取り系メソッドは ctx を取らない（`r.Context()` が支配する。net/http の流儀）。
- **改名は Go / net/http と衝突する名前だけ**（C-13）。それ以外は Starlette の名前を Go の命名にしたものを使う。`HTTPConnection` は共通の読み取りを全部持つので（`HTTPRequest` / `App` / `State` / `Client` / `Headers` / `QueryParams` / `CookieMap` / `AbsoluteURL` / `BaseURL` / `PathParams` / `URLFor`）、Security などは `*Request` と `*WebSocket` の両方を同じコードで扱える。

  | Starlette | FastAPI Go | 改名の理由 |
  |---|---|---|
  | `request.url` | `AbsoluteURL() URL` | `http.Request.URL` フィールドと衝突 |
  | `request.cookies` | `CookieMap() map[string]string` | `http.Request.Cookies()` と衝突 |
  | `await request.body()` | `BodyBytes() ([]byte, error)` | Go の流儀（`Body` はフィールド） |
  | `await request.json()` | `JSON(v any) error` | 値を受ける形にした（`*any` は Python の `json.loads` 相当） |
  | `await request.form()` | `FormData() (*FormData, error)` | 型名と同じ名前のメソッド |
  | `request.stream()` | `Stream() iter.Seq2[[]byte, error]` | 空の末尾チャンクは返さない |
  | `request.headers` / `query_params` / `path_params` / `client` / `state` / `base_url` / `url_for` | `Headers()` / `QueryParams()` / `PathParams()` / `Client()` / `State()` / `BaseURL()` / `URLFor()` | 改名なし |

  `State()` は `*RequestState`（Starlette の `State`。lifespan の `State`（`map[string]any`）の shallow copy から始まる、排他制御付きの値の入れ物）を返す。`request.state.user = u` は `req.State().Set("user", u)`、`request.state.user` は `v, ok := req.State().Get("user")`、`del request.state.user` は `Delete("user")`。`Range(func(k string, v any) bool)` / `All()`（`iter.Seq2`）はスナップショットを走査するので、走査中に `Set` / `Delete` してよい。`Map()` は通常の `State`（`map[string]any`）のコピー、`MarshalJSON` でそのまま JSON にできる。ParallelDependencies / Concurrent の兄弟が同時に書いてもよい（P2-28。素の `map` だった間は回復できない `fatal error: concurrent map writes` になった）。`App.State()`（`app.state`）と lifespan が返す `State` は従来どおりの `map[string]any` で、`Startup` 前に埋める（同期しない）。

  `BaseURL` / `URLFor` / `AbsoluteURL` は `URL` 型（Starlette の `URL`。`Std()` で `*url.URL`）、`QueryParams()` は `QueryParams` 型（`URLValues()` で `url.Values`）を返す。
- **`Get` の意味**（Starlette / FastAPI と一致させている。取り違えやすいので表にする）:

  | 型 | `Get` / `Value` | 全部 | 備考 |
  |---|---|---|---|
  | `Headers` | **最初**の値 | `GetList` | 名前は大文字小文字を区別しない。値は latin-1 デコード |
  | `QueryParams` | **最後**の値 | `GetList` | `Equal` は 1.10 の安定ソート比較 |
  | `FormData` | **最後**の項目（`Get`）、最後が文字列なら `Value` | `GetList` / `Values` / `Files` | |
  | `url.Values`（net/http） | 最初の値 | — | `QueryParams.URLValues()` の結果に注意 |
- `WebSocket` の I/O メソッドは ctx を取る（`Accept(ctx, opts...)`、`ReceiveText(ctx)`、`SendJSON(ctx, v)`、`IterText(ctx) iter.Seq2[string, error]` など）。Starlette の `client_state` / `application_state` は `ClientState()` / `ApplicationState()`（`State()` は HTTPConnection の state）。

### 9.1 WebSocket API（P9-04）

```go
func NewWebSocket(w http.ResponseWriter, r *http.Request) *WebSocket // サーバ / http.Handler / テスト用。defer ws.Abort() で解放する
func (ws *WebSocket) Accept(ctx context.Context, opts ...AcceptOption) error // AcceptSubprotocol / AcceptHeaders / AcceptConfig
func (ws *WebSocket) SendDenialResponse(ctx context.Context, resp Responder) error // accept 前に通常の HTTP レスポンスで拒否
func (ws *WebSocket) ReceiveText / ReceiveBytes / ReceiveJSON(ctx, v) / ReceiveJSONMode(ctx, v, mode)
func (ws *WebSocket) ReceiveMessage(ctx) (data []byte, binary bool, err error)  // Starlette の receive()。型を事前に知らずに 1 メッセージを受ける（エコーサーバなど。P9-07、D-097）
func (ws *WebSocket) SendText / SendBytes / SendJSON(ctx, v) / SendJSONMode(ctx, v, mode)
func (ws *WebSocket) IterText / IterBytes / IterJSON(ctx) iter.Seq2[T, error]; func IterJSON[T any](ctx, ws) iter.Seq2[T, error]
func (ws *WebSocket) Close(ctx context.Context, code int, reason string) error
func (ws *WebSocket) Shutdown(ctx context.Context, code int, reason string) error // サーバの graceful shutdown 用（uvicorn は 1012）。ctx が終わったら待つのをやめる
func (ws *WebSocket) Abort()                                  // 解放。冪等
func (ws *WebSocket) Subprotocols() []string
type WebSocketConfig struct { MaxMessageSize; MaxQueue; PingInterval; PingTimeout; CloseTimeout; Deflate *WebSocketDeflate; CheckOrigin func(*http.Request) bool; Header http.Header; Track func(*WebSocket) (untrack func()) }
func (c WebSocketConfig) Validate() error
func WithWebSocketConfig(r *http.Request, cfg WebSocketConfig) *http.Request // サーバが設定を載せる
```

- **状態**: `ClientState` / `ApplicationState` は `WebSocketConnecting` → `WebSocketConnected` → `WebSocketDisconnected`（denial 中は `WebSocketResponse`）。クライアント側は、ハンドシェイクに応答した時点（Accept / accept 前の Close / denial）で CONNECTED、受信メソッドが切断を返した時点で DISCONNECTED になる。
- **accept 前**: `Close` は HTTP 403（uvicorn と同じ。code / reason は検証せず無視する）。`SendDenialResponse` は任意の `Responder` を通常の HTTP レスポンスとして返す（Starlette の `websocket.http.response.start/body` の置き換え。常に使える）。ハンドラが何もせずに返すと `Abort` が 500 を返す。
- **accept 後**: `Close` は close frame を送り、相手の応答を最大 close timeout 待つ（ctx が終わったら中断して transport を捨てる。応答が来なくても nil）。code は 1000–1003 / 1007–1014 / 3000–4999、reason は 123 バイト以下の UTF-8 で、違反は `ErrWebSocketUsage` で何も送らない。`SendText` の不正な UTF-8 も同様。
- **切断コード**（uvicorn 準拠）: 相手の code と reason をそのまま `*WebSocketDisconnect` で返す。close frame なしの切断（wsproto の 1006）はハンドシェイク後なので **1005** に写像する。サーバ側の失敗（1009 サイズ超過、1011 keepalive 失敗）はその code。`Shutdown` の後は `Shutdown` の code。送信時に接続が失われていれば code 1006 の `*WebSocketDisconnect` を返し、`ApplicationState` は DISCONNECTED になる。
- **イテレータ**: `IterText` / `IterBytes` / `IterJSON` は、どの code でも `*WebSocketDisconnect` で正常終了する。ctx のキャンセル、状態エラー、JSON のデコードエラーは 1 回 yield して終わる。
- **JSON**: `SendJSON` は Python の `json.dumps(separators=(",", ":"), ensure_ascii=False)` と同じコンパクト形式（HTML をエスケープしない）。`ReceiveJSON` は `*any` に対して `jsonx.Parse`（Python `json.loads` 準拠。整数は `int64` / `*big.Int`、`1e400` は +Inf、NaN / Infinity は拒否。D-027 D3）、他の型には `encoding/json` を使う（P1-04 の schema デコードへの接続は後続タスク）。`mode` は `WebSocketModeText`（既定）/ `WebSocketModeBinary`。型違いの受信（text を期待して binary が来た）は `ErrWebSocketMessageType`（Starlette は None を返す）。
- **エラー**: `ErrWebSocketDisconnected`（Starlette の `WebSocketDisconnected`。close 後の送信、切断受信後の受信、accept 前の受信）、`ErrWebSocketUsage`（Starlette の `RuntimeError`。accept 前の送信、二重 accept、不正な mode / close 引数）。いずれも詳細を `%w` で包むので `errors.Is` で判定する。
- **サーバ連携**（P9-03・P9-08）: uvicorn は `--ws-max-size`・`--ws-max-queue`・`--ws-ping-interval`・`--ws-ping-timeout`・`--ws-per-message-deflate` と既定ヘッダ・接続レジストリを、`internal/wsconfig`（uvicorn は `core` を import しないので平易な型）でリクエストの context に載せる。`NewWebSocket` はこれを `WebSocketConfig` に写して使う（`MaxMessageSize`・`MaxQueue`・`PingInterval`・`PingTimeout`・`Deflate`（`ws_per_message_deflate` が真のとき既定の `&WebSocketDeflate{}`）・`Header`・`Track`）。`WithWebSocketConfig` で載せた設定があればそちらだけが使われる（サーバの設定とは合成しない。middleware やテストが丸ごと差し替える用途）。**サーバが何も載せないとき（素の `net/http`、`httptest.Server`）は `WebSocketConfig` のゼロ値**: メッセージ 16 MiB、keepalive の ping なし、permessage-deflate なし（クライアントが申し出ても交渉しない）、キュー 1、close timeout 10 秒。uvicorn の既定（20 秒の ping・timeout、圧縮あり）は `uvicorn.Run` のときだけ効く。ルートごとの上書きは `AcceptConfig`（下記）で、サーバの値の上に重ねる。`AcceptConfig(cfg)` は、設定されている（ゼロ値でない）フィールドだけを上書きする（`Track` とサーバの既定ヘッダは残る）。ゼロ値は「未設定」なので、**ルート側からサーバの ping や圧縮を切ることはできない**（`PingInterval` / `PingTimeout` に負値は `Validate` が拒否する。`MaxMessageSize` だけは負値で無制限）。`Track` は accept 後に呼ばれ、戻り値の関数は `Abort` で呼ばれる。サーバはこの対で接続レジストリを持ち、shutdown で各接続の `Shutdown(1012, "")` を呼ぶ。`Deflate`（`WebSocketDeflate`）は uvicorn の `ws_per_message_deflate` に当たり、不正な `Level` は `Validate` で検出する。
- **Origin**: 既定は uvicorn / Starlette と同じく全 Origin を許可する。Cookie などの暗黙の認証と併用する WebSocket は、`CheckOrigin` か自前のコードで Origin を検証しないと cross-site WebSocket hijacking の対象になる。拒否は HTTP 403。
- **net/http**: ハイジャックは `http.NewResponseController` 経由なので、`Unwrap()` だけを持つラッパー `ResponseWriter` でも動く。WebSocket ルート（P9-05）は `defer ws.Abort()` を呼ぶ。

### 9.2 WebSocket ルート（P9-05）

`WebSocketRoute(r, path, func(ctx, ws *WebSocket, in In) error, opts...)`。`In` は HTTP のハンドラと同じ入力 struct で、path・query・header・cookie・`depends`・`security` が使える（本体は無い）。束縛・検証・DI は HTTP ルートのソルバ（`solver`）を共有するので、lifespan 依存（`solver.life`）、`max_concurrency`、並列解決（`Concurrent`）、`Override` もそのまま効く。`ws` は `HTTPConnection` でもあり、入力 struct と依存の `*WebSocket` / `HTTPConnection` フィールドと、`Security` スキームの `Authenticate(ctx, conn)` の `conn` に同じ `*WebSocket` が渡る。OpenAPI には出さない。

- **実行の順序**（FastAPI の `websocket_session` と `get_websocket_app`）: 入力と依存を解決する → 検証エラーがあれば `*WebSocketRequestValidationError` → ハンドラ（接続の全期間）→ **function スコープ、次に request スコープの cleanup**（それぞれ後入れ先出し。FastAPI は両方の exit stack がハンドラを包む）→ エラーに応じた close。レスポンスが無いので request スコープの cleanup を別 goroutine には回さない。cleanup が受け取るエラーは、検証エラー、依存のエラー、ハンドラのエラー（panic ならその値）で、cleanup が別のエラーを返せば、close を決めるエラーはそれに置き換わる。cleanup の ctx は取り消されない（接続が切れても最後まで走る）。
- **エラーの扱い**: `*WebSocketException`（`errors.As` で包んでも可）はその code と reason で閉じる。`*WebSocketRequestValidationError` は **1008（policy violation）** で閉じ、reason は検証エラーの JSON を **123 バイトに収めた**もの（`validationReason`。pydantic の形 `{"type","loc","msg","input","ctx"}` のまま入れば全部、入らなければ `input` と `ctx` を落とし、それでも入らなければ `type` と `loc` だけ、それでも入らなければ入るだけの先頭のエラー、1 件も入らなければ `[]`。常に有効な JSON）。FastAPI は `reason` にエラーのリストをそのまま渡し、サーバが close frame に載せられない。accept 前の close は uvicorn と同じく HTTP 403（code と reason は捨てる）で、TestClient が示す「1008 の切断」は実サーバでは 403 になる（`fastapitest` の in-memory クライアントは code と reason を `WebSocketDenialError` で返す。§2.4）。close できない code（1005・1006 など）は reason なしで、それも駄目なら 1011 で閉じる。
- **`*WebSocketDisconnect`** をハンドラが返した場合（受信・送信メソッドの戻り値をそのまま返す書き方）は、正常な終了として扱い、報告も 500 もない（FastAPI は未処理の例外としてサーバが記録する）。それ以外のエラーと panic は HTTP と同じ ServerError 層へ行く（accept 前なら 500、accept 後は close フレームなしで接続を捨てる。uvicorn と同じく 1006）。ユーザーの `ExceptionHandler` は WebSocket には効かない（`*Request` を受ける型なので）。
- **WebSocket ルートでは使えない入力**: `*Request`（`HTTPConnection` か `*WebSocket` を使う）と `*BackgroundTasks`（レスポンスが無く、タスクが走らない。FastAPI は黙って捨てる）は、ルートの入力でも依存でも **Build のエラー**。`*Response` は渡されるがヘッダーとステータスは使われない（FastAPI と同じ）。オプションは `Name` と `Dependencies` だけ（他は登録時に panic）。
- **ミドルウェア**: ハンドシェイクは `HTTPMiddleware` を通らず、CORS と GZip は素通し、`TrustedHost` と `HTTPSRedirect` は検査し、`AuthenticationMiddleware` は 403 で閉じる（§9 のミドルウェアの節）。
- 実物との比較: WebSocket は HTTP の golden にならないので `compat/` の golden は無く、`core` の単体テスト、`examples/websockets` の実サーバ（`uvicorn.Server` と `internal/wsproto` のクライアント）での往復、`fastapitest.WebSocketConnect`（§2.4。P9-06）で FastAPI の `tests/test_ws_router.py`・`tests/test_tutorial/test_websockets` を再生して検証する。

### 9.3 Frontend（P7-08）

```go
app.Frontend("/", fastapi.FrontendDir("dist"))                                            // FastAPI: app.frontend("/", directory="dist")
router.Frontend("/", fastapi.FrontendFS(build), fastapi.WithFrontendFallback(fastapi.FallbackIndexHTML)) // router.frontend(..., fallback="index.html")
func FrontendDir(dir string) FrontendSource; func FrontendFS(fsys fs.FS) FrontendSource
func WithFrontendFallback(f FrontendFallback) FrontendOption        // FallbackAuto（既定）/ FallbackIndexHTML / Fallback404HTML / FallbackNone
func WithFrontendCheckDir(on bool) FrontendOption               // check_dir。無指定は "auto"（FASTAPI_ENV=development なら検査を飛ばし、無ければ警告）
```

静的なフロントエンドのビルド（SPA）を**優先度の低いルート**として配信する。ルータは、登録順に通常のルート（とマウント）を試し、パスだけが合って別のメソッドなら 405、続いて `redirect_slashes` を試し、**それでも無いときに初めて**フロントエンドを見る（最後が 404）。API ルート・マウント・docs が常に勝ち、登録の順は関係ない。複数のフロントエンドが合えば、パスが最も長いもの（同じなら先に登録したもの）。WebSocket のハンドシェイクと OpenAPI には関係しない。

- **配信**: GET と HEAD。ファイルは `StaticFiles` と同じ（`Content-Type`・`ETag`・`Last-Modified`・Range・304）。ディレクトリは `index.html`（ディレクトリ URL に `/` が無ければ 307 でスラッシュ付きへ。クエリは保つ）。他のメソッドは、ビルドにそのファイルがあれば 405（`Allow` なし）、無ければ 404（どちらも `HTTPException` なので `ExceptionHandler` が答える）。ファイル名は `staticfiles` と同じ規則で厳しく検査する（`..`・`//`・NUL・`\`・不正な UTF-8 は「無い」扱い）。`FrontendDir` はシンボリックリンクがディレクトリの外へ出るものを辿らない（`os.OpenRoot`）。**`FrontendFS(os.DirFS(dir))` はシンボリックリンクを辿る**（`fs.FS` は渡されたとおりに信頼する。`staticfiles.FollowSymlinks` と同じ注意で、信頼できない内容のディレクトリには使わない）。`FrontendDir` はリクエストごとに開き直す（新しいビルドがすぐ見える）。
- **fallback**: ビルドに無いパスの答え。`Auto` は `404.html` があればそれを 404 で、無ければ index.html（ナビゲーションのときだけ）、それも無ければ通常の 404。`IndexHTML` はナビゲーションに index.html を **200** で（それ以外は 404）、`404HTML` は 404.html を 404 で、`None` は通常の 404（`{"detail":"Not Found"}`）。ナビゲーションは `Accept` に `text/html` か `application/xhtml+xml` が q≠0 であること（`*/*` と `text/*` は含まない）。fallback のファイルも条件付きリクエストには 304。
- **依存**: app、router、include の `Dependencies` が GET と HEAD で走る（検証エラーは 422、依存のエラーはそのまま）。依存の `*Response` のヘッダーは応答に足され、`*BackgroundTasks` は応答の後に走る。他のメソッドでは走らない。**差**: function スコープの cleanup は応答を書く前に走る（FastAPI は応答を送った後）。
- **登録時の検査**: パスが空・`/` で始まらない・ソースが不正・fallback が不正は panic。ディレクトリが無い、明示した fallback のファイル（`index.html` / `404.html`）が無い、パスに `{}` がある、は Build のエラー（`WithFrontendCheckDir(false)` と、`FASTAPI_ENV=development` の既定ではディレクトリの検査をしない。その場合に無いままリクエストが来れば 500）。
- **公開名**: FastAPI の `fallback=` / `check_dir=` / `directory=` は、`WithFrontendFallback` / `WithFrontendCheckDir` / `FrontendDir`・`FrontendFS`（`core` は `staticfiles` を import できないので、配信は `core` に実装し、パスの規則だけ `internal/fspath` を `staticfiles` と共有する）。

### 9.4 マウントしたハンドラから例外ハンドラへ（P7-13）

```go
func RaiseHTTPException(w http.ResponseWriter, r *http.Request, exc *HTTPException)   // Starlette: StaticFiles の raise HTTPException(...)
```

`App.Mount` したハンドラ（`staticfiles.Handler` など）が 404・405・401 を App と同じ形で答えるための関数。Starlette では `StaticFiles` が `HTTPException` を投げ、その App の `ExceptionMiddleware` が答える（FastAPI の既定は `{"detail": "Not Found"}`、405 は `Allow: GET, HEAD` 付き）。

- **App の中**（`r` が `conninfo.Info` に App を持つ）では、`exc` で **panic** する。これは §7 の「エラーの運び方」と同じ経路で、最も内側の App の例外層が recover し、`StatusExceptionHandler` / `ExceptionHandler[*HTTPException]` の順で照合して答える。ユーザーミドルウェア（CORS など）は例外層の外側なので、そのヘッダが付いたレスポンスを見る。サブ App をマウントしていれば、そのサブ App のハンドラが答える（Starlette と同じ）。呼ぶのは**レスポンスを書く前**。書いた後に呼ぶと例外層は答えられず（`caught handled exception, but response already started`）、server error 層が記録して接続を中断する。リクエストを処理している goroutine で呼ぶこと。
- **App の外**（素の `net/http` サーバや `httptest` で単体の `http.Handler` として使うとき。proxy headers が入れた App なしの `Info` も外とみなす）では、返事を書いて**戻る**。Starlette の既定ハンドラと同じ `text/plain`（`Detail` の文字列、nil ならステータスのフレーズ）と `exc.Headers`。ボディの無いステータス（204・304 など）はボディなし。呼び出し側はこの後 return する。
- `exc` が nil か `StatusCode` が 0 のときは panic（プログラミングエラー）。
- `staticfiles.Handler` は 404・405（`Allow: GET, HEAD`）・401 にこれを使う。次は例外にしない: 404.html（HTML モードのレスポンス）、WebSocket アップグレードの 403（Starlette はソケットを閉じるだけ）、ファイルシステムの想定外のエラー（従来どおり panic で ServerError 層へ）。`Frontend`（§9.3）はパイプラインを通るので、この関数は要らない。

---

## 10. テストクライアントとサーバ

```go
c := fastapitest.New(t, newApp()) // lifespan も動く。止めるなら fastapitest.NoLifespan()
c.Get("/items/1", fastapitest.Query("q", "x"), fastapitest.Header("X-Token", "t")).
	AssertStatus(http.StatusOK).
	AssertJSON(`{"name":"Foo"}`)

func main() { uvicorn.Main(newApp()) } // --host/--port/... と UVICORN_* を解釈し、終了コードで exit
uvicorn.Run(app, uvicorn.Config{Host: "0.0.0.0", Port: 8000, TimeoutGracefulShutdown: 30 * time.Second})
```

examples の各 main は `newApp()`（または `tutorialNNN()`）でアプリを組み、`main` は `uvicorn.Main` を呼ぶだけにする。テストは `newApp()` を `fastapitest.New` に渡して使う（P2-13）。

### 10.1 CLI `fastapi-go`（P12-02）

`fastapi-go dev|run|openapi|proto|sdl|vet|new`（`cmd/fastapi-go`）。設計・fastapi-cli との対応表・エクスポートの仕組みは [`cli.md`](cli.md)。公開 API の追加は 3 つ: `(*App).Export(spec string, w io.Writer) error`（`openapi` は組み込み、`sdl`・`proto` は graphql・grpcx が足す）、`(*App).ExportKinds() []string`、`uvicorn.Exporter`。`uvicorn.Main` は隠しフラグ `--fastapi-go-export=SPEC` で `Export` を stdout に呼んで終了する。環境変数 `FASTAPI_GO_DEBUG` は `Debug` の既定値（`fastapi-go dev` が設定。`Debug(...)` オプションが優先）。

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
| クロージャ（匿名関数）の既定のルート名 | P2（ルート登録） | **決定済み（D-048）**: `Name` が無ければ Build エラー（メッセージに `use fastapi.Name`） |
| ルータ単位の lifespan（FastAPI の `APIRouter(lifespan=)`） | P7-10 | **決定済み**: `Lifespan` を `LifespanOption`（`AppOption` と `RouterOption` の両方）にした。§9 |
| `openapi` のモデル型と、それを使う AppOption（`Contact`、`License`、`Servers`、`OpenAPITags`、`OpenAPIExternalDocs`）、`(*App).OpenAPI()` | P5 | §2.6。`SecuritySchemeObject` の別名の向き先もここで変える |
| `HTTPBearer` と `HTTPDigest` がどちらも `*HTTPAuthorizationCredentials` を供給する | P7（security） | **決定済み（D-073、P6-07、Q-12 案 A）**: `HTTPBearer[T]`・`HTTPDigest[T]` が `*T` を供給する。`T` は `security.HTTPCredentials` を埋め込んだ struct。§2.3 |
| `ResponseClassInfo` の詳細（ストリーム系クラス、既定ステータス、カスタムクラスの render） | P6 | §6 |
| `ErrorDetail.Ctx` のキー順（map で足りるか） | P1-03 | 意味比較なら map で足りる。バイト一致を求めるなら順序付きの型にする |
| float の default の書式（`default:"1"` と `1.0` の区別） | P1-07 | docs/reference/pydantic.md §4.8 |
| 利用者向けの検証メッセージと staticcheck ST1005 | P1-06 | `schema.ValueError(msg) error` のようなヘルパーを用意して `//nolint` を不要にするか |
| `io.Reader` から `StreamingResponse` を作るヘルパー | P5-03 で解決 | `StreamReader` / `StreamChunks` / `StreamChunksErr` / `StreamChan`（§6） |
| コアの計装フック（telemetry） | P12 | §2.6 |
| `app.Frontend(path, FrontendSource, ...)` | P7-08（済） | FastAPI の `app.frontend()`。§9.3 |
| 例外ハンドラの照合順（登録順の `errors.As`） | P4 | FastAPI の MRO 順に相当する規則として妥当か、実装時に確認する |

---

## 13. 決定ログへの追記案

（転記済み: PLAN.md の決定ログ D-028〜D-032。）

| 案 | 決定 |
|---|---|
| D-028 | P0-05 で公開 API を本書のとおり確定する（ハンドラ `func(ctx, In) (Out, error)`、`Registrar`、タグ仕様 §4、DI 規則 §5、レスポンス §6、例外 §7、オプション型 §8） |
| D-029 | 複数レベルのオプションは封印インタフェースと合成インタフェース（`Option` / `GroupOption` / `DocOption`）で表す（C-4〜C-6） |
| D-030 | プロバイダ登録は `Provide` / `ProvideWithCleanup` / `ProvideValue` / `ProvideSecurity`、override は `Override` / `OverrideWithCleanup` / `OverrideValue` / `ClearOverride` とする（C-1、C-2） |
| D-031 | `Cleanup` は nil で現在のエラーを保ち、非 nil で置き換える。握りつぶしは提供しない。`docs/compat.md` に「yield 依存で例外を握りつぶした場合のログの違い」を記録する（C-3） |
| D-032 | 統一ハンドラは成立する。共通の `name` タグは設けず、`Out` の最上位ポインタは REST では `T` とする（Q-04 を閉じる。C-12、C-14） |

---

## 14. 公開 API の命名と形の規則（R-1〜R-12。P13-07、D-109）

新しい公開 API を足すタスクとレビューは、この節の規則に照らす。既存の決定（C-1〜C-14、D-029、D-074、D-089 ほか）と実装から取り出したもので、根拠と検討の経緯は [`api-review.md`](api-review.md)（§2。**暫定。Q-17 でユーザーに確認**）にある。v0.1.0 の前に、この規則に合わない名前を直した（`openapi.OpenIDConnect`、`Provide[T, In]`、`ProvideMaxConcurrency`、`RequestObserverFromContext`、`schema.ApplyPatch`、`fastapitest.WebSocketDenialError`、`graphql.FieldSpans`、`TelemetryOperation…`、`graphql.DocOption` / `NameOption`、引数を取る on/off のオプション、`(*WebSocket).Shutdown(ctx, …)`）。

| ID | 規則 | 例と例外 |
|---|---|---|
| R-1 | **頭字語は Go の書き方。** FastAPI・Pydantic・uvicorn の名前も Go の大文字で書く | `OpenIDConnect`、`HTTPURL`、`SSEFields`。uvicorn のフラグに合わせた語の区切り（`SSLKeyfile`、`WSMaxSize`）はそのまま。JSON に出る文字列（`openIdConnect`）は FastAPI のまま |
| R-2 | **FastAPI・Starlette の名前を優先し、Go の型・関数・メソッドと衝突するときだけ変える** | `WebSocketRoute`（型 `WebSocket` と衝突）、`CookieMap`（`(*http.Request).Cookies` と衝突）、`ApplyPatch`（ルート登録の `Patch` と衝突） |
| R-3 | **コンストラクタは `New` / `NewX`。** panic するのは起動時の配線の誤りだけで、error を返す版を並べる | `staticfiles.New` / `Open`、`settings.Must` / `Load`（`regexp.MustCompile` と同じ考え方。CLAUDE.md §3 の 7） |
| R-4 | **オプション関数は設定の名前そのもの。** `With` を付けるのは (a) 同じパッケージの型・関数と衝突するとき、(b) エコシステムの慣習があるとき、(c) 同じオプション型の仲間に揃えるときだけ | (a) `WithFrontendFallback`（型 `FrontendFallback`）、`schema.WithNamer`（型 `Namer`）、`graphql.WithErrorPresenter`、`fastapitest.WithLifespan`。(b) `telemetry.WithTracerProvider` ほか（otelhttp と同じ）。(c) `WithFrontendCheckDir`（D-089）、`schema.WithRefTemplate` ほか、`templating.WithStatus` ほか。`WithWebSocketConfig` はオプションではなく `(*http.Request).WithContext` と同じ形の装飾 |
| R-5 | **on/off の設定は `bool` を取る**（C-6 をルート以外にも広げる）。引数なしは、オフにする理由の無いプリセットとモードだけ | `Deprecated(true)`、`GraphiQL(false)`、`CookieSecure(true)`、`schema.ExcludeUnset(true)`、`settings.IgnoreEmpty(true)`、`staticfiles.HTML(true)`。false は「既定のまま」で、同じオプションを 2 回渡したら後が勝つ。引数なし: `SafeLimits()`、`schema.PythonFloats()`・`ForValidation()`、`StreamReaderKeepOpen()`、`middleware.HTTPSRedirect()`・`SessionNoMaxAge()`、`fastapitest.NoLifespan()` |
| R-6 | **オプションの型。** 複数のレベルで受けるオプション群は封印インタフェースと名前付きの合成インタフェースで表す（§8.1）。1 つのレベルだけなら未公開の設定への関数型でよい。利用者が自分で書いてよいものだけ公開型への関数型にする。無名の interface を返さない | 封印: ルート、`core/di`、`graphql`（`DocOption`・`NameOption` を含む）、`grpcx`、`fastapitest`、`settings`。未公開の設定への関数型: `middleware`、`telemetry`、`StreamReaderOption`。開いた関数型: `CookieOption func(*http.Cookie)`、`templating.ResponseOption` |
| R-7 | **DI の宣言で、同じ概念がプロバイダと使用箇所の両方にあれば `Provide…` / `Dep…` を付ける。** 片方にしか無いものは付けない | `ProvideScope` / `DepScope`、`ProvideMaxConcurrency` / `DepMaxConcurrency`。付けない: `UseCache`（使用箇所だけ）、`Concurrent`（プロバイダだけ） |
| R-8 | **型パラメータの順。** ハンドラの登録は関数シグネチャの順（`In, Out`）。DI は供給する型 `T` が先（部分的な型引数で `Provide[*sql.DB](app, openDB)` と書けるように） | 登録: `Get[In, Out]`、`graphql.Query[In, Out]`、`grpcx.Unary[In, Out]`。DI: `Provide[T, In]`、`ProvideWithCleanup[T, In]`、`Override[T, In]`、`ProvideValue[T]`、`ProvideSecurity[T]`、`ClearOverride[T]`、`Dep[T]` |
| R-9 | **context。** I/O で待つ関数・メソッドは `ctx` を第 1 引数に取る。context からの取り出しは `XFromContext(ctx)`、`*http.Request` からは `XOf(r)`。FastAPI に関数名があればそれを使う | `RequestObserverFromContext(ctx)`、`(*WebSocket).Shutdown(ctx, code, reason)`、`graphql.InfoFromContext`、`middleware.SessionFromContext` / `SessionOf`、`telemetry.GetTelemetryData`（FastAPI の `get_telemetry_data`）。例外: メソッド式に合わせた `graphql.Method` の `func(src *Src, ctx)`、`*Request` のメソッド（`r.Context()` を使う）、`io.Reader` / `io.Writer`、テストクライアント |
| R-10 | **エラー。** エラー型は `…Error`、番兵は `Err…`、文言はパッケージの接頭辞（`fastapi:`・`uvicorn:`・`grpcx:`）で始める。ラップされても `errors.As` / `errors.Is` で取れる。検証エラーの型は `ValidationException`（`Errors() []schema.ErrorDetail`）を実装する | `fastapitest.WebSocketDenialError`。例外は FastAPI・Starlette の例外名をそのまま使う型（`HTTPException`、`WebSocketException`、`WebSocketDisconnect`、インタフェースの `ValidationException`） |
| R-11 | **middleware のコンストラクタは Starlette のクラス名から `Middleware` を除いた名前。** 同じパッケージの型と衝突するときだけ残す | `CORS`、`GZip`、`TrustedHost`、`HTTPSRedirect`、`ProxyHeaders`。残す: `SessionMiddleware`（型 `Session`）、`AuthenticationMiddleware`（型 `Authentication`） |
| R-12 | **godoc。** 公開識別子はすべて doc を持ち、最初の文は識別子名で始め、対応する FastAPI・Starlette の名前（無ければ「FastAPI has no counterpart」）を書く。利用者に意味のない内部の ID（タスク、決定ログの番号、`CLAUDE.md`）は書かない | リポジトリの `docs/design/…` を指すのはよい |

- 規則に当てはまらないものを足すときは、この節か `api-review.md` §4.4（やらないものの一覧）に理由があるかを見る。例外を作るなら、決定ログに理由を書く。
- 規則はオプションの機能の追加を妨げない。後から足せる機能は v0.x の間に足してよい（§15）。

---

## 15. 互換性方針（v0.x。P13-07、D-109）

利用者に何を約束するかの方針である（**暫定。Q-17 でユーザーに確認**。経緯は [`api-review.md`](api-review.md) §5）。ここでいう互換性は **Go の API とタグ・CLI の互換性**で、FastAPI との観測できる挙動の一致（CLAUDE.md §10、`docs/compat.md`）とは別である。

### 15.1 版の付け方

- モジュールは単一の `github.com/shibuiwilliam/fastapi-go`（`graphql`・`grpcx`・`telemetry` を含む。D-092）と、別モジュールの `cmd/fastapi-go-vet`（D-093。タグは `cmd/fastapi-go-vet/vX.Y.Z`）の 2 つ。両者の版は揃えて上げる。
- セマンティックバージョニングに従う。**v0.x の間は、minor（v0.2.0）で互換性を壊すことがある。patch（v0.1.1）では壊さない。**
- 互換性を壊す変更は、`CHANGELOG.md` の「Breaking changes」に、移行の書き方（古いコード → 新しいコード）と一緒に書く。
- FastAPI に合わせるための挙動の変更（`docs/compat.md` に記録した非互換を直すもの）は、観測できる結果（ステータス・JSON・ヘッダ・OpenAPI）が変わるので minor で出し、「Behavior changes」に書く。セキュリティの修正は patch で出してよい。
- 追従する FastAPI・Starlette・uvicorn・pydantic の版を上げることは minor（対応する版は CLAUDE.md §2 の表と各パッケージの godoc に書く）。Go の最小版（`go.mod` の `go`）を上げるのも minor。依存を上げるのは minor か patch。
- リリースの手順: `cmd/fastapi-go-vet/go.mod` は開発中は `replace`（ルートへの相対パス）を持つ。`go install …/cmd/fastapi-go-vet@vX` は `replace` のあるモジュールを拒否するので、**リリースのときに `replace` を外してルートの版を require し、ルート、`cmd/fastapi-go-vet` の順にタグを打つ**（D-109 の f）。

### 15.2 何を保証するか

| 区分 | 対象 | 約束 |
|---|---|---|
| 安定トラック | ルート `fastapi` の公開識別子（名前、シグネチャ、godoc に書いた挙動）。`openapi`・`security`・`middleware`・`staticfiles`・`templating`・`fastapitest`・`settings`・`uvicorn`。`schema` のうち godoc に「Unstable」と書いていない識別子。入力 struct のタグの構文と意味（§4）。CLI `fastapi-go` のサブコマンド・フラグ・終了コード・環境変数（`FASTAPI_GO_*`）と、`uvicorn.Main` が解釈するフラグ・`UVICORN_*` | minor で壊すときは、§15.3 の手順で 1 minor の間、古い名前を残す |
| 実験トラック | `graphql`・`grpcx`（`grpcxtest` を含む）・`telemetry`（v0.1.0 では実験。Q-15・Q-16 を確定したら安定トラックに移す）。`schema` の「Unstable」と書いた識別子（エンジン API。`internal/` には移さない） | minor で予告なしに壊すことがある。`CHANGELOG.md` には書く |
| 保証しない | `core/…`（D-060）、`internal/…`、`//fastapi:internal` の付いた識別子。`fastapi-go-vet` の診断の文言（フラグは安定トラック）。`BuildError` の中のエラーの型と文言、debug ページの内容、性能、goroutine の数とスケジュール。OpenAPI の出力のうち FastAPI と比べられない部分（Go の拡張が足すものの並び） | いつでも変わる |

- **エラーの文言**は保証しない。ただし FastAPI・pydantic・uvicorn の文言を再現しているもの（422 の `type`・`msg`、`HTTPException` の detail、uvicorn の `ConfigError` の文言、uvicorn と同じログの形式）は、追従している版の文言が正であり、その版を上げたときに変わりうる。
- 新しい機能（オプション、関数、フィールド）を足すのは、どのトラックでも minor でも patch でも壊さない変更として扱う。

### 15.3 `Deprecated:` の運用

- 安定トラックの識別子を改名・削除するときは、古い識別子を残して godoc の最後の段落に `// Deprecated: Use X instead.`（staticcheck の SA1019 と gopls が知らせる）を書き、**次の minor で消す**（v1 以降は次の major まで残す）。ルートの古い名前は `tools/facadegen/api.txt` に残し、定義元に `Deprecated:` を書く。
- 実験トラックと保証しないものには使わない。
- v0.1.0 の時点では `Deprecated:` の付いた識別子を 1 つも残さない（`ErrMultipartNotImplemented` は削除した）。

### 15.4 v1.0 の条件（目安）

Q-15・Q-16 の確定と `graphql`・`grpcx` の安定トラックへの移行、互換マトリクスの完成（P13-04）、ルートの公開 API に破壊的変更の無い minor を 2 回続けて出すこと。

---

## 付録 A. 元 CLAUDE.md §5 の本文

元 `CLAUDE.md` §5（コア API 設計）の本文を、PH-09（2026-12-23）で逐語のまま移したものである。P0-05 で本書の確定内容に合わせて更新された要約で、コード例と、本文にない細部（SSE の keepalive とヘッダ、uvicorn と揃える運用挙動の一覧など）を含む。`CLAUDE.md` §5 には見出しと要点だけを残している。

- 本文（§1〜§13）と食い違う場合は**本文を正**とする。付録を直すときは本文との整合を確かめる。
- A.1〜A.7 は元の §5.1〜§5.7 に対応する。「CLAUDE.md §5.2」という参照は A.2 を指す。
- 付録中の「§N」は元 `CLAUDE.md` の節番号である（本書の節番号ではない）。例えば「§7」は [`architecture.md`](architecture.md) §7、「§12」は `CLAUDE.md` §12 を指す。
- §11 の「CLAUDE.md §5 からの変更点」が比べている初期案は、この付録ではなく P0-05 より前の版（`git show dd6e64c:CLAUDE.md` の §5）である。

### A.0 前書き（元 §5 冒頭）

> P0-05（API スパイク）でスタブ実装と `examples/` のコンパイルにより検証し、`docs/design/api.md` で確定した（公開シンボルの全一覧、タグ仕様、DI 規則、初期案からの変更点 C-1〜C-14 は同書）。以下はその要約である。変更する場合は決定ログに記録し、`docs/design/api.md` と `examples/` を同時に更新する。

### A.1 アプリとルート（元 §5.1）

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

### A.2 入力 struct（関数シグネチャの代替）（元 §5.2）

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

### A.3 依存性注入（DI）（元 §5.3）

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

**セキュリティスキーム**は、プロバイダに OpenAPI の securitySchemes メタデータを付けたものとして表現する。スキームは `fastapi.SecurityScheme[T]` を実装し、`fastapi.ProvideSecurity` で登録する（`auto_error=False` は `DisableAutoError: true`）。設定ミス（`Name` や `TokenURL` の空など）は `security.Validate(scheme)` が返すので、登録の前に呼んで失敗したら終了する（§2.3）。

```go
type Token string
fastapi.ProvideSecurity(app, security.OAuth2PasswordBearer[Token]{TokenURL: "token"})

type CurrentUser struct{ User }

func getCurrentUser(ctx context.Context, in struct {
	Token  Token `security:"me"` // Security(oauth2_scheme, scopes=["me"])
	Scopes fastapi.SecurityScopes
}) (CurrentUser, error) { /* ... */ }
```

### A.4 レスポンス（元 §5.4）

| ハンドラの `Out` | 挙動 |
|---|---|
| struct / slice / map / スカラー | response model として JSON 化する（schema コーデック）。OpenAPI に schema を出す。制約タグがあれば戻り値を検証する（違反は `ResponseValidationError` → 500）。最上位の `*T` は `T` として文書化する（nil は `ResponseValidationError`） |
| `fastapi.Responder` の実装（`JSONResponse`, `HTMLResponse`, `PlainTextResponse`, `RedirectResponse`, `StreamingResponse`, `FileResponse` ほか） | そのまま返す。注入した `*Response` のヘッダ・ステータスはマージしない（FastAPI と同じ） |
| `iter.Seq[T]` / `iter.Seq2[T, error]` | JSON Lines（`application/jsonl`）でストリーミングする |
| 上と同じ型 + `fastapi.ResponseClass[fastapi.EventSourceResponse]()` | SSE で送る。15 秒の keepalive `: ping`、`Cache-Control: no-cache`、`X-Accel-Buffering: no` を付ける |
| `any` | jsonable encoder で変換する。schema は出さない |

- **ステータスの優先順位**: 注入した `*fastapi.Response` のステータス → `fastapi.Status(201)` → レスポンスクラスの既定値。
- **ボディを持たないステータス**: 1xx / 204 / 205 / 304 ではボディを空にする。

### A.5 エラー（元 §5.5）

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

### A.6 ルータ・マウント・その他（元 §5.6）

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
	c := fastapitest.New(t, app) // in-process。lifespan も動く（止めるなら fastapitest.NoLifespan()）
	res := c.Get("/items/1", fastapitest.Query("q", "x"))
	res.AssertStatus(200)
	var it Item
	res.JSON(&it)
}
```

### A.7 サーバ（uvicorn パッケージ）（元 §5.7）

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
- **リロード**: Go はコンパイル言語なので `--reload` は再ビルドと再起動で提供する（`fastapi-go dev` が使う。P8-11 で `uvicorn` に実装済み。listener は親が持ち、fd を子に渡す）。
