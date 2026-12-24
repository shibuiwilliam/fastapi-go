# WebSocket の適合性（Autobahn TestSuite）

`internal/wsproto`（フレームの読み書き、permessage-deflate、close ハンドシェイク）と、その上の `core` の WebSocket、`uvicorn.Run` を、Autobahn TestSuite の fuzzingclient で確かめた結果を記録する。HTTP サーバ側の適合性は [`conformance.md`](conformance.md)、互換性の差異は [`compat.md`](compat.md) にある。

関連: PLAN の P9-07。

## 1. 結論

fuzzingclient の `full` 仕様（ケース 1〜7、9、10、12、13。permessage-deflate を含む）の **517 ケースがすべて OK、NON-STRICT、INFORMATIONAL** だった（FAILED、UNIMPLEMENTED、WRONG CODE などは 0 件）。内訳は OK が 507、NON-STRICT が 7、INFORMATIONAL が 3 である。本体の修正は 1 件で、`internal/wsproto` のデコーダが text フレームの UTF-8 を、フレーム全体が届くのを待たずに検証するようにした（§5。6.4.3 と 6.4.4 が NON-STRICT から OK になった）。NON-STRICT と INFORMATIONAL の 10 ケースは §5 に理由を書く。

## 2. しくみ

| ファイル | 役割 |
|---|---|
| `compat/autobahn/main.go` | エコーサーバ。`fastapi.WebSocketRoute` で `/` を受け、text と binary をそのまま返す。`uvicorn.Run`（permessage-deflate は既定で有効）で配信する |
| `compat/autobahn/fuzzingclient.json` | `full` 仕様。ケース 1〜10、12、13（`11.*` は Autobahn に無い） |
| `compat/autobahn/fuzzingclient-quick.json` | `quick` 仕様。`full` から 9（大きなメッセージ）と 12.4、12.5、13.4〜13.7 を除いた 355 ケース。約 3 分で終わる |
| `compat/autobahn/check/` | `reports/clients/index.json` を読み、`behavior` と `behaviorClose` が OK、NON-STRICT、INFORMATIONAL 以外のケースがあれば失敗にする。実行すべき件数も検査する（後述） |
| `scripts/autobahn.sh` | エコーサーバをビルドして docker で動かし、`crossbario/autobahn-testsuite` の `wstest -m fuzzingclient` を実行し、`check` で判定する |
| `make autobahn` | `scripts/autobahn.sh` を呼ぶ（`AUTOBAHN_SPEC=quick` で `quick` 仕様）。`make verify` には含まれない |
| `.github/workflows/autobahn.yml` | `workflow_dispatch`（`full` か `quick` を選ぶ）と週次の schedule だけ。レポートを artifact に上げる |

エコーサーバに必要だったため、`*fastapi.WebSocket` に `ReceiveMessage(ctx) (data []byte, binary bool, err error)` を足した（Starlette の `receive()` に相当。型を問わず次のメッセージを返す）。`ReceiveText` と `ReceiveBytes` は他方の型のメッセージを捨ててエラーにするので、型を決め打ちできないエコーやプロキシには使えない。公開 API の追加なので、レビューと `docs/design/api.md` への反映が要る（§7）。

### 実行時の注意

- **エコーサーバもコンテナで動かす。** 最初はホストでサーバを動かし、コンテナからは `host.docker.internal` で接続していた。Docker Desktop（macOS）ではこの経路が実行中にランダムに止まり、wstest が `Connection to ... failed (User timeout caused connection failure.)` を出して**そこで打ち切る**。打ち切られた位置は実行ごとに違い（6.1.2、9.1.3、9.7.2、12.1.15 などで再現）、サーバのログには何も出ない。サーバ側の不具合ではない。同じバイナリを linux のコンテナに入れ、同じ docker ネットワークでテストスイートと接続すると、517 ケースが一度も切れずに通る。`host.docker.internal` を使う別経路を作らず、スクリプトは常にこの構成で動かす。
- **打ち切りを見逃さない。** wstest は接続に失敗しても終了コード 0 で、そこまでに走ったケースだけの `index.json` を書く。この状態で「全件 OK」と判定しないよう、スクリプトは wstest の出力の `Cases = [...]` から実行すべき件数を数え、`check -expected N` で `index.json` の件数と一致することを確かめる（`check` のテストが件数不足の失敗を押さえている）。
- イメージは linux/amd64 だけで、arm64 のホストではエミュレーションで動く。そのため `full` 仕様は 5〜6 分かかる（ケースの所要時間の合計は 325 秒で、12 と 13 の permessage-deflate が 300 秒弱を占める）。

## 3. 実行環境

| 項目 | 値 |
|---|---|
| 実施日 | 2026-12-24 |
| CPU / OS | Apple M5 Max、macOS 27.2（arm64） |
| Go | go1.26.2 darwin/arm64（サーバは同じソースを `GOOS=linux GOARCH=arm64` でビルド） |
| テストスイート | `crossbario/autobahn-testsuite:latest`（`sha256:b0475418d42a…`、wstest。linux/amd64 のエミュレーション） |
| docker | Docker Desktop 29.9.3 |
| 対象 | 作業ツリー（P9-06 まで。コミット前の変更を含む） |
| サーバの設定 | `uvicorn.Config{LogLevel: "warning", NoAccessLog: true, WSMaxSize: 64 MiB}`。ほかは既定（permessage-deflate 有効、ping 間隔 20 秒） |

`WSMaxSize` を 64 MiB にしたのは、ケース 9 が 16 MiB のメッセージを送るためである（既定の 16 MiB でも通る大きさだが、余裕を持たせた）。

## 4. 結果

`make autobahn`（`full`）の結果:

| グループ | 内容 | ケース数 | OK | NON-STRICT | INFORMATIONAL |
|---|---|---:|---:|---:|---:|
| 1 | Framing | 16 | 16 | 0 | 0 |
| 2 | Pings / Pongs | 11 | 11 | 0 | 0 |
| 3 | Reserved bits | 7 | 5 | 2 | 0 |
| 4 | Opcodes | 10 | 6 | 4 | 0 |
| 5 | Fragmentation | 20 | 19 | 1 | 0 |
| 6 | UTF-8 handling | 145 | 145 | 0 | 0 |
| 7 | Close handling | 37 | 34 | 0 | 3 |
| 9 | Limits / performance（最大 16 MiB） | 54 | 54 | 0 | 0 |
| 10 | Auto-Fragmentation | 1 | 1 | 0 | 0 |
| 12 | WebSocket compression（permessage-deflate、ペイロード） | 90 | 90 | 0 | 0 |
| 13 | WebSocket compression（permessage-deflate、パラメータの組み合わせ） | 126 | 126 | 0 | 0 |
| 合計 | | 517 | 507 | 7 | 3 |

`behaviorClose`（close ハンドシェイクの判定）は、全ケースで OK か INFORMATIONAL だった。`quick` 仕様は 355 ケースで、デコーダの修正の前に実行して OK が 343、NON-STRICT が 9、INFORMATIONAL が 3 だった（修正後に OK になる 6.4.3 と 6.4.4 を含む。`full` と同じケースが対象）。

## 5. NON-STRICT と INFORMATIONAL のケース

Autobahn は NON-STRICT を「RFC の読み方としては正しいが、最も厳格な挙動ではない」、INFORMATIONAL を「仕様が結果を定めない」と説明している。どれも失敗として扱わない。

| ケース | 判定 | 内容と理由 |
|---|---|---|
| 3.2、3.3 | NON-STRICT | 小さい text メッセージのあとに RSV ≠ 0 のフレームを送る。接続は 1002 で閉じる（正しい）が、OK の条件である「最初のメッセージのエコーが届く」前に切れ、エコーは届かなかった |
| 4.1.3、4.1.4、4.2.3、4.2.4 | NON-STRICT | 同じ形で、予約済みの opcode（データ 5・6、制御 11・14 など）を使う。1002 で閉じ、最初のメッセージのエコーは届かない |
| 5.15 | NON-STRICT | 続きの無い continuation フレーム。1002 で閉じる。先行する分割メッセージのエコーは届かない |
| 7.1.6 | INFORMATIONAL | 256 KiB のメッセージの直後に close を送る。close を先に処理し、メッセージのエコーを返さなかった（実装定義と明記されている） |
| 7.13.1、7.13.2 | INFORMATIONAL | 範囲外の close コード（7.13.1 は 5000、7.13.2 は 65535）。仕様は挙動を定めない。サーバは 1002 で閉じた |

3.2 から 5.15 の NON-STRICT は、サーバがプロトコル違反のフレームを読んだ時点で接続を失敗させ、ハンドラがまだ送っていない先行メッセージのエコーを待たないことによる。RFC 6455 §7.1.7 は、違反を検出したらただちに接続を失敗させる（Fail the WebSocket Connection）ことを求めており、先行メッセージの配送は求めていない。

## 6. 再実行の方法

```sh
make autobahn                       # full（5〜6 分。docker が要る）
AUTOBAHN_SPEC=quick make autobahn   # quick（約 3 分）
```

HTML のレポートは `compat/autobahn/reports/clients/index.html`（`AUTOBAHN_REPORTS` で変えられる。`.gitignore` 済み）。環境変数は `scripts/autobahn.sh` の冒頭に書いてある。GitHub Actions では Actions タブの「Autobahn」を `workflow_dispatch` で実行する（週次の schedule でも走る）。

## 7. 補足と引き継ぎ

- `WebSocket.ReceiveMessage` は公開 API の追加である。`docs/design/api.md` への記載（WebSocket の節）と、`examples/` に使う例を入れるかの判断をオーケストレータにお願いする。`tools/facadegen/surface.txt` には 1 行を足してあり、`go run ./tools/facadegen` の出力と一致することを確かめた。
- 6.4.3 と 6.4.4 は、最初の実行では NON-STRICT だった。原因は `internal/wsproto/decoder.go` の `readPayload` が、フレームのペイロード（最大 1 MiB ずつ）を `io.ReadFull` で読み切ってから UTF-8 を検証していたことで、1 つのフレームを分割して送るクライアントの 2 つめの断片（不正なバイト列）に、残りが届くまで反応しなかった。text フレーム（圧縮なし）では、届いた分ごとに読んで検証するようにした（`TestDecoderUTF8FailsFastInsideFrame`。修正を外すと失敗する）。`FuzzDecoder` ほか wsproto の fuzz を各 5 秒回し、`go test -race ./internal/wsproto` が通ることを確かめた。このデコーダの変更はレビューの対象にしてほしい。
