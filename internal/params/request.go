package params

import (
	"net/http"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
)

// Request is the part of a request that the binder reads (FastAPI: the
// starlette.requests.Request that request_params_to_args and
// request_body_to_args take). package core's *Request satisfies it with its
// existing public methods; the binder cannot name that type because core
// imports this package.
//
// The path parameters are not here: the binder reads them from the
// conninfo.Info that core installs in the request's context.
type Request interface {
	// HTTPRequest is the underlying *http.Request (headers, context, and the
	// PathValue fallback for a request that no router matched).
	HTTPRequest() *http.Request
	// Headers is request.headers.
	Headers() datastructures.Headers
	// QueryParams is request.query_params.
	QueryParams() datastructures.QueryParams
	// CookieMap is request.cookies. The map must not be modified.
	CookieMap() map[string]string
	// FormData is the parsed form (request.form()), read with the route's limits.
	FormData() (*datastructures.FormData, error)
	// BodyBytes is request.body().
	BodyBytes() ([]byte, error)
}
