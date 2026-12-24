package core

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/params"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// Error handling of the pipeline.
//
// The pipeline does not answer a failure itself. It raises it, the way FastAPI's
// route handler raises an exception: fail panics with the error, and the exception
// layer of the app (exception_handlers.go, Starlette's ExceptionMiddleware) finds
// the handler of its type and writes the response. What cannot be handled there
// travels on to the server-error layer (500).
//
// fail first turns the failures of the binder into the public exception types:
//
//	*params.BodyJSONError   *exceptions.RequestValidationError (422), Body is the text
//	*http.MaxBytesError     *exceptions.HTTPException(413, "Content Too Large") (P5-02)
//	ErrClientDisconnect     nothing is raised: the client is gone, there is no one to answer
//
// Anything else (an *HTTPException, a custom error, an error of a provider or of
// the handler, an *exceptions.RequestValidationError) is raised as it is.

// newRequestValidationError is the 422 of a request whose input is invalid (FastAPI:
// RequestValidationError(errors, body=body, endpoint_ctx=...)).
func (p *routePlan) newRequestValidationError(errs []schema.ErrorDetail, body any) *exceptions.RequestValidationError {
	e := exceptions.NewRequestValidationError(errs, body)
	e.Endpoint = p.endpoint
	return e
}

// newResponseValidationError is the failure of a handler result against its
// response model (FastAPI: ResponseValidationError(errors, body=response_content,
// endpoint_ctx=...)). It is a server error unless the app handles its type: the
// client gets a 500 and the server reports it.
func (p *routePlan) newResponseValidationError(errs []schema.ErrorDetail, body any) *exceptions.ResponseValidationError {
	e := exceptions.NewResponseValidationError(errs, body)
	e.Endpoint = p.endpoint
	return e
}

// fail raises the failure err of the pipeline (see above). It does not return
// unless the client is gone.
func (p *routePlan) fail(_ http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, responses.ErrClientDisconnect) {
		return
	}
	var jerr *params.BodyJSONError
	if errors.As(err, &jerr) {
		ve := p.newRequestValidationError(jerr.Errors(), string(jerr.Doc))
		if obs := observerIn(conninfo.Of(r)); obs != nil {
			obs.ValidationFailed(r.Context(), ve)
		}
		panic(ve)
	}
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) {
		panic(exceptions.NewHTTPException(http.StatusRequestEntityTooLarge, "Content Too Large"))
	}
	panic(err)
}

// validationResponse is request_validation_exception_handler's response: 422 with
// {"detail": errors}.
func validationResponse(errs []schema.ErrorDetail) *responses.Response {
	body, err := schema.AppendJSONable(nil, map[string]any{"detail": errs})
	if err != nil {
		// A raw body that is not UTF-8 is the input of its error. FastAPI's
		// jsonable_encoder cannot decode it and answers 500; a client must not be
		// able to cause that, so the bytes are shown with U+FFFD for what is invalid
		// (docs/compat.md).
		errs = slices.Clone(errs)
		for i := range errs {
			if b, ok := errs[i].Input.([]byte); ok {
				errs[i].Input = strings.ToValidUTF8(string(b), "�")
			}
		}
		if body, err = schema.AppendJSONable(nil, map[string]any{"detail": errs}); err != nil {
			panic(fmt.Errorf("fastapi: encoding the 422 detail: %w", err))
		}
	}
	return responses.NewResponse(http.StatusUnprocessableEntity, body, "application/json")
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

// httpExceptionResponse is http_exception_handler's response: the status of the
// exception, its headers and {"detail": detail}. A nil detail is the phrase of the
// status. A body is not sent for the statuses that have none (Starlette:
// is_body_allowed_for_status_code), and then there is no Content-Type either.
func httpExceptionResponse(e *exceptions.HTTPException) (*responses.Response, error) {
	if e.StatusCode == 0 {
		// FastAPI's HTTPException requires a status code, so a zero one is a mistake
		// in the application, not an answer of 200.
		return nil, errors.New("fastapi: an HTTPException has no StatusCode")
	}
	var hdr http.Header
	if len(e.Headers) > 0 {
		hdr = make(http.Header, len(e.Headers))
		for k, v := range e.Headers {
			hdr.Add(k, v)
		}
	}
	if !bodyAllowedForStatus(e.StatusCode) {
		resp := responses.NewResponse(e.StatusCode, nil, "")
		resp.Headers = hdr
		return resp, nil
	}
	detail := e.Detail
	if detail == nil {
		detail = exceptions.StatusPhrase(e.StatusCode)
	}
	body, err := schema.AppendJSONable(nil, map[string]any{"detail": detail})
	if err != nil {
		return nil, fmt.Errorf("fastapi: encoding the detail of an HTTPException: %w", err)
	}
	resp := responses.NewResponse(e.StatusCode, body, "application/json")
	resp.Headers = hdr
	return resp, nil
}
