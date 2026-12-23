# ベンチマーク

基盤（`schema`、`internal/routing`、`internal/jsonx`、`internal/multipart`、`internal/wsproto`、レスポンスの書き出しなど）のベンチマークの一覧、計測方法、ベースラインを記録する。
性能の主張は必ずここに記録した計測結果を根拠にする（CLAUDE.md §14）。**同条件の比較結果がないものは、「X 倍速い」と書かない。**

関連: PLAN の P1-13（本書）、P13-01（FastAPI との比較実行）、P13-02（プロファイリングと最適化）。

## 1. 計測環境

ベースラインはこの環境で取った。数値を引用するときは、環境が違えば絶対値は変わることを前提にする。

| 項目 | 値 |
|---|---|
| CPU | Apple M5 Max（18 コア） |
| OS | macOS 27.2.1（Darwin 27.2.0、arm64） |
| Go | go1.26.2 darwin/arm64 |
| `GOMAXPROCS` | 18（既定。ベンチ名の `-18` サフィックス） |
| 対象のコミット | `f7964e1`（`git archive HEAD` で取り出した作業ツリー。他タスクの未コミット変更を含まない）に、本タスクで追加した `*_bench_test.go` を加えたもの |
| コマンド | `go test -p 1 -run='^$' -bench=. -benchmem -benchtime=500ms -count=5 ./...`（結果は中央値） |
| 計測時のマシン負荷 | **静かではなかった。** load average は開始時 28、終了時 14（18 コア）。他のエージェントが並行してビルドとテストを行っていた |

負荷が高い環境で取ったので、**絶対値は静かな環境より悪い側（遅い側）に寄っている可能性が高い。** 実際、別の時間帯に短く（`-benchtime=100x`）回した試走では、`BenchmarkDecodeBody/items=10/schema` が 10.3 µs で、ベースラインの中央値 18.8 µs の約半分だった。同じコード、同じマシンで、時間帯によってこれだけ違う。
`min..max` の幅が広い行はノイズが大きいので、その行の数値の差を根拠にしない。
リリース前やベンチを根拠にした最適化の判断では、静かなマシンで取り直す。

## 2. 再現方法

```sh
make bench                      # 全パッケージを 1 回ずつ（既定の -benchtime=1s）。約 4〜5 分
go test -run='^$' -bench=. -benchmem -benchtime=100x ./...   # 全ベンチが動くことの確認だけ。約 15 秒

# 1 パッケージを複数回回して中央値を出す（benchstat が無くてもよい）
go test -run='^$' -bench=. -benchmem -count=6 ./schema/ > /tmp/schema.txt
go run ./tools/bench/benchmedian /tmp/schema.txt

# benchstat がある場合の比較（変更前後）
benchstat old.txt new.txt
```

- ベンチは `b.Loop()` で書き、`-benchmem` で B/op と allocs/op を出す。
- ベンチを比較するときは、**同じマシンで、他のビルドやテストが走っていない状態で、`-count=5` 以上**にする。単発の値は使わない。
- `tools/bench/benchmedian` は中央値と min..max を Markdown の表にする（`go test -bench` の出力、複数ファイルまたは標準入力）。
- この環境には `benchstat`、`wrk`、`hey`、`oha` は入っていない（`uv` は入っている）。

## 3. ベンチの一覧

「比較」の列は、同じファイルの中に参照用の `encoding/json` のケースがあるかを示す。**それは目安であって、同条件の比較ではない**（5 節）。

### 3.1 schema（デコード、検証、エンコード）

| ベンチ | 測るもの | 比較 |
|---|---|---|
| `BenchmarkDecode`（`decode_bench_test.go`） | `items` = 1 / 100 の body を、値の木からの代入（`tree`）と、パース込み（`parse+decode`）で | 有 |
| `BenchmarkDecodeErrors` | 全フィールドが不正な body の検証エラー収集 | |
| `BenchmarkDecodeScalarList` | `[]int32` 1000 要素 | |
| `BenchmarkDecodeBody`（`decode_shapes_bench_test.go`、P1-13 で追加） | small（3 フィールド）、`items` = 10 / 1000、ネスト深さ 4 / 16 | 有 |
| `BenchmarkDecodeArray`（同上、追加） | `[]int` `[]float64` `[]string` `[]struct`（各 100 / 1000 要素） | 有 |
| `BenchmarkDecodeMap`（同上、追加） | `map[string]int`（10 / 100 キー）、`map[string]any` | 有 |
| `BenchmarkDecodeParallel`（同上、追加） | 中規模 body を GOMAXPROCS 個の goroutine で同時にデコード | |
| `BenchmarkEncodeStruct`（`encode_bench_test.go`） | 典型的なレスポンス（ネスト、10 件のリスト、time、map）。`Encoder` / `AppendJSON` / `AppendJSONable` | 有 |
| `BenchmarkEncodeScalars` / `EncodeMapAny` / `EncodeFloats` / `EncodeExclude` | スカラーのみ、`map[string]any`、`[]float64` 100 件、`exclude` 指定付き | 有（`Exclude` を除く） |
| `BenchmarkEncodeList`（`encode_shapes_bench_test.go`、追加） | レスポンスモデルのリスト 10 / 100 / 1000 件 | 有 |
| `BenchmarkEncodeParallel`（同上、追加） | 1 件のエンコードを同時に | |
| `BenchmarkLax*`（`lax_bench_test.go`） | 文字列から int / bool / float / UUID / datetime / duration などへの lax 変換（クエリ・パス・ヘッダ用） | |
| `BenchmarkCompileHit` / `CompileHitParallel` / `CompileMiss` | 型のコンパイル結果のキャッシュ（ヒット、並行ヒット、ミス） | |

制約検証つきのデコード（`gt`、`min_length` など。P1-05）は、本書のベースラインに**含まれていない**。計測した時点で P1-05 は未コミットだった（作業ツリーに `schema/constraint_bench_test.go` があるが、ベースラインの対象外）。コミット後に 6 節の手順で追記する。

### 3.2 internal/routing（ルーティング）

| ベンチ | 測るもの |
|---|---|
| `BenchmarkMatchStatic` / `MatchOneParam` / `MatchMultiParamSegment` / `MatchPathParam` / `MatchMiss` / `MatchHost` | 1 パターンの `Match`（静的、`{id:int}`、`{y}-{m}-{d}`、`{p:path}`、不一致、ホスト） |
| `BenchmarkCompile` | パターンのコンパイル |
| `BenchmarkTableLookup`（`bench_test.go`） | 31 / 301 / 3001 ルートの `Table.Lookup`（パラメータ付き hit、catch-all、405） |
| `BenchmarkTableLookupSharedPrefix`（`table_bench_test.go`、P1-13 で追加） | 100 / 1000 / 10000 ルート。全ルートが `/api/v1/` 配下。静的の先頭と末尾、パラメータ、404、405 |
| `BenchmarkTableLookupFlat`（同上、追加） | 100 / 1000 / 10000 ルート。先頭セグメントが全て異なる。静的、パラメータ、404 |
| `BenchmarkTableLookupParallel`（同上、追加） | 1000 ルートのテーブルを同時に引く |
| `BenchmarkMatchAttacks`（`budget_test.go`） | 病的なパターンと入力（ReDoS 相当）での `Match` の上限 |

### 3.3 その他のパッケージ（既存。P1-13 では追加していない）

| パッケージ | ベンチ | 測るもの |
|---|---|---|
| `internal/jsonx` | `Marshal` `MarshalStd` `AppendMarshal` `AppendString` `AppendPyFloat` `ObjectMarshal` `Parse` `ParseStd` `ParseOrdered` `Valid` `StripNulls` `StripNullsLarge` `ParseHugeInt` | JSON の符号化・解析の部品。約 200 バイトの文書 |
| `internal/jsonx`（`size_bench_test.go`、追加） | `ParseSized` `MarshalSized` | 1 / 100 / 1000 件の文書での `Parse` / `ParseOrdered` / `Marshal` |
| `internal/multipart` | `Multipart*` `URLEncoded1000Fields` `HeaderDribble` | 8 MiB ファイル、512 KiB のメモリ内、小フィールド 1000 個、1 バイトずつ届くヘッダ |
| `internal/wsproto` | `DecodeText` `MaskBytes` `WriteMessage` `DeflateEncode/Decode/NewClose` | フレームのデコード、マスク、書き込み、permessage-deflate |
| `internal/reflectx` | `BuildPlan` `PlanOfCached` `ParseFieldTags` `FuncOf` `SnakeCase` `Title` `UniqueID` | 起動時の解析とその結果のキャッシュ引き |
| `internal/urlx` `internal/respx` | `FromScopeHostHeader` `ParseQSL` `QuoteLocation` `CookieAppend` | URL とクエリ文字列、Location、Set-Cookie の組み立て |
| `openapi` | `DocumentAppendJSON` `DocumentUnmarshal` | 100 パス、50 スキーマの文書 |
| `settings` | `ParseDotenv` `Load` | 設定の読み込み |
| ルート（`fastapi`） | `ServeHTTPStack` `ServeHTTPTerminal` | `App.ServeHTTP` の骨格（ミドルウェア 0 / 5 個） |
| 〃 | `Dispatch` `Dispatcher` `DispatcherFreshRequest` | 150 ルートの App に通すリクエスト（静的、パラメータ、404、405、redirect_slashes） |
| 〃 | `Request*` `Headers*` `QueryParams*` `ParseQueryParams` | `Request` と `Headers` / `QueryParams` の主要メソッド |
| 〃 | `ResponseWrite` `JSONResponseWrite` `RedirectResponseWrite` `SetCookie` `StreamingResponse` `FileResponse*` `UploadFileWriteMemory` | レスポンスの書き出し。`FileResponseServer` だけは loopback の HTTP サーバを使う |

**整理の結果（P1-13）**: 同じものを測る重複は見つからなかった。`schema.BenchmarkDecode` は固定サイズ（1 / 100 件）、追加した `BenchmarkDecodeBody` は形（small / ネスト / 大）とサイズ（10 / 1000 件）の違いを測るので、役割は重ならない。`Table.Lookup` も同様に、既存のものは「3 ルートずつ + catch-all」、追加したものは「ちょうど 100 / 1000 / 10000 ルート、catch-all なし」である。欠けていた「ルート数 10000」「`[]struct` の配列」「リストのエンコード」「並行実行」を足した。

## 4. ベースライン（要点）

詳細な全行は 8 節に付ける。ここでは意味のある読み取りだけを挙げる。**以下はすべて 1 節の環境と負荷での値である。**

### 4.1 ルーティング

- `Table.Lookup` は **ルート数にほぼ依存しない。** 共有プレフィックスのテーブルで、静的ルートの末尾が 100 ルートで約 56 ns、10000 ルートで約 91 ns（`min..max` が広く、差は 2 倍以内）。先頭セグメントが全て異なるテーブルでは、100 / 1000 / 10000 のいずれも静的で 49〜88 ns、パラメータ付きで 51〜61 ns。404 は約 20 ns。**全て 0 B/op、0 allocs/op。**
- 単一パターンの `Match` は、静的 5.3 ns、`{id:int}` 27.9 ns、`{p:path}` 30.4 ns、1 セグメントに複数パラメータ（`{y}-{m}-{d}`）173 ns。
- 並行の `Table.Lookup`（`BenchmarkTableLookupParallel`）は 11.5 ns/op。逐次の同種の引き（約 95〜210 ns）より小さく、ロックなしで並行に引けている（ns/op は 1 操作あたりの壁時計時間なので、並行では小さくなる）。
- 参考: Starlette は全ルートを先頭から順に試す（O(ルート数)）。Go の表はそうなっていないが、**同条件の Python の数値は未計測**なので、倍率は書かない。

### 4.2 デコード

`encoding/json` のケースは「検証もエラー収集もしない」ので、同条件ではない。**速いか遅いかの結論にはしない。** 見るのは allocs/op の水準である。

| ケース | schema ns/op | allocs/op | encoding/json ns/op | allocs/op |
|---|---:|---:|---:|---:|
| small（3 フィールド） | 961 | 19 | 857 | 6 |
| `items`=10 | 18840 | 359 | 17391 | 65 |
| `items`=1000 | 1696857 | 33779 | 1535010 | 5021 |
| `[]int` 1000 | 55100 | 761 | 89568 | 15 |
| `[]float64` 1000 | 85064 | 1017 | 117427 | 15 |
| `[]string` 1000 | 83100 | 2017 | 130623 | 1014 |
| `[]struct` 1000 | 651481 | 16018 | 555777 | 1017 |
| ネスト深さ 16 | 14067 | 262 | 9968 | 44 |

- 構造体を含むデコードは、**要素ごとに十数個の allocation** をしている（`[]struct` 1000 要素で 16018、1 要素あたり約 16）。値の木を作ってから（`ParseJSON`）代入する（`Validate`）2 パス方式のためで、`BenchmarkDecode/tree/items=100`（木からの代入のみ）が 307 allocs、`parse+decode` が 3332 allocs なので、allocation の大半はパース側である。PLAN の P13-02（デコーダの単一パス化を含む最適化）の対象。
- スカラーの配列は、`encoding/json` より速く見える（`[]int` 1000 で 55 µs 対 90 µs）が、同条件ではない。
- 並行（`BenchmarkDecodeParallel`）は 7427 ns/op。同じ body の逐次（`items=10`、18840 ns/op）の約 2.5 倍のスループット。**18 コアに対してこの伸びは小さい**が、計測時にマシン自体が飽和していたうえ、allocation が多く GC が律速している可能性が高い。静かなマシンで取り直し、P13-02 の後に再評価する。

### 4.3 エンコード

| ケース | schema ns/op | allocs/op | encoding/json ns/op | allocs/op |
|---|---:|---:|---:|---:|
| 典型的なレスポンス 1 件（`Encoder`） | 1975 | 1 | 2899 | 10 |
| リスト 100 件 | 191413 | 1 | 254400 | 802 |
| リスト 1000 件 | 2135599 | 1 | 2771318 | 8003 |
| `map[string]any`（20 キー） | 5664 | 0 | 7052 | 42 |

- `Encoder.Append` は、再利用するバッファに追記するので、**リストの大きさによらず 1 allocation 以下**。
- `encoding/json` との差は、出力の違い（時刻の `Z`、浮動小数の書式、nil スライスの `[]`）とバッファの扱いの違いを含むので、**速度比は主張しない。**
- 並行（`BenchmarkEncodeParallel`）は 313 ns/op。逐次（1975 ns/op）の約 6 倍のスループット。

### 4.4 JSON プリミティブ（`internal/jsonx`）

- `Parse` は約 200 バイトの文書で 1684 ns、1000 件の配列（約 78 KB）で 975 µs（約 80 MB/s）。
- `ParseOrdered`（キー順を保つ）は `Parse` より約 30% 遅く、allocation も多い（1000 件で 29762 対 22761）。順序が必要な箇所（OpenAPI の読み込みなど）だけで使う。
- `AppendMarshal` は 0 allocs。

### 4.5 リクエストとレスポンス（ルートパッケージ）

- ルータ込みの `Dispatcher` は、静的ヒットで 90.8 ns、0 allocs、パラメータ付きで 193 ns、0 allocs。`App.ServeHTTP` の全層（server-error 層、connInfo、ルータ）を通すと、静的ヒットで 567 ns、3 allocs、パラメータ付きで 887 ns、5 allocs（`BenchmarkDispatch`）。
- `JSONResponse.WriteResponse` は 537 ns、3 allocs（`BenchmarkJSONResponseWrite`）。
- `BenchmarkRequestBodyBytes`（2 KiB の body）は 2879 ns、14 allocs、7.5 KB/op と、このグループでは重い。`Request` の他のメソッドは 190〜580 ns、2〜3 allocs。

### 4.6 注意が必要な値

- `BenchmarkParseHugeInt`（約 6.4 ms）と `BenchmarkMatchAttacks/regex-adjacent-literal` と `adjacent-int`（約 10 ms）は、**上限を測る敵対的入力**のベンチである。通常の入力の値ではない。これらが ms 単位でも上限内に収まっていることの確認用。
- `BenchmarkFileResponse*` は実ファイルの I/O を含むので、ディスクの状態に左右される（`min..max` が広い）。

## 5. 数値の読み方と注意

1. **ノイズ。** 共有マシンでは、他プロセスの負荷で数値が最大で 2 倍ほど揺れる。`min..max` の幅を見て、幅が中央値の 30% を超える行は傾向としてだけ読む。
2. **単発の値を信じない。** 変更の前後を比べるときは、同じ条件で `-count=5` 以上、中央値（または `benchstat`）で比べる。
3. **`encoding/json` は目安。** 同じファイルの `encoding/json` のケースは、検証、エラー収集、出力形式（時刻、浮動小数、nil スライス）が違うため、同条件の比較ではない。ここから「X 倍速い」とは言わない。許されるのは「allocs/op の水準を知る」「回帰を検知する」用途だけである。
4. **allocs/op と B/op は安定している。** ノイズの影響を受けにくいので、最適化の判断はまずここを見る。
5. **ns/op は 1 操作の壁時計時間。** `RunParallel` のベンチは、同時に走らせた全体のスループットを 1 操作あたりに割った値になる。逐次のベンチと直接は比べられない（スループットの伸びの目安としてだけ使う）。
6. **ホットパスは反射を最小にする方針だが、現状のエンコードは反射を使う**（`schema.AppendJSON` の Performance の節を参照）。数値は現状の実装のものである。最適化後の値と区別するため、最適化のタスク（P13-02 ほか）の前後で本書を更新する。
7. **Go の GC。** allocs/op が多いベンチは、`GOGC` や並行度で結果が変わる。本書の値は既定の `GOGC=100`。

## 6. 更新の手順

1. 静かなマシンで（`uptime` の load average が低いことを確認する）、`go test -p 1 -run='^$' -bench=. -benchmem -benchtime=500ms -count=5 ./... > bench.txt`。`-p 1` はパッケージ間の干渉を避けるため。
2. `go run ./tools/bench/benchmedian bench.txt` の出力を 8 節に貼り、1 節の環境（コミット、load average）を更新する。
3. 4 節の要点は、8 節の数値と食い違わないように直す。
4. P1-05 のコミット後は、`BenchmarkConstraintDecode` などの制約つきデコードを 3.1 節の表に加え、`decode+validate` の行を 4.2 節に足す。

## 7. FastAPI（Python）との比較

**まだ計測していない。したがって、本書には「FastAPI より X 倍速い」という記述は 1 つもない。**

比較の足場は `tools/bench/` にある。

| 部品 | 内容 |
|---|---|
| `tools/bench/python/` | 比較対象の Python アプリ（`app.py`）と、uv で固定した環境（`pyproject.toml`、`uv.lock`。fastapi 0.168.4、starlette 1.10.0、pydantic 2.14.4、`uvicorn[standard]`） |
| `tools/bench/run.sh` | サーバを起動し、5 つのシナリオ（`health`、`item-get`、`items-list-100`、`item-create`、`item-422`）に負荷をかけ、JSON を `.harness/bench/<日時>/` に書く。Go 側は環境変数 `GO_SERVER_CMD` で指定する |
| `tools/bench/loadgen/` | `wrk` / `hey` / `oha` が無い環境のための、標準ライブラリだけの負荷ジェネレータ（closed-loop）。RPS と p50 / p90 / p99 を JSON で出す |
| `tools/bench/README.md` | エンドポイントの仕様（Go 側が満たすべきもの）、実行手順、公平な比較の条件 |

状況:

- Python 側は、`tools/bench/run.sh python` で動くことを確認した（uv で環境を作成し、5 つのシナリオが応答する。Python 3.13.6、fastapi 0.168.4、uvicorn 0.58.0）。**ただし、混んだマシンで短時間（8 接続、1 秒）流しただけなので、その数値は本書に載せない。**
- Go 側のサーバは未実装（P13-01 で作る）。P13-01 が定めるシナリオ（hello、パス / クエリの検証、ネストした body、DI 3 段、JSONL、静的ファイル）のうち、`tools/bench` が用意したのは最初の 3 つ相当だけで、DI 3 段、JSONL、静的ファイルは P13-01 で足す。`run.sh go` と `run.sh both` は、`GO_SERVER_CMD` が無いと拒否する。
- 比較を実行するときの条件（`tools/bench/README.md` にも書いた）: 同じマシンで 2 つのサーバを順に動かす。Python に与えるワーカー数（`WORKERS`）と Go の使うコア数を揃えて、結果に明記する。接続数と keep-alive の扱いを揃える。繰り返して中央値を取る。`loadgen` は closed-loop なので、p99 は「その同時接続数での値」としてだけ引用する。
- この環境（macOS、混んだ共有マシン）では、比較の絶対値に意味のある数字は得られない。P13-01 では静かな Linux マシンで取ることを推奨する。

## 8. 全ベンチの結果（中央値）

1 節の環境での全行。`runs` は `-count`、`min..max` は ns/op の最小と最大、`B/op` と `allocs/op` は中央値。ルートの `fastapi` パッケージのうち `BenchmarkFileResponse*` などの行は、ディスクと loopback の影響を受ける。

### github.com/shibuiwilliam/fastapi-go

| benchmark | runs | ns/op (median) | min..max | B/op | allocs/op |
|---|---:|---:|---:|---:|---:|
| BenchmarkServeHTTPStack/middlewares=0 | 5 | 608 | 554..648 | 705 | 6 |
| BenchmarkServeHTTPStack/middlewares=5 | 5 | 622 | 584..681 | 705 | 6 |
| BenchmarkServeHTTPTerminal | 5 | 316 | 304..340 | 656 | 3 |
| BenchmarkHeadersGet | 5 | 31.4 | 29.4..36.5 | 0 | 0 |
| BenchmarkHeadersFromHTTP | 5 | 998 | 944..1214 | 424 | 2 |
| BenchmarkQueryParamsGet | 5 | 8.88 | 8.53..9.01 | 0 | 0 |
| BenchmarkParseQueryParams | 5 | 709 | 611..772 | 512 | 6 |
| BenchmarkDispatch/static_hit | 5 | 567 | 478..590 | 657 | 3 |
| BenchmarkDispatch/param_hit | 5 | 887 | 814..972 | 994 | 5 |
| BenchmarkDispatch/405 | 5 | 952 | 835..974 | 705 | 6 |
| BenchmarkDispatch/404 | 5 | 745 | 636..808 | 705 | 6 |
| BenchmarkDispatch/redirect_slashes | 5 | 990 | 793..1652 | 753 | 8 |
| BenchmarkDispatcher/static_hit | 5 | 90.8 | 86.1..92.3 | 0 | 0 |
| BenchmarkDispatcher/param_hit | 5 | 193 | 180..292 | 0 | 0 |
| BenchmarkDispatcher/404 | 5 | 314 | 304..364 | 48 | 3 |
| BenchmarkDispatcherFreshRequest | 5 | 760 | 705..924 | 993 | 5 |
| BenchmarkRequestAbsoluteURL | 5 | 187 | 166..200 | 112 | 3 |
| BenchmarkRequestHeadersLookup | 5 | 582 | 565..967 | 328 | 2 |
| BenchmarkRequestBodyBytes | 5 | 2879 | 2754..3171 | 7526 | 14 |
| BenchmarkRequestCookieMap | 5 | 522 | 476..638 | 432 | 3 |
| BenchmarkFileResponseSmall | 5 | 522705 | 473490..644113 | 897 | 20 |
| BenchmarkFileResponseLarge | 5 | 4401353 | 3736656..6307458 | 1794 | 18 |
| BenchmarkFileResponseRange | 5 | 739504 | 667614..1000616 | 1378 | 38 |
| BenchmarkFileResponseServer | 5 | 12004815 | 10511610..12421365 | 11366 | 95 |
| BenchmarkStreamingResponse | 5 | 67103 | 63951..70664 | 131499 | 23 |
| BenchmarkResponseWrite | 5 | 195 | 184..211 | 32 | 2 |
| BenchmarkJSONResponseWrite | 5 | 537 | 501..579 | 80 | 3 |
| BenchmarkRedirectResponseWrite | 5 | 252 | 216..316 | 56 | 3 |
| BenchmarkSetCookie | 5 | 461 | 385..503 | 480 | 4 |
| BenchmarkUploadFileWriteMemory | 5 | 27122 | 23159..38883 | 127090 | 6 |

### github.com/shibuiwilliam/fastapi-go/internal/jsonx

| benchmark | runs | ns/op (median) | min..max | B/op | allocs/op |
|---|---:|---:|---:|---:|---:|
| BenchmarkMarshal | 5 | 389 | 335..405 | 80 | 1 |
| BenchmarkMarshalStd | 5 | 319 | 311..338 | 96 | 1 |
| BenchmarkAppendMarshal | 5 | 282 | 257..299 | 0 | 0 |
| BenchmarkAppendString | 5 | 300 | 268..306 | 0 | 0 |
| BenchmarkAppendPyFloat | 5 | 60.2 | 57.0..60.9 | 0 | 0 |
| BenchmarkObjectMarshal | 5 | 2036 | 1909..2102 | 0 | 0 |
| BenchmarkParse | 5 | 1684 | 1663..1784 | 1712 | 46 |
| BenchmarkParseStd | 5 | 2554 | 2414..2826 | 1744 | 43 |
| BenchmarkParseOrdered | 5 | 1970 | 1612..2000 | 1632 | 59 |
| BenchmarkValid | 5 | 409 | 390..441 | 64 | 1 |
| BenchmarkStripNulls | 5 | 1444 | 1194..1653 | 1504 | 3 |
| BenchmarkStripNullsLarge | 5 | 6009 | 5755..6181 | 2752 | 3 |
| BenchmarkParseHugeInt | 5 | 6433327 | 6116581..6612656 | 64 | 1 |
| BenchmarkParseSized/items=1/jsonx | 5 | 1250 | 1148..1353 | 1120 | 29 |
| BenchmarkParseSized/items=1/ordered | 5 | 1301 | 1266..1387 | 1088 | 37 |
| BenchmarkParseSized/items=1/encoding-json | 5 | 1941 | 1872..2023 | 1184 | 28 |
| BenchmarkParseSized/items=100/jsonx | 5 | 98490 | 87450..108299 | 71306 | 2214 |
| BenchmarkParseSized/items=100/ordered | 5 | 149427 | 125552..153429 | 91868 | 2915 |
| BenchmarkParseSized/items=100/encoding-json | 5 | 131681 | 113821..133821 | 64970 | 2006 |
| BenchmarkParseSized/items=1000/jsonx | 5 | 974930 | 820628..1247759 | 705594 | 22761 |
| BenchmarkParseSized/items=1000/ordered | 5 | 1273206 | 1220730..1292461 | 913365 | 29762 |
| BenchmarkParseSized/items=1000/encoding-json | 5 | 1308912 | 1278132..1370488 | 635707 | 20009 |
| BenchmarkMarshalSized/items=1/jsonx | 5 | 381 | 368..386 | 0 | 0 |
| BenchmarkMarshalSized/items=1/encoding-json | 5 | 382 | 380..396 | 96 | 1 |
| BenchmarkMarshalSized/items=100/jsonx | 5 | 28063 | 27620..28434 | 1 | 0 |
| BenchmarkMarshalSized/items=100/encoding-json | 5 | 31714 | 30122..43865 | 9738 | 1 |
| BenchmarkMarshalSized/items=1000/jsonx | 5 | 324789 | 302924..354099 | 82605 | 3 |
| BenchmarkMarshalSized/items=1000/encoding-json | 5 | 291180 | 251570..312842 | 98514 | 1 |

### github.com/shibuiwilliam/fastapi-go/internal/multipart

| benchmark | runs | ns/op (median) | min..max | B/op | allocs/op |
|---|---:|---:|---:|---:|---:|
| BenchmarkMultipartFile8MiB | 5 | 7192989 | 6417755..7483451 | 3116561 | 40 |
| BenchmarkMultipartFile512KiBInMemory | 5 | 542661 | 516669..557108 | 2068670 | 33 |
| BenchmarkMultipart1000SmallFields | 5 | 939586 | 899979..1107727 | 794525 | 13023 |
| BenchmarkMultipartOneField | 5 | 1675 | 1562..2314 | 1423 | 23 |
| BenchmarkURLEncoded1000Fields | 5 | 151570 | 145918..191619 | 113971 | 2016 |
| BenchmarkHeaderDribble | 5 | 116579 | 111982..123539 | 33520 | 33 |

### github.com/shibuiwilliam/fastapi-go/internal/reflectx

| benchmark | runs | ns/op (median) | min..max | B/op | allocs/op |
|---|---:|---:|---:|---:|---:|
| BenchmarkBuildPlan | 5 | 11867 | 10894..16112 | 25040 | 59 |
| BenchmarkPlanOfCached | 5 | 12.6 | 12.1..12.8 | 0 | 0 |
| BenchmarkFuncOf | 5 | 406 | 397..466 | 264 | 3 |
| BenchmarkSnakeCase | 5 | 227 | 223..234 | 32 | 1 |
| BenchmarkTitle | 5 | 403 | 387..421 | 144 | 2 |
| BenchmarkUniqueID | 5 | 276 | 269..286 | 72 | 3 |
| BenchmarkParseFieldTags | 5 | 4513 | 3801..5876 | 4792 | 64 |

### github.com/shibuiwilliam/fastapi-go/internal/respx

| benchmark | runs | ns/op (median) | min..max | B/op | allocs/op |
|---|---:|---:|---:|---:|---:|
| BenchmarkQuoteLocation | 5 | 113 | 112..140 | 96 | 2 |
| BenchmarkCookieAppend | 5 | 60.3 | 59.5..62.4 | 0 | 0 |

### github.com/shibuiwilliam/fastapi-go/internal/routing

| benchmark | runs | ns/op (median) | min..max | B/op | allocs/op |
|---|---:|---:|---:|---:|---:|
| BenchmarkMatchStatic | 5 | 5.30 | 5.17..5.34 | 0 | 0 |
| BenchmarkMatchOneParam | 5 | 27.9 | 27.2..29.0 | 0 | 0 |
| BenchmarkMatchMultiParamSegment | 5 | 173 | 169..180 | 0 | 0 |
| BenchmarkMatchPathParam | 5 | 30.4 | 29.2..33.3 | 0 | 0 |
| BenchmarkMatchMiss | 5 | 52.3 | 51.5..58.2 | 0 | 0 |
| BenchmarkMatchHost | 5 | 144 | 132..165 | 0 | 0 |
| BenchmarkTableLookup/routes=31/hit-param | 5 | 145 | 138..164 | 0 | 0 |
| BenchmarkTableLookup/routes=31/catch-all | 5 | 51.0 | 47.9..62.4 | 0 | 0 |
| BenchmarkTableLookup/routes=31/partial | 5 | 132 | 121..135 | 0 | 0 |
| BenchmarkTableLookup/routes=301/hit-param | 5 | 158 | 149..168 | 0 | 0 |
| BenchmarkTableLookup/routes=301/catch-all | 5 | 59.6 | 57.4..60.6 | 0 | 0 |
| BenchmarkTableLookup/routes=301/partial | 5 | 123 | 117..129 | 0 | 0 |
| BenchmarkTableLookup/routes=3001/hit-param | 5 | 156 | 132..168 | 0 | 0 |
| BenchmarkTableLookup/routes=3001/catch-all | 5 | 61.8 | 58.7..63.0 | 0 | 0 |
| BenchmarkTableLookup/routes=3001/partial | 5 | 130 | 120..138 | 0 | 0 |
| BenchmarkCompile | 5 | 1285 | 1151..1427 | 1416 | 19 |
| BenchmarkMatchAttacks/regex-adjacent-literal | 5 | 10379071 | 9916463..11479949 | 50 | 0 |
| BenchmarkMatchAttacks/adjacent-int | 5 | 9813942 | 8187090..9963108 | 1 | 0 |
| BenchmarkMatchAttacks/three-path | 5 | 109873 | 104588..127557 | 0 | 0 |
| BenchmarkMatchAttacks/five-str | 5 | 2590912 | 2576114..2855013 | 2 | 0 |
| BenchmarkMatchAttacks/path-dash | 5 | 4630048 | 4345653..4720301 | 3 | 0 |
| BenchmarkMatchAttacks/float-adjacent | 5 | 42.2 | 36.8..47.0 | 0 | 0 |
| BenchmarkMatchAttacks/regex-middle | 5 | 40484 | 38823..42860 | 0 | 0 |
| BenchmarkMatchAttacks/regex-long-literal | 5 | 46773 | 46514..48686 | 0 | 0 |
| BenchmarkTableLookupSharedPrefix/routes=100/static-first | 5 | 63.5 | 62.0..69.7 | 0 | 0 |
| BenchmarkTableLookupSharedPrefix/routes=100/static-last | 5 | 56.1 | 49.5..57.9 | 0 | 0 |
| BenchmarkTableLookupSharedPrefix/routes=100/param-last | 5 | 95.3 | 87.0..99.3 | 0 | 0 |
| BenchmarkTableLookupSharedPrefix/routes=100/miss-404 | 5 | 49.9 | 49.3..52.4 | 0 | 0 |
| BenchmarkTableLookupSharedPrefix/routes=100/wrong-method-405 | 5 | 75.5 | 74.5..79.8 | 0 | 0 |
| BenchmarkTableLookupSharedPrefix/routes=1000/static-first | 5 | 63.3 | 62.1..66.0 | 0 | 0 |
| BenchmarkTableLookupSharedPrefix/routes=1000/static-last | 5 | 63.4 | 62.4..65.5 | 0 | 0 |
| BenchmarkTableLookupSharedPrefix/routes=1000/param-last | 5 | 212 | 183..313 | 0 | 0 |
| BenchmarkTableLookupSharedPrefix/routes=1000/miss-404 | 5 | 117 | 92.5..158 | 0 | 0 |
| BenchmarkTableLookupSharedPrefix/routes=1000/wrong-method-405 | 5 | 136 | 124..170 | 0 | 0 |
| BenchmarkTableLookupSharedPrefix/routes=10000/static-first | 5 | 99.6 | 61.8..141 | 0 | 0 |
| BenchmarkTableLookupSharedPrefix/routes=10000/static-last | 5 | 91.2 | 70.2..110 | 0 | 0 |
| BenchmarkTableLookupSharedPrefix/routes=10000/param-last | 5 | 172 | 153..268 | 0 | 0 |
| BenchmarkTableLookupSharedPrefix/routes=10000/miss-404 | 5 | 101 | 79.0..110 | 0 | 0 |
| BenchmarkTableLookupSharedPrefix/routes=10000/wrong-method-405 | 5 | 128 | 109..159 | 0 | 0 |
| BenchmarkTableLookupFlat/routes=100/static-last | 5 | 87.6 | 48.2..100 | 0 | 0 |
| BenchmarkTableLookupFlat/routes=100/param-last | 5 | 51.3 | 48.1..52.9 | 0 | 0 |
| BenchmarkTableLookupFlat/routes=100/miss-404 | 5 | 23.3 | 19.1..24.5 | 0 | 0 |
| BenchmarkTableLookupFlat/routes=1000/static-last | 5 | 54.3 | 54.1..64.3 | 0 | 0 |
| BenchmarkTableLookupFlat/routes=1000/param-last | 5 | 57.7 | 55.8..67.5 | 0 | 0 |
| BenchmarkTableLookupFlat/routes=1000/miss-404 | 5 | 20.4 | 20.0..20.6 | 0 | 0 |
| BenchmarkTableLookupFlat/routes=10000/static-last | 5 | 48.8 | 42.5..54.8 | 0 | 0 |
| BenchmarkTableLookupFlat/routes=10000/param-last | 5 | 60.6 | 59.9..67.3 | 0 | 0 |
| BenchmarkTableLookupFlat/routes=10000/miss-404 | 5 | 21.1 | 20.4..24.1 | 0 | 0 |
| BenchmarkTableLookupParallel | 5 | 11.5 | 10.8..14.4 | 0 | 0 |

### github.com/shibuiwilliam/fastapi-go/internal/urlx

| benchmark | runs | ns/op (median) | min..max | B/op | allocs/op |
|---|---:|---:|---:|---:|---:|
| BenchmarkFromScopeHostHeader | 5 | 171 | 160..186 | 112 | 3 |
| BenchmarkParseQSL | 5 | 244 | 217..253 | 32 | 2 |

### github.com/shibuiwilliam/fastapi-go/internal/wsproto

| benchmark | runs | ns/op (median) | min..max | B/op | allocs/op |
|---|---:|---:|---:|---:|---:|
| BenchmarkDecodeText | 5 | 422297 | 367560..484983 | 580277 | 1003 |
| BenchmarkMaskBytes | 5 | 528 | 503..585 | 0 | 0 |
| BenchmarkWriteMessage | 5 | 1428 | 1361..1475 | 592 | 2 |
| BenchmarkDeflateEncode/1KiB-json/takeover | 5 | 4311 | 3914..4372 | 5 | 0 |
| BenchmarkDeflateEncode/1KiB-json/no-takeover | 5 | 24853 | 24468..27430 | 32 | 0 |
| BenchmarkDeflateEncode/64KiB/takeover | 5 | 179125 | 161835..190686 | 219 | 0 |
| BenchmarkDeflateEncode/64KiB/no-takeover | 5 | 211186 | 185267..229226 | 263 | 0 |
| BenchmarkDeflateDecode/1KiB-json/takeover | 5 | 3922 | 2728..4566 | 2820 | 3 |
| BenchmarkDeflateDecode/1KiB-json/no-takeover | 5 | 1954 | 1800..2000 | 2819 | 3 |
| BenchmarkDeflateDecode/64KiB/takeover | 5 | 76915 | 70449..82903 | 244611 | 7 |
| BenchmarkDeflateDecode/64KiB/no-takeover | 5 | 67178 | 59241..71862 | 244573 | 7 |
| BenchmarkDeflateNewClose | 5 | 22688 | 22281..23300 | 550 | 11 |

### github.com/shibuiwilliam/fastapi-go/openapi

| benchmark | runs | ns/op (median) | min..max | B/op | allocs/op |
|---|---:|---:|---:|---:|---:|
| BenchmarkDocumentAppendJSON | 5 | 162533 | 159704..165798 | 0 | 0 |
| BenchmarkDocumentUnmarshal | 5 | 1640285 | 1541329..1771139 | 1434905 | 29018 |

### github.com/shibuiwilliam/fastapi-go/schema

| benchmark | runs | ns/op (median) | min..max | B/op | allocs/op |
|---|---:|---:|---:|---:|---:|
| BenchmarkCompileHitParallel | 5 | 1.44 | 1.28..1.62 | 0 | 0 |
| BenchmarkCompileHit | 5 | 14.0 | 13.3..14.2 | 0 | 0 |
| BenchmarkCompileMiss | 5 | 31215 | 29402..31363 | 39865 | 206 |
| BenchmarkDecode/tree/items=1 | 5 | 906 | 870..985 | 456 | 10 |
| BenchmarkDecode/parse+decode/items=1 | 5 | 2877 | 2811..3319 | 1808 | 58 |
| BenchmarkDecode/encoding-json/items=1 | 5 | 2528 | 2472..2614 | 560 | 16 |
| BenchmarkDecode/tree/items=100 | 5 | 44189 | 44064..45002 | 14840 | 307 |
| BenchmarkDecode/parse+decode/items=100 | 5 | 152902 | 135158..167242 | 106962 | 3332 |
| BenchmarkDecode/encoding-json/items=100 | 5 | 138477 | 133630..149434 | 32176 | 518 |
| BenchmarkDecodeErrors | 5 | 5970 | 5682..6277 | 6136 | 95 |
| BenchmarkDecodeScalarList | 5 | 58785 | 54281..63016 | 45400 | 761 |
| BenchmarkDecodeBody/small/schema | 5 | 961 | 892..993 | 512 | 19 |
| BenchmarkDecodeBody/small/encoding-json | 5 | 857 | 840..868 | 256 | 6 |
| BenchmarkDecodeBody/items=10/schema | 5 | 18840 | 17994..19858 | 11488 | 359 |
| BenchmarkDecodeBody/items=10/encoding-json | 5 | 17391 | 15905..17898 | 3760 | 65 |
| BenchmarkDecodeBody/items=1000/schema | 5 | 1696857 | 1661759..1874544 | 1065423 | 33779 |
| BenchmarkDecodeBody/items=1000/encoding-json | 5 | 1535010 | 1520848..1613855 | 274362 | 5021 |
| BenchmarkDecodeBody/nested/depth=4/schema | 5 | 3173 | 2981..3484 | 1888 | 68 |
| BenchmarkDecodeBody/nested/depth=4/encoding-json | 5 | 2755 | 2665..2843 | 496 | 16 |
| BenchmarkDecodeBody/nested/depth=16/schema | 5 | 14067 | 13720..14841 | 7488 | 262 |
| BenchmarkDecodeBody/nested/depth=16/encoding-json | 5 | 9968 | 9692..10199 | 1488 | 44 |
| BenchmarkDecodeArray/int/n=100/schema | 5 | 6484 | 5272..7307 | 5528 | 14 |
| BenchmarkDecodeArray/int/n=100/encoding-json | 5 | 9977 | 9023..10417 | 2216 | 11 |
| BenchmarkDecodeArray/float64/n=100/schema | 5 | 10613 | 9877..11049 | 6328 | 114 |
| BenchmarkDecodeArray/float64/n=100/encoding-json | 5 | 13114 | 12112..13449 | 2216 | 11 |
| BenchmarkDecodeArray/string/n=100/schema | 5 | 10073 | 9437..10332 | 8824 | 214 |
| BenchmarkDecodeArray/string/n=100/encoding-json | 5 | 15453 | 14274..15582 | 5440 | 111 |
| BenchmarkDecodeArray/struct/n=100/schema | 5 | 67904 | 63200..70460 | 46552 | 1615 |
| BenchmarkDecodeArray/struct/n=100/encoding-json | 5 | 57299 | 53106..65453 | 10368 | 114 |
| BenchmarkDecodeArray/int/n=1000/schema | 5 | 55100 | 50310..56246 | 49496 | 761 |
| BenchmarkDecodeArray/int/n=1000/encoding-json | 5 | 89568 | 85894..95182 | 25384 | 15 |
| BenchmarkDecodeArray/float64/n=1000/schema | 5 | 85064 | 82177..88051 | 51544 | 1017 |
| BenchmarkDecodeArray/float64/n=1000/encoding-json | 5 | 117427 | 111925..125498 | 25384 | 15 |
| BenchmarkDecodeArray/string/n=1000/schema | 5 | 83100 | 81716..84888 | 82936 | 2017 |
| BenchmarkDecodeArray/string/n=1000/encoding-json | 5 | 130623 | 115352..142401 | 50560 | 1014 |
| BenchmarkDecodeArray/struct/n=1000/schema | 5 | 651481 | 635800..693431 | 452187 | 16018 |
| BenchmarkDecodeArray/struct/n=1000/encoding-json | 5 | 555777 | 495034..600486 | 78496 | 1017 |
| BenchmarkDecodeMap/string-int/n=10/schema | 5 | 2881 | 2702..3289 | 2608 | 62 |
| BenchmarkDecodeMap/string-int/n=10/encoding-json | 5 | 2285 | 2218..2893 | 1080 | 29 |
| BenchmarkDecodeMap/string-int/n=100/schema | 5 | 29319 | 26174..29715 | 23912 | 434 |
| BenchmarkDecodeMap/string-int/n=100/encoding-json | 5 | 24722 | 23369..27644 | 9248 | 215 |
| BenchmarkDecodeMap/any/items=10/schema | 5 | 13405 | 12052..13744 | 14408 | 374 |
| BenchmarkDecodeMap/any/items=10/encoding-json | 5 | 12194 | 11744..12654 | 7248 | 232 |
| BenchmarkDecodeParallel | 5 | 7427 | 7146..7609 | 11489 | 359 |
| BenchmarkEncodeStruct/schema.Encoder | 5 | 1975 | 1800..1993 | 128 | 1 |
| BenchmarkEncodeStruct/schema.AppendJSON | 5 | 1941 | 1849..2334 | 256 | 2 |
| BenchmarkEncodeStruct/schema.AppendJSONable | 5 | 2206 | 2095..2326 | 256 | 2 |
| BenchmarkEncodeStruct/encoding/json | 5 | 2899 | 2876..2966 | 1106 | 10 |
| BenchmarkEncodeScalars/schema.Encoder | 5 | 310 | 307..326 | 64 | 1 |
| BenchmarkEncodeScalars/encoding/json | 5 | 320 | 297..368 | 176 | 2 |
| BenchmarkEncodeMapAny/schema.AppendJSON | 5 | 5664 | 5354..5954 | 0 | 0 |
| BenchmarkEncodeMapAny/encoding/json | 5 | 7052 | 6834..7308 | 2434 | 42 |
| BenchmarkEncodeFloats/schema.AppendJSON | 5 | 6214 | 5449..7136 | 24 | 1 |
| BenchmarkEncodeFloats/encoding/json | 5 | 5844 | 5821..5877 | 1433 | 2 |
| BenchmarkEncodeExclude | 5 | 546 | 540..553 | 128 | 1 |
| BenchmarkEncodeList/schema.Encoder/n=10 | 5 | 17217 | 16917..19051 | 24 | 1 |
| BenchmarkEncodeList/encoding-json/n=10 | 5 | 24222 | 22212..25243 | 9291 | 82 |
| BenchmarkEncodeList/schema.Encoder/n=100 | 5 | 191413 | 190117..216166 | 25 | 1 |
| BenchmarkEncodeList/encoding-json/n=100 | 5 | 254400 | 249311..279609 | 93130 | 802 |
| BenchmarkEncodeList/schema.Encoder/n=1000 | 5 | 2135599 | 1914195..2218896 | 36 | 1 |
| BenchmarkEncodeList/encoding-json/n=1000 | 5 | 2771318 | 2581841..2835032 | 940293 | 8003 |
| BenchmarkEncodeParallel | 5 | 313 | 276..358 | 128 | 1 |
| BenchmarkLaxInt | 5 | 12.3 | 11.9..14.6 | 0 | 0 |
| BenchmarkLaxIntClean | 5 | 87.6 | 85.2..91.6 | 8 | 1 |
| BenchmarkLaxBool | 5 | 10.7 | 10.7..10.9 | 0 | 0 |
| BenchmarkLaxFloat64 | 5 | 56.3 | 53.1..56.6 | 0 | 0 |
| BenchmarkLaxUUID | 5 | 62.1 | 57.6..64.8 | 0 | 0 |
| BenchmarkLaxDateTime | 5 | 167 | 150..187 | 160 | 3 |
| BenchmarkLaxDuration | 5 | 50.0 | 45.4..51.9 | 0 | 0 |
| BenchmarkLaxString | 5 | 5.91 | 5.78..6.31 | 0 | 0 |
| BenchmarkLaxIntError | 5 | 122 | 106..126 | 96 | 2 |
| BenchmarkLaxSlice | 5 | 215 | 187..234 | 56 | 2 |

### github.com/shibuiwilliam/fastapi-go/settings

| benchmark | runs | ns/op (median) | min..max | B/op | allocs/op |
|---|---:|---:|---:|---:|---:|
| BenchmarkParseDotenv | 5 | 9411 | 7909..10594 | 7000 | 5 |
| BenchmarkLoad | 5 | 2615 | 2536..3254 | 1448 | 46 |
