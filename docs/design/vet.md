# `fastapi-go vet` アナライザの設計（P12-03）

- **状態**: 実装済み（`cmd/fastapi-go-vet/`）。決定 D-093 に従う。
- **対象**: 入力 struct のタグと、ルート登録（`fastapi.Get` など）を、`Build()` が走る前に静的に検査する `go/analysis` アナライザ。
- **FastAPI との対応**: 対応する機能はない。FastAPI では同じ誤りが import 時の Python 例外や assertion になる。Go では `go vet` の時点で見つけられる。

## 1. 配置と使い方

- **別モジュール**: `cmd/fastapi-go-vet/` は独自の `go.mod` を持つ（`golang.org/x/tools` が要るため。ルートの `go.mod` には何も足さない。`replace github.com/shibuiwilliam/fastapi-go => ../..`）。`golang.org/x/tools` は公開から 14 日以上経った版（v0.49.0、go 1.25）に固定した。
- **構成**:
  - `analyzer/`（`analyzer.Analyzer`）: 解析器本体。他のドライバ（golangci-lint のプラグインなど）からも使える。
  - `main.go`: `singlechecker.Main`。単独実行と `go vet -vettool=` の両方に使える。
- **使い方**:
  ```sh
  go build -o bin/fastapi-go-vet ./cmd/fastapi-go-vet   # cmd/fastapi-go-vet の中で
  fastapi-go-vet ./...                                   # 単独
  go vet -vettool=$(pwd)/bin/fastapi-go-vet ./...        # go vet と一緒に
  ```
- **フラグ**: `-root`（fastapi-go モジュールの import パス。既定は `github.com/shibuiwilliam/fastapi-go`）。
- **対象パッケージ**: fastapi-go（ルートか、その下のパッケージ）を import しているパッケージだけを検査する。フレームワーク自身のパッケージは検査しない。

## 2. 検出するもの

診断の位置は、タグの検査ならフィールドのタグリテラル、ルートの検査なら登録の呼び出しである。

| 区分 | 例 | 規則の出どころ |
|---|---|---|
| タグの typo | `maxlength`、`gte`、`item_gt`、`quer`、`descripton` | `internal/reflectx` の `checkTypos`（編集距離 2、短いキーは 1、4 文字以上の接頭辞）。他のライブラリのキー（`db`、`validate`、`xml`、`pb` ほか）は報告しない |
| ソースタグ | 1 フィールドに複数のソースタグ、未知のオプション（`query:"a,embed"`、`file:"f,required"`、`depends:"nocach"`）、`scope=` や `max_concurrency=` の値 | `reflectx.parseSourceTag` |
| 値の誤り | 数値でない `gt`、負の長さ、コンパイルできない `pattern`、真偽値でないブール系タグ、JSON 配列でない `examples`、`required` と `default` の併用、`union_mode` の値、`enum` の空・不正なエスケープ・重複 | `reflectx.ParseFieldTags`、`schema.parseLiteral` |
| 制約の型不整合 | 文字列だけの `min_length` / `max_length` / `pattern` を数値に、`gt` 系を文字列・bool・スライスに、`items_*` をスカラーに、`enum` と他の制約の併用、整数に小数の境界（`ge:"1.5"`）、`min_length` > `max_length`、型に合わない `enum` のメンバー | `schema.checkConstraints`（pydantic の `constraint_schema_pairings`）、`buildIntPlan` |
| 文字列ソースの `enum` | `path` / `query` / `header` / `cookie` / `form` の整数・浮動小数・bool に付けた `enum`（値がテキストなので常に `literal_error`） | `schema.LiteralNeverMatchesString`、api.md §4.2 |
| path パラメータ | `path` フィールドの名前が登録パスの `{...}` に無い、`query` / `form` / `file` / `body` のフィールドが `{...}` と同名（FastAPI の assertion）、`path` に ポインタ・`Opt`・`default`・struct | `core/route_params.go`、`reflectx.newField` |
| `pb` タグ | 番号が範囲外（1〜536870911 の外）、予約域（19000〜19999）、数値でない、同じ struct 内で重複、一部のフィールドにだけ `pb` がある、gRPC 登録（`grpcx.Unary` など）の入出力 struct に `pb` が一つも無い | `docs/design/grpc.md` §9（暫定。§5 参照） |

### 2.1 path パラメータの検査の範囲

- `fastapi.Get(app, "/items/{item_id}", h)` のように、パスが**定数**（定数式の連結を含む）の呼び出しだけを見る。入力 struct の型は呼び出しの型引数 `In` から取る。
- 名前は `path:"name"` の `name`。省略時は `reflectx.SnakeCase` と同じ規則でフィールド名から導く（`ItemID` → `item_id`）。タグのない埋め込み struct は展開する。依存（`depends`）の中の `path` は見ない（依存は複数のルートで使われうる）。
- **「`path` フィールドに `{...}` が無い」は、登録先が `*App` のときだけ**報告する。`*APIRouter` や `Registrar` は prefix を足すので、全体のパスは静的には分からない。「`query` などが `{...}` と同名」は、prefix が付いても変わらないので、どの登録先でも報告する。
- パスの中に `{...}` があって対応する `path` フィールドが無いのは、誤りではない（FastAPI も許す）。

## 3. 偽陽性を避ける方針

確信できるものだけを報告する。

- **型の分類**は、**組み込み型と無名のコンテナ**、およびメソッドの影響を受けない自パッケージ・外部パッケージの名前付き型だけで行う。次のものは分類しない（診断を出さない）。
  - 標準ライブラリの型（`time.Time` と `time.Duration` を除く）、フレームワークの型（`Date`、`Email`、`UnionN` など）。
  - `UnmarshalText` か `EnumValues` を持つ名前付き型（text 型・enum 型は schema が別の種類として扱う）。
  - インタフェース、型パラメータ。
- ポインタと `Opt[T]` は透過して中の型を見る（制約は値の型にかかる）。
- `go vet` の `structtag` が報告する文法エラーは報告しない。重複キーだけは（`structtag` が json と xml 以外を見ないので）報告する。
- 文字列でないパスや prefix のあるパスなど、静的に決まらないものは検査しない。
- 型の判定に使う Go 側の規則は、`checkConstraints` のとおりで、配列には `min_length` / `max_length` が効かない（スライス・map・`[]byte`・文字列だけ）。

## 4. 規則の同期

タグの解釈は、ルートの公開 API に頼らず、`internal/reflectx` と同じ規則を解析器の中に持つ（D-093）。解析器は `internal/` を import しない。代わりに、**テストで同期を保つ**。

- `analyzer/sync_test.go`: 約 90 のタグと型の組み合わせについて、解析器が報告するかどうかが `params.DependantOf`（実行時の入力 struct の解析。`reflectx` と `schema` の検査を含む）がエラーにするかどうかと一致することを確かめる。
- `analyzer/sync_names_test.go`: `snakeCase` が `reflectx.SnakeCase` と、`placeholders` が `internal/routing` の `Pattern.ParamNames` と一致することを確かめる。
- `internal/` の import は import パスの規則（`…/fastapi-go/` の下）で許されるため、このテストだけがこれらを import できる。ランタイム側の規則を変えたらこのテストが落ちる。

テストの本体は `analysistest`（`analyzer/testdata/src/` に `// want` コメント付きの正例・負例。`tags`、`paths`、`clean`、`noimport`、`pbtags`、`pbgrpc`）と、コマンドを実際にビルドして単独実行と `go vet -vettool=` の両方で動かす `main_test.go`（`-short` で飛ばす）である。`testdata/src/github.com/shibuiwilliam/fastapi-go/` にあるのは、解析器が見る形だけを持つ**スタブ**のフレームワークである。

## 5. 暫定の部分と今後

- **`pb` の規則は暫定**である。gRPC のコードファースト（P11）はまだ実装されていない。次の点は `grpc.md` に基づいて仮定した。P11 で確定したら `analyzer/structs.go`（`pbTagError`、`pbCandidate`）と `analyzer/routes.go`（`grpcFuncs`）を直す。
  - タグは `pb:"N"`（先頭の要素が番号。後ろのオプションは検査しない）。
  - フィールドを外す印は `pb:"-"`（`json:"-"` のフィールドも外す）。
  - 登録関数は `grpcx` パッケージの `Unary`、`ServerStream`、`ClientStream`、`Bidi`（呼び出しの型引数から入出力の型をたどる）。
  - `depends` / `security` / `metadata` のタグを持つフィールドと、フレームワークの注入型（`*Request` など）は、メッセージのフィールドではない。
  - 他パッケージで宣言された struct は、その場所では検査できない（そのパッケージを検査したときに、`pb` が一部にある struct として報告される）。
- 検査していないもの: `default` の値が型に合うか、`format` の値、判別子付き union、依存 struct の中の `path`、`APIRouter` の prefix を含めた完全なパス（prefix が定数のときに追跡すれば、`*APIRouter` への登録でも「`path` に `{...}` が無い」を報告できる）。
- ルートの `Makefile` や CI への組み込み（`make vet-fastapi` など）は、オーケストレータが行う。`cmd/fastapi-go`（P12-02）の `vet` サブコマンドはこのバイナリを呼ぶ（D-093）。
