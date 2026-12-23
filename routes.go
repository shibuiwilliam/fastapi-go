package fastapi

import (
	"context"
	"net/http"
)

// Path operations.
//
// A handler has the canonical signature
//
//	func(ctx context.Context, in In) (Out, error)
//
// In is a struct whose tagged fields declare the request parameters, the body
// and the dependencies (docs/design/api.md §4). Use struct{} when there is no
// input. Out is the response model (FastAPI: the return annotation):
//
//   - a struct, slice, map or scalar is validated and serialized and documented
//     in OpenAPI; a top-level pointer *T is documented as T;
//   - any disables the response model (no schema, jsonable encoding);
//   - a Responder is written as is;
//   - iter.Seq[T] / iter.Seq2[T, error] streams JSON Lines, or Server-Sent
//     Events with ResponseClass[EventSourceResponse]().
//
// In and Out are inferred from the handler, so a call reads
// fastapi.Get(app, "/items/{item_id}", readItem). The functions panic when the
// handler or the tags are malformed in a way that is visible locally (for
// example an unknown tag option); errors that need the whole app (missing
// providers, path parameter mismatches, scope violations) are reported by Build.

// Get registers a GET operation (FastAPI: @app.get).
func Get[In, Out any](r Registrar, path string, h func(ctx context.Context, in In) (Out, error), opts ...RouteOption) {
	APIRoute(r, path, []string{http.MethodGet}, h, opts...)
}

// Post registers a POST operation (FastAPI: @app.post).
func Post[In, Out any](r Registrar, path string, h func(ctx context.Context, in In) (Out, error), opts ...RouteOption) {
	APIRoute(r, path, []string{http.MethodPost}, h, opts...)
}

// Put registers a PUT operation (FastAPI: @app.put).
func Put[In, Out any](r Registrar, path string, h func(ctx context.Context, in In) (Out, error), opts ...RouteOption) {
	APIRoute(r, path, []string{http.MethodPut}, h, opts...)
}

// Patch registers a PATCH operation (FastAPI: @app.patch).
func Patch[In, Out any](r Registrar, path string, h func(ctx context.Context, in In) (Out, error), opts ...RouteOption) {
	APIRoute(r, path, []string{http.MethodPatch}, h, opts...)
}

// Delete registers a DELETE operation (FastAPI: @app.delete).
func Delete[In, Out any](r Registrar, path string, h func(ctx context.Context, in In) (Out, error), opts ...RouteOption) {
	APIRoute(r, path, []string{http.MethodDelete}, h, opts...)
}

// Head registers a HEAD operation (FastAPI: @app.head). GET operations do not
// answer HEAD automatically (FastAPI behaviour, decision D-011).
func Head[In, Out any](r Registrar, path string, h func(ctx context.Context, in In) (Out, error), opts ...RouteOption) {
	APIRoute(r, path, []string{http.MethodHead}, h, opts...)
}

// Options registers an OPTIONS operation (FastAPI: @app.options).
func Options[In, Out any](r Registrar, path string, h func(ctx context.Context, in In) (Out, error), opts ...RouteOption) {
	APIRoute(r, path, []string{http.MethodOptions}, h, opts...)
}

// Trace registers a TRACE operation (FastAPI: @app.trace).
func Trace[In, Out any](r Registrar, path string, h func(ctx context.Context, in In) (Out, error), opts ...RouteOption) {
	APIRoute(r, path, []string{http.MethodTrace}, h, opts...)
}

// APIRoute registers an operation for several methods (FastAPI: @app.api_route,
// add_api_route). The first method is used for the default operationId.
func APIRoute[In, Out any](r Registrar, path string, methods []string, h func(ctx context.Context, in In) (Out, error), opts ...RouteOption) {
	panic(notImplemented)
}

// WebSocketRoute registers a WebSocket endpoint (FastAPI: @app.websocket). In
// works as for HTTP handlers except that there is no body; validation errors
// close the connection with code 1008. Only Name and Dependencies are accepted
// as options.
func WebSocketRoute[In any](r Registrar, path string, h func(ctx context.Context, ws *WebSocket, in In) error, opts ...RouteOption) {
	panic(notImplemented)
}
