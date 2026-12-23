# Query Parameters

The query of a URL is the part after the `?`: a list of `key=value` pairs separated by `&`. In FastAPI Go, you declare query parameters as fields of the input struct with the `query` tag. This page shows defaults, optional and required parameters, and the conversion of types.

## The query { #the-query }

In the URL `http://127.0.0.1:8000/items/?skip=0&limit=10`, the path is `/items/`, and the query has two parameters: `skip` with the value `0`, and `limit` with the value `10`.

These values are text in the URL. FastAPI Go converts them to the type of the field and validates them, as it does for path parameters.

## Defaults { #defaults }

A query parameter is not a fixed part of the path, so it can be optional and can have a default value. Give it a default with the `default` tag:

{* examples/query-params/main.go region[fake-db,tutorial001] *}

The handler returns the items from position `skip` on, up to `limit` of them. The helper `pySlice` in the example file cuts the list with the rules of a Python slice.

Opening `http://127.0.0.1:8000/items/` is the same as opening `http://127.0.0.1:8000/items/?skip=0&limit=10`:

{* compat/testdata/golden/query-params/001/responses.json case[defaults] *}

If you open `http://127.0.0.1:8000/items/?skip=1&limit=1`, the values from the URL replace the defaults:

{* compat/testdata/golden/query-params/001/responses.json case[skip-limit] *}

The text of a `default` tag is the text that a client could send. For a scalar, write the value as it would appear in the URL.

If a value cannot be converted, the client gets a `422` for each parameter that failed, all in one response:

{* compat/testdata/golden/query-params/001/responses.json case[not-int] *}

## Optional parameters { #optional-parameters }

A field of a pointer type is optional. It is `nil` when the client does not send the parameter:

{* examples/query-params/main.go region[tutorial002] *}

In this handler, `q` is added to the result only when it has a value, so `GET /items/foo` and `GET /items/foo?q=bar` return different bodies:

{* compat/testdata/golden/query-params/002/responses.json case[q] *}

/// note
A path parameter is always required, but a query parameter can be optional. In the OpenAPI schema, a pointer type is a value that can be `null` and that is not in the list of required parameters.
///

## Query parameter type conversion { #type-conversion }

You can declare a `bool` field. FastAPI Go converts the words of the URL to it:

{* examples/query-params/main.go region[tutorial003] *}

With `short` set to true, the handler leaves out the long description. The words `1`, `true`, `True`, `on`, `yes`, `t`, and `y` are true, and `0`, `false`, `off`, and `no` are false:

{* compat/testdata/golden/query-params/003/responses.json case[short-on] *}

A value that is not a boolean word, such as `maybe` or an empty value, is a validation error:

{* compat/testdata/golden/query-params/003/responses.json case[short-invalid] show[response] *}

## Multiple path and query parameters { #multiple-path-and-query-parameters }

You can declare path and query parameters in the same input struct. FastAPI Go tells them apart by their tags, so the order of the fields does not matter:

{* examples/query-params/main.go region[tutorial004] *}

The request `GET /users/1/items/foo?q=bar` returns:

{* compat/testdata/golden/query-params/004/responses.json case[with-q] *}

If several parameters are wrong, the response reports all of them. Here the path value `x` is not an integer and the query value `z` is not a boolean:

{* compat/testdata/golden/query-params/004/responses.json case[bad-user-and-short] show[response] *}

## Required query parameters { #required-query-parameters }

A field that is not a pointer and has no `default` tag is required. Here, `needy` is required:

{* examples/query-params/main.go region[tutorial005] *}

Without it, the client gets an error that says what is missing and where:

{* compat/testdata/golden/query-params/005/responses.json case[missing] *}

With `?needy=very`, the request succeeds:

{* compat/testdata/golden/query-params/005/responses.json case[ok] show[response] *}

## Required, default, and optional together { #required-default-and-optional }

You can mix all three in one struct. This handler has a required `needy`, a `skip` that defaults to `0`, and an optional `limit`:

{* examples/query-params/main.go region[tutorial006] *}

An optional `limit` that is missing is `null` in the result:

{* compat/testdata/golden/query-params/006/responses.json case[ok] show[response] *}

## Recap { #recap }

- Declare a query parameter with the `query` tag on a field of the input struct.
- A `default` tag gives a default value. A pointer makes the parameter optional. Without either, the parameter is required.
- FastAPI Go converts and validates each value, and one response reports all the errors.
- The same tags work for path, query, and other parameters in one struct.

Next: [Request Body](body.md).

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **The tag declares the parameter.** FastAPI treats a function parameter that is not in the path as a query parameter. FastAPI Go reads the fields that have a `query` tag.
* **Optional means a pointer.** A Python parameter `q: str | None = None` is a `*string` field. A default value is a `default` tag.
* **A `default` tag is text.** For a scalar, you write the value as it would appear in a URL, for example `default:"false"`.
* **Booleans.** The words that are accepted as true and false are the same as in FastAPI, and the tests of the example compare them.
* **Integers are 64 bits.** Go's `int` has 64 bits, and Python's `int` has no limit. See [Path Parameters](path-params.md) for an example.

See also: [Compatibility differences](../compatibility/differences.md).
