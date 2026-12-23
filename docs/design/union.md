# ユニオン型の設計（P1-16）

`int | str`、`Union[A, B]`、`Item | list[Item]`、`response_model=PlaneItem | CarItem`、判別 union（`Field(discriminator=...)`）を `schema` の型モデルでどう表し、デコーダ（P1-04）・シリアライザ（P1-08）・JSON Schema（P1-07）・`fastapi` のパラメータ処理にどう接続するかを決める。

- 状態: **確定**（Q-11 は D-073 で §2・§3・§12 の推奨案に確定）。デコーダ（P1-19）とエンコーダ（P1-20）は実装済み（付録 C）。JSON Schema（P1-21）も実装済み（付録 D）。
- 原典: pydantic-core 2.50.5 `src/validators/union.rs`（`UnionValidator::validate_smart`、`TaggedUnionValidator`）、`src/validators/literal.rs`（`LiteralLookup`）、`src/validators/validation_state.rs`（`floor_exactness`、`add_fields_set`）、`src/input/input_python.rs`（各型の exactness）、pydantic 2.14.4 `pydantic/json_schema.py`（`union_schema`、`tagged_union_schema`、`get_flattened_anyof`）、`pydantic/_internal/_discriminated_union.py`、FastAPI 0.168.4 `fastapi/dependencies/utils.py`（form の union モデル）、`fastapi/_compat/shared.py`（パラメータの形の判定）。
- 本書の挙動の記述は、pydantic 2.14.4 / FastAPI 0.168.4 を実際に動かして確かめた（付録 A）。調査ノート `docs/reference/pydantic.md` §3.16 の「strict で全候補 → lax で全候補」という 2 段の説明は**古い版の挙動で、現行版は 1 パス**である（§5.2）。調査ノートの訂正は本書の followup とする。

---

## 0. 結論（要約）

| 項目 | 決定（推奨） |
|---|---|
| 表現 | **ジェネリクスの値型 `schema.Union2[A, B]` 〜 `schema.Union8[...]`**（案 A）。中身は非公開の `v any` と `i uint8`。封印された非公開インタフェースで検出する。`fastapi.Union2` 〜 `fastapi.Union8` は型エイリアス |
| アクセサ | `Value() any`（型スイッチ用）、`Get1() (A, bool)` 〜、`Set1(A)` 〜（ポインタレシーバ）、`IsZero()`、`MarshalJSON` / `UnmarshalJSON` |
| null 許容 | メンバーに null を入れない。`*schema.Union2[A, B]` / `schema.Opt[schema.Union2[A, B]]` で表す |
| 判別子 | 使用箇所のタグ `discriminator:"pet_type"`（pydantic の `Field(discriminator=)` と同じ置き場所）と、メンバー側の印 `discriminator:""`（型レベルの既定。リスト・レスポンス・`TypeAdapter` でも効く） |
| 照合モード | smart（既定。pydantic-core と同じ 1 パスの exactness 比較）、`union_mode:"left_to_right"`、判別 union |
| 型モデル | `KindUnion`（Kind の末尾に追加）、`Type.Members []*Type`、`Type.Discriminator *Discriminator`、`Type.UnionMode` |
| エラー | 候補ごとのエラーに pydantic の `get_name()` 相当のラベルを loc として挿入する（`int`、`str`、`list[Item]`、`dict[str,int]`、モデル名、`str-enum[Color]` など。§5.5）。判別 union は `union_tag_invalid` / `union_tag_not_found`、メンバーのエラーには tag 値を挿入する |
| JSON Schema | smart は `anyOf`（平坦化と重複除去）、判別 union は `oneOf` + `discriminator{propertyName, mapping}`、null 許容は `anyOf: [..., {"type":"null"}]` |

---

## 1. 要件

### 1.1 FastAPI で使われる範囲

| 用途 | FastAPI / pydantic | 出典 |
|---|---|---|
| Optional | `Item \| None` | 多数（既に `*T` / `Opt[T]` で実現済み） |
| スカラーの union | `int \| str`（query / path / body の値） | `docs_src/python_types/tutorial008b.py` |
| モデルの union（レスポンス） | `response_model=PlaneItem \| CarItem` | `docs_src/extra_models/tutorial003.py` |
| モデルとリストの union | `Union[Item, list[Item]]` | body の典型 |
| 判別 union（body） | `Annotated[Union[Cat, Dog], Body(discriminator="pet_type")]` | release notes #14512 |
| 判別 union（モデルのフィールド、リストの要素） | `pet: Cat \| Dog = Field(discriminator=...)`、`list[Annotated[Cat \| Dog, Field(discriminator=...)]]` | pydantic の基本形 |
| form の union モデル（0.168 の新機能） | `Annotated[Person \| Company \| None, Form(discriminator="kind")]` | `docs_src/request_form_models/tutorial006.py` / `tutorial007.py` |
| 照合モード | `Query(union_mode="left_to_right")` など（0.168 で全パラメータ関数に追加） | `fastapi/param_functions.py` |

### 1.2 pydantic の意味論（要点。詳細は §5）

1. **smart モード**（既定）: 全候補を lax で 1 回ずつ検証する。**exact** で「セットされたフィールド数」を持たない候補が成功したら即座に返す。そうでなければ「セットされたフィールド数（入れ子のモデルを含む合計）」→ exactness の順で最良の候補を選び、同点なら先の候補を選ぶ。
2. **全候補が失敗**したら、候補順に各候補のエラーを並べ、loc の先頭（その union の位置の直後）に候補のラベルを挿入する。
3. **判別 union**: 入力 dict から tag を取り出し、Literal の値で候補を 1 つに決める。tag が無ければ `union_tag_not_found`、どれにも一致しなければ `union_tag_invalid`。選んだ候補のエラーには tag 値を loc として挿入する。
4. **Optional の union**: `Union[A, None, B]` は `nullable(union[A, B])` に正規化され、None は候補に入らない（エラーにも `none` のラベルは出ない）。JSON Schema の null は最後に置かれる。

---

## 2. 表現の選択

### 2.1 候補

| 案 | 宣言 | 概要 |
|---|---|---|
| **A（推奨）** | `Pet schema.Union2[Cat, Dog]` | ジェネリクスの値型。候補は型引数 |
| B | `type Pet interface{ isPet() }` + `schema.RegisterUnion[Pet](Cat{}, Dog{})` | Go の interface とグローバル登録 |
| C | ``Pet any `union:"Cat,Dog"` `` | タグで型名を列挙する（名前から型を引く登録が要る） |
| D | `type Pet struct{ schema.OneOf }` + `func (Pet) UnionMembers() []any { return []any{Cat{}, Dog{}} }` | 名前付き型が自分で候補を宣言する（`Enum.EnumValues() []any` と同じ流儀） |

案 D の変形として「ユーザー定義 interface 型のフィールドに候補を宣言させる」方式も検討したが、Go の reflect は interface の実装型を列挙できず、interface 型の値（nil）にメソッドも呼べない。候補の一覧はどこかに書く必要があり、書ける場所は「タグ（= C）」「グローバル登録（= B）」「名前付きの具象型のメソッド（= D）」のどれかになる。interface 単体では成立しない。

### 2.2 比較

| 観点 | A: `Union2[A, B]` | B: interface + 登録 | C: タグ列挙 | D: 名前付き型 + `UnionMembers()` |
|---|---|---|---|---|
| 定義の短さ | **0 行**（フィールドの型に直接書く） | interface 1 + メソッド N + 登録 1 | 0 行（ただし登録が要る） | 型 1 + メソッド 1 |
| 読み出しの型安全 | `Value()` の型スイッチ、`Get1()` は静的に型付き | 型スイッチ（interface なので自然） | `any` の型スイッチ | `Value()` の型スイッチ |
| 書き込みの型安全 | **`Set1(v A)` がコンパイル時に検査** | interface を満たす値だけ（静的） | なし（実行時） | なし（`Set(v any)` を実行時に検査） |
| グローバル可変状態 | なし | **あり**（CLAUDE.md §12 に反する） | **あり** | なし |
| 候補数 | 上限あり（Union8 まで） | 無制限 | 無制限 | 無制限 |
| 名前（GraphQL の union 名など） | なし（型引数から機械的） | interface 名 | なし | 型名 |
| `any` との区別 | 明確（封印された型） | 明確 | タグの有無だけ | 明確 |
| JSON Schema / OpenAPI | 同じ（`anyOf` / `oneOf`。union は `$defs` に入らない） | 同じ | 同じ | 同じ |
| FastAPI からの移植 | `Union[A, B]` → `Union2[A, B]` がそのまま対応 | 遠い | 近い | 遠い |

### 2.3 推奨と理由

**案 A を採用する。**

- `Union[A, B]` をその場に書ける（宣言 0 行）。FastAPI のコードの移植が素直で、`Item | None` → `*Item` と同じ感覚で書ける。
- 書き込みまでコンパイル時に型検査できるのは A だけである（`Set2(car)` に `PlaneItem` を渡すとコンパイルエラー）。
- グローバル状態がない。`Compile` は `reflect.Type` だけから候補を得られる。

トレードオフ:

- **候補数に上限がある。** Go には可変長の型引数がない。`Union2` 〜 `Union8` を用意する（U-1）。上限を超える判別 union（イベント型が 10 種類など）は、将来、案 D を「同じ `KindUnion` を作る別の宣言方法」として後から互換的に追加できる（`KindUnion` ノードは宣言方法に依存しない設計にする）。
- **型に名前がない。** GraphQL の union 名などが要る場面では、P10-01 で名前の与え方を決める（followup）。
- **位置で呼ぶアクセサ**（`Get1` / `Set2`）は読みにくい。主な読み方は `Value()` の型スイッチとし、`GetN` / `SetN` は型安全な補助と位置付ける。

---

## 3. 公開 API

### 3.1 型とメソッド（`schema` パッケージ）

```go
// Union2 holds exactly one value of A or B (pydantic: Union[A, B]). The zero value
// is empty: decoding never produces an empty union, and serializing one is an error.
type Union2[A, B any] struct {
	v any   // the member value (A or B), boxed
	i uint8 // 0: empty, 1: A, 2: B
}

func (u Union2[A, B]) Value() any                  // 保持しているメンバー（空なら nil）。型スイッチで使う
func (u Union2[A, B]) Get1() (A, bool)             // 1 番目のメンバーなら値と true
func (u Union2[A, B]) Get2() (B, bool)
func (u *Union2[A, B]) Set1(v A)                   // 1 番目のメンバーとして保持する
func (u *Union2[A, B]) Set2(v B)
func (u Union2[A, B]) IsZero() bool                // 空なら true（`json:",omitzero"` 用）
func (u Union2[A, B]) MarshalJSON() ([]byte, error) // encoding/json 用。保持値の JSON、空なら null
func (u *Union2[A, B]) UnmarshalJSON(b []byte) error // encoding/json 用。schema のデコーダ（smart / メンバー側の判別子）で検証する

// Union3[A, B, C] ... Union8[A, B, C, D, E, F, G, H] も同形（Get1..GetN / Set1..SetN）。

// 非公開（封印）: Compile が検出し、デコーダとエンコーダが読み書きに使う。
type unionValue interface {
	unionMembers() []reflect.Type // 値レシーバ。Compile がゼロ値に対して呼ぶ
	unionGet() (int, any)
}
type unionSetter interface{ unionSet(i int, v any) } // ポインタレシーバ
```

- `fastapi` パッケージは `Opt[T]` と同じくジェネリック型エイリアスで再公開する: `type Union2[A, B any] = schema.Union2[A, B]` 〜 `Union8`（Go 1.24 以降。go.mod は 1.25）。
- 型の定義は `Union2` 〜 `Union8` の 7 個を生成する（stdlib だけの生成スクリプト `schema/gen_union.go`（`//go:build ignore`）→ `schema/union_gen.go`）。
- **値の意味論**: 保持値は `any` に入った値（コピー）である。union をコピーしても保持値は共有されない（スパイクで確認）。
- **型エイリアスで名前を付ける**: `type ItemOut = schema.Union2[PlaneItem, CarItem]`。`type ItemOut schema.Union2[...]`（定義型）はメソッドを失うので union にならない。`Compile` は、フィールドが `schema` パッケージで宣言された非公開の `v` / `i` だけの struct（= `UnionN` を基底型にした定義型）を検出して、`=` を使うよう促すエラーを出す（§4.3 の検査 7）。何もしないと「公開フィールドのない空のモデル」として黙って通ってしまうためである。

### 3.2 タグ

| タグ | 付ける場所 | pydantic / FastAPI | 意味 |
|---|---|---|---|
| `discriminator:"pet_type"` | union 型のフィールド（`*` / `Opt` を透過）。パラメータ（`body:""` / `form:""`）と body モデルのメンバー | `Field(discriminator=...)`、`Body(discriminator=...)`、`Form(discriminator=...)` | 使用箇所での判別子。メンバー struct の外部名（json 名）`pet_type` の Literal で候補を選ぶ |
| `discriminator:""` | メンバー struct の判別フィールド（`enum` タグ必須） | （Go の拡張） | 型レベルの判別子の印。このメンバーを含む union は、使用箇所にタグが無くても判別 union になる（§3.3） |
| `discriminator:"-"` | union 型のフィールド | — | メンバー側の印を無視して smart にする（逃げ道） |
| `union_mode:"left_to_right"` | union 型のフィールド | `Field(union_mode="left_to_right")`、`Query(union_mode=...)` ほか | 左から順に試し、最初に成功した候補を使う。`smart` は既定値の明示 |

- 1 つのキー `discriminator` を、値ありなら「この名前で判別する」、値なしなら「このフィールドが判別子である」として使い分ける。union 型でないフィールドに値ありを付ける、union 型のフィールドに値なしを付ける、は型との組み合わせの誤りなので、制約タグが型に合わない場合と同じく `Build()` エラーにする（§4.3 の検査 9・13。タグの構文の誤りだけが登録時の panic。api.md §3 の分担）。
- `discriminator` と `union_mode` の併用は `Build()` エラー。
- **union 型のフィールドに制約タグ（`gt`、`max_length`、`pattern`、`enum` ほか）は付けられない**（`Build()` エラー）。メタデータ（`default`、`title`、`description`、`examples`、`deprecated`、`hidden`、`required`）は付けられる。`default` は JSON で書き、union のデコーダで変換する（`default:"1"` は `Union2[int, string]` の int）。

### 3.3 判別子の決まり方

1. 使用箇所のタグ `discriminator:"name"` があればそれを使う（メンバー側の印は見ない）。各メンバーは外部名 `name` のフィールドを持ち、その型に `enum` タグ（Literal）が付いていなければならない。
2. 使用箇所が `discriminator:"-"` なら smart（`union_mode` に従う）。
3. どちらも無く、メンバーのいずれかに印 `discriminator:""` があれば、**全メンバー**が struct で同じ外部名のフィールドに印を持たなければならない（1 つでも欠けたら `Build()` エラー。印の付け忘れを黙って smart にしないため）。満たせば判別 union。
4. どれにも当たらなければ smart。

メンバー側の印が必要になる場面（使用箇所のタグでは書けない）:

| 場面 | 例 | 使用箇所のタグだけの場合 |
|---|---|---|
| リスト・マップの要素 | `Pets []schema.Union2[Cat, Dog]` | P1-15 の `items_discriminator` が必要 |
| レスポンス（`Out`） | `func(...) ([]Event, error)`、`Event = schema.Union3[A, B, C]` | タグを付ける場所がない。OpenAPI が `oneOf` + mapping にならず `anyOf` になる |
| `TypeAdapter[T]`、`encoding/json` の `UnmarshalJSON` | | 判別子を渡せない |
| 再利用 | 同じ union を 5 か所で使う（pydantic では `Pet = Annotated[..., Field(discriminator=...)]` を 1 回定義する） | 毎回タグを書く |

逆に、使用箇所のタグが必要になる場面は「メンバーが他パッケージの型でタグを書き足せない」場合と、FastAPI からの素直な移植である。両方を持つ理由はここにある（U-3）。

### 3.4 使用例

```go
// スカラーの union（query、body のフィールド）
type SearchIn struct {
	Q schema.Union2[int, string] `query:"q"`
}

// body 全体が union（FastAPI: item: Union[Item, list[Item]]）
type CreateIn struct {
	Item schema.Union2[Item, []Item] `body:""`
}
func create(ctx context.Context, in CreateIn) (Msg, error) {
	switch v := in.Item.Value().(type) {
	case Item:
		return save(v)
	case []Item:
		return saveAll(v)
	}
	panic("unreachable") // デコード後は必ずどちらか
}

// 判別 union（使用箇所のタグ。FastAPI の Body(discriminator=...) と同じ置き場所）
type Cat struct {
	PetType string `json:"pet_type" enum:"cat"`
	Meows   int    `json:"meows"`
}
type Dog struct {
	PetType string  `json:"pet_type" enum:"dog"`
	Barks   float64 `json:"barks"`
}
type Owner struct {
	Pet   schema.Union2[Cat, Dog]  `json:"pet" discriminator:"pet_type"`
	Spare *schema.Union2[Cat, Dog] `json:"spare" discriminator:"pet_type"` // null 許容
}

// 判別 union（メンバー側の印。リストでもレスポンスでも効く）
type Created struct {
	Type string `json:"type" enum:"created" discriminator:""`
	ID   int    `json:"id"`
}
type Deleted struct {
	Type string `json:"type" enum:"deleted" discriminator:""`
	ID   int    `json:"id"`
}
type Event = schema.Union2[Created, Deleted]
func listEvents(ctx context.Context, in struct{}) ([]Event, error) { /* ... */ }

// レスポンスモデル（FastAPI: response_model=PlaneItem | CarItem）
type ItemOut = fastapi.Union2[PlaneItem, CarItem]
func readItem(ctx context.Context, in ReadItemIn) (ItemOut, error) {
	var out ItemOut
	if it, ok := planes[in.ItemID]; ok {
		out.Set1(it)
	} else {
		out.Set2(cars[in.ItemID])
	}
	return out, nil
}
// FastAPI のチュートリアルどおり任意の値を返す書き方（P2-08 / P4 で対応。§8.3）:
// fastapi.Get(app, "/items/{item_id}", readItemAny, fastapi.ResponseModel[ItemOut]())

// form の union モデル（FastAPI 0.168: Form(discriminator="kind")。P2-17）
type CreateContactIn struct {
	Contact *schema.Union2[Person, Company] `form:"" discriminator:"kind"`
}
```

---

## 4. 型モデル（P1-02 の `Compile` への追加）

### 4.1 `Kind` と `Type`

```go
const (
	// ... 既存の値は変えない
	KindStruct
	KindUnion // schema.Union2..Union8 (pydantic: Union / tagged union)
)

type Type struct {
	// ... 既存のフィールド
	// Members are the member types of a KindUnion in type-argument order: canonical
	// nodes (a member never carries constraint tags).
	Members []*Type
	// Discriminator makes a KindUnion a tagged union; nil for smart and
	// left-to-right unions. Set on the canonical node when the members carry the
	// `discriminator:""` mark, on a derived node for a use-site tag.
	Discriminator *Discriminator
	// UnionMode is the matching mode of a KindUnion without a discriminator.
	UnionMode UnionMode
}

type UnionMode uint8

const (
	UnionSmart UnionMode = iota // pydantic: union_mode="smart" (the default)
	UnionLeftToRight            // pydantic: union_mode="left_to_right"
)

// Discriminator describes a tagged union (pydantic: tagged_union_schema).
type Discriminator struct {
	// Name is the external (json) name of the members' tag field.
	Name string
	// Choices map tag values to members, in member order and, within a member,
	// in the order of its enum tag (this order is the expected_tags order).
	Choices []DiscriminatorChoice
}

type DiscriminatorChoice struct {
	Value  any // string or int64: the Literal value
	Member int // index into Type.Members
}
```

- `KindUnion` は既存の値を変えないよう**末尾**に追加し、`kindNames` に `"union"` を足す。
- `Type.derive()` は `Members`、`Discriminator`、`UnionMode` もコピーする（`TestDeriveCopiesEveryField` が検出する）。
- `Nullable()` は union に対して false（null 許容は外側の `KindPtr` / `KindOpt`）。

### 4.2 検出

`compile()` で、`special` と `Opt` の判定の直後、Enum / TextUnmarshaler / struct の判定より前に置く。

```go
if t.Kind() == reflect.Struct && t.Implements(typeUnionValue) {
	n.Kind = KindUnion
	members := reflect.Zero(t).Interface().(unionValue).unionMembers()
	// 検査（§4.3）のあと、各メンバーを c.compile(m, s) し n.Members に入れる
}
```

- `UnionN` は `MarshalJSON` / `UnmarshalJSON` を持つので、`setHooks` は JSONMarshal / JSONUnmarshal を記録する。**デコーダの `jsonHookKind` に `KindUnion` を入れない**（組み込みの意味を持つ Kind と同じ扱い）。**エンコーダの `opFor` は `t.Hooks.JSONMarshal` より前に `KindUnion` を見る**。
- `internal/reflectx`: `isParamModelType` は union を param model として扱わない（`Opt` と同じく型名で判定する `IsUnion` フックを `Options` に足す: パッケージが `schema` で名前が `Union2[`〜`Union8[` で始まる struct）。`Required` の規則は変えない（値型なので default が無ければ必須）。
- タグの解析（reflectx）: 既知のキーに `discriminator`、`union_mode` を足す（typo 検出の対象。depends / security のフィールドでは拒否する `constraintKeys` 相当の集合にも入れる）。`FieldTags` に `Union UnionTag{Discriminator *string; Mode string}` を追加する。

### 4.3 `Compile` の検査（すべて `*CompileError`。`Build()` がまとめて返す）

| # | 条件 | エラーの要旨 | pydantic |
|---|---|---|---|
| 1 | メンバーが `*T` / `Opt[T]` | null 許容のメンバーは使えない。`*schema.Union2[...]` を使う | `Union[A, None]` は nullable に正規化される |
| 2 | メンバーが `any` / `json.RawMessage` | `any` のメンバーは使えない | 許す（ただし常に一致する） |
| 3 | メンバーが union | 入れ子の union は使えない。`UnionN` に平坦化する | 型システムが平坦化する |
| 4 | 同じ型のメンバーが 2 つ | メンバーの重複 | 型システムが重複を除く |
| 5 | メンバーが未対応の型 | 既存のメッセージ（`unsupported type ...`） | — |
| 6 | union のフィールドに制約タグ | 制約は union に付けられない（メンバーの型で表す） | 型ごとの可否による |
| 7 | 定義型 `type X schema.Union2[...]` | メソッドが無いので union にならない。`type X = ...` を使う | — |
| 8 | 判別子: メンバーが struct でない | `<型> is not a valid discriminated union variant` | `TypeError: The core schema type ... is not a valid discriminated union variant` |
| 9 | 判別子: メンバーに外部名 `name` のフィールドが無い、または `enum` タグが無い、または string / 整数以外の型 | `<型> needs field 'name' to be of type Literal (an enum tag)` | `PydanticUserError: ... needs field ... to be of type Literal`（code `discriminator-needs-literal`） |
| 10 | 判別子: 同じ tag 値が 2 つのメンバーに | `Value 'cat' for discriminator 'pet_type' mapped to multiple choices` | 同文の `TypeError` |
| 11 | メンバー側の印が一部のメンバーにしか無い、または名前が食い違う | 判別子の印の不整合（`discriminator:"-"` で smart にできる）。**使用箇所に判別子タグ（名前か `-`）があれば検査しない**（§3.3 の規則 1・2）。タグなしの使用（ルート、リスト・map の要素、ポインタ、`Out`）で検査する | —（Go の拡張） |
| 12 | `discriminator` と `union_mode` の併用 | 併用できない | — |
| 13 | `discriminator` / `union_mode` を union でない型に付けた（`*` / `Opt` を透過した後） | union でない。リストの要素にはメンバー側の印を使う | `list` に付けると `TypeError`（要素の union に付けるよう促す） |

- 判別子の検査はメンバーのノードが完成した後に行う（制約の適用と同じ `c.deferred`。再帰型のため）。
- メンバー側の印の検査（印に `enum` タグが要ることなど）は、その struct のコンパイル時に行う（union で使われなくても誤りは誤り）。

### 4.4 パラメータのコンパイル（`CompileField`）との関係

- `query:"q"`、`path:"x"`、`header:"x"`、`cookie:"x"`、`form:"x"` の union は、ソースの文字列を入力としてデコーダの union 経路で変換する（§5.7）。
- `query:""` / `header:""` / `cookie:""` に union を付けても param model にはならない（`reflectx` の `IsUnion` フックで除外する）。タグの名前を省いた通常のパラメータ（フィールド名から導出した名前）として扱い、スカラーのフィールドと一貫させる。FastAPI の `_get_model_type` は「モデル 1 つ + None」しか扱わないが、Go では param model の判定が型ベースなので union は対象外にするだけでよい。`form:""` の union（モデルの union）は P2-17（§8.2）。
- `form:""` の union（モデルの union）は FastAPI 0.168 の「form の union モデル」で、P2-17 で扱う（§8.2）。
- `body:""` の union は body 全体が union になる（FastAPI: `item: Union[A, B]`）。

---

## 5. デコーダ（P1-04 への接続点）

### 5.1 状態の追加: exactness とセットされたフィールド数

```go
type exactness uint8

const (
	exLax exactness = iota
	exStrict
	exExact
)

type decState struct {
	// ... 既存
	exact     exactness // floored by the converters; read by union decoders (pydantic: state.exactness)
	fieldsSet int       // -1: none (pydantic: fields_set_count = None)
}

func (st *decState) floor(e exactness) { if e < st.exact { st.exact = e } }
func (st *decState) addFieldsSet(n int) {
	if st.fieldsSet < 0 { st.fieldsSet = 0 }
	st.fieldsSet += n
}
```

- `Decode` の開始時は `exact = exExact`、`fieldsSet = -1`。union の外では誰も読まないので、各変換器は常に `floor` を呼んでよい（1 バイトの比較と代入）。

**exactness の表**（FastAPI の入力 = Python モードの `json.loads` の値。原典は `input_python.rs` の `ValidationMatch` と各 validator の `floor_exactness`。付録 A で実測）:

| ノード | 入力 | exactness | 原典 / 実測 |
|---|---|---|---|
| `KindString` | str | exact | `validate_str` |
| `KindInt` / `KindUint` | int | exact | `validate_int` |
| 〃 | bool、整数値の float、str | lax | 〃（`Union[bool, int]` に `1` → `1`） |
| `KindFloat` | float | exact | `validate_float` |
| 〃 | int | strict | 〃（`Union[float, int]` に `1` → `1`、`"1"` → `1.0`） |
| 〃 | bool、str | lax | 〃 |
| `KindBool` | bool | exact | `validate_bool` |
| 〃 | int 0 / 1、float、str | lax | 〃（`Union[int, bool]` に `"1"` → `1`） |
| `KindBytes` | str | lax | `validate_bytes`（`Union[bytes, str]` に `"x"` → str） |
| `KindTime` / `KindDuration` | str、数値 | lax | `validate_datetime` / `validate_timedelta`（`Union[datetime, str]` → str） |
| `KindUUID` | str | lax | `uuid.rs`（Python モードは lax） |
| `KindURL` | str | lax | `url.rs`（「str が url に勝つ」） |
| `KindIP` / `KindPrefix` | str、int | **exact** | Python の plain validator は exactness を下げない（実測: `Union[IPvAnyAddress, str]` に `"1.2.3.4"` → IP） |
| `KindEnum` | すべて | lax | `enum_.rs` は常に lax に下げる（`Union[E, str]` に `"a"` → str） |
| Literal（`enum` タグ） | 一致した値 | exact | `literal.rs` は下げない |
| `KindText`（`encoding.TextUnmarshaler`） | str | exact | 対応物なし。pydantic の `PlainValidator` 相当として扱う（§9） |
| json.Unmarshaler の型（`modeJSON`） | すべて | exact | 同上 |
| `KindAny` | すべて | strict | `any.rs` |
| `KindPtr` / `KindOpt` | null | 変えない | `nullable.rs` |
| `KindSlice` | list | 変えない（要素が下げる） | `validate_list`（list は exact） |
| `KindArray`（tuple） | list | lax | `validate_tuple`（tuple 以外は lax。`Union[tuple[int, ...], list[int]]` に `[1]` → list） |
| `KindMap` | dict | 変えない（キーと値が下げる。キーは `setString` なので int キーは lax） | `validate_dict` |
| `KindStruct` | dict | strict。さらにフィールド数を加算（下記） | `model.rs`（新しいモデルの構築は strict） |
| `Validate` フック | — | 変えない | `function-after` は内側の exactness のまま |

**セットされたフィールド数**（`model_fields.rs`）: `decodeStruct` は、入力に**存在し検証に成功した**フィールドを数え、struct 全体が成功したときだけ `st.addFieldsSet(n)` を呼ぶ。default で埋めたフィールドと、無視した余分なキーは数えない。入れ子のモデル（フィールド、リストの要素、マップの値）も同じ `st` に加算するので、**部分木の合計**になる（実測: `Union[D, C]` で、`D{inner: dict[str,int]}` は 1、`C{inner: Inner{a, b}}` は 3 → C）。

### 5.2 smart モード（`UnionValidator::validate_smart` の移植）

```go
func (d *decoder) decodeSmart(st *decState, acc unionSetter, in any) {
	oldExact, oldFS := st.exact, st.fieldsSet
	before := len(st.errs)
	best, bestExact, bestFS := -1, exLax, -1
	var bestVal reflect.Value
	for i, m := range d.members {
		st.exact, st.fieldsSet = exExact, -1
		tmp := reflect.New(m.t.GoType).Elem() // each candidate gets a fresh value: no rollback of dst
		n := len(st.errs)
		st.push(d.labels[i]) // the candidate's errors get the label in their loc
		m.decode(st, tmp, in)
		st.pop()
		if len(st.errs) > n { // failed
			if best >= 0 {
				st.errs = st.errs[:n] // pydantic records errors only while nothing succeeded
			}
			continue
		}
		if st.exact == exExact && st.fieldsSet < 0 { // exact with no fields set: return at once
			st.errs = st.errs[:before]
			st.exact, st.fieldsSet = oldExact, oldFS
			acc.unionSet(i+1, tmp.Interface())
			return
		}
		better := best < 0
		if !better {
			if bestFS >= 0 && st.fieldsSet >= 0 && bestFS != st.fieldsSet {
				better = bestFS < st.fieldsSet
			} else {
				better = bestExact < st.exact
			}
		}
		if better {
			best, bestExact, bestFS, bestVal = i, st.exact, st.fieldsSet, tmp
		}
	}
	st.exact, st.fieldsSet = oldExact, oldFS
	if best < 0 {
		return // every candidate failed: their labelled errors are in st.errs, in member order
	}
	st.errs = st.errs[:before]
	st.floor(bestExact)
	if bestFS >= 0 {
		st.addFieldsSet(bestFS)
	}
	acc.unionSet(best+1, bestVal.Interface())
}
```

- 比較規則は原典のとおり: 両方がフィールド数を持ち値が異なればフィールド数、それ以外は exactness が**厳密に大きい**ときだけ置き換える（同点は先の候補）。
- **入れ子の union**: 内側の union は自分の結果の exactness で外側を下げ、フィールド数を加算する。exact で即座に返る場合は外側の状態を元に戻す（原典と同じ）。
- 成功した候補の後に評価した候補のエラーは記録しない（最終的に成功するので結果に影響しないが、原典に合わせて捨てる）。
- **`Validate` フックは選ばれなかった候補でも走る**（pydantic の validator も同じ）。フックに副作用を持たせないことを godoc に書く。
- `noChecks`（default の変換）でも同じアルゴリズムで動く。

### 5.3 left_to_right モード

候補を順に試し、最初に成功した候補で返す（exactness とフィールド数は比較しない。状態のリセットもしない）。全部失敗したらラベル付きのエラーが候補順に残る。

### 5.4 判別 union（`TaggedUnionValidator` の移植）

```go
func (d *decoder) decodeTagged(st *decState, acc unionSetter, in any) {
	dv, ok := dictOf(in)
	if !ok { // from_attributes=True: never model_type
		st.add("model_attributes_type", in)
		return
	}
	raw, ok := dv.get(d.disc.name)
	if !ok {
		st.add("union_tag_not_found", in, "discriminator", d.disc.repr)
		return
	}
	i, ok := d.disc.lookup(canon(raw)) // the Literal rules of decodeLiteral
	if !ok {
		st.add("union_tag_invalid", in, "discriminator", d.disc.repr,
			"tag", pyStr(raw), "expected_tags", d.disc.tagsRepr)
		return
	}
	tmp := reflect.New(d.members[i].t.GoType).Elem()
	n := len(st.errs)
	d.disc.pushTag(st, raw) // the input tag: str -> name, int -> index, otherwise pyRepr
	d.members[i].decode(st, tmp, in)
	st.pop()
	if len(st.errs) == n {
		acc.unionSet(i+1, tmp.Interface())
	}
}
```

| 項目 | 規則（実測は付録 A） |
|---|---|
| 入力が dict でない | `model_attributes_type`、loc はその位置（ラベルなし）。null も同じ（null 許容は外側の `*` / `Opt`） |
| tag が無い | `union_tag_not_found`、ctx `{"discriminator": "'pet_type'"}`、input は dict 全体 |
| tag が一致しない | `union_tag_invalid`、ctx `{"discriminator": "'pet_type'", "tag": <Python の str(tag)>, "expected_tags": "'cat', 'dog'"}` |
| `discriminator` の表記 | 外部名の Python repr（`'pet_type'`） |
| `tag` の表記 | Python の `str()`: str はそのまま、`1`、`1.5`、`True`、`None`、`[1, 2]`、`{'a': 1}`（既存の `pyStr`） |
| `expected_tags` の表記 | 各 tag 値の repr を `", "` でつなぐ（`'cat', 'dog'`、`1, 2, 3`）。`" or "` は使わない（Literal の `expected` と違う） |
| 一致の規則 | Literal と同じ（`LiteralLookup::validate`）: str の tag は str の完全一致だけ（`"1"` は `Literal[1]` に一致しない）、int の tag は int に加え Python の等価（`1.0`、`True`）でも一致する |
| メンバーのエラーの loc | **入力の** tag 値を挿入する（`["body", "cat", "meows"]`、int の tag は `[1, "a"]`、`1.0` で一致したら `["1.0", "a"]`） |

### 5.5 エラーのラベル（pydantic の `get_name()` 相当）

ラベルはデコーダの構築時に `Type` から一度だけ計算し、`decoder.labels []string` に持つ（デコード時の割り当てなし）。

| ノード | ラベル | pydantic の対応（実測） |
|---|---|---|
| `bool` | `bool` | `bool` |
| `int*` / `uint*` | `int` | `int` |
| `float32` / `float64` | `float` | `float` |
| `string`（名前付きを含む） | `str` | `str` |
| `[]byte` | `bytes` | `bytes` |
| `time.Time` | `datetime` | `datetime` |
| `time.Duration` | `timedelta` | `timedelta` |
| `schema.UUID` | `uuid` | `uuid` |
| `url.URL` | `function-wrap[wrap_val()]` | `AnyUrl` |
| `netip.Addr` / `netip.Prefix` | `function-plain[_validate()]` | `IPvAnyAddress` / `IPvAnyNetwork` |
| Enum（string / int / float 基底） | `str-enum[Name]` / `int-enum[Name]` / `float-enum[Name]` | `class E(str, Enum)` など |
| `encoding.TextUnmarshaler` の型、json.Unmarshaler の型 | Go の型名（`Color`） | 対応物なし（§9） |
| `*T` / `Opt[T]`（入れ子の位置） | `nullable[<T>]` | `list[nullable[int]]` |
| `[]T` | `list[<T>]` | `list[int]`、`list[Item]` |
| `[N]T` | `tuple[<T>, <T>, ...]`（N 個を `", "` でつなぐ） | `tuple[int, str]` |
| `map[K]V` | `dict[<K>,<V>]`（**空白なし**） | `dict[str,int]` |
| `any` | `any` | `any` |
| struct（`Validate` なし） | モデルの表示名（P1-14 の規則。暫定は `TypeName.String()`、無名 struct は `struct`） | クラス名 |
| struct（`Validate` あり） | `function-after[Validate(), <表示名>]` | `function-after[chk(), MV]`（Python の関数名が入る） |
| 名前付きスカラー + `Validate` | `function-after[Validate(), <基底のラベル>]` | `function-after[<lambda>(), str]` |
| union（入れ子） | `union[<m1>,<m2>]` / 判別 union は `tagged-union[<c1>,<c2>,...]`（choice ごと） | `union.rs` の `name` |

- `constrained-str` / `constrained-int` などのラベルは出ない。メンバーは型引数なので制約タグを持てず、メンバーの内側の制約はモデルのフィールド（ラベルはモデル名で止まる）にしか現れないためである。
- 固定幅の整数（`int8` など）は D-027 D1 で範囲を制約として扱うが、ラベルは `int` にする（`constrained-int` にすると最頻の `int` / `int64` まで巻き込む。§9）。
- 再帰する非 struct 型（`type L []L`）は深さを制限し、上限で Go の型名を使う。

### 5.6 構築（`decoders` Builder の fill）

- `KindUnion`: 各メンバーの decoder を `s.Build(m)` し、`members []*decoder`、`labels []string`、`mode`、判別子なら `disc *discPlan`（`map[string]int` / `map[int64]int` の検索表、`repr`、`tagsRepr`）を持つ。
- `compositeKind` に `KindUnion` を入れる（`default` タグは JSON）。`checkDefaults` と `markRecursive` はメンバーも辿る。
- `decodeKind` の switch に `KindUnion` を足し、mode で `decodeSmart` / `decodeLeftToRight` / `decodeTagged` に分ける。dst への書き込みは `unionAccess(dst)`（`optAccess` と同じ方式。dst はアドレス可能）。

### 5.7 文字列の入力（パラメータ）

- `(*Type).SetFromString` / `SetFromStrings` は、`KindUnion`（`*` / `Opt` の内側を含む）ではデコーダに委ねる。入力は str（スカラーの形）か str の `[]any`（シーケンスの形。FastAPI は `Union[list[int], int]` に値のリストを渡す）。
- str の入力に対する各メンバーの exactness は §5.1 の表の str の行で決まる。したがって `Union2[int, string]` に `"1"` は `"1"`（str が exact）、`Union2[int, float64]` に `"1"` は `1`（両方 lax で先の int）。FastAPI の実測と一致する（付録 A.4）。
- `decodeScalar` の str の分岐（`setString` の呼び出し）で、`KindString` 以外は `floor(exLax)` を呼ぶ（`KindIP` / `KindPrefix` / `KindText` を除く）。

### 5.8 性能

- **割り当て**: smart は候補ごとに `reflect.New` を 1 回、成功した候補の `Interface()` で 1 回（struct のボックス化）。判別 union は 1 候補だけ。失敗した候補はエラーの追加だけで、dst には書かない（ロールバック不要）。
- **最適化（任意。P1-19 で計測してから）**: 入力の最上位の種類で明らかに失敗する候補（struct のメンバーに dict 以外、slice のメンバーに list 以外）は、temp を確保せずに型エラーを 1 件だけ記録する。pydantic のエラーと同じになることをテストで保証する。
- **最悪計算量**: 入れ子の union は候補数の積になる（pydantic と同じ）。エラー件数も候補数倍になるので、R-13（検証エラー件数の上限）の対策が union にも効くようにする。
- ベンチマーク: 2 / 4 メンバーの struct の smart、判別 union、`Union2[int, string]` のスカラーを `decode_bench_test.go` に足す。

---

## 6. エンコーダ（P1-08 への変更）

- `opUnion` を追加する。`opFor` は `t.Hooks.JSONMarshal` より前に `KindUnion` を見る。`fillEncoder` は各メンバーの encoder を `s.Build` する。
- `append`: `unionGet()` で `(i, v)` を読み、`i == 0` なら `*SerializationError{Err: errEmptyUnion}`（loc 付き）。それ以外は `members[i-1].append(st, dst, addressable(reflect.ValueOf(v)), inc, exc)`。**メンバーは保持値の動的型で決まる**ので、pydantic の union serializer のような候補の試行は要らない。
- **`serialize_as_any` 相当は不要**: Go には部分型がなく、保持値の型はメンバーの型そのものである。`any` のフィールドが union を保持している場合は、既存の動的 encoder が union の encoder を使う。
- `isNull` は union に対して false（空の union は null ではなくエラー）。`*UnionN` の nil は `opPtr` が null にする。
- include / exclude と `exclude_unset` / `exclude_none` はメンバーにそのまま渡す（union は 1 段を消費しない）。
- `exclude_defaults`: union のフィールドの default は、そのフィールドの union のデコーダで変換して比較する（`setFromText` の `json.Unmarshal` → `UnmarshalJSON` でも動くが、使用箇所の判別子が効かないため）。
- `AppendJSON` / `AppendJSONable` の 3 経路はどれも同じ（union は形を変えない）。
- **レスポンスの検証**（api.md §6「制約タグがあれば戻り値を検証する」）: 型付きの `Out` が union のときは、保持しているメンバーをそのメンバーの型の規則で検証する（候補の選び直しはしない。pydantic も、返したインスタンスの型のメンバーが exact で選ばれる）。空の union は `ResponseValidationError`（FastAPI で非 Optional の union に None を返したのと同じ 500）。

---

## 7. JSON Schema / OpenAPI（P1-07、P1-14、P4）

pydantic の出力（付録 A.3）に合わせる。

| ノード | validation / serialization の JSON Schema |
|---|---|
| smart / left_to_right の union | `get_union_of_schemas(メンバーのスキーマ)`: キーが `anyOf` だけのメンバーは中身を展開し、等しいスキーマを除き（先勝ち）、1 個なら そのスキーマ、2 個以上なら `{"anyOf": [...]}` |
| 判別 union | `{"oneOf": <重複除去したメンバーのスキーマ>, "discriminator": {"propertyName": name, "mapping": {"<tag>": "<$ref>"}}}`。mapping のキーは tag の文字列（int は `"1"`）、値はメンバーの `$ref`（ref が無ければスキーマそのもの）。choice の順 |
| `*Union` / `Opt[Union]` | `get_union_of_schemas([内側, {"type":"null"}])`。smart なら `{"anyOf": [A, B, {"type":"null"}]}`（平坦化される）、判別なら `{"anyOf": [{"oneOf": ..., "discriminator": ...}, {"type":"null"}]}` |
| メンバーの判別フィールド | Literal なので `{"const": "cat", "type": "string"}`（P1-07 の Literal 規則） |

- union は `$defs` に入らない（名前がない）。フィールドの位置では `title` が付く（`$ref` を持たないので `field_title_should_be_set` が真）。`description` / `default` / `examples` は兄弟キー。
- `default` はメンバーの値として直列化する（`b: Union[int, str] = 1` → `"default": 1`）。
- **P1-14 への入力**: generic struct の型引数に union が入ると、pydantic は `Page[Union[int, str]]` → 定義名 `Page_Union_int__str__`、title `Page[Union[int, str]]` を作る。Go の `Page[schema.Union2[int,string]]` の表示（`display_as_type` 相当）は `Union[int, str]` にする（`*T` は `Optional[...]` → `Union[T, NoneType]` の規則も同時に決める）。
- **FastAPI の後処理（P4）**: キー順は FastAPI の `Schema` モデルの定義順（`anyOf`、`oneOf` は前、`discriminator` は後ろ）。レスポンスの union には `title: "Response Read Item Items  Item Id  Get"` が付く（`tests/test_tutorial/test_extra_models/test_tutorial003.py`）。body の判別 union は `{"oneOf": [...], "title": "Pet", "discriminator": {...}}`（実測 A.4）。
- `HTTPValidationError` の `loc.items` の `anyOf: [string, integer]` は FastAPI 自身のモデルで、`openapi` パッケージが固定で出す（union の機構は使わない）。

---

## 8. `fastapi` パッケージへの影響

### 8.1 パラメータの形（`params_shape.go`）

FastAPI の `field_annotation_is_scalar` / `field_annotation_is_scalar_sequence`（`_compat/shared.py`）に合わせ、`shapeOf` に `KindUnion` を足す。

| メンバーの形 | union の形 | 例 |
|---|---|---|
| すべて scalar | scalar | `Union2[int, string]` |
| scalar とシーケンス（1 つ以上）だけ | seq | `Union2[[]int, int]`（値のリストを渡す。実測 A.4 の `list[int]` / `int` のラベル付きエラー） |
| complex を含む | complex | `Union2[Item, []Item]`（query などでは `Build()` エラー、body / form では可） |

### 8.2 form の union モデル（FastAPI 0.168。P2-17）

- ``Contact *schema.Union2[Person, Company] `form:"" discriminator:"kind"` `` を FastAPI の `_get_form_union_models` / `_add_form_union_validators` / `_extract_form_model` と同じ意味論で扱う: 各メンバーが form の値を自分のフィールド規則（リストかスカラーか）で読み直す、null 許容で「どのメンバーのフィールドも送られていない」なら nil、smart のときのエラーラベルはモデル名（FastAPI は `Tag(model.__name__)` を付ける）。
- OpenAPI は FastAPI の `_apply_form_body_schema` に合わせる（P2-17 で精読する）。期待値は `tests/test_tutorial/test_request_form_models/test_tutorial006.py` / `test_tutorial007.py`。

### 8.3 レスポンス

- 型付きの `Out` が union: §6 のとおり直列化と OpenAPI（`anyOf` / `oneOf` + mapping）。
- `Out any` + `ResponseModel[U]()`（FastAPI の `response_model=PlaneItem | CarItem` で dict を返すチュートリアル）: 戻り値の動的型が U のメンバー型（またはそのポインタ）ならそれを保持する union とみなす。それ以外の値は jsonable に変換してから U のデコーダ（smart / 判別）で検証する（FastAPI の `serialize_response` の validate と同じ）。P2-08 / P4 の範囲。

### 8.4 その他

- `body:""` の単独 union は埋め込まない（`_should_embed_body_fields` の規則は struct と同じ）。422 の loc は `["body", "A", "x"]`、判別なら `["body", "cat", "meows"]`（実測 A.4）。
- WebSocket の `IterJSON[T]` などで T が union のときも schema のデコーダを使えばよい（api.md §9.1 の「P1-04 の schema デコードへの接続は後続タスク」と同じ扱い）。

---

## 9. 意図的な非互換・未対応（`docs/compat.md` に記録する候補）

| # | 内容 | 理由 |
|---|---|---|
| 1 | callable の判別子（`Discriminator(func)`）と `Tag` による独自ラベルは未対応 | Go に相当物がない。必要なら利用者が json.Unmarshaler を実装する |
| 2 | union 単位の `custom_error_type` / `custom_error_message` は未対応 | 使用例がまれ |
| 3 | 制約付きのメンバー（`Union[Annotated[str, Field(max_length=2)], int]`）は書けない。`constrained-*` のラベルは出ない | 型引数にタグを付けられない。名前付き型 + `Validate()` か struct で表す |
| 4 | 入れ子の union、null 許容・`any` のメンバー、重複メンバーは `Build()` エラー | pydantic は型システムが平坦化する。Go では値の保持位置が曖昧になる |
| 5 | 判別子は外部名（json 名）1 つだけで探す（pydantic の「フィールド名と alias の両方」`'a' \| 'b'` はない） | Go のフィールドの外部名は 1 つ |
| 6 | 判別子の tag は string / 整数の Literal だけ（bool / None / Enum の tag は未対応） | 使用例がまれ。loc の型（`LocItem`）の再現が煩雑 |
| 7 | `encoding.TextUnmarshaler` / json.Unmarshaler の型は exact、ラベルは Go の型名 | pydantic に対応物がない。`PlainValidator` に相当するとみなした（plain validator は exactness を下げない） |
| 8 | 固定幅の整数のラベルは `int`（D-027 D1 の範囲制約があっても `constrained-int` にしない） | 最頻の `int` / `int64` を `int` に保つ |
| 9 | 候補は 8 個まで | Go に可変長の型引数がない（将来は案 D の宣言方法で拡張する） |
| 10 | メンバー側の印 `discriminator:""` は Go の拡張 | リスト・レスポンス・`TypeAdapter` で判別 union を書くため（§3.3） |
| 11 | `UnionN.UnmarshalJSON`（encoding/json の経路）は使用箇所のタグを見ない | タグは型に付いていない。メンバー側の印は効く |
| 12 | `Validate` を持つモデルのラベルは `function-after[Validate(), Name]` | pydantic は Python の関数名が入る。compat のテストでは Python 側の validator 名を `Validate` にすれば一致する |

---

## 10. `docs/design/api.md` への反映差分（P1-17 の DoD で反映する）

| 節 | 追加・変更 |
|---|---|
| §2.1 `fastapi` | 「その他」の行に `Union2`〜`Union8`（= `schema.UnionN`）を足す |
| §2.2 `schema` | `Union2`〜`Union8`（`Value` / `GetN` / `SetN` / `IsZero` / JSON）、`KindUnion`、`Type.Members` / `Discriminator` / `UnionMode`、`Discriminator` / `DiscriminatorChoice` / `UnionMode` 型 |
| §4.2 制約・メタデータのタグ | `discriminator`（値あり / 値なし / `-`）と `union_mode` の行。union のフィールドに制約タグを付けられないこと |
| §4.2 必須かどうかの表 | `UnionN` は値型として既存の行（`T`）に従う、`*UnionN` / `Opt[UnionN]` は null 許容、を注記 |
| §6 レスポンス | `Out` が union の行（`anyOf` / `oneOf` + mapping、空の union は `ResponseValidationError`） |
| §11 変更点 | C-15: ユニオンを `UnionN` で表す（本書 §2） |

本タスクでは api.md §2.2 と §4.2 に本書への暫定リンクを 1 行ずつ足しただけである。

---

## 11. 実装タスクの分割案（PLAN.md への追加候補）

| ID 案 | agent | 内容 | deps |
|---|---|---|---|
| P1-17 | impl | `schema`: `Union2`〜`Union8`（生成スクリプト）、`KindUnion`、`Type.Members` / `Discriminator` / `UnionMode`、§4.3 の検査、reflectx（`IsUnion`、`discriminator` / `union_mode` タグ）、`fastapi` のエイリアス。api.md §2 / §4 の更新 | P1-16 |
| P1-18 | test | 実物の pydantic の golden `schema/testdata/union_golden.json.gz`（`gen_union_golden.py`。smart の exactness 表（§5.1 の全行）、フィールド数、ラベル表（§5.5）、left_to_right、判別 union の全エラー、null 許容、リスト内の判別 union、文字列入力）と、失敗するテスト | P1-17 |
| P1-19 | impl | デコーダ: exactness とフィールド数の追跡、`decodeSmart` / `decodeLeftToRight` / `decodeTagged`、ラベル、`SetFromString` の経路、ベンチマーク。P1-18 の golden を通す | P1-18、P1-05（`decode.go` の衝突を避ける） |
| P1-20 | impl | エンコーダ: `opUnion`、空の union のエラー、`exclude_defaults`、`UnionN.MarshalJSON` / `UnmarshalJSON`。P1-08 の golden 方式で union の直列化を検証 | P1-17、P1-08 |
| P1-21 | impl | JSON Schema: `anyOf` の平坦化と重複除去、判別 union の `oneOf` + `discriminator`、null 許容、P1-14 の命名への入力（`Page_Union_int__str__`） | P1-07、P1-17 |
| P2-17 | impl | `fastapi`: パラメータの形（§8.1）、union のパラメータ（query / path / header / cookie / form の値）、form の union モデル（§8.2）、`union_mode`。examples: `extra-models`（tutorial003）、`request-form-models`（tutorial006 / 007） | P1-19、P2-07 |

あわせて、既存タスクの内容に次を追記する: P1-14（union の表示名）、P2-08 / P4（`Out any` + `ResponseModel[Union]` の検証、§8.3）、P10-01（GraphQL の union 名と `UnionN` の写像）、P11-01（gRPC の oneof と `UnionN` の写像。フィールド番号の与え方）。

---

## 12. 決定事項

### 12.1 ユーザー確認が必要な公開 API の判断

| ID | 論点 | 推奨 | 主な代替案 |
|---|---|---|---|
| U-1 | 表現と候補数 | 案 A（`schema.Union2`〜`Union8`、`fastapi` はエイリアス）。上限 8 は、イベント・コマンド型の判別 union が 5〜8 種類になることが多く、コストは生成コードだけだから | 上限 6（レビュアー案。型とメソッドが減る）／案 D（名前付き型 + `UnionMembers()`。上限なし・名前あり・書き込みは実行時検査） |
| U-2 | アクセサ | `Value() any` + `GetN() (T, bool)` + `SetN(v T)` + `IsZero()` + `MarshalJSON` / `UnmarshalJSON`。保持値は非公開 | 公開ポインタフィールド `V1 *A; V2 *B`（複合リテラルで作れて割り当てが少ないが、「ちょうど 1 つ」の不変条件を型で守れず、型スイッチができない）／値を返す構築メソッド `ItemOut{}.With2(car)` |
| U-3 | 判別子の宣言 | 使用箇所のタグ `discriminator:"name"`（pydantic と同じ置き場所）と、メンバー側の印 `discriminator:""`（型レベルの既定）の両方。逃げ道 `discriminator:"-"` | 使用箇所のタグだけ（リストは P1-15 の `items_discriminator`、レスポンスと `TypeAdapter` の判別 union は書けない。OpenAPI が `anyOf` になる）／メンバー側の印だけ（他パッケージの型を判別できない） |

### 12.2 決定ログへの追記案（オーケストレータの判断で記録できるもの）

| 案 | 決定 | 理由 |
|---|---|---|
| D-051 | ユニオンは `KindUnion` ノード（`Members`、`Discriminator`、`UnionMode`）で表し、宣言方法（`UnionN`、将来の名前付き宣言）に依存させない。null 許容は外側の `*` / `Opt` で表し、メンバーに null・`any`・union を許さない | pydantic の `nullable(union)` の正規化と同じ構造。値の保持位置を一意にする |
| D-052 | smart モードは pydantic-core 2.50.5 の 1 パス方式（exact かつフィールド数なしで即決、それ以外は (フィールド数, exactness) の最良、同点は先勝ち）を移植する。exactness は §5.1 の表に従い、`decState` で追跡する | 現行の pydantic と同じ選択結果にするため（調査ノートの 2 段方式は旧版） |
| D-053 | union のエラーラベルは §5.5 の表（pydantic の `get_name()` 相当）。Go 固有の型（TextUnmarshaler / json.Unmarshaler）は Go の型名、固定幅整数は `int` | loc は 422 の互換対象（§10 の 2 番目の優先度） |
| D-054 | `TextUnmarshaler` / json.Unmarshaler の型の exactness は exact（pydantic の PlainValidator 相当） | 対応物がないので最も近いものに合わせる。`docs/compat.md` に記録する |
| D-055 | union のフィールドに制約タグは付けられない（`Build()` エラー）。`default` は JSON | 制約はメンバーの型で表す。pydantic の型別の可否表に union は無い |

---

## 付録 A. 実測（pydantic 2.14.4 / pydantic-core 2.50.5 / FastAPI 0.168.4、Python 3.13）

すべて `TypeAdapter(T).validate_python(v, from_attributes=True)`（FastAPI と同じ呼び方）と `errors(include_url=False)` の結果。

### A.1 smart モードの選択

| 型 | 入力 | 結果 |
|---|---|---|
| `Union[int, str]` | `"1"` / `1` / `1.0` / `True` | `'1'` / `1` / `1` / `1` |
| `Union[int, float]` | `"1"` / `1.5` | `1` / `1.5` |
| `Union[float, int]` | `1` / `"1"` | `1` / `1.0` |
| `Union[str, int]` | `1` / `"1"` | `1` / `'1'` |
| `Union[bool, int]` / `Union[int, bool]` | `1` / `True` | `1` / `True` |
| `Union[bool, int]` / `Union[int, bool]` | `"1"` | `True` / `1`（両方 lax で先勝ち） |
| `Union[datetime, str]`、`Union[UUID, str]`、`Union[E(str-enum), str]`、`Union[bytes, str]`、`Union[float, str]`、`Union[bool, str]` | 文字列 | すべて str |
| `Union[IPvAnyAddress, str]` / `Union[str, IPvAnyAddress]` | `"1.2.3.4"` | IP / str（IP は exact） |
| `Union[IE(int-enum), int]` / `Union[int, IE]` | `1` | どちらも int |
| `Union[tuple[int, ...], list[int]]` | `[1]` | list |
| `Union[A, dict[str, int]]` / `Union[dict[str, int], A]` | `{"x": 1}` | どちらも dict（exact） |
| `Union[A, dict[str, Any]]` | `{"x": 1}` | A（dict は Any の値で strict に下がり、同点で先勝ち） |
| `Union[list[int], list[str]]` | `["1"]` | `['1']` |
| `Union[A{x:int}, B{x:str}]` | `{"x": "1"}` / `{"x": 1}` | B / A |
| `Union[B, A]` | `{"x": 1}` | A |
| `Union[D{inner: dict[str,int], z=0}, C{inner: Inner{a=0, b=0}}]` | `{"inner": {"a": 1, "b": 2}}` | C（フィールド数 3 対 1） |
| `Union[timedelta, float]` / `Union[float, timedelta]` | `1.5` | どちらも float |

### A.2 エラー

```
Union[int, str] に None:
  [{"type":"int_type","loc":["int"],...,"input":null},{"type":"string_type","loc":["str"],...}]
Union[Item, list[Item]] に {"name":"a"}:
  [{"type":"missing","loc":["Item","price"],...,"input":{"name":"a"}},
   {"type":"list_type","loc":["list[Item]"],...}]
Union[A, list[A]] に [{"x":"q"}, 2]:
  [{"type":"model_attributes_type","loc":["A"],...},
   {"type":"int_parsing","loc":["list[A]",0,"x"],...},
   {"type":"model_attributes_type","loc":["list[A]",1],...}]
Optional[Union[int, list[int]]] に "x":  ラベルは int と list[int] だけ（none は出ない）
判別 Annotated[Union[Cat, Dog], Field(discriminator="pet_type")]:
  {"pet_type":"cat","meows":"x"} → loc ["cat","meows"]
  {"pet_type":"bird"}            → union_tag_invalid, loc [], ctx {"discriminator":"'pet_type'","tag":"bird","expected_tags":"'cat', 'dog'"}
  {"meows":1}                    → union_tag_not_found, loc [], ctx {"discriminator":"'pet_type'"}
  "x" / null                     → model_attributes_type, loc []
  {"pet_type":1} / null / [1, 2] / {"a": 1} / 1.5 / true → tag "1" / "None" / "[1, 2]" / "{'a': 1}" / "1.5" / "True"
  list[...] に [{"pet_type":"dog","barks":1},{"pet_type":"cat"}] → loc [1,"cat","meows"]
int の tag（V1: Literal[1]、V2: Literal[2, 3]、discriminator="version"）:
  {"version":1,"a":"x"} → loc [1,"a"];  {"version":3,...} → loc [3,"b"];  {"version":1.0,...} → loc ["1.0","a"]
  {"version":"1"} → union_tag_invalid, tag "1", expected_tags "1, 2, 3"
left_to_right: Union[int, str] に "1" → 1;  Union[int, list[int]] に "x" → ラベル int / list[int] のエラー 2 件
```

ラベルの実測（`Union[T, Literal["ZZZ"]]` に `object()` を与えた最初のエラーの loc）: `int`、`float`、`str`、`bool`、`bytes`、`datetime`、`timedelta`、`uuid`、`function-wrap[wrap_val()]`（AnyUrl）、`function-plain[_validate()]`（IPvAnyAddress / IPvAnyNetwork）、`str-enum[E]`、`literal['a','b']`、`literal[1]`、`tuple[int, ...]`、`tuple[int, str]`、`list[int]`、`list[nullable[int]]`、`dict[str,int]`、`dict[int,list[str]]`、`set[int]`、`M`、`function-after[chk(), MV]`（model_validator(mode="after") 付き）、`Ex`（extra=forbid）、`constrained-str`（max_length / pattern）、`constrained-int`、`constrained-float`、`constrained-bytes`、`list[int]`（max_length 付きでも同じ）、`dict[str,int]`（同）、`datetime` / `timedelta`（gt 付きでも同じ）、`function-after[<lambda>(), str]`、`int`（`Optional[int]` は平坦化される）、`list[M]`、`dict[str,M]`。

### A.3 JSON Schema（`model_json_schema(ref_template="#/components/schemas/{model}")`、抜粋）

```
a: Union[int, str]                    → {"anyOf":[{"type":"integer"},{"type":"string"}],"title":"A"}
b: Union[int, str] = 1                → 上 + "default":1
c: Optional[Union[int, str]] = None   → {"anyOf":[integer,string,{"type":"null"}],"default":null,"title":"C"}
d: Union[Item, list[Item]]            → {"anyOf":[{"$ref":".../Item"},{"items":{"$ref":".../Item"},"type":"array"}],"title":"D"}
e: 判別 Union[Cat, Dog]                → {"discriminator":{"mapping":{"cat":".../Cat","dog":".../Dog"},"propertyName":"pet_type"},
                                          "oneOf":[{"$ref":".../Cat"},{"$ref":".../Dog"}],"title":"E"}
f: Optional[判別] = None               → {"anyOf":[{"discriminator":...,"oneOf":[...]},{"type":"null"}],"default":null,"title":"F"}
g: list[判別]                          → {"items":{"discriminator":...,"oneOf":[...]},"title":"G","type":"array"}
h: Union[Cat, Dog]（判別なし）          → {"anyOf":[{"$ref":".../Cat"},{"$ref":".../Dog"}],"title":"H"}
j: Union[int, Optional[str]]          → {"anyOf":[integer,string,null],"title":"J"}
k: Page[Union[int, str]]              → {"$ref":".../Page_Union_int__str__"}（title "Page[Union[int, str]]"）
l: Union[Item, None, Cat]             → {"anyOf":[{"$ref":".../Item"},{"$ref":".../Cat"},{"type":"null"}],"title":"L"}
```

（pydantic 単体の出力なのでキーはアルファベット順。FastAPI はこれを `Schema` モデルの定義順に並べ替える。）

### A.4 FastAPI 0.168.4

```
POST /u  item: Union[A, B]  に {"z":1}
  422 [{"type":"missing","loc":["body","A","x"],...},{"type":"missing","loc":["body","B","y"],...}]
POST /d  pet: Annotated[Union[Cat, Dog], Body(discriminator="pet_type")]
  {"pet_type":"cat"} → 422 loc ["body","cat","meows"];  {"pet_type":"x"} → union_tag_invalid loc ["body"];  [] → model_attributes_type loc ["body"]
GET /q   v: Union[int, str] = Query()  ?v=1 → {"v":"1","t":"str"}
GET /ql  v: Union[list[int], int] = Query()  ?v=1&v=2 → [1,2];  ?v=x →
  [{"type":"int_parsing","loc":["query","v","list[int]",0],...,"input":"x"},{"type":"int_type","loc":["query","v","int"],...,"input":["x"]}]
OpenAPI:
  /d requestBody.schema = {"oneOf":[{"$ref":".../Cat"},{"$ref":".../Dog"}],"title":"Pet",
                           "discriminator":{"propertyName":"pet_type","mapping":{"cat":".../Cat","dog":".../Dog"}}}
  /u requestBody.schema = {"anyOf":[{"$ref":".../A"},{"$ref":".../B"}],"title":"Item"}
  /q parameter schema   = {"anyOf":[{"type":"integer"},{"type":"string"}],"title":"V"}
```

### A.5 API スパイク

リポジトリ外の一時ディレクトリ（コードはリポジトリに入れていない）で、§3.1 の `Union2` / `Union3`、封印インタフェースによる検出（`reflect.Type.Implements` とゼロ値の `unionMembers()`）、reflect 経由の読み書き、`fastapi` のジェネリック型エイリアス（go 1.25）、`discriminator:""` タグの構文（`go vet` の structtag）、定義型 `type X schema.Union2[...]` がメソッドを失い union として検出されないこと、コピーで保持値が共有されないことを `go vet` と `go test` で確認した。

---

## 付録 B. P1-17 の実装で確定した点

実装（`schema/union*.go`、`internal/reflectx`）で本書の記述に足した、または具体化した点。

- **ファイル**: 型は `schema/union_gen.go`（`schema/gen_union.go` が生成。`go generate ./schema`）、封印インタフェースと encoding/json のフック・検出は `schema/union.go`、`Compile` の検査は `schema/union_compile.go`。
- **検出**: `reflectx.DefaultIsUnion`（パッケージが `schema`、名前が `Union2[`〜`Union8[`）に、封印インタフェースの実装を重ねて判定する。`UnionN` を**埋め込んだ** struct はメソッドが昇格するが名前が違うので union ではなく、モデルの平坦化でも union の埋め込みは展開せず 1 つのメンバーとして残す（`Options.IsUnion` フック）。定義型 `type X schema.Union2[...]` は、非公開フィールド `v any` と `i uint8`（`schema` で宣言）だけの struct として検出し、`type X = ...` を促す `Compile` エラーにする。
- **`Type.Name`**: union のノードは名前を持たない（ゼロ値）。`UnionN` は生成された型で、`$defs` に入らないため。P1-14 が使う `Page[Union[int, str]]` の型引数の表示は、親の `TypeName.Args`（reflect の文字列から解析）から取る。
- **判別子の決まり方の実装**: 正準ノード（型ごとに 1 つ）は、メンバー側の印があるとき `Discriminator` を持つ。使用箇所のタグは、`Base` を正準ノードにした派生ノードに `Discriminator` / `UnionMode` を載せる。どちらの検査も、メンバーの `enum` タグの適用が終わった後（`compiler.late`）に行う。`*UnionN` / `Opt[UnionN]` はラッパーを派生コピーして中の union にタグを適用する。
- **使用箇所の `union_mode` と印の関係**: メンバー側の印で判別 union になる型に `union_mode` だけを付けると `Build()` エラーにする（`discriminator:"-"` を併記すれば、その mode で照合する）。`discriminator:"name"` と `union_mode`（`discriminator:"-"` 以外）の併用もエラー。
- **印の検査（struct のコンパイル時）**: 1 つの struct に印は 1 つ、`enum` タグが必須、フィールドの型は string / 整数（uint64 の tag は int64 に収まる範囲）、印と `union_mode` は併用不可。union のフィールドに `discriminator:""` を付けた場合は「string / 整数のフィールドでない」エラーになる。`CompileField`（パラメータ）での印はエラー。
- **候補数の検査**: `UnionN` の型引数は最大 8 個なので 9 個以上は型の上では作れない。検査（`checkUnionMembers`）は個数も見るので、将来の宣言方法（案 D）でも同じ関数を使える。
- **`UnmarshalJSON`**: JSON を `ParseJSON` で値の木にし、正準ノードのデコーダ（smart / メンバー側の印）で検証する。`null` は何もしない（`json.Unmarshaler` の慣習）。デコーダ（P1-19）が入るまでは、union を含む型の `(*Type).Decoder()` は `errUnionDecode`（「P1-19 で実装」）を返し、`UnmarshalJSON` も同じエラーになる（黙って誤った候補を選ばない）。`MarshalJSON` は保持値を `internal/jsonx` で直列化する（空は `null`）。シリアライザ（P1-20）が入るまでは、`encoding/json` と同じ経路を通る。
- **`compiler.valid` の修正（既存の不具合）**: 要素の型が未対応で壊れたノードを `c.local` に残していたため、同じ型を 2 回参照すると要素が nil のノードを掴んでいた。壊れたノードを捨てるようにした（union の fuzz で見つかった）。
- **メンバー側の印の検査は使用箇所で行う（レビュー指摘の修正）**: 正準ノードは印が整合していれば `Discriminator` を持つが、不整合は正準ノードのエラーにしない。使用箇所（struct のフィールド、`Compile` のルート、`CompileField`）が、判別子タグ（名前か `-`）なしで union を使うとき（`*` / `Opt` を透過し、スライス・配列・map の要素の union も含む）だけ、`checkUnionUses` が印の不整合を報告する。フィールドの `discriminator:"name"` / `"-"` は、直接のメンバーの印を無視する（`Union2[Cat, []Cat]` に `-`、`Union2[Cat, Dog]`（Dog に印なし）に `discriminator:"kind"` は通る）。不整合な印の union とそこへ至るポインタ・スライス・map のノードは**グローバルのキャッシュに入れない**ので、`Compile` を何度呼んでも（フィールドのタグで救われた後でも）ルートの使用ではエラーになる。型の初回コンパイル順序への依存もない（再帰型を含む）。
- **未実装の経路の明示エラー**: union を含む型は、デコーダ（`Decoder()`）が `errUnionDecode`（P1-19）、シリアライザ（`opFor`）が `errUnionEncode`（P1-20。`MarshalJSON` フック経由で別の規則の出力になるのを防ぐ。`UnionN.MarshalJSON` 自体は使える）、文字列の変換（`SetFromString`。`convertString`）が `value_error`（P1-19/P2-17）を返す。パラメータ解析（`internal/params` の `shapeOf`）は union を complex 形にして query / path / header / cookie / form を Build エラーにする（P2-17 でシェイプを実装する。body は影響しない）。
- **`UnionN` は比較できない**: 先頭に空白フィールド `_ [0]func()` を置き、`==` と map のキーをコンパイルエラーにする。スライスやマップを保持した union の `==` が実行時 panic になるのを避ける（ゼロサイズの先頭フィールドなのでサイズは増えない）。`isUnionShape` はこの 3 フィールドで定義型を検出する。暫定の決定（Q-11 の API 確認の一部）。
- **生成の順序**: ルートのファサード（`app.go`）は `schema.UnionN` の godoc を複製するので、`schema/union_gen.go`（`go generate ./schema`）を先に、ルート（`go generate .`、facadegen）を後に実行する。`go generate ./...` はルートを先に処理するので、`gen_union.go` を変えたときは 2 回実行する（2 回目は差分なし）。Makefile の `generate` は現状 `go generate ./...` のみ（順序の修正はオーケストレータ）。

---

## 付録 C. P1-19（デコーダ）・P1-20（エンコーダ）の実装で確定した点

- **ファイル**: デコーダ `schema/decode_union.go`（`unionDecoder`、smart / left_to_right / 判別）、ラベル `schema/union_label.go`、文字列入力 `schema/union_param.go`、エンコーダは `schema/encode.go` の `opUnion`。
- **exactness**: `decState.exact`（値が小さいほど正確: exact=0、strict=1、lax=2。ゼロ値が exact）と `fieldsSet` / `hasFields`（ゼロ値が「カウントなし」）。各変換器は `floor` を常に呼ぶ（`strIsExact` が §5.1 の str の行、`decodeKind` が tuple / set / any の行）。デフォルト値のデコードは状態を保存・復元する（デフォルトは一致の精度に関与しない）。
- **照合結果**: golden 132 スペック・1571 ケースが pydantic 2.14.4 と一致（値の選択、エラーの並びと loc のラベル、tag の loc、`union_tag_*`）。
- **JSON モード（validate_json）は実装しない**: FastAPI は `json.loads` の結果を Python モードで検証する（D-025）。JSON モードは 826 ケース中 96 で結果が異なる（`"…"` が UUID / datetime / timedelta として優先される、`tuple` / `list` の型エラーのメッセージが "valid array" になる等）ので、`P1-19:json-mode` のケースは pending のままにする。`UnionN.UnmarshalJSON`（encoding/json の経路）も Python モードで検証する。
- **文字列入力**: `(*Type).SetFromString` は union では先頭のエラーだけを返す（シグネチャが 1 件）。全メンバーのエラーが要る `SetFromStrings` は union を丸ごと検証する: メンバーにシーケンスがあれば `[]any` の str、なければ最後の str（FastAPI の `Union[list[int], int]` の実測 A.4 と一致）。`internal/params` は `shapeOf` を §8.1 の表で実装し、union の単一値パラメータは `SetFromStrings` で全エラーを報告する（P2-17 の form の union モデルは別）。
- **エンコーダ**: 保持値の位置でメンバーの encoder に振り分ける。空の union は `SerializationError`（`errEmptyUnion`、loc 付き）。`exclude_defaults` の default は、フィールドの union のデコーダ（判別子を含む）で変換して比較する（`encode_default.go` の `setFromText`）。
- **性能**: smart の割り当ては候補ごとに `reflect.New` 1 回に加えエラー生成（失敗した候補）。`Union2[int,string]` に str で 12 allocs / 約 390 ns、判別 union は 6 allocs / 約 290 ns、エンコードは 1〜2 allocs / 50〜160 ns。§5.8 の「明らかに失敗する候補の先読み」は未実装（必要になったら計測してから）。

---

## 付録 D. P1-21（JSON Schema・OpenAPI）の実装で確定した点

- **実装**: `schema/jsonschema_type.go` の `unionSchema`。smart / left_to_right は各メンバーのスキーマを `flattenedAnyOf`（`get_flattened_anyof`）に渡し、判別 union は `oneOf`（重複除去）と `discriminator{propertyName, mapping}` を作る。mapping のキーは tag の `str()`、値はメンバーの `$ref` 文字列（`$ref` が無ければスキーマそのもの）。
- **`Definitions` の ref 書き換え**: pydantic の `remap_json_schema` は `$ref` キーだけでなく**参照と一致する文字列すべて**を書き換える（mapping の値のため）。`remapRefs` も同じにした。定義名が衝突して修飾名に変わった場合も mapping が追随する（`TestUnionJSONSchemaMappingFollowsRenamedDefinitions`）。
- **ジェネリクスの名前**: `display_as_type` の最小実装として、`UnionN[...]` は `Union[...]`、`*UnionN[...]` は平坦化して `Union[..., NoneType]` と書く（`Page[Union[int, str]]` → 定義名 `Page_Union_int__str__`、`Page[Union[int, str, NoneType]]`）。それ以外の型引数の規則は P1-14 のまま。
- **golden**: `union_golden_jsonschema.json.gz` の 33 ケース（両モード）と `$defs` の 3 ケースが一致。OpenAPI は FastAPI の `get_openapi` の 10 ルートの文書を、同じアプリを Go で書いた `openapi/union_openapi_test.go` が**バイト単位で**比較する。
- **`format` タグと `Optional`**: pydantic 2.14.4 は `Optional[str] = Field(json_schema_extra={"format": ...})` の `format` を `anyOf` の**兄弟**に置く（実測）。`Optional[time]` が `anyOf[0]` の中に `format` を持つのは型が `time` だからで、`*string` + `format:"time"` は別のスキーマになる。したがって Go の出力は pydantic と同じで、`compat/cases/extra-data-types/001` の `known_openapi_diffs` に書かれていた「Go の生成器のバグ」は誤診だった（`*TimeOfDay` が `time | None` の対応物。`TestUnionJSONSchemaOptionalFormat`）。


---

## 付録 E. P2-17（パラメータ・body・form の union）の実装で確定した点

- **query / header / cookie の union 値**: P1-19 の `SetFromStrings`（§5.7）をそのまま使う。実測 A.4 の応答（`?v=1` が str、`Union[list[int], int]` のラベル付き 2 件のエラー、`Union[list[int], int]` に値 1 つは 1 要素の list）を `examples/union-types/main_test.go` が固定する。header は先頭の値、cookie はスカラーだけ（FastAPI と同じ）。
- **body / `list[A | B]` / 判別 union / レスポンス**: 実装は P1-19〜P1-21 と P2-08 で済んでおり、P2-17 では FastAPI の実測（A.2、A.4）との一致を `examples/union-types` で確認した。リストの要素の判別 union は、使用箇所に置き場所がないので、メンバー側の `discriminator:""` の印（§3.3）を使う。
- **form の union モデル（§8.2）**: `form:""`（名前なし）で型が「struct のメンバー 2 つ以上の union」（`*` で null 可）のフィールドは、`internal/params` が `paramModel.branches`（メンバーごとの param model）を持つ form model として解析する（`formUnionModels` / `formUnion`）。`Opt` は不可（ポインタを使う）、query / header / cookie では `Build()` エラーのまま（FastAPI も form だけ）。
  - 束縛は `bindModelUnion`。union には**フォームの全キー**（繰り返しはリスト）の object を渡し（判別子はここから読む。`union_tag_not_found` / `union_tag_invalid` の `input` もこれ）、選ばれた、または試されたメンバーには**そのメンバー自身の object**（メンバーのフィールドをそのメンバーの規則で読み、続けてそれ以外の全キーを extras として置く。FastAPI の `_normalize_form_model`）を渡す。このために `schema.(*Decoder).DecodeUnionMembers`（最上位の union だけが使う `memberInput`）を足した。エラーの `input` はメンバーの object になる（`{"kind": "person", "token": "secret"}`）。
  - null 可の union は、どのメンバーの名前もフォームに無い（extra が allow / forbid のメンバーがあればフォームが空でない）とき nil（`_is_form_model_supplied`）。必須ならこのとき `missing`（loc `["body"]`）。
  - smart（判別子なし）のラベルはモデルの型名（`["body", "Person", "name"]`）。
  - 複数の form model / 通常の form フィールドと同居するときは embed になる（`ShouldEmbedBody` は `Alias == ""` の model を数えず、`Model.typ`（union のノード）が違えば embed）。422 の loc は `["body", ...]` で `field` 名は付かない。
- **OpenAPI（`_apply_form_body_schema`）**: `params.Param.IsModelUnion()` と `ModelTypes()` を足し、`core/openapi_gen.go` の `planBody`（union は title を持つ）と `applyFormBodySchema`（`absent` は全メンバーの名前の和。どれかが extra を許せば `maxProperties: 0`）が使う。`request-form-models` 006 / 007 の OpenAPI は golden と一致する。
- **422 の `ctx` のキー順**: `schema` のエンコーダが `ErrorDetail.Ctx` を `ErrorCtxKeys`（pydantic の宣言順。`union_tag_invalid` は discriminator, tag, expected_tags）で書く（表にないキーは後ろにソートして置く）。
