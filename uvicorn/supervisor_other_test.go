//go:build !unix

package uvicorn

import "net/http"

// There is no supervisor here (see supervisor_other.go): the helper process is never
// started, so its handler is a placeholder.
func workersHelperHandler() http.Handler { return http.NotFoundHandler() }
