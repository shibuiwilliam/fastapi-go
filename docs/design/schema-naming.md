# Naming rules in schema (P1-14)

This document defines how Go types (named types, generics, anonymous structs, embedded structs) map to the keys of `$defs` in JSON Schema and `components.schemas` in OpenAPI (hereafter "definition name"), and to `title`.

- **Status**: Decided draft (P1-14). Most of the rules are already implemented as provisional in P1-07 (`schema/jsonschema_namer.go`, `schema/jsonschema_defs.go`). This document confirms them and makes them final. Small differences (F1 to F4 and F7 in §7) are fixed in separate tasks.
- **When to read**: When definition names differ in JSON Schema generation in `schema/`, in the components in `core/openapi_gen.go`, or in the comparison of openapi.json in `compat/`. When deciding type names for GraphQL (P10-01) and gRPC (P11-01) (§8).
- **Original sources** (under `.ref/`, read-only):
  - `pydantic/pydantic/json_schema.py`: `normalize_name` (line 2417), `get_defs_ref` (line 2428), `_DefinitionsRemapping.from_prioritized_choices` (lines 138 to 193), `_update_class_schema` (line 1775)
  - `pydantic/pydantic/_internal/_type_refs.py`: `model_type_ref` (format of the core ref)
  - `pydantic/pydantic/_internal/_repr.py`: `display_as_type` (line 90)
  - `pydantic/pydantic/_internal/_generate_schema.py`: `_apply_single_annotation` (line 2406. Adds `_{repr(metadata)}` to a ref that has constraints)
  - `fastapi/fastapi/_compat/v2.py`: `get_definitions` (line 309), `get_model_name_map` (line 489), `create_body_model` (line 430)
  - `fastapi/fastapi/openapi/utils.py`: `get_openapi` (sorting of components, lines 614 to 650), `get_openapi_path` (injection of the 422 definitions, lines 509 to 528)
  - `fastapi/fastapi/dependencies/utils.py`: `Body_` + unique id (line 1499)
- **Related**: research notes [`../reference/pydantic.md`](../reference/pydantic.md) §4.7 and §4.8, decisions D-026 and D-086 (separation of `-Input` / `-Output`), [`union.md`](union.md) §7 (display names of unions), [`api.md`](api.md) §4.4, [`../compat.md`](../compat.md) §4.25.
- **Verification tests**: `schema/jsonschema_naming_test.go` (one test per rule in this document), `TestDefaultNamer` and others in `schema/jsonschema_test.go` (the `Namer` strings), `schema/jsonschema_golden_test.go` and `schema/union_golden_test.go` (byte-level match with the golden files for pydantic 2.14.4).

---

## 1. Summary of rules

| # | Target | Rule | Example (Go → definition name / title) |
|---|---|---|---|
| R1 | Types that become definitions | Only named structs, Enum types, and named containers (slices, arrays, maps) that contain themselves. Others are expanded in place | `type Tags []string` is expanded |
| R2 | Named types | The type name itself (no package prefix) | `Item` → `Item` / `Item` |
| R3 | generics | The type name plus its type arguments, shown in Python style. The definition name normalizes the `,` separators; the title uses `, ` separators | `Page[Item]` → `Page_Item_` / `Page[Item]`, `Pair[string, Item]` → `Pair_str_Item_` / `Pair[str, Item]` |
| R4 | Anonymous struct | Not a definition. Expanded in place, and the struct itself gets no title | Field `C struct{...}` → expanded, title from the field name `C` |
| R5 | Embedded struct | An embedded struct without a tag is flattened (this corresponds to pydantic inheritance). An embedded type does not become a definition unless it is used as a member somewhere itself. Settings in blank fields (`title` and others) are inherited | `UserIn{UserBase; Password}` → `UserIn` only |
| R6 | Explicit naming | No tag changes a definition name. The `title` tag on a model changes only the title. To change the rule for everything, replace `schema.Namer` | `_ struct{} \`title:"Other"\`` → `Item` / `Other` |
| R7 | Normalization | Replace every character outside `[a-zA-Z0-9.\-_]` with `_`, then replace `.` with `__` (pydantic's `normalize_name`) | `Page[Union[int, NoneType]]` → `Page_Union_int__NoneType__` |
| R8 | Conflict resolution | Try six candidates in order and take the first one for which all definitions that want it have a single JSON schema (same as pydantic; §4) | Two `Item` types in different packages → `github__com_x_a__Item` and `github__com_x_b__Item` |
| R9 | Determinism | The same program always gives the same bytes. Apart from numbered names, the result does not depend on registration order (§5) | — |

Intentional differences from pydantic and FastAPI are in §6. Differences from the existing implementation (fixes) are in §7.

---

## 2. Naming in the reference implementations (results of checking the original sources)

### 2.1 pydantic candidates (`get_defs_ref`)

The core ref is `{module}.{qualname}:{id}{args}`. The generic args are `display_as_type(arg):id(arg)` joined with `,` and enclosed in `[...]` (`_type_refs.py:model_type_ref`). `get_defs_ref` splits this at `[`, `]`, and `,`, removes `:id` from each element, and then removes everything before the last `.` in each element (the module and the outer class names) to make a short name. There are six candidates, in this priority order.

| Order | Candidate | `__main__.Page[Item]`, validation example |
|---|---|---|
| 1 | Short name | `Page_Item_` |
| 2 | 1 + `-Input` / `-Output` | `Page_Item_-Input` |
| 3 | Module-qualified name (no id) | `__main____Page_Item_` |
| 4 | 3 + mode | `__main____Page_Item_-Input` |
| 5 | 3 + `__{occurrence number}` | `__main____Page_Item___1` |
| 6 | 4 + `__{occurrence number}` (a provisional name that is always unique) | `__main____Page_Item_-Input__1` |

- Occurrence numbers are assigned as 1, 2, ... in the order the generator first meets the types that have the same qualified name (candidate 3) but different ids.
- Type arguments are shown with `__qualname__`, and **no module is added**. So type arguments are not qualified even in the qualified name.
- The title is the class's `__name__`. For a parameterized generic it is `Page[Item]` (arguments separated by `, `). If `model_config` has a `title`, that wins, and it is inherited by subclasses.

### 2.2 Remapping (`_DefinitionsRemapping.from_prioritized_choices`)

- For every definition, collect the schemas of the definitions that want each candidate, and remove duplicates by JSON equivalence.
- Each definition takes the first candidate for which there is only one wanted schema. A `$ref` to a candidate after the one taken is also rewritten to the name taken.
- When the name of an inner definition changes, the outer schema (the value of its `$ref`) changes, and so does the equivalence check. So repeat until the set of names taken no longer changes (at most 100 times).
- **Consequence**: If the schemas are the same, even different types share one name and become one definition. If the schemas differ, everyone who wanted the short name loses it (everyone is qualified, including the ones in `__main__`).

### 2.3 FastAPI side

- `get_definitions` creates one `GenerateJsonSchema(ref_template="#/components/schemas/{model}")` and passes the inputs of all routes (validation for the request side, serialization for the response side) to `generate_definitions`. Naming and conflict state are shared across the whole app.
- The `model_name_map` created by `get_model_name_map` is **not used for naming** on the v2 path (there is no reference to `model_name_map[`). Definition names are decided only by pydantic's remapping.
- `components.schemas` is sorted by key.
- `Body_{unique_id}`, which embeds several bodies, is created with `create_model`, and its module is `fastapi._compat.v2` (`create_model` takes `__module__` from the caller). The unique id comes from `generate_unique_id` (it replaces `\W` in `{name}{path_format}` with `_` and appends `_{method}`).
- If an operation has a 422 response, `get_openapi_path` puts `ValidationError` and `HTTPValidationError` into the definitions for each path, and `get_openapi` then `update`s the app's definitions with them. An app model with the same name is **overwritten**.
- With `separate_input_output_schemas=False`, all inputs are generated as validation (no `-Input` / `-Output`).

---

## 3. Mapping from Go types to name parts

### 3.1 Types that become definitions (R1)

| Go type | Handling | pydantic equivalent |
|---|---|---|
| Named struct (including instances of generics) | Definition + `$ref` | `BaseModel` / dataclass |
| Type that implements `schema.Enum` | Definition + `$ref` | `Enum` |
| Named slice, array, or map that contains itself (`type Tree map[string]Tree`) | Definition + `$ref`. No title | Recursive `TypeAliasType` |
| Anonymous struct | Expanded in place (§3.5) | No equivalent |
| Named non-struct type (`type Tags []string`, `type Label string`, `type List[T any] []T`) | Expanded in place | Type alias / `NewType` |
| Special types (`time.Time`, `schema.UUID`, `schema.Date`, `netip.Addr`, `url.URL`, and others), types that implement `encoding.TextUnmarshaler` | Expanded in place | Built-in types |
| `*T`, `Opt[T]`, `UnionN[...]` | Expanded in place (`anyOf`) | `Optional` / `Union` |

- Each type has one definition name, and each mode (validation and serialization) gets its own definition. If two schemas are equal, they merge into one name by the rules in §4 (D-026 and D-086).
- A node derived by a field's constraint tag (`min_length:"1"` on `type Tree map[string]Tree`) is a different definition from the original type. Its name candidates are the same as those of the original type, but its schema differs, so it falls back to a numbered name. pydantic does the same: `Annotated[Tree, Field(min_length=1)]` becomes a separate definition with `_{repr(metadata)}` added to the ref, and becomes `__main____Tree__1` and `__main____Tree__2` (Appendix A.2).

### 3.2 The three name parts (`schema.Namer`)

For each type, the generator gets three strings from `schema.Namer` and builds the candidates in §4. The default is `schema.DefaultNamer`.

| Method | Meaning | Value of `DefaultNamer` | pydantic |
|---|---|---|---|
| `Title(t)` | Title of a model or Enum (a model's `title` tag wins if present) | `Page[Item]` (arguments separated by `, `) | `cls.__name__` |
| `ShortName(t)` | Name part for candidates 1 and 2 | `Page[Item]`, `Pair[str,Item]` (top-level arguments separated by `,`, inner ones by `, `) | Short ref |
| `QualifiedName(t)` | Name part for candidates 3 to 6 | `github.com/x/m.Page[github.com/x/m.Item]` | Core ref without the id |

A `Namer` implementation must:

- `ShortName` does not include the package.
- `QualifiedName` should return different strings for different types. Types that return the same string are told apart by occurrence number (§4.3).
- All three must be pure functions that depend only on `*Type` (not on call order or state). The determinism in §5 depends on this.

### 3.3 Type names and packages (R2)

- The **short name** is `reflect.Type.Name()` with the type arguments removed (`Item`, `Page`).
- The **qualified name** is `import path + "." + type name`. After normalization (R7), `github.com/acme/app/models.Item` becomes `github__com_acme_app_models__Item`. This corresponds to pydantic's module-qualified name (`app.models.Item` → `app__models__Item`).
  - Use the whole import path, not the package name (the last element of the import path). Package names are not unique (`internal/v1/user` and `internal/v2/user`).
  - `DefaultNamer.Package` is the function that maps an import path to a short form. The default is the identity mapping. The golden tests map all packages to `__main__` and compare with pydantic.
  - Types in `package main` have the import path `main`, so they become `main__Item` (pydantic gives `__main____Item`).
  - For an import path whose last element contains `.` (`gopkg.in/yaml.v3`), reflect escapes it as `%2e` in the type-argument string. `splitQualified` reverses this.
- **Types declared inside a function** look the same as package-level types in reflect (same import path and name), so the declaring function cannot be told apart. If there are two types with the same name inside functions, their qualified names are also the same, and they are told apart by occurrence number (§4.3). pydantic can tell them apart with `__qualname__` (`f.<locals>.Local`) (§6 D3).
- A **type alias** (`type ItemPage = Page[Item]`) is the original type itself, and its name is `Page_Item_`. A **defined type** (`type ItemPage Page[Item]`) is a new type, and its name is `ItemPage`.

### 3.4 Type arguments (generics, R3)

reflect does not return type arguments as types. So the string from `reflect.Type.Name()` (`Page[github.com/x/m.Item]`) is split by `parseTypeName` into a tree of `TypeName{PkgPath, Name, Args}`, and each argument is mapped to a display equivalent to `display_as_type`.

| Go type argument | Display (`DefaultNamer`) | pydantic equivalent |
|---|---|---|
| `string` | `str` | `str` |
| `bool` | `bool` | `bool` |
| `int`, `int8` to `int64`, `uint` to `uint64` (including `byte` and `rune`) | `int` | `int` |
| `float32`, `float64` | `float` | `float` |
| `any`, `interface{}`, `json.RawMessage` | `Any` | `Any` |
| `[]byte` | `bytes` | `bytes` |
| `[]T` | `list[T]` | `list[T]` |
| `[N]T` (1 ≤ N ≤ 16) | `tuple[T, T, …]` (N items) | `tuple[T, T]` |
| `[0]T`, `[N]T` (N > 16) | `tuple[T, ...]` (to keep names short) | `tuple[T, ...]` |
| `map[K]V` | `dict[K, V]` | `dict[K, V]` |
| `*T` | `Union[T, NoneType]` (if `T` is `UnionN`, flattened to `Union[A, B, NoneType]`) | `Optional[T]` |
| `schema.Union2[A, B]` to `Union8` | `Union[A, B]` | `Union[A, B]` |
| `time.Time` / `time.Duration` | `datetime` / `timedelta` | Same as left |
| `netip.Addr` / `netip.Prefix` | `IPvAnyAddress` / `IPvAnyNetwork` | Same as left |
| `url.URL` | `AnyUrl` | `AnyUrl` |
| `schema.UUID` | `UUID` | `UUID` |
| Other named types (including types from other packages, Enums, and named non-struct types) | Type name (no package). For a generic, recurse by the same rules | The class's `__qualname__` |

- Examples of definition names: `Page[int]` → `Page_int_`, `Page[[]Item]` → `Page_list_Item__`, `Page[*int]` → `Page_Union_int__NoneType__`, `Pair[int, Pair[string, int]]` → `Pair_int_Pair_str__int__`, `Page[Union2[int, string]]` → `Page_Union_int__str__`, `Page[[20]int]` → `Page_tuple_int__________` (each `.` in `...` becomes `__`. Same as pydantic's `Page[tuple[int, ...]]`).
- **In qualified names, named types in type arguments also get the import path** (`m.Page[a.Item]`). pydantic does not (§6 D1). Types that map to built-ins (those that get a Python name in the table above) do not get one.
- Go types whose display maps to one Python type cannot be told apart (`Page[int8]` and `Page[int64]` are both `Page[int]`). If the schemas are equal, they merge into one definition. If they differ (for example when `WithIntegerRanges` is used), they are told apart by occurrence number (§6 D2).
- Display changes that are planned are F1 to F3 in §7 (`Opt[T]`, `Set[T]`, `Date` and others, types inside functions, anonymous structs).

### 3.5 Anonymous structs (R4)

- If a field's type or the root is an anonymous struct, it is not made a definition. Instead `{"type":"object","properties":…}` is written in place. The struct itself gets no title, and the field's title is made from the field name (same rule as pydantic's `_named_required_fields_schema`; `TestJSONSchemaUnnamedStructAndWrappers`).
- Because there is no name, no conflicts occur. An anonymous struct cannot refer to itself, so there is no recursion problem either.
- The display when an anonymous struct is used as a type argument (`Page[struct{ A int }]`) is decided by F3 in §7. The `loc` label of a union is already `struct` ([`union.md`](union.md) §5.5).

### 3.6 Flattening and promotion of embedded structs (R5)

Go embedding corresponds to pydantic inheritance (`class UserIn(UserBase)`).

- **Flattening**: An embedded struct without a json tag (either as a value or as a pointer) has its fields taken in as members of the outer struct (`reflectx.ModelOf`). Only one definition is made, under the name of the outer type. An embedded type does not appear in components unless it is used as a member somewhere else (this matches the golden for FastAPI's `extra_models` tutorial002, where `UserBase` does not appear).
- **Embedding with a json tag** (`Base \`json:"base"\``) is an ordinary member. `Base` becomes a definition and is referenced by `$ref`. Settings are not inherited.
- **Promotion**: An outer field hides a field with the same external name (the json name, compared without regard to case) that was promoted from an embedded struct. As with Go's selector rules, the shallower one wins (`dedupe` in `reflectx`). If two fields at the same depth have the same external name, that is a Build error. (Unlike `encoding/json`, it does not silently drop both.)
- **Inheritance of settings**: The settings of blank fields of an embedded struct (`title`, `description`, `extra`, `examples`, `val_json_bytes` / `ser_json_bytes`) are inherited by the outer struct. Blank fields of the outer struct override them. (pydantic: the child overrides the parent's `model_config`. Only `description` differs: O2 in §7.) If two sibling embedded structs set the same key, that is a Build error even when the values are equal. **Definition names are not inherited**. The definition name is always the outer type's name, and an inherited `title` affects only the title. pydantic also gives `Derived` the definition name `Derived`, and the title `BaseTitle` from the parent (Appendix A.3).
- There are differences from pydantic in the order of fields from embedding and in the inheritance of `description` (O1 and O2 in §7. Outside the scope of naming).

### 3.7 Explicit naming (R6)

**No tag changes a definition name.**

- Reasons:
  - Neither pydantic nor FastAPI lets you set a definition name per model (`title` in `model_config` changes only the title). So the name mapping does not break when the same Go program is moved to FastAPI.
  - The type is the single source of truth (`CLAUDE.md` §3, item 2). To change a name, change the type name or define a defined type (`type ItemPage Page[Item]`).
  - A second source of names would break the premise of conflict resolution (§4) that names are decided by the type. It would also require a separate decision on how conflicting tags are handled.
- The `title` tag of a model (on a blank field) and the `title` returned by `JSONSchemaExtender` change only the title (`TestNamingTitleDoesNotRename`). A field's `title` tag is only attached as a sibling of `$ref` and does not affect the definition.
- To change the rule for the whole app (for example to shorten package qualifiers or add a prefix), replace `schema.Namer` (`schema.WithNamer`). However, at present `core/openapi_gen.go` is fixed to `DefaultNamer`, and there is no way to replace it from `fastapi.App`. Adding an App option adds to the public API, so it is a separate task (F5 in §7).
- Trade-off: If same-named models from different packages (`user.Response` and `order.Response`) are both used, they get long qualified names (`github__com_acme_app_user__Response`). FastAPI does the same (`app__routers__user__Response`). The basic remedy is to change the type name.

### 3.8 Normalization (R7)

`normalizeDefName` is the same as pydantic's `normalize_name` (every character other than `[a-zA-Z0-9.\-_]` becomes `_`, then `.` becomes `__`). Go identifiers can use Unicode letters, but every character other than ASCII letters and digits becomes `_` (`Ítem` → `_tem`). Different types that become equal after normalization are also told apart by the same procedure in §4.

---

## 4. Order of conflict resolution (R8)

### 4.1 Candidates

For type `t` and mode `m` (`Input` / `Output`), with `s = normalize(ShortName(t))`, `q = normalize(QualifiedName(t))`, and `n = occurrence number`, try the following in this order (`newDefName`).

1. `s`
2. `s-m`
3. `q`
4. `q-m`
5. `q__n`
6. `q-m__n` (a provisional name. A `$ref` during generation is written with this, and `Definitions()` rewrites it to the final name)

### 4.2 Selection

`buildRemapping` chooses by the same procedure as pydantic's `from_prioritized_choices`.

1. For every definition candidate, collect the schemas of the definitions that want that candidate, and remove duplicates by canonical form (`canonKey`: JSON equality that ignores object key order. `1` and `1.0` are equal).
2. Each definition takes the first candidate for which only one wanted schema exists.
3. Rewrite references to candidates after the taken name to the taken name, reflect changes in inner definition names in the outer schemas, and go back to 1. Stop when the set of taken names is the same as in the previous round (at most 100 times; same as pydantic's fixed-point check).
4. Definitions that took the same name have equal schemas, so they are output as one definition.

### 4.3 Consequences (all the same as pydantic; measured in Appendix A)

| Situation | Result |
|---|---|
| Used in only one mode | `Item` |
| Used in both modes, schemas are equal | `Item` |
| Used in both modes, schemas differ | `Item-Input` / `Item-Output`. When the inner ones split, the outer ones that refer to them also split |
| Same-named types from different packages, schemas are equal | Merge into one `Item` |
| Same-named types from different packages, schemas differ, same mode | Everyone gets the qualified name (`github__com_x_a__Item`, `github__com_x_b__Item`) |
| Same-named types from different packages, one used only for input and the other only for output | `Item-Input` / `Item-Output` (the candidates with a mode come before the qualified name, so the types are told apart by mode) |
| Same as above, and one of them is used in both modes | `…_a__Item`, `…_b__Item`, `Item-Output` (qualified names are abbreviated. The same schema of b has two names. This reproduces a pydantic quirk as it is) |
| Even the qualified names are the same (same-named types inside functions, type arguments that display the same, recursive containers derived by constraints) | `q__1` and `q__2` in the order they are met (`q-Input__1` and so on if the modes split them) |

### 4.4 Names not made from types

- **`Body_{unique_id}`**: A model that `core/openapi_gen.go` synthesizes when a body is embedded. It is `TypeName{Name: "Body_" + uniqueID}` and has no package. The unique id is the same as FastAPI's `generate_unique_id`.
- **Reserved names `ValidationError` / `HTTPValidationError`**: If an operation has a 422 response, these are **overwritten** with fixed definitions after `Definitions()` (same as FastAPI's `definitions.update`. A reference to an app model with the same name then points to the FastAPI definition).

---

## 5. Determinism guarantees (R9)

| # | Guarantee | Basis |
|---|---|---|
| G1 | From the same program (same routes registered in the same order), components are output byte for byte the same | The generator's state is decided only by the slice in `Add` order and by map references that do not depend on order. `buildRemapping` goes through definitions in the order of `g.order` (a slice), and it does not use the iteration order of a map in the output. The address of `*Type` is used only as a map key, and it is used neither for order nor for names. Finally, sort by key |
| G2 | Apart from numbered names (candidates 5 and 6), definition names do not depend on registration order. They are decided only by the set of inputs and each schema | Candidates 1 to 4 are decided only by the values of `Namer` (pure functions), and the selection is decided only by schema equality |
| G3 | Numbered names are decided by the order in which the generator first meets types with the same qualified name | The order of meeting comes from the order in which routes are resolved (the registration order and the order of `IncludeRouter`), the order of inputs within a route (`plan` in `core/openapi_gen.go`: parameters, then body, then responses, then callbacks), and the declaration order of struct fields. All of these are decided by the program. This differs from FastAPI's order (`get_fields_from_routes`: callbacks of all routes, then bodies of all routes, then responses of all routes, then parameters of all routes) (F7 in §7) |
| G4 | Names do not depend on goroutine scheduling or on the state of the `Compile` cache | Named structs and Enums become one `*Type` per `reflect.Type` in the `Compile` cache. (Only unions with an invalid discriminator mark and the containers that wrap them are not cached, and they have no name.) Even if the same type became two nodes, their schemas are equal, so they merge into the same name. The generator is used once and then discarded for each generation |

- `TestNamingIsDeterministic` checks G1 and G2. `TestNamingOccurrenceFollowsFirstUse` checks G3.
- **Names are not decided locally**: The definition name of a model depends on the other models in the app. For example, if you add a route that uses a same-named type from another package, the existing `Item` changes to a qualified name. FastAPI does the same. An app that wants stable names should make model names unique within the app.
- To reduce the cases that fall back to numbered names, qualified names include the packages of type arguments (§6 D1). The remaining cases are same-named types inside functions (common in tests), type arguments that display the same (§6 D2), and recursive containers derived by constraints (same as pydantic).

---

## 6. Intentional differences from pydantic and FastAPI

| # | Difference | Reason | When it appears |
|---|---|---|---|
| D1 | In qualified names, named types in type arguments also get the import path (`m.Page[a.Item]`). pydantic does not add it. It gives `Page[a.Item]` and `Page[b.Item]` the suffixes `__1` and `__2` in the order they are met | So that names do not depend on registration order (G2) | When instances of same-named generics that differ only in the package of their type argument appear in the same app with different schemas |
| D2 | Go types that map to one Python type (fixed-width integers, `float32` / `float64`, arrays of length 0 and of length 17 or more, `any` and `json.RawMessage`) are not told apart in the display of type arguments | To match the names of the same model written in pydantic (`Page[int]`) | They fall back to numbers only when the schemas differ (for example `Page[int8]` and `Page[int64]` with `WithIntegerRanges`) |
| D3 | Types inside a function cannot be told apart by the declaring function (pydantic uses `f.<locals>.Local`) | reflect does not return the declaring function | When same-named types inside functions appear in the same app (they fall back to numbers) |
| D4 | The qualified name uses the Go import path, not a Python module (the `main` package gives `main__Item`, pydantic gives `__main____Item`) | Difference between the Go and Python languages | When the qualified name is used |

D1 was recorded in `docs/compat.md` §4.25 in P1-07. The provisional label there is to be changed to decided (F6 in §7).

---

## 7. Differences from the existing implementation (fixes)

The framework of the rules (candidates, remapping, normalization, types that become definitions, embedding, and title) is already implemented, and the golden files and `schema/jsonschema_naming_test.go` confirm it. The following small differences remain. Except for F7, no structural change is needed. (F7 requires `plan` in `core/openapi_gen.go` to be split into two steps: collect the inputs, then `Add` them in FastAPI's order.)

### 7.1 Naming fixes (implemented in separate tasks)

| # | Current state | Proposed fix | pydantic / FastAPI equivalent (Appendix A) |
|---|---|---|---|
| F1 | As type arguments, `schema.Opt[int]` shows as `Opt[int]`, `schema.Set[int]` as `Set[int]`, `schema.Date` as `Date`, `schema.TimeOfDay` as `TimeOfDay`, `schema.Email` as `Email`, `schema.HTTPURL` as `HTTPURL`, `schema.AnyURL` as `AnyURL`, and `**int` as `Union[Union[int, NoneType], NoneType]` | Fix `displayTypeName`: `Opt[T]` → `Union[T, NoneType]` (flatten `UnionN` as for `*T`), `Set[T]` → `set[T]`, `Date` → `date`, `TimeOfDay` → `time`, `Email` → `EmailStr`, `HTTPURL` → `HttpUrl`, `AnyURL` → `AnyUrl`. When pointers or options are nested, merge them into one `NoneType` | `Page[Optional[int]]` → `Page_Union_int__NoneType__`, `Page[set[int]]` → `Page_set_int__`, `Page[date]` → `Page_date_`, `Page[time]` → `Page_time_` |
| F2 | When a type inside a function is used as a type argument, the `·N` suffix of the reflect string is output as it is (`Page[local·196]` → `Page_local_196_`). N changes with the declaration position | In `Title` and `ShortName`, remove `·N` (`Page[local]` → `Page_local_`). Keep it in `QualifiedName` (it tells apart different types) | Definition name `Page_Local_` (title `Page[f.<locals>.Local]`) |
| F3 | When an anonymous struct (or a type literal) is used as a type argument, the literal string including its tags is output as it is (`Page[struct { A int "json:\"a\"" }]`). If a tag has a bracket with no match, splitting the type arguments fails, and the raw string including the import path becomes the name | In `Title` and `ShortName`, display `struct` (same as union labels). Keep the literal in `QualifiedName`. `splitTypeArgs` does not count brackets and commas inside quotes | No equivalent |
| F4 | The synthesized `Body_` model has no package, so routes with duplicate unique ids become `Body_x__1` / `Body_x__2` | Give `TypeName` in `core/openapi_gen.go` `PkgPath: "fastapi._compat.v2"` (confirmed by measurement that it becomes `fastapi___compat__v2__Body_x__1`) | `fastapi___compat__v2__Body_x__1` / `__2` |
| F7 | `core/openapi_gen.go` passes inputs to `SchemaGenerator` route by route, in the order parameters → body → responses → callbacks | `Add` them in the same order as FastAPI's `get_fields_from_routes` (callbacks of all routes → body → responses → parameters). This affects only numbered names (G3). Priority is low. (Numbers are assigned only for duplicate unique ids from F4, and for recursive containers derived by constraints that span routes. The numbers for types inside functions already do not match FastAPI because of D3.) | `fa:openapi/utils.py:get_fields_from_routes` (line 543) |

F1 to F3 also affect the `loc` labels of unions (`goTypeLabel` uses `DefaultNamer{}.Title`). Labels always use `DefaultNamer`, so they are not affected by replacing `Namer` for OpenAPI (because they are part of validation behavior).

### 7.2 Following up on the public API and documents

- **F5**: An option to replace `schema.Namer` (or `DefaultNamer.Package`) from `fastapi.App` (working name `WithSchemaNamer`). It adds to the public API, so the user is asked to confirm when work starts. The rules of P1-14 hold without it.
- **F6**: Remove the "provisional" label from documents and comments, and refer to this document. These are: the `$defs` names section of `docs/design/api.md` §4.4; the "`$defs` names" entry of `docs/compat.md` §4.25; the doc comments of `Namer` and `DefaultNamer` in `schema/jsonschema_namer.go` ("provisional"); and the "(planned)" label in the document list in `docs/design/doc-structure.md`. Also, the "rewriting `$ref`" entry of `docs/compat.md` §4.25 is out of date (the `remapRefs` in the implementation rewrites any string equal to the ref, as pydantic does), so fix it.

### 7.3 Out-of-scope observations (not naming, but differences from pydantic found during the research)

- **O1**: When a field promoted from an embedded struct is hidden by an outer field with the same name, Go puts the property at the position of the outer field (the order of `encoding/json`). pydantic keeps the overridden field at the parent's position (`class Shadow(Base): id: str` → `["id", "note"]`; Appendix A.3). This appears in the order of `properties` in JSON Schema and in the key order of response JSON.
- **O2**: The `description` of a blank field is inherited through embedding. pydantic's description comes from the docstring and is not inherited by subclasses (`title` and `json_schema_extra` are inherited; Appendix A.3).

---

## 8. Relation to other generated artifacts

- **`loc` labels of unions**: For models, `DefaultNamer{}.Title` (`Page[Item]`). [`union.md`](union.md) §5.5.
- **GraphQL (P10-01) and protobuf (P11-01)**: Type names may start from `ShortName` in this document. However, each design decides its own character rules (GraphQL names are `[_A-Za-z][_0-9A-Za-z]*`, so `-Input` cannot be used; protobuf message names) and its own conflict rules. Do not reuse JSON Schema definition names as they are.

---

## 9. Tests

`schema/jsonschema_naming_test.go` (added in P1-14):

| Test | Rule checked |
|---|---|
| `TestNamingOfNamedAndGenericTypes` | R2 and R3 (type names, generics, display of `*T`, `map`, `UnionN`, and long arrays, aliases and defined types, Enum), checked by the final definition names and titles from the generator |
| `TestNamingWhatIsADefinition` | R1 and R4 (anonymous structs, named non-struct types are expanded in place, recursive containers are definitions without a title) |
| `TestNamingEmbeddedStructs` | R5 (flattening, embedding of pointers, tagged embedding is a reference, inheritance of title, outer fields hide promoted ones) |
| `TestNamingTitleDoesNotRename` | R6 (the `title` tag and the title from `JSONSchemaExtender` do not change definition names) |
| `TestNamingSameNameInTwoPackages` | R8 (same name in different packages: a short name if alone, qualified names if the schemas differ, merge if equal, `-Input` / `-Output` by mode, qualification of generic type arguments, `DefaultNamer.Package`) |
| `TestNamingOccurrenceFollowsFirstUse` | G3 (numbers follow the order of first meeting) |
| `TestNamingConstrainedRecursiveContainer` | §3.1 (a recursive container derived by constraints is a separate numbered definition, same as pydantic) |
| `TestNamingIsDeterministic` | G1 and G2 (the definition names and the bytes of definitions are the same when the input order is changed in 14 ways. Definitions are sorted) |

The existing golden files that check byte-level agreement with pydantic (`generics_many`, `collision`, `collision_modes`, and others in `jsonschema_golden.json.gz`, and `union_golden_jsonschema.json.gz`), and `TestDefaultNamer`, `TestNormalizeDefName`, `TestQualifiedNameQualifiesTypeArguments`, and `TestSameNameTypesAreQualified`, which check the strings of `Namer`, remain valid as they are. Tasks that implement F1 to F4 add tests that use the values in Appendix A.1 and A.4 as expected values.

---

## 10. Proposed additions to the decision log

- **D-xxx (P1-14)**: Definition names for JSON Schema and OpenAPI are decided by rules that port pydantic 2.14.4's `get_defs_ref` and remapping as they are (this document §1 to §5). The name parts are `schema.Namer` (`Title` / `ShortName` / `QualifiedName`). The default `DefaultNamer` uses type names and Python-style display of type arguments (`Page[Item]` → `Page_Item_`), and uses the import path for qualification. Only named structs, Enums, and recursive named containers become definitions. Anonymous structs and named non-struct types are expanded. Embedding is flattened as inheritance, and definition names are not inherited. No tag changes a definition name (`title` changes only the title). The differences from pydantic are limited to D1 to D4 in §6, such as qualifying type arguments in qualified names (so that names do not depend on registration order). Reasons: compatibility of observable OpenAPI output (§3, item 1), and the type as the single source of truth (§3, item 2).
- Implementation task proposal (`agent: impl`): F1 to F4 in §7 (display fixes and the package of `Body_`). Tests use Appendix A.1 and A.4 as expected values. F7 (matching the input order of `SchemaGenerator` to FastAPI) has low priority, so it can go to the backlog.
- Documentation task proposal (`agent: docs`): F6 in §7 (remove the "provisional" labels from the comments in api.md, compat.md, and `jsonschema_namer.go`, and fix the `$ref` rewriting entry in compat.md).
- To be considered (public API that needs user confirmation): F5 (an option to replace `Namer` from App).
- Backlog proposal: O1 in §7.3 (order when a promoted field is hidden) and O2 (inheritance of `description`).

---

## Appendix A. Measurements (pydantic 2.14.4, FastAPI 0.168.4, `compat/python/.venv`)

All of these are results of `GenerateJsonSchema(ref_template="#/components/schemas/{model}").generate_definitions(...)`.

### A.1 Conflicts and modes

| Input | Definition name |
|---|---|
| `moda.Item` (validation), `modb.Item` (serialization), schemas differ | `Item-Input`, `Item-Output` |
| `moda.Item` (V), `modb.Item` (V), `modb.Item` (S) | `moda__Item`, `modb__Item`, `Item-Output` |
| `moda.Same`, `modb.Same`, schemas are equal | `Same` (one) |
| Two `create_model("Body_x", __module__="fastapi._compat.v2", ...)`, schemas differ | `fastapi___compat__v2__Body_x__1`, `fastapi___compat__v2__Body_x__2` |

### A.2 Recursive type alias with constraints

When `Tree = TypeAliasType("Tree", "dict[str, Tree]")` is used as `a: Tree` and `b: Annotated[Tree, Field(min_length=1)]`, the names are `__main____Tree__1` and `__main____Tree__2` (neither has a title).

### A.3 Inheritance

- `Derived`, which inherits from `Base` (`model_config = ConfigDict(title="BaseTitle", json_schema_extra={"examples": [...]})`, with a docstring), has the definition name `Derived`, the title `BaseTitle`, and inherits `examples`. It does not inherit `description` (the docstring).
- The order of `properties` for `class Shadow(Base): id: str` (`Base` has `id: int` and `note: str`) is `["id", "note"]`.

### A.4 Display of type arguments

| Python | Definition name | title |
|---|---|---|
| `Page[Optional[int]]` | `Page_Union_int__NoneType__` | `Page[Union[int, NoneType]]` |
| `Page[set[int]]` | `Page_set_int__` | `Page[set[int]]` |
| `Page[date]` | `Page_date_` | `Page[date]` |
| `Page[time]` | `Page_time_` | `Page[time]` |
| `Page[tuple[int, ...]]` | `Page_tuple_int__________` | `Page[tuple[int, ...]]` |
| `Page[Local]` (`Local` is a class inside function `f`) | `Page_Local_` | `Page[f.<locals>.Local]` |
