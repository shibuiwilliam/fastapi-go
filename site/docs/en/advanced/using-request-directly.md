# Using the Request Directly

Until now you declared the parts of the request that you need, with their types, and the framework validated and documented them. Sometimes you need the request itself, for example to read the address of the client. This page shows how to ask for the `*fastapi.Request`, and what to keep in mind when you use it.

## Ask for the request { #ask-for-the-request }

Add a field of the type `*fastapi.Request` to the input struct. The framework injects the current request into it. The other fields are read and validated as usual:

{* examples/using-request-directly/main.go region[result,app] hl[8,9,11] *}

The field `Request` has no tag. A field of an injected type, such as `*fastapi.Request`, needs none. The handler reads the client address with `Client()` and the path value from the validated field `ItemID`.

Run it from the root of the repository:

```sh
go run ./examples/using-request-directly
```

Then open `http://127.0.0.1:8000/items/foo`. The tests of the example run in-process, where the client host is `testclient`:

{* compat/testdata/golden/using-request-directly/001/responses.json case[foo] *}

With a real server, `Client()` is the address of the peer that opened the connection. When the app runs behind a proxy, that is the proxy, unless you [enable proxy headers](behind-a-proxy.md) for the proxies that you trust.

/// info | Technical details
`fastapi.Request` embeds the `*http.Request` of `net/http`, so `r.Method`, `r.Header`, `r.URL`, `r.Context()`, and `r.PathValue` are there too. The other methods follow Starlette's `Request`. Where a Starlette name collides with `net/http` or with Go, the method has another name, as the table shows.
///

## The request in OpenAPI { #the-request-in-openapi }

The framework knows nothing about what you read from the request by hand. The OpenAPI document of the route lists only the declared parameters, here `item_id`:

{* compat/testdata/golden/using-request-directly/001/openapi.json path[$.paths./items/{item_id}.get.parameters] *}

If a client has to send a header or a query parameter, declare it with a tag in the input struct instead. Then it is validated, converted, and documented. Read it from the request only when a declaration cannot express what you need.

## What the request has { #what-the-request-has }

| Starlette | FastAPI Go | Notes |
|---|---|---|
| `request.client` | `Client()` | An `Address` with `Host` and `Port`. The zero value means unknown, for example for a unix socket. |
| `request.url` | `AbsoluteURL()` | Built from the scheme, the `Host` header, the path, and the query string. |
| `request.base_url` | `BaseURL()` | The root URL of the top-level app, with a trailing slash. |
| `request.headers` | `Headers()` | Names are case-insensitive. |
| `request.query_params` | `QueryParams()` | `Get` returns the last value of a repeated key. |
| `request.cookies` | `CookieMap()` | A map from name to value. |
| `request.path_params` | `PathParams()` | The raw path values, before validation. |
| `await request.body()` | `BodyBytes()` | Reads and caches the whole body. |
| `await request.json()` | `JSON(&v)` | Decodes the body into `v`. |
| `await request.form()` | `FormData()` | Parses a urlencoded or multipart body. |
| `request.stream()` | `Stream()` | Iterates the body in chunks, without caching it. |
| `await request.is_disconnected()` | `IsDisconnected()` | True once the client has gone away. |
| `request.state` | `State()` | The state of this request, shared by everything that handles it. Safe for concurrent use. |
| `request.app` | `App()` | The `*fastapi.App` that handles the request. |
| `request.url_for(...)` | `URLFor(name, params)` | The URL of a named route. |
| `request.scope["root_path"]` | `RootPath()` | The root path of the app that serves the request, including the prefixes of the mounts. |

For most of these, a declared field is the better choice: a tag on the input struct reads the value, validates it, and documents it. The request is for the rest.

/// danger | The Host header and the client address come from the client
`AbsoluteURL()` uses the `Host` header, and the client controls that header. If you put the URL in a redirect or in an email, an attacker can make your app write their host name. Use the `TrustedHost` middleware (see [Middleware](middleware.md)) to accept only the host names that you expect. Likewise, `Client()` is only as trustworthy as the network between the client and the server.
///

## Read the body yourself { #read-the-body-yourself }

Reading the body is a choice between two methods:

- `BodyBytes()` reads the whole body once, caches it, and returns the bytes. Later calls, and `JSON` and `FormData`, use the cached bytes. Use it when the body is small and you need all of it.
- `Stream()` yields the body in chunks and does not keep it. Use it for a large upload, so that the memory use does not grow with the size of the body.

Both read through the size limit of the app, so a body over the limit is an error, not an unbounded read. See [Request body limits](request-body-limits.md). After `Stream` has delivered the body, `BodyBytes` returns `ErrStreamConsumed`, because the bytes are gone. A client that disconnects in the middle gives `ErrClientDisconnect`.

/// warning | One goroutine at a time
A request caches the values that it derives, such as the headers, the query, and the body. It is meant for one goroutine at a time. Only `Context()` and `IsDisconnected()` are safe to call from other goroutines. If a handler starts goroutines, give them the values that they need, not the request.
///

## Recap { #recap }

- Add a `*fastapi.Request` field to the input struct to get the request. No tag is needed.
- Prefer declared fields for anything that a client must send: they are validated and documented, and the request is not.
- `Client()` and `AbsoluteURL()` depend on the network and on the `Host` header. Do not trust them without a proxy configuration and `TrustedHost`.
- Read a body with `BodyBytes()` when it is small and with `Stream()` when it is large, and keep a request in one goroutine.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **An injected field, not a parameter type.** FastAPI recognizes a parameter typed `Request`. FastAPI Go recognizes a field of the type `*fastapi.Request` in the input struct.
* **`Request` embeds `*http.Request`.** The `net/http` fields and methods are available directly. Starlette names that collide with them are renamed: `url` is `AbsoluteURL()`, `cookies` is `CookieMap()`, `body()` is `BodyBytes()`, `json()` is `JSON()`, `form()` is `FormData()`, and `stream()` is `Stream()`.
* **Header order.** `Headers()` lists `host` first and the other names in ascending order, because `net/http` does not keep the arrival order.
* **Query values.** `QueryParams().Get` returns the last value of a repeated key, like Starlette. Converting to `url.Values` gives the first value.
* **Unknown client.** For a unix socket, `Client()` returns the zero `Address`, where Starlette has `None`.
* **Methods return errors.** `BodyBytes`, `JSON`, and `FormData` return an `error`, where Starlette raises.

See also: [Intentional differences](../compatibility/differences.md).
