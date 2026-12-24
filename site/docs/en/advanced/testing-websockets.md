# Testing WebSockets

The `fastapitest` client can test a WebSocket route too. `c.WebSocketConnect(path)` opens a session in memory, without a network listener, and your handler runs in its own goroutine, as it would on a server. This page tests a small app with an HTTP route and a WebSocket route.

## The app { #the-app }

The route accepts the connection, sends one JSON message, and closes the connection with the code `1000`, which means a normal close:

{* examples/testing-websockets/main.go region[message,app] *}

## Connect and receive { #connect-and-receive }

Create a client as for any other test, and call `WebSocketConnect` with the path. It returns a `*fastapitest.WebSocketSession`. The session has methods that send and receive text, bytes, and JSON:

{* examples/testing-websockets/main_test.go region[test-websocket] hl[4,6] *}

The session is opened by `WebSocketConnect`, and `t.Cleanup` closes it at the end of the test. Call `websocket.Close()` to close it earlier. The methods report a problem with `t.Fatalf`, so there is no error value to check in the test.

The same client tests the HTTP routes of the app:

{* examples/testing-websockets/main_test.go region[test-read-main] *}

/// info | Technical details
`WebSocketConnect` does not use the network. It creates an in-memory pipe, sends the handshake request through the same stack as any other request, and gives the handler a connection that behaves like a real one: the frames are masked, and the close handshake is real. The handler sees the scheme `ws`, or `wss` if the base URL of the client is `https`.
///

## Send messages { #send-messages }

A session sends with `SendText`, `SendBytes`, `SendJSON`, and `SendJSONBinary`, and receives with `ReceiveText`, `ReceiveBytes`, `ReceiveJSON(&v)`, and `ReceiveJSONBinary(&v)`. For a route that answers each message, the test sends and then receives:

{* examples/testing-websockets/main_test.go region[test-echo] hl[19,20,21,24] *}

The handler of this test is an echo route that loops until the client leaves. When the test ends, the session is closed, the handler's receive returns a `*fastapi.WebSocketDisconnect`, the handler returns it, and the connection ends without a report. The client waits for the handler to return after the close, so a handler that has a bug and never returns shows up as a timeout in the test.

## Check how the connection closes { #check-how-the-connection-closes }

When the server closes the connection, a receive method fails the test, because there is no message to return. To look at the close itself, use `ReceiveClose()`. It returns the code and the reason of the close frame:

{* examples/testing-websockets/main_test.go region[test-closed] hl[5,6,7] *}

If the server sends no close frame, the code is `1005`. If the handler returns without closing, it is `1006`. The low-level `Receive()` returns the kind of the message, the bytes, and an error that is a `*fastapitest.WebSocketCloseError` when the connection has closed.

## A refused handshake { #a-refused-handshake }

When the handler does not accept the connection, `WebSocketConnect` fails the test. To test the refusal itself, use `TryWebSocketConnect`. It returns an error that is a `*fastapitest.WebSocketDenialError`:

{* examples/testing-websockets/main_test.go region[test-refused] hl[4,6,9] *}

A path that no WebSocket route matches is a close with the code `1000`, as Starlette's router does. When the app closes before it accepts, for example because a dependency raised a `WebSocketException`, `Closed` is true, and `Code` and `Reason` are what the app asked for. A real server answers such a handshake with an HTTP `403` and drops the code and the reason, and the in-memory client keeps them so that the test can check them. A validation error of the input closes with `1008` and a JSON reason. A denial response that the app sent is in `denial.Response`, with its status, headers, and body.

## Options { #options }

- **Headers and cookies.** The `fastapitest.Header` and `fastapitest.Cookie` options, given to `New` or to `WebSocketConnect`, are sent with the handshake. Use them to test a route that is protected by a cookie or a token. The cookies of the client's jar are sent too.
- **Subprotocols.** `fastapitest.WebSocketSubprotocols` offers subprotocols, and `session.Subprotocol()` returns the one that the app accepted. `session.Header()` has the headers of the `101` response.
- **A timeout for each step.** A receive, a send, a close, and the wait for the handler to return each have a timeout of 30 seconds. After that the test fails, which is better than hanging. `fastapitest.WebSocketTimeout(d)` changes it.

/// warning | Test the security of the handshake
The in-memory handshake lets you test that a route refuses a connection without credentials. Do it. Test a request without a cookie, and a request with a wrong token, and check with `TryWebSocketConnect` that each one is refused. If your route checks the `Origin` header, give a wrong `Origin` with `fastapitest.Header("Origin", ...)` and check the refusal too. See [WebSockets](websockets.md#security).
///

## Limits of the in-memory client { #limits-of-the-in-memory-client }

- The pipe has no buffer, and the server side reads one message ahead. If a handler does not read, and the test sends many messages, `SendText` waits until the handler reads, and the test fails at the timeout.
- The client does not follow redirects.
- There is no counterpart of Starlette's pure ASGI middleware that looks at `scope["type"]`. A `net/http` middleware sees the handshake request as it would on a server.
- For a test of the real TCP connection, use `uvicorn.NewServer`. See [Async tests](async-tests.md#test-against-a-real-server).

## Recap { #recap }

- `c.WebSocketConnect(path)` opens an in-memory session. Send and receive text, bytes, and JSON, and `t.Cleanup` closes the session.
- `ReceiveClose()` shows the code and reason of a close. `TryWebSocketConnect` shows a refused handshake as a `*WebSocketDenialError`.
- Test that your route refuses a connection that has no credentials or a wrong origin.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **No `with` block.** Starlette's `with client.websocket_connect("/ws") as websocket` closes the session at the end of the block. `WebSocketConnect` returns the session and `t.Cleanup` closes it, or you call `Close()`.
* **Failures use `t`.** A receive after the server has closed fails the test, where Starlette raises `WebSocketDisconnect`. Use `ReceiveClose()` or `Receive()` to look at the close.
* **A refused handshake is a value.** `TryWebSocketConnect` returns a `*WebSocketDenialError`, where Starlette raises `WebSocketDisconnect` or `WebSocketDenialResponse` from `__enter__`. `WebSocketConnect` fails the test.
* **Timeouts.** Each step has a 30 second timeout, where Starlette waits forever.
* **The pipe is synchronous.** A handler that never reads blocks a test that sends many messages.

See also: [Intentional differences](../compatibility/differences.md).
