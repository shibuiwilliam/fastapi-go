# 公開 API の総点検と v0.1.0 に向けた安定化（P13-07）

- 対象: ルート `fastapi`（`tools/facadegen/api.txt` と `surface.txt`、定義元の `core`・`core/datastructures`・`core/responses`・`core/exceptions`・`core/di`）、公開サブパッケージ `schema`・`openapi`・`security`・`middleware`・`staticfiles`・`templating`・`fastapitest`・`settings`・`uvicorn`・`telemetry`・`graphql`・`grpcx`（`grpcx/grpcxtest` を含む）、CLI `cmd/fastapi-go`、`cmd/fastapi-go-vet`。
- 状態: **案**。§8 の AR-1〜AR-3 はユーザーの確認待ち。本書はコードを変更しない。承認後、§6 のタスク（P13-10 以降の案）で実装し、`api.md`・`examples/`・決定ログを同時に直す（CLAUDE.md §14）。
- 正: 公開 API の正は [`api.md`](api.md)。本書は「v0.1.0 の前に直すもの」と「直さないもの」の判断と、その根拠の記録である。
- 方針: v0.1.0 は最初のタグなので、名前と型の変更は今がいちばん安い。ただし**今やるのは、公開した後では壊さずに直せない名前・型・削除だけ**に絞る。後から足せる機能（オプションの追加など）は足さない（§4.3）。

---

## 0. 要約

1. **全体の形は一貫している。** 封印したオプションの型、on/off を `bool` で取るオプション、FastAPI の名前、Go の頭字語、`func(ctx, In) (Out, error)` の形は、ルートから拡張パッケージまで揃っている。公開の関数・型・メソッドには godoc が漏れなくある（欠けているのは struct のフィールドの doc だけ。§3.9）。
2. **破壊的変更の候補は 12 件。** 必須が 3 件（A1〜A3）、推奨が 9 件（B1〜B9）。どれも影響は小さく、`examples/` に出るのは B6・B7 の 2 件だけである（§4）。
3. **方針に空白がある。** v0.x の間に何を約束するか（安定と実験の区別、`Deprecated:` の運用、保証しない範囲）がどこにも書かれていない。最初のタグより前に `api.md` に入れる必要がある（§5、AR-1）。
4. **GraphQL と gRPC の公開 API はまだ暫定である**（Q-15・Q-16。D-094・D-095）。v0.1.0 の前に確定するか、その 2 つのパッケージを「実験的」と表示する（AR-3）。
5. **リリースの妨げが 1 つある。** `cmd/fastapi-go-vet/go.mod` の `replace` があると `go install …/cmd/fastapi-go-vet@vX` が失敗する。cli.md はこのコマンドを案内している（§3.10、followup）。

---

## 1. 調べた範囲と方法

| 方法 | 内容 |
|---|---|
| 公開面の一覧 | `tools/facadegen/api.txt`（ルートの 285 識別子）、`surface.txt`（実装パッケージの公開識別子・フィールド・メソッド）、各パッケージの `go doc -short` / `go doc -all` |
| godoc の検査 | `go/doc` で公開識別子を全部たどり、doc の有無と、最初の文が識別子名で始まるかを調べた（スクラッチの小さなツール。リポジトリには置いていない） |
| 頭字語の検査 | 公開識別子に `Id`・`Url`・`Json`・`Http`・`Api`・`Uuid`・`Sse`・`Tls`・`Ssl` などが混ざっていないかを調べた |
| 内部への漏れ | 公開の宣言・フィールドの型に `internal/…` の型が出ていないかを `go doc -all` から調べた |
| FastAPI との対応 | `.ref/fastapi/fastapi/applications.py`・`routing.py` の `FastAPI.__init__`・`APIRouter.__init__`・`include_router`・`get`・`websocket`・`frontend` の引数を AST で取り出し、Go のオプションと突き合わせた（付録 B） |
| 影響の見積もり | 候補ごとに、ソース・テスト・`examples/`・`site/docs/`・`docs/` で使っているファイルの数を grep で数えた |

公開識別子の数（関数・型・メソッド・フィールド・定数・変数。2026-12-24 の作業ツリー）:

| パッケージ | func | type | method | field | const | var |
|---|---:|---:|---:|---:|---:|---:|
| `fastapi`（ルート。エイリアスとラッパ） | 159 | 102 | — | — | 18 | 6 |
| `core`（定義元） | 109 | 43 | 89 | 54 | 14 | 5 |
| `core/datastructures` | 18 | 15 | 78 | 23 | 0 | 0 |
| `core/responses` | 28 | 19 | 35 | 65 | 1 | 1 |
| `core/exceptions` | 6 | 10 | 14 | 17 | 0 | 0 |
| `core/di` | 10 | 10 | 1 | 12 | 3 | 0 |
| `schema` | 56 | 54 | 174 | 68 | 51 | 1 |
| `openapi` | 6 | 39 | 45 | 233 | 7 | 1 |
| `security` | 3 | 23 | 69 | 80 | 0 | 0 |
| `middleware` | 42 | 17 | 23 | 5 | 3 | 0 |
| `fastapitest` | 19 | 11 | 45 | 30 | 2 | 0 |
| `uvicorn` | 8 | 8 | 9 | 63 | 1 | 2 |
| `graphql` | 58 | 14 | 6 | 0 | 0 | 0 |
| `grpcx`（+ `grpcxtest` 2） | 23 | 9 | 13 | 2 | 0 | 0 |
| `telemetry` | 13 | 2 | 4 | 0 | 0 | 0 |
| `settings` | 12 | 2 | 8 | 0 | 0 | 0 |
| `templating` | 12 | 6 | 10 | 1 | 0 | 0 |
| `staticfiles` | 9 | 3 | 1 | 0 | 0 | 0 |

---

## 2. 命名と形の規則（v0.1.0 で確定する案）

既存の決定（C-1〜C-14、D-029、D-074、D-089 ほか）と現状のコードから規則を取り出した。§4 の候補は、この規則に合わないものである。承認されたら `api.md` に新しい節として入れる（§5.3）。

| ID | 規則 | 例と例外 |
|---|---|---|
| R-1 | **頭字語は Go の書き方。** FastAPI・Pydantic・uvicorn の名前も Go の大文字で書く | `OpenIDConnect`・`HTTPURL`・`SSEFields`。uvicorn のフラグに合わせた語の区切り（`SSLKeyfile`、`WSMaxSize`）はそのまま。違反は `openapi.OpenIdConnect` の 1 件だけ（A2） |
| R-2 | **FastAPI・Starlette の名前を優先し、Go の型・関数・メソッドと衝突するときだけ変える** | `WebSocketRoute`（型 `WebSocket` と衝突）、`CookieMap`（`(*http.Request).Cookies` と衝突）、`ApplyPatch`（ルート登録の `Patch` と衝突） |
| R-3 | **コンストラクタは `New` / `NewX`。** panic するのは起動時の配線の誤りだけで、error を返す版を並べる | `staticfiles.New` / `Open`、`settings.Must` / `Load`、`regexp.MustCompile` と同じ考え方（CLAUDE.md §3 の 7） |
| R-4 | **オプション関数は設定の名前そのもの。** `With` を付けるのは (a) 同じパッケージの型・関数と衝突するとき、(b) エコシステムの慣習があるとき、(c) 同じオプション型の仲間に揃えるときだけ | (a) `WithFrontendFallback`（型 `FrontendFallback`）、`schema.WithNamer`（型 `Namer`）、`graphql.WithErrorPresenter`（型 `ErrorPresenter`）、`fastapitest.WithLifespan`（型 `Lifespan`）。(b) `telemetry.WithTracerProvider` ほか（otelhttp と同じ）。(c) `WithFrontendCheckDir`（D-089）、`schema.WithRefTemplate` ほか、`templating.WithStatus` ほか。`WithWebSocketConfig` はオプションではなく `(*http.Request).WithContext` と同じ形の装飾 |
| R-5 | **on/off の設定は `bool` を取る**（C-6 をルート以外にも広げる）。引数なしは、オフにする理由の無いプリセットとモードだけ | `Deprecated(true)`・`GraphiQL(false)`・`staticfiles.HTML(true)`。引数なし: `SafeLimits()`、`schema.PythonFloats()`・`ForValidation()`、`StreamReaderKeepOpen()`、`middleware.HTTPSRedirect()`・`SessionNoMaxAge()`、`fastapitest.NoLifespan()`。違反は B1 |
| R-6 | **オプションの型。** 複数のレベルで受けるオプション群は封印インタフェースと名前付きの合成インタフェースで表す。1 つのレベルだけなら未公開の設定への関数型でよい。利用者が自分で書いてよいものだけ公開型への関数型にする | 封印: ルート、`core/di`、`graphql`、`grpcx`、`fastapitest`、`settings`。未公開の設定への関数型: `middleware`、`telemetry`、`StreamReaderOption`。開いた関数型: `CookieOption func(*http.Cookie)`、`templating.ResponseOption func(*TemplateResponse)`。無名の interface を返す関数は B9 |
| R-7 | **DI の宣言で、同じ概念がプロバイダと使用箇所の両方にあれば `Provide…` / `Dep…` を付ける。** 片方にしか無いものは付けない | `ProvideScope` / `DepScope`、`DepMaxConcurrency`。付けない: `UseCache`（使用箇所だけ）、`Concurrent`（プロバイダだけ）。違反は `MaxConcurrency`（B3） |
| R-8 | **型パラメータの順。** ハンドラの登録は関数シグネチャの順（`In, Out`）。DI は供給する型 `T` が先（部分的な型引数で `Provide[*sql.DB](app, openDB)` と書けるように） | 登録: `Get[In, Out]`、`graphql.Query[In, Out]`、`grpcx.Unary[In, Out]`。DI: `Override[T, In]`、`ProvideValue[T]`、`ProvideSecurity[T]`、`ClearOverride[T]`、`Dep[T]`。違反は `Provide[In, T]`・`ProvideWithCleanup[In, T]`（A3） |
| R-9 | **context。** I/O で待つ関数・メソッドは `ctx` を第 1 引数に取る。context からの取り出しは `XFromContext(ctx)`、`*http.Request` からは `XOf(r)`。FastAPI に関数名があればそれを使う | 例外: メソッド式に合わせた `graphql.Method` の `func(src *Src, ctx)`、`*Request` のメソッド（`r.Context()` を使う）、`io.Reader` / `io.Writer`、テストクライアント。取り出し: `graphql.InfoFromContext`、`middleware.SessionFromContext` / `SessionOf`、`telemetry.GetTelemetryData`（FastAPI の `get_telemetry_data`）。違反は B4・B5 |
| R-10 | **エラー。** エラー型は `…Error`、番兵は `Err…`、文言はパッケージの接頭辞（`fastapi:`・`uvicorn:`・`grpcx:`）で始める。ラップされても `errors.As` / `errors.Is` で取れる。検証エラーの型は `ValidationException`（`Errors() []schema.ErrorDetail`）を実装する | 例外は FastAPI・Starlette の例外名をそのまま使う型（`HTTPException`、`WebSocketException`、`WebSocketDisconnect`、インタフェースの `ValidationException`）。違反は `fastapitest.WebSocketDenial`（B6） |
| R-11 | **middleware のコンストラクタは Starlette のクラス名から `Middleware` を除いた名前。** 同じパッケージの型と衝突するときだけ残す | `CORS`、`GZip`、`TrustedHost`、`HTTPSRedirect`、`ProxyHeaders`。残す: `SessionMiddleware`（型 `Session`）、`AuthenticationMiddleware`（型 `Authentication`） |
| R-12 | **godoc。** 公開識別子はすべて doc を持ち、最初の文は識別子名で始め、対応する FastAPI・Starlette の名前（無ければ「FastAPI has no counterpart」）を書く。利用者に意味のない内部の ID（タスク `P1-05`、決定 `D-074`、`CLAUDE.md`）は書かない | リポジトリの `docs/design/…` を指すのはよい。違反は §3.9 |

---

## 3. 観点別の所見

### 3.1 命名の一貫性

- **頭字語**: 全パッケージの公開識別子で違反は `openapi.OpenIdConnect` だけ（A2）。同じ型のフィールドは `OpenIDConnectURL`、`security` の型は `OpenIDConnect[T]` で、パッケージの中でも外でも食い違っている。
- **`New…`**: 揃っている。`grpcx.Of(app)` は App に 1 つだけの Server を返す取得関数（2 回目以降は同じものを返す）なので、`New` でないのは正しい。
- **`With…`**: R-4 の 3 つの理由のどれかに当たる。名前を変えるものはない。D-089 の理由（「`WithWebSocketConfig` と `With*` の慣習に揃える」）は、`WithWebSocketConfig` がオプションでない点で正確ではないが、結論（型 `FrontendFallback` との衝突を避ける）は R-4 (a) で正しい。
- **ルートの名前空間**: FastAPI の引数名に由来する短い名前（`Name`・`Status`・`Title`・`Version`・`Debug`・`Scope`・`State`）は残す。FastAPI の引数名でなく、別の概念と読み違えやすいものは 2 つある。`Operation`（telemetry の操作の種類。`openapi.Operation`・`OperationID` と紛らわしい。B8）と `MaxConcurrency`（プロバイダだけのオプションなのに、汎用の上限に見える。B3）。
- **同じ概念に別の名前**: 部分更新が、ルートでは `ApplyPatch` / `ApplyPatchFrom`、`schema` では `Patch` / `PatchFrom` になっている（B2）。D-074 はルートの名前だけを決めた。
- **`Union2.GetN` と `schema.UnionHeld`**: 前者は 1 始まり、後者（不安定な補助 API）は 0 始まり。補助 API は不安定と明示するので（§3.7）、名前は変えない。godoc に「0 始まり」を書いてあることを確かめるだけでよい。

### 3.2 FastAPI との名前の対応

- `architecture.md` §6 の対応表と `api.md` §2.1 の表に載っている名前は、すべて今の公開 API にある。
- FastAPI 0.168.4 の `FastAPI()`・`APIRouter()`・`include_router()`・ルートのデコレータの引数と、Go のオプションの対応は付録 B。**足りないのは 3 つだけ**で、どれも後から足せる: `FastAPI(root_path=)`（C3）、`response_model_by_alias=`（C2）、`APIRouter(redirect_slashes=)`（include したルータでは効かない引数なので、足さなくてよい）。
- `fastapi.APIRoute` は FastAPI の `APIRoute` クラスではなく `@app.api_route(path, methods=...)` に当たる。godoc にそう書いてあれば十分で、名前は変えない（Go に `route_class=` は無い）。
- 文書の古い記述: `architecture.md` §7 の 2 は `fastapi.ParallelDependencies()`・`fastapi.Concurrent()` を引数なしで書いている（今は `bool` を取る）。`docs/compat.md` の「コンストラクタ引数」の行は `telemetry=` に当たるオプションが無いと書いている（今は `fastapi.Telemetry(inst)` がある）。どちらも §6 の P13-13 で直す。

### 3.3 オプションの設計

- **レベルごとの対応**: `Option`（App・Router・Include・Route）、`GroupOption`（Router・Include）、`DocOption`（App・Route）、`LifespanOption`（App・Router）の 4 つの合成で、FastAPI の引数がどのレベルにあるかをコンパイル時に検査できている。`StrictContentType` は FastAPI の include に無い引数を、FastAPI の内部の優先順位の位置で受ける拡張で、記述どおりである。`MaxBodySize`・`MaxFormFields`・`MaxFormFiles`・`MaxFormPartSize` は FastAPI と同じく 4 つのレベルすべてにある。
- **重複**: 廃止すべき重複は無い。`SafeLimits()` がルートと `graphql` の両方にあるのは、同じ考え方（公開サーバ向けの上限をまとめて設定）を同じ名前で表したもので、揃っていてよい。
- **`Mount`・`WebSocketRoute`・`Host` が `RouteOption` を受け、意味の無いものを登録時に panic する**（api.md §8.2）: 専用の型（`WebSocketRouteOption` など）にするとコンパイル時に検査できるが、`Dependencies`（`Option`）と `Name`（`RouteOption`）の戻り値の型を新しい合成に変えることになり、合成インタフェースが 1 段増える。FastAPI の `websocket()` の引数は `name` と `dependencies` の 2 つだけで誤用の余地が小さいので、今のままにする（D7）。
- **`LifespanOption`** は App と Router の合成だが、名前は中身（`Lifespan`）から付いている。App と Router の両方で受けるオプションが将来増えたら、そのときに構造の名前の合成を足す（戻り値の型を変えても、型名を書いている利用者だけが影響を受ける）。今は変えない（D13）。
- **引数なしの on/off**: R-5 に反するものが 3 つのパッケージにある（B1）。`fastapi.CookieSecure()` は設定値で切り替えることが多い代表例（本番だけ `Secure`）で、`CookieSecure(cfg.Secure)` と書けないのは不便である。`schema.ExcludeUnset()` は、ルートの `ResponseModelExcludeUnset(bool)` と同じ概念なのに形が違う。
- **3 種類のオプションの実装**（封印インタフェース、未公開の設定への関数型、公開型への関数型）は R-6 のとおり使い分けられている。`staticfiles.Option func(*Handler)`・`templating.Option func(*Templates)` は公開型への関数型だが、`Handler` と `Templates` に公開フィールドが無いので、利用者が書けるオプションは何もできない。後で未公開の設定への関数型に変えても、実質的に誰も壊れない（D6）。

### 3.4 エラー型

| 型・値 | 取り出し方 | 所見 |
|---|---|---|
| `*HTTPException{StatusCode, Detail, Headers}` | `errors.As` | `Headers map[string]string` は FastAPI の dict に合わせた C-7 の決定。レスポンスの `Headers http.Header` と型が違うが、リテラルの書き味（`map[string]string{"WWW-Authenticate": "Bearer"}`）と、キーの正規化の落とし穴（`http.Header` のリテラルに小文字のキーを書くと `Get` で見つからない）を考えると、変えない（D4）。複数の値はカンマで連結する |
| `ValidationException`（`Errors()`） | `errors.As(err, &ve)`（インタフェースの変数） | `RequestValidationError`・`WebSocketRequestValidationError`・`ResponseValidationError` と `schema.ValidationError` の 4 つが実装する。`settings.Load` も `*schema.ValidationError` を返すので、同じ扱いができる。よい |
| `*BuildError{Errs}` | `errors.As`、`Unwrap() []error` | 中のエラーの型は多くが内部（`grpcx/internal/protogen.TagError`、`internal/reflectx.FieldError`）。定義の誤りは文言を読むもので、型で分岐する必要は無い。中の型と文言は保証しない（§5.2） |
| `*DependencyScopeError` → `*FastAPIError` | `errors.As` | `Unwrap` が毎回 `FastAPIError` を作り、`Is` が文言で比べる人工的な階層。FastAPI のクラス階層の再現として残す（D9） |
| `*WebSocketDisconnect{Code, Reason}`、`ErrWebSocketDisconnected` / `ErrWebSocketUsage` / `ErrWebSocketMessageType` | `errors.As` / `errors.Is` | Starlette の名前。番兵は詳細を付けてラップして返すと godoc にある。よい |
| `ErrClientDisconnect`・`ErrStreamConsumed` | `errors.Is` | よい |
| `ErrMultipartNotImplemented` | — | **非推奨のまま最初のリリースに出る**。もう返さない値で、互換のために残す理由が無い（A1） |
| `*BackgroundError{Err, Panic, Stack}` | `errors.As` | よい |
| `uvicorn.ConfigError{Option, Msg}`・`ExitError{Code, Err}`・`ErrForcedExit`・`ErrGracefulTimeout` | `errors.As` / `errors.Is` | よい |
| `middleware.AuthenticationError`、`templating.TemplateNotFoundError`、`schema.CompileError`・`SerializationError`・`JSONParseError`・`CustomError`、`openapi.DecodeError`・`ErrTooDeep` | `errors.As` | よい |
| `fastapitest.WebSocketCloseError`・**`WebSocketDenial`** | `errors.As` | `WebSocketDenial` は `TryWebSocketConnect` が error として返す型なのに `…Error` で終わらない。Starlette の名前（`WebSocketDenialResponse`）でもない（B6） |
| `graphql.Error{Message, Extensions, Err}` | resolver が返す。実行器が `errors.As` で探す | 内部パッケージ `graphql/internal/exec` の型のエイリアス。godoc はエイリアスの doc にフィールドを書いてあり、使い勝手は足りている。エイリアスの向きを逆にするには `exec` から `graphql` を import することになり循環するので、そのままにする |
| gRPC の status | `grpcx.ErrorHandler[E]`、`grpcx.CodeFromHTTPStatus` | ルートの `ExceptionHandler[E]` と名前が違うが、戻り値の意味が違う（`ErrorHandler` は error を返して表で写像し直す、nil は辞退）。同じ名前にすると同じ契約に見えるので、変えない（D8）。**`grpcx.ErrorHandler` の godoc が空行で切れていて、`go doc` には最後の 2 行しか出ない**（§3.9） |

### 3.5 `context` と `error` の規約

- ハンドラ・プロバイダ・例外ハンドラ・ミドルウェア・Cleanup・BackgroundTasks・Lifespan・`SecurityScheme.Authenticate`・`graphql` のリゾルバ・`grpcx` のハンドラ・Loader の fetch は、すべて `ctx` を第 1 引数に取り、`error` を返す。
- **違反は `(*WebSocket).Shutdown(code, reason) error` の 1 つ**（B5）。相手の close の応答を待つ（時間切れでエラーを返す）ので I/O で待つメソッドなのに `ctx` を取らない。同じ型の `Close(ctx, code, reason)` は取る。uvicorn は graceful shutdown の残り時間で打ち切りたいはずで、`ctx` を取る方が使い勝手もよい。
- `App.Build()`・`OpenAPI()`・`Export(spec, w)` は CPU だけ、または `io.Writer` への書き込みなので `ctx` は要らない。`uvicorn.Run(h, cfg)` はシグナルで止まるプロセス全体の入口で、ctx で止めたいときは `NewServer(...).Serve(ctx)` がある。よい。
- `templating.(*Templates).TemplateResponse(r, name, ctx map[string]any, ...)` の第 3 引数の名前が `ctx` だが、型は map である。`context.Context` の慣習と紛らわしい。引数名は互換性に関わらないので、godoc の修正として `data` などに変える（§3.9）。
- 取り出し関数の名前は R-9 のとおりで、違反は `fastapi.RequestObserverFrom(ctx)` の 1 つ（B4）。

### 3.6 ファサードと実装パッケージの線引き

- ルートは `core/…` の公開識別子のうち、`//fastapi:internal` の付いていないものだけを再公開している（facadegen の検査 3 が保証する）。`//fastapi:internal` は `core` に 11、`core/datastructures` に 7、`core/responses` に 5、`core/di` に 4 ある。どれも godoc の最初に「フレームワーク内部用で公開 API ではない」と書いてある。
- **`core.ExtSpec.Check func(e ExtEntry, g *depgraph.Graph) []error`** は、公開パッケージの公開フィールドの型に `internal/depgraph` の型が出ている唯一の箇所である。モジュールの外からはこの関数型を書けない（`depgraph` を import できない）ので、実質的にはモジュール内専用で、意図どおりに閉じている。`core` は互換性を保証しない（D-060）ので、v0.1.0 の後でも壊さずに直せる。橋の識別子をまとめて `internal/` に移す（core が登録する関数値で App の内部に触る）か、`Check` に不透明な core の型を渡すかは、v0.2 以降の整理にする（C5）。
- ルートに入っている「部品」の API（`FileETag`・`FileLastModified`・`IsNotModified`・`NewNotModifiedResponse`、`WithWebSocketConfig`・`WebSocketConfig.Track`、`Instrumentation`・`RequestObserver`・`ObserveRequest`・`IsObserved`・`TelemetryData`）: `staticfiles`・`uvicorn` 以外のサーバ・第三者の計装が使う正当な入口で、`staticfiles` などはルートしか import できない（depguard の `facade-only`）。残す。名前の問題は `Operation` と `RequestObserverFrom` だけ（B4・B8）。
- `App.Export`・`ExportKinds`・`RequiresHTTP2` は、`uvicorn` の構造的なインタフェース（`Exporter`・`HTTP2Requirer`）のために `*App` に公開したメソッドで、残す。

### 3.7 不安定 API の明示

- `schema` には、利用者向けの API（`Opt`、値型、`ErrorDetail`・`ValidationError`・`CustomError`、`Validator`・`Enum`・`JSONSchemaer`・`JSONSchemaExtender`・`Object`、`DumpOption` と `Dump…` / `Append…` / `JSONable`、`TypeAdapter`、`Encoder`、`JSONSchema`・`SchemaGenerator`）と、フレームワーク内部と拡張パッケージのためのエンジン API（`Compile`・`CompileWith`・`CompileField`、`Type` と `Field` のフィールドとメソッド、`Kind`、`Source`、`BytesMode`、`Hooks`、`Builder`・`Session`・`Stage`、`Decoder` のメソッド、`TypeName`、`Opt…`・`Union…` の反射の補助、`CheckValue`・`CallHook`・`ValidateValue`・`ValidateHook`・`SetFromString…`、`FieldDefault`・`DecodeUnionMembers`）が同じパッケージにある。
- 不安定の表示は識別子ごとにばらばらである。「This API is unstable.」が 15 か所、`schema/messages.go` には「unstable until the constraint messages of P1-05 are in」（P1-05 は完了済み。古い）がある。パッケージの doc には安定と不安定の区別が書いていない。さらに `Field.Meta`（`reflectx.Meta`）、`Field.JSON`、`Type.Config`、`Type.Constraints` は、`internal/reflectx` の型をエイリアスなしで公開フィールドに出している。
- **推奨**: v0.1.0 ではエンジン API を `internal/` に移さず、「Unstable」と明示して互換性の対象から外す（§5.2。AR-1）。移すと `schema` の大部分を書き換えることになり、リリースが遅れる。安定・不安定の区別は**最初のタグより前に書いておかないと、後から外すことが破壊的変更になる**ので、表示だけは今やる（P13-12）。エンジン API を `internal/` に移すのは v0.2 以降の任意の整理にする（C6）。
- `core/…` が互換性の対象外であることは D-060 と各 `doc.go` に書いてある。足りている。

### 3.8 拡張パッケージ（graphql・grpcx・telemetry・uvicorn）

- **graphql**: `MountOption` が 28 個と多いが、それぞれ Strawberry・graphql-ws・Apollo の設定に対応していて、重複は無い。WebSocket 専用のオプションのうち、`ConnectionInitTimeout`・`MaxOperationsPerConnection`・`OnConnect` は `WebSocket` の接頭辞が無く、`WebSocketMaxMessageSize`・`WebSocketWriteTimeout`・`WebSocketAllowedOrigins`・`WebSocketCheckOrigin`・`WebSocketTransport` には有る。前者は graphql-ws のプロトコルの概念（`connection_init`、`onConnect`）の名前で、接続は WebSocket にしか無いので接頭辞が要らない。後者は transport に依らない一般名（メッセージの大きさ、書き込みの時間切れ、Origin）に接頭辞を付けて区別している。この使い分けを godoc の Mount の説明に書くことにして、名前は変えない（D3）。
- **`graphql.TraceFields(bool)`**: telemetry の操作 span の切り替えは `telemetry.OperationSpans(bool)` である。リゾルバ単位の span を作る graphql 側の切り替えを `FieldSpans(bool)` にすると、2 つが対になって読める（B7）。
- **`graphql.Description` と `graphql.TypeName`** は無名の interface（`interface{ FieldOption; TypeOption; AbstractOption; SchemaOption }`）を返し、`go doc` の一覧に `interface{ ... }` と出る。ルートの `DocOption` のように名前を付ける（B9。実質的に壊れない変更）。
- **`graphql.Deprecated(reason string)`** は、ルートの `Deprecated(bool)`・`grpcx.Deprecated(bool)` と型が違うが、GraphQL の `@deprecated(reason:)` に理由があるためで、正しい。
- **grpcx**: `ServerOption` の名前は grpc-go に揃えている（`MaxRecvMsgSize(int)`・`MaxSendMsgSize(int)`・`UnaryInterceptors`）。`graphql.WebSocketMaxMessageSize(int64)` と型が違うが、grpc-go の `grpc.MaxRecvMsgSize(int)` に合わせたもので、正しい。`FileOption(name, value)` は .proto の `option go_package = ...` を足す ServiceOption で、名前だけ見ると「オプション型」と読めるが、proto の用語そのままなので残す。
- **grpcx の既定の写像**: どの規則にも当たらないエラーを `Unknown` + `err.Error()` でクライアントに返す（grpc-go と同じ。RPC-5）。REST の既定（`Internal Server Error` だけ）より情報を出す既定で、godoc に WARNING がある。既定の挙動の判断は Q-16 の範囲なので、本書では扱わない（AR-3 で確定する）。
- **telemetry**: `New(opts...) *Instrumentation` と、ルートのインタフェース `fastapi.Instrumentation` が同じ名前だが、前者は後者の実装なので読み違えは起きにくい。`With…Provider` は otel の慣習（R-4 (b)）。`GetTelemetryData` は FastAPI の関数名（R-9）。**`TelemetryData` は公開フィールドを core が書き、別の goroutine のログプロセッサが読みうる**（backlog の P12-01 の指摘）。後からメソッドに変えると壊れるので、型は今のまま、godoc に「リクエストを処理している goroutine で、同期的に読む」契約を書く（FastAPI の `get_telemetry_data` の「Read the data synchronously while FastAPI handles the request」と同じ。P13-12）。
- **uvicorn**: `Config` の 56 フィールドは、uvicorn のオプションに 1 対 1 で対応するもの（api.md §2.5、`uvicorn/config_test.go` の `optionRows`）と、Go 固有の追加（`Listener`・`SystemdActivation`・`TLSConfigFactory`・`ReadHeaderTimeout`・`LogWriter` ほか）で、否定形の bool（C-11）も揃っている。`uvicorn.Version = "0.54"` は「このパッケージが従う uvicorn の版」で、このモジュールの版ではないと godoc に書いてある。Python の `uvicorn.__version__` に当たる名前で、残す（D10）。

### 3.9 ドキュメントとの整合

- 公開の関数・型・メソッド・インタフェースのメソッドで doc の無いものは **0**。
- doc の最初の文が識別子名で始まらないものは **1**: `grpcx.ErrorHandler`。doc の本文と関数の間に空行があり、`go doc` に出るのは「Handlers are registered before the App is built; …」の 2 行だけになっている（`grpcx/errmap.go:116`）。
- doc の無い公開フィールド: `openapi` 199（OpenAPI のモデル。型の doc に出力のキーが書いてあるものが多い）、`security` 42、`core/responses` 26、`fastapitest` 19、`schema` 16、`core/datastructures` 13、`core/exceptions` 11、ほか 19。`HTTPException.StatusCode` / `Detail` / `Headers` のように、型の doc で説明しているものが多い。最低限、ルートが再公開する型（`HTTPException`、`WebSocketException`、`EndpointContext`、`BuildError`、`JSONResponse` などのレスポンス、`ServerSentEvent`、`Address`、`KeyValue`、`FormItem`、`URLReplace`）と `schema.ErrorDetail` は埋める（P13-12）。残りは v0.2 以降でよい（C10）。
- **`go doc -all` の出力に、利用者に意味のない内部の参照が残っている**: タスク ID（`P1-05` など）が `schema` 11・`core` 3・ほか 3、決定 ID（`D-0xx`）が `core` 8・`schema` 5・ほか 2、`CLAUDE.md` がルート 2・`core` 1・`core/di` 1。pkg.go.dev は最初に読まれる文書なので、v0.1.0 の前に消すか、公開の説明に置き換える（R-12。P13-12）。`docs/design/…` へのパス（約 45 か所）は、リポジトリで引けるので残してよい。
- 古い記述: `ParameterExamples` の godoc の「decision pending, api.md section 8.3」（D-074 で「タグは足さない」と決まった）、`schema/messages.go` の「unstable until … P1-05」、§3.2 の `architecture.md` §7 と `docs/compat.md`。
- エイリアスの doc: ルートの `NoMatchFoundError`・`PathParamError`、`schema.Object`・`Member`・`Source`・`BytesMode`、`graphql.Error`・`ErrorPresenter`・`ResolveInfo` は内部パッケージの型のエイリアスで、`go doc` にはフィールドとメソッドが出ない。`graphql.Error`・`ResolveInfo`・`NoMatchFoundError` はエイリアスの doc に中身を書いてある。`schema.Object` のメソッド（利用者が `JSONSchemaExtender` で使う）は書いていない（C9）。

### 3.10 CLI と vet

- `fastapi-go` のサブコマンド（`dev`・`run`・`openapi`・`proto`・`sdl`・`vet`・`new`・`version`）とフラグは fastapi-cli・uvicorn の名前に揃っている（`--host`・`--port`・`--reload / --no-reload`・`--root-path`・`--proxy-headers / --no-proxy-headers`・`--forwarded-allow-ips`・`--workers`）。Go 固有のもの（`--timeout DURATION`、`new --module / --version / --replace / --no-tidy`）も一貫している。環境変数は `FASTAPI_GO_*`（`FASTAPI_GO_DEBUG`・`FASTAPI_GO_EXPORT`）と、FastAPI・uvicorn から来た名前（`FASTAPI_OTEL_AUTO_CONFIGURE`、`UVICORN_*`）。変更は不要。
- **`cmd/fastapi-go-vet` は別モジュールで、`go.mod` に `replace github.com/shibuiwilliam/fastapi-go => ../..` と、ルートの `v0.0.0-00010101000000-000000000000` への require がある**（D-093）。`go install <パッケージ>@<版>` は、そのモジュールの `go.mod` に `replace` があると失敗する。cli.md §6、`fastapi-go vet` のメッセージ（`cmd/fastapi-go/vet.go`）、公開ページ `site/docs/en/cli/vet.md` は `go install github.com/shibuiwilliam/fastapi-go/cmd/fastapi-go-vet@<版>` を案内しているので、今のままではタグを打っても案内どおりに入らない。ルートを import しているのはテスト（`sync_test.go` ほか）だけである。リリースの手順（P13-08）に、(1) ルートに `v0.1.0` を打つ、(2) vet の `go.mod` から `replace` を消してルートの `v0.1.0` を require する、(3) `cmd/fastapi-go-vet/v0.1.0` を打つ、を入れ、開発中は `go.work`（gitignore して `make` が作る、または CI が `go work init`）で両方を使う（followup）。
- **モジュールの分割**: graphql・grpcx・telemetry を別モジュールにすると、REST だけの利用者の go.mod の要求グラフから otel・grpc・gqlparser が消える（MVS の下限も効かなくなる）。しかし graphql と grpcx は `core` の `//fastapi:internal` の橋と `internal/depgraph`・`internal/params`・`internal/reflectx`・`internal/srverr`・`internal/jsonx` を使い、両者の内部パッケージ（`graphql/internal/exec`、`grpcx/internal/wire`）は `schema` の不安定な補助 API（`OptStateOf`・`UnionHeld` ほか）を使う。telemetry は `internal/conninfo` を使う（`go list -f '{{.Imports}}'` で確認）。モジュールを分けると、これらがモジュールの間の契約になり、新しいルートと古い graphql の組み合わせを MVS が選んだときに壊れる。内部の橋を自由に変えられることの方が大事なので、**v0.x の間は単一モジュールを維持する**（D-092 の確認。D5）。

---

## 4. 破壊的変更の候補

### 4.1 一覧（重要度順）

影響の列は「使っているファイルの数」（ソース／テスト／`examples/`／`site/docs/`／`docs/`）。生成物（ルートのファサード、`surface.txt`）は `go generate ./...` で直る。

| ID | 現状 | 提案 | 影響 | リスク | 推奨 |
|---|---|---|---|---|---|
| **A1** | `fastapi.ErrMultipartNotImplemented`（`Deprecated:`。もう返さない） | 削除する | 2／0／0／0／2（`core/request.go`、生成物、`api.md` §2.1） | なし（返らない値を比べるコードは常に偽） | **今やる（必須）** |
| **A2** | `openapi.OpenIdConnect`（フィールドは `OpenIDConnectURL`） | `openapi.OpenIDConnect` に改名 | 6／2／0／0／5（`openapi/security.go`・`marshal.go`・`decode.go`、`security/oauth2.go`、`core/di.go` の doc、生成物、`api.md`） | `security.OpenIDConnect[T]` と型名が同じになるが、パッケージが違い、FastAPI でも `fastapi.security.OpenIdConnect` と `fastapi.openapi.models.OpenIdConnect` は同名 | **今やる（必須）** |
| **A3** | `Provide[In, T]`・`ProvideWithCleanup[In, T]`（`Override[T, In]` ほか DI の他の関数は `T` が先） | `Provide[T, In]`・`ProvideWithCleanup[T, In]` | 2／2／0／0／1（`core/di.go`、生成物、`core/provider_test.go` の明示的な型引数 2 行、`api.md` §5.1） | 推論で呼ぶコードは変わらない。明示的な型引数を書いたコードだけがコンパイルエラーになる（examples・site には無い） | **今やる（必須）** |
| **B1** | 引数なしの on/off: `CookieHTTPOnly()`・`CookieSecure()`・`CookiePartitioned()`（ルート）、`schema.ExcludeUnset()`・`ExcludeDefaults()`・`ExcludeNone()`、`settings.CaseSensitive()`・`IgnoreEmpty()`・`RedactInputs()` | すべて `(bool)` を取る（R-5） | Cookie: 2／1／0／1／2、schema: 2／13／0／0／0、settings: 1／3／0／1／0 | `schema.Exclude*` を `JSONableEncoder` に渡す利用者のコードが変わる（examples・site には無い） | 今やる（推奨） |
| **B2** | `schema.Patch` / `PatchFrom`（ルートは `ApplyPatch` / `ApplyPatchFrom`） | `schema.ApplyPatch` / `ApplyPatchFrom` に改名。godoc の「see core.ApplyPatch」も `fastapi.ApplyPatch` に | 5／0／0／0／1 | なし（examples はルートの名前を使っている） | 今やる（推奨） |
| **B3** | `fastapi.MaxConcurrency(n)`（ProvideOption）と `DepMaxConcurrency(n)`（DepOption） | `ProvideMaxConcurrency(n)` に改名（R-7。`ProvideScope` / `DepScope` と対になる） | 3／10／0／1／1 | なし | 今やる（推奨） |
| **B4** | `fastapi.RequestObserverFrom(ctx)` | `RequestObserverFromContext(ctx)`（R-9） | 6／2／0／0／3（`core/instrument.go`、`telemetry`） | なし（計装の実装者だけが使う） | 今やる（推奨） |
| **B5** | `(*WebSocket).Shutdown(code, reason) error`（待つのに ctx が無い） | `Shutdown(ctx, code, reason) error`。ctx が終わったら待つのをやめてエラー（R-9） | 3／3／0／0／0（`core/websocket.go`、`internal/wsconfig.Closer`、`uvicorn/websocket.go`。テストは core・graphql） | uvicorn は graceful shutdown の残り時間の ctx を渡せるようになる（挙動の改善）。待ちの上限の扱い（今の固定の時間切れと ctx のどちらが先か）を実装で決める | 今やる（推奨） |
| **B6** | `fastapitest.WebSocketDenial`（error 型） | `WebSocketDenialError` に改名（R-10） | 2／5／2／1／1 | examples 2 ファイルと site 1 ページが変わる | 今やる（推奨） |
| **B7** | `graphql.TraceFields(bool)` | `graphql.FieldSpans(bool)`（`telemetry.OperationSpans` と対） | 6／3／2／3／3 | examples 2・site 3 が変わる（候補の中でいちばん広い） | 今やる（推奨。外してもよい） |
| **B8** | ルートの `fastapi.Operation`（telemetry の操作の種類）と `OperationDependencies`・`OperationEndpoint`・`OperationSerialization`・`OperationBackgroundTask` | `TelemetryOperation` と `TelemetryOperationDependencies` ほかに改名。`RequestObserver.Operation(ctx, op TelemetryOperation, function string)` のメソッド名は変えない | 10／5／0／0／1（`core/instrument.go`、`telemetry`、`graphql`・`grpcx` の観測点） | 名前が長くなるが、書くのは計装の実装者だけ | 今やる（推奨。外してもよい） |
| **B9** | `graphql.Description` と `graphql.TypeName` が無名の interface を返す | 名前付きの合成 `graphql.DocOption`（Field・Type・Abstract・Schema）と `graphql.NameOption`（Type・Abstract）を返す | 1／0／0／0／1 | 型が同一のメソッド集合なので、関数値を特定の関数型の変数に入れたコードだけが壊れる（実質なし） | 今やる（ついで） |

### 4.2 各候補の補足

- **A1**: `api.md` §2.1 の「（非推奨。もう返さない）」も消す。`CHANGELOG` には v0.1.0 が最初のリリースなので書かない。
- **A2**: `openapi.SecurityScheme` の godoc（実装の一覧）、`openapi/decode.go`、`security.OpenIDConnect.OpenAPISecurityScheme` の戻り値（`security/oauth2.go`）、`security/oauth2_test.go`・`openapi/build_test.go` を直す。JSON の出力（`"type":"openIdConnect"`、`"openIdConnectUrl"`）は変わらない。
- **A3**: 書き換え後のシグネチャ:

  ```go
  func Provide[T, In any](r Registrar, fn func(ctx context.Context, in In) (T, error), opts ...ProvideOption)
  func ProvideWithCleanup[T, In any](r Registrar, fn func(ctx context.Context, in In) (T, Cleanup, error), opts ...ProvideOption)
  ```

  `api.md` §1.1 の「`Override[CurrentUser](app, fake)` は T を明示し In を推論する」と同じ書き方が `Provide` でもできる（`fastapi.Provide[*sql.DB](app, openDB)` は「この関数が `*sql.DB` を供給する」の宣言として読める）。
- **B1**: 新しいシグネチャ: `CookieHTTPOnly(on bool)`、`CookieSecure(on bool)`、`CookiePartitioned(on bool)`、`schema.ExcludeUnset(on bool)`、`schema.ExcludeDefaults(on bool)`、`schema.ExcludeNone(on bool)`、`settings.CaseSensitive(on bool)`、`settings.IgnoreEmpty(on bool)`、`settings.RedactInputs(on bool)`。false は「既定のまま」（同じオプションを 2 回渡したら後が勝つ）。
- **B3**: 構造体のタグ `max_concurrency=N`（使用箇所の宣言の上限）は変えない。`api.md` §5.1・§5.2.5 と `di` の godoc の相互参照（`DepMaxConcurrency` の「give the provider MaxConcurrency instead」）を直す。
- **B5**: 書き換え後: `func (ws *WebSocket) Shutdown(ctx context.Context, code int, reason string) error`。`internal/wsconfig.Closer` も同じ形にし、uvicorn の `wsRegistry.goodbye` は graceful shutdown の ctx を渡す。
- **B7・B8**: 2 つとも「名前の読み違え」を避けるための改名で、機能は変わらない。影響が他より広いので、AR-2 で外す選択肢を残す。
- **B9**: `DocOption` の名前はルートの `DocOption`（Summary・Description が App とルートで使える）と同じ考え方（「説明を付けられる所ならどこでも」）。

### 4.3 v0.2 以降に回すもの（後から足せる・壊さずに直せる）

| ID | 内容 | 理由 |
|---|---|---|
| C1 | ルートで `schema.UUID` を再公開する（`Date`・`Email`・`HTTPURL` などはすでにある） | 追加は壊さない |
| C2 | `ResponseModelByAlias(bool)`（FastAPI の `response_model_by_alias=`。compat.md に followup として記録済み） | 追加は壊さない |
| C3 | `RootPath(string)` AppOption（FastAPI の `FastAPI(root_path=)`） | 追加は壊さない |
| C4 | App から `schema.Namer` を差し替えるオプション（schema-naming.md の F5）。名前は R-4 に従い `SchemaNamer(n schema.Namer) AppOption`（仮称の `WithSchemaNamer` にしない） | 追加は壊さない。ユーザー確認が要る（F5） |
| C5 | `core` の橋の識別子（`Ext…`・`AddExporter`・`WithExtInputs`）を `internal/` に移す、または `ExtSpec.Check` の `*depgraph.Graph` を不透明な型にする | `core` は互換性の対象外（D-060） |
| C6 | `schema` のエンジン API を `internal/` に移す | v0.1.0 で「Unstable」と表示しておけば（§3.7）、後で外しても約束を破らない |
| C7 | WebSocket の Origin 拒否を表す公開の番兵（backlog の P14-11） | 追加は壊さない |
| C8 | `middleware.Session`・`User` を DI の依存として受け取れるようにする（backlog の P7-05/06） | 追加は壊さない |
| C9 | 内部の型のエイリアス（`schema.Object` ほか）の doc にフィールドとメソッドを書く | 文書だけ |
| C10 | 残りの公開フィールドの doc（`openapi` のモデルなど） | 文書だけ |

### 4.4 やらないもの

| ID | 内容 | 理由 |
|---|---|---|
| D1 | `With…` の付け方を統一する | R-4 の 3 つの理由で説明できる。D-089 の決定もある |
| D2 | `middleware.SessionMiddleware`・`AuthenticationMiddleware` の接尾辞 | R-11。型 `Session`・`Authentication` と衝突する |
| D3 | graphql の WebSocket 専用オプションの接頭辞 | §3.8。プロトコルの概念名と一般名の使い分け |
| D4 | `HTTPException.Headers` を `http.Header` にする | C-7。§3.4 |
| D5 | graphql・grpcx・telemetry を別モジュールにする | §3.10。内部の橋がモジュールの間の契約になる |
| D6 | オプションの実装を 1 種類に揃える | R-6 の使い分けで足りる。`staticfiles.Option` などは後で閉じても実質壊れない |
| D7 | `Mount`・`WebSocketRoute`・`Host` に専用のオプション型を作る | §3.3。合成インタフェースが 1 段増える割に、誤用の余地が小さい |
| D8 | `grpcx.ErrorHandler` を `ExceptionHandler` に改名する | §3.4。契約が違う |
| D9 | `FastAPIError` と `DependencyScopeError.Unwrap` / `Is` を消す | FastAPI のクラス階層の再現。害が無い |
| D10 | `uvicorn.Version` を改名する | `uvicorn.__version__` に当たる。godoc で意味を書いてある |
| D11 | レスポンスのコンストラクタの引数を揃える（`NewJSONResponse(status, content)` と `NewStreamingResponse(content, mediaType)`） | 「よく変える値は引数、それ以外はフィールド」で一貫している |
| D12 | `staticfiles.New` を panic しないようにする | R-3。起動時の配線の誤りで、`Open` がある |
| D13 | `LifespanOption` を構造の名前にする | §3.3 |
| D14 | 引数なしのプリセット・モード（`SafeLimits()`、`PythonFloats()`、`ForValidation()`、`StreamReaderKeepOpen()`、`HTTPSRedirect()`、`SessionNoMaxAge()`、`NoLifespan()`、`WithLifespan()`） | R-5 の例外 |
| D15 | ルート登録の型パラメータを `T` 先にする | R-8。登録は関数シグネチャの順 |
| D16 | `fastapitest.WebSocketSession.SendJSONBinary` をサーバ側と同じ `mode` 引数にする | テストの書き味。Starlette の TestClient でも `send_json(mode=)` の頻度は低い |
| D17 | `telemetry.With…Provider` の `With` を外す | otel の慣習 |

---

## 5. 互換性方針の案（`api.md` に新しい節として入れる）

### 5.1 版の付け方

- モジュールは `github.com/shibuiwilliam/fastapi-go`（単一。graphql・grpcx・telemetry を含む）と、別モジュールの `github.com/shibuiwilliam/fastapi-go/cmd/fastapi-go-vet`（タグは `cmd/fastapi-go-vet/vX.Y.Z`）の 2 つ。両者の版は揃えて上げる。
- セマンティックバージョニングに従う。**v0.x の間は、minor（v0.2.0）で互換性を壊すことがある。patch（v0.1.1）では壊さない。**
- 互換性を壊す変更は、`CHANGELOG.md` の「Breaking changes」に、移行の書き方（古いコード → 新しいコード）と一緒に書く。
- FastAPI に合わせるための挙動の変更（記録してあった非互換を直すもの）は、観測できる結果（ステータス・JSON・ヘッダ・OpenAPI）が変わるので minor で出し、「Behavior changes」に書く。セキュリティの修正は patch で出してよい。
- 追従する FastAPI・Starlette・uvicorn・pydantic の版を上げることは minor。対応する版は `CLAUDE.md` §2 の表と各パッケージの godoc（`uvicorn.Version` など）に書く。
- Go の最小版（`go.mod` の `go` ディレクティブ。最新 2 リリースを支える）を上げるのは minor。依存（grpc・otel・gqlparser）を上げるのは minor か patch。

### 5.2 何を保証するか

**安定トラック**（minor で壊すときは、§5.4 の手順で 1 minor の間、古い名前を残す）:

- ルート `fastapi` の公開識別子（名前、シグネチャ、godoc に書いた挙動）。
- 公開サブパッケージ `openapi`・`security`・`middleware`・`staticfiles`・`templating`・`fastapitest`・`settings`・`uvicorn`、`schema` のうち「Unstable」と書いていない識別子。
- 入力 struct のタグの構文と意味（`api.md` §4）。
- CLI `fastapi-go` のサブコマンド・フラグ・終了コード・環境変数（`FASTAPI_GO_*`）と、`uvicorn.Main` が解釈するフラグ・`UVICORN_*`。

**実験トラック**（minor で予告なしに壊すことがある。`CHANGELOG` には書く）:

- `graphql`・`grpcx`（`grpcxtest` を含む）・`telemetry`。Q-15・Q-16 を確定したら安定トラックに移す（AR-3）。
- `schema` の「Unstable」と書いた識別子（§3.7 のエンジン API）。

**保証しないもの**:

- `core/…`（D-060）、`internal/…`、`//fastapi:internal` の付いた識別子。
- `fastapi-go-vet` の診断の文言（フラグは安定トラック）。
- エラーの文言。ただし FastAPI・pydantic・uvicorn の文言を再現しているもの（422 の `type`・`msg`、`HTTPException` の detail、uvicorn の `ConfigError` の click の文言、ログの形式のうち uvicorn と同じもの）は、追従している版の文言が正であり、版を上げたときに変わりうる。
- `BuildError` の中のエラーの型と文言、debug ページの内容、性能、goroutine の数とスケジュール。
- OpenAPI の出力のうち FastAPI と比べられない部分（Go の拡張が足すものの並び）。

### 5.3 `Deprecated:` の運用

- 安定トラックの識別子を改名・削除するときは、古い識別子を残して godoc の最後の段落に `// Deprecated: Use X instead.`（Go の慣習。staticcheck SA1019 と gopls が知らせる）を書き、**次の minor で消す**（v1 以降は次の major まで残す）。ルートの古い名前は facadegen の一覧に残し、定義元に `Deprecated:` を書く。
- 実験トラック・保証しないものには使わない（`//fastapi:internal` に `Deprecated:` を使わないのは layout.md §4.2 の C のとおり）。
- v0.1.0 の時点では `Deprecated:` の付いた識別子を 1 つも残さない（A1）。

### 5.4 v1.0 の条件（目安）

Q-15・Q-16 の確定と graphql・grpcx の安定トラックへの移行、互換マトリクスの完成（P13-04）、ルートの公開 API に破壊的変更の無い minor を 2 回続けて出すこと。

### 5.5 `api.md` に足す規則の節

§2 の R-1〜R-12 を「公開 API の命名と形の規則」として入れる。新しい公開 API を足すタスクとレビューは、この節を見る。

---

## 6. 実装タスクの分割案（P13-10 以降）

P13-07 の DoD（決定ログへの記録）は、本書の承認と §7 の転記で満たす。実装は次のタスクで行う。P13-10 と P13-11 は触るファイルが重ならないように分け、同じウェーブで並列に流せるようにした（`api.md` と `site/` は P13-13 に寄せる）。どちらも公開 API の変更なので、レビュー（R2）は名前と型が本書の付録 A と一致するか、古い名前が残っていないか、`examples/` が新しい書き方になっているかを見る。重なる所は 2 つだけで、(1) `core/di.go` の doc にある `OpenIdConnect`（A2）は P13-10 が直す（同じファイルで A3 を直すため）、(2) ルートの生成物（`app.go`・`di.go` など。doc を定義元から写す）は両方のタスクで変わりうるので、ウェーブの統合のときに `go generate ./...` をやり直す。

| ID | 担当 | 内容 | deps | DoD |
|---|---|---|---|---|
| **P13-10** | `impl`（レビュー R2: 公開 API） | ルート・core・計装の破壊的変更: A1（`ErrMultipartNotImplemented` の削除）、A3（`Provide` / `ProvideWithCleanup` の型パラメータの順）、B1 の Cookie 3 つ（`core/responses`）、B3（`ProvideMaxConcurrency`。`core/di`）、B4（`RequestObserverFromContext`）、B5（`WebSocket.Shutdown(ctx, …)`。`internal/wsconfig`・`uvicorn/websocket.go` を含む）、B7（`graphql.FieldSpans`。`graphql/mount.go`・`observe.go`・`bridge.go`、`telemetry/graphql.go`・`telemetry.go`）、B8（`TelemetryOperation`。`telemetry/request.go`、`graphql/observe.go`、`grpcx/methods.go`・`invoke.go` の呼び出し側を含む）。B4・B7・B8 は同じ観測のファイルを触るので同じタスクに置いた。`tools/facadegen/api.txt` を直して `go generate ./...`、`surface.txt` を更新。`examples/` の該当箇所（`examples/graphql`） | P13-07 の承認（AR-2） | 古い名前の grep がソース・テスト・`examples/` で 0（決定ログと CHANGELOG を除く）。facadegen の検査が通る。変更したパッケージの T1（gofmt・vet・`go test -race -count=1`・lint）。`examples/` がコンパイルでき、テストが通る |
| **P13-11** | `impl`（レビュー R2: 公開 API） | サブパッケージの破壊的変更: A2（`openapi.OpenIDConnect`。`security/oauth2.go` を含む）、B1 の `schema.Exclude*` と `settings` の 3 つ、B2（`schema.ApplyPatch` / `ApplyPatchFrom`）、B6（`fastapitest.WebSocketDenialError`）、B9（`graphql.DocOption` / `NameOption`。`graphql/options.go` だけ）。`examples/` の該当箇所 | P13-07 の承認（AR-2） | P13-10 と同じ（対象のパッケージで） |
| **P13-12** | `impl` | godoc の整理（コードの挙動は変えない）: `grpcx.ErrorHandler` の doc の空行（`grpcx/errmap.go:116`）、`go doc -all` に出る内部の ID（`P…`・`D-…`・`CLAUDE.md`）の削除か公開の説明への置き換え、古い記述（`ParameterExamples`、`schema/messages.go`）、`schema` のパッケージ doc に安定・不安定の区別を書き、エンジン API の各識別子に統一した「Unstable:」の段落を付ける（§3.7）、`core` の橋の識別子の doc の確認、`TelemetryData` の同期の契約、`templating.TemplateResponse` の引数名 `ctx` → `data`、ルートが再公開する型と `schema.ErrorDetail` のフィールドの doc（§3.9）、`graphql.Mount` の doc に WebSocket オプションの名前の使い分け（D3） | P13-10、P13-11（同じファイルを触るため後に） | 本書 §3.9 の検査（doc の欠落、最初の文、内部 ID の grep）を再実行して、対象が 0。`go doc ./schema` に安定・不安定の区別が出る |
| **P13-13** | `design`（文書。`site/` は `impl`） | 文書の追従: `api.md` に §5（互換性方針）と R-1〜R-12 の節を足し、§2.1・§2.2・§5.1・§8.2 ほかの名前を新しいものにする。`architecture.md` §7 の `ParallelDependencies()` / `Concurrent()`、`docs/compat.md` の `telemetry=` の行、`cli.md` の vet のインストール手順（版を固定した `go install …@vX.Y.Z`）。`site/docs/` の古い名前（Cookie・`settings`・`MaxConcurrency`・`WebSocketDenial`・`TraceFields` の 7 ページほど）は `fa-implementer` が直す（D-088） | P13-10、P13-11 | `docs/`・`site/docs/` で古い名前の grep が 0（決定ログを除く）。`make docs-check` が通る |
| **P13-14** | `main` | リリースの準備（P13-08 の前段）: `cmd/fastapi-go-vet/go.mod` の `replace` を外してルートの版を require する手順と、開発用の `go.work`（`make` が作るか CI で `go work init`）、`CHANGELOG.md` の雛形（v0.1.0 は最初の版なので「Breaking changes」は空）、タグの順序（ルート → `cmd/fastapi-go-vet`）を `docs/` に書く | P13-13 | 一時的な版で `go install ./cmd/fastapi-go-vet` と、`replace` なしの `go build` が通ることを確認した手順書がある |

AR-3 で graphql・grpcx の確定を選んだ場合は、Q-15・Q-16 の確定（G-1〜G-5、RPC-1〜RPC-5 の承認の記録と、変更があればその実装）を P13-15（`design`）として足す。「実験的」と表示する場合は、P13-12 で `graphql`・`grpcx`・`telemetry` のパッケージ doc に実験トラックであることを書く。

---

## 7. 決定ログへの追記案

番号は転記の時点の空き番号を使う（以下は仮に D-1xx と書く）。

| 案 | 決定 | 理由 |
|---|---|---|
| D-1xx（P13-07 a） | 公開 API の命名と形の規則 R-1〜R-12（本書 §2）を確定し、`api.md` に入れる。新しい公開 API とそのレビューはこれに従う | 既存の決定（C-6、D-029、D-074、D-089）を一般化し、パッケージ間の揺れを止める |
| D-1xx（P13-07 b） | v0.1.0 の前に、破壊的変更 A1〜A3・B1〜B9（本書 §4.1）を一括で行う（AR-2 の結果に従って一部を外す） | 公開した後では壊さずに直せない。どれも影響は小さい |
| D-1xx（P13-07 c） | 互換性方針（本書 §5）: v0.x は minor で壊しうる・patch では壊さない。安定トラック（ルート、`openapi`・`security`・`middleware`・`staticfiles`・`templating`・`fastapitest`・`settings`・`uvicorn`、`schema` の安定部分、タグ、CLI）と実験トラック（`graphql`・`grpcx`・`telemetry`、`schema` の Unstable）を分け、安定トラックの改名は `Deprecated:` を付けて 1 minor 残す。`core/…`・`internal/…`・`//fastapi:internal` とエラーの文言（再現している FastAPI などの文言を除く）は保証しない | 最初のタグより前に約束の範囲を決めないと、後から範囲を狭めることが破壊的変更になる |
| D-1xx（P13-07 d） | `schema` のエンジン API は v0.1.0 では `internal/` に移さず「Unstable」と明示する。移すのは v0.2 以降の任意の整理 | 移すと `schema` の大部分の書き換えになる。表示だけで約束の範囲から外せる |
| D-1xx（P13-07 e） | v0.x の間は単一モジュールを維持する（D-092 の確認）。graphql・grpcx・telemetry を別モジュールにしない | graphql・grpcx は core の橋と `internal/…` と `schema` の不安定な補助 API を、telemetry は `internal/conninfo` を使っており、分けるとそれらがモジュールの間の契約になる |
| D-1xx（P13-07 f） | `cmd/fastapi-go-vet` はリリースのときに `replace` を外し、ルートの版を require してから `cmd/fastapi-go-vet/vX.Y.Z` のタグを打つ。開発中は `go.work` を使う | `go install …@vX` は `replace` のあるモジュールを拒否する |

---

## 8. 要確認事項（ユーザーの確認が要る）

| ID | 内容 | 推奨 |
|---|---|---|
| **AR-1** | 互換性方針（§5）を `api.md` に入れてよいか。とくに (1) v0.x は minor で壊しうる、(2) 安定トラックと実験トラックの区別と、`graphql`・`grpcx`・`telemetry` を実験トラックに置くこと、(3) `schema` のエンジン API を「Unstable」と表示して保証の外に置くこと（`internal/` へは移さない）、(4) 単一モジュールの維持 | 案のとおり |
| **AR-2** | 破壊的変更 A1〜A3・B1〜B9（§4.1）を v0.1.0 の前に一括で行ってよいか。外したいものがあれば指定する。とくに影響が広い B7（`TraceFields` → `FieldSpans`。examples 2・site 3）と、名前が長くなる B8（`Operation` → `TelemetryOperation`） | A1〜A3 は必須。B1〜B6・B9 は推奨。B7・B8 は推奨だが外してもよい |
| **AR-3** | graphql・grpcx の公開 API の判断（Q-15 の G-1〜G-5、Q-16 の RPC-1〜RPC-5。D-094・D-095 で暫定）を v0.1.0 の前に推奨案で確定するか、確定を v0.2 に送って v0.1.0 では実験トラックと表示するか | v0.1.0 は実験トラックと表示し、確定は v0.2 に送る（GraphQL over HTTP の版の扱い（G-5）と gRPC の既定のエラー写像（RPC-5）は、利用者の声を聞いてから決めた方がよい）。確定を選ぶなら P13-15 を足す |

---

## 付録 A. 変更前 → 変更後の対照（§4.1 が承認された場合）

| 変更前 | 変更後 | パッケージ |
|---|---|---|
| `ErrMultipartNotImplemented` | （削除） | `fastapi` |
| `openapi.OpenIdConnect` | `openapi.OpenIDConnect` | `openapi` |
| `Provide[In, T]`、`ProvideWithCleanup[In, T]` | `Provide[T, In]`、`ProvideWithCleanup[T, In]` | `fastapi` |
| `CookieHTTPOnly()`、`CookieSecure()`、`CookiePartitioned()` | `CookieHTTPOnly(bool)`、`CookieSecure(bool)`、`CookiePartitioned(bool)` | `fastapi` |
| `schema.ExcludeUnset()`、`ExcludeDefaults()`、`ExcludeNone()` | `schema.ExcludeUnset(bool)`、`ExcludeDefaults(bool)`、`ExcludeNone(bool)` | `schema` |
| `settings.CaseSensitive()`、`IgnoreEmpty()`、`RedactInputs()` | `settings.CaseSensitive(bool)`、`IgnoreEmpty(bool)`、`RedactInputs(bool)` | `settings` |
| `schema.Patch`、`schema.PatchFrom` | `schema.ApplyPatch`、`schema.ApplyPatchFrom` | `schema` |
| `MaxConcurrency(n)` | `ProvideMaxConcurrency(n)` | `fastapi` |
| `RequestObserverFrom(ctx)` | `RequestObserverFromContext(ctx)` | `fastapi` |
| `(*WebSocket).Shutdown(code, reason)` | `(*WebSocket).Shutdown(ctx, code, reason)` | `fastapi`（`core`） |
| `fastapitest.WebSocketDenial` | `fastapitest.WebSocketDenialError` | `fastapitest` |
| `graphql.TraceFields(bool)` | `graphql.FieldSpans(bool)` | `graphql` |
| `Operation`、`OperationDependencies`、`OperationEndpoint`、`OperationSerialization`、`OperationBackgroundTask` | `TelemetryOperation`、`TelemetryOperationDependencies`、`TelemetryOperationEndpoint`、`TelemetryOperationSerialization`、`TelemetryOperationBackgroundTask` | `fastapi` |
| `graphql.Description` / `TypeName` の戻り値 `interface{ … }` | `graphql.DocOption` / `graphql.NameOption` | `graphql` |

## 付録 B. FastAPI 0.168.4 の引数と Go のオプション

`.ref/fastapi/fastapi/applications.py`・`routing.py` から取り出した引数（deprecated のものを除く）。

| FastAPI の引数 | `FastAPI()` | `APIRouter()` | `include_router()` | ルート | Go |
|---|:-:|:-:|:-:|:-:|---|
| `telemetry` | ○ | | | | `Telemetry`（AppOption） |
| `debug` | ○ | | | | `Debug` |
| `title` / `version` / `terms_of_service` / `contact` / `license_info` | ○ | | | | `Title` / `Version` / `TermsOfService` / `Contact` / `License` |
| `summary` / `description` | ○ | | | ○ | `Summary` / `Description`（DocOption） |
| `openapi_url` / `openapi_tags` / `servers` / `openapi_external_docs` / `webhooks` | ○ | | | | `OpenAPIURL` / `OpenAPITags` / `Servers` / `OpenAPIExternalDocs` / `Webhooks` |
| `docs_url` / `redoc_url` / `swagger_ui_oauth2_redirect_url` / `swagger_ui_init_oauth` / `swagger_ui_parameters` | ○ | | | | 同名の AppOption |
| `root_path` | ○ | | | | **無し**（サーバの `--root-path` だけ。C3） |
| `root_path_in_servers` / `separate_input_output_schemas` | ○ | | | | 同名の AppOption |
| `redirect_slashes` | ○ | ○ | | | `RedirectSlashes`（App だけ。ルータの値は include すると効かない） |
| `lifespan` | ○ | ○ | | | `Lifespan`（LifespanOption） |
| `middleware` / `exception_handlers` | ○ | | | | `AddMiddleware` / `ExceptionHandler` |
| `prefix` | | ○ | ○ | | `Prefix`（GroupOption） |
| `tags` / `dependencies` / `responses` / `callbacks` / `deprecated` / `include_in_schema` / `generate_unique_id_function` / `max_body_size` / `form_limits` | ○ | ○ | ○ | ○ | `Tags` / `Dependencies` / `Responses` / `Callbacks` / `Deprecated` / `IncludeInSchema` / `GenerateUniqueID` / `MaxBodySize` / `MaxFormFields`・`MaxFormFiles`・`MaxFormPartSize`（Option） |
| `default_response_class` / `response_class` | ○ | ○ | ○ | ○ | `ResponseClass[R]()`（Option） |
| `strict_content_type` | ○ | ○ | （無し） | （`APIRoute` の引数。デコレータには無い） | `StrictContentType`（Option。include とルートは拡張） |
| `response_model` / `status_code` / `operation_id` / `name` / `response_description` / `openapi_extra` | | | | ○ | `ResponseModel[T]()` / `Status` / `OperationID` / `Name` / `ResponseDescription` / `OpenAPIExtra` |
| `response_model_include` / `_exclude` / `_exclude_unset` / `_exclude_defaults` / `_exclude_none` | | | | ○ | `ResponseModelInclude` ほか |
| `response_model_by_alias` | | | | ○ | **無し**（C2） |
| `route_class` / `default` / `dependency_overrides_provider` | | ○ | | | 無し（Go にサブクラスが無い。内部用） |
| `websocket(name, dependencies)` | ○ | ○ | | | `WebSocketRoute` に `Name` / `Dependencies` |
| `frontend(directory, fallback, check_dir)` | ○ | | | | `Frontend` に `FrontendDir` / `WithFrontendFallback` / `WithFrontendCheckDir` |
| （拡張） | | | | | `ParallelDependencies`（Option）、`SafeLimits`・`BackgroundWorkers`（AppOption）、`ParameterExamples`・`BodyExamples`（RouteOption） |
