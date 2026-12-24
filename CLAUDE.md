# CLAUDE.md — FastAPI Go

このファイルは本リポジトリで作業する Claude（および人間の開発者）向けの指針である。
プロジェクトの目的・設計・規約・作業手順を定める。**計画・タスク・進捗は `PLAN.md` で管理する**（本ファイルに進捗は書かない）。
設計を変更した場合は、本ファイルと `PLAN.md` の決定ログ（Decision Log）を同時に更新すること。

**開発は Claude Code のサブエージェントで進める。** メインセッションがオーケストレータを務め、タスクの区分に応じてモデルを割り当てる（割り当ては §15.1、運用は §15、開発ハーネスは §16）。

## ドキュメントの読み方

本ファイルは全エージェントが毎回自動で読むので、**常に必要な規則だけ**を置く。それ以外は、まず依頼文の「参照」に挙がった節を読み、足りなければ下表と索引 [`docs/README.md`](docs/README.md) で探して**該当ファイルの該当節だけ**を読む（全文を取り込む `@` インポートは使わない。構造の設計は [`docs/design/doc-structure.md`](docs/design/doc-structure.md)）。
§1・§2・§4〜§9・§11・§15・§16 の詳細は移動済みで、ここには**同じ番号の見出しと要点**だけを残した。移動先も元の節番号を使うので、「CLAUDE.md §16.7」のような参照は移動先の同じ番号で引ける。

| こういうとき | まず読むもの |
|---|---|
| 公開 API・タグ・DI・レスポンス・例外 | `docs/design/api.md`（正）、対応する `docs/reference/*.md` の節と `.ref/` の原典 |
| パッケージ構成・処理の層・goroutine | `docs/design/architecture.md` §4・§7 |
| ファイルの置き場所・実装パッケージ（`core/…`）の層・ファサードの生成 | `docs/design/layout.md` §2.4・§3.2・§3.6・§4 |
| `schema/`（検証・エラー文言・JSON Schema） | `docs/reference/pydantic.md` §0.3（タスク別の参照先） |
| uvicorn / GraphQL / gRPC | `docs/reference/uvicorn.md`、`docs/design/graphql.md`、`docs/design/grpc.md` |
| タスクの運用・ハーネスの改修 | `docs/harness/orchestration.md`、`docs/harness/design.md` |

## 1. 目的

FastAPI Go は、Python の **FastAPI**（とその土台の Starlette・Pydantic）と ASGI サーバ **uvicorn** を Go で再実装した REST API フレームワークである。
型を宣言するだけで検証・DI・OpenAPI 3.1・Swagger UI / ReDoc が手に入る FastAPI の機能・拡張性・開発体験を、Go の利点（goroutine による真の並列処理、静的型とジェネリクス、起動時のコンパイル、単一バイナリ）と両立させる。uvicorn 相当のサーバ（`uvicorn` パッケージ）と、REST と同じモデル・DI・検証で動く GraphQL・gRPC を同梱する。全文は [`docs/design/architecture.md`](docs/design/architecture.md) §1。

**成功の定義**: (1) FastAPI 公式ドキュメント（tutorial、advanced）の各ページ相当を書け、同じリクエストに対してステータス・JSON（422 を含む）・主要なヘッダ・OpenAPI が一致する。(2) FastAPI + uvicorn よりスループットとレイテンシが大幅に良い（代表的なベンチマークで 10 倍以上が目標）。(3) Go 開発者にとって自然である（`net/http` 互換、`context.Context`、`error`、`go build` / `go test` だけで完結）。

### 非目標
- Python コードとのソース互換、および Python 実行環境との相互運用。
- ASGI プロトコルそのものの再現。Go では `http.Handler` が ASGI の役割を担う。
- Pydantic v1 互換。
- FastAPI / Starlette の deprecated API（`on_event`、`example=`、`regex=`、`ORJSONResponse`、`routes=` など）。
- Python 固有の実装上の工夫の模倣（threadpool、anyio、ContextVar のトリックなど）。

## 2. 参照実装

実装の正（authority）は **ドキュメントではなく参照実装のソースコードとテスト**とする。

| 参照 | バージョン | commit | 主に対応する本プロジェクトの部分 |
|---|---|---|---|
| fastapi/fastapi | 0.168.4 | `7cc661e` (2026-12-22) | ルートパッケージ `fastapi`、`openapi/`、`security/`、`fastapitest/` |
| Kludex/starlette | 1.10.x | `a82d635` (2026-12-19) | `internal/routing`、Request/Response、`middleware/`、`staticfiles/`、`templating/` |
| Kludex/uvicorn | 0.54 以降 | `2a9369d` (2026-12-19) | `uvicorn/` |
| pydantic/pydantic（pydantic-core は同リポジトリの `pydantic-core/` サブツリー。`.ref/pydantic-core` はそこへの symlink） | 2.14.4（pydantic-core 2.50.5） | `1642a81` (2026-11-19) | `schema/`（エラー型・メッセージ、JSON Schema 生成） |

- **参照ソース**は `.ref/` に置く（gitignore 済み、**読み取り専用**。取得・更新は `make ref`）。**調査ノート**（`docs/reference/*.md`）は便宜的な要約である。**挙動の細部を実装する際は必ず `.ref/` の原典で再確認する。** 各ノートの範囲と旧来の取得手順は [`docs/README.md`](docs/README.md) §2。
- FastAPI の現行版は古い知識と大きく異なる（lazy な include_router、`Depends(scope=..., max_concurrency=...)`、body limit、JSONL / SSE ほか）。差分は `docs/reference/fastapi-core.md` §0。

## 3. 設計原則

1. **観測可能な挙動は FastAPI 互換、API の形は Go らしく。**
   - 互換性の優先順位は次のとおり。
     1. HTTP ステータス
     2. レスポンス JSON（特に 422 の `{"detail":[{"type","loc","msg","input","ctx"}]}`）
     3. ヘッダ
     4. OpenAPI JSON
     5. ログ形式
   - API は Go の慣習に従う。違反しない範囲で FastAPI の名前（`APIRouter`、`HTTPException`、`BackgroundTasks`、`UploadFile` など）を使う。
2. **型が唯一の真実（Single Source of Truth）。** Go の struct とタグの宣言 1 つから、次のものを生成する。
   - 入力の抽出と検証
   - シリアライズ
   - JSON Schema / OpenAPI
   - DI グラフ
   - GraphQL スキーマ
   - protobuf 記述子
3. **起動時にすべてを解決し、ホットパスでは反射を最小にする。**
   - `App.Build()`（初回リクエスト時、`uvicorn.Run`、TestClient、OpenAPI 出力のいずれかで自動実行）で次のものをコンパイルする。
     - ルートテーブル
     - 依存グラフ
     - コーデック
     - OpenAPI
   - 定義の誤りは起動時にまとめて報告する（fail fast）。
4. **net/http ネイティブ。**
   - `*fastapi.App` は `http.Handler` を実装する。
   - 任意の `http.Handler`（chi、gin、既存資産）をマウントできる。
   - 任意の `func(http.Handler) http.Handler` ミドルウェアを使える。
   - `uvicorn` は任意の `http.Handler` を配信できる。
5. **意味論はデフォルトで決定的に、並列化は明示的に。**
   - デフォルトの実行順序・エラー順序・クリーンアップ順序は FastAPI と同じにする。
   - goroutine による並列化は、効果が明確な箇所でオプトインまたは自動的に行う（§7）。
6. **依存は最小にする。** コア（ルートパッケージと `core/`、`internal/`、`schema/`、`openapi/`、`security/`、`middleware/`、`uvicorn/` ほか）は**標準ライブラリのみ**とする（§12）。
7. **エラーは値で返す。**
   - ハンドラとプロバイダは `error` を返す。
   - リクエスト処理中の panic は ServerError 層で回収して 500 にする。
   - panic を使うのは、登録時に局所的に判明するプログラミングエラー（不正なタグなど。`regexp.MustCompile` と同じ考え方）だけにする。
   - 横断的な定義エラー（プロバイダ不足、循環、スコープ違反）は `Build()` がまとめて `error` で返す。

## 4. アーキテクチャ

全文（図を含む）は [`docs/design/architecture.md`](docs/design/architecture.md) §4（同じ節番号）。要点:
### 4.1 レイヤ対応
uvicorn → `uvicorn/`、ASGI → `net/http`（`http.Handler`）、Starlette → `core`（Request/WebSocket）・`core/datastructures`・`core/responses`・`internal/routing`・`middleware/`・`staticfiles/`・`templating/`、Pydantic → `schema/`、FastAPI → `core`・`core/di`・`core/exceptions`・`internal/params`・`internal/depgraph`・`openapi/`・`security/`・`fastapitest/`。公開名はすべてルート `fastapi` のファサードが提供する（`core/…` は実装パッケージ）。
### 4.2 ディレクトリ構成（目標）
ルートパッケージ `fastapi` は公開 API のファサードで、`doc.go` と、`tools/facadegen` が `tools/facadegen/api.txt` から生成する 4 ファイル（型エイリアスと関数ラッパ）だけを置く。ルートに手書きの Go ファイルやテストを足さない（D-059・D-061）。ルートが再公開する型と関数は公開の実装パッケージ `core`（App、APIRouter、オプション、ルート登録・解決・Mount、Request/WebSocket、パイプライン、lifespan）と `core/datastructures`・`core/responses`・`core/exceptions`・`core/di` に、エンジン部分は `internal/`（`conninfo`、`params`、`depgraph`。`dispatch` は S6 で任意・未実施）に置く。層と依存の向きは [`docs/design/layout.md`](docs/design/layout.md) §3。`core/…` は互換性を保証しない実装パッケージで、利用者と `security/` などはルートだけを import する（D-060。depguard）。公開 API を足すときは実装パッケージに書いて一覧に足し、`make generate`（`schema` の生成の後にルート） する。コア: `schema/`、`openapi/`、`security/`、`middleware/`、`staticfiles/`、`templating/`、`fastapitest/`、`settings/`、`uvicorn/`、`core/`、`internal/`（上記と `reflectx`、`routing`、`wsproto`、`multipart`、`jsonx`、`exitstack` ほか）。拡張: `telemetry/`、`graphql/`、`grpcx/`、`cmd/fastapi-go/`。開発用: `examples/`（チュートリアル 1 ページ 1 ディレクトリ）、`compat/`、`docs/`、`tools/harness/`、`tools/facadegen/`、`scripts/harness`、`.claude/`。公開ドキュメント: `site/`（Markdown・多言語・mkdocs の設定。`site/build/` は gitignore。英語が主、日本語を追加。D-072）、`tools/docsmacro/`（staging・取り込みの展開）、`tools/docscheck/`（機械検査 C01〜C17）、`tools/docsref/`（`reference/` の識別子の索引を godoc から生成する。`make docs-ref`。公開 API や doc コメントを変えたら再生成する。D-114）、`tools/internal/docsfmt/`（共有のパーサ）。`.harness/` と `.ref/` は gitignore。
### 4.3 リクエストの流れ
uvicorn.Server → ServerError（最外層）→ ExceptionTelemetry → AppBodyLimit → user middlewares（後から追加したものほど外側）→ Exception → ExitStack → Router → Route（body → 依存解決 → ハンドラ → シリアライズ → function スコープの cleanup → 送信 → BackgroundTasks → request スコープの cleanup（api.md §5.2.3））。

## 5. コア API 設計

**正は [`docs/design/api.md`](docs/design/api.md)**（P0-05 で確定。D-028〜D-032）。元 §5.1〜§5.7 の本文は同書の付録 A.1〜A.7 に逐語で移した。公開 API を変えるときは api.md・`examples/`・決定ログを同時に更新する（§14）。要点: ハンドラは `func(ctx context.Context, in In) (Out, error)` で、登録はパッケージ関数（`fastapi.Get(app, path, h, opts...)`）。入力は struct のフィールドとタグで宣言し、`Out` が response model になる。依存は型で識別する。
### 5.1 アプリとルート → api.md §3・§8、付録 A.1
### 5.2 入力 struct（関数シグネチャの代替）→ api.md §4、付録 A.2
### 5.3 依存性注入（DI）→ api.md §5、付録 A.3
### 5.4 レスポンス → api.md §6、付録 A.4
### 5.5 エラー → api.md §7、付録 A.5
### 5.6 ルータ・マウント・その他 → api.md §9・§10、付録 A.6
### 5.7 サーバ（uvicorn パッケージ）→ api.md §2.5・§10、付録 A.7、`docs/reference/uvicorn.md`

## 6. Python → Go 対応表

`async def` → 通常の関数、`Depends` → `Provide` / struct 依存、`yield` 依存 → `Cleanup`、`dependency_overrides` → `Override[T]`、ContextVar → `context.Context` など。全表は [`docs/design/architecture.md`](docs/design/architecture.md) §6。

## 7. Goroutine の活用方針（Go ならではの価値）

全文は [`docs/design/architecture.md`](docs/design/architecture.md) §7。常に守る規則: 既定の実行順序・エラー順序・クリーンアップ順序は FastAPI と同じ（宣言順）にし、並列化（`ParallelDependencies` / `Concurrent`）はオプトインにする（§3 の 5）。すべての goroutine に所有者と終了経路を持たせ、ctx を渡す。`Build()` 後の App は不変、リクエスト状態は共有しない。CI では `-race` を必須とする。

## 8. GraphQL の設計（`graphql/`）

コードファーストで、REST と同じモデル・DI・検証エンジンを使う。パースと検証は gqlparser、実行器は自前（D-007）。全文は [`docs/design/graphql.md`](docs/design/graphql.md)。

## 9. gRPC の設計（`grpcx/`）

grpc-go（v1.84.1 に固定）と protobuf-go を使い、REST と同じポート（net/http の上の自前トランスポート）でも専用ポート（ネイティブ）でも配信する（D-008、D-095）。標準モードは `pb.RegisterXServer(grpcx.Of(app), impl)`。コードファーストではフィールド番号を `pb:"N"` で明示必須にする。全文は [`docs/design/grpc.md`](docs/design/grpc.md)。

## 10. 互換性ポリシー

- **観測可能な挙動の正は FastAPI の実際の動作**（ソースとテスト）とする。
- 次の項目は**厳密に一致**させる。
  - 422 の `detail` 配列（`type`、`loc`、`msg`、`input`、`ctx`）
  - 404 / 405 の JSON 形式、413 の形式（Content-Length が上限を超えるときは plain text の `Content Too Large`、読み取り中に超えるときは JSON。参照実装どおり。`docs/compat.md` §4.41）
  - `Allow` ヘッダ
  - redirect_slashes の 307
  - 各 Security クラスのステータスと `WWW-Authenticate` ヘッダ
- エラーの `type` / `msg` 文字列は Pydantic v2（pydantic-core）の文言を再現する。メッセージ表は `schema/` で一元管理する。
- **OpenAPI** は FastAPI と比較可能な出力にする。そのために次を再現する。
  - キー順（例えばトップレベルは `openapi, info, ..., paths, webhooks, components, ...`）
  - null を持つキーの再帰的な除去
  - components のソート
  - operationId / summary の導出規則
- 意図的な非互換（Go の都合、あるいは FastAPI 側のバグ的挙動）は **`docs/compat.md` に理由付きで記録する**。
  - 例: 子ルータの `on_startup` が 2 回実行される挙動は再現しない。
  - 例: slowloris 対策として `ReadHeaderTimeout` を既定で設定する。
- 検証は 2 段で行う。
  1. Go の単体・結合テスト（期待値は参照実装から導く）。
  2. `compat/` の差分テスト。同じ仕様の Python FastAPI アプリから golden（ステータス、ヘッダ、ボディ、openapi.json）を生成して比較する。

## 11. 開発ワークフロー

### コマンド（Makefile は P0-02 で作成）
```sh
make test     # go test -race ./...
make lint     # golangci-lint run（depguard でコアの依存を制限）
make bench    # go test -run=^$ -bench=. -benchmem ./...
make cover    # カバレッジ
make ref      # 参照実装を .ref/ に clone（固定 commit）
make compat   # Python FastAPI との差分テスト（uv が必要。開発専用）
make fmt      # gofmt / goimports
make verify        # 完了判定用の検証一式（gofmt チェック、vet、build、test -race、lint、plan lint）（PH-06）
make verify-quick  # 変更のあるパッケージだけを対象にした高速検証（SubagentStop のゲートで使う）（PH-06）
make docs-check    # 公開ドキュメントの機械検査（Go のみ。verify に含む）
make docs          # 公開サイトのビルド（site/build/html。uv が要る）
make docs-serve    # ローカルでサイトを表示（DOCS_LANG=ja）
make docs-lock     # site/uv.lock の更新
./scripts/harness plan next      # 着手可能なタスク（ハーネス CLI の詳細は §16.5）
./scripts/harness plan set <ID> done
```

### 1 タスクの進め方
各工程の担当とモデルは §15 に従う。全文（10 工程）は [`docs/harness/orchestration.md`](docs/harness/orchestration.md) §11。要点:
1. オーケストレータが `PLAN.md` のタスクを `[~]` にする（deps の完了を確認し、`agent:` で担当を決める）。
2. 担当は `.ref/` の原典と `docs/reference/` を読む。impl / test は**互換テストを先に書き**（期待値は参照実装から。可能なら `compat/` の golden、チュートリアル相当なら `examples/` も）、実装し、公開 API に godoc（対応する FastAPI の API 名）を書き、**タスク単位の検証（T1: 変更したパッケージだけの gofmt・vet・`go test -race -count=1`・lint）**を通す。
3. **レビューはリスク区分 R2（セキュリティ・並行性の基盤・公開 API）だけ**独立に行い、修正に戻すのは blocker と major のみ（minor と nit は `docs/plan/backlog.md`）。オーケストレータはウェーブ単位（T2: build・vet・facadegen・変更したパッケージのテスト）で検証してコミットし、**全件テスト・全 lint・fuzz・反復・ベンチは数ウェーブごとのバッチ回帰（T3: `make verify` ほか）でまとめて行い**、その後に push する。詳細は `docs/harness/orchestration.md` §15.5（D-084）。`PLAN.md` を `[x]` にし、決定ログを記録して、小さな単位でコミットする（Conventional Commits）。

## 12. コーディング規約

- **Go のバージョン**: `go.mod` の `go 1.25`（最新 2 リリースをサポート）。CI では 1.25 と 1.26 の両方で回す。
  - 使える機能: `iter`、range-over-func、ジェネリック型エイリアス、`omitzero`、`http.Protocols`（h2c）、`sync.WaitGroup.Go`、`testing/synctest`、`b.Loop()`。
  - `encoding/json/v2` は GOEXPERIMENT なので**使わない**。JSON は `internal/jsonx` で抽象化しておく。
- **フォーマットと静的解析**: gofmt / goimports、`go vet`、golangci-lint（設定はリポジトリに置く）。
- **命名**
  - Go の頭字語規則（`HTTP`、`JSON`、`URL`、`ID`）に従う。
  - FastAPI の名前は Go の慣習に反しない範囲で踏襲する（`APIRouter`、`HTTPException`、`JSONResponse`、`UploadFile`）。
  - ステータスコードは `net/http` の `http.StatusXxx` を使う。
- **context**: I/O を伴う関数は第 1 引数に `context.Context` を取り、キャンセルを尊重する。
- **グローバル状態**: 可変なグローバル状態は持たない。プロバイダやハンドラはすべて App スコープにして、テストを分離できるようにする。例外は convertor の登録など、明示的に保護したレジストリだけ。
- **反射**: 反射の使用は解析・コンパイルの段階（`internal/reflectx`、`schema`）に閉じ込める。ホットパスではコンパイル済みのプランを使う。ホットパスにはベンチマークを置き、allocs/op を監視する。
- **並行性**
  - goroutine には必ず終了経路を持たせ、ctx を渡す。
  - リークの検査は自前のヘルパーで行う。
  - タイマーを含むテストは `testing/synctest` で書く。
- **テスト**
  - テーブル駆動で書き、安全な場合は `t.Parallel()` を付ける。
  - golden ファイルは `testdata/` に置き、`-update` フラグで更新する。
  - パーサ（ルーティング、multipart、JSON、WebSocket フレーム、Range、Cookie、GraphQL）には fuzz テストを用意する。
- **言語**
  - コード・コメント・godoc・コミットメッセージは英語で書く。
  - `CLAUDE.md`・`PLAN.md`・`docs/` は日本語で書く。
  - 公開ドキュメントサイト（`site/`）は英語を主とし（`site/docs/en/`）、日本語版（`site/docs/ja/`）を追加する（D-072、P14）。`docs/` は内部文書として日本語のままにする。
- **ライセンス**
  - 本プロジェクトは Apache-2.0 である。
  - 参照実装（MIT / BSD-3）のコードを逐語的にコピーせず、挙動を移植する。
  - 例外的に移植する資産（Swagger UI の oauth2-redirect ページなど）は、出典とライセンスを `NOTICE` に記載する。

### 依存ポリシー
| 範囲 | 許可する依存 |
|---|---|
| コア（ルートパッケージ、`core`、`core/*`、`schema`、`openapi`、`security`、`middleware`、`staticfiles`、`templating`、`fastapitest`、`settings`、`uvicorn`、`internal/*`） | **標準ライブラリのみ**（`golang.org/x/*` も原則使わない）。depguard の `core` 規則で検査する |
| `graphql/` | `github.com/vektah/gqlparser/v2` |
| `grpcx/` | `google.golang.org/grpc`（v1.84.1 に固定。D-095）、`google.golang.org/protobuf`、`google.golang.org/genproto/googleapis/rpc` |
| `telemetry/` | `go.opentelemetry.io/otel` 系 |
| `cmd/fastapi-go` | 必要最小限（ファイル監視はまず stdlib のポーリングで実装する） |
| `cmd/fastapi-go-vet`（別モジュール。D-093） | `golang.org/x/tools`（go/analysis）。ルートの go.mod には足さない |
| `tools/harness`（開発ハーネス）、`tools/facadegen`（ファサードの生成）、`tools/docsmacro`・`tools/docscheck`・`tools/internal/docsfmt`（公開ドキュメント） | **標準ライブラリのみ**。`site/` の Python（mkdocs==1.6.1・mkdocs-material==9.8.2）は開発専用（uv。公開から 14 日以上経った版に固定。D-079） |
| `examples/` | 個別の `go.mod` を持ってよい（JWT ライブラリや DB ドライバなど） |

`security/`・`middleware/`・`staticfiles/`・`templating/`・`fastapitest/`・`settings/`・`uvicorn/`・`examples/`・`compat/` は `core/…` を import しない（ルート `fastapi` を使う。depguard の `facade-only` 規則）。

新しい依存を追加するときは、**事前に `PLAN.md` の決定ログに理由を記録する**。

## 13. PLAN.md の運用ルール

- **状態マーカー**: `[ ]` 未着手、`[~]` 着手中、`[x]` 完了、`[!]` ブロック中（理由を併記）、`[-]` 取りやめ（理由を併記）。
- **タスク ID**: `P<フェーズ番号>-<連番>`（例: `P3-04`）。開発ハーネスのタスクは `PH-<連番>`。ID は変更しない。完了したタスクも削除しない。
- **着手時と完了時に必ず更新する。** 完了時には完了日（YYYY-MM-DD）を記入し、フェーズ別の進捗サマリを更新する。
  - ハーネスが稼働した後は `./scripts/harness plan set <ID> <状態>` で更新する。マーカー、完了日、進捗サマリ、最終更新がまとめて直る。
  - 手で編集した場合は `plan lint` で形式を検査する（PostToolUse フックが自動で実行する）。
- **新しく見つかったタスク**は該当するフェーズの末尾に追加する（連番を続ける）。追加時には `agent:`（`design` / `impl` / `test` / `docs` / `main`）を必ず付ける。
- **`PLAN.md` を編集するのはオーケストレータ（メインセッション）だけ。** サブエージェントは結果を報告し、オーケストレータが反映する。
- **設計判断**は決定ログ（`D-xxx`）に追記する。**未決事項とリスク**は「Open Questions / Risks」で管理する。
- **作業の順序**: 依存（`deps:`）が完了していないタスクには着手しない。
- **現在の構造（PH-13 で分割済み）**: `PLAN.md` は索引（運用の要点、担当区分、進捗サマリ、現在のフォーカス、マイルストーン、フェーズ一覧）で、タスクは `docs/plan/tasks-<フェーズ>.md`、決定ログは `docs/plan/decisions.md`（追記専用）、Open Questions / Risks は `docs/plan/risks.md` にある。`docs/plan/**` も `PLAN.md` と同じくオーケストレータだけが編集し、本節の「`PLAN.md`」はこれら全体を指す。ハーネス CLI は単一ファイルの PLAN.md も読める（両対応）。仕様は [`docs/design/doc-structure.md`](docs/design/doc-structure.md) §5。

## 14. 注意事項

- `.ref/` はコミットしない。参照実装を更新する場合は、commit を決定ログに記録し、本ファイル §2 の表を更新する。
- FastAPI の挙動が奇妙に見えても、まず参照実装のテストで意図を確認する。再現するかしないかを判断した場合は `docs/compat.md` に記録する。
- 公開 API を変えるときは、`examples/` と `docs/design/api.md` を同時に更新する。公開 API は `core/…` に doc 付きで書き、`tools/facadegen/api.txt` に足して `make generate`（`schema` の生成の後にルート） し、ルートの生成ファイルと `tools/facadegen/surface.txt` も一緒にコミットする（`layout.md` §2.4）。`examples/` はルート `fastapi` だけを import する（`core/…` を使う例を書かない）。
- 性能を主張するときは、必ずベンチマーク結果を根拠にする（`docs/benchmarks.md`）。

## 15. サブエージェント運用
### 15.1 体制とモデルの割り当て

| 担当（`PLAN.md` の `agent:`） | 主な作業 | モデル（フル ID でピン留め） | `subagent_type`（§16.3） |
|---|---|---|---|
| オーケストレータ（`main`） | 次の作業を担う。<br>・タスクの選定と分割、サブエージェントへの依頼<br>・成果物の統合と検証（`make test lint`）<br>・`PLAN.md` の更新と決定ログの記録、コミット<br>・軽微な修正 | メインセッションのモデル（`/model` で変わる） | —（メインセッション） |
| 設計（`design`） | 次の作業を担う。<br>・API / アーキテクチャの設計、`docs/design/*`、ADR<br>・参照実装の精読と仕様化（`docs/reference/*`）<br>・互換性の判断（再現するか、非互換にするか）<br>・公開 API のレビュー | **Opus 5.5**（`claude-opus-5-5`） | `fa-designer` |
| 開発・実装（`impl`） | 次の作業を担う。<br>・テストを先に書いてからの実装、リファクタリング、バグ修正<br>・godoc<br>・`examples/` のコード | **Sonnet 5.5**（`claude-sonnet-5-5`） | `fa-implementer` |
| テスト（`test`） | 次の作業を担う。<br>・互換テストと golden の生成・比較<br>・ベンチマーク、fuzz、適合性テスト（Autobahn、h2spec ほか） | **Sonnet 5.5**（`claude-sonnet-5-5`） | `fa-tester` |
| レビュー（`review`） | 次の作業を担う。<br>・`impl` / `test` 成果物のコードレビュー（正しさ、互換性、並行安全性、規約）<br>・技術的な内容を含む `docs` 成果物の事実確認 | **Sonnet 5.5**（`claude-sonnet-5-5`） | `fa-reviewer` |
| ドキュメント（`docs`） | 次の作業を担う。<br>・README、`docs/` のユーザーガイド<br>・`docs/compat.md` の更新、CHANGELOG<br>・examples の説明文 | **Haiku 5.5**（`claude-haiku-5-5`） | `fa-docwriter` |

### 15.2 規則
全文は [`docs/harness/orchestration.md`](docs/harness/orchestration.md) §15.2。サブエージェントにも効く要点:
- `fa-*` の `subagent_type` で起動し、Agent ツールの `model` は渡さない（定義のピン留めを上書きするため。§16.9 で deny）。
- 互換性が重要な機能はテスト先行。レビューは作成者とは別のインスタンスが、差分・DoD・参照箇所だけを見て行う。仕様の曖昧さや設計判断は推測で進めずに報告し、公開 API・互換性方針に関わる大きな判断はユーザーに確認する。`PLAN.md`・決定ログ・コミットはオーケストレータだけが扱う。worktree には `.ref/` が無いので、注入されたメイン作業ツリーの絶対パスを使う。
### 15.3 タスクごとの標準パイプライン → [`orchestration.md`](docs/harness/orchestration.md) §15.3
### 15.4 依頼テンプレート → [`orchestration.md`](docs/harness/orchestration.md) §15.4（`./scripts/harness brief <ID> --role <役割>` が埋める）

## 16. 開発ハーネス

全文は [`docs/harness/design.md`](docs/harness/design.md)（§16.6 以外を同じ節番号で移動）。破ってはいけない規則はフックと権限で機械的に強制し、完了は `make verify`・互換 golden・構造化レポートで客観的に判定する。サブエージェントの共通制限: `PLAN.md` と `.ref/**` の編集禁止、`docs/plan/**`・`.claude/settings.json`・`.claude/settings.local.json`・`.claude/agents/**`・`.claude/skills/**`・`.claude/workflows/**`・`.git/**` はサブエージェントが編集できない（オーケストレータが行う。D-039）、履歴や作業ツリーを変える git 操作（`commit`、`push`、`reset`、`rebase`、`checkout --`、`clean` など）の禁止、サブエージェントの入れ子の禁止。
### 16.1 原則 → design.md §16.1
### 16.2 構成 → design.md §16.2
### 16.3 サブエージェント定義（`.claude/agents/*.md`）→ design.md §16.3
### 16.4 タスクパイプライン（状態遷移）→ design.md §16.4
### 16.5 harness CLI（`./scripts/harness <command>`）→ design.md §16.5

### 16.6 報告契約

すべてのサブエージェントは、最終メッセージの末尾に、言語名を `harness-report` にしたフェンスブロックで JSON を 1 つ出す。
SubagentStop フックがこれを抽出・検証して `.harness/runs/` に記録する。ブロックが無い場合や壊れている場合は差し戻す。

作成系（design / impl / test / docs）:
```json
{
  "task": "P1-03", "role": "impl",
  "status": "done",
  "summary": "…",
  "files_changed": ["schema/coerce.go", "schema/coerce_test.go"],
  "tests": [{"cmd": "go test ./schema/...", "result": "pass"}],
  "compat_notes": [], "decisions_needed": [], "followups": []
}
```
- `status` は `done` / `blocked` / `needs_design` / `failed` のいずれか。
- `decisions_needed` が空でなければ `needs_design` にする。

レビュー（review）:
```json
{
  "task": "P1-03", "role": "review",
  "verdict": "request_changes",
  "findings": [{"severity": "major", "file": "schema/coerce.go", "line": 42,
                "summary": "…", "failure_scenario": "…", "ref": ".ref/…"}]
}
```
- `severity` は `blocker` / `major` / `minor` / `nit` のいずれか。
- blocker か major が 1 件でもあれば `request_changes` にする。

### 16.7 フック → design.md §16.7
### 16.8 スキルとワークフロー → design.md §16.8
### 16.9 権限（`.claude/settings.json`）→ design.md §16.9
### 16.10 記録と引き継ぎ → design.md §16.10
### 16.11 ハーネス自体の品質 → design.md §16.11
