# JSON Compatible Encoder

Sometimes you need to convert a value, such as a struct, into something that is made only of JSON types: maps, lists, strings, numbers, booleans, and `nil`. This is the case when a database or a queue accepts only such data. This page shows the function that does the conversion, the same one that FastAPI Go uses to build responses.

## Use the encoder { #use-the-encoder }

Imagine a store that accepts only JSON compatible data. It does not accept a `time.Time`, because JSON has no date type, so the date must become a string in ISO 8601 format. It does not accept a struct either, only a map.

`fastapi.JSONableEncoder` does this conversion. It takes a value and returns a JSON compatible version of it. It calls `schema.JSONable`, and the example calls that function directly:

{* examples/encoder/main.go region[item-model] *}

{* examples/encoder/main.go region[tutorial001] hl[9,15] *}

In this example, the encoder converts the struct `Item` to a map, and the `time.Time` in it to a string. The result is made of values that `encoding/json` writes as they are. It is not a string of JSON text: it is a Go value, with sub-values that are all compatible with JSON.

The handler stores the converted value in `fakeDB`, and it returns nothing, so the response is `null`. The body of the request has an ISO 8601 date and time:

{* compat/testdata/golden/encoder/001/responses.json case[with-description] *}

The `Timestamp` field reads ISO 8601 text with or without an offset, and a date alone. A text such as `yesterday` is a validation error:

{* compat/testdata/golden/encoder/001/responses.json case[bad-timestamp] show[response] *}

## What the encoder does { #what-the-encoder-does }

The result is built from `map[string]any`, `[]any`, `string`, `int64` (or `*big.Int` for larger integers), `float64`, `bool`, and `nil`. The conversion follows these rules:

- A struct is converted through the same serializer as the response models, so the `json` tags and `fastapi.Opt` are honored.
- A `time.Time` that is a struct field is converted as in a response model, with `Z` for UTC. A `time.Time` that is not in a struct is converted as Python's `isoformat()`, with `+00:00`.
- A `time.Duration` becomes a number of seconds as a float outside of a struct, and an ISO 8601 duration inside of a struct.
- An enum becomes its value, and a `[]byte` becomes its text. A UUID, an IP address, and a URL become strings.
- `NaN` and infinity are errors, because a JSON response cannot contain them.

The encoder accepts the same options as the serializer of response models: include, exclude, exclude unset, exclude defaults, exclude `nil`, and by alias. They are the values `schema.Include`, `schema.Exclude`, `schema.ExcludeUnset`, and so on.

/// info | Technical details
FastAPI Go uses the same conversion when a handler returns a value without a response model, such as `any`. The framework converts the value, and then writes it as JSON.
///

## Keep the order of the keys { #keep-the-order-of-the-keys }

The converted map has no order for its keys, because a Go map has none. If you need the bytes of the JSON in the order in which the members are written, use `schema.AppendJSONable`. It returns the JSON text, and it is the function that [Handling Errors](handling-errors.md) uses to put `detail` before `body`.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **Two names for one function.** FastAPI has `jsonable_encoder`. FastAPI Go has `fastapi.JSONableEncoder`, which calls `schema.JSONable`.
* **No key order.** A Python `dict` keeps the order of its keys. The result of the encoder in Go is a `map[string]any`, which does not. Use `schema.AppendJSONable` when the order matters.
* **`NaN` and infinity are errors.** The encoder reports them as an error and does not convert them.

See also: [Compatibility differences](../compatibility/differences.md), [Body - Updates](body-updates.md), and [Extra Data Types](extra-data-types.md).
