# Return a Response Directly

Usually a handler returns data, and FastAPI Go turns it into a response. This page shows what happens when the handler returns the response itself, and when that is useful.

## What a returned response skips { #what-a-returned-response-skips }

When the first result of a handler is a response, FastAPI Go writes it as it is. The type implements the interface `fastapi.Responder`, which all response types of the framework do: `*fastapi.JSONResponse`, `*fastapi.Response`, `*fastapi.HTMLResponse`, and the others. The framework then skips these steps:

- The response model does not validate or filter the content.
- The content is not converted. You give the exact JSON, text, or bytes.
- The headers, the cookies, and the status of the injected `*fastapi.Response` are not merged. Set them on the response that you return.
- The response is not documented. Use [Additional Responses in OpenAPI](additional-responses.md) for that.

This gives you full control, and it also means that you have to do the work that the framework would have done.

## Convert the data first { #convert-the-data-first }

A `fastapi.JSONResponse` writes JSON, and JSON has no date type. If your data has a `time.Time` or another value that needs conversion, convert it before you put it in the response.

The route in this example takes an `Item` with a timestamp in the body:

{* examples/response-directly/main.go region[item] *}

It returns the item in a response that it creates itself. The function `schema.AppendJSONable` converts the value to the JSON that the framework would send for a result without a response model. It appends the bytes to a slice, and it keeps the members in the order of the struct. Wrapping the bytes in a `json.RawMessage` makes `fastapi.NewJSONResponse` write them as they are. The status `0` means the default, `200`:

{* examples/response-directly/main.go region[tutorial001] hl[9,13] *}

The date becomes an ISO 8601 string, as in any other response of the framework:

{* compat/testdata/golden/response-directly/001/responses.json case[update] *}

Because the handler reads the body as an `Item`, the validation of the request still happens before your code runs. A timestamp that is not a date gives the usual `422`:

{* compat/testdata/golden/response-directly/001/responses.json case[bad-timestamp] show[response] *}

/// tip
If you do not need the order of the members, `schema.JSONable` converts a value to plain data, like `jsonable_encoder` in FastAPI. [Encoder](../tutorial/encoder.md) shows it. The result is a map, which has no order, so `schema.AppendJSONable` is the better choice when you write the JSON yourself.
///

## Return a custom response { #return-a-custom-response }

The example above sends JSON, but you can send any body. With `fastapi.NewResponse` you give the bytes and the media type. This route sends XML:

{* examples/response-directly/main.go region[tutorial002] hl[14] *}

The client gets the bytes, with the media type that you chose:

{* compat/testdata/golden/response-directly/002/responses.json case[legacy] *}

The first argument of `fastapi.NewResponse` is the status code. With `0`, the response has the default status, `200`. The response types of the framework are structs with public fields, so you can also change the headers, add cookies, or attach background tasks after you create one.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **A response is a return value.** FastAPI checks whether the function returned a `Response`. In FastAPI Go the type of the result tells the framework, and a result that is a `fastapi.Responder` is written directly.
* **`jsonable_encoder` is `schema.JSONable` and `schema.AppendJSONable`.** The first one returns plain data, and its objects are maps, so the key order is lost. The second one returns the bytes with the order of the members. Use it when you write the JSON yourself.
* **The responses match.** The statuses, the headers, and the bodies of the requests on this page, including the `422` for a bad timestamp, are the same as FastAPI's.

See also: [Compatibility differences](../compatibility/differences.md).
