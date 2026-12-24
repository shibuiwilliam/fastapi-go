# telemetry の設計（P12-01）

FastAPI 0.168 の組み込み OpenTelemetry 統合（`fastapi/telemetry/{_api,_asgi,_runtime}.py`、`docs/en/docs/advanced/opentelemetry.md`、`tests/test_telemetry/`）を Go に移す。仕様の正は参照実装のソースで、調査ノートは `docs/reference/fastapi-core.md` §9。決定は D-092（otel の依存はルートの go.mod に置き、コアは otel を import しない）。

## 1. 方針

- **コアは otel を知らない。** `core` は小さなインタフェース 2 つ（`Instrumentation`、`RequestObserver`）と呼び出し点だけを持つ。実装は `telemetry` パッケージ（otel の api・sdk に依存）。`go list -deps ./core/... .` に `go.opentelemetry.io` が現れないことを検査する。
- **無効時は何も払わない。** `Telemetry` オプションの無い App はレイヤを足さず、呼び出し点は「`conninfo.Info.Observer` が nil か」の比較 1 回で、確保はゼロ（`observeOp` は `obs == nil` のとき `f(ctx)` を呼ぶだけ。`core/instrument_bench_test.go` が `Hello` と同じ allocs/op を固定する）。
- **観測の主体はリクエストごとの `RequestObserver`。** `Instrumentation.Wrap` が返す最外層がリクエストを観測するかを決め、観測するなら `core.ObserveRequest(r, obs)` でコンテキストと `conninfo.Info` に observer を入れる。FastAPI の `scope["fastapi.telemetry"]` に当たる。マウントされた子 App は observer を見つけると二重に観測しない。`exclude` されたリクエストには「何もしない」observer を入れ、子 App が観測しないようにする（FastAPI は `scope["fastapi.telemetry"] = None`）。

## 2. コアの形（`core/instrument.go`）

| 要素 | 内容 |
|---|---|
| `Instrumentation` | `Wrap(next http.Handler) http.Handler`、`Startup(ctx)`、`Shutdown(ctx)`。`Telemetry(inst)`（AppOption。FastAPI の `telemetry=`）で渡す。`Wrap` は**最外層**（server-error 層の外）に入るので、500 に化けたあとのステータスが見える。`Startup` は `App.Startup` で lifespan 関数の前、`Shutdown` は `App.Shutdown` で lifespan の終了後に呼ぶ（FastAPI の lifespan ラッパ） |
| `RequestObserver` | `Operation(ctx, op, function) (ctx, end func(err))`、`RouteSelected(route, mount)`、`ValidationFailed(ctx, err)`、`Exception(ctx, err, stack)`、`Data() *TelemetryData` |
| `Operation` | `dependencies` / `endpoint` / `serialization` / `background_task`（スパン名は `fastapi.<op>`） |
| `TelemetryData` | `Request`、`WebSocket`、`Body`、`Values`（入力 struct へのポインタ）、`Errors`。FastAPI の `TelemetryData` と同じ時点で埋める |
| `ObserveRequest(r, obs)` / `IsObserved(r)` / `RequestObserverFrom(ctx)` | `Wrap` の実装者が使う。`ObserveRequest` は背景タスクのフック（`internal/afterresp.TaskHook`）も入れる |

呼び出し点（FastAPI の `_operation`・`_route_selected`・`_validation_failed`・`ExceptionTelemetryMiddleware`・`get_telemetry_data` に対応）:

- **dependencies**: `routePlan.buildInput`（HTTP）と `buildWebSocketInput`（WebSocket）。Go ではボディの読み取りと検証も束縛と同じ呼び出しの中にあるので、`dependencies` スパンはボディ読み取りを含む（FastAPI はボディ読み取りの後）。ボディが読めない・大きすぎる・クライアントが切れた、は 4xx にする失敗でスパンのエラーにしない（`opError`）。
- **endpoint**: ハンドラ呼び出し。**serialization**: 結果を response model で検証してシリアライズする部分（JSON・テキスト・カスタムクラス）。`Responder` を返すルートとストリームには無い（FastAPI も Response を返すと無い）。
- **background_task**: `responses.runTask`。`afterresp.TaskHook` が observer を引くので、`BackgroundTasks` の各タスクが 1 スパンになる。タスクはレスポンスの後に動くので、server span の長さに含まれない（FastAPI と同じ）。
- **RouteSelected**: ルータが一致させたとき（完全一致、405 になる部分一致、`redirect_slashes` のリダイレクト先、Frontend）に呼ぶ。`route` は `pattern.Format()`（`/items/{item_id}`、マウントは `/sub/{path}`）。マウントの接頭辞の積み上げは observer がする（FastAPI の `_mount_prefix`）。マウントされた子 App が `Telemetry` を持たなくても、親が観測していれば子のルートが報告される。
- **ValidationFailed**: 422 になる検証エラーを作った所（`ServeHTTP`、`fail` の JSON エラー、WebSocket）。
- **Exception**: `exceptionTelemetryLayer`。server-error 層の内側で、どのハンドラも答えなかったエラー（panic）を observer に渡して再 panic する。`http.ErrAbortHandler` は渡さない。

差（`docs/compat.md` に記録する）: スパン名・属性・メトリクス名・ログのイベント名は FastAPI と同じ。`code.function.name` は Go の関数シンボル（`pkg/path.Func`）、`error.type` は `pkgpath.TypeName`、例外ログの `exception.stacktrace` は Go のスタック。サーバスパンの終了は「ハンドラが戻ったとき」（ASGI の最後のボディ送信ではない）。

## 3. `telemetry` パッケージ

```go
tel := telemetry.New(
    telemetry.WithTracerProvider(tp),  // 省略するとグローバルの otel.GetTracerProvider()
    telemetry.WithMeterProvider(mp),
    telemetry.WithLoggerProvider(lp),  // 省略すると otel/log/global
    telemetry.Tracing(true), telemetry.Metrics(true), telemetry.Logs(true),
    telemetry.OperationSpans(true),
    telemetry.AutoConfigure(true),     // 省略すると環境変数 FASTAPI_OTEL_AUTO_CONFIGURE=true
    telemetry.Exclude(func(r *http.Request) bool { return r.URL.Path == "/health" }),
)
app := fastapi.New(fastapi.Telemetry(tel))
data := telemetry.GetTelemetryData(ctx) // ログプロセッサの record の context からも引ける
```

| FastAPI（`TelemetryConfig`） | Go |
|---|---|
| `tracer_provider` / `meter_provider` / `logger_provider` | `WithTracerProvider` / `WithMeterProvider` / `WithLoggerProvider` |
| `tracing` / `metrics` / `logs` / `operation_spans`（既定 True） | `Tracing` / `Metrics` / `Logs` / `OperationSpans` |
| `auto_configure`（既定は環境変数。明示値が環境変数に勝つ） | `AutoConfigure`（同じ） |
| `exclude(scope)` | `Exclude(func(*http.Request) bool)` |
| `get_telemetry_data(context)` | `GetTelemetryData(ctx)` |
| （グローバルの propagator） | `WithPropagator`。既定は `otel.GetTextMapPropagator()`。何も設定されていない（`Fields()` が空）ときは TraceContext + Baggage（Python の既定と同じ） |
| `OTEL_INSTRUMENTATION_HTTP_KNOWN_METHODS` | 同じ環境変数を `New` が読む |

**有効の判定**（FastAPI の `NativeTelemetry.enabled` / `__call__`）: 有効にしたシグナルのうち、明示したプロバイダがあるか、グローバルのプロバイダが「未設定」（otel の遅延プロキシ、または noop）でないものが 1 つでもあれば観測する。判定はリクエストごと（グローバルは後から設定されうる）で、プロバイダごとの結果をキャッシュする。1 つも無ければ observer を入れずに素通しする。

**サーバスパン**: 名前は初め `"{METHOD}"`（未知のメソッドは `HTTP`、WebSocket は `WS`）、ルートが決まると `"{METHOD} {http.route}"` に更新する。親は `traceparent` / `baggage` ヘッダから取り出す（`baggage` が複数あれば `,` で連結）。属性: `url.scheme`、`url.path`、`url.query`（`X-Amz-Signature` `X-Amz-Credential` `X-Amz-Security-Token` `sig` `X-Goog-Signature` の値を `REDACTED` にする）、`http.request.method`（未知なら `_OTHER` と `http.request.method_original`）、`network.protocol.version`、`server.address` / `server.port`（Host ヘッダ。なければ接続のアドレス。ポートが無ければスキームの既定）、`http.route`、`http.response.status_code`、`error.type`。WebSocket は `network.protocol.name=websocket` で `url.path` を付けない。ステータス 5xx・応答が始まらない・panic・クライアント切断はスパンをエラーにする。WebSocket は panic で抜けたときだけ。HTTPException と検証エラーはエラーにしない。

**メトリクス**（HTTP のみ）: ヒストグラム `http.server.request.duration`（単位 s、境界 0.005 から 10）、up/down カウンタ `http.server.active_requests`。

**ログ**: `fastapi.validation.failed`（WARN。属性はエラー数と `http.route` だけ。入力値は載せない）、`http.server.request.exception` / `fastapi.websocket.exception`（ERROR。`exception.type` / `exception.message` / `exception.stacktrace`）。サーバスパンがサンプリングされなくても出す。WebSocket の正常な切断（1000 / 1001）は出さない。

**自動設定**（`Startup`）: `AutoConfigure` が真で `OTEL_SDK_DISABLED` が真でないとき、シグナルごとに `OTEL_EXPORTER_OTLP_{TRACES,METRICS,LOGS}_ENDPOINT`（無ければ `OTEL_EXPORTER_OTLP_ENDPOINT` に `/v1/<signal>`）を調べ、OTLP **http/protobuf** のエクスポータを足す。`OTEL_{signal}_EXPORTER` は `otlp`（既定）か `none`、プロトコルは `http/protobuf` だけ。ほかは警告して設定しない（FastAPI はエラー文を出すが起動は止めない）。プロバイダが明示されていればそこにプロセッサ / リーダを足し、無ければ SDK のプロバイダを作ってグローバルに登録する（既に設定済みならそこに足す）。足したものは `Shutdown` で `ForceFlush`、`Close(ctx)` で停止する。同じプロバイダには 1 度しか足さない。
- 追加した依存: `go.opentelemetry.io/otel` 系（api・sdk・sdk/metric・log・sdk/log・OTLP/HTTP の 3 エクスポータ・テスト用の `sdk/trace/tracetest`）。`go.opentelemetry.io/otel` は 1.46.0 を使う（1.47 以降は go 1.26 を要求し、`go.mod` の `go 1.25` と合わない。1.46.0 は 2026-08-25 公開）。OTLP エクスポータは推移的に protobuf と gRPC に依存する。
