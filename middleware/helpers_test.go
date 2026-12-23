package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// rawServer serves h on a real listener (net/http server and transport), where the
// response headers and the chunking are the ones a client sees.
func rawServer(t testing.TB, h http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv
}
