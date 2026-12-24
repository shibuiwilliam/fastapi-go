# バックログ（レビューの minor・nit）

`docs/harness/orchestration.md` §15.5（D-084）に従い、独立レビューの minor と nit で**即時に直さないもの**をここに積む。バッチ回帰（T3）の直前に 1 つの掃除タスク（R0）でまとめて直し、直したら取り消し線にする。セキュリティ上の minor は積まずに即時に直す。このファイルはオーケストレータだけが編集する。

形式: `- [ ] <出どころのタスク> <ファイル>: <内容>`

- [ ] P1-22 schema/email.go: `esyn` の panic/recover を `error` 戻り値方式に変える（§3.7）。
- [ ] P1-22 schema/set.go: `Set` のエンコードは `reflect.MapKeys` で 10 要素あたり 11 allocs。ホットパスに出たら最適化する。
- [ ] P5-06 docs: `Validate` が VT・FF・U+0085・U+2028・U+2029 を `Event`/`ID` に許す点の godoc 注記（FastAPI・仕様と同じ。`splitlines` で行分割するクライアントに注意）。
- [ ] P3-09 followups: `Request.State` の並行書き込み対策と分岐 panic のスタック（P2-28）。
- [ ] P7-05/06: `*Session`・`User` を `Provide` 型の DI 依存として公開する案（ハンドラが入力 struct に宣言できる）。ルート単位のミドルウェアオプション（`Requires` をルートに付ける）。
- [ ] P5-05: 反復ごとの `reflect.MakeFunc` を、ルート登録時の型付きアダプタで避ける（アイテムあたり 4〜5 allocs）。`schema` に jsonable のまま非有限 float を null にするオプション（現在は `core` 側の再試行）。
- [ ] P5-03 core/responses/response_stream.go: `TestStreamingResponseKnownSize` が稀に失敗（クライアントが宣言サイズ到達で切断すると、producer の終了より先に ctx のキャンセルを見る）。`stream()` で producer の終了を `ctx.Err()` より先に確認する。バッチ回帰で再現を確認してから直す。
- [ ] REG-1 uvicorn/httpguard: `BenchmarkGuard` の基準値が 7 allocs/op から 5 に下がった。意図的なら基準値の記録を更新する。`BenchmarkAccessLog`（19 allocs/op）の基準値を記録する（`docs/benchmarks.md`）。
- [ ] P14-12 docs: how-to/separate-openapi-schemas は、tutorial001 の `Item` が 1 つのまま（分離はモデル設定か computed field があるとき）であることを書き、`examples/separate-openapi-schemas` の `SplitItem` を示す（参照ドキュメントの記述は古い）。
- [ ] P8-10 uvicorn/supervisor_exe_linux.go: `/proc/self/exe` の分岐と `TestSupervisorSurvivesTheExecutableBeingReplaced` の Linux 側は macOS の開発では未実行。CI（P0-04。Linux）で実行する。
- [ ] P8-10 serve.go: worker の pong を `main` の初期化より前に出す（`init()` で worker の役割を取る）。今は godoc に「`Run` の前の初期化は `--timeout-worker-healthcheck` より短く」と明記。`Config.RootPath` の ASCII 検証。
- [ ] P14-06 examples/path-operation-configuration/main.go: 冒頭のコメントが「tags は `[]string` で `uniqueItems` が無い」のままだが、コードは `fastapi.Set[string]`（P1-22）。`examples/path-params-numeric-validations/main.go` の冒頭は、OpenAPI のパラメータの順序がフィールド順になると書いているが、golden（002・003）は `item_id` が先。コメントを直す（コードの変更なし）。
- [ ] P14-06 examples/response-model・extra-models: 取り込む region のコメントに Python の用語（`dict[str, float]`・`jsonable_encoder`・`KeyError`）がある。公開ページに出るので Go の言い方に直す。
- [ ] P14-06 examples/encoder: golden の応答が常に `null` で変換後の値を示せない。`fastapi.JSONableEncoder` の結果を返す example/テストにする。
- [ ] P14-06 docs: 公開ページが未確認として残した事実: `header:""` がハイフン名を導く、必須の cookie の 422、`ResponseModelInclude/Exclude` の dotted 名、`pattern` がコンパイルできないときの報告のタイミング（登録時 panic か Build か）、files/forms と JSON body の併用、pydantic の `Json` 型。python-multipart の版番号を公開してよいか。
- [ ] P14-06 docs: Swagger UI のスクリーンショット（`site/screenshots/run.py`・`make docs-screenshots`）は未作成。first-steps・body などに入れる。
- [ ] P7-08 core/frontend.go: `FrontendDir` は `Stat`/`Open` ごとに `os.OpenRoot` する（`BenchmarkFrontendAsset`: 137.7µs・60 allocs/リクエスト。`FrontendFS(os.DirFS)` は 32.8µs・49 allocs）。リクエストごとに root を 1 つだけ開く。
- [ ] P9-05 core/exception_handlers.go: `webSocketCloseFor` の古い切り詰めの分岐を、`websocket_route.go` のラッパー（`webSocketClose`・`validationReason`）に畳み込む。HTTP ルートの依存に注入された `*WebSocket` を Build で検査する（今はルート自身の入力だけ）。P9-06 で `fastapitest.WebSocketConnect` を使って `test_tutorial/test_websockets`・`test_ws_router.py` を再生する。
- [ ] P7-08 internal/fspath: ドットファイルを隠す Frontend のオプション（ビルドディレクトリが作業ディレクトリからコピーされる場合）を検討する。
- [ ] P14-08 examples/security-simple-oauth2/main.go: チュートリアルのまま未知のユーザーで早期 return する（ページはユーザー列挙の穴と明記）。example 自体を、未知のユーザーでもダミーのハッシュ検証をする形に変えるか検討する。`site/snippets/en/constant-time-compare.md` を作り、`security/index.md` と `simple-oauth2.md` の警告を取り込みにする。Swagger UI の Authorize ダイアログのスクリーンショット。
- [ ] P1-14 F7: `SchemaGenerator` に渡す入力の順を FastAPI の `get_fields_from_routes`（callbacks, bodies, responses, params）に合わせる（番号付きの名前だけに効く）。
- [ ] P1-14 O1: 外側の field が昇格した field を隠すとき、field の位置が encoding/json 順（pydantic は基底の位置を保つ）。O2: blank-field の description が埋め込みで継承される（pydantic の docstring は継承されない）。
- [ ] P1-14 F5（公開 API。スケジュールするときにユーザー確認）: OpenAPI の `schema.Namer` / `DefaultNamer.Package` を差し替える App オプション（仮 `WithSchemaNamer`）。
- [ ] P9-06 internal/wsproto/conn.go:365: `Conn.Close` の `select <-c.done` は死んだコード（writeFrame が書き込み失敗で closeNet 済み）。条件を「deadline エラーでない」に簡略化しコメントを直す。
- [ ] P9-06 fastapitest/websocket.go: サーバが閉じた後の `Send*` が、reader の close フレーム処理の有無で失敗/成功が変わる（Starlette は常に成功）。no-op にするか compat.md に記録する。`Header` の godoc（101 応答の全ヘッダを返す）と `mustBeOpen` のコメントを直す。
- [ ] P4-08 docs/compat.md: タグの無いルートに tag 接頭辞の unique id 関数を使うと、Python は登録時に IndexError、Go は Build() のエラー（"build check panicked: index out of range"）。tutorial004.py は全 operation にタグと接頭辞を仮定するが、Go の RemoveTagPrefix は tutorial004.js に従い、無いものはそのままにする。実クライアント生成ツールを回す CI ジョブ（node ≥22.18 とネットワーク）は任意。
- [ ] P14-32 docs/compat.md: (1) `TextUnmarshaler` は BeforeValidator ではない（数値の JSON は `string_type`。api.md §4.4 の「BeforeValidator 相当」を直す）。(2) path-operation-advanced-configuration tutorial007（YAML body）は非対応（stdlib に YAML が無い）。(3) `Responses` の 1 回の呼び出しと `OpenAPIExtra` の素の map はキーがソート順になる（挿入順は `openapi.Map` か呼び出しを分ける）。
- [ ] P14-32 docs: 新しい `//docs:start` の region（schema-extra-example・additional-responses・openapi-callbacks・openapi-webhooks・path-operation-advanced-configuration・advanced-types・testing-database・generate-clients）を P14-06/10/12 が取り込む（docscheck C07 の警告が消える）。
- [ ] P12-03 cmd/fastapi-go-vet: `pb` の規則（`pb:"N"`・`pb:"-"`・`grpcx.Unary/ServerStream/ClientStream/Bidi`）は docs/design/grpc.md の暫定の読み。P11 で確定したら `analyzer/structs.go` の `pbTagError`・`pbCandidate`、`analyzer/routes.go` の `grpcFuncs` を見直す。`TestBinary` はモジュールキャッシュかネットワークが要る。P12-02 の `vet` サブコマンドはビルドしたバイナリを呼ぶ。
- [ ] P8-11 P8-13 の CLI 表に --reload を足す。リロードの既定ビルドは cwd の go build .（パッケージ指定の knob は P12-02 で）。
- [ ] P14-12 examples の Python 用語: custom-docs-ui-assets の `title` 定数のコメント（app.title）、custom-request-and-route の tutorial003 region の「route class」、testing-database の `create_all ... engine` コメント。docs/compat.md §3.3 の how-to 行（8 → Alternative、10 → Not supported ほか未着手の行）を更新して `{* @fastapi *}` が「Not verified yet」にならないようにする。公開ページが未確認の事実: Swagger UI のテーマ名、ReDoc の `x-logo`、SQLite `:memory:` と `SetMaxOpenConns(1)`、unpkg の取得コマンド。configure-swagger-ui のスクリーンショット。
- [ ] P1-23 docs/design/schema-naming.md §3.4 末尾と §7.1 の表が F1〜F4 を未実装のままの記述。実装済みに直す。`schema/compile.go:233` の `reflect.Type.Name()` は、型引数の struct リテラルのタグに対応の取れない `[`/`]` があると壊れた名前を返す（`t.String()` に変える別タスク）。
- [ ] REG-2 core: 並行編集中に `go test -race ./core/` が 600s でタイムアウトしたことが一度ある（再実行は 5s）。バッチ回帰（T3）で複数回実行してハングの有無を確認する。
- [ ] P12-01 telemetry/serve.go: 機密クエリキーを大文字小文字非区別にし `Signature`・`AWSAccessKeyId`・`access_token`・`api_key`・`token` を足す（または `Redact` オプション。FastAPI より厳しくする場合は compat.md に記録）。`statusWriter` が WS 拒否の 403 を span に付ける（FastAPI は付けない）。`TelemetryData` の書き込みの同期（別 goroutine の processor から読むと競合）か契約の明記。`errorType` が panic 値で `internal/srverr.PanicError` になる（Wrap 経路は `errors.errorString`。揃える）。`Close` を `uvicorn.Run` の終了で呼ぶ案（FastAPI の atexit 相当）。実サーバ経由の WebSocket のテスト。`core/datastructures/datastructures_fuzz_test.go:83` の SA6005 は P13-03。
- [ ] P11-03: .proto の json_name が REST 名（snake_case）のためほぼ全フィールドに出てノイズ。許容か見直す。go.mod の protobuf の // indirect は go mod tidy（並行タスクの着地後）で直す。P11-05 は protogen.CheckModel/CheckInput を登録時に呼ぶ。
- [ ] P10-02: go.mod の `// indirect`（gqlparser・levenshtein・protobuf）は `go mod tidy` で直す（P11-02 の grpc 追加後にまとめて）。gqlparser v2.5.65 は 2026-12-25 以降に使える（14 日ルール）。P10-03 は `Dependencies(...)` FieldOption と公開の Query/Mutation/Subscription/Field/Method/MethodArgs を `Schema.addRoot`/`addResolver` の上に作る。入力 `any`（必須かつ null 可）は GraphQL で書けず 2 段目で `missing` になる（P10-05 で確認）。SDL の description の 70 文字規則を compat.md に記録（graphql の実装が揃ったとき）。
- [ ] P9-07 internal/wsproto/frame_test.go: マルチバイト文字が 1 フレーム内で複数の Read にまたがる経路（1 バイトずつ配る reader で 'é' が有効と判定される）のデコーダ単体テストを足す。`TestDecoderUTF8FailsFastInsideFrame` の `time.After(50ms)` は synctest に。`ReceiveMessage` の godoc に「Starlette の receive() は websocket.disconnect メッセージを返すが、Go は `*WebSocketDisconnect` のエラー」と明記し compat.md にも記録。
- [ ] P14-12 nit: custom-request-and-route の gunzip 警告に `io.LimitReader(zr, max+1)` と 413 の返し方、`MaxBodySize` は圧縮後のバイトだけを数えることを足す。testing-database に「1 接続のとき `Rows` を開いたまま再クエリするとデッドロック」を足す。
- [ ] P14-10 nit: generate-clients.md が固定する第三者ツールの版（openapi-ts 0.97.3 など）は手動確認でテストが無い。古くなりうるので版を書かない方針も検討。
- [ ] P10-12 followups: P11-11 で `pb:"N"` + 制約タグ（ソースタグ無し）も同じエラーになるので internal/reflectx/field.go の argTagOf を pb に広げ ArgFieldsError に pb を足す。graphql.md §8.2.6 の「REST には値が入らない」を Build エラーに変更済み（P10-12）。バッチ回帰で core の TestParallelFailedSharedDependencyKeepsItsCleanupsInEdgeOrder の単発失敗を確認（P13-09 が調査中）。
- [ ] P14-11 followups: `ws.Accept` は Origin 拒否時に 403 を送ったあとエラーを返し、ハンドラがそれを返すと server error として報告される。公開のセンチネルエラーか文書化した検査が要る。`examples/async-tests` を作り（P12-05）、`advanced/async-tests.md` の `stub: true` を外す。behind-a-proxy に root-path の example を足す。`core/zz_repro_test.go`（P13-09 の調査用。作業後に消えているか確認）。
- [ ] P13-09: uvicorn の全件実行でポート競合（`bind: address already in use`）が並行エージェントのテストと衝突して 1 度出た。ポート 0 を使うテストの洗い出し。
- [ ] P13-09 minors: `core/pipeline_parallel.go:254` ctx がキャンセル済みのときに失敗した claim のセルを空に戻すと、次の利用者が provider を再実行し副作用が 2 回起きうる（逐次との差は file header の許容範囲内。api.md §5.2.6 に明記するか検討）。回帰テストは失敗する共有依存の 1 形だけなので、panic する共有依存・成功した共有依存が順序外で claim されるケースの決定的なテストを足す。wsproto の `Options.Header` のキーに空白・コロンがあると net/http が黙って落とす（検査を足す）。
