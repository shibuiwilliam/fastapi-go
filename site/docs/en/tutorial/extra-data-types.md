# Extra Data Types

You are not limited to strings and numbers. You can declare a field with a richer type, such as a UUID, a date, or a duration, and you get the same features: conversion of the request, validation, conversion of the response, and documentation.

## Other data types { #other-data-types }

These are the types that you use most often, with the type that FastAPI uses for the same job:

| Go type | FastAPI type | In the request and the response |
|---|---|---|
| `schema.UUID` | `UUID` | A string such as `3fa85f64-5717-4562-b3fc-2c963f66afa6`. |
| `time.Time` | `datetime` | A string in ISO 8601 format, such as `2008-09-15T15:53:00+05:00`. |
| `fastapi.Date` | `date` | A string such as `2008-09-15`. |
| `fastapi.TimeOfDay` | `time` | A string such as `14:23:55.003`. |
| `time.Duration` | `timedelta` | A number of seconds. A request can also use an ISO 8601 duration such as `P1DT2H3M4S`. |
| `fastapi.Set[T]` | `set`, `frozenset` | A list. Repeated items are dropped, and the schema has `uniqueItems`. |
| `[]byte` | `bytes` | A string. |
| `fastapi.Email` | `EmailStr` | A string that must be an email address. |
| `fastapi.HTTPURL` | `HttpUrl` | A string that must be an `http` or `https` URL. |

To read or write `bytes` as base64 or hex, see [JSON with Bytes as Base64](../advanced/json-base64-bytes.md).

/// note | No decimal type
FastAPI Go has no counterpart of Python's `Decimal`. Use a `float64`, or a `string` that you parse yourself.
///

## Declare the fields { #declare-the-fields }

This route takes a UUID in the path and four values in the body. The fields have their natural types, so you do not parse any string yourself:

{* examples/extra-data-types/main.go region[input] hl[2:6] *}

`RepeatAt` is a pointer, so the client can omit it or send `null`.

Because the values have their natural types, you can do normal date arithmetic with them. The handler adds the duration to the start time:

{* examples/extra-data-types/main.go region[arithmetic] *}

Then the handler returns the values, with the new time and the time that is left. Here is a request and the response:

{* compat/testdata/golden/extra-data-types/001/responses.json case[ok] *}

The datetimes keep their offset, and the durations are numbers of seconds. A request can write the duration in ISO 8601 form instead:

{* compat/testdata/golden/extra-data-types/001/responses.json case[process-after-iso] *}

## Invalid values { #invalid-values }

A value that does not fit its type is a `422` error. The error type tells you which type rejected the value:

{* compat/testdata/golden/extra-data-types/001/responses.json case[repeat-bad] show[response] *}

A path value that is not a UUID is rejected in the same way:

{* compat/testdata/golden/extra-data-types/001/responses.json case[uuid-bad] show[response] *}

## The schema { #the-schema }

The types appear in the OpenAPI document as `format` values: `date-time`, `duration`, `time`, and `uuid`. For example, this is the schema of the body:

{* compat/testdata/golden/extra-data-types/001/openapi.json path[$.components.schemas.Body_read_items_items__item_id__put] *}

## Recap { #recap }

- Declare a field with the type that fits the value, and the framework converts and checks it.
- The table above shows the Go type for each Python type.
- The OpenAPI document gets the matching `format`.

The next page, [Cookie Parameters](cookie-params.md), reads values from cookies.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

- **Types come from several packages.** `time.Time` and `time.Duration` come from the standard library, `schema.UUID` from the `schema` package, and `fastapi.Date`, `fastapi.TimeOfDay`, `fastapi.Set`, `fastapi.Email`, and `fastapi.HTTPURL` from the root package.
- **A datetime without an offset is naive.** As in Python, `2018-12-22T14:00:00` has no zone, and the response writes it without one. Use `schema.IsNaive` to check a `time.Time`.
- **Durations are numbers.** A `time.Duration` field reads a number of seconds or an ISO 8601 duration, and the example writes seconds as a number. FastAPI does the same for `timedelta`.
- **Sets are sorted.** Python's `set` has no order. `fastapi.Set` writes its items sorted.
- **No `Decimal`.** There is no type for exact decimal numbers.

See also: [Compatibility differences](../compatibility/differences.md), [Body - Nested Models](body-nested-models.md).
