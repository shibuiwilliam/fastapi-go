# Schema and Validation

This page explains the `schema` package, which does for FastAPI Go what Pydantic does for FastAPI. It covers how struct tags become plans, where the 422 messages come from, and how a JSON body is decoded. Read it before you change validation, conversion, or the JSON Schema output.

## Role of schema { #role-of-schema }

The `schema` package is the Pydantic counterpart. It validates input, converts types, serializes output, and generates JSON Schema. It is a public package that you can also use alone, and it does not import `core` or the root package.

It provides these parts:

- The model of a Go type, compiled once: `schema.Compile` and `schema.CompileField`.
- Converters from a string, for path, query, header, cookie, and form values, and a JSON decoder.
- The constraint checks, the `Validate() error` hook, and the error types.
- Serializers for output, and the JSON Schema generator.
- Value types that Go does not have, such as `Opt[T]` (unset, null, or set), `Set[T]`, `Date`, `TimeOfDay`, `Email`, `HTTPURL`, and the union types `Union2` to `Union8`.

The root package re-exports the names that users need. `schema` also has helper functions for the extension packages, such as GraphQL and gRPC. These helpers are marked as unstable. See [Stability](#stability).

Serialization has three routes, as in FastAPI's `serialize_response`. The route depends on whether the handler has a response model and whether you named a response class. The routes write floats differently: one uses the pydantic-core form, and two use the Python `repr` form. Check the godoc of `AppendJSON` and `AppendJSONable` before you change one of them.

## Tags and plans { #tags-and-plans }

The tags of an input struct, such as `query:"q"` or `ge:"1"`, are read at startup. `internal/reflectx` parses the tags and the names, and it builds the plan of each field. `schema.Compile` turns a type into a model and caches it by its `reflect.Type`, so a lookup after the first is free of locks and of allocations. `schema.CompileField` compiles one field of an input struct, with its source (path, query, and so on), its constraints, and its metadata.

Decoders, encoders, and schema fragments are built from the model in stages. A recursive type points to itself while it is being built, and the finished result is always complete.

A tag that makes no sense is a definition error, found at compile time. A constraint on the wrong type, for example a bound that is not an integer on an integer field, or a pattern that does not compile, is reported as a `CompileError` that names the member. This follows the fail-fast rule in [Build and startup](build.md#errors-are-collected).

The same constraint code runs in both places where a value comes in. A JSON value goes through the decoder, and a string from a path or a query goes through the string converter. The error carries the original input, and the checks run in the same order as in pydantic-core. A default value is converted but not checked, as in Pydantic's default.

## Error types and messages { #error-types-and-messages }

A 422 response is `{"detail": [...]}`. Each item has the keys `type`, `loc`, `msg`, and `input`, and `ctx` when the error has one. Each item must match FastAPI exactly.

The `type` and `msg` strings reproduce the wording of pydantic-core, including the keys of `ctx`. One table in `schema/` holds all the messages. The package does not scatter message strings over the code. The table was checked against golden files that were made by running the real Pydantic.

When you change a message, a type, or a constraint, open the source of pydantic-core and check it first. `make ref` fetches the reference sources into `.ref/`. Do not write a message from memory. A change that you cannot trace to the reference implementation needs a record in the [intentional differences](../../compatibility/differences.md), and the way to prove a change with a golden file is in [Compatibility tests](../testing/compat.md).

The research notes on how Pydantic builds errors, messages, and JSON Schema are in the [Pydantic reference notes](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/reference/pydantic.md) (Japanese). They include a map from each task to the sections to read.

## Decoding JSON bodies { #decoding-json-bodies }

A JSON body is decoded in two steps. The first is an optimistic single pass. The decoder reads the text and writes the values straight into the input struct. When the body is accepted, that is the whole work, and the body is never built as a tree of generic values.

When the single pass cannot accept the body, it returns false and leaves the destination unchanged. A body can fail because of a bad type, a violated constraint, or invalid JSON. The route then takes the tree path, which parses the same text, converts and validates each value, and collects every error. That path produces the 422.

```mermaid
flowchart LR
    B["JSON body"] --> D["Single-pass decode into the struct"]
    D -->|"accepted"| OK["Input struct is filled"]
    D -->|"not accepted, struct unchanged"| T["Tree path: parse, convert, validate"]
    T -->|"no errors"| OK
    T -->|"errors"| E["422 detail"]
```

The 422 is the same on both routes, because the single pass never produces an error of its own. If you change either route, a test must show that the 422 for the same document is unchanged. The lazy parse of the body is guarded, because branches of a parallel dependency resolution can share it.

## JSON Schema and names { #json-schema-and-names }

The generator produces the schema for the OpenAPI components. Two rules matter most when you add a type:

- Only a named struct, an enum, and a named container that contains itself become a definition. Other types are written in place. An anonymous struct is always in place.
- A definition name follows Pydantic's normalization. A generic type such as `Page[Item]` becomes `Page_Item_`. Embedded structs without a tag are flattened, like inheritance.

The model of a type can differ between input and output. The generator gives the same name to a model that is used in both modes with the same schema. It splits the name into `-Input` and `-Output` only when the model is used in both modes and the schemas differ.

The full naming rules are in the [naming rules of schema](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/schema-naming.md) (Japanese). The union types, their smart matching, and the discriminator are in the [union design](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/union.md) (Japanese). [OpenAPI generation](openapi.md) shows where these schemas are used. To add a new type, see [Adding a schema type](../adding/schema-type.md).

## Stability { #stability }

Most identifiers of `schema` are on the stable track: they do not break in a patch release, and a break in a minor release goes through a deprecation first. The engine API is the exception. An identifier whose godoc starts with `Unstable:` may change in any v0.x minor release. The project keeps these identifiers in `schema` and does not move them into `internal/`. Do not use an unstable identifier in a user-facing example.

The message wording that reproduces pydantic-core follows the version of Pydantic that the project tracks. It can change when that version moves up.

## Where the rules live { #where-the-rules-live }

- [The `schema` package, the tags, and the stability rules](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/api.md) (Japanese), sections 2.2, 4, and 15.2.
- [Naming rules](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/schema-naming.md) (Japanese).
- [Union types](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/union.md) (Japanese).
- [Pydantic reference notes](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/reference/pydantic.md) (Japanese).
