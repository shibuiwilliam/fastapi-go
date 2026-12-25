# Design of the `fastapi-go vet` analyzer (P12-03)

- **Status**: implemented (`cmd/fastapi-go-vet/`). Follows decision D-093.
- **Scope**: a `go/analysis` analyzer that statically checks input struct tags and route registrations (`fastapi.Get` and similar) before `Build()` runs.
- **Correspondence to FastAPI**: there is no corresponding feature. In FastAPI the same mistakes become Python exceptions or assertions at import time. In Go they can be found at the time of `go vet`.

## 1. Placement and usage

- **Separate module**: `cmd/fastapi-go-vet/` has its own `go.mod` (because it needs `golang.org/x/tools`. Nothing is added to the root `go.mod`. `replace github.com/shibuiwilliam/fastapi-go => ../..`). `golang.org/x/tools` is pinned to a version released more than 14 days ago (v0.49.0, go 1.25).
- **Structure**:
  - `analyzer/` (`analyzer.Analyzer`): the analyzer body. Other drivers (such as a golangci-lint plugin) can also use it.
  - `main.go`: `singlechecker.Main`. Works both standalone and with `go vet -vettool=`.
- **Usage**:
  ```sh
  go build -o bin/fastapi-go-vet ./cmd/fastapi-go-vet   # inside cmd/fastapi-go-vet
  fastapi-go-vet ./...                                   # standalone
  go vet -vettool=$(pwd)/bin/fastapi-go-vet ./...        # together with go vet
  ```
- **Flags**: `-root` (the import path of the fastapi-go module. The default is `github.com/shibuiwilliam/fastapi-go`).
- **Target packages**: only packages that import fastapi-go (the root or packages below it) are checked. The framework's own packages are not checked.

## 2. What is detected

The position of a diagnostic is the tag literal of the field for tag checks, and the registration call for route checks.

| Category | Example | Source of the rule |
|---|---|---|
| Tag typo | `maxlength`, `gte`, `item_gt`, `quer`, `descripton` | `checkTypos` in `internal/reflectx` (edit distance 2; 1 for short keys; a prefix of 4 or more characters). Keys of other libraries (`db`, `validate`, `xml`, `pb`, and others) are not reported |
| Source tags | more than one source tag on one field; unknown options (`query:"a,embed"`, `file:"f,required"`, `depends:"nocach"`); values of `scope=` and `max_concurrency=` | `reflectx.parseSourceTag` |
| Wrong values | non-numeric `gt`; negative length; a `pattern` that does not compile; a non-boolean value for a boolean tag; `examples` that is not a JSON array; `required` combined with `default`; the value of `union_mode`; an `enum` that is empty, has invalid escapes, or has duplicates | `reflectx.ParseFieldTags`, `schema.parseLiteral` |
| Constraint type mismatch | `min_length` / `max_length` / `pattern` (string-only) on numbers; `gt` family on strings, bools, or slices; `items_*` on scalars; `enum` combined with other constraints; decimal bounds on integers (`ge:"1.5"`); `min_length` > `max_length`; `enum` members that do not match the type | `schema.checkConstraints` (pydantic's `constraint_schema_pairings`), `buildIntPlan` |
| `enum` on string sources | `enum` on integer, float, or bool fields in `path` / `query` / `header` / `cookie` / `form` (the value is text, so it always gives `literal_error`) | `schema.LiteralNeverMatchesString`, api.md §4.2 |
| path parameters | a `path` field whose name is not in the `{...}` of the registered path; `query` / `form` / `file` / `body` fields with the same name as a `{...}` (FastAPI's assertion); `path` with a pointer, `Opt`, `default`, or a struct | `core/route_params.go`, `reflectx.newField` |
| `pb` tags | number outside 1 to 536870911; reserved range (19000 to 19999); not a number; duplicated within the same struct; `pb` on only some fields; no `pb` at all in the input or output struct of a gRPC registration (such as `grpcx.Unary`) | `docs/design/grpc.md` §9 (provisional. See §5) |

### 2.1 Scope of the path parameter check

- It looks only at calls whose path is a **constant** (including concatenations of constant expressions), such as `fastapi.Get(app, "/items/{item_id}", h)`. The input struct type is taken from the type argument `In` of the call.
- The name is the `name` in `path:"name"`. If it is omitted, it is derived from the field name by the same rule as `reflectx.SnakeCase` (`ItemID` → `item_id`). Embedded structs without tags are expanded. `path` inside dependencies (`depends`) is not checked (a dependency may be used by several routes).
- "`path` field has no `{...}`" is reported **only when the registration target is `*App`**. `*APIRouter` and `Registrar` add a prefix, so the full path cannot be known statically. "`query` and similar have the same name as a `{...}`" does not change with a prefix, so it is reported for any registration target.
- A `{...}` in the path with no matching `path` field is not an error (FastAPI also allows it).

## 3. Policy to avoid false positives

Report only what can be confirmed.

- **Type classification** is done only for **built-in types and unnamed containers**, and for named types of the own package and external packages whose methods do not affect the result. The following are not classified (no diagnostic is produced):
  - Standard library types (except `time.Time` and `time.Duration`) and framework types (`Date`, `Email`, `UnionN`, and others).
  - Named types that have `UnmarshalText` or `EnumValues` (text types and enum types are treated by schema as a different kind).
  - Interfaces and type parameters.
- Pointers and `Opt[T]` are transparent, and the type inside them is examined (constraints apply to the value's type).
- Syntax errors reported by `go vet`'s `structtag` are not reported. Only duplicate keys are reported (because `structtag` checks only json and xml).
- Paths that are not strings, paths with a prefix, and anything else that is not statically known are not checked.
- The Go-side rules for determining types are those of `checkConstraints`: `min_length` / `max_length` have no effect on arrays (only on slices, maps, `[]byte`, and strings).

## 4. Keeping the rules in sync

The interpretation of tags does not rely on the public API of the route. The analyzer keeps the same rules as `internal/reflectx` in its own code (D-093). The analyzer does not import `internal/`. Instead, **tests keep them in sync**.

- `analyzer/sync_test.go`: for about 90 combinations of tags and types, it checks that whether the analyzer reports matches whether `params.DependantOf` returns an error (run-time parsing of the input struct, including the checks of `reflectx` and `schema`).
- `analyzer/sync_names_test.go`: checks that `snakeCase` matches `reflectx.SnakeCase`, and that `placeholders` matches `Pattern.ParamNames` of `internal/routing`.
- Importing `internal/` is allowed for import paths under the `…/fastapi-go/` rule, so only this test can import them. If the runtime rules change, this test fails.

The main tests are `analysistest` (positive and negative cases with `// want` comments in `analyzer/testdata/src/`: `tags`, `paths`, `clean`, `noimport`, `pbtags`, `pbgrpc`), and `main_test.go`, which actually builds the command and runs it both standalone and with `go vet -vettool=` (skipped with `-short`). What is in `testdata/src/github.com/shibuiwilliam/fastapi-go/` is a **stub** of the framework that has only the shapes the analyzer looks at.

## 5. Provisional parts and the future

- **The `pb` rules are provisional.** Code-first gRPC (P11) is not yet implemented. The following points are assumed based on `grpc.md`. When P11 is settled, fix `analyzer/structs.go` (`pbTagError`, `pbCandidate`) and `analyzer/routes.go` (`grpcFuncs`).
  - The tag is `pb:"N"` (the first element is the number. Later options are not checked).
  - The mark to exclude a field is `pb:"-"` (fields with `json:"-"` are also excluded).
  - The registration functions are `Unary`, `ServerStream`, `ClientStream`, and `Bidi` in the `grpcx` package (the input and output types are traced from the type arguments of the call).
  - Fields with `depends` / `security` / `metadata` tags, and framework-injected types (such as `*Request`), are not message fields.
  - A struct declared in another package cannot be checked at that location (it is reported as a struct with `pb` on only some fields when that package is checked).
- Not checked: whether `default` values fit the type, the `format` value, tagged unions, `path` inside dependency structs, and the complete path including the `APIRouter` prefix (if a constant prefix is tracked, "`path` has no `{...}`" could also be reported for registrations to `*APIRouter`).
- Adding it to the root `Makefile` or CI (for example `make vet-fastapi`) is done by the orchestrator. The `vet` subcommand of `cmd/fastapi-go` (P12-02) calls this binary (D-093).
