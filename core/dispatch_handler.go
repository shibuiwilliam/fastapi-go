package core

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"
)

// Request handlers of API and WebSocket routes. The API handler is the request
// pipeline of pipeline.go (P2-08). The WebSocket handler is still provisional: it
// calls the type-erased closure of the route entry with a zero In, and P9-05
// replaces it; until then an error of a handler travels to the server-error layer
// as a panic, the way an unhandled error does.

// apiHandler compiles the request pipeline of the operation rr (pipeline.go). A
// definition error that only the compilation can find (a response model that
// schema cannot compile, a response class that cannot render) is returned; Build
// reports it.
func (a *App) apiHandler(rr *resolvedRoute) (http.Handler, error) {
	p, err := a.newRoutePlan(rr)
	if err != nil {
		return nil, err
	}
	return p, nil
}

// closeWebSocketWith closes ws with code and reason for webSocketCloseFor. A close
// frame carries at most 123 bytes of reason, so the reason is cut at a character
// boundary (a JSON reason of a validation error is then cut, not valid JSON). If the
// connection still refuses the arguments (a code that may not be sent), the code is
// tried without the reason and, failing that, 1011 (internal error) is sent, so that
// the client never sees the abnormal 1006 of an aborted connection for this.
func closeWebSocketWith(ctx context.Context, ws *WebSocket, code int, reason string) {
	reason = truncateUTF8(strings.ToValidUTF8(reason, "\uFFFD"), 123)
	err := ws.Close(ctx, code, reason)
	if err == nil || !errors.Is(err, ErrWebSocketUsage) {
		return
	}
	if reason != "" && ws.Close(ctx, code, "") == nil {
		return
	}
	_ = ws.Close(ctx, 1011, "")
}

// truncateUTF8 cuts s to at most n bytes without splitting a character.
func truncateUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// webSocketHandler serves the WebSocket endpoint rr.
func (a *App) webSocketHandler(rr *resolvedRoute) http.Handler {
	e := rr.entry
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws := NewWebSocket(w, r)
		defer ws.Abort()
		if err := e.wsCall(r.Context(), ws, e.newIn()); err != nil {
			if code, reason, ok := webSocketCloseFor(err); ok {
				// The default handling of WebSocketException and
				// WebSocketRequestValidationError: close with the code and reason (before
				// Accept the handshake is refused with 403). Custom handlers for them
				// come with the WebSocket API (P9-05).
				closeWebSocketWith(r.Context(), ws, code, reason)
				return
			}
			panic(err)
		}
	})
}
