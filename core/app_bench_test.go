package core

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// discardWriter is a ResponseWriter that costs nothing, so the benchmark
// measures the stack and not the recorder.
type discardWriter struct{ h http.Header }

func (d *discardWriter) Header() http.Header         { return d.h }
func (d *discardWriter) WriteHeader(int)             {}
func (d *discardWriter) Write(p []byte) (int, error) { return len(p), nil }

var _ io.Writer = (*discardWriter)(nil)

func benchStack(b *testing.B, nMiddleware int) {
	a := New()
	for range nMiddleware {
		a.AddMiddleware(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { next.ServeHTTP(w, r) })
		})
	}
	if err := a.Build(); err != nil {
		b.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/items/1", nil)
	w := &discardWriter{h: http.Header{}}
	b.ReportAllocs()
	for b.Loop() {
		clear(w.h) // net/http hands every request an empty header map
		a.ServeHTTP(w, req)
	}
}

// BenchmarkServeHTTPStack measures the middleware skeleton (server-error layer,
// conninfo.Info, 404 placeholder) with user middleware in front of the router.
func BenchmarkServeHTTPStack(b *testing.B) {
	b.Run("middlewares=0", func(b *testing.B) { benchStack(b, 0) })
	b.Run("middlewares=5", func(b *testing.B) { benchStack(b, 5) })
}

// BenchmarkServeHTTPTerminal isolates the cost of the skeleton itself: the
// conninfo.Info setup and the server-error layer around a handler that writes nothing.
func BenchmarkServeHTTPTerminal(b *testing.B) {
	a := New()
	a.AddMiddleware(terminal(func(w http.ResponseWriter, r *http.Request) {}))
	if err := a.Build(); err != nil {
		b.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/", nil)
	w := &discardWriter{h: http.Header{}}
	b.ReportAllocs()
	for b.Loop() {
		clear(w.h) // net/http hands every request an empty header map
		a.ServeHTTP(w, req)
	}
}
