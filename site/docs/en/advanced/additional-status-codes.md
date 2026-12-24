# Additional Status Codes

A route answers with one status code, the one that you declare with `fastapi.Status` (`200` by default). Sometimes the same route has to answer with another one. This page shows how a handler picks the status of each response.

## Return a response with its own status { #return-a-response-with-its-own-status }

An "upsert" is a good example. The route updates an item when it exists and creates it when it does not. The first case is a normal `200`, and the second one should be `201` ("Created").

The handler returns the item for an existing id, and the framework answers with the status of the route, `200`. For a new item, the handler returns a `fastapi.NewJSONResponse` with the status `http.StatusCreated`:

{* examples/additional-status-codes/main.go region[item] *}

{* examples/additional-status-codes/main.go region[tutorial001] hl[15:18,21] *}

The result type of the handler is `any`, because the two branches return different types: a struct and a `*fastapi.JSONResponse`. The body of the request has two optional fields, so each field is a pointer with the tag `body:""`.

The first request updates the item `foo`, and the response has the status `200`:

{* compat/testdata/golden/additional-status-codes/001/responses.json case[update-foo] *}

The id `baz` does not exist yet, so the same route creates the item and answers `201`:

{* compat/testdata/golden/additional-status-codes/001/responses.json case[create-baz] *}

A second request to `baz` finds the item, and the status is back to `200`:

{* compat/testdata/golden/additional-status-codes/001/responses.json case[update-baz] show[response] *}

/// warning | A response that you return is written as it is
When a handler returns a `Responder`, such as `*fastapi.JSONResponse`, FastAPI Go writes it directly. The response model does not validate or filter the content, and the headers and the status of the injected `*fastapi.Response` are not merged. Prepare the content yourself, as the example does with the struct `item`.
///

## Document the status codes { #document-the-status-codes }

A response that you return directly is not in the OpenAPI document. In this example the document only knows the default response `200` with an empty schema, and the `422` validation error. If you want the interactive docs to show `201` too, add it with the option `fastapi.Responses`, as [Additional Responses in OpenAPI](additional-responses.md) explains.

## Other ways to set the status { #other-ways-to-set-the-status }

Returning a response is one of three ways to choose the status code:

- `fastapi.Status` sets the status of the whole route, as in [Response Status Code](../tutorial/response-status-code.md).
- The injected `*fastapi.Response` changes the status at run time and keeps the normal response model, as in [Response - Change Status Code](response-change-status-code.md).
- A returned `Responder` decides everything, as on this page and in [Return a Response Directly](response-directly.md).

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **A response is a return value.** FastAPI returns a `JSONResponse(status_code=201, content=...)` from the function. FastAPI Go returns `fastapi.NewJSONResponse(http.StatusCreated, content)` as the first result of the handler, and the result type is `any` when other branches return another type.
* **No `jsonable_encoder` call.** `fastapi.NewJSONResponse` encodes the struct you give it. FastAPI needs `jsonable_encoder` for a Pydantic model, because `JSONResponse` accepts only plain data.
* **The responses match.** The statuses, the headers, and the bodies of the requests on this page are the same as FastAPI's, including the `422` for a body field of the wrong type.

See also: [Compatibility differences](../compatibility/differences.md).
