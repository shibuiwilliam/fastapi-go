# Response Status Code

A route answers with status `200` unless you say otherwise. This page shows how to declare another status code for a route, and what the code does to the response and to the OpenAPI document.

## Declare the status code { #declare-the-status-code }

Pass the option `fastapi.Status` when you register the route. The option belongs to the route, so you give it to `fastapi.Post` and not to the handler:

{* examples/response-status-code/main.go region[app] hl[11] *}

The helper `newApp` takes the status as an argument so that the two variants of this page can share the code. The first variant passes the number `201`:

{* examples/response-status-code/main.go region[tutorial001] *}

A request to this route returns the declared status:

{* compat/testdata/golden/response-status-code/001/responses.json case[create] *}

The status is also in the OpenAPI document. The `201` entry replaces the default `200`, and the `422` entry is added because the route has a query parameter:

{* compat/testdata/golden/response-status-code/001/openapi.json path[$.paths./items/.post.responses] *}

## About HTTP status codes { #about-http-status-codes }

A status code is a three-digit number in the response. The first digit tells the kind of answer:

| Range | Meaning |
|---|---|
| `1xx` | Information. You rarely use these directly. |
| `2xx` | Success. `200` is the default, and `201` ("Created") is common after you create a record. |
| `3xx` | Redirection. |
| `4xx` | Client error, such as `404` ("Not Found"). |
| `5xx` | Server error. The framework returns these when something fails in your code. |

The statuses `1xx`, `204`, `205`, and `304` must not have a body. For these statuses, FastAPI Go sends an empty body, and the OpenAPI document has no `content` for the response.

/// warning | Statuses without a body
If a route has one of these statuses and a response model, `Build` reports an error. Use the empty anonymous struct `struct{}` as the response type to say that the route returns no body.
///

## Use the net/http names { #use-the-net-http-names }

You do not need to remember the numbers. The standard library names them, for example `http.StatusCreated` for `201`. The editor completes the names as you type:

{* examples/response-status-code/main.go region[tutorial002] *}

Both variants give the same responses, because the constant holds the same number. A value that is outside the range `100` to `999` is a definition error that `Build` reports.

## Change the status in the handler { #change-the-status-in-the-handler }

`fastapi.Status` sets the default. A handler can still decide the status at run time. If the handler changes the status of the injected `*fastapi.Response`, that status wins over the one from `fastapi.Status`. [Response - Change Status Code](../advanced/response-change-status-code.md) shows how.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **An option, not a decorator argument.** FastAPI reads `status_code=201` in the decorator. FastAPI Go reads `fastapi.Status(201)`, which you pass to the registration function.
* **`net/http` has the names.** FastAPI offers `fastapi.status`. In FastAPI Go, use the constants of `net/http`, such as `http.StatusCreated`.
* **No body is a `struct{}`.** Where FastAPI uses a `None` return annotation for a status such as `204`, FastAPI Go uses `struct{}` as the response type.
* **The responses match.** The status, the headers, and the body of the responses on this page, and the OpenAPI document, are the same as FastAPI's for the same routes.

See also: [Compatibility differences](../compatibility/differences.md), [Response Model](response-model.md), and [Response - Change Status Code](../advanced/response-change-status-code.md).
