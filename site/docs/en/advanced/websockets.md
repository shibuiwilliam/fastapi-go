# WebSockets

A WebSocket is a long-lived connection over which the client and the server both send messages. Use it for a chat, a live feed, or anything that must push data to a browser. This page shows how to register a WebSocket route, read its parameters, handle disconnects, serve several clients, and keep a WebSocket secure.

The server side is built in. You need no extra package, and the same `uvicorn` server that serves your HTTP routes serves the WebSocket routes, on the same port.

## Create a WebSocket route { #create-a-websocket-route }

Register a route with `fastapi.WebSocketRoute`. The handler gets the `*fastapi.WebSocket` next to the input struct, accepts the connection, and then reads and writes messages:

{* examples/websockets/main.go region[echo] hl[6,7,11,15] *}

The steps in the handler are:

1. `ws.Accept(ctx)` completes the handshake. Until it is called, the connection is not open, and you cannot send or receive.
2. `ws.ReceiveText(ctx)` waits for a text message. When the client leaves, it returns a `*fastapi.WebSocketDisconnect`. The handler returns that error, which ends the connection quietly. There is no report and no `500`.
3. `ws.SendText(ctx, ...)` sends a text message.

There are also `ReceiveBytes` and `SendBytes` for binary messages, and `ReceiveJSON` and `SendJSON` for JSON. `IterText`, `IterBytes`, and `IterJSON` return Go iterators (`iter.Seq2`) that end when the client disconnects, so you can write `for msg, err := range ws.IterText(ctx)`.

The `ctx` argument ends a receive without closing the connection: if you cancel the context of a `ReceiveText`, the call returns and the connection stays open.

/// info | Technical details
The route is not part of the OpenAPI document. A WebSocket has no request body, so the input struct has only the path, query, header, and cookie parameters and the dependencies.
///

### Try it { #try-it }

The example also serves a small page with a chat form at `/`. Run it:

```sh
go run ./examples/websockets
```

Open `http://127.0.0.1:8000/`. The page connects to `ws://localhost:8000/ws`, sends what you type, and shows the answer. The server answers `Message text was: ...`.

You can also test the route without a browser. The test client of `fastapitest` opens the connection in memory. See [Testing WebSockets](testing-websockets.md):

{* examples/websockets/main_client_test.go region[client-echo] *}

## Parameters and dependencies { #parameters-and-dependencies }

A WebSocket handler declares its input like an HTTP handler does. The tags for path, query, header, and cookie parameters work, and so do `depends` fields, `security` fields, and the validation tags. There is no body. The input is checked before the handler runs, and a dependency runs once per connection.

The example reads a path parameter, an optional query parameter `q`, and a value that comes from a cookie or a query parameter. The value is a dependency:

{* examples/websockets/main.go region[cookie-or-token-type,params] hl[7,18,20,23] *}

The dependency answers with a `WebSocketException`, built with `fastapi.NewWebSocketException(code, reason)`, when there is neither a session cookie nor a token. The code `1008` means policy violation. A connection that closes with that error is closed with that code and reason.

If the input is invalid, for example `q` is not an integer, the handler does not run. The connection is closed with code `1008`, and the reason is the validation error as JSON, cut to fit the 123 bytes that a close frame can hold.

/// note | What a client sees
When the app closes the connection before it accepts it, a real server answers the handshake with an HTTP `403`, and the connection is never opened. The close code `1008` is what the in-memory test client reports. The two are the same decision seen from two sides.
///

The in-memory client shows the refusal as a close with `1008`:

{* examples/websockets/main_client_test.go region[client-denied] hl[8,10] *}

## Handle disconnections and several clients { #handle-disconnections-and-several-clients }

A chat has many clients, and each one is a handler running in its own goroutine. The app keeps the connections in a manager. Because several goroutines use the manager at once, it guards its list with a mutex:

{* examples/websockets/main.go region[manager] hl[2,3,10,12,30,32] *}

The manager belongs to the app, not to a package-level variable, so tests can create separate apps.

The route accepts through the manager, and then it reads in a loop. When the read returns a `*WebSocketDisconnect`, it removes the connection and tells the others:

{* examples/websockets/main.go region[chat] hl[10,14,16,17,18,19,20] *}

`errors.As` finds the `*fastapi.WebSocketDisconnect` in the error. Any other error ends the handler with that error.

### Concurrency rules { #concurrency-rules }

The rules for one connection:

- **Receive from one goroutine at a time.** The receive methods are not safe for several readers.
- **Send and close from several goroutines.** The send methods and `Close` may be called from several goroutines, which is what the manager's `broadcast` does. The usual shape is one goroutine that reads and another that writes.
- **Give every goroutine an end.** A goroutine that you start for a connection must stop when the handler returns, or when the context is canceled. Do not keep sending to a connection that is gone: a send to a closed connection returns a `*WebSocketDisconnect` with code `1006`, and the loop should stop.

In `broadcast`, a failed send is ignored on purpose. A connection that cannot be written to is gone, and its own handler finds that out when its read fails, and removes it.

## Security { #security }

/// danger | Check the Origin
A browser does not apply the same-origin policy to WebSockets. A page on any other site can open a WebSocket to your app, and the browser sends your cookies with the handshake when the cookie is `SameSite=None` or the page is on the same site as your app (the `SameSite` setting of a cookie decides, and `Lax` and `Strict` cookies are held back from a handshake that another site starts). If your WebSocket authenticates with a cookie, or with any other credential that the browser adds by itself, a malicious page can act as the logged-in user. This is cross-site WebSocket hijacking.

By default FastAPI Go accepts a handshake from **any** origin, as uvicorn and Starlette do. Set `CheckOrigin` in the `fastapi.WebSocketConfig` that you pass to `ws.Accept` with `fastapi.AcceptConfig`, or compare the `Origin` header yourself before you accept. A refused handshake is answered with `403`.
///

This route allows one origin:

{* examples/websockets/main.go region[origin] hl[3,4,5,7,10] *}

`Accept` returns an error for a refused origin after it has sent the `403`, so the handler returns `nil` and does not report it. The test sends an `Origin` header with the handshake:

{* examples/websockets/main_client_test.go region[client-origin] hl[5,11,13] *}

More points to check for a production WebSocket:

- **Authenticate in the handshake.** Use a dependency, so that a connection without credentials never reaches the handler. The `cookieOrToken` dependency of the example only checks that a session cookie or a token is present and does not check its value, because the example is a demo. Write your own check of the value, for example a lookup of the session or the verification of a signature. Do not put secrets in the query string if a log may record the URL: a URL is logged more often than a header.
- **Limit the size of a message.** The default maximum message is 16 MiB. The `uvicorn` option `--ws-max-size` and `WebSocketConfig.MaxMessageSize` lower it. A message over the limit closes the connection with `1009`.
- **Detect dead peers.** Set the keepalive with `--ws-ping-interval` and `--ws-ping-timeout`, so that a peer that vanished does not hold a goroutine forever. The `uvicorn` server pings every 20 seconds by default and waits 20 seconds for the answer. A bare `WebSocketConfig` has no ping, so a server that is not this one needs `PingInterval` set.
- **Limit connections.** Each connection is a goroutine and some memory. Limit the connections that one user may have, and use the server's `--limit-concurrency`.
- **The handshake bypasses some middleware.** `HTTPMiddleware` functions do not see the handshake, and `CORS` and `GZip` pass it. `TrustedHost` and `HTTPSRedirect` check it, `AuthenticationMiddleware` refuses a handshake with `403` when its backend returns an `*AuthenticationError`, and a backend that returns `nil, nil` makes an anonymous user whose handshake goes on, so wrap the route with `middleware.Requires` to refuse anonymous users. See [Advanced middleware](middleware.md).
- **Use `wss`.** Serve WebSockets over TLS, as you serve HTTP.

## Recap { #recap }

- `fastapi.WebSocketRoute(app, path, handler)` registers a route whose handler gets a `*fastapi.WebSocket` and the input struct.
- Accept the connection, loop on the receive method, and return the `*WebSocketDisconnect` error when the client leaves.
- Path, query, header, and cookie parameters and dependencies work as in HTTP handlers, and an invalid input closes the connection with `1008`.
- Receive from one goroutine, send from many, and keep the shared state behind a mutex.
- Check the `Origin` of a handshake whenever a cookie authenticates the connection.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **The handler accepts the connection.** FastAPI's `@app.websocket("/ws")` function calls `await websocket.accept()`. FastAPI Go's handler calls `ws.Accept(ctx)`, with the context as the first argument of every method that does I/O.
* **A disconnect is an error value.** FastAPI raises `WebSocketDisconnect`. FastAPI Go returns `*fastapi.WebSocketDisconnect` from the receive and send methods. A handler that returns it ends the connection without a report.
* **A handshake that is refused is a `403`.** When the app closes the connection or fails the validation before it accepts, a real server answers `403`, as uvicorn does. The test client reports the close code `1008`.
* **The validation reason is cut to fit.** FastAPI passes the whole list of errors as the reason, which a close frame cannot carry. FastAPI Go keeps it valid JSON within 123 bytes.
* **No `Request` and no `BackgroundTasks`.** A WebSocket route cannot ask for a `*fastapi.Request` or `*fastapi.BackgroundTasks`. `Build` reports the mistake. Use `*fastapi.WebSocket`, which can be the connection of a dependency too.
* **Only `Name` and `Dependencies` are options.** Other route options panic when you register a WebSocket route.
* **Exception handlers do not apply.** An `ExceptionHandler` takes a `*fastapi.Request`, so it does not run for a WebSocket. Return a `WebSocketException` to close with a code.
* **Origin.** The default accepts every origin, like uvicorn. `CheckOrigin` lets you restrict it.

See also: [Intentional differences](../compatibility/differences.md).
