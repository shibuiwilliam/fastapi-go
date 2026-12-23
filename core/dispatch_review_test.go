package core

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/internal/routing"
)

// Decision D-050: the default methods of AddRoute follow Starlette's "a function
// endpoint is GET, a class (ASGI app) endpoint takes every method".
func TestAddRouteDefaultMethods(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	mux.HandleFunc("/proxy/", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("mux " + r.Method)) })
	a := New()
	a.AddRoute("/func", nil, http.HandlerFunc(dpNamedHandler))
	a.AddRoute("/func-empty", []string{}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(r.Method)) }))
	a.AddRoute("/proxy/", nil, mux)
	a.AddRoute("/struct", nil, dpTypeHandler{})
	a.AddRoute("/struct-get", []string{"GET"}, dpTypeHandler{})
	tests := []struct {
		method, target string
		code           int
		allow          string
	}{
		{"GET", "/func", 200, ""},
		{"HEAD", "/func", 200, ""},
		{"POST", "/func", 405, "GET, HEAD"},
		{"POST", "/func-empty", 200, ""},
		{"DELETE", "/func-empty", 200, ""},
		{"POST", "/proxy/", 200, ""},
		{"PUT", "/proxy/", 200, ""},
		{"GET", "/proxy/", 200, ""},
		{"OPTIONS", "/struct", 200, ""},
		{"POST", "/struct-get", 405, "GET, HEAD"},
	}
	for _, tc := range tests {
		rec := dpGet(a, tc.method, tc.target)
		if rec.Code != tc.code || rec.Header().Get("Allow") != tc.allow {
			t.Errorf("%s %s = %d Allow %q, want %d %q", tc.method, tc.target, rec.Code, rec.Header().Get("Allow"), tc.code, tc.allow)
		}
	}
	if got := dpGet(a, "POST", "/proxy/").Body.String(); got != "mux POST" {
		t.Errorf("body = %q", got)
	}
	// An unrestricted route never answers 405.
	for _, e := range a.router.snapshot() {
		switch e.path {
		case "/func-empty", "/proxy/", "/struct":
			if len(e.methods) != 0 {
				t.Errorf("%s: methods = %v, want none", e.path, e.methods)
			}
		}
	}
}

// MaxBodySize is an option of AddRoute (P5-02): a Go extension of Starlette's Route, which
// has no limit of its own, so that a plain http.Handler can be limited like an operation.
func TestAddRouteMaxBodySize(t *testing.T) {
	t.Parallel()
	a := New()
	a.AddRoute("/x", []string{"POST"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			panic(err)
		}
		_, _ = w.Write(b)
	}), MaxBodySize(4))
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		body   string
		status int
	}{{"1234", 200}, {"12345", 413}} {
		req := httptest.NewRequest("POST", "/x", strings.NewReader(tc.body))
		req.ContentLength = -1 // chunked: the limit counts what is read
		rec := httptest.NewRecorder()
		a.ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Errorf("body %q: status = %d, want %d (%s)", tc.body, rec.Code, tc.status, rec.Body)
		}
	}
	// A negative limit is a definition error, as for any other route.
	b := New()
	b.AddRoute("/x", nil, dpText("x"), MaxBodySize(-1))
	if err := b.Build(); err == nil || !strings.Contains(err.Error(), "MaxBodySize must not be negative") {
		t.Fatalf("Build() = %v", err)
	}
}

// ---------------------------------------------------------------------------
// Host routes: the Host header reaches every lookup.

func TestDispatcherHostItem(t *testing.T) {
	t.Parallel()
	hostPat, err := routing.Compile("{sub}.example.org")
	if err != nil {
		t.Fatal(err)
	}
	routePat, _ := routing.Compile("/r/")
	var seen string
	hostH := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = "host:" + NewRequest(r).PathParams()["sub"]
	})
	routeH := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { seen = "route" })
	d, err := newDispatcher([]dispatchItem{
		{kind: itemRoute, pattern: routePat, methods: []string{"GET"}, handler: routeH},
		{kind: itemHost, pattern: hostPat, handler: hostH},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	a := New()
	// The 404 is an HTTPException that the exception layer answers.
	a.AddMiddleware(terminal(withExceptions(a, d).ServeHTTP))
	for _, tc := range []struct {
		host, target, want string
		code               int
	}{
		{"api.example.org", "/anything", "host:api", 200},
		{"Sub.Example.ORG:8000", "/r/", "route", 200}, // the earlier route wins
		{"Sub.Example.ORG:8000", "/r", "host:sub", 200},
		{"example.com", "/r/", "route", 200},
		{"example.com", "/r", "", 307}, // the host does not match: redirect_slashes
		{"example.com", "/nothing", "", 404},
	} {
		seen = ""
		req := httptest.NewRequest("GET", tc.target, nil)
		req.Host = tc.host
		rec := httptest.NewRecorder()
		a.ServeHTTP(rec, req)
		if seen != tc.want || rec.Code != tc.code {
			t.Errorf("Host %q GET %s: handler %q status %d, want %q %d", tc.host, tc.target, seen, rec.Code, tc.want, tc.code)
		}
	}
	if _, err := newDispatcher([]dispatchItem{{kind: itemHost, pattern: routePat, handler: hostH}}, true); err == nil {
		t.Error("a host item with a path pattern was accepted")
	}
}

func TestRequestHost(t *testing.T) {
	t.Parallel()
	if got := requestHost(&http.Request{Host: "a.b:80"}); got != "a.b:80" {
		t.Fatalf("requestHost = %q", got)
	}
	if got := requestHost(&http.Request{}); got != "" {
		t.Fatalf("requestHost = %q", got)
	}
}

// ---------------------------------------------------------------------------
// pathParamMap is safe for concurrent first use.

func TestPathParamsConcurrentFirstUse(t *testing.T) {
	t.Parallel()
	a := New()
	var reqs []*http.Request
	var mu sync.Mutex
	a.AddRoute("/u/{a}/{b}", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		reqs = append(reqs, r)
		mu.Unlock()
	}))
	for range 50 {
		dpGet(a, "GET", "/u/x/y")
	}
	for _, r := range reqs {
		var wg sync.WaitGroup
		for range 4 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				// Every goroutine has its own Request (a Request is not
				// shared) over the same connection info.
				m := NewRequest(r).PathParams()
				if len(m) != 2 || m["a"] != "x" || m["b"] != "y" {
					t.Errorf("PathParams = %v", m)
				}
			}()
		}
		wg.Wait()
	}
}

func TestWebSocketPathParamsConcurrentFirstUse(t *testing.T) {
	wsLeakCheck(t)
	a := New()
	WebSocketRoute(a, "/ws/{room}/{user}", func(ctx context.Context, ws *WebSocket, in struct{}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		var wg sync.WaitGroup
		results := make([]map[string]string, 4)
		for i := range results {
			wg.Add(1)
			go func() {
				defer wg.Done()
				results[i] = ws.PathParams()
			}()
		}
		wg.Wait()
		ok := "ok"
		for _, m := range results {
			if len(m) != 2 || m["room"] != "lobby" || m["user"] != "ann" {
				ok = "bad"
			}
		}
		return ws.SendText(ctx, ok)
	}, Name("ws"))
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
	srv := &wsTestServer{Server: httptest.NewServer(a)}
	t.Cleanup(srv.Close)
	c, _ := wsConnect(t, srv, wsDialOpts{path: "/ws/lobby/ann"})
	if got := wsMustReadText(t, c); got != "ok" {
		t.Fatalf("server saw %q", got)
	}
}
