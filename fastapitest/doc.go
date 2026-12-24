// Package fastapitest provides an in-process test client for fastapi apps
// (Starlette's TestClient, which FastAPI re-exports as fastapi.testclient.TestClient).
//
// New wraps any http.Handler (normally a *fastapi.App) in a Client. Requests are
// served by calling the handler directly from an in-process http.RoundTripper:
// there is no listener and no network, but the handler sees what a net/http
// server would give it (a request with RequestURI, Host and RemoteAddr set, a
// body, and a context that is cancelled when the client goes away). The response
// is streamed through a pipe, so a body can be read while the handler is still
// writing it and a slow reader holds the handler back.
//
// The client follows Starlette's TestClient (and httpx, which it is built on):
//
//   - the base URL is http://testserver and the client address is
//     testclient:50000;
//   - the default headers are User-Agent: testclient, Accept: */*,
//     Accept-Encoding: gzip, deflate (and the response is decoded) and
//     Connection: keep-alive;
//   - cookies are kept in a cookie jar;
//   - redirects are followed (up to 20) unless FollowRedirects(false);
//   - an unhandled error in the app fails the test (raise_server_exceptions=True),
//     unless RaiseServerExceptions(false), in which case the 500 response is
//     returned and the error is in Response.ServerErrors;
//   - the app's lifespan runs for the life of the test (`with TestClient(app)`),
//     unless NoLifespan;
//   - a request returns only after the response's background tasks have run;
//   - WebSocketConnect opens a WebSocket session (websocket_connect), in memory:
//     the handler upgrades a hijackable writer over a pipe and the session speaks
//     the client side of the protocol. A refused handshake is a *WebSocketDenialError
//     (TryWebSocketConnect returns it), and the session is closed, and the handler
//     waited for, by Close or t.Cleanup.
//
// Failures (a transport error, an invalid request, a failed assertion, a server
// exception) are reported with t.Fatalf, so the methods do not return errors.
// Call them from the goroutine that runs the test.
package fastapitest
