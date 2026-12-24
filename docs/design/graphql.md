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
type NameOption interface{ TypeOption; AbstractOption }   // sealed（TypeName が返す）
func TypeName(name string) NameOption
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
- `body:"item"` は引数 `item: ItemInput!`、`file:"doc"` は `doc: Upload`（nullable。Go の `*UploadFile` が non-null を表せないため。必須は実行時に強制され、欠落と明示の `null` は `BAD_USER_INPUT`。§8.3.3・§8.6.4a）になる。`embed` は意味を持たない（無視）。
- `context.Context` は第 1 引数で受ける。フィールドの情報は `graphql.InfoFromContext(ctx)`（§8.2.10）。

#### 8.2.7 フィールドのオプション

```go
type FieldOption interface{ /* sealed */ }
type DocOption interface{ FieldOption; TypeOption; AbstractOption; SchemaOption }   // Description が返す
func Description(s string) DocOption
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
func MaxOperationsPerConnection(n int) MountOption      // 既定 0 = 無制限（SafeLimits は 32）
func WebSocketAllowedOrigins(origins ...string) MountOption // 許す Origin（既定は同一 Origin だけ。§8.6.5 の P10-09 レビュー対応）
func WebSocketCheckOrigin(fn func(origin string, r *http.Request) bool) MountOption // Origin の検査を差し替える
func WebSocketMaxMessageSize(n int64) MountOption       // 受信メッセージの上限。既定はサーバの上限（SafeLimits は 1 MiB）
func WebSocketWriteTimeout(d time.Duration) MountOption // 1 メッセージの書き込みの期限。既定 30s、0 以下で無効
func UploadCSRFPrevention(enabled bool) MountOption     // 既定 true（§8.6.3）
func Batching(max int) MountOption                      // 既定 0 = 無効
func APQ(cache APQCache) MountOption                    // 既定 nil = 無効
func SDLEndpoint(enabled bool) MountOption              // GET <path>/schema.graphql。既定 false
func RouteOptions(opts ...fastapi.RouteOption) MountOption // GET・POST・SDL のルートに渡す（Tags、Dependencies、MaxBodySize ほか）。WebSocket のルートには効かない（§8.6.1）
// 実行
func Introspection(enabled bool) MountOption  // 既定 true
func MaxDepth(n int) MountOption              // 既定 0 = 無制限
func MaxComplexity(n int) MountOption         // 既定 0 = 無制限
func DefaultListSize(n int) MountOption       // 大きさが分からないリストの倍率（ListSizeArg が無い、省略されて既定値も無い）。既定 1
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
| `*fastapi.UploadFile` / `[]*fastapi.UploadFile` | `Upload` / `[Upload!]!` | `file` タグ付きの `*UploadFile` は REST と同じく**既定で必須**（D-049。SDL は `Upload` のままで、省略すると `missing` の BAD_USER_INPUT。`file:"doc,optional"` で任意）。スライスは値型なので `[Upload!]!` | — |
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
- Mount ごとに 1 つ（introspection の有無などで検証の規則が違うため）。上限は `DocumentCacheSize`（既定 1000 件）**と AST のメモリの概算（既定 64 MiB。ノード数からの見積もり。64 KiB の query の AST は本文よりずっと大きい）の両方**。超えたら古いものから捨てる（second chance 方式の LRU: 読み取りは読み取りロックだけで、エントリに「使った」印を付ける。印のある最古のものは 1 回見逃して先頭に戻す。全リクエストが 1 つの mutex に直列化しない）。query の長さが 64 KiB を超えるものは入れない。概算が上限全体を超える文書も入れない。
- **同じ query の並行コンパイルは 1 回にまとめる**（single flight。キャッシュに入らない長い query にも効く）。先頭の呼び出しがコンパイルし、同時に来た呼び出しはその結果を待って使う。コンパイルが panic したら flight は終わらせ、待っていた呼び出しは自分でコンパイルし直す。
- 文書と計画は不変で、全 goroutine が共有する（キャッシュされた検証の失敗 `errs` と、`MaxDepth` の失敗 `depthEr` も、そのまま全リクエストに返すので、誰も書き換えてはいけない）。
- **コンパイル時の解析は文書の大きさに線形**でなければならない。フラグメントを 2 回ずつ参照する鎖（`F_i { a: t {...F_{i+1}} b: t {...F_{i+1}} }` を 30 段、2 KB）は展開すると 2^30 個のフィールドになるので、深さ・複雑度・「リゾルバを含むか」の印はどれも、フラグメントごと（印は選択集合の AST ノードと型ごと）に 1 回だけ計算して使い回す。「リゾルバを含むか」の印のために部分木の CollectFields を再帰的に先読みしない（abstract 型が自分自身を返すフィールドを持つと k^depth になる）。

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
- **上限**（`MaxParallelism`、既定 64）: operation ごとのセマフォ（容量 n の channel、FIFO）で、**リゾルバのコードを実行している区間**（リゾルバ関数と DI の解決）だけを数える。子を待つ間、Loader の結果を待つ間はスロットを返す。上限は「同時に走るリゾルバのコードの数」であって goroutine の数ではない（goroutine の数は複雑度の制限で抑える）。`MaxParallelism(1)` は「リゾルバのコードを同時に 1 つだけ」走らせ、Loader を待つリゾルバだけが次に順番を譲る（バッチは効く）。**走る順番は応答の位置の順を保証しない**（スロットは FIFO だが、タスクの goroutine が待ち行列に入る順は起動の競争で決まる。位置順にするにはチケットが要り、バッチの窓と両立しにくい）。決定的なのは `data` と `errors` だけである。
- **所有と終了**: タスクの goroutine の所有者はそれを作った選択集合の実行で、選択集合の実行は**自分が作った全タスクの終了を待ってから**戻る（goroutine は operation より長生きしない）。待ちは `defer` で行う: 呼び出し元の goroutine で走らせたフィールドが panic しても、作った子は必ず join してから戻る。
- **goroutine の数**: リストの要素の型の選択集合がリゾルバを含むなら、要素ごとに goroutine を作る（Loader が全要素のキーを見てからバッチを発行できるように、チャンクにはしない）。100 万件のリストなら 100 万の goroutine になるので、リストの大きさは複雑度の制限（`MaxComplexity` + `ListSizeArg`）かリゾルバ自身で抑える（godoc に書く）。operation の実行関数が戻る時点で、Loader の発行用を含む全 goroutine が終わっている。
- **ctx**: タスクの ctx は operation の ctx（HTTP ならリクエストの ctx、WebSocket なら operation ごとに作って `complete`・切断で取り消す ctx）に `ResolveInfo` を載せたもの。兄弟のエラーでは取り消さない（GraphQL はエラーを位置ごとに扱い、他のフィールドは続ける。取り消すと結果とエラーが時刻に依存して決定的でなくなる）。operation の ctx が終われば、待っているタスク（セマフォ、Loader）は待つのをやめ、リゾルバは ctx を見て戻る。
- **panic**: リゾルバを含むフィールド（`async` のもの）は、**どの goroutine で走らせても**（タスクの goroutine でも呼び出し元でも）回収し、その位置のフィールドのエラー（§8.4.8。`*srverr.PanicError` で報告）にする。リゾルバ関数の呼び出しだけでなく、DI の `Solve`（プロバイダ）、引数の `Bind`（`Validate()` フック）、`Solve` が呼ぶ bind のコールバックも対象で、フィールドの位置が先頭でも末尾でも結果は同じ。リストの要素も同じ。`http.ErrAbortHandler` の panic だけは operation の goroutine に戻して再送出する（応答を中断する）。
- **並行安全の注意**（godoc と公開ドキュメントに書く）: 同じ operation のリゾルバと、そのプロバイダ（キャッシュで共有した値を含む）は並行に走りうる。REST の `ParallelDependencies` の注意（`api.md` §5.2.6）と同じで、共有する値は利用者が同期するか、`MaxParallelism(1)` にする。
- **観測される順序**: `data` と `errors` の内容と並び（§8.4.8）は並列でも逐次でも同じ。違うのはリゾルバ・プロバイダの副作用の開始順と、cleanup の順序（§8.5.4）だけで、**`MaxParallelism(1)` でもこの 2 つの順序は保証しない**。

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
  - **同じリゾルバの ctx から複数の goroutine（リゾルバ内の fan-out、`ParallelDependencies` のプロバイダ）が `Load` する**と、全員が同じ `*Task` を共有する。タスクは park した goroutine の数（`parked`）と、起こすと告知された数（`woken`）を持ち、**スロットの解放は最初の park（0 → 1）、取り直しは最後の `Reacquire`（1 → 0）だけ**が行う。`running` に数えるのは「park が無い、または park した全員が告知済み」の間だけで、数が変わるのはこの状態の遷移のときだけ（n 個の fan-out でも 1 つ。他のタスクの数を奪わない）。告知（`Task.WillWake`）は `Park` より先に来てもよく、どの順序でも同じ数になる。park 済みのタスクがさらに park して静止になる場合も、フックを走らせる。`Reacquire` の待ちの途中で別の goroutine が park したときは、取ったスロットをすぐ返す（park 中のタスクはスロットを持たない）。
  - 利用者が自分で作った goroutine から（リゾルバの ctx を使わずに）`Load` を呼ぶと数がずれるが、0 未満は 0 として扱う。**ずれてもバッチが小さくなるだけで、結果は正しい**（godoc に書く）。
  - 解決した（または破棄した）エントリは `batch` への参照を手放す。キャッシュされたエントリが、バッチ経由でリクエストの ctx とスケジューラを持ち続けないようにするため（App で 1 つ作った Loader でもリークしない）。
  - 共有 Loader では、別の operation が同じキーの送信中の読み込みを待つことがある。`fetch` は最初に積んだ operation の ctx で走るので、その operation が先に終わると待ち手は `context.Canceled` / `DeadlineExceeded` を受ける（そのキーは忘れられ、次の `Load` がやり直す）。godoc に書く。
  - キャッシュはバッチ全体の失敗（`fetch` の panic、長さの不一致、長さ 1 の単一エラー）もキーごとに覚える（graphql-js は失敗したバッチのキーをキャッシュから消すが、この Loader は ctx の終了だけを消す。必要なら `Clear`）。長さ 1 で要素が nil の `errs` は、キーの数にかかわらず「失敗なし」として受け入れる。godoc に書く。
- `LoaderMaxBatch(n)`: 保留中のキーが n に達したらその場で発行する。
- `LoaderWait(d)`（既定 1 ms）: 最初のキーを積んでから d 経っても静止しなければ発行する。スケジューラの無い ctx（GraphQL の外、REST のハンドラ）では時間窓と `MaxBatch` だけで動く。
- キャッシュ: Loader ごとにキー → 結果（成功もエラーも）を覚える。`LoaderCache(false)` で無効。`Prime` / `Clear` で操作する。同じキーの同時の `Load` は 1 つのバッチの 1 キーにまとめる。
- `fetch` の panic は回収し、そのバッチの全キーのエラーにして報告する。
- テストは `testing/synctest` で時間窓を検証する。N+1 の解消は「`users { posts { title } }` で `fetch` が 1 回、キーが全ユーザー」を数えて確かめる（P10-06 の DoD）。

#### 8.4.11 深さ・複雑度・トークン数

| 制限 | 計算 | 失敗の文言（request error、`GRAPHQL_VALIDATION_FAILED`） | `SafeLimits()` の値 |
|---|---|---|---|
| `MaxTokens(n)` | gqlparser の parser のトークン上限（`ParseQueryWithTokenLimit` 系） | gqlparser の文言（`exceeded token limit of N`。parse の失敗として `GRAPHQL_PARSE_FAILED`） | 15000 |
| `MaxDepth(n)` | フラグメントを展開した選択の入れ子の最大（ルートのフィールドが 1。フラグメントごとに 1 回だけ計算する）。`__schema` / `__type` の部分木は数えない（gqlparser の `MaxIntrospectionDepth` が別に抑える）。`__typename` は数えない | `Query depth D exceeds the maximum allowed depth of N.` | 12 |
| `MaxComplexity(n)` | 各フィールドの `Cost`（既定 1）+ 子の複雑度 × 倍率。倍率はリスト型のフィールドで `ListSizeArg` の引数の値（変数を適用後）。**省略されたとき（値のない変数を含む）は引数の既定値（整数のとき）、それも無ければ `DefaultListSize`**。リスト型以外は 1。フラグメントは展開（フラグメントごとに 1 回だけ計算する）、`@skip` / `@include` は変数を適用して評価。introspection の部分木は数えないが、**ルートの `__schema` / `__type` のフィールド 1 つにつき、スキーマの型の数（introspection の型を含む）の複雑度を足す**（alias で何百個も繰り返して、制限なしにスキーマ全体の走査をさせられないようにするため。graphql-js は何も数えず、`SafeLimits` の `MaxTokens` 15000 にも約 1000 個の alias が収まる。`MaxComplexity` が 0 のときは何も数えない。フラグメントの展開と `@skip` / `@include` は他のフィールドと同じ）。**加算と乗算は飽和する**（`int` の上限で止め、巻き戻って小さな値にならない。`ListSizeArg` に 2147483647 を 3 段重ねても制限を通らない） | `Query complexity C exceeds the maximum allowed complexity of N.` | 5000（`DefaultListSize` は 10） |
| `Batching(max)` | 1 リクエストの操作の数 | `Batch size B exceeds the maximum of N.`（HTTP 400。§8.6.4） | 有効にしたとき 10 |
| `MaxOperationsPerConnection(n)` | WebSocket の同時の operation 数 | 超えた `subscribe` に `error` メッセージ（`Too many operations`） | 32（P10-09 のレビューで 100 から変更。`SafeLimits` が実際に設定するようにした） |
| `WebSocketMaxMessageSize(n)` | WebSocket で 1 メッセージの受信の上限（超えたら 1009）。`connection_init` の前にも効く | 1009 で接続を閉じる | 1 MiB（既定はサーバの 16 MiB） |

`SafeLimits()` は opt-in で、`DefaultListSize(10)` も含む（既定の 1 だと、`ListSizeArg` の無いリストや省略した引数で複雑度を低く見積もれてしまう）。値は P10-08 / P10-10 の計測で見直してよい（変えたら本表と決定ログを直す）。

#### 8.4.12 introspection

- `__schema`、`__type(name:)`、`__typename` を実行器が解決する。データは自前の型モデル（順序付き）から作り、gqlparser の `ast.Schema`（map で順序が無い）は使わない。
- `__schema.types` の順序は SDL と同じ（§8.3.9 の 3）の後に、組み込みスカラーと introspection の型。`directives` は `include`、`skip`、`deprecated`、`specifiedBy`、`oneOf`（`defer` は載せない。§8.1）。`fields` / `args` / `inputFields` / `enumValues` の `includeDeprecated` は仕様どおり。`isOneOf` は入力 object で false、他の種類で null（P10-07 で graphql-core と一致を確認）。`specifiedByURL` は §8.3.2 のスカラーだけ。
- golden（P10-07 の DoD）: 本プロジェクトの SDL を graphql-core（Python。`compat/` の uv 環境、開発専用）の `build_schema` に読ませて `get_introspection_query()` を実行した結果と比べる。`types` と `directives` の 2 つのリストだけは名前でソートして比べ、他は順序も比べる。

**P10-07 の実装メモ（確定した細目）**

- 実装は `graphql/internal/exec/introspect.go`（データの構築とゲッター）、`introspect_texts.go`（生成物。説明文の表）。introspection の型（`__Schema`・`__Type`・`__TypeKind`・`__Field`・`__InputValue`・`__EnumValue`・`__Directive`・`__DirectiveLocation`）の形は、gqlparser のバリデータが検査に使う prelude から読む（実行器が答えられるフィールドと検証が通すフィールドが食い違わない）。各フィールドにはネイティブのゲッター（`fieldInfo.native`）を対応させる。ゲッターが無いフィールドがあれば `exec.New` が Build エラーにする。ゲッターは親を完成させる goroutine でそのまま走り、goroutine を起こさない（resolver ではないので `async` にしない）。
- データ（`iSchema` ほか）は初回の introspection で 1 度だけ作り（`sync.Once`）、以後は読むだけで全リクエストが共有する。`types` はモデルの順序、続いて**参照されている**組み込みスカラー（graphql-js と同じく、どの型・ディレクティブからも参照されない `Int` / `Float` / `ID` は載せない。`String` と `Boolean` は常に載る。ディレクティブの引数が使うため）、続いて introspection の型。
- `directives` は `include`、`skip`、`deprecated`、`specifiedBy`、`oneOf`。`isOneOf` は入力 object で false、他の種類で null（graphql-js と同じ。graphql-core 3.2.7 の出力と一致を確認）。
- **説明文**は graphql-core 3.2.7 の文言を使う（gqlparser の prelude は `Float` が `http://`、`subscriptionType` が `support` など古い・誤植のある文言）。表は `graphql/testdata/gen_introspection.py` が graphql-core から生成する。
- **意図した差（graphql-core 3.2.7 との）**: `__DirectiveLocation` に `DIRECTIVE_DEFINITION` がある（`@deprecated` の位置にも）。gqlparser の prelude が新しい仕様に従うため。golden の比較ではこの 1 点だけを両側から除く（`introspection_test.go` の `normalize`）。
- 複雑度と深さの計算は `__` で始まるフィールドを数えない（変更なし）。`Introspection(false)` の検証規則（`NoSchemaIntrospection`）も変更なし。
- golden: `graphql/testdata/gen_introspection.py`（`uv run --no-project --with graphql-core==3.2.7 python -I gen_introspection.py`）が、`shop.graphql`・`abstract.graphql`・`resolvers.graphql` から `introspection_<名前>.json`（graphql-core のすべてのオプションを有効にした標準の introspection クエリ `introspection_query.graphql` の結果）と、小さなクエリ集 `introspection_cases.json`（`__type(name:)`、`__typename`、`includeDeprecated` の変数、フラグメント、alias、`@skip` / `@include`、`isOneOf`）を作る。Go のテストは Python を走らせない。fuzz は `FuzzIntrospectionSubsets`（introspection のフィールドの任意の部分集合）。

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

実装（P10-05。`graphql/bridge.go`、`graphql/present.go`）:

- **足場**。`Mount` は P10-08 なので、`bridge`（非公開）が `newBridge(schema, bridgeConfig)` で `core.ExtInputs` を作り、`routeOption()`（`core.WithExtInputs`。Mount が GET / POST / WebSocket のルートに渡す）と `attach(app)`（`core.AttachExtInputs`。ルートを持たない App、gRPC と同じ）を提供する。operation は `begin(ctx, conn, own)`（`core.NewExtSession` を呼び、セッションを ctx に載せる）か、HTTP の 1 結果なら `execute(ctx, conn, req)`（`own = false`、`Finish(nil)` を defer する）で始める。`exec.Config.Inputs` は `bridge` 自身（`Solve` が ctx のセッションからリゾルバの添字を引く）。
- **`Prepare`** は `Schema.Build()` の結果と、**登録順の全リゾルバ**（`Schema.registered()`。ルートフィールド・`Field`・`Method`・`MethodArgs`。埋め込みで継承されるリゾルバは 1 つ）を返す。スキーマの Build エラーがあっても、入力の解析に成功したリゾルバのエントリは返すので、スキーマの誤りと DI の誤り（プロバイダ不足・循環・スコープ違反・ゼロ値の `fastapi.Dependency`）が 1 回の `*BuildError` に入る。入力の解析（§8.2.6）に失敗したリゾルバは、その誤りを core が重ねて報告しないようにエントリへ入れない。エンジン（`exec.Engine`）は Build が通ったときだけ作る。
- **`Check`** は、エントリのグラフの**プロバイダ**（ルートではない節点）に対し、`*Request`・`*WebSocket`・`*Response`・`*BackgroundTasks` の注入、`query` パラメータ、`body` / `form` / `file` パラメータをエラーにする（`path`・`header`・`cookie` は可）。エントリ自身の入力は登録時（`analyzeIn`）に検査済み。
- **エラーの写像**（`present`）。`WithErrorPresenter` → `*graphql.Error`（実行器の既定へ nil を返す）→ `fastapi.ValidationException`（`*RequestValidationError`、`*schema.ValidationError` を含む。`BAD_USER_INPUT` と `extensions.detail`）→ `*fastapi.HTTPException`（§8.4.8 の表。5xx は報告する）→ それ以外（`context.Canceled` / `DeadlineExceeded` 以外は報告）。`MaskErrors` の既定は operation の開始時に `conn.App().Debug()` を ctx へ載せて決める（Mount は App を知らない `Registrar` を受けるため、リクエスト時に分かる値を使う）。
- プロバイダに渡す ctx は、実行器が `Solve` に渡す ctx（operation の ctx に、スケジューラの印と `ResolveInfo` なしのフィールドの文脈が載ったもの）。`InfoFromContext` は nil になる（§8.2.10）。

#### 8.5.3 Build と lifespan

- App の `Build()` が、Mount したルートの ExtInputs を通じて `Schema.Build`（型と SDL の検査）と全リゾルバの DI の検査を行い、まとめて `*BuildError` で返す。エラーの例（`fastapi: ...` の本文の後に `required by:` が続く REST の形式。リゾルバの注入は登録時の検査なので `graphql field <型>.<名>: <入力型>.<フィールド>: ...`）: `fastapi: no provider for type *graphql.Loader[graphql.ID,[]*main.Review]: ...` / `required by: graphql field Item.reviews (POST /graphql) (struct.Reviews (depends ""))`、`graphql field Query.me: GetMeIn.R: *fastapi.Request is not available in GraphQL; use fastapi.HTTPConnection (...)`。プロバイダが `*Request` を持つときは `graphql field Query.me (POST /graphql): provider for *main.X (loadX): LoadXIn.R: *fastapi.Request is not available in GraphQL; ...`。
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
- 並列のリゾルバが共有する依存の cleanup の順序は「解決を終えた順の逆」で、並列のときは実行ごとに変わりうる（`MaxParallelism(1)` でもリゾルバの走る順は保証しないので、決定的とは言えない。決定的なのは `data` と `errors`）。REST の並列解決（辺の順に揃える）と違う点として §8.9 に記録する。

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
- `RouteOptions` は GET・POST（と SDL）にだけ渡す（WebSocket ルートは `Name` と `Dependencies` 以外を panic にするので）。**`RouteOptions(Dependencies(...))` で要求したログインは WebSocket のルートには効かない**（P10-09 のレビューで追記）: WebSocket の認証は `OnConnect`（payload・ヘッダ・Cookie を検査する）か、payload を読むプロバイダで行う。`Mount` と `RouteOptions` の godoc にも同じ警告を書く。購読を使わないなら `WebSocketTransport(false)`。
- WebSocket のルートの守りは別に 2 つある: ハンドシェイクの **Origin の検査**（§8.6.5。既定は同一 Origin だけ）と、接続・メッセージの上限（§8.6.8）。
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
- **1 つの part は 1 か所にだけ入れる**: `map` の値（パスの配列）が 2 つ以上なら 400（`Invalid map: the file part "0" is mapped to 2 places; map each part to one place`）。仕様は 1 つのファイルを複数の場所に入れてよいとするが、`*UploadFile` は読み取り位置を 1 つだけ持ち並行利用できない（`core/datastructures` の注記）のに対し、リストの resolver・query のフィールド・バッチの operation は並列に走るので、同じポインタを複数の場所に入れるとデータ競合になり、各 resolver にはストリームの一部しか見えない。場所ごとに内容を複製する案は、小さな `map` でアップロードのメモリを何倍にもできる（増幅）ので採らない。
- スキーマが `Upload` を使わなければ multipart は 415。
- **CSRF の防止**（`UploadCSRFPrevention`、既定 true）: multipart はブラウザの「単純リクエスト」で preflight 無しに送れるので、`GraphQL-Require-Preflight`・`Apollo-Require-Preflight`・`X-Apollo-Operation-Name` のどれかの空でないヘッダを要求する（無ければ 400 `Missing a header that triggers a CORS preflight request ...`）。POST の `application/json` は preflight が必要なので対象外。
- 不正な `operations` / `map`（JSON でない、パスが無い・不正、map にあるファイルの part が無い）は 400。

#### 8.6.4 バッチと APQ（任意）

- **バッチ**（`Batching(max)`）: POST の本文が配列なら、各要素を独立の operation（DI のセッションも別）として実行し、結果を同じ順の配列で返す。実行は並列（`MaxParallelism` は operation ごと）。応答は常に `application/json`・200（要素の不正は要素の結果の errors）。要素数が `max` を超えたら 400。GET と multipart のバッチは multipart の `operations` 配列だけ。
- **APQ**（Apollo の Automatic Persisted Queries。`APQ(cache)`）: `extensions.persistedQuery = {"version": 1, "sha256Hash": "<hex>"}`。`query` があれば SHA-256 を検査して（不一致は request error `provided sha does not match query`）保存、無ければ cache から引き、無ければ request error `PersistedQueryNotFound`（`PERSISTED_QUERY_NOT_FOUND`）。APQ が無効なのに `persistedQuery` だけが来たら `PersistedQueryNotSupported`。GET でも使える（GET のキャッシュが目的）。
- 保存するクエリ文字列は 64 KiB まで（実行器の文書キャッシュと同じ上限）。それより長いものはハッシュを検査して実行するが、登録しない（キャッシュは件数だけを数えるので、巨大な文字列で埋められないようにする。ハッシュだけの要求には `PersistedQueryNotFound` を返す）。
- `NewAPQMemoryCache(n)` は上限付きの LRU（mutex）。分散したいときは利用者が `APQCache` を実装する。

#### 8.6.4a P10-08 の実装メモ（確定した細目）

実装は `graphql/mount.go`（オプションと `Mount`）、`transport.go`（ハンドラ）、`transport_parse.go`（パースと Accept と multipart の map。純粋関数で fuzz 対象）、`apq.go`、`bridge_http.go`（HTTP の operation のセッションの開始と終了）。

- **処理の順**: GET は (1) `query` が無く、Accept が `text/html` で、GraphiQL のハンドラがあれば GraphiQL（P10-07 が `mount.graphiql` を設定する。それまでは常に次へ）、(2) `AllowGET(false)` なら 404、(3) Accept の交渉（406。ただし `query` が無く `text/html` を受け付けるブラウザには 406 ではなく 400 `Missing query`）、(4) クエリ文字列のパース（400）、(5) APQ の解決、(6) 実行（`AllowedOperations` は query だけ）。POST は (1) Accept（406）、(2) Content-Type（415。charset が utf-8 以外も 415）、(3) 本文（400）、(4) APQ、(5) 実行。
- **`application/graphql`**: 本文が query、`operationName` と `variables` と `extensions` はクエリ文字列から読む（express-graphql と同じ）。
- **メッセージ**: JSON が壊れていれば `Unparsable JSON body`、他は §8.6.2 の表のとおり。バッチは `The batch must not be empty`、`Too many operations in the batch (the maximum is N)`。multipart は `Missing multipart field 'operations'` / `'map'`、`Invalid operations: <理由>`、`Invalid map: <理由>`（`must be an object`、`the value of "K" must be an array of paths`、`P does not point to a null in operations`）、`Missing file part "K" of the map`。406 は `{"errors":[{"message":"Not acceptable: ..."}]}`。
- **GET のパラメータの重複**: `query`・`operationName`・`variables`・`extensions` のどれかが 2 回以上あれば 400（`Duplicate parameter <name>`）。Starlette の `QueryParams`（Strawberry が読む）は最後の値、`url.Values` は最初の値で、プロキシや WAF とサーバが同じリクエストを違う意味に読むのを避ける（`application/graphql` の POST のクエリ文字列も同じ）。
- **GET の mutation と POST の subscription の判定**: 実行器の request error（`extensions.code` が `BAD_REQUEST`、データ無し、`Response.OperationType` が `mutation` / `subscription`）から行う。GET の mutation は 405 と `Allow: POST`、subscription は文言を §8.6.2 の表のものに置き換える（実行器の文言には依存しない）。同じ書き換え（`refuseOperation`）をバッチの要素にも適用する。
- **Accept**: 品質値は最も具体的な範囲（完全一致、`type/*`、`*/*`）のものを使う。`application/graphql-response+json` は完全一致で名指しされ、かつ `application/json` の品質以上のときだけ選ぶ（`*/*` や `application/*` では選ばない）。`text/event-stream` は SSE のトランスポート（`SSETransport(true)`、既定）が有効なときだけ候補になる。無効なら 406（他に受け付ける型があればそれ）。
- **バッチの並行性**: 1 つの HTTP リクエストの operation のセッションは**リクエストの goroutine で順に開始**する（開始時にリクエストの遅延初期化キャッシュ — Headers・QueryParams・CookieMap・State・URL を読むため、並行に呼ぶと競合する。P10-05 のレビューの制約）。不変条件は「すべてのセッションを開いてから fan-out する」で、`core.NewExtSession` が最初の 1 回でそのキャッシュを温める（ハンドラ側の `warmRequest` は冗長なので削除した）。実行だけを goroutine で並列にし、resolver が `http.ErrAbortHandler` を出したときは回収してハンドラの goroutine で再 panic する。
- **必須の Upload に null**: `file:"x"`（必須）の引数にスキーマ上は `Upload`（nullable。Go の `*UploadFile` が non-null を表せないため）が付くので、明示の `null` が実行器を通る。REST は必須のファイルに nil を渡さないので、`Bind` は null を引数が無いときと同じ `missing`（`BAD_USER_INPUT`）にする。
- **サイズの上限**: JSON 本文はルートの `MaxBodySize`（`RouteOptions(fastapi.MaxBodySize(n))`）か App の `MaxBodySize`、multipart は `MaxFormFiles` などのフォームの上限と `MaxBodySize` が効く（超過は REST と同じ 413 / 400）。GraphQL 固有の上限は `MaxTokens`・`MaxDepth`・`MaxComplexity`・`Batching(n)`。既定は無制限（本番は `fastapi.SafeLimits()` と `graphql.SafeLimits()`）。
- **Mount のオプションのうち、このタスクでは記録だけで効かないもの**: `WithTracer` は P10-10 で接続する（`GraphiQL`・`GraphiQLAssets`・`SDLEndpoint` は P10-07、`WebSocketTransport`・`SSETransport`・`ConnectionInitTimeout`・`OnConnect`・`MaxOperationsPerConnection` は P10-09 で接続済み。§8.6.5・§8.6.6・§8.6.7・§8.6.9）。
- **compat**: `compat/cases/graphql/001`（Strawberry 0.345.3 の GraphQLRouter。`FastAPI` 0.168.4）。POST・GET の成功の応答と `openapi.json` はバイト単位で一致する。検証エラーと構文エラーは Strawberry が `data: null` を先に置き graphql-core の文言（`extensions` 無し）なので `skip` にして理由を書いた（§8.9 の違い 2・3）。Strawberry は `compat/python/pyproject.toml` にはまだ入っていないので、生成は `uv run --frozen --with 'strawberry-graphql[fastapi]==0.345.3' python -I gen.py --case graphql/001`。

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
- **Origin の検査（Cross-Site WebSocket Hijacking の対策。P10-09 のレビューで追加）**: ブラウザは WebSocket に同一生成元ポリシーも CORS の preflight も適用せず、cookie を付けて接続する。JSON の POST は preflight、multipart は `UploadCSRFPrevention`、GET の mutation は 405 で守られているので、WebSocket が他のサイトから mutation を実行できる唯一の経路だった。そこで、ハンドシェイクを **`Accept` の前に**検査する（`fastapi.AcceptConfig(WebSocketConfig{CheckOrigin})`。通らなければ 403 で、`connection_ack` も `OnConnect` も無い。サブプロトコルを提示しないクライアントを 4406 で閉じる経路も同じ検査を通す）。既定は **`Origin` ヘッダが無い（ブラウザ以外のクライアント）か、`Origin` のホスト（とポート）がリクエストの `Host` と同じ**（gorilla/websocket の既定と同じ。スキームは見ない）。`"null"`（サンドボックスやファイルのページ）と解釈できない値は拒否する。許可を足すのは `WebSocketAllowedOrigins("https://app.example", ...)`（`scheme://host[:port]` の完全一致、大文字小文字を区別しない。同一 Origin は常に許す。`"*"` で全許可）、完全に差し替えるのは `WebSocketCheckOrigin(func(origin string, r *http.Request) bool)`（空の Origin も関数が決める）。後に書いた方が勝つ。Host を書き換えるプロキシの背後では既定が自サイトのページも拒否するので `WebSocketAllowedOrigins` で列挙する。**これは `core/websocket.go` の「既定は全 Origin を許可（uvicorn・Starlette と同じ）」からの意図的な差**で、`docs/compat.md` に記録する（GraphQL の WebSocket だけ。ルート `fastapi` の WebSocket の既定は変えない）。`OnConnect` で `conn.Headers().Get("origin")` を検査して独自の規則を足すこともできる。
- サーバの shutdown では P9 の規則（1012）で閉じ、走っている operation を取り消して request スコープの cleanup まで待つ。

**P10-09 の実装メモ（確定した細目）** — `graphql/ws.go`・`ws_message.go`・`bridge_stream.go`・`graphql/internal/exec/subscribe.go`

- **実行器の入口**: `Engine.Start(ctx, req)` が query・mutation（1 結果の `Stream`）と subscription（ソースを持つ `Stream`）を始め、request error は `(nil, *Response)` で返す。`Stream.Next()`/`NextIdle(idle)` が結果（`EventResult`）・終了（`EventDone`）・ソースの失敗（`EventFailed`。応答は errors のみ、`Err()` が原因）・取り消し（`EventCanceled`）・アイドル（`EventIdle`。SSE の keep-alive 用）を返し、`Close()` が producer の終了まで待つ（冪等）。`Execute` は従来どおり subscription を拒否する。subscribe 関数は `callResolver` と同じ段階（引数の型変換 → スロット → DI の `Solve` → 呼び出し。`prepareCall`）で 1 回呼び、その ctx に task は載せない（イテレータは呼び出しより長生きする）。イベントごとに**専用のスケジューラ**で選択集合を実行する（DataLoader のバッチはイベントごと）。
- **goroutine**: 接続ごとに、ハンドラの goroutine（受信ループ。operation の session もここで 1 つずつ開く: `core.NewExtSession` が初回に接続の遅延キャッシュを温めるため）、書き込み専用の 1 goroutine（容量 16 の channel。operation は ctx 付きで待つ）、operation ごとに 1 goroutine（subscription はさらに producer 1）。ハンドラは戻る前に全 operation を取り消して join し、close frame（プロトコル違反のとき）を書き込みの channel の最後に積み、writer の終了を待つ（クライアントが close に答えなければ 5 秒で `Abort`）。operation の panic（`http.ErrAbortHandler` を含む）は接続を畳み、ハンドラが再送出する（ServerError 層へ）。
- **`complete` と id**: クライアントの `complete` は id を表から消して operation を取り消し、以後その id の何も送らない。operation 自身の `complete`・`error` は**送る前に** id を表から消す（`complete` を受けた直後に同じ id で subscribe し直しても 4409 にならない）。
- **終了の保証（P10-09 のレビューで追加）**: ハンドラの終了は、クライアントが何をしても有限の時間で終わる。(1) 書き込む goroutine は**書き込み 1 回ごとに期限**（`WebSocketWriteTimeout`、既定 30 秒）を持ち、読まないクライアントは切られて operation が取り消される。(2) 終了処理は、operation の終了を待った後、**`wsCloseWait`（5 秒）のタイマーを先に始め**、close frame の enqueue も writer の終了待ちも同じ期限の下に置く（期限が来たら `Abort` で接続を落とし、書き込みを失敗させて writer にキューを捨てさせる）。以前は close frame を素の `c.out <- ...` で積んでいたので、キューが満杯（読まないクライアントが高速なソースを購読している）の状態で不正メッセージや重複 id（4409）を送ると、ハンドラと writer が TCP が死ぬまで残った。
- **`complete` の後に何も送らない（同上）**: `send` は、ctx の終了・operation の取り消しを enqueue の前に見る（`select` は準備のできたケースを乱択するため、キューに空きがあるとき古い `next` が積まれた）。クライアントの `complete` は `wsOp.canceled` を立ててから `cancel` し、writer は取り出したメッセージが取り消し済みの operation のものなら捨てる（`wsOut.stale`）。同じ id で subscribe し直した後に、古い operation のメッセージが新しいものの前に書かれることは無い（`complete` を受け取った後に書かれる古いメッセージは無い）。ただし `complete` がサーバに届く前にワイヤへ出たものは、プロトコル上の行き違いでありクライアントが扱う。
- **panic した operation**: 接続を 1011 `Internal Server Error` の close frame で閉じてから、ハンドラが panic を再送出する（ServerError 層へ）。`OnConnect` の panic も同じ。
- **`OnConnect`**: エラーは `slog` の警告に残す（クライアントには `Forbidden` のみ）。実行時間は `ConnectionInitTimeout` の対象外（`connection_init` を受けた時点で計時が止まる）。`InitPayloadFromContext` の map は全 operation で共有するので読み取り専用。
- **終了処理の順序**（§8.5.4）: query・mutation は結果を作り終えたら function スコープの cleanup、成功なら `next` → `complete` → request スコープ（`End`、App が追跡する goroutine）。cleanup がエラーを返したら `next` の代わりに `error` メッセージ。subscription は終了（ソースの終了・クライアントの `complete`・切断）で producer の終了を待ってから cleanup を走らせる。ソースが失敗したら function スコープの cleanup にそのエラーを渡し、`error` を送る。operation を駆動するコードは `defer guard()` で、panic でも `Finish` する（D-098）。
- **メッセージの検証**（graphql-ws の `validateMessage`）: JSON でない・オブジェクトでない・`type` が文字列でない・未知の `type`・`connection_init`/`ping`/`pong` の `payload` がオブジェクトでも null でもない・`subscribe` の `id` が空か文字列でない・`payload` がオブジェクトでない・`query` が文字列でない・`variables` / `extensions` がオブジェクトでも null でもない・`operationName` が文字列でも null でもない・`complete` の `id` が空か文字列でない、はすべて 4400 `Invalid message received`（接続の状態より先に検査する。ack 前でも 4401 ではなく 4400）。クライアントから来るはずのない `connection_ack`・`next`・`error` は 4400 `Unexpected message of type <type> received`。理由は 123 バイト以内（文字の境界で切る）。バイナリのメッセージも UTF-8 のテキストとして読む。
- **`ConnectionInitTimeout`** は接続（accept）から `connection_init` の受理（ack）までの全体の期限で、その間に `ping` を送っても延びない。0 以下で無効。`OnConnect` の実行中は計らない。
- **`OnConnect`**: `payload` は encoding/json の値（`map[string]any`。payload が無ければ nil）。エラーは 4403 `Forbidden`（エラーの内容は返さない）。`ack` が空でなければ `connection_ack` の `payload` になる。`conn` は `*fastapi.WebSocket`。payload は `InitPayloadFromContext(ctx)`（`OnConnect` の ctx と、全 operation の ctx。プロバイダにも見える）で読める。
- **`MaxOperationsPerConnection(n)`**: n 個が動いているときの `subscribe` は、接続を閉じず、その id の `error` メッセージ（`message: Too many operations on this connection (the maximum is n)`、`extensions.code: TOO_MANY_OPERATIONS`）で断る（id は登録しない。`complete` で枠が空けば再び受け付ける）。
- **申し送り**: `graphql-ws`（旧プロトコル `graphql-ws` の subprotocol）は扱わない（4406）。`subscribe` の `extensions.persistedQuery`（APQ）は HTTP と同じ解決を通る。接続ごとの operation の ctx の寿命は接続（ハンドラ）に結び付く。

#### 8.6.6 graphql-sse（P5-06 との関係）

- distinct connections mode だけ。POST（JSON の本文）または GET（クエリ文字列）で、Accept が `text/event-stream` を受け付ける（かつ `application/json` 系より優先する）とき。GET は EventSource のために subscription も許す（mutation は 405 のまま）。
- 応答は 200 `text/event-stream; charset=utf-8`、`Cache-Control: no-cache`、`X-Accel-Buffering: no`（P5-06 と同じ）。イベントは `event: next` + `data: <ExecutionResult の JSON>`、最後に `event: complete` + `data: `（空の data。EventSource のリスナを発火させるため）。書式は `fastapi.FormatSSEEvent`、15 秒イベントが無ければ `fastapi.SSEKeepAliveComment` を送る（P5-06 と同じ間隔）。
- request error（検証など）は 400 にせず、`next`（errors のみ）を 1 つ送って `complete`（プロトコルの規則。400 だと EventSource が接続を諦めるため）。HTTP の段の不正（§8.6.2 の 400 / 415 / 406）はストリームを始める前なので通常の応答。
- 実装は `fastapi.StreamingResponse`（producer goroutine と容量 1 の channel。切断で ctx を取り消して待つ）を返す。single connection mode（`PUT` の予約、`X-GraphQL-Event-Stream-Token`）は扱わない（`PUT` はルータの 405）。

**P10-09 の実装メモ（確定した細目）** — `graphql/sse.go`

- 入口は `mount.single`（`chooseMedia` が `mediaSSE` を返したとき）。HTTP の段の不正（Accept 以外の 400 / 415 / APQ の本文の不備）は通常の応答のまま、**実行に入ってからの失敗はすべて 200 のストリーム**: 構文・検証・引数の検証・subscribe 関数の失敗・ソースの失敗は `next`（errors のみ）の後に `complete`。バッチ（`Batching` が有効な配列）は 400 `A batch is not supported over graphql-sse`。
- session は handler の goroutine で開き（own）、`Start`（query・mutation の実行と subscribe 関数の呼び出し）も handler の goroutine で行う。GET の mutation は `Start` の request error から 405 にする（ストリームを始める前）。続きは `fastapi.StreamingResponse` の `Content`（フレームワークが回す producer goroutine）で `drive` する。終了処理は §8.5.4 のとおり（function スコープはストリームの最後、`complete` の前。request スコープは `Background` の後始末か `drive` の終了で、`complete` を送った後）。応答が一度も書かれなくても `Background` が走り、session を終わらせる（`abandon`）。
- **応答が置き換えられたとき（P10-09 のレビューで追加）**: session は handler の goroutine で開くが、終了は返す `StreamingResponse` の `Content`（`drive`）か `Background` につながっていた。route の function スコープの依存の cleanup が失敗すると `beforeSend` が panic し（`core/pipeline_cleanup.go`）、応答は 500 に置き換わって `Content` も `Background` も走らず、request スコープの cleanup と `max_concurrency` の単位が戻らなかった（D-098）。リクエストの ctx に `context.AfterFunc(ctx, so.abandonUndriven)` を結び付け、**`drive` がまだ始まっていなければ**（始まっていれば `drive` が終わらせる。クライアントの切断で `drive` と競合させない）リクエストの終わりに `abandon` する。`Background` の `abandon` は残す（冪等）。
- keep-alive は 15 秒（既定。テストでは非公開のオプションで短くする）イベントが無ければ `: ping` のコメント（`fastapi.SSEKeepAliveComment`）。クライアントの切断はリクエストの ctx の取り消しで subscription を止める。

#### 8.6.7 GraphiQL

- GET で `query` が無く、Accept が `text/html` を受け付け、`GraphiQL(true)` のときに HTML を返す。ページはテンプレートを自前で書き（Strawberry のテンプレートを写さない。ライセンス）、GraphiQL・React などを CDN（jsdelivr）から読み込む。版は P10-07 で動作を確かめて固定し（メジャーだけでなく完全な版を固定し、SRI の `integrity` を付ける）、`GraphiQLAssets` で差し替えられるようにする。
- fetcher は同じパスの HTTP、購読は同じパスの `ws(s)://`（`WebSocketTransport(false)` なら SSE）を使うよう設定する。`root_path`（`Request.BaseURL()`）の下でも動く URL を組む。
- introspection を無効にしたら GraphiQL も既定で無効にする（明示の `GraphiQL(true)` は尊重する）。

**P10-07 の実装メモ（確定した細目）** — `graphql/graphiql.go`

- **レビューの対応（P10-06+P10-07）**: ページの応答に `X-Frame-Options: DENY` と `Content-Security-Policy: frame-ancestors 'none'` を付ける（GraphiQL 自身は埋め込まれない前提。クリックジャッキングの防止）。それ以外の CSP は付けない。ページは cdn.jsdelivr.net の script / style と、ページ自身の inline script、GraphiQL が書く inline style を要するので、`script-src 'self'` のような厳格な CSP の下では「GraphiQL could not be loaded」になる。対処は、GraphiQL のパスをその CSP から外すか、`GraphiQLAssets` で自前ホストにして、そのパスに専用の CSP（inline script の nonce かハッシュ、inline style の許可）を与えること。`GraphiQLAssets` の URL は http(s) か相対 URL（`html/template` が `javascript:` などを `#ZgotmplZ` に置き換える）。

- GraphiQL **3.9.0**（UMD の `graphiql.min.js` / `graphiql.min.css`。4 以降の最新系は ES module のみで、バンドラ無しでは読めない）と React / ReactDOM **18.3.1**（`umd/*.production.min.js`）を jsdelivr から読む。4 ファイルとも完全な版の URL と SRI（`sha384-…`）と `crossorigin="anonymous"` を付ける。ハッシュは実際の CDN のファイルから計算した（`GRAPHQL_CDN_CHECK=1 go test -run TestGraphiQLIntegrityMatchesTheCDN ./graphql/` が再取得して照合する）。版を変えるときは URL とハッシュを一緒に変え、ブラウザで動作を確かめる。
- **URL はブラウザで作る**（`window.location` の `origin + pathname`。購読は `ws(s)://host + pathname`）。ページにはリクエスト由来の値を一切書かない（`Host` や `X-Forwarded-*` を偽装しても HTML に入らない。`root_path` やプロキシの prefix の下でも、ブラウザが開いた URL がそのまま使われるので動く）。設計の当初案（`Request.BaseURL()` から組む）は、Host ヘッダがクライアント由来であることと、`root_path` を考えなくてよいことから取りやめた。書き込む値は `GraphiQLAssets` の URL（開発者が決める）と購読の有無（真偽値）だけで、`html/template` が属性のエスケープと `javascript:` の拒否を行う。
- `GraphiQLAssets(jsURL, cssURL)` は GraphiQL の JS と CSS だけを差し替える（空なら CDN のまま）。差し替えたファイルには `integrity` を付けない（内容を知らない）。React / ReactDOM は CDN のままで、自前ホストにはできない（**未決**: `GraphiQLAssets` に React の URL を足すか、別のオプションにするか。要望が出たら設計する）。
- 購読は `WebSocketTransport(true)`（既定）のときだけ `subscriptionUrl` を設定する。`WebSocketTransport(false)` の SSE は、GraphiQL 3.x の fetcher に graphql-sse が無いので、ページからは使えない（クエリと mutation は動く）。
- 返すのは `text/html; charset=utf-8` の 200。GET で `query` が無く、`Accept` が `text/html` を名指しし、GraphiQL が有効なときだけ（§8.6.4a の処理順の (1)）。

#### 8.6.8 本番での設定

**WebSocket（P10-09 のレビューで追加）**: (1) **Origin**: 既定で同一 Origin 以外を 403 にする（§8.6.5）。cookie で認証する API は、これを緩めない（`WebSocketAllowedOrigins("*")` にしない）。`WebSocketAllowedOrigins` に自サイトの Origin を列挙する。(2) **認証**: `RouteOptions(Dependencies(...))` は WebSocket に効かない。`OnConnect` で `connection_init` の payload（トークン）・ヘッダ・Cookie を検査する。(3) **上限**: `SafeLimits()` は `MaxOperationsPerConnection(32)` と `WebSocketMaxMessageSize(1 MiB)` を設定する（既定は無制限と、サーバの 16 MiB。後者は `connection_init` の前の未認証のクライアントにも効くので、`SafeLimits` を使わないなら `WebSocketMaxMessageSize` を明示する。`connection_init` の前だけを小さくする仕組みは、下の `wsproto` の読み取り上限が接続ごとの固定なので持たない）。`WebSocketWriteTimeout`（既定 30 秒）は読まないクライアントを切る。`ConnectionInitTimeout`（既定 3 秒）は `connection_init` までの時間を縛る。

**GraphiQL と introspection の godoc（P10-06/07 の持ち越し）**: `GraphiQLAssets` の URL は http(s) か相対 URL だけ（それ以外は `html/template` が `#ZgotmplZ` にする）、自前ホストのファイルには `integrity` が付かない（CSP で許可する）。`GraphiQL` のページは `X-Frame-Options: DENY` と `frame-ancestors 'none'`、厳格なサイト全体の CSP の下では「GraphiQL could not be loaded」になる。`Introspection` / `SafeLimits`: `__schema` / `__type` は `MaxDepth` の外で、`MaxComplexity` があればルート 1 つにつきスキーマの型数を数える（D-099）。いずれも `mount.go` の godoc に書いた。

introspection のコスト: `__schema` / `__type` のフィールドは深さの対象外で、ゲッターは ctx を見ない。**`MaxComplexity` を設定すると**、ルートの introspection のフィールド 1 つが型の数の複雑度になる（§8.4.11）ので、`SafeLimits()` で alias の繰り返しは抑えられる。`MaxComplexity` を設定しない（または 0 の）ときは何も数えない（graphql-js と同じ）。公開する API では introspection を無効にするのが確実。GraphiQL のページの CSP とフレーミングは §8.6.7 の実装メモ。

推奨（godoc と公開ドキュメントに書く）: `graphql.Introspection(false)`（GraphiQL と SDL のエンドポイントも連動して無効）、`graphql.SafeLimits()`、`fastapi.SafeLimits()`（本文の上限）、`MaskErrors` は既定のまま。既定を本番向けにしないのは、Strawberry・graphql-js と同じ挙動を既定にし、`fastapi.SafeLimits()`（D-073）と同じ opt-in の形に揃えるためである。

#### 8.6.9 SDL のエクスポート

- `(*Schema).SDL()`（プログラムから）、`SDLEndpoint(true)`（`GET <path>/schema.graphql`）。
- CLI（P12-02 の `fastapi-go sdl`）: アプリを隠しフラグで起動し、`graphql_sdl` という名前のルートにプロセス内でリクエストを送る方式を推奨する（エクスポートのモードでは introspection の設定にかかわらず SDL のルートを有効にする仕組みが要る）。詳細は P12-02 で決める（§8.10.3）。
- **確定（P12-02、P12-07）**: 上の推奨案は採らず、App のエクスポータ（`(*App).Export("sdl[:ラベル]", w)`。出力は `Schema.SDL()`）を、`uvicorn.Main` の隠しフラグ `--fastapi-go-export=SPEC` で呼ぶ（D-104。`docs/design/cli.md` §4）。`Introspection(false)` と `SDLEndpoint(false)`（既定）の影響を受けない。
- **脅威モデル（P12-02 の独立レビューの指摘。`docs/design/cli.md` §4.5）**: このフラグは `Introspection(false)` を**迂回する**。マーカー無しで常に有効だと、本番のバイナリを起動できる者（コンテナの `command`/`args`、`docker run IMAGE --fastapi-go-export=sdl`、`kubectl exec`、起動スクリプトの `--` 以降）が、HTTP では 404 になるスキーマを得られ、`Introspection(false)` の意味が argv の制御だけで崩れる。対策として、`uvicorn.Main` は環境変数 `FASTAPI_GO_EXPORT=1`（マーカー。`fastapi-go openapi|sdl|proto` だけが子に設定し、`dev`・`run` は取り除く）があるときだけフラグを処理し、無ければ終了コード 2・stdout 空で、サーバも立てない。環境変数も制御できる者（同じ権限のローカルの攻撃者）は防げない（実行ファイルを持つので型の定義は取り出せる）。

**P10-07 の実装メモ（確定した細目）** — `graphql/sdl_route.go`

- `SDLEndpoint(true)` で `GET <path>/schema.graphql`（`path` の末尾の `/` は 1 つにする）を登録する。`fastapi.Name("graphql_sdl")`、`fastapi.IncludeInSchema(false)`、本文は `(*Schema).SDL()`（`text/plain; charset=utf-8`）。`RouteOptions` は渡す（`Dependencies` で認証をかけられる。SDL は introspection と同じ情報なので、GraphQL のルートと同じ認可にそろえられるようにする）。`Mount` のルートの DI（`b.routeOption()`）は要らないので付けない。
- **`Introspection(false)` のときは、ルートは登録したまま 404 を返す**（`{"detail":"Not Found"}`）。ルートを登録しないと名前 `graphql_sdl` が消え、P12-02 の CLI がプロセス内で引けなくなるため。エクスポートのモードで introspection の設定を越えて有効にする仕組みは P12-02 が決める（隠しフラグの下でだけ 404 の判定を外す、など。この実装は 404 の判定を 1 か所（`handleSDL`）に置いてある）。
- `RouteOptions(fastapi.Dependencies(...))` は SDL のルートと GraphiQL のページ（GraphQL の GET ルート）を守る（認証に失敗すれば 401 / 403 で、本文は SDL でもページでもない）。HEAD はどちらのルートのメソッドでもなく（FastAPI は GET ルートに HEAD を足さない）、キーの有無にかかわらず 405 で本文を返さない。
- CLI 用の関数は、既存の `(*Schema).SDL()` を使う（`fastapi-go sdl` が `graphql_sdl` の応答か `SDL()` を使う）。この段階では新しい公開 API は足していない。

#### 8.6.10 telemetry のフック（P10-10。実装済み）

GraphQL の観測は、core（P12-01）・grpcx（P11-08）と同じく、リクエストの context にある `fastapi.RequestObserver`（`fastapi.RequestObserverFromContext(ctx)`）に報告する形で実装した。`Instrumentation` の無い App は observer が無く、実行器は何もせず確保もしない。`graphql` は otel を import せず、`telemetry` は `graphql` を import しない（depguard。telemetry は gqlparser に依存しない）。両者は基本型だけのメソッド 2 つで繋がる（Go のインタフェースは構造的に満たされる）。

```go
// graphql/observe.go。RequestObserver がこれも実装していれば、operation とフィールドの span を作る。
type TraceObserver interface {
	GraphQLOperation(ctx context.Context, document string) (context.Context, func(opType, opName string, failure error))
	GraphQLField(ctx context.Context, coordinate, parentType, field, returnType, path string) (context.Context, func(failure error))
}
```

**報告の流れ**（`opTracer`＝operation ごとに 1 つの `exec.Tracer`。`bridge.begin` が observer のある context にだけ入れる。HTTP の単発・バッチの各 operation・WebSocket・SSE のどれも `begin` を通る）:

| 何を | どこで | 誰に |
|---|---|---|
| operation の span の開始 | `Engine.Execute` / `Start` の最初（パースの前） | `GraphQLOperation`（observer が持たなければ `Operation("graphql")`） |
| 文書のコンパイル（パースと検証。キャッシュに無かった要求だけ） | `Engine.compile`（single flight の先頭の要求） | `Operation("graphql.parse")`・`Operation("graphql.validate")`（span 名 `fastapi.graphql.parse` ほか。operation の span の子） |
| リゾルバの呼び出し（`FieldSpans(true)` のときだけ。リゾルバのあるフィールドだけ。struct のフィールドを読むだけのものは作らない） | `callResolver`（リゾルバ関数の呼び出し。スロットの待ちと依存の解決は含まない） | `GraphQLField` |
| 要求を実行できなかった（構文・検証・変数・制限・operation の選択） | `Execute` / `Start` が request error を返すとき | `ValidationFailed`（`*RequestValidationError`。`type` はエラーコードの小文字、`loc` は `["query"]`（変数は `["variables"]`）、`input` は無し） |
| フィールドのエラー | `fieldError`（フィールドのエラーを作る 1 か所。リゾルバが返したエラーそのまま、presenter の前） | 検証エラー（制約タグの違反）は `ValidationFailed`、答え（`*graphql.Error`、500 未満の `HTTPException`、context の取り消し）は何もしない、それ以外（panic、プロバイダの失敗、500 以上の `HTTPException`、`ResponseValidationError`）は `Exception`（panic はスタック付き）で、operation と呼び出しの span を失敗にする |
| operation の終了 | operation の終わり。subscription は `Stream.Close`（1 operation = 1 span で、イベントごとの span は作らない） | `GraphQLOperation` が返した関数（型・名前・最初の失敗） |

- **span の名前と属性は終了時に決まる**（operation はパースの後で選ばれる）。開始時は仮の名前 `graphql` で、子の span（パース・検証・フィールド）を operation の子にできる。要求が operation の選択の前に失敗したときは名前が `graphql` のまま、型と名前の属性は無い。
- **分類は presenter を見ない**（`classify`）: `WithErrorPresenter` がリゾルバのエラーを `*graphql.Error` に変えても、telemetry には元のエラーが失敗として見える。ドメインエラーを答えにしたいときは、リゾルバが `*graphql.Error` を返す。
- 機密: document（クエリ文書）は observer に渡すが、telemetry は `GraphQLDocument(true)` のときだけ `graphql.document` に載せる（既定は載せない）。変数と引数の値は、どの属性にもログにも載せない（`ValidationFailed` の `input` は REST と同じく `TelemetryData.Errors` に入るが、ログは件数だけ）。
- 費用: tracer が無い operation の追加は `context.Value` の検索 1 回（operation ごと）・フィールドのエラーごとの検索・リゾルバごとの `nil` 比較で、確保はゼロ（`TestExecuteWithoutATracerAllocatesNoMoreThanBefore`）。フィールドごとの span はリゾルバ 1 本あたり約 3.7 allocs が加わる（docs/benchmarks.md 9.5）。
- 当初案（`graphql.Tracer` インタフェースと `StartField`）は採らなかった。`RequestObserver` の既存の呼び出し（`ValidationFailed`・`Exception`・`Operation`）で足りる部分はそれを使い、span の名前と属性を決める部分だけを `TraceObserver` にした。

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
  4. 変数の型変換の失敗の文言で、値の表示は graphql-js の `inspect` ではなく compact な JSON。ただし graphql-js の `inspect` と同じく切り詰める（文字列 100 バイト、リストと object は先頭 10 件、3 段より深い入れ子は `[Array]` / `[Object]`、全体 512 バイトで打ち切り。エラーは最大 50 件で、そのたびに値を繰り返すので、切り詰めないと 1 MB の変数が 50 MB の応答になる）。メッセージに引用するクライアントの名前（未知のフィールド名、enum の値、パスのキー）も 100 バイトで切る。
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
