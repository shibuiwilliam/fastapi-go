package fastapi

import (
	"context"
	"fmt"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/schema"
)

// HTTPException is an error that produces an HTTP error response (FastAPI:
// fastapi.HTTPException). The default handler responds with
// {"detail": Detail}, the status code and the headers; a nil Detail becomes the
// status phrase ("Not Found"). Return it from handlers, providers and cleanups.
type HTTPException struct {
	StatusCode int
	Detail     any
	Headers    map[string]string
}

// NewHTTPException returns an *HTTPException. Set Headers on the result, or use
// a composite literal, to add headers such as WWW-Authenticate.
func NewHTTPException(status int, detail any) *HTTPException {
	return &HTTPException{StatusCode: status, Detail: detail}
}

// Error implements error.
func (e *HTTPException) Error() string { panic(notImplemented) }

// WebSocketException closes a WebSocket with Code and Reason (FastAPI:
// fastapi.WebSocketException).
type WebSocketException struct {
	Code   int
	Reason string
}

// NewWebSocketException returns a *WebSocketException.
func NewWebSocketException(code int, reason string) *WebSocketException {
	return &WebSocketException{Code: code, Reason: reason}
}

// Error implements error.
func (e *WebSocketException) Error() string { panic(notImplemented) }

// EndpointContext identifies the endpoint in validation errors (FastAPI:
// fastapi.exceptions.EndpointContext).
type EndpointContext struct {
	Function string
	Path     string // "GET /items/{item_id}"
	File     string
	Line     int
}

// RequestValidationError reports invalid request input (FastAPI:
// RequestValidationError). The default handler responds 422 with
// {"detail": Errors()}.
type RequestValidationError struct {
	Body     any
	Endpoint EndpointContext
	errors   []schema.ErrorDetail
}

// Errors returns the error details in pydantic's format.
func (e *RequestValidationError) Errors() []schema.ErrorDetail { return e.errors }

// Error implements error.
func (e *RequestValidationError) Error() string { panic(notImplemented) }

// WebSocketRequestValidationError reports invalid WebSocket input (FastAPI:
// WebSocketRequestValidationError). The connection is closed with code 1008.
type WebSocketRequestValidationError struct {
	Endpoint EndpointContext
	errors   []schema.ErrorDetail
}

// Errors returns the error details.
func (e *WebSocketRequestValidationError) Errors() []schema.ErrorDetail { return e.errors }

// Error implements error.
func (e *WebSocketRequestValidationError) Error() string { panic(notImplemented) }

// ResponseValidationError reports a handler result that does not satisfy the
// response model (FastAPI: ResponseValidationError). It has no default handler
// and becomes a 500.
type ResponseValidationError struct {
	Body     any
	Endpoint EndpointContext
	errors   []schema.ErrorDetail
}

// Errors returns the error details.
func (e *ResponseValidationError) Errors() []schema.ErrorDetail { return e.errors }

// Error implements error.
func (e *ResponseValidationError) Error() string { panic(notImplemented) }

// DependencyScopeError reports an invalid use of dependency scopes (FastAPI:
// DependencyScopeError). Static violations are reported by Build; a missing
// lifespan dependency at request time is reported as this error (500).
type DependencyScopeError struct {
	Message string
}

// Error implements error.
func (e *DependencyScopeError) Error() string { return e.Message }

// BuildError collects every definition error found by Build, so that a wrong
// app is reported completely at startup instead of one error per run (FastAPI
// raises the first one). Retrieve it with errors.As; errors.Is and errors.As
// also look into the collected errors.
type BuildError struct {
	Errs []error
}

// Error implements error.
//
// The message lists every error, one bullet each; the continuation lines of a
// multi-line error are indented under its bullet:
//
//	Build failed with 2 error(s):
//	  - GET /items/{item_id}: path parameter "item_id" is not declared
//	  - no provider for *sql.DB
func (e *BuildError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Build failed with %d error(s):", len(e.Errs))
	for _, err := range e.Errs {
		b.WriteString("\n  - ")
		b.WriteString(strings.ReplaceAll(err.Error(), "\n", "\n    "))
	}
	return b.String()
}

// Unwrap returns the collected errors, for errors.Is and errors.As.
func (e *BuildError) Unwrap() []error { return e.Errs }

// ExceptionHandler registers h for errors that match E with errors.As (FastAPI:
// @app.exception_handler(ExcClass)). E is inferred from h. Registering for E =
// error installs the server-error handler (FastAPI: a handler for Exception or
// 500), which also receives recovered panics. Handlers for *HTTPException and
// *RequestValidationError replace the default ones.
func ExceptionHandler[E error](app *App, h func(ctx context.Context, r *Request, err E) (Responder, error)) {
	panic(notImplemented)
}

// StatusExceptionHandler registers h for *HTTPException errors with the given
// status, including the router's own 404 and 405 (FastAPI:
// @app.exception_handler(404)). Status handlers are consulted before type
// handlers.
func StatusExceptionHandler(app *App, status int, h func(ctx context.Context, r *Request, err *HTTPException) (Responder, error)) {
	panic(notImplemented)
}

// HTTPExceptionHandler is the default handler for *HTTPException (FastAPI:
// fastapi.exception_handlers.http_exception_handler). Custom handlers can
// delegate to it.
func HTTPExceptionHandler(ctx context.Context, r *Request, err *HTTPException) (Responder, error) {
	panic(notImplemented)
}

// RequestValidationExceptionHandler is the default handler for
// *RequestValidationError (FastAPI:
// fastapi.exception_handlers.request_validation_exception_handler).
func RequestValidationExceptionHandler(ctx context.Context, r *Request, err *RequestValidationError) (Responder, error) {
	panic(notImplemented)
}
