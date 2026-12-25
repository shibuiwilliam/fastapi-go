# Benchmarks

Records the list of benchmarks for the foundation (`schema`, `internal/routing`, `internal/jsonx`, `internal/multipart`, `internal/wsproto`, response writing, and others), how they are measured, and the baselines.
Performance claims must always be based on the measurement results recorded here (CLAUDE.md §14). **Do not write "X times faster" without a comparison made under the same conditions.**

Related: PLAN's P1-13 (this document), P13-01 (comparison runs against FastAPI. Section 10), P13-02 (profiling and optimization).

## 1. Measurement environment

The baseline was taken in this environment. When quoting a number, assume that absolute values change if the environment differs.

| Item | Value |
|---|---|
| CPU | Apple M5 Max (18 cores) |
| OS | macOS 27.2.1 (Darwin 27.2.0, arm64) |
| Go | go1.26.2 darwin/arm64 |
| `GOMAXPROCS` | 18 (default. The `-18` suffix in benchmark names) |
| Target commit | `f7964e1` (a working tree extracted with `git archive HEAD`, so it does not include uncommitted changes from other tasks), plus the `*_bench_test.go` files added in this task |
| Command | `go test -p 1 -run='^$' -bench=. -benchmem -benchtime=500ms -count=5 ./...` (results are medians) |
| Machine load during measurement | **Not quiet.** Load average was 28 at the start and 14 at the end (18 cores). Other agents were building and testing in parallel |

The numbers were taken under high load, so **absolute values are most likely on the slow side compared with a quiet environment.** In fact, a short trial run at a different time (`-benchtime=100x`) gave 10.3 µs for `BenchmarkDecodeBody/items=10/schema`, about half of the baseline median of 18.8 µs. The same code on the same machine varies this much depending on the time of day.
Rows with a wide `min..max` range are noisy, so do not base a claim on differences between their numbers.
Before a release, or when a decision to optimize rests on benchmarks, measure again on a quiet machine.

## 2. How to reproduce

```sh
make bench                      # all packages once (default -benchtime=1s). About 4 to 5 minutes
go test -run='^$' -bench=. -benchmem -benchtime=100x ./...   # only to confirm that all benchmarks run. About 15 seconds

# Run one package several times and take the median (benchstat is not required)
go test -run='^$' -bench=. -benchmem -count=6 ./schema/ > /tmp/schema.txt
go run ./tools/bench/benchmedian /tmp/schema.txt

# Comparison before and after a change, when benchstat is available
benchstat old.txt new.txt
```

- Benchmarks are written with `b.Loop()`, and `-benchmem` outputs B/op and allocs/op.
- When comparing benchmarks, use **the same machine, with no other builds or tests running, and `-count=5` or more**. Do not use single values.
- `tools/bench/benchmedian` turns the median and min..max into a Markdown table (from `go test -bench` output, from one or more files, or from standard input).
- `benchstat`, `wrk`, `hey`, and `oha` are not installed on this machine (`uv` is installed). Load generation uses the in-house `tools/bench/loadgen` (section 10).

## 3. List of benchmarks

The "Comparison" column shows whether the same file has a reference `encoding/json` case. **That is a guide, not a like-for-like comparison** (section 5).

### 3.1 schema (decoding, validation, encoding)

| Benchmark | What it measures | Comparison |
|---|---|---|
| `BenchmarkDecode` (`decode_bench_test.go`) | Bodies with `items` = 1 / 100, assigned from a value tree (`tree`) and with parsing included (`parse+decode`) | Yes |
| `BenchmarkDecodeErrors` | Collection of validation errors for a body in which every field is invalid | |
| `BenchmarkDecodeScalarList` | `[]int32` with 1000 elements | |
| `BenchmarkDecodeBody` (`decode_shapes_bench_test.go`, added in P1-13) | small (3 fields), `items` = 10 / 1000, nesting depth 4 / 16 | Yes |
| `BenchmarkDecodeArray` (same file, added) | `[]int` `[]float64` `[]string` `[]struct` (100 / 1000 elements each) | Yes |
| `BenchmarkDecodeMap` (same file, added) | `map[string]int` (10 / 100 keys), `map[string]any` | Yes |
| `BenchmarkDecodeParallel` (same file, added) | Decodes a medium-size body concurrently in GOMAXPROCS goroutines | |
| `BenchmarkEncodeStruct` (`encode_bench_test.go`) | A typical response (nested, a list of 10 items, time, map). `Encoder` / `AppendJSON` / `AppendJSONable` | Yes |
| `BenchmarkEncodeScalars` / `EncodeMapAny` / `EncodeFloats` / `EncodeExclude` | Scalars only, `map[string]any`, 100 `[]float64` items, with `exclude` set | Yes (except `Exclude`) |
| `BenchmarkEncodeList` (`encode_shapes_bench_test.go`, added) | Lists of response models with 10 / 100 / 1000 items | Yes |
| `BenchmarkEncodeParallel` (same file, added) | Encodes one item concurrently | |
| `BenchmarkLax*` (`lax_bench_test.go`) | Lax conversion from a string to int / bool / float / UUID / datetime / duration, etc. (for query, path, and header values) | |
| `BenchmarkCompileHit` / `CompileHitParallel` / `CompileMiss` | Cache of compiled type results (hit, concurrent hit, miss) | |

Decoding with constraint validation (`gt`, `min_length`, etc.; P1-05) is **not included** in the baseline of this document. At the time of measurement, P1-05 was not committed (`schema/constraint_bench_test.go` exists in the working tree, but it is outside the baseline). After it is committed, add it with the steps in section 6.

### 3.2 internal/routing (routing)

| Benchmark | What it measures |
|---|---|
| `BenchmarkMatchStatic` / `MatchOneParam` / `MatchMultiParamSegment` / `MatchPathParam` / `MatchMiss` / `MatchHost` | `Match` for one pattern (static, `{id:int}`, `{y}-{m}-{d}`, `{p:path}`, no match, host) |
| `BenchmarkCompile` | Compiling a pattern |
| `BenchmarkTableLookup` (`bench_test.go`) | `Table.Lookup` with 31 / 301 / 3001 routes (hit with parameters, catch-all, 405) |
| `BenchmarkTableLookupSharedPrefix` (`table_bench_test.go`, added in P1-13) | 100 / 1000 / 10000 routes. All routes are under `/api/v1/`. Static first and last, parameter, 404, 405 |
| `BenchmarkTableLookupFlat` (same file, added) | 100 / 1000 / 10000 routes. The first segments all differ. Static, parameter, 404 |
| `BenchmarkTableLookupParallel` (same file, added) | Looks up a table of 1000 routes concurrently |
| `BenchmarkMatchAttacks` (`budget_test.go`) | Upper bound of `Match` with pathological patterns and inputs (ReDoS-like) |

### 3.3 Other packages (existing. P1-13 did not add these)

| Package | Benchmarks | What it measures |
|---|---|---|
| `internal/jsonx` | `Marshal` `MarshalStd` `AppendMarshal` `AppendString` `AppendPyFloat` `ObjectMarshal` `Parse` `ParseStd` `ParseOrdered` `Valid` `StripNulls` `StripNullsLarge` `ParseHugeInt` | Parts of JSON encoding and parsing. Documents of about 200 bytes |
| `internal/jsonx` (`size_bench_test.go`, added) | `ParseSized` `MarshalSized` | `Parse` / `ParseOrdered` / `Marshal` on documents of 1 / 100 / 1000 items |
| `internal/multipart` | `Multipart*` `URLEncoded1000Fields` `HeaderDribble` | 8 MiB file, 512 KiB in memory, 1000 small fields, a header that arrives one byte at a time |
| `internal/wsproto` | `DecodeText` `MaskBytes` `WriteMessage` `DeflateEncode/Decode/NewClose` | Frame decoding, masking, writing, permessage-deflate |
| `internal/reflectx` | `BuildPlan` `PlanOfCached` `ParseFieldTags` `FuncOf` `SnakeCase` `Title` `UniqueID` | Startup analysis and cached lookup of its results |
| `internal/urlx` `internal/respx` | `FromScopeHostHeader` `ParseQSL` `QuoteLocation` `CookieAppend` | URLs and query strings, Location, building Set-Cookie |
| `openapi` | `DocumentAppendJSON` `DocumentUnmarshal` | A document with 100 paths and 50 schemas |
| `settings` | `ParseDotenv` `Load` | Loading settings |
| Root (`fastapi`) | `ServeHTTPStack` `ServeHTTPTerminal` | The skeleton of `App.ServeHTTP` (0 / 5 middlewares) |
| (same) | `Dispatch` `Dispatcher` `DispatcherFreshRequest` | Requests through an App with 150 routes (static, parameter, 404, 405, redirect_slashes) |
| (same) | `Request*` `Headers*` `QueryParams*` `ParseQueryParams` | Main methods of `Request`, `Headers`, and `QueryParams` |
| (same) | `ResponseWrite` `JSONResponseWrite` `RedirectResponseWrite` `SetCookie` `StreamingResponse` `FileResponse*` `UploadFileWriteMemory` | Writing responses. Only `FileResponseServer` uses a loopback HTTP server |

**Result of the review (P1-13)**: No duplicates measuring the same thing were found. `schema.BenchmarkDecode` uses fixed sizes (1 / 100 items). The added `BenchmarkDecodeBody` measures differences in shape (small / nested / large) and in size (10 / 1000 items), so the roles do not overlap. `Table.Lookup` is similar: the existing benchmark uses "3 routes each plus catch-all", and the added ones use "exactly 100 / 1000 / 10000 routes, no catch-all". The missing cases "10000 routes", "arrays of `[]struct`", "list encoding", and "concurrent execution" were added.

## 4. Baseline (key points)

The full rows are in section 8. Here only the meaningful readings are listed. **Everything below is at the environment and load in section 1.**

### 4.1 Routing

- `Table.Lookup` **depends almost not at all on the number of routes.** In a table with a shared prefix, the last static route takes about 56 ns with 100 routes and about 91 ns with 10000 routes (`min..max` is wide; the difference is within 2x). In a table where the first segments all differ, static lookups take 49 to 88 ns and parameterized lookups take 51 to 61 ns for 100, 1000, and 10000 routes alike. A 404 takes about 20 ns. **All 0 B/op, 0 allocs/op.**
- A single-pattern `Match` takes 5.3 ns for static, 27.9 ns for `{id:int}`, 30.4 ns for `{p:path}`, and 173 ns for multiple parameters in one segment (`{y}-{m}-{d}`).
- Concurrent `Table.Lookup` (`BenchmarkTableLookupParallel`) is 11.5 ns/op. It is smaller than the sequential lookups of the same kind (about 95 to 210 ns), so the table can be looked up concurrently without locks (ns/op is wall-clock time per operation, so it becomes smaller under concurrency).
- For reference: Starlette tries every route in order from the top (O(number of routes)). The Go table does not work that way, but **Python numbers under the same conditions have not been measured**, so no ratio is given.

### 4.2 Decoding

The `encoding/json` cases do not validate and do not collect errors, so they are not under the same conditions. **Do not draw conclusions about which is faster.** What to look at is the level of allocs/op.

| Case | schema ns/op | allocs/op | encoding/json ns/op | allocs/op |
|---|---:|---:|---:|---:|
| small (3 fields) | 961 | 19 | 857 | 6 |
| `items`=10 | 18840 | 359 | 17391 | 65 |
| `items`=1000 | 1696857 | 33779 | 1535010 | 5021 |
| `[]int` 1000 | 55100 | 761 | 89568 | 15 |
| `[]float64` 1000 | 85064 | 1017 | 117427 | 15 |
| `[]string` 1000 | 83100 | 2017 | 130623 | 1014 |
| `[]struct` 1000 | 651481 | 16018 | 555777 | 1017 |
| Nesting depth 16 | 14067 | 262 | 9968 | 44 |

- Decoding that includes structs makes **about a dozen allocations per element** (16018 for 1000 `[]struct` elements, about 16 per element). This is because it uses a two-pass approach: it first builds a value tree (`ParseJSON`) and then assigns it (`Validate`). `BenchmarkDecode/tree/items=100` (assignment from the tree only) has 307 allocs, and `parse+decode` has 3332 allocs, so most allocations are on the parse side. This is the target of P13-02 in PLAN (optimization, including making the decoder single-pass).
- Arrays of scalars look faster than `encoding/json` (`[]int` with 1000 items: 55 µs vs 90 µs), but the conditions are not the same.
- Concurrent decoding (`BenchmarkDecodeParallel`) is 7427 ns/op. That is about 2.5 times the throughput of sequential decoding of the same body (`items=10`, 18840 ns/op). **This gain is small for 18 cores.** However, the machine itself was saturated during measurement, and there are many allocations, so GC is probably the bottleneck. Measure again on a quiet machine, and re-evaluate after P13-02.

### 4.3 Encoding

| Case | schema ns/op | allocs/op | encoding/json ns/op | allocs/op |
|---|---:|---:|---:|---:|
| Typical response, one item (`Encoder`) | 1975 | 1 | 2899 | 10 |
| List of 100 items | 191413 | 1 | 254400 | 802 |
| List of 1000 items | 2135599 | 1 | 2771318 | 8003 |
| `map[string]any` (20 keys) | 5664 | 0 | 7052 | 42 |

- `Encoder.Append` appends to a reused buffer, so it makes **at most 1 allocation regardless of list size**.
- The difference from `encoding/json` includes differences in output (the `Z` for time, float formatting, `[]` for nil slices) and in buffer handling, so **we do not claim a speed ratio.**
- Concurrent (`BenchmarkEncodeParallel`) is 313 ns/op, about 6 times the throughput of sequential (1975 ns/op).

### 4.4 JSON primitives (`internal/jsonx`)

- `Parse` takes 1684 ns for a document of about 200 bytes, and 975 µs for an array of 1000 items (about 78 KB; about 80 MB/s).
- `ParseOrdered` (keeps key order) is about 30% slower than `Parse` and makes more allocations (29762 vs 22761 for 1000 items). Use it only where order matters (for example, loading OpenAPI).
- `AppendMarshal` makes 0 allocs.

### 4.5 Requests and responses (root package)

- `Dispatcher` including the router takes 90.8 ns and 0 allocs for a static hit, and 193 ns and 0 allocs with parameters. Going through all layers of `App.ServeHTTP` (the server-error layer, connInfo, and the router), a static hit takes 567 ns and 3 allocs, and a hit with parameters takes 887 ns and 5 allocs (`BenchmarkDispatch`).
- `JSONResponse.WriteResponse` takes 537 ns and 3 allocs (`BenchmarkJSONResponseWrite`).
- `BenchmarkRequestBodyBytes` (2 KiB body) takes 2879 ns, 14 allocs, and 7.5 KB/op, which is heavy for this group. The other `Request` methods take 190 to 580 ns and 2 to 3 allocs.

### 4.6 Values that need care

- `BenchmarkParseHugeInt` (about 6.4 ms), `BenchmarkMatchAttacks/regex-adjacent-literal`, and `adjacent-int` (about 10 ms) are benchmarks with **adversarial input that measures the upper limit**. These are not values for normal input. They confirm that even these cases stay within the limit at the millisecond scale.
- `BenchmarkFileResponse*` includes real file I/O, so it depends on the state of the disk (`min..max` is wide).

## 5. How to read the numbers, and cautions

1. **Noise.** On a shared machine, load from other processes can make numbers vary by up to about 2 times. Look at the `min..max` range, and read rows whose range is more than 30% of the median only as trends.
2. **Do not trust single values.** When comparing before and after a change, compare under the same conditions with `-count=5` or more, using the median (or `benchstat`).
3. **`encoding/json` is a guide only.** The `encoding/json` cases in the same file differ in validation, error collection, and output format (time, floats, nil slices), so they are not like-for-like comparisons. Do not say "X times faster" based on them. Only two uses are allowed: "to learn the level of allocs/op" and "to detect regressions".
4. **allocs/op and B/op are stable.** They are less affected by noise, so look here first when judging optimizations.
5. **ns/op is wall-clock time for one operation.** For `RunParallel` benchmarks, the value is the total throughput of all concurrent runs divided by the number of operations. It cannot be compared directly with sequential benchmarks (use it only as a rough guide to throughput gains).
6. **The policy is to minimize reflection on hot paths, but the current encoding uses reflection** (see the Performance section of `schema.AppendJSON`). The numbers are for the current implementation. To distinguish them from values after optimization, update this document before and after optimization tasks (P13-02 and others).
7. **Go GC.** For benchmarks with many allocs/op, results change with `GOGC` and concurrency. The values in this document use the default `GOGC=100`.

## 6. How to update

1. On a quiet machine (check that the load average from `uptime` is low), run `go test -p 1 -run='^$' -bench=. -benchmem -benchtime=500ms -count=5 ./... > bench.txt`. `-p 1` avoids interference between packages.
2. Paste the output of `go run ./tools/bench/benchmedian bench.txt` into section 8, and update the environment in section 1 (commit, load average).
3. Correct the key points in section 4 so they do not conflict with the numbers in section 8.
4. After the P1-05 commit, add constraint-validated decoding such as `BenchmarkConstraintDecode` to the table in section 3.1, and add a `decode+validate` row to section 4.2.

## 7. Comparison with FastAPI (Python)

The comparison with FastAPI + uvicorn is in **section 10** (P13-01). It is separate from the comparison with `encoding/json` in sections 1 to 6.

There are two bases for the comparison.

| Component | Contents |
|---|---|
| `bench/`, `scripts/bench-compare`, `tools/bench/{loadgen,verify,benchreport,ceiling}` | Comparison in section 10 (6 scenarios, both servers, reproduction steps). Current |
| `tools/bench/python/`, `tools/bench/run.sh` | The small first setup (Python side only, 5 scenarios). It was replaced by the comparison in section 10. It can be used to start only the Python app with `run.sh python` |

## 8. Results of all benchmarks (median)

All rows for the environment in section 1. `runs` is `-count`, `min..max` is the minimum and maximum of ns/op, and `B/op` and `allocs/op` are medians. In the root `fastapi` package, rows such as `BenchmarkFileResponse*` are affected by the disk and loopback.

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

## 9. GraphQL (P10-10)

Benchmarks for the `graphql/` executor (`graphql/internal/exec`). The files are `graphql/exec_bench_test.go` (P10-04: structs only, 1000 resolvers, the smallest operation, variables) and `graphql/exec_bench_parallel_test.go` (P10-10: parallel resolution, DataLoader, introspection, subscription, telemetry hooks), and `BenchmarkLoader*` in `graphql/loader_test.go` (P10-06). **No comparison with FastAPI + Strawberry has been done (P13-01 covers 6 REST scenarios; section 10). This section does not say "X times faster than Strawberry."**

### 9.1 Environment and procedure

| Item | Value |
|---|---|
| CPU / OS / Go | Apple M5 Max (18 cores), macOS (Darwin 27.2.0, arm64), go1.26.2 |
| Target | Working tree of 2026-12-24 (includes the P10-10 changes; not committed) |
| Command | `go test ./graphql/ -run='^$' -bench='ExecuteStructFields\|ExecuteFieldResolvers\|ExecuteSmall\|ExecuteWithVariables\|ParallelRoot\|ParallelList\|DataLoader\|Introspection\|SubscriptionEvents\|TracerOverhead' -benchmem -benchtime=500ms -count=5` (median via `go run ./tools/bench/benchmedian`) |
| Machine load | **Not quiet** (load average 10 to 14 / 18 cores). ns/op may be skewed toward worse values than on a quiet machine. Read conclusions from allocs/op, and from the ratio of sequential to parallel times for rows where waiting time dominates (sequential : parallel) |

In the rows that measure waiting time (`ParallelRoot`, `ParallelList`, `DataLoader`), the resolver calls `time.Sleep(1ms)` (standing in for calls to a database or another service). They do not measure CPU work, so they are robust to noise.

### 9.2 Effect of parallel resolution

Duration of an operation with N slow resolvers (1 ms each) (median ns/op. `maxpar` is `MaxParallelism`). The theoretical value is `ceil(N / maxpar)` ms.

| Benchmark | maxpar=1 (sequential) | maxpar=4 | maxpar=64 (default) | sequential ÷ parallel (64) |
|---|---:|---:|---:|---:|
| `ParallelRootResolvers/n=1` | 1.14 ms | 1.14 ms | 1.14 ms | 1.0 |
| `ParallelRootResolvers/n=8` | 9.16 ms | 2.33 ms | 1.16 ms | 7.9 |
| `ParallelRootResolvers/n=64` | 73.5 ms | 18.5 ms | 1.20 ms | 61 |
| `ParallelListElements/n=8` (field resolvers for 8 list elements) | 9.16 ms | | 1.17 ms | 7.8 |
| `ParallelListElements/n=64` | 72.9 ms | | 1.23 ms | 59 |

With N slow resolvers, the time is about 1/N of sequential (when `maxpar` >= N), and about 1/4 with `MaxParallelism(4)`. The fixed cost per resolver is an overrun of about 0.14 ms (the precision of `time.Sleep(1ms)`), plus about 11 allocs and about 0.7 KB per resolver (B/op is proportional to n). This is small compared with the waiting time. For `n=1`, all three cases are the same, because `MaxParallelism` does not affect a single resolver.

### 9.3 DataLoader (N+1)

With `users { id name }` (100 users), `name` uses a "database call that takes 1 ms". `db-calls/op` is the number of calls (`b.ReportMetric`). The loader uses `LoaderCache(false)`, so it does not remember values between iterations.

| Case | ns/op (median) | db-calls/op | allocs/op |
|---|---:|---:|---:|
| N+1 (no loader), maxpar=64 | 2.32 ms | 100 | 1833 |
| N+1, maxpar=1 | 113.7 ms | 100 | 1879 |
| DataLoader, maxpar=64 | 1.42 ms | **1** | 1877 |
| DataLoader, maxpar=1 | 1.46 ms | **1** | 1879 |

DataLoader combines 100 calls into 1. Parallel execution alone finishes 100 calls in two rounds of 64 (2.3 ms), but there are still 100 calls, using 100 database connections and queries. With `maxpar=1` (sequential), the presence of a loader makes a 78 times difference. Allocs/op is at the same level with or without the loader (about 1850). Batches are formed by the scheduler's quiescence detection (graphql.md §8.4.10), so even `maxpar=1` combines them into one call.

### 9.4 Cost of operations without waiting

| Benchmark | Content | ns/op | B/op | allocs/op |
|---|---|---:|---:|---:|
| `ExecuteSmall` | One root resolver; the document is cached | 754 | 1568 | 28 |
| `ExecuteWithVariables` | One variable, 3 levels of nesting, 5 fields | 7781 | 6024 | 102 |
| `ExecuteStructFields` | 1000 rows of struct fields only (`id name tags[2]`), no resolvers, no goroutines | 449889 | 1093623 | 13040 |
| `ExecuteFieldResolvers` | One field resolver on each of 1000 objects (one goroutine per element) | 1614301 | 1149220 | 18807 |
| `Introspection` | The GraphiQL introspection query (`testdata/introspection_query.graphql`) against the `shop` schema, document cached | 213124 | 485630 | 4411 |
| `SubscriptionEvents/scalar` | Reads a subscription of 1000 events (`ticks: Int!`) to the end | 401291 (about 401 ns per event) | 567681 | 9774 |
| `SubscriptionEvents/object` | Same, but each event is an object with 3 fields (`tags` has 2 elements) | 955974 (about 956 ns per event) | 1529746 | 24030 |

- **1000 rows of struct fields only** make about 13 allocs per row (the review of P10-04 cited about 16). Before the P10-10 optimization it was 15042 (about 15 per row), and this task reduced it to 13040 (see below). The remaining main breakdown (alloc_objects with `-memprofilerate=1`) is: response path nodes (`path.field` 3 and `path.index` 3, 6 per row), leaf JSON (about 2; `jsonx.AppendString` and `strconv.AppendUint`), `out.kids` (1 each for objects and lists), and `objVal` (1).
- **Optimization (P10-10)**: (1) `execParallel` does not create a join for a selection set that contains no resolvers (`c.anyAsync` is false). (2) `completeList` does not create a method value of `rv.Index` (which causes an allocation) when it completes elements in order (it creates one only when completing in parallel). The results: `ExecuteStructFields` goes from 15042 to 13040 allocs/op, `ExecuteSmall` from 30 to 28, and `ExecuteWithVariables` from 107 to 102. The responses do not change (all existing tests pass).
- **An optimization that was tried and not adopted**: allocate the response path nodes from a chunk per execution (cut out with an `atomic` counter). `ExecuteStructFields` dropped to 7089 allocs/op (-45%), but ns/op did not improve (under this machine's load the difference was 500 to 560 µs vs 500 to 520 µs, within noise). The smallest operation's B/op rose about 1.1 times and ns/op about 1.2 times because of the initial allocation of the chunk (`ExecuteSmall`: 917 to 1150 ns). Fewer allocations did not help wall-clock time, so the implementation was reverted. The idea of generating paths lazily (creating them only when an error occurs or a resolver reads the info) would change the arguments of about 10 functions in the `complete` family called from `execGroup`, which is a large change. It is deferred to P13-02 (a candidate for `docs/plan/backlog.md`).
- **subscription**: One event creates a scheduler for that event (one event = one execution. graphql.md §8.4.9), so it costs about 10 allocs (scalar) and about 24 allocs (object with 3 fields). Network writes (to WebSocket / SSE) are not included.

### 9.5 Cost of telemetry hooks

`BenchmarkTracerOverhead`: For 1000 objects, each with one field resolver (the same operation as `ExecuteFieldResolvers`), attach a no-op `exec.Tracer` and measure the cost of the hook itself.

| Case | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| `none` (no tracer in the context. Same as an App without telemetry) | 1575390 | 1149692 | 18810 |
| `operation` (the operation span only) | 1622898 | 1149528 | 18809 |
| `fields` (`graphql.FieldSpans(true)`. The 1000 resolvers make one span each) | 1722149 | 1235624 | 22556 |

- **An App without telemetry adds zero allocs.** Without a tracer, the cost is only one `context.Value` lookup per operation (no allocation. `TestNoTracerNoExtraAllocations`), one comparison with `nil` per resolver call, and one lookup per field error. `ExecuteSmall` is below its value before P10-10 (30 allocs/op): it is now 28. `TestExecuteWithoutATracerAllocatesNoMoreThanBefore` pins this.
- With only the operation span, the cost is a few allocs per operation (the hook call and the `graphql.operation.*` attributes). A per-field span costs about 3.7 allocs per resolver (the path slice, FieldTrace, context, and the end function). A real OpenTelemetry span (about 1 µs or more) comes on top of this. **A list of 1000 elements with a span per field makes 1000 spans, so the default is off** (opt in with `graphql.FieldSpans(true)`).
- The ns/op of `fields` above is within the noise (the `min..max` range), so read it only as a lower bound of the cost. The real cost of a span depends on the OpenTelemetry SDK (for the difference with and without telemetry, see `BenchmarkOff` / `BenchmarkObserved` in `telemetry/bench_test.go`).

## 10. Comparison with FastAPI + uvicorn (P13-01)

P13-01 in PLAN. The same load is applied to two apps with the same specification (FastAPI 0.168.4 + uvicorn, and FastAPI Go), and the results are compared. **The numbers in this section were taken on a shared, busy development machine (macOS). They can be used to judge Q-05 (10x or more on a representative scenario), but not the absolute values or large ratios. A re-measurement on a quiet Linux machine is needed (10.8).**

### 10.1 Conclusions

1. **The goal (Q-05: 10x or more than FastAPI + uvicorn on a representative scenario) is not met in this environment.** In a 1-process, 1-core comparison, throughput is **1.3x to 5.8x** (the light scenarios hello, validate, and di are 2.7x to 4.3x). No scenario reached 10x.
2. **Inside the framework alone, the gap is large** (10.6). The cost of passing one request directly to the app is about 0.9 µs for hello, against about 21 µs for FastAPI (about 23x). validate is 34x, and the 3-level DI is 36x. hello makes 8 allocs/op, so **"10 allocs/op or fewer for hello world" is met.**
3. **The gap over HTTP is still only 3x to 4x, because most of the time is spent outside the framework** (10.7). In the CPU profile for hello, 94% is in the `read` / `write` system calls, and the framework in user space is only a few percent. The macOS loopback has a high read + write cost per request, and FastAPI + uvicorn (httptools + uvloop) pays the same floor. On Linux the floor is lower, so the ratio is expected to rise, but this is **not measured**.
4. **Three causes for missing the goal were confirmed by measurement.** (a) Light scenarios where the server layer and the kernel dominate (item 3 above). (b) `jsonl` calls `Flush` (the `write` system call) for each line, so 99% of the CPU is in `write`. (c) `nested` is heavy to decode (343 allocs/op; the ratio inside the framework is only 3.1x), and 67% of the allocations are building the JSON tree (`jsonx.Object`). All of them are inputs to P13-02 (10.7).
5. **Memory use is small.** With one process, RSS is 21 to 52 MB for Go and 53 to 105 MB for uvicorn. In the all-core setup, uvicorn (18 workers) uses about 1 GB, and Go uses 32 to 61 MB.
6. **The ratios for the all-core setup (`np`) are meaningless in this environment.** The load generator and the machine's load are the limit (10.5).

### 10.2 Environment

| Item | Value |
|---|---|
| CPU / OS | Apple M5 Max (18 cores), macOS 27.2.1 (Darwin 27.2.0, arm64) |
| Go | go1.26.2 darwin/arm64 |
| Python / packages | Python 3.13.6, fastapi 0.168.4, starlette 1.10.0, pydantic 2.14.4, uvicorn 0.58.0, uvloop 0.24.0, httptools 0.9.0 (pinned in `bench/python/uv.lock`) |
| FastAPI Go | Working tree at commit `c192deb`, plus uncommitted changes from other tasks |
| Load generator | `tools/bench/loadgen` (our own. `wrk`, `oha`, and `hey` are not installed on this machine) |
| Run date | 2026-12-24 |
| **Machine load** | **It was not quiet.** In the 144 runs of the main measurement, the load average at the start of each run (18 cores) had a **median of 34, a minimum of 13, and a maximum of 71**. Builds and tests from other agents, Spotlight, and other processes ran at the same time. The value for each run is in `load1` in the result JSON |

### 10.3 Scenarios

They are defined in `bench/scenarios.tsv`. `bench/python/app.py` (FastAPI) and `bench/go/` (FastAPI Go) implement the same behavior. On the Python side, all functions and dependencies are `async def` (the form that is fastest for FastAPI when the code does not block. With `def`, each request goes to the thread pool). The documentation routes were disabled on both sides.

| Name | Request | Content |
|---|---|---|
| `hello` | `GET /` | `{"message":"hello"}`. With a response model |
| `validate` | `GET /items/42?q=foobar&limit=20` | `Path(ge=1)`, `Query(min_length=3, max_length=50)`, `Query(ge=1, le=100)` (with a default value), response model |
| `nested` | `POST /orders` (465-byte body) | Nested JSON (customer, address, items with 5 lines, note). String length, pattern, and numeric constraints. Returned with a response model |
| `di` | `GET /di?tenant=acme` | 3-level dependencies (service, repo, tenant. No cleanup). The handler also receives tenant directly (resolved once per request) |
| `jsonl` | `GET /jsonl` | A validated stream of 1000 lines of `application/jsonl` (about 60 KB) |
| `static` | `GET /static/blob.txt` | `StaticFiles` (a 100 KB file) |

**Confirming that the responses are the same.** Before measuring, `tools/bench/verify` sends the 17 requests in `scenarios.tsv` (the 6 above, plus 11 others: 404, 405, the 422 body, default values, and so on) to both servers. It compares the status, media type, and body (JSON by value, JSONL line by line, everything else as bytes). If they do not match, the measurement does not start. **This time all 17 matched byte for byte** (there were also 0 notes showing differences in JSON text). The `detail` of the 422 is also the same.

### 10.4 Method and reproduction steps

```sh
scripts/bench-compare verify     # check that both servers return the same responses (about 20 s)
make bench-compare               # verify, then measure (about 90 min). Results go to .harness/bench/<date-time>/
scripts/bench-compare ceiling    # upper limit of the measurement system itself (run loadgen against a server that does nothing)
scripts/bench-compare inproc     # cost of the framework alone (no server and no network)
scripts/bench-compare profile nested   # CPU and allocation profile of the Go server
```

You need `go`, `uv`, and `jq`. For the knobs (environment variables) and the contents of the result directory, see `bench/README.md`.

- **Two configurations.** `1p`: 1 process, 1 core (uvicorn `--workers 1`, Go with `GOMAXPROCS=1`). `np`: all cores (uvicorn `--workers 18`, Go with the default `GOMAXPROCS`).
- **Load.** 64 and 256 concurrent connections, keep-alive, one request per connection at a time (closed-loop). After a 3-second warm-up, measure for 30 seconds, **repeat this 3 times**, and take the median. All connections are opened before the measurement (on macOS the listen backlog tops out at 128, so opening all connections at once made the server drop connections. The first version of `loadgen` produced errors with 256 connections for this reason, so it was changed to open connections in steps and finish setting them up before the measurement).
- On the same machine, measure one server at a time (restart the server for each scenario), with the same load generator and the same requests. Both servers run with `--log-level warning --no-access-log`.
- **RSS** is the median of the maximum, taken after each run, of the total resident memory of all server processes (including the uvicorn workers).
- **CPU / request** is the server's total CPU time over its lifetime (user + system), measured by wrapping the server with `/usr/bin/time`, divided by the number of requests answered (the warm-up is estimated from the run's rate). Unlike a count per unit time, this does not drop when other processes take cores, so it is more stable in a busy environment.
- Results are written to `.harness/bench/` and are not committed. The tables below were output by `tools/bench/benchreport`, and the numbers were not edited by hand.

### 10.5 Results

#### Main measurement (30 s × 3 runs, median. Configurations `1p` and `np`, connections 64 and 256)

`py` is FastAPI + uvicorn, and `go` is FastAPI Go. The ratio is go / py. errors is the total of "connection errors + unexpected statuses" (for the 3 runs).

**Configuration `1p` (1 process, 1 core each), 64 connections**

| scenario | py rps | go rps | rps ratio | py p50 ms | go p50 ms | py p99 ms | go p99 ms | py RSS MB | go RSS MB | errors py/go |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| hello | 16,917 | 46,722 | **2.8x** | 3.62 | 1.36 | 6.85 | 2.46 | 54 | 21 | 0 / 0 |
| validate | 12,425 | 46,683 | **3.8x** | 4.93 | 1.33 | 9.34 | 2.78 | 53 | 23 | 0 / 0 |
| nested | 12,339 | 24,317 | **2.0x** | 5.18 | 2.66 | 10.1 | 4.80 | 53 | 24 | 0 / 0 |
| di | 11,651 | 42,813 | **3.7x** | 5.70 | 1.46 | 10.4 | 2.91 | 53 | 23 | 0 / 0 |
| jsonl | 62 | 137 | **2.2x** | 1040 | 455 | 1082 | 926 | 57 | 22 | 0 / 0 |
| static | 950 | 3,615 | **3.8x** | 58.9 | 17.2 | 199 | 59.9 | 69 | 28 | 0 / 0 |

**Configuration `1p`, 256 connections**

| scenario | py rps | go rps | rps ratio | py p50 ms | go p50 ms | py p99 ms | go p99 ms | py RSS MB | go RSS MB | errors py/go |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| hello | 15,739 | 44,119 | **2.8x** | 16.0 | 5.70 | 20.7 | 8.00 | 56 | 26 | 0 / 0 |
| validate | 11,895 | 38,885 | **3.3x** | 21.2 | 6.34 | 27.9 | 9.60 | 56 | 30 | 0 / 0 |
| nested | 9,528 | 32,308 | **3.4x** | 24.3 | 7.49 | 76.8 | 15.0 | 56 | 31 | 0 / 0 |
| di | 9,501 | 40,586 | **4.3x** | 26.9 | 6.21 | 32.0 | 9.09 | 56 | 30 | 0 / 0 |
| jsonl | 68 | 133 | **1.9x** | 4096 | 893 | 4259 | 7406 | 66 | 28 | 0 / 0 |
| static | 955 | 5,526 | **5.8x** | 248 | 36.4 | 512 | 118 | 105 | 52 | 0 / 0 |

**Configuration `np` (all cores. uvicorn with 18 workers, Go with 1 process), 64 connections**. Do not quote the ratios in this table (see the note below).

| scenario | py rps | go rps | rps ratio | py p50 ms | go p50 ms | py p99 ms | go p99 ms | py RSS MB | go RSS MB | errors py/go |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| hello | 49,234 | 64,405 | 1.3x | 1.20 | 0.87 | 3.74 | 3.17 | 998 | 32 | 0 / 0 |
| validate | 50,556 | 55,832 | 1.1x | 1.07 | 0.92 | 4.29 | 3.81 | 998 | 35 | 0 / 0 |
| nested | 43,976 | 42,504 | 1.0x | 0.95 | 0.94 | 5.31 | 6.21 | 997 | 40 | 0 / 0 |
| di | 35,832 | 60,391 | 1.7x | 1.33 | 0.89 | 5.95 | 3.23 | 998 | 34 | 0 / 0 |
| jsonl | 124 | 242 | 2.0x | 549 | 182 | 1098 | 1294 | 1008 | 35 | 0 / 3 |
| static | 1,036 | 1,305 | 1.3x | 42.5 | 34.3 | 283 | 227 | 1033 | 33 | 0 / 0 |

**Configuration `np`, 256 connections** (again, do not quote the ratios)

| scenario | py rps | go rps | rps ratio | py p50 ms | go p50 ms | py p99 ms | go p99 ms | py RSS MB | go RSS MB | errors py/go |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| hello | 50,378 | 64,947 | 1.3x | 4.80 | 3.81 | 15.2 | 9.86 | 1003 | 40 | 0 / 0 |
| validate | 51,483 | 59,415 | 1.2x | 4.29 | 3.74 | 14.7 | 15.2 | 1004 | 47 | 0 / 0 |
| nested | 51,747 | 47,364 | 0.9x | 4.00 | 2.40 | 16.3 | 28.9 | 1004 | 61 | 0 / 0 |
| di | 51,082 | 66,682 | 1.3x | 4.16 | 3.74 | 14.0 | 8.00 | 1004 | 43 | 0 / 0 |
| jsonl | 163 | 239 | 1.5x | 1556 | 487 | 4162 | 6750 | 1025 | 48 | 177 / 643 |
| static | 584 | 763 | 1.3x | 365 | 223 | 1458 | 1622 | 1063 | 56 | 0 / 0 |

**Notes on reading `np`.**

- **The `np` results for hello, validate, nested, and di are capped by the limit of the measurement system.** When the same `loadgen` is run against a server that does nothing (`tools/bench/ceiling`), the 12 runs (measured 3 times each before and after the main measurement) reach only 72 to 82k rps at 64 connections and 67 to 78k rps at 256 connections (about 70 to 80k). The 4 `np` scenarios run at 42 to 67k for Go and 36 to 52k for Python, which is between 60% of the limit and the limit itself. In other words, **the numbers measure the load generator, loopback, and machine load, not the server's capacity**. From this table, you cannot say "X times on all cores".
- The `np` results for `jsonl` and `static` do not reach the limit, but **they do not grow in proportion to the cores** (Go's `jsonl` goes from 137 rps at `1p` to 242 rps at `np`, and Python's goes from 62 to 124). Both stop at about 2x, which shows that only about 2 of the 18 cores were usable. This matches the machine's load average of 35 to 45.
- For `jsonl` with 256 connections in `np`, read errors that cut the connection occurred (mostly `read: EOF`): 643 for Go and 177 for Python, over the 3 runs, against about 20k requests for Go and about 15k for Python. The cause was that clients on slow connections did not send their next request within 5 seconds, so the server's keep-alive timeout (default 5 seconds) closed them. When the Go server was run with `--timeout-keep-alive 120`, the errors were 0 under the same load (one isolation run; not included in the table). However, the fact that some connections waited from several seconds up to 20 seconds (p99 4 to 7 seconds, max in the 20-second range) is a separate problem, and it was added to the hypotheses in 10.7.

#### Another run (15 s × 3 runs, configuration `1p`, 64 connections. An extra run added to measure CPU / request)

The same configuration, run again (`DURATION=15s CONNS=64 CONFIGS=1p make bench-compare`. Load average had a median of 19 and a maximum of 45). **With the same configuration, Python's `nested` changed from 12.3k to 22.4k rps.** This is how large the run-to-run variation can be in a busy environment. For the 48 series of the main measurement (implementation × configuration × scenario × connections), the range of the 3 rps values (maximum minus minimum) divided by the median was 14% at the median and 450% at the maximum (`static` in `np`).

| scenario | py rps | go rps | rps ratio | py p50 ms | go p50 ms | py p99 ms | go p99 ms | py RSS MB | go RSS MB |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| hello | 17,296 | 47,103 | **2.7x** | 3.55 | 1.33 | 6.08 | 2.46 | 55 | 23 |
| validate | 13,046 | 50,811 | **3.9x** | 4.80 | 1.17 | 9.09 | 3.42 | 55 | 24 |
| nested | 22,408 | 29,961 | **1.3x** | 2.66 | 2.03 | 5.31 | 4.29 | 55 | 24 |
| di | 13,768 | 57,378 | **4.2x** | 4.42 | 1.04 | 8.32 | 2.53 | 55 | 23 |
| jsonl | 98 | 137 | **1.4x** | 614 | 463 | 827 | 909 | 58 | 24 |
| static | 1,448 | 2,814 | **1.9x** | 43.5 | 21.2 | 59.9 | 64.0 | 68 | 29 |

#### CPU / request (configuration `1p`, the other run above. Server CPU time ÷ number of requests)

| scenario | py µs/req | go µs/req | py / go |
|---|---:|---:|---:|
| hello | 57.2 | 16.0 | **3.6x** |
| validate | 65.5 | 17.5 | **3.7x** |
| nested | 47.1 | 31.8 | **1.5x** |
| di | 73.4 | 16.4 | **4.5x** |
| jsonl | 9,613 | 7,231 | **1.3x** |
| static | 991 | 287 | **3.5x** |

The CPU ratios are 1.3x to 4.5x, which is the same range as the rps ratios. Because this is the sum of user + system, **both include kernel time (loopback read / write)** (for Go's hello, 32 of the 53 seconds of total server CPU are system time. For Python, 16 of 53 seconds).

### 10.6 Cost of the framework alone (excluding the server and the network)

`scripts/bench-compare inproc`. FastAPI calls the ASGI app directly (`bench/python/inproc.py`. The median of 3000 calls × 7 runs on uvloop). FastAPI Go calls `App.ServeHTTP` with a `ResponseWriter` that keeps nothing (the median of `go test ./bench/go -bench Scenarios -benchmem -count=5`). The Python numbers for `jsonl` and `static` are not in the table, because the direct-call method does not match reality for them (`jsonl` is slower than the CPU time via uvicorn).

| scenario | FastAPI µs/req | FastAPI Go µs/req | ratio | Go allocs/op | Go B/op |
|---|---:|---:|---:|---:|---:|
| hello | 20.9 | 0.90 | **23x** | **8** | 1,044 |
| validate | 41.6 | 1.21 | **34x** | 13 | 1,397 |
| nested | 46.4 | 15.2 | **3.1x** | 343 | 12,573 |
| di | 56.5 | 1.59 | **36x** | 21 | 1,590 |
| jsonl (1000 lines) | - | 854 | - | 6,927 | 266,832 |
| static (100 KB) | - | 706 (min..max 358..1358) | - | 46 | 35,579 |

- **The Q-05 goal of "10 allocs/op or fewer for hello world" is met** (8 allocs/op. The benchmark calls `App.ServeHTTP`. A real `net/http` server adds allocs when it reads the request. See 10.7).
- Inside the framework, hello, validate, and di are 23x to 36x, which is above the 10x goal. **The ratio over HTTP falls to 3x to 4x because the server layer and kernel costs dominate** (next section).
- `nested` is only 3.1x and makes 343 allocs/op. This is the furthest behind.
- Go, measured again at a different (quieter) time, gave hello 0.61 µs, validate 0.98 µs, nested 11.8 µs, and di 1.28 µs. The values vary by several tens of percent.

### 10.7 Causes of the gap to the goal (inputs to P13-02)

With `scripts/bench-compare profile <scenario>`, a 20-second CPU profile and allocation profile were taken with configuration `1p` and 64 connections (pprof. For the Go server, `BENCH_PPROF_ADDR`).

| Scenario | Top of CPU profile (flat) | Reading |
|---|---|---|
| hello | `syscall.rawsyscalln` 94.0% (`Write` cumulative 57%, `Read` 37%), `runtime.kevent` 4.1%. `core.(*App).ServeHTTP` is under 1% | **98% of the CPU is I/O with the OS. The framework is not visible** |
| nested | `rawsyscalln` 90.1%, `kevent` 2.7%. `core.(*App).ServeHTTP` is 4.9% cumulative (decoding (`jsonx` and `schema`) about 3%, encoding about 1%) | Same as above. The framework itself is about 5% |
| jsonl | `rawsyscalln` 99.8%. `bufio.(*Writer).Flush` cumulative **99.4%** (`StreamingResponse.stream` → `flushStream` → `FlushError`) | **One `write` per line. 1000 lines = 1000 system calls**. CPU per request is 7.2 ms (`App.ServeHTTP` alone is 0.85 ms) |

Allocations (`alloc_objects`):

| Scenario | Top | Reading |
|---|---|---|
| hello | `net/textproto.readMIMEHeader` 18%, `MIMEHeader.Set` 11%, `http.Header.Clone` 10%, `uvicorn.newGuardWriter` 6% | Dominated by `net/http` request reading and the `uvicorn/` layer (the guard's `ResponseWriter`) |
| nested | **`jsonx.(*parser).str` 37%, `jsonx.(*Object).Set` 30%**, `parser.array` 5%, `parser.object` 5% (`jsonx` is 78% cumulative) | **Two steps: JSON is read into a `jsonx.Object` tree, then packed into a struct**. About 70% of the allocations are building the tree |
| jsonl | The `registerJSONL` handler (line generation. `"row " + i` and the `Tags` slice) 50%, `reflect.unsafe_New` 32%, `bytes.Clone` 16% | About 7 allocs per line. Copies for validation and per-line buffer copies |

Hypotheses (not yet verified. To be tried in order in P13-02):

1. **Reduce the cost of the server layer (`uvicorn/` and `net/http`).** For light scenarios, about 98% of the CPU is OS I/O and `net/http`, and the framework's sub-1 µs cost is lost in the noise. To get closer to 10x: (a) reduce the number of `read` / `write` calls per connection (check with `strace` / `dtruss` whether the response headers and body are sent in one `write`, and whether request read-ahead causes extra `read` calls), (b) reduce the allocations in `net/http` (`readMIMEHeader`, `Header.Clone`, the guard's `ResponseWriter`), and (c) measure on Linux (the macOS loopback has a high read / write floor. If the floor drops on a quiet Linux machine, the 23x to 36x framework gap should become visible).
2. **Thin out the `Flush` calls for `jsonl`.** FastAPI also sends one ASGI message per item, but uvicorn can combine them into one write. Go calls `Flush` for each item, which gives 1000 `write` calls. Just "flush when the handler blocks, and when the buffer reaches a fixed amount (for example 4 to 16 KB)" would make a request need only a few `write` calls. The observable behavior (line separators, `application/jsonl`) does not change. A stream that is slow to produce needs each item sent immediately, so the policy is to send when "the next item does not come out right away".
3. **Reduce `nested` decoding to one pass.** Currently `jsonx` builds a tree of `Object` (sequences of key-value pairs), and `schema` fills the struct from it. 67% of the allocations are building the tree (`parser.str` and `Object.Set`), for 343 allocs/op. A single-pass decoder that fills the struct directly from the JSON token stream would almost eliminate the allocations in `jsonx` (matches the architecture.md policy and the "single-pass decoder" item of P13-02 in PLAN).
4. **Fairness with many connections.** For `jsonl` with 256 connections, p99 is 4 to 7 seconds and max is in the 20-second range. With a fair queue, the wait per request should be `256 × 7 ms ÷ cores`, which is a few hundred ms, so the variance is large. The hypothesis is that blocking `write` per line occupies several hundred OS threads at the same time, and some connections starve on the runtime scheduler and the macOS thread scheduler. Reducing the number of `write` calls as in hypothesis 2 should ease this, and the effect will be confirmed by re-measuring.
5. `static` (Go at 1 core, 2.8 to 5.5k rps = about 280 to 550 MB/s): check whether `sendfile` is used. If the wrapping of `ResponseWriter` in `uvicorn` hides `io.ReaderFrom`, `sendfile` is not used and the copy happens in user space.

### 10.8 Constraints and conditions for redoing the measurement

- **Busy machine.** The median load average was 34 (18 cores). In the two runs of `1p`, the results were close: `hello` at 2.7x to 2.8x and `validate` at 3.8x to 3.9x. But the ratios for `nested` and `static` moved between 1.3x and 3.4x, and between 1.9x and 5.8x. **Read the "X times" ratios to one significant digit.**
- **macOS loopback.** For light scenarios, OS I/O dominates, so the ratios come out low. Values on Linux are different. **A performance claim for a release, or a judgment on the 10x goal, needs a re-measurement on a quiet Linux machine** (use `make bench-compare` and `scripts/bench-compare ceiling` with the same steps. It is better to run the load generator on a separate machine. If `wrk` / `oha` are available, also do a fixed-rate measurement).
- **The load generator runs on the same machine.** The 4 light `np` scenarios are capped at the limit (10.5). Comparing all-core configurations needs a stronger load generator (`wrk`, a multi-process `loadgen`, or a separate machine).
- **Closed-loop.** `loadgen` sends the next request only after receiving the previous response. Under overload, the latency comes out small (coordinated omission). Read p50 / p99 as "values at that number of concurrent connections". Do not use them for claims about latency at a fixed rate.
- **Number of Python workers.** `np` uses 18 uvicorn workers, and `1p` uses 1. Tuning the number of workers (fewer than the number of cores) was not tried. `gunicorn` + uvicorn workers were not tried either.
- **How FastAPI is written.** `async def` was used. Fast serializers such as `orjson` were not used (FastAPI 0.168 defaults kept).
- Results for each run are in `.harness/bench/<date-time>/` (not committed). The tables in this section were taken from 4 runs on 2026-12-24 (main measurement `p13-01`, the other run `p13-01-cpu`, `inproc`, and `profile`).

## 11. Optimization record (P13-02)

Based on measurements, changes were made in order to address the causes that P13-01 (section 10) found. **The numbers in this section were also taken on a shared, busy development machine (macOS, load average 25 to 43).** "Before" and "after" were compared by running two binaries (or test binaries) built from the same working tree, alternately, in the same time period. Numbers from different time periods (the tables in section 10 and section 11) are not put side by side to make ratios. Absolute values are not claimed.

**How the "before" was built.** Builds with the changes disabled were made temporarily (per-line `Flush`, double wrapping with the guard's `io.LimitReader`, and `DecodeJSON` always returning `false`). Other changes (such as removing the boxing of `jsonx` keys) are in both builds.

### 11.1 Summary of results

| Item | Before | After | Basis |
|---|---|---|---|
| Server `write` calls per request for `jsonl` (1000 lines) | 1002 | about 22 | 11.2. `BenchmarkServerRequests/jsonl` (loopback TCP, net/http. Counts the calls to `Write` on the connection) |
| Time per `jsonl` request (same as above) | 7.1 to 7.4 ms | 1.4 to 1.6 ms (about 5x) | Same as above, `-count=5` |
| `jsonl` throughput (`1p`, 64 connections, including the uvicorn layer, `loadgen`) | 135 to 143 rps | 802 to 832 rps (about 5.8x) | 11.2, 2 alternating runs each in the same time period |
| `jsonl` p99 / max with 256 connections | 3.4 to 4.2 s / 10.5 to 11.7 s | 0.41 to 0.47 s / 0.41 to 0.49 s | 11.2 |
| `nested` allocations (`App.ServeHTTP` direct) | 291 allocs/op (down from 343 in 10.6; removing the boxing of `jsonx` keys alone brought it to 291) | **66 allocs/op** | 11.3, `BenchmarkScenarios/nested` |
| `nested` time (same as above) | 16.5 to 17.7 µs | 10.4 to 11.3 µs (about 1.6x) | Same as above, 3 alternating runs |
| `nested` throughput (`1p`, 64 connections, `loadgen`) | 24.2 to 25.2k rps | 29.3 to 30.5k rps (about 1.2x) | 11.3, 2 alternating runs each |
| `static` allocation per request (including the uvicorn layer, loopback) | 43.5 KB/op | 9.2 KB/op | 11.4. `BenchmarkUvicornRequests/static` |
| `static` throughput (`1p`, 64 connections) | 2.0 to 2.5k rps (p99 162 to 195 ms) | 3.6 to 4.0k rps (p99 35 to 69 ms) | 11.4 |
| `hello` (`1p`, 64 connections) | 43.6 to 45.1k rps | 44.9 to 46.4k rps | The difference is within the variation. 11.5 |

**Comparison with FastAPI (measured alternately with FastAPI in the same time period. `1p`, 64 connections, 8 s × 2 runs. Run with `SCENARIOS` and `RUNS` of `scripts/bench-compare run` narrowed down. The 17 verify cases matched).**

| scenario | py rps | go rps | ratio (go / py) | Ratio in section 10 (64 connections) |
|---|---:|---:|---:|---:|
| hello | 16.6k to 17.1k | 46.9k to 56.5k | 2.7x to 3.3x | 2.7x to 2.8x |
| nested | 11.4k to 11.6k | 30.4k | **2.6x** | 1.3x to 2.0x |
| jsonl | 63 | 806 to 831 | **12.8x to 13.2x** | 1.4x to 2.2x |
| static | 1.0k to 1.1k | 4.0k to 4.2k | 3.7x to 4.2x | 1.9x to 3.8x |

- **Only `jsonl` went above 10x with `1p` in this environment.** CPU time per request is about 16 ms for Python and about 1.2 ms for Go (about 13x. CPU estimate from `bench-compare`. The request count is estimated from the rate).
- **hello, validate, di, nested, and static do not reach 10x** (2.6x to 4.2x). The reason, as in 10.1 and 10.7, is that most of the CPU goes to the OS `read` / `write` and `net/http`, not to the framework cost (`App.ServeHTTP` for `hello` takes 0.5 to 0.9 µs, and one request over HTTP takes about 20 µs. 11.5).
- **The policy of D-110 does not change.** This table also uses values from a busy macOS machine, so the ratios are not written in the README or on the public site. The re-measurement on a quiet Linux machine (input 6 of P13-02) was not possible in this environment.
- CPU time per request (`cpu.*.json` from `bench-compare`) showed no before/after difference in this run: for `nested`, Go took about 32.5 µs (the other run in section 10 gave 31.8 µs). The `nested` rps falls within the range of the three runs in section 10 (24.3k, 30.0k, and 32.3k), so **the numbers in section 10 and the numbers this time must not be compared directly as "before and after"**. The "before" and "after" in the table above are values from alternating runs in the same time period.

### 11.2 `jsonl`: thin out `Flush` (inputs 2 and 4)

**Change.** The write loop in `core/responses.StreamingResponse` stops calling `Flush` for each chunk. It calls `Flush` only in the following cases.

1. When the bytes written but not yet flushed reach 16 KiB.
2. When the producer (the handler's iterator) does not produce the next chunk right away. If the receiving `select` is empty, it yields the processor to the producer with `runtime.Gosched`, up to 32 times, and waits. If the chunk still does not come, it calls `Flush` and then blocks (the producer is waiting, so the client can see what is already there). The wait stops at whichever comes first: 32 `Gosched` calls or 250 µs. (This caps how long the last item's `Flush` can be delayed when the CPU is saturated and `Gosched` is slow. Added in response to review. `TestAwaitProducer`.)
3. Before the stream ends (normal end, a producer error, a panic, exceeding Content-Length, or a deadline). It flushes the rest before it returns the error, so even on an interrupted connection, the chunks sent up to then arrive.

The `Flush` of the headers (before the first chunk), backpressure (a channel with capacity 1), disconnect detection, and the order of errors are unchanged.

**Why the `Gosched` wait is needed.** If the receive is empty and the code calls `Flush` with no wait, then even with ordinary JSONL, where the producer's next line comes out within a few microseconds, almost every line gets a `Flush`. Measurement (loopback net/http, 1000 lines): with 0 yields, 336 to 383 writes/op; with 32 yields, about 22 writes/op. In the case of a waiting producer, the cost of the wait is a few microseconds, which is less than a `Flush` (the `write` system call).

**loopback net/http (`go test ./bench/go -bench ServerRequests/jsonl -benchmem -count=5`).**

| | writes/op | ns/op | allocs/op |
|---|---:|---:|---:|
| Before (`Flush` per line) | 1002 | 7,130,383 to 7,381,218 | 7006 |
| After (`GOMAXPROCS=18`) | 21.7 to 22.4 | 1,417,292 to 1,592,238 | 7037 |
| After (`-cpu 1`) | 20.0 to 21.6 | 1,103,738 to 1,533,480 | 7026 to 7031 |

**`loadgen` (`1p`, including the uvicorn layer, alternating runs in the same time period).**

| | Connections | rps | p50 | p99 | Max |
|---|---:|---:|---:|---:|---:|
| Before | 64 | 143, 135 | 438, 207 ms | 877 ms, 5.7 s | 1.3 s, 8.0 s |
| After | 64 | 802, 832 | 81, 77 ms | 95, 85 ms | 102, 87 ms |
| Before | 256 | 139, 151 | 137, 942 ms | 4.2 s, 3.4 s | 11.7 s, 10.5 s |
| After | 256 | 732, 665 | 348, 389 ms | 405, 471 ms | 412, 486 ms |

**Input 4 (the tail with 256 connections) was resolved by reducing the number of `write` calls.** The p99 and max came into line with values close to the expected fair-queue figure (in the 0.3 s range from `256 × 1.3 ms ÷ 1`). The hypothesis (per-line blocking `write` occupies OS threads, so some connections starve) has not been tested directly by isolating the cause (observing the starvation itself). But the problem went away when `write` was cut to 1/45, so it is at least the main cause.

**Compatibility.** Observable behavior (body bytes, line separators, `Content-Type`, behavior on disconnect, errors in the middle of a stream, backpressure, the SSE keep-alive) does not change. What changes is **the `Flush` boundaries, that is, the boundaries of HTTP chunks (one chunk of `Transfer-Encoding: chunked`)**. With a fast producer, adjacent items become one chunk. An HTTP client reads the body as a byte stream, so the meaning does not change (RFC 9112). But the detail differs from FastAPI + uvicorn's "one ASGI message = one chunk". The golden tests in `core` (`TestStreamGolden`, `TestSSEGolden`) record FastAPI's message boundaries, so the comparison was loosened to "the bytes are the same, and the recorded boundaries are a subset" (`coalescedEqual`, `coalescedPrefix`). With a waiting producer, one `Flush` per item is kept (`TestStreamingResponseFlushesBeforeTheProducerWaits`, the existing `TestStreamFlushesEachItem`, `TestSSEFlushesEachEvent`). Recorded in `docs/compat.md` 4.68.

### 11.3 `nested`: single-pass decoding (input 3)

**Change.**

1. `jsonx` parser: stopped boxing object keys into `any` and converting them back to `string` (one allocation per key). Added `Scanner` (`internal/jsonx/scan.go`), which reads tokens without building a value tree.
2. `schema.(*Decoder).DecodeJSON` (`schema/decode_json.go`): writes directly from JSON bytes into a struct. It is an **optimistic fast path**. It needs no type conversion and accepts only documents that satisfy all constraints (for example, a JSON string into a string, an integer into an integer, a number into a float). For everything else (lax conversion, constraint violations, members that are not read, invalid JSON, duplicate keys, unknown keys with `extra:"forbid"`, missing required members, `dst` not being the zero value), it **returns `false` without touching `dst`**, and the caller decodes the same document through the existing tree path. So **the `detail` of 422 (`loc`, `msg`, `input`, `ctx`, and order) is still created by the existing path and does not change at all**. The fast path only lowers the cost of the success case.
3. Where it is used: the request body (`internal/params`. The syntax check runs first with `schema.CheckJSON`, so the order of `BodyJSONError` does not change. The tree is built for the first time only when the fast path refuses, when `RequestValidationError.Body` is needed, or when there are several body parameters), validation of the response model (`validate` in `core`, a round trip that reads back the encoder's output), and `TypeAdapter.ValidateJSON`.

For members of types that the fast path does not read (`Opt`, `any`, types with conversion such as `time.Time`, unions, recursive types, the `Validate` hook, `json.Unmarshaler`, maps, arrays, and structs with more than 64 members), it refuses **only when that member has a value** (if there is no value, default handling is the same).

**Equivalence checks.** `schema/decode_json_test.go` checks, with a corpus and fuzzing (`FuzzDecodeJSONMatchesDecode`), that "if the fast path accepts, the tree path also accepts and gives the same value" and that "anything the tree path refuses, the fast path also refuses." `FuzzScannerMatchesParse` in `jsonx` checks that `Scanner` reads the same documents as `Parse` with the same values, and does not accept what `Parse` refuses. The compatibility tests (`compat/`, the golden tests in `core`, and the 422 tests) pass without changes.

**`nested` (465-byte body, `BenchmarkScenarios/nested`, `App.ServeHTTP` direct).**

| | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| Value in 10.6 (P13-01) | 15,200 | 12,573 | 343 |
| Before (no fast path. The removal of key boxing is included) | 16,492 to 17,720 | 11,788 to 11,790 | 291 |
| After | 10,384 to 11,261 | 5,219 | **66** |

The remaining 66 are: string copies (16 for the request and 16 for reading back the response), `reflect.New` / `MakeSlice`, and allocations for the request and response bodies.

**`schema` benchmark (`BenchmarkDecode`, `parse+decode` is `ValidateJSON`).**

| | Elements | ns/op | allocs/op |
|---|---:|---:|---:|
| `parse+tree+decode` (two passes that build a tree) | 1 | 1,314 to 1,345 | 50 |
| `parse+decode` (fast path) | 1 | 840 to 965 | 12 |
| `parse+tree+decode` | 100 | 100,881 to 111,123 | 2,829 |
| `parse+decode` | 100 | 63,659 to 69,544 | 408 |

### 11.4 `static`: sendfile (input 5)

**Check.** `trackedWriter` in `core` and `trackWriter` in `staticfiles` forward `io.ReaderFrom`, and the app layer passes the file to `ReadFrom` (`bench/go/sendfile_test.go`). **The problem was in the guard of the uvicorn layer (`guardRW.readFrom` in `uvicorn/httpguard.go`).** When Content-Length was declared, it wrapped the `io.LimitedReader` that it received (created by `FileResponse`) in another `io.LimitReader`. Because net's `sendFile` looks only one level into an `io.LimitedReader`, it could not find the file, and the transfer fell back to a copy in user space (net/http's 32 KB buffer).

**Change.** If the reader is already an `io.LimitedReader`, it is rebuilt as an `io.LimitedReader` that points directly at the underlying file (the limit is the smaller of the two). The caller's `N` is reduced by the amount read and returned. Detection of overrun (a body longer than declared becomes `http.ErrContentLength`) does not change. `TestGuardKeepsSendfilePossible` (6 cases) checks that the reader passed to `ReadFrom` of the wrapped writer is either "the file, or the file wrapped in one level of `io.LimitedReader`."

**Effect.** B/op of `BenchmarkUvicornRequests/static` (loopback, including the uvicorn layer) went from 43,484 to 43,875 (before) to 9,161 to 9,429 (after). The user-space copy buffer is gone. **This is direct evidence that sendfile is now used.** The timing varies a lot (before 466 to 1123 µs, after 447 to 1969 µs, 4 alternating runs), so this benchmark cannot show a difference in time. With `loadgen`, it went from 2.0 to 2.5k to 3.6 to 4.0k rps (p99 from 162 to 195 ms to 35 to 69 ms. 2 alternating runs each in the same time period).

### 11.5 `hello`: syscalls and allocations in net/http and the uvicorn layer (input 1)

- **System calls.** On the server side, the connection's `Write` is called once per request (writes/op for `BenchmarkServerRequests/hello` is 1.000). The headers and body are already combined into one write. The number of `read` calls was not counted (`strace` / `dtruss` are not available on this machine, and there is no way to count the connection's `Read` calls from the Go side that reaches the reads inside net/http). A net/http server reads from the connection at least once per request. **No room to reduce the write side was found. The read side is not yet checked.**
- **Allocations.** The uvicorn layer (the guard's `ResponseWriter`, default headers, timeouts) makes 5 allocs and takes about 330 ns (`BenchmarkGuard`). One loopback request takes about 80 to 100 µs, so this is **under 0.4%**. `Header.Clone` and `readMIMEHeader` are allocations in net/http (and, in this benchmark, on the client side), and the app cannot reduce them. The idea of merging the guard's `newGuardWriter` into one allocation was not adopted, because its effect could not be measured.
- **Conclusion.** In this environment, the throughput of `hello` with `1p` (44.9 to 56.5k rps) is close to the floor of net/http and OS I/O (67 to 75k rps in the ceiling measurement. 10.5). Beyond this point, the issue is not framework optimization. It is either the server (a custom HTTP/1 implementation to replace `net/http`) or the OS (Linux).

### 11.6 Judgment on the goal (Q-05) and what remains

- **"10 allocs/op or fewer for hello world" is met** (8 allocs/op. `App.ServeHTTP` direct).
- **"10x or more on representative benchmarks" depends on the scenario.** `jsonl` is 12.8x to 13.2x, which meets the goal in this environment. `hello`, `validate`, `di`, `nested`, and `static` are 2.6x to 4.2x, which does not meet it. The ratio inside the framework alone (`inproc`, 10.6) is 23x to 36x for hello, validate, and di. The remaining gap is the cost of the server and kernel floor (11.5).
- **Not done yet.** (a) Re-measurement on a quiet Linux machine (input 6. Also `wrk` / `oha`, or a load generator on a separate machine). A claim of 10x comes after this. (b) Re-measurement of `validate` and `di` (this time only `hello`, `nested`, `jsonl`, and `static` were measured). (c) Re-measurement of the all-core configuration (`np`) (the measurement system is the limit, as in 10.5). (d) Extending `DecodeJSON` to types it does not read (`Opt`, map, arrays, `time.Time`, and so on).
