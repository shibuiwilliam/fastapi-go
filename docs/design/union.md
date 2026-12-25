# Design of union types (P1-16)

This document decides how `int | str`, `Union[A, B]`, `Item | list[Item]`, `response_model=PlaneItem | CarItem`, and discriminated unions (`Field(discriminator=...)`) are represented in the type model of `schema`, and how they connect to the decoder (P1-04), the serializer (P1-08), JSON Schema (P1-07), and parameter handling in `fastapi`.

- Status: **decided** (Q-11 was decided by D-073 as the recommended option in §2, §3, and §12). The decoder (P1-19) and the encoder (P1-20) are implemented (Appendix C). JSON Schema (P1-21) is also implemented (Appendix D).
- Original sources: pydantic-core 2.50.5 `src/validators/union.rs` (`UnionValidator::validate_smart`, `TaggedUnionValidator`), `src/validators/literal.rs` (`LiteralLookup`), `src/validators/validation_state.rs` (`floor_exactness`, `add_fields_set`), `src/input/input_python.rs` (exactness of each type), pydantic 2.14.4 `pydantic/json_schema.py` (`union_schema`, `tagged_union_schema`, `get_flattened_anyof`), `pydantic/_internal/_discriminated_union.py`, FastAPI 0.168.4 `fastapi/dependencies/utils.py` (union models for form), `fastapi/_compat/shared.py` (determining the shape of parameters).
- The behavior described in this document was confirmed by running pydantic 2.14.4 and FastAPI 0.168.4 (Appendix A). The research notes `docs/reference/pydantic.md` §3.16 describe a two-step process, "all candidates in strict, then all candidates in lax". That is the **behavior of an older version. The current version takes one pass** (§5.2). The correction of the research notes is a followup of this document.

---

## 0. Conclusion (summary)

| Item | Decision (recommended) |
|---|---|
| Representation | **Generic value types `schema.Union2[A, B]` to `schema.Union8[...]`** (option A). The contents are the unexported `v any` and `i uint8`. Detected through a sealed unexported interface. `fastapi.Union2` to `fastapi.Union8` are type aliases |
| Accessors | `Value() any` (for type switches), `Get1() (A, bool)` to, `Set1(A)` to (pointer receivers), `IsZero()`, `MarshalJSON` / `UnmarshalJSON` |
| Nullable | Do not put null in a member. Express it as `*schema.Union2[A, B]` / `schema.Opt[schema.Union2[A, B]]` |
| Discriminator | The tag at the point of use, `discriminator:"pet_type"` (the same place as pydantic's `Field(discriminator=)`), and the mark on the member side, `discriminator:""` (a type-level default. It also works for lists, responses, and `TypeAdapter`) |
| Matching mode | smart (the default. One-pass exactness comparison, the same as pydantic-core), `union_mode:"left_to_right"`, discriminated union |
| Type model | `KindUnion` (added at the end of Kind), `Type.Members []*Type`, `Type.Discriminator *Discriminator`, `Type.UnionMode` |
| Errors | Insert a label equivalent to pydantic's `get_name()` into the loc of each candidate's errors (`int`, `str`, `list[Item]`, `dict[str,int]`, model names, `str-enum[Color]`, and so on. §5.5). For discriminated unions, `union_tag_invalid` / `union_tag_not_found`, and the tag value is inserted into the errors of members |
| JSON Schema | smart uses `anyOf` (flattened and de-duplicated), a discriminated union uses `oneOf` + `discriminator{propertyName, mapping}`, and nullable uses `anyOf: [..., {"type":"null"}]` |

---

## 1. Requirements

### 1.1 Scope used by FastAPI

| Use | FastAPI / pydantic | Source |
|---|---|---|
| Optional | `Item \| None` | Many (already covered by `*T` / `Opt[T]`) |
| Scalar union | `int \| str` (query, path, and body values) | `docs_src/python_types/tutorial008b.py` |
| Model union (response) | `response_model=PlaneItem \| CarItem` | `docs_src/extra_models/tutorial003.py` |
| Model and list union | `Union[Item, list[Item]]` | Typical for body |
| Discriminated union (body) | `Annotated[Union[Cat, Dog], Body(discriminator="pet_type")]` | release notes #14512 |
| Discriminated union (model field, list element) | `pet: Cat \| Dog = Field(discriminator=...)`, `list[Annotated[Cat \| Dog, Field(discriminator=...)]]` | The basic pydantic form |
| Union model for form (new in 0.168) | `Annotated[Person \| Company \| None, Form(discriminator="kind")]` | `docs_src/request_form_models/tutorial006.py` / `tutorial007.py` |
| Matching mode | `Query(union_mode="left_to_right")` and others (added to all parameter functions in 0.168) | `fastapi/param_functions.py` |

### 1.2 pydantic semantics (key points. Details in §5)

1. **smart mode** (the default): Validate every candidate once in lax mode. If a candidate that is **exact** and has no number of fields set succeeds, return it immediately. Otherwise, choose the best candidate in the order of the number of fields set (the total including nested models), then exactness. If they tie, choose the earlier candidate.
2. If **every candidate fails**, list the errors of each candidate in candidate order, and insert the candidate's label at the start of loc (immediately after the position of that union).
3. **Discriminated union**: Take the tag from the input dict, and use the Literal values to pick one candidate. If there is no tag, `union_tag_not_found`. If nothing matches, `union_tag_invalid`. The tag value is inserted into the loc of the chosen candidate's errors.
4. **Optional union**: `Union[A, None, B]` is normalized to `nullable(union[A, B])`, and None is not a candidate (no `none` label appears in errors either). The null in JSON Schema is placed last.

---

## 2. Choice of representation

### 2.1 Candidates

| Option | Declaration | Summary |
|---|---|---|
| **A (recommended)** | `Pet schema.Union2[Cat, Dog]` | Generic value type. The candidates are the type arguments |
| B | `type Pet interface{ isPet() }` + `schema.RegisterUnion[Pet](Cat{}, Dog{})` | Go interface and global registration |
| C | ``Pet any `union:"Cat,Dog"` `` | Lists type names in a tag (needs a registration that looks up a type from its name) |
| D | `type Pet struct{ schema.OneOf }` + `func (Pet) UnionMembers() []any { return []any{Cat{}, Dog{}} }` | A named type declares its own candidates (the same style as `Enum.EnumValues() []any`) |

A variant of option D, in which a field of a user-defined interface type declares the candidates, was also considered. But Go's reflect cannot list the implementing types of an interface, and methods cannot be called on a value (nil) of an interface type. The list of candidates has to be written somewhere, and the place to write it is one of: a tag (= C), a global registration (= B), or a method of a named concrete type (= D). An interface alone does not work.

### 2.2 Comparison

| Aspect | A: `Union2[A, B]` | B: interface + registration | C: tag listing | D: named type + `UnionMembers()` |
|---|---|---|---|---|
| Brevity of definition | **0 lines** (written directly in the field's type) | interface 1 + N methods + registration 1 | 0 lines (but registration is needed) | Type 1 + method 1 |
| Type safety on read | Type switch on `Value()`, and `Get1()` is statically typed | Type switch (natural, since it is an interface) | Type switch on `any` | Type switch on `Value()` |
| Type safety on write | **`Set1(v A)` is checked at compile time** | Only values that satisfy the interface (static) | None (at run time) | None (`Set(v any)` is checked at run time) |
| Global mutable state | None | **Yes** (against CLAUDE.md §12) | **Yes** | None |
| Number of candidates | Limited (up to Union8) | Unlimited | Unlimited | Unlimited |
| Name (for example, GraphQL union names) | None (derived mechanically from type arguments) | Interface name | None | Type name |
| Distinction from `any` | Clear (sealed type) | Clear | Only the presence of a tag | Clear |
| JSON Schema / OpenAPI | Same (`anyOf` / `oneOf`. A union does not go into `$defs`) | Same | Same | Same |
| Porting from FastAPI | `Union[A, B]` → `Union2[A, B]` maps directly | Far | Close | Far |

### 2.3 Recommendation and reasons

**Option A is adopted.**

- `Union[A, B]` can be written in place (0 lines of declaration). Porting FastAPI code is straightforward, and it is written with the same feel as `Item | None` → `*Item`.
- Only A can be type-checked at compile time, including writes (passing `PlaneItem` to `Set2(car)` is a compile error).
- There is no global state. `Compile` can get the candidates from `reflect.Type` alone.

Trade-offs:

- **The number of candidates is limited.** Go has no variable-length type arguments. `Union2` to `Union8` are provided (U-1). A discriminated union over the limit (for example, 10 or more event types) can later be added compatibly, using option D as "another way to declare the same `KindUnion`". (The `KindUnion` node is designed so that it does not depend on how it is declared.)
- **The type has no name.** Where a name is needed, such as for a GraphQL union name, P10-01 decides how names are given (followup).
- **Accessors that take a position** (`Get1` / `Set2`) are hard to read. The main way to read is a type switch on `Value()`, and `GetN` / `SetN` are positioned as type-safe helpers.

---

## 3. Public API

### 3.1 Types and methods (`schema` package)

```go
// Union2 holds exactly one value of A or B (pydantic: Union[A, B]). The zero value
// is empty: decoding never produces an empty union, and serializing one is an error.
type Union2[A, B any] struct {
	v any   // the member value (A or B), boxed
	i uint8 // 0: empty, 1: A, 2: B
}

func (u Union2[A, B]) Value() any                  // The member held (nil if empty). Used in type switches
func (u Union2[A, B]) Get1() (A, bool)             // The value and true if it is the first member
func (u Union2[A, B]) Get2() (B, bool)
func (u *Union2[A, B]) Set1(v A)                   // Holds it as the first member
func (u *Union2[A, B]) Set2(v B)
func (u Union2[A, B]) IsZero() bool                // true if empty (for `json:",omitzero"`)
func (u Union2[A, B]) MarshalJSON() ([]byte, error) // For encoding/json. The JSON of the held value, or null if empty
func (u *Union2[A, B]) UnmarshalJSON(b []byte) error // For encoding/json. Validates with the schema decoder (smart / discriminator on the member side)

// Union3[A, B, C] ... Union8[A, B, C, D, E, F, G, H] have the same shape (Get1..GetN / Set1..SetN).

// Unexported (sealed): Compile detects these, and the decoder and encoder use them to read and write.
type unionValue interface {
	unionMembers() []reflect.Type // value receiver. Compile calls it on the zero value
	unionGet() (int, any)
}
type unionSetter interface{ unionSet(i int, v any) } // pointer receiver
```

- The `fastapi` package re-exports these with generic type aliases, the same as `Opt[T]`: `type Union2[A, B any] = schema.Union2[A, B]` to `Union8` (Go 1.24 or later. go.mod is 1.25).
- Seven type definitions, `Union2` to `Union8`, are generated (by the generator script `schema/gen_union.go`, which uses only the standard library and has `//go:build ignore`, producing `schema/union_gen.go`).
- **Value semantics**: The held value is a copy of the value stored in `any`. Copying a union does not share the held value (confirmed by a spike).
- **Name with a type alias**: `type ItemOut = schema.Union2[PlaneItem, CarItem]`. `type ItemOut schema.Union2[...]` (a defined type) loses the methods, so it is not a union. `Compile` detects a struct whose fields are only the unexported `v` / `i` declared in package `schema` (that is, a defined type based on `UnionN`), and reports an error that asks for `=` (check 7 in §4.3). If nothing were done, it would pass silently as an "empty model with no public fields", which is why this check exists.

### 3.2 Tags

| Tag | Where to put it | pydantic / FastAPI | Meaning |
|---|---|---|---|
| `discriminator:"pet_type"` | A field of union type (passes through `*` / `Opt`). Parameters (`body:""` / `form:""`) and members of a body model | `Field(discriminator=...)`, `Body(discriminator=...)`, `Form(discriminator=...)` | The discriminator at the point of use. The candidate is chosen by the Literal of the member struct's external (json) name `pet_type` |
| `discriminator:""` | The discriminator field of a member struct (requires an `enum` tag) | (Go extension) | A type-level discriminator mark. A union that includes this member becomes a discriminated union even if the point of use has no tag (§3.3) |
| `discriminator:"-"` | A field of union type | — | Ignores the mark on the member side and uses smart (an escape hatch) |
| `union_mode:"left_to_right"` | A field of union type | `Field(union_mode="left_to_right")`, `Query(union_mode=...)`, and others | Tries candidates from left to right and uses the first one that succeeds. `smart` is the explicit default |

- One key `discriminator` has two uses: with a value, it means "discriminate by this name"; without a value, it means "this field is the discriminator". Giving a value to a field that is not a union type, or giving no value to a field of union type, is a wrong combination with the type. As with constraint tags that do not fit the type, it is a `Build()` error (checks 9 and 13 in §4.3. Only a syntax error in a tag is a panic at registration. The division of roles is in api.md §3).
- Using `discriminator` and `union_mode` together is a `Build()` error.
- **Constraint tags (`gt`, `max_length`, `pattern`, `enum`, and others) cannot be put on a field of union type** (`Build()` error). Metadata (`default`, `title`, `description`, `examples`, `deprecated`, `hidden`, `required`) can be put on it. `default` is written in JSON and converted by the union decoder (`default:"1"` is an int for `Union2[int, string]`).

### 3.3 How the discriminator is determined

1. If the point of use has the tag `discriminator:"name"`, use it (the mark on the member side is not checked). Each member has a field with the external name `name`, and its type must have an `enum` tag (Literal).
2. If the point of use is `discriminator:"-"`, use smart (following `union_mode`).
3. If neither is present and some member has the mark `discriminator:""`, then **every member** must be a struct, and each must have the mark on a field with the same external name (if even one is missing, it is a `Build()` error, so that a forgotten mark does not silently become smart). If these are met, it is a discriminated union.
4. If none of these applies, it is smart.

Cases where the mark on the member side is needed (they cannot be written with a tag at the point of use):

| Case | Example | When only a tag at the point of use is available |
|---|---|---|
| List or map element | `Pets []schema.Union2[Cat, Dog]` | Needs `items_discriminator` from P1-15 |
| Response (`Out`) | `func(...) ([]Event, error)`, `Event = schema.Union3[A, B, C]` | There is no place to put a tag. OpenAPI does not become `oneOf` + mapping; it becomes `anyOf` |
| `TypeAdapter[T]`, `UnmarshalJSON` of `encoding/json` | | The discriminator cannot be passed |
| Reuse | The same union is used in 5 places (in pydantic, `Pet = Annotated[..., Field(discriminator=...)]` is defined once) | The tag has to be written every time |

Conversely, the cases where a tag at the point of use is needed are: when the members are types from another package to which a tag cannot be added, and a straightforward port from FastAPI. This is why both are supported (U-3).

### 3.4 Examples

```go
// Scalar union (query and body fields)
type SearchIn struct {
	Q schema.Union2[int, string] `query:"q"`
}

// The whole body is a union (FastAPI: item: Union[Item, list[Item]])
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
	panic("unreachable") // After decoding, it is always one of them
}

// Discriminated union (tag at the point of use. Same place as FastAPI's Body(discriminator=...))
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
	Spare *schema.Union2[Cat, Dog] `json:"spare" discriminator:"pet_type"` // nullable
}

// Discriminated union (mark on the member side. Works for lists and responses too)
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

// Response model (FastAPI: response_model=PlaneItem | CarItem)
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
// Writing it to return any value, as in the FastAPI tutorial (supported in P2-08 / P4. §8.3):
// fastapi.Get(app, "/items/{item_id}", readItemAny, fastapi.ResponseModel[ItemOut]())

// Union model for form (FastAPI 0.168: Form(discriminator="kind"). P2-17)
type CreateContactIn struct {
	Contact *schema.Union2[Person, Company] `form:"" discriminator:"kind"`
}
```

---

## 4. Type model (additions to `Compile` in P1-02)

### 4.1 `Kind` and `Type`

```go
const (
	// ... existing values are not changed
	KindStruct
	KindUnion // schema.Union2..Union8 (pydantic: Union / tagged union)
)

type Type struct {
	// ... existing fields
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

- `KindUnion` is added at the **end** so that existing values do not change, and `"union"` is added to `kindNames`.
- `Type.derive()` also copies `Members`, `Discriminator`, and `UnionMode` (`TestDeriveCopiesEveryField` detects this).
- `Nullable()` is false for a union (nullable is the outer `KindPtr` / `KindOpt`).

### 4.2 Detection

In `compile()`, place it right after the checks for `special` and `Opt`, and before the checks for Enum / TextUnmarshaler / struct.

```go
if t.Kind() == reflect.Struct && t.Implements(typeUnionValue) {
	n.Kind = KindUnion
	members := reflect.Zero(t).Interface().(unionValue).unionMembers()
	// After the checks (§4.3), c.compile(m, s) each member and put it into n.Members
}
```

- `UnionN` has `MarshalJSON` / `UnmarshalJSON`, so `setHooks` records JSONMarshal / JSONUnmarshal. **Do not put `KindUnion` in the decoder's `jsonHookKind`** (it is treated the same as Kinds that have built-in meaning). **The encoder's `opFor` checks `KindUnion` before `t.Hooks.JSONMarshal`**.
- `internal/reflectx`: `isParamModelType` does not treat a union as a param model. Add an `IsUnion` hook to `Options` that is judged by type name, the same as `Opt` (a struct whose package is `schema` and whose name starts with `Union2[` to `Union8[`). The `Required` rule does not change (it is a value type, so it is required unless it has a default).
- Tag parsing (reflectx): Add `discriminator` and `union_mode` to the known keys (they are subject to typo detection. They are also added to the set equivalent to `constraintKeys`, which rejects them on depends and security fields). Add `Union UnionTag{Discriminator *string; Mode string}` to `FieldTags`.

### 4.3 Checks in `Compile` (all are `*CompileError`. `Build()` returns them together)

| # | Condition | Summary of error | pydantic |
|---|---|---|---|
| 1 | Member is `*T` / `Opt[T]` | A nullable member cannot be used. Use `*schema.Union2[...]` | `Union[A, None]` is normalized to nullable |
| 2 | Member is `any` / `json.RawMessage` | A member of type `any` cannot be used | Allowed (but it always matches) |
| 3 | Member is a union | A nested union cannot be used. Flatten it into `UnionN` | The type system flattens it |
| 4 | Two members of the same type | Duplicate members | The type system removes duplicates |
| 5 | Member is an unsupported type | The existing message (`unsupported type ...`) | — |
| 6 | Constraint tag on a union field | Constraints cannot be put on a union (express them in the member types) | Depends on the type |
| 7 | Defined type `type X schema.Union2[...]` | It has no methods, so it is not a union. Use `type X = ...` | — |
| 8 | Discriminator: member is not a struct | `<type> is not a valid discriminated union variant` | `TypeError: The core schema type ... is not a valid discriminated union variant` |
| 9 | Discriminator: member has no field with the external name `name`, or has no `enum` tag, or its type is not a string or integer | `<type> needs field 'name' to be of type Literal (an enum tag)` | `PydanticUserError: ... needs field ... to be of type Literal` (code `discriminator-needs-literal`) |
| 10 | Discriminator: same tag value on two members | `Value 'cat' for discriminator 'pet_type' mapped to multiple choices` | `TypeError` with the same text |
| 11 | The mark on the member side is on only some members, or the names do not match | Inconsistent discriminator marks (can be made smart with `discriminator:"-"`). **If the point of use has a discriminator tag (a name or `-`), this is not checked** (rules 1 and 2 in §3.3). It is checked for uses without a tag (root, list and map elements, pointers, `Out`) | — (Go extension) |
| 12 | `discriminator` and `union_mode` together | They cannot be used together | — |
| 13 | `discriminator` / `union_mode` put on a type that is not a union (after passing through `*` / `Opt`) | It is not a union. For list elements, use the mark on the member side | Putting it on a `list` gives a `TypeError` (prompts to put it on the union of the elements) |

- The discriminator checks run after the member's node is complete (the same `c.deferred` as applying constraints, because of recursive types).
- Checks of the mark on the member side (such as the requirement that the mark has an `enum` tag) run when that struct is compiled. (Even if the union does not use it, it is still an error.)

### 4.4 Relation to parameter compilation (`CompileField`)

- A union with `query:"q"`, `path:"x"`, `header:"x"`, `cookie:"x"`, or `form:"x"` is converted through the decoder's union path, with the source string as input (§5.7).
- Putting a union on `query:""` / `header:""` / `cookie:""` does not make it a param model (it is excluded by the `IsUnion` hook in `reflectx`). It is treated as an ordinary parameter with the tag name omitted (a name derived from the field name), so that it is consistent with scalar fields. FastAPI's `_get_model_type` handles only "one model + None". In Go, the param model check is based on type, so it is enough to exclude unions. A `form:""` union (a union of models) is P2-17 (§8.2).
- A `form:""` union (a union of models) is the "union model for form" of FastAPI 0.168, handled in P2-17 (§8.2).
- A `body:""` union makes the whole body a union (FastAPI: `item: Union[A, B]`).

---

## 5. Decoder (connection points to P1-04)

### 5.1 Added state: exactness and number of fields set

```go
type exactness uint8

const (
	exLax exactness = iota
	exStrict
	exExact
)

type decState struct {
	// ... existing
	exact     exactness // floored by the converters; read by union decoders (pydantic: state.exactness)
	fieldsSet int       // -1: none (pydantic: fields_set_count = None)
}

func (st *decState) floor(e exactness) { if e < st.exact { st.exact = e } }
func (st *decState) addFieldsSet(n int) {
	if st.fieldsSet < 0 { st.fieldsSet = 0 }
	st.fieldsSet += n
}
```

- At the start of `Decode`, `exact = exExact` and `fieldsSet = -1`. Nothing outside a union reads these, so each converter may always call `floor` (it is one byte comparison and assignment).

**Table of exactness** (FastAPI's input = the values of `json.loads` in Python mode. The original sources are `ValidationMatch` in `input_python.rs` and `floor_exactness` in each validator. Measured in Appendix A):

| Node | Input | exactness | Original source / measurement |
|---|---|---|---|
| `KindString` | str | exact | `validate_str` |
| `KindInt` / `KindUint` | int | exact | `validate_int` |
| (same) | bool, float with an integer value, str | lax | (same) (`Union[bool, int]` with `1` → `1`) |
| `KindFloat` | float | exact | `validate_float` |
| (same) | int | strict | (same) (`Union[float, int]` with `1` → `1`, and `"1"` → `1.0`) |
| (same) | bool, str | lax | (same) |
| `KindBool` | bool | exact | `validate_bool` |
| (same) | int 0 / 1, float, str | lax | (same) (`Union[int, bool]` with `"1"` → `1`) |
| `KindBytes` | str | lax | `validate_bytes` (`Union[bytes, str]` with `"x"` → str) |
| `KindTime` / `KindDuration` | str, numbers | lax | `validate_datetime` / `validate_timedelta` (`Union[datetime, str]` → str) |
| `KindUUID` | str | lax | `uuid.rs` (lax in Python mode) |
| `KindURL` | str | lax | `url.rs` (str wins over url) |
| `KindIP` / `KindPrefix` | str, int | **exact** | A Python plain validator does not lower exactness (measured: `Union[IPvAnyAddress, str]` with `"1.2.3.4"` → IP) |
| `KindEnum` | all | lax | `enum_.rs` always lowers to lax (`Union[E, str]` with `"a"` → str) |
| Literal (`enum` tag) | a matching value | exact | `literal.rs` does not lower it |
| `KindText` (`encoding.TextUnmarshaler`) | str | exact | No counterpart. Treated as equivalent to pydantic's `PlainValidator` (§9) |
| Types that implement json.Unmarshaler (`modeJSON`) | all | exact | Same as above |
| `KindAny` | all | strict | `any.rs` |
| `KindPtr` / `KindOpt` | null | unchanged | `nullable.rs` |
| `KindSlice` | list | unchanged (the elements lower it) | `validate_list` (a list is exact) |
| `KindArray` (tuple) | list | lax | `validate_tuple` (anything other than a tuple is lax. `Union[tuple[int, ...], list[int]]` with `[1]` → list) |
| `KindMap` | dict | unchanged (the keys and values lower it. Keys go through `setString`, so an int key is lax) | `validate_dict` |
| `KindStruct` | dict | strict. Also adds to the number of fields set (below) | `model.rs` (building a new model is strict) |
| `Validate` hook | — | unchanged | `function-after` keeps the exactness of the inner part |

**Number of fields set** (`model_fields.rs`): `decodeStruct` counts the fields that are **present in the input and passed validation**, and calls `st.addFieldsSet(n)` only when the whole struct succeeds. Fields filled by default and extra keys that were ignored are not counted. Nested models (fields, list elements, and map values) add to the same `st`, so the result is the **total of the subtree** (measured: for `Union[D, C]`, `D{inner: dict[str,int]}` gives 1 and `C{inner: Inner{a, b}}` gives 3 → C).

### 5.2 Smart mode (port of `UnionValidator::validate_smart`)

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

- The comparison rule follows the original: if both have a fields-set count and the values differ, compare the counts. Otherwise replace only when the exactness is **strictly greater** (on a tie, the earlier candidate stays).
- **Nested union**: An inner union lowers the outer exactness by its own result, and adds to the fields-set count. If it returns at once as exact, the outer state is restored (same as the original).
- Errors of candidates evaluated after a successful candidate are not recorded. (They do not affect the result, since the union succeeds in the end, but they are discarded to match the original.)
- **The `Validate` hook also runs for candidates that are not chosen** (pydantic's validators do the same). The godoc states that hooks must have no side effects.
- `noChecks` (the default conversion) runs with the same algorithm.

### 5.3 left_to_right mode

Tries candidates in order and returns the first one that succeeds. (exactness and the fields-set count are not compared, and the state is not reset.) If all of them fail, their labelled errors remain in candidate order.

### 5.4 Discriminated union (port of `TaggedUnionValidator`)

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

| Item | Rule (measurements in Appendix A) |
|---|---|
| Input is not a dict | `model_attributes_type`, with loc at that position (no label). null is the same (nullable is the outer `*` / `Opt`) |
| Tag is missing | `union_tag_not_found`, ctx `{"discriminator": "'pet_type'"}`, input is the whole dict |
| Tag does not match | `union_tag_invalid`, ctx `{"discriminator": "'pet_type'", "tag": <Python str(tag)>, "expected_tags": "'cat', 'dog'"}` |
| Notation of `discriminator` | Python repr of the external name (`'pet_type'`) |
| Notation of `tag` | Python `str()`: a str is kept as it is, `1`, `1.5`, `True`, `None`, `[1, 2]`, `{'a': 1}` (the existing `pyStr`) |
| Notation of `expected_tags` | The repr of each tag value, joined with `", "` (`'cat', 'dog'`, `1, 2, 3`). Do not use `" or "` (it differs from `expected` for Literal) |
| Matching rule | The same as Literal (`LiteralLookup::validate`). A str tag matches only an exact str (`"1"` does not match `Literal[1]`). An int tag matches an int, and also matches Python equivalents (`1.0`, `True`) |
| loc of member errors | Insert the **input's** tag value (`["body", "cat", "meows"]`. For an int tag, `[1, "a"]`. If it matched by `1.0`, `["1.0", "a"]`) |

### 5.5 Error labels (equivalent to pydantic's `get_name()`)

Labels are computed once from `Type` when the decoder is built, and kept in `decoder.labels []string` (no allocation during decoding).

| Node | Label | pydantic equivalent (measured) |
|---|---|---|
| `bool` | `bool` | `bool` |
| `int*` / `uint*` | `int` | `int` |
| `float32` / `float64` | `float` | `float` |
| `string` (including named ones) | `str` | `str` |
| `[]byte` | `bytes` | `bytes` |
| `time.Time` | `datetime` | `datetime` |
| `time.Duration` | `timedelta` | `timedelta` |
| `schema.UUID` | `uuid` | `uuid` |
| `url.URL` | `function-wrap[wrap_val()]` | `AnyUrl` |
| `netip.Addr` / `netip.Prefix` | `function-plain[_validate()]` | `IPvAnyAddress` / `IPvAnyNetwork` |
| Enum (string, int, or float base) | `str-enum[Name]` / `int-enum[Name]` / `float-enum[Name]` | `class E(str, Enum)` and others |
| Types that implement `encoding.TextUnmarshaler`, types that implement json.Unmarshaler | Go type name (`Color`) | No counterpart (§9) |
| `*T` / `Opt[T]` (in a nested position) | `nullable[<T>]` | `list[nullable[int]]` |
| `[]T` | `list[<T>]` | `list[int]`, `list[Item]` |
| `[N]T` | `tuple[<T>, <T>, ...]` (N items, joined with `", "`) | `tuple[int, str]` |
| `map[K]V` | `dict[<K>,<V>]` (**no spaces**) | `dict[str,int]` |
| `any` | `any` | `any` |
| struct (no `Validate`) | Display name of the model (rules of P1-14. Provisionally `TypeName.String()`, and `struct` for an anonymous struct) | Class name |
| struct (with `Validate`) | `function-after[Validate(), <display name>]` | `function-after[chk(), MV]` (the Python function name appears here) |
| Named scalar + `Validate` | `function-after[Validate(), <label of the base>]` | `function-after[<lambda>(), str]` |
| union (nested) | `union[<m1>,<m2>]`. A discriminated union is `tagged-union[<c1>,<c2>,...]` (per choice) | `name` in `union.rs` |

- Labels such as `constrained-str` and `constrained-int` do not appear. Members are type arguments, so they cannot have constraint tags, and constraints inside a member appear only in the model's fields (the label stops at the model name).
- Fixed-width integers (`int8` and others) treat their ranges as constraints under D-027 D1, but their label is `int`. (If it were `constrained-int`, the most common `int` and `int64` would also be affected. §9.)
- Recursive non-struct types (`type L []L`) are limited in depth, and at the limit the Go type name is used.

### 5.6 Construction (`fill` of the `decoders` Builder)

- `KindUnion`: Build each member's decoder with `s.Build(m)`. Keep `members []*decoder`, `labels []string`, `mode`, and, for a discriminator, `disc *discPlan` (lookup tables of `map[string]int` / `map[int64]int`, `repr`, `tagsRepr`).
- Add `KindUnion` to `compositeKind` (the `default` tag is JSON). `checkDefaults` and `markRecursive` also visit the members.
- Add `KindUnion` to the switch in `decodeKind`, and split by mode into `decodeSmart` / `decodeLeftToRight` / `decodeTagged`. Writes to dst use `unionAccess(dst)` (the same method as `optAccess`. dst is addressable).

### 5.7 String input (parameters)

- `(*Type).SetFromString` / `SetFromStrings` hand `KindUnion` (including the inside of `*` / `Opt`) to the decoder. The input is either a str (scalar form) or a `[]any` of str (sequence form. FastAPI passes a list of values to `Union[list[int], int]`).
- The exactness of each member for a str input is decided by the str row of the table in §5.1. So for `Union2[int, string]`, `"1"` gives `"1"` (str is exact), and for `Union2[int, float64]`, `"1"` gives `1` (both are lax, so the earlier int wins). This matches FastAPI's measurements (Appendix A.4).
- In the str branch of `decodeScalar` (the call to `setString`), every kind except `KindString` calls `floor(exLax)` (except `KindIP`, `KindPrefix`, and `KindText`).

### 5.8 Performance

- **Allocation**: smart calls `reflect.New` once per candidate, and calls `Interface()` once for the successful candidate (boxing the struct). A discriminated union handles only one candidate. A failed candidate only adds errors, and it writes nothing to dst (no rollback needed).
- **Optimization (optional. After measuring in P1-19)**: For a candidate that obviously fails on the top-level kind of the input (a struct member with a non-dict input, or a slice member with a non-list input), record only one type error without allocating a temp. A test guarantees that this matches pydantic's errors.
- **Worst-case cost**: Nested unions multiply the number of candidates (same as pydantic). The number of errors also multiplies by the number of candidates, so the measure for R-13 (the limit on the number of validation errors) must also apply to unions.
- Benchmarks: Add smart for structs with 2 and 4 members, discriminated union, and the scalar of `Union2[int, string]` to `decode_bench_test.go`.

---

## 6. Encoder (changes to P1-08)

- Add `opUnion`. `opFor` checks `KindUnion` before `t.Hooks.JSONMarshal`. `fillEncoder` calls `s.Build` for each member's encoder.
- `append`: Read `(i, v)` with `unionGet()`. If `i == 0`, return `*SerializationError{Err: errEmptyUnion}` (with loc). Otherwise, `members[i-1].append(st, dst, addressable(reflect.ValueOf(v)), inc, exc)`. **The member is decided by the dynamic type of the held value**, so there is no need to try candidates as pydantic's union serializer does.
- **No equivalent of `serialize_as_any` is needed**: Go has no subtypes, and the type of the held value is the member's type itself. When a field of type `any` holds a union, the existing dynamic encoder uses the union's encoder.
- `isNull` is false for a union (an empty union is an error, not null). A nil `*UnionN` is made null by `opPtr`.
- include / exclude, `exclude_unset`, and `exclude_none` are passed to the member as they are (a union does not consume a level).
- `exclude_defaults`: The default of a union field is converted with that field's union decoder before comparison. (It would also work through `setFromText`'s `json.Unmarshal` → `UnmarshalJSON`, but then the discriminator of the point of use would not apply.)
- All three paths of `AppendJSON` / `AppendJSONable` behave the same (a union does not change the shape).
- **Response validation** (api.md §6, "if there are constraint tags, validate the return value"): When the typed `Out` is a union, the held member is validated by the rules of that member's type. (The candidate is not chosen again. In pydantic too, the member of the returned instance's type is chosen as exact.) An empty union is a `ResponseValidationError` (the same 500 as returning None for a non-Optional union in FastAPI).

---

## 7. JSON Schema / OpenAPI (P1-07, P1-14, P4)

Matches pydantic's output (Appendix A.3).

| Node | JSON Schema for validation / serialization |
|---|---|
| smart / left_to_right union | `get_union_of_schemas(member schemas)`: a member whose only key is `anyOf` is expanded into its contents. Equal schemas are removed (the first one wins). If there is one, use that schema. If there are two or more, use `{"anyOf": [...]}` |
| Discriminated union | `{"oneOf": <schemas of the members with duplicates removed>, "discriminator": {"propertyName": name, "mapping": {"<tag>": "<$ref>"}}}`. The mapping keys are the tag strings (an int is `"1"`). The values are the member's `$ref` (if there is no ref, the schema itself). In choice order |
| `*Union` / `Opt[Union]` | `get_union_of_schemas([inner, {"type":"null"}])`. For smart, `{"anyOf": [A, B, {"type":"null"}]}` (flattened). For a discriminated union, `{"anyOf": [{"oneOf": ..., "discriminator": ...}, {"type":"null"}]}` |
| Discriminator field of a member | It is a Literal, so `{"const": "cat", "type": "string"}` (the Literal rule of P1-07) |

- A union does not go into `$defs` (it has no name). At a field's position it gets a `title` (since it has no `$ref`, `field_title_should_be_set` is true). `description`, `default`, and `examples` are sibling keys.
- `default` is serialized as the member's value (`b: Union[int, str] = 1` → `"default": 1`).
- **Input to P1-14**: When a union is a type argument of a generic struct, pydantic makes `Page[Union[int, str]]` → definition name `Page_Union_int__str__`, title `Page[Union[int, str]]`. The display of Go's `Page[schema.Union2[int,string]]` (equivalent to `display_as_type`) is `Union[int, str]`. (The rule that `*T` becomes `Optional[...]` → `Union[T, NoneType]` is also decided at the same time.)
- **FastAPI post-processing (P4)**: The key order is the field definition order of FastAPI's `Schema` model (`anyOf` and `oneOf` come first, and `discriminator` comes last). A union in a response gets `title: "Response Read Item Items  Item Id  Get"` (`tests/test_tutorial/test_extra_models/test_tutorial003.py`). A discriminated union in a body is `{"oneOf": [...], "title": "Pet", "discriminator": {...}}` (measured, A.4).
- The `anyOf: [string, integer]` in `loc.items` of `HTTPValidationError` belongs to FastAPI's own model. The `openapi` package always outputs it (it does not use the union mechanism).

---

## 8. Impact on the `fastapi` package

### 8.1 Shape of parameters (`params_shape.go`)

Matches FastAPI's `field_annotation_is_scalar` / `field_annotation_is_scalar_sequence` (`_compat/shared.py`), and adds `KindUnion` to `shapeOf`.

| Shape of members | Shape of the union | Example |
|---|---|---|
| All scalar | scalar | `Union2[int, string]` |
| Only scalars and sequences (one or more) | seq | `Union2[[]int, int]` (passes a list of values. Labelled errors `list[int]` / `int` as measured in A.4) |
| Contains complex | complex | `Union2[Item, []Item]` (a `Build()` error for query and similar. Allowed for body / form) |

### 8.2 Union models for form (FastAPI 0.168. P2-17)

- Handle ``Contact *schema.Union2[Person, Company] `form:"" discriminator:"kind"` `` with the same semantics as FastAPI's `_get_form_union_models` / `_add_form_union_validators` / `_extract_form_model`. Each member reads the form values again under its own field rules (list or scalar). With nullable, the result is nil if "no field of any member was sent". For smart, the error label is the model name (FastAPI attaches `Tag(model.__name__)`).
- The OpenAPI output follows FastAPI's `_apply_form_body_schema` (to be read closely in P2-17). The expected values are in `tests/test_tutorial/test_request_form_models/test_tutorial006.py` and `test_tutorial007.py`.
### 8.3 Response

- A typed `Out` that is a union: serialization and OpenAPI as in §6 (`anyOf` / `oneOf` + mapping).
- `Out any` + `ResponseModel[U]()` (the FastAPI tutorial that returns a dict from `response_model=PlaneItem | CarItem`): if the dynamic type of the returned value is a member type of U (or a pointer to one), keep it as a union value. Other values are converted to jsonable first, then validated with U's decoder (smart / tagged), the same as the validate step of FastAPI's `serialize_response`. Scope: P2-08 / P4.

### 8.4 Other

- A lone union with `body:""` is not embedded (the rule for `_should_embed_body_fields` is the same as for a struct). The 422 loc is `["body", "A", "x"]`, or `["body", "cat", "meows"]` with a discriminator (measured, A.4).
- For a union `T` in WebSocket `IterJSON[T]` and similar, the schema decoder can be used (the same treatment as "connecting to the schema decoding of P1-04 is a later task" in api.md §9.1).

---

## 9. Intentional incompatibilities and unsupported items (candidates to record in `docs/compat.md`)

| # | Content | Reason |
|---|---|---|
| 1 | Callable discriminators (`Discriminator(func)`) and custom labels via `Tag` are unsupported | Go has no equivalent. If needed, the user implements json.Unmarshaler |
| 2 | Per-union `custom_error_type` / `custom_error_message` are unsupported | Rarely used |
| 3 | Constrained members (`Union[Annotated[str, Field(max_length=2)], int]`) cannot be written. No `constrained-*` labels appear | Type arguments cannot carry tags. Express them as a named type + `Validate()`, or as a struct |
| 4 | Nested unions, members that are nullable or `any`, and duplicate members are a `Build()` error | pydantic flattens the type system. In Go, the position where a value is held would be ambiguous |
| 5 | The discriminator is looked up by one external name (the json name) only (no pydantic-style `'a' \| 'b'` for both field name and alias) | A Go field has one external name |
| 6 | Discriminator tags are string or integer Literal only (bool / None / Enum tags are unsupported) | Rarely used. Reproducing the loc type (`LocItem`) is complicated |
| 7 | `encoding.TextUnmarshaler` / json.Unmarshaler types are exact; the label is the Go type name | No pydantic counterpart. Treated as equivalent to `PlainValidator` (a plain validator does not lower exactness) |
| 8 | Fixed-width integers are labeled `int` (not `constrained-int`, even with the D-027 D1 range constraints) | Keeps the most common `int` / `int64` as `int` |
| 9 | Up to 8 candidates | Go has no variadic type arguments (it may be extended later with the declaration style of option D) |
| 10 | The member-side mark `discriminator:""` is a Go extension | To write tagged unions in lists, responses, and `TypeAdapter` (§3.3) |
| 11 | `UnionN.UnmarshalJSON` (the encoding/json path) does not look at the tag at the use site | Tags are not attached to the type. The member-side mark does take effect |
| 12 | The label of a model with `Validate` is `function-after[Validate(), Name]` | pydantic uses the Python function name. In the compat test, naming the Python validator `Validate` makes them match |

---

## 10. Changes to reflect in `docs/design/api.md` (applied under the P1-17 DoD)

| Section | Addition / change |
|---|---|
| §2.1 `fastapi` | Add `Union2` to `Union8` (= `schema.UnionN`) to the "other" row |
| §2.2 `schema` | `Union2` to `Union8` (`Value` / `GetN` / `SetN` / `IsZero` / JSON), `KindUnion`, `Type.Members` / `Discriminator` / `UnionMode`, and the `Discriminator` / `DiscriminatorChoice` / `UnionMode` types |
| §4.2 constraint and metadata tags | Rows for `discriminator` (with a value / without a value / `-`) and `union_mode`. A constraint tag cannot be put on a union field |
| §4.2 table of required fields | Note that `UnionN` follows the existing row for a value type (`T`), and that `*UnionN` / `Opt[UnionN]` are nullable |
| §6 response | Row for `Out` being a union (`anyOf` / `oneOf` + mapping; an empty union gives `ResponseValidationError`) |
| §11 changes | C-15: represent unions with `UnionN` (this document §2) |

In this task, only one provisional link to this document was added to each of api.md §2.2 and §4.2.

---

## 11. Proposed split of implementation tasks (candidates to add to PLAN.md)

| Proposed ID | agent | Content | deps |
|---|---|---|---|
| P1-17 | impl | `schema`: `Union2` to `Union8` (generation script), `KindUnion`, `Type.Members` / `Discriminator` / `UnionMode`, the §4.3 checks, reflectx (`IsUnion`, `discriminator` / `union_mode` tags), aliases in `fastapi`. Update api.md §2 / §4 | P1-16 |
| P1-18 | test | Golden file from real pydantic `schema/testdata/union_golden.json.gz` (`gen_union_golden.py`): smart exactness table (all rows of §5.1), field count, label table (§5.5), left_to_right, all errors of tagged unions, nullable, tagged unions in lists, string input, and a failing test | P1-17 |
| P1-19 | impl | Decoder: tracking of exactness and field count, `decodeSmart` / `decodeLeftToRight` / `decodeTagged`, labels, the `SetFromString` path, benchmark. Pass the P1-18 golden | P1-18, P1-05 (to avoid conflicts in `decode.go`) |
| P1-20 | impl | Encoder: `opUnion`, the error for an empty union, `exclude_defaults`, `UnionN.MarshalJSON` / `UnmarshalJSON`. Verify union serialization with the P1-08 golden approach | P1-17, P1-08 |
| P1-21 | impl | JSON Schema: flattening and deduplication of `anyOf`, `oneOf` + `discriminator` for tagged unions, nullable, input to the P1-14 naming (`Page_Union_int__str__`) | P1-07, P1-17 |
| P2-17 | impl | `fastapi`: parameter shapes (§8.1), union parameters (query / path / header / cookie / form values), union models for form (§8.2), `union_mode`. examples: `extra-models` (tutorial003), `request-form-models` (tutorial006 / 007) | P1-19, P2-07 |

In addition, add the following to the content of existing tasks: P1-14 (display names of unions), P2-08 / P4 (validation of `Out any` + `ResponseModel[Union]`, §8.3), P10-01 (mapping of GraphQL union names to `UnionN`), P11-01 (mapping of gRPC oneof to `UnionN`; how field numbers are given).

---

## 12. Decisions

### 12.1 Public API decisions that need user confirmation

| ID | Issue | Recommendation | Main alternatives |
|---|---|---|---|
| U-1 | Representation and number of candidates | Option A (`schema.Union2` to `Union8`, with `fastapi` as aliases). The limit of 8 is because tagged unions of events and command types often have 5 to 8 kinds, and the cost is only in generated code | Limit of 6 (reviewer's proposal; fewer types and methods) / option D (named type + `UnionMembers()`. No upper limit, has a name, writes are checked at run time) |
| U-2 | Accessors | `Value() any` + `GetN() (T, bool)` + `SetN(v T)` + `IsZero()` + `MarshalJSON` / `UnmarshalJSON`. The held value is unexported | Public pointer fields `V1 *A; V2 *B` (can be built with composite literals and allocates less, but the "exactly one" invariant cannot be guaranteed by the type, and type switches are not possible) / value-returning constructor methods `ItemOut{}.With2(car)` |
| U-3 | Declaration of the discriminator | Both the tag at the use site `discriminator:"name"` (same place as pydantic) and a member-side mark `discriminator:""` (type-level default). Escape hatch `discriminator:"-"` | Use-site tag only (lists need `items_discriminator` of P1-15; tagged unions in responses and `TypeAdapter` cannot be written; OpenAPI becomes `anyOf`) / member-side mark only (cannot discriminate types from other packages) |

### 12.2 Draft additions to the decision log (items the orchestrator can record on its own judgment)

| Draft | Decision | Rationale |
|---|---|---|
| D-051 | Unions are represented by a `KindUnion` node (`Members`, `Discriminator`, `UnionMode`), and do not depend on the declaration method (`UnionN`, or future named declarations). Nullability is expressed by the outer `*` / `Opt`; members may not be null, `any`, or unions | The same structure as pydantic's normalization of `nullable(union)`. Keeps the position of the held value unique |
| D-052 | Smart mode ports the one-pass method of pydantic-core 2.50.5 (decide immediately when exact and without a field count; otherwise take the best by (field count, exactness); on a tie the first wins). Exactness follows the table in §5.1 and is tracked with `decState` | To select the same result as current pydantic (the two-stage method in the research notes is the older version) |
| D-053 | Error labels for unions follow the table in §5.5 (equivalent to pydantic's `get_name()`). Go-specific types (TextUnmarshaler / json.Unmarshaler) use the Go type name; fixed-width integers use `int` | loc is in scope for 422 compatibility (the second priority in §10) |
| D-054 | The exactness of `TextUnmarshaler` / json.Unmarshaler types is exact (equivalent to pydantic's PlainValidator) | There is no counterpart, so the closest one is adopted. Record in `docs/compat.md` |
| D-055 | A union field cannot have a constraint tag (`Build()` error). `default` is JSON | Constraints are expressed on member types. The per-type table in pydantic has no unions |

---

## Appendix A. Measurements (pydantic 2.14.4 / pydantic-core 2.50.5 / FastAPI 0.168.4, Python 3.13)

All are results of `TypeAdapter(T).validate_python(v, from_attributes=True)` (the same call as FastAPI) and `errors(include_url=False)`.

### A.1 smart mode selection

| Type | Input | Result |
|---|---|---|
| `Union[int, str]` | `"1"` / `1` / `1.0` / `True` | `'1'` / `1` / `1` / `1` |
| `Union[int, float]` | `"1"` / `1.5` | `1` / `1.5` |
| `Union[float, int]` | `1` / `"1"` | `1` / `1.0` |
| `Union[str, int]` | `1` / `"1"` | `1` / `'1'` |
| `Union[bool, int]` / `Union[int, bool]` | `1` / `True` | `1` / `True` |
| `Union[bool, int]` / `Union[int, bool]` | `"1"` | `True` / `1` (both lax; the first wins) |
| `Union[datetime, str]`, `Union[UUID, str]`, `Union[E(str-enum), str]`, `Union[bytes, str]`, `Union[float, str]`, `Union[bool, str]` | string | all str |
| `Union[IPvAnyAddress, str]` / `Union[str, IPvAnyAddress]` | `"1.2.3.4"` | IP / str (IP is exact) |
| `Union[IE(int-enum), int]` / `Union[int, IE]` | `1` | both int |
| `Union[tuple[int, ...], list[int]]` | `[1]` | list |
| `Union[A, dict[str, int]]` / `Union[dict[str, int], A]` | `{"x": 1}` | both dict (exact) |
| `Union[A, dict[str, Any]]` | `{"x": 1}` | A (dict drops to strict because of the Any value, and the first wins on a tie) |
| `Union[list[int], list[str]]` | `["1"]` | `['1']` |
| `Union[A{x:int}, B{x:str}]` | `{"x": "1"}` / `{"x": 1}` | B / A |
| `Union[B, A]` | `{"x": 1}` | A |
| `Union[D{inner: dict[str,int], z=0}, C{inner: Inner{a=0, b=0}}]` | `{"inner": {"a": 1, "b": 2}}` | C (field count 3 vs 1) |
| `Union[timedelta, float]` / `Union[float, timedelta]` | `1.5` | both float |

### A.2 Errors

```
For Union[int, str] with None:
  [{"type":"int_type","loc":["int"],...,"input":null},{"type":"string_type","loc":["str"],...}]
For Union[Item, list[Item]] with {"name":"a"}:
  [{"type":"missing","loc":["Item","price"],...,"input":{"name":"a"}},
   {"type":"list_type","loc":["list[Item]"],...}]
For Union[A, list[A]] with [{"x":"q"}, 2]:
  [{"type":"model_attributes_type","loc":["A"],...},
   {"type":"int_parsing","loc":["list[A]",0,"x"],...},
   {"type":"model_attributes_type","loc":["list[A]",1],...}]
For Optional[Union[int, list[int]]] with "x":  the labels are only int and list[int] (none does not appear)
Tagged Annotated[Union[Cat, Dog], Field(discriminator="pet_type")]:
  {"pet_type":"cat","meows":"x"} → loc ["cat","meows"]
  {"pet_type":"bird"}            → union_tag_invalid, loc [], ctx {"discriminator":"'pet_type'","tag":"bird","expected_tags":"'cat', 'dog'"}
  {"meows":1}                    → union_tag_not_found, loc [], ctx {"discriminator":"'pet_type'"}
  "x" / null                     → model_attributes_type, loc []
  {"pet_type":1} / null / [1, 2] / {"a": 1} / 1.5 / true → tag "1" / "None" / "[1, 2]" / "{'a': 1}" / "1.5" / "True"
For list[...] with [{"pet_type":"dog","barks":1},{"pet_type":"cat"}] → loc [1,"cat","meows"]
Int tags (V1: Literal[1], V2: Literal[2, 3], discriminator="version"):
  {"version":1,"a":"x"} → loc [1,"a"];  {"version":3,...} → loc [3,"b"];  {"version":1.0,...} → loc ["1.0","a"]
  {"version":"1"} → union_tag_invalid, tag "1", expected_tags "1, 2, 3"
left_to_right: Union[int, str] with "1" → 1;  Union[int, list[int]] with "x" → 2 errors, labeled int / list[int]
```

Measured labels (the loc of the first error when `object()` is given to `Union[T, Literal["ZZZ"]]`): `int`, `float`, `str`, `bool`, `bytes`, `datetime`, `timedelta`, `uuid`, `function-wrap[wrap_val()]` (AnyUrl), `function-plain[_validate()]` (IPvAnyAddress / IPvAnyNetwork), `str-enum[E]`, `literal['a','b']`, `literal[1]`, `tuple[int, ...]`, `tuple[int, str]`, `list[int]`, `list[nullable[int]]`, `dict[str,int]`, `dict[int,list[str]]`, `set[int]`, `M`, `function-after[chk(), MV]` (with model_validator(mode="after")), `Ex` (extra=forbid), `constrained-str` (max_length / pattern), `constrained-int`, `constrained-float`, `constrained-bytes`, `list[int]` (same with max_length), `dict[str,int]` (same), `datetime` / `timedelta` (same with gt), `function-after[<lambda>(), str]`, `int` (`Optional[int]` is flattened), `list[M]`, `dict[str,M]`.

### A.3 JSON Schema (`model_json_schema(ref_template="#/components/schemas/{model}")`, excerpt)

```
a: Union[int, str]                    → {"anyOf":[{"type":"integer"},{"type":"string"}],"title":"A"}
b: Union[int, str] = 1                → above + "default":1
c: Optional[Union[int, str]] = None   → {"anyOf":[integer,string,{"type":"null"}],"default":null,"title":"C"}
d: Union[Item, list[Item]]            → {"anyOf":[{"$ref":".../Item"},{"items":{"$ref":".../Item"},"type":"array"}],"title":"D"}
e: tagged Union[Cat, Dog]              → {"discriminator":{"mapping":{"cat":".../Cat","dog":".../Dog"},"propertyName":"pet_type"},
                                          "oneOf":[{"$ref":".../Cat"},{"$ref":".../Dog"}],"title":"E"}
f: Optional[tagged] = None            → {"anyOf":[{"discriminator":...,"oneOf":[...]},{"type":"null"}],"default":null,"title":"F"}
g: list[tagged]                       → {"items":{"discriminator":...,"oneOf":[...]},"title":"G","type":"array"}
h: Union[Cat, Dog] (no tag)           → {"anyOf":[{"$ref":".../Cat"},{"$ref":".../Dog"}],"title":"H"}
j: Union[int, Optional[str]]          → {"anyOf":[integer,string,null],"title":"J"}
k: Page[Union[int, str]]              → {"$ref":".../Page_Union_int__str__"} (title "Page[Union[int, str]]")
l: Union[Item, None, Cat]             → {"anyOf":[{"$ref":".../Item"},{"$ref":".../Cat"},{"type":"null"}],"title":"L"}
```

(This is pydantic's own output, so the keys are in alphabetical order. FastAPI reorders them into the declaration order of the `Schema` model.)

### A.4 FastAPI 0.168.4

```
POST /u  item: Union[A, B]  with {"z":1}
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

### A.5 API spike

In a temporary directory outside the repository (no code was put into the repository), we checked with `go vet` and `go test`: `Union2` / `Union3` from §3.1; detection by a sealed interface (`reflect.Type.Implements` and the zero-value `unionMembers()`); reading and writing through reflect; generic type aliases in `fastapi` (go 1.25); the syntax of the `discriminator:""` tag (structtag in `go vet`); that a defined type `type X schema.Union2[...]` loses its methods and is not detected as a union; and that copies do not share the held value.

---

## Appendix B. Points settled in the implementation of P1-17

Points that were added to, or made concrete in, this document during implementation (`schema/union*.go`, `internal/reflectx`).

- **Files**: the types are in `schema/union_gen.go` (generated by `schema/gen_union.go`; `go generate ./schema`). The sealed interface, the encoding/json hook, and detection are in `schema/union.go`. The `Compile` checks are in `schema/union_compile.go`.
- **Detection**: `reflectx.DefaultIsUnion` (package `schema`, name `Union2[` to `Union8[`) is combined with the check for the sealed interface. A struct that **embeds** `UnionN` gets the promoted methods, but its name differs, so it is not a union. In model flattening, an embedded union is not expanded either and stays as one member (`Options.IsUnion` hook). A defined type `type X schema.Union2[...]` is detected as a struct with only the unexported fields `v any` and `i uint8` (declared in `schema`), and `Compile` reports an error that urges `type X = ...`.
- **`Type.Name`**: a union node has no name (zero value), because `UnionN` is a generated type and does not go into `$defs`. The display of type arguments such as `Page[Union[int, str]]`, used by P1-14, comes from the parent's `TypeName.Args` (parsed from the reflect string).
- **How the discriminator is determined**: a canonical node (one per type) has `Discriminator` when a member-side mark is present. A use-site tag puts `Discriminator` / `UnionMode` on a derived node whose `Base` is the canonical node. Both checks run after the `enum` tags of the members have been applied (`compiler.late`). For `*UnionN` / `Opt[UnionN]`, the wrapper is copied as a derived node and the tag is applied to the union inside.
- **Relation between `union_mode` at the use site and the mark**: adding only `union_mode` to a type that becomes a tagged union through a member-side mark is a `Build()` error (if `discriminator:"-"` is also written, matching uses that mode). Combining `discriminator:"name"` with `union_mode` (other than `discriminator:"-"`) is also an error.
- **Checks on marks (at struct compile time)**: one struct has one mark, the `enum` tag is required, the field type is string or integer (for a uint64 tag, the value must fit in int64), and a mark and `union_mode` cannot be combined. If a union field has `discriminator:""`, the error is "not a string or integer field". A mark on a `CompileField` (parameter) is an error.
- **Check on the number of candidates**: `UnionN` takes at most 8 type arguments, so 9 or more cannot be written as a type. The check (`checkUnionMembers`) also counts, so the same function can be used with a future declaration method (option D).
- **`UnmarshalJSON`**: JSON is turned into a value tree by `ParseJSON` and validated by the decoder of the canonical node (smart / member-side mark). `null` does nothing (the `json.Unmarshaler` convention). Until the decoder (P1-19) is in, `(*Type).Decoder()` for a type that contains a union returns `errUnionDecode` ("implemented in P1-19"), and `UnmarshalJSON` returns the same error (so it never silently picks a wrong candidate). `MarshalJSON` serializes the held value with `internal/jsonx` (empty is `null`). Until the serializer (P1-20) is in, it goes through the same path as `encoding/json`.
- **Fix to `compiler.valid` (an existing bug)**: a broken node whose element type was unsupported was left in `c.local`, so referring to the same type twice picked up a node whose element was nil. Broken nodes are now discarded (found by fuzzing unions).
- **Checks on member-side marks are done at the use site (fix from review findings)**: a canonical node has `Discriminator` if its marks are consistent, but an inconsistency is not an error of the canonical node. Only when a use site (a struct field, the root of `Compile`, or `CompileField`) uses a union without a discriminator tag (a name or `-`) does `checkUnionUses` report the inconsistent marks. This includes unions reached through `*` / `Opt`, and unions that are elements of slices, arrays, or maps. A field's `discriminator:"name"` / `"-"` ignores the marks of the direct members (`-` on `Union2[Cat, []Cat]`, and `discriminator:"kind"` on `Union2[Cat, Dog]` where Dog has no mark, are accepted). A union with inconsistent marks, and the pointer, slice, and map nodes that lead to it, are **not put into the global cache**, so calling `Compile` any number of times still reports an error at the root use (even after a field tag has rescued it). There is also no dependence on the order in which types are first compiled (including recursive types).
- **Explicit errors for paths not yet implemented**: for a type that contains a union, the decoder (`Decoder()`) returns `errUnionDecode` (P1-19). The serializer (`opFor`) returns `errUnionEncode` (P1-20; this prevents output under another rule through the `MarshalJSON` hook, and `UnionN.MarshalJSON` itself works). String conversion (`SetFromString`, `convertString`) returns `value_error` (P1-19/P2-17). Parameter parsing (`shapeOf` in `internal/params`) treats a union as a complex shape, so query / path / header / cookie / form become Build errors (the shapes are implemented in P2-17; body is not affected).
- **`UnionN` is not comparable**: a blank field `_ [0]func()` at the head makes `==` and map keys compile errors. This avoids a run-time panic from `==` on a union holding a slice or map (the zero-size leading field does not increase the size). `isUnionShape` detects the defined type by these three fields. Provisional decision (part of the API check for Q-11).
- **Generation order**: the root facade (`app.go`) duplicates the godoc of `schema.UnionN`, so run `schema/union_gen.go` (`go generate ./schema`) first and the root (`go generate .`, facadegen) after. `go generate ./...` processes the root first, so run it twice when `gen_union.go` changes (the second run makes no difference). At present the Makefile's `generate` is only `go generate ./...` (fixing the order is up to the orchestrator).

---

## Appendix C. Points settled in the implementation of P1-19 (decoder) and P1-20 (encoder)

- **Files**: decoder `schema/decode_union.go` (`unionDecoder`, smart / left_to_right / tagged), labels `schema/union_label.go`, string input `schema/union_param.go`. The encoder is `opUnion` in `schema/encode.go`.
- **exactness**: `decState.exact` (the smaller the value, the more exact: exact=0, strict=1, lax=2; the zero value is exact) and `fieldsSet` / `hasFields` (the zero value means "no count"). Each converter always calls `floor` (`strIsExact` is the str row of §5.1, and `decodeKind` handles the rows for tuple / set / any). Default-value decoding saves and restores the state (defaults do not affect the precision of matching).
- **Matching results**: 132 golden specs and 1571 cases match pydantic 2.14.4 (selected values, the order of errors and the loc labels, tag loc, `union_tag_*`).
- **JSON mode (validate_json) is not implemented**: FastAPI validates the result of `json.loads` in Python mode (D-025). JSON mode differs in 96 of 826 cases (for example, `"…"` is preferred as UUID / datetime / timedelta, and type errors for `tuple` / `list` have the message "valid array"), so the `P1-19:json-mode` cases stay pending. `UnionN.UnmarshalJSON` (the encoding/json path) also validates in Python mode.
- **String input**: `(*Type).SetFromString` returns only the first error for a union (the signature takes one). `SetFromStrings`, which needs all member errors, validates the whole union: if a member has a sequence, it is `[]any` of str, otherwise the last str (matching the measurement A.4 for FastAPI's `Union[list[int], int]`). `internal/params` implements `shapeOf` by the table in §8.1, and a single-value parameter of union uses `SetFromStrings` to report all errors (form union models in P2-17 are separate).
- **Encoder**: dispatches to the member's encoder at the position of the held value. An empty union is a `SerializationError` (`errEmptyUnion`, with loc). The default for `exclude_defaults` is converted and compared with the field's union decoder (including the discriminator) (`setFromText` in `encode_default.go`).
- **Performance**: smart allocates `reflect.New` once per candidate, plus error creation (for failed candidates). `Union2[int,string]` with str: 12 allocs / about 390 ns; tagged unions: 6 allocs / about 290 ns; encoding: 1 to 2 allocs / 50 to 160 ns. The look-ahead for "candidates that obviously fail" in §5.8 is not implemented (measure first when needed).

---

## Appendix D. Points settled in the implementation of P1-21 (JSON Schema / OpenAPI)

- **Implementation**: `unionSchema` in `schema/jsonschema_type.go`. For smart / left_to_right, each member's schema is passed to `flattenedAnyOf` (`get_flattened_anyof`). A tagged union creates `oneOf` (deduplicated) and `discriminator{propertyName, mapping}`. The mapping keys are the `str()` of the tag, and the values are the `$ref` strings of the members (if there is no `$ref`, the schema itself).
- **`$ref` rewriting in `Definitions`**: pydantic's `remap_json_schema` rewrites **every string that matches a reference**, not only `$ref` keys (because of the mapping values). `remapRefs` does the same. When a definition name collides and becomes a qualified name, the mapping follows it (`TestUnionJSONSchemaMappingFollowsRenamedDefinitions`).
- **Generic names**: as a minimal implementation of `display_as_type`, `UnionN[...]` is written as `Union[...]`, and `*UnionN[...]` is flattened and written as `Union[..., NoneType]` (`Page[Union[int, str]]` → definition name `Page_Union_int__str__`, `Page[Union[int, str, NoneType]]`). The other rules for type arguments remain as in P1-14.
- **golden**: 33 cases of `union_golden_jsonschema.json.gz` (both modes) and 3 cases of `$defs` match. For OpenAPI, the document of 10 routes from FastAPI's `get_openapi` is compared **byte for byte** with `openapi/union_openapi_test.go`, which writes the same app in Go.
- **`format` tag and `Optional`**: pydantic 2.14.4 puts the `format` of `Optional[str] = Field(json_schema_extra={"format": ...})` as a **sibling** of `anyOf` (measured). `Optional[time]` has `format` inside `anyOf[0]` because the type is `time`, and `*string` + `format:"time"` is a different schema. So Go's output is the same as pydantic's. The note in `compat/cases/extra-data-types/001` `known_openapi_diffs` that said "a bug in the Go generator" was a misdiagnosis (`*TimeOfDay` is the counterpart of `time | None`; `TestUnionJSONSchemaOptionalFormat`).


---

## Appendix E. Points settled in the implementation of P2-17 (union in parameters, body, and form)

- **Union values for query / header / cookie**: use `SetFromStrings` of P1-19 (§5.7) as is. The responses of measurement A.4 (`?v=1` gives str; `Union[list[int], int]` gives two labeled errors; with one value, `Union[list[int], int]` gives a one-element list) are fixed by `examples/union-types/main_test.go`. For headers the first value is used, and for cookies only scalars (same as FastAPI).
- **body / `list[A | B]` / tagged union / response**: the implementation is done in P1-19 to P1-21 and P2-08. In P2-17 we confirmed agreement with the FastAPI measurements (A.2, A.4) in `examples/union-types`. For a tagged union inside a list element, there is no place at the use site, so the member-side mark `discriminator:""` (§3.3) is used.
- **Union model for form (§8.2)**: a field with `form:""` (no name) whose type is "a union of two or more struct members" (nullable with `*`) is parsed by `internal/params` as a form model that holds `paramModel.branches` (a param model per member) (`formUnionModels` / `formUnion`). `Opt` is not allowed (use a pointer). For query / header / cookie it stays a `Build()` error (FastAPI also only does form).
  - Binding is done by `bindModelUnion`. The union receives an object of **all form keys** (repeated keys become lists). The discriminator is read from here, and so are the `input` values of `union_tag_not_found` / `union_tag_invalid`. For the selected member, or for members that were tried, that member gets **its own object** (the member's fields are read by its own rules, then all other keys are put in as extras; FastAPI's `_normalize_form_model`). For this, `schema.(*Decoder).DecodeUnionMembers` (`memberInput`, used only by the top-level union) was added. The `input` of errors becomes the member's object (`{"kind": "person", "token": "secret"}`).
  - A nullable union is nil when none of the member names is in the form (if any member allows or forbids extras, the form is not empty) (`_is_form_model_supplied`). If it is required, `missing` (loc `["body"]`) in this case.
  - For smart (no discriminator), the label is the model type name (`["body", "Person", "name"]`).
  - When it coexists with several form models or ordinary form fields, it becomes embedded (`ShouldEmbedBody` does not count models with `Alias == ""`, and if `Model.typ` (the union node) differs it is embedded). The 422 loc is `["body", ...]` and no `field` name is added.
- **OpenAPI (`_apply_form_body_schema`)**: `params.Param.IsModelUnion()` and `ModelTypes()` were added, and are used by `planBody` in `core/openapi_gen.go` (a union has a title) and `applyFormBodySchema` (`absent` is the union of all member names; if any allows extras, `maxProperties: 0`). The OpenAPI of `request-form-models` 006 / 007 matches the golden.
- **Order of `ctx` keys in 422**: the `schema` encoder writes `ErrorDetail.Ctx` in `ErrorCtxKeys` (pydantic's declaration order; `union_tag_invalid` is discriminator, tag, expected_tags). Keys not in the table are sorted and placed at the end.
