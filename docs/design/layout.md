# リポジトリ構成とルートパッケージの分割（P2-18）

- 対象: ルートパッケージ `fastapi`（`github.com/shibuiwilliam/fastapi-go`）のファイル配置と、実装パッケージへの分割。あわせてトップレベルのディレクトリ全体の整理。
- 発端: ユーザーの指示（2026-12-23）「レポジトリの root directory に多くの Go ファイルが散在しており、読みにくくて整理されているとは言えない。ディレクトリ構成とファイルの配置を改善せよ。root directory には可能な限り Go ファイルを置かないようにリファクタリングせよ。」
- 制約: import パス `github.com/shibuiwilliam/fastapi-go` と公開 API（名前・型・メソッド集合。`docs/design/api.md` が正）は変えない。CLAUDE.md §3（設計原則）・§12（依存ポリシー）に従う。
- 状態: **改訂版（2026-12-23）**。初版の判断 L-1〜L-4 についてのユーザーの決定（§9.1）を反映した。L-1 は「実装を `internal/` ではなく公開サブパッケージに置く（メソッドの godoc を pkg.go.dev で見えるようにするため）」、L-2 は「ルートの Go ファイルは 5 個、テストは置かない」、L-3・L-4 は推奨どおり。残る確認事項は L-5 の 1 件（§9.2。ルートが再公開する型を持たないエンジン部分の置き場所）。本書はコードを変更しない。移行は §6 のタスク（P2-19 以降）で段階的に行う。
- 計測の対象: 2026-12-23 の作業ツリー（HEAD `e0f8c8b` に、未コミットの P2-08 パイプライン・P3-02 / P1-07 の修正を加えたもの）。計測の方法は付録 A。

---

## 0. 結論

1. **ルートは公開 API のファサードだけにする**（L-2 で決定）。ルートの Go ファイルは手書きの `doc.go` と、生成する `app.go`・`di.go`・`requests.go`・`responses.go` の 5 個で、テストファイルは置かない（§2.3）。生成ファイルの中身は型エイリアス（`type App = core.App`）、関数のラッパ（ジェネリック関数は型引数を明示して呼ぶ）、定数と変数の再宣言だけである。FastAPI の `fastapi/__init__.py` と同じ役割である。
2. **ルートが再公開する型と関数は、公開の実装パッケージに置く**（L-1 で決定）。置き場所は新しいトップレベルのディレクトリ `core/` 1 つにまとめる（§3.1 で候補を比較した）。
   - `core`（`github.com/shibuiwilliam/fastapi-go/core`）は親ディレクトリであり、最上位の実装パッケージでもある。App、APIRouter、オプション、ルート登録と解決、Request / WebSocket、パイプライン、lifespan、例外ハンドラ、`Provide` / `Override` 系を置く。
   - 下位の層は `core/datastructures`、`core/responses`、`core/exceptions`、`core/di`（DI の宣言型）に置く。
   - こうすると、利用者がエイリアス行から辿る先はすべて公開ページになり、メソッドの godoc が pkg.go.dev と `go doc github.com/shibuiwilliam/fastapi-go/core.App.Build` で読める。
3. **ルートが再公開する型を持たないエンジン部分は `internal/` に置く**ことを推奨する（**要確認: L-5**）。対象は接続情報（`internal/conninfo`）、入力の解析と束縛（`internal/params`）、DI のグラフとプロバイダ（`internal/depgraph`）、リクエスト時のルータ（`internal/dispatch`、任意）。
   - 公開すると、層の間で受け渡すためだけの識別子 約 125 個が、import できる公開パッケージに並ぶ。`internal/` に置けば、公開パッケージに出る層間用の識別子は 約 14 個（`core/datastructures`・`core/responses`・`core/di` のアクセサ）で済む（§4.2）。
   - これらのパッケージには、利用者がエイリアスから辿る型が無い。したがって L-1 の目的（メソッドの godoc が見えること）を損なわない。
4. **`core/...` は実装パッケージとして扱う。** 互換性は保証せず、利用者は `fastapi`（ルート）だけを import する。この方針を各パッケージの `doc.go`、api.md、README に明記する。リポジトリ内の利用者側（`security/`、`middleware/`、`staticfiles/`、`templating/`、`fastapitest/`、`settings/`、`uvicorn/`、`examples/`、`compat/`）が `core/...` を import しないことは depguard で強制する（§4.1）。
5. **層の間で受け渡すための公開識別子は、定義パッケージの関数（アクセサ）にする。**
   - 置き場所は各パッケージの `export.go` にまとめる。
   - doc の本文に「フレームワーク内部用」と書き、機械が読める指示行 `//fastapi:internal`（godoc には表示されない）を付ける。
   - ルートが再公開する型には、内部用の公開メソッドも公開フィールドも足さない（エイリアス経由で利用者に見えるため）。`// Deprecated:` は意味が違い、自分のコードにも警告が出るので使わない（§4.2）。
6. **ファサードは `tools/facadegen` が公開 API の一覧 `api.txt` から生成する**（doc コメントは実装側から写す）。`go test ./tools/facadegen` と `make verify` が次の 4 点を検査する（§2.4）。
   - 生成物がルートと一致すること。
   - ルートの Go ファイルが 5 個だけであること。
   - `core/...` の公開識別子が「ルートに出すもの（一覧にある）」か「層間用（`//fastapi:internal`）」のどちらかに分類されていること（`core` 自体の印は `export.go` / `export_*.go` のみ許す。§2.4、G-4）。
   - 公開面のスナップショット `surface.txt` が最新であること。
7. **移行は 7 段階**（S0〜S6）。S1（全実装を `core/` へ移してファサードを生成）でユーザー指示は満たされる。各段階は独立にコミットでき、`git revert` で戻せる。S1 以降は、他のエージェントが Go のコードを触っていない排他の時間帯に実行する（§5・§6）。

---

## 1. 現状の実測

### 1.1 ルートのファイルと責務

ルートの Go ファイルは 103 個（非テスト 58 個・15,475 行、テスト 45 個・27,578 行）。非テストのファイルを責務でまとめると次のとおり。

| 群 | ファイル | 行数 | 主な内容 |
|---|---|---:|---|
| App・ビルド | `app.go`、`app_build.go`、`app_router.go`、`app_stack.go`、`app_overrides.go` | 1,100 | `App`、`New`、`Build`（コンパイル・定義エラーの集約）、ミドルウェアスタックと ServerError 層、override の保管 |
| ルータ・登録・解決 | `router.go`、`routes.go`、`registrar.go`、`include.go`、`route_entry.go`、`route_params.go`、`route_resolve.go`、`options.go`、`dispatch_route.go`、`mount.go` | 2,889 | `APIRouter`、`Registrar`、`Get` ほか、オプションと設定、include の展開（live inclusion）、ルートの解決と検査、raw ルート、Mount / Host |
| ディスパッチ・URL 生成 | `dispatch.go`、`url_path.go` | 725 | リクエスト時のルータ（FULL → 405 → 307 → 404）、`URLPathFor` と逆引き |
| パラメータ・束縛 | `params.go`、`params_shape.go`、`bind.go`、`bind_body.go`、`bind_params.go`、`bind_inject.go` | 2,136 | 入力 struct の解析（FastAPI の `get_dependant` / `analyze_param`）、パス・クエリ・ヘッダ・Cookie・body の束縛、特殊型の注入 |
| DI | `di.go`、`provider.go`、`provider_check.go`、`graph.go` | 1,786 | DI の宣言型（`Scope`、`Cleanup`、`Dependency` ほか）、`Provide` / `Override` 系、プロバイダ表、依存グラフのコンパイル、プロバイダ不足の検査 |
| パイプライン | `pipeline.go`、`pipeline_after.go`、`pipeline_error.go`、`pipeline_response.go`、`dispatch_handler.go` | 1,191 | ルートごとの実行計画、レスポンスの直列化、送信後の処理（BackgroundTasks、cleanup） |
| Request・WebSocket | `request.go`、`request_conn.go`、`websocket.go` | 1,876 | `Request`、`HTTPConnection`、接続情報（ASGI の scope に当たる `connInfo`）、`WebSocket` |
| データ構造 | `datastructures.go`、`url.go`、`uploadfile.go` | 1,056 | `Headers`、`QueryParams`、`FormData`、`KeyValue`、`State`、`Address`、`URL`、`UploadFile`（Starlette の `datastructures.py`） |
| レスポンス | `response.go`、`response_write.go`、`response_file*.go`（7 個）、`response_stream.go`、`response_stream_adapters.go`、`cookie.go`、`background.go` | 2,370 | `Responder` と各レスポンスクラス、FileResponse（Range・MIME・条件付き）、StreamingResponse、Cookie、BackgroundTasks |
| 例外 | `exceptions.go` | 165 | `HTTPException` ほかの例外型と、例外ハンドラの登録関数 |
| その他 | `lifespan.go`、`lifespan_run.go`、`middleware.go`、`encoders.go`、`doc.go`、`stub.go` | 181 | lifespan、`HTTPMiddleware`、`JSONableEncoder`、パッケージ文書、スタブ用の定数 |

ファイル名の接頭辞で群は読み取れるが、11 の群・103 ファイルが 1 ディレクトリに並ぶので、目的のファイルを探しにくい。群どうしの境界はコンパイラが強制しないので、未公開識別子を通じた結合が群をまたいで広がっている（§1.3）。

### 1.2 公開 API と依存元

- ルートの公開識別子は 205 個（型 75、関数 123（コンストラクタを含む）、定数グループ 3、変数 4）。`go doc -short .` で数えた。
- ルートを import するもの（いずれも**公開識別子だけ**を使う。ファサードにしても変更は要らない）:

| 依存元 | 使う識別子 |
|---|---|
| `security/` | `SecurityScheme`、`SecuritySchemeObject`、`HTTPConnection`、`ResolveHook`、`ProvideSecurity`、`SecurityScopes` |
| `staticfiles/` | `Responder`、`FileResponse`、`PlainTextResponse`、`RedirectResponse`、`App`、`New`、`Name`、`NewRequest`、`FileETag`、`FileLastModified`、`IsNotModified`、`NewNotModifiedResponse`、`ErrClientDisconnect` |
| `templating/` | `Request`、`NewRequest`、`Responder`、`URL`、`NewURL`、`HTMLResponse`、`ResponseClassType`、`ResponseClassInfo`、`ResponseClass`、`WebSocket`、`HTTPConnection`、`BackgroundTasks`、`NewBackgroundTasks` |
| `examples/`（6 本） | `App`、`New`、`Get`、`Put`、`Post`、`Name`、`Tags`、`Prefix`、`NewRouter`、`APIRouter`、`Provide`、`ProvideWithCleanup`、`ProvideSecurity`、`ProvideScope`、`ScopeLifespan`、`Cleanup`、`ResolveHook`、`CleanupHook`、`Dep`、`Dependencies`、`Responses`、`ResponseSpec`、`HTTPException`、`NewHTTPException` |
| `fastapitest/`、`uvicorn/` | 非テストのコードは import しない（テストが `fastapi.App` を使う） |
| `internal/reflectx` | import はしないが、**型の所在（パッケージパス）で判定する**（§1.6） |

### 1.3 ファイル間の参照

go/types で、ある群のファイルが別の群で宣言された識別子を参照する箇所を数えた（付録 A）。下位（データ構造・レスポンス）から上位（App）へ順に並べたときに、**上向きの参照**（下位が上位を参照する）が次のとおりある。

| 参照元 → 参照先 | 上向きの参照の例 |
|---|---|
| レスポンス → Request | `ErrClientDisconnect` |
| 例外 → App・Request | `ExceptionHandler[E](app *App, h func(ctx, *Request, E) …)` |
| Request → ルータ | `connInfo.route *dispatchItem`、`urlFor` |
| Request → App | `Request.App() *App`、`connInfo.app *App` |
| パラメータ → DI・App | `ResolveHook` / `CleanupHook` の型、`flatten` |
| 束縛 → Request | `*Request` の公開メソッドと `Request.info()` |
| DI → ルータ・App | `APIRouter.providers`、`App.overrides`、`resolvedRoute` / `routeEntry` / `commonConfig` の未公開フィールド 24 個 |
| ルータ → App | `App.cfg`、`App.invalidate()`、`App.router` ほか 8 個 |
| パイプライン → App | `App.overrides`、`App.tasks` |

計測では §1.1 の群を 10 群（データ構造、レスポンス、例外、Request、パラメータ、束縛、DI、ルータ、パイプライン、App）にまとめた。その結果、データ構造を除く 9 群が 1 つの強連結成分になっている。ファイルを群ごとにディレクトリへ移すだけでは import の循環になるので、上向きの参照を切る作業が要る（§3.5）。逆に、**データ構造・レスポンス・例外の型と DI の宣言型**は上向きの参照がほとんどなく、そのまま葉のパッケージにできる。

### 1.4 公開シグネチャの循環（分割の制約）

Go ではメソッドは型と同じパッケージに書く。ルートが型エイリアスで公開するなら、型のメソッドのシグネチャに現れる型は、その型を定義するパッケージから見えていなければならない。公開 API には次の循環がある。

```
App ──(IncludeRouter, Webhooks, Routes, URLPathFor, Mount ...)──▶ APIRouter, オプション, RouteContext, URLPath
 ▲                                                                       │
 │                                                      Callbacks(...*APIRouter) のように
 │                                                      設定が *APIRouter を持つ
 ├── Request.App() *App ◀── Request ◀── CallNext(ctx, *Request), HTTPMiddleware
 ├── WebSocket.App() *App
 ├── HTTPConnection.App() *App ◀── SecurityScheme[T].Authenticate(ctx, HTTPConnection)
 ├── LifespanFunc(ctx, *App)
 └── ExceptionHandler[E](app *App, ...) / Override[T](app *App, ...)   ← 関数なので上位に置ける
```

- `App`・`Request`・`WebSocket`・`HTTPConnection`・`APIRouter`・`Registrar`（`apiRouter()` / `appOf() *App` で封印）・オプションの interface とその設定は、**同じパッケージに定義する**しかない。これが `core` パッケージになる。
- したがって「`App` や `Request` などの主要な型はルートに定義して残し、残りを移す」折衷は成立しない（`Request` を使う束縛・パイプライン・DI もルートに残り、結局ほぼ全部が残る）。また `core` を「Starlette 相当」と「FastAPI 相当」の 2 つの公開パッケージに分けることもできない。
- 一方で**関数**（`Get`、`Provide`、`ExceptionHandler`、`Override` …）は、使う型より上ならどこにでも置ける。

### 1.5 テストと testdata

- テストは 45 ファイルすべてが `package fastapi` の内部テスト（未公開識別子を使う）。実装と一緒に移す。
- 葉の候補のテスト（データ構造 842 行、レスポンス 8,249 行）は `New` / `Get` などの App の API を使わない。そのまま移せる。
- 束縛・DI・ディスパッチのテスト（計約 7,000 行）は大半が App を組み立てて端から端まで検査する（`graph_test.go` だけで `New` / `Get` などの呼び出しが 140 箇所）。下位パッケージには移せないので `core` に残す（§5.3）。
- ルートの `testdata/` は `bind_golden.json.gz`、`response_golden.json.gz`、`mount_golden.json` と生成スクリプト 4 本（`gen_*.py`）。`testdata/fuzz/` は空。

### 1.6 型の所在に依存するコード

- `internal/reflectx` の `RootPkg = "github.com/shibuiwilliam/fastapi-go"` と型名で、注入する特殊型（`*Request`、`*WebSocket`、`HTTPConnection`、`*Response`、`*BackgroundTasks`、`SecurityScopes`）を判定している（`internal/reflectx/field.go`）。型を移す段階ごとに更新が要る。
- 型名を `%s` / `%T` / `reflect.Type.String()` で埋め込むメッセージは、型を移すと修飾子が変わる（例: `cannot provide fastapi.Cleanup` が `cannot provide di.Cleanup` になる。`provider_test.go` が検査している）。リテラルで `*fastapi.Request` などと書いているメッセージ（`route_params.go`、`params_shape.go`、`route_entry.go`）は影響を受けない。
- `schema` の型名（`parseTypeName(t.PkgPath(), t.Name())`）はフレームワークの型を component にしないので影響しない。`graph.go` の `typeSortKey` はパッケージパスを並べ替えに使うが、対象は利用者の型である。

---

## 2. ルートに残すもの（ファサード）

### 2.1 方式: 型エイリアスと関数ラッパ

| 公開識別子の種類 | ルートでの書き方 | 検証の結果 |
|---|---|---|
| 型（struct / interface / func 型 / 既存のエイリアス） | `type App = core.App` | 型の同一性、`errors.As(err, &be)`（`be *fastapi.BuildError`）、`var c fastapi.Cleanup = func(...)…`、type switch がそのまま動く |
| ジェネリック型 | `type Opt[T any] = core.Opt[T]`、`type SecurityScheme[T any] = core.SecurityScheme[T]` | Go 1.24 以降のジェネリック型エイリアス（`go 1.25` で使える）。エイリアスのエイリアスも可 |
| 封印した interface（未公開メソッド） | `type AppOption = core.AppOption` | 利用者は実装できないまま。`*fastapi.App` を埋め込んだ利用者の型も `Registrar` を満たす（昇格した未公開メソッドで） |
| 関数 | `func New(opts ...AppOption) *App { return core.New(opts...) }` | 呼び出し側でインライン展開される（`-gcflags=-m` で `inlining call to fa.New` を確認） |
| ジェネリック関数 | `func Get[In, Out any](r Registrar, path string, h func(ctx context.Context, in In) (Out, error), opts ...RouteOption) { core.Get[In, Out](r, path, h, opts...) }` | 常に型引数を明示して呼ぶ（推論できない `ResponseModel[T]()` も同じ形で書ける）。型推論は利用者側で従来どおり働く。interface のメソッドを通した推論（`ProvideSecurity(app, security.OAuth2PasswordBearer[Token]{…})` で `T = Token`）もエイリアス越しに成立する。union 制約（`StreamChunks[T ~string \| ~[]byte]`）も可。インライン展開される |
| 定数 | `const ScopeFunction = di.ScopeFunction` | 型（`Scope`）を保つ |
| 変数（センチネルエラー） | `var ErrClientDisconnect = responses.ErrClientDisconnect` | 同じポインタ値なので `errors.Is` が成り立つ。代入されうる点は現状の `var` と同じ |

検証はセッションの scratchpad（リポジトリ外）に、実装パッケージ + エイリアスのファサード + 利用者パッケージを作り、`go build` / `go vet` / `go run` / `go doc` / `-gcflags=-m` で行った（Go 1.26.2。言語は `go 1.25`）。実装パッケージが `internal/` でも公開でも、エイリアスの性質は同じである。

コンパイラのエラーはエイリアス名で出る（スパイクのファサードのパッケージ名は `fa`。`cannot use app (variable of type *fa.App) as *fa.Request value`、`cannot use 3 … as fa.AppOption value …: int does not implement core.AppOption (missing method applyApp)`）。api.md §1.4 の「誤ったレベルのオプション」のメッセージ（現状は `fastapi.AppOption does not implement fastapi.RouterOption`）は、`… fastapi.RouterOption value …: fastapi.AppOption does not implement core.RouterOption` のように後半に定義元の名前が出る形になる。

### 2.2 godoc とエラーメッセージの見え方

| 見え方 | 現状 | ファサード後 | 補足・対策 |
|---|---|---|---|
| `go doc fastapi.App` | 型、フィールド、メソッド一覧 | `type App = core.App`、doc コメント、コンストラクタ `New` | ルートの doc の末尾にメソッドの所在を書く（下記） |
| `go doc fastapi.App.Build` | 表示される | 失敗する（`no method or field App.Build`） | `go doc github.com/shibuiwilliam/fastapi-go/core.App.Build` で読める |
| pkg.go.dev のルート | 全部が 1 ページ | エイリアス行（`core.App` へのリンク付き）、doc、型に属する関数（`New` は `App` の下に並ぶ）。メソッドとフィールドは出ない（`golang.org/x/net/context` の `type Context = context.Context` と同じ表示） | リンク先が**公開パッケージ `core` のページ**で、メソッドとフィールドがそこに出る（L-1 の目的）。ページの doc の質は §4.3 の規則で保つ |
| gopls の補完・ホバー・定義へ移動 | — | 変わらない（メソッドは定義側の doc で出る）。関数の「定義へ移動」はラッパを 1 回経由する | なし |
| フレームワークのメッセージの型名 | `fastapi.Cleanup` | `reflectx.TypeString` で `fastapi.Cleanup` のまま | §3.5 の T4 |
| 利用者のコードの `%T`・`reflect.Type.String()` | `*fastapi.App` | `*core.App`（`reflect` はパッケージ名で表示するので変えられない） | `core` は短く、意味が分かる名前にした（§3.1） |
| スタックトレース | `…/fastapi-go.(*App).ServeHTTP` | `…/fastapi-go/core.(*App).ServeHTTP` | なし（ルートのラッパはインライン展開されて出ない） |

- 生成するエイリアスの doc コメントは、実装側の型の doc を写す。メソッドを持つ型には末尾に `// See [core.App] for the methods.` の 1 行を足す（doc リンクは pkg.go.dev で `core` のページに飛ぶ）。
- `doc.go` に、パッケージの構成（どの型がどの `core/...` パッケージにあるか）、メソッドの godoc の読み方、「`core/...` は import しない」という注意を書く。
- 例外: `NoMatchFoundError` / `PathParamError` は既存の `internal/routing` の型のエイリアスなので、`Error()` だけは internal のページに出る（メソッドは `Error()` だけなので移さない）。

### 2.3 ルートのファイル構成（L-2 で決定）

| ファイル | 種類 | 内容（定義元） | 見積もり |
|---|---|---|---:|
| `doc.go` | 手書き | パッケージ文書（概要、構成、メソッドの godoc の所在、`core/...` を import しない注意、FastAPI との名前の対応）と `//go:generate go run ./tools/facadegen` | 70 行 |
| `app.go` | 生成 | `App`、`New`、`APIRouter`、`NewRouter`、`Registrar`、`RouteContext`、`Get`〜`Trace`・`APIRoute`・`WebSocketRoute`、オプションの interface 7 種と各オプション関数・`ResponseSpec`、`LifespanFunc`、`ShutdownFunc`、`Middleware`、`HTTPMiddleware`、`CallNext`、`JSONableEncoder`、`Opt`（`core`） | 490 行 |
| `di.go` | 生成 | `Scope` と定数、`Cleanup`、`ResolveHook`、`CleanupHook`、`Dependency`、`Dep`、`Security`、`DepOption`、`UseCache`、`DepScope`、`SecurityScopes`、`ProvideOption`、`ProvideScope`、`ProvideMaxConcurrency`、`Concurrent`（`core/di`）、`Provide` 系・`Override` 系・`ClearOverride`、`SecurityScheme`、`SecuritySchemeObject`（`core`） | 170 行 |
| `requests.go` | 生成 | `Request`、`NewRequest`、`HTTPConnection`、`WebSocket` と関連の型・オプション・定数、`IterJSON`、`ErrStreamConsumed` ほか（`core`）、`Headers`・`QueryParams`・`FormData`・`URL`・`URLPath`・`UploadFile` ほか（`core/datastructures`）、`ErrClientDisconnect`（`core/responses`） | 280 行 |
| `responses.go` | 生成 | `Responder` と各レスポンスクラス、ストリーム用アダプタ、Cookie、`BackgroundTasks`、`BackgroundError`（`core/responses`）、例外の型（`core/exceptions`）、`ExceptionHandler`・`StatusExceptionHandler`・`HTTPExceptionHandler`・`RequestValidationExceptionHandler`（`core`） | 315 行 |

- ルートにテストファイルは置かない。godoc の例（`Example…`）は `core/...` の外部テスト（`package core_test` など）に置く。外部テストはルート `fastapi` を import できる（ルートが `core` を import していても循環にならない）ので、例は利用者と同じく `fastapi.New` などで書く（§4.3）。
- 行数は現状の doc コメントの量からの見積もりである。

### 2.4 ファサードの生成と検査（`tools/facadegen`）

手書きにすると、約 200 の宣言の doc コメントを実装側と二重に持つことになり、すぐにずれる。生成にして、doc コメントの正は実装側に置く。公開 API を明示の一覧で管理するのは、Go 本体が `api/go1.*.txt` で標準ライブラリの公開 API を管理しているのと同じ考え方である。

- 置き場所: `tools/facadegen/`（`main.go`、`main_test.go`、一覧 `api.txt`、公開面のスナップショット `surface.txt`）。標準ライブラリのみ（`go/parser`、`go/ast`、`go/doc`、`go/printer`、`go/format`）。`go test ./...` の対象になる。
- 一覧 `api.txt` の書式（ルートに出すものだけを並べる）:

  ```
  # The public API of package fastapi (the module root). docs/design/layout.md §2.4.
  # "[file.go]" starts a generated root file. Each following line is
  # "<package directory relative to the module> <Name> ...". Declarations are
  # emitted in the listed order. A type entry also emits the constants that
  # go/doc associates with the type (Scope brings ScopeFunction, ...).
  [app.go]
  core App New APIRouter NewRouter Registrar RouteContext
  core Get Post Put Patch Delete Head Options Trace APIRoute WebSocketRoute
  ...
  [di.go]
  core/di Scope Cleanup ResolveHook CleanupHook Dependency Dep Security ...
  core Provide ProvideWithCleanup ProvideValue ProvideSecurity Override ...
  ...
  ```

- 生成の規則:
  - 先頭に `// Code generated by tools/facadegen from tools/facadegen/api.txt. DO NOT EDIT.`（golangci-lint は `exclusions.generated: lax` で対象外にする。gopls は編集時に警告する）。
  - 型: `type X = pkg.X`（型パラメータと制約は写す）。メソッドを持つ型には §2.2 の 1 行を足す。
  - 関数: 引数名・可変長・結果を写し、本体は `return pkg.F[T…](args…)`。名前のない引数・`_` には `p0`、`p1` … を付ける。引数名が import したパッケージ名（`core`、`di`、`responses` …）と衝突したら引数名を変える（今の API には衝突は無い）。
  - 定数: ソースの `const ( … )` ブロック単位で `const X = pkg.X` を並べる（ブロックの doc を写す）。変数: `var X = pkg.X`。
  - import はパッケージ名で行う。出力は `go/format` で整形し、同じ入力から常に同じバイト列を出す。ビルドタグ付きのファイルも読む（公開 API はプラットフォームに依存させない）。
- 検査（`go test ./tools/facadegen`。`go run ./tools/facadegen -check` は同じ検査をテストなしで行い、`make verify` と `scripts/verify-quick` から呼ぶ。§5.5）:
  1. **生成物の一致**: 生成結果がルートの生成ファイルとバイト単位で一致する。
  2. **ルートのファイルの制限**: ルートの `*.go` が `doc.go` と一覧の生成ファイル 4 個だけである（`_test.go` も不可）。手書きのファイルを足すとテストが落ちる。
  3. **公開識別子の分類**: 公開の実装パッケージ（`core`、`core/datastructures`、`core/responses`、`core/exceptions`、`core/di`）の公開トップレベル識別子は、`api.txt` にあるか、`//fastapi:internal` が付いているかのどちらか**ちょうど一方**である。`core` に `//fastapi:internal` を置いてよいのは、ファイル名が `export.go` または `export_*.go`（`export_ext.go` など）のときだけである（G-4。拡張パッケージ `graphql/`・`grpcx/` が REST と同じ DI のエンジンを使うための橋。§3.4・§4.2）。それ以外のファイルに置くと違反になる（`exporter.go` のようにファイル名が似ているだけのものも不可）。
  4. **公開面のスナップショット**: 上の 5 パッケージの公開面（公開のトップレベル宣言、公開型の公開フィールドと公開メソッドのシグネチャ、`//fastapi:internal` の印）を `surface.txt` に書き出したものと一致する。ルートが再公開する型にメソッドやフィールドを足すと、それが利用者向けの API の追加として差分に現れる（レビューで見落とさないため）。
- 公開 API を足す手順: 実装パッケージに doc 付きで書く → `api.txt` に 1 行足す → `make generate`（`schema` の生成の後にルート）（ルートの生成ファイルと `surface.txt` が更新される）→ 3 つを一緒にコミットする。api.md・`examples/` の更新は従来どおり（CLAUDE.md §14）。

### 2.5 却下した案

| 案 | 却下の理由 |
|---|---|
| ルートのファイルを整理するだけ（パッケージは分けない） | ユーザー指示（ルートの Go ファイルを最小に）を満たさない |
| 主要な公開型（`App`、`APIRouter`、`Request`、`WebSocket`、レスポンス）だけルートに定義して残す | §1.4 の循環のため、`Request` を使う束縛・DI・パイプラインもルートに残る。ルートに約 25 ファイル・9,000 行が残る |
| ルートに薄いハンドル型（`type Request struct{ r *core.Request }`）を定義し、全メソッドを委譲する | 約 150 のメソッドの二重定義。リクエストごとにハンドルの割り当てが増える。`Request.App()` などで内側と外側の対応表が要る。性能目標（CLAUDE.md §1）に反する |
| 実装をすべて `internal/` に置く（初版の推奨） | L-1 でユーザーが公開サブパッケージを選んだ（pkg.go.dev は internal パッケージも描画するが、公開ページとして読めることを優先した） |
| 公開 API の形を変える（`fastapi.JSONResponse` を `responses.JSONResponse` にするなど） | タスクの制約（公開 API を維持）に反する。必要なら P13-07（API レビュー）で別途判断する |
| ファサードを手書きする | doc コメントの二重管理（§2.4） |
| 一覧を持たず、`core/...` の公開識別子を全部再公開する（層間用には印を付ける） | 印の付け忘れが公開 API の漏れになる（既定が「公開」）。一覧と印の両方を持ち、検査 3 で矛盾を防ぐ方が安全 |

---

## 3. 公開実装パッケージの配置と層

### 3.1 親ディレクトリの名前と構成

トップレベルのディレクトリは 1 つだけ増やす（`core/`）。候補の比較:

| 候補 | 利用者から見える形 | 評価 |
|---|---|---|
| **`core/`。親ディレクトリが最上位の実装パッケージ `core` を兼ね、下位の層をサブディレクトリに置く**（推奨・採用） | `type App = core.App`、`core/responses`、`core/di` | 短く、「フレームワークの中核の実装」という意味が伝わる。上位のパッケージがサブディレクトリの下位パッケージを import する形は標準ライブラリにも前例がある（`image` → `image/color`）。ルートの生成ファイルの引数名 `app *App` と衝突しない |
| `core/` をディレクトリだけにし、最上位を `core/app` にする | `type App = app.App` | `core/` の一覧がサブディレクトリだけになり見通しはよい。しかしパッケージ名 `app` が、ファサードの 7 関数（`Override`、`ExceptionHandler` ほか）の引数名 `app *App` と利用者のコードの変数名 `app` に衝突し、引数名の変更か import の別名が要る。`app.App` は名前が重複する |
| `impl/` | `type App = impl.App` | 「実装」であることは明確だが、Go では珍しい名前で、エイリアス行が読みにくい |
| `pkg/` | `pkg/app` | Go コミュニティで推奨されない慣習（名前に意味がない） |
| `framework/` | `framework.App` | 長い |
| `fastapi/`（入れ子） | `fastapi-go/fastapi` | ルートと同じパッケージ名で紛らわしい |
| `starlette/` と `fastapi/` の 2 つに分ける | — | §1.4 の循環（App ↔ Request）で成立しない |

`core/` の中は、最上位パッケージ `core` のファイル（約 30 個。接頭辞 `app_`、`route_`、`pipeline_`、`request`、`websocket` で群を保つ）と、サブディレクトリ 4 個（`datastructures/`、`responses/`、`exceptions/`、`di/`）になる。GitHub の一覧ではサブディレクトリが先に並ぶので、層の構成が先に見える。

### 3.2 パッケージ一覧

推奨（L-5 = エンジン部分は `internal/`）の配置。層は下から L0〜L6 で、上の層は下のどの層を import してもよく、下の層は上を import しない。

| import パス（`github.com/shibuiwilliam/fastapi-go` からの相対） | パッケージ名 | 種別 | 層 | 責務 | ルートが再公開する識別子 | 依存先（本モジュール内） |
|---|---|---|---|---|---|---|
| `.`（ルート） | `fastapi` | 公開 API | L6 | ファサード | — | `core`、`core/datastructures`、`core/responses`、`core/exceptions`、`core/di`、`schema`、`openapi` |
| `core` | `core` | 公開・実装 | L5 | App、APIRouter、Registrar、オプションと設定、ルート登録・解決・include・Mount/Host、Request、WebSocket、HTTPConnection、パイプライン、lifespan、ミドルウェア層、例外ハンドラ、`Provide` / `Override` 系、`SecurityScheme`、`JSONableEncoder` | 約 115 | 下のすべて |
| `internal/depgraph` | `depgraph` | 内部 | L4 | プロバイダ、override 表、依存グラフのコンパイル、プロバイダ不足の検査（FastAPI の `solve_dependencies` の準備側） | 0 | `core/di`、`internal/params`、`internal/reflectx`（実績。`core/exceptions` は import しない） |
| `internal/dispatch`（任意） | `dispatch` | 内部 | L4 | リクエスト時のルータ（FULL → 405 → 307 → 404）、Mount への入り方、URL の逆引き | 0 | `internal/conninfo`、`core/responses`、`core/datastructures`、`internal/routing` |
| `internal/params` | `params` | 内部 | L3 | 入力 struct の解析（Dependant）、パス・クエリ・ヘッダ・Cookie・body の束縛、特殊型の注入 | 0 | `internal/conninfo`、`core/datastructures`、`core/responses`、`core/exceptions`、`core/di`、`schema`、`internal/reflectx`、`internal/jsonx` |
| `internal/conninfo` | `conninfo` | 内部 | L2 | 接続ごとの情報（ASGI の scope。app、state、root path、パスパラメータ、form の上限、proxy で上書きされる scheme / client / server）と URL の導出 | 0 | `core/datastructures`、`internal/urlx` |
| `core/datastructures` | `datastructures` | 公開・実装 | L1 | `Headers`、`QueryParams`、`FormData`、`FormItem`、`KeyValue`、`State`、`Address`、`URL`、`URLReplace`、`URLPath`、`UploadFile`（Starlette の `datastructures.py`） | 24 | `internal/urlx`、`internal/routing` |
| `core/responses` | `responses` | 公開・実装 | L1 | `Responder` と各レスポンスクラス、FileResponse、StreamingResponse、ストリーム用アダプタ、Cookie、`BackgroundTasks`、`BackgroundError`、`ErrClientDisconnect`（Starlette の `responses.py`・`background.py`） | 41 | `internal/respx`、`internal/afterresp`、`internal/jsonx`、`schema` |
| `core/exceptions` | `exceptions` | 公開・実装 | L1 | `HTTPException`、`WebSocketException`、`EndpointContext`、`RequestValidationError`、`WebSocketRequestValidationError`、`ResponseValidationError`、`DependencyScopeError`、`BuildError`（FastAPI の `exceptions.py`） | 10 | `schema` |
| `core/di` | `di` | 公開・実装 | L1 | DI の宣言型: `Scope` と定数、`Cleanup`、`ResolveHook`、`CleanupHook`、`Dependency`、`Dep`、`Security`、`DepOption`、`UseCache`、`DepScope`、`SecurityScopes`、`ProvideOption`、`ProvideScope`、`ProvideMaxConcurrency`、`Concurrent`（FastAPI の `params.py` の `Depends` / `Security`） | 約 20 | なし |
| `schema`、`openapi`（既存） | — | 公開 | L0 | 検証・JSON Schema / OpenAPI モデル | — | `internal/jsonx` ほか |
| `internal/{jsonx, urlx, reflectx, routing, respx, srverr, afterresp, wsproto, multipart, exitstack}`（既存） | — | 内部 | L0 | 部品 | — | — |

- 初版で `di` にまとめていたものは 2 つに分けた。宣言型（公開。ルートが再公開する）は `core/di`、グラフとプロバイダ（ルートが再公開する型を持たない）は `internal/depgraph` である。こうすると、`params` がフックの型と `SecurityScopes` を直接 import できる（初版の T5 の構造的な判定が要らない）。公開パッケージに出す層間用の識別子も、`Dependency` と `ProvideOption` のアクセサ数個で済む。名前を `depgraph` にしたのは、`core/di` と同じ名前になって import に別名が要るのを避けるためである。
- `Provide` 系・`Override` 系・`ProvideSecurity`・`SecurityScheme` は `core` に置く（`Registrar` / `App` / `HTTPConnection` が要るため）。プロバイダの構築（`newFuncProvider[In, T]` など）は `internal/depgraph` に置き、`core` の `Provide` がそれを呼ぶ。
- **L-5 で「エンジン部分も公開」を選んだ場合**は、`internal/conninfo` → `core/conninfo`、`internal/params` → `core/params`、`internal/depgraph` → `core/depgraph`、`internal/dispatch` → `core/dispatch` と読み替える。層も依存の向きも同じである。層間用の公開識別子（§4.2 の約 125 個）にはすべて `//fastapi:internal` を付け、検査 3・4 の対象に入れる。

- **実績（S5 後）**: `internal/depgraph` が実際に import するのは `core/di`・`internal/params`・`internal/reflectx` である（`core/exceptions` は import しない）。`internal/reflectx` は上の表に書いていなかった。`internal/dispatch`（S6）は未実施で、`dispatch.go`・`url_path.go`・`mount.go` は `core/` に残っている（`core/dispatch.go`、`core/url_path.go`、`core/mount.go`）。

### 3.3 層の図

```
   利用者のコード、examples/、security/、middleware/、staticfiles/、templating/、fastapitest/ …
                       │  import するのはルートだけ（core/... の import は depguard で禁止）
                       ▼
  L6  fastapi（ルート） ......... doc.go + 生成ファイル 4 個（型エイリアス・関数ラッパ・定数・変数）
                       │
                       ▼
  L5  core ［公開・実装］ ......... App, APIRouter, Registrar, オプション, ルート登録・解決・include・Mount,
                                    Request, WebSocket, HTTPConnection, パイプライン, lifespan, 例外ハンドラ,
                                    Provide / Override 系, SecurityScheme
              │                                            │
              ▼                                            ▼
  L4  internal/depgraph ［内部］                  internal/dispatch ［内部・任意］
      プロバイダ, override, グラフ                  リクエスト時のルータ, URL 逆引き
              │                                            │
              ▼                                            │
  L3  internal/params ［内部］                              │
      入力 struct の解析, 束縛                             │
              │                                            │
              ▼                                            ▼
  L2  internal/conninfo ［内部］ ...... 接続ごとの情報（ASGI の scope 相当）
              │
              ▼
  L1  core/datastructures   core/responses   core/exceptions   core/di      ［公開・実装］
              │
              ▼
  L0  schema/  openapi/ ［公開・独立］   internal/{jsonx, urlx, reflectx, routing, respx,
                                                  srverr, afterresp, wsproto, multipart, exitstack}
```

図の矢印は主な依存だけを示す（例えば `core` は `params`・`conninfo`・L1 を直接 import する）。公開と内部の層が交互に並ぶが、Go の `internal` の規則（モジュールのルート直下の `internal/` はモジュール内のどのパッケージからも import できる）の範囲に収まる。循環はコンパイラが拒否するので、層はコンパイルで強制される。

### 3.4 既存の公開パッケージとの関係

| パッケージ | `core` から見た位置 | 関係 |
|---|---|---|
| `schema/`、`openapi/` | 下（L0） | `core/...` が import する（`schema.Opt`、`openapi.Contact` など）。`schema` / `openapi` は `core/...` もルートも import しない（独立に使える公開パッケージのまま） |
| `security/`、`middleware/`、`staticfiles/`、`templating/` | 上（ルートの利用者） | ルート `fastapi` だけを import する（シグネチャに `fastapi.Responder` などが現れ、利用者もその名前で読む）。`core/...` の import は depguard で禁止する |
| `fastapitest/`、`uvicorn/`、`settings/` | 横（独立） | 今どおりルートを import しない（`fastapitest` と `uvicorn` は `internal/srverr` などの橋渡しの部品だけを使う）。`core/...` の import は depguard で禁止する |
| `graphql/`、`grpcx/` | 上 | REST と同じ DI・検証のエンジンを **core の橋**（`core/export_ext.go` の `ExtInputs` / `ExtSession` など。`//fastapi:internal`）で使う（G-4。graphql.md §8.5.2、grpc.md §9.2.3）。`core` と `core/...` は直接 import しない。例外は橋を使うファイルだけで、`bridge.go` と `bridge_*.go`（各パッケージとその下の `internal/…` のどこにあってもよい）に限って `core`（`core/...` は不可）を import してよく、使えるのは `export*.go` で `//fastapi:internal` が付いた識別子だけである。これは depguard（`.golangci.yml` の `graphql`・`graphql-bridge`・`grpcx`・`grpcx-bridge` の規則。deny が allow に勝つ）と `core` のテスト `TestExtensionsUseOnlyTheBridge`（識別子まで検査する）で保証する。`internal/params`・`internal/depgraph`・`internal/reflectx` などの `internal/…` は import してよい（同じモジュールなので使える） |
| `telemetry/`、`cmd/fastapi-go/` | 上 | `core/di`・`internal/params`・`internal/depgraph` を直接 import してよい（同じモジュールなので `internal` も使える）。depguard の禁止の対象外 |
| `internal/routing` と `internal/dispatch` | 下 / 同じ層 | `internal/routing` はパスのコンパイル・convertor・マッチの部品で、フレームワークの型に依存しない。`internal/dispatch` は App レベルの意味論で、`conninfo`・`core/responses` に依存する。名前の衝突はない |

- 将来の制約: `core` は `staticfiles`（ルートを import する）を import できない。P7-08（`app.Frontend()`）で共有したい部分は `internal/` に切り出すか、`staticfiles` 側に関数を置く。P4-02（OpenAPI の生成器）は、`core` が組み立てたルートの記述を受け取る `internal/openapigen` に置くか `core` に置くかを P4-02 で決める（`openapigen` は `core` を import しない）。

### 3.5 境界の作り方（規則）

| 規則 | 内容 | 適用する箇所 |
|---|---|---|
| T1 公開型の内部はアクセサで渡す | ルートが再公開する型には、内部用の公開メソッド・公開フィールドを足さない。別パッケージから未公開メンバーが要るときは、定義パッケージの `export.go` に公開**関数**を置き、`//fastapi:internal` を付ける（§4.2）。例: `datastructures.HeaderItems(h Headers) []KeyValue`、`responses.Tasks(b *BackgroundTasks)`、`di.SpecOf(d Dependency) DependencySpec`、`di.ProvideSettings(opts []ProvideOption) ProvideConfig` | `core/datastructures`、`core/responses`、`core/di` |
| T2 上向きの参照は any・小さな interface・関数値で切る | `conninfo.Info.App any`（`Request.App()` が `*App` に型アサーションする）、`conninfo.Info.Route any`、`params.Request` interface（`*core.Request` の既存の公開メソッド `HTTPRequest`、`Headers`、`QueryParams`、`CookieMap`、`FormData`、`BodyBytes` だけで満たす。公開メソッドは増やさない）。注入値の `Request` / `WebSocket` / `HTTPConnection` は `any` で受ける（`reflect.Value.Set` は interface 型のフィールドにも具体型を代入できる） | `internal/conninfo`、`internal/params`、`internal/dispatch` |
| T3 上位の設定は引数の struct で渡す | DI のグラフのコンパイルが読んでいる `resolvedRoute` / `routeEntry` / `commonConfig` のフィールドと `App.overrides`・`APIRouter.providers` は、`core` が `depgraph.Route`（`InType`、`Dependant`、`Dependencies`、`Parallel`、`StrictContentType`、`Label`、プロバイダの連鎖、override 表）に詰めて渡す。`App` のメソッドだった `compileGraph` / `checkDependencies` / `chainOfRoute` は `depgraph` の関数になる。セキュリティのプロバイダには、`core` が `SecurityScheme[T]` から作る認証のクロージャを渡す | `internal/depgraph`、`internal/dispatch` |
| T4 フレームワークのメッセージの型名は `reflectx.TypeString` | `reflect.Type.String()` と同じ形で、パッケージパスが本モジュールの `core`・`core/…`・`internal/…` の名前付き型を `fastapi.X` と表示する関数を `internal/reflectx` に置く（ポインタ・スライス・配列・map は再帰的に組み立てる）。Build エラーや panic の文言で型を表示する箇所はこれを使う（`%T` を使わない）。利用者のパッケージ（`core` という名前でもよい）を書き換えないよう、文字列置換ではなくパッケージパスで判定する。利用者のコードの `%T` は変えられない（§2.2） | `core`、`internal/depgraph`、`internal/params` |
| T5 層間用の小さな関数の置き場所 | 結合したエラーを平らにする `flatten` は `internal/params` に `FlattenErrors` として置き、`core` と `depgraph` もそれを使う（公開パッケージには置かない）。`ptr` などの 1 行の汎用関数は各パッケージに複製してよい | `internal/params` ほか |
| T6 注入型の判定を所在に追従させる | `internal/reflectx` の `RootPkg` を、型ごとのパッケージパスの表に変える（`*Request` / `*WebSocket` / `HTTPConnection` は `core`、`*Response` / `*BackgroundTasks` は `core/responses`、`SecurityScopes` は `core/di`）。`core` のテストで `reflectx.DefaultInject(reflect.TypeFor[*Request]()) == reflectx.InjectRequest` など 6 型を検査し、型を移して表を直し忘れたら落ちるようにする | `internal/reflectx`、`core` |

- **実績（T3・T2、P2-24 後）**: `depgraph.Route` は `Label`・`Raw`・`InType`・`Dependant`・`Dependencies`・`StrictContentType`・`ParallelDependencies`・`Chain`・`Overrides` を持つ plain value の struct である（`internal/depgraph/graph.go`）。`SecurityScheme` は `Value`・`Describe`・`Authenticate`（閉包）を持つ struct である（`internal/depgraph/provider.go`）。`App.compileGraph` は `depgraph.CompileGraph` になり、`App.depRoute` が `Route` に詰める（`core/di_graph.go`）。`App.checkDependencies` と `App.chainOfRoute` は `core/di_graph.go` に `App` のメソッドとして残り、前者は `depgraph.Check` を呼ぶ。チェーンの組み立ては `core` に残る。

### 3.6 新しいコードの置き場所

| 追加するもの | 置き場所 |
|---|---|
| 公開 API | 定義元のパッケージ（`core` か `core/...`）に doc 付きで書き、`tools/facadegen/api.txt` に足して `make generate`（`schema` の生成の後にルート）（§2.4） |
| App・ルータ・オプション・ルート登録 | `core` |
| Request / WebSocket のメソッド、form の解析 | `core`（`request*.go`、`websocket.go`）。プロトコルは `internal/wsproto`・`internal/multipart` |
| レスポンスクラス、SSE / JSONL の書き出し | `core/responses`（ルートの返り値からの選択はパイプライン = `core`） |
| 例外の型 / 例外ハンドラ | `core/exceptions` / `core` |
| DI の宣言（新しいオプションなど） / DI の機能（P3-03 ソルバ、P3-07 override、P3-08 max_concurrency、P3-09 並列解決） | `core/di` / グラフとプロバイダは `internal/depgraph`、`*Request` が要る部分（注入、リクエストスコープ）は `core` のパイプライン |
| パラメータ・body・form の束縛（P5-01、P5-02 の body limit の判定） | `internal/params`（制限値の保持は `internal/conninfo`、読み取りは `core` の `Request`） |
| URL・ヘッダなどの値型 | `core/datastructures` |
| 層間で受け渡す関数 | 受け渡す元が公開パッケージなら、その `export.go` に置いて `//fastapi:internal` を付ける。内部パッケージなら普通に公開する |

---

## 4. 公開実装パッケージ化の帰結

### 4.1 安定性の方針（「実装パッケージ」の明記）

Go の慣習では、`internal` でないパッケージの公開識別子は公開 API とみなされる。`core/...` は利用者が import しないことを前提にした実装パッケージなので、次の 4 か所（1〜4）で明記し、リポジトリ内では機械的に強制する（5）。

1. **各パッケージの `doc.go`**（英語。雛形）:

   ```go
   // Package responses implements the response classes of package fastapi
   // (github.com/shibuiwilliam/fastapi-go), after Starlette's responses.py and
   // background.py.
   //
   // This is an implementation package. Do not import it: import
   // github.com/shibuiwilliam/fastapi-go, which re-exports the API under the same
   // names (fastapi.JSONResponse is the same type as JSONResponse). The package
   // has no compatibility guarantee; identifiers in export.go exist only for the
   // framework's own packages and may change at any time.
   package responses
   ```

2. **ルートの `doc.go`**: 「型の定義とメソッドの doc は `core/...` にあるが、import するのは本パッケージだけ」と書く。
3. **`docs/design/api.md`** の冒頭と §2（§7.4 の差分案）。
4. **`README.md`**（§7.5 の差分案）。
5. **強制**: リポジトリ内の利用者側のパッケージが `core/...` を import しないよう、`.golangci.yml` の depguard に規則を足す（§7.6）。対象は `security/`、`middleware/`、`staticfiles/`、`templating/`、`fastapitest/`、`settings/`、`uvicorn/`、`examples/`、`compat/` である。`graphql/`・`grpcx/`・`telemetry/`・`cmd/` はエンジンを使うので対象外。

semver の扱い: `core/...` の変更はリリースノートで「実装パッケージの変更」と分けて書き、互換性を壊してもメジャーバージョンを上げる理由にしない。ルート `fastapi` の公開 API だけが互換性の対象である（P13-07・P13-08 で CHANGELOG の書き方に反映する）。

### 4.2 層間の受け渡しと公開識別子の数

ファイルを分けると、未公開だった識別子の一部を公開にする必要がある。公開パッケージで公開にすると、それも import できる API になる。さらに、ルートが再公開する型に公開メソッドを足すと、エイリアス経由で利用者に見えてしまう。受け渡しの方法を比べた。

| 方法 | 内容 | 評価 |
|---|---|---|
| A. アクセサ関数 + 印（**推奨**） | 定義パッケージの `export.go` に公開関数（と、必要なら受け渡し用の小さな struct）を置く。doc の最初の文に「フレームワーク内部用で公開 API ではない」と書き、doc コメントの最後の行に `//fastapi:internal` を付ける。この行は Go 1.19 以降の指示行の形（`//word:word`）なので godoc には表示されない | 公開型のメソッド集合が変わらない。`facadegen` の検査 3 で分類を機械的に確かめられる。`export.go` にまとまるので、読む人にも分かる |
| B. 内部用の窓口の変数（例: `var Internal internalAPI`。未公開型のメソッドとして関数を生やす） | pkg.go.dev には変数 1 行しか出ない | 未公開型のメソッドの doc が pkg.go.dev に出ないので、保守する人も読みにくい。変数が代入可能。受け渡す型（`Outgoing` など）は結局公開が要る |
| C. `// Deprecated:` を付ける | pkg.go.dev では折りたたまれる | 「非推奨」は意味が違い、利用者を誤解させる。自分たちのコードの呼び出しにも staticcheck（SA1019）の警告と gopls の取り消し線が出る |
| D. そもそも `internal/` に置く | ルートが再公開する型を持たないパッケージ（エンジン）を `internal/` に置く | 層間用の識別子の大半（エンジンの型とフィールド）が公開されなくなる。**推奨案では A と併用する（L-5）** |

公開識別子の数の見積もり（重複を除く。付録 A の計測による）:

| 案 | ルートの公開識別子 | import できる公開パッケージにある、層間用の公開識別子 | `internal/` にある層間用の公開識別子 |
|---|---:|---:|---:|
| 初版（実装をすべて `internal/`） | 205 | 0 | 約 140 |
| **推奨（L-1 + L-5 = API を持つ層だけ `core/`、エンジンは `internal/`）** | 205 | **約 14**（`core/datastructures` 5、`core/responses` 5、`core/di` 4。`core/exceptions` は 0。`core` は P10-11 の拡張の橋 7 個だけ。ルートは再公開しない） | 約 125（`params` 49、`conninfo` 35、`depgraph` 約 20、`dispatch` 20） |
| すべて `core/...`（L-5 で「公開」を選んだ場合） | 205 | 約 140 | 0 |

- **実測（P2-22〜P2-24 後）**: 公開化した識別子の数は `internal/conninfo` 48、`internal/params` 約 68、`internal/depgraph` 約 44 である（上の見積は 35・49・約 20 で、3 つとも上回った）。
- どの公開案でも、ルートの 205 識別子は `core/...` からも import できる（同じ型に 2 つの import パスがある）。これは L-1 の選択に伴うもので、§4.1 の方針と depguard で扱う。
- 推奨案の層間用の識別子の内訳（すべて `export.go`、`//fastapi:internal` 付き）:
  - `core/datastructures`: `HeaderItems`、`QueryItems`、`FormItems`（複製しない読み取り用）、`HeadersFromRequest`（Host と Transfer-Encoding を含めて作る。現在の `headersFromHTTP`）、`NewURLPath`。`URL` の内部の文字列は `URL.String()` で足り、分割は `urlx.Split(u.String())` で足りるのでアクセサは要らない。
  - `core/responses`: `Outgoing`（受け渡し用の struct。フィールド 6 個）、`WriteOut`、`RunBackground`、`MediaTypeHeader`、`Tasks`。
  - `core/di`: `SpecOf` と `DependencySpec`（`Dependency` の型・scopes・use_cache・scope）、`ProvideSettings` と `ProvideConfig`（`ProvideOption` を適用した結果）。
  - `core`（P10-11、G-4）: `export_ext.go` の拡張の橋。`ExtEntry`・`ExtSpec`・`ExtInputs`・`NewExtInputs`・`WithExtInputs`・`ExtSession`（とそのメソッド `Solve`・`EndFunction`・`End`・`Finish`）・`NewExtSession` の 7 個。ルート `fastapi` は再公開しない。実装は `ext_*.go`（印は付けない）。これは検査 3 の「`core` には印を置かない」の唯一の例外で、ファイル名が `export.go` / `export_*.go` のものに限る。橋を使ってよいのは `graphql/`・`grpcx/` の `bridge*.go` だけである（§3.4）。gRPC の追加（P11-11。実装済み）は `export_ext_protocol.go` と `export_ext.go` に足した: `ExtProtocol`・`UseExtProtocol`・`AttachExtInputs`（識別子 3 個）、`ExtSpec.Owned` と `ExtSession.SolveInto`（メンバー）。公開 API は `(*App).RequiresHTTP2` だけ。

### 4.3 godoc の質の規則（`core/...` のページ）

エイリアス行のリンク先が `core/...` の公開ページになるので、利用者はメソッドの説明をそこで読む。次の規則で質を保つ。

1. **パッケージの `doc.go`**: §4.1 の雛形に従い、責務、対応する Starlette / FastAPI のモジュール、「import しない。ルートが同じ名前で再公開している」、`export.go` の意味を書く。
2. **すべての公開識別子に doc コメント**（型、関数、メソッド、利用者が触る公開フィールド）。名前で始め、対応する FastAPI / Starlette の名前を括弧で書く（既存の規約）。revive の `exported` 規則（`.golangci.yml` で有効）が全パッケージで検査する。
3. **メソッドの doc は自己完結させる。** 利用者はルートのページからメソッドだけを見に来るので、型の doc や他のページを前提にしない。
4. **型の doc はルートにも写される。** 「このパッケージ」「core では」のような所在に依存する言い回しを避け、ルートでも `core` でも通じる文にする。
5. **doc リンク**: 同じパッケージは `[Request]`、他の実装パッケージは `[responses.JSONResponse]` と書く（両方とも同じ型なので、`fastapi.X` と書く必要はない）。コード例の中だけは、利用者と同じく `fastapi.` で書く。
6. **godoc の例**は `core/...` の外部テスト（`package core_test` など）に置き、ルート `fastapi` を import して書く（`ExampleApp_IncludeRouter` は `core` のページの `App.IncludeRouter` の下に出る）。ルートにはテストを置かない（L-2）ので、ルートの `doc.go` には短いコードの断片を本文に書く。
7. **層間用の識別子**は §4.2 の A の形（`export.go`、最初の文で内部用と書く、`//fastapi:internal`）にする。
8. **レビューの観点**: 公開面のスナップショット（`surface.txt`）の差分を見て、ルートが再公開する型に意図しないメソッドやフィールドが増えていないかを確かめる。

---

## 5. 移行手順

### 5.1 段階

推奨（L-5 = エンジンは `internal/`）の場合のパス。L-5 で「公開」を選んだら、S3〜S6 の `internal/` を `core/` に読み替える（§3.2 の最後の項）。

| 段階 | 内容 | ルートの Go ファイル | `core` の行数（非テスト） | 他の作業との関係 |
|---|---|---|---:|---|
| S0 | `tools/facadegen` を作る（生成と 4 つの検査。フィクスチャで検査し、ルートは変えない） | 103 | — | 並行してよい（新規ディレクトリだけ） |
| S1 | ルートの実装・テスト・testdata を `core/`（パッケージ `core`）へ移し、一覧を書いてファサードを生成する | **5** | 15,500 | 排他 |
| S2 | 公開の葉を切り出す: `core/datastructures`・`core/responses`・`core/exceptions`・`core/di`（宣言型だけ） | 5 | 11,700 | 排他 |
| S3 | `internal/conninfo` を切り出す | 5 | 11,450 | 排他 |
| S4 | `internal/params` を切り出す | 5 | 9,300 | 排他 |
| S5 | `internal/depgraph` を切り出す | 5 | 7,750 | 排他 |
| S6（任意） | `internal/dispatch` を切り出す | 5 | 7,100 | 排他 |

- 実績（2026-12-23 時点）: S2〜S5 は完了した（S3 は `79ca29c`、S4 は `343678f`、S5 は `e4ecc55`）。S6 は未実施で任意である。
- **S1 でユーザー指示は満たされる。** S2 以降は実装パッケージの整理で、どこで止めても一貫した状態である。S2 を終えると、ルートが再公開するすべての型が公開ページにメソッドを持つ形になる（L-1 の目的）。
- 順序の理由:
  - S3（conninfo）を S4（params）より先にする。`params` がパスパラメータを `conninfo.Of(req.HTTPRequest())` で読めるようにするためで、リクエストごとのクロージャの割り当てを避けられる。
  - S5（depgraph）は `params` の `Dependant` を使うので S4 の後にする。
  - `core/di`（宣言型）は依存を持たない葉なので S2 に含める。
- 「排他」は、その段階のタスクだけが Go のコードを変更している状態を指す（§6 の着手条件）。

### 5.2 各段階で共通の手順と機械化

1. **着手前に、変更前の状態を記録する。**
   - テストの数: `go test -list '.*' ./... | grep -cE '^(Test|Benchmark|Fuzz|Example)'`
   - 公開識別子の名前: `go doc -all .`
   - ホットパスのベンチマーク: `go test -run='^$' -bench='^Benchmark(Hello|HelloAny|PathQuery|NestedBody|ServeHTTP|Dispatch|Bind|Request|HeadersGet|JSONResponseWrite)' -benchmem -count=6 ./... | go run ./tools/bench/benchmedian`
2. **先に名前を公開名に変えてから移す。** 境界をまたぐ未公開識別子を、移す前のパッケージの中で公開名に変える（`gopls rename -w <file>:#<offset> <NewName>`。参照も一緒に直る）。この時点でビルドは通るので、コミットを分けてもよい。公開パッケージに残るもの（§4.2 の約 14 個）は `export.go` にまとめ、印を付ける。
3. **`git mv` でファイルを移す。** 履歴を `git log --follow` で追えるようにするためである。移動と同じコミットでの内容の変更は小さく保ち、git の rename 検出（類似度 50%）を効かせる。パッケージ句も書き換える（例: `sed -i '' 's/^package core$/package params/'`）。
4. **参照に修飾子を付ける。** 移した識別子を使う側で `pkg.` を付ける。
   - `gofmt -r 'Headers -> datastructures.Headers'` は、セレクタ（`r.Headers()`）と struct のフィールド名を正しく残す。
   - ただし**同名のキーを持つ複合リテラル**（`T{Headers: h}`）は壊すので、コンパイラのエラーを見て手で直す。
   - go/types で参照を正確に修飾する使い捨てのツールを scratchpad に書いてもよい（リポジトリには入れない）。
5. **T1〜T6（§3.5）の書き換えをする。** ロジックは変えない（移動と境界の書き換えだけ）。レビューは `git diff -M --color-moved` で移動以外の差分だけを見る。
6. **ルートを生成し直す。** `tools/facadegen/api.txt` の定義元を直し、`make generate`（`schema` の生成の後にルート） でルートと `surface.txt` を作り直す。
7. **検証する。** 内容は §6 の共通の DoD。

- 実績（S3〜S5）: `gopls rename` のインストール版（0.14.2）は本モジュールを読み込めなかったので、手順 2 の参照の置換は `go/types` ベースの自前ツールで行った。

### 5.3 テストの扱い

- 規則: **テストは、それがコンパイルできる最も下のパッケージに置く。** 実装と同じパッケージでコンパイルできるならそこへ移し（内部テストのまま）、上位の API（`New`、`Get`、`*core.Request` の生成など）が要るなら `core` に残す。下位パッケージの内部テストは上位を import できない（循環になる）ためである。
- 外部テスト（`package params_test`）への書き換えはしない。未公開識別子への依存が多く、書き換えの量に見合わない。例外は godoc の例で、これは外部テストに新しく書く（§4.3）。
- 見込み:
  - S1: 45 ファイルすべてを `core/` へ移す（パッケージ句だけ変える）。
  - S2: `datastructures_test.go`・`url_test.go`・`uploadfile_test.go` は `core/datastructures` へ、`response_*_test.go` 6 個は `core/responses` へ移す。`provider_test.go` のうち DI の宣言型だけを使う部分は、切り出せれば `core/di` へ移す。他のテストファイルに定義された補助関数（`eq` など）を使っていれば、移す先に小さな複製を置く。
  - S4: `params_test.go`（解析だけ）と、`*core.Request` を使わない束縛のテストは `internal/params` へ移す。`bind_test.go`・`bind_golden_test.go` は `NewRequest(r).withConn(…)` で `*Request` を作り、`Request` の form 解析ごと検査しているので `core` に残す。
  - S5・S6: `graph_test.go`・`provider_test.go`・`dispatch_test.go` などは App を組み立てるので `core` に残す。グラフだけの単体テストを後から `depgraph` に足すのは自由。
- テストの数（手順 1 で数えたもの）は段階の前後で減らない。下位パッケージのテストが少なくなる分のカバレッジは `core` のテストが持つ（`go test -coverpkg=./core/...,./internal/... ./core` で確かめられる）。

- 実績（S4・S5）: 束縛の golden・fuzz・bench のテスト（`core/bind_golden_test.go`、`core/bind_fuzz_test.go`、`core/bind_bench_test.go`、`core/bind_test.go`）は `core` に残した。`internal/params` には `params_test.go` と `flatten_test.go` がある。`graph_test.go` と `provider_test.go`（`core`）は App を組み立てるので `core` に残した。`internal/depgraph` には `provider_test.go` と `helpers_test.go` がある。

### 5.4 testdata・golden・生成スクリプト

| 現在 | S1 | 以降 |
|---|---|---|
| `testdata/bind_golden.json.gz`、`gen_bind_golden.py` | `core/testdata/` | `core` に残る（`bind_golden_test.go` が `core` に残るため） |
| `testdata/response_golden.json.gz`、`gen_response_golden.py`（パイプラインの golden） | `core/testdata/` | 残る |
| `testdata/mount_golden.json`、`gen_mount_golden.py` | `core/testdata/` | 残る |
| `testdata/gen_file_golden.py`（Go のソース `response_file_golden_test.go` と `response_file_mime.go` を生成する） | `core/testdata/` | S2 で `core/responses/testdata/` |
| `testdata/fuzz/`（空。git の管理外） | 削除 | fuzz のコーパスは各パッケージの `testdata/fuzz/` に置く |

- 生成スクリプトの docstring にある実行方法（`cd compat/python && uv run --frozen python -I ../../testdata/gen_bind_golden.py ../../testdata/bind_golden.json.gz` など）の相対パスを、移動先（`../../core/testdata/…`）に直す。golden の中身は変わらない。
- `gen_file_golden.py` は、生成する Go ファイル（`response_file_golden_test.go`、`response_file_mime.go`）の先頭に `// Code generated by testdata/gen_file_golden.py …` と書く。実行はパッケージのディレクトリから `python3 -I testdata/gen_file_golden.py response_file_golden_test.go response_file_mime.go` で行う。
  - パスはパッケージのディレクトリからの相対なので、スクリプトと 2 ファイルを同じパッケージへ一緒に移す限り書き換えは要らない（S2 で 3 つとも `core/responses` へ移す）。
  - 移した後に再実行して、生成結果が変わらないことを確かめる。
  - `response_file_mime.go` は生成ファイルなので、golangci-lint の対象外のままである。

- 実績（S4）: `bind_golden.json.gz` と `gen_bind_golden.py` は `core/testdata/` に残った（上の表のとおり）。`core/testdata/` には bind・response・mount の golden と生成スクリプトがある。

### 5.5 docs・Makefile・lint・CI・ハーネスへの影響

| 対象 | 影響と対処 |
|---|---|
| `docs/design/api.md`、`README.md`、`docs/compat.md`、`docs/design/architecture.md`、CLAUDE.md | §7 の差分案 |
| `docs/benchmarks.md` | ベンチマークの出力の `pkg:` 行が `…/core` などに変わる。比較するときは名前で突き合わせる |
| `Makefile` | `generate`（`go generate ./...`）と `facade-check`（`go run ./tools/facadegen -check`）を足し、`verify` の先頭近くで `facade-check` を走らせる（§7.7）。`go vet ./...` は既に `verify` に入っている |
| `scripts/verify-quick` | 変更したファイルに `core/`・`tools/facadegen/`・ルートの `*.go` が含まれていれば、`go run ./tools/facadegen -check` を 1 回走らせる（§7.7）。パッケージ単位の `go vet` は既存のまま |
| `.golangci.yml` | depguard に「`core/...` を import しない」規則を足す（§7.6）。新しい `core/*` は既存の `core` 規則（`$all` → 標準ライブラリと本モジュールのみ）の対象に自動で入る。生成ファイルは `generated: lax` で対象外 |
| ハーネスの依頼文 | `--scope` の glob をルートの `pipeline*.go` などから新しいパスに変える。公開 API を変えるタスクは、ルートの生成ファイル（`*.go`。ハーネスの glob はパスの区切りごとに一致を見るので、ルート直下だけに一致する）と `tools/facadegen/api.txt`・`tools/facadegen/surface.txt` も scope に含める。例は §6 の表の下。ハーネスのコードは変更不要（glob は依頼文ごとに渡すため） |
| CI（P0-04） | 追加の手順は不要（`go test ./...` と `make verify` が生成物の一致を検査する） |

### 5.6 リスクと巻き戻し

| リスク | 対策 |
|---|---|
| テストの移し忘れ・取りこぼし | テストの数を前後で比べる（§5.2 の手順 1） |
| 型名を含むメッセージが変わる | T4。既存のテストが検出する（`provider_test.go` の `cannot provide fastapi.Cleanup` など） |
| 注入型の判定が外れる（`*Request` が注入されなくなる） | T6 の検査 |
| 境界の書き換え（any・interface）で挙動が変わる | ロジックを変えない規則、全テストと golden（束縛 2,925 件・パイプライン 93 件・Mount・FileResponse） |
| ホットパスの性能の低下（interface 呼び出し、型アサーション） | 段階の前後でベンチマークを比べる。allocs/op は同じ（hello world 8 allocs/op）、ns/op は誤差の範囲であること |
| 利用者が `core/...` を直接 import して、後の変更で壊れる | §4.1 の明記。リポジトリ内は depguard で禁止。`core/...` の変更は互換性の対象外とリリースノートに書く |
| 層間用の識別子がルートの API に漏れる・分類が崩れる | `facadegen` の検査 3・4 |
| 生成ツールの不具合 | S0 のフィクスチャのテストと、S1 で `examples/`・`security/`・`staticfiles/`・`templating/` が変更なしでコンパイルできること |
| 進行中のタスクとの衝突 | 排他の時間帯に実行する（§6） |

巻き戻し: 各段階は main 上の 1 コミット（名前の公開化を分けるなら数コミット）にする。段階の前にオーケストレータが軽量タグ（例: `pre-P2-20`）を付けておけば、`git revert <段階のコミット>` で前の配置に戻せる。後の段階は前の段階に依存するので、戻すときは新しい段階から逆順に戻す。S1 を戻すとルートに 103 ファイルが戻る。

---

## 6. 実行タスクの分割案（P2-19 以降）

すべて `agent: impl`（P2-26 は `docs`）。PLAN.md への追加と決定ログの記録はオーケストレータが行う。L-5 の結論で変わるのは P2-22〜P2-25 の移動先（`internal/…` か `core/…` か）だけである。

| ID | 内容 | deps | 規模 | 着手条件 |
|---|---|---|---|---|
| P2-19 | S0: `tools/facadegen`（生成器、検査 1〜4、`-check`）。一覧はまだ書かない | P2-18 | M | いつでもよい（`tools/facadegen/` だけを作る） |
| P2-20 | S1: ルートの実装を `core/` へ移し、一覧を書いてファサードを生成する | P2-19 | M | 排他。進行中のタスク（P2-08 パイプライン、P3-02・P1-07 の修正、P8-02、P2-12 のレビュー）がすべてコミット済み |
| P2-21 | S2: `core/datastructures`・`core/responses`・`core/exceptions`・`core/di` を切り出す | P2-20 | M | 排他。P2-20 の直後に続けて行うのがよい（P2-09 の前） |
| P2-22 | S3: `internal/conninfo` を切り出す | P2-21、L-5 | S | 排他 |
| P2-23 | S4: `internal/params` を切り出す | P2-22 | L | 排他。P5-01（form と file）より前がよい |
| P2-24 | S5: `internal/depgraph` を切り出す | P2-23 | L | 排他。P3-03（ソルバ）より前がよい |
| P2-25 | S6（任意）: `internal/dispatch` を切り出す | P2-22 | M | 排他。`core` がまだ大きいと感じたときだけ |
| P2-26 | 文書の追従（architecture.md §4、api.md の冒頭と §2.1・ファイル参照、compat.md、docs/README.md の索引、README.md）。CLAUDE.md はオーケストレータが直す | P2-20 | S | P2-20 の後。以降の段階でも表の定義元を直す |

**排他の時間帯の運用**:
- オーケストレータは、その段階のタスクを起動する前に、他の impl / test / review のタスクが動いていないことと、`git status` で Go のファイルに未コミットの変更がないことを確かめる。
- 段階のタスクが終わってコミットしたら、他のタスクを再開し、その依頼文の scope を新しいパスで作り直す。
- P2-20 と P2-21 は機械的な作業が中心なので、続けて 1 回の時間帯で行う。P2-09（例外）・P2-13（TestClient）などは、その後に新しいパスで始めるのがよい。
- P2-23・P2-24 は 2 回目の時間帯にまとめ、P3-03 以降の DI のタスクより前に済ませる。

**移行後の `--scope` の例**:

```sh
# P2-09（例外とハンドラ。S2 の後）: 例外の型、ハンドラ、パイプラインのエラー処理、公開 API の更新
./scripts/harness brief P2-09 --role impl \
  --scope 'core/exceptions/**' --scope 'core/exception_handlers*.go' --scope 'core/pipeline_error*.go' \
  --scope '*.go' --scope 'tools/facadegen/api.txt' --scope 'tools/facadegen/surface.txt'
# P3-03（ソルバ。S5 の後）: グラフの実行と、*Request が要る注入（公開 API は変えない）
./scripts/harness brief P3-03 --role impl \
  --scope 'internal/depgraph/**' --scope 'core/pipeline*.go' --scope 'core/*_test.go'
```

**共通の DoD**（各段階）:
- `go build ./... && go vet ./... && go test -race ./... && golangci-lint run ./...` が通る。`go run ./tools/facadegen -check` が通る（生成物の一致、ルートのファイルの制限、公開識別子の分類、公開面のスナップショット）。
- ルートの公開識別子の名前の集合が段階の前後で同じである。`go doc -all .` の `func` / `type` / `const` / `var` の名前で比べる（宣言の形は `type X struct{…}` から `type X = core.X` に変わるので、名前だけを比べる）。
- `examples/`・`security/`・`staticfiles/`・`templating/` を変更せずにコンパイルできる。
- テストの数が減っていない。ホットパスのベンチマークの allocs/op が同じである。
- 移動以外のロジックの変更がない（レビューで `git diff -M --color-moved` を見る）。
- 新しいパッケージに `doc.go` がある。公開パッケージなら §4.1 の雛形に従う。内部パッケージなら責務を書く。新たに公開した識別子に doc コメントがある（revive の `exported`）。

**各タスクの範囲**:

- **P2-19（S0）**:
  - `tools/facadegen/main.go`（`-check` モード付き）と `main_test.go` を作る。
  - フィクスチャ（`testdata/`）で次を検査する: 非ジェネリック / ジェネリックの型、制約付きの型パラメータ、func 型、エイリアスのエイリアス、封印した interface、可変長・名前のない引数・結果なしの関数、ジェネリック関数、型に属する定数ブロック、変数、doc コメントの複写、引数名とパッケージ名の衝突、`//fastapi:internal` の読み取りと分類の検査、公開面のスナップショット、出力の決定性。
  - 実リポジトリに対する検査 1〜4 は、一覧が空なら skip する形で入れておく。
- **P2-20（S1）**:
  - ルートの `doc.go` 以外の `*.go`（非テスト 57・テスト 45）と `testdata/` を `core/` へ `git mv` し、パッケージ句を `core` にする。
  - `core/doc.go` を §4.1 の雛形で書く。
  - `internal/reflectx` を `core` の所在に合わせる（T6。テスト `internal/reflectx/default_types_test.go` の期待値も直す）。
  - `reflectx.TypeString` を足してメッセージを直す（T4）。
  - `tools/facadegen/api.txt` を書き（205 識別子を §2.3 の 4 ファイルに振り分ける）、`go generate ./...` を実行する。
  - ルートの `doc.go` を書き直す。生成スクリプトのパスを直す（§5.4）。
  - `Makefile`（`generate`、`facade-check`）、`scripts/verify-quick`、`.golangci.yml` の depguard を直す（§7.6・§7.7）。
  - 新たに公開する識別子は無い。
- **P2-21（S2）**:
  - §3.2 の L1 の 4 パッケージを切り出す。
  - アクセサと受け渡し用の struct を `export.go` に置く（§4.2 の約 14 個）。
  - 例外ハンドラの登録関数 4 個は `core` に残す。`ErrClientDisconnect` は `core/responses` へ移す。DI の宣言型は `core/di` へ移し、`Provide` 系・`Override` 系・`SecurityScheme` は `core` に残す。
  - `reflectx` の表を直す（`*Response`、`*BackgroundTasks`、`SecurityScopes`）。`api.txt` の定義元を直す。
  - `gen_file_golden.py` と生成済みの 2 ファイルを一緒に `core/responses` へ移す（§5.4）。
  - P2-09 が未着手なら、例外の `Error()` のスタブ用の定数を `core/exceptions` に複製する。
  - 実績: 完了。`core/datastructures`・`core/responses`・`core/exceptions`・`core/di` が定義元になった（api.md §2.1）。
- **P2-22（S3）**: `request_conn.go` を `internal/conninfo` へ移す。`Info.App` / `Info.Route` を `any` にし（T2）、`Request.App()` / `WebSocket.App()` は型アサーションにする。公開化は約 35 個（見積。内部パッケージなので名前を変えるだけ）。
  - 実績: コミット `79ca29c`。公開化は 48 個（実測）。`request_conn.go` は `internal/conninfo/conninfo.go` になり、`doc.go` を追加した。
- **P2-23（S4）**: `params.go`・`params_shape.go`・`bind*.go` を `internal/params` へ移す。`params.Request` interface（T2）、注入値の `any` 化、`FlattenErrors`（T5）を入れる。公開化は約 49 個（見積）。テストを振り分ける（§5.3）。
  - 実績: コミット `343678f`。公開化は約 68 個（実測）。`params.Request` interface と `FlattenErrors` を入れた。束縛の golden・fuzz・bench のテストは `core` に残した（§5.3）。
- **P2-24（S5）**:
  - `provider.go`・`provider_check.go`・`graph.go`・`app_overrides.go` を `internal/depgraph` へ移す。`addProvider`・`describeRouter`・`Provide` 系は `core` に残す。
  - `depgraph.Route`（T3）を入れ、`App` の DI 用メソッドを `depgraph` の関数にする。
  - `Dependency` と `ProvideOption` は `core/di` のアクセサで読む。
  - 公開化は約 20 個（見積）。
  - 実績: コミット `e4ecc55`。ファイルは `provider.go`・`check.go`（`provider_check.go` に当たる）・`graph.go`・`overrides.go`（`app_overrides.go` に当たる）。公開化は約 44 個（実測）。`depgraph.Route` を入れ、`App.compileGraph` は `depgraph.CompileGraph` になった。`checkDependencies` と `chainOfRoute` は `core/di_graph.go` に `App` のメソッドとして残った。
- **P2-25（S6）**: `dispatch.go`・`url_path.go`（`App.URLPathFor` / `urlPathFor` は `core` に残す）を `internal/dispatch` へ移す。`Item.Route any` にし、Mount へ入る関数は `core` が関数値で渡す。公開化は約 20 個。実績: 未実施（任意）。`dispatch.go`・`url_path.go`・`mount.go` は `core/` に残っている。
- **P2-26**: §7 の差分を反映する。以降の段階でも api.md §2.1 の定義元の列を追従させる。

---

## 7. 決定ログ案と文書の差分案

### 7.1 決定ログ案

| ID | 日付 | 決定 | 理由 |
|---|---|---|---|
| D-059 | 2026-12-23 | **ルートパッケージ `fastapi` は公開 API のファサードだけにする**（ユーザー指示と決定 L-1・L-2、2026-12-23）。<br>・ルートの Go ファイルは `doc.go` と生成ファイル 4 個（`app.go`、`di.go`、`requests.go`、`responses.go`）にし、テストは置かない。<br>・ルートが再公開する型と関数は、公開の実装パッケージ `core`（App、APIRouter、Request、WebSocket、パイプラインほか）と `core/datastructures`・`core/responses`・`core/exceptions`・`core/di` に置く。<br>・それ以外のエンジン部分（`conninfo`、`params`、`depgraph`、任意の `dispatch`）は `internal/` に置く（**L-5 の確認後に確定**）。<br>・ルートは型エイリアス・関数ラッパ（ジェネリック関数は型引数を明示して呼ぶ）・定数と変数の再宣言で、同じ名前・型・メソッド集合を公開する。import パスと公開 API は変えない。<br>・CLAUDE.md §4.2 の「Starlette 層は独立パッケージにしない（ルートに置く）」を改める | 103 ファイル（非テスト 1.5 万行）が 1 ディレクトリに並び読みにくいため。公開シグネチャに `App` ↔ `Request` / `WebSocket` / `HTTPConnection` / `LifespanFunc` の循環があり、主要な型だけルートに残す折衷は成立しない（`layout.md` §1.4）。実装を公開パッケージにすると、メソッドの godoc が公開ページ（pkg.go.dev、`go doc …/core.App.Build`）で読める（L-1）。エイリアスで型の同一性・封印・ジェネリクスの推論・`errors.As` は保たれ、ラッパはインライン展開される（§2.1） |
| D-060 | 2026-12-23 | `core/...` は**実装パッケージ**で、互換性を保証しない。利用者はルート `fastapi` だけを import する。各パッケージの `doc.go`・api.md・README に明記する。リポジトリ内の `security/`、`middleware/`、`staticfiles/`、`templating/`、`fastapitest/`、`settings/`、`uvicorn/`、`examples/`、`compat/` が `core/...` を import しないことは depguard で強制する | Go の慣習では internal でないパッケージは公開 API とみなされるため、方針を明示して機械的に守る |
| D-061 | 2026-12-23 | ルートのファサードは `tools/facadegen` が公開 API の一覧 `tools/facadegen/api.txt` から生成し、doc コメントは実装側から写す（正は実装側）。<br>次の 4 点を `go test ./tools/facadegen` と `make verify`（`go run ./tools/facadegen -check`）で検査する。<br>・生成物とルートの一致<br>・ルートの Go ファイルが 5 個だけであること<br>・公開の実装パッケージの公開識別子が「一覧にある」か「`//fastapi:internal` 付き」のどちらか一方であること（`core` には印を置かない）<br>・公開面のスナップショット `surface.txt` の一致<br>層の間の受け渡しは定義パッケージの `export.go` の関数（アクセサ）で行い、ルートが再公開する型には内部用の公開メソッド・公開フィールドを足さない。`// Deprecated:` は使わない | doc コメントの二重管理を避け、公開 API の追加と層間用の識別子の増加を差分として見えるようにするため（Go 本体の `api/*.txt` と同じ考え方）。エイリアスの型の公開メンバーは利用者に見えるため |
| D-062 | 2026-12-23 | Build エラーなどフレームワークの文言で型名を表示するときは `reflectx.TypeString` を使い、本モジュールの `core`・`core/…`・`internal/…` の型を `fastapi.X` と表示する。注入する特殊型の判定（`internal/reflectx`）は型ごとのパッケージパスの表で行い、`core` のテストで 6 型の判定を固定する | 型を移すと `reflect.Type.String()` の修飾子が `core.` などに変わるため（`layout.md` §1.6・§3.5） |

### 7.2 CLAUDE.md

**冒頭の表「ドキュメントの読み方」**に 1 行足す:

```diff
 | パッケージ構成・処理の層・goroutine | `docs/design/architecture.md` §4・§7 |
+| ファイルの置き場所・実装パッケージ（`core/…`）の層・ファサードの生成 | `docs/design/layout.md` §2.4・§3.2・§3.6・§4 |
```

**§3 の 6**（依存は最小にする）:

```diff
-6. **依存は最小にする。** コア（ルートパッケージと `internal/`、`schema/`、`openapi/`、`security/`、`middleware/`、`uvicorn/` ほか）は**標準ライブラリのみ**とする（§12）。
+6. **依存は最小にする。** コア（ルートパッケージと `core/`、`internal/`、`schema/`、`openapi/`、`security/`、`middleware/`、`uvicorn/` ほか）は**標準ライブラリのみ**とする（§12）。
```

**§4.1**（要点）:

```diff
-uvicorn → `uvicorn/`、ASGI → `net/http`（`http.Handler`）、Starlette → ルートパッケージ・`internal/routing`・`middleware/`・`staticfiles/`・`templating/`、Pydantic → `schema/`、FastAPI → ルートパッケージ・`openapi/`・`security/`・`fastapitest/`。
+uvicorn → `uvicorn/`、ASGI → `net/http`（`http.Handler`）、Starlette → `core`（Request/WebSocket）・`core/datastructures`・`core/responses`・`internal/routing`・`middleware/`・`staticfiles/`・`templating/`、Pydantic → `schema/`、FastAPI → `core`・`core/di`・`core/exceptions`・`internal/params`・`internal/depgraph`・`openapi/`・`security/`・`fastapitest/`。公開名はすべてルート `fastapi` のファサードが提供する（`core/…` は実装パッケージ）。
```

**§4.2**（要点の段落）:

```diff
 ### 4.2 ディレクトリ構成（目標）
-ルートパッケージ `fastapi`（App、APIRouter、ルート登録、DI、Request/Response、例外、BackgroundTasks、SSE/JSONL、WebSocket API、lifespan）。Starlette 層は独立パッケージにしない。コア: `schema/`、…
+ルートパッケージ `fastapi` は公開 API のファサードで、`doc.go` と、`tools/facadegen` が `tools/facadegen/api.txt` から生成する 4 ファイル（型エイリアスと関数ラッパ）だけを置く。ルートに手書きの Go ファイルやテストを足さない（D-059・D-061）。ルートが再公開する型と関数は公開の実装パッケージ `core`（App、APIRouter、オプション、ルート登録・解決・Mount、Request/WebSocket、パイプライン、lifespan）と `core/datastructures`・`core/responses`・`core/exceptions`・`core/di` に、エンジン部分は `internal/`（`conninfo`、`params`、`depgraph`、`dispatch`）に置く。層と依存の向きは [`docs/design/layout.md`](docs/design/layout.md) §3。`core/…` は互換性を保証しない実装パッケージで、利用者と `security/` などはルートだけを import する（D-060。depguard）。公開 API を足すときは実装パッケージに書いて一覧に足し、`go generate ./...` する。コア: `schema/`、`openapi/`、`security/`、`middleware/`、`staticfiles/`、`templating/`、`fastapitest/`、`settings/`、`uvicorn/`、`core/`、`internal/`（上記と `reflectx`、`routing`、`wsproto`、`multipart`、`jsonx`、`exitstack` ほか）。拡張: …（以下同じ）。開発用: …、`tools/harness/`、`tools/facadegen/`、…
```

**§12 の依存ポリシーの表**:

```diff
-| コア（ルートパッケージ、`schema`、`openapi`、`security`、`middleware`、`staticfiles`、`templating`、`fastapitest`、`settings`、`uvicorn`、`internal/*`） | **標準ライブラリのみ**（`golang.org/x/*` も原則使わない） |
+| コア（ルートパッケージ、`core`、`core/*`、`schema`、`openapi`、`security`、`middleware`、`staticfiles`、`templating`、`fastapitest`、`settings`、`uvicorn`、`internal/*`） | **標準ライブラリのみ**（`golang.org/x/*` も原則使わない）。depguard の `core` 規則で検査する |
 …
-| `tools/harness`（開発ハーネス） | **標準ライブラリのみ** |
+| `tools/harness`（開発ハーネス）、`tools/facadegen`（ファサードの生成） | **標準ライブラリのみ** |
```

表の下に 1 行足す: 「`security/`・`middleware/`・`staticfiles/`・`templating/`・`fastapitest/`・`settings/`・`uvicorn/`・`examples/`・`compat/` は `core/…` を import しない（ルート `fastapi` を使う。depguard の `facade-only` 規則）。」

**§14**（注意事項）:

```diff
-- 公開 API を変えるときは、`examples/` と `docs/design/api.md` を同時に更新する。
+- 公開 API を変えるときは、`examples/` と `docs/design/api.md` を同時に更新する。公開 API は `core/…` に doc 付きで書き、`tools/facadegen/api.txt` に足して `go generate ./...` し、ルートの生成ファイルと `tools/facadegen/surface.txt` も一緒にコミットする（`layout.md` §2.4）。`examples/` はルート `fastapi` だけを import する（`core/…` を使う例を書かない）。
```

§3 の 4（net/http ネイティブ）は変更不要（`*fastapi.App` は `core.App` のエイリアスで、`http.Handler` を実装する点は変わらない）。

### 7.3 docs/design/architecture.md §4

**§4.1 の図**の 2 行を差し替える:

```diff
- Starlette (toolkit)         →   internal/routing, fastapi(Request/Response/WebSocket),
-                                 middleware/, staticfiles/, templating/
+ Starlette (toolkit)         →   core(Request/WebSocket), core/datastructures, core/responses,
+                                 internal/routing, internal/dispatch, middleware/, staticfiles/, templating/
  Pydantic                    →   schema/         検証・型変換・シリアライズ・JSON Schema
- FastAPI                     →   fastapi (root), openapi/, security/, fastapitest/
+ FastAPI                     →   core, core/di, core/exceptions, internal/params, internal/depgraph,
+                                 openapi/, security/, fastapitest/
+                                 （公開名はすべてルート fastapi のファサード。fastapi/__init__.py と同じ役割）
```

**§4.2 の木**:

```diff
 fastapi-go/                      module github.com/shibuiwilliam/fastapi-go
-├── *.go                         package fastapi: App, APIRouter, ルート登録, DI, Request/Response,
-│                                例外, encoders, BackgroundTasks, SSE/JSONL, WebSocket API, lifespan
+├── doc.go                       package fastapi: 公開 API のファサード（手書きはパッケージ文書だけ）
+├── app.go di.go requests.go     tools/facadegen が tools/facadegen/api.txt から生成する
+│   responses.go                 型エイリアス・関数ラッパ（DO NOT EDIT）
+├── core/                        実装パッケージ（公開だが互換性は保証しない。利用者は import しない）
+│   ├── *.go                     package core: App, APIRouter, オプション, ルート登録・解決・include・Mount,
+│   │                            Request, WebSocket, パイプライン, lifespan, 例外ハンドラ, Provide/Override
+│   ├── datastructures/          Headers, QueryParams, FormData, URL, UploadFile, State ほか
+│   ├── responses/               Responder と各レスポンスクラス, Cookie, BackgroundTasks
+│   ├── exceptions/              HTTPException ほかの例外型
+│   └── di/                      DI の宣言型（Scope, Cleanup, Dependency, Dep, Security ほか）
 ├── schema/                      Pydantic 相当（公開パッケージ。単体でも使える）
 …
 ├── internal/
+│   ├── conninfo/                接続ごとの情報（ASGI の scope 相当）
+│   ├── params/                  入力 struct の解析（Dependant）とリクエストの束縛
+│   ├── depgraph/                プロバイダ, override, 依存グラフのコンパイルと検査
+│   ├── dispatch/                リクエスト時のルータ（405/307/404）と URL の逆引き（任意）
 │   ├── reflectx/                タグ解析・名前変換・フィールドプラン
 │   ├── routing/                 パスコンパイル・convertor・マッチャ・url_path_for
 …
+│   ├── srverr/ afterresp/ respx/ urlx/   既存の小さな部品（server error・送信後の処理・Cookie/quote・URL）
 …
 ├── tools/harness/               開発ハーネスの CLI（stdlib のみ。§16）
+├── tools/facadegen/             ルートのファサードの生成器、公開 API の一覧（api.txt）と公開面（surface.txt）
```

木の下の段落:

```diff
-Starlette 層は独立パッケージにしない。Go では `net/http` が Starlette の多くを担うので、ルートパッケージと `internal/routing`・`middleware/` に統合する。
+公開名はすべて `fastapi.*` で、Starlette 層を利用者向けの別パッケージにはしない。実装は、ルートが再公開する型を持つものを公開の実装パッケージ `core/…` に、エンジン部分を `internal/` に置き、ルートはそれを再公開するファサードにする（D-059・D-060。層と依存の向き、ファイルの置き場所は `layout.md`）。
```

§4.3（リクエストの流れ）は変更不要。

### 7.4 docs/design/api.md

- 冒頭の「状態」の後に段落を足す: 「公開 API はルートパッケージ `fastapi` だけである。型と関数の定義元は実装パッケージ `core/…` で、ルートはそれを型エイリアスと関数ラッパで再公開する（D-059）。`core/…` は互換性を保証せず、利用者は import しない（D-060）。メソッドとフィールドの godoc は `core/…` のページにある。下の表の『ファイル』列は定義元のファイルである。」
- §2 の冒頭に「§2.1 のシンボルはすべて `fastapi.` で使う。`core/…` の import パスは公開 API ではない」と 1 行足す。
- §2.1 の表の「ファイル」列（S5 まで終えた時点の値。S1 の直後は全部 `core/…`）:

| 分類 | 現在 | 移行後 |
|---|---|---|
| アプリ | `app.go` | `core/app.go` |
| マウント・URL 生成 | `mount.go`、`url_path.go` | `core/mount.go`、`core/url_path.go`、`core/datastructures/urlpath.go`（S6 を行えば逆引きは `internal/dispatch/`） |
| ルータ / ルート登録 / オプション | `router.go` / `routes.go` / `options.go` | `core/` の同名ファイル |
| DI | `di.go` | `core/di/di.go`（宣言型）、`core/provide.go`（`Provide` 系・`Override` 系・`SecurityScheme`） |
| リクエスト | `request.go`、`datastructures.go`、`url.go`、`uploadfile.go` | `core/request.go`、`core/datastructures/`（`datastructures.go`、`url.go`、`uploadfile.go`） |
| レスポンス | `response.go`、`cookie.go` | `core/responses/` |
| 例外 | `exceptions.go` | `core/exceptions/exceptions.go`、`core/exception_handlers.go` |
| ミドルウェア | `middleware.go` | `core/middleware.go` |
| その他 | `background.go`、`lifespan.go`、`websocket.go`、`encoders.go` | `core/responses/background.go`、`core/`（`lifespan.go`、`websocket.go`、`encoders.go`） |

- §4.5「実装は `bind*.go`」→「実装は `internal/params/bind*.go`」。§5.2.1「実装は `graph.go`」→「実装は `internal/depgraph/graph.go`」。§8.2 の注「`options.go` の `commonOption`」→「`core/options.go` の `commonOption`」。§1.4 のメッセージの例「`fastapi.AppOption does not implement fastapi.RouterOption (missing method applyRouter)`」に、「移行後は後半が `does not implement core.RouterOption` と定義元の名前で出る」と注記する。
- 実績（S5 後）: 上の表の `core/provide.go` は `core/di.go` になった（`Provide` 系は `core` に残した）。`core/datastructures/urlpath.go` は `core/datastructures/url_path.go` になった。api.md §2.1 は実物の定義元に直した。

### 7.5 README.md

「設計案（未実装）」の節の最後（ハンドラの正準シグネチャの段落の後）に足す:

```diff
 ハンドラの正準シグネチャは `func(ctx context.Context, in In) (Out, error)` です。入力は struct のフィールドとタグで宣言します。`Out` がそのままレスポンスモデルになります。
+
+import するのは `github.com/shibuiwilliam/fastapi-go`（パッケージ `fastapi`）と、`uvicorn`・`security` などの機能別のサブパッケージだけです。`core/…` は実装パッケージで、互換性を保証しません（型とメソッドの説明は `core/…` の godoc にありますが、同じ型を `fastapi.` の名前で使います）。
```

### 7.6 .golangci.yml（depguard）

`linters.settings.depguard.rules` に規則を 1 つ足す（既存の `core` 規則は変えない。新しい `core/*` は `$all` の対象として標準ライブラリと本モジュールだけに制限される）:

```yaml
        # Packages that use the public API only: they import the root package
        # (github.com/shibuiwilliam/fastapi-go), never the implementation packages
        # under core/ (D-060). graphql, grpcx, telemetry and cmd may use them.
        facade-only:
          files:
            - "**/security/**"
            - "**/middleware/**"
            - "**/staticfiles/**"
            - "**/templating/**"
            - "**/fastapitest/**"
            - "**/settings/**"
            - "**/uvicorn/**"
            - "**/examples/**"
            - "**/compat/**"
          deny:
            - pkg: github.com/shibuiwilliam/fastapi-go/core
              desc: "import github.com/shibuiwilliam/fastapi-go (package fastapi); core/... are implementation packages"
```

depguard の `deny` はパッケージパスの前方一致なので、`core` と `core/…` の両方を禁じる。`core/…` 自身の外部テスト（`package core_test`）がルートを import するのは許される（`facade-only` の対象外）。

### 7.7 Makefile と scripts/verify-quick

```make
.PHONY: … generate facade-check

generate: ## Regenerate generated sources (the root facade and tools/facadegen/surface.txt)
	go generate ./...

facade-check: ## Fail if the root facade, the root file set or the API surface snapshot is stale
	go run ./tools/facadegen -check

verify: fmt-check facade-check ## Full verification: gofmt check, facade check, vet, build, test -race, lint, plan lint
	go vet ./...
	…（以下同じ）
```

`scripts/verify-quick` には、パッケージごとの検査のループの後に次を足す（変更が無ければ何もしない既存の挙動は保つ）:

```bash
# The root facade is generated from core/... (docs/design/layout.md §2.4).
if printf '%s\n' "$changed" | grep -qE '^(core/|tools/facadegen/|[^/]+\.go$)'; then
	go run ./tools/facadegen -check || fail=1
fi
```

（変数名は既存のスクリプトに合わせる。）

### 7.8 その他の文書

- `docs/compat.md` 432 行: `bind_body.go` → `internal/params/bind_body.go`（S4 の後。S1〜S3 の間は `core/bind_body.go`）。
- `docs/README.md` §1.2 の表に 1 行足す: 「パッケージ構成・ファイルの置き場所（全タスク） | `design/layout.md` §3.2・§3.6 | `design/layout.md` §2.4・§4（公開 API や層間の受け渡しを足すとき）」。
- `docs/harness/orchestration.md`: 依頼文の scope の例にルートの glob があれば新しいパスに直す（現状は例なし）。§6 の `--scope` の例を載せてもよい。

---

## 8. ディレクトリ全体の整理

| 対象 | 提案 | 理由 |
|---|---|---|
| `core/`（新設） | トップレベルに 1 つだけ足す。公開の実装パッケージはすべてこの下に置く | トップレベルを増やしすぎない（§3.1） |
| ルートの `testdata/` | S1 で `core/testdata/` へ移し、ルートからなくす（§5.4） | ルートパッケージにテストが無くなるため |
| ルートの非 Go ファイル（`CLAUDE.md`、`PLAN.md`、`README.md`、`LICENSE`、`NOTICE`、`Makefile`、`go.mod`、`.golangci.yml`、`.editorconfig`、`.gitignore`） | そのまま | 慣習どおりの置き場所 |
| ルートに出る生成物（`coverage.out` / `coverage.html`、`*.test`、`/harness`） | すでに gitignore。`make cover` の出力先を `.harness/cover/` に変えると手元のルートも散らからない（任意）。`*.test` は S1 後にルートでテストを作らなくなるので出なくなる | 見た目の整理 |
| 公開サブパッケージ（`schema/`、`openapi/`、`security/`、`middleware/`、`staticfiles/`、`templating/`、`fastapitest/`、`settings/`、`uvicorn/`、`graphql/`、`grpcx/`、`telemetry/`、`cmd/fastapi-go/`） | import パスを変えない。`core/` の下へも移さない | FastAPI のサブモジュール（`fastapi.security`、`fastapi.staticfiles`、`fastapi.templating`、`fastapi.middleware.*`、`fastapi.testclient`、`fastapi.openapi`）と対応する**利用者向けの**パッケージで、利用者のコード・`examples/`・api.md が参照している。`core/` は実装パッケージ専用にして区別する |
| `graphql/`、`grpcx/`、`telemetry/`、`middleware/`、`cmd/fastapi-go/`（doc.go だけ、または空の予約） | そのまま | 予定のタスク（P7・P10〜P12）で中身が入る |
| `internal/`（S5 後に 13 個、S6 も行えば 14 個が平らに並ぶ） | サブディレクトリでまとめない | 既存の internal パッケージの import パスを変える手間に見合う利点が無い。層は本書 §3.3 で説明する |
| `tools/` | `tools/facadegen/` を足す（`harness/`、`bench/` と並ぶ） | 開発用のツールの置き場所 |
| `compat/`、`examples/`、`docs/`、`scripts/` | そのまま | 役割が明確 |

移行後のトップレベルは `cmd compat core docs examples fastapitest graphql grpcx internal middleware openapi schema scripts security settings staticfiles telemetry templating tools uvicorn`（`core` が増え、`testdata` が無くなる）。

---

## 9. 判断の記録と、残る確認事項

### 9.1 決定済み（ユーザー、2026-12-23）

| ID | 判断 | 決定 |
|---|---|---|
| L-1 | ルートをエイリアスのファサードにするか、実装をどこに置くか | ファサードにする。実装は `internal/` ではなく**公開サブパッケージ**に置く（メソッドの godoc を pkg.go.dev で見えるようにするため）→ §3・§4 |
| L-2 | ルートのファイル数と名前 | 5 個（`doc.go` と生成の `app.go`・`di.go`・`requests.go`・`responses.go`）。テストは置かない → §2.3 |
| L-3 | 分割の範囲と進め方 | 推奨どおり（S0〜S5 を行い S6 は任意。排他の時間帯で行う）→ §5・§6 |
| L-4 | パッケージの責務の分け方 | 推奨どおり。名前は本改訂で `core`、`core/datastructures`、`core/responses`、`core/exceptions`、`core/di`、`internal/conninfo`、`internal/params`、`internal/depgraph`、`internal/dispatch` とした（§3.1・§3.2） |

### 9.2 確認が必要な事項

| ID | 判断 | 推奨 | 代替とトレードオフ |
|---|---|---|---|
| L-5 | ルートが再公開する型を持たないエンジン部分（`conninfo`、`params`、DI のグラフとプロバイダ、`dispatch`）も公開の `core/…` に置くか | **`internal/` に置く**（API を持つ層だけを `core/…` に置く）。L-1 の目的（利用者がエイリアスから辿る型のメソッドが公開ページで読める）は完全に満たす。import できる公開パッケージに出る層間用の識別子が約 14 個で済み、エンジンの型・フィールド約 125 個は公開されない | **すべて `core/…` に置く**（L-1 を字義どおりに適用）: 置き場所の規則は「実装は全部 `core/`」と単純になる。しかし約 140 個の層間用の識別子（`Dependant` のフィールドなど）が import できる公開ページに並び、すべてに `//fastapi:internal` が要る。エンジンの書き換えのたびに `surface.txt` の差分が出る |

---

## 付録 A. 計測の方法

- ファイルの行数: `wc -l`。公開識別子: `go doc -short .`。依存元の識別子: `grep -rhoE 'fastapi\.[A-Z][A-Za-z0-9_]*'`。
- 群・パッケージ間の参照: go/parser と go/types（`importer.ForCompiler(fset, "source", nil)`）でルートパッケージを型検査し、`types.Info.Uses` のすべての識別子について「使う側の宣言が属する群」と「使われるオブジェクト（トップレベルの宣言、メソッド、フィールド）が属する群」を求めた。
  - メソッドとフィールドは、受け手・struct の型と同じ群に属するとした。ファイル単位の割り当てに加えて、宣言単位の上書き（例: `App.compileGraph` を DI のエンジンに、`ExceptionHandler` を `core` に）も指定できるようにした。
  - 境界をまたぐ参照は「公開」「未公開のトップレベル識別子」「内部の型の未公開メンバー」「公開型の未公開メンバー」に分類し、重複を除いて数えた。群のグラフの強連結成分は Tarjan のアルゴリズムで求めた。修飾が要る箇所の数（重複を含む）も別に数えた。
  - §4.2 の層間用の識別子の数は、この計測値を推奨案の配置（DI を宣言型とエンジンに分ける）に当てはめた見積もりである。
- ツールはセッションの scratchpad（リポジトリ外）に置いた使い捨てのもので、リポジトリには入れていない。同じ計測が要るときは、上の説明で 300 行程度の Go のプログラムとして再現できる。
- ファサードの検証（§2.1・§2.2）: scratchpad のモジュールに、次の 3 つを作って確かめた。
  - 作ったもの: 実装パッケージ（型・メソッド・封印した interface・ジェネリック型と関数・定数・変数）、エイリアスとラッパのファサード、利用者のパッケージ。
  - 確かめたこと: `go build` / `go vet` / `go run`、誤用のコンパイルエラー、`go doc`、`-gcflags=-m`（インライン展開）。
  - pkg.go.dev の表示は、`golang.org/x/net/context`（エイリアス）と `google.golang.org/grpc/internal/transport`（internal パッケージ）のページで確かめた。

## 付録 B. 境界ごとの公開化が必要な識別子（計測値）

S6 まで（`dispatch` を含む）の分割での計測。パスは推奨案のもの。「上向き」は §3.5 の T2・T3 で消す参照。「公開パッケージの」と書いた行の識別子は `export.go` に置き、`//fastapi:internal` を付ける。それ以外は `internal/` の中なので、名前を変えるだけでよい。

| 参照元 → 参照先 | 向き | 未公開のトップレベル識別子 | 内部の型のメンバー | 公開型の未公開メンバー |
|---|---|---|---|---|
| core → core/datastructures（公開パッケージの） | 下 | 0 | 0 | 0（`conninfo` と `params` を分けた後） |
| core → core/responses（公開パッケージの） | 下 | `mediaTypeHeader`、`outgoing`、`runBackground`、`writeOut` | `outgoing` のフィールド 6 個 | `BackgroundTasks.tasks` → アクセサ `Tasks` |
| core → internal/conninfo | 下 | `connInfo`、`connInfoOf`、`withConnInfo`、`formLimits`、`absoluteURLOf`、`baseURLOf`、`cookiesOf`、`headersOf`、`queryOf`、`requestClient` | `connInfo` / `formLimits` のメンバー 16 個 | 0 |
| core → internal/params | 下 | `bindInput`、`bindOptions`、`bindResult`、`bodyJSONError`、`dependant`、`dependantOf`、`injectValues`、`injection`、`typeLabel` | 17 個 | 0 |
| core → internal/depgraph | 下 | `depGraph`、`depProblem`、`newFuncProvider`、`newSecurityProvider`、`newValueProvider`、`overrideStore`、`provider`、`providerSet` | 11 個 | 0（`App` の DI 用メソッドは `depgraph` の関数にする） |
| core → internal/dispatch | 下 | `dispatchItem`、`dispatcher`、`itemHost`、`itemMount`、`itemRoute`、`itemWebSocket`、`newDispatcher`、`newNoMatch`、`urlFor`、`urlReverser` | 10 個 | 0 |
| internal/depgraph → internal/params | 下 | `bindOptions`、`bodyMedia`、`bodyMediaOf`、`depRef`、`dependant`、`dependantOf`、`flatParams`、`param`、`shouldEmbedBody`、`typeLabel` | 26 個 | 0 |
| internal/depgraph → core/di（公開パッケージの） | 下 | 0 | `depConfig` のメンバー 2 個、`provideConfig` のメンバー 4 個 | `Dependency` の未公開フィールド 3 個、`ProvideOption.applyProvide` → アクセサ `SpecOf` / `ProvideSettings` |
| internal/params → core/datastructures（公開パッケージの） | 下 | 0 | 0 | `FormData.items`、`Headers.items`、`QueryParams.items` → アクセサ |
| internal/conninfo → core/datastructures（公開パッケージの） | 下 | `headersFromHTTP` → `HeadersFromRequest` | 0 | `Headers.items`、`URL.s`（`URL.String()` で足りる） |
| internal/dispatch → internal/conninfo | 下 | `connInfo`、`connInfoOf`、`requestScheme`、`requestServer`、`withConnInfo` | 9 個 | 0 |
| internal/depgraph → core | **上** | `resolvedRoute`、`routeEntry`、`routeRaw`、`injectDesc`、`errorType`、`flatten`、`ptr` | `resolvedRoute` / `routeEntry` / `commonConfig` のメンバー 12 個 | `APIRouter.providers`、`App.overrides`、`App.router`、`App.webhooks` → T3（`depgraph.Route`） |
| internal/params → core | **上** | `flatten` | 0 | `Request.info()` → T2（`params.Request` と `conninfo`）、T5 |
| internal/conninfo → core / dispatch | **上** | `dispatchItem` | 0 | 0（公開の `App` を参照 → T2） |
| internal/dispatch → core | **上** | `resolvedRoute` | 0 | 0（`App.URLPathFor` を参照 → T2） |
| core/exceptions → core | **上** | `notImplemented`（P2-09 で消える。残っていれば複製） | 0 | 0 |
