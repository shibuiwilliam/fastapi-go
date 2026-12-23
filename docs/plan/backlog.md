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
- [ ] P9-05 core/websocket_route_test.go: `TestValidationReasonSkipsLargeInputs` が並列の全件実行で割り当てサイズの検査に稀に失敗する（単独では通る）。`t.Parallel()` を外す（割り当ての測定は他のテストの影響を受ける）。
