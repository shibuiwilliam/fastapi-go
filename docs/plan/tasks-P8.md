# P8 uvicorn サーバ（M4）

索引は [`PLAN.md`](../../PLAN.md)。書式と運用ルールは `CLAUDE.md` §13。このファイルはオーケストレータだけが編集する。

- [x] **P8-01** Config とプログラムから使う API — deps: P2-14 — agent: `impl`（2026-12-23 完了。Config は全オプション・既定値・検証済み。未実装オプションは Run が not implemented エラー（P8-02 以降）。--help は実物の uvicorn と一致。レビュー済み）
  - 内容: `uvicorn.Config` に全オプションを持たせ、既定値を uvicorn と同じにし、検証する。`Run` / `NewServer` / `Server.Serve(ctx)` を用意する。
  - DoD: 既定値の表が `docs/reference/uvicorn.md` §1 と一致する。
- [x] **P8-02** CLI フラグと環境変数 — deps: P8-01 — agent: `impl`（2026-12-23 完了。P8-01 に大半が入っていたものを実物の uvicorn・click と突き合わせて監査し、差分を修正。フラグ名は実物の --help の golden と双方向に照合）
  - 内容:
    - `uvicorn.Main(handler)` でフラグ名を uvicorn と揃える。
    - 環境変数: `UVICORN_<PARAM>`、`WEB_CONCURRENCY`、`FORWARDED_ALLOW_IPS`。
    - `--env-file`、`--version`。
    - 優先順位は CLI → 環境変数 → 既定値。
  - DoD: フラグの網羅テストが通る。
- [x] **P8-03** Listener — deps: P8-01 — agent: `impl`（2026-12-23 完了。uds/fd/systemd/IPv6/backlog。レビューは P8 まとめて実施予定。レビュー済み）
  - 内容: host / port（IPv6、ポート 0）、uds（0666、終了時に削除）、fd、backlog（ListenConfig）、systemd のソケットアクティベーション（拡張機能）。
  - DoD: 各方式で起動と停止を確認するテストが通る。
- [x] **P8-04** ライフサイクル — deps: P8-03, P7-10 — agent: `impl`（2026-12-23 完了。レビュー待ち。レビュー済み（承認）。指摘を修正済み）
  - 内容:
    - lifespan は bind の前に実行する（auto / on / off）。
    - 起動ログを出す。起動に失敗したら終了コード 3。
    - シグナル処理: 2 回目の SIGINT で強制終了する。終了後にシグナルを再送出する。
    - graceful shutdown を次の順で行う。
      1. lame duck
      2. accept を停止する
      3. idle な接続を close する
      4. in-flight のリクエスト、hijack 済みの WebSocket、バックグラウンドタスクの完了を待つ
      5. タイムアウトしたら ctx を cancel する
      6. lifespan の shutdown を実行する
  - DoD: シナリオテスト（synctest とプロセステスト）が通る。
- [x] **P8-05** HTTP の挙動 — deps: P8-01 — agent: `impl`（2026-12-23 完了。uvicorn の HTTP 挙動。レビュー指摘は修正済み）
  - 内容:
    - タイムアウトとサイズ制限: keep-alive（IdleTimeout）、ReadHeaderTimeout（意図的な非互換）、MaxHeaderBytes。
    - 既定のヘッダ: server、date、カスタムヘッダ。
    - 未処理の panic やレスポンスが無い場合の 500。
    - Content-Length の不一致を検出する。
  - DoD: 挙動のテストが通り、compat.md に記録している。
- [x] **P8-06** 制限 — deps: P8-04 — agent: `impl`（2026-12-23 完了。レビュー済み。指摘（ロガーの競合ほか）を修正済み）
  - 内容:
    - limit_concurrency を超えたら 503（ボディ "Service Unavailable"、`connection: close`）。
    - limit_max_requests とジッター。
    - limit_connection_max_age（HTTP/1.1 では `Connection: close`、HTTP/2 では GOAWAY）。
  - DoD: 各制限のテストが通る。
- [x] **P8-07** TLS / HTTP/2 — deps: P8-03 — agent: `impl`（2026-12-23 完了。TLS・ALPN h2・h2c・103・trailers。HTTP2Requirer は D-063。レビュー待ち。レビュー指摘を修正済み）
  - 内容:
    - ssl_* オプションを tls.Config に写像する（cert reqs、CA、ciphers、鍵のパスワード）。
    - ALPN による h2 のネゴシエーション。
    - `--http2` で h2c を prior knowledge 方式で有効にする（`http.Protocols`）。
    - early hints（103）と trailers。
    - アプリが HTTP/2 を必要とする場合（gRPC）は自動で有効にする。
  - DoD: TLS と h2c の結合テストが通る。
- [x] **P8-08** ログ — deps: P8-01 — agent: `impl`（2026-12-23 完了。レビュー済み。指摘を修正済み。実物の uvicorn の golden 36 ケース）
  - 内容:
    - slog のハンドラで uvicorn の形式を再現する。
      - 9 文字のレベル接頭辞、色、TRACE レベル
      - ロガー名 `uvicorn.error` と `uvicorn.access`
      - アクセスログは stdout、それ以外は stderr
    - アクセスログはレスポンス開始時に出す。
    - `--log-config`（JSON）、`--no-access-log`、`--use-colors`。
    - TRACE レベルではメッセージを追跡して出力する。
  - DoD: 出力形式の golden が一致する。
- [x] **P8-09** proxy headers と root_path の統合 — deps: P7-06, P8-01 — agent: `impl`（2026-12-24 完了。server が internal/proxyheaders を使う。レビュー待ち（supervisor））
  - 内容: `--proxy-headers`、`--forwarded-allow-ips`、`--root-path` を、アプリ側の root_path の意味論と整合させる。
  - DoD: behind-a-proxy のシナリオが通る。
- [x] **P8-10** マルチプロセスの supervisor — deps: P8-04 — agent: `impl`（2026-12-24 完了。unix の supervisor。レビュー中（R2））
  - 内容:
    - 親プロセスが bind し、子プロセスを自分自身の再 exec と ExtraFiles による fd 渡しで起動する。
    - パイプで health ping を送る。
    - 死んだ子は再起動する。子が終了コード 3 を返したら supervisor を停止する。
    - SIGHUP でローリング再起動、TTIN / TTOU でワーカー数を増減する。
  - DoD: プロセスレベルの結合テストが通る。
- [x] **P8-11** リロード（開発用） — deps: P8-10 — agent: `impl`（2026-12-24 完了。uvicorn リロード（Reload・ReloadTarget・GoBuild）。レビュー済み（approve）、minor 修正済み）
  - 内容:
    - ファイル監視: stdlib のポーリング、include / exclude の glob、delay。
    - 変更を検知したら再ビルドし、listener を保持したまま子プロセスを再起動する。
    - `fastapi-go dev` から使う。
  - DoD: ファイルを変更すると再起動し、その間も接続が拒否されない。
- [x] **P8-12** サーバの適合性と負荷テスト — deps: P8-07 — agent: `test`（2026-12-24 完了。h2spec h2c 141/146・TLS 142/146（失敗は net/http 由来）、slowloris、負荷下 graceful shutdown。docs/conformance.md）
  - 内容: h2spec（任意）、slowloris の確認、graceful shutdown の負荷下テスト。
  - DoD: 結果を記録している。
- [x] **P8-13** uvicorn 互換性ドキュメント — deps: P8-11 — agent: `docs`（2026-12-24 完了。uvicorn 互換性（全 CLI オプションの対応表 compat.md §4.26b）とデプロイ 12 ページ（P14-13 を兼ねる））
  - 内容: CLI オプションの対応表と、非互換（`--loop`、`--http`、`--interface` などは Go には不要）を compat.md に記録する。
  - DoD: ドキュメントを公開している。
- [x] **P8-14** graceful shutdown の本番向けの修正（P8-13 の実験で判明） — deps: P8-13 — agent: `impl`（2026-12-24 完了。レビュー R2。BackgroundTasks を graceful timeout で cancel（cause: ErrGracefulTimeout/ErrForcedExit）、PID 1 の終了コードは uvicorn に合わせて 0、Main の godoc・--help・examples/uvicorn-config。レビュー中。graceful shutdown の本番向け修正 + レビュー指摘（lifespan の停止関数を timeout で縛らない・強制終了でもタスクを取り消す・errors.Is の照合）を修正。D-107・D-108）
  - 内容:
    - **BackgroundTasks と `--timeout-graceful-shutdown`**: 今は BackgroundTasks を縛らず、4 秒のタスクが `--timeout-graceful-shutdown 1` でも 4 秒で終わる（2 回目の SIGINT でタスクの ctx を取り消す）。uvicorn は ASGI タスクをタイムアウトで cancel する。Go も、タイムアウトに達したらバックグラウンドタスクの ctx を取り消し、取り消しに応じて戻らないタスクを待ち続けないようにする（k8s の `terminationGracePeriodSeconds` と整合）。
    - **PID 1 の終了コード**: PID 1 のとき（コンテナの単一プロセス）、graceful shutdown のあと再送出した SIGTERM ではプロセスが落ちず終了コード 2 になる。PID 1 では 128+シグナル番号（SIGTERM なら 143、SIGINT なら 130 ではなく uvicorn に合わせる場合は 0 か要確認。uvicorn の挙動を `.ref/uvicorn` で確認して合わせる）で `os.Exit` する。`docker run --init` との整合。
    - `uvicorn.Main` の godoc が古い（Workers>1 と limits が未実装で Main が失敗すると書いてある）。直す。`--help` が uvicorn の文言（`*.py`・watchfiles・OpenSSL の既定）のまま。Go の実態に合わせる。
    - `uvicorn.Run` + `Config`（graceful timeout・lame duck・`ReadHeaderTimeout`）の example を `examples/` に足し（`//docs:start` の region）、`limits-and-timeouts.md`・`graceful-shutdown.md`・`server-settings.md` が取り込む（site/docs/en/deployment/。ページは Go のコードブロックを手書きできないので region を取り込む）。
  - DoD: 回帰テスト（プロセスレベル: タイムアウトでタスクの ctx が取り消される、PID 1 相当の終了コード（`FASTAPI_GO_TEST_PID1` のような注入点か、docker があれば実コンテナ））。docs/compat.md §4.43 を更新。

