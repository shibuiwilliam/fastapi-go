# schema の命名規則（P1-14）

Go の型（名前付き型、generics、無名 struct、埋め込み struct）から、JSON Schema の `$defs` / OpenAPI の `components.schemas` のキー（以下「定義名」）と `title` への写像を定める。

- **状態**: 確定案（P1-14）。規則の大半は P1-07（`schema/jsonschema_namer.go`、`schema/jsonschema_defs.go`）で暫定として実装済みで、本書はそれを確認して確定させる。小さな差分（§7 の F1〜F4、F7）は別タスクで直す。
- **いつ読むか**: `schema/` の JSON Schema 生成、`core/openapi_gen.go` の components、`compat/` の openapi.json の比較で定義名が食い違うとき。GraphQL（P10-01）・gRPC（P11-01）で型名を決めるとき（§8）。
- **原典**（`.ref/` 配下。読み取り専用）:
  - `pydantic/pydantic/json_schema.py`: `normalize_name`（2417 行）、`get_defs_ref`（2428 行）、`_DefinitionsRemapping.from_prioritized_choices`（138〜193 行）、`_update_class_schema`（1775 行）
  - `pydantic/pydantic/_internal/_type_refs.py`: `model_type_ref`（core ref の書式）
  - `pydantic/pydantic/_internal/_repr.py`: `display_as_type`（90 行）
  - `pydantic/pydantic/_internal/_generate_schema.py`: `_apply_single_annotation`（2406 行。制約付きの ref に `_{repr(metadata)}` を足す）
  - `fastapi/fastapi/_compat/v2.py`: `get_definitions`（309 行）、`get_model_name_map`（489 行）、`create_body_model`（430 行）
  - `fastapi/fastapi/openapi/utils.py`: `get_openapi`（components のソート、614〜650 行）、`get_openapi_path`（422 の定義の注入、509〜528 行）
  - `fastapi/fastapi/dependencies/utils.py`: `Body_` + unique id（1499 行）
- **関連**: 調査ノート [`../reference/pydantic.md`](../reference/pydantic.md) §4.7・§4.8、決定 D-026・D-086（`-Input` / `-Output` の分離）、[`union.md`](union.md) §7（union の表示名）、[`api.md`](api.md) §4.4、[`../compat.md`](../compat.md) §4.25。
- **確認テスト**: `schema/jsonschema_naming_test.go`（本書の規則ごと）、`schema/jsonschema_test.go` の `TestDefaultNamer` ほか（`Namer` の文字列）、`schema/jsonschema_golden_test.go`・`schema/union_golden_test.go`（pydantic 2.14.4 の golden との byte 一致）。

---

## 1. 規則の要約

| # | 対象 | 規則 | 例（Go → 定義名 / title） |
|---|---|---|---|
| R1 | 定義になる型 | 名前付き struct、Enum 型、自分自身を含む名前付きコンテナ（スライス・配列・マップ）だけ。ほかはその場に展開する | `type Tags []string` は展開 |
| R2 | 名前付き型 | 型名そのもの（パッケージは付けない） | `Item` → `Item` / `Item` |
| R3 | generics | 型名 + 型引数を Python 風に表示したもの。定義名は `,` 区切りを正規化、title は `, ` 区切り | `Page[Item]` → `Page_Item_` / `Page[Item]`、`Pair[string, Item]` → `Pair_str_Item_` / `Pair[str, Item]` |
| R4 | 無名 struct | 定義にしない（その場に展開し、struct 自体に title を付けない） | フィールド `C struct{...}` → 展開、title はフィールド名から `C` |
| R5 | 埋め込み struct | タグなしの埋め込みは平坦化する（pydantic の継承に当たる）。埋め込まれた型は、それ自体がどこかでメンバーとして使われない限り定義にならない。ブランクフィールドの設定（`title` ほか）は継承する | `UserIn{UserBase; Password}` → `UserIn` だけ |
| R6 | 名前の明示指定 | 定義名を変えるタグは設けない。モデルの `title` タグは title だけを変える。全体の規則を変えるときは `schema.Namer` を差し替える | `_ struct{} \`title:"Other"\`` → `Item` / `Other` |
| R7 | 正規化 | `[a-zA-Z0-9.\-_]` 以外を `_` にし、そのあと `.` を `__` にする（pydantic の `normalize_name`） | `Page[Union[int, NoneType]]` → `Page_Union_int__NoneType__` |
| R8 | 衝突の解決 | 6 つの候補を順に試し、「その候補を望むすべての定義のスキーマが JSON として 1 種類」になる最初のものを採る（pydantic と同じ。§4） | 別パッケージの `Item` が 2 つ → `github__com_x_a__Item` と `github__com_x_b__Item` |
| R9 | 決定性 | 同じプログラムからは常に同じバイト列。番号付きの名前を除き、登録順にも依存しない（§5） | — |

pydantic / FastAPI との意図的な差は §6、既存実装との差分（修正点）は §7 にまとめた。

---

## 2. 参照実装の命名（原典の確認結果）

### 2.1 pydantic の候補（`get_defs_ref`）

core ref は `{module}.{qualname}:{id}{args}` で、generic の args は `display_as_type(arg):id(arg)` を `,` でつないで `[...]` で囲む（`_type_refs.py:model_type_ref`）。`get_defs_ref` はこれを `[`・`]`・`,` で区切った各要素から `:id` を除き、さらに各要素の最後の `.` より前（モジュールと外側のクラス名）を除いて短い名前を作る。候補は次の 6 つで、この順に優先する。

| 順 | 候補 | `__main__.Page[Item]`、validation の例 |
|---|---|---|
| 1 | 短い名前 | `Page_Item_` |
| 2 | 1 + `-Input` / `-Output` | `Page_Item_-Input` |
| 3 | モジュール修飾名（id なし） | `__main____Page_Item_` |
| 4 | 3 + モード | `__main____Page_Item_-Input` |
| 5 | 3 + `__{出現番号}` | `__main____Page_Item___1` |
| 6 | 4 + `__{出現番号}`（仮の名前。必ず一意） | `__main____Page_Item_-Input__1` |

- 出現番号は、修飾名（候補 3）が同じで id が違う型に、生成器が最初に出会った順で 1, 2, … を振る。
- 型引数の表示は `__qualname__` で、**モジュールは付かない**。したがって修飾名でも型引数は修飾されない。
- title はクラスの `__name__`。パラメタ化した generic では `Page[Item]`（引数は `, ` 区切り）。`model_config` の `title` があればそちらが勝ち、サブクラスにも継承される。

### 2.2 remapping（`_DefinitionsRemapping.from_prioritized_choices`）

- 全定義について、各候補を望む定義のスキーマを集め、JSON の等価で重複を除く。
- 各定義は、望むスキーマが 1 種類だけの最初の候補を採る。採った候補より後ろの候補への `$ref` も、採った名前へ書き換える。
- 内側の定義の名前が変わると外側のスキーマ（`$ref` の値）が変わり、等価の判定が変わる。そこで、採った名前の集合が変わらなくなるまで繰り返す（最大 100 回）。
- **帰結**: スキーマが同じなら別の型でも 1 つの名前を共有して 1 つの定義になる。スキーマが違えば、短い名前は望んだ全員が失う（`__main__` のものも含めて全員が修飾される）。

### 2.3 FastAPI 側

- `get_definitions` は `GenerateJsonSchema(ref_template="#/components/schemas/{model}")` を 1 つだけ作り、全ルートの入力（リクエスト側は validation、レスポンス側は serialization）を `generate_definitions` に渡す。命名と衝突の状態はアプリ全体で共有される。
- `get_model_name_map` が作る `model_name_map` は、v2 の経路では**命名に使われない**（`model_name_map[` の参照が無い）。定義名は pydantic の remapping だけで決まる。
- `components.schemas` はキーでソートする。
- 複数の body を埋め込む `Body_{unique_id}` は `create_model` で作られ、モジュールは `fastapi._compat.v2` になる（`create_model` は `__module__` を呼び出し元から取る）。unique id は `generate_unique_id`（`{name}{path_format}` の `\W` を `_` にし、`_{method}` を足す）。
- 422 を持つ操作があると、`get_openapi_path` が `ValidationError` と `HTTPValidationError` を path ごとの definitions に入れ、`get_openapi` がそれでアプリの definitions を `update` する。同名のアプリのモデルは**上書きされる**。
- `separate_input_output_schemas=False` では全入力を validation で生成する（`-Input` / `-Output` が出ない）。

---

## 3. Go の型から名前の素への写像

### 3.1 定義になる型（R1）

| Go の型 | 扱い | pydantic の対応 |
|---|---|---|
| 名前付き struct（generic のインスタンスを含む） | 定義 + `$ref` | `BaseModel` / dataclass |
| `schema.Enum` を実装する型 | 定義 + `$ref` | `Enum` |
| 自分自身を含む名前付きスライス・配列・マップ（`type Tree map[string]Tree`） | 定義 + `$ref`。title は付けない | 再帰する `TypeAliasType` |
| 無名 struct | その場に展開（§3.5） | 対応なし |
| 名前付きの非 struct 型（`type Tags []string`、`type Label string`、`type List[T any] []T`） | その場に展開 | 型エイリアス / `NewType` |
| 特別な型（`time.Time`、`schema.UUID`、`schema.Date`、`netip.Addr`、`url.URL` ほか）、`encoding.TextUnmarshaler` の型 | その場に展開 | 組み込みの型 |
| `*T`、`Opt[T]`、`UnionN[...]` | その場に展開（`anyOf`） | `Optional` / `Union` |

- 定義の名前は型ごとに 1 つで、モードごとに別の定義（validation と serialization）を作る。2 つのスキーマが等しければ §4 の規則で 1 つの名前に合流する（D-026・D-086）。
- フィールドの制約タグで派生したノード（`type Tree map[string]Tree` に `min_length:"1"`）は、元の型とは別の定義になる。名前の候補は元の型と同じで、スキーマが違うので番号付きの名前に落ちる。pydantic も同じで、`Annotated[Tree, Field(min_length=1)]` は ref に `_{repr(metadata)}` を足した別の定義になり、`__main____Tree__1` と `__main____Tree__2` になる（付録 A.2）。

### 3.2 名前の 3 つの素（`schema.Namer`）

生成器は型ごとに `schema.Namer` から 3 つの文字列を受け取り、§4 の候補を作る。既定は `schema.DefaultNamer`。

| メソッド | 意味 | `DefaultNamer` の値 | pydantic |
|---|---|---|---|
| `Title(t)` | モデル・Enum の title（モデルの `title` タグがあればそちらが勝つ） | `Page[Item]`（引数は `, ` 区切り） | `cls.__name__` |
| `ShortName(t)` | 候補 1・2 の素 | `Page[Item]`、`Pair[str,Item]`（最上位の引数は `,` 区切り、内側は `, `） | 短い ref |
| `QualifiedName(t)` | 候補 3〜6 の素 | `github.com/x/m.Page[github.com/x/m.Item]` | id を除いた core ref |

`Namer` の実装が守ること:

- `ShortName` はパッケージを含めない。
- `QualifiedName` は、別の型には別の文字列を返すことが望ましい。同じ文字列を返した型どうしは出現番号で区別される（§4.3）。
- 3 つとも `*Type` だけで決まる純粋な関数にする（呼び出しの順序や状態に依存しない）。§5 の決定性はこれを前提にする。

### 3.3 型名とパッケージ（R2）

- **短い名前**は `reflect.Type.Name()` から型引数を除いたもの（`Item`、`Page`）。
- **修飾名**は `import path + "." + 型名`。正規化（R7）で `github.com/acme/app/models.Item` は `github__com_acme_app_models__Item` になる。pydantic のモジュール修飾名（`app.models.Item` → `app__models__Item`）に当たる。
  - パッケージ名（import path の最後の要素）ではなく import path 全体を使う。パッケージ名は一意でないため（`internal/v1/user` と `internal/v2/user`）。
  - `DefaultNamer.Package` は import path を短い表記に写す関数で、既定は恒等写像。golden テストは全パッケージを `__main__` に写して pydantic と比べている。
  - `package main` の型は import path が `main` なので `main__Item`（pydantic は `__main____Item`）。
  - 最後の要素に `.` を含む import path（`gopkg.in/yaml.v3`）は、reflect が型引数の文字列で `%2e` とエスケープする。`splitQualified` が元に戻す。
- **関数内で宣言した型**は、reflect では import path と名前がパッケージ直下の型と同じになり、宣言した関数を区別できない。同名の関数内の型が 2 つあれば修飾名も同じになり、出現番号で区別される（§4.3）。pydantic は `__qualname__`（`f.<locals>.Local`）で区別できる（§6 D3）。
- **型エイリアス**（`type ItemPage = Page[Item]`）は元の型そのもので、名前は `Page_Item_`。**定義型**（`type ItemPage Page[Item]`）は新しい型で、名前は `ItemPage`。

### 3.4 型引数（generics。R3）

reflect は型引数を型として返さないので、`reflect.Type.Name()` の文字列（`Page[github.com/x/m.Item]`）を `parseTypeName` で `TypeName{PkgPath, Name, Args}` の木に分解し、各引数を `display_as_type` 相当の表示に写す。

| Go の型引数 | 表示（`DefaultNamer`） | pydantic の対応 |
|---|---|---|
| `string` | `str` | `str` |
| `bool` | `bool` | `bool` |
| `int`、`int8`〜`int64`、`uint`〜`uint64`（`byte`、`rune` を含む） | `int` | `int` |
| `float32`、`float64` | `float` | `float` |
| `any`、`interface{}`、`json.RawMessage` | `Any` | `Any` |
| `[]byte` | `bytes` | `bytes` |
| `[]T` | `list[T]` | `list[T]` |
| `[N]T`（1 ≤ N ≤ 16） | `tuple[T, T, …]`（N 個） | `tuple[T, T]` |
| `[0]T`、`[N]T`（N > 16） | `tuple[T, ...]`（名前の長さを抑えるため） | `tuple[T, ...]` |
| `map[K]V` | `dict[K, V]` | `dict[K, V]` |
| `*T` | `Union[T, NoneType]`（`T` が `UnionN` なら平坦化して `Union[A, B, NoneType]`） | `Optional[T]` |
| `schema.Union2[A, B]` 〜 `Union8` | `Union[A, B]` | `Union[A, B]` |
| `time.Time` / `time.Duration` | `datetime` / `timedelta` | 同左 |
| `netip.Addr` / `netip.Prefix` | `IPvAnyAddress` / `IPvAnyNetwork` | 同左 |
| `url.URL` | `AnyUrl` | `AnyUrl` |
| `schema.UUID` | `UUID` | `UUID` |
| そのほかの名前付き型（他パッケージのもの、Enum、名前付きの非 struct 型を含む） | 型名（パッケージなし）。generic なら同じ規則で再帰 | クラスの `__qualname__` |

- 定義名の例: `Page[int]` → `Page_int_`、`Page[[]Item]` → `Page_list_Item__`、`Page[*int]` → `Page_Union_int__NoneType__`、`Pair[int, Pair[string, int]]` → `Pair_int_Pair_str__int__`、`Page[Union2[int, string]]` → `Page_Union_int__str__`、`Page[[20]int]` → `Page_tuple_int__________`（`...` の `.` が `__` になる。pydantic の `Page[tuple[int, ...]]` と同じ）。
- **修飾名では型引数の名前付き型にも import path を付ける**（`m.Page[a.Item]`）。pydantic は付けない（§6 D1）。組み込みに写す型（上の表で Python の名前になるもの）には付けない。
- 表示が Python の型 1 つに写る Go の型は区別がつかない（`Page[int8]` と `Page[int64]` はどちらも `Page[int]`）。スキーマが等しければ 1 つの定義に合流し、違えば（`WithIntegerRanges` を使ったときなど）出現番号で区別される（§6 D2）。
- 修正予定の表示は §7 の F1〜F3（`Opt[T]`、`Set[T]`、`Date` ほか、関数内の型、無名 struct）。

### 3.5 無名 struct（R4）

- フィールドの型やルートが無名 struct なら、定義にせずその場に `{"type":"object","properties":…}` を書く。struct 自体の title は付けず、フィールドの title はフィールド名から作る（pydantic の `_named_required_fields_schema` と同じ規則。`TestJSONSchemaUnnamedStructAndWrappers`）。
- 名前が無いので衝突は起きない。無名 struct は自分自身を参照できないので、再帰の問題も起きない。
- 無名 struct を型引数に使ったとき（`Page[struct{ A int }]`）の表示は §7 の F3 で決める。union の `loc` のラベルはすでに `struct`（[`union.md`](union.md) §5.5）。

### 3.6 埋め込み struct の平坦化とプロモーション（R5）

Go の埋め込みは pydantic の継承（`class UserIn(UserBase)`）に当たる。

- **平坦化**: json タグの無い埋め込み struct（値でもポインタでも）は、そのフィールドを外側の struct のメンバーとして取り込む（`reflectx.ModelOf`）。定義は外側の型の名前で 1 つだけ作る。埋め込まれた型は、別の場所でメンバーとして使われない限り components に出ない（FastAPI の `extra_models` tutorial002 の golden で `UserBase` が出ないのと一致）。
- **json タグ付きの埋め込み**（`Base \`json:"base"\``）は普通のメンバーで、`Base` が定義になり `$ref` で参照する。設定は継承しない。
- **プロモーション**: 外側のフィールドは、埋め込みから昇格した同じ外部名（json の名前。大文字と小文字を区別せずに比べる）のフィールドを隠す（Go のセレクタの規則と同じく浅いほうが勝つ。`reflectx` の `dedupe`）。同じ深さで同じ外部名が 2 つあれば Build エラー（`encoding/json` のように黙って両方を落とさない）。
- **設定の継承**: 埋め込み struct のブランクフィールドの設定（`title`、`description`、`extra`、`examples`、`val_json_bytes` / `ser_json_bytes`）は外側に継承され、外側のブランクフィールドが上書きする（pydantic: 親の `model_config` を子が上書きする。`description` だけは差がある: §7 の O2）。兄弟の埋め込みが同じキーを設定すると、値が同じでも Build エラー。**定義名は継承しない**（定義名は常に外側の型名で、継承した `title` は title だけに効く。pydantic も `Derived` の定義名は `Derived`、title は親の `BaseTitle`。付録 A.3）。
- 埋め込み由来のフィールドの順序と `description` の継承には pydantic との差がある（§7 の O1・O2。命名の範囲外）。

### 3.7 名前の明示指定（R6）

**定義名を変えるタグは設けない。**

- 理由:
  - pydantic にも FastAPI にもモデル単位の定義名の指定は無い（`model_config` の `title` は title だけを変える）。同じ Go のプログラムを FastAPI に移したときの名前の対応が崩れない。
  - 型が唯一の真実（`CLAUDE.md` §3 の 2）。名前を変えたいときは型名を変えるか、定義型（`type ItemPage Page[Item]`）を作れば足りる。
  - 2 つ目の名前の源を作ると、衝突の解決（§4）の前提（名前は型から決まる）が崩れ、タグどうしの衝突の扱いを別に決める必要が出る。
- モデルの `title` タグ（ブランクフィールド）と `JSONSchemaExtender` が返す `title` は title だけを変える（`TestNamingTitleDoesNotRename`）。フィールドの `title` タグは `$ref` の兄弟に付くだけで定義には影響しない。
- アプリ全体の規則を変えたいとき（パッケージ修飾を短くする、接頭辞を付けるなど）は `schema.Namer` を差し替える（`schema.WithNamer`）。ただし現状 `core/openapi_gen.go` は `DefaultNamer` に固定で、`fastapi.App` から差し替える手段が無い。App のオプションの追加は公開 API の追加なので別タスクにする（§7 の F5）。
- トレードオフ: 別パッケージの同名モデル（`user.Response` と `order.Response`）が両方使われると、長い修飾名（`github__com_acme_app_user__Response`）になる。FastAPI でも同じで（`app__routers__user__Response`）、型名を変えるのが基本の対処である。

### 3.8 正規化（R7）

`normalizeDefName` は pydantic の `normalize_name` と同じ（`[a-zA-Z0-9.\-_]` 以外を `_`、続けて `.` を `__`）。Go の識別子は Unicode の文字を使えるが、ASCII の英数字以外はすべて `_` になる（`Ítem` → `_tem`）。正規化で一致した別の型も、§4 の同じ手順で区別される。

---

## 4. 衝突の解決順序（R8）

### 4.1 候補

型 `t`、モード `m`（`Input` / `Output`）について、`s = normalize(ShortName(t))`、`q = normalize(QualifiedName(t))`、`n = 出現番号` として、次の順に試す（`newDefName`）。

1. `s`
2. `s-m`
3. `q`
4. `q-m`
5. `q__n`
6. `q-m__n`（仮の名前。生成中の `$ref` はこれで書き、`Definitions()` で最終名に書き換える）

### 4.2 選択

`buildRemapping` が pydantic の `from_prioritized_choices` と同じ手順で選ぶ。

1. 全定義の候補について、その候補を望む定義のスキーマを集め、正規形（`canonKey`: オブジェクトのキー順を問わない JSON の等価。`1` と `1.0` は等しい）で重複を除く。
2. 各定義は、望むスキーマが 1 種類だけの最初の候補を採る。
3. 採った名前より後ろの候補への参照を採った名前に書き換え、内側の定義の名前の変化を外側のスキーマに反映して 1 に戻る。採った名前の集合が前回と同じになったら終わる（最大 100 回。pydantic の不動点の判定と同じ）。
4. 同じ名前を採った定義はスキーマが等しいので、1 つの定義として出力する。

### 4.3 帰結（すべて pydantic と同じ。付録 A で実測）

| 状況 | 結果 |
|---|---|
| 片方のモードでしか使わない | `Item` |
| 両モードで使い、スキーマが等しい | `Item` |
| 両モードで使い、スキーマが違う | `Item-Input` / `Item-Output`。内側が分かれると、参照する外側も分かれる |
| 別パッケージの同名の型、スキーマが等しい | 1 つの `Item` に合流 |
| 別パッケージの同名の型、スキーマが違う、同じモード | 全員が修飾名（`github__com_x_a__Item`、`github__com_x_b__Item`） |
| 別パッケージの同名の型を、片方は入力、片方は出力でだけ使う | `Item-Input` / `Item-Output`（モード付きの候補が修飾名より先なので、別の型がモードで区別される） |
| 上に加えて片方を両モードで使う | `…_a__Item`、`…_b__Item`、`Item-Output`（修飾名は略記。b の同じスキーマが 2 つの名前を持つ。pydantic の癖をそのまま再現する） |
| 修飾名まで同じ（関数内の同名の型、表示が同じになる型引数、制約で派生した再帰コンテナ） | 出会った順の `q__1`、`q__2`（両モードで分かれれば `q-Input__1` など） |

### 4.4 型から作らない名前

- **`Body_{unique_id}`**: body を埋め込むときに `core/openapi_gen.go` が合成するモデル。`TypeName{Name: "Body_" + uniqueID}` で、パッケージを持たない。unique id は FastAPI の `generate_unique_id` と同じ。
- **予約名 `ValidationError` / `HTTPValidationError`**: 422 を持つ操作があると、`Definitions()` の後に固定の定義で**上書き**する（FastAPI の `definitions.update` と同じ。同名のアプリのモデルの参照は FastAPI の定義を指すことになる）。

---

## 5. 決定性の保証（R9）

| # | 保証 | 根拠 |
|---|---|---|
| G1 | 同じプログラム（同じルートを同じ順に登録）からは、components を byte 単位で同じに出す | 生成器の状態は `Add` の順の slice と、順序に依存しない map の参照だけで決まる。`buildRemapping` は定義を `g.order`（slice）の順に回し、map の反復順を出力に使わない。`*Type` のアドレスは map のキーにだけ使い、順序にも名前にも使わない。最後にキーでソートする |
| G2 | 番号付きの名前（候補 5・6）を除き、定義名は登録の順序に依存しない。入力の集合と各スキーマだけで決まる | 候補 1〜4 は `Namer` の値（純粋な関数）だけで決まり、選択はスキーマの等価だけで決まる |
| G3 | 番号付きの名前は、修飾名が同じ型に生成器が最初に出会った順で決まる | 出会う順は、ルートの解決順（登録順と `IncludeRouter` の順）、ルート内の入力の順（`core/openapi_gen.go` の `plan`: パラメータ → body → レスポンス → コールバック）、struct のフィールドの宣言順。どれもプログラムから決まる。FastAPI の順（`get_fields_from_routes`: 全ルートのコールバック → 全ルートの body → 全ルートのレスポンス → 全ルートのパラメータ）とは違う（§7 の F7） |
| G4 | 名前は goroutine のスケジュールや `Compile` のキャッシュの状態に依存しない | 名前付き struct と Enum は、`Compile` のキャッシュで `reflect.Type` ごとに 1 つの `*Type` になる（キャッシュに入らないのは不正な判別子の印を持つ union とそれを包むコンテナだけで、名前を持たない）。仮に同じ型が 2 つのノードになっても、スキーマが等しいので同じ名前に合流する。生成器は 1 回の生成で 1 つ使い捨てる |

- `TestNamingIsDeterministic` が G1・G2 を、`TestNamingOccurrenceFollowsFirstUse` が G3 を確かめる。
- **名前は局所的には決まらない**: あるモデルの定義名は、アプリのほかのモデルに依存する。例えば別パッケージの同名の型を使うルートを足すと、既存の `Item` が修飾名に変わる。FastAPI でも同じである。名前を安定させたいアプリは、アプリ内でモデルの名前を一意にする。
- 番号付きの名前に落ちる場合を減らすため、修飾名は型引数のパッケージまで含める（§6 D1）。残る場合は、関数内の同名の型（テストでよくある）、表示が同じになる型引数（§6 D2）、制約で派生した再帰コンテナ（pydantic と同じ）である。

---

## 6. pydantic / FastAPI との意図的な差

| # | 差 | 理由 | 出る条件 |
|---|---|---|---|
| D1 | 修飾名で、型引数の名前付き型にも import path を付ける（`m.Page[a.Item]`）。pydantic は付けず、`Page[a.Item]` と `Page[b.Item]` を出会った順に `__1`、`__2` にする | 名前が登録順に依存しないようにする（G2） | 型引数のパッケージだけが違う同名の generic のインスタンスが、スキーマが違う状態で同じアプリに並ぶとき |
| D2 | Python の型 1 つに写る Go の型（固定幅の整数、`float32` / `float64`、長さ 0 と 17 以上の配列、`any` と `json.RawMessage`）は、型引数の表示で区別しない | 定義名を pydantic で書いた同じモデルの名前に合わせる（`Page[int]`） | スキーマが違う場合だけ番号に落ちる（`WithIntegerRanges` の `Page[int8]` と `Page[int64]` など） |
| D3 | 関数内の型を宣言した関数で区別できない（pydantic は `f.<locals>.Local`） | reflect が宣言した関数を返さない | 関数内の同名の型が同じアプリに並ぶとき（番号に落ちる） |
| D4 | 修飾名は Python のモジュールではなく Go の import path（`main` パッケージは `main__Item`、pydantic は `__main____Item`） | Go の言語の差 | 修飾名に落ちたとき |

D1 は P1-07 で `docs/compat.md` §4.25 に記録済み（「暫定」の表記を確定に直す。§7 の F6）。

---

## 7. 既存実装との差分（修正点）

規則の骨格（候補、remapping、正規化、定義になる型、埋め込み、title）は実装済みで、golden と `schema/jsonschema_naming_test.go` が確認している。次の小さな差分が残る。F7 を除き、構造の変更は要らない（F7 は `core/openapi_gen.go` の `plan` を「入力を集める → FastAPI の順に `Add` する」の 2 段にする必要がある）。

### 7.1 命名の修正（別タスクで実装する）

| # | 現状 | 修正案 | pydantic / FastAPI の対応（付録 A） |
|---|---|---|---|
| F1 | 型引数の `schema.Opt[int]` は `Opt[int]`、`schema.Set[int]` は `Set[int]`、`schema.Date` は `Date`、`schema.TimeOfDay` は `TimeOfDay`、`schema.Email` は `Email`、`schema.HTTPURL` は `HTTPURL`、`schema.AnyURL` は `AnyURL`、`**int` は `Union[Union[int, NoneType], NoneType]` と表示される | `displayTypeName` を直す: `Opt[T]` → `Union[T, NoneType]`（`*T` と同じく `UnionN` を平坦化）、`Set[T]` → `set[T]`、`Date` → `date`、`TimeOfDay` → `time`、`Email` → `EmailStr`、`HTTPURL` → `HttpUrl`、`AnyURL` → `AnyUrl`、ポインタやオプションが重なったら `NoneType` を 1 つにまとめる | `Page[Optional[int]]` → `Page_Union_int__NoneType__`、`Page[set[int]]` → `Page_set_int__`、`Page[date]` → `Page_date_`、`Page[time]` → `Page_time_` |
| F2 | 関数内の型を型引数にすると、reflect の文字列の `·N` 接尾辞がそのまま出る（`Page[local·196]` → `Page_local_196_`）。N は宣言の位置で変わる | `Title` と `ShortName` では `·N` を除く（`Page[local]` → `Page_local_`）。`QualifiedName` には残す（別の型を区別できる） | 定義名は `Page_Local_`（title は `Page[f.<locals>.Local]`） |
| F3 | 無名 struct（と型リテラル）を型引数にすると、タグを含むリテラルの文字列がそのまま出る（`Page[struct { A int "json:\"a\"" }]`）。タグに対応の取れない括弧があると型引数の分解に失敗し、import path を含む生の文字列が名前になる | `Title` と `ShortName` では `struct` と表示する（union のラベルと同じ）。`QualifiedName` にはリテラルを残す。`splitTypeArgs` は引用符の中の括弧とカンマを数えない | 対応なし |
| F4 | 合成した `Body_` モデルはパッケージを持たないので、unique id が重複したルートで `Body_x__1` / `Body_x__2` になる | `core/openapi_gen.go` の `TypeName` に `PkgPath: "fastapi._compat.v2"` を与える（実測で `fastapi___compat__v2__Body_x__1` になることを確認済み） | `fastapi___compat__v2__Body_x__1` / `__2` |
| F7 | `core/openapi_gen.go` はルートごとに パラメータ → body → レスポンス → コールバック の順で `SchemaGenerator` に渡す | FastAPI の `get_fields_from_routes` と同じ順（全ルートのコールバック → body → レスポンス → パラメータ）で `Add` する。番号付きの名前（G3）だけに効く。優先度は低い（番号が付くのは F4 の重複した unique id と、制約で派生した再帰コンテナがルートをまたぐ場合くらいで、関数内の型の番号は D3 によりもともと FastAPI と一致しない） | `fa:openapi/utils.py:get_fields_from_routes`（543 行） |

F1〜F3 は union の `loc` ラベル（`goTypeLabel` が `DefaultNamer{}.Title` を使う）にも効く。ラベルは常に `DefaultNamer` を使い、OpenAPI の `Namer` の差し替えの影響を受けない（検証時の挙動なので）。

### 7.2 公開 API・文書の追従

- **F5**: `fastapi.App` から `schema.Namer`（または `DefaultNamer.Package`）を差し替えるオプション（仮称 `WithSchemaNamer`）。公開 API の追加なので、着手するときにユーザーに確認する。P1-14 の規則はこれが無くても成り立つ。
- **F6**: 文書とコメントの「暫定」を外して本書を参照する: `docs/design/api.md` §4.4 の `$defs` の名前の項、`docs/compat.md` §4.25 の「`$defs` の名前」、`schema/jsonschema_namer.go` の `Namer` / `DefaultNamer` の doc コメント（"provisional"）、`docs/design/doc-structure.md` の文書一覧の「（予定）」。あわせて `docs/compat.md` §4.25 の「`$ref` の書き換え」の項は古い（実装の `remapRefs` は pydantic と同じく ref と等しい任意の文字列を書き換える）ので直す。

### 7.3 範囲外の観察（命名ではないが、調査中に見つけた pydantic との差）

- **O1**: 埋め込みから昇格したフィールドを外側の同名フィールドで隠すと、Go はプロパティを外側のフィールドの位置に置く（`encoding/json` の順）。pydantic はオーバーライドしたフィールドを親の位置に残す（`class Shadow(Base): id: str` → `["id", "note"]`。付録 A.3）。JSON Schema の `properties` の順と、レスポンス JSON のキー順に出る。
- **O2**: ブランクフィールドの `description` は埋め込みで継承される。pydantic の description は docstring 由来で、サブクラスに継承されない（`title` と `json_schema_extra` は継承される。付録 A.3）。

---

## 8. 他の生成物との関係

- **union の `loc` のラベル**: モデルは `DefaultNamer{}.Title`（`Page[Item]`）。[`union.md`](union.md) §5.5。
- **GraphQL（P10-01）・protobuf（P11-01）**: 型名は本書の `ShortName` を出発点にしてよいが、それぞれの文字の規則（GraphQL の名前は `[_A-Za-z][_0-9A-Za-z]*` なので `-Input` は使えない、protobuf のメッセージ名）と衝突の規則は各設計で決める。JSON Schema の定義名をそのまま流用しない。

---

## 9. テスト

`schema/jsonschema_naming_test.go`（P1-14 で追加）:

| テスト | 確かめる規則 |
|---|---|
| `TestNamingOfNamedAndGenericTypes` | R2・R3（型名、generics、`*T`・`map`・`UnionN`・長い配列の表示、エイリアスと定義型、Enum）を生成器の最終的な定義名と title で |
| `TestNamingWhatIsADefinition` | R1・R4（無名 struct、名前付きの非 struct 型はその場に展開、再帰コンテナは title の無い定義） |
| `TestNamingEmbeddedStructs` | R5（平坦化、ポインタの埋め込み、タグ付きの埋め込みは参照、title の継承、外側のフィールドが昇格したものを隠す） |
| `TestNamingTitleDoesNotRename` | R6（`title` タグと `JSONSchemaExtender` の title は定義名を変えない） |
| `TestNamingSameNameInTwoPackages` | R8（別パッケージの同名: 単独なら短い名前、スキーマが違えば修飾名、等しければ合流、モード別の `-Input` / `-Output`、generic の型引数の修飾、`DefaultNamer.Package`） |
| `TestNamingOccurrenceFollowsFirstUse` | G3（番号は最初に出会った順） |
| `TestNamingConstrainedRecursiveContainer` | §3.1（制約で派生した再帰コンテナは番号付きの別定義。pydantic と同じ） |
| `TestNamingIsDeterministic` | G1・G2（入力の順を 14 通りに変えても定義名と definitions のバイト列が同じ。定義はソート済み） |

pydantic と byte 一致を確かめる既存の golden（`jsonschema_golden.json.gz` の `generics_many`・`collision`・`collision_modes` ほか、`union_golden_jsonschema.json.gz`）と、`Namer` の文字列を確かめる `TestDefaultNamer`・`TestNormalizeDefName`・`TestQualifiedNameQualifiesTypeArguments`・`TestSameNameTypesAreQualified` はそのまま有効である。F1〜F4 を実装するタスクは、付録 A.1・A.4 の値を期待値にしてテストを足す。

---

## 10. 決定ログへの追記案

- **D-xxx（P1-14）**: JSON Schema / OpenAPI の定義名は pydantic 2.14.4 の `get_defs_ref` と remapping をそのまま移植した規則で決める（本書 §1〜§5）。名前の素は `schema.Namer`（`Title` / `ShortName` / `QualifiedName`）で、既定の `DefaultNamer` は型名と Python 風の型引数の表示（`Page[Item]` → `Page_Item_`）、修飾には import path を使う。定義になるのは名前付き struct・Enum・再帰する名前付きコンテナだけで、無名 struct と名前付きの非 struct 型は展開する。埋め込みは継承として平坦化し、定義名は継承しない。定義名を変えるタグは設けない（`title` は title だけ）。pydantic との差は、修飾名で型引数も修飾すること（登録順に依存しないため）など §6 の D1〜D4 に限る。理由: 観測可能な OpenAPI の互換（§3 の 1）と、型が唯一の真実（§3 の 2）。
- 実装タスク案（`agent: impl`）: §7 の F1〜F4（表示の修正と `Body_` のパッケージ）。テストは付録 A.1・A.4 を期待値にする。F7（`SchemaGenerator` への入力の順を FastAPI に合わせる）は優先度が低いのでバックログでよい。
- 文書タスク案（`agent: docs`）: §7 の F6（api.md・compat.md・`jsonschema_namer.go` のコメントの「暫定」を外す、compat.md の `$ref` の書き換えの項を直す）。
- 要検討（ユーザー確認が要る公開 API）: F5（App から `Namer` を差し替えるオプション）。
- バックログ案: §7.3 の O1（昇格したフィールドを隠したときの順序）・O2（`description` の継承）。

---

## 付録 A. 実測（pydantic 2.14.4、FastAPI 0.168.4、`compat/python/.venv`）

いずれも `GenerateJsonSchema(ref_template="#/components/schemas/{model}").generate_definitions(...)` の結果。

### A.1 衝突とモード

| 入力 | 定義名 |
|---|---|
| `moda.Item`（validation）、`modb.Item`（serialization）、スキーマが違う | `Item-Input`、`Item-Output` |
| `moda.Item`（V）、`modb.Item`（V）、`modb.Item`（S） | `moda__Item`、`modb__Item`、`Item-Output` |
| `moda.Same`、`modb.Same`、スキーマが等しい | `Same`（1 つ） |
| `create_model("Body_x", __module__="fastapi._compat.v2", ...)` を 2 つ、スキーマが違う | `fastapi___compat__v2__Body_x__1`、`fastapi___compat__v2__Body_x__2` |

### A.2 制約付きの再帰型エイリアス

`Tree = TypeAliasType("Tree", "dict[str, Tree]")` を `a: Tree` と `b: Annotated[Tree, Field(min_length=1)]` で使うと、`__main____Tree__1` と `__main____Tree__2`（どちらも title なし）。

### A.3 継承

- `Base`（`model_config = ConfigDict(title="BaseTitle", json_schema_extra={"examples": [...]})`、docstring あり）を継承した `Derived` の定義名は `Derived`、title は `BaseTitle`、`examples` は継承、`description`（docstring）は継承しない。
- `class Shadow(Base): id: str`（`Base` は `id: int`、`note: str`）の `properties` の順は `["id", "note"]`。

### A.4 型引数の表示

| Python | 定義名 | title |
|---|---|---|
| `Page[Optional[int]]` | `Page_Union_int__NoneType__` | `Page[Union[int, NoneType]]` |
| `Page[set[int]]` | `Page_set_int__` | `Page[set[int]]` |
| `Page[date]` | `Page_date_` | `Page[date]` |
| `Page[time]` | `Page_time_` | `Page[time]` |
| `Page[tuple[int, ...]]` | `Page_tuple_int__________` | `Page[tuple[int, ...]]` |
| `Page[Local]`（`Local` は関数 `f` の中のクラス） | `Page_Local_` | `Page[f.<locals>.Local]` |
