package middleware_test

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fullWriter is a ResponseWriter that has everything net/http's has (Flusher, Hijacker,
// ReaderFrom, Pusher) and records what is done to it.
type fullWriter struct {
	*recorder
	hijacked  bool
	readFroms int
	pushes    int
}

func newFullWriter() *fullWriter { return &fullWriter{recorder: newRecorder()} }

func (w *fullWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.hijacked = true
	c1, c2 := net.Pipe()
	_ = c2.Close()
	return c1, nil, nil
}

func (w *fullWriter) ReadFrom(r io.Reader) (int64, error) {
	w.readFroms++
	return io.Copy(writerOnly{w}, r)
}

func (w *fullWriter) Push(string, *http.PushOptions) error { w.pushes++; return nil }

// unwrapper hides everything but Unwrap, like the writers of other middleware.
type unwrapper struct {
	inner http.ResponseWriter
}

func (u *unwrapper) Header() http.Header         { return u.inner.Header() }
func (u *unwrapper) Write(p []byte) (int, error) { return u.inner.Write(p) }
func (u *unwrapper) WriteHeader(c int)           { u.inner.WriteHeader(c) }
func (u *unwrapper) Unwrap() http.ResponseWriter { return u.inner }

// The writers that the middleware hand to the handler below must keep what
// http.ResponseController needs: Flush, Hijack and the other methods through Unwrap.
func TestWritersKeepCapabilities(t *testing.T) {
	for name, mw := range map[string]func(http.Handler) http.Handler{
		"cors": corsAll(),
		"gzip": gzipDefault(),
	} {
		t.Run(name, func(t *testing.T) {
			var gotHijack, gotFlush error
			var gotReadFrom int64
			var rfErr error
			inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/plain")
				w.WriteHeader(200)
				rc := http.NewResponseController(w)
				gotFlush = rc.Flush()
				if rf, ok := w.(io.ReaderFrom); ok {
					gotReadFrom, rfErr = rf.ReadFrom(strings.NewReader("hello"))
				} else {
					rfErr = errors.New("no ReaderFrom")
				}
				_, _, gotHijack = rc.Hijack()
			})
			fw := newFullWriter()
			req := httptest.NewRequest("GET", "/", nil)
			req.Header.Set("Origin", "https://example.org")
			req.Header.Set("Accept-Encoding", "gzip")
			mw(inner).ServeHTTP(fw, req)
			if gotFlush != nil {
				t.Errorf("Flush: %v", gotFlush)
			}
			if rfErr != nil || gotReadFrom != 5 {
				t.Errorf("ReadFrom: %d, %v", gotReadFrom, rfErr)
			}
			if gotHijack != nil || !fw.hijacked {
				t.Errorf("Hijack: %v (hijacked %v)", gotHijack, fw.hijacked)
			}
			if !containsEvent(fw.events, "flush") {
				t.Errorf("no flush reached the writer: %v", fw.events)
			}
		})
	}
}

func containsEvent(events []string, e string) bool {
	for _, x := range events {
		if x == e {
			return true
		}
	}
	return false
}

// A writer that is wrapped by other middleware (Unwrap only) is still reachable by the
// ResponseController through ours, and ours work on top of a writer that has nothing but
// Unwrap: the flush finds its way down.
func TestWritersOverUnwrapOnly(t *testing.T) {
	for name, mw := range map[string]func(http.Handler) http.Handler{
		"cors": corsAll(),
		"gzip": gzipDefault(),
	} {
		t.Run(name, func(t *testing.T) {
			rec := newRecorder()
			var flushErr error
			inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(200)
				_, _ = w.Write([]byte("x"))
				flushErr = http.NewResponseController(w).Flush()
			})
			req := httptest.NewRequest("GET", "/", nil)
			req.Header.Set("Origin", "https://example.org")
			mw(inner).ServeHTTP(&unwrapper{rec}, req)
			if flushErr != nil || !containsEvent(rec.events, "flush") {
				t.Errorf("flush: err %v, events %v", flushErr, rec.events)
			}
		})
	}
}

// Flush on a writer that cannot flush is http.ErrNotSupported, not a panic.
func TestFlushNotSupported(t *testing.T) {
	for name, mw := range map[string]func(http.Handler) http.Handler{"cors": corsAll(), "gzip": gzipDefault()} {
		t.Run(name, func(t *testing.T) {
			var err error
			inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				err = http.NewResponseController(w).Flush()
			})
			mw(inner).ServeHTTP(&bareWriter{h: http.Header{}}, httptest.NewRequest("GET", "/", nil))
			if !errors.Is(err, http.ErrNotSupported) {
				t.Errorf("Flush = %v, want http.ErrNotSupported", err)
			}
		})
	}
}

type bareWriter struct {
	h    http.Header
	body bytes.Buffer
}

func (b *bareWriter) Header() http.Header         { return b.h }
func (b *bareWriter) Write(p []byte) (int, error) { return b.body.Write(p) }
func (b *bareWriter) WriteHeader(int)             {}

type writerOnly struct{ io.Writer }
