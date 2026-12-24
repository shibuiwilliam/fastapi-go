# Behind a Proxy

In production, a proxy such as nginx, Traefik, or a cloud load balancer usually sits between your clients and the app. It ends TLS, adds headers about the client, and sometimes serves the app under a path prefix. This page explains what the app must do so that its redirects, its client addresses, and its docs are right, and what it must not trust.

## Two kinds of information { #two-kinds-of-information }

A proxy changes what the app can see in two ways:

- **Forwarded headers.** The proxy talks to the app over plain `http` from its own address. It tells the app the original scheme and the client address in `X-Forwarded-Proto` and `X-Forwarded-For`.
- **A path prefix.** The proxy serves the app under a prefix, for example `/api/v1`, and removes it before it forwards the request. The app sees `/items/`, and the client uses `/api/v1/items/`. The app needs the prefix (the root path) to build correct URLs.

## Forwarded headers { #forwarded-headers }

Without help, a redirect that the app builds uses the scheme and host it was reached with. Take the example app. Its route is `/items/`, and a request for `/items` is redirected to `/items/`:

{* examples/proxy-headers/main.go region[app] *}

A client that uses `https://mysuperapp.com/items` reaches the proxy, which calls the app with plain `http`. The redirect then points to `http://...`, and the browser downgrades or fails. When the proxy says `X-Forwarded-Proto: https` and the app trusts the proxy, the redirect keeps `https`:

{* examples/proxy-headers/main_test.go region[redirect] hl[3,5] *}

In the test, the client connects from `127.0.0.1`, so it plays the part of the proxy. Two things make this work: the `ProxyHeaders` middleware, and a list of the proxies that the app trusts.

### Trust only your proxy { #trust-only-your-proxy }

Anyone can send a header named `X-Forwarded-For`. The app must read these headers only from the proxy that it trusts. The middleware looks at the address of the peer that opened the connection, and it ignores the headers of any peer that is not in the trusted list. The default list holds only `127.0.0.1`:

{* examples/proxy-headers/main_test.go region[untrusted] *}

The peer here is `198.51.100.4`, so the app keeps what it saw: the scheme is `http` and the client is that peer. The forged `X-Forwarded-For` did nothing.

To trust a proxy at another address, give the middleware the list. The list is the text of `--forwarded-allow-ips`: addresses and networks separated by commas, such as `127.0.0.1, 10.0.0.0/8`. The example reads it from the environment variable `FORWARDED_ALLOW_IPS`:

{* examples/proxy-headers/main.go region[main] *}

The option `middleware.ProxyHeadersForwardedAllowIPs` takes the text, and `"*"` is the only text that trusts every peer. This test uses it:

{* examples/proxy-headers/main_test.go region[allow-ips] *}

/// danger | Do not trust `*` unless nothing else can reach the app
The list `*` trusts every peer, so any client that can open a connection to the app can pick its own address and scheme. Use it only when the network guarantees that only the proxy reaches the app, for example in a private network with no other route in. Otherwise list the addresses of the proxies.
///

When the proxy is trusted, `X-Forwarded-For` gives the address of the client. The proxies append the address that they saw, so the app reads the list from the right and takes the first address that is not trusted. The address is a string that comes from a header. It is not checked to be an IP address, so do not build a path or a query from it without checking it:

{* examples/proxy-headers/main_test.go region[client-address] *}

### The server does it for you { #the-server-does-it-for-you }

When you start the app with the `uvicorn` package (`uvicorn.Main`), the server does the same on its own, with the options `--proxy-headers` (on by default) and `--forwarded-allow-ips` (default `127.0.0.1` and `::1`, or the environment variable `FORWARDED_ALLOW_IPS`). The access log shows the corrected client address. Use `--no-proxy-headers` to turn it off. In `uvicorn.Config` the fields are `NoProxyHeaders` and `ForwardedAllowIPs`.

Use the `middleware.ProxyHeaders` middleware when something other than this server runs the app, or when you want the same behavior in a test.

/// warning | Order matters
`ProxyHeaders` must be the last middleware that you add, so that it is the outermost. `HTTPSRedirect` and your logging read the scheme and the client address that it corrects. It does not change the `Host` header, so `TrustedHost` is not affected by its position. See [Advanced middleware](middleware.md).
///

## A path prefix { #a-path-prefix }

When a proxy serves the app under a prefix and strips it, tell the app the prefix with the root path. Start the server with `--root-path`:

```sh
go run ./examples/proxy-headers --root-path /api/v1
```

In code, `uvicorn.Config.RootPath` is the same setting. In tests, use `fastapitest.RootPath`.

The routes keep their paths, so `/items/` is still `/items/` in the app. The root path changes what the app writes for the outside world:

- The redirects. A request for `/items` is redirected to `/api/v1/items/`.
- The `servers` entry of the OpenAPI document, which gets `{"url": "/api/v1"}` so that Swagger UI sends its requests under the prefix.
- The `openapi_url` of the docs pages, which becomes `/api/v1/openapi.json`.
- The URLs that `request.AbsoluteURL()` and `URLFor` produce.

/// note
The sub-applications page shows the same effect for a mounted app: a mount path becomes the root path of the app, and its OpenAPI `servers` lists it. See [Sub applications](sub-applications.md#check-the-docs).
///

The root path comes only from the server setting, from a mount prefix, and from the test option. The app does not read a header such as `X-Forwarded-Prefix`. If your proxy adds a prefix, set `--root-path` to match.

/// warning | The prefix must be stripped by the proxy
`--root-path` is for a proxy that removes the prefix before it forwards the request. If your proxy forwards the full path with the prefix, the app answers `404`, because it does not have a route under the prefix. Make the proxy strip the prefix, or mount the app under the prefix with [`Mount`](sub-applications.md).
///

## Other things to check { #other-things-to-check }

- **The `Host` header.** A proxy usually forwards the `Host` header of the client. Accept only your own host names with `TrustedHost`, so that a forged `Host` cannot change the URLs that the app writes. See [Advanced middleware](middleware.md#trusted-hosts).
- **HTTPS.** If the proxy ends TLS, redirect `http` to `https` in the proxy, or with `HTTPSRedirect` placed inside `ProxyHeaders`.
- **Body size.** The proxy usually has its own limit for the size of a request body. Decide the limit of the app too, so that it does not depend on the proxy alone. See [Request body limits](request-body-limits.md).

## Recap { #recap }

- A proxy hides the scheme, the client address, and the prefix from the app. `ProxyHeaders` (or `--proxy-headers`) restores the first two, and `--root-path` the third.
- Trust the headers only from the addresses of your proxies. Do not use `*` unless only the proxy can reach the app.
- Put `ProxyHeaders` outermost, and use `TrustedHost` for the `Host` header.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **Forwarded headers are a middleware or a server option.** FastAPI delegates them to the server (`--forwarded-allow-ips` of uvicorn). FastAPI Go has the same options on the `uvicorn` package, plus the `middleware.ProxyHeaders` middleware for other servers. Both use the same code, which was compared with uvicorn's.
* **The default trust is local only.** As in uvicorn, only `127.0.0.1` (and `::1` for the server) is trusted until you set the list.
* **The root path is a server setting.** FastAPI also accepts `FastAPI(root_path=...)`. FastAPI Go reads the root path from the server (`--root-path`, `uvicorn.Config.RootPath`), from mounts, and from the test option. It does not read `X-Forwarded-Prefix`.
* **The client is not validated.** As in uvicorn, the client is the text from `X-Forwarded-For`, not an IP address.
* **No `root_path` option on the app.** `fastapi.New` has no `root_path` argument.

See also: [Intentional differences](../compatibility/differences.md).
