# サーバの適合性と負荷テスト

`uvicorn/` のサーバ（`uvicorn.Run`）について、プロトコルの適合性（h2spec）、slowloris などの低速・大量接続への耐性、負荷下の graceful shutdown を確認した結果を記録する。ベンチマークは [`benchmarks.md`](benchmarks.md)、互換性の差異は [`compat.md`](compat.md) にある。

関連: PLAN の P8-12（本書）。

## 1. 実行環境

| 項目 | 値 |
|---|---|
| 実施日 | 2026-12-24 |
| CPU / OS | Apple M5 Max（18 コア）、macOS 27.2（Darwin 27.2.0、arm64） |
| Go | go1.26.2 darwin/arm64 |
| 対象 | 作業ツリー（P8-11 まで。コミット前の変更を含む） |
| h2spec | `summerwind/h2spec:latest`、h2spec 2.6.0（docker。イメージは linux/amd64 で、arm64 のホストではエミュレーションで動く） |
| docker | Docker Desktop 29.9.3 |
| 負荷テストのソケット | テストが作ったリスナ（バックログはカーネルの `kern.ipc.somaxconn` = 128） |

絶対値（応答時間など）は開発機のものである。ここで確かめたのは「切れる」「受け付けない」「完了する」といった性質であり、性能の主張ではない。

## 2. 再現方法

```sh
# 負荷・slowloris・shutdown（docker 不要。約 15 秒、-race 付きで約 30 秒）
go test -race -count=1 -run 'TestConformance' -v ./uvicorn/

# h2spec（docker が必要。約 45 秒）
./scripts/h2spec.sh        # = go test -tags conformance -run '^TestH2Spec$' ./uvicorn/
```

- `-short` を付けると `TestConformance*` は skip する（数百本のソケットを開き、数秒かかるため）。h2spec は build tag `conformance` の裏にあり、通常の `go test` では動かない。docker が無い・動いていない場合は skip する。
- h2spec の生出力は `H2SPEC_OUT`（既定 `.harness/h2spec`）に `<名前>.<mode>.txt` として保存する。
- テストの置き場所: `uvicorn/conformance_test.go`（プロセス内）、`uvicorn/conformance_process_unix_test.go`（実プロセスに SIGTERM を送る。unix のみ）、`uvicorn/h2spec_conformance_test.go`（h2spec）。

## 3. h2spec（HTTP/2 の適合性）

`uvicorn.Run` を `Config{HTTP2: true}` で起動し、h2spec をコンテナから `host.docker.internal` 経由で当てた。

| モード | コマンド（要点） | 結果 |
|---|---|---|
| h2c（事前合意、平文） | `docker run --rm summerwind/h2spec -h host.docker.internal -p <port> -o 5` | 146 件中 141 件成功、5 件失敗 |
| TLS（ALPN h2、自己署名 CA） | 上に `-t -k` | 146 件中 142 件成功、4 件失敗 |

### 既知の失敗と理由

**失敗はすべて標準ライブラリ（`net/http` の HTTP/2 実装）由来である。** 確認として、`uvicorn/` を介さない素の `http.Server`（`http.Protocols` で h2c を有効にしただけ）に同じ h2spec を当てたところ、同じ 5 件（h2c）が失敗した。`uvicorn/` の設定やコードに原因があるものは見つからなかった。

| h2spec の項目 | モード | 実際の挙動 | 理由・扱い |
|---|---|---|---|
| 3.5/2 Sends invalid connection preface | h2c のみ | GOAWAY を送らずに接続を閉じる | 平文ではプリフェイスで始まらない接続を HTTP/1 として読む。TLS では ALPN で決まるので成功する |
| 4.2/3 Sends a large size HEADERS frame that exceeds the SETTINGS_MAX_FRAME_SIZE | 両方 | 応答を返す（FRAME_SIZE_ERROR を返さない） | `http2MaxReadFrameSize` を `net/http` の既定の 1 MiB にしており、SETTINGS で 1 MiB を通知する。h2spec は 16 KiB を前提にしている。大きなフレームを許す設計判断（`uvicorn/http2.go`）で、プロトコル違反ではない（通知した上限の範囲内） |
| 6.5.3/1 Sends multiple values of SETTINGS_INITIAL_WINDOW_SIZE | 両方 | 接続を閉じる（SETTINGS の ACK を返さない） | `net/http` の挙動。素の `net/http` でも同じ |
| 8.1.2.2/1 …connection-specific header field | 両方 | リクエストを処理して 200 を返す（PROTOCOL_ERROR を返さない） | `net/http` の挙動。素の `net/http` でも同じ |
| 8.1.2.2/2 …TE header field with any value other than "trailers" | TLS は常に、h2c は実行ごとに成功・失敗が変わる | 同上 | `net/http` の挙動。素の `net/http` でも同じ。h2c では成功する回があり、タイミング依存と見られる |

テスト（`TestH2Spec`）は、この表にある失敗は記録して通し、表にない失敗が 1 件でもあれば fail する。`h2specKnownFailures` が表に当たる。**Go のリリースで挙動が直ったら、表から外す。** 今回の実行ではそれ以外の項目（h2c 141 件、TLS 142 件。HPACK、フロー制御、ストリーム状態、GOAWAY、PING、PRIORITY、HTTP メッセージ交換）はすべて成功した。

## 4. slowloris と大量接続

すべてプロセス内（`startRun`）で、実ソケットを使う。数値は 1 回の実行（`go test`、race なし）の例。許容値は閾値より十分に厳しく設定してある。

| テスト | 条件 | 結果 |
|---|---|---|
| `TestConformanceSlowlorisFlood` | 300 接続が 50ms に 1 バイトずつヘッダを送る（完了まで約 1 分かかる速さ）。`ReadHeaderTimeout` 400ms。並行して別クライアント 4 本が新規接続で GET を繰り返す | 300 接続すべてが約 400ms で切断。健全なリクエスト 596 件、失敗 0、最悪 1.7ms |
| `TestConformanceHeldConnections`（idle） | 500 接続を何も送らずに保持、`ReadHeaderTimeout` 500ms | 500 接続すべてが約 500ms で解放。健全なリクエスト 761 件、最悪 2ms |
| `TestConformanceHeldConnections`（held） | 500 接続を保持、`ReadHeaderTimeout` を無効化（-1）。8 本が 1 秒間 GET を繰り返す | 健全なリクエスト 2993 件、失敗 0、最悪 4.3ms。保持した接続は 1 秒後も使える（勝手に切られない） |
| `TestConformanceSlowBodyDoesNotBlockOthers` | 100 接続がボディを途中まで送って止まる（`ReadHeaderTimeout` 200ms の 2 倍以上待つ） | ヘッダ完了後はタイムアウトの対象外（ボディの遅さは別の問題）。他のリクエスト 20 件はすべて 200 |
| `TestConformanceLimitConcurrencyWithHeldConnections` | `LimitConcurrency` 8。アイドル 200 接続とヘッダ途中 100 接続を保持した状態で 8 リクエストをハンドラ内に留める | アイドル・ヘッダ途中の接続は上限を消費しない（8 件すべてがハンドラに入る）。9 件目以降 20 件はすべて 503。ハンドラが終わると 200 に戻る |
| `TestConformanceTLSHandshakeStall` | TLS ポートに 50 接続して ClientHello を送らない、および ClientHello の途中で止まる接続。`ReadHeaderTimeout` 300ms | すべて約 300ms で切断。その後の HTTPS リクエストは成功 |

- **同時接続数の上限は、接続数としては存在しない。** 上限として働くのは `LimitConcurrency`（処理中のリクエスト数。超えた分は 503）だけで、これは uvicorn の `--limit-concurrency` と同じ目的である（数え方の違いは `compat.md`）。接続自体の上限は uvicorn にも無く、本実装でも設けていない。500 接続の保持で他のリクエストが影響を受けないことは確認した。それ以上の規模（数万接続）は、ファイルディスクリプタの上限（`ulimit -n`）と `ReadHeaderTimeout` で決まる。必要なら前段のプロキシで制限する。
- テストが作ったリスナのバックログは macOS の `somaxconn`（128）に制限されるため、テストの接続は accept キューが溢れたとき再試行する。`uvicorn.Run` が自分でリスナを作る場合は `Config.Backlog`（既定 2048）を使う（実際の値は OS の上限で決まる。ここでは未確認）。

## 5. graceful shutdown（負荷下）

### プロセス内（`Config.Signals` に SIGTERM を送る）

`TestConformanceGracefulShutdownUnderLoad`: 64 本のクライアントが 100ms かかるリクエストを連続して送っている最中（300 件がハンドラに到達した時点）に SIGTERM を送る。h1、h2c、TLS+h1、TLS+h2 の 4 モードで確認した。

検証した性質:
1. ハンドラに到達したリクエストは**すべて完全な 200 応答**を受け取る（途中切断・リセット・空応答は 0 件）。
2. シャットダウン開始後の新規接続は、拒否される（接続エラー）か、応答なしで閉じられる。TLS ではハンドシェイクが完了しない。
3. `Run` は nil を返し、約 140ms（処理中のリクエストの残り時間）で戻る。`TimeoutGracefulShutdown`（10 秒）の満了を待たない。ログに `Cancel` は出ない。
4. 戻った後はポートが接続を拒否する。

結果（4 モードとも）: 約 320 件が完了、64 件（クライアントの worker 数）は閉じた後の接続エラーで終了、`Run` は 136〜143ms で戻った。

### 実プロセス（テストバイナリを `Main` を呼ぶプログラムとして起動し、本物の SIGTERM を送る）

- `TestConformanceProcessSIGTERMUnderLoad`: 48 本のクライアントが 300ms のリクエストを連続して送る最中に SIGTERM。完了 288 件、**途中で壊れた応答 0 件**、プロセスは約 540ms で終了し、SIGTERM で死んだ（uvicorn と同じく、シャットダウン後に SIGTERM を再送出する）。ログに `Shutting down` と `Finished server process [` があり、`Cancel` は無い。終了後はポートが接続を拒否する。
- `TestConformanceProcessGracefulTimeoutUnderLoad`: 終わらないリクエスト 50 件を保持して `--timeout-graceful-shutdown 1` で SIGTERM。500ms 経過時点ではまだ終了せず、**SIGTERM から 1.004 秒後**に終了し、ログに `ERROR:    Cancel 50 running task(s), timeout graceful shutdown exceeded` が出る。

### 打ち切りと lame duck

- `TestConformanceGracefulShutdownTimeoutUnderLoad`: 終わらないリクエスト 100 件、`TimeoutGracefulShutdown` 500ms。`Run` は SIGTERM の 501ms 後に戻り、100 件すべてのリクエストコンテキストがキャンセルされ、ログに `Cancel 100 running task(s)…` が出る。
- `TestConformanceLameDuckUnderLoad`: `TimeoutLameDuck` 500ms の間、16 本のクライアントが連続してリクエストを送る。ハンドラに到達した 466 件はすべて完全な応答を受け取った（`Connection: close` で接続を張り替えながら処理が続く）。期間後に閉じたリスナへの接続 16 件が拒否された。

## 6. 本体の不具合

今回の範囲で、`uvicorn/` の不具合は見つからなかった。TLS ハンドシェイクが止まった接続は、`http.Server` が `ReadTimeout` / `WriteTimeout` にしか従わない場合に無期限に残る懸念があったので専用のテストを置いたが、`ReadHeaderTimeout` だけで約 300ms で切断された（現在の Go の `net/http` の挙動）。

## 7. 未実施・今後

- Autobahn（WebSocket）は本タスクの範囲外（P9 系）。
- 数万接続の保持、`ulimit -n` を超える接続、IPv6 / UDS での負荷は未確認。
- h2spec の HTTP/2 の項目は、Go のリリースを上げたときに再実行して、既知の失敗の表を更新する。
- h2spec のイメージが amd64 で、ホストが arm64 のためエミュレーションで動く。結果に影響は見られないが、時間制限の厳しい項目で偽の失敗が出る可能性はある（今回は無かった）。
