# Request Body Limits

A client chooses how much data to send, and your app reads it. Without a limit, one client can send a body that is gigabytes large and use up the memory or the disk of your server. This page shows how to limit the body of a request, and the form limits, for the whole app, for a router, and for a single route.

/// danger | By default, nothing is limited
As in FastAPI, a new app does not limit the size of a request body. The framework does not cut it. Anyone who can reach an app can send a body of any size to it, so an app that is open to the internet needs a limit. Set `fastapi.MaxBodySize`, or use the preset `fastapi.SafeLimits()` that is described [below](#safe-limits-for-a-public-server). A reverse proxy in front of the app can also limit the body, but the app should not depend on that alone.
///

## Limit the body { #limit-the-body }

`fastapi.MaxBodySize(n)` sets the largest body, in bytes, that a request may have. You can give it to `fastapi.New`, to `fastapi.NewRouter`, to `IncludeRouter`, and to a route. The innermost limit that is set wins: a route over its router, a router over the app. A mounted `*fastapi.App` inherits the limit of its parent unless it sets its own.

The example sets 1 MiB for the app, 100 MiB for a router of uploads, and 10 MiB for one route of that router:

{* examples/request-body-limits/main.go region[app-limit] hl[2,3,18] *}

The limit is the whole body. For a multipart form, all the files and fields count together. The framework counts the bytes as it reads them, whatever the `Content-Length` header says. A limit of `0` allows only an empty body.

A request that fits the limit is served as usual. Here a JSON body of the size of the limit is accepted:

{* compat/testdata/golden/request-body-limits/001/responses.json case[item-exactly-limit] show[response] *}

### What the client gets { #what-the-client-gets }

There are two answers, depending on whether the client declared the size of the body.

When the `Content-Length` header is over the limit, the framework refuses the request before it reads the body. Whatever the handler wrote, the response is replaced by a plain-text `413`:

{* compat/testdata/golden/request-body-limits/001/responses.json case[item-over-limit-json] show[response] *}

When the body grows over the limit while it is being read, for example in a chunked request or when `Content-Length` is a lie, the read fails. The error is an `*http.MaxBytesError` and an `HTTPException` with `413`, and the exception layer answers with JSON: `{"detail": "Content Too Large"}`.

The router and the route have their own limits. A file of about 10 MiB passes the route that allows 10 MiB, and one a little over is refused:

{* compat/testdata/golden/request-body-limits/001/responses.json case[upload-small-just-under] show[response] *}

{* compat/testdata/golden/request-body-limits/001/responses.json case[upload-small-over] show[response] *}

The same file passes through the router's route, which allows 100 MiB:

{* compat/testdata/golden/request-body-limits/001/responses.json case[upload-over-small-but-ok-in-router] show[response] *}

The limit also applies when your code reads the body by hand. `Request.BodyBytes`, `Request.Stream`, `Request.FormData`, and `io.ReadAll(r.Body)` all fail when the body is over it. See [Using the request directly](using-request-directly.md).

The test of the example shows the limits at work, with real sizes:

{* examples/request-body-limits/main_test.go region[test-limits] *}

/// note
The limit does not apply to WebSockets or to the lifespan. For a WebSocket, set the size of a message with `--ws-max-size`. See [WebSockets](websockets.md).
///

## Form limits { #form-limits }

A form has its own limits, which are independent of the size of the body. They protect against forms with very many small parts, and against a single huge text field:

| Option | What it limits | Default |
|---|---|---|
| `fastapi.MaxFormFiles(n)` | The number of uploaded files. | 1000 |
| `fastapi.MaxFormFields(n)` | The number of fields that are not files. | 1000 |
| `fastapi.MaxFormPartSize(n)` | The size in bytes of one text part. It is held in memory. It does not apply to files. | 1 MiB |

They take the same places as `MaxBodySize`, and each one is inherited on its own. This app limits the fields of the whole app, and the part size of one route:

{* examples/request-body-limits/main.go region[form-limits] hl[2,12] *}

A form with more fields than the limit is refused with `400`:

{* compat/testdata/golden/request-body-limits/002/responses.json case[doc-6-fields] show[response] *}

A text part over the size limit of its route is refused too:

{* compat/testdata/golden/request-body-limits/002/responses.json case[doc-multipart-part-over-route] show[response] *}

/// warning | Every uploaded file costs a file descriptor
The framework keeps an uploaded file in memory up to 1 MiB. A file larger than that moves to a temporary file, which stays open until the request ends and holds one file descriptor. The framework also parses the form before it runs the dependencies, so even a client that is not logged in can make the server hold as many descriptors as `MaxFormFiles` allows, by sending that many files that are over 1 MiB. The default of 1000 is almost all of the 1024 descriptors that a typical Linux process has. Set a lower number for any route that accepts files.
///

## Safe limits for a public server { #safe-limits-for-a-public-server }

`fastapi.SafeLimits()` sets a group of limits that suit a server that is open to the internet. It is an option of the app, and it sets only the limits that the app does not set itself. The values are:

| Limit | Value | Notes |
|---|---|---|
| `MaxBodySize` | 100 MiB | The whole body. This is also the only limit on the size of one uploaded file. |
| `MaxFormFiles` | 100 | Lower than the default of 1000, because of the file descriptors. |
| `MaxFormFields` | 1000 | The same as the default, made explicit. |
| `MaxFormPartSize` | 1 MiB | The same as the default, made explicit. It does not apply to files. |

The example app has a route for uploads with the preset, and a route that needs more than 100 MiB and so sets its own `MaxBodySize`:

{* examples/request-body-limits/main.go region[safe-limits] hl[2,10] *}

The 101st file of a form is refused with `400`:

{* examples/request-body-limits/main_test.go region[test-safe-limits] hl[11,12,13] *}

/// warning | 100 MiB is a value for uploads
JSON and urlencoded bodies are read into memory whole, so 100 MiB is also the amount that one request can make the server buffer. One hundred simultaneous requests can hold 10 GiB. For a route that does not accept uploads, set a much lower `MaxBodySize` yourself, a few hundred KiB for a typical JSON API. The innermost limit wins.
///

A limit that the app sets itself keeps its value, whichever order you write `SafeLimits()` and `MaxBodySize(n)` in `fastapi.New`. To lift the app limit again after `SafeLimits()`, write `fastapi.MaxBodySize(math.MaxInt64)`. A negative value is an error when the app is built.

## Recap { #recap }

- A new app has no body limit. Add `fastapi.MaxBodySize`, or `fastapi.SafeLimits()`, to every app that a client you do not trust can reach.
- The innermost limit wins: route, router, include, app. A mounted app inherits its parent's.
- An over-limit `Content-Length` is a plain-text `413`. A body that grows over the limit while it is read is a `413` with JSON.
- The form limits are separate: files, fields, and the size of a text part.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **Options, not constructor arguments.** FastAPI writes `FastAPI(max_body_size=...)` and `form_limits={"max_fields": ...}`. FastAPI Go uses the options `MaxBodySize`, `MaxFormFiles`, `MaxFormFields`, and `MaxFormPartSize`, which take the same places.
* **The default is the same: no limit.** FastAPI Go does not change it, so that the behavior is the same as FastAPI's. The opt-in `fastapi.SafeLimits()` is an extension that FastAPI does not have.
* **The error type.** A read that fails is a `*limitError` that wraps `*http.MaxBytesError` and an `*HTTPException`. Use `errors.As` for `*http.MaxBytesError` or `*fastapi.HTTPException`. A direct type assertion does not work.
* **A handler is stopped differently.** FastAPI aborts the handler with an exception. FastAPI Go makes the writes of the handler fail, as when a client has gone, so the handler ends by itself. A background task of the response does not start, as in FastAPI, and the cleanup of dependencies still runs.
* **The 404 and 405 of an included router.** The default 404 and 405 handlers of an included router are not wrapped by the limit of the include. FastAPI wraps them.

See also: [Intentional differences](../compatibility/differences.md).
