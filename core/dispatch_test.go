package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/routing"
)

func mustMountPattern(t testing.TB, path string) *routing.Pattern {
	t.Helper()
	p, err := routing.CompileMount(path)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// Expectations come from starlette/routing.py (Router.app, Route.matches,
// Route.handle, redirect_slashes), starlette/tests/test_routing.py,
// fastapi/tests/test_router_redirect_slashes.py and test_empty_router.py. In a
// FastAPI app the router raises HTTPException, so 404 and 405 are JSON bodies
// ({"detail": ...}) instead of Starlette's plain text.

// dpText is a handler that answers with a fixed text.
func dpText(s string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, s)
	})
}

// dpParamsHandler answers with the path parameters of the request as JSON.
var dpParamsHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(NewRequest(r).PathParams())
})

func dpGet(a *App, method, target string, hdr ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		if hdr[i] == "Host" {
			req.Host = hdr[i+1] // net/http moves the Host header into Request.Host
			continue
		}
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, req)
	return rec
}

func dpOK(_ context.Context, _ struct{}) (map[string]string, error) {
	return map[string]string{"ok": "1"}, nil
}

// dpApp is the app of most tests below.
func dpApp(t testing.TB, opts ...AppOption) *App {
	t.Helper()
	a := New(opts...)
	a.AddRoute("/", nil, dpText("Hello, world"))
	a.AddRoute("/users", nil, dpText("All users"))
	a.AddRoute("/users/{username}", nil, dpParamsHandler)
	a.AddRoute("/users/me", nil, dpText("User fixed me"))
	a.AddRoute("/func", []string{"GET"}, dpText("Hello, world!"))
	a.AddRoute("/func", []string{"POST"}, dpText("Hello, POST!"))
	a.AddRoute("/search", []string{"QUERY"}, dpText("Hello, QUERY!"))
	a.AddRoute("/multi", []string{"post", "GET", "delete", "Get"}, dpText("multi"))
	a.AddRoute("/int/{param:int}", nil, dpParamsHandler)
	a.AddRoute("/path/{param:path}", nil, dpParamsHandler)
	a.AddRoute("/trailing/", nil, dpText("trailing"))
	a.AddRoute("/plain", nil, dpText("plain"))
	a.AddRoute("/日本/", nil, dpText("jp"))
	Get(a, "/api", dpOK, Name("api_get"))
	Post(a, "/api", dpOK, Name("api_post"))
	APIRoute(a, "/api/multi", []string{"put", "POST", "Put"}, dpOK, Name("api_multi"))
	Head(a, "/api/head", dpOK, Name("api_head"))
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestDispatchTable(t *testing.T) {
	t.Parallel()
	a := dpApp(t)
	tests := []struct {
		name, method, target string
		status               int
		body                 string
		allow                string
	}{
		// Route.matches / Router.app: FULL.
		{"root", "GET", "/", 200, "Hello, world", ""},
		{"static before param", "GET", "/users/me", 200, `{"username":"me"}` + "\n", ""},
		{"param", "GET", "/users/tom", 200, `{"username":"tom"}` + "\n", ""},
		{"users", "GET", "/users", 200, "All users", ""},
		{"int convertor", "GET", "/int/42", 200, `{"param":"42"}` + "\n", ""},
		{"path convertor", "GET", "/path/a/b/c", 200, `{"param":"a/b/c"}` + "\n", ""},
		{"api get", "GET", "/api", 200, `{"ok":"1"}`, ""},
		{"api post", "POST", "/api", 200, `{"ok":"1"}`, ""},
		{"query method", "QUERY", "/search", 200, "Hello, QUERY!", ""},

		// 404: FastAPI's default handler gives JSON.
		{"not found", "GET", "/foo", 404, `{"detail":"Not Found"}`, ""},
		{"int mismatch", "GET", "/int/abc", 404, `{"detail":"Not Found"}`, ""},
		{"not found post", "POST", "/foo", 404, `{"detail":"Not Found"}`, ""},
		{"encoded slash in str param", "GET", "/users/a%2Fb", 404, `{"detail":"Not Found"}`, ""},

		// 405: PARTIAL. Allow is sorted, upper-case, without duplicates.
		{"post on get route", "POST", "/", 405, `{"detail":"Method Not Allowed"}`, "GET, HEAD"},
		{"query route get", "GET", "/search", 405, `{"detail":"Method Not Allowed"}`, "QUERY"},
		{"allow sorted", "PUT", "/multi", 405, `{"detail":"Method Not Allowed"}`, "DELETE, GET, HEAD, POST"},
		{"first partial wins", "DELETE", "/func", 405, `{"detail":"Method Not Allowed"}`, "GET, HEAD"},
		{"full beats earlier partial", "POST", "/func", 200, "Hello, POST!", ""},
		{"options is not special", "OPTIONS", "/", 405, `{"detail":"Method Not Allowed"}`, "GET, HEAD"},
		{"lower-case method", "get", "/", 405, `{"detail":"Method Not Allowed"}`, "GET, HEAD"},
		{"api routes do not get HEAD", "HEAD", "/api", 405, "", "GET"},
		{"api delete", "DELETE", "/api", 405, `{"detail":"Method Not Allowed"}`, "GET"},
		{"api multi methods", "GET", "/api/multi", 405, `{"detail":"Method Not Allowed"}`, "POST, PUT"},
		{"api head only", "GET", "/api/head", 405, `{"detail":"Method Not Allowed"}`, "HEAD"},
		{"api head ok", "HEAD", "/api/head", 200, "", ""},

		// Low-level routes answer HEAD for GET (Starlette Route).
		{"head on add route", "HEAD", "/", 200, "", ""},
		{"head on param route", "HEAD", "/users/tom", 200, "", ""},
		{"head not added for other methods", "HEAD", "/search", 405, `{"detail":"Method Not Allowed"}`, "QUERY"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rec := dpGet(a, tc.method, tc.target)
			if rec.Code != tc.status {
				t.Fatalf("%s %s: status = %d, want %d (body %q)", tc.method, tc.target, rec.Code, tc.status, rec.Body)
			}
			// httptest.ResponseRecorder does not drop the body of a HEAD response as
			// net/http does, so only the other methods are compared.
			if got := rec.Body.String(); got != tc.body && tc.method != "HEAD" {
				t.Fatalf("%s %s: body = %q, want %q", tc.method, tc.target, got, tc.body)
			}
			if got := rec.Header().Get("Allow"); got != tc.allow {
				t.Fatalf("%s %s: Allow = %q, want %q", tc.method, tc.target, got, tc.allow)
			}
			if tc.status >= 400 && tc.body != "" {
				if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
					t.Fatalf("Content-Type = %q", ct)
				}
			}
		})
	}
}

func TestDispatchHeadOnAPIRouteIs405(t *testing.T) {
	t.Parallel()
	// D-011: FastAPI does not add HEAD to GET operations.
	a := New()
	Get(a, "/items", dpOK, Name("items"))
	rec := dpGet(a, "HEAD", "/items")
	if rec.Code != 405 || rec.Header().Get("Allow") != "GET" {
		t.Fatalf("HEAD /items = %d Allow %q", rec.Code, rec.Header().Get("Allow"))
	}
}

func TestDispatchRegistrationOrder(t *testing.T) {
	t.Parallel()
	// D-013: the route registered first wins, whatever its kind.
	a := New()
	a.AddRoute("/a/{x}", nil, dpText("raw"))
	Get(a, "/a/b", dpOK, Name("api"))
	if got := dpGet(a, "GET", "/a/b").Body.String(); got != "raw" {
		t.Fatalf("body = %q, want the route registered first", got)
	}
	b := New()
	Get(b, "/a/b", dpOK, Name("api"))
	b.AddRoute("/a/{x}", nil, dpText("raw"))
	if got := dpGet(b, "GET", "/a/b").Body.String(); got != `{"ok":"1"}` {
		t.Fatalf("body = %q, want the route registered first", got)
	}
}

func TestDispatchPartialThenFull(t *testing.T) {
	t.Parallel()
	// A partial match never beats a later full match.
	a := New()
	a.AddRoute("/x", []string{"POST"}, dpText("post"))
	a.AddRoute("/x", []string{"GET"}, dpText("get"))
	a.AddRoute("/{any}", []string{"PUT"}, dpText("put"))
	for _, tc := range []struct {
		method, body string
		code         int
		allow        string
	}{
		{"GET", "get", 200, ""},
		{"POST", "post", 200, ""},
		{"PUT", "put", 200, ""},
		{"DELETE", `{"detail":"Method Not Allowed"}`, 405, "POST"},
	} {
		rec := dpGet(a, tc.method, "/x")
		if rec.Code != tc.code || rec.Body.String() != tc.body || rec.Header().Get("Allow") != tc.allow {
			t.Errorf("%s /x = %d %q Allow %q", tc.method, rec.Code, rec.Body, rec.Header().Get("Allow"))
		}
	}
}

func TestDispatchPathParamsAndPathValue(t *testing.T) {
	t.Parallel()
	a := New()
	var gotValue, gotMap string
	a.AddRoute("/users/{username}/items/{item_id:int}", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotValue = r.PathValue("username") + "|" + r.PathValue("item_id")
		b, _ := json.Marshal(NewRequest(r).PathParams())
		gotMap = string(b)
	}))
	a.AddRoute("/static", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n := len(NewRequest(r).PathParams()); n != 0 {
			t.Errorf("path params of a route without parameters: %v", NewRequest(r).PathParams())
		}
	}))
	dpGet(a, "GET", "/users/tom/items/7")
	if gotValue != "tom|7" || gotMap != `{"item_id":"7","username":"tom"}` {
		t.Fatalf("PathValue %q, PathParams %q", gotValue, gotMap)
	}
	// The parameters of a request do not leak into the next one.
	dpGet(a, "GET", "/static")
}

func TestDispatchPathEncoding(t *testing.T) {
	t.Parallel()
	a := New()
	a.AddRoute("/files/{p:path}", nil, dpParamsHandler)
	a.AddRoute("/u/{name}", nil, dpParamsHandler)
	tests := []struct{ target, want string }{
		// The route path is the decoded path, as uvicorn gives it to Starlette.
		{"/files/a%2Fb", `{"p":"a/b"}`},
		{"/files/a%20b", `{"p":"a b"}`},
		{"/files/%E6%97%A5%E6%9C%AC/x", `{"p":"日本/x"}`},
		{"/u/%E6%97%A5%E6%9C%AC", `{"name":"日本"}`},
		{"/u/a%3Fb", `{"name":"a?b"}`},
		{"/files/", `{"p":""}`},
	}
	for _, tc := range tests {
		rec := dpGet(a, "GET", tc.target)
		if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != tc.want {
			t.Errorf("GET %s = %d %q, want %s", tc.target, rec.Code, rec.Body, tc.want)
		}
	}
}

func TestDispatchHugePath(t *testing.T) {
	t.Parallel()
	a := New()
	a.AddRoute("/a/{x}-{y}", nil, dpText("x"))
	a.AddRoute("/files/{p:path}", nil, dpParamsHandler)
	big := strings.Repeat("a", 1<<20)
	if rec := dpGet(a, "GET", "/"+big); rec.Code != 404 {
		t.Fatalf("huge path: %d", rec.Code)
	}
	if rec := dpGet(a, "GET", "/a/"+big); rec.Code != 404 {
		t.Fatalf("huge parameter without a dash: %d", rec.Code)
	}
	if rec := dpGet(a, "GET", "/files/"+big); rec.Code != 200 {
		t.Fatalf("huge path parameter: %d", rec.Code)
	}
	if rec := dpGet(a, "GET", "/files/"+big+"/"); rec.Code != 200 {
		t.Fatalf("huge path parameter with slash: %d", rec.Code)
	}
}

func TestDispatchRedirectSlashes(t *testing.T) {
	t.Parallel()
	a := dpApp(t)
	tests := []struct {
		name, method, target string
		hdr                  []string
		status               int
		location             string
	}{
		{"add slash", "GET", "/plain/", nil, 307, "http://example.com/plain"},
		{"remove slash", "GET", "/trailing", nil, 307, "http://example.com/trailing/"},
		{"query is kept", "GET", "/trailing?a=1&b=2", nil, 307, "http://example.com/trailing/?a=1&b=2"},
		{"query is kept when removing", "GET", "/plain/?a=1&b=x%20y", nil, 307, "http://example.com/plain?a=1&b=x%20y"},
		{"post keeps its method (307)", "POST", "/trailing", nil, 307, "http://example.com/trailing/"},
		{"all trailing slashes are removed", "GET", "/plain//", nil, 307, "http://example.com/plain"},
		{"host header", "GET", "/trailing", []string{"Host", "api.test:8080"}, 307, "http://api.test:8080/trailing/"},
		{"non-ascii is quoted", "GET", "/%E6%97%A5%E6%9C%AC", nil, 307, "http://example.com/%E6%97%A5%E6%9C%AC/"},
		{"param route", "GET", "/users/", nil, 307, "http://example.com/users"},
		{"partial match redirects too", "DELETE", "/func/", nil, 307, "http://example.com/func"},
		{"api route", "GET", "/api/", nil, 307, "http://example.com/api"},
		{"no route either way", "GET", "/foo/", nil, 404, ""},
		{"no route either way 2", "GET", "/foo", nil, 404, ""},
		{"double slash is not redirected to nothing", "GET", "//", nil, 404, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rec := dpGet(a, tc.method, tc.target, tc.hdr...)
			if rec.Code != tc.status {
				t.Fatalf("%s %s: status = %d, want %d (Location %q)", tc.method, tc.target, rec.Code, tc.status, rec.Header().Get("Location"))
			}
			if got := rec.Header().Get("Location"); got != tc.location {
				t.Fatalf("%s %s: Location = %q, want %q", tc.method, tc.target, got, tc.location)
			}
			if tc.status == 307 && rec.Body.Len() != 0 {
				t.Fatalf("redirect body = %q", rec.Body)
			}
		})
	}
}

func TestDispatchRedirectSlashesRoundTrip(t *testing.T) {
	t.Parallel()
	// fastapi/tests/test_router_redirect_slashes.py.
	for _, enabled := range []bool{true, false} {
		a := New(RedirectSlashes(enabled))
		Get(a, "/hello/", func(context.Context, struct{}) (string, error) { return "Hello, World!", nil }, Name("hello_page"))
		if rec := dpGet(a, "GET", "/hello/"); rec.Code != 200 {
			t.Fatalf("enabled=%v: GET /hello/ = %d", enabled, rec.Code)
		}
		want := 404
		if enabled {
			want = 307
		}
		if rec := dpGet(a, "GET", "/hello"); rec.Code != want {
			t.Fatalf("enabled=%v: GET /hello = %d, want %d", enabled, rec.Code, want)
		}
	}
}

func TestDispatchEmptyPathRoute(t *testing.T) {
	t.Parallel()
	// fastapi/tests/test_empty_router.py without include_router: a route whose
	// full path is "/p" is found with and without the slash.
	a := New()
	Get(a, "/prefix", func(context.Context, struct{}) ([]string, error) { return []string{"OK"}, nil }, Name("get_empty"))
	if rec := dpGet(a, "GET", "/prefix"); rec.Code != 200 || rec.Body.String() != `["OK"]` {
		t.Fatalf("GET /prefix = %d %q", rec.Code, rec.Body)
	}
	if rec := dpGet(a, "GET", "/prefix/"); rec.Code != 307 {
		t.Fatalf("GET /prefix/ = %d", rec.Code)
	}
}

func TestDispatchRedirectSlashesWithRootPath(t *testing.T) {
	t.Parallel()
	a := New()
	a.AddRoute("/items/", nil, dpText("items"))
	a.AddRoute("/plain", nil, dpText("plain"))
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
	withRoot := func(root, target string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", target, nil)
		req = conninfo.With(req, &conninfo.Info{RootPath: root})
		rec := httptest.NewRecorder()
		a.ServeHTTP(rec, req)
		return rec
	}
	// The scope path includes the root path; routing uses the part after it.
	if rec := withRoot("/api", "/api/items/"); rec.Code != 200 || rec.Body.String() != "items" {
		t.Fatalf("GET /api/items/ = %d %q", rec.Code, rec.Body)
	}
	rec := withRoot("/api", "/api/items")
	if rec.Code != 307 || rec.Header().Get("Location") != "http://example.com/api/items/" {
		t.Fatalf("GET /api/items = %d Location %q", rec.Code, rec.Header().Get("Location"))
	}
	rec = withRoot("/api", "/api/plain/")
	if rec.Code != 307 || rec.Header().Get("Location") != "http://example.com/api/plain" {
		t.Fatalf("GET /api/plain/ = %d Location %q", rec.Code, rec.Header().Get("Location"))
	}
	// The path of the request without the root path prefix is used as it is.
	if rec := withRoot("/api", "/items/"); rec.Code != 200 {
		t.Fatalf("GET /items/ (outside the root path) = %d", rec.Code)
	}
	// "/api" alone has the route path "": it is redirected to "/api/", whose
	// route path is "/".
	b := New()
	b.AddRoute("/", nil, dpText("root"))
	req := conninfo.With(httptest.NewRequest("GET", "/api", nil), &conninfo.Info{RootPath: "/api"})
	rec = httptest.NewRecorder()
	b.ServeHTTP(rec, req)
	if rec.Code != 307 || rec.Header().Get("Location") != "http://example.com/api/" {
		t.Fatalf("GET /api = %d Location %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestDispatchRedirectScheme(t *testing.T) {
	t.Parallel()
	a := New()
	a.AddRoute("/items/", nil, dpText("items"))
	req := httptest.NewRequest("GET", "https://secure.test/items", nil)
	req = conninfo.With(req, &conninfo.Info{Scheme: "https"})
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, req)
	if rec.Code != 307 || rec.Header().Get("Location") != "https://secure.test/items/" {
		t.Fatalf("Location = %q (%d)", rec.Header().Get("Location"), rec.Code)
	}
}

// ---------------------------------------------------------------------------
// WebSocket scope.

func dpUpgrade(method, target string) *http.Request {
	req := httptest.NewRequest(method, target, nil)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Sec-WebSocket-Version", "13")
	req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	return req
}

func TestIsWebSocketUpgrade(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		hdr  http.Header
		want bool
	}{
		{"none", http.Header{}, false},
		{"upgrade", http.Header{"Connection": {"Upgrade"}, "Upgrade": {"websocket"}}, true},
		{"mixed case", http.Header{"Connection": {"uPgRaDe"}, "Upgrade": {"WebSocket"}}, true},
		{"token list", http.Header{"Connection": {"keep-alive, Upgrade"}, "Upgrade": {"websocket"}}, true},
		{"two header lines", http.Header{"Connection": {"keep-alive", "Upgrade"}, "Upgrade": {"h2c", "websocket"}}, true},
		{"no connection upgrade", http.Header{"Connection": {"keep-alive"}, "Upgrade": {"websocket"}}, false},
		{"no upgrade header", http.Header{"Connection": {"Upgrade"}}, false},
		{"other protocol", http.Header{"Connection": {"Upgrade"}, "Upgrade": {"h2c"}}, false},
		{"prefix is not a token", http.Header{"Connection": {"Upgrade"}, "Upgrade": {"websockets"}}, false},
	}
	for _, tc := range tests {
		r := &http.Request{Header: tc.hdr}
		if got := isWebSocketUpgrade(r); got != tc.want {
			t.Errorf("%s: isWebSocketUpgrade = %v", tc.name, got)
		}
	}
}

func TestDispatchWebSocketRoute(t *testing.T) {
	t.Parallel()
	a := New()
	var mu sync.Mutex
	var called []string
	WebSocketRoute(a, "/ws/{room}", func(ctx context.Context, ws *WebSocket, in struct{}) error {
		mu.Lock()
		defer mu.Unlock()
		called = append(called, "ws:"+ws.PathParams()["room"])
		return nil
	}, Name("ws_endpoint"))
	a.AddRoute("/http", nil, dpText("http"))
	Get(a, "/api", dpOK, Name("api"))
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}

	// A plain HTTP request to a WebSocket route is not found.
	rec := dpGet(a, "GET", "/ws/lobby")
	if rec.Code != 404 || rec.Body.String() != `{"detail":"Not Found"}` {
		t.Fatalf("GET /ws/lobby = %d %q", rec.Code, rec.Body)
	}
	// A handshake to an HTTP route or to nothing is closed before accept: 403.
	for _, target := range []string{"/http", "/api", "/nothing"} {
		rec := httptest.NewRecorder()
		a.ServeHTTP(rec, dpUpgrade("GET", target))
		if rec.Code != 403 || rec.Body.Len() != 0 {
			t.Errorf("handshake %s = %d %q, want 403 without a body", target, rec.Code, rec.Body)
		}
	}
	// No redirect_slashes for WebSockets.
	rec = httptest.NewRecorder()
	a.ServeHTTP(rec, dpUpgrade("GET", "/ws/lobby/"))
	if rec.Code != 403 {
		t.Errorf("handshake /ws/lobby/ = %d, want 403", rec.Code)
	}
	// The WebSocket route is reached; the method does not matter for it.
	rec = httptest.NewRecorder()
	a.ServeHTTP(rec, dpUpgrade("GET", "/ws/lobby"))
	mu.Lock()
	defer mu.Unlock()
	if len(called) != 1 || called[0] != "ws:lobby" {
		t.Fatalf("WebSocket handler calls = %v (response %d)", called, rec.Code)
	}
}

func TestDispatchWebSocketAndHTTPOnTheSamePath(t *testing.T) {
	t.Parallel()
	a := New()
	called := false
	WebSocketRoute(a, "/same", func(ctx context.Context, ws *WebSocket, in struct{}) error {
		called = true
		return nil
	}, Name("ws"))
	a.AddRoute("/same", []string{"POST"}, dpText("post"))
	if rec := dpGet(a, "POST", "/same"); rec.Body.String() != "post" {
		t.Fatalf("POST /same = %d %q", rec.Code, rec.Body)
	}
	// For a GET the WebSocket route does not match, the POST route is a partial
	// match: 405 with Allow, not 404.
	if rec := dpGet(a, "GET", "/same"); rec.Code != 405 || rec.Header().Get("Allow") != "POST" {
		t.Fatalf("GET /same = %d Allow %q", rec.Code, rec.Header().Get("Allow"))
	}
	a.ServeHTTP(httptest.NewRecorder(), dpUpgrade("GET", "/same"))
	if !called {
		t.Fatal("the WebSocket route was not reached")
	}
}

// ---------------------------------------------------------------------------
// Match result in the connection info.

func TestDispatchMatchInContext(t *testing.T) {
	t.Parallel()
	a := New()
	var seen *conninfo.Info
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { seen = conninfo.Of(r) })
	a.AddRoute("/u/{a}/{b:int}", nil, h, Name("named"))
	dpGet(a, "GET", "/u/x/5")
	if seen == nil {
		t.Fatal("no conn info")
	}
	if it, _ := seen.Route.(*dispatchItem); it == nil || it.rr == nil || it.rr.name != "named" {
		t.Fatalf("route not recorded: %+v", seen)
	}
	if got := seen.PathParamMap(); len(got) != 2 || got["a"] != "x" || got["b"] != "5" {
		t.Fatalf("path params = %v", got)
	}
	if v, ok := seen.PathParam("b"); !ok || v != "5" {
		t.Fatalf("pathParam(b) = %q, %v", v, ok)
	}
	if _, ok := seen.PathParam("zzz"); ok {
		t.Fatal("pathParam(zzz) found")
	}
}

// ---------------------------------------------------------------------------
// Mount plumbing (the entry points P2-12 uses).

func TestDispatcherMountItem(t *testing.T) {
	t.Parallel()
	type call struct{ remaining, routePath string }
	var calls []call
	var seenParams map[string]string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenParams = NewRequest(r).PathParams()
		_, _ = io.WriteString(w, "mounted")
	})
	pat := mustMountPattern(t, "/static/{v}")
	d, err := newDispatcher([]dispatchItem{
		{kind: itemMount, pattern: pat, handler: h, enter: func(r *http.Request, ci *conninfo.Info, routePath, remaining string) *http.Request {
			calls = append(calls, call{remaining, routePath})
			if ci.Path == "" {
				t.Error("ci.Path is not set when enter is called")
			}
			// The contract: give the mount a request with a cloned URL.
			nr := r.Clone(r.Context())
			nr.URL.Path = "/" + remaining
			return nr
		}},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	a := New()
	var pathAfter, seenInHandler string
	a.AddMiddleware(terminal(func(w http.ResponseWriter, r *http.Request) {
		d.ServeHTTP(w, r)
		pathAfter = r.URL.Path
	}))
	h2 := h
	h = func(w http.ResponseWriter, r *http.Request) {
		seenInHandler = r.URL.Path + "|" + conninfo.Of(r).Path
		h2.ServeHTTP(w, r)
	}
	d.items[0].handler = h
	rec := dpGet(a, "GET", "/static/x/y/z")
	if seenInHandler != "/y/z|/static/x/y/z" || pathAfter != "/static/x/y/z" {
		t.Fatalf("handler saw %q, outer path after = %q", seenInHandler, pathAfter)
	}
	if rec.Body.String() != "mounted" || len(calls) != 1 || calls[0].remaining != "y/z" || calls[0].routePath != "/static/x/y/z" {
		t.Fatalf("mount call: %q %+v", rec.Body, calls)
	}
	if len(seenParams) != 1 || seenParams["v"] != "x" {
		t.Fatalf("mount path params = %v (the mount's own path parameter is not one)", seenParams)
	}
	// A mount does not match without the slash; redirect_slashes then finds it.
	rec = dpGet(a, "GET", "/static/x")
	if rec.Code != 307 || rec.Header().Get("Location") != "http://example.com/static/x/" {
		t.Fatalf("GET /static/x = %d Location %q", rec.Code, rec.Header().Get("Location"))
	}
	// A mount answers every method and both scopes.
	if rec := dpGet(a, "DELETE", "/static/x/"); rec.Body.String() != "mounted" {
		t.Fatalf("DELETE /static/x/ = %d", rec.Code)
	}
	a.ServeHTTP(httptest.NewRecorder(), dpUpgrade("GET", "/static/x/ws"))
	if len(calls) != 3 {
		t.Fatalf("mount calls = %d, want 3 (also for the handshake)", len(calls))
	}
}

// ---------------------------------------------------------------------------
// AddRoute.

func TestAddRouteOptionsAndName(t *testing.T) {
	t.Parallel()
	a := New()
	a.AddRoute("/a", nil, http.HandlerFunc(dpNamedHandler))
	a.AddRoute("/b", nil, dpTypeHandler{})
	a.AddRoute("/c", nil, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	a.AddRoute("/d", nil, dpText("d"), Name("explicit"), IncludeInSchema(false))
	routes := a.router.snapshot()
	names := make([]string, len(routes))
	for i, e := range routes {
		names[i] = e.name
		if e.kind != routeRaw || e.raw == nil {
			t.Fatalf("route %d: kind %v raw %v", i, e.kind, e.raw)
		}
	}
	// Starlette: get_name(endpoint) is the function or class name, unchanged.
	if got, want := strings.Join(names, ","), "dpNamedHandler,dpTypeHandler,,explicit"; got != want {
		t.Fatalf("names = %q, want %q", got, want)
	}
	if in := routes[3].common.includeInSchema; in == nil || *in {
		t.Fatalf("include_in_schema = %v", in)
	}
	if got := routes[0].methods; strings.Join(got, ",") != "GET,HEAD" {
		t.Fatalf("default methods = %v", got)
	}
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
}

func dpNamedHandler(w http.ResponseWriter, r *http.Request) {}

type dpTypeHandler struct{}

func (dpTypeHandler) ServeHTTP(http.ResponseWriter, *http.Request) {}

func TestAddRouteDefinitionErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		add  func(a *App)
		want string
	}{
		{"path without slash", func(a *App) { a.AddRoute("users", nil, dpText("x")) }, `must start with "/"`},
		{"empty path", func(a *App) { a.AddRoute("", nil, dpText("x")) }, `must start with "/"`},
		{"bad method", func(a *App) { a.AddRoute("/x", []string{"GE T"}, dpText("x")) }, `invalid HTTP method`},
		{"bad convertor", func(a *App) { a.AddRoute("/x/{a:nope}", nil, dpText("x")) }, `nope`},
		{"duplicated param", func(a *App) { a.AddRoute("/x/{a}/{a}", nil, dpText("x")) }, `Duplicated param name`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := New()
			tc.add(a)
			err := a.Build()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Build() = %v, want an error containing %q", err, tc.want)
			}
		})
	}
}

func TestAddRoutePanics(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		fn   func()
	}{
		{"nil handler", func() { New().AddRoute("/x", nil, nil) }},
		{"unsupported option", func() { New().AddRoute("/x", nil, dpText("x"), Tags("a")) }},
		{"unsupported option status", func() { New().AddRoute("/x", nil, dpText("x"), Status(201)) }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			defer func() {
				if recover() == nil {
					t.Fatal("no panic")
				}
			}()
			tc.fn()
		})
	}
}

func TestAddRouteOnRouterPrefix(t *testing.T) {
	t.Parallel()
	// Starlette's Router.add_route does not use the prefix of the FastAPI router:
	// the path is the one given (decision: P2-11 review).
	r := NewRouter(Prefix("/v1"))
	r.AddRoute("/ping", nil, dpText("pong"))
	routes := r.snapshot()
	if len(routes) != 1 || routes[0].path != "/ping" {
		t.Fatalf("routes = %+v", routes)
	}
}

func TestAddRouteAfterBuild(t *testing.T) {
	t.Parallel()
	a := New()
	a.AddRoute("/first", nil, dpText("first"))
	if rec := dpGet(a, "GET", "/first"); rec.Body.String() != "first" {
		t.Fatalf("first: %q", rec.Body)
	}
	if rec := dpGet(a, "GET", "/second"); rec.Code != 404 {
		t.Fatalf("second before: %d", rec.Code)
	}
	a.AddRoute("/second", nil, dpText("second"))
	if rec := dpGet(a, "GET", "/second"); rec.Body.String() != "second" {
		t.Fatalf("second after: %d %q", rec.Code, rec.Body)
	}
	if rec := dpGet(a, "GET", "/first"); rec.Body.String() != "first" {
		t.Fatalf("first after: %q", rec.Body)
	}
}

func TestWebhooksAreNotRouted(t *testing.T) {
	t.Parallel()
	a := New()
	Post(a.Webhooks(), "new-subscription", dpOK, Name("hook"))
	Post(a.Webhooks(), "/hook", dpOK, Name("hook2"))
	if rec := dpGet(a, "POST", "/hook"); rec.Code != 404 {
		t.Fatalf("POST /hook = %d, want 404 (webhooks are documentation only)", rec.Code)
	}
}

func TestRawRouteIsNotAnOperation(t *testing.T) {
	t.Parallel()
	// A raw route has no operationId: it must not take part in the duplicate
	// operationId check, and resolving it must not need a handler signature.
	a := New()
	a.AddRoute("/x", nil, dpText("x"), Name("same"))
	a.AddRoute("/x", nil, dpText("x"), Name("same"))
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
	routes, errs := a.resolveRoutes()
	if len(errs) != 0 || len(routes) != 2 {
		t.Fatalf("resolveRoutes = %d routes, errors %v", len(routes), errs)
	}
	if msgs := duplicateOperationIDs(routes); len(msgs) != 0 {
		t.Fatalf("duplicate operation ids: %v", msgs)
	}
}

// ---------------------------------------------------------------------------
// The default 404 for a mounted-less app, through the middleware stack.

func TestDispatchBehindMiddleware(t *testing.T) {
	t.Parallel()
	a := New()
	a.AddRoute("/x", nil, dpText("x"))
	var seenRoute string
	a.AddMiddleware(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r)
			seenRoute = fmt.Sprint(conninfo.Of(r) != nil)
		})
	})
	if rec := dpGet(a, "GET", "/x"); rec.Body.String() != "x" {
		t.Fatalf("body = %q", rec.Body)
	}
	if seenRoute != "true" {
		t.Fatalf("the connection info is not shared with middleware")
	}
}

// ---------------------------------------------------------------------------
// Concurrency.

func TestDispatchConcurrent(t *testing.T) {
	t.Parallel()
	a := dpApp(t)
	targets := []struct {
		method, target string
		status         int
		body           string
	}{
		{"GET", "/users/tom", 200, `{"username":"tom"}` + "\n"},
		{"GET", "/users/ann", 200, `{"username":"ann"}` + "\n"},
		{"GET", "/int/12", 200, `{"param":"12"}` + "\n"},
		{"GET", "/path/x/y", 200, `{"param":"x/y"}` + "\n"},
		{"GET", "/", 200, "Hello, world"},
		{"POST", "/", 405, `{"detail":"Method Not Allowed"}`},
		{"GET", "/nope", 404, `{"detail":"Not Found"}`},
		{"GET", "/trailing", 307, ""},
		{"GET", "/api", 200, `{"ok":"1"}`},
	}
	var wg sync.WaitGroup
	for g := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 300 {
				tc := targets[(g+i)%len(targets)]
				rec := dpGet(a, tc.method, tc.target)
				if rec.Code != tc.status || rec.Body.String() != tc.body {
					t.Errorf("%s %s = %d %q", tc.method, tc.target, rec.Code, rec.Body)
					return
				}
			}
		}()
	}
	wg.Wait()
}

func FuzzDispatchPath(f *testing.F) {
	a := New()
	a.AddRoute("/", nil, dpText("root"))
	a.AddRoute("/users/{name}", nil, dpParamsHandler)
	a.AddRoute("/files/{p:path}", nil, dpParamsHandler)
	a.AddRoute("/a/{x}-{y}.{z}", nil, dpParamsHandler)
	a.AddRoute("/t/", nil, dpText("t"))
	Get(a, "/api/{id:int}", dpOK, Name("api"))
	if err := a.Build(); err != nil {
		f.Fatal(err)
	}
	for _, s := range []string{"/", "", "//", "/users/x", "/files/a/b", "/a/1-2.3", "/t", "/t/", "/api/1", "/api/x", "/%2F", "/\x00", "/日本/"} {
		f.Add(s, false)
		f.Add(s, true)
	}
	f.Fuzz(func(t *testing.T, path string, ws bool) {
		req := &http.Request{Method: "GET", URL: &url.URL{Path: path}, Host: "example.com", Header: http.Header{}}
		if ws {
			req.Header.Set("Connection", "Upgrade")
			req.Header.Set("Upgrade", "websocket")
		}
		rec := httptest.NewRecorder()
		a.ServeHTTP(rec, req)
		if ws {
			// There is no WebSocket route: the handshake is closed, never
			// redirected and never answered 405.
			if rec.Code != 403 {
				t.Fatalf("handshake %q = %d, want 403", path, rec.Code)
			}
			return
		}
		switch rec.Code {
		case 200, 404, 405:
		case 307:
			// The location is the same path with a slash added, or with the
			// trailing slashes removed.
			want := path + "/"
			if strings.HasSuffix(path, "/") {
				want = strings.TrimRight(path, "/")
			}
			loc := rec.Header().Get("Location")
			if !strings.HasPrefix(loc, "http://example.com") {
				t.Fatalf("GET %q: Location = %q", path, loc)
			}
			// A literal "%" in the decoded path stays as it is in the Location
			// (Starlette's quote keeps "%"), so it cannot be compared decoded.
			if !strings.Contains(path, "%") {
				got, err := url.PathUnescape(strings.TrimPrefix(loc, "http://example.com"))
				if err != nil || got != want {
					t.Fatalf("GET %q: Location %q decodes to %q (%v), want %q", path, loc, got, err, want)
				}
			}
		default:
			t.Fatalf("GET %q = %d", path, rec.Code)
		}
	})
}
