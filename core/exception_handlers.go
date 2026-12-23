package core

import (
	"context"

	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
)

// ExceptionHandler registers h for errors that match E with errors.As (FastAPI:
// @app.exception_handler(ExcClass)). E is inferred from h. Registering for E =
// error installs the server-error handler (FastAPI: a handler for Exception or
// 500), which also receives recovered panics. Handlers for *HTTPException and
// *RequestValidationError replace the default ones.
func ExceptionHandler[E error](app *App, h func(ctx context.Context, r *Request, err E) (responses.Responder, error)) {
	panic(notImplemented)
}

// StatusExceptionHandler registers h for *HTTPException errors with the given
// status, including the router's own 404 and 405 (FastAPI:
// @app.exception_handler(404)). Status handlers are consulted before type
// handlers.
func StatusExceptionHandler(app *App, status int, h func(ctx context.Context, r *Request, err *exceptions.HTTPException) (responses.Responder, error)) {
	panic(notImplemented)
}

// HTTPExceptionHandler is the default handler for *HTTPException (FastAPI:
// fastapi.exception_handlers.http_exception_handler). Custom handlers can
// delegate to it.
func HTTPExceptionHandler(ctx context.Context, r *Request, err *exceptions.HTTPException) (responses.Responder, error) {
	panic(notImplemented)
}

// RequestValidationExceptionHandler is the default handler for
// *RequestValidationError (FastAPI:
// fastapi.exception_handlers.request_validation_exception_handler).
func RequestValidationExceptionHandler(ctx context.Context, r *Request, err *exceptions.RequestValidationError) (responses.Responder, error) {
	panic(notImplemented)
}
