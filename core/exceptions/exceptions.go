package exceptions

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/schema"
)

// HTTPException is an error that produces an HTTP error response (FastAPI:
// fastapi.HTTPException). The default handler responds with
// {"detail": Detail}, the status code and the headers; a nil Detail becomes the
// status phrase ("Not Found"). Return it from handlers, providers and cleanups.
type HTTPException struct {
	// StatusCode is the HTTP status code of the response (FastAPI: status_code).
	StatusCode int
	// Detail is the value of the "detail" key of the JSON body; nil means the
	// phrase of the status (FastAPI: detail).
	Detail any
	// Headers are added to the response (FastAPI: headers).
	Headers map[string]string
}

// NewHTTPException returns an *HTTPException. Like Starlette's constructor, it
// fills a nil detail with the phrase of the status ("Not Found"), so that a handler
// sees what the client gets; an exception built as a literal keeps a nil Detail, which
// the default handler answers with the same phrase. Set Headers on the result, or use
// a composite literal, to add headers such as WWW-Authenticate.
func NewHTTPException(status int, detail any) *HTTPException {
	if detail == nil {
		detail = StatusPhrase(status)
	}
	return &HTTPException{StatusCode: status, Detail: detail}
}

// Error implements error with Starlette's str(HTTPException): "<status>: <detail>",
// for example "404: Not Found". A nil Detail shows the status phrase.
func (e *HTTPException) Error() string {
	detail := e.Detail
	if detail == nil {
		detail = StatusPhrase(e.StatusCode)
	}
	return fmt.Sprintf("%d: %v", e.StatusCode, detail)
}

// StatusPhrase returns the reason phrase of a status code as Python's
// http.client.responses has it, which is what FastAPI shows as the default detail
// of an HTTPException. It differs from net/http's text for 413, 414, 416, 418 and
// 422; an unknown code has the empty phrase. Use it for the detail of an error response
// that has to read as FastAPI's does.
func StatusPhrase(code int) string {
	switch code {
	case http.StatusRequestEntityTooLarge:
		return "Content Too Large"
	case http.StatusRequestURITooLong:
		return "URI Too Long"
	case http.StatusRequestedRangeNotSatisfiable:
		return "Range Not Satisfiable"
	case http.StatusTeapot:
		return "I'm a Teapot"
	case http.StatusUnprocessableEntity:
		return "Unprocessable Content"
	}
	return http.StatusText(code)
}

// WebSocketException closes a WebSocket with Code and Reason (FastAPI:
// fastapi.WebSocketException).
type WebSocketException struct {
	// Code is the WebSocket close code (RFC 6455, section 7.4).
	Code int
	// Reason is the close reason sent to the peer.
	Reason string
}

// NewWebSocketException returns a *WebSocketException.
func NewWebSocketException(code int, reason string) *WebSocketException {
	return &WebSocketException{Code: code, Reason: reason}
}

// Error implements error with Starlette's str(WebSocketException):
// "<code>: <reason>".
func (e *WebSocketException) Error() string { return fmt.Sprintf("%d: %s", e.Code, e.Reason) }

// EndpointContext identifies the endpoint in validation errors (FastAPI:
// fastapi.exceptions.EndpointContext).
type EndpointContext struct {
	// Function is the name of the handler function (FastAPI: function).
	Function string
	// Path is the method and path of the route, "GET /items/{item_id}" (FastAPI: path).
	Path string
	// File is the source file the handler is defined in (FastAPI: file).
	File string
	// Line is the line of the handler's definition in File (FastAPI: line).
	Line int
}

// ValidationException is what the validation errors have in common (FastAPI:
// fastapi.exceptions.ValidationException, the base class of RequestValidationError,
// WebSocketRequestValidationError and ResponseValidationError). Use it as the type
// argument of ExceptionHandler, or with errors.As, to treat all three alike.
type ValidationException interface {
	error
	// Errors returns the error details in pydantic's format.
	Errors() []schema.ErrorDetail
}

// RequestValidationError reports invalid request input (FastAPI:
// RequestValidationError). The default handler responds 422 with
// {"detail": Errors()}.
type RequestValidationError struct {
	// Body is the request body that failed (FastAPI: exc.body): the parsed JSON (nil,
	// bool, string, int64, float64, []any and *schema.Object, which keeps the order of
	// the keys), the form, or the text of the body when it is not valid JSON; nil when
	// there was none.
	Body any
	// Endpoint is the route that was being served.
	Endpoint EndpointContext
	errors   []schema.ErrorDetail
}

// NewRequestValidationError returns a *RequestValidationError (FastAPI:
// RequestValidationError(errors, body=body)). Set Endpoint on the result to name
// the route.
func NewRequestValidationError(errs []schema.ErrorDetail, body any) *RequestValidationError {
	return &RequestValidationError{Body: body, errors: errs}
}

// Errors returns the error details in pydantic's format.
func (e *RequestValidationError) Errors() []schema.ErrorDetail { return e.errors }

// Error implements error with FastAPI's str(ValidationException): the number of
// errors, each error as pydantic's error dict, and the endpoint.
func (e *RequestValidationError) Error() string { return validationText(e.errors, e.Endpoint) }

// WebSocketRequestValidationError reports invalid WebSocket input (FastAPI:
// WebSocketRequestValidationError). The connection is closed with code 1008.
type WebSocketRequestValidationError struct {
	// Endpoint is the route that was being served.
	Endpoint EndpointContext
	errors   []schema.ErrorDetail
}

// NewWebSocketRequestValidationError returns a *WebSocketRequestValidationError
// (FastAPI: WebSocketRequestValidationError(errors)).
func NewWebSocketRequestValidationError(errs []schema.ErrorDetail) *WebSocketRequestValidationError {
	return &WebSocketRequestValidationError{errors: errs}
}

// Errors returns the error details.
func (e *WebSocketRequestValidationError) Errors() []schema.ErrorDetail { return e.errors }

// Error implements error (see RequestValidationError.Error).
func (e *WebSocketRequestValidationError) Error() string {
	return validationText(e.errors, e.Endpoint)
}

// ResponseValidationError reports a handler result that does not satisfy the
// response model (FastAPI: ResponseValidationError). It has no default handler
// and becomes a 500.
type ResponseValidationError struct {
	// Body is the handler's result that failed the validation.
	Body any
	// Endpoint is the route that was being served.
	Endpoint EndpointContext
	errors   []schema.ErrorDetail
}

// NewResponseValidationError returns a *ResponseValidationError (FastAPI:
// ResponseValidationError(errors, body=body)).
func NewResponseValidationError(errs []schema.ErrorDetail, body any) *ResponseValidationError {
	return &ResponseValidationError{Body: body, errors: errs}
}

// Errors returns the error details.
func (e *ResponseValidationError) Errors() []schema.ErrorDetail { return e.errors }

// Error implements error (see RequestValidationError.Error).
func (e *ResponseValidationError) Error() string { return validationText(e.errors, e.Endpoint) }

// FastAPIError is a generic FastAPI-specific error (FastAPI: FastAPIError, a
// RuntimeError). DependencyScopeError is one: errors.As finds it through that
// error's Unwrap.
type FastAPIError struct {
	// Message is the text returned by Error.
	Message string
}

// Error implements error.
func (e *FastAPIError) Error() string { return e.Message }

// DependencyScopeError reports an invalid use of dependency scopes (FastAPI:
// DependencyScopeError). Static violations are reported by Build; a missing
// lifespan dependency at request time is reported as this error (500).
type DependencyScopeError struct {
	// Message is the text returned by Error.
	Message string
}

// Error implements error.
func (e *DependencyScopeError) Error() string { return e.Message }

// Unwrap returns the *FastAPIError that DependencyScopeError is a kind of (FastAPI:
// class DependencyScopeError(FastAPIError)).
func (e *DependencyScopeError) Unwrap() error { return &FastAPIError{Message: e.Message} }

// Is reports whether target is a *FastAPIError with the same message, so that
// errors.Is(err, fastAPIError) holds although Unwrap builds the FastAPIError anew.
func (e *DependencyScopeError) Is(target error) bool {
	fe, ok := target.(*FastAPIError)
	return ok && fe.Message == e.Message
}

// BuildError collects every definition error found by Build, so that a wrong
// app is reported completely at startup instead of one error per run (FastAPI
// raises the first one). Retrieve it with errors.As; errors.Is and errors.As
// also look into the collected errors.
type BuildError struct {
	// Errs are the definition errors, in the order Build found them.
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
