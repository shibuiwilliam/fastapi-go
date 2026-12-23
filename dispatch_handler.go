package fastapi

import (
	"net/http"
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

// webSocketHandler serves the WebSocket endpoint rr.
func (a *App) webSocketHandler(rr *resolvedRoute) http.Handler {
	e := rr.entry
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws := NewWebSocket(w, r)
		defer ws.Abort()
		if err := e.wsCall(r.Context(), ws, e.newIn()); err != nil {
			panic(err)
		}
	})
}
