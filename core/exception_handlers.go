package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"

	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// Exception handlers (Starlette: ExceptionMiddleware and
// starlette/_exception_handler.py; FastAPI: fastapi/exception_handlers.py and the
// exception_handlers argument of FastAPI()).
//
// The registry belongs to the App. It has three parts:
//
//   - status handlers (StatusExceptionHandler), for an *HTTPException with that status;
//   - type handlers (ExceptionHandler[E]), matched by type, in registration
//     order, after the default ones (a handler for the same E replaces the default
//     one in its place);
//   - the server-error handler (ExceptionHandler[error]), which is not part of the
//     exception layer: it belongs to the server-error layer (app_stack.go).
//
// The lookup order of the exception layer is Starlette's: the status of an
// *HTTPException first, then the types. Starlette walks the MRO of the exception's
// class, so the most specific class wins; Go has no class hierarchy, so the error is
// looked at from the outside in: the error itself, then what it wraps, one level at a
// time; at each level the status handler and then the first registered type that
// the error is (a type assertion, so interfaces match too) win (api.md section 7).

// statusHandlerFunc is the handler of StatusExceptionHandler.
type statusHandlerFunc = func(ctx context.Context, r *Request, err *exceptions.HTTPException) (responses.Responder, error)

// excCall runs the handler that matched.
type excCall = func(ctx context.Context, r *Request) (responses.Responder, error)

// excEntry is a registered type handler.
type excEntry struct {
	typ reflect.Type
	// match returns the call for err, or nil when err is not of the type.
	match func(err error) excCall
}

// excRegistry is what the registration functions fill in, under App.mu.
type excRegistry struct {
	status map[int]statusHandlerFunc
	types  []excEntry
}

// excTable is the immutable table of the exception layer of one build.
type excTable struct {
	status map[int]statusHandlerFunc
	types  []excEntry
}

// entryFor builds the type handler of E for h.
func entryFor[E error](h func(ctx context.Context, r *Request, err E) (responses.Responder, error)) excEntry {
	return excEntry{
		typ: reflect.TypeFor[E](),
		match: func(err error) excCall {
			e, ok := err.(E)
			if !ok {
				return nil
			}
			return func(ctx context.Context, r *Request) (responses.Responder, error) { return h(ctx, r, e) }
		},
	}
}

// defaultEntries are the handlers that FastAPI installs with setdefault: HTTPException,
// RequestValidationError (and WebSocketRequestValidationError, which the WebSocket
// route handles itself, see webSocketCloseFor).
func defaultEntries() []excEntry {
	return []excEntry{
		entryFor(HTTPExceptionHandler),
		entryFor(RequestValidationExceptionHandler),
	}
}

// ExceptionHandler registers h for errors of type E (FastAPI:
// @app.exception_handler(ExcClass)). E is inferred from h.
//
// A handler runs when a route, a provider, a cleanup or the router raises an error
// (returns it or panics with it) that is, or wraps, an E, and the response has not
// started. It returns the response to send; an error it returns, or a panic, is a
// server error (the handler is not asked again, so a handler that returns an
// *HTTPException ends in a 500). The exception layer sits inside the user
// middleware and outside the routes, so user middleware sees the response and
// never the exception.
//
// The lookup walks the chain of the error from the outside in (the error, then what
// its Unwrap returns, and so on; every branch of an errors.Join in order). At each
// level it tries the status handler of an *HTTPException (StatusExceptionHandler),
// then the type handlers in registration order, and the first match wins. A handler
// for an outer error type therefore beats the handler of the error it wraps
// (Starlette looks only at the class of the exception itself), and a wrapped error
// is handled when no outer level matches: a handler for *HTTPException also handles
// fmt.Errorf("...: %w", httpException). The default handlers for *HTTPException and
// *RequestValidationError come first; registering E again, also for those two,
// replaces the earlier handler in its place.
//
// E is matched by type assertion, so an interface type matches every error that
// implements it. Register the specific types first: a wide interface registered
// before a specific type hides it, because the first match wins. With
//
//	ExceptionHandler(app, func(ctx context.Context, r *Request, err interface{ error; Timeout() bool }) (Responder, error) { ... })
//	ExceptionHandler(app, func(ctx context.Context, r *Request, err *MyTimeoutErr) (Responder, error) { ... })
//
// the second handler is never called for a *MyTimeoutErr that has a Timeout
// method; register it first.
//
// E = error (an interface{ error } is the same type) is not a type handler: it
// installs the server-error handler (FastAPI: a handler for Exception, or for 500). It is the last resort: it receives what nothing else
// handled, including recovered panics (a runtime.Error arrives as it is; a panic
// value that is not an error arrives wrapped in an error whose text is "panic: ..."),
// and the errors of other handlers. As in Starlette,
// the error is still reported to the server after the response was written, and
// debug mode shows the traceback page instead of calling it. A handler registered
// after the app was built takes effect on the next build.
//
// It panics if h is nil.
func ExceptionHandler[E error](app *App, h func(ctx context.Context, r *Request, err E) (responses.Responder, error)) {
	if h == nil {
		panic("fastapi: ExceptionHandler: nil handler")
	}
	if sh, ok := any(h).(serverErrorHandler); ok {
		app.mu.Lock()
		app.serverError = sh
		app.mu.Unlock()
		app.invalidate()
		return
	}
	ent := entryFor(h)
	app.mu.Lock()
	if i := slices.IndexFunc(app.exc.types, func(e excEntry) bool { return e.typ == ent.typ }); i >= 0 {
		app.exc.types[i] = ent
	} else {
		app.exc.types = append(app.exc.types, ent)
	}
	app.mu.Unlock()
	app.invalidate()
}

// StatusExceptionHandler registers h for *HTTPException errors with the given
// status, including the router's own 404 and 405 (FastAPI:
// @app.exception_handler(404)). Status handlers are consulted before type
// handlers. The Allow header of a 405 is in err.Headers.
//
// A handler for 500 is also the server-error handler, as in Starlette and FastAPI
// (where the key 500 is the same as Exception): it answers panics and unhandled
// errors too, and the last of StatusExceptionHandler(app, 500, ...) and
// ExceptionHandler[error] wins. It is called with the *HTTPException when there
// is one, else with a new HTTPException(500) (the error itself is reported to the
// server as always; use ExceptionHandler[error] to see it). An HTTPException(500)
// raised by the application goes the status route, so the handler also answers it
// (in Starlette the default handler does). In debug mode the traceback page comes
// first, as in Starlette.
//
// It panics if h is nil or status is not in 100..999.
func StatusExceptionHandler(app *App, status int, h func(ctx context.Context, r *Request, err *exceptions.HTTPException) (responses.Responder, error)) {
	if h == nil {
		panic("fastapi: StatusExceptionHandler: nil handler")
	}
	if status < 100 || status > 999 {
		panic(fmt.Sprintf("fastapi: StatusExceptionHandler: invalid status %d", status))
	}
	app.mu.Lock()
	if app.exc.status == nil {
		app.exc.status = map[int]statusHandlerFunc{}
	}
	app.exc.status[status] = h
	if status == http.StatusInternalServerError {
		app.serverError = func(ctx context.Context, r *Request, err error) (responses.Responder, error) {
			var he *exceptions.HTTPException
			if !errors.As(err, &he) {
				he = exceptions.NewHTTPException(http.StatusInternalServerError, nil)
			}
			return h(ctx, r, he)
		}
	}
	app.mu.Unlock()
	app.invalidate()
}

// HTTPExceptionHandler is the default handler for *HTTPException (FastAPI:
// fastapi.exception_handlers.http_exception_handler). Custom handlers can
// delegate to it.
//
// The response has the status and the headers of err and the body
// {"detail": err.Detail}; a nil Detail is the phrase of the status. The statuses
// that have no body (1xx, 204, 205, 304) get no body and no Content-Type.
// A status of 0 is an error, not a 200.
func HTTPExceptionHandler(ctx context.Context, r *Request, err *exceptions.HTTPException) (responses.Responder, error) {
	resp, rerr := httpExceptionResponse(err)
	if rerr != nil {
		return nil, rerr
	}
	return resp, nil
}

// RequestValidationExceptionHandler is the default handler for
// *RequestValidationError (FastAPI:
// fastapi.exception_handlers.request_validation_exception_handler): 422 with
// {"detail": err.Errors()}.
func RequestValidationExceptionHandler(ctx context.Context, r *Request, err *exceptions.RequestValidationError) (responses.Responder, error) {
	return validationResponse(err.Errors()), nil
}

// excSnapshot returns the table of the exception layer, with the default handlers
// in front.
func (a *App) excSnapshot() *excTable {
	a.mu.Lock()
	defer a.mu.Unlock()
	t := &excTable{status: make(map[int]statusHandlerFunc, len(a.exc.status))}
	for k, v := range a.exc.status {
		t.status[k] = v
	}
	user := slices.Clone(a.exc.types)
	for _, d := range defaultEntries() {
		if i := slices.IndexFunc(user, func(e excEntry) bool { return e.typ == d.typ }); i >= 0 {
			t.types = append(t.types, user[i])
			user = slices.Delete(user, i, i+1)
		} else {
			t.types = append(t.types, d)
		}
	}
	t.types = append(t.types, user...)
	return t
}

// lookup finds the handler for err, walking its chain from the outside in; at each
// level the status handler of an *HTTPException goes before the type handlers. nil
// means that the exception layer does not handle err.
func (t *excTable) lookup(err error) excCall {
	if call := t.level(err); call != nil {
		return call
	}
	switch u := err.(type) {
	case interface{ Unwrap() error }:
		if inner := u.Unwrap(); inner != nil {
			return t.lookup(inner)
		}
	case interface{ Unwrap() []error }:
		for _, inner := range u.Unwrap() {
			if inner == nil {
				continue
			}
			if call := t.lookup(inner); call != nil {
				return call
			}
		}
	}
	return nil
}

// level matches err itself, not what it wraps.
func (t *excTable) level(err error) excCall {
	if len(t.status) > 0 {
		if he, ok := err.(*exceptions.HTTPException); ok {
			if h := t.status[he.StatusCode]; h != nil {
				return func(ctx context.Context, r *Request) (responses.Responder, error) { return h(ctx, r, he) }
			}
		}
	}
	for i := range t.types {
		if call := t.types[i].match(err); call != nil {
			return call
		}
	}
	return nil
}

var httpExceptionType = reflect.TypeFor[*exceptions.HTTPException]()

// fastErrors reports whether the router may answer its own 404 and 405 directly,
// without raising them: nothing the app registered can see an HTTPException(404) or
// (405), so the default handler's response is the answer. That is the case when
// there is no status handler for 404 or 405 and no type handler for *HTTPException
// (the table then has the default one).
func (a *App) fastErrors() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.exc.status[http.StatusNotFound] != nil || a.exc.status[http.StatusMethodNotAllowed] != nil {
		return false
	}
	return !slices.ContainsFunc(a.exc.types, func(e excEntry) bool { return e.typ == httpExceptionType })
}

// webSocketCloseFor is the default handling of the exceptions of a WebSocket
// route (Starlette: ExceptionMiddleware.websocket_exception; FastAPI:
// websocket_request_validation_exception_handler): the close code and reason. ok
// is false for any other error. A WebSocketException closes with its own code and
// reason; a WebSocketRequestValidationError closes with 1008 (policy violation)
// and the JSON of the errors as the reason.
func webSocketCloseFor(err error) (code int, reason string, ok bool) {
	var we *exceptions.WebSocketException
	if errors.As(err, &we) {
		return we.Code, we.Reason, true
	}
	var ve *exceptions.WebSocketRequestValidationError
	if errors.As(err, &ve) {
		b, jerr := schema.AppendJSONable(nil, ve.Errors())
		if jerr != nil {
			return 0, "", false
		}
		return 1008, string(b), true
	}
	return 0, "", false
}
