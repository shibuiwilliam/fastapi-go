package core

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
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
//   - iter.Seq[T], iter.Seq2[T, error] and <-chan T stream JSON Lines
//     (application/jsonl), one line per item, flushed as soon as the iterator has no
//     next item ready (and every 16 KiB): an item is validated
//     against T and written compactly, as pydantic's dump_json does. With T = any
//     (FastAPI: a generator without a return annotation) the item goes through
//     jsonable_encoder and is written as Python's json.dumps writes it, with ", "
//     and ": " as separators, non-ASCII escaped as \uXXXX, and NaN as null (FastAPI's
//     AsyncIterable[Any] is written compactly instead). With
//     ResponseClass[StreamingResponse]() the items are string or []byte chunks, sent
//     as they are; a []byte is copied when it is yielded, so the iterator may reuse
//     its buffer. Server-Sent Events with ResponseClass[EventSourceResponse]() are
//     not implemented yet. The iterator runs in its own goroutine, after the handler
//     has returned and the status and headers have been sent, and stops (yield
//     returns false) when the client goes away; a channel's sender must watch the
//     request context itself. An error that the iterator yields, or a panic, ends the
//     response by aborting the connection (nothing can be changed any more).
//
// In and Out are inferred from the handler, so a call reads
// fastapi.Get(app, "/items/{item_id}", readItem). The functions panic when the
// handler or the tags are malformed in a way that is visible locally (for
// example an option that a WebSocket route does not accept); errors that need the
// whole app (missing providers, path parameter mismatches, scope violations) and
// the registration errors that FastAPI raises as assertions (a bad path, a
// response model for a status without a body) are reported by Build.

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
// answer HEAD automatically (FastAPI behaviour; the route must be registered
// with Head to get one).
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
// add_api_route). The first method is used for the default operationId. Methods
// are upper-cased and de-duplicated; nil or empty means GET (FastAPI:
// methods=None).
//
// The route is stored on r (an *App or an *APIRouter) with the router's prefix
// in front of path. Definition errors (a path that does not start with "/", a
// name that cannot be derived from a closure, a response model for a status
// without a body, ...) are reported together by Build.
func APIRoute[In, Out any](r Registrar, path string, methods []string, h func(ctx context.Context, in In) (Out, error), opts ...RouteOption) {
	rt, app := routerOf(r)
	if h == nil {
		panic(fmt.Sprintf("fastapi: APIRoute(%s): nil handler", path))
	}
	e := buildRouteEntry(rt, routeSpec{
		kind:    routeAPI,
		path:    path,
		methods: methods,
		handler: h,
		inType:  reflect.TypeFor[In](),
		outType: reflect.TypeFor[Out](),
		opts:    opts,
		newIn:   func() any { return new(In) },
		call: func(ctx context.Context, in any) (any, error) {
			return h(ctx, *in.(*In))
		},
	})
	rt.register(app, e)
}

// WebSocketRoute registers a WebSocket endpoint (FastAPI: @app.websocket). In
// works as for HTTP handlers except that there is no body; validation errors
// close the connection with code 1008. Only Name and Dependencies are accepted
// as options; any other option panics.
func WebSocketRoute[In any](r Registrar, path string, h func(ctx context.Context, ws *WebSocket, in In) error, opts ...RouteOption) {
	rt, app := routerOf(r)
	if h == nil {
		panic(fmt.Sprintf("fastapi: WebSocketRoute(%s): nil handler", path))
	}
	e := buildRouteEntry(rt, routeSpec{
		kind:    routeWebSocket,
		path:    path,
		handler: h,
		inType:  reflect.TypeFor[In](),
		opts:    opts,
		newIn:   func() any { return new(In) },
		wsCall: func(ctx context.Context, ws *WebSocket, in any) error {
			return h(ctx, ws, *in.(*In))
		},
	})
	rt.register(app, e)
}
