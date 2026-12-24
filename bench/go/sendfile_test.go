package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"syscall"
	"testing"
)

// rfWriter has the io.ReaderFrom of net/http's HTTP/1 response and records what it is given.
type rfWriter struct {
	h    http.Header
	code int
	src  io.Reader
	n    int64
}

func (w *rfWriter) Header() http.Header         { return w.h }
func (w *rfWriter) WriteHeader(code int)        { w.code = code }
func (w *rfWriter) Write(p []byte) (int, error) { return len(p), nil }
func (w *rfWriter) ReadFrom(r io.Reader) (int64, error) {
	w.src = r
	n, err := io.Copy(io.Discard, r)
	w.n += n
	return n, err
}

// The static scenario: a 100 KB file through the whole stack (the layers of the
// App and the StaticFiles app) reaches the ReadFrom of the response writer as the
// file, or one io.LimitedReader around it, which is what lets net/http use sendfile
// (net.sendFile looks through one io.LimitedReader). The uvicorn layer's part is
// tested in uvicorn/httpguard_test.go.
func TestStaticReachesReadFromAsAFile(t *testing.T) {
	t.Parallel()
	app := newTestApp(t)
	req := httptest.NewRequest("GET", "/static/blob.txt", nil)
	w := &rfWriter{h: http.Header{}}
	app.ServeHTTP(w, req)
	if w.src == nil {
		t.Fatal("the file was not copied with ReadFrom")
	}
	inner := w.src
	if lr, ok := inner.(*io.LimitedReader); ok {
		inner = lr.R
	}
	if _, ok := inner.(syscall.Conn); !ok {
		t.Errorf("ReadFrom got %T (%T inside): sendfile cannot be used", w.src, inner)
	}
	if w.n != 24*4000 {
		t.Errorf("sent %d bytes", w.n)
	}
}
