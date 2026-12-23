package core

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
)

// A request-scoped cleanup runs after the response is complete for the client (FastAPI:
// the response is sent before request_astack unwinds). net/http finishes the response (the
// end of a chunked body, END_STREAM of HTTP/2, the next request of a keep-alive connection)
// when the handler returns, so the cleanup must not run in the handler goroutine. These
// tests use real servers; a cleanup that blocks until the client is done makes a
// regression a timeout.

type cuSlow struct {
	started chan struct{}
	release chan struct{}
	app     *App
}

// cuSlowApp has /json (Content-Length) and /stream (chunked) routes with a request-scoped
// dependency whose cleanup blocks until release is closed.
func cuSlowApp() *cuSlow {
	s := &cuSlow{started: make(chan struct{}, 8), release: make(chan struct{})}
	a := New()
	ProvideWithCleanup(a, func(context.Context, struct{}) (*cuDB, di.Cleanup, error) {
		return &cuDB{}, func(context.Context, error) error {
			s.started <- struct{}{}
			<-s.release
			return nil
		}, nil
	})
	Get(a, "/json", func(context.Context, cuIn) (clOut, error) { return clOut{"ok": true}, nil }, Name("json"))
	Get(a, "/stream", func(context.Context, cuIn) (any, error) {
		return responses.NewStreamingResponse(responses.StreamChunks(func(yield func(string) bool) {
			_ = yield("a;") && yield("b;")
		}), "text/plain"), nil
	}, Name("stream"))
	s.app = a
	return s
}

func cuGet(t *testing.T, c *http.Client, url string) string {
	t.Helper()
	res, err := c.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v (the response must not wait for the cleanup)", url, err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("reading %s: %v (the end of the body must not wait for the cleanup)", url, err)
	}
	return string(b)
}

func TestRequestCleanupDoesNotDelayTheResponse(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		http2 bool
	}{{"http1", false}, {"http2", true}} {
		for path, want := range map[string]string{"/json": `{"ok":true}`, "/stream": "a;b;"} {
			t.Run(tc.name+path, func(t *testing.T) {
				t.Parallel()
				s := cuSlowApp()
				srv := httptest.NewUnstartedServer(s.app)
				srv.EnableHTTP2 = tc.http2
				if tc.http2 {
					srv.StartTLS()
				} else {
					srv.Start()
				}
				defer srv.Close()
				c := srv.Client()
				c.Timeout = 5 * time.Second
				if got := cuGet(t, c, srv.URL+path); got != want {
					t.Fatalf("body = %q", got)
				}
				select {
				case <-s.started: // the cleanup is running, and blocked
				case <-time.After(5 * time.Second):
					t.Fatal("the cleanup did not start")
				}
				close(s.release)
				if err := s.app.waitBackground(context.Background()); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

// On a keep-alive connection the next request does not wait for the cleanup of the
// previous one.
func TestRequestCleanupDoesNotBlockTheNextRequestOnTheConnection(t *testing.T) {
	t.Parallel()
	s := cuSlowApp()
	srv := httptest.NewServer(s.app)
	defer srv.Close()
	tr := &http.Transport{MaxConnsPerHost: 1}
	defer tr.CloseIdleConnections()
	c := &http.Client{Transport: tr, Timeout: 5 * time.Second}
	for range 3 {
		if got := cuGet(t, c, srv.URL+"/json"); got != `{"ok":true}` {
			t.Fatalf("body = %q", got)
		}
	}
	for range 3 {
		select {
		case <-s.started:
		case <-time.After(5 * time.Second):
			t.Fatal("a cleanup did not start")
		}
	}
	close(s.release)
	if err := s.app.waitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
}
