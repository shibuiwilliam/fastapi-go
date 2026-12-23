package fastapi

import (
	"net/http"
)

// Provisional request handlers of API and WebSocket routes. They call the
// type-erased handler closures of the route entry with a zero In and write the
// result, so that the router can be exercised end to end. The real request
// pipeline (parameter extraction, dependencies, validation, response model,
// exception handling) replaces them in P2-08, P2-09 and P9-05; until then an
// error of a handler travels to the server-error layer as a panic, the way an
// unhandled error does.

// apiHandler serves the operation rr.
func (a *App) apiHandler(rr *resolvedRoute) http.Handler {
	e := rr.entry
	status := rr.status
	if status == 0 {
		status = http.StatusOK
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out, err := e.call(r.Context(), e.newIn())
		if err != nil {
			panic(err)
		}
		resp, ok := out.(Responder)
		if !ok {
			resp = NewJSONResponse(status, out)
		}
		if err := resp.WriteResponse(w, r); err != nil {
			panic(err)
		}
	})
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
