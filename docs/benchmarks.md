# ベンチマーク

基盤（`schema`、`internal/routing`、`internal/jsonx`、`internal/multipart`、`internal/wsproto`、レスポンスの書き出しなど）のベンチマークの一覧、計測方法、ベースラインを記録する。
性能の主張は必ずここに記録した計測結果を根拠にする（CLAUDE.md §14）。**同条件の比較結果がないものは、「X 倍速い」と書かない。**

関連: PLAN の P1-13（本書）、P13-01（FastAPI との比較実行。10 節）、P13-02（プロファイリングと最適化）。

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
- この環境には `benchstat`、`wrk`、`hey`、`oha` は入っていない（`uv` は入っている）。負荷生成は自作の `tools/bench/loadgen` を使う（10 節）。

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

FastAPI + uvicorn との比較は **10 節**（P13-01）にある。1〜6 節の `encoding/json` との比較と、この比較は別物である。

比較の足場は 2 つある。

| 部品 | 内容 |
|---|---|
| `bench/`、`scripts/bench-compare`、`tools/bench/{loadgen,verify,benchreport,ceiling}` | 10 節の比較（6 シナリオ、両方のサーバ、再現手順）。現行 |
| `tools/bench/python/`、`tools/bench/run.sh` | 最初に作った小さな足場（Python 側だけ、5 シナリオ）。10 節の比較に置き換えられた。`run.sh python` で Python のアプリだけを起動したいときに使える |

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

## 9. GraphQL（P10-10）

`graphql/` の実行器（`graphql/internal/exec`）のベンチ。ファイルは `graphql/exec_bench_test.go`（P10-04。構造体のみ、リゾルバ 1000 本、最小の operation、変数）と `graphql/exec_bench_parallel_test.go`（P10-10。並列解決、DataLoader、introspection、subscription、telemetry のフック）、`graphql/loader_test.go` の `BenchmarkLoader*`（P10-06）。**FastAPI + Strawberry との比較は行っていない（P13-01 は REST の 6 シナリオ。10 節）。本節に「Strawberry より X 倍速い」という記述は無い。**

### 9.1 環境と手順

| 項目 | 値 |
|---|---|
| CPU / OS / Go | Apple M5 Max（18 コア）、macOS（Darwin 27.2.0、arm64）、go1.26.2 |
| 対象 | 2026-12-24 の作業ツリー（P10-10 の変更を含む。未コミット） |
| コマンド | `go test ./graphql/ -run='^$' -bench='ExecuteStructFields\|ExecuteFieldResolvers\|ExecuteSmall\|ExecuteWithVariables\|ParallelRoot\|ParallelList\|DataLoader\|Introspection\|SubscriptionEvents\|TracerOverhead' -benchmem -benchtime=500ms -count=5`（中央値は `go run ./tools/bench/benchmedian`） |
| マシン負荷 | **静かではなかった**（load average 10〜14 / 18 コア）。ns/op は静かな環境より悪い側に寄りうる。結論は allocs/op と、待ち時間が支配的な行の比（逐次 : 並列）から読む |

待ち時間を測る行（`ParallelRoot`、`ParallelList`、`DataLoader`）は、リゾルバが `time.Sleep(1ms)` する（データベースや他サービスの呼び出しの代わり）。CPU の仕事は測らないので、ノイズに強い。

### 9.2 並列解決の効果

N 本の遅いリゾルバ（各 1 ms）を持つ operation の所要時間（ns/op の中央値。`maxpar` は `MaxParallelism`）。理論値は `ceil(N / maxpar)` ms。

| ベンチ | maxpar=1（逐次） | maxpar=4 | maxpar=64（既定） | 逐次 ÷ 並列(64) |
|---|---:|---:|---:|---:|
| `ParallelRootResolvers/n=1` | 1.14 ms | 1.14 ms | 1.14 ms | 1.0 |
| `ParallelRootResolvers/n=8` | 9.16 ms | 2.33 ms | 1.16 ms | 7.9 |
| `ParallelRootResolvers/n=64` | 73.5 ms | 18.5 ms | 1.20 ms | 61 |
| `ParallelListElements/n=8`（リストの要素 8 個のフィールドリゾルバ） | 9.16 ms | | 1.17 ms | 7.8 |
| `ParallelListElements/n=64` | 72.9 ms | | 1.23 ms | 59 |

N 本の遅いリゾルバは、逐次の約 1/N（`maxpar` ≧ N のとき）、`MaxParallelism(4)` なら約 1/4 になる。1 本あたりの固定費は約 0.14 ms の超過（`time.Sleep(1ms)` の精度）と、1 リゾルバあたり約 11 allocs / 約 0.7 KB（B/op が n に比例する）で、待ち時間に比べて小さい。`n=1` は 3 通りとも同じで、`MaxParallelism` は単独のリゾルバに影響しない。

### 9.3 DataLoader（N+1）

`users { id name }`（100 ユーザー）で、`name` が「1 ms かかるデータベース呼び出し」を使う。`db-calls/op` は呼び出しの回数（`b.ReportMetric`）。loader は `LoaderCache(false)` で、イテレーション間で値を覚えない。

| ケース | ns/op（中央値） | db-calls/op | allocs/op |
|---|---:|---:|---:|
| N+1（loader なし）、maxpar=64 | 2.32 ms | 100 | 1833 |
| N+1、maxpar=1 | 113.7 ms | 100 | 1879 |
| DataLoader、maxpar=64 | 1.42 ms | **1** | 1877 |
| DataLoader、maxpar=1 | 1.46 ms | **1** | 1879 |

DataLoader は 100 回の呼び出しを 1 回にまとめる。並列実行だけでも 100 本は 64 本ずつ 2 回転（2.3 ms）で済むが、呼び出しは 100 回で、データベースの接続とクエリを 100 回使う。`maxpar=1`（逐次）では loader の有無で 78 倍の差が出る。loader の有無で allocs/op は同じ水準（約 1850）。バッチはスケジューラの静止検出で作られるので（graphql.md §8.4.10）、`maxpar=1` でも 1 回にまとまる。

### 9.4 待ちの無い operation の費用

| ベンチ | 内容 | ns/op | B/op | allocs/op |
|---|---|---:|---:|---:|
| `ExecuteSmall` | ルートのリゾルバ 1 本、文書はキャッシュ済み | 754 | 1568 | 28 |
| `ExecuteWithVariables` | 変数 1 つ、ネスト 3 段、フィールド 5 個 | 7781 | 6024 | 102 |
| `ExecuteStructFields` | 構造体のフィールドだけ 1000 行（`id name tags[2]`）、リゾルバ無し、goroutine 無し | 449889 | 1093623 | 13040 |
| `ExecuteFieldResolvers` | 1000 オブジェクトに各 1 本のフィールドリゾルバ（要素ごとに 1 goroutine） | 1614301 | 1149220 | 18807 |
| `Introspection` | GraphiQL の introspection クエリ（`testdata/introspection_query.graphql`）を `shop` スキーマに、文書キャッシュ済み | 213124 | 485630 | 4411 |
| `SubscriptionEvents/scalar` | 1000 イベントの subscription（`ticks: Int!`）を最後まで読む | 401291（約 401 ns/イベント） | 567681 | 9774 |
| `SubscriptionEvents/object` | 同じ、イベントが 3 フィールド（`tags` は 2 要素）のオブジェクト | 955974（約 956 ns/イベント） | 1529746 | 24030 |

- **構造体のフィールドだけ 1000 行**は、行あたり約 13 allocs（P10-04 のレビューの指摘は約 16）。P10-10 の最適化前は 15042（約 15/行）で、本タスクで 13040 に減らした（下記）。残りの主な内訳（`-memprofilerate=1` の alloc_objects）は、応答のパスのノード（`path.field` 3 と `path.index` 3、行あたり 6）、リーフの JSON（約 2。`jsonx.AppendString` と `strconv.AppendUint`）、`out.kids`（オブジェクトとリストで各 1）、`objVal`（1）。
- **最適化（P10-10）**: (1) `execParallel` は、リゾルバを含まない選択集合（`c.anyAsync` が偽）では join を作らない。(2) `completeList` は、要素を順に完成させる場合に `rv.Index` のメソッド値（確保が起きる）を作らない（並列に完成させるときだけ作る）。結果は、`ExecuteStructFields` が 15042 → 13040 allocs/op、`ExecuteSmall` が 30 → 28、`ExecuteWithVariables` が 107 → 102。応答は変わらない（既存の全テストが通る）。
- **試して採用しなかった最適化**: 応答のパスのノードを、実行ごとの chunk（`atomic` のカウンタで切り出す）から割り当てる方法。`ExecuteStructFields` は 7089 allocs/op（-45%）まで減ったが、ns/op は改善せず（このマシンの負荷では 500〜560 µs 対 500〜520 µs の差で、ノイズの内）、最小の operation は chunk の初期確保で B/op が約 1.1 倍、ns/op が約 1.2 倍になった（`ExecuteSmall`: 917 → 1150 ns）。確保の回数は減っても壁時計時間で得をしないので、実装は戻した。パスを遅延生成する（エラーかリゾルバが info を読むときだけ作る）案は、`execGroup` から `complete` 系の約 10 の関数の引数を変える大きな変更になるので、P13-02 に回す（`docs/plan/backlog.md` に載せる候補）。
- **subscription** のイベント 1 件は、そのイベント用のスケジューラを作る（1 イベント = 1 回の実行。graphql.md §8.4.9）ので、約 10 allocs（スカラー）と約 24 allocs（3 フィールドのオブジェクト）。ネットワーク（WebSocket / SSE への書き出し）は含まない。

### 9.5 telemetry のフックの費用

`BenchmarkTracerOverhead`: 1000 オブジェクトに各 1 本のフィールドリゾルバ（`ExecuteFieldResolvers` と同じ operation）に、何もしない `exec.Tracer` を付けて、フックそのものの費用を測る。

| ケース | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| `none`（context に tracer が無い。telemetry の無い App と同じ） | 1575390 | 1149692 | 18810 |
| `operation`（operation の span だけ） | 1622898 | 1149528 | 18809 |
| `fields`（`graphql.TraceFields(true)`。リゾルバ 1000 本が 1 span ずつ） | 1722149 | 1235624 | 22556 |

- **telemetry の無い App の追加 allocs はゼロ。** tracer が無いときの費用は、operation あたりの `context.Value` の検索 1 回（確保なし。`TestNoTracerNoExtraAllocations`）、リゾルバ呼び出しあたりの `nil` との比較 1 回、フィールドのエラーあたりの検索 1 回だけで、`ExecuteSmall` は P10-10 の前（30 allocs/op）より少ない（28）。`TestExecuteWithoutATracerAllocatesNoMoreThanBefore` が固定する。
- operation の span だけなら、1 operation あたり数 allocs（フックの呼び出しと、`graphql.operation.*` の属性）。フィールドごとの span は、リゾルバ 1 本あたり約 3.7 allocs（パスの列、FieldTrace、context、終了の関数）で、実際の OpenTelemetry の span 1 つ（約 1 µs 以上）がこれに加わる。**1000 要素のリストでフィールドごとに span を作ると 1000 span になるので既定は off**（`graphql.TraceFields(true)` で opt-in）。
- 上の `fields` の ns/op はノイズ（`min..max` の幅）の内に収まっているので、費用の下限としてだけ読む。実際の span の費用は OpenTelemetry SDK の費用による（telemetry の有無の差は `telemetry/bench_test.go` の `BenchmarkOff` / `BenchmarkObserved`）。

## 10. FastAPI + uvicorn との比較（P13-01）

PLAN の P13-01。同じ仕様の 2 つのアプリ（FastAPI 0.168.4 + uvicorn と、FastAPI Go）に同じ負荷をかけて比べる。**この節の数値は、共有されて混んだ開発機（macOS）で取った。Q-05（代表シナリオで 10 倍以上）の判定には使えるが、絶対値と大きな倍率には使えない。静かな Linux マシンでの再計測が必要である（10.8）。**

### 10.1 結論

1. **目標（Q-05: 代表シナリオで FastAPI + uvicorn の 10 倍以上）は、この環境の計測では達成していない。** 1 プロセス・1 コア同士の比較で、スループットは **1.3 倍から 5.8 倍**（軽いシナリオ hello、validate、di は 2.7〜4.3 倍）。10 倍に届いたシナリオは無い。
2. **フレームワークの中だけを見ると差は大きい**（10.6）。リクエスト 1 件をアプリに直接渡す費用は、hello が約 0.9 µs 対 FastAPI の約 21 µs（約 23 倍）、validate が 34 倍、DI 3 段が 36 倍。hello は 8 allocs/op で、**「hello world で 10 allocs/op 以下」は達成している。**
3. **それでも HTTP 越しの差が 3〜4 倍にとどまるのは、時間のほとんどがフレームワークの外にあるからである**（10.7）。hello の CPU プロファイルでは 94% が `read` / `write` のシステムコールで、ユーザー空間のフレームワークは数 % しかない。macOS の loopback は 1 リクエストあたりの read + write が高く、FastAPI + uvicorn（httptools + uvloop）も同じ床を払う。Linux では床が低いので、倍率は上がる見込みだが、**測っていない**。
4. **目標に届かない原因として、計測で確かめられたもの**は 3 つある。(a) サーバ層とカーネルが支配する軽いシナリオ（上の 3）。(b) `jsonl` は 1 行ごとに `Flush`（`write` システムコール）するので、CPU の 99% が `write`。(c) `nested` はデコードが重く（343 allocs/op、フレームワーク内の比は 3.1 倍だけ）、確保の 67% が JSON の木（`jsonx.Object`）の構築。いずれも P13-02 の入力にする（10.7）。
5. **メモリは小さい。** 1 プロセスの RSS は Go が 21〜52 MB、uvicorn が 53〜105 MB。全コア構成では uvicorn（18 ワーカー）が約 1 GB、Go が 32〜61 MB。
6. **全コア構成（`np`）の倍率は、この環境では意味が無い。** 負荷生成器とマシンの混雑が上限になる（10.5）。

### 10.2 環境

| 項目 | 値 |
|---|---|
| CPU / OS | Apple M5 Max（18 コア）、macOS 27.2.1（Darwin 27.2.0、arm64） |
| Go | go1.26.2 darwin/arm64 |
| Python / パッケージ | Python 3.13.6、fastapi 0.168.4、starlette 1.10.0、pydantic 2.14.4、uvicorn 0.58.0、uvloop 0.24.0、httptools 0.9.0（`bench/python/uv.lock` で固定） |
| FastAPI Go | コミット `c192deb` に、他タスクの未コミット変更を加えた作業ツリー |
| 負荷生成器 | `tools/bench/loadgen`（自作。`wrk`、`oha`、`hey` はこの機に入っていない） |
| 実行日 | 2026-12-24 |
| **マシンの負荷** | **静かではなかった。** 主計測の 144 回の実行で、実行開始時の load average（18 コア）は **中央値 34、最小 13、最大 71**。他のエージェントのビルドやテスト、Spotlight などが並行して動いていた。1 実行ごとの値は結果の JSON の `load1` にある |

### 10.3 シナリオ

`bench/scenarios.tsv` に定義し、`bench/python/app.py`（FastAPI）と `bench/go/`（FastAPI Go）が同じ振る舞いで実装する。Python 側の関数と依存はすべて `async def`（ブロックしないコードで FastAPI が最速になる書き方。`def` だとリクエストごとにスレッドプールに回る）。ドキュメント用のルートは両方で無効にした。

| 名前 | リクエスト | 内容 |
|---|---|---|
| `hello` | `GET /` | `{"message":"hello"}`。レスポンスモデルあり |
| `validate` | `GET /items/42?q=foobar&limit=20` | `Path(ge=1)`、`Query(min_length=3, max_length=50)`、`Query(ge=1, le=100)`（既定値あり）、レスポンスモデル |
| `nested` | `POST /orders`（465 バイトの body） | 入れ子の JSON（customer、address、5 行の items、note）。文字列長、パターン、数値の制約。レスポンスモデルで返す |
| `di` | `GET /di?tenant=acme` | 依存 3 段（service、repo、tenant。cleanup なし）。tenant はハンドラも直接受け取る（1 リクエスト 1 回の解決） |
| `jsonl` | `GET /jsonl` | 検証した 1000 行の `application/jsonl` ストリーム（約 60 KB） |
| `static` | `GET /static/blob.txt` | `StaticFiles`（100 KB のファイル） |

**同じ応答であることの確認。** 計測の前に `tools/bench/verify` が、`scenarios.tsv` の 17 件のリクエスト（上の 6 件と、404、405、422 の本文、既定値などの 11 件）を両方のサーバに送り、ステータス、メディアタイプ、本文（JSON は値で、JSONL は行ごとに、それ以外はバイト列で）を突き合わせる。一致しなければ計測を始めない。**今回は 17 件すべてがバイト単位で一致した**（JSON の文面の違いを示す note も 0 件）。422 の `detail` も同一である。

### 10.4 方法と再現手順

```sh
scripts/bench-compare verify     # 両方のサーバが同じ応答を返すことの確認（約 20 秒）
make bench-compare               # 検証してから計測（約 90 分）。結果は .harness/bench/<日時>/
scripts/bench-compare ceiling    # 計測系そのものの上限（何もしないサーバに loadgen をかける）
scripts/bench-compare inproc     # フレームワークだけの費用（サーバもネットワークも無し）
scripts/bench-compare profile nested   # Go サーバの CPU とアロケーションのプロファイル
```

`go`、`uv`、`jq` が要る。ノブ（環境変数）と結果ディレクトリの中身は `bench/README.md`。

- **構成 2 通り。** `1p`: 1 プロセス・1 コア（uvicorn `--workers 1`、Go は `GOMAXPROCS=1`）。`np`: 全コア（uvicorn `--workers 18`、Go は既定の `GOMAXPROCS`）。
- **負荷。** 同時接続数 64 と 256、keep-alive、各接続 1 リクエストずつ（closed-loop）。ウォームアップ 3 秒の後に 30 秒測り、**これを 3 回**繰り返して中央値を取る。接続は計測の前に全部開く（macOS は listen の backlog が 128 で頭打ちなので、接続の一斉開始でサーバが接続を落とす。最初の版の `loadgen` はこれで 256 接続のときにエラーを出したため、接続を段階的に開いて計測前に張り終える形に直した）。
- 同じマシンで、サーバを 1 つずつ（シナリオごとに起動し直す）、同じ負荷生成器と同じリクエストで測る。サーバはどちらも `--log-level warning --no-access-log`。
- **RSS** は、サーバのプロセス全部（uvicorn のワーカーを含む）の常駐メモリの合計を、各実行の後に取った最大値の中央値。
- **CPU / リクエスト**は、`/usr/bin/time` でサーバを包み、サーバの一生の CPU 時間（user + system）を、答えたリクエスト数（ウォームアップは実行のレートから推定）で割った値。時間あたりの本数と違って、他のプロセスにコアを取られても下がらないので、混んだ環境ではこちらのほうが安定する。
- 結果は `.harness/bench/` に書かれ、コミットしない。下の表は `tools/bench/benchreport` が出力したもので、数値は手で直していない。

### 10.5 結果

#### 主計測（30 秒 × 3 回、中央値。構成 `1p` と `np`、接続 64 と 256）

`py` は FastAPI + uvicorn、`go` は FastAPI Go。倍率は go / py。errors は「接続エラー + 想定外のステータス」の合計（3 回分）。

**構成 `1p`（1 プロセス・1 コア同士）、接続 64**

| scenario | py rps | go rps | rps 倍率 | py p50 ms | go p50 ms | py p99 ms | go p99 ms | py RSS MB | go RSS MB | errors py/go |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| hello | 16,917 | 46,722 | **2.8x** | 3.62 | 1.36 | 6.85 | 2.46 | 54 | 21 | 0 / 0 |
| validate | 12,425 | 46,683 | **3.8x** | 4.93 | 1.33 | 9.34 | 2.78 | 53 | 23 | 0 / 0 |
| nested | 12,339 | 24,317 | **2.0x** | 5.18 | 2.66 | 10.1 | 4.80 | 53 | 24 | 0 / 0 |
| di | 11,651 | 42,813 | **3.7x** | 5.70 | 1.46 | 10.4 | 2.91 | 53 | 23 | 0 / 0 |
| jsonl | 62 | 137 | **2.2x** | 1040 | 455 | 1082 | 926 | 57 | 22 | 0 / 0 |
| static | 950 | 3,615 | **3.8x** | 58.9 | 17.2 | 199 | 59.9 | 69 | 28 | 0 / 0 |

**構成 `1p`、接続 256**

| scenario | py rps | go rps | rps 倍率 | py p50 ms | go p50 ms | py p99 ms | go p99 ms | py RSS MB | go RSS MB | errors py/go |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| hello | 15,739 | 44,119 | **2.8x** | 16.0 | 5.70 | 20.7 | 8.00 | 56 | 26 | 0 / 0 |
| validate | 11,895 | 38,885 | **3.3x** | 21.2 | 6.34 | 27.9 | 9.60 | 56 | 30 | 0 / 0 |
| nested | 9,528 | 32,308 | **3.4x** | 24.3 | 7.49 | 76.8 | 15.0 | 56 | 31 | 0 / 0 |
| di | 9,501 | 40,586 | **4.3x** | 26.9 | 6.21 | 32.0 | 9.09 | 56 | 30 | 0 / 0 |
| jsonl | 68 | 133 | **1.9x** | 4096 | 893 | 4259 | 7406 | 66 | 28 | 0 / 0 |
| static | 955 | 5,526 | **5.8x** | 248 | 36.4 | 512 | 118 | 105 | 52 | 0 / 0 |

**構成 `np`（全コア。uvicorn 18 ワーカー、Go 1 プロセス）、接続 64**。この表の倍率は引用しない（下の注意）。

| scenario | py rps | go rps | rps 倍率 | py p50 ms | go p50 ms | py p99 ms | go p99 ms | py RSS MB | go RSS MB | errors py/go |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| hello | 49,234 | 64,405 | 1.3x | 1.20 | 0.87 | 3.74 | 3.17 | 998 | 32 | 0 / 0 |
| validate | 50,556 | 55,832 | 1.1x | 1.07 | 0.92 | 4.29 | 3.81 | 998 | 35 | 0 / 0 |
| nested | 43,976 | 42,504 | 1.0x | 0.95 | 0.94 | 5.31 | 6.21 | 997 | 40 | 0 / 0 |
| di | 35,832 | 60,391 | 1.7x | 1.33 | 0.89 | 5.95 | 3.23 | 998 | 34 | 0 / 0 |
| jsonl | 124 | 242 | 2.0x | 549 | 182 | 1098 | 1294 | 1008 | 35 | 0 / 3 |
| static | 1,036 | 1,305 | 1.3x | 42.5 | 34.3 | 283 | 227 | 1033 | 33 | 0 / 0 |

**構成 `np`、接続 256**（同じく倍率は引用しない）

| scenario | py rps | go rps | rps 倍率 | py p50 ms | go p50 ms | py p99 ms | go p99 ms | py RSS MB | go RSS MB | errors py/go |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| hello | 50,378 | 64,947 | 1.3x | 4.80 | 3.81 | 15.2 | 9.86 | 1003 | 40 | 0 / 0 |
| validate | 51,483 | 59,415 | 1.2x | 4.29 | 3.74 | 14.7 | 15.2 | 1004 | 47 | 0 / 0 |
| nested | 51,747 | 47,364 | 0.9x | 4.00 | 2.40 | 16.3 | 28.9 | 1004 | 61 | 0 / 0 |
| di | 51,082 | 66,682 | 1.3x | 4.16 | 3.74 | 14.0 | 8.00 | 1004 | 43 | 0 / 0 |
| jsonl | 163 | 239 | 1.5x | 1556 | 487 | 4162 | 6750 | 1025 | 48 | 177 / 643 |
| static | 584 | 763 | 1.3x | 365 | 223 | 1458 | 1622 | 1063 | 56 | 0 / 0 |

**注意（`np` の読み方）。**

- **hello、validate、nested、di の `np` は、計測系の上限で頭打ちになっている。** 何もしないサーバ（`tools/bench/ceiling`）に同じ `loadgen` をかけると、主計測の前後に 3 回ずつ測った 12 回で、接続 64 は 72〜82k rps、接続 256 は 67〜78k rps（約 70〜80k）にしかならない。`np` の 4 シナリオは Go が 42〜67k、Python が 36〜52k で、上限の 6 割から上限そのものまでに収まっている。つまり**サーバの能力ではなく、負荷生成器と loopback とマシンの混雑を測っている**。この表から「全コアで X 倍」とは言えない。
- `jsonl` と `static` の `np` は上限に届いていないが、**コアに比例して伸びていない**（Go の `jsonl` は `1p` の 137 rps に対し `np` が 242 rps、Python は 62 に対し 124）。両者とも約 2 倍止まりで、18 コアのうち使えたのが 2 コア分ほどだったことを示す。マシンの load average が 35〜45 だったことと合う。
- 接続 256 の `jsonl` で、`np` では接続が切られる読み取りエラー（`read: EOF` が大半）が出た（Go 643 件、Python 177 件。3 回分で、Go は約 2 万、Python は約 1.5 万のリクエストに対して）。原因は、応答が遅い接続のクライアント側が 5 秒以内に次のリクエストを送れず、サーバの keep-alive タイムアウト（既定 5 秒）で切られたこと。Go サーバを `--timeout-keep-alive 120` で動かすと同じ負荷でエラーは 0 になった（切り分けの 1 回。表には含めていない）。ただし、そもそも一部の接続が数秒から 20 秒待たされること（p99 が 4〜7 秒、max が 20 秒台）は別の問題で、10.7 の仮説に入れた。

#### 別の実行（15 秒 × 3 回、構成 `1p`、接続 64。CPU / リクエストを取るために追加した実行）

同じ構成をもう一度（`DURATION=15s CONNS=64 CONFIGS=1p make bench-compare`。load average は中央値 19、最大 45）。**同じ構成なのに、`nested` の Python が 12.3k から 22.4k rps に変わっている。** 実行間のゆらぎが、混んだ環境ではこの程度あるということである。主計測の 48 系列（実装 × 構成 × シナリオ × 接続数）で、3 回の rps の幅（最大 − 最小）を中央値で割った値は、中央値でも 14%、最大で 450%（`np` の `static`）だった。

| scenario | py rps | go rps | rps 倍率 | py p50 ms | go p50 ms | py p99 ms | go p99 ms | py RSS MB | go RSS MB |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| hello | 17,296 | 47,103 | **2.7x** | 3.55 | 1.33 | 6.08 | 2.46 | 55 | 23 |
| validate | 13,046 | 50,811 | **3.9x** | 4.80 | 1.17 | 9.09 | 3.42 | 55 | 24 |
| nested | 22,408 | 29,961 | **1.3x** | 2.66 | 2.03 | 5.31 | 4.29 | 55 | 24 |
| di | 13,768 | 57,378 | **4.2x** | 4.42 | 1.04 | 8.32 | 2.53 | 55 | 23 |
| jsonl | 98 | 137 | **1.4x** | 614 | 463 | 827 | 909 | 58 | 24 |
| static | 1,448 | 2,814 | **1.9x** | 43.5 | 21.2 | 59.9 | 64.0 | 68 | 29 |

#### CPU / リクエスト（構成 `1p`、上の別の実行。サーバの CPU 時間 ÷ リクエスト数）

| scenario | py µs/req | go µs/req | py / go |
|---|---:|---:|---:|
| hello | 57.2 | 16.0 | **3.6x** |
| validate | 65.5 | 17.5 | **3.7x** |
| nested | 47.1 | 31.8 | **1.5x** |
| di | 73.4 | 16.4 | **4.5x** |
| jsonl | 9,613 | 7,231 | **1.3x** |
| static | 991 | 287 | **3.5x** |

CPU の倍率は 1.3〜4.5 倍で、rps の倍率と同じ水準である。user + system の合計なので、**どちらもカーネル（loopback の read / write）の時間を含む**（Go の hello は、サーバの一生の CPU 53 秒のうち 32 秒が system。Python は 53 秒のうち 16 秒）。

### 10.6 フレームワークだけの費用（サーバとネットワークを除く）

`scripts/bench-compare inproc`。FastAPI は ASGI アプリを直接呼ぶ（`bench/python/inproc.py`。uvloop 上で 3000 回 × 7 回の中央値）。FastAPI Go は `App.ServeHTTP` を、何も保持しない `ResponseWriter` で呼ぶ（`go test ./bench/go -bench Scenarios -benchmem -count=5` の中央値）。`jsonl` と `static` の Python の数値は、直接呼びの測り方が現実と合わない（`jsonl` が uvicorn 経由の CPU 時間より遅い）ので、表に載せない。

| scenario | FastAPI µs/req | FastAPI Go µs/req | 倍率 | Go の allocs/op | Go の B/op |
|---|---:|---:|---:|---:|---:|
| hello | 20.9 | 0.90 | **23x** | **8** | 1,044 |
| validate | 41.6 | 1.21 | **34x** | 13 | 1,397 |
| nested | 46.4 | 15.2 | **3.1x** | 343 | 12,573 |
| di | 56.5 | 1.59 | **36x** | 21 | 1,590 |
| jsonl（1000 行） | - | 854 | - | 6,927 | 266,832 |
| static（100 KB） | - | 706（min..max 358..1358） | - | 46 | 35,579 |

- **Q-05 の「hello world で 10 allocs/op 以下」は達成**（8 allocs/op。ベンチは `App.ServeHTTP` から。実際の `net/http` サーバでは、リクエストの読み取りで増える。10.7）。
- フレームワークの中では hello、validate、di が 23〜36 倍で、10 倍の目標を超えている。**HTTP 越しの倍率が 3〜4 倍に下がるのは、サーバ層とカーネルの費用が支配するからである**（次節）。
- `nested` は 3.1 倍しかなく、343 allocs/op。ここが最も遅れている。
- 取り直した別の時間帯（より静か）の Go は、hello 0.61 µs、validate 0.98 µs、nested 11.8 µs、di 1.28 µs だった。数 10% 動く。

### 10.7 目標との差の原因（P13-02 への入力）

`scripts/bench-compare profile <シナリオ>` で、構成 `1p`、接続 64、20 秒の CPU プロファイルとアロケーションのプロファイルを取った（pprof。Go サーバに `BENCH_PPROF_ADDR`）。

| シナリオ | CPU プロファイルの上位（flat） | 読み取り |
|---|---|---|
| hello | `syscall.rawsyscalln` 94.0%（`Write` が累積 57%、`Read` が 37%）、`runtime.kevent` 4.1%。`core.(*App).ServeHTTP` は 1% 未満 | **CPU の 98% が OS との I/O。フレームワークは見えない** |
| nested | `rawsyscalln` 90.1%、`kevent` 2.7%。`core.(*App).ServeHTTP` は累積 4.9%（デコード（`jsonx` と `schema`）が約 3%、エンコードが約 1%） | 同上。フレームワークの本体は約 5% |
| jsonl | `rawsyscalln` 99.8%。`bufio.(*Writer).Flush` が累積 **99.4%**（`StreamingResponse.stream` → `flushStream` → `FlushError`） | **1 行ごとに 1 回 `write` する。1000 行 = 1000 回のシステムコール**。1 リクエストの CPU が 7.2 ms（`App.ServeHTTP` 単体は 0.85 ms） |

アロケーション（`alloc_objects`）:

| シナリオ | 上位 | 読み取り |
|---|---|---|
| hello | `net/textproto.readMIMEHeader` 18%、`MIMEHeader.Set` 11%、`http.Header.Clone` 10%、`uvicorn.newGuardWriter` 6% | `net/http` のリクエスト読み取りと、`uvicorn/` の層（ガードの `ResponseWriter`）が支配的 |
| nested | **`jsonx.(*parser).str` 37%、`jsonx.(*Object).Set` 30%**、`parser.array` 5%、`parser.object` 5%（累積で `jsonx` が 78%） | **JSON を `jsonx.Object` の木に読んでから struct に詰める 2 段階**。確保の約 7 割が木の構築 |
| jsonl | `registerJSONL` のハンドラ（行の生成。`"row " + i` と `Tags` のスライス）50%、`reflect.unsafe_New` 32%、`bytes.Clone` 16% | 1 行あたり約 7 allocs。検証のコピーと、行ごとのバッファの複製 |

仮説（検証はこれから。P13-02 で順に試す）:

1. **サーバ層（`uvicorn/` と `net/http`）の費用を下げる。** 軽いシナリオでは CPU の約 98% が OS との I/O と `net/http` で、フレームワークの 1 µs 未満はノイズに埋もれる。10 倍に近づけるには、(a) 1 接続あたりの `read` / `write` の回数を減らす（応答のヘッダと本体を 1 回の `write` にまとめているか、リクエストの先読みが余計な `read` をしていないかを `strace` / `dtruss` で確認）、(b) `net/http` の確保（`readMIMEHeader`、`Header.Clone`、ガードの `ResponseWriter`）を減らす、(c) Linux で測る（macOS の loopback は read / write の床が高い。静かな Linux で床が下がれば、フレームワークの 23〜36 倍が見えてくるはず）。
2. **`jsonl` の `Flush` を間引く。** FastAPI も 1 項目ごとに 1 つの ASGI メッセージを送るが、uvicorn はそれをまとめて 1 回の書き込みにできる。Go は項目ごとに `Flush` して 1000 回の `write` になっている。「ハンドラがブロックしたときと、バッファが一定量（例: 4〜16 KB）たまったときに `Flush` する」だけで、1 リクエストの `write` が数回になる。観測できる挙動（行の区切り、`application/jsonl`）は変わらない。生成が遅いストリームでは項目ごとの即時送信が必要なので、「次の項目がすぐ出てこないとき」に出す方針にする。
3. **`nested` のデコードを 1 段にする。** 現状は `jsonx` が `Object`（キーと値の組の列）の木を作り、`schema` が struct に詰める。確保の 67% が木の構築（`parser.str` と `Object.Set`）で、343 allocs/op。JSON のトークン列から直接 struct を埋める単一パスのデコーダにすれば、`jsonx` の確保はほぼ消える（architecture.md の方針と、PLAN の P13-02 の「デコーダの単一パス化」）。
4. **接続数が多いときの公平性。** 接続 256 の `jsonl` で、p99 が 4〜7 秒、max が 20 秒台。公平なキューなら 1 リクエストの待ちは `256 × 7 ms ÷ コア数` の数百 ms のはずで、ばらつきが大きい。仮説は、1 行ごとのブロッキング `write` が、同時に数百の OS スレッドを占有し、ランタイムのスケジューラと macOS のスレッドスケジューラの上で一部の接続が飢えること。仮説 2 で `write` の回数を減らせば緩和されるはずで、効果は再計測で確かめる。
5. `static`（Go 1 コアで 2.8〜5.5k rps = 約 280〜550 MB/s）は、`sendfile` が使われているかを確認する（`uvicorn` の `ResponseWriter` のラップが `io.ReaderFrom` を隠していると、`sendfile` が使われず、ユーザー空間のコピーになる）。

### 10.8 制約と、やり直しの条件

- **混んだマシン。** load average の中央値は 34（18 コア）。`1p` の結果は 2 度の実行で `hello` が 2.7〜2.8 倍、`validate` が 3.8〜3.9 倍と近かったが、`nested` と `static` は倍率が 1.3〜3.4 倍、1.9〜5.8 倍と動いた。**倍率の「X 倍」は 1 桁の精度で読む**。
- **macOS の loopback。** 軽いシナリオは OS の I/O が支配的なので、倍率の上限が低く出る。Linux での値は別である。**リリースの性能の主張や 10 倍の目標の判定には、静かな Linux マシンでの再計測が必要**（`make bench-compare` と `scripts/bench-compare ceiling` を同じ手順で。負荷生成器は別のマシンに置くのが望ましい。`wrk` / `oha` が使えるなら、固定レートの測定も併せる）。
- **負荷生成器が同じマシンにいる。** `np` の 4 つの軽いシナリオは上限で頭打ち（10.5）。全コア構成の比較には、より強い負荷生成器（`wrk`、複数プロセスの `loadgen`、別マシン）が要る。
- **closed-loop。** `loadgen` は前の応答を受けてから次を送る。過負荷のときの遅延は小さく出る（coordinated omission）。p50 / p99 は「その同時接続数での値」として読む。固定レートでの遅延の主張には使わない。
- **Python のワーカー数。** `np` は uvicorn のワーカー 18 と、`1p` は 1 つ。ワーカー数のチューニング（コア数より少ない値）は試していない。`gunicorn` + uvicorn のワーカーも試していない。
- **FastAPI の書き方。** `async def` を使った。`orjson` などの高速なシリアライザは使っていない（FastAPI 0.168 の既定のまま）。
- 実行ごとの結果は `.harness/bench/<日時>/`（コミットしない）。この節の表は 2026-12-24 の 4 回の実行から取った（主計測 `p13-01`、別の実行 `p13-01-cpu`、`inproc`、`profile`）。
