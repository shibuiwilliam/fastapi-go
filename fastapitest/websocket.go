package fastapitest

// Design notes for P9-06 (WebSocketConnect). Nothing below is implemented yet.
//
// Upgrade path. The handler of an App upgrades with http.NewResponseController(w).
// Hijack (see the WebSocket API of the core package, which also accepts a wrapper
// that has only Unwrap), so the test client has to offer a hijackable writer
// without a network. WebSocketConnect should:
//
//  1. build the handshake request like Client.send does (GET, the Upgrade headers
//     Starlette's websocket_connect sets: connection: upgrade, sec-websocket-key:
//     testserver==, sec-websocket-version: 13, sec-websocket-protocol from the
//     subprotocols; scheme ws/wss in the conninfo, Host and cookies from the jar);
//  2. make a net.Pipe, give the handler one end through a responseWriter whose
//     Hijack returns (serverConn, bufio.ReadWriter over it) and whose
//     WriteHeader(101) records the handshake response (status, Sec-WebSocket-Accept,
//     subprotocol, headers), and keep the other end as the client connection;
//  3. serve the handler on its own goroutine, as exchange.serve does (the handler
//     runs for the whole life of the session and its panics are reported through
//     the same srverr.Reporter, so RaiseServerExceptions applies);
//  4. read the handshake response: 101 starts a session; any other status is a
//     denial (Starlette: WebSocketDenialResponse, with the response of the
//     "websocket.http.response" extension), reported as a failed connect.
//
// Session lifetime. A WebSocketSession is an exchange that stays registered in
// shared.open until the handler returns, so Client.Close aborts it (closes the
// client end of the pipe with a 1001 close frame and cancels the request context)
// and waits for the handler, and RaiseServerExceptions covers its panics. The
// session is closed by t.Cleanup of the owning client even if the test forgets to
// call Close, and it needs the same WithT treatment as a Response: it keeps the
// testing.TB of the view that created it for Fatalf.
//
// State. Starlette's session has the states connecting, connected, closing,
// closed; the frames are read and written with internal/wsproto (the client side
// masks its frames), ReceiveText/Bytes/JSON fail the test on a close frame (the
// close code and reason are in the failure, like WebSocketDisconnect) and
// SendText/Bytes/JSON on a closed session fail it as well. A handler that returns
// without closing sends a 1000 close frame (what the WebSocket route of the core
// package does).
//
// A request on a closed Client already fails (see Client.send and
// transport.RoundTrip), so a session cannot start on one.

// WebSocketConnect opens a WebSocket session (Starlette:
// TestClient.websocket_connect). The session is closed in t.Cleanup.
//
// TODO(P9-06): not implemented yet. It fails the test.
func (c *Client) WebSocketConnect(path string, opts ...RequestOption) *WebSocketSession {
	c.t.Helper()
	c.t.Fatalf("fastapitest: WebSocketConnect(%q) is not implemented yet (task P9-06)", path)
	return nil
}

// WebSocketSession is a client-side WebSocket session.
type WebSocketSession struct {
	c *Client
}

func (s *WebSocketSession) todo() {
	s.c.t.Helper()
	s.c.t.Fatalf("fastapitest: WebSocketSession is not implemented yet (task P9-06)")
}

// SendText sends a text message.
func (s *WebSocketSession) SendText(text string) { s.todo() }

// SendBytes sends a binary message.
func (s *WebSocketSession) SendBytes(b []byte) { s.todo() }

// SendJSON sends v as JSON.
func (s *WebSocketSession) SendJSON(v any) { s.todo() }

// ReceiveText receives a text message.
func (s *WebSocketSession) ReceiveText() string { s.todo(); return "" }

// ReceiveBytes receives a binary message.
func (s *WebSocketSession) ReceiveBytes() []byte { s.todo(); return nil }

// ReceiveJSON receives a message and decodes it into v.
func (s *WebSocketSession) ReceiveJSON(v any) { s.todo() }

// Close closes the session with code.
func (s *WebSocketSession) Close(code int) { s.todo() }
