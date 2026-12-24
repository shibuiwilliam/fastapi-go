# JSON with Bytes as Base64

JSON has no type for raw bytes, so a `[]byte` field has to be written as text. This page shows how to send and receive bytes as a base64 string, and how the OpenAPI document describes such a field.

## The default: UTF-8 text { #the-default-utf-8-text }

A `[]byte` field in a model is, by default, a JSON string that holds UTF-8 text. That is fine for a text that is stored as bytes. It does not work for arbitrary binary data, and writing bytes that are not valid UTF-8 is an error.

## Choose base64 for the model { #choose-base64-for-the-model }

To exchange binary data, set the representation of the bytes on the model. You do it with tags on a blank field `_ struct{}` in the struct. The tag `val_json_bytes:"base64"` is for the data that the model reads (the request), and `ser_json_bytes:"base64"` is for the data that the model writes (the response):

{* examples/json-base64-bytes/main.go region[data-input] hl[2] *}

{* examples/json-base64-bytes/main.go region[data-output] hl[2] *}

A model can have both, which is useful when a route accepts a body and returns it:

{* examples/json-base64-bytes/main.go region[data-input-output] hl[2] *}

The tags apply to all the `[]byte` fields of the model, including a pointer, an `Opt`, a slice of byte slices, and a map value. They do not reach a field whose type is another struct. That struct follows its own settings.

The value `hex` is also valid for both tags. It reads and writes the bytes as a hexadecimal string.

## Use the models { #use-the-models }

This app has three routes. `POST /data` reads a `DataInput` and answers with the bytes as text. `GET /data` returns a `DataOutput`, and the framework writes its bytes as base64. `POST /data-in-out` reads and writes base64:

{* examples/json-base64-bytes/main.go region[tutorial001] hl[4,14,15,18,19] *}

The client sends the text `Hello, World!` as base64, and the handler gets the bytes:

{* compat/testdata/golden/json-base64-bytes/001/responses.json case[post] *}

The response of `GET /data` has the base64 text of `hello`:

{* compat/testdata/golden/json-base64-bytes/001/responses.json case[get] show[response] *}

## What the reader accepts and the writer sends { #what-the-reader-accepts-and-the-writer-sends }

The writer uses the URL-safe alphabet, with the characters `-` and `_`, and it adds the padding:

{* compat/testdata/golden/json-base64-bytes/001/responses.json case[in-out-urlsafe] *}

The reader is more tolerant. It accepts both the standard and the URL-safe alphabets, and the padding is optional:

{* compat/testdata/golden/json-base64-bytes/001/responses.json case[post-no-padding] *}

A string that is not valid base64 is a validation error, with the type `bytes_invalid_encoding`. The message names the first symbol that it could not read, and the position of the symbol in the UTF-8 bytes of the text:

{* compat/testdata/golden/json-base64-bytes/001/responses.json case[post-not-base64] show[response] *}

A value that is not a string, such as a number, is a `bytes_type` error, as for any other bytes field.

/// note | Limits count the decoded bytes
Constraints such as `min_length` and `max_length` on a base64 field apply to the number of bytes after decoding, not to the length of the text.
///

## The OpenAPI document { #the-openapi-document }

The schema of a bytes field is a string with the media type `application/octet-stream`. When the base64 representation is in use, the schema adds `contentEncoding`. That is the case for the request schema when `val_json_bytes` is `base64`, and for the response schema when `ser_json_bytes` is `base64`:

{* compat/testdata/golden/json-base64-bytes/001/openapi.json path[$.components.schemas.DataInput.properties.data] *}

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **The configuration is on a blank field.** FastAPI sets `model_config = {"val_json_bytes": "base64"}` on the class. FastAPI Go has no class attributes, so the tags go on a blank field `_ struct{}`. For a single field, the tag `format:"base64"` or `format:"hex"` on the `[]byte` field sets both directions for that field.
* **`bytes` is `[]byte`.** The handler of the example turns the bytes into a string with `string(in.Body.Data)`. Python needs `.decode("utf-8")`, which raises an error for bytes that are not UTF-8, so FastAPI answers `500` for them. A Go string can hold any bytes, so the example does not fail.
* **The errors match.** The status, the type, the message, and the `ctx` of the validation errors on this page are the same as FastAPI's, taken from the Rust `base64` crate that pydantic-core uses. So is the schema of the field.

See also: [Compatibility differences](../compatibility/differences.md) and [Extra Data Types](../tutorial/extra-data-types.md).
