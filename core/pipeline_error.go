package core

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/params"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// Error handling of the pipeline.
//
// The pipeline meets these failures; fail classifies them the way FastAPI's
// exception handlers do:
//
//	*requestValidationError, *params.BodyJSONError   422 {"detail": [...]}  (RequestValidationError)
//	*HTTPException (also wrapped)              its status, {"detail": ...} and headers
//	*http.MaxBytesError                        413 {"detail": "Content Too Large"} (P5-02)
//	ErrClientDisconnect                        nothing is written: the client is gone
//	anything else (also a panic)               not handled here: it travels to the
//	                                           server-error layer (500)
//
// The types below stand in for the public RequestValidationError and
// ResponseValidationError of exceptions.go, which P2-09 implements; P2-09 replaces
// them (keeping Errors and body) and turns fail into "panic(err)" so that the
// exception layer finds the handler by type.

// requestValidationError is the 422 of a request whose input is invalid (FastAPI:
// RequestValidationError).
type requestValidationError struct {
	errs []schema.ErrorDetail
	// body is the parsed body for RequestValidationError.Body; nil when none.
	body     any
	endpoint exceptions.EndpointContext
}

// Errors returns the details in FastAPI's order.
func (e *requestValidationError) Errors() []schema.ErrorDetail { return e.errs }

// Error implements error.
func (e *requestValidationError) Error() string {
	return fmt.Sprintf("fastapi: %d validation error(s) for the request of %s: %s",
		len(e.errs), e.endpoint.Path, schema.NewValidationError(e.errs...))
}

// responseValidationError is the failure of a handler result against its response
// model (FastAPI: ResponseValidationError). It is a server error: nothing handles
// it, the client gets a 500 and the server reports it.
type responseValidationError struct {
	errs []schema.ErrorDetail
	// body is the handler's result (FastAPI: body=response_content).
	body     any
	endpoint exceptions.EndpointContext
}

// Errors returns the details; every location starts with "response".
func (e *responseValidationError) Errors() []schema.ErrorDetail { return e.errs }

// Error implements error.
func (e *responseValidationError) Error() string {
	return fmt.Sprintf("fastapi: the response of %s does not satisfy its response model: %s",
		e.endpoint.Path, schema.NewValidationError(e.errs...))
}

// fail answers the failure err of the pipeline (see the table above). It is the
// single place P2-09 changes.
func (p *routePlan) fail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, responses.ErrClientDisconnect) {
		return
	}
	var jerr *params.BodyJSONError
	if errors.As(err, &jerr) {
		writeValidationDetail(w, r, jerr.Errors())
		return
	}
	var verr *requestValidationError
	if errors.As(err, &verr) {
		writeValidationDetail(w, r, verr.errs)
		return
	}
	var herr *exceptions.HTTPException
	if errors.As(err, &herr) {
		writeHTTPException(w, r, herr)
		return
	}
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) {
		writeHTTPException(w, r, exceptions.NewHTTPException(http.StatusRequestEntityTooLarge, "Content Too Large"))
		return
	}
	panic(err)
}

// writeValidationDetail is request_validation_exception_handler: 422 with
// {"detail": errors}.
func writeValidationDetail(w http.ResponseWriter, r *http.Request, errs []schema.ErrorDetail) {
	body, err := schema.AppendJSONable(nil, map[string]any{"detail": errs})
	if err != nil {
		// A raw body that is not UTF-8 is the input of its error. FastAPI's
		// jsonable_encoder cannot decode it and answers 500; a client must not be
		// able to cause that, so the bytes are shown with U+FFFD for what is invalid
		// (docs/compat.md).
		errs = slices.Clone(errs)
		for i := range errs {
			if b, ok := errs[i].Input.([]byte); ok {
				errs[i].Input = strings.ToValidUTF8(string(b), "\uFFFD")
			}
		}
		if body, err = schema.AppendJSONable(nil, map[string]any{"detail": errs}); err != nil {
			panic(fmt.Errorf("fastapi: encoding the 422 detail: %w", err))
		}
	}
	writeErrorResponse(w, r, &responses.Outgoing{Status: http.StatusUnprocessableEntity, Body: body, ContentType: "application/json"})
}

// writeErrorResponse writes the response of an error. A status that cannot be sent
// is a server error (the error handler is wrong), raised before anything is
// written; a failing write means that the client is gone.
func writeErrorResponse(w http.ResponseWriter, r *http.Request, o *responses.Outgoing) {
	if err := checkFinalStatus(o.Status); err != nil {
		panic(err)
	}
	_ = responses.WriteOut(w, r, o)
}

// checkFinalStatus is the check that writeOut makes before it writes anything: a
// final response needs a status from 200 to 999 (101 aside). 0 is not accepted
// here, where a response class would default it to 200.
func checkFinalStatus(status int) error {
	if status == 0 {
		return nil
	}
	if status < 100 || status > 999 || (status < 200 && status != http.StatusSwitchingProtocols) {
		return fmt.Errorf("fastapi: invalid final response status %d", status)
	}
	return nil
}

// writeHTTPException is http_exception_handler: the status of the exception, its
// headers and {"detail": detail}. A nil detail is the phrase of the status. A body
// is not sent for the statuses that have none (Starlette: is_body_allowed_for_status_code).
func writeHTTPException(w http.ResponseWriter, r *http.Request, e *exceptions.HTTPException) {
	if e.StatusCode == 0 {
		// FastAPI's HTTPException requires a status code, so a zero one is a mistake
		// in the application, not an answer of 200.
		panic(errors.New("fastapi: an HTTPException has no StatusCode"))
	}
	hdr := make(http.Header, len(e.Headers))
	for k, v := range e.Headers {
		hdr.Add(k, v)
	}
	if !bodyAllowedForStatus(e.StatusCode) {
		writeErrorResponse(w, r, &responses.Outgoing{Status: e.StatusCode, Headers: hdr})
		return
	}
	detail := e.Detail
	if detail == nil {
		detail = statusPhrase(e.StatusCode)
	}
	body, err := schema.AppendJSONable(nil, map[string]any{"detail": detail})
	if err != nil {
		panic(fmt.Errorf("fastapi: encoding the detail of an HTTPException: %w", err))
	}
	writeErrorResponse(w, r, &responses.Outgoing{Status: e.StatusCode, Body: body, ContentType: "application/json", Headers: hdr})
}

// statusPhrase is Python's http.HTTPStatus(code).phrase, which differs from
// net/http's text for a few codes; unknown codes have none.
func statusPhrase(code int) string {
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
