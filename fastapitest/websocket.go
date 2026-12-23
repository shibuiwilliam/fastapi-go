package fastapitest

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
