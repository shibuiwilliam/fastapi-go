# Response Cookies

A route can ask the browser to store a cookie, by adding a `Set-Cookie` header to the response. This page shows how to set a cookie on a response that you return, and on the response that the framework builds for you. [Cookie Parameters](../tutorial/cookie-params.md) shows how to read the cookies of a request.

Both examples answer with this small body:

{* examples/response-cookies/main.go region[message] *}

## A cookie on a returned response { #a-cookie-on-a-returned-response }

Every response type has the method `SetCookie`. It takes a `*http.Cookie` from `net/http`, so you use the same struct that you know from the standard library:

{* examples/response-cookies/main.go region[tutorial001] hl[5] *}

The response has the `Set-Cookie` header:

{* compat/testdata/golden/response-cookies/001/responses.json case[cookie] show[response] headers[content-type,set-cookie] *}

## A cookie on the injected response { #a-cookie-on-the-injected-response }

When the handler returns data, add the cookie to the temporary response that the framework injects. Declare a field of the type `*fastapi.Response` in the input struct, and call `SetCookie` on it:

{* examples/response-cookies/main.go region[tutorial002] hl[3:5,6] *}

The cookies of the injected response are copied to the response that the framework builds from the result. The response model and the documentation work as usual, and the header is the same as before:

{* compat/testdata/golden/response-cookies/002/responses.json case[cookie] show[response] headers[content-type,set-cookie] *}

/// warning | Not for a returned response
As with headers, the framework does not merge the injected response into a response that the handler returns. Set the cookie on the one that you return.
///

## The attributes of a cookie { #the-attributes-of-a-cookie }

`SetCookie` writes the header the way Starlette does. An empty `Path` becomes `/`, and the zero value of `SameSite` becomes `Lax`. The other attributes come from the fields of `http.Cookie`:

| Field of `http.Cookie` | Attribute |
|---|---|
| `Domain` | `Domain` |
| `Expires` | `expires`, written as an HTTP date in GMT |
| `MaxAge` | `Max-Age`. A negative value writes `Max-Age=0`. |
| `HttpOnly` | `HttpOnly` |
| `Secure` | `Secure` |
| `SameSite` | `SameSite`. `http.SameSiteDefaultMode` leaves it out. |
| `Partitioned` | `Partitioned` |

/// danger | Protect cookies that hold a session
A cookie that identifies a user must not be readable by scripts, and a browser must not send it over plain HTTP. Set `HttpOnly: true` and `Secure: true` on such a cookie, and choose `SameSite` on purpose.
///

## Delete a cookie { #delete-a-cookie }

`DeleteCookie` writes a cookie with `Max-Age=0` and an `expires` of the current time, which makes the browser drop it. Give the name, the path, and the domain of the cookie that you want to delete. A browser deletes only a cookie whose `Path`, `Domain`, `Secure`, and `Partitioned` attributes match the ones it stored. For a cookie that was set with `Secure` or `Partitioned`, pass the options `fastapi.CookieSecure(true)` or `fastapi.CookiePartitioned(true)`. The options `fastapi.CookieHTTPOnly(true)` and `fastapi.CookieSameSite(...)` change the other attributes. Without options, the cookie is written with `SameSite=lax`.

/// note | Invalid names panic
`SetCookie` and `DeleteCookie` panic when the name is not a valid cookie name, for example an empty name, or a name that contains a space. A name is a programming error, as in Starlette. If a name comes from outside, check it first with `fastapi.ValidCookieName`.
///

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **A cookie is an `http.Cookie`.** FastAPI calls `response.set_cookie(key=..., value=..., ...)` with keyword arguments. FastAPI Go takes the struct of the standard library, so the attributes are fields.
* **Some values behave differently.** `Partitioned` works with every Go version, while Starlette raises an error on Python versions before 3.14. A value above U+00FF is written as UTF-8 (Starlette raises an error). A `Path` or `Domain` with a `;`, a control character, or a non-ASCII byte is dropped, so that a value cannot inject attributes. An empty `Path` cannot mean "no path" and becomes `/`.
* **The headers match.** The `Set-Cookie` header of both examples is the same as Starlette's, attribute by attribute.

See also: [Compatibility differences](../compatibility/differences.md) and [Response Headers](response-headers.md).
