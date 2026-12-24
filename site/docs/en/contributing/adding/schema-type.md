# Adding a Schema Type

This page explains how to add a type to the `schema` package: a type that FastAPI users get from Pydantic, such as `UUID`, `Date`, or `Email`. The package turns Go types into validators, serializers, and JSON Schema, and it reproduces the error messages of Pydantic. A new type must do all of that the way Pydantic does.

## Before you start { #before-you-start }

First decide whether the type belongs in `schema`. An application can already make its own type: implement `Validate() error` for a check after decoding, `encoding.TextUnmarshaler` to build a value from a string, `schema.Enum` for an enumeration, and `schema.JSONSchemaer` or `schema.JSONSchemaExtender` for the JSON Schema. Add a type to `schema` only when Pydantic has the type and FastAPI users expect it, and the hooks cannot reproduce its errors.

Then read the reference implementation, not a summary:

- The source and the tests of Pydantic and pydantic-core in `.ref/pydantic` and `.ref/pydantic-core` (`make ref` fetches them). They decide the error `type`, the message `msg`, the `ctx`, the `input`, and the JSON Schema.
- The research notes in the [Pydantic reference notes](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/reference/pydantic.md) (Japanese). The first section lists which parts to read for each kind of work. The notes are a convenience; confirm each detail in the source.

Open an issue before you write the code. A new type adds to the public API; see [Adding Public API](public-api.md).

## Decoding and validation { #decoding-and-validation }

A request value reaches a type in two ways: as part of a JSON body, and as text from the path, the query, a header, a cookie, or a form. Both must give the result and the errors that Pydantic gives for the same input.

- Compile the type in `schema` so that the type model knows it. The model drives the decoder, the validator, the serializer, and the JSON Schema generator.
- Write the conversion from JSON values and from strings. Pydantic's lax mode is what FastAPI uses, so the string `"5"` is a valid integer and `"true"` a valid boolean. The existing conversions are in the `lax*.go` files, and the JSON decoder is in the `decode*.go` files.
- Reproduce the validation of constraints (`gt`, `min_length`, `pattern`, and so on) for the type, and reject the constraints that do not apply to it, as Pydantic does.
- Write the encoder, so that the response comes out as Pydantic writes it.

A type that the framework accepts in a request must also work in a response model and in a `TypeAdapter`.

## Error messages { #error-messages }

The error `type`, the `msg` template, and the order of the `ctx` keys come from one table in `schema/messages_table.go`. A script generates it from `pydantic_core.list_all_errors()`, so it is not edited by hand. If your type needs an error that the table does not have, check whether Pydantic raises it from its Python layer, and add it the way the existing entries of that kind are added.

Do not write a message in the code that decodes the type. Ask the table for it. This keeps the wording in one place, and the wording is part of the compatibility promise: the `detail` array of a 422 response must be identical to FastAPI's. A change to the pinned Pydantic version can change a message, and the table is regenerated then.

## JSON Schema { #json-schema }

The JSON Schema of the type must equal what Pydantic generates, in the same keys and the same order, because it ends up in `openapi.json`. Check the validation mode and the serialization mode separately. They differ for few types, but a type that differs gets the suffixes `-Input` and `-Output` in the component names.

The names of definitions follow a fixed mapping from Go type names; see the [naming rules for definitions](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/schema-naming.md) (Japanese). A type that becomes a definition needs a name under those rules.

## Tests { #tests }

The expected values come from running Pydantic, not from your reading of it.

1. Add the type to the golden generator that matches the area (`schema/testdata/gen_*_golden.py`). The docstring of each script says how to run it with uv and which Pydantic version it needs. The output is a gzip file that the Go test reads.
2. Write the Go test against the golden file: a corpus of inputs for the type, the value or the list of errors for each, what the serializer writes, and the JSON Schema. The existing `*_golden_test.go` files show the form.
3. Add a fuzz test for a type that parses text, and run it. See [Fuzzing, Race Detection, and synctest](../testing/fuzz-race-synctest.md).
4. For a union, read the union design first. It decides how members are matched and how the errors name them.

Run the package tests, and then everything:

```sh
go test -race -count=1 ./schema/...
make verify
```

## Where the rules live { #where-the-rules-live }

- [Pydantic reference notes](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/reference/pydantic.md) (Japanese)
- [Naming rules for JSON Schema definitions](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/schema-naming.md) (Japanese)
- [Union design](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/union.md) (Japanese)
- [API design: the schema package](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/api.md) (Japanese)
- [Package documentation of `schema`](https://github.com/shibuiwilliam/fastapi-go/blob/main/schema/doc.go)
