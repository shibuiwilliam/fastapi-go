package fastapi

import (
	"context"
	"iter"
	"net/http"
)

// WebSocket is a server-side WebSocket connection (Starlette: WebSocket).
// Methods that do I/O take a context and honour its cancellation.
type WebSocket struct {
	req *http.Request
}

var _ HTTPConnection = (*WebSocket)(nil)

// WebSocketState is the state of one side of a WebSocket (Starlette:
// WebSocketState).
type WebSocketState int

// WebSocket states.
const (
	WebSocketConnecting WebSocketState = iota
	WebSocketConnected
	WebSocketDisconnected
	WebSocketResponse
)

// WebSocketDisconnect is returned by receive methods when the client closes the
// connection (Starlette: WebSocketDisconnect).
type WebSocketDisconnect struct {
	Code   int
	Reason string
}

// Error implements error.
func (e *WebSocketDisconnect) Error() string { panic(notImplemented) }

// AcceptOption configures WebSocket.Accept.
type AcceptOption interface{ applyAccept(c *acceptConfig) }

type acceptConfig struct {
	subprotocol string
	headers     http.Header
}

type acceptOption func(c *acceptConfig)

func (o acceptOption) applyAccept(c *acceptConfig) { o(c) }

// AcceptSubprotocol selects the subprotocol (Starlette: accept(subprotocol=)).
func AcceptSubprotocol(p string) AcceptOption {
	return acceptOption(func(c *acceptConfig) { c.subprotocol = p })
}

// AcceptHeaders adds handshake response headers (Starlette: accept(headers=)).
func AcceptHeaders(h http.Header) AcceptOption {
	return acceptOption(func(c *acceptConfig) { c.headers = h })
}

// HTTPRequest implements HTTPConnection (the handshake request).
func (ws *WebSocket) HTTPRequest() *http.Request { return ws.req }

// App implements HTTPConnection.
func (ws *WebSocket) App() *App { panic(notImplemented) }

// State implements HTTPConnection.
func (ws *WebSocket) State() State { panic(notImplemented) }

// Client implements HTTPConnection.
func (ws *WebSocket) Client() Address { panic(notImplemented) }

// Headers implements HTTPConnection.
func (ws *WebSocket) Headers() Headers { panic(notImplemented) }

// QueryParams implements HTTPConnection.
func (ws *WebSocket) QueryParams() QueryParams { panic(notImplemented) }

// CookieMap implements HTTPConnection.
func (ws *WebSocket) CookieMap() map[string]string { panic(notImplemented) }

// AbsoluteURL implements HTTPConnection (scheme ws or wss).
func (ws *WebSocket) AbsoluteURL() URL { panic(notImplemented) }

// BaseURL implements HTTPConnection.
func (ws *WebSocket) BaseURL() URL { panic(notImplemented) }

// PathParams implements HTTPConnection.
func (ws *WebSocket) PathParams() map[string]string { panic(notImplemented) }

// URLFor implements HTTPConnection.
func (ws *WebSocket) URLFor(name string, params map[string]string) (URL, error) {
	panic(notImplemented)
}

// ClientState returns the client side state (Starlette: client_state).
func (ws *WebSocket) ClientState() WebSocketState { panic(notImplemented) }

// ApplicationState returns the application side state (Starlette:
// application_state).
func (ws *WebSocket) ApplicationState() WebSocketState { panic(notImplemented) }

// Accept completes the handshake (Starlette: accept).
func (ws *WebSocket) Accept(ctx context.Context, opts ...AcceptOption) error {
	panic(notImplemented)
}

// ReceiveText receives a text message (Starlette: receive_text).
func (ws *WebSocket) ReceiveText(ctx context.Context) (string, error) { panic(notImplemented) }

// ReceiveBytes receives a binary message (Starlette: receive_bytes).
func (ws *WebSocket) ReceiveBytes(ctx context.Context) ([]byte, error) { panic(notImplemented) }

// ReceiveJSON receives a message and decodes it as JSON (Starlette: receive_json).
func (ws *WebSocket) ReceiveJSON(ctx context.Context, v any) error { panic(notImplemented) }

// SendText sends a text message (Starlette: send_text).
func (ws *WebSocket) SendText(ctx context.Context, s string) error { panic(notImplemented) }

// SendBytes sends a binary message (Starlette: send_bytes).
func (ws *WebSocket) SendBytes(ctx context.Context, b []byte) error { panic(notImplemented) }

// SendJSON sends v as a JSON text message (Starlette: send_json).
func (ws *WebSocket) SendJSON(ctx context.Context, v any) error { panic(notImplemented) }

// Close closes the connection (Starlette: close). Code 1000 is the normal close.
func (ws *WebSocket) Close(ctx context.Context, code int, reason string) error {
	panic(notImplemented)
}

// IterText iterates text messages until the client disconnects (Starlette:
// iter_text). A normal disconnect ends the iteration without an error.
func (ws *WebSocket) IterText(ctx context.Context) iter.Seq2[string, error] {
	panic(notImplemented)
}

// IterBytes iterates binary messages (Starlette: iter_bytes).
func (ws *WebSocket) IterBytes(ctx context.Context) iter.Seq2[[]byte, error] {
	panic(notImplemented)
}
