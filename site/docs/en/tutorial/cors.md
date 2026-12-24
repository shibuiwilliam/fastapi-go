# CORS (Cross-Origin Resource Sharing)

CORS, or Cross-Origin Resource Sharing, is about a frontend that runs in a browser and calls a backend at a different origin. The browser lets the frontend read the answer only if the backend allows it. This page shows how to allow it with `middleware.CORS`.

For the background, see the [Mozilla documentation on CORS](https://developer.mozilla.org/en-US/docs/Web/HTTP/CORS).

## Origin { #origin }

An origin is the combination of the protocol (`http` or `https`), the domain (`myapp.com`, `localhost`, `localhost.tiangolo.com`), and the port (`80`, `443`, `8080`).

So all of these are different origins:

* `http://localhost`
* `https://localhost`
* `http://localhost:8080`

They are all on `localhost`, but they use different protocols or ports, so they are different origins.

## Steps { #steps }

Say that you have a frontend that runs in the browser at `http://localhost:8080`, and its JavaScript talks to a backend at `http://localhost`. You did not write a port, so the browser assumes the default port `80`.

The browser sends an HTTP `OPTIONS` request to the backend. If the backend answers with the headers that authorize the origin `http://localhost:8080`, the browser lets the JavaScript of the frontend send its request.

For this to work, the backend must have a list of allowed origins. Here the list has to include `http://localhost:8080`.

## Wildcards { #wildcards }

You can also write `"*"`, a wildcard, to say that every origin is allowed.

That allows only some kinds of communication. It excludes everything that has credentials: cookies, and `Authorization` headers such as the ones of bearer tokens. So for everything to work, name the allowed origins.

## Use the CORS middleware { #use-the-cors-middleware }

`middleware.CORS` returns the middleware. You add it to the app with `app.AddMiddleware`, as shown in [Middleware](middleware.md):

* Create the list of allowed origins, as strings.
* Pass the list with `middleware.CORSAllowOrigins`, and add the other options.
* Add the result to the app.

You can also say whether your backend allows credentials, specific HTTP methods or all of them with `"*"`, and specific HTTP headers or all of them with `"*"`.

{* examples/cors/main.go region[cors] hl[3:13] *}

The defaults of the middleware are restrictive. You must enable the origins, the methods, and the headers that browsers may use in a cross-origin context.

These options are available:

| Option | What it does | Default |
|---|---|---|
| `CORSAllowOrigins(origins...)` | The origins that may make cross-origin requests, for example `"https://example.org"`. `"*"` allows any origin. | none |
| `CORSAllowOriginRegex(pattern)` | A regular expression that an origin must match in full, for example `https://.*\.example\.org`. | none |
| `CORSAllowMethods(methods...)` | The HTTP methods allowed for cross-origin requests. `"*"` stands for every standard method. | `GET` |
| `CORSAllowHeaders(headers...)` | The request headers allowed for cross-origin requests. `"*"` allows any header. | none |
| `CORSAllowCredentials(allow)` | Tells the browser that cookies and authorization headers may be sent. | `false` |
| `CORSAllowPrivateNetwork(allow)` | Answers a preflight request that asks for private network access. Without it, such a request is refused. | `false` |
| `CORSExposeHeaders(headers...)` | The response headers that the browser may show to the script. | none |
| `CORSMaxAge(seconds)` | How long a browser may cache the answer to a preflight request. | `600` |

The headers `Accept`, `Accept-Language`, `Content-Language`, and `Content-Type` are always allowed for simple CORS requests.

/// warning | Credentials and wildcards
Browsers do not accept a wildcard in the answer to a request with credentials. When you set `CORSAllowCredentials(true)`, name the origins, the methods, and the headers. The middleware helps: an allowed origin is always answered with its own name, never `*`, and `"*"` for the methods is answered as the list of the methods. But the explicit list is easier to read and to review.
///

The regular expression of `CORSAllowOriginRegex` uses the package `regexp`. `CORS` panics when the expression does not compile, as `regexp.MustCompile` does.

The middleware answers two kinds of requests.

### CORS preflight requests { #cors-preflight-requests }

A preflight request is an `OPTIONS` request with the headers `Origin` and `Access-Control-Request-Method`. The middleware answers it itself, with the CORS headers, and with status `200` or `400` as information for the client. The app does not see the request.

In this example, the origin is allowed and the browser asks for the header `X-Example`:

{* compat/testdata/golden/cors/001/responses.json case[preflight] headers[access-control-allow-origin,access-control-allow-credentials,access-control-allow-methods,access-control-allow-headers,access-control-max-age,content-type] *}

The method list `*` is answered as the list of the standard methods, and the headers that the browser asked for are repeated in `Access-Control-Allow-Headers`.

When the origin is not allowed, the answer is `400`, and the text says what was refused:

{* compat/testdata/golden/cors/001/responses.json case[preflight-not-allowed-origin] headers[access-control-allow-origin,access-control-allow-credentials,content-type] *}

### Simple requests { #simple-requests }

A simple request is any request that has an `Origin` header. The middleware passes the request through as usual, and adds the CORS headers to the response:

{* compat/testdata/golden/cors/001/responses.json case[with-origin] headers[access-control-allow-origin,access-control-allow-credentials,vary,content-type] *}

A request without an `Origin` header gets none of the other CORS headers. It gets only `Vary: Origin`:

{* compat/testdata/golden/cors/001/responses.json case[simple] headers[content-type,vary] *}

When the origin is not allowed, the middleware still passes the request through, but the response has no `Access-Control-Allow-Origin`. The server does not refuse the request. The browser does not give the answer to the script:

{* compat/testdata/golden/cors/001/responses.json case[not-allowed-origin] headers[access-control-allow-origin,access-control-allow-credentials,vary,content-type] *}

The answers to errors carry the headers too, because the middleware is outside the exception handlers. This is what lets the script read a `404` or a `422`:

{* compat/testdata/golden/cors/001/responses.json case[not-found-with-origin] headers[access-control-allow-origin,access-control-allow-credentials,content-type] *}

The `Vary` header names `Origin` wherever the answer depends on it, so that a cache does not serve the answer of one origin to another.

## More info { #more-info }

For more about CORS, read the [Mozilla CORS documentation](https://developer.mozilla.org/en-US/docs/Web/HTTP/CORS). For the other ready-made middleware, see [Advanced Middleware](../advanced/middleware.md).

## Recap { #recap }

- A browser lets a frontend read the answer from a backend at another origin only if the backend allows that origin.
- `middleware.CORS` answers preflight requests itself, and adds the CORS headers to the other responses.
- The defaults allow no origin, only `GET`, and no extra headers. Enable what you need.
- With credentials, name the origins, methods, and headers.
- An origin that is not allowed gets the answer without `Access-Control-Allow-Origin`, and a preflight request from it gets `400`.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **A function with options.** FastAPI uses `app.add_middleware(CORSMiddleware, allow_origins=origins, ...)`. FastAPI Go uses `app.AddMiddleware(middleware.CORS(middleware.CORSAllowOrigins(origins...), ...))`. The options are named `CORSAllowOrigins`, `CORSAllowOriginRegex`, `CORSAllowMethods`, `CORSAllowHeaders`, `CORSAllowCredentials`, `CORSAllowPrivateNetwork`, `CORSExposeHeaders`, and `CORSMaxAge`.
* **Regular expressions.** `CORSAllowOriginRegex` takes a Go (RE2) expression that must match the whole origin. It has no lookahead, no backreferences, and no `\Z`, and `\d`, `\w`, and `\s` match ASCII only. An expression that does not compile panics at registration.
* **Control characters.** An `Origin` or `Access-Control-Request-Headers` value that contains a control character is not repeated in the answer, and counts as not allowed.
* **The same answers.** The answers of the middleware, including the ones of this page, were compared with Starlette's.

See also: [Compatibility differences](../compatibility/differences.md) and [Advanced Middleware](../advanced/middleware.md).
