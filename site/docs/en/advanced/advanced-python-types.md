# Advanced Types in Go

The FastAPI page on advanced Python types is about `Union` and `Optional`: a type that can be `str` or `None`, or `int` or `str`, and the difference between "may be `None`" and "may be left out". Go has no `Union` and no `Optional`, but it has other tools for the same questions. This page maps the Python ideas to Go types that FastAPI Go understands, validates, and documents.

The page uses one model. Each field shows one of the tools:

{* examples/advanced-types/main.go region[profile] *}

The routes that use it are at the end of the page. The table shows the Python that each field replaces:

| Python | Go | Meaning |
|---|---|---|
| `name: str \| None` | `*string` with `required:"true"` | Must be present, and may be `null`. |
| `nickname: str \| None = None` | `*string` | May be left out, and may be `null`. |
| `age: int \| str` | `fastapi.Union2[int, string]` | Either an integer or a string. |
| `color: Color = Color.red` | an enum type with `default:"red"` | One of the listed values, with a default. |
| `slug: Annotated[str, BeforeValidator(...)]` | a type with `UnmarshalText` | A value that parses itself. |
| `model_fields_set` | `fastapi.Opt[T]` and `fastapi.FieldsSet` | Tells "left out" from `null`. |

## Or null: pointers { #or-null-pointers }

In Python, `str | None` says that the value can be `None`. It says nothing about whether the field can be left out. That depends on the default.

Go has the same split, and a pointer is the type for "or `null`". A `*string` is `nil` when the value is `null` or when it is left out, and the field is optional by default. That is the `nickname` field, which is `str | None = None` in Python.

For a field that must be present but may be `null`, add the tag `required:"true"`. This is the `name` field. Leaving it out is an error, and sending `null` is fine:

{* compat/testdata/golden/advanced-types/001/responses.json case[name-null] *}

{* compat/testdata/golden/advanced-types/001/responses.json case[name-missing] show[response] *}

The OpenAPI schema says the same: both fields are `anyOf` a string and `null`, and of these two fields only `name` is in the list `required`:

{* compat/testdata/golden/advanced-types/001/openapi.json path[$.components.schemas.Profile] *}

## Either type: unions { #either-type-unions }

For a value that can have one of several types, use `fastapi.Union2[A, B]`. There are versions up to `Union8`. The union holds exactly one value, and you read it with the typed accessors `Get1` and `Get2`, with `Value` and a type switch, or you set it with `Set1` and `Set2`.

The field `age` accepts an integer or a string. When an input fits two members equally well, the member that comes first in the type parameters wins. A value that fits one member exactly keeps that type, so the integer `70` stays an integer and the string `"70"` stays a string:

{* compat/testdata/golden/advanced-types/001/responses.json case[age-numeric-string] show[response] *}

If no member accepts the value, the error lists every member, with the member name in the `loc`:

{* compat/testdata/golden/advanced-types/001/responses.json case[age-float] show[response] *}

/// note | Unions of unions and `nil`
A member of a union cannot be a pointer, an `Opt`, `any`, or another union. To make the union nullable, use `*fastapi.Union2[...]`. Name a union that you use often with a type alias, for example `type Age = fastapi.Union2[int, string]`.
///

## One of a set of values: enums { #one-of-a-set-of-values-enums }

A Python `Enum` becomes a named type with a method `EnumValues`, which lists its members. FastAPI Go reports any other input as an `enum` error, and it puts the type in `components.schemas`:

{* examples/advanced-types/main.go region[enum] *}

The field `color` uses the type, and its tag `default:"red"` gives the default. An input without `color` gets `red`:

{* compat/testdata/golden/advanced-types/001/responses.json case[default-color] show[response] *}

An input that is not a member is an error that names the choices:

{* compat/testdata/golden/advanced-types/001/responses.json case[color-invalid] show[response] *}

For a short list of choices that you use in one place, the tag `enum` on a string field is an inline alternative, like a `Literal` in Python.

## A value that parses itself { #a-value-that-parses-itself }

Python lets you attach a function that runs before the validation, for example with `BeforeValidator`. In Go, a type that implements `encoding.TextUnmarshaler` reads itself from a JSON string. If the method returns an error, the client gets a `422` of the type `value_error`, with the message of the error:

{* examples/advanced-types/main.go region[slug] hl[4:9] *}

{* compat/testdata/golden/advanced-types/001/responses.json case[slug-invalid] show[response] *}

The same hook works for path, query, header, and cookie parameters, because they are strings too.

## Left out, or null? { #left-out-or-null }

A pointer cannot tell a field that was left out from a field that was `null`, and a partial update (`PATCH`) often needs to. Python solves this with `model_fields_set`. In Go, use `fastapi.Opt[T]`, which has three states: unset, `null`, and a value:

{* examples/advanced-types/main.go region[profile-patch] *}

`fastapi.FieldsSet` lists the fields that the client sent, and `Get` returns the value and whether the field has one:

{* examples/advanced-types/main.go region[app] hl[13:19] *}

An empty body sets no field. A field with `null` is set, and it has no value:

{* compat/testdata/golden/advanced-types/001/responses.json case[patch-empty] show[response] *}

{* compat/testdata/golden/advanced-types/001/responses.json case[patch-nickname-null] show[response] *}

[Body - Updates](../tutorial/body-updates.md) shows how to apply such a patch to a stored model with `fastapi.ApplyPatch`.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **A different toolset.** The Python page is about `Union`, `Optional`, and `Annotated`. FastAPI Go has no such constructs, so this page replaces them with pointers, `Union2` to `Union8`, enum types, `UnmarshalText`, and `Opt[T]`. Nested unions, a union with a nullable or `any` member, and duplicate members are definition errors that `Build` reports, because Go cannot flatten them as pydantic does.
* **Unions have at most 8 members.** A discriminator is the tag `discriminator:"pet_type"` on the field, and a callable discriminator, a custom label with `Tag`, and constraints on a union member are not supported.
* **A parse hook sees strings only.** A Pydantic `BeforeValidator` sees the raw JSON value, such as the integer `5`, and raises its own error. `UnmarshalText` is called only for a JSON string, so an integer for a `Slug` is a `string_type` error before your method runs. For a string, the message and the type (`value_error`) are the same.
* **The responses match.** The status codes and the error bodies of the requests on this page, except that one case, and the OpenAPI schemas, are the same as FastAPI's.

See also: [Compatibility differences](../compatibility/differences.md) and [Extra Models](../tutorial/extra-models.md).
