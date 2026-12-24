# Response - Change Status Code

You can declare a default status for a route with `fastapi.Status`, as in [Response Status Code](../tutorial/response-status-code.md). Sometimes the handler learns only at run time that another status fits better. This page shows how to change the status while you keep the response model, the validation, and the documentation of the route.

## Change the status on the injected response { #change-the-status-on-the-injected-response }

Ask for the temporary response with a field of the type `*fastapi.Response` in the input struct. Its field `StatusCode` is `0`, which means "not set". When the handler sets another number, the framework uses it for the response that it builds from the result.

The route in this example gets a task, and it creates the task when it does not exist yet. The declared status is `200`. For a new task, the handler changes it to `201`:

{* examples/response-change-status-code/main.go region[tutorial001] hl[7,13,16] *}

The task `foo` exists, so the route keeps the status `200`:

{* compat/testdata/golden/response-change-status-code/001/responses.json case[get-foo] *}

The first request for `bar` creates the task and gets `201`:

{* compat/testdata/golden/response-change-status-code/001/responses.json case[create-bar] show[response] *}

The second request finds the task, and the status is `200` again:

{* compat/testdata/golden/response-change-status-code/001/responses.json case[get-bar] show[response] *}

The body is the string that the handler returns, converted to JSON like any other result.

## Which status wins { #which-status-wins }

FastAPI Go picks the status of a response in this order:

1. The `StatusCode` of the injected `*fastapi.Response`, when it is not `0`.
2. The status from the option `fastapi.Status`.
3. The default status of the response class, which is `200` for most classes.

The statuses `1xx`, `204`, `205`, and `304` do not have a body, so the framework sends an empty body for them.

/// warning | Not for a returned response
The injected response works only for data that the framework turns into a response. If the handler returns a response itself, such as `fastapi.NewJSONResponse(http.StatusCreated, ...)`, the status of that response is used and the injected one is ignored. See [Additional Status Codes](additional-status-codes.md).
///

/// note | The documentation shows the declared status
The OpenAPI document shows the status from `fastapi.Status`, `200` here, because the framework cannot know in advance which status the handler will choose. To show `201` as well, add it with `fastapi.Responses`, as in [Additional Responses in OpenAPI](additional-responses.md).
///

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **The temporary response is a struct field.** FastAPI reads a parameter `response: Response` and the assignment `response.status_code = 201`. FastAPI Go reads a field of the type `*fastapi.Response` in the input struct, and you assign `in.Response.StatusCode = http.StatusCreated`.
* **`0` means not set.** The status of the injected response is `0` at first, and the status of the route applies until you set another one.
* **The responses match.** The statuses and the bodies of the requests on this page are the same as FastAPI's.

See also: [Compatibility differences](../compatibility/differences.md).
