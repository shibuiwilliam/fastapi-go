# gRPC の設計（`grpcx/`）

元 `CLAUDE.md` §9 の初期設計（PH-09 で移動。原文は付録 A）を、P11-01（2026-12-24）で実装できる粒度の設計に書き直した。`CLAUDE.md` §9 には要点だけを残している。

- **状態**: 設計（P11-01）。決定ログ D-008 の更新案と新規の決定案は §9.19。**公開 API と依存に関わる RPC-1〜RPC-5（§9.19.2）はユーザーの確認待ち**で、確認が済むまで P11-02 以降に着手しない（ID は graphql.md の G-1〜G-5 と区別するため RPC- にした）。
- **いつ読むか**: P11（gRPC）の全タスク。統一ハンドラは [`api.md`](api.md) §1.5、DI は api.md §5、例外は api.md §7、HTTP/2 と uvicorn は api.md §2.5（「TLS と HTTP/2」）と D-063、層と置き場所は [`layout.md`](layout.md) §3。
- **節番号**: 元 `CLAUDE.md` の §9 を保ち、その下に 9.x を置いた（「grpc.md §9」という既存の参照はそのまま引ける）。
- **根拠**: grpc-go v1.84.1・protobuf-go v1.36.12 のソース（`$GOMODCACHE` に `go mod download` したもの）、gRPC over HTTP/2 仕様（`PROTOCOL-HTTP2.md`）、gRPC-Web 仕様（`PROTOCOL-WEB.md`）、Connect プロトコル仕様、および本タスクのスパイク（§9.1.2、付録 B）。FastAPI に gRPC は無いので、**観測可能な挙動の正は「gRPC の仕様と grpc-go の挙動」と「REST と同じ検証・DI・例外の意味」**の 2 つである。

---

## 9. gRPC の設計（`grpcx/`）

### 9.0 結論（要約）

| 項目 | 決定（推奨） | 節 |
|---|---|---|
| 依存と版 | `google.golang.org/grpc` **v1.84.1**（v1.85 以降は `go 1.26` を要求し、本プロジェクトの `go 1.25` と衝突する。ルートの go.mod には telemetry の OTLP エクスポータ経由で v1.83.1 が既に間接依存として入っている）、`google.golang.org/protobuf` **v1.36.12**、`google.golang.org/genproto/googleapis/rpc`（`errdetails` のため。既に間接依存）。grpcx は同じモジュールに置く | §9.1.1、RPC-3 |
| 同一ポート | **自前の gRPC トランスポートを net/http の上に実装する**（grpc-go の `ServeHTTP` は使わない）。`*fastapi.App` が `Content-Type: application/grpc*` のリクエストを**ミドルウェアより前**に grpcx へ渡す | §9.2、§9.9 |
| 専用ポート | **grpc-go のネイティブなトランスポート**（`*grpc.Server`）で同じサービスを配信する `(*grpcx.Server).NativeServer`（性能が要るとき。R-03） | §9.10 |
| 標準モード | `*grpcx.Server` が `grpc.ServiceRegistrar` を実装する。`pb.RegisterGreeterServer(grpcx.Of(app), impl)`。`grpcx.Register(app, pb.RegisterXServer, impl)` は型推論できないので採らない（スパイクで確認） | §9.3.2、RPC-2 |
| コードファースト | `svc := grpcx.NewService("items.v1.ItemService")`、`grpcx.Unary` / `ServerStream` / `ClientStream` / `BidiStream`、`grpcx.Of(app).Mount(svc)`。記述子は Go の型と `pb:"N"` タグから `FileDescriptorProto` を作り、`protodesc.NewFile` で検証する | §9.3.3、§9.5 |
| コーデック | **protowire を使った自前のコーデック**（型ごとにコンパイルしたプラン）。dynamicpb は相互運用テストだけに使う | §9.6 |
| DI・検証・例外 | REST と同じエンジンを使う。**GraphQL と同じ core の `//fastapi:internal` の橋（`ExtInputs` / `ExtSession`、P10-11）を共有し、gRPC に要る 5 点（ミドルウェアより前の振り分け、App に付ける入力、フィールド単位の束縛の除外、cleanup の 2 段、ルートの外のセッション）を足す**。公開 API に足すのは `(*App).RequiresHTTP2` だけ | §9.2.3、§9.7、RPC-1 |
| エラー | `*status.Status` → そのまま、`grpcx.ErrorHandler` → 利用者の写像、`*HTTPException` → 表 9.8.2、検証エラー → `InvalidArgument` + `google.rpc.BadRequest`、panic → `Internal`、その他 → `Unknown` + `err.Error()`（grpc-go と同じ） | §9.8、RPC-5 |
| 統一ハンドラ | 同じ `func(ctx, In) (Out, error)` を `fastapi.Get` / `grpcx.Unary` / `graphql.Query` に渡せる。注入型は GraphQL と同じく `HTTPConnection`・`SecurityScopes` だけを許し、`*Request`・`*Response`・`*WebSocket`・`*BackgroundTasks` は Build エラー | §9.4、§9.13、RPC-4 |
| reflection・health・`.proto` | `grpcx.Reflection(true)`（App ごとの記述子の解決器を使う）、`grpcx.Health(true)`（`grpc/health`）、`grpcx.ProtoURL("/proto")` と `(*Server).ProtoFiles()`（CLI 用） | §9.11 |
| telemetry・ログ | 振り分けを `Instrumentation.Wrap`（P12-01）の内側に置き、telemetry のサーバの span が gRPC も覆う（Content-Type で rpc の規約に切り替える）。grpcx は `RequestObserver` の operation span（dependencies・endpoint・serialization）と検証失敗・例外を報告する。利用者の interceptor は grpc-go の型をそのまま受ける | §9.12 |
| gRPC-Web / Connect（P11-10） | gRPC-Web（バイナリとテキスト、unary と server-stream）を実装した（同一ポートだけ。`GRPCWeb(false)` で切れる）。Connect は proto3 JSON 写像が要るので見送った | §9.16 |
| タスク | core の橋の gRPC 向けの拡張（P11-11 案。P10-11 の後）と schema の補助 API（P11-12 案）を足し、P11-02・P11-04〜P11-08・P11-10 の deps と内容を直す | §9.15 |

### 9.1 前提と根拠

#### 9.1.1 依存と版

| モジュール | 版 | 公開日 | `go` 指示 | 理由 |
|---|---|---|---|---|
| `google.golang.org/grpc` | v1.84.1 | 2026-12-09 | `go 1.25.0` | 公開から 14 日以上経った最新の版のうち、本プロジェクトの `go 1.25` で使えるもの。v1.85.0（2026-10-27）・v1.85.1（2026-12-09）は `go 1.26.0` を要求する。v1.86.0（2026-12-11）は 14 日未満 |
| `google.golang.org/protobuf` | v1.36.12 | 2026-08-10 | `go 1.23` | 最新の安定版（v1.37.0-rc.1 は RC） |
| `google.golang.org/genproto/googleapis/rpc` | go.mod の版のまま（2026-12-24 の作業ツリーでは telemetry 経由の `v0.0.0-20260819154853-08b0e4226688`。grpc-go v1.84.1 の要求 `v0.0.0-20260706201446-f0a921348800` より新しい） | — | — | grpc-go の `status` が既に使っている。grpcx は `errdetails`（`google.rpc.BadRequest`）を import する。モジュールは増えない |

- ルートの `go.mod` には、P12-01（D-092）の telemetry が足した OTLP エクスポータの間接依存として、`google.golang.org/grpc` v1.83.1、`google.golang.org/protobuf` v1.36.12、`genproto/googleapis/rpc`、`golang.org/x/net` などが既に入っている。grpcx はこれを直接依存にし、grpc を v1.84.1 に上げる（MVS。単独で足した場合の間接依存は `golang.org/x/net` v0.57.0、`x/sys` v0.47.0、`x/text` v0.40.0 で、どれも `go 1.25.0`。スパイクの `go mod tidy` で確認）。コアのパッケージはこれらを import しない（depguard の `core` 規則のまま）。利用者が grpcx を import しなければビルドにも入らない。
- **リスク**: grpc-go の `go` 指示が本プロジェクトの最低版を追い越す（R-xx 案、§9.18）。本プロジェクトが `go 1.26` に上がるまで 1.84 系に留める。
- depguard の `grpcx` 規則に `google.golang.org/genproto/googleapis/rpc` を足す（RPC-3）。

#### 9.1.2 スパイク（本タスクで実施。コードはセッションの scratchpad。要点は付録 B）

| 検証 | 結果 |
|---|---|
| 自前トランスポート（`grpc.ServiceRegistrar` を実装した net/http のハンドラ）で protoc 生成コード（grpc-go の `interop/grpc_testing.TestService`）を配信 | 標準の grpc-go クライアントで unary・未実装メソッド（`Unimplemented`）・bidi が通る |
| 同じく grpcurl（reflection は bidi ストリーム） | `list`・`describe`・health の `Check`・JSON からの unary 呼び出しが通る |
| 性能（unary、32 バイト、grpc-go クライアント込み、18 コアの共有マシン。ばらつきが大きい） | ネイティブ `grpc.Server` 20〜37 µs/op・149 allocs、自前（net/http）43〜49 µs/op・159〜167 allocs、grpc-go の `ServeHTTP` 50〜60 µs/op・214〜222 allocs。bidi の往復はどれも 65〜75 µs で差が小さい |
| 動的に作った `FileDescriptorProto`（proto3、`optional`、map、oneof、enum、`google/protobuf/timestamp.proto` の import） | `protodesc.NewFile` が通る。**本物の oneof を合成 oneof（proto3 `optional` の `_name`）より前に宣言しないとエラー**（`must be declared before synthetic oneofs`） |
| ネイティブ `grpc.Server` + 動的な `grpc.ServiceDesc` + 委譲するコーデック（`grpc.ForceServerCodecV2`） | dynamicpb のクライアントで通る |
| reflection に App ごとの解決器（生成した `protoregistry.Files` → `protoregistry.GlobalFiles`） | `ListServices` とコードファーストのファイル（依存の `timestamp.proto` も）が返る |
| 公開 API の型推論 | `Unary` / `ServerStream` / `ClientStream` / `BidiStream` は推論できる。`Register[S any](app, func(grpc.ServiceRegistrar, S), impl S)` は `impl` の具象型が `S`（interface）と一致しないので推論できない（`type *greeter of &greeter{} does not match inferred type TestServiceServer for S`） |

結論: grpc-go の `ServeHTTP` はゴルーチン 3 本とチャネル経由の書き込みで遅い（`internal/transport/handler_server.go`）。自前実装はそれより速いが、ネイティブの約 1.3〜2.4 倍遅い（net/http の HTTP/2 サーバの費用）。したがって**同一ポートは自前、専用ポートはネイティブ**にする。

### 9.2 全体構成

#### 9.2.1 2 つのトランスポート

| | 同一ポート（既定） | 専用ポート（オプトイン） |
|---|---|---|
| 実装 | grpcx の自前トランスポート（net/http の HTTP/2。uvicorn が配信） | grpc-go の `*grpc.Server`（利用者が `Serve(lis)` する） |
| 有効にする | `grpcx.Of(app)` を呼べば有効（`SamePort(false)` で無効） | `gs, err := grpcx.Of(app).NativeServer(opts...)` |
| HTTP/2 | uvicorn が `HTTP2Requirer` で自動で有効にする（平文は prior knowledge の h2c、TLS は ALPN の `h2`。D-063） | grpc-go のもの |
| DI に渡す接続 | 本物の `*http.Request` | メタデータと peer から合成した `*http.Request`（§9.10） |
| grpc-go の `ServerOption`（keepalive、`StatsHandler`、認証情報など） | 使えない（HTTP/2 の設定は uvicorn） | 使える |
| 性能 | net/http の HTTP/2 | grpc-go のネイティブ（unary で約 1.3〜2.4 倍速い。§9.1.2） |
| gRPC-Web（P11-10） | 配信する（既定。`GRPCWeb(false)` で止める。HTTP/1.1 と HTTP/2 の両方。§9.16） | 配信しない |

どちらでも、メソッドの実行（デコード、検証、DI、ハンドラ、エラーの写像、interceptor、ログ、operation span）は**同じコード**（§9.7 の「呼び出し器」）が行う。トランスポートが違うのは、フレームの読み書き、ヘッダとトレーラ、圧縮、deadline の取り出しだけである。

#### 9.2.2 リクエストの流れ（同一ポート）

`architecture.md` §4.3 の流れに、プロトコルの振り分けを足す。

```
uvicorn.Server（httpguard: アクセスログ、既定ヘッダ、上限）
  └ *fastapi.App.ServeHTTP（Build は初回）
       └ Instrumentation.Wrap（P12-01。Telemetry を付けたときだけ。サーバの span）
            ├ [新] プロトコルの振り分け: 付けた順に ExtProtocol.MatchRequest(r) を聞き、真なら ExtProtocol.ServeHTTP で終わる
            │      └ grpcx（自前トランスポート）
            │           ログ → panic の回収 → フレームの読み取り → [コードファースト] デコード
            │           → 利用者の interceptor → 検証・metadata・DI（core の橋）→ ハンドラ
            │           → function スコープの cleanup → 送信 → status（トレーラ）→ request スコープの cleanup
            └ それ以外（REST）: ServerError → ExceptionTelemetry → AppBodyLimit → user middlewares → Exception → ExitStack → Router → Route
```

- **gRPC はミドルウェアのスタックを通らない**。理由: (1) HTTP のミドルウェア（CORS、Session、`AuthenticationMiddleware`、`HTTPMiddleware`）は HTTP のエラー応答を書き、gRPC の応答（トレーラ必須）を壊す。`HTTPMiddleware` は下流をコルーチンで包み、トレーラと全二重のストリームを保証しない。(2) App の `MaxBodySize` はリクエスト全体の上限で、長い client-stream を切る。gRPC の上限はメッセージ単位（§9.9.5）。(3) grpc-go の `ServeHTTP` の推奨構成（Content-Type で振り分けてからマルチプレクサ）と同じ。横断的な処理は gRPC の interceptor で書く（§9.12）。
- **警告（セキュリティ）: ミドルウェアが効かないので、認証・認可も効かない。** 認証（`AuthenticationMiddleware`、Security の依存）、CORS、`TrustedHost`、`MaxBodySize`、`ProxyHeaders` など、App のミドルウェアと App・ルータの `Dependencies(...)` は REST のルートにだけ効き、`grpcx.Of(app)` で登録したサービスには**効かない**。グローバルな認証を掛けた App にサービスを登録すると、そのサービスは**認証なしで公開される**。interceptor（§9.12。P11-06 以降）ができるまでは、メソッドの中（コードファーストなら依存の中）でメタデータ（`authorization`）を検査して認証・認可する。この注意は `grpcx` のパッケージドキュメントと `Of` の godoc にも書く。
- 例外: uvicorn の層（アクセスログ、既定ヘッダ、`LimitConcurrency`、lame duck の `Connection: close`）は App の外側なので gRPC にも効く。アクセスログは `"POST /items.v1.ItemService/GetItem HTTP/2" 200 OK` になる（gRPC の status は HTTP 200 の後のトレーラなので出ない。§9.12 のログで補う）。
- **root_path**: core は、ルーティングと同じく App の root_path を除いたパスを `r.URL.Path` にしたコピーを `ExtProtocol.ServeHTTP` に渡す。gRPC クライアントは `/package.Service/Method` を送るので、通常 root_path は無い。

#### 9.2.3 core との接点（GraphQL の橋を共有する。新タスク P11-11 案）

grpcx は REST と同じ DI（プロバイダ、Override、キャッシュ、スコープと cleanup、lifespan 依存、`max_concurrency`、セキュリティ）を使う。DI の実装（ソルバ、cleanup、グラフ）は `core` の非公開の部分にある。GraphQL の設計（P10-01、D-094）は、これを **core の `//fastapi:internal` の橋**（`core/export_ext.go` の `ExtInputs` / `ExtSession`。graphql.md §8.5.2、実装は P10-11。layout.md の検査 3 を `core/export*.go` に限って緩める案が graphql.md の G-4）で再利用すると決めた。**grpcx も同じ橋を使い、gRPC に要る 5 点だけを足す**（公開 API にはしない。足すのは `(*App).RequiresHTTP2` だけ）。トランスポートごとに別の機構を持たない。

gRPC が GraphQL と違う点は 3 つある: (1) gRPC はルートに載らない（ミドルウェアより前で振り分ける。§9.2.2）、(2) 束縛を飛ばすのはソースの種類ではなく `pb` / `metadata` を付けたフィールド、(3) function スコープの cleanup は応答の送信前、request スコープは status の後（REST と同じ）で、2 回に分けて呼ぶ。そのための追加（すべて `core/export_ext.go`、`//fastapi:internal`。名前は P11-11 で確定）:

```go
// (A) ミドルウェアより前で振り分けるトランスポート。
type ExtProtocol interface {
	// MatchRequest は r がこのプロトコルのリクエストかを返す（ヘッダだけを見て、本文を読まない）。
	MatchRequest(r *http.Request) bool
	// ServeHTTP は MatchRequest が真のリクエストを処理する。r には App の接続情報が入り、
	// r.URL.Path は root_path を除いたもの。panic とエラーはプロトコルが自分で処理する。
	ServeHTTP(w http.ResponseWriter, r *http.Request)
	// BuildProtocol は App.Build の最初（ルートのコンパイルより前）に呼ばれる。エラーは *BuildError に入る。
	BuildProtocol(app *App) error
	// RequiresHTTP2 は (*App).RequiresHTTP2 に反映される（Build の後に呼ばれる）。
	RequiresHTTP2() bool
}

// UseExtProtocol は app に型 P のプロトコルが付いていればそれを、無ければ newP() を付けて返す。
// Build の後に新しく付けると panic。
func UseExtProtocol[P ExtProtocol](app *App, newP func() P) P

// (B) ルートではなく App に付ける ExtInputs（プロバイダは App のもの）。Build がエントリを
// コンパイル・検査し、Startup が lifespan 依存を起動する。
func AttachExtInputs(app *App, x *ExtInputs)

// (C) 呼び出し側が埋める最上位のフィールド。ExtSpec に足す。ソースタグが何であっても
// バインダは束縛も検査もしない（gRPC の pb・metadata。GraphQL の RootArgs はこの特別な場合）。
//	Owned func(f reflect.StructField) bool
// 呼び出し側が先に作って Owned のフィールドを埋めた入力に解決する（gRPC は利用者の interceptor
// より前にデコードし、interceptor に *In を渡すため）。in は *In の reflect.Value、inputErrs は
// その検証エラーで、サブ依存 → header / cookie の後ろに並べる。Solve(ctx, i, bindArgs) と同じ規則。
func (s *ExtSession) SolveInto(ctx context.Context, i int, in reflect.Value, inputErrs []schema.ErrorDetail) (errs []schema.ErrorDetail, err error)

// (D) own == true のセッションの終わりを 2 回に分ける（Finish(err) は EndFunction の後に End と同じ）。
func (s *ExtSession) EndFunction(err error) error // function スコープの cleanup（LIFO）。応答を書く前
func (s *ExtSession) End(err error)               // request スコープの cleanup。応答の後、追跡付きのゴルーチンで

// (E) AttachExtInputs の入力は、ルートの外（ミドルウェアより前・専用ポート）でセッションを作れる。
// conn の context に App の接続情報が無ければ NewExtSession が入れる。

// 公開 API（ルートが再公開する。uvicorn.HTTP2Requirer の実装）
func (a *App) RequiresHTTP2() bool // 付けたプロトコルのどれかが HTTP/2 を要るなら真
```

**確定した形（P11-11 で実装。差分だけ）**: 名前と形は上のとおり（`ExtProtocol`、`UseExtProtocol[P]`、`AttachExtInputs`、`ExtSpec.Owned`、`(*ExtSession).SolveInto`、`(*App).RequiresHTTP2`）。実装は `core/export_ext_protocol.go`（A・B の宣言）、`core/export_ext.go`（Owned・SolveInto）、`core/ext_protocol.go`（App 側）。

- **`Owned`** は最上位フィールドごとに `Build` で 1 回呼ぶ。印の付いたフィールドの path / query / header / cookie / body / form / file の**パラメータだけ**を、解析結果（`params.Dependant.Without`）から外す。したがってバインダは束縛も検査もせず、`Check` に渡るグラフにも無い。注入型と `depends` / `security` のフィールドは外さない（`pb` との併用は grpcx が自分で Build エラーにする）。ソースタグの無い `pb:"N"` のフィールドは、そもそも解析結果の `ArgFields` に入り（`argTagOf` を `pb` に広げた。制約タグを付けてもエラーにならない）、REST のルート・プロバイダ・struct 依存では `ArgFieldsError` が Build エラーにする（メッセージは `pb:"N"` を名指しする）。
- **`SolveInto`** の `in` は `*In`。違う型・nil は error。`Solve` と同じ解決で、`in` の `Owned` のフィールドは触らない。検証エラーの並びは「サブ依存 → header / cookie → `inputErrs`」。
- **`AttachExtInputs`** した入力は 1 つの App にだけ属する（別の App に付けると panic、同じ App への再度は何もしない）。ビルド済みの App に付けると、遅れて登録したルートと同じく次の Build でコンパイルし直す。エントリのラベルは `"<Label> (the App)"`。
- **ルートの外のセッション**は `own == true` だけ（`own == false` を引き取れるのはルートのパイプラインだけ）。ハンドラの panic や早期 return で終わりを呼び忘れても core は拾わない（`own` の呼び出し側が `defer s.Finish(err)` で終える）。`conn` の context に App の接続情報が無い `*Request`（専用ポートの合成リクエスト）は、セッションの中で接続情報を持つコピーに置き換える（呼び出し側のリクエストは変えない。`HTTPConnection` の注入はこのコピー）。App が Build 済みでなければ `NewExtSession` が Build する。
- **振り分け**: `ExtProtocol.ServeHTTP` の panic は core が回収しない（ServerError 層の外側）。`BuildProtocol` は再コンパイルのたびに呼ばれる（べき等に書く）。プロトコルを Build の後に新しく付けると panic、付いている型を引くだけなら可。

core 側の仕様（P11-11 の DoD）:

- **振り分け**: `App.assemble` が組むスタックで、`Instrumentation.Wrap`（P12-01。最外層）の内側・ServerError 層の外側に振り分けの層を置く（`Wrap(dispatchProtocols(serverError(...)))`）。プロトコルが無ければ層を足さない（hello の allocs/op は変わらない）。Wrap の内側に置くのは、telemetry のサーバの span が gRPC も覆うため（§9.12）。
- **Build**: `BuildProtocol` を付けた順に呼ぶ（grpcx はここで記述子とコーデックを作る）。grpcx は `Of` の時点で ExtInputs を 1 つ App に付けておき（`AttachExtInputs`）、その `Prepare`（graphql.md §8.5.2。Build の最初の 1 回）がコードファーストの各メソッドの `In` をエントリにする。続いて core がエントリを REST と同じくコンパイルして検査する（`depgraph.Check` と `ExtSpec.Check`）。
- **gRPC の検査**（grpcx の `ExtSpec.Check` が返す Build エラー）: 依存グラフのどこかに path / query / body / form / file のパラメータがある（`Owned` の最上位フィールドは除く）、`*Request`・`*Response`・`*WebSocket`・`*BackgroundTasks` の注入がある。許すのは header と cookie（リクエストのヘッダから読む）、`HTTPConnection`、`SecurityScopes`、`depends` / `security`（GraphQL の G-1 と同じ）。メッセージは直し方（`pb:"N"` か `pb:"-"` を付ける、`HTTPConnection` を使う）を含める。
- **解決**: `Solve` / `SolveInto` の順（サブ依存 → header / cookie と注入 → 呼び出し側の検証エラー）が、FastAPI の「サブ依存 → 自分のパラメータ」と同じ。検証エラーがあってもサブ依存は走る（REST と同じ）。gRPC は 1 呼び出し 1 セッション（`own == true`）で `SolveInto` を 1 回呼ぶ。
- **後始末**: `EndFunction` / `End` の意味は api.md §5.2.3 と同じ（`err` の置き換え規則、`WithoutCancel` の ctx、panic の扱い、追跡付きのゴルーチン、`Shutdown` が待つ）。`Solve` が error を返したときも両方を呼ぶ（走った依存の cleanup のため）。二重の呼び出しは無視する。
- **lifespan**: `App.Startup` が集める lifespan 依存に、App に付けた ExtInputs のエントリを含める（api.md §5.2.4）。
- graphql.md §8.5.2 の橋（P10-11）が先にできていることを前提にする。P10-11 より先に P11-11 を進めるときは、橋の基本部分を P11-11 で作り、P10-11 はそれを使う（どちらでも同じ形）。
- 却下した案: (1) 公開 API の拡張点（`fastapi.Protocol`・`fastapi.Endpoint` を利用者にも公開する）。利用者には不要で、公開 API の約束が増える。(2) ラッパ方式（`uvicorn.Run(grpcx.Handler(app))`）。`App` を直接渡すと gRPC が REST の 404 になる罠が残り、Build と lifespan の一元化も崩れる（DI の橋はどちらにせよ要る）。

### 9.3 公開 API

すべてパッケージ `grpcx`（`github.com/shibuiwilliam/fastapi-go/grpcx`）。grpcx はルート `fastapi` を import し、`core` は橋（`core/export_ext.go` の `//fastapi:internal` 識別子）だけを使う（graphql と同じ。depguard の `facade-only` の対象外。layout.md §3.4）。`internal/srverr`・`internal/depgraph`（`ExtSpec.Check` の引数）などの部品も使ってよい。

#### 9.3.1 Server

```go
// Server は App の gRPC サーバ。grpc.ServiceRegistrar と reflection.ServiceInfoProvider を実装する。
type Server struct{ /* 非公開 */ }

// Of は app の gRPC サーバを返す。最初の呼び出しで opts を適用したサーバを App に付ける
// （core の UseExtProtocol）。2 回目以降に opts を渡すと panic。App の Build の後に初めて呼ぶと panic。
func Of(app *fastapi.App, opts ...ServerOption) *Server

func (s *Server) RegisterService(desc *grpc.ServiceDesc, impl any)        // 標準モード（protoc 生成コード）
func (s *Server) GetServiceInfo() map[string]grpc.ServiceInfo              // reflection が使う
func (s *Server) Mount(svcs ...*Service)                                   // コードファースト
func (s *Server) Health() *health.Server                                   // Health(true) のときだけ非 nil
func (s *Server) ProtoFiles() ([]ProtoFile, error)                         // コードファーストの .proto（Build する）
func (s *Server) NativeServer(opts ...grpc.ServerOption) (*grpc.Server, error) // 専用ポート（§9.10）

// ProtoFile は生成した .proto の 1 ファイル。
type ProtoFile struct {
	Path    string // "items/v1/items.proto"
	Content string
}
```

- `*Server` は `ExtProtocol` を直接実装しない（非公開の型で包んで `UseExtProtocol` に渡す。`Server` の公開メソッドに `ServeHTTP` や `BuildProtocol` を増やさない）。
- `RegisterService`・`Mount` を App の Build の後に呼ぶと panic（REST のルートは後から足せるが、gRPC は記述子と reflection の一貫性のため Build 前に限る）。
- 同じサービス名を 2 回登録すると Build エラー（grpc-go は `log.Fatalf` でプロセスを止める）。

#### 9.3.2 標準モード（protoc 生成コード）

```go
app := fastapi.New()
pb.RegisterGreeterServer(grpcx.Of(app), &greeter{}) // grpc-go と同じ 1 行
healthpb.RegisterHealthServer(grpcx.Of(app), myHealth) // 生成コードなら何でも
uvicorn.Main(app)
```

- `RegisterService` は `desc.HandlerType` を grpc-go と同じく検査する（`impl` が `HandlerType` の指す interface を実装しないと panic。grpc-go の `RegisterService` の `Fatalf` と同じ条件）。
- 生成コードの `MethodHandler` を、grpcx の `dec`（`proto.Unmarshal`）と interceptor の連鎖（§9.12）で呼ぶ。ストリームは grpcx の `grpc.ServerStream` 実装を渡す（生成コードの `grpc.GenericServerStream` がそれを包む）。
- ハンドラの ctx には `metadata.NewIncomingContext`、`peer.NewContext`、`grpc.NewContextWithServerTransportStream`（`grpc.SetHeader` / `SendHeader` / `SetTrailer` / `grpc.Method` が動く）、deadline を入れる。
- DI・検証は無い（ハンドラは protoc の型を受ける）。エラーの写像（§9.8）・計装・interceptor は同じ。
- **CLAUDE.md §9 の `grpcx.Register(app, pb.RegisterGreeterServer, impl)` は採らない**: Go は `impl`（`*greeter`）と `S`（`GreeterServer`）を単一化できず、`grpcx.Register[pb.GreeterServer](app, …)` と型引数を書かせることになる（§9.1.2）。`Of(app)` を渡す形は grpc-go の利用者に馴染みがあり、型も検査される（G-2）。

#### 9.3.3 コードファースト

```go
// Service はコードファーストの gRPC サービス（fullName は "package.Service"。パッケージは必須）。
func NewService(fullName string, opts ...ServiceOption) *Service

func Unary[In, Out any](svc *Service, method string,
	h func(ctx context.Context, in In) (Out, error), opts ...MethodOption)
func ServerStream[In, Out any](svc *Service, method string,
	h func(ctx context.Context, in In) (iter.Seq2[Out, error], error), opts ...MethodOption)
func ClientStream[In, Req, Out any](svc *Service, method string,
	h func(ctx context.Context, in In, reqs iter.Seq2[Req, error]) (Out, error), opts ...MethodOption)
func BidiStream[In, Req, Res any](svc *Service, method string,
	h func(ctx context.Context, in In, stream *Stream[Req, Res]) error, opts ...MethodOption)

// Stream は bidi ストリーム。Recv と Send は別々のゴルーチンから同時に呼んでよい
// （Send 同士、Recv 同士は不可。grpc.ServerStream と同じ）。
type Stream[Req, Res any] struct{ /* 非公開 */ }
func (s *Stream[Req, Res]) Recv() (Req, error)          // 終わりは io.EOF。検証エラーは *fastapi.RequestValidationError
func (s *Stream[Req, Res]) All() iter.Seq2[Req, error]  // Recv の繰り返し（io.EOF で終わる）。1 回だけ range できる
func (s *Stream[Req, Res]) Send(m Res) error            // 応答の検証に失敗したら送らずにエラー
```

```go
svc := grpcx.NewService("items.v1.ItemService")
grpcx.Unary(svc, "GetItem", getItem)          // func(ctx, GetItemIn) (*Item, error)。REST と同じ関数
grpcx.ServerStream(svc, "ListItems", listItems) // func(ctx, ListIn) (iter.Seq2[*Item, error], error)。REST の JSON Lines と同じ形
grpcx.ClientStream(svc, "ImportItems", importItems)
grpcx.BidiStream(svc, "Chat", chat)
grpcx.Of(app).Mount(svc)
```

- `Out` / `Req` / `Res` は struct か struct へのポインタ（メッセージ）。unary の `Out` に名前なしの `struct{}` を使うと `google.protobuf.Empty`（REST の「ボディなし」と同じ規則）。ポインタの `Out` が nil なら `Internal`（REST の `ResponseValidationError` と同じ扱い）。
- `ServerStream` のハンドラの形は REST のストリーム（api.md §6 の `iter.Seq2[T, error]`）と同じなので、同じ関数を両方に登録できる。列の `yield(_, err)` はストリームをその `err` の status で終える。
- `ClientStream` / `BidiStream` の `In` はメッセージのフィールド（`pb` タグ）を持てない（メッセージはストリームから来る。§9.4）。多くは `struct{}` か、依存と metadata だけの struct。
- メソッド名は proto の識別子（`[A-Za-z_][A-Za-z0-9_]*`）。違反、同じサービス内の重複、nil のハンドラは登録時に panic。

#### 9.3.4 オプション

core の `RouteOption` と同じく、非公開メソッドで封印した interface にする（api.md §8.1）。

```go
type ServerOption interface{ applyServer(*serverConfig) }
type ServiceOption interface{ applyService(*serviceConfig) }
type MethodOption interface{ applyMethod(*methodConfig) }
type Option interface{ ServiceOption; MethodOption } // サービスとメソッドの両方で使える
```

| オプション | 型 | 意味 |
|---|---|---|
| `Reflection(bool)` | `ServerOption` | server reflection（`grpc.reflection.v1` と `v1alpha`）を登録する（§9.11）。既定 false |
| `Health(bool)` | `ServerOption` | `grpc.health.v1.Health`（`health.NewServer()`）を登録する。既定 false |
| `ProtoURL(string)` | `ServerOption` | `.proto` を配信する REST のルート（`{url}` と `{url}/{file:path}`）。既定 `""`（無効） |
| `UnaryInterceptors(...grpc.UnaryServerInterceptor)` / `StreamInterceptors(...grpc.StreamServerInterceptor)` | `ServerOption` | 利用者の interceptor（先に渡したものほど外側。grpc-go の `ChainUnaryInterceptor` と同じ） |
| `MaxRecvMsgSize(int)` / `MaxSendMsgSize(int)` | `ServerOption` | 1 メッセージの上限。既定は grpc-go と同じ 4 MiB / `math.MaxInt32` |
| `SamePort(bool)` | `ServerOption` | 同一ポートで配信する（既定 true）。false なら `MatchRequest` は常に偽（専用ポートだけ） |
| `Logger(*slog.Logger)` | `ServerOption` | 1 呼び出し 1 レコードのログ（P11-08。§9.12）。既定 nil（出さない） |
| `Dependencies(...fastapi.Dependency)` | `Option` | 副作用だけの依存（`fastapi.Dependencies` と同じ）。サービス → メソッドの順に連結 |
| `ParallelDependencies(bool)` | `Option` | 依存の並列解決（api.md §5.2.6）。メソッドが勝つ |
| `Description(string)` | `Option` | `.proto` のコメント |
| `Deprecated(bool)` | `Option` | `option deprecated = true;` |
| `RequestName(string)` | `MethodOption` | unary / server-stream の要求メッセージの名前（既定 `<Method>Request`。§9.5.5） |
| `FileOption(name, value string)` | `ServiceOption` | 生成するファイルの文字列オプション（`go_package` など）。同じパッケージの別サービスと値が食い違うと Build エラー |

- App や `APIRouter` に付けた `fastapi.Dependencies(...)` は gRPC のメソッドに**継承しない**（REST の query などを読む依存が混ざると Build エラーになるため。明示的に `grpcx.Dependencies` で渡す）。プロバイダは App に登録したもの（`fastapi.Provide(app, …)`）を使う。`APIRouter` のプロバイダは使わない（サービスはルータに属さない）。

#### 9.3.5 エラーの写像の拡張点

```go
// ErrorHandler は、gRPC のメソッドが返したエラーのうち E に一致するものを h で別のエラーに変える
// （fastapi.ExceptionHandler の gRPC 版）。h が返したエラーは §9.8 の写像を受ける（*status.Status
// を返せばそのまま）。照合は fastapi.ExceptionHandler と同じ（エラーの連鎖を外側から、登録順、同じ E の
// 再登録はその位置で置き換え）。E が error のものは、表 9.8.1 のどれにも当たらないエラーにだけ使う
// （fastapi.ExceptionHandler[error] と同じ「最後の砦」）。
func ErrorHandler[E error](s *Server, h func(ctx context.Context, err E) error)

// CodeFromHTTPStatus は表 9.8.2 の写像（HTTPException のステータス → code）。
func CodeFromHTTPStatus(status int) codes.Code
```

#### 9.3.6 テスト用の補助（`grpcx/grpcxtest`）

```go
// NewClient は app を 127.0.0.1 の空きポートで h2c 配信し（自前トランスポート）、Startup を実行して、
// つないだ *grpc.ClientConn を返す。t.Cleanup で接続・サーバ・Shutdown を閉じる。
func NewClient(t testing.TB, app *fastapi.App, opts ...grpc.DialOption) *grpc.ClientConn
// NewNativeClient は同じことを NativeServer で行う。
func NewNativeClient(t testing.TB, app *fastapi.App, srvOpts []grpc.ServerOption, opts ...grpc.DialOption) *grpc.ClientConn
```

`fastapitest` に相当する。HTTP/2 の設定は uvicorn と同じ値（`MaxConcurrentStreams` 250 など）にする。

#### 9.3.7 定義エラーの分担（CLAUDE.md §3 の 7）

| 時点 | 対象 |
|---|---|
| 登録時の panic（`NewService` / `Unary` などの呼び出し、`Of`、`Mount`） | サービス名・メソッド名の構文、同じサービス内のメソッド名の重複、nil のハンドラ、`pb` タグの**構文**（数値でない、範囲外、未知のオプション、番号の区切り（縦棒）の数が UnionN のメンバー数と違う）。到達する型の `pb` タグは登録時に全部読む。`Of` に 2 回目の opts、Build 後の登録 |
| Build エラー（`*fastapi.BuildError` にまとめる） | `pb` タグの欠落、番号・proto 名の重複、対応しない Go の型、オプションと型の不一致（`zigzag` を文字列に付けた、など）、メッセージ名の衝突、生成したファイルが `protodesc` の検証に通らない、リンク済みの生成コードと完全名が衝突、サービス名の重複、`In` の規則違反（§9.4）、依存グラフの問題（§9.2.3）、`FileOption` の食い違い |

### 9.4 入力 struct（In）の規則（gRPC）

`In` は REST と同じく struct（値型）である（api.md §3）。gRPC では各フィールドを次のように扱う（上の行が優先）。

| フィールド | gRPC での扱い |
|---|---|
| `pb:"N"`（他にソースタグがあっても） | 要求メッセージのフィールド（§9.5）。grpcx がデコードして埋め、制約タグで検証する。REST のソースタグ（`path` / `query` / `header` / `cookie` / `body` / `form`）は gRPC では無視する |
| `pb:"*"` | このフィールドの型（struct）そのものを要求メッセージにする（google.api.http の `body: "*"` に当たる）。`In` に他の `pb` フィールドがあると Build エラー |
| `pb:"-"` | gRPC では使わない（ゼロ値のまま）。REST だけのフィールドに付ける |
| `metadata:"key"` | grpcx がメタデータから埋める（下表） |
| `depends` / `security` | REST と同じ DI（core の橋。§9.2.3） |
| `header` / `cookie`（`pb` なし） | core のバインダがリクエストのヘッダ（= メタデータ）から読む。REST と同じ規則とエラー（loc は `("header", name)`）。`-bin` のヘッダは base64 の文字列のまま |
| `path` / `query` / `body` / `form` / `file`（`pb` なし） | Build エラー（「`pb:"N"` か `pb:"-"` を付ける」） |
| 注入型 `fastapi.HTTPConnection` / `fastapi.SecurityScopes` | 注入する（`HTTPConnection` は gRPC の HTTP/2 リクエストの `*Request`。専用ポートでは合成したもの。§9.10） |
| 注入型 `*fastapi.Request` / `*fastapi.Response` / `*fastapi.WebSocket` / `*fastapi.BackgroundTasks` | Build エラー（GraphQL の G-1 と同じ。`*Request` は本文の読み取りが gRPC のストリームを壊す。応答ヘッダは `grpc.SetHeader` を使う。応答の後の処理は App のタスク基盤を使うプロバイダで書く） |
| タグの無いフィールド | REST と同じく何もしない（タグの無い埋め込み struct は展開する） |

- 1 つのフィールドに `pb`（`-` 以外）と `metadata`・`depends`・`security` のどれか、または `pb` と注入型を一緒に付けると Build エラー。`metadata` と REST のソースタグの併用も Build エラー（`header` を使えば両方で読める）。
- プロバイダ（依存）の `In` も同じ規則（`pb` と `metadata` は無い）。`header` / `cookie` / 注入型 / `depends` は使える。したがって `security.OAuth2PasswordBearer` などのセキュリティスキームは、`HTTPConnection` から `Authorization` メタデータを読んでそのまま動く。
- **メソッドの種類と `In`**: unary と server-stream の `In` の `pb` フィールドが要求メッセージになる（無ければ `google.protobuf.Empty`）。client-stream と bidi の `In` に `pb` フィールドがあると Build エラー（`pb:"-"` は可）。

**`metadata` タグ**（P11-06）

| 項目 | 規則 |
|---|---|
| キー | 小文字の ASCII の `[0-9a-z_.-]+`、または `:authority`。`grpc-` で始まるキー（予約）と大文字を含むキーは Build エラー。`:authority`・`user-agent`・`content-type` は読める（grpc-go と同じく受信メタデータに入る） |
| 型 | `string`（最初の値）、`[]string`（全部）、`[]byte`（`-bin` のキーは base64 を復号したバイト列、それ以外はそのままのバイト列）、その他のスカラーは `schema` の文字列からの lax 変換（header と同じ。`SetFromString`）。`*T` / `Opt[T]` は任意 |
| 必須 | header と同じ（ポインタでなく `default` が無ければ必須。api.md §4.2） |
| 制約タグ | 使える |
| エラー | loc は `("metadata", key)`。type と msg は header と同じ（`missing`、`int_parsing` など） |

### 9.5 Go の型と protobuf の対応（P11-03）

生成するのは **proto3** の記述子（`syntax = "proto3"`）である。presence が要るフィールドは proto3 の `optional`（合成 oneof）にする。

#### 9.5.1 `pb` タグの文法

```
pb:"<番号>[,<オプション>]..."        メッセージのフィールド
pb:"<番号1>|<番号2>[|...][,<オプション>]..."  UnionN のフィールド（oneof）。型引数の順に 1 メンバー 1 番号
pb:"*"                               In だけ。フィールドの型を要求メッセージにする
pb:"-"                               メッセージに含めない
```

| オプション | 対象 | 意味 |
|---|---|---|
| `name=<識別子>` | 全部 | proto のフィールド名（既定は Go のフィールド名の snake_case。`ItemID` → `item_id`。reflectx の snake_case と同じ関数） |
| `zigzag` | 符号付き整数 | `sint32` / `sint64` |
| `fixed` | 整数 | `fixed32` / `fixed64` / `sfixed32` / `sfixed64` |
| `wrapper` | `*T` / `Opt[T]` のスカラー | `google.protobuf.XxxValue`（既定は proto3 の `optional T`） |
| `oneof=<識別子>` | UnionN | oneof の名前（既定はフィールドの proto 名） |

- 番号は 1〜536870911 で、19000〜19999（予約）を除く。違反は登録時に panic。
- メッセージに含まれる struct（要求メッセージ、応答、ストリームの要素、ネストした型）の**公開フィールドは全部、`pb` タグが必須**（自動採番しない。CLAUDE.md §9）。例外は `_`（モデル設定）、非公開フィールド、タグの無い埋め込み struct（展開してそのフィールドを数える）、`In` の DI・metadata・注入型のフィールド。欠落は Build エラー（「`pb:"N"` か `pb:"-"` を付ける」）。
- 番号と proto 名は、埋め込みを展開した後の 1 メッセージの中で一意。

#### 9.5.2 スカラー

| Go | proto | デコード時の範囲検査 |
|---|---|---|
| `bool` | `bool` | — |
| `int`、`int64` | `int64`（`zigzag` → `sint64`、`fixed` → `sfixed64`） | 32 ビット環境の `int` は範囲外を D-027 D1 の `less_than_equal` / `greater_than_equal` |
| `int32` | `int32`（`sint32` / `sfixed32`） | — |
| `int8`、`int16` | `int32` | D-027 D1 |
| `uint`、`uint64` | `uint64`（`fixed` → `fixed64`） | 32 ビットの `uint` は D-027 D1 |
| `uint32` | `uint32`（`fixed32`） | — |
| `uint8`、`uint16` | `uint32` | D-027 D1 |
| `float32` | `float` | NaN / Inf は受理（D-046） |
| `float64` | `double` | — |
| `string` | `string` | 不正な UTF-8 はデコードの失敗（§9.6.2） |
| `[]byte` | `bytes` | — |
| 名前付きの基底型（`type Count int`） | 基底型と同じ | 同じ |
| `encoding.TextUnmarshaler` の型（KindText）、`schema.UUID`、`schema.Email`、`schema.HTTPURL` / `AnyURL`、`url.URL`、`netip.Addr` / `Prefix`、`schema.Date`、`schema.TimeOfDay` | `string`（JSON と同じテキスト表現。`MarshalText` / schema の書式） | 解析の失敗は REST と同じエラー（`uuid_parsing` など） |
| `time.Time` | `google.protobuf.Timestamp` | naive（`schema.NaiveLocation`）は壁時計を UTC として送る。受信は UTC。範囲外・不正な nanos は `datetime_type` |
| `time.Duration` | `google.protobuf.Duration` | `time.Duration` に入らない値は D-027 D1 |
| `any`、`json.RawMessage` | `google.protobuf.Value` | 受信した数は常に `float64`（`Value` の制約）。他は REST の `any` と同じ Go の値（`map[string]any`、`[]any`、`string`、`bool`、nil） |
| `map[string]any` | `google.protobuf.Struct` | — |
| `[]any` | `google.protobuf.ListValue` | — |

#### 9.5.3 presence・必須・既定値

proto3 には required が無く、presence の無いスカラーは「欠落 = ゼロ値」である。REST との違いは次のとおり（`docs/compat.md` に記録する）。

| Go の宣言 | proto | 欠落したとき | `required` タグ | `default` タグ |
|---|---|---|---|---|
| `T`（スカラー、`default` なし） | `T`（presence なし） | ゼロ値（`missing` にならない。制約はゼロ値に対して検査する） | 効かない（REST と同じく、ポインタでない型には意味が無い） | — |
| `T`（スカラー、`default` あり） | `optional T` | 既定値 | — | 欠落時に適用 |
| `*T` / `Opt[T]`（スカラー） | `optional T`（`wrapper` なら `XxxValue`） | nil / 未設定 | 欠落は `missing` | 欠落時に適用 |
| struct `S`（ポインタでない） | `S`（メッセージは常に presence あり） | ゼロ値の `S`（REST では `missing` になる） | 効かない | 欠落時に適用（JSON の既定値） |
| `*S` / `Opt[S]` | `S` | nil / 未設定 | 欠落は `missing` | 欠落時に適用 |
| `[]T`、map、`schema.Set` | `repeated` / `map` | 空（REST ではポインタでないリストは `missing`） | 効かない | Build エラー（repeated に presence は無く、空と欠落を区別できない。既定値を外すか `pb:"-"`） |
| `*[]T`、`Opt[[]T]`、`*map[K]V` | `repeated` / `map` | nil / 未設定（受信した空のリストも nil / 未設定） | 効かない | Build エラー（同上） |
| `UnionN`（ポインタでない） | oneof | `missing`（`UnionN` に有効なゼロ値が無いため） | — | 欠落時に適用 |
| `*UnionN` / `Opt[UnionN]` | oneof | nil / 未設定 | 欠落は `missing` | 欠落時に適用 |

- `Opt[T]` の null は protobuf で表せない（null と未設定は同じく「欠落」）。送信時は null も未設定も書かない。
- 既定値は REST と同じく `schema` が変換した値を使う（スカラーはテキスト、合成型は JSON。§9.15 の P11-12 の補助 API）。
- **送信**: presence の無いスカラーはゼロ値を書かない。`optional` は値があれば（ゼロでも）書く。ポインタでない struct は常に書く（空でも）。nil・未設定は書かない。

#### 9.5.4 repeated・map・set・配列

| Go | proto | 補足 |
|---|---|---|
| `[]T`（`T` が `byte` 以外） | `repeated T` | 数値・bool・enum は packed で送り、受信は packed と非 packed の両方を受ける（仕様の要求） |
| `[N]T` | `repeated T` | 要素が N 個に満たなければ、足りない添字ごとに `missing`（loc は `…<フィールド>.<添字>`。REST の固定長配列と同じで、`too_short` ではない）、多ければ `too_long`。要素が 1 つも来なければ（フィールドが丸ごと無ければ）何も言わず、ゼロ値のまま。要素数は 1 つのメッセージの出現（マージされる出現はまとめて 1 つ）ごとに数える |
| `schema.Set[T]` | `repeated T` | 重複は REST の set と同じに扱う |
| `map[K]V` | `map<K, V>` | K は整数・bool・string（proto の map キー型）。`V` が repeated / map なら Build エラー（名前付き struct で包むよう案内する）。送信はキーの昇順（決定的。`proto.MarshalOptions{Deterministic: true}` と同じ）。受信の重複キーは後勝ち |
| `[]*S`（要素がポインタ） | `repeated S` | 受信した要素は nil にならない。送信の nil 要素は `Internal`（protobuf-go の「nil の要素」と同じ扱い） |
| 要素が `*T` / `Opt[T]` のスカラーのスライス | Build エラー | repeated の要素に presence は無い |

#### 9.5.5 メッセージ名・パッケージ・ファイル

| 対象 | 名前 |
|---|---|
| unary / server-stream の要求 | `<Method>Request`（`RequestName` で変更）。`In` に `pb` フィールドが無ければ `google.protobuf.Empty`、`pb:"*"` ならそのフィールドの型の名前 |
| 名前付き struct（`Out`、ストリームの要素、ネストした型） | Go の型名（`Item`）。ジェネリクスは型引数の名前を連結（`Page[Item]` → `PageItem`）。型が `ProtoMessageName() string` を値レシーバで実装していればそれ（`grpcx.MessageNamer`） |
| 名前の無い struct | フィールドの型なら親の中のネストしたメッセージ（フィールドの proto 名の PascalCase）。`Out` なら `<Method>Response`、ストリームの要素なら `<Method>Request` / `<Method>Response` |
| 名前の無い `struct{}`（`Out` と `In` の両方） | `google.protobuf.Empty` |
| 衝突（別の Go の型が同じ名前になる） | Build エラー（両方の型を示し、`ProtoMessageName` を案内する） |

- **パッケージとファイル**: サービスの完全名の最後の要素の前がパッケージ（`items.v1.ItemService` → `items.v1`）。**proto パッケージごとに 1 ファイル**を作り、そのパッケージの全サービスと、それらが到達する全メッセージ・enum を入れる。別パッケージのサービスが同じ Go の型を使うと、各パッケージに別の完全名のメッセージができる（`a.v1.Item` と `b.v1.Item`。それぞれ正しい）。ファイル名は `<パッケージを / で区切ったもの>/<最後の非版要素>.proto`（`items.v1` → `items/v1/items.proto`。buf の慣習）。
- 並び順（決定的）: サービスは `Mount` の順、メソッドは登録順、メッセージと enum は最初に到達した順（メソッドの順に要求 → 応答、フィールドの宣言順に深さ優先）、フィールドは Go の宣言順（番号順ではない）。
- `json_name` は REST の JSON のメンバー名（`schema` の `Field.Name`: json タグ、無ければ snake_case。`In` のフィールドはパラメータの別名）にする。proto3 の JSON 写像のキーが REST の JSON と同じになる（将来の Connect / トランスコードのため）。
- 完全名が、リンク済みの生成コード（`protoregistry.GlobalFiles`）と衝突したら Build エラー。

#### 9.5.6 oneof（`schema.UnionN`）

- ``Pet schema.Union2[Cat, Dog] `pb:"7|8"` `` → `oneof pet { Cat cat = 7; Dog dog = 8; }`。
- メンバーのフィールド名: 名前付きの型は型名の snake_case（`Cat` → `cat`）、名前の無い型は種類の名前（`bool_value`、`int64_value`、`uint64_value`、`double_value`、`string_value`、`bytes_value`）。同じメッセージ内で衝突したら Build エラー（型に名前を付けるよう案内する）。
- メンバーが repeated / map（`[]T`、map）の UnionN は Build エラー（oneof に repeated を置けない。名前付き struct で包む）。メンバーが `any` も Build エラー。
- 判別子（`discriminator` タグ）は proto には出さない（oneof のどのフィールドかで型が決まる）。受信したメンバーの判別フィールドの値が、そのメンバーの `enum` の値でなければ検証エラー（REST と同じ `literal_error`）。
- 合成 oneof（proto3 `optional`）は、**本物の oneof の後に宣言する**（`protodesc` の要求。§9.1.2）。

#### 9.5.7 enum

| Go | proto |
|---|---|
| `schema.Enum` を実装する**整数**の名前付き型 | proto の `enum`。番号は Go の値、名前は `<型名の UPPER_SNAKE>_<String() の UPPER_SNAKE>`（`fmt.Stringer` が無ければ `<型名>_<値>`）。0 が無ければ Build エラー（「`StatusUnspecified = 0` などを足す」）。int32 に入らない値も Build エラー |
| `schema.Enum` を実装する**文字列**の名前付き型 | `string`（値は enum の所属で検証） |
| `enum:"a,b"` タグ（Literal） | 基底のスカラー（値は Literal で検証） |

- proto3 の enum は開いている（未知の番号を受け取れる）。未知の番号は検証エラー（REST の `enum` と同じ type・msg）。

#### 9.5.8 well-known types

| Go | proto | import |
|---|---|---|
| `time.Time` / `*time.Time` | `google.protobuf.Timestamp` | `google/protobuf/timestamp.proto` |
| `time.Duration` / `*time.Duration` | `google.protobuf.Duration` | `google/protobuf/duration.proto` |
| 名前の無い `struct{}`（要求・応答） | `google.protobuf.Empty` | `google/protobuf/empty.proto` |
| `*T` / `Opt[T]` + `wrapper`（`bool`、`int32`、`int64`、`uint32`、`uint64`、`float`、`double`、`string`、`bytes`） | `google.protobuf.BoolValue` ほか | `google/protobuf/wrappers.proto` |
| `any` / `map[string]any` / `[]any` | `Value` / `Struct` / `ListValue` | `google/protobuf/struct.proto` |

WKT のファイルは protobuf-go の `types/known/*pb` を import して `GlobalFiles` に登録させ、解決器から引く。

#### 9.5.9 対応しない型（Build エラー）

`complex64` / `complex128`、`chan`、`func`、`any` 以外の interface、`unsafe.Pointer`、`uintptr`、要素がスライス・map の map 値、`[]*T` / `[]Opt[T]` のスカラー、repeated / map をメンバーに持つ UnionN、`any` をメンバーに持つ UnionN、`[N]byte` 以外の配列の配列。メッセージは `schema.Compile` が受け付ける型であることも要る（同じエラーを先に返す）。

#### 9.5.10 記述子の生成と検証

- Go の型は `schema.Compile` / `schema.CompileField` でコンパイルした `*schema.Type` から読む（制約タグ、埋め込みの展開、json 名、Union のメンバー、Enum をそのまま使う）。`pb` タグは `Field.Index` で元の `reflect.StructField` を引いて読む。
- `descriptorpb.FileDescriptorProto` を組み、`protodesc.NewFile(fd, resolver)`（resolver は App の `protoregistry.Files` の後に `GlobalFiles`）で検証して App ごとの `*protoregistry.Files` に登録する。**グローバルのレジストリには登録しない**（App ごとに独立。テストの分離）。
- `deprecated` タグ → `FieldOptions.deprecated`、`description` / `title` タグ → `.proto` のコメント（`SourceCodeInfo` は作らない。P11-07 の任意の改善）。
- **DoD（P11-03）**: §9.5 の全行に対応する型を含むモデルの記述子が `protodesc.NewFile` に通る。`.proto` の golden（`grpcx/internal/protogen/testdata/*.proto`）が一致し、`protoc --descriptor_set_out`（開発機にあれば。無ければスキップ）でコンパイルした記述子と、生成した記述子が `proto.Equal`（`json_name` などの既定値の差は正規化）。

#### 9.5.11 `.proto` テキストの出力

protobuf-go に `.proto` の印字器は無いので、grpcx が `FileDescriptorProto` から書く（標準ライブラリと protobuf-go だけ）。

```proto
// Code generated by fastapi-go grpcx. DO NOT EDIT.
syntax = "proto3";

package items.v1;

import "google/protobuf/timestamp.proto";

option go_package = "example.com/items/itemsv1";

service ItemService {
  rpc GetItem(GetItemRequest) returns (Item);
  rpc ListItems(ListItemsRequest) returns (stream Item);
}

message GetItemRequest {
  int64 item_id = 1;
}

// An item in the store.
message Item {
  string name = 1;
  double price = 2;
  optional double tax = 3;
  repeated string tags = 4;
  map<string, int64> attrs = 5;
  google.protobuf.Timestamp created_at = 6;
  oneof pet {
    Cat cat = 7;
    Dog dog = 8;
  }
  Status status = 9;
}

enum Status {
  STATUS_UNSPECIFIED = 0;
  STATUS_ACTIVE = 1;
}
```

- 書式は buf format に合わせる（2 空白の字下げ、import はソート、`json_name` は既定（lowerCamel）と違うときだけ `[json_name = "item_id"]`）。同じ入力から常に同じバイト列。
- `fastapi-go proto`（P12-02）と `ProtoURL` はこの出力を使う。

### 9.6 コーデック（P11-04）

#### 9.6.1 方式

**protowire（`google.golang.org/protobuf/encoding/protowire`）で、型ごとにコンパイルしたプランを使って struct と直接読み書きする。**

- 却下: dynamicpb（`dynamicpb.Message` に読んでから struct に写す）。値の二重の変換と、フィールドごとの map 経由の保持で、割り当てと時間がおよそ倍になる。reflection・相互運用テスト・fuzz の相手としてだけ使う。
- プランは `*schema.Type` と生成した記述子から Build で作り、`reflect.Type` ごとに App をまたいでキャッシュしてよい（型の純粋な関数。`schema` のキャッシュと同じ考え方）。ホットパスは `reflect.Value.Field(i)` と事前計算した添字だけを使い、タグ・名前を見ない（CLAUDE.md §12「反射」）。`unsafe` の offset による高速化は P13-02 の判断に回す。
- Opt と UnionN の中身の読み書きには `schema` の補助 API（P11-12）を使う（非公開の封印 interface を grpcx から呼べないため）。

#### 9.6.2 デコード

1. **ワイヤの読み取り**: タグを読み、番号でフィールドのデコーダを引く。宣言と違うワイヤ型のフィールドは未知のフィールドとして扱う（protobuf-go と同じ）。未知のフィールドは読み飛ばし、モデルが `extra:"forbid"` なら `extra_forbidden`（loc はフィールド番号の文字列）を記録する。この `extra_forbidden` は走査の外で見つかるので、**他のエラーより前にまとめて**（読んだ順に）並ぶ。入れ子の深さは 10000 まで（protobuf-go の既定と同じ。`Limits.MaxDepth` で変えられる）。
   - 同じメッセージ・同じ単数フィールドが 2 回現れたら**マージ**する（スカラーは後勝ち、repeated は連結、メッセージは再帰してマージ、oneof は同じメンバーならマージ・違うメンバーなら置き換え。protobuf と同じ）。**既定値（`default`）は新しい値にだけ**適用する。2 回目の出現は 1 回目が作った値にマージし、既定値を再適用しない（再適用すると 1 回目の値を既定値で上書きする）。例外: `google.protobuf.Value` / `Struct` / `ListValue` の単数フィールドが 2 回現れたときは**置き換え**（protobuf はマージ。`any` / `map[string]any` にはマージの意味を決めにくいため。`docs/compat.md` に記録）。
   - map の値は出現ごとに新しい値で、同じキーは後勝ち（置き換え）。
2. **失敗の分類**:
   - **ワイヤの失敗**（切れている、不正な varint、長さが超過、proto3 の string の不正な UTF-8、深すぎる）は**その場で止めて** `codes.Internal`、メッセージは `grpc: failed to unmarshal the received message: <原因>`（grpc-go の `recvAndDecompress` の失敗と同じ code と接頭辞。標準モードと一致させる）。
   - **値の変換の失敗**（固定長整数の範囲外、Timestamp・Duration の範囲外、テキスト型の解析の失敗、固定長配列の長さ）は検証エラーとして位置（フィールド・添字・キーの経路）ごとに記録して続ける。
3. **検証の走査**（デコードの後に 1 回）: 宣言順にフィールドをたどり、(a) 変換の失敗があればそれを出してそのフィールドは飛ばす、(b) struct は中を再帰し、中にエラーが無ければその struct の `Validate`、(c) repeated は要素を順に（要素の制約 → 要素の中 → 要素の `Validate`）、続いて repeated 自身の制約（`min_length` など）と `Validate`、(d) map はキーの昇順に値を同様に、(e) スカラーは制約（`schema` の `CheckValue`: 制約タグ・Literal・Enum の所属）→ `Validate`。メッセージの全フィールドの後、エラーが無ければメッセージの `Validate`（pydantic の after validator と同じ「中が全部通ったら」）。
4. **loc**: 先頭は `"message"`（REST の `"body"` に当たる）、続いて proto のフィールド名、repeated の添字（int）、map のキー（string）。Union のメンバーのエラーは oneof のメンバー名を挟む。
5. 検証エラーがあっても DI は走る（§9.7）。
6. **エラーの件数の上限**（R-13。REST の 422 には上限が無いが、gRPC の要求は 1 件ごとに全件を返す理由が無い）: 報告するエラーは**最大 `MaxErrors`（既定 100）件**で、全エラーの loc の要素数の合計は最大 `MaxLocElements`（既定 32768）。理由: 4 MiB の packed `[]int8` の全要素が範囲外なら 200 万件、10000 段の再帰メッセージの各段にエラーがあれば loc の長さの 2 乗に比例する量になる。
   - 打ち切りは**黙って**行う（エラーの末尾に印を足さない。`len(errs) == MaxErrors` が「それ以上かもしれない」の合図）。入力は不正なので、どのエラーを返しても要求は拒否される。
   - 変換エラーは**ワイヤに現れた順に最初の `MaxErrors` 件**を記録し（以降は記録も変換の呼び出しもしない）、走査がそれらと制約のエラーを宣言順に並べて、`MaxErrors` 件に達したところで止まる。件数が上限以内なら全件が宣言順に出る。上限を超えるときは、どの `MaxErrors` 件かは宣言順の先頭とは限らない（変換エラーはワイヤの順で選ばれるため）。loc の合計が `MaxLocElements` に達したときは `MaxErrors` 件より少なくなる（極端に深い入れ子の深部のエラーだけのとき）。
   - デコード自体は最後まで続ける（DI のため。§9.7）。
   - `Message.WithLimits(Limits)` で変えられる（grpcx は `MaxRecvMsgSize` に連動させる。P11-05）。
7. **メモリのガード**（`ErrExpansion`）: デコード中に作る Go の値のメモリを見積もり（list・map・ポインタ・set の要素、`Value` / `Struct` / `ListValue` の部品、記録した位置・エラー・固定長配列の計数）、`MemoryFloor`（既定 4 MiB = grpc-go の既定の受信上限）+ `MaxExpansion`（既定 64）× 入力のバイト数 を超えたら `*DecodeError`（原因は `ErrExpansion`）で止める。1 つのメッセージが 2 バイト（空のメッセージ 1 個）で数十〜数百バイトの値になる入力で、4 MiB の要求が GB になるのを防ぐ。文字列・bytes は入力と同じ長さなので数えない。見積もりの定数（`Value` 48、`Struct` の map のヘッダ 48 と最初の 1 エントリの 264 など）は `runtime.MemStats` の実測（50000 要素の形ごと）に合わせてある。再帰の深さの上限は型ごとには持たない（再帰しない型は宣言の入れ子より深くならず、再帰する型の深さは `MaxDepth` と上の見積もりが止める）。
8. **位置と計数の持ち方**: 変換エラーの位置は経路の木（trie）の節の番号で持つ（走査が各ノードで 1 回の map 参照で引ける。経路の文字列を作ると深さの 2 乗になる）。固定長配列の要素数は、メッセージの**出現（インスタンス）の番号**と配列のフィールドで引く（値のアドレスでは引かない。スライスが伸びたり、map の値・oneof のメンバーの一時値がコピーされたりしてアドレスが変わる・GC 後に再利用されるため）。インスタンスの番号は、既定値か固定長配列を持つ型（とそれを含む型）のメッセージにだけ付ける。

- **型・msg は REST と同じ**（`schema` のエラーカタログ）。input は Go の値（gRPC では送らないので、ログと `ErrorHandler` 用）。
- `Validate` や制約が 1 つも無い型は、走査を省く（プランに印を持つ）。

#### 9.6.3 エンコード

- §9.5.3 の規則で書く。入れ子のメッセージ（長さ付き）は **1 パス**で書く（長さのために先頭に 1 バイトを予約し、書き終えて 128 バイト以上だったときだけ中身を後ろへ詰め直す。protobuf-go の `Size` → `MarshalAppend` の 2 段ではない。`BenchmarkCodec` の `Item` 相当で 0 割り当て）。呼び出し側が持つバッファに追記する（`Append(dst, v)`）。
- **応答の検証**: REST の response model と同じく、送る前に §9.6.2 の 3 の走査を応答にもかける。エラーは `*fastapi.ResponseValidationError` として `Internal`（§9.8）。
- ポインタの nil の `Out`、nil の repeated 要素は `Internal`（`ResponseValidationError` と同じ扱い）。

#### 9.6.4 DoD と性能

- `proto.Marshal` との相互運用: 生成した記述子の dynamicpb メッセージをランダムに作り（`protorand` 相当を自前で）、`proto.Marshal` → grpcx のデコード → grpcx のエンコード → `proto.Unmarshal` が `proto.Equal`。逆向きも。
- fuzz: `FuzzDecode`（任意のバイト列で panic しない。ワイヤの失敗か検証エラーになる）、`FuzzRoundTrip`。
- ベンチマーク: `BenchmarkCodec`（`Item` 相当のモデル。protoc 生成コード + `proto.Marshal` を基準に、grpcx は 2 倍以内を目標。結果は `docs/benchmarks.md`）。

### 9.7 実行モデル（DI・検証・cleanup）

「呼び出し器」（`grpcx/internal/invoke`）が、両方のトランスポートで同じ順に実行する。

| 段 | unary | server-stream | client-stream | bidi |
|---|---|---|---|---|
| 1. ログの開始・panic の回収（サーバの span は外側の `Wrap`。§9.12） | ○ | ○ | ○ | ○ |
| 2. 要求メッセージの読み取りとデコード（ワイヤの失敗は `Internal` で終わる） | 1 通 | 1 通 | —（ハンドラが読む） | — |
| 3. 利用者の interceptor（unary は `req` に `*In`、stream は grpcx の `ServerStream`） | ○ | ○ | ○ | ○ |
| 4. 検証（§9.6.2 の 3）と `metadata` の束縛 → `inputErrs` | ○ | ○ | metadata だけ | metadata だけ |
| 5. `NewExtSession` → `ExtSession.SolveInto`（段 2 でデコードした `*In` に、依存の実行、header / cookie、注入。エラーは「依存 → header / cookie → 段 4 の `inputErrs`」） | ○ | ○ | ○ | ○ |
| 6. ハンドラ | `h(ctx, in)` | `h(ctx, in)` が列を返す | `h(ctx, in, reqs)` | `h(ctx, in, stream)` |
| 7. 応答の検証とエンコード | 1 通 | — | 1 通 | — |
| 8. `ExtSession.EndFunction(err)`（function スコープの cleanup） | 送信前 | 列を返した直後、最初の送信の前（REST のストリームと同じ） | 送信前 | ハンドラが戻った後 |
| 9. 送信 | 1 通 | 列を最後まで引いて、要素ごとに検証・エンコード・送信 | 1 通 | ハンドラの中の `Send` |
| 10. status（トレーラ） | ○ | ○ | ○ | ○ |
| 11. `ExtSession.End(err)`（request スコープの cleanup。追跡付きのゴルーチン） | ○ | ○ | ○ | ○ |

- **ctx**: ハンドラ・プロバイダの ctx はリクエストの ctx（クライアントのキャンセルと deadline で終わる。§9.8.5）。cleanup の ctx は REST と同じく `WithoutCancel`。
- **ストリームの受信**（`reqs` と `Stream.All` / `Recv`）: 1 通ずつデコードと検証をする。ワイヤの失敗は `(zero, status error)` を返して以後は終わり、検証エラーは `(zero, *fastapi.RequestValidationError)` を返して次の受信に進める（ハンドラが続けるか決める。そのまま返せば `InvalidArgument`）。検証エラーの status メッセージには何通目かを付ける。
- **server-stream の列**: 列の要素の検証の失敗は `Internal` で終える。クライアントの切断で送信が失敗したら列を止め（`yield` が false を返す）、status は書かない。列の `err` は §9.8 の写像で終える。
- **interceptor が見るもの**: unary の `req` は検証・DI の前の `*In`（`pb` フィールドだけ埋まっている）。grpc-go と同じく、デコードの失敗は interceptor に届かない。検証・DI の失敗とハンドラのエラーは interceptor に生のエラー（`*fastapi.HTTPException` など）として返り、写像（§9.8）は連鎖の外側で行う。
- **lifespan 依存**: `App.Startup` が gRPC のメソッドの分も起動する（§9.2.3）。
- **省略**: `In` に依存・header / cookie・注入型・`Dependencies` が 1 つも無いメソッドは橋に登録せず、段 5・8・11 を省く（`inputErrs` があればそのまま `*RequestValidationError` にする。判定は Build で `params.DependantOf(In)` から。GraphQL の速い経路と同じ）。
- **性能**: P11-05 で `BenchmarkGRPCUnary`（標準モードとコードファースト、自前とネイティブ、依存なしと依存 3 段）を置き、`docs/benchmarks.md` に記録する。目安は「コードファーストは同じメッセージの標準モードの +20% 以内」。

### 9.8 エラーと status の写像（P11-06）

#### 9.8.1 写像の順序

ハンドラ（または検証・DI・列）が返したエラーを、上の行から順に照合する。照合は `errors.As` と同じくエラーの連鎖を外側からたどる。

| 順 | エラー | status |
|---|---|---|
| 1 | `GRPCStatus() *status.Status` を持つ（`status.Error` など） | そのまま |
| 2 | `grpcx.ErrorHandler[E]` に一致（`E` が `error` のものを除く） | ハンドラが返したエラーを、この表で（1 から。ただし同じハンドラは再び照合しない）写像する。ハンドラ自身の panic は `Internal` |
| 3 | `*fastapi.HTTPException` | code は表 9.8.2。メッセージは `Detail` が文字列ならそれ、nil ならステータスの句（`Not Found`）、それ以外は `fastapi.JSONableEncoder` の JSON。`Headers` は小文字のキーでトレーラのメタデータに入れる（`WWW-Authenticate` → `www-authenticate`。予約のキーは捨てる） |
| 4 | `fastapi.ValidationException`（`*RequestValidationError`） | `InvalidArgument` + `google.rpc.BadRequest`（§9.8.3） |
| 5 | `*fastapi.ResponseValidationError` | `Internal`、メッセージ `Internal Server Error`。エラーを報告する（下） |
| 6 | `context.DeadlineExceeded` | `DeadlineExceeded` |
| 7 | `context.Canceled`、`fastapi.ErrClientDisconnect` | `Canceled`（クライアントが去っていれば何も書かない） |
| 8 | メッセージの上限超過（grpcx の内部エラー） | `ResourceExhausted`（grpc-go の `rpc_util.go` と同じ文言。受信 `grpc: received message larger than max (N vs. M)`、展開後 `grpc: message after decompression larger than max (N vs. M)`。送信 `trying to send message larger than max (N vs. M)`（`stream.go`。接頭辞なし）） |
| 9 | panic（`*srverr.PanicError`） | `Internal`、メッセージ `Internal Server Error`。報告する |
| 10 | それ以外 | `ErrorHandler[error]` があればそれが返したエラーを 1〜9 で写像する（core の `ExceptionHandler[error]` と同じく「最後の砦」）。無ければ `Unknown`、メッセージは `err.Error()`（grpc-go の `status.FromError` と同じ）。どちらも報告する |

- **報告**: 5・9・10 は REST の ServerError 層と同じく `srverr.Report(ctx, err)`（uvicorn はログ、テストは失敗）に渡し、Reporter が無ければ slog に出す。
- 10 の `err.Error()` を送るのは grpc-go と connect-go の慣習に合わせたもので、REST（500 の本文に詳細を出さない）と違う。隠したいときは `ErrorHandler[error]` で書き換える（例: `status.Error(codes.Internal, "internal error")` を返す。G-5）。
- **トレーラだけの応答**: 応答ヘッダをまだ送っていない（メッセージも `SendHeader` も無い）ときの status は、HTTP/2 の HEADERS 1 枚（Trailers-Only。`grpc-status` と送信トレーラのメタデータを初めのヘッダに入れ、本文を書かずにハンドラを終える）で送る。送った後は通常のトレーラ。

#### 9.8.2 HTTP ステータス → gRPC code（`CodeFromHTTPStatus`）

google.rpc.Code の HTTP 写像（`google/rpc/code.proto`、AIP-193）の逆を基本にした。gRPC の `doc/http-grpc-status-mapping.md`（grpc-go の `HTTPStatusConvTab`。400 → `Internal`、404 → `Unimplemented`）は「プロキシが返した HTTP エラー」の写像で、アプリの例外には合わないので使わない。

| HTTP | code | HTTP | code |
|---|---|---|---|
| 400 | `InvalidArgument` | 416 | `OutOfRange` |
| 401 | `Unauthenticated` | 422 | `InvalidArgument` |
| 403 | `PermissionDenied` | 429 | `ResourceExhausted` |
| 404 | `NotFound` | 499 | `Canceled` |
| 405 | `Unimplemented` | 500 | `Internal` |
| 408 | `DeadlineExceeded` | 501 | `Unimplemented` |
| 409 | `AlreadyExists` | 502 | `Unavailable` |
| 410 | `NotFound` | 503 | `Unavailable` |
| 412 | `FailedPrecondition` | 504 | `DeadlineExceeded` |
| 413 | `ResourceExhausted` | その他の 4xx | `FailedPrecondition` |
| 415 | `InvalidArgument` | その他の 5xx | `Internal` |
| | | 1xx〜3xx | `Unknown` |

409 は `AlreadyExists` と `Aborted` の両方に写りうる。REST の CRUD で多い「既に存在する」を採った。`Aborted` が要るときは `status.Error(codes.Aborted, …)` を返す。

#### 9.8.3 検証エラー → `InvalidArgument` + `google.rpc.BadRequest`

- `details` に `google.rpc.BadRequest` を 1 つ付け、`ErrorDetail` 1 件を `FieldViolation` 1 件にする（順は `Errors()` の順）。
  - `field`: loc を AIP-193 のフィールドパスにしたもの。先頭の `"message"` は落とし（`item.price`、`items[0].price`、`attrs["color"]`）、それ以外の源は残す（`metadata.x-token`、`header.authorization`）。
  - `description`: pydantic の `msg`（REST の 422 と同じ文字列）。
  - `reason`: `type` の UPPER_SNAKE（`greater_than_equal` → `GREATER_THAN_EQUAL`）。
- status のメッセージ: `validation error: ` に続けて `<field>: <msg>` を `; ` で連結（最初の 10 件。超えたら `; and N more`）。
- `grpc-status-details-bin` は `google.rpc.Status`（code・message・details）の proto を base64（パディングなし）にしたもの（grpc-go と同じ）。

#### 9.8.4 メタデータとヘッダ

| 向き | 規則 |
|---|---|
| 受信 | grpc-go の `NewServerHandlerTransport` と同じ: リクエストのヘッダを小文字のキーで、予約のもの（`:` で始まる疑似ヘッダ、`content-type`、`user-agent`、`grpc-message-type`、`grpc-encoding`、`grpc-message`、`grpc-status`、`grpc-timeout`、`te`。grpc-go の `isReservedHeader` と同じ厳密な集合）を除いて入れ、`content-type`・`:authority`（`r.Host`）・`user-agent` は入れる。`grpc-*` を一括で除くのではなく、`grpc-previous-rpc-attempts` と `grpc-retry-pushback-ms` は通る（grpc-go と同じ）。`-bin` のキーは base64（パディングの有無どちらも）を復号。不正なら `Internal`（`malformed binary metadata`） |
| 送信ヘッダ | `grpc.SetHeader` / `SendHeader` の値。最初のメッセージか status の時点で送る。送った後の `SetHeader` はエラー（grpc-go と同じ） |
| 送信トレーラ | `grpc.SetTrailer` の値と `HTTPException.Headers`。`-bin` は base64（パディングなし） |
| 予約 | 利用者が予約のキー（受信の行と同じ集合）を送ろうとしたら捨てる（grpc-go と同じ）。加えて grpcx は `grpc-status-details-bin` も捨てる（status の詳細を自分で書くため、衝突させない。grpc-go はこのキーを予約にしていない） |

`header` / `cookie` パラメータ（DI）は HTTP のヘッダをそのまま読むので、ヘッダ名の大文字小文字を区別せず、値は latin-1 として読み、`-bin` は base64 の文字列のまま（REST と同じ規則）。

#### 9.8.5 deadline とキャンセル

- `grpc-timeout`（`\d{1,8}[HMSmun]`）を `context.WithTimeout` にする。不正なら `Internal`（`malformed grpc-timeout: …`）。
- クライアントの RST_STREAM・切断は net/http がリクエストの ctx を cancel する。ハンドラが ctx のエラーを返せば `Canceled` / `DeadlineExceeded`（表 9.8.1 の 6・7）。
- deadline を過ぎた後もハンドラが戻らなければ、status を書かずにストリームを閉じる（クライアントは自分の deadline で `DeadlineExceeded` を見る）。同一ポートの自前トランスポートでは、このうち**書き込みで詰まっている場合だけ**を実装した（§9.10.1。`Send` / `SendHeader` の間だけ `http.ResponseController.SetWriteDeadline(deadline)` を掛け、RST_STREAM で `Send` を `DeadlineExceeded` で戻す）。ハンドラが ctx を見ずに計算し続ける場合は切り離せない（既知の差）。
- graceful shutdown: 実行中の RPC は uvicorn の shutdown（`TimeoutGracefulShutdown`）まで待たれ、超えると ctx が cancel される。長いストリームは `uvicorn.ShuttingDown(ctx)` を見て自分で終えてよい（ctx はリクエストの ctx なので取れる）。

### 9.9 自前トランスポート（同一ポート。P11-02）

#### 9.9.1 振り分け（`MatchRequest`）

- `Content-Type` が `application/grpc`、または `application/grpc+` か `application/grpc;` で始まる（grpc-go の `grpcutil.ContentSubtype`）。`SamePort(false)` なら常に偽。
- 一致したリクエストのうち: POST でなければ 405（`Allow: POST`、本文 `invalid gRPC request method "GET"`）、HTTP/2 でなければ 505（`gRPC requires HTTP/2`）、`ResponseWriter` が `http.Flusher`（`Unwrap` を辿ってもよい）でなければ 500（`gRPC requires a ResponseWriter supporting http.Flusher`）。いずれも grpc-go と同じ平文。サブタイプが `proto` 以外（`+json` など）は status `Unimplemented`（M6 は proto だけ）。
- gRPC-Web（P11-10）: `application/grpc-web`・`application/grpc-web+proto`・`application/grpc-web-text`・`application/grpc-web-text+proto` を振り分ける（`GRPCWeb(true)` が既定。`-text` の後は `+`・`;`・終端のみ、大文字小文字は区別しない。`SamePort(false)` では効かない）。`application/grpc-websocket` などは gRPC-Web ではなく、振り分けずに REST 側へ流れて 404 になる。`GRPCWeb(false)` なら gRPC-Web の content type も REST 側へ流れて 404。一致したリクエストの POST 以外の 405 と、`proto` 以外の `Unimplemented` は gRPC と同じ。HTTP/1.1 でも配信するので、505 の判定は gRPC-Web には掛けない。`http.Flusher` でない `ResponseWriter`（ラッパの裏の HTTP/1.1 など）でも 500 にせず、その場合は応答の終わりにまとめて書き出す。

#### 9.9.2 メソッドの解決

`r.URL.Path` の `/<service>/<method>` で引く（最後の `/` で分ける）。`/` で始まらない・`/` が 1 つも無いなら `Unimplemented`（`malformed method name: "<path>"`）、サービスが無ければ `Unimplemented`（`unknown service <service>`）、メソッドが無ければ `Unimplemented`（`unknown method <method> for service <service>`）。文言は grpc-go v1.84.1 の `server.go`（`handleStream`）と同じ。表は Build で作った不変の map。

#### 9.9.3 フレーム

- 1 バイトの圧縮フラグ + 4 バイトのビッグエンディアンの長さ + 本体。長さが `MaxRecvMsgSize` を超えたら本体を読まずに `ResourceExhausted`。
- 本文は `r.Body` を同じゴルーチンで読む（grpc-go の `ServeHTTP` のような読み取り用のゴルーチンとチャネルを作らない。§9.1.2 の差の主因）。unary と server-stream は 1 通読んだ後に EOF を確かめる。文言は grpc-go v1.84.1 の `stream.go`（`serverStream.RecvMsg`）と同じ `Internal`: 0 通なら `cardinality violation: received no request message from non-client-streaming RPC`、2 通以上なら `cardinality violation: received multiple request messages for non-client-streaming RPC`。フレームの途中で本文が終わったら `Internal`（`unexpected EOF`）。
- 応答: HTTP 200、`Content-Type` は要求のもの（grpc-go と同じくそのまま返す）、`Trailer: Grpc-Status, Grpc-Message, Grpc-Status-Details-Bin` を宣言し、メッセージごとに書く。ストリームはメッセージごとに `Flush`、unary は最後の status で 1 回。

#### 9.9.4 圧縮

- 受信: `grpc-encoding` が `identity` か `gzip`（`compress/gzip`）。それ以外は `Unimplemented`（`grpc: Decompressor is not installed for grpc-encoding "br"`）と `grpc-accept-encoding: gzip`。圧縮フラグが立っているのに `grpc-encoding` が無い・`identity` なら `Internal`（`grpc: compressed flag set with identity or empty encoding`）。展開後の大きさにも `MaxRecvMsgSize` を掛ける（圧縮爆弾）。
- 送信: grpc-go の既定と同じく、要求と同じ圧縮で返す（要求が gzip なら gzip）。`grpc-accept-encoding: gzip` を付ける。
- `grpc.SetSendCompressor` / `ClientSupportedCompressors` は grpc-go の内部型を要求するので動かない（エラーを返す。`docs/compat.md`）。

#### 9.9.5 上限と資源

- `MaxRecvMsgSize`（既定 4 MiB）と `MaxSendMsgSize`（既定 `math.MaxInt32`）はメッセージ単位。App の `MaxBodySize` は効かない（§9.2.2）。
- 同時ストリーム数、ping、フロー制御は uvicorn（net/http）の HTTP/2 の設定（api.md §2.5「HTTP/2 の設定」）。`LimitConcurrency` は gRPC のストリームも数える。
- 1 呼び出しの追加のゴルーチンは 0（request スコープの cleanup があるときだけ REST と同じく 1）。

#### 9.9.6 grpc-go の API との接点

- `grpc.ServerTransportStream` を実装した値を ctx に入れる（`Method`、`SetHeader`、`SendHeader`、`SetTrailer`）。`grpc.ServerStream` の実装は別の型にする（`SetTrailer` の戻り値の有無が違う。スパイクで確認）。
- `peer.Peer`: `Addr` は `r.RemoteAddr`（uvicorn の proxy headers の後のクライアントではなく TCP の相手。grpc-go と同じ）、`LocalAddr` は `http.LocalAddrContextKey`、TLS なら `AuthInfo` に `credentials.TLSInfo`（grpc-go の `ServeHTTP` と同じ）。
- 使う grpc-go の API のうち `NewContextWithServerTransportStream`・`ServerTransportStream`・`ForceServerCodecV2`・`reflection.NewServerV1` / `ServerOptions` は EXPERIMENTAL（R-yy 案）。

### 9.10 専用ポート（grpc-go ネイティブ。P11-02）

```go
gs, err := grpcx.Of(app).NativeServer(grpc.KeepaliveParams(kp)) // App を Build する
lis, _ := net.Listen("tcp", ":50051")
go gs.Serve(lis)        // App の Startup の後に（uvicorn.Server なら WaitStarted(ctx) を待ってから）
// 停止は gs.GracefulStop()
```

- `NativeServer` は App を Build し（エラーはそのまま返す）、`grpc.NewServer(<grpcx の上限から作った opts>..., <利用者の opts>..., grpc.ForceServerCodecV2(codec))` の順で作り（後の指定が勝つ）、全サービスを登録して返す。呼ぶたびに新しい `*grpc.Server`。
- 標準モードのサービスも、grpcx の呼び出し器で包んだ `ServiceDesc` で登録する（計装・interceptor・エラーの写像を同一ポートと同じにするため）。コードファーストのメソッドは動的な `ServiceDesc` にする。
- **コーデック**: grpcx の受信用の値（生のバイト列を持つ）と送信用の値（エンコード済みの値）はコーデックが自分で扱い、それ以外（`proto.Message`）は grpc-go の `proto` コーデック（`encoding.GetCodecV2("proto")`）に委ねる。名前は `proto`。利用者が別の `ForceServerCodec` / `ForceServerCodecV2` を渡すとコードファーストが動かない。`grpc.ServerOption` は中身を調べられないので検出はせず、godoc で禁止する（grpcx のコーデックを最後に足すので、通常は grpcx のものが勝つ）。
- `MaxRecvMsgSize` などの grpcx のオプションは grpc-go の `ServerOption`（`grpc.MaxRecvMsgSize` ほか）に写し、利用者の opts より前に置く（利用者が同じものを渡せば利用者が勝つ）。
- **DI に渡す接続**: メタデータから合成した `*http.Request`（`Method` POST、`URL.Path` は完全なメソッド名、`Proto` `HTTP/2.0`、`Header` はメタデータ（`-bin` は base64 に戻す）、`Host` は `:authority`、`RemoteAddr` は peer、`TLS` は `credentials.TLSInfo` の `State`、本文は `http.NoBody`、ctx は RPC の ctx）。`NewExtSession` が App の接続情報を入れる（§9.2.3 の (E)）。
- lifespan は App を配信する側（uvicorn）が行う。gRPC だけのデプロイで専用ポートを使うときは、利用者が `app.Startup` / `app.Shutdown` を呼ぶ（godoc に例を置く。`grpcx.ServeNative` のような補助は M6 では作らない。§9.15 の followup）。
- `grpc.SetSendCompressor`、`StatsHandler`（otelgrpc）、keepalive の強制など grpc-go の機能はここでは使える。

#### 9.10.1 実装メモ（P11-02。設計との差と、設計に無かった判断）

実装は `grpcx/`（`server.go`・`serve.go`・`native.go`・`options.go`・`bridge.go`）、`grpcx/internal/transport/`（フレーム、圧縮、メタデータ、`Call`）、`grpcx/grpcxtest/`。標準モードだけで、interceptor・DI・コードファースト・エラーの写像の拡張（P11-05〜P11-08）は含まない（P11-06 で入った分は §9.10.3）。

- **`Of`** は `core.UseExtProtocol` に非公開の `protocol`（`bridge.go`。core を import する唯一のファイル）を渡す。`*Server` は `ExtProtocol` を実装しない。`RequiresHTTP2` は `SamePort` の値（`SamePort(false)` の App は HTTP/2 を要求しない）。`ExtInputs` の付与（`AttachExtInputs`）はコードファーストの P11-05 で足す。
- **登録と Build**: `RegisterService` は `HandlerType` を検査し（grpc-go と同じ条件で panic）、Build（`BuildProtocol`）の後は panic。同じサービス名は Build エラー（メッセージに `registered twice`）。メソッド表は Build で作って `atomic.Pointer` で差し替える（再コンパイルでも同じ内容）。
- **未実装**: 表にない `/<service>/<method>` は Trailers-Only の `Unimplemented`（§9.9.2 の文言）。
- **`Call`（`internal/transport`）**: 1 呼び出し 1 つ。`Accept` が POST・HTTP/2・content-subtype（`proto` だけ。他は `Unimplemented`）・`grpc-timeout`（不正なら `Internal`）・メタデータ（`-bin` の base64 が不正なら `Internal`）・`grpc-encoding`（`identity` / `gzip` 以外は `Unimplemented` + `grpc-accept-encoding: gzip`）を見て、ctx（metadata・peer・`grpc.ServerTransportStream`・deadline）を作る。`*Call` が `grpc.ServerTransportStream`、`*Stream` が `grpc.ServerStream`（`SetTrailer` の戻り値が違うため別の型）。
- **応答の形**: ヘッダはヘッダの設定か最初のメッセージの時に出す（`Content-Type` は要求のものを返す。`Trailer: Grpc-Status, Grpc-Message, Grpc-Status-Details-Bin` を宣言し、利用者のトレーラは `http.TrailerPrefix` で付ける）。メッセージもヘッダも無く、`SetHeader` の値も無ければ Trailers-Only（`Flush` せずに HEADERS 1 枚）。`SetHeader` の値があるときは grpc-go と同じくヘッダを別に送ってからトレーラで終える。`grpc-message` は grpc-go と同じパーセントエンコード。unary は最後まで `Flush` せず、ストリームはメッセージごとに `Flush`。
- **deadline・キャンセル（P11-06 から移した分）**: `grpc-timeout` を `context.WithTimeout` にし、ctx が終わったら `context.AfterFunc` で `r.Body.Close()` する。net/http の HTTP/2 の本文は ctx を見ないので、`Recv` で待つハンドラを起こすため（`Recv` は ctx のエラーを `DeadlineExceeded` / `Canceled` の status にして返す）。ハンドラが ctx を見ずに戻らない場合に status を書かずにストリームを閉じる（§9.8.5）処理は実装していない（1 呼び出し 1 ゴルーチンの設計では、ハンドラを放置せずに切り離す手段が無い。ハンドラが戻れば、その結果を status に書く）。例外は書き込みで詰まったとき: クライアントが読まずにフロー制御の窓が尽きると `Send` が戻らなくなるので、`Send`（と `SendHeader`）が書いて `Flush` する間だけ `http.ResponseController.SetWriteDeadline(grpc-timeout の deadline)` を掛け、書き終えたら外す。deadline に達すると net/http が RST_STREAM（`INTERNAL_ERROR`）でストリームを閉じ、詰まっていた書き込みが失敗して `Send` は `DeadlineExceeded` で戻る（このときリクエストの ctx は `Canceled` になるが、deadline を過ぎていれば `DeadlineExceeded` と報告する）。アイドルなストリームや順調に書けているストリームは外した後なので影響を受けない。**既知の差**: (1) `Send` の外にある書き込み、つまりハンドラが戻ってから net/http が本文の残りを `Flush` する間（unary で窓より大きい応答を読まないクライアント）は、deadline では起こせない（status のトレーラはその後に出るため。接続のタイムアウトか shutdown に任せる）。(2) ハンドラが ctx を見ずに戻らない場合は、書き込みをしない限り切り離せない。クライアントが自分の deadline で RST_STREAM を送ると、サーバの ctx は `Canceled` になりうる（サーバ自身のタイマと競る。grpc-go のネイティブも同じ）。
- **カーディナリティ**: unary と server-stream の要求は `Stream.Single` / `Call.RecvSingle` が §9.9.3 の文言で検査する（2 通目の有無を確かめるために本文の EOF まで読むので、クライアントは unary でも half-close しなければならない。grpc-go のクライアントはそうする）。
- **`panic`**: 回収して `Internal`（`Internal Server Error`）にし、`srverr.Report`（無ければ slog）で報告する。`http.ErrAbortHandler` は回収しない。
- **エラーの写像（暫定。P11-06 で §9.8 の表に置き換えた。§9.10.3）**: `status` を持つエラーはそのまま、`context.DeadlineExceeded` / `Canceled` は対応する code、それ以外は `Unknown` + `err.Error()`（grpc-go と同じ。RPC-5）。`HTTPException`・検証エラー・`ErrorHandler` は P11-06。
- **`NativeServer`**: `App.Build` の後に `grpc.NewServer(MaxRecvMsgSize, MaxSendMsgSize, 利用者の opts...)` に登録した記述子をそのまま登録する。コーデックの委譲（`ForceServerCodecV2`）はコードファーストの P11-05 で足した（§9.10.2）。呼び出し器での包み（計装・interceptor・写像を同一ポートと揃える。§9.10）は P11-06・P11-08。標準モードの専用ポートでは panic は回収されない（grpc-go の挙動）。
- **性能**（`BenchmarkUnary`、32 バイト、grpc-go のクライアント込み、18 コア、`-benchtime 2s`）: 同一ポート 45 µs / 198 allocs、専用ポート 18 µs / 143 allocs（約 2.5 倍。§9.1.2 のスパイクと同じ傾向）。ping-pong は 57 µs と 50 µs。
- **テスト**: `interop_test.go` に grpc-go の interop（`interop/test_utils.go`）の 14 ケース（empty_unary、large_unary、client_streaming、server_streaming、ping_pong、empty_stream、timeout_on_sleeping_server、cancel_after_begin、cancel_after_first_response、custom_metadata、status_code_and_message、special_status_message、unimplemented_service、unimplemented_method）を移植し、2 つのトランスポートで通す（`interop` パッケージは `x/oauth2` を引くので import せず、`interop/grpc_testing` の生成コードを使う）。`wire_test.go` は net/http の h2c クライアントで直接話して、Trailers-Only・405・505・圧縮・展開爆弾・panic・deadline を見る。フレームのパーサ、`grpc-timeout`、`grpc-message` の往復に fuzz がある。

#### 9.10.2 実装メモ（P11-05。コードファーストのメソッド。設計との差と、設計に無かった判断）

実装は `grpcx/service.go`（`Service`・`NewService`・`Mount`・オプション）、`methods.go`（`Unary` / `ServerStream` / `ClientStream` / `BidiStream` と 4 種類の実行）、`stream.go`（`Stream`・受信用と送信用の値）、`compile.go`（Build でのコンパイル）、`invoke.go`（呼び出しの枠・エラーの暫定の写像）、`codec.go`（専用ポートのコーデック）、`bridge_codefirst.go`（DI の橋。core を import する 2 つ目のファイル）。

- **コードファーストも `grpc.ServiceDesc` にする**: コンパイルは各サービスを、動的な `grpc.ServiceDesc`（`HandlerType` は `(*any)(nil)`、`Metadata` は `.proto` のパス、`impl` は空の値）にして、標準モードのサービスと同じ表（`callTable`）と同じ `RegisterService` に載せる。同一ポートの `serveUnary` / `serveStream` も、`NativeServer` も、標準モードと同じ経路で動き、違いは `method.codeFirst`（同一ポートで呼び出しの環境を context に入れる）と、専用ポートのコーデックだけになる。
- **メッセージの受け渡し**: `internal/transport` に `Unmarshaler`（`UnmarshalWire([]byte) error`）と `Marshaler`（`AppendWire([]byte) ([]byte, error)`）を足し、`Call.Recv` / `Call.Send` が `proto.Message` の代わりに受け付ける。受信用の値 `receiver` は wire のプランで `Decode` し、**デコードの失敗と検証エラーは値に持って `nil` を返す**（grpc-go のネイティブのトランスポートはコーデックのエラーを `Internal` に包んでしまうので、ハンドラが `*wire.DecodeError` → `Internal`（`grpc: failed to unmarshal the received message: …`）、`wire.ErrExpansion` → `ResourceExhausted` と、両方のトランスポートで同じに写す）。送信用の値 `encoded` はハンドラが検証とエンコードを済ませた（応答の検証エラーを写像できるように）バイト列で、専用ポートのコーデックは `*encoded` をそのまま書く。
- **専用ポートのコーデック**: `NativeServer` は、コードファーストのサービスがあるときだけ、最後に `grpc.ForceServerCodecV2(codec)` を足す。名前は `proto`。`transport.Unmarshaler` / `Marshaler` はコーデックが扱い、それ以外は `encoding.GetCodecV2("proto")` に委ねる。
- **DI（足場）**: `Mount` が最初に `core.NewExtInputs` + `AttachExtInputs` で App に付ける（`Owned` は `pb` タグのあるフィールド。`pb:"-"` と `pb:"*"` も含む）。`ExtSpec.Prepare` は、コンパイルが決めた**エンジンが要るメソッド**（`Dependencies` オプション、または `Without(Owned)` した `In` に依存・header・cookie・注入型・path/query/body があるもの）の `In` をエントリにする。`ExtSpec.Check` は `*Request` / `*Response` / `*WebSocket` / `*BackgroundTasks` の注入と、`pb` の無い path / query / body / form / file を Build エラーにする（`metadata` タグの規則は P11-06）。エンジンが要らないメソッドはセッションを作らない（§9.7 の省略）。
- **呼び出しの枠 `frame`**: 1 呼び出し 1 つ。`open`（`NewExtSession`。own）→ `solve`（`SolveInto`。セッションが無ければ検証エラーだけ）→ ハンドラ → `endFunction`（function スコープ。応答の送信の前）→ `scheduleEnd`（request スコープ。同一ポートは status を書いた後に `callEnv.runAfter` で `End`、専用ポートはハンドラが戻った時点で `End`＝応答の flush より前。grpc-go のネイティブにはハンドラが後で動ける時点が無い。既知の差）。**D-098**: 各呼び出しに `defer f.guard(&err)` を置き、panic（`Internal` + 報告）・途中の return・`SolveInto` のエラーのあとでも、`End` を予約していなければ `Finish` で終える。テスト `TestCodeFirstSessionEndsWhateverHappens`（panic、後続の依存の失敗、client が捨てる server-stream、ハンドラが途中で戻る bidi）で、開いた数と閉じた数が一致することを確かめた。
- **接続**: 同一ポートの依存は本物の `*http.Request`（`callEnv`。`ctx.Value`）を見る。専用ポートは `synthRequest`（§9.10 の表どおり。`-bin` は base64、`:authority` は `Host`、TLS は `credentials.TLSInfo`）。
- **interceptor**: 専用ポートの unary interceptor は `MethodDesc.Handler` の `interceptor` 引数で連鎖に入り、`req` に `*In`（`pb` フィールドだけ埋まった状態）を渡し、ハンドラの生のエラーを受け取る（写像は連鎖の外側）。stream の interceptor は grpc-go が `StreamDesc.Handler` の外側で呼ぶ。同一ポートの interceptor は P11-06。
- **暫定の写像**（`invoke.go` の `statusError`。P11-06 が §9.8 の表に置き換える）: status を持つエラー（ラップされていても）はそのまま、`ValidationException` は `InvalidArgument`（メッセージは `validation error: <field>: <msg>; …`。`BadRequest` の details は無い）、`*ResponseValidationError` は `Internal Server Error` で報告、`context.DeadlineExceeded` / `Canceled` はその code、それ以外は `Unknown` + `err.Error()`。`HTTPException` の写像と `ErrorHandler` は無い。ストリームの検証エラーの status メッセージに何通目かは付けていない（P11-06）。
- **`Stream.All`**: 「1 回だけ range できる」は強制していない（`Recv` の繰り返しで、EOF の後は EOF を返し続ける）。
- **実行順**: 応答の検証とエンコードは `EndFunction` の前（表 9.7 の 7 → 8）。サーバストリームの列は `EndFunction` の後に引く。
- **性能**（`BenchmarkGRPCUnary`、32 バイト、18 コア、grpc-go のクライアント込み）: 同一ポート 30 µs / 197 allocs（標準モード 27 µs / 197 allocs）、専用ポート 12.7 µs / 140 allocs（標準モード 12.8 µs / 143 allocs）。3 段の依存で +5〜6 µs / +23〜41 allocs。コードファーストは標準モードの +20% 以内に収まっている。`docs/benchmarks.md` への記録はオーケストレータ。
- **`examples/grpc-code-first`** はこのタスクでは作っていない（§9.14 の表の P11-05 の行。followup）。

#### 9.10.3 実装メモ（P11-06。DI・metadata・エラーの写像・interceptor。設計との差と、設計に無かった判断）

実装は `grpcx/errmap.go`（写像の表・`ErrorHandler`・`CodeFromHTTPStatus`・BadRequest）、`wrap.go`（呼び出し器の外側の包み）、`metadata.go`（`metadata` タグ）。`invoke.go` の暫定の `statusError` は廃止した。

- **包み（`wrap.go`）**: Build が全サービス（標準モードもコードファーストも）の `ServiceDesc` を `wrapDesc` で包み、**両方のトランスポートが包んだ表を使う**（同一ポートの `callTable` も `NativeServer` の `RegisterService` も）。包みは、(1) panic の回収（`Internal Server Error`、報告。`http.ErrAbortHandler` は同一ポートでは net/http に任せて再 panic し、専用ポートでは握りつぶしてプロセスが落ちるのを防ぐので `Internal`）、(2) サーバの interceptor（`UnaryInterceptors` / `StreamInterceptors`。grpc-go の連鎖と同じく先に渡したものが外側）、(3) 連鎖の**外側**での表 9.8.1 の写像、をする。そのため interceptor はメソッドの生のエラー（`*fastapi.HTTPException` など）を見る。専用ポートで利用者が `grpc.UnaryInterceptor` / `grpc.StreamInterceptor` を渡したときは、unary は grpcx の interceptor より外で生のエラーを見るが、**stream は包みの外側なので写像後の status を見る**（grpc-go が stream interceptor を `StreamDesc.Handler` の外で呼ぶため。既知の差）。
- **`ErrorHandler`**: `Server` に登録順の表を持つ（同じ `E` は置き換え）。照合は連鎖の外側から、リンクごとに登録順で型アサーション。ハンドラの戻り値は表の 1 行目から写像し直す（同じハンドラは再び聞かない。深さは 8 まで）。**`nil` を返すと辞退**（次のハンドラか表の行が答える）。ハンドラの panic は `Internal`。`E = error` は最後の砦（表の 10 行目）で、元のエラーを先に報告し、その戻り値の写像では二重に報告しない。**Build 後の登録は panic**（`RegisterService` と同じ。設計書は時期を決めていなかった）。
- **`HTTPException`**: メッセージと code は表のとおり。`Headers` は `grpc.SetTrailer(ctx, …)` で送る（小文字のキー。予約のキーと `grpc-status-details-bin` は捨てる）ので、トレーラだけの応答ではヘッダに入る。`security` の失敗（`401` + `WWW-Authenticate: Bearer`）も `www-authenticate` が付く（設計書どおり。依頼の「WWW-Authenticate は出さない」とは食い違うので要確認）。
- **検証エラー**: 入力の検証エラーは `*inputError`（`*fastapi.RequestValidationError` を埋め込み、`errors.As` で取り出せる）で、要求メッセージの記述子と、ストリームでは何通目かを持つ。記述子が要るのは、loc の文字列が「フィールド名」か「map のキー」かを記述子でしか判別できないため（`attrs["color"].price`）。BadRequest の `field` は §9.8.3 のとおり。`reason` は `strings.ToUpper(type)`。メッセージは最初の 10 件、超えると `; and N more`、デコーダの上限（`wire.MaxErrors` = 100）に達しているときは `; and N or more`（それ以上あるかもしれない）。ストリームの何通目かは `validation error in message N: …`（クライアントストリームと bidi の受信、`Stream.Recv` / `All`）。
- **ストリームの受信の失敗**: ワイヤの失敗（protobuf でない・接続断）は `recvState` に**ラッチ**する。以後の `Recv` は同じエラーを返して読み進めず、`All` と client-stream の列はそのエラーの後で終わる（P11-05 のレビュー指摘。検証エラーはラッチしない）。
- **`metadata` タグ**: `internal/reflectx` が `metadata` を `arg` / `pb` と同じ引数タグとして扱い（制約タグが付けられる。REST・provider・struct 依存では `ArgFieldsError`）、grpcx が Build で `schema.CompileField` した型から束縛の計画を作る。値は `metadata.FromIncomingContext(ctx)` から読む（`:authority` を含む）。`string` と scalar は最初の値（`SetFromString`）、`[]T` は全部（`SetFromStrings`）、`[]byte` は文字列のバイト列（`-bin` は grpc-go が復号済み）、既定値は `SetFromStringUnchecked`（`default:"null"` は何もしない）。必須は header と同じ。エラーの loc は `("metadata", key)`。Build エラー: 大文字・不正な文字のキー、`grpc-` で始まるキー、空のキー、`pb`（`-` 以外）・REST の源のタグ・`depends` / `security`・注入型との併用、map / interface などの型、同じキーの重複。束縛の順は「メッセージの検証エラー → metadata のエラー」を `inputErrs` として `SolveInto` に渡す（エンジンの header / cookie のエラーが先）。client-stream と bidi も metadata だけは束縛する。
- **`ParallelDependencies`**: `core.ExtEntry.Parallel` を足した（`extDepRoute` が `Sequential` を外して `ParallelDependencies` を立てる）。メソッドの指定がサービスに勝つ。
- **接続**: 同一ポートの依存が見る `*http.Request` は `env.r.WithContext(ctx)`（RPC の ctx。`grpc-timeout` の deadline・metadata・peer を持つ）にした。専用ポートの `synthRequest` と同じになる（P11-05 のレビュー指摘）。
- **`wire.Limits`**: `Message.WithLimits(Limits{MemoryFloor: MaxRecvMsgSize})` を `In` と `Req` のプランに掛ける（`MaxRecvMsgSize(0)` は既定の 4 MiB）。
- **`*Server.NativeServer`**: 包んだ表を登録する。godoc に、専用ポートの request スコープの cleanup は `ExtSession.End`（追跡付きのゴルーチン）で非同期に走るので、応答より前に終わらせたい処理（コミットなど）は function スコープに置く、と書いた。
- **既知の差・残り**: 専用ポートでの利用者の stream interceptor は写像後の status を見る。`RequestObserver` への報告・`Logger` は P11-08。`examples/grpc-errors` は作っていない（followup）。

### 9.11 reflection・health・`.proto` の配信（P11-07）

- **reflection**（`Reflection(true)`）: `reflection.NewServerV1(reflection.ServerOptions{Services: s, DescriptorResolver: 解決器})` を v1 と v1alpha（`asV1Alpha` は非公開なので `reflection.NewServer` を使う）で登録する。解決器は App の `*protoregistry.Files`（コードファースト）→ `protoregistry.GlobalFiles`（標準モードと WKT）の順（スパイクで確認）。`Services` は `s.GetServiceInfo()`（全サービスの名前とメソッド。`Metadata` にファイル名）。
- **health**（`Health(true)`）: `health.NewServer()` を登録し、Build の後に `""` と全サービスを `SERVING` にする。shutdown 時の `NOT_SERVING` への切り替えは自動ではしない（uvicorn の lame duck と連携する手段が無い。`s.Health().SetServingStatus` で手動。§9.15 の followup）。
- **`ProtoURL(url)`**: App に REST のルートを 2 つ足す（`AddRoute`。`IncludeInSchema(false)`、名前 `grpc_proto_index` / `grpc_proto_file`）。`GET {url}` は `{"files": ["items/v1/items.proto", ...]}`（JSON）、`GET {url}/{file:path}` は `text/plain; charset=utf-8` の本文（無ければ 404）。
- **CLI**: `(*Server).ProtoFiles()` を P12-02 の `fastapi-go proto` が使う（隠しフラグでエクスポートする仕組みに載せる）。
- **DoD**: Go のテストで reflection クライアント（`grpc_reflection_v1`）による list・ファイルの取得・WKT の依存の取得、health の Check と Watch。grpcurl のシナリオ（`list`、`describe`、`-d` での unary 呼び出し）は `scripts/` のスクリプトで行い、grpcurl が無ければスキップする（`go run github.com/fullstorydev/grpcurl/cmd/grpcurl@<版>` も可。go.mod には足さない）。

### 9.12 interceptor・telemetry・ログ（P11-08）

P12-01（D-092）の core の計装は `Instrumentation`（`Wrap` がスタックの最外層でサーバの span とメトリクスを作る）と、リクエストの context に入る `RequestObserver`（`Operation`・`RouteSelected`・`ValidationFailed`・`Exception`・`Data`）の 2 つである（`core/instrument.go`）。gRPC はこれに次のように載る。外側から順に:

1. **サーバの span**（telemetry の `Wrap`。同一ポートだけ）: 振り分けは `Wrap` の内側にある（§9.2.3）ので、gRPC のリクエストも `Wrap` を通る。telemetry は `POST` で `Content-Type: application/grpc*`（gRPC-Web も）を見て **rpc の規約に切り替える**。P12-01 が固定した semconv（スキーマ 1.44.0）の rpc は新しい名前で、span 名は `<package>.<Service>/<Method>`（`rpc.method`。`RouteSelected` が来るまでは `grpc`）、属性は `rpc.system.name=grpc`・`rpc.method`・`rpc.response.status_code`（`OK`・`NOT_FOUND` などの名前）・`error.type`（失敗のとき）・`server.address`・`server.port`・`network.peer.address`・`network.peer.port`、メトリクスは `rpc.server.call.duration`（s）。旧来の名前（`rpc.system`・`rpc.service`・`rpc.grpc.status_code`・`rpc.server.duration`（ms））は使わない。code は応答の `Grpc-Status`（トレーラ、または Trailers-Only のヘッダ）から読み、`UNKNOWN`・`DEADLINE_EXCEEDED`・`UNIMPLEMENTED`・`INTERNAL`・`UNAVAILABLE`・`DATA_LOSS` だけ span を Error にする。**telemetry は grpc を import しない**（文字列だけで判定する。depguard の `telemetry` 規則）。HTTP の `http.route` は使わず、grpcx が `RouteSelected("/pkg.Service/Method", false)` で method を知らせる（サーバに無いメソッドは通知しない: `rpc.method=_OTHER`＋`rpc.method_original`）。詳細は `docs/design/telemetry.md` §3。メタデータ・メッセージ・`authorization` は属性にもログにも出さない。
2. **ログ**（`Logger(l)`）: 1 呼び出し 1 レコード（`INFO`。code が `OK` 以外は `WARN`、`Unknown` / `Internal` / `DataLoss` は `ERROR`）、メッセージ `gRPC call`、属性 `service`・`method`・`code`（コードの名前。`NotFound` など grpc-go の `Code.String()`）・`duration`・`peer`。`l` が Debug を有効にしているときだけ、失敗した呼び出しに `error`（写像の前のエラー。クライアントに伝えない詳細を含みうる）を足す。メタデータとメッセージは出さない。同一ポートと専用ポートの両方で出す（同一ポートでは存在しないメソッドも `Unimplemented` として出す。専用ポートは grpc-go が自分で答えるので出ない）。既定は出さない（uvicorn のアクセスログが HTTP の行を出す）。
3. **panic の回収**（`Internal`、報告。`RequestObserver.Exception` にもスタック付きで渡す）。grpc-go は panic でプロセスが落ちるが、grpcx は回収する（REST と同じ。`docs/compat.md`）。
4. （デコード）
5. **利用者の interceptor**（`UnaryInterceptors` / `StreamInterceptors`。grpc-go の型なので go-grpc-middleware などがそのまま使える）。
6. 検証・DI・ハンドラ。grpcx は context の `RequestObserver`（`fastapi.RequestObserverFromContext(ctx)`。無ければ何もせず、確保もしない。`observe.go`）に、REST の pipeline と同じ operation span を報告する: `TelemetryOperationDependencies`（セッションを開く・メタデータの束縛・検証・依存の解決）、`TelemetryOperationEndpoint`（ハンドラ。function はハンドラのシンボル）、`TelemetryOperationSerialization`（応答の検証とエンコード。server-stream は要素ごとではなく列全体で 1 つ。bidi は serialization なし）。operation の終了エラーは、status エラー（`GRPCStatus` を持つもの）なら nil（答えであって失敗ではない）、それ以外はそのまま（`*HTTPException`・検証エラーは telemetry が答えと判断する）、panic は panic のエラー。`RouteSelected` は各メソッドのラッパー（wrap.go）が呼ぶ。標準モード（protoc 生成）のサービスは route と例外だけで operation span は出ない。検証エラー（`*RequestValidationError`）は、ErrorHandler が答える場合も含めて写像の入口（深さ 0）で `ValidationFailed` に 1 度渡す。表 9.8.1 の 5・9・10 と panic は `Exception`（panic はスタック付き）。

- 写像（§9.8）は 5 の外側・2 の内側で行う（ログは最終の code を記録する）。
- **専用ポート**には `Wrap` が無い（HTTP の層が無い）。計装は grpc-go の `StatsHandler`（otelgrpc など）を `NativeServer(grpc.StatsHandler(...))` で渡す（利用者の依存。grpcx は otel を import しない）。operation span・`RouteSelected` は `RequestObserver` が無いので出ない（`Logger` は専用ポートでも出る）。
- `StatsHandler` は同一ポートでは使えない（grpc-go のトランスポートの機能）。

### 9.13 統一ハンドラ（REST・gRPC・GraphQL。P11-09）

D-032 のとおり共通の名前タグは設けず、各トランスポートのタグを 1 つの struct に並べる。典型はタグ 2 つで済む。

```go
type GetItemIn struct {
	ItemID int         `path:"item_id" pb:"1" ge:"1"` // GraphQL の引数名は itemId（導出）
	User   CurrentUser `depends:""`                  // 3 つとも同じ DI。CurrentUser は Authorization から作る
}

type Item struct {
	Name  string   `json:"name" pb:"1"`
	Price float64  `json:"price" pb:"2" gt:"0"`
	Tags  []string `json:"tags" pb:"3"`
	Cost  float64  `json:"cost" pb:"-"` // REST と GraphQL だけ
}

func getItem(ctx context.Context, in GetItemIn) (*Item, error) {
	it, ok := store.Get(in.ItemID)
	if !ok {
		return nil, &fastapi.HTTPException{StatusCode: 404, Detail: "Item not found"} // gRPC では NotFound
	}
	return it, nil
}

func main() {
	app := fastapi.New()
	fastapi.ProvideSecurity(app, security.OAuth2PasswordBearer[Token]{TokenURL: "token"})
	fastapi.Provide(app, currentUser)

	fastapi.Get(app, "/items/{item_id}", getItem)         // GET /items/3
	svc := grpcx.NewService("items.v1.ItemService")
	grpcx.Unary(svc, "GetItem", getItem)                   // /items.v1.ItemService/GetItem
	grpcx.Of(app, grpcx.Reflection(true)).Mount(svc)
	gql := graphql.NewSchema()
	graphql.Query(gql, "item", getItem)                    // { item(itemId: 3) { name } }
	graphql.Mount(app, "/graphql", gql)

	uvicorn.Main(app) // 同じポートで REST・GraphQL・gRPC（h2c を自動で有効にする）
}
```

- 統一ハンドラに課す制約（api.md §1.5 の更新案。GraphQL の G-1 と揃えた。RPC-4）: `Out` は struct へのポインタ（REST は `T` として文書化、gRPC はメッセージ、GraphQL は nullable）。`In`（とプロバイダ）の注入型は `HTTPConnection`・`SecurityScopes` だけ。`*Request`・`*Response`・`*WebSocket`・`*BackgroundTasks` を含む `In` は gRPC と GraphQL で Build エラー（REST だけのハンドラでは使える）。
- 同じ `HTTPException` が REST では 404 の JSON、gRPC では `NotFound`、検証エラーは REST では 422 の `detail`、gRPC では `InvalidArgument` + `BadRequest`（`field: item_id`、`description` は同じ pydantic の msg）になる。
- `examples/unified` の e2e テスト（P11-09 の DoD）: 3 つのトランスポートで、正常・404・検証エラー・認証エラー（401 / `Unauthenticated` + `www-authenticate`）を比べる。

### 9.14 パッケージとファイルの配置（layout.md §3 に従う）

| パス | 種別 | 中身 | タスク |
|---|---|---|---|
| `core/export_ext.go`（P10-11 の橋に追記） | core（`//fastapi:internal`） | `ExtProtocol`、`UseExtProtocol`、`AttachExtInputs`、`ExtSpec.Owned`、`ExtSession.EndFunction` / `End`、ルートの外のセッション | P11-11 |
| `core/app_stack.go`・`core/app.go` | core | 振り分けの層（`Wrap` の内側）、`(*App).RequiresHTTP2`（公開。`tools/facadegen/api.txt` の対象はメソッドなので一覧は変わらず、`surface.txt` に出る） | P11-11 |
| `internal/params`・`internal/depgraph`（追記） | 内部 | `Owned` によるフィールド単位の束縛の除外（P10-11 の `BindOptions.SkipArgs` / `Route.RootArgs` の一般化） | P11-11 |
| `schema/access.go`、`schema/check.go` | 公開（不安定な補助 API） | Opt / UnionN の読み書き、`CheckValue`、`CallHook`、変換済みの既定値 | P11-12 |
| `grpcx/doc.go`、`server.go`、`options.go` | 公開 | `Server`、`Of`、オプション、`ExtProtocol` を実装する非公開の型 | P11-02 |
| `grpcx/service.go`、`methods.go`、`stream.go` | 公開 | `Service`、`NewService`、`Unary` ほか、`Stream` | P11-03、P11-05 |
| `grpcx/errors.go` | 公開 | `ErrorHandler`、`CodeFromHTTPStatus`、写像 | P11-06 |
| `grpcx/native.go` | 公開 | `NativeServer`、委譲するコーデック、合成リクエスト | P11-02 |
| `grpcx/reflection.go`、`health.go`、`protourl.go` | 公開 | §9.11 | P11-07 |
| `grpcx/grpcxtest/` | 公開 | `NewClient`、`NewNativeClient` | P11-02 |
| `grpcx/internal/transport/` | 内部（`grpcx/` 配下だけが import できる） | フレーム、圧縮、ヘッダとトレーラ、timeout、メタデータの変換、`ServerTransportStream` / `ServerStream` の実装、gRPC-Web（P11-10） | P11-02、P11-10 |
| `grpcx/internal/protogen/` | 内部 | `pb` タグの解析、型の写像、命名、`FileDescriptorProto` の組み立てと検証、`.proto` の印字 | P11-03 |
| `grpcx/internal/wire/` | 内部 | コーデック（プランのコンパイル、デコード、検証の走査、エンコード）、fuzz | P11-04 |
| `grpcx/internal/invoke/` | 内部 | 呼び出し器（§9.7）、interceptor の連鎖、橋の呼び出し（`ExtSpec`・`Check`・セッション）、operation span とログ、エラーの写像の実行 | P11-05、P11-06、P11-08 |
| `examples/grpc-standard`（+ `greeterpb/` の生成コード） | 例 | 標準モード、同一ポート | P11-02 |
| `examples/grpc-dedicated-port` | 例 | `NativeServer` | P11-02 |
| `examples/grpc-code-first` | 例 | 4 種類のメソッド、`.proto` の golden | P11-05 |
| `examples/grpc-errors` | 例 | `HTTPException`、検証、`ErrorHandler`、metadata、セキュリティ | P11-06 |
| `examples/grpc-reflection` | 例 | reflection、health、`ProtoURL` | P11-07 |
| `examples/unified` | 例 | §9.13 | P11-09 |

- grpcx の import: ルート `fastapi`、`schema`、`core`（橋の識別子だけ）、`internal/{depgraph, reflectx, srverr}`。`core/datastructures` などほかの `core/…` は使わない。`telemetry` は import しない（逆も無い）。
- `examples/grpc-standard/greeterpb` の生成コードはコミットする（protoc-gen-go v1.36.12、protoc-gen-go-grpc v1.6.2。再生成の手順を `doc.go` の `//go:generate` コメントに書く。生成ツールは go.mod に足さない）。
- 公開ドキュメント（public-docs.md の GR-01〜GR-07）の `Examples` 列: GR-01 → `grpc-standard`・`grpc-code-first`、GR-02 → `grpc-code-first`、GR-03 → `grpc-standard`・`grpc-dedicated-port`、GR-04 → `grpc-code-first`、GR-05 → `grpc-errors`、GR-06 → `grpc-reflection`、GR-07 → `unified`。

### 9.15 タスク分割の修正案（`docs/plan/tasks-P11.md`。オーケストレータが反映する）

**追加するタスク**

- **P11-11** core の橋の gRPC 向けの拡張 — deps: P11-01、P10-11 — agent: `impl`（リスク区分 R2: 並行性の基盤と公開 API の `RequiresHTTP2`）
  - 内容: §9.2.3 の (A)〜(E) と `(*App).RequiresHTTP2` を実装する（`core/export_ext.go`、振り分けの層は `Instrumentation.Wrap` の内側）。lifespan 依存の収集に App に付けた ExtInputs を含める。api.md §9 に「拡張パッケージとの接点」の節を足す（橋は内部 API なので要点と `RequiresHTTP2` だけ）。P10-11 より先に着手するときは橋の基本部分もここで作る。
  - DoD: `core` の外部テストのテスト用プロトコルと ExtInputs で、振り分け（ミドルウェアより前・`Wrap` の内側・root_path の除去）、Build エラーの集約、`RequiresHTTP2`（uvicorn の `HTTP2Requirer` で h2c が有効になる）、`Owned` のフィールドを束縛しないこと、DI（Override の世代、キャッシュ、lifespan、`max_concurrency`、cleanup の 2 段の順と置き換え）、接続情報の無い context（専用ポート）を確かめる。プロトコルの無い App の hello の allocs/op が変わらない。
- **P11-12** schema の補助 API（gRPC 向け） — deps: P11-01 — agent: `impl`
  - 内容: Opt と UnionN の reflect 経由の読み書き（状態の取得、値の設定）、`(*Type).CheckValue`（制約タグ・Literal・Enum の所属。再帰も `Validate` も無し）、`(*Type).CallHook`（その型の `Validate` だけ）、変換済みの既定値の取得。どれも `ValidateValue` と同じく「不安定な API」と godoc に書く。
  - DoD: 既存の `Decoder` と同じ入力で、エラーの type・msg・ctx が一致する（REST の golden の一部を Go の値から再検査する）。

**直すタスク**

| タスク | 修正 |
|---|---|
| P11-02 | 内容を「自前トランスポート（§9.9。grpc-go の `ServeHTTP` は使わない）、`grpcx.Of`、`grpc.ServiceRegistrar` による標準モード、`ExtProtocol` による振り分け、`NativeServer`（§9.10）、`grpcxtest`、deadline（§9.8.5）、`examples/grpc-standard`・`grpc-dedicated-port`」に。deps に **P11-11** を足す（`Of` が `UseProtocol` を使う）。DoD に「grpc-go の interop のケース（`interop/test_utils.go` の `DoEmptyUnaryCall`・`DoLargeUnaryCall`・`DoClientStreaming`・`DoServerStreaming`・`DoPingPong`・`DoEmptyStream`・`DoTimeoutOnSleepingServer`・`DoCancelAfterBegin`・`DoCancelAfterFirstResponse`・`DoCustomMetadata`・`DoStatusCodeAndMessage`・`DoSpecialStatusMessage`・`DoUnimplementedMethod`・`DoUnimplementedService`）を両方のトランスポートで通す」を足す。`google.golang.org/grpc/interop` は `golang.org/x/oauth2` などを引くので import せず、`interop/grpc_testing` の生成コードを使って挙動を移植する |
| P11-03 | 内容に §9.5 の全部（タグの文法、presence、oneof の宣言順、命名、パッケージごとのファイル、`json_name`、`.proto` の印字）を明記。`examples/grpc-code-first` の `.proto` golden は P11-05 |
| P11-04 | deps に **P11-12** を足す。内容に §9.6（ワイヤの失敗と検証エラーの分類、検証の走査の順、応答の検証）を明記 |
| P11-05 | deps に **P11-02** を足す（結合テストにトランスポートが要る）。内容をシグネチャ（§9.3.3）と §9.7 の順に。`examples/grpc-code-first` |
| P11-06 | deps に **P11-11** を足す。「deadline を ctx に反映」は P11-02 へ移す。内容: `metadata` タグ、header / cookie / 注入型の規則（§9.4。`ExtSpec.Check`）、橋による DI、`ErrorHandler`、写像（§9.8）、`BadRequest`、利用者の interceptor。`examples/grpc-errors` |
| P11-07 | deps に **P11-02** を足す（grpcurl は配信が要る）。内容: §9.11。`examples/grpc-reflection` |
| P11-08 | 内容を §9.12 に: telemetry の `Wrap` を gRPC（Content-Type）で rpc の規約に切り替える（grpc を import しない。`Grpc-Status` をトレーラから読む）、grpcx から `RequestObserver` の operation span・`ValidationFailed`・`Exception` を報告、`Logger` オプション。DoD: in-memory exporter で span 名・属性・code、operation span、メトリクスを確かめる（同一ポート）。deps は P11-06・P12-01 のまま |
| P11-10 | agent を `impl` に、deps を P11-05・P11-06 に。内容を「gRPC-Web（§9.16）の実装。Connect は見送り」に。DoD: gRPC-Web のクライアント（テスト内の自前の実装、または `@connectrpc/connect-web` の gRPC-Web トランスポートを使う開発専用のスクリプト）で unary・server-stream・エラー・CORS |

**followup（M6 の後）**: `grpcx.ServeNative`（専用ポートだけのデプロイの lifespan とシグナル）、health と uvicorn の lame duck の連携、`SourceCodeInfo`（reflection でコメント）、`unsafe` の offset によるコーデックの高速化（P13-02）、JSON コーデック（`application/grpc+json` と Connect）、`APIRouter` に属するサービス（ルータのプロバイダ）。

### 9.16 gRPC-Web / Connect（P11-10）

結論: gRPC-Web は実装した（同一ポートだけ。既定で有効）。Connect は見送った。下の表は設計時の評価で、実装結果は表の後の箇条書きに書く。

| | gRPC-Web | Connect |
|---|---|---|
| ワイヤ | gRPC と同じフレーム。トレーラは本文の最後のフレーム（フラグ 0x80、中身は HTTP/1 形式のヘッダブロック）。`-text` は本文を base64 | unary は封筒なしの素の本文（`application/proto` / `application/json`）、エラーは JSON 本文と HTTP ステータス、`GET` も可。ストリームは `application/connect+proto` / `application/connect+json` の封筒と JSON の終端メッセージ |
| HTTP | HTTP/1.1 と HTTP/2 | HTTP/1.1 と HTTP/2 |
| メソッドの種類 | unary と server-stream（ブラウザは client-stream と bidi を送れない） | unary と server-stream（HTTP/1.1）、全種類（HTTP/2） |
| 実装の費用（自前トランスポートの上） | 小さい: Content-Type の判定、トレーラのフレーム化、`-text` の base64、HTTP/1.1 の許可、CORS | 大きい: JSON の符号化に proto3 JSON 写像（lowerCamel の名前、int64 の文字列化、enum の名前、Timestamp の RFC 3339、bytes の base64 など）をコードファーストの型に実装する必要がある。バイナリだけなら小さいが、JSON が無い Connect の価値は低い |
| 既存の手段との重なり | ブラウザから gRPC のサービスを呼ぶ唯一の標準 | ブラウザ・curl から JSON で呼ぶ用途は REST が既に満たす |

**決定（P11-10 で実装）**: gRPC-Web を実装する（バイナリとテキスト、unary と server-stream。同一ポートだけ）。Connect は見送る（JSON 写像の後で再評価）。Connect の見送りの理由は、表の「実装の費用」と「既存の手段との重なり」の行である。

- **振り分けと有効化**: `grpcx.GRPCWeb(on bool)`（既定 true）で切る。content type と振り分けは §9.9.1。同一ポートの gRPC は既にミドルウェアより前で捌くので、ブラウザの POST のために切らない（RPC-6）。
- **応答の形**: HTTP ステータスは常に 200。状態は常に本文末尾のトレーラフレーム（フラグ `0x80`、`name: value` の行。`grpc-status`、`grpc-message`（パーセントエンコード）、`grpc-status-details-bin`、末尾メタデータ（キーはソート））。メッセージを 1 つも送らなくても同じで、Trailers-Only のヘッダ形式は使わない。応答の `Content-Type` は要求のもの。telemetry が状態を読めるよう、`Grpc-Status` を HTTP トレーラ（`http.TrailerPrefix`）にも写す（ブラウザは無視する）。
- **テキスト版（`-text`）**: 応答は、flush ごとに保留分をパディング付きで書き切る base64 の断片の連結（最後のトレーラの断片もパディング付き）。クライアントは全体を 1 回の `atob` ではなく断片ごとに復号する。リクエストの base64 は、パディング付きの断片の連結と CR / LF を受け付け、復号できた分を先に返す。不正または途中で切れた base64 は `Internal`。
- **HTTP/1.1 と HTTP/2（h2c）**: 両方で配信する。HTTP/1.1 では client-stream と bidi のメソッドは `Unimplemented`（HTTP/2 では拒否しない。gRPC-Web のブラウザのクライアントはクライアントストリームを送れないので、実質は 1 メッセージのリクエストだけ。HTTP/2 での動作は専用のテストを持たない）。HTTP/1.1 では全二重を使わない。応答を書き始めると net/http が未読の本文を捨てるため。
- **読み取り期限（HTTP/1.1）**: `grpc-timeout`（とリクエストの ctx の期限の早いほう）を接続の読み取り期限にも設定し、本文を途中で止めるクライアントを `DeadlineExceeded` で切る。期限は `http.Server.ReadTimeout` を超えて延ばさない（`ReadTimeout` で頭打ち。`internal/transport/call.go` の `Accept`）。
- **メタデータの除外（全トランスポート共通）**: 入力のメタデータから hop-by-hop ヘッダ（`Connection` に列挙されたものを含む）を落とす。出力のメタデータからは hop-by-hop と `content-length` を落とす。プレーンな gRPC の応答でも、これらの名前は無視される。
- **ミドルウェア**: gRPC-Web も gRPC と同じく App のミドルウェアより前で答える（認証を含む。§9.2.2）。`grpcx.WebMiddleware(mws ...fastapi.Middleware)`（`ServerOption`）は gRPC-Web のリクエストにだけ掛かり、先頭が最も外側になる。nil は panic。その中の panic は grpcx では回復しない。
- **CORS**: 本番の POST は App のミドルウェアを通らないので、`WebMiddleware` に `middleware.CORS(...)` を渡す。preflight（OPTIONS、Content-Type なし）は REST 側に流れるので、App の CORS が答える。そのため App と `WebMiddleware` の両方に CORS を設定する。設定例は `grpcx/options.go` の `WebMiddleware` の godoc にある（許可ヘッダ `content-type`・`x-grpc-web`・`x-user-agent`・`grpc-timeout`、公開ヘッダ `grpc-status`・`grpc-message`・`grpc-status-details-bin`）。
- **検証**: テスト内の gRPC-Web クライアント（4 つの content type × HTTP/1.1・h2c）で、unary・server-stream、エラー（NotFound・Unimplemented・DeadlineExceeded・panic・メッセージ上限）、メタデータ、コードファーストの検証エラー、CORS、gRPC と REST の同居、`GRPCWeb(false)`、`SamePort(false)`、`WebMiddleware` の範囲、server-stream の flush を確かめる。base64 の読み取りには `FuzzBase64Reader` を置く。

### 9.17 互換性・grpc-go との差（`docs/compat.md` への記録案）

| 項目 | grpcx | 参照 |
|---|---|---|
| 未対応の content-subtype（`application/grpc+json` など） | `Unimplemented`（`grpc: unsupported content-subtype "json" (only proto is served)`。同一ポートでは `proto` だけ） | grpc-go は登録済みの codec が無いサブタイプを proto に fallback する（専用ポートでは grpc-go の挙動のまま） |
| ハンドラの panic | `Internal` にして報告（プロセスは落ちない） | grpc-go は回収しない |
| その他のエラー | `Unknown` + `err.Error()`（REST の 500 と違い詳細を送る） | grpc-go と同じ |
| デコードの失敗 | `Internal`（`grpc: failed to unmarshal the received message: …`） | grpc-go と同じ（connect-go は `InvalidArgument`） |
| `grpc.SetSendCompressor` / `ClientSupportedCompressors` | 同一ポートでは動かない | grpc-go の内部型が要る |
| `grpc.StatsHandler`・keepalive の強制・channelz | 同一ポートでは使えない（専用ポートでは使える） | grpc-go のトランスポートの機能 |
| `peer.Addr` | TCP の相手（proxy headers を反映しない） | grpc-go の `ServeHTTP` と同じ |
| サービス名の重複 | Build エラー | grpc-go は `log.Fatalf` |
| proto3 の欠落 | REST の「必須」（`missing`）は presence のあるフィールドにだけ効く（§9.5.3） | REST との差 |
| `Opt[T]` の null | 表せない（未設定と同じ） | REST との差 |
| `any` の数 | 受信は常に `float64` | REST との差 |
| App の `MaxBodySize`・ミドルウェア（**認証・CORS・TrustedHost を含む**） | gRPC には効かない。**グローバル認証のある App に `Of` で登録したサービスは認証なしで公開される**（§9.2.2 の警告。godoc にも書く） | REST との差（§9.2.2） |
| 4 GiB 以上のメッセージ | 送信は `MaxSendMsgSize` に関わらず `ResourceExhausted`（フレームの長さは 32 ビット） | grpc-go も `ResourceExhausted`（`grpc: message too large (N bytes)`。rpc_util.go の `encode`） |
| App / ルータの `Dependencies(...)` | gRPC に継承しない | REST との差 |

### 9.18 リスク（`docs/plan/risks.md` への追記案）

| ID 案 | リスク | 影響 | 対策 |
|---|---|---|---|
| R-xx | grpc-go の `go` 指示が本プロジェクトの最低版を追い越す（v1.85 以降は `go 1.26`）。telemetry の otel（OTLP エクスポータ）を更新して、その go.mod が新しい grpc-go を要求したときも同じことが起きる | セキュリティ修正を取り込めない期間ができる。otel の更新で go.mod の `go` が勝手に上がる | grpc は 1.84 系のパッチ版に留め、otel の更新時は `go mod tidy` 後の `go` 指示と grpc の版を確認する（`make verify` に検査を足すのが安全）。本プロジェクトが `go 1.26` に上がる時点で更新する。利用者は自分の go.mod で新しい grpc-go を選べる（MVS） |
| R-yy | grpcx が使う grpc-go の API の一部が EXPERIMENTAL（`NewContextWithServerTransportStream`、`ServerTransportStream`、`ForceServerCodecV2`、`reflection.NewServerV1`、`mem`） | grpc-go の更新でコンパイルできなくなる | 版を固定し、更新は専用のタスクで interop のテストと一緒に行う |
| R-zz | net/http の HTTP/2 は grpc-go のネイティブより遅い（unary で約 1.3〜2.4 倍） | 同一ポートの gRPC の性能目標 | 専用ポート（`NativeServer`）を用意し、P13-01 で計測して `docs/benchmarks.md` に記録する。R-03 は「自前トランスポートで `ServeHTTP` より速く、専用ポートで grpc-go と同等」に更新する |

### 9.19 決定ログへの追記案と要確認事項

#### 9.19.1 決定ログ（`docs/plan/decisions.md`）への追記案

| ID | 内容 | 理由 |
|---|---|---|
| D-008（更新） | gRPC は grpc-go v1.84.1 と protobuf-go v1.36.12 を使い、同一ポートは net/http の上の自前トランスポート（grpc-go の `ServeHTTP` は使わない）、専用ポートは grpc-go のネイティブ（`NativeServer`）で配信する。標準モードは `*grpcx.Server` が `grpc.ServiceRegistrar` を実装し、コードファーストは Go の型と `pb:"N"` から proto3 の記述子を動的に作り、protowire の自前コーデックで読み書きする。詳細は `docs/design/grpc.md` §9 | スパイクで、自前は `ServeHTTP` より速く本物の `*http.Request` で DI を再利用でき、ネイティブはさらに速いことを確認した（§9.1.2）。確定（暫定を外す） |
| D-xxx | grpcx の DI は GraphQL と同じ core の橋（`core/export_ext.go`、D-094・graphql.md §8.5.2）を使い、gRPC 向けに (A) ミドルウェアより前の振り分け（`ExtProtocol`。`Instrumentation.Wrap` の内側）、(B) App に付ける ExtInputs、(C) `ExtSpec.Owned`、(D) cleanup の 2 段（`EndFunction` / `End`）、(E) ルートの外のセッションを足す。公開 API に足すのは `(*App).RequiresHTTP2` だけ（RPC-1 の承認後。graphql.md の G-4 が前提） | トランスポートごとに別の機構を持たない。`uvicorn.Main(app)` だけで同一ポートの gRPC が動く |
| D-xxx | HTTP ステータス → gRPC code は google.rpc.Code の写像の逆（表 9.8.2）。検証エラーは `InvalidArgument` + `google.rpc.BadRequest`（`reason` は type の UPPER_SNAKE）。その他のエラーは `Unknown` + `err.Error()`（RPC-5 の承認後） | gRPC の `http-grpc-status-mapping` はプロキシ用でアプリの例外に合わない。grpc-go・connect-go の慣習 |
| D-xxx | grpcx の依存に `google.golang.org/genproto/googleapis/rpc` を足す（depguard、CLAUDE.md §12 の表）（RPC-3 の承認後） | `errdetails`。grpc-go が既に要求するモジュールで、増えない |
| D-xxx | P11-10 の評価: gRPC-Web を実装し、Connect は見送る | §9.16 |

#### 9.19.2 要確認事項（ユーザーの確認が要る）

ID は graphql.md §8 の G-1〜G-5 と区別するため `RPC-` にした。

| ID | 事項 | 推奨 | 影響する節 |
|---|---|---|---|
| RPC-1 | DI の共有方式: GraphQL と同じ core の `//fastapi:internal` の橋を使い、gRPC 向けの (A)〜(E) を足す。公開 API に足すのは `(*App).RequiresHTTP2() bool`（uvicorn の `HTTP2Requirer`）だけ。graphql.md の G-4（`core/export*.go` に限り `//fastapi:internal` を許す）が前提で、G-4 が却下されたら GraphQL と一緒に代替（公開の拡張点）を決め直す | この形 | §9.2.3、P11-11 |
| RPC-2 | grpcx の公開 API の形: `grpcx.Of(app, opts...)` が `grpc.ServiceRegistrar` を返し、標準モードは `pb.RegisterXServer(grpcx.Of(app), impl)`（CLAUDE.md §9 の `grpcx.Register(app, pb.RegisterXServer, impl)` は型推論できないので採らない）。コードファーストは `NewService` / `Unary` / `ServerStream`（`iter.Seq2`）/ `ClientStream`（`iter.Seq2` で受信）/ `BidiStream`（`*Stream[Req, Res]`）と `(*Server).Mount`。専用ポートは `(*Server).NativeServer` | この形 | §9.3、§9.10 |
| RPC-3 | 依存: grpc-go を v1.84.1 に固定する（v1.85 以降は `go 1.26` 必須。今は telemetry 経由で v1.83.1 が間接依存）、`genproto/googleapis/rpc` を許可する、grpcx をルートと同じモジュールに置く | この形 | §9.1.1 |
| RPC-4 | gRPC での注入型の規則（api.md §1.5 の暫定「HTTP 固有の注入型は Build エラー」を改め、GraphQL の G-1 と同じく `HTTPConnection`・`SecurityScopes` を許し、`*Request`・`*Response`・`*WebSocket`・`*BackgroundTasks` を禁じる）。App / ルータの `Dependencies(...)` は継承しない | この形 | §9.4、§9.13 |
| RPC-5 | 未処理のエラーは `Unknown` + `err.Error()`（grpc-go と同じく詳細を送る。REST の 500 は詳細を隠す） | grpc-go に合わせる（隠すのは `ErrorHandler[error]`） | §9.8.1 |
| RPC-6 | gRPC-Web の既定（`GRPCWeb(on bool)`）を true にする。同じポートの gRPC は既にミドルウェアより前で捌くので、ブラウザの POST のために切らない（`GRPCWeb(false)` で切れる）。P11-10 で実装済み | 既定 true のまま（実装済み） | §9.16、§9.2.1 |

---

## 付録 A. 初期設計（元 CLAUDE.md §9 の逐語。PH-09 で移動したもの）

> 本付録は履歴として残す。§9.0〜§9.19 と食い違う箇所は本文が正である（特に `grpcx.Register(app, …)` と `grpcx.Mount(app, svc)` は §9.3 で置き換えた）。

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

## 付録 B. スパイクの要点（P11-01）

コードはセッションの scratchpad にあり、リポジトリには入れていない。再現に要る要点だけを残す。

- **自前トランスポートの骨格**: `grpc.ServiceRegistrar` を実装する型が `RegisterService` で `MethodDesc` / `StreamDesc` を `"/"+ServiceName+"/"+MethodName` の map に入れ、`ServeHTTP` で 5 バイトのフレーム頭を読み、unary は `md.Handler(srv, ctx, dec, nil)`（`dec` は `proto.Unmarshal`）、ストリームは `sd.Handler(srv, stream)` を呼ぶ。応答は `Content-Type: application/grpc` と `Trailer: Grpc-Status, Grpc-Message` を宣言して書き、最後に `Grpc-Status` を入れる。ctx には `metadata.NewIncomingContext` と `grpc.NewContextWithServerTransportStream`。`grpc.ServerStream` は `SetTrailer(metadata.MD)`（戻り値なし）、`grpc.ServerTransportStream` は `SetTrailer(metadata.MD) error` なので、2 つの型に分ける。
- **ベンチマーク**（`BenchmarkUnary`、`b.RunParallel`、接続 1 本と 8 本、grpc-go の `interop/grpc_testing.TestService.UnaryCall`、応答 32 バイト）: §9.1.2 の数値。`BenchmarkBidiPingPong`（1 本のストリームで往復）はネイティブ 75 µs、`ServeHTTP` 70 µs、自前 65 µs。
- **記述子**: `FileDescriptorProto` に `Proto3Optional: true` と合成 oneof `_tax` を足すとき、本物の oneof `pet` を先に宣言する。`protodesc.NewFile(fd, protoregistry.GlobalFiles)` は `timestamppb` を import していれば `google/protobuf/timestamp.proto` を解決できる。
- **ネイティブ + 動的サービス**: `grpc.NewServer(grpc.ForceServerCodecV2(codec))` の `codec` は、`*raw`（受信: `data.Materialize()` を保持）と `*out`（送信: エンコード済みのバイト列）を自分で扱い、他を `encoding.GetCodecV2("proto")` に委ねる。`ServiceDesc{HandlerType: (*any)(nil), Metadata: "<file>"}` で登録できる。
- **型推論**: `func Register[S any](app *App, register func(grpc.ServiceRegistrar, S), impl S)` に `testpb.RegisterTestServiceServer` と `&greeter{}` を渡すと `does not match inferred type` でコンパイルできない。`testpb.RegisterTestServiceServer(Of(app), &greeter{})` は通る。
