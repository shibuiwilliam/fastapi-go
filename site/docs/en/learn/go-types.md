# Go Types for FastAPI Developers

FastAPI reads Python type hints to validate input and to document it. FastAPI Go reads Go types and their struct tags for the same job. This page shows the four ideas that you need: struct tags, pointers, `fastapi.Opt`, and generics.

## Struct tags describe the parameters { #struct-tags }

In FastAPI, a parameter gets its source and its rules from `Query(default=10, ge=1, le=100)`. In FastAPI Go, tags on the fields of the input struct do the same job:

{* examples/learn-go-types/main.go region[tags] *}

- `Role` is required, because it has neither a pointer nor a default. The `enum` tag lists the allowed values.
- `Name` is optional. A pointer is `nil` when the client sends no `name`. The `min_length` tag applies when it is sent.
- `Limit` has the default `10`, and it must be between 1 and 100.

The tests of the example check these rules:

- `GET /users/?role=admin` returns all three users, and their `nickname` is `null`.
- `GET /users/` without `role` returns `422`, with the error type `missing` at `["query", "role"]`.
- A value that breaks several rules returns all the errors at once: `literal_error` for `role`, `string_too_short` for `name`, and `greater_than_equal` for `limit`.

## Pointers are optional values { #pointers }

Python's `X | None` becomes a pointer in Go. A `*string` field is optional in a request. In a response, it is `null` when it has no value:

{* examples/learn-go-types/main.go region[pointers] *}

In the OpenAPI document, `nickname` is `anyOf` a string and `null`, and it is not in the `required` list.

## Opt tells unset from null { #opt }

A pointer cannot tell "the client sent `null`" from "the client sent nothing". For a partial update, use `fastapi.Opt[T]`, which has three states:

{* examples/learn-go-types/main.go region[opt] *}

The tests of the example send a `PATCH` request to `/users/{user_id}`:

| Request body | Response |
|---|---|
| `{}` | `{"nickname":"unchanged"}` |
| `{"nickname": null}` | `{"nickname":"cleared"}` |
| `{"nickname": "Gra"}` | `{"nickname":"changed to \"Gra\""}` |

## Generics serve many types { #generics }

Go generics let one function work for many types. `firstN` takes a slice of any type. The compiler checks the types, and no reflection is needed:

{* examples/learn-go-types/main.go region[generics] *}

The same region has the handlers `listUsers` and `listItems`, which use `firstN` with two different types.

## Integers are 64 bits { #integers }

/// warning | Integer size
On 64-bit platforms, Go's `int` is 64 bits. A path value that does not fit in 64 bits, such as `12345678901234567890`, is a validation error (`422`). It is not a number. Python's `int` has no such limit.
///

## Differences from FastAPI { #differences-from-fastapi }

- **Structs and tags, not `Annotated`.** A parameter's source and rules are tags on a struct field. FastAPI uses `Annotated`, or defaults such as `Query(...)`.
- **Pointers, not `X | None`.** A nil pointer is an optional value. Use `Opt[T]` when you also need to know whether the client sent the field.
- **No Pydantic models.** A request body or a response model is a plain struct with `json` tags. Custom checks are a `Validate() error` method.
- **Integers are 64 bits.** Python's `int` is unbounded. See [Compatibility differences](../compatibility/differences.md).
