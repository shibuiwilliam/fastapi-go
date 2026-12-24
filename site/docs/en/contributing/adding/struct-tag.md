# Adding a Struct Tag

This page explains how to add a struct tag, or change what one means. Tags are how users declare inputs, constraints, and documentation, so they are part of the public API. A change touches the tag parser, the code that uses the tag, the vet tool, and the documentation, and all of them must agree.

## Tag rules { #tag-rules }

Keep a new tag within these rules, which the existing tags follow.

- **One source tag for each field.** A field of an input struct has at most one of `path`, `query`, `header`, `cookie`, `body`, `form`, `file`, `depends`, and `security`. The other tags describe that field. A constraint or a description on a field without a source tag is an error.
- **Constraint and metadata tags** work on parameters and on body models alike: the numeric and length limits, `pattern`, `enum`, `default`, `required`, `title`, `description`, `examples`, `deprecated`, and `hidden`. Each has a FastAPI or Pydantic counterpart, and the tag name is the name of that argument where Go allows it.
- **Model settings** go on a blank field of the struct (`_ struct{}`), as in `extra:"forbid"`, because Go has no `model_config`.
- **Boolean tags** are true for `""` and `"true"`, false for `"false"`, and an error for any other value.
- **Mistakes are definition errors.** A malformed tag, a duplicate key, an unknown option, a value that does not fit, and a tag that does not fit the field type are reported together by `Build`, before the app serves a request. A key that is close to a known key is an error with a suggestion, so a misspelled constraint never disappears silently. Keys that other libraries use (`json`, `yaml`, `db`, `validate`) are ignored.

A new tag needs a counterpart in FastAPI or Pydantic, or a clear reason that it has none. Open an issue first; see [Adding Public API](public-api.md), because the tag syntax is part of the stable API.

## Where tags are parsed { #where-tags-are-parsed }

The parser lives in `internal/reflectx`. It runs at registration and `Build` time and never on the request path. The package has a strict lexer for struct tags that, unlike `reflect.StructTag`, reports malformed input and duplicate keys. It also has the parsers for the source tags, the constraint tags, the defaults, the documentation tags, and the model settings, and the code that finds misspelled keys.

The parsed tags then go to other layers:

- `schema` checks that a constraint fits the type, builds the validator, and writes the JSON Schema.
- `internal/params` builds the plan that binds a request to the fields.
- `core` registers the routes and puts the result into OpenAPI.

Add the parsing in `internal/reflectx` first, and write its tests before the rest. The existing tests in that package list the shapes to cover: well-formed and malformed values, duplicates, and combinations that must be rejected.

## Keep the vet tool in sync { #keep-fastapi-go-vet-in-sync }

`fastapi-go-vet` is a static analyzer that finds tag mistakes when you run `go vet`, before the program runs. It is a separate Go module in `cmd/fastapi-go-vet`, because it needs `golang.org/x/tools`. For that reason it does not import the framework's internal packages. It has its own copy of the tag rules instead.

This means that adding a tag is not finished when the framework accepts it. If the analyzer does not know the tag, it either reports a false error for a good tag or misses a mistake. Update the analyzer in the same pull request:

1. Teach the analyzer the new tag and its rules, in `cmd/fastapi-go-vet/analyzer`.
2. Add cases to the analyzer's test data, with a `// want` comment on each line that must be reported and none on a line that must not.
3. Add the combinations to the sync test. It runs about ninety tag and type combinations through the analyzer and through the framework's own analysis, and fails when one reports a mistake and the other does not. This test is what keeps the two copies equal.
4. Run the module's checks. They are not part of `go test ./...` of the root module:

    ```sh
    make vet-module
    ```

The analyzer reports only what it is sure about, so a type that it cannot classify (an interface, a type with `UnmarshalText`) gets no diagnostic. When in doubt, do not report. The design of the analyzer is in the [vet design](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/vet.md) (Japanese).

## Compatibility { #compatibility }

FastAPI declares the same information in Python function signatures, so tags are partly a Go form and partly a difference. The input checks of FastAPI Go are stricter than FastAPI's, for example for unknown tag keys, so a mistake is found when the app starts, not in production. If your tag behaves differently from the FastAPI argument that it replaces, describe the difference under "Compatibility notes" in the pull request. A maintainer records it. The page [Compatibility differences](../../compatibility/differences.md) lists what users see.

The status codes and the 422 bodies that a constraint produces must match FastAPI exactly. Take the expected errors from Pydantic, as described in [Adding a Schema Type](schema-type.md).

## Documentation { #documentation }

Update these in the same pull request:

- The [struct tag reference](../../reference/struct-tags.md). It has a table for each kind of tag.
- The tutorial page that teaches the feature, with an example in `examples/` that has a test.
- The godoc of the code that uses the tag.

## Where the rules live { #where-the-rules-live }

- [API design: the struct tags](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/api.md) (Japanese)
- [Design of the vet analyzer](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/vet.md) (Japanese)
- [Compatibility record](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/compat.md) (Japanese)
