# Advanced Middleware

The [middleware tutorial](../tutorial/middleware.md) shows how to write your own middleware. This page covers the ready-made ones in the `middleware` package that you reach for in production: redirect to HTTPS, accept only known host names, and compress responses. It also says in which order middleware runs, which matters for each of them.

## What a middleware is { #what-a-middleware-is }

A middleware is a `func(http.Handler) http.Handler`. It wraps the handler of the app and can act before and after it. `fastapi.Middleware` is an alias of that type, so any middleware written for `net/http`, such as one from chi or from your own code, works with `app.AddMiddleware`. For example, `app.AddMiddleware(middleware.GZip())` adds compression.

`AddMiddleware` has two rules:

- **The last one added is the outermost.** A request meets the middleware in the reverse order of the calls. The middleware that you add last sees the request first and the response last.
- **Add middleware before the app is built.** After the first request, `uvicorn.Run`, or `Build`, `AddMiddleware` panics.

All the middleware is inside the layer that turns a panic into a `500` response, and outside the exception handlers. So a panic in a middleware answers `500`, and an `HTTPException` returned below a middleware has already become a response when the middleware sees it.

Each example of this page is a small app with one middleware. The example program takes the app from the flag `--tutorial`. For instance:

```sh
go run ./examples/advanced-middleware --tutorial 002
```

The apps share this route:

{* examples/advanced-middleware/main.go region[hello] *}

## HTTPS redirect { #https-redirect }

`middleware.HTTPSRedirect()` answers every `http` request with a redirect to the same URL on `https`. A `ws` handshake goes to `wss`:

{* examples/advanced-middleware/main.go region[https-redirect] hl[3] *}

The status is `307`, so a client repeats the same method and body at the new address. A request that is already `https` passes through:

{* compat/testdata/golden/advanced-middleware/001/responses.json case[http-redirect-query] headers[content-type,location] *}

The port is kept, except for 80 and 443, which are dropped. The middleware does not translate a port, so `http://example.com:8080/` goes to `https://example.com:8080/`:

{* compat/testdata/golden/advanced-middleware/001/responses.json case[http-port] headers[location] *}

The middleware redirects `POST` requests too, and the docs routes such as `/openapi.json`. This case is a `POST`:

{* compat/testdata/golden/advanced-middleware/001/responses.json case[http-post] headers[location] *}

/// warning | Behind a proxy that ends TLS
The middleware looks at the scheme of the request that it receives. When a proxy ends TLS and forwards plain `http` to the app, every request looks like `http`, and the middleware would redirect all of them. Put the `ProxyHeaders` middleware outside of it, so that the scheme comes from `X-Forwarded-Proto`, and trust only your proxy. See [Behind a proxy](behind-a-proxy.md).
///

## Trusted hosts { #trusted-hosts }

The `Host` header comes from the client. An app that builds links or redirects from it can be made to write the address of an attacker, which is a Host header attack. `middleware.TrustedHost` answers `400` to a request whose host is not in a list:

{* examples/advanced-middleware/main.go region[trusted-host] hl[3] *}

A pattern is one of these:

- A host name such as `example.com`. It is compared without regard to case, and the port is ignored.
- `*.example.com`, which matches any subdomain at any depth, but not `example.com` itself. Write both, as the example does.
- `*`, which allows every host. Pass `[]string{"*"}` on purpose when you want that.

A host that does not match gets a plain-text `400`:

{* compat/testdata/golden/advanced-middleware/002/responses.json case[invalid] headers[content-type] *}

The match is on the whole host. `example.com.evil.com` and `xexample.com` do not match:

{* compat/testdata/golden/advanced-middleware/002/responses.json case[only-wildcard-suffix,no-www] *}

The check also covers the docs routes. A host that is not allowed cannot read `/openapi.json` either:

{* compat/testdata/golden/advanced-middleware/002/responses.json case[openapi-invalid] *}

/// danger | An empty list panics, on purpose
`TrustedHost` panics when you register it with a `nil` or empty list. This makes a list that you read from the environment or a file, and that turns out empty, fail at startup instead of letting every host in. To allow every host, say so with `[]string{"*"}`.
///

The middleware checks the `Host` header that the server received. Neither `ProxyHeaders` nor this middleware reads `X-Forwarded-Host`, and `ProxyHeaders` does not change `Host`. When a proxy rewrites the `Host` header to an internal name, configure the proxy to pass the original `Host` through, so that the app sees the name that the client used. Do not add the internal name to the list, because that weakens the check.

When a request for `example.com` is refused and `www.example.com` is allowed, the answer is a `307` redirect to the `www` address. Turn it off with `middleware.TrustedHostWWWRedirect(false)`.

## GZip { #gzip }

`middleware.GZip` compresses a response for a client whose `Accept-Encoding` header contains `gzip`. The options are `GZipMinimumSize` (the smallest body to compress, 500 bytes by default), `GZipCompressLevel` (0 to 9, or -1 for the default), and `GZipExcludeContentTypes`:

{* examples/advanced-middleware/main.go region[gzip] hl[3] *}

A compressed response has `Content-Encoding: gzip` and `Vary: Accept-Encoding`, and its `Content-Length` is the compressed size. A response that is not compressed because it is small passes unchanged:

{* compat/testdata/golden/advanced-middleware/003/responses.json case[small] *}

The page of the docs is over the minimum, so a client that accepts gzip gets it compressed. This request shows what the client sends; the answer carries the two headers above:

{* compat/testdata/golden/advanced-middleware/003/responses.json case[docs-gzip] show[request] *}

These responses are never compressed: a response that has a `Content-Encoding` already, a `206` partial response, a response of an excluded content type (server-sent events among them by default), and a response without a body.

/// note
The middleware reads the first `Accept-Encoding` header and looks for the text `gzip`. It does not read quality values, so `gzip;q=0` still counts as accepting gzip, as in Starlette.
///

A streamed response, which is written in several pieces or flushed, is compressed from the first byte, whatever its size, and each piece is flushed so that the client can decode it as it arrives. Because the middleware holds back the first piece until it sees a second write, a flush, or the end, a handler that streams should flush after every piece.

/// warning | Compression and secrets
Compressing a response that contains a secret and also reflects attacker-chosen text can leak the secret by the size of the output (the BREACH attack). If a page both shows a secret, such as a CSRF token, and echoes input, do not compress it, or exclude its content type with `GZipExcludeContentTypes`.
///

## Other middleware in the package { #other-middleware-in-the-package }

The `middleware` package has more:

| Middleware | What it does | Page |
|---|---|---|
| `middleware.CORS` | Answers cross-origin requests and preflights. | [CORS](../tutorial/cors.md) |
| `middleware.ProxyHeaders` | Reads `X-Forwarded-For` and `X-Forwarded-Proto` from trusted proxies. | [Behind a proxy](behind-a-proxy.md) |
| `middleware.SessionMiddleware` | A signed cookie session. | [Reference](../reference/middleware.md) |
| `middleware.AuthenticationMiddleware`, `middleware.Requires` | A backend that authenticates requests, and a guard for scopes. | [Reference](../reference/middleware.md) |
| `fastapi.HTTPMiddleware` | Writes a middleware as a function of the request and a `next` call. | [Middleware](../tutorial/middleware.md) |

/// tip | Order matters
Put `ProxyHeaders` outermost (add it last). `HTTPSRedirect` then sees the scheme that `ProxyHeaders` sets from `X-Forwarded-Proto`. `ProxyHeaders` does not touch the host, so `TrustedHost` is not affected by its position.
///

## Recap { #recap }

- A middleware is a `func(http.Handler) http.Handler`, added with `app.AddMiddleware` before the app is built. The last one added is the outermost.
- `HTTPSRedirect` answers `307`, and needs `ProxyHeaders` outside it when a proxy ends TLS.
- `TrustedHost` takes a list that cannot be empty, matches whole host names, and also covers the docs routes.
- `GZip` skips small, already encoded, and excluded responses, and follows Starlette's reading of `Accept-Encoding`.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **Plain `net/http` middleware.** FastAPI takes ASGI middleware classes with `add_middleware(Class, **options)`. FastAPI Go takes a `func(http.Handler) http.Handler` built by a function with options, such as `middleware.GZip(middleware.GZipMinimumSize(1000))`. Third-party ASGI middleware has no counterpart. Use a `net/http` middleware.
* **`TrustedHost` rejects an empty list.** In Starlette, `None` allows every host and `[]` allows none. FastAPI Go panics at registration for `nil` and for an empty list, and uses `[]string{"*"}` for every host.
* **GZip details.** An empty body and `204` and `304` responses pass through unchanged. Starlette compresses an empty body. There is no `thread_minimum_size`, because there is no event loop. A response that declares a `Trailer` is not compressed. A compression level outside `-1` to `9` panics at registration.
* **Misuse fails early.** `AddMiddleware` panics for a `nil` middleware and after the app is built.
* **Same answers.** The answers of the middleware were compared with Starlette in thousands of requests, apart from the differences above.

See also: [Intentional differences](../compatibility/differences.md).
