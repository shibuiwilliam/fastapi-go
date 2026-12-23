# Response Model - Return Type

The type that a handler returns decides the JSON that the client gets. FastAPI Go converts the result to that type, validates it, drops the fields that the type does not have, and writes the type into the OpenAPI document. You can also name a response model with an option, when the handler returns another type.

## The result type is the response model { #the-result-type-is-the-response-model }

The `Out` type of a handler is the response model. Declare it as the first result of the handler:

{* examples/response-model/main.go region[item] *}

{* examples/response-model/main.go region[tutorial001] hl[3,6] *}

The first route returns an `Item`, and the second one returns a slice of `Item`. The framework does these jobs with the type:

- It converts the result to the JSON of the model. A `nil` pointer is `null`.
- It documents the model in the OpenAPI schema, and Swagger UI shows it.
- It validates the result. When a result breaks the rules of the model, the client gets status `500`, and the details stay on the server.
- It keeps only the fields of the model.

For example, `GET /items/` returns the two items with all the fields of `Item`, including the ones that the handler did not set:

{* compat/testdata/golden/response-model/001/responses.json case[read] *}

A body that the client sends is also an `Item`. When it does not match, the client gets the usual `422` error:

{* compat/testdata/golden/response-model/001/responses.json case[create-invalid] show[response] *}

## Name a response model { #name-a-response-model }

Sometimes the handler returns another type, such as `any`, or a struct with more fields than you want to send. Use the `fastapi.ResponseModel` option to name the model:

{* examples/response-model/main.go region[user-in] *}

{* examples/response-model/main.go region[user-out] *}

{* examples/response-model/main.go region[user-out-route] hl[5] *}

`ResponseModel[UserOut]()` is the response model. The framework validates the result against `UserOut`, and it keeps only the fields of `UserOut`. This is how the handler can take a `UserIn` and answer with a `UserOut`.

## Do not return private data { #do-not-return-private-data }

If the handler returns the same struct that it received, it sends everything back, including the password:

{* examples/response-model/main.go region[user-in-route] hl[3] *}

{* compat/testdata/golden/response-model/002/responses.json case[create] *}

/// warning | Passwords in responses
Never send a plain password in a response. Use a separate response model without the field, as in the next section.
///

## Add an output model { #add-an-output-model }

With `ResponseModel[UserOut]()`, the same request gets a response without the password:

{* compat/testdata/golden/response-model/003/responses.json case[create] *}

The `Email` field has the type `fastapi.Email`. It checks that the value is an email address, in the request and in the response. An address that is not valid is a `422` error with the type `value_error`.

In the OpenAPI document, the response of the route is `UserOut`, and the input is `UserIn`:

{* compat/testdata/golden/response-model/003/openapi.json path[$.paths./user/.post.responses.200] *}

## Filter data from a parent type { #filter-data-from-a-parent-type }

A struct can embed another struct. The response model can be the embedded type, and the result can be the type that embeds it. The extra fields are dropped:

{* examples/response-model/main.go region[inherit] hl[6:9,15] *}

`UserIn` embeds `BaseUser` and adds `Password`. The handler returns a `UserIn`, but the response model is `BaseUser`, so the client never sees the password.

/// tip | Return the embedded value
A `UserIn` is not a `BaseUser` for the Go compiler. If you want the compiler to check the result, declare the result type `BaseUser` and return `in.User.BaseUser`. Then you do not need the `ResponseModel` option.
///

## Other result types { #other-result-types }

You can return a response object. Declare the result as `fastapi.Responder`, and the framework sends the response as it is. There is no response model, and no validation or filtering:

{* examples/response-model/main.go region[responder] *}

The redirect has no body, and its status is `307`:

{* compat/testdata/golden/response-model/003_02/responses.json case[teleport] headers[location] *}

You can also declare the exact type, such as `*fastapi.RedirectResponse`:

{* examples/response-model/main.go region[redirect] *}

When a handler can return a response object or a plain value, declare the result as `any` without the `ResponseModel` option. A route with an `any` result has no response model, so the value is converted to JSON as it is. Here the handler returns a redirect or a struct:

{* examples/response-model/main.go region[any-result] hl[3,5,7] *}

/// note | No filtering without a model
The `ResponseModelInclude` and `ResponseModelExclude` options, and the other filtering options below, have no effect on a route without a response model.
///

## Leave out fields { #leave-out-fields }

Some options change how the model is written. They match the `response_model_*` arguments of FastAPI.

### Leave out the fields that were never set { #leave-out-unset-fields }

Use `fastapi.ResponseModelExcludeUnset(true)` to write only the fields that were set. To know whether a field was set, the model needs `fastapi.Opt[T]` fields. An `Opt` is set when its value came from decoded JSON that had the key, or when you made it with `fastapi.Some`:

{* examples/response-model/main.go region[unset-model] hl[3,5,6] *}

{* examples/response-model/main.go region[unset-route] hl[3] *}

The stored item `foo` has only a name and a price, so the response has only those two fields:

{* compat/testdata/golden/response-model/004/responses.json case[foo] *}

The item `bar` has a description and a tax, so they are in the response:

{* compat/testdata/golden/response-model/004/responses.json case[bar] show[response] *}

A field that was set is written even when its value equals the default. The item `baz` has `tax` set to `10.5`, which is the default, and `tags` set to an empty list. Both are in the response:

{* compat/testdata/golden/response-model/004/responses.json case[baz] show[response] *}

/// warning | Only Opt fields are tracked
`ResponseModelExcludeUnset` leaves out only the `Opt` fields that are not set. A field of another type is always written.
///

Two more options work in the same way. `fastapi.ResponseModelExcludeDefaults(true)` leaves out the fields that equal their default, and `fastapi.ResponseModelExcludeNone(true)` leaves out the fields that are `null`.

### Include or exclude fields { #include-or-exclude-fields }

`fastapi.ResponseModelInclude` keeps only the fields that you list, and `fastapi.ResponseModelExclude` drops the fields that you list. Give the JSON names of the fields. For a field of a nested struct, join the names with a dot, such as `"owner.name"`:

{* examples/response-model/main.go region[include-exclude] *}

Both routes use a handler `get` that returns the stored `Item`. The first route returns only the name and the description:

{* compat/testdata/golden/response-model/005/responses.json case[bar-name] *}

The second route returns all the fields except the tax:

{* compat/testdata/golden/response-model/005/responses.json case[bar-public] show[response] *}

/// tip | Prefer a separate model
These options are a quick fix. A separate struct for each response, as in the sections above, is easier to read, and the OpenAPI document shows its exact fields. The schema of the routes above is still the full `Item`.
///

## Recap { #recap }

- The `Out` type of a handler is the response model. It converts, validates, and filters the result.
- Use `fastapi.ResponseModel[T]()` when the handler returns another type, or `any`.
- Return a `fastapi.Responder` to send a response object without a model.
- Use the `ResponseModel*` options to leave out unset, default, or null fields, or to pick fields by name.

The next page, [Extra Models](extra-models.md), shows how to share fields between several models.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

- **The result type, not an annotation.** FastAPI reads the return annotation (`-> Item`) or `response_model=Item`. FastAPI Go reads the `Out` type of the handler, or `fastapi.ResponseModel[T]()`.
- **Embedding, not subclasses.** A `UserIn` that extends `BaseUser` in Python is a struct that embeds `BaseUser` in Go. Go does not treat it as a `BaseUser`, so use the `ResponseModel` option to filter it, or return the embedded value.
- **No invalid annotations.** FastAPI fails at startup for a return annotation such as `Response | dict`. Go has no such annotation. A handler that returns a response object or a value declares `any`.
- **Unset tracking uses `Opt`.** `response_model_exclude_unset` needs `fastapi.Opt[T]` fields. A pointer or a plain field does not remember whether the client or the code set it.
- **Names are lists.** `response_model_include` and `response_model_exclude` take sets in FastAPI. FastAPI Go takes the names as arguments.
- **`EmailStr` is `fastapi.Email`.** The errors match FastAPI. A few rare cases of non-ASCII addresses are not reproduced exactly; see the compatibility notes.

See also: [Compatibility differences](../compatibility/differences.md), [Response Status Code](response-status-code.md).
