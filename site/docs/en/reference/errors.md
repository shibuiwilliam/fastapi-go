# Errors

This page lists the error types of FastAPI Go and the error responses that clients get: the JSON of a `422`, the answers for `404`, `405`, `413`, and `500`, and the headers of the security schemes. Handlers and providers return an `error`. The framework turns the error into a response, and you can change how with an exception handler.

## Error types { #error-types }

The errors of the application layer are in package `fastapi`. Other packages have a few more, which are listed under [Errors of other packages](#errors-of-other-packages).

| Type | What it means | Response by default | FastAPI |
|---|---|---|---|
| `fastapi.HTTPException` | An error with an HTTP status. It has `StatusCode`, `Detail` (any value), and `Headers`. | The status, the headers, and `{"detail": Detail}`. | `HTTPException` |
| `fastapi.WebSocketException` | A WebSocket must be closed with `Code` and `Reason`. | A close with that code, or a `403` before the connection is accepted. | `WebSocketException` |
| `fastapi.RequestValidationError` | The request input is invalid. | `422` with the details. | `RequestValidationError` |
| `fastapi.WebSocketRequestValidationError` | The input of a WebSocket route is invalid. | The connection is closed with code 1008. | `WebSocketRequestValidationError` |
| `fastapi.ResponseValidationError` | The result of a handler breaks the response model. It is a bug of the server, not of the client. | `500`. The details stay on the server. | `ResponseValidationError` |
| `fastapi.ValidationException` | An interface that the three validation errors implement, with the method `Errors()`. Use it as the type of an exception handler or with `errors.As`. | None. | `ValidationException` |
| `fastapi.FastAPIError` | A general error of the framework. | `500`. | `FastAPIError` |
| `fastapi.DependencyScopeError` | A dependency scope is used in a way that is not allowed. The mistakes that can be seen in the definitions are reported by `Build`. A missing lifespan dependency at request time is this error. | `500`. | `DependencyScopeError` |
| `fastapi.BuildError` | Every definition error that `(*fastapi.App).Build` found. | Not a response. `Build` returns it. | None. FastAPI raises the first error only. |
| `fastapi.EndpointContext` | The route (function, path, file, line) that a validation error belongs to. | Part of the error text. | `EndpointContext` |

Details of the main types:

- **`fastapi.HTTPException`.** Create one with `fastapi.NewHTTPException(status, detail)`. When `detail` is `nil`, it becomes the phrase of the status, such as `Not Found`. To add headers, write the struct literal: `&fastapi.HTTPException{StatusCode: 401, Detail: "Not authenticated", Headers: map[string]string{"WWW-Authenticate": "Bearer"}}`. A literal with a `nil` `Detail` is answered with the same phrase. `Error()` is `404: Not Found`, as in Starlette. The phrases are the ones of Python's `http.client` (`fastapi.StatusPhrase`), which differ from `net/http` for 413, 414, 416, 418, and 422.
- **`fastapi.RequestValidationError`.** `Errors()` returns the `[]schema.ErrorDetail` of the response. `Body` holds the parsed body, the form, or the body text when it was not valid JSON. Make one with `fastapi.NewRequestValidationError(errs, body)`. `Endpoint` names the route.
- **`fastapi.DependencyScopeError`** unwraps to a `*fastapi.FastAPIError`, so `errors.As` finds both.
- **`fastapi.BuildError`** lists its errors in `Errs` and unwraps to them, so `errors.Is` and `errors.As` look inside.

### Handling errors { #handling-errors }

| Function | What it does | FastAPI |
|---|---|---|
| `fastapi.ExceptionHandler[E](app, h)` | Handles errors of type `E`. The error chain is searched from the outside, and the handlers in the order of registration. `E` can be an interface. `ExceptionHandler[error]` handles every error that nothing else handled, including a recovered panic. | `@app.exception_handler(E)` |
| `fastapi.StatusExceptionHandler(app, status, h)` | Handles an `*fastapi.HTTPException` with that status. It is asked before the handlers by type. With `500`, it handles server errors too. | `@app.exception_handler(404)` |
| `fastapi.HTTPExceptionHandler`, `fastapi.RequestValidationExceptionHandler` | The default handlers. Call them from your own handler to reuse the default answer. | `http_exception_handler`, `request_validation_exception_handler` |
| `fastapi.RaiseHTTPException(w, r, exc)` | Gives an error to the handlers of the app from a mounted `http.Handler`. | `raise HTTPException(...)` in a mounted app |

A handler returns `(fastapi.Responder, error)`. When the handler itself fails or panics, the error becomes a server error (`500`). The handlers of the exception layer do not apply to WebSocket routes. See [Handling errors](../tutorial/handling-errors.md).

## Error responses { #error-responses }

These are the answers of an app without exception handlers of its own.

| Situation | Status | Body | Headers |
|---|---|---|---|
| No route matches the path. | 404 | `{"detail": "Not Found"}` | |
| The path matches, the method does not. | 405 | `{"detail": "Method Not Allowed"}` | `Allow` with the allowed methods. |
| The path differs from a route only by a trailing slash. | 307 | Empty. This is a redirect, not an error. `fastapi.RedirectSlashes(false)` turns it off. | `Location` |
| The request is invalid. | 422 | `{"detail": [...]}`, see [Validation errors](#validation-errors-422). | |
| The body cannot be parsed: it is not UTF-8, it is nested too deeply, or an integer has too many digits. | 400 | `{"detail": "There was an error parsing the body"}` | |
| A form or multipart body breaks a form limit, or is not well formed. | 400 | `{"detail": "<message>"}`, see [Form errors](#form-errors). | |
| The body is larger than `fastapi.MaxBodySize` and `Content-Length` says so. | 413 | The text `Content Too Large`. | `Content-Type: text/plain; charset=utf-8` |
| The body grows larger than `fastapi.MaxBodySize` while it is read. | 413 | `{"detail": "Content Too Large"}` | |
| A handler returns an error that nothing handles, or panics. | 500 | The text `Internal Server Error`. | `Content-Type: text/plain; charset=utf-8` |
| The result breaks the response model. | 500 | The text `Internal Server Error`. | `Content-Type: text/plain; charset=utf-8` |
| A credential is missing. | 401 | `{"detail": "Not authenticated"}` | `WWW-Authenticate`, see [Security errors](#security-errors). |

The `404` and `405` answers are `HTTPException` values. You can replace them with `fastapi.StatusExceptionHandler`. A debug app (`fastapi.Debug(true)`) answers a `500` with a traceback page instead.

{* compat/testdata/golden/first-steps/001/responses.json case[not-found] show[response] *}

{* compat/testdata/golden/first-steps/001/responses.json case[method-not-allowed] show[response] headers[content-type,allow] *}

{* compat/testdata/golden/request-body-limits/001/responses.json case[item-over-limit-json] show[response] *}

{* compat/testdata/golden/response-model/004/responses.json case[missing] show[response] *}

See [Request body limits](../advanced/request-body-limits.md) for the two kinds of `413`.

### Form errors { #form-errors }

The messages come from Starlette, and the limits are those of `fastapi.MaxFormFields`, `fastapi.MaxFormFiles`, and `fastapi.MaxFormPartSize`. `N` is the limit, and the size in the `Part exceeded` and `Field exceeded` messages is in KiB.

| Message | Cause |
|---|---|
| `Too many fields. Maximum number of fields is N.` | More form fields than the limit. |
| `Too many files. Maximum number of files is N.` | More files than the limit. |
| `Part exceeded maximum size of NKB.` | A part of a multipart form is larger than the limit. |
| `Field exceeded maximum size of NKB.` | A field of a urlencoded form is larger than the limit. |
| `Missing boundary in multipart.` | A multipart request without a boundary. |
| `Duplicate "Content-Disposition" header.` | A part has the header twice. |
| `Invalid multipart data.` | The multipart data is not well formed. |
| `The Content-Disposition header field "name" must be provided.` | A part has no name. |

{* compat/testdata/golden/request-body-limits/002/responses.json case[doc-6-fields] show[response] *}

## Validation errors (422) { #validation-errors-422 }

An invalid request gets status `422`. The body is `{"detail": [...]}`: a list with one object for each error. All errors of the request are in the list, in this order: path, query, header, cookie, and then the body, with the fields in the order of their declaration. The errors of a provider come before those of the handler, because the framework resolves the dependencies first.

{* compat/testdata/golden/body/001/responses.json case[only-name] show[response] *}

| Key | Meaning |
|---|---|
| `type` | A stable name for the kind of error, such as `missing` or `int_parsing`. |
| `loc` | Where the error is. The first item is the source (`path`, `query`, `header`, `cookie`, or `body`), followed by the names of the fields and the indexes of the lists. |
| `msg` | A message for people, in the wording of pydantic. |
| `input` | The value that was rejected. It is `null` for a missing parameter. For a missing field of a body, it is the object that lacks it. |
| `ctx` | The values that the message was built from, such as the limit. It is left out when there are none. |

The objects of `detail` have no `url` key, unlike the errors of pydantic itself. The `type` and the `msg` are those of pydantic v2, with the message of its Python mode.

A body that is not valid JSON is a single error of the type `json_invalid`. FastAPI words its message `JSON decode error`, and the `loc` holds the position of the error in the text. This error comes before every other check of the request:

{* compat/testdata/golden/body/001/responses.json case[broken-json] show[response] *}

A wrong type of value is reported with the type of the value that the model expected:

{* compat/testdata/golden/body/001/responses.json case[price-text] show[response] *}

### Error types { #validation-error-types }

The `msg` is the message of the type, with the `ctx` values put in the places in braces. `{expected_plural}` is empty for 1 and `s` for any other number. The table lists the 61 types that the framework produces for requests, settings, and other inputs. `model_type` comes from `settings` only. `schema.ErrorMessage` renders the message of any type that pydantic-core knows, and `schema.ErrorCtxKeys` returns its `ctx` keys in pydantic's order.

| Type | Message | `ctx` keys |
|---|---|---|
| `json_invalid` | Invalid JSON: {error} (FastAPI replaces the message of a body with `JSON decode error`) | `error` |
| `recursion_loop` | Recursion error - cyclic reference detected |  |
| `recursion_depth_exceeded` | Recursion error - maximum validation depth exceeded |  |
| `missing` | Field required |  |
| `extra_forbidden` | Extra inputs are not permitted |  |
| `model_type` | Input should be a valid dictionary or instance of {class_name} | `class_name` |
| `model_attributes_type` | Input should be a valid dictionary or object to extract fields from |  |
| `greater_than` | Input should be greater than {gt} | `gt` |
| `greater_than_equal` | Input should be greater than or equal to {ge} | `ge` |
| `less_than` | Input should be less than {lt} | `lt` |
| `less_than_equal` | Input should be less than or equal to {le} | `le` |
| `multiple_of` | Input should be a multiple of {multiple_of} | `multiple_of` |
| `finite_number` | Input should be a finite number |  |
| `too_short` | {field_type} should have at least {min_length} item{expected_plural} after validation, not {actual_length} | `field_type`, `min_length`, `actual_length` |
| `too_long` | {field_type} should have at most {max_length} item{expected_plural} after validation, not {actual_length} | `field_type`, `max_length`, `actual_length` |
| `string_type` | Input should be a valid string |  |
| `string_unicode` | Input should be a valid string, unable to parse raw data as a unicode string |  |
| `string_too_short` | String should have at least {min_length} character{expected_plural} | `min_length` |
| `string_too_long` | String should have at most {max_length} character{expected_plural} | `max_length` |
| `string_pattern_mismatch` | String should match pattern '{pattern}' | `pattern` |
| `enum` | Input should be {expected} | `expected` |
| `dict_type` | Input should be a valid dictionary |  |
| `list_type` | Input should be a valid list |  |
| `tuple_type` | Input should be a valid tuple |  |
| `set_type` | Input should be a valid set |  |
| `bool_type` | Input should be a valid boolean |  |
| `bool_parsing` | Input should be a valid boolean, unable to interpret input |  |
| `int_type` | Input should be a valid integer |  |
| `int_parsing` | Input should be a valid integer, unable to parse string as an integer |  |
| `int_parsing_size` | Unable to parse input string as an integer, exceeded maximum size |  |
| `int_from_float` | Input should be a valid integer, got a number with a fractional part |  |
| `float_type` | Input should be a valid number |  |
| `float_parsing` | Input should be a valid number, unable to parse string as a number |  |
| `bytes_type` | Input should be a valid bytes |  |
| `bytes_too_short` | Data should have at least {min_length} byte{expected_plural} | `min_length` |
| `bytes_too_long` | Data should have at most {max_length} byte{expected_plural} | `max_length` |
| `bytes_invalid_encoding` | Data should be valid {encoding}: {encoding_error} | `encoding`, `encoding_error` |
| `value_error` | Value error, {error} | `error` |
| `literal_error` | Input should be {expected} | `expected` |
| `date_type` | Input should be a valid date |  |
| `date_parsing` | Input should be a valid date in the format YYYY-MM-DD, {error} | `error` |
| `date_from_datetime_parsing` | Input should be a valid date or datetime, {error} | `error` |
| `date_from_datetime_inexact` | `Datetimes provided to dates should have zero time - e.g. be exact dates` |  |
| `time_type` | Input should be a valid time |  |
| `time_parsing` | Input should be in a valid time format, {error} | `error` |
| `datetime_type` | Input should be a valid datetime |  |
| `datetime_parsing` | Input should be a valid datetime, {error} | `error` |
| `datetime_from_date_parsing` | Input should be a valid datetime or date, {error} | `error` |
| `time_delta_type` | Input should be a valid timedelta |  |
| `time_delta_parsing` | Input should be a valid timedelta, {error} | `error` |
| `union_tag_invalid` | Input tag '{tag}' found using {discriminator} does not match any of the expected tags: {expected_tags} | `discriminator`, `tag`, `expected_tags` |
| `union_tag_not_found` | Unable to extract tag using discriminator {discriminator} | `discriminator` |
| `url_type` | URL input should be a string or URL |  |
| `url_parsing` | Input should be a valid URL, {error} | `error` |
| `url_too_long` | URL should have at most {max_length} character{expected_plural} | `max_length` |
| `url_scheme` | URL scheme should be {expected_schemes} | `expected_schemes` |
| `uuid_type` | UUID input should be a string, bytes or UUID object |  |
| `uuid_parsing` | Input should be a valid UUID, {error} | `error` |
| `decimal_parsing` | Input should be a valid decimal |  |
| `ip_any_address` | value is not a valid IPv4 or IPv6 address |  |
| `ip_any_network` | value is not a valid IPv4 or IPv6 network |  |

A `Validate` method that returns a plain error gives `value_error`, with the message `Value error, <text>`. To choose the type and the message yourself, return a `*schema.CustomError`, made with `schema.NewCustomError(type, message, ctx)`. The `{name}` places of its message are filled from `ctx`.

See [Struct tags](struct-tags.md#constraint-tags) for the tags that cause the constraint errors.

### Where the details are { #where-the-details-are }

| Type | Role |
|---|---|
| `schema.ErrorDetail` | One error: `Type`, `Loc`, `Msg`, `Input`, `Ctx`. Its JSON is one object of `detail`. |
| `schema.Loc` | The location, a list of strings and integers. |
| `schema.ValidationError` | A list of `schema.ErrorDetail` values, returned by `schema` and `settings` when a value does not validate. Its `Error()` text has the format of pydantic's `ValidationError`. |
| `schema.CustomError` | An error with a type and a message of your choice, returned from a `Validate` method. |

## Build and definition errors { #build-and-definition-errors }

A mistake in the definition of the app, such as a wrong tag, a missing provider, a dependency cycle, or a scope that is not allowed, is not found when a request comes in. `(*fastapi.App).Build` finds all of them and returns one `*fastapi.BuildError`. `Build` runs by itself on the first request, in `uvicorn.Run`, in the test client, and when OpenAPI is written. The text lists every error as a bullet. This is the text for an app with a misspelled tag and a dependency that has no provider (the words after the bullets can change between versions):

```text
Build failed with 2 error(s):
  - fastapi: GET /b: struct.Q: unknown tag "maxlength"; did you mean "max_length"? (unknown tags are ignored, so a misspelled constraint would be lost)
  - fastapi: no provider for type *sql.DB: register one with fastapi.Provide, ProvideWithCleanup or ProvideValue (on the App or a router), or make it a struct dependency
      required by:
        GET /items/{item_id} (struct.DB (depends ""))
```

An app that fails to build answers every request with `500 Internal Server Error`. With `fastapi.Debug(true)`, it answers with the text of the error. Registration functions panic only for a mistake that is clear at once, such as a `nil` handler or an option that the registration does not accept.

## WebSocket errors { #websocket-errors }

| Situation | Result |
|---|---|
| A `*fastapi.WebSocketException` before the connection is accepted. | An HTTP `403` response. |
| A `*fastapi.WebSocketException` after the connection is accepted. | A close frame with the code and the reason of the error. |
| A `*fastapi.WebSocketRequestValidationError`. | A close with code 1008. The reason is the validation errors as JSON, cut to fit the 123 bytes of a close reason. |
| The client closes the connection. | A receive method returns `*fastapi.WebSocketDisconnect` with the code and the reason. |
| A call at the wrong time. | `fastapi.ErrWebSocketDisconnected`, `fastapi.ErrWebSocketUsage`, or `fastapi.ErrWebSocketMessageType`. Test for them with `errors.Is`. |

## Security errors { #security-errors }

Every security scheme answers a missing or wrong credential with `401` and `{"detail": "Not authenticated"}`, plus a `WWW-Authenticate` header. When a scheme has `DisableAutoError`, the dependency provides an empty value instead (FastAPI: `auto_error=False`).

| Scheme | `WWW-Authenticate` |
|---|---|
| `security.APIKeyHeader`, `security.APIKeyQuery`, `security.APIKeyCookie` | `APIKey` |
| `security.HTTPBasic` | `Basic`, or `Basic realm="..."` when `Realm` is set |
| `security.HTTPBearer` | `Bearer` |
| `security.HTTPDigest` | `Digest` |
| `security.OAuth2`, `security.OAuth2PasswordBearer`, `security.OAuth2AuthorizationCodeBearer`, `security.OpenIDConnect` | `Bearer` |

`security.HTTPBasic` answers `401` also for a header that is present but cannot be decoded. Each scheme has a `NotAuthenticatedError` field to replace the error. A `403` for a missing credential, as FastAPI sent before version 0.122, is written there: see [Use old 403 authentication error status codes](../how-to/authentication-error-status-code.md).

{* compat/testdata/golden/security-first-steps/001/responses.json case[no-auth] headers[content-type,www-authenticate] show[response] *}

{* compat/testdata/golden/security-http-basic-auth/006/responses.json case[no-auth] headers[content-type,www-authenticate] show[response] *}

An `*middleware.AuthenticationError` from an authentication backend is answered with `400` and the message as plain text.

## Errors of other packages { #errors-of-other-packages }

| Type | Package | What it means |
|---|---|---|
| `schema.CompileError` | `schema` | A Go type cannot be used as a model: an unsupported type, or a tag that does not fit. The errors of one type are joined. |
| `schema.JSONParseError` | `schema` | A body that Python's `json.loads` rejects with an exception other than a syntax error. FastAPI answers `400`. |
| `schema.SerializationError` | `schema` | A value cannot be written as JSON. FastAPI answers `500`. |
| `middleware.AuthenticationError` | `middleware` | An authentication backend found credentials that are wrong. |
| `templating.TemplateNotFoundError` | `templating` | A template does not exist, or its name is not allowed. It wraps `fs.ErrNotExist`. |
| `fastapitest.WebSocketCloseError` | `fastapitest` | The server closed the WebSocket of a test session. It has the code and the reason. |
| `fastapitest.WebSocketDenialError` | `fastapitest` | A WebSocket handshake was not accepted. It has the HTTP response. |
| `uvicorn.ConfigError` | `uvicorn` | A wrong server setting, worded like the error of the same option of uvicorn. |
| `uvicorn.ExitError` | `uvicorn` | The process must exit with a code. It is 3 for a startup failure. |
| `uvicorn.ErrForcedExit`, `uvicorn.ErrGracefulTimeout` | `uvicorn` | The shutdown was forced by a second signal, or took longer than the timeout. |
| `openapi.DecodeError` | `openapi` | A JSON value is not a valid OpenAPI object. |
| `fastapi.ErrClientDisconnect` | `fastapi` | The client went away while the body was read. |
| `fastapi.ErrStreamConsumed` | `fastapi` | The body was read again after `(*fastapi.Request).Stream` delivered it. |
| `fastapi.BackgroundError` | `fastapi` | A background task failed or panicked. The response had already been sent. |
| `fastapi.NoMatchFoundError`, `fastapi.PathParamError` | `fastapi` | URL building found no route with that name, or a value that the path refuses. |

## GraphQL errors { #graphql-errors }

A GraphQL response carries errors in an `errors` list, with `message`, `locations`, `path`, and `extensions`. A resolver controls what the client sees by returning a `*graphql.Error`, which has `Message`, `Extensions`, and `Err` (the cause, never sent to the client). `graphql.WithErrorPresenter` replaces the mapping, and `graphql.MaskErrors` hides the message of other errors.

| The resolver returns | `message` | `extensions` |
|---|---|---|
| A `*graphql.Error`. | Its `Message`. | Its `Extensions`. |
| A validation error of an argument. | The first error as `<loc>: <msg>`, and ` (and N more errors)` when there are more. | `{"code": "BAD_USER_INPUT", "detail": [...]}`, with the same list as the `detail` of a `422`. |
| A `*fastapi.HTTPException`. | The `Detail` when it is a string, otherwise the status phrase. The headers are dropped. | `{"code": ..., "status": N}`, and `"detail": Detail` when `Detail` is not a string. The code is `BAD_USER_INPUT` for 400 and 422, `UNAUTHENTICATED` for 401, `FORBIDDEN` for 403, `NOT_FOUND` for 404, `BAD_REQUEST` for other 4xx, and `INTERNAL_SERVER_ERROR` for 5xx. |
| Any other error, or a panic. | `Internal Server Error` when errors are masked (the default, unless the app is in debug mode), otherwise the text of the error. | `{"code": "INTERNAL_SERVER_ERROR"}` |

The HTTP status of a GraphQL response stays `200` for an error in a field. The codes `GRAPHQL_PARSE_FAILED`, `GRAPHQL_VALIDATION_FAILED`, `OPERATION_RESOLUTION_FAILURE`, and `BAD_REQUEST` are for errors of the request itself. See [GraphQL](../graphql/index.md).

## gRPC errors { #grpc-errors }

The error that a gRPC method returns becomes a status by this table, from the top down. Each row is checked against the error chain, from the outside in:

| The method returns | Status |
|---|---|
| An error with a `GRPCStatus()` method, such as `status.Error`. | That status, as it is. |
| An error that a handler of `grpcx.ErrorHandler` handles. | What the handler returns, mapped again by this table. |
| A `*fastapi.HTTPException`. | The code of `grpcx.CodeFromHTTPStatus`, with the detail as the message. |
| A `*fastapi.ResponseValidationError`. This is checked before the next row, because it is also a validation error. | `Internal`, with the message `Internal Server Error`. The error is reported. |
| A validation error. | `InvalidArgument`, with a `google.rpc.BadRequest` detail that lists each field. |
| A panic. | `Internal`, with the message `Internal Server Error`. The error is reported. |
| `context.DeadlineExceeded`. | `DeadlineExceeded` |
| `context.Canceled`, or `fastapi.ErrClientDisconnect`. | `Canceled` |
| Any other error. | `Unknown`, with the text of the error. Register `grpcx.ErrorHandler[error]` to hide it. |

`grpcx.CodeFromHTTPStatus` maps 400, 415, and 422 to `InvalidArgument`; 401 to `Unauthenticated`; 403 to `PermissionDenied`; 404 and 410 to `NotFound`; 405 and 501 to `Unimplemented`; 408 and 504 to `DeadlineExceeded`; 409 to `AlreadyExists`; 412 to `FailedPrecondition`; 413 and 429 to `ResourceExhausted`; 416 to `OutOfRange`; 499 to `Canceled`; 500 to `Internal`; and 502 and 503 to `Unavailable`. Another 4xx is `FailedPrecondition`, another 5xx is `Internal`, and a status below 400 is `Unknown`. See [gRPC](../grpc/index.md).
