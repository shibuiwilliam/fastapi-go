// Package wsconfig carries the WebSocket configuration of a server (uvicorn's --ws-*
// options and the registry of live connections) from the server to the WebSocket of
// the framework through the request context, in plain types, so that the uvicorn
// package does not import the framework (core imports nothing of uvicorn, but its
// tests run a uvicorn server). core.NewWebSocket reads it; it is the same
// configuration as core.WebSocketConfig, which wins when both are installed.
package wsconfig

import (
	"context"
	"net/http"
	"time"
)

// Closer is the part of a WebSocket that a server's registry uses (core.WebSocket).
type Closer interface {
	// Shutdown closes the connection with the code on behalf of the server. It stops
	// waiting for the peer's answer when ctx ends.
	Shutdown(ctx context.Context, code int, reason string) error
}

// Config is the server's configuration of the WebSocket connections of one request.
type Config struct {
	MaxMessageSize int64
	MaxQueue       int
	PingInterval   time.Duration
	PingTimeout    time.Duration
	// Deflate enables permessage-deflate with the default parameters.
	Deflate bool
	// Header holds the default headers of the 101 response.
	Header http.Header
	// Track is called once a connection is accepted and returns what is called when it
	// is released. It must not block.
	Track func(c Closer) (untrack func())
	// Refused, when set, is told the close code and reason of a WebSocket that the
	// application closed before accepting it. A server answers such a handshake with
	// 403 and drops both (uvicorn does), so only a client that is part of the server,
	// the in-memory test client, uses it: Starlette's TestClient reports them in the
	// WebSocketDisconnect of websocket_connect. It must not block.
	Refused func(code int, reason string)
}

// Refuse calls the Refused function of the configuration of ctx, if there is one.
func Refuse(ctx context.Context, code int, reason string) {
	if c := From(ctx); c != nil && c.Refused != nil {
		c.Refused(code, reason)
	}
}

type key struct{}

// With returns a shallow copy of r whose context carries cfg.
func With(r *http.Request, cfg *Config) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), key{}, cfg))
}

// From returns the configuration installed with With, or nil.
func From(ctx context.Context) *Config {
	c, _ := ctx.Value(key{}).(*Config)
	return c
}
