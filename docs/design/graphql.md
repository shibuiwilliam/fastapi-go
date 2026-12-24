# GraphQL の設計（`graphql/`）

元 `CLAUDE.md` §8 を PH-09（2026-12-23）で移した初期設計を、P10-01（2026-12-24）で実装できる粒度の設計に書き直したものである。初期設計の本文は付録 B に逐語で残した。`CLAUDE.md` §8 には要点だけを残している。

- **状態**: 設計確定（P10-01）。ただし §8.11.1 の G-1〜G-5 はユーザー確認待ちで、本書は各項の推奨案で書いてある。決定ログは D-007 の更新と §8.11.2 の新規案。
- **いつ読むか**: P10（GraphQL）のタスク。担当ごとの読む節は §8.10.1 の表。統一ハンドラ（REST / GraphQL / gRPC に同じ関数を登録する）に関わる設計では [`api.md`](api.md) §1.5 も読む。DI の橋（§8.5）は [`api.md`](api.md) §5.2.1〜§5.2.6 と [`layout.md`](layout.md) §2.4・§3.5 を前提にする。
- 節番号は元 `CLAUDE.md` の §8 を保ち、細目は §8.N に置く。本文中の「§N」（N が 8 以外）は `api.md` の節番号である（「api.md」を省いた箇所も含む）。
- 正（authority）: GraphQL の意味論は GraphQL 仕様（September 2025 版）と参照実装 graphql-js v16 の挙動、HTTP は GraphQL over HTTP（§8.6.2 に版の扱い）、WebSocket は graphql-ws の `PROTOCOL.md`（graphql-transport-ws）、SSE は graphql-sse の `PROTOCOL.md`（distinct connections mode）。FastAPI 側の互換の対象は、公式ドキュメントの `how-to/graphql.md`（Strawberry の例、`docs_src/graphql_/tutorial001.py` とそのテスト）だけである（§8.9）。

---

## 8. GraphQL の設計（`graphql/`）

### 8.0 結論（要約）

| 項目 | 決定 |
|---|---|
| 方式 | コードファースト（Strawberry 流）。Go の型からスキーマを作り、REST と同じモデル struct・入力 struct・DI・制約タグを使う |
| リゾルバ | REST と同じ `func(ctx context.Context, in In) (Out, error)`。登録はパッケージ関数（`graphql.Query(s, "item", getItem)`）。フィールドリゾルバは `graphql.Field[Src]`（クロージャ）と `graphql.Method` / `MethodArgs`（メソッド式）で**明示的に**登録する（G-2） |
| 名前 | `graphql` タグ（引数は `arg` タグ）があればそのまま。無ければ REST 側の名前（json タグ、ソースタグの名前、snake_case）を camelCase にする（`item_id` → `itemId`。G-3） |
| nullability | ポインタ・`Opt[T]`・interface・map は nullable、それ以外は Non-Null。`[]T` は `[T!]!`（nil は `[]` で出す。G-3） |
| エンジン | パース・スキーマの検証・クエリの検証は `github.com/vektah/gqlparser/v2`。変数と引数の型変換、実行器、introspection、SDL の出力は自前（§8.8 の ADR-1） |
| 実行 | クエリは上限付きで並列（既定 64 本の同時実行。リゾルバのコードを実行している goroutine の数を数える）、mutation のルートは直列。DataLoader は「全タスクが待ちに入った瞬間」にバッチを発行し、時間窓（既定 1 ms）は保険にする |
| エラー | `errors` は結果の位置の前順で並べ、決定的にする。制約違反は `extensions.code = "BAD_USER_INPUT"` と、REST の 422 と同じ形の `extensions.detail`。未知のエラーはマスクして報告する |
| DI | core に `//fastapi:internal` の橋（`core/export_ext.go`。`ExtInputs` / `ExtSession`）を置き、Build・lifespan・override・キャッシュ・cleanup を REST と共有する（G-4）。入力 struct の注入型は `HTTPConnection` と `SecurityScopes` だけ（G-1） |
| HTTP | `graphql.Mount(r, "/graphql", s)` が GET・POST の API ルート（OpenAPI に載る。Strawberry の `GraphQLRouter` と同じ形）と WebSocket ルートを登録する。ステータスは GraphQL over HTTP の 2024 年版の規則（G-5） |
| 購読 | graphql-transport-ws（P9 の `WebSocket`）と graphql-sse の distinct connections mode（P5-06 の SSE の部品） |
| 既定の制限 | Strawberry・graphql-js と同じく無制限。`graphql.SafeLimits()` で深さ・複雑度・トークン数などをまとめて設定する（`fastapi.SafeLimits()` と同じ考え方。D-073） |

### 8.1 範囲・非目標・参照

**範囲**: スキーマの構築と SDL、Query / Mutation / Subscription、フィールドリゾルバ、object / input / enum / scalar / interface / union、REST と共有する DI と検証、DataLoader、introspection、GraphiQL、GraphQL over HTTP（GET / POST / multipart upload / 任意のバッチと APQ）、graphql-transport-ws、graphql-sse、深さ・複雑度の制限、SDL のエクスポート、telemetry のフック。

**非目標（本フェーズでは作らない。必要なら後続タスク）**:

- スキーマファースト（SDL からの生成）、コード生成。
- `@defer` / `@stream` の段階的な配信。`@defer` は gqlparser の prelude にあるので検証は通るが、**指定を無視して通常どおり実行する**（§8.9）。
- `@oneOf` 入力 object の生成、ユーザー定義のディレクティブ、Apollo Federation、persisted documents（信頼済み文書のみ許可）。
- 旧プロトコル `subscriptions-transport-ws`（サブプロトコル `graphql-ws`）と graphql-sse の single connection mode。
- 入力の union（GraphQL に無い）。
- Mount しない単体の `http.Handler`（DI が App を要るため。§8.10.3 の followup）。

**参照**:

| 対象 | 場所 |
|---|---|
| GraphQL 仕様 | https://spec.graphql.org/September2025/（6 章 Execution、7 章 Response。用語は "execution error"・"request error"・"response position"） |
| graphql-js v16 | `src/execution/execute.js`、`values.js`、`src/type/scalars.js`、`src/validation/rules/custom/NoSchemaIntrospectionCustomRule.js`（メッセージの文言） |
| GraphQL over HTTP | https://http-spec.graphql.org/draft/（現行の作業草案）と、その 2024 年版（graphql-http の audit が検査する版） |
| graphql-transport-ws | https://github.com/enisdenjo/graphql-ws/blob/master/PROTOCOL.md |
| graphql-sse | https://github.com/enisdenjo/graphql-sse/blob/master/PROTOCOL.md |
| multipart upload | https://github.com/jaydenseric/graphql-multipart-request-spec |
| gqlparser | `github.com/vektah/gqlparser/v2`（2026-12-24 の時点で公開から 14 日以上経った最新は v2.5.64。2026-10-22 公開） |
| FastAPI | `.ref/fastapi/docs/en/docs/how-to/graphql.md`、`docs_src/graphql_/tutorial001.py`、`tests/test_tutorial/test_graphql/test_tutorial001.py` |

### 8.2 公開 API

公開 API はパッケージ `graphql` だけである（`graphql/internal/...` は実装）。シグネチャの型は `fastapi.X` で書く（`core.X` と同じ型だが、利用者が読む名前に揃える。layout.md §2.2）。gqlparser の型は公開 API に出さない（§8.8）。

#### 8.2.1 全体像

```go
type Item struct {
	_     struct{} `description:"An item in the catalog"`
	ID    graphql.ID `json:"id"`
	Name  string     `json:"name" max_length:"50"`
	Price float64    `json:"price" gt:"0"`
	Tax   *float64   `json:"tax"`
	owner int        // 非公開フィールドは出さない
}

type GetItemIn struct {
	ItemID int         `path:"item_id" ge:"1"` // REST の path、GraphQL の引数 itemId: Int!
	User   CurrentUser `depends:""`            // REST と同じプロバイダ
}

func getItem(ctx context.Context, in GetItemIn) (*Item, error) { /* ... */ }

func newApp() *fastapi.App {
	app := fastapi.New()
	fastapi.Provide(app, getCurrentUser)
	fastapi.Get(app, "/items/{item_id}", getItem) // REST

	s := graphql.NewSchema()
	graphql.Query(s, "item", getItem) // item(itemId: Int!): Item
	graphql.Mutation(s, "createItem", createItem)
	graphql.Subscription(s, "itemAdded", func(ctx context.Context, in struct {
		Category string `arg:"category"`
	}) (iter.Seq2[*Item, error], error) { /* ... */ })
	graphql.Field[Item](s, "reviews", func(ctx context.Context, it *Item, in struct {
		First   int                                    `arg:"first" default:"10" le:"100"`
		Reviews *graphql.Loader[graphql.ID, []*Review] `depends:""`
	}) ([]*Review, error) {
		return in.Reviews.Load(ctx, it.ID)
	}, graphql.ListSizeArg("first"))
	graphql.Method(s, "owner", (*Item).Owner) // func (i *Item) Owner(ctx context.Context) (*User, error)

	graphql.Mount(app, "/graphql", s) // GET・POST（OpenAPI に載る）、WebSocket、SSE、GraphiQL
	return app
}
```

`fastapitest` で `POST /graphql`（`{"query": "{ item(itemId: 1) { name } }"}`）を送ってテストする。スキーマ単体の実行関数（`Schema.Execute`）は設けない（DI が App を要るため）。

#### 8.2.2 スキーマ

```go
type Schema struct{ /* unexported */ }
func NewSchema(opts ...SchemaOption) *Schema
func (s *Schema) Build() error          // 型の構築・SDL・gqlparser でのロード。DI は見ない。冪等
func (s *Schema) SDL() (string, error)  // Build してから SDL を返す
type SchemaOption interface{ /* sealed */ }
func AutoCamelCase(enabled bool) SchemaOption // 既定 true（Strawberry の auto_camel_case）
// Description(string) は SchemaOption でもある（スキーマの description）
```

- 登録関数はすべてスキーマを**凍結前**にだけ受け付ける。最初の `Build`（`Schema.Build`、`SDL`、または Mount した App の `Build`）で凍結し、以後の登録は panic（`graphql: schema is already built`。登録時に局所的に分かるプログラミングエラー。CLAUDE.md §3.7）。
- `Mount` は Build を呼ばない。Mount した App の `Build()` が、core の橋（§8.5.2 の `Prepare`）を通じて `Schema.Build` を呼び、そのエラーを App の `*BuildError` に集約する（fail fast）。したがって `Mount` の後に `graphql.Query` を書いてもよい。
- 1 つの `Schema` を複数の App・パスに Mount してよい（Build は 1 回。`sync.Once`）。

#### 8.2.3 ルートフィールド

```go
func Query[In, Out any](s *Schema, name string, fn func(ctx context.Context, in In) (Out, error), opts ...FieldOption)
func Mutation[In, Out any](s *Schema, name string, fn func(ctx context.Context, in In) (Out, error), opts ...FieldOption)
func Subscription[In, Out any](s *Schema, name string, fn func(ctx context.Context, in In) (iter.Seq2[Out, error], error), opts ...FieldOption)
```

- `name` はそのまま GraphQL のフィールド名（camelCase 化しない。不正な名前・`__` で始まる名前は panic）。同じルート型の重複は Build エラー。
- `In` は struct（値型）。入力が無ければ `struct{}`。規則は §8.2.6。
- `Out` の写像は §8.3。`Out` が `Responder`・`iter.Seq`・chan・func は Build エラー。
- `Subscription` の関数は戻り値の型を `iter.Seq2[Out, error]` と**宣言する**こと（`func(func(*Item, error) bool)` と書くと型推論が失敗する。スパイクで確認）。関数自体が返す `error` は購読の開始の失敗（§8.4.9）、イテレータが yield する `error` はストリームの失敗。
- Query が 1 つも無いスキーマは Build エラー（GraphQL は Query 型を必須とする）。

#### 8.2.4 フィールドリゾルバ

```go
func Field[Src, In, Out any](s *Schema, name string, fn func(ctx context.Context, src *Src, in In) (Out, error), opts ...FieldOption)
func Method[Src, Out any](s *Schema, name string, m func(src *Src, ctx context.Context) (Out, error), opts ...FieldOption)
func MethodArgs[Src, In, Out any](s *Schema, name string, m func(src *Src, ctx context.Context, in In) (Out, error), opts ...FieldOption)
```

- `Field[Item](s, "owner", fn)` は型 `Item` の object に `owner` を足す（`In`・`Out` は推論される。`Src` も推論できるが、明示すると読みやすい）。
- `Method(s, "owner", (*Item).Owner)` はメソッド式を渡す。値レシーバのメソッドも `(*Item).Owner` で渡せる。
- **メソッドを自動では検出しない**（G-2）。`(ctx) (X, error)` の形のメソッドを自動で公開すると、`Delete(ctx) (int, error)` のような副作用のあるメソッドがクエリのフィールドになりうるからである。
- `src` には常にポインタを渡す。親の値がアドレスを取れない（値で返された）ときは実行器がコピーを作る（1 alloc）。
- struct のフィールドと同じ GraphQL 名のリゾルバは Build エラー（どちらを使うか曖昧。フィールド側に `graphql:"-"` を付ける）。
- タグの無い埋め込み struct（`api.md` §4.1 と同じ展開）のリゾルバは、埋め込む側の型にも引き継ぐ（`src` には埋め込まれた値のポインタを渡す）。

#### 8.2.5 型の登録

```go
func Object[T any](s *Schema, opts ...TypeOption)   // 名前・説明の変更、到達しない型の登録
func Input[T any](s *Schema, opts ...TypeOption)    // 入力側の名前（既定は <Name>Input）
func Enum[T any](s *Schema, opts ...TypeOption)     // schema.Enum を実装する型の名前・説明
func Scalar[T any](s *Schema, name string, opts ...TypeOption) // TextMarshaler/TextUnmarshaler の型をスカラーとして名付ける
func Union[U any](s *Schema, opts ...AbstractOption)            // Go の interface U を GraphQL の union に
func Interface[I, F any](s *Schema, opts ...AbstractOption)     // Go の interface I を GraphQL の interface に。F はフィールドを持つ struct
func Member[T any]() AbstractOption                            // union / interface のメンバー（object 型）

type TypeOption interface{ /* sealed */ }
type AbstractOption interface{ /* sealed。TypeOption の値と Member を受ける */ }
func TypeName(name string) interface{ TypeOption; AbstractOption }
```

- 型は**到達するものだけ**がスキーマに入る（ルートフィールドの `In` と `Out` から辿る）。`Object` / `Input` / `Enum` / `Scalar` は名前や説明を変えたいときに書く。union / interface のメンバーは `Member` で必ず登録する（Go の interface は暗黙に満たされるので、実装を探索しない。決定的にするため）。
- `Union[SearchResult](s, graphql.Member[User](), graphql.Member[Post]())`: Go の interface `SearchResult` を返すフィールドは union `SearchResult` になる。実行時の値の動的型（`User` でも `*User` でも）でメンバーを決める。
- `Interface[Node, NodeFields](s, graphql.Member[User](), ...)`: interface `Node` のフィールドは struct `NodeFields` のフィールドと、`Field[NodeFields]` で足したリゾルバである。メンバーはそのフィールドを全部持つこと（`NodeFields` を埋め込めば自然に満たす）。満たさなければ gqlparser のスキーマ検証が Build エラーにする。
- `Member[T]` の `T` は名前付き struct（object）でなければならない（Build エラー）。
- 1 つの Go の interface を union と interface の両方に登録するのは Build エラー。

#### 8.2.6 リゾルバの入力 struct

REST の入力 struct（`api.md` §4）と同じタグを使う。GraphQL での意味は次のとおり。

| フィールド | ルートフィールド・フィールドリゾルバの `In` | プロバイダの `In`（DI） |
|---|---|---|
| `arg:"name"`（ソースタグなし） | GraphQL の引数（名前はタグのまま）。制約タグ（`ge`・`max_length` など）を付けてよい。REST はこのタグを読まないので、**REST のルート・プロバイダ・struct 依存の入力にあると Build エラー**（P10-12。値が零のまま黙って渡るのを防ぐ）。REST と共有する引数はソースタグを併記する（`query:"first" arg:"first"`） | Build エラー（引数はリゾルバの入力にだけ置く） |
| `path` / `query` / `body` / `form` / `file`（名前つき） | GraphQL の引数。名前は `arg` タグがあればそれ、無ければソースタグの名前を camelCase（`path:"item_id"` → `itemId`。§1.5 の統一ハンドラ） | `path` だけ可（GraphQL のルートのパスパラメータ。`/tenants/{tid}/graphql` に Mount したとき）。それ以外は Build エラー |
| `arg:"-"` | 引数にしない（REST 専用のパラメータ。GraphQL では零値） | — |
| param model（`query:""` などの名前なし struct） | Build エラー（引数を個別に書く。followup） | Build エラー |
| `header` / `cookie` | GraphQL の HTTP リクエスト（WebSocket ならハンドシェイク）から REST と同じ規則で読む。違反は 422 と同じ形のエラー（§8.5.5） | 同左 |
| `depends` / `security` | REST と同じ DI（§8.5） | 同左 |
| `fastapi.HTTPConnection` | 注入する（HTTP なら `*Request`、WebSocket なら `*WebSocket`）。G-1 | 同左 |
| `fastapi.SecurityScopes` | 注入する | 同左 |
| `*fastapi.Request`・`*fastapi.WebSocket`・`*fastapi.Response`・`*fastapi.BackgroundTasks` | Build エラー（トランスポートに依存する。G-1） | 同左（グラフのどこにあってもエラー） |
| タグの無いフィールド | 何もしない（REST と同じ） | 同左 |

- **`arg` と REST の入力解析（P10-12）**: `internal/reflectx` は、`arg`（`-` 以外）を持つソースタグなしのフィールドには「ソースタグのない制約タグは無効」のエラーを出さず、`Plan.ArgFields`（と `params.Dependant.ArgFields`）に控える。このフィールドは REST の束縛・OpenAPI の入力に現れない（`Plan.Fields` に入らない）。`params.DependantOf` は受け付けるので、橋（§8.5.2）はリゾルバの `In` をそのまま通せる（引数は `RootArgs` / `SkipArgs` で呼び出し側が束縛）。それ以外の場所は `(*Dependant).ArgFieldsError()` で Build エラーにする。REST の API ルート・WebSocket ルート（`core/route_params.go`）、プロバイダの `In`、struct 依存（`internal/depgraph/provider.go`）。メッセージは `<型>.<フィールド> (arg:"name"): the arg tag is only valid in GraphQL and gRPC inputs, ...`。ソースタグを併記したフィールド（`query:"x" arg:"y"`）、`arg:"-"`、注入型のフィールドは対象外（REST の通常のフィールド）。タグの typo を検出する `cmd/fastapi-go-vet` は `arg` を既知の他ライブラリのキーとして扱っており、この変更で挙動は変わらない。
- 引数の型の写像・必須・既定値は §8.3.3。制約タグ（`ge`、`max_length`、`pattern`、`enum`、`items_*`）は REST と同じ検証器で検査し、違反は `BAD_USER_INPUT`（§8.5.5）。引数の名前の重複は Build エラー。
- `body:"item"` は引数 `item: ItemInput!`、`file:"doc"` は `doc: Upload!` になる。`embed` は意味を持たない（無視）。
- `context.Context` は第 1 引数で受ける。フィールドの情報は `graphql.InfoFromContext(ctx)`（§8.2.10）。

#### 8.2.7 フィールドのオプション

```go
type FieldOption interface{ /* sealed */ }
func Description(s string) interface{ FieldOption; TypeOption; AbstractOption; SchemaOption }
func Deprecated(reason string) FieldOption        // @deprecated(reason:)。"" は既定の "No longer supported"
func Cost(n int) FieldOption                      // 複雑度の自分の重み（既定 1。§8.4.11）
func ListSizeArg(arg string) FieldOption          // 子の複雑度に掛ける引数（first / limit など）
func Dependencies(deps ...fastapi.Dependency) FieldOption // このリゾルバを呼ぶたびに解く副作用だけの依存（FastAPI の path operation の dependencies=）
```

struct のフィールドには、タグで同じことを書く: `description:"..."`、`deprecated:""`（理由は `graphql:",deprecated=Use foo"`）、`graphql:"name"`、`graphql:"-"`。

#### 8.2.8 エラー

```go
type Error struct {
	Message    string
	Extensions map[string]any // JSON に書くときは "code" を先頭、残りをキーの昇順で書く
	Err        error          // 原因（JSON には出さない。Unwrap が返す）
}
func (e *Error) Error() string
func (e *Error) Unwrap() error

type ErrorPresenter func(ctx context.Context, err error) *Error
```

リゾルバが返した `error` の扱いは §8.4.8。`*graphql.Error`（`errors.As`）はそのまま出す。

#### 8.2.9 DataLoader

```go
type Loader[K comparable, V any] struct{ /* unexported */ }
func NewLoader[K comparable, V any](fetch func(ctx context.Context, keys []K) ([]V, []error), opts ...LoaderOption) *Loader[K, V]
func (l *Loader[K, V]) Load(ctx context.Context, key K) (V, error)
func (l *Loader[K, V]) LoadMany(ctx context.Context, keys []K) ([]V, []error)
func (l *Loader[K, V]) Prime(key K, v V)
func (l *Loader[K, V]) Clear(key K)

type LoaderOption interface{ /* sealed */ }
func LoaderMaxBatch(n int) LoaderOption       // 既定 0 = 無制限
func LoaderWait(d time.Duration) LoaderOption // 保険の時間窓。既定 1ms
func LoaderCache(enabled bool) LoaderOption   // 既定 true（同じ Loader の中で結果を覚える）
```

- `fetch` の戻り値は `keys` と同じ長さの `[]V` と、`nil`・長さ 1（全キーに同じエラー）・`len(keys)` のいずれかの `[]error`。長さが合わなければ全キーをエラーにする（`graphql: loader fetch returned 3 values for 5 keys`）。
- Loader は **DI で 1 operation に 1 つ**作る（`fastapi.Provide` のプロバイダが `NewLoader` を返す。既定のキャッシュで operation 内は同じインスタンス）。同じ `K`・`V` の Loader を 2 種類使うときは、DI のキーが衝突するので struct にまとめるか、キーの型を名前付き型にする（`type Email string`）。`ProvideValue` や lifespan で App 全体の Loader を作ると、キャッシュが operation をまたいで残る（非推奨。godoc に書く）。
- バッチの発行の仕組みは §8.4.10。

#### 8.2.10 context から読めるもの

```go
type ResolveInfo struct {
	FieldName     string // スキーマ上の名前
	Alias         string // 応答のキー（別名が無ければ FieldName）
	ParentType    string // "Query"、"Item" など
	ReturnType    string // "[Review!]!" など
	Path          []any  // 応答のパス（string と int）
	OperationName string
	OperationType string // "query" / "mutation" / "subscription"
}
func (i *ResolveInfo) SelectedFields() []string // 直下の選択のフィールド名（フラグメント・@skip/@include を展開済み、重複なし、選択順）
func InfoFromContext(ctx context.Context) *ResolveInfo        // リゾルバの外では nil
func InitPayloadFromContext(ctx context.Context) map[string]any // graphql-transport-ws の connection_init の payload。それ以外は nil
```

プロバイダが受け取る ctx は operation の ctx で、`InfoFromContext` は nil（キャッシュされた値が呼び出し元のフィールドに依存しないように。§8.5.4）。`InitPayloadFromContext` はプロバイダからも読める（WebSocket の認証を payload で行うプロバイダを書ける）。

#### 8.2.11 Mount とトランスポートのオプション

```go
func Mount(r fastapi.Registrar, path string, s *Schema, opts ...MountOption) // r に GET・POST・WebSocket のルートを登録する
func NewRouter(s *Schema, opts ...MountOption) *fastapi.APIRouter            // Mount(router, "", s, ...) した APIRouter（Strawberry の GraphQLRouter と同じ使い方）

type MountOption interface{ /* sealed */ }
// トランスポート
func GraphiQL(enabled bool) MountOption                 // 既定 true
func GraphiQLAssets(jsURL, cssURL string) MountOption   // CDN の差し替え
func AllowGET(enabled bool) MountOption                 // GET でのクエリ。既定 true
func WebSocketTransport(enabled bool) MountOption       // graphql-transport-ws。既定 true
func SSETransport(enabled bool) MountOption             // graphql-sse。既定 true
func ConnectionInitTimeout(d time.Duration) MountOption // 既定 3s（graphql-ws の既定）
func OnConnect(fn func(ctx context.Context, conn fastapi.HTTPConnection, payload map[string]any) (ack map[string]any, err error)) MountOption
func MaxOperationsPerConnection(n int) MountOption      // 既定 0 = 無制限
func UploadCSRFPrevention(enabled bool) MountOption     // 既定 true（§8.6.3）
func Batching(max int) MountOption                      // 既定 0 = 無効
func APQ(cache APQCache) MountOption                    // 既定 nil = 無効
func SDLEndpoint(enabled bool) MountOption              // GET <path>/schema.graphql。既定 false
func RouteOptions(opts ...fastapi.RouteOption) MountOption // GET と POST のルートに渡す（Tags、Dependencies、MaxBodySize ほか）
// 実行
func Introspection(enabled bool) MountOption  // 既定 true
func MaxDepth(n int) MountOption              // 既定 0 = 無制限
func MaxComplexity(n int) MountOption         // 既定 0 = 無制限
func DefaultListSize(n int) MountOption       // ListSizeArg が無いリストの倍率。既定 1
func MaxTokens(n int) MountOption             // 既定 0 = 無制限
func SafeLimits() MountOption                 // §8.4.11 の値をまとめて設定（個別の指定が後なら勝つ）
func MaxParallelism(n int) MountOption        // 既定 64。1 で逐次（§8.4.5）
func DocumentCacheSize(n int) MountOption     // 既定 1000
func MaskErrors(enabled bool) MountOption     // 既定は App が debug でなければ true
func WithErrorPresenter(p ErrorPresenter) MountOption
func WithTracer(t Tracer) MountOption         // P10-10（§8.6.10）

type APQCache interface {
	Get(ctx context.Context, sha256Hex string) (query string, ok bool)
	Set(ctx context.Context, sha256Hex, query string)
}
func NewAPQMemoryCache(maxEntries int) APQCache
```

- `Mount` は `App.Mount` と違い、**API ルートを登録する**（OpenAPI に載り、ルータの DI・ミドルウェア・例外ハンドラを使う）。名前は初期設計と公開ドキュメントの計画（GQ-09）に合わせて `Mount` のままにする。godoc で `App.Mount` との違いを書く。
- 実行のオプションを Mount に置くのは、公開と内部で同じスキーマを別の制限で配信できるようにするためである。

#### 8.2.12 公開シンボル一覧

`Schema`、`NewSchema`、`SchemaOption`、`AutoCamelCase`、`Description`、`Query`、`Mutation`、`Subscription`、`Field`、`Method`、`MethodArgs`、`FieldOption`、`Deprecated`、`Cost`、`ListSizeArg`、`Dependencies`、`Object`、`Input`、`Enum`、`Scalar`、`Union`、`Interface`、`Member`、`TypeOption`、`AbstractOption`、`TypeName`、`ID`、`Error`、`ErrorPresenter`、`Loader`、`NewLoader`、`LoaderOption`、`LoaderMaxBatch`、`LoaderWait`、`LoaderCache`、`ResolveInfo`、`InfoFromContext`、`InitPayloadFromContext`、`Mount`、`NewRouter`、`MountOption` と §8.2.11 の各オプション、`APQCache`、`NewAPQMemoryCache`、`Tracer`（P10-10）。すべてに godoc（対応する Strawberry / graphql-js / Apollo の名前）を書く。`ID` は `type ID string`。

### 8.3 Go 型 → GraphQL 型

#### 8.3.1 名前

| 対象 | 規則 |
|---|---|
| object・interface・union・enum の型名 | `TypeName` → Go の型名（パッケージなし）。別パッケージの同名型は Build エラー（`TypeName` で付け替えるよう案内する。GraphQL の名前に `.` は使えない） |
| 入力 object | `Input[T]` の `TypeName` → `<型名>Input`。利用者の型名と衝突したら Build エラー |
| generics | Strawberry の規則: 型引数の名前を前に並べ、元の型名を最後に置く（`Page[Item]` → `ItemPage`、`Page[[]Item]` → `ItemListPage`、`Page[*Item]` → `ItemOptionalPage`）。型引数がスカラーなら GraphQL 名（`Edge[int]` → `IntEdge`）。長ければ `Object[T](s, TypeName(...))` |
| object・入力 object のフィールド | `graphql:"name"` → `AutoCamelCase` が有効なら `toCamel(基の名前)`、無効なら基の名前。基の名前は REST と同じ（`json` タグの名前、無ければ snake_case。`schema` の member 名） |
| 引数 | `arg:"name"` → `toCamel(ソースタグの名前、無ければ snake_case)` |
| ルートフィールド・リゾルバ | 登録時の `name` をそのまま |
| union の自動名（`UnionN` を出力に使うとき） | メンバーの GraphQL 名を連結（`Union2[User, Post]` → `UserPost`。Strawberry と同じ）。使用箇所の `graphql:",union=SearchResult"` で付け替える |

- `toCamel` は Strawberry の `to_camel_case` と同じ: `_` で分け、先頭の語はそのまま、2 語目以降は先頭を大文字・残りを小文字にして連結する（`item_id` → `itemId`、`my_URL` → `myUrl`、`fullName` → `fullName`）。先頭・末尾・連続の `_` は Strawberry どおり（空の語は `_` のまま残す）。
- `json:"-"`・`graphql:"-"`・非公開フィールドは出さない（REST で隠したフィールドは GraphQL でも隠す）。
- 名前の検査（`/^[_A-Za-z][_0-9A-Za-z]*$/`、`__` で始まらない）と重複は Build エラー。

#### 8.3.2 出力の対応表

型の判定は `schema.Type` の `Kind`（`schema/types.go`）で行う（object のフィールドの列挙は `internal/reflectx.ModelOf` を使う。`schema.Compile` は空でない interface を拒むので、interface を含む object には使えない）。

| Go の型（`schema.Kind`） | GraphQL | 値の書き方 |
|---|---|---|
| `bool` | `Boolean` | |
| `int` 系・`uint` 系 | `Int` | 32 ビット符号付きの範囲外はフィールドのエラー（`Int cannot represent non 32-bit signed integer value: 3000000000`）。大きな ID は `graphql.ID` か `string` を使う |
| `float32` / `float64` | `Float` | NaN・Inf はエラー（`Float cannot represent non numeric value: NaN`）。数値の書式は REST と同じ |
| `string`（名前付きを含む） | `String` | |
| `graphql.ID` | `ID` | 文字列 |
| `time.Time`（KindTime） | `DateTime`（`@specifiedBy(url: "https://scalars.graphql.org/andimarek/date-time")`） | REST と同じ書式（pydantic。naive はオフセットなし） |
| `schema.Date` / `schema.TimeOfDay` / `time.Duration` | `Date` / `Time` / `Duration` | REST と同じ |
| `schema.UUID` / `netip.Addr` / `netip.Prefix` | `UUID` / `IPAddress` / `IPNetwork` | REST と同じ |
| `url.URL`・`schema.HTTPURL`・`schema.AnyURL` | `URL` | REST と同じ |
| `schema.Email` | `String` | |
| KindText（`encoding.TextMarshaler` と `TextUnmarshaler`） | Go の型名のスカラー（`Scalar[T]` で改名） | `MarshalText` |
| KindEnum（`schema.Enum`） | enum（§8.3.7） | |
| `any`・`json.RawMessage`・`map[K]V` | `JSON`（nullable） | REST の jsonable と同じ JSON |
| 名前のない `struct{}` | `Void`（nullable。値は常に null。Strawberry の `Void`） | |
| 名前付き struct（ポインタ可） | object | |
| 名前のない struct | Build エラー（型名が要る） | |
| `schema.UnionN`（メンバーがすべて名前付き struct） | union（自動名。§8.3.1） | 設定されたメンバー |
| `schema.UnionN`（スカラーを含む） | Build エラー（`JSON` を使う） | |
| `Union` / `Interface` で登録した Go の interface | union / interface | 動的型でメンバーを決める |
| 登録していない Go の interface・`error`・func・chan | Build エラー | |
| `[]byte`（KindBytes） | Build エラー（表現が一意でない。followup で `Base64`） | |
| `[]T`・`[N]T`・`schema.Set[T]` | list | §8.3.5 |
| `*T`・`schema.Opt[T]` | nullable | §8.3.4 |
| `*fastapi.UploadFile` | Build エラー（入力専用） | |

- `DateTime` 以降のスカラーは**使われたときだけ** SDL に出る。値の書き出しは REST と同じ `schema` のエンコーダで行い、REST と GraphQL で同じ値が同じ JSON になるようにする。
- `JSON` のスカラーには `@specifiedBy(url: "https://ecma-international.org/wp-content/uploads/ECMA-404_2nd_edition_december_2017.pdf")` を付ける（Strawberry と同じ）。

#### 8.3.3 入力（引数と入力 object）

| Go の型 | GraphQL | 必須 | 既定値 |
|---|---|---|---|
| `T`（値型。スライスを含む） | `T!` | 必須 | `default` タグがあれば `T! = 既定値` で任意 |
| `*T` | `T` | 任意（無ければ nil） | `default` があれば `T = 既定値` |
| `*T` + `required` | `T`（GraphQL では「必須で null 可」を書けない） | 省略すると `missing`（BAD_USER_INPUT） | — |
| `schema.Opt[T]` | `T` | 任意（未設定・null・値を区別する。部分更新の mutation に使う） | `default` があれば `T! = 既定値`（REST と同じく null 不可） |
| 名前付き struct | 入力 object `<Name>Input` | 上と同じ | |
| `*fastapi.UploadFile` / `[]*fastapi.UploadFile` | `Upload` / `[Upload!]!` | 上と同じ | — |
| `JSON` になる型（`any`、map） | `JSON` | 上と同じ | |
| `schema.UnionN`、interface | Build エラー（GraphQL に入力の union は無い。`@oneOf` は followup） | | |

- 既定値は REST と同じ規則で解釈し（`api.md` §4.2）、GraphQL のリテラルとして SDL と introspection の `defaultValue` に出す（文字列は graphql-js の `printString` と同じエスケープ、enum は名前、リストは `[1, 2]`、object は `{a: 1, b: "x"}`）。
- 入力 object のフィールドも同じ規則。`extra:"forbid"` は意味を持たない（GraphQL の検証が未知のフィールドを拒む）。
- 制約タグは SDL に出さない（description に書きたければ `description` タグ）。

#### 8.3.4 nullability

- 出力: `*T`・`Opt[T]`・interface（`any` を含む）・map は nullable、それ以外は Non-Null。ルートフィールドとリゾルバの `Out` も同じ（`*Item` は `Item`、`Item` は `Item!`）。
- 入力: §8.3.3。
- Non-Null の位置に nil が来たら、その位置のエラー（`Cannot return null for non-nullable field Item.name.`）にして親へ伝播する（§8.4.7）。

#### 8.3.5 list

- `[]T` は `[T!]!`、`*[]T` は `[T!]`、`[]*T` は `[T]!`、`[][]T` は `[[T!]!]!`。
- 出力で nil のスライスは `[]` を書く（Go の nil スライスを null にしない。Strawberry の `list[T]` と同じ型にするため）。null にしたければ `*[]T`。
- 入力の `[N]T` は長さを REST と同じ検証器で検査する（`too_short` / `too_long`）。
- 入力でリストでない値をリストの位置に渡すと、仕様の入力変換どおり 1 要素のリストにする。

#### 8.3.6 interface と union（union.md の `UnionN` との対応）

| 書き方 | GraphQL | 用途 |
|---|---|---|
| Go の interface + `graphql.Union[U](s, Member[A](), ...)` | union `U` | 推奨。名前を Go の型で決められ、メンバーを増やしやすい |
| Go の interface + `graphql.Interface[I, F](s, Member[A](), ...)` | interface `I`（フィールドは `F`） | 共通フィールドを持つ型の集合 |
| `schema.UnionN[A, B]`（出力） | union（自動名 `AB`） | REST のモデルを GraphQL でもそのまま返す。判別子（`discriminator`）は出力では使わない（どのメンバーが入っているかで決まる） |
| `schema.UnionN`（入力） | Build エラー | |

- 実行時に値の動的型がメンバーでなければ、その位置のエラー（`Abstract type "SearchResult" must resolve to an Object type at runtime for field "Query.search"; the Go type *main.Ad is not a member.`）。
- interface のフィールドの引数・型はメンバーと一致していなければならない（gqlparser の検証）。

#### 8.3.7 enum

- `schema.Enum`（`EnumValues() []any`）を実装する型は enum になる。値の名前は `EnumValues()` の値**そのもの**（文字列で、GraphQL の名前として正しく、`true` / `false` / `null` でないこと）。REST の JSON の値と GraphQL の enum の値が同じになる。
- 値が文字列でない、または名前として不正なら、型に `GraphQLEnumNames() []string`（`EnumValues()` と同じ順序・長さ）を実装させる。無ければ Build エラー（メッセージで案内する）。
- 値の説明・deprecation は followup。
- `enum:"a,b"` タグ（Literal）は enum にしない（`String` のまま、値は検証器が検査する）。

#### 8.3.8 description・deprecation・既定値の出どころ

| 対象 | description | deprecation |
|---|---|---|
| object・入力 object | ブランクフィールドの `description` タグ（`api.md` §4.3）、`Description` オプション（後勝ち） | — |
| フィールド | `description` タグ | `deprecated:""`（理由は既定）、`graphql:",deprecated=理由"` |
| リゾルバ・ルートフィールド | `Description` オプション | `Deprecated("理由")` |
| 引数 | `description` タグ | `deprecated:""`（任意の引数だけ。必須の引数に付けると Build エラー。仕様の規則） |
| enum | `Enum[T](s, Description(...))` | — |

#### 8.3.9 SDL の出力規則（P10-02 の golden の基準）

graphql-js v16 の `printSchema` と同じ書式にする。

1. ルート型の名前は `Query` / `Mutation` / `Subscription` に固定なので、`schema { ... }` は出さない。スキーマの description があるときだけ `"""..."""` 付きで `schema { query: Query ... }` を出す。
2. 組み込みスカラー（`Int`、`Float`、`String`、`Boolean`、`ID`）と組み込みディレクティブは出さない。
3. 型の順序: `Query` → `Mutation` → `Subscription` から深さ優先で初めて到達した順（object / interface はまず interface、次にフィールドを宣言順に、各フィールドは型、次に引数の型の順。union はメンバーの登録順。入力 object はフィールドの宣言順）。どこからも到達しないメンバー（`Member` だけで登録した型）は最後に登録順。
4. フィールドの順序: struct の宣言順（埋め込みの展開は `encoding/json` と同じ位置）、続いてリゾルバを登録順。
5. description は `"""..."""`。改行を含まず 70 文字以下なら 1 行（`"""Get an item"""`）、改行を含むか 71 文字以上なら複数行でインデントを揃える（graphql-js の `printBlockString`。P10-02 で graphql-core 3.2.7 により確認）。
6. deprecation は `@deprecated`（既定の理由のとき）または `@deprecated(reason: "...")`。
7. 2 スペースのインデント、型の間は空行 1 つ、末尾に改行 1 つ。
8. 生成した SDL を `gqlparser.LoadSchema` でロードし、スキーマの検証を gqlparser に任せる。ロードのエラーは Build エラーにする（メッセージに、関係する Go の型をできる範囲で添える）。

#### 8.3.10 Build の検査（すべて `Schema.Build` がまとめて返す）

型の写像ができない（§8.3.2・§8.3.3 の Build エラーの行）、名前の不正と重複、`Member` の型が struct でない、union と interface の二重登録、Query が無い、リゾルバと struct フィールドの名前の衝突、入力 struct の不正（§8.2.6）、enum の名前が作れない、gqlparser のスキーマ検証の失敗。DI の検査（プロバイダ不足・循環・スコープ違反、プロバイダの不正なソース・注入型）は App の Build が §8.5.3 で行う。

### 8.4 実行モデル

#### 8.4.1 1 リクエストの段階

```
transport が GraphQL のリクエスト（query, operationName, variables, extensions）を取り出す（§8.6）
  → APQ の解決（有効なとき）
  → 文書の取得: 文書キャッシュ（§8.4.2）か、parse（gqlparser、MaxTokens）→ validate（gqlparser の規則 + 本プロジェクトの規則）
  → operation の選択（Must provide an operation. / Must provide operation name if query contains multiple operations. / Unknown operation named "X".）
  → トランスポートの検査（GET の mutation は 405、subscription は streaming のトランスポートだけ）
  → 変数の型変換（§8.4.4。失敗は request error）
  → 深さ・複雑度（§8.4.11。変数の値を使うので変換の後）
  → 実行（query: 並列、mutation: ルートを直列、subscription: §8.4.9）
  → DI セッションの終了（§8.5.4）
  → 応答の書き出し
```

ここまでの request error（parse・validate・operation の選択・変数・制限・APQ）は `data` を持たない応答になる（仕様 7 章）。`extensions.code` は Apollo の慣例を使う: parse は `GRAPHQL_PARSE_FAILED`、validate・制限・introspection の無効化は `GRAPHQL_VALIDATION_FAILED`、operation の選択は `OPERATION_RESOLUTION_FAILURE`、変数は `BAD_USER_INPUT`、APQ は `PERSISTED_QUERY_NOT_FOUND` / `PERSISTED_QUERY_NOT_SUPPORTED`。

#### 8.4.2 文書キャッシュ

- キーは query の文字列、値は parse と validate を済ませた文書と、operation ごとの実行計画（ルートの CollectFields の結果、各選択集合の「リゾルバを含むか」の印）。validate の失敗も覚える（同じ不正な文書を何度も検証しない）。
- Mount ごとに 1 つ（introspection の有無などで検証の規則が違うため）。上限は `DocumentCacheSize`（既定 1000 件）の LRU。query の長さが 64 KiB を超えるものは入れない。
- 文書と計画は不変で、全 goroutine が共有する。

#### 8.4.3 検証の規則

- gqlparser の `rules.NewDefaultRules()` に本プロジェクトの規則を足した **Mount ごとの `*rules.Rules`** を使い、`validator.ValidateWithRules` を呼ぶ。gqlparser のグローバルな規則表（`validator.AddRule` など）は使わない（可変なグローバル状態。並行に変更すると壊れる）。
- 足す規則:
  - **Int のリテラルの範囲**: gqlparser は Int のリテラルの 32 ビットの範囲を見ないので検査する（`Int cannot represent non 32-bit signed integer value: 3000000000`）。
  - **introspection の無効化**（`Introspection(false)`）: `__schema` / `__type` を拒む（graphql-js の `NoSchemaIntrospectionCustomRule` と同じ文言: `GraphQL introspection has been disabled, but the requested query contained the field "__schema".`）。`__typename` は許す。
  - **深さ**（`MaxDepth`）: §8.4.11。複雑度は変数の値が要るので規則ではなく実行前の段で計算する。
- gqlparser の `MaxIntrospectionDepth` 規則は既定の規則に入っており、常に有効にする。

#### 8.4.4 引数と変数の型変換、そして検証

2 段で行う。

1. **GraphQL の型変換**（仕様の CoerceVariableValues / CoerceArgumentValues。自前。gqlparser の `validator.VariableValues` と `ast.Value.Value` は使わない: 文言が graphql-js と違い、値の領域が本プロジェクトの JSON（`*jsonx.Object`、`int64` / `*big.Int`）と合わないため）。
   - 変数は JSON（`jsonx.ParseOrdered`）から、リテラルは AST から、同じ規則で**正規の値**にする: `Int` → `int64`（32 ビットの範囲）、`Float` → `float64`（整数も可、有限）、`String` → `string`、`Boolean` → `bool`、`ID` → `string`（整数は 10 進の文字列に）、enum → `EnumValues()` の値、入力 object → `*jsonx.Object`（キーは**REST の member 名**に変える。§8.3.1 の逆写像）、list → `[]any`（単一値は 1 要素に）、`JSON` → そのまま、`Upload` → `*fastapi.UploadFile`（multipart の変数だけ）、それ以外のカスタムスカラー → 文字列であることだけを確かめてそのまま。
   - 変数の失敗は request error（graphql-js の文言: `Variable "$id" of required type "Int!" was not provided.`、`Variable "$id" of non-null type "Int!" must not be null.`、`Variable "$id" got invalid value "x"; Int cannot represent non-integer value: "x"`。入れ子は `... got invalid value 1 at "input.items[0]"; ...`。値の表示は graphql-js の `inspect` ではなく compact な JSON。§8.9）。スカラーの理由の文言は graphql-js の `scalars.js`（`String cannot represent a non string value: 1`、`Boolean cannot represent a non boolean value: 1`、`ID cannot represent value: true`、`Float cannot represent non numeric value: "x"`）、enum は `Value "PURPLE" does not exist in "Color" enum.`、入力 object は `Field "x" is not defined by type "ItemInput".`、`Field "name" of required type "String!" was not provided.`、`Expected type "ItemInput" to be an object.`。
   - リテラルの組み込みスカラーの誤りは検証（gqlparser と §8.4.3）で落ちているので、実行時の引数の変換で失敗するのはカスタムスカラーの種類違い（`DateTime` に数値など）と `Upload` のリテラルだけで、これはその位置のフィールドのエラー（BAD_USER_INPUT）にする。
2. **REST と同じ検証**（`schema` の decoder）。引数ごとに `schema.CompileField` で作った型（制約タグ込み）の `Decoder.Decode(dst, 正規の値, loc)` を呼ぶ。制約違反・`Validate()` フック・カスタムスカラーの書式（`DateTime` の文字列が日時として読めないなど）・`missing`（`*T` + `required`）は pydantic と同じ `ErrorDetail` になり、§8.5.5 で BAD_USER_INPUT のエラーにする。
   - loc は `["args", <引数名>, ...]`。decoder が返す loc の入力 object のキー（member 名）は、型を辿って GraphQL の名前に戻す。リストの添字はそのまま。
   - GraphQL の変換を通った値は型が合っているので、pydantic の lax な変換（`"1"` → 1 など）が効く場面は無い。
   - **既定値の扱い**: 変数の既定値（`query($n: Int = 5)`）は 1 段目で埋める。引数と入力 object のフィールドの既定値（`default` タグ由来。SDL の `= 10`）は 1 段目では埋めず、キーが無いまま 2 段目に渡して decoder（と params の既定値の処理）に任せる。値は同じになり、`Opt[T]` の「既定値を持つが未設定」（`api.md` §4.2）が REST と同じになる。

#### 8.4.5 並列実行とスケジューラ（goroutine の所有と ctx）

- **タスク**: リゾルバ（ルートフィールド、`Field` / `Method`、DI の解決を含む）を 1 回呼ぶ単位。struct のフィールドを読むだけのフィールドと `__typename` は**タスクにせず**呼び出し元でその場で完成させる。選択集合の中にリゾルバを含まない部分木（計画の印）はリストでもその場で処理する（goroutine を作らない）。
- **生成**: 1 つの選択集合でリゾルバのフィールドが k 個あれば、k−1 個を goroutine で、最後の 1 つを呼び出し元で走らせる。リストの要素で、要素の型の選択集合がリゾルバを含むなら、要素ごとにタスクを作る（全要素のタスクを**先に全部作ってから**待つ。要素ごとに待つと DataLoader がバッチにできない）。
- **上限**（`MaxParallelism`、既定 64）: operation ごとのセマフォ（容量 n の channel、FIFO）で、**リゾルバのコードを実行している区間**（リゾルバ関数と DI の解決）だけを数える。子を待つ間、Loader の結果を待つ間はスロットを返す。上限は「同時に走るリゾルバのコードの数」であって goroutine の数ではない（goroutine の数は複雑度の制限で抑える）。`MaxParallelism(1)` は「リゾルバのコードを同時に 1 つだけ、応答の位置の順に」走らせ、Loader を待つリゾルバだけが次に順番を譲る（バッチは効く）。
- **所有と終了**: タスクの goroutine の所有者はそれを作った選択集合の実行で、選択集合の実行は**自分が作った全タスクの終了を待ってから**戻る（goroutine は operation より長生きしない）。operation の実行関数が戻る時点で、Loader の発行用を含む全 goroutine が終わっている。
- **ctx**: タスクの ctx は operation の ctx（HTTP ならリクエストの ctx、WebSocket なら operation ごとに作って `complete`・切断で取り消す ctx）に `ResolveInfo` を載せたもの。兄弟のエラーでは取り消さない（GraphQL はエラーを位置ごとに扱い、他のフィールドは続ける。取り消すと結果とエラーが時刻に依存して決定的でなくなる）。operation の ctx が終われば、待っているタスク（セマフォ、Loader）は待つのをやめ、リゾルバは ctx を見て戻る。
- **panic**: タスクの goroutine で回収し、その位置のフィールドのエラー（§8.4.8。`*srverr.PanicError` で報告）にする。`http.ErrAbortHandler` の panic だけは operation の goroutine に戻して再送出する（応答を中断する）。
- **並行安全の注意**（godoc と公開ドキュメントに書く）: 同じ operation のリゾルバと、そのプロバイダ（キャッシュで共有した値を含む）は並行に走りうる。REST の `ParallelDependencies` の注意（`api.md` §5.2.6）と同じで、共有する値は利用者が同期するか、`MaxParallelism(1)` にする。
- **観測される順序**: `data` と `errors` の内容と並び（§8.4.8）は並列でも逐次でも同じ。違うのはリゾルバ・プロバイダの副作用の開始順と、cleanup の順序（§8.5.4）だけである。

#### 8.4.6 mutation の直列実行

- ルートの選択集合のフィールドを CollectFields の順に 1 つずつ実行し、そのフィールドの部分木（並列でよい）が完成してから次へ進む（仕様の "serially"）。
- Non-Null のルートフィールドがエラーになったら（null 伝播で `data` が null になる）、**残りのフィールドを実行しない**（graphql-js の `executeFieldsSerially` と同じ）。nullable なら null とエラーを記録して続ける。

#### 8.4.7 値の完成と null 伝播

- 結果は木（object のノードはフィールドの順序付きの配列、list のノードは要素の配列、葉は書き出し済みの JSON の断片）に作り、全部そろってから書き出す。
- 仕様の "Handling Execution Errors" どおり: エラーはその位置を null にし、その位置が Non-Null なら親の位置へ伝播する。リストの要素が Non-Null なら、リスト全体が null になる。ルートまで全部 Non-Null なら `data` は null。**1 つの位置に記録するエラーは 1 つ**（伝播で null になった親は新しいエラーを足さない）。
- 伝播で捨てた部分木のエラーも残す（graphql-js v16 と同じ。そのフィールドは実行されたので）。

#### 8.4.8 エラーの形・順序・マスク

- 形と鍵の順: `{"message": ..., "locations": [{"line": L, "column": C}], "path": [...], "extensions": {...}}`。`locations` はフィールドの AST の位置（別名・フラグメントで同じ応答キーに複数あれば全部）。`path` は応答のキー（別名）と添字。request error は `path` を持たない。
- **順序**: 結果の木を前順（フィールドの順、リストは添字順）に辿って集める。並列でも決定的になる。request error は検証の順（gqlparser が返す順）。
- 応答の鍵の順: `errors`（あれば）→ `data`（request error では無い）→ `extensions`（あれば）。graphql-js v16 と同じ。
- **リゾルバの `error` の写像**（既定の `ErrorPresenter`。`WithErrorPresenter` で差し替え。差し替えた関数が nil を返したら既定に回す）:

| エラー（`errors.As` でチェーンを辿る） | `message` | `extensions` | 報告 |
|---|---|---|---|
| `*graphql.Error` | `Message` | `Extensions` | しない |
| 引数・header・cookie の検証エラー（§8.5.5） | 先頭の詳細の `<loc を . で連結>: <msg>`、複数なら後ろに ` (and N more errors)` | `{"code": "BAD_USER_INPUT", "detail": [422 と同じ形]}` | しない |
| `*fastapi.HTTPException` | `Detail` が文字列ならそれ、nil ならステータスのフレーズ、それ以外はフレーズ | `{"code": 写像, "status": N}`、`Detail` が文字列でなければ `"detail": Detail`。code は 400・422 → `BAD_USER_INPUT`、401 → `UNAUTHENTICATED`、403 → `FORBIDDEN`、404 → `NOT_FOUND`、それ以外の 4xx → `BAD_REQUEST`、5xx → `INTERNAL_SERVER_ERROR`。`Headers` は捨てる | 5xx だけ |
| `fastapi.ValidationException`（プロバイダが返した 422 系） | 検証エラーの行と同じ | 同左 | しない |
| `context.Canceled` / `DeadlineExceeded` | マスクの行と同じ | 同左 | しない |
| それ以外・panic | `MaskErrors` が有効なら `Internal Server Error`、無効なら `err.Error()` | `{"code": "INTERNAL_SERVER_ERROR"}` | する（`srverr` の Reporter、無ければ slog。REST の 500 と同じ経路） |

- `MaskErrors` の既定は `conn.App().Debug()` の否定。
- 例外ハンドラ（`fastapi.ExceptionHandler`）は GraphQL のフィールドのエラーには効かない（`Responder` を返す HTTP の仕組みなので）。
- 出力の書き出しのエラー（Int の範囲外、enum の値が不正 `Enum "Color" cannot represent value: "purple"`、Non-Null の nil）はその位置のエラーで、報告はしない（スキーマの型と値の不一致として `extensions.code` は `INTERNAL_SERVER_ERROR`）。

#### 8.4.9 subscription

- 仕様の Source Stream / Response Stream: 購読の関数（`func(ctx, In) (iter.Seq2[Out, error], error)`）を 1 回呼んでイテレータを得る（**関数が返す `error` は request error と同じ扱い**: graphql-transport-ws なら `error` メッセージ、SSE なら `next` に errors を入れて `complete`）。
- イテレータは operation が所有する producer goroutine で回し、容量 1 の channel で背圧をかける（P5-05 / P5-06 と同じ）。各イベントの値を購読フィールドの値として選択集合を実行し（query と同じく並列。エラーはイベントごと）、1 つの結果を送る。
- イテレータが yield した `error` はストリームの失敗: graphql-transport-ws は `error` メッセージ（`ErrorPresenter` を通した 1 件）を送って終える（以後 `complete` は送らない。プロトコルの規則）。SSE は `next`（errors のみ）を送って `complete`。
- 取り消し（クライアントの `complete`、切断、Shutdown）は operation の ctx を取り消し、yield が false を返し、producer の終了を待つ。イテレータは ctx を見て戻る責任がある（REST のストリームと同じ）。
- DI のセッションは購読全体で 1 つ（イベントごとのリゾルバも同じキャッシュを使う）。cleanup は購読の終了時（§8.5.4）。

#### 8.4.10 DataLoader のバッチ窓

基本: **operation の全タスクが「Loader の結果待ち」か「子の終了待ち」になった瞬間（静止）に、たまっているキーをすべて発行する**。時間窓は、他の I/O で静止しないときの保険である。

- スケジューラ（operation ごと。ctx で Loader に渡す）は `running`（生きていて待っていないタスクの数）を持つ。
  - タスクを作るとき、`go` の前に `running++`。タスクが終わるとき `running--`。子を待ち始めるとき `running--`、子が全部終わったら `running++`。
  - `Load`: キーを Loader の保留中のバッチに積み、スロットを返し、`running--`。0 になったら**静止**として、このスケジューラに登録された全 Loader の保留中のバッチを発行する。結果を待つ。
  - バッチの結果を配る側は、**起こす待ち手の数だけ先に `running` を増やしてから**起こす（起きるまでの隙間に偽の静止を作らない）。起きたタスクはスロットを取り直す。
  - 発行は 1 バッチ 1 goroutine（スケジューラが所有。`running` に 1 と数える。`fetch` の中から別の Loader の `Load` を呼べるようにするため）。ctx は最初にキーを積んだタスクの operation の ctx。
  - 利用者が自分で作った goroutine から `Load` を呼ぶと数がずれるが、0 未満は 0 として扱う。**ずれてもバッチが小さくなるだけで、結果は正しい**（godoc に書く）。
- `LoaderMaxBatch(n)`: 保留中のキーが n に達したらその場で発行する。
- `LoaderWait(d)`（既定 1 ms）: 最初のキーを積んでから d 経っても静止しなければ発行する。スケジューラの無い ctx（GraphQL の外、REST のハンドラ）では時間窓と `MaxBatch` だけで動く。
- キャッシュ: Loader ごとにキー → 結果（成功もエラーも）を覚える。`LoaderCache(false)` で無効。`Prime` / `Clear` で操作する。同じキーの同時の `Load` は 1 つのバッチの 1 キーにまとめる。
- `fetch` の panic は回収し、そのバッチの全キーのエラーにして報告する。
- テストは `testing/synctest` で時間窓を検証する。N+1 の解消は「`users { posts { title } }` で `fetch` が 1 回、キーが全ユーザー」を数えて確かめる（P10-06 の DoD）。

#### 8.4.11 深さ・複雑度・トークン数

| 制限 | 計算 | 失敗の文言（request error、`GRAPHQL_VALIDATION_FAILED`） | `SafeLimits()` の値 |
|---|---|---|---|
| `MaxTokens(n)` | gqlparser の parser のトークン上限（`ParseQueryWithTokenLimit` 系） | gqlparser の文言（`exceeded token limit of N`。parse の失敗として `GRAPHQL_PARSE_FAILED`） | 15000 |
| `MaxDepth(n)` | フラグメントを展開した選択の入れ子の最大（ルートのフィールドが 1）。`__schema` / `__type` の部分木は数えない（gqlparser の `MaxIntrospectionDepth` が別に抑える）。`__typename` は数えない | `Query depth D exceeds the maximum allowed depth of N.` | 12 |
| `MaxComplexity(n)` | 各フィールドの `Cost`（既定 1）+ 子の複雑度 × 倍率。倍率はリスト型のフィールドで `ListSizeArg` の引数の値（変数を適用後。無ければ `DefaultListSize`）、それ以外は 1。フラグメントは展開、`@skip` / `@include` は変数を適用して評価。introspection の部分木は数えない | `Query complexity C exceeds the maximum allowed complexity of N.` | 5000 |
| `Batching(max)` | 1 リクエストの操作の数 | `Batch size B exceeds the maximum of N.`（HTTP 400。§8.6.4） | 有効にしたとき 10 |
| `MaxOperationsPerConnection(n)` | WebSocket の同時の operation 数 | 超えた `subscribe` に `error` メッセージ（`Too many operations`） | 100 |

`SafeLimits()` は opt-in。値は P10-08 / P10-10 の計測で見直してよい（変えたら本表と決定ログを直す）。

#### 8.4.12 introspection

- `__schema`、`__type(name:)`、`__typename` を実行器が解決する。データは自前の型モデル（順序付き）から作り、gqlparser の `ast.Schema`（map で順序が無い）は使わない。
- `__schema.types` の順序は SDL と同じ（§8.3.9 の 3）の後に、組み込みスカラーと introspection の型。`directives` は `include`、`skip`、`deprecated`、`specifiedBy`、`oneOf`（`defer` は載せない。§8.1）。`fields` / `args` / `inputFields` / `enumValues` の `includeDeprecated` は仕様どおり。`isOneOf` は常に false。`specifiedByURL` は §8.3.2 のスカラーだけ。
- golden（P10-07 の DoD）: 本プロジェクトの SDL を graphql-core（Python。`compat/` の uv 環境、開発専用）の `build_schema` に読ませて `get_introspection_query()` を実行した結果と比べる。`types` と `directives` の 2 つのリストだけは名前でソートして比べ、他は順序も比べる。

### 8.5 DI と検証の統合

#### 8.5.1 方針

- リゾルバの `In` とそのプロバイダは、**GraphQL のルート（Mount が登録した GET / POST / WebSocket のルート）を所有するルータ**から外側へのプロバイダの連鎖、App の Override、lifespan 依存、`max_concurrency` のセマフォを REST とまったく同じに使う。ソルバ（`core/pipeline_solve.go`）を作り直さず、core に橋を置いて再利用する。
- 「リクエスト」スコープは **operation**（HTTP の 1 リクエストの 1 operation。バッチなら operation ごと。WebSocket なら `subscribe` 1 つ）。キャッシュはその operation の全リゾルバで共有する（`CurrentUser` は 1 回だけ解く）。
- 橋は core の公開識別子になるので `//fastapi:internal` を付けて `core/export_ext.go` に置く。今の `facadegen` の検査 3 は core に `//fastapi:internal` を置くことを禁じているので、`core/export*.go` に限って許すよう緩める（G-4。layout.md §2.4・§4.2 の改訂）。

#### 8.5.2 core の橋（`core/export_ext.go`）

grpcx（P11）も使えるよう、GraphQL を知らない汎用の形にする。すべて `//fastapi:internal`（ルートは再公開しない）。

```go
// ExtEntry is one input struct that an extension solves (a GraphQL resolver's In).
type ExtEntry struct {
	Label        string          // "graphql field Query.item"; prefixes Build errors
	In           reflect.Type    // the input struct type
	Dependencies []di.Dependency // per-entry Dependencies(...) (graphql.Dependencies)
}

// ExtSpec says how core compiles and checks the entries.
type ExtSpec struct {
	// Prepare returns the entries. Core calls it once per ExtInputs, in the first Build of an
	// App that has a route with the ExtInputs attached; an error is part of the *BuildError.
	Prepare func() ([]ExtEntry, error)
	// RootArgs: the path, query, body, form and file parameters of an entry's own input are
	// arguments that the caller binds (Solve's bindArgs); the binder skips them.
	RootArgs bool
	// Check reports the extension's own definition errors in a compiled graph (GraphQL:
	// forbidden injections, query/body/form/file parameters and arg tags in providers).
	Check func(e ExtEntry, g *depgraph.Graph) []error
}

type ExtInputs struct{ /* spec, once, entries, err */ }
func NewExtInputs(spec ExtSpec) *ExtInputs

// WithExtInputs attaches x to an API route or a WebSocket route.
func WithExtInputs(x *ExtInputs) RouteOption

type ExtSession struct{ /* unexported */ }

// NewExtSession starts solving x's entries for one operation of conn (the *Request or
// *WebSocket of the route that is serving, which must have x attached). With own the caller
// ends the session (EndFunction / End / Finish); otherwise the session is registered with the
// request, whose pipeline takes over its cleanups when the handler returns, also by panic.
func NewExtSession(ctx context.Context, conn HTTPConnection, x *ExtInputs, own bool) (*ExtSession, error)

// Solve builds the input struct of entry i: its sub-dependencies (cached for the session),
// then its header and cookie parameters and injections, then bindArgs (nil when the entry has
// no arguments). errs are validation errors; err is a provider's error (the field fails).
// It is safe for concurrent use.
func (s *ExtSession) Solve(ctx context.Context, i int, bindArgs func(in reflect.Value) []schema.ErrorDetail) (in reflect.Value, errs []schema.ErrorDetail, err error)

// EndFunction runs the function-scoped cleanups (last resolved first) with err, the error in
// flight (nil on success), and returns the error that a cleanup left in place of err. For an
// owned session, before the result is written.
func (s *ExtSession) EndFunction(err error) error

// End runs the request-scoped cleanups of an owned session on a goroutine that the App tracks
// (Shutdown waits for it), so that it can be called once the result was sent. If EndFunction
// was not called, the function-scoped ones run first.
func (s *ExtSession) End(err error)

// Finish is EndFunction and then End on the calling goroutine: both scopes, each LIFO, with
// err; it returns the error that replaces err, if any. Without own it only ends the session
// for the request, which runs the cleanups as its own (function scope before the response is
// written, request scope after) when the handler returns, and returns nil. The first of the
// three calls ends the session; later calls are ignored (after the request took a session
// without own over, Finish and EndFunction return an error and End logs it).
func (s *ExtSession) Finish(err error) error
```

core 側の変更（P10-11。§8.10.2）:

| 箇所 | 変更 |
|---|---|
| `core/options.go`・`core/dispatch_route.go` | `WithExtInputs` を API ルートと WebSocket ルートの両方で受け付ける（WebSocket ルートが受け付けるオプションに足す） |
| `core/app_build.go`・`core/di_graph.go` | ExtInputs を持つルートごとに `Prepare`（ExtInputs ごとに 1 回）→ 各エントリのグラフを、そのルートのプロバイダの連鎖・Override・`Limits`・エントリの `Dependencies` で `depgraph.CompileGraph` し、問題と `Check` の結果を `"<Label> (<ルートのラベル>): ..."` として `*BuildError` に足す。同じ問題は REST と同じく 1 件にまとめる |
| `internal/depgraph` | `Route.SharedSlots *SlotTable`: 同じ ExtInputs のエントリのグラフで、同じ `NodeKey` のノードに同じキャッシュスロットを振る（セッションのキャッシュを 1 つにするため）。`Route.RootArgs`: ルートのノードの path / query / body / form / file を束縛しない（`Graph.Media` は none）|
| `internal/params` | `BindOptions.SkipArgs`: path / query / body / form / file の束縛を飛ばす（header・cookie・注入は行う） |
| `core/lifespan_deps.go` | lifespan 依存の収集に ExtInputs のグラフを含める（GraphQL のリゾルバだけが使う lifespan 依存も `Startup` で起動する） |
| リクエスト | ExtInputs を持つルートのプランは、エントリのグラフを Override の世代ごとに作り直す（`routePlan.graphFor` と同じ）。`NewExtSession` は `conninfo.Info.Route` から実行中のルートのプランを引く。`own == false` のために、ルートのパイプラインはリクエストに `Request.ext *extHandoff` を持たせ、`own == false` のセッションはそこへ登録する。ハンドラが戻る（panic を含む）と、パイプラインが `extHandoff.moveTo` でセッションを閉じ、まだ持っている cleanup を引き取ってルート自身の cleanup のリストへ足す（function スコープは応答の前、request スコープは後）。`Finish` を呼び忘れても、ハンドラが panic しても、cleanup と `max_concurrency` の枠は解放される。引き取りの後は `NewExtSession`（`own == false`）と終了の呼び出しがエラーになる |
| セッション | キャッシュは `parCache` と同じ 1 キー 1 セル（singleflight）で、全リゾルバが並行に使う。検証エラーで実行しなかった依存はセルを空のままにし、使用ごとに再束縛する（Q-02。REST と同じ）。cleanup は実行を終えた順にセッションのリストへ積む（mutex）。`max_concurrency` の保持（holds）と自己待ちの検出はセッション単位（枠を待つ `Solve` は、他の `Solve` が枠を cleanup まで持ち続けると分かったとき、つまりセッションの holds が増えたときに数え直し、全枠を自分で持っていれば待たずにエラーにする）。セッションが終わった後に完了した `Solve`（キャンセルされた operation の goroutine）は、cleanup の行き先が無いのでその場で実行し（枠も戻る）、エラーを返す。lifespan 依存は `Startup` の値を読む。セッションの中のプロバイダが受け取る `*Response` と `*BackgroundTasks` は nil（operation にサブレスポンスもタスクも無い）。`Solve` の ctx は operation の ctx で、全 `Solve` で同じものを渡す（共有されるキャッシュのセルは最初に解決した `Solve` の ctx の値を持つ）。1 回の `Solve` の中の辺は逐次に解く（`Node.Runs` は使わない。並列は実行器が担う）|
| `tools/facadegen` | 検査 3 を「core では `export*.go` のファイルに限り `//fastapi:internal` を許す」に変える（G-4）。`surface.txt` に出る |

graphql 側（P10-05）は、Build の `Prepare` でスキーマを Build してリゾルバの入力を `ExtEntry` の列にし（ルートフィールドとフィールドリゾルバ。添字を実行計画が持つ）、`Check` で §8.2.6 の表のエラーを報告し、リクエストで `NewExtSession` → 各リゾルバで `Solve` → `Finish` を呼ぶ。入力に DI も header / cookie も注入も `Dependencies` も無いリゾルバは、`Solve` を呼ばずに引数だけを束縛する（速い経路。判定は `params.DependantOf(In)` で Build 時に済ませる）。

#### 8.5.3 Build と lifespan

- App の `Build()` が、Mount したルートの ExtInputs を通じて `Schema.Build`（型と SDL の検査）と全リゾルバの DI の検査を行い、まとめて `*BuildError` で返す。エラーの例: `graphql field Item.reviews (POST /graphql): no provider for type *graphql.Loader[graphql.ID,[]*main.Review]`、`graphql field Query.me (POST /graphql): *fastapi.Request is not available in GraphQL; use fastapi.HTTPConnection`。
- 同じ ExtInputs を GET・POST・WebSocket の 3 ルートに付けるので、問題はルートごとに出うる。同じ型・同じ問題は REST の規則（1 件にまとめ、ルートを最大 5 件示す）で 1 件にする。
- lifespan 依存は REST と同じく `Startup` で 1 回起動し、全 operation で共有する。

#### 8.5.4 セッションの生存期間・スコープ・cleanup

| トランスポート | セッション | cleanup の実行 |
|---|---|---|
| HTTP の 1 結果（POST / GET の JSON） | 1 operation（バッチは operation ごと） | `own = false`。function スコープは応答を書く前、request スコープは書いた後の追跡付き goroutine（REST とまったく同じ。`api.md` §5.2.3）。function スコープの cleanup が返したエラーは REST と同じく例外層が応答にする（500 など。GraphQL の形ではない。§8.9） |
| graphql-transport-ws の 1 operation | `subscribe` から `complete` / `error` / 切断まで | `own = true`。operation の結果を作り終えたら function スコープ（エラーなら `next` の代わりに `error` メッセージ）、`complete` を送った後に request スコープ |
| graphql-sse の 1 operation | ストリームの全体 | `own = true`。最後のイベントの後、`complete` を送る前に function、送った後に request |
| subscription（どちらでも） | 購読の全体 | 上の WebSocket / SSE の行と同じ（購読の終了時） |

- 依存は、それを必要としたものより後に cleanup される（cleanup は解決を終えた順の逆に走る。複数の `Solve` が並行に走っても、依存はそれを使うものより先に解決を終えるので、この保証は変わらない）。
- プロバイダの ctx は operation の ctx（`ResolveInfo` を載せない）。`own = true` の cleanup の ctx は `context.WithoutCancel`（REST と同じ。接続が切れても最後まで走る）。
- 並列のリゾルバが共有する依存の cleanup の順序は「解決を終えた順の逆」で、並列のときは実行ごとに変わりうる（`MaxParallelism(1)` なら決定的）。REST の並列解決（辺の順に揃える）と違う点として §8.9 に記録する。

#### 8.5.5 検証エラーの写像（BAD_USER_INPUT）

- 1 つのリゾルバの `Solve` が返した検証エラー（サブ依存のエラーが先、次に header / cookie、最後に引数。REST の 422 と同じく最も深い依存から）を、その**フィールドの位置の 1 つのエラー**にする（§8.4.8 の表）。リゾルバは呼ばない。フィールドは null（Non-Null なら伝播）。
- `extensions.detail` は REST の 422 の `detail` と同じエンコーダで書く（`type`、`loc`、`msg`、`input`、`ctx` の鍵と順序、`input` の書き方が REST とバイト単位で同じになる）。loc の先頭は `"args"`（引数）、`"header"`、`"cookie"`、`"path"`（プロバイダのパスパラメータ）。
- 例（`item(itemId: 0)`）:

```json
{"errors":[{"message":"args.itemId: Input should be greater than or equal to 1","locations":[{"line":1,"column":3}],"path":["item"],"extensions":{"code":"BAD_USER_INPUT","detail":[{"type":"greater_than_equal","loc":["args","itemId"],"msg":"Input should be greater than or equal to 1","input":0,"ctx":{"ge":1}}]}}],"data":{"item":null}}
```

#### 8.5.6 プロバイダのエラーと HTTPException

- プロバイダ（セキュリティスキームを含む）が返した `error` はそのフィールドだけを失敗させる（REST ではリクエスト全体を止めるが、GraphQL では位置ごと）。同じ依存を使う他のフィールドは、キャッシュのセルが覚えたエラーで同じく失敗する（再実行しない。REST の並列解決と同じ規則）。
- セキュリティスキームの 401（`Not authenticated`、`WWW-Authenticate`）は `UNAUTHENTICATED` のフィールドのエラーになり、HTTP のステータスは 200 のまま（GraphQL の慣例）。HTTP の 401 にしたいときは `RouteOptions(fastapi.Dependencies(...))` でトランスポートの段に依存を置く（その場合の応答は REST の形）。

### 8.6 トランスポート

#### 8.6.1 ルートの構成

`Mount(r, path, s, opts...)` は次を `r` に登録する（登録順もこのとおり。OpenAPI の path item のメソッド順が GET → POST になる）。

| ルート | 登録 | OpenAPI |
|---|---|---|
| `GET path` | `fastapi.Get(r, path, h, fastapi.Name("handle_http_get"), fastapi.ResponseDescription("The GraphiQL integrated development environment."), fastapi.Responses({"404": {Description: "Not found if GraphiQL or query via GET are not enabled."}}), WithExtInputs(x), RouteOptions...)`。`Out` は `any`、`In` は注入した `*fastapi.Request` だけ | Strawberry の `GraphQLRouter` と同じ（operationId `handle_http_get_graphql_get`、summary `Handle Http Get`） |
| `POST path` | `fastapi.Post(r, path, h, fastapi.Name("handle_http_post"), WithExtInputs(x), RouteOptions...)`。同上 | 同じ（`handle_http_post_graphql_post`、`Successful Response`、`application/json` の schema `{}`） |
| `WebSocket path` | `fastapi.WebSocketRoute(r, path, h, fastapi.Name("handle_websocket"), WithExtInputs(x))`（`WebSocketTransport(true)` のとき） | 出ない |
| `GET path/schema.graphql` | `SDLEndpoint(true)` のとき。`fastapi.IncludeInSchema(false)`、名前 `graphql_sdl`、`text/plain; charset=utf-8` | 出ない |

- GET のルートは `AllowGET(false)`・`GraphiQL(false)` でも常に登録する（OpenAPI を Strawberry と同じに保つため）。GraphiQL を返さない GET は、`AllowGET(false)` なら 404（`fastapi.NewHTTPException(404, nil)`。OpenAPI の 404 の説明「GraphiQL か GET のクエリが無効なら Not found」のとおり）、`AllowGET(true)` で `query` が無ければ 400（`Missing query`）。
- `RouteOptions` は GET・POST にだけ渡す（WebSocket ルートは `Name` と `Dependencies` 以外を panic にするので。WebSocket の認証は `OnConnect` か、payload を読むプロバイダで行う）。
- `NewRouter(s, opts...)` は `fastapi.NewRouter()` に `Mount(router, "", s, opts...)` したもの。`app.IncludeRouter(graphql.NewRouter(s), fastapi.Prefix("/graphql"))` で Strawberry の例（`app.include_router(graphql_app, prefix="/graphql")`）と同じになる。

#### 8.6.2 POST と GET（GraphQL over HTTP）

**版の扱い（G-5）**: GraphQL over HTTP は未批准で、現行の作業草案は 2024 年版から大きく変わった（検証エラーを 422、`data` とエラーがあるときを新しいステータス 294 にする）。294 は IANA に登録されておらず、中継やクライアントの扱いが定まっていないので、**2024 年版（graphql-http の audit が検査する版）の規則を既定にする**。作業草案の規則は、批准されたら `HTTPStatusPolicy` のようなオプションで足す（followup）。

**リクエストの読み方**

| 項目 | 規則 |
|---|---|
| POST の Content-Type | `application/json`（charset は utf-8 以外なら 415）。`multipart/form-data` は upload（§8.6.3）。それ以外・無しは 415（`Unsupported media type`） |
| POST の本文 | JSON object（`jsonx.ParseOrdered`。上限はルートの `MaxBodySize`）。`query` は必須の文字列、`operationName` は文字列か null、`variables` は object か null、`extensions` は object か null。未知の鍵は無視。バッチ（配列）は `Batching` が有効なときだけ |
| GET | クエリ文字列の `query`、`operationName`、`variables`（JSON 文字列）、`extensions`（JSON 文字列）。空文字列は「無い」 |
| 不正 | 本文が JSON でない、object でない、`query` が無い・文字列でない、`variables` が object でない、などは 400 と `{"errors":[{"message":"..."}]}`（`application/json`）。文言は graphql-http に合わせる（`Missing query`、`Invalid query`、`Invalid operationName`、`Invalid variables`、`Invalid extensions`、`JSON body must be an object`） |

**応答のメディアタイプ（Accept）**

- `application/graphql-response+json` を受け付けるなら（q を考慮して `application/json` 以上）それで返す。`application/json`・`*/*`・`application/*`・Accept が無いときは `application/json`（レガシーのクライアントと、Accept を送らない curl・TestClient を受けるため）。`text/event-stream` だけを受け付けるなら graphql-sse（§8.6.6）。どれも受け付けなければ 406。GET で `text/html` を受け付け、`query` が無く、GraphiQL が有効なら GraphiQL の HTML（§8.6.7）。

**ステータス**

| 状況 | `application/graphql-response+json` | `application/json` |
|---|---|---|
| 本文・パラメータの不正（上の表） | 400（本文は `application/json`） | 400 |
| Content-Type の非対応 | 415 | 415 |
| Accept の非対応 | 406 | 406 |
| GET での mutation | 405 + `Allow: POST`（`Can only perform a mutation operation from a POST request.`） | 405 |
| GET の無効（`AllowGET(false)`）で GraphiQL を返さない GET | 404（`{"detail":"Not Found"}`。例外層の既定の形） | 404 |
| subscription を streaming でないトランスポートで | 400（`Subscriptions are only supported over WebSocket (graphql-transport-ws) and SSE (graphql-sse).`） | 200 |
| parse・validate・operation の選択・変数・制限・APQ の request error | 400 | 200 |
| 実行した（`data` がある。null でも） | 200 | 200 |
| 実行前のサーバの失敗（ハンドラの panic など） | REST と同じ ServerError 層の 500 | 500 |

- 応答の本文は compact な JSON（HTML をエスケープしない）、`Content-Type` は `application/graphql-response+json; charset=utf-8` か `application/json`（REST と同じく charset を付けない）。
- FastAPI の tutorial001（`POST /graphql` に `{"query": "{ user { name, age } }"}`）は 200・`{"data": {"user": {"name": "Patrick", "age": 100}}}` になる（`application/json`）。

#### 8.6.3 multipart upload

- graphql-multipart-request-spec: `multipart/form-data` の `operations`（JSON。1 operation かバッチ）、`map`（JSON。ファイルの part 名 → `"variables.file"` のようなパスの配列）、ファイルの part。`Request.FormData()`（ルートのフォームの上限が効く）で読み、`map` のパスの位置（null でなければ 400）に `*fastapi.UploadFile` を入れてから通常どおり実行する。ファイルはリクエストの終了時に閉じる（REST と同じ）。
- スキーマが `Upload` を使わなければ multipart は 415。
- **CSRF の防止**（`UploadCSRFPrevention`、既定 true）: multipart はブラウザの「単純リクエスト」で preflight 無しに送れるので、`GraphQL-Require-Preflight`・`Apollo-Require-Preflight`・`X-Apollo-Operation-Name` のどれかの空でないヘッダを要求する（無ければ 400 `Missing a header that triggers a CORS preflight request ...`）。POST の `application/json` は preflight が必要なので対象外。
- 不正な `operations` / `map`（JSON でない、パスが無い・不正、map にあるファイルの part が無い）は 400。

#### 8.6.4 バッチと APQ（任意）

- **バッチ**（`Batching(max)`）: POST の本文が配列なら、各要素を独立の operation（DI のセッションも別）として実行し、結果を同じ順の配列で返す。実行は並列（`MaxParallelism` は operation ごと）。応答は常に `application/json`・200（要素の不正は要素の結果の errors）。要素数が `max` を超えたら 400。GET と multipart のバッチは multipart の `operations` 配列だけ。
- **APQ**（Apollo の Automatic Persisted Queries。`APQ(cache)`）: `extensions.persistedQuery = {"version": 1, "sha256Hash": "<hex>"}`。`query` があれば SHA-256 を検査して（不一致は request error `provided sha does not match query`）保存、無ければ cache から引き、無ければ request error `PersistedQueryNotFound`（`PERSISTED_QUERY_NOT_FOUND`）。APQ が無効なのに `persistedQuery` だけが来たら `PersistedQueryNotSupported`。GET でも使える（GET のキャッシュが目的）。
- `NewAPQMemoryCache(n)` は上限付きの LRU（mutex）。分散したいときは利用者が `APQCache` を実装する。

#### 8.6.5 graphql-transport-ws（P9 との関係）

- WebSocket ルート（P9-05）で受け、P9-04 の `*fastapi.WebSocket` の API で読み書きする。ハンドシェイクのクエリ・ヘッダ・Cookie は `HTTPConnection` として DI に見える。uvicorn の WebSocket の設定（ping、サイズ上限、deflate、shutdown の 1012）はそのまま効く。
- サブプロトコル: クライアントが `graphql-transport-ws` を提示すれば `AcceptSubprotocol("graphql-transport-ws")` で accept する。提示しなければ accept してから 4406 `Subprotocol not acceptable` で閉じる（graphql-ws のサーバと同じ）。
- 接続の goroutine: ハンドラの goroutine が受信ループ、送信は**専用の 1 goroutine**（`WebSocket` の送信を直列化する。operation は容量 16 の channel に積み、ctx 付きで待つ）。operation ごとに goroutine を 1 つ（subscription なら producer も 1 つ）。全部ハンドラが所有し、ハンドラは戻る前に全 operation を取り消して終了を待つ。

| 受信 | 処理 |
|---|---|
| `connection_init`（`ConnectionInitTimeout` 以内） | `OnConnect`（あれば）を呼び、`connection_ack`（`ack` を payload に）。`OnConnect` のエラーは 4403 `Forbidden`。payload は operation の ctx に載せる（`InitPayloadFromContext`） |
| 時間内に `connection_init` が来ない | 4408 `Connection initialisation timeout` |
| 2 回目の `connection_init` | 4429 `Too many initialisation requests` |
| ack 前の `subscribe` | 4401 `Unauthorized` |
| `subscribe`（id が使用中） | 4409 `Subscriber for <id> already exists` |
| `subscribe` | operation を開始。query / mutation は `next` 1 回 + `complete`、subscription はイベントごとに `next`、終われば `complete`。request error は `error`（errors の配列）で、以後送らない |
| `complete` | その operation を取り消す（以後その id の結果を送らない） |
| `ping` | `pong`（payload はそのまま返さず空） |
| `pong` | 無視 |
| 不正な JSON・未知の type・必須の鍵の欠落 | 4400 `<理由>`（理由は 123 バイト以内） |
| 終了済み・未知の id の `complete` | 無視（プロトコルの規則） |

- mutation も WebSocket で受ける（プロトコルが許す）。operation は並行に走る（id ごと）。
- サーバの shutdown では P9 の規則（1012）で閉じ、走っている operation を取り消して request スコープの cleanup まで待つ。

#### 8.6.6 graphql-sse（P5-06 との関係）

- distinct connections mode だけ。POST（JSON の本文）または GET（クエリ文字列）で、Accept が `text/event-stream` を受け付ける（かつ `application/json` 系より優先する）とき。GET は EventSource のために subscription も許す（mutation は 405 のまま）。
- 応答は 200 `text/event-stream; charset=utf-8`、`Cache-Control: no-cache`、`X-Accel-Buffering: no`（P5-06 と同じ）。イベントは `event: next` + `data: <ExecutionResult の JSON>`、最後に `event: complete` + `data: `（空の data。EventSource のリスナを発火させるため）。書式は `fastapi.FormatSSEEvent`、15 秒イベントが無ければ `fastapi.SSEKeepAliveComment` を送る（P5-06 と同じ間隔）。
- request error（検証など）は 400 にせず、`next`（errors のみ）を 1 つ送って `complete`（プロトコルの規則。400 だと EventSource が接続を諦めるため）。HTTP の段の不正（§8.6.2 の 400 / 415 / 406）はストリームを始める前なので通常の応答。
- 実装は `fastapi.StreamingResponse`（producer goroutine と容量 1 の channel。切断で ctx を取り消して待つ）を返す。single connection mode（`PUT` の予約、`X-GraphQL-Event-Stream-Token`）は扱わない（`PUT` はルータの 405）。

#### 8.6.7 GraphiQL

- GET で `query` が無く、Accept が `text/html` を受け付け、`GraphiQL(true)` のときに HTML を返す。ページはテンプレートを自前で書き（Strawberry のテンプレートを写さない。ライセンス）、GraphiQL・React などを CDN（jsdelivr）から読み込む。版は P10-07 で動作を確かめて固定し（メジャーだけでなく完全な版を固定し、SRI の `integrity` を付ける）、`GraphiQLAssets` で差し替えられるようにする。
- fetcher は同じパスの HTTP、購読は同じパスの `ws(s)://`（`WebSocketTransport(false)` なら SSE）を使うよう設定する。`root_path`（`Request.BaseURL()`）の下でも動く URL を組む。
- introspection を無効にしたら GraphiQL も既定で無効にする（明示の `GraphiQL(true)` は尊重する）。

#### 8.6.8 本番での設定

推奨（godoc と公開ドキュメントに書く）: `graphql.Introspection(false)`（GraphiQL と SDL のエンドポイントも連動して無効）、`graphql.SafeLimits()`、`fastapi.SafeLimits()`（本文の上限）、`MaskErrors` は既定のまま。既定を本番向けにしないのは、Strawberry・graphql-js と同じ挙動を既定にし、`fastapi.SafeLimits()`（D-073）と同じ opt-in の形に揃えるためである。

#### 8.6.9 SDL のエクスポート

- `(*Schema).SDL()`（プログラムから）、`SDLEndpoint(true)`（`GET <path>/schema.graphql`）。
- CLI（P12-02 の `fastapi-go sdl`）: アプリを隠しフラグで起動し、`graphql_sdl` という名前のルートにプロセス内でリクエストを送る方式を推奨する（エクスポートのモードでは introspection の設定にかかわらず SDL のルートを有効にする仕組みが要る）。詳細は P12-02 で決める（§8.10.3）。

#### 8.6.10 telemetry のフック（P10-10）

otel に依存しないインタフェースを `graphql` に置き、`telemetry/` が実装する（コアと同じ方針。`api.md` §2.6）。

```go
type Tracer interface {
	StartOperation(ctx context.Context, op OperationInfo) (context.Context, func(errs int))
	StartField(ctx context.Context, f *ResolveInfo) (context.Context, func(err error)) // リゾルバのあるフィールドだけ
}
type OperationInfo struct{ Name, Type, DocumentHash string; Transport string }
```

parse / validate の時間は `StartOperation` の span の属性にする。フィールドの span はリゾルバのあるフィールドだけ（struct のフィールドを読むだけのものは作らない）。属性名はスキーマ座標（`Query.item`。仕様 2.14 の Schema Coordinates）を使う。詳細は P10-10 と P12-01 で詰める。

### 8.7 パッケージ構成と層

```
graphql/                       公開 API（利用者が import する）。gqlparser の型を出さない
  doc.go                       パッケージ doc（Strawberry との対応表）
  schema.go                    Schema、NewSchema、SchemaOption、Build、SDL            P10-02
  types.go                     Object、Input、Enum、Scalar、Union、Interface、Member、ID、TypeOption、AbstractOption、TypeName  P10-02
  register.go                  Query、Mutation、Subscription、Field、Method、MethodArgs  P10-03
  options.go                   FieldOption、Description、Deprecated、Cost、ListSizeArg、Dependencies  P10-02 / P10-03
  errors.go                    Error、ErrorPresenter、既定の写像                       P10-04 / P10-05
  context.go                   ResolveInfo、InfoFromContext、InitPayloadFromContext   P10-04 / P10-09
  di.go                        core の橋の利用（ExtEntry の組み立て、Check、Solve、Finish）  P10-05
  loader.go                    Loader、NewLoader、LoaderOption                        P10-06
  mount.go                     Mount、NewRouter、MountOption                          P10-08
  limits.go                    MaxDepth、MaxComplexity、MaxTokens、SafeLimits ほか      P10-08
  apq.go                       APQCache、NewAPQMemoryCache                            P10-08
  graphiql.go                  GraphiQL の HTML テンプレート                          P10-07
  tracer.go                    Tracer、OperationInfo                                  P10-10
graphql/internal/model/        GraphQL の型モデル（順序付き）、Go 型からの構築、名前、SDL の出力、gqlparser へのロード  P10-02
graphql/internal/exec/         実行器: 文書の計画とキャッシュ、CollectFields、型変換、実行、完成、null 伝播、エラー、スケジューラ、introspection、制限  P10-04 / P10-07 / P10-08
graphql/internal/transport/    HTTP（パラメータ、Accept、ステータス、multipart、バッチ、APQ）、ws（graphql-transport-ws）、sse  P10-08 / P10-09
```

- 依存の向き: `graphql` → `graphql/internal/{transport → exec → model}`、`fastapi`（ルート）、`core`（橋だけ）、`core/di`、`internal/{params, depgraph, reflectx, jsonx, srverr}`、`schema`。`graphql/internal/exec` は core を import せず、DI は小さな interface（`exec.Inputs`: `Solve(ctx, i, bindArgs)`）で受ける（core 無しで実行器を単体テストできるようにする）。`model` と `exec` だけが gqlparser を import する。
- depguard: `.golangci.yml` の `graphql` 規則は既に `$gostd`・本モジュール・`github.com/vektah/gqlparser/v2` を許している（変更不要）。`facade-only` の対象外なので `core` を import できる（layout.md §3.4。ただし橋の識別子だけを使う）。
- godoc の例は `graphql` の外部テスト（`package graphql_test`）に置き、ルート `fastapi` と `graphql` だけを import する。
- テストの golden は `graphql/testdata/`（SDL、introspection、実行の結果）、`-update` で更新する。パーサ（HTTP のパラメータ、multipart の `map`、WebSocket のメッセージ）に fuzz を置く。タイマー（Loader の時間窓、`ConnectionInitTimeout`、SSE の keep-alive）は `testing/synctest`。

### 8.8 ADR-1: パースと検証に gqlparser を採用し、実行器は自前で書く

- **状況**: GraphQL の構文解析と検証（仕様 5 章の約 27 の規則。特に OverlappingFieldsCanBeMerged は難しく、性能の落とし穴も多い）を自前で書くと大きく、誤りの危険も高い。一方、実行は本プロジェクトの価値の中心（並列実行、REST と同じ DI・検証、決定的なエラー、DataLoader のスケジューラ）で、既存の実行器はこれに合わない。依存ポリシー（CLAUDE.md §12）は `graphql/` に限って `github.com/vektah/gqlparser/v2` を許している。
- **決定**: パーサ（`parser`。トークン上限付きの `ParseQueryWithTokenLimit`）、AST（`ast`）、スキーマのロードと検証（`gqlparser.LoadSchema`。prelude を前に足す）、クエリの検証（`validator.ValidateWithRules` と `rules`）、エラー型（`gqlerror`。内部でだけ使い、外には自前の形で出す）に gqlparser を使う。変数・引数の型変換、実行器、introspection、SDL の出力は自前で書く。
- **検討した案**:

| 案 | 評価 |
|---|---|
| **gqlparser + 自前の実行器**（採用） | gqlgen が使う実績のある実装で、graphql-js の検証のテストを取り込んでいる。標準ライブラリ以外の実行時の依存は `github.com/agnivade/levenshtein`（"Did you mean" の候補。MIT）だけ。実行器を持たないので、本プロジェクトの実行モデルを自由に作れる |
| gqlgen | スキーマファーストのコード生成。コードファースト・REST と同じ型という方針に合わない。依存も大きい |
| graphql-go/graphql | graphql-js の移植で実行器を含むが、型を実行時のオブジェクトで組み立てる API・実行のモデル（並列・DI・エラーの順序）が合わず、実行器を使わないなら利点が無い |
| graph-gophers/graphql-go | スキーマファースト。リゾルバのメソッドを反射で対応づける。コードファーストに合わない |
| すべて自前 | 依存は無くなるが、検証の規則とその互換テストの工数が大きい。gqlparser を置き換える必要が出たときの選択肢として残す |

- **帰結**:
  - `go.mod` に `github.com/vektah/gqlparser/v2` を足す（P10-02）。版は**足す時点で公開から 14 日以上経った最新**（2026-12-24 の時点では v2.5.64）。`github.com/agnivade/levenshtein` が indirect で入る（depguard は直接の import だけを見るので問題ない）。テスト用の依存（testify、yaml）は gqlparser のテストだけが使い、本モジュールのビルドには入らない。
  - gqlparser の型は公開 API に出さない（置き換え可能にするため）。`graphql/internal/model` と `graphql/internal/exec` だけが import する。
  - gqlparser のグローバルな規則表は使わない（§8.4.3）。gqlparser の `VariableValues` と `ast.Value.Value` / `ArgumentMap` は使わない（§8.4.4。panic する箇所があり、文言と値の領域が合わない）。
  - gqlparser の prelude にある `@defer` は検証を通るので、実行器は無視する（§8.1）。
  - 更新の方針: 依存ポリシーどおり公開から 14 日以上経った版に限り、更新は決定ログに記録する。検証の文言の変化は golden で検出する。
  - `NOTICE` に、依存ライブラリ（gqlparser、levenshtein。いずれも MIT）と、挙動を参照した仕様・実装（graphql-js、graphql-ws、graphql-sse、graphql-multipart-request-spec。いずれも MIT）を足す（P10-02 / P10-09）。

### 8.9 互換性（`docs/compat.md` の候補）

FastAPI 自体は GraphQL を持たないので、互換の対象は `how-to/graphql.md` の Strawberry の例だけである。

- **再現する**: tutorial001 の `POST /graphql` の応答（200 と `data`）と、`/openapi.json` の `/graphql` の GET・POST（operationId、summary、description、404 の応答）。`compat/` の golden で検証する（P10-08）。
- **意図的な違い**（記録する）:
  1. Strawberry は依存性注入を持たない（`info.context` で request を読む）。本プロジェクトは REST と同じ DI と制約タグを使う。
  2. 応答の鍵の順は `errors` → `data`（graphql-js v16 と同じ。Strawberry / graphql-core は `data` → `errors`）。
  3. GraphQL over HTTP は 2024 年版の規則（現行の作業草案の 422 / 294 は使わない。G-5）。
  4. 変数の型変換の失敗の文言で、値の表示は graphql-js の `inspect` ではなく compact な JSON。
  5. カスタムスカラー（`DateTime` など）の書式の誤りは、変数でも request error ではなくフィールドの `BAD_USER_INPUT`（pydantic の `detail` を載せるため。仕様は request error を求める）。
  6. `@defer` は無視して通常どおり実行する（introspection の `directives` にも載せない）。
  7. `errors` は結果の位置の前順（graphql-js は発生順）。
  8. 未知のエラーは既定でマスクする（Strawberry・graphql-js は `str(e)` を出す）。
  9. HTTP の 1 結果の operation で function スコープの cleanup が失敗すると、REST と同じく例外層の応答（500 など）になり、GraphQL の形にならない。
  10. 並列のリゾルバが共有する依存の cleanup の順序は解決の順の逆で、実行ごとに変わりうる。
  11. 出力で nil のスライスは `[]`（`[T!]!`）。

### 8.10 タスク分割

#### 8.10.1 各タスクが読む節

| タスク | 読む節 |
|---|---|
| P10-02 スキーマビルダ | §8.2.2・§8.2.5・§8.2.7、§8.3 全部、§8.7、§8.8 |
| P10-03 リゾルバの登録 | §8.2.3・§8.2.4・§8.2.6・§8.2.7、§8.3.10 |
| P10-04 実行器 | §8.4（§8.4.10 はスケジューラの `running` の会計まで）、§8.2.8・§8.2.10 |
| P10-11（新規）core の橋 | §8.5.1〜§8.5.4、`api.md` §5.2.1〜§5.2.6、layout.md §2.4 |
| P10-05 DI と検証の統合 | §8.5 全部、§8.2.6、§8.4.4、§8.4.8 |
| P10-06 DataLoader | §8.2.9、§8.4.5、§8.4.10 |
| P10-07 introspection・GraphiQL・SDL | §8.4.12、§8.6.7、§8.6.9 |
| P10-08 HTTP トランスポート | §8.2.11、§8.4.1〜§8.4.3、§8.4.11、§8.6.1〜§8.6.4、§8.6.8、§8.9 |
| P10-09 Subscriptions | §8.4.9、§8.5.4、§8.6.5、§8.6.6 |
| P10-10 telemetry・サンプル・ベンチ | §8.6.10、§8.4.5、§8.9 |

#### 8.10.2 不整合・不足と修正案（`docs/plan/tasks-P10.md`）

1. **core の橋のタスクが無い**。P10-05 は graphql 側だけでは実現できず、core・`internal/depgraph`・`internal/params`・`tools/facadegen` の変更（§8.5.2 の表）が要る。DI の並行性の基盤なのでリスク区分 R2。新しいタスク **P10-11**（agent: `impl`、deps: P10-01、P3-09、P9-05。R2 のレビュー）を足し、P10-05 の deps に P10-11 を足す。P10-11 は P10-02〜P10-04 と並行に進められる（core だけ）。
2. **P10-08 の deps に P10-05 が無い**。Mount はルートに ExtInputs を付けて DI 付きのリゾルバを実行するので、P10-05 の後にする（P10-08 の deps: P10-04 → P10-05）。
3. **P10-07 の deps に P10-08 が無い**。GraphiQL と SDL のエンドポイントは Mount のルートで配信するので P10-08 に依存させる（introspection の実行は P10-04 だけで書けるので、introspection を P10-04 に含め、P10-07 を GraphiQL・SDL・introspection の golden にしてもよい）。
4. **P10-06 は P10-04 のスケジューラに依存する**。`running` の会計（§8.4.10）は P10-04 で実行器に組み込み、P10-06 は Loader とバッチの発行を書く。P10-04 の内容に「Loader 用のスケジューラの会計（静止の通知）」を足す。
5. **P10-02 の前に依存の決定が要る**。依存の追加は事前に決定ログへ記録する規則（CLAUDE.md §12）なので、D-007 の更新（§8.11.2）を P10-02 の着手前に記録する。P10-02 の内容に「`go.mod` に gqlparser を足す（公開から 14 日以上経った最新版）」「`NOTICE` の追記」を足す。
6. **P10-02 の DoD**（SDL の golden）は自分で作る golden なので基準が弱い。「§8.3.9 の書式」と「graphql-core の `print_schema(build_schema(sdl))` で往復しても同じ（`compat/` の uv 環境、開発専用）」を DoD に足すと強くなる（任意）。
7. **P10-04 の DoD**（graphql-js の主要テスト相当）の範囲を明記する: graphql-js `src/execution/__tests__/` の executor・nonnull・lists・abstract・union-interface・directives・variables・mutations・resolve の各テストの挙動（コードではなく期待値）を移植し、request error とスカラーの文言は graphql-js の文言にする。
8. **FastAPI の互換 golden の置き場所が無い**。P10-08 の DoD に「`compat/` に `docs_src/graphql_/tutorial001.py` の golden（POST の応答、openapi.json）を作り一致させる」を足す（Strawberry の版は公開から 14 日以上経ったものに固定。開発専用）。対応する `examples/graphql` の最初の版は P10-08 で作り、P10-10 で育てる。
9. **P10-09 の DoD** に、graphql-ws のクライアント（Node）が無い環境でも検証できるよう、`internal/wsproto` のクライアントでプロトコルの表（§8.6.5）を 1 行ずつ確かめるテストを明記する。
10. **P12-02 の `sdl`** は、アプリの中の GraphQL のスキーマを見つける仕組みが未設計（§8.6.9）。P12-02 の内容に「`graphql_sdl` ルートへのプロセス内のリクエスト」を推奨案として足し、設計を P12-02 で確定する。
11. **文書の更新**: `api.md` §1.5（統一ハンドラの制約に G-1 の結果を反映。「`HTTPConnection` は GraphQL で使える」）と §2.6（graphql の方針 → 本書を参照）、`CLAUDE.md` §8 の要点（変更なしで足りるが、`graphql.Field[Item]` の例を残すなら §8.2.4 と整合している）、`architecture.md` §7 の 7（「DataLoader の batch window」→「静止での発行と時間窓」）、`docs/compat.md` §8.9 の 11 項目、`public-docs.md` 付録 A.4 の GQ-01〜GQ-09 の「graphql.md §8（…）」を本書の細目（§8.2〜§8.6）に直す。いずれもオーケストレータか docs のタスク。

#### 8.10.3 followup（本フェーズの外）

`@oneOf` 入力（`UnionN` の入力の写像）、`Base64` スカラー（`[]byte`）、enum の値の説明と deprecation、param model の引数への展開、ユーザー定義ディレクティブ、`@defer` / `@stream`、`NonNull` のフィールドオプション（`*T` を Non-Null にする）、GraphQL over HTTP の作業草案のステータス（422 / 294）のオプション、Mount しない単体の `http.Handler`、`*fastapi.Response` 相当（mutation が Cookie を設定する。Strawberry の `info.context["response"]`）、P12-02 の `sdl` の発見の仕組み。

### 8.11 決定事項

#### 8.11.1 ユーザー確認が必要な判断

| ID | 論点 | 推奨（本書の前提） | 代替案 |
|---|---|---|---|
| G-1 | GraphQL の入力 struct で使える注入型。`api.md` §1.5 は `HTTPConnection` も Build エラーとしていた | `HTTPConnection` と `SecurityScopes` は使える（セキュリティスキームの `Authenticate(ctx, conn)` と header / cookie の束縛が要るため。HTTP なら `*Request`、WebSocket なら `*WebSocket` が入る）。`*Request`・`*WebSocket`・`*Response`・`*BackgroundTasks` は Build エラー | (a) §1.5 のとおり全部禁止（セキュリティスキームを GraphQL で使えない）、(b) `*Request` も許す（WebSocket で nil になる） |
| G-2 | フィールドリゾルバのメソッド | `graphql.Method(s, "owner", (*Item).Owner)` で明示的に登録する。自動検出はしない | 初期設計どおり `(ctx) (X, error)` のメソッドを自動で公開（副作用のあるメソッドがクエリのフィールドになりうる） |
| G-3 | 型の写像の既定（名前と list） | 名前は REST の名前を camelCase（`full_name` → `fullName`。`AutoCamelCase(false)` で無効）。`[]T` は `[T!]!` で nil は `[]` | 初期設計の読み方の 1 つ: json タグをそのまま使う（REST が snake_case なら GraphQL も snake_case）、`[]T` は nullable |
| G-4 | DI の橋を core に置くための規則の変更 | `core/export*.go` に限り `//fastapi:internal` の識別子を許す（`facadegen` の検査 3 を緩める。layout.md の「core には `//fastapi:internal` を置かない」を改める） | (a) 内部パッケージに関数の変数を置き、core の init で差し込む（公開識別子は増えないが、init 順に依存する可変なグローバル状態）、(b) ソルバを `internal/` に移す（大きなリファクタリング） |
| G-5 | GraphQL over HTTP のステータスの版 | 2024 年版（検証エラーは 400、`data` があれば 200、`application/json` では request error も 200） | 現行の作業草案（検証エラーは 422、`data` とエラーがあれば 294） |

#### 8.11.2 決定ログへの追記案

- **D-007 の更新文案**: 「GraphQL のパースとクエリ・スキーマの検証は `github.com/vektah/gqlparser/v2`（`graphql/` の中だけ。公開 API に型を出さない。版は追加時点で公開から 14 日以上経った最新。2026-12-24 の時点で v2.5.64。indirect に `github.com/agnivade/levenshtein`）に任せ、変数と引数の型変換・実行器・introspection・SDL の出力は自前で実装する（確定。P10-01。ADR は `docs/design/graphql.md` §8.8）」。理由: 検証の規則は実績のある実装を使い、並列実行・REST と同じ DI と検証・決定的なエラー・DataLoader のスケジューラは自前でなければ作れない。gqlparser のグローバルな規則表と `VariableValues` は使わない。
- **D-091（案）**: GraphQL の公開 API を `docs/design/graphql.md` §8.2 のとおりとする（`graphql.Query` / `Mutation` / `Subscription` / `Field` / `Method` / `MethodArgs`、型の登録、`Mount` が API ルートを登録する、`NewRouter`、オプション群）。G-1〜G-3 の結果を含む。
- **D-092（案）**: GraphQL の実行モデル: クエリは上限付きの並列（既定 64、リゾルバのコードの区間を数える）、mutation のルートは直列（Non-Null の失敗で打ち切り）、`errors` は結果の前順、未知のエラーはマスクして報告、DataLoader は静止での発行 + 時間窓 1 ms。既定の制限は無制限で `graphql.SafeLimits()` を opt-in にする。
- **D-093（案）**: DI の橋: core の `ExtInputs` / `ExtSession`（`core/export_ext.go`、`//fastapi:internal`）で REST のソルバ・Build の検査・lifespan・Override を共有する。operation をリクエストスコープとし、HTTP の 1 結果では cleanup を REST のリクエストに合流させ、WebSocket / SSE では operation の終わりに実行する。G-4 の結果を含む（layout.md の改訂）。
- **D-094（案）**: GraphQL のトランスポート: GraphQL over HTTP は 2024 年版の規則（G-5）、graphql-transport-ws、graphql-sse の distinct connections mode。multipart upload は CSRF 防止のヘッダを既定で要求する。Strawberry の `GraphQLRouter` と同じ OpenAPI を出す。
- **D-095（案）**: P10 のタスクに P10-11（core の橋、R2）を足し、P10-05・P10-07・P10-08 の deps を §8.10.2 のとおり直す。

---

## 付録 A. 初期設計（付録 B）からの変更点

| 初期設計 | 本書 | 理由 |
|---|---|---|
| フィールド名は `graphql` タグ → `json` タグ → lowerCamel | `graphql` タグ → REST の名前（json タグか snake_case）を camelCase（G-3） | REST のモデルが snake_case でも GraphQL の慣例（camelCase）になる。Strawberry の `auto_camel_case` と同じ |
| ポインタとスライスは nullable | ポインタは nullable、スライスは `[T!]!`（G-3） | REST の `[]T` は必須の規則（`api.md` §4.2）と、Strawberry の `list[T]` に合わせる |
| フィールドリゾルバはメソッド（自動）または `Field[Item]` | `Field[Src]`、`Method`、`MethodArgs` で明示的に登録（G-2） | 副作用のあるメソッドを誤って公開しない |
| `graphql.Mount` が POST/GET、GraphiQL、WebSocket、SSE | 同じ。加えて API ルートとして登録し、Strawberry と同じ OpenAPI を出す。`NewRouter` を足す | FastAPI の how-to（Strawberry の例）と同じ観測結果にする |
| `api.md` §1.5: HTTP 固有の注入型（`HTTPConnection` を含む）は Build エラー | `HTTPConnection` と `SecurityScopes` は使える（G-1） | セキュリティスキームと header / cookie の束縛を REST と同じに使うため |
| 組み込みスカラー: `graphql.ID`、DateTime、JSON、Upload | 同じ 4 つに、`Void`、`Date`、`Time`、`Duration`、`UUID`、`IPAddress`、`IPNetwork`、`URL` と、TextMarshaler 型のスカラーを足す | REST のモデルが使う型をそのまま GraphQL でも使えるようにする |

## 付録 B. 初期設計（元 CLAUDE.md §8。PH-09 で移した本文）

以下は PH-09 で `CLAUDE.md` から逐語で移した初期設計の本文である（見出しは本書の §8 と同じなので省いた）。本書の §8.0〜§8.11 が優先する。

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
