package golden_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
)

type events struct {
	mu sync.Mutex
	s  []string
}

func (e *events) Add(s string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.s = append(e.s, s)
}

func (e *events) get() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.s)
}

// waitingHandler stands in for *fastapi.App: it starts work after the response and has
// WaitBackground.
type waitingHandler struct {
	h  http.HandlerFunc
	wg sync.WaitGroup
	ev *events
}

func (w *waitingHandler) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	w.h(rw, r)
	w.wg.Go(func() { w.ev.Add("cleanup") })
}

func (w *waitingHandler) WaitBackground(context.Context) error { w.wg.Wait(); return nil }

func TestWithSendLog(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		path string
		h    http.HandlerFunc
		want []string
	}{
		{"write marks send before the body", "/a", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("x")) }, []string{"send", "cleanup"}},
		{"status only marks send once", "/a", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
			_, _ = w.Write(nil)
		}, []string{"send", "cleanup"}},
		{"flush marks send", "/a", func(w http.ResponseWriter, r *http.Request) { _ = http.NewResponseController(w).Flush() }, []string{"send", "cleanup"}},
		{"the skipped path is not recorded", "/log", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("[]")) }, []string{"cleanup"}},
		{"nothing written: no send", "/a", func(w http.ResponseWriter, r *http.Request) {}, []string{"cleanup"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ev := &events{}
			h := golden.WithSendLog(&waitingHandler{h: tt.h, ev: ev}, ev, "/log")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tt.path, http.NoBody))
			if got := ev.get(); !slices.Equal(got, tt.want) {
				t.Fatalf("events = %q, want %q", got, tt.want)
			}
		})
	}
}

// A handler that is not a *App (no WaitBackground) is wrapped as is.
func TestWithSendLogPlainHandler(t *testing.T) {
	t.Parallel()
	ev := &events{}
	h := golden.WithSendLog(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("x")) }), ev, "/log")
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", http.NoBody))
	if got := ev.get(); !slices.Equal(got, []string{"send"}) {
		t.Fatalf("events = %q", got)
	}
}

// Do leaves out the Content-Length of a response that was flushed (a streaming response
// is chunked on a real server), and adds it to one that was not.
func TestDoContentLengthOfFlushedResponse(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name    string
		flush   bool
		wantLen bool
	}{{"plain", false, true}, {"flushed", true, false}} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e, err := golden.Do(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte("ab"))
				if tt.flush {
					_ = http.NewResponseController(w).Flush()
				}
			}), golden.Request{Name: "x", Method: http.MethodGet, Path: "/"})
			if err != nil {
				t.Fatal(err)
			}
			if _, has := e.Headers["content-length"]; has != tt.wantLen {
				t.Fatalf("headers = %v, content-length present = %v, want %v", e.Headers, has, tt.wantLen)
			}
		})
	}
}

// The body of a HEAD response is dropped, and its Content-Length is the length of what
// the handler wrote (net/http's server does the same).
func TestDoHeadDropsBody(t *testing.T) {
	t.Parallel()
	e, err := golden.Do(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"a":1}`))
	}), golden.Request{Name: "x", Method: http.MethodHead, Path: "/"})
	if err != nil {
		t.Fatal(err)
	}
	if e.Body.Type != golden.BodyEmpty || !slices.Equal(e.Headers["content-length"], []string{"7"}) {
		t.Fatalf("body = %+v, headers = %v", e.Body, e.Headers)
	}
}
