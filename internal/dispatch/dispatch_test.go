package dispatch

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/routing"
)

func mustCompile(t testing.TB, path string) *routing.Pattern {
	t.Helper()
	p, err := routing.Compile(path)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func mustMount(t testing.TB, path string) *routing.Pattern {
	t.Helper()
	p, err := routing.CompileMount(path)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func text(s string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, s) })
}

func serve(d *Dispatcher, method, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	d.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

// recovered runs f and returns what it panicked with.
func recovered(f func()) (v any) {
	defer func() { v = recover() }()
	f()
	return nil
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
		if got := IsWebSocketUpgrade(&http.Request{Header: tc.hdr}); got != tc.want {
			t.Errorf("%s: IsWebSocketUpgrade = %v", tc.name, got)
		}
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

func TestScopePath(t *testing.T) {
	t.Parallel()
	r := httptest.NewRequest("GET", "/a/b", nil)
	if got := ScopePath(r, &conninfo.Info{}); got != "/a/b" {
		t.Errorf("ScopePath = %q", got)
	}
	if got := ScopePath(r, &conninfo.Info{Path: "/root/a/b"}); got != "/root/a/b" {
		t.Errorf("ScopePath with ci.Path = %q", got)
	}
	if got := ScopePath(&http.Request{}, &conninfo.Info{}); got != "" {
		t.Errorf("ScopePath without URL = %q", got)
	}
}

func TestNewDefinitionErrors(t *testing.T) {
	t.Parallel()
	route := mustCompile(t, "/r/")
	host := mustCompile(t, "{sub}.example.org")
	h := text("x")
	for name, items := range map[string][]Item{
		"no pattern":              {{Kind: KindRoute, Handler: h}},
		"no handler":              {{Kind: KindRoute, Pattern: route}},
		"unknown kind":            {{Kind: 99, Pattern: route, Handler: h}},
		"host with a path":        {{Kind: KindHost, Pattern: route, Handler: h}},
		"frontend without a hand": {{Kind: KindFrontend, FrontendPath: "/", FrontendRest: func(string) (string, bool) { return "", true }}},
		"frontend without a rest": {{Kind: KindFrontend, FrontendPath: "/", Handler: h}},
	} {
		if _, err := New(items, true); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, err := New([]Item{{Kind: KindHost, Pattern: host, Handler: h}}, true); err != nil {
		t.Errorf("a host item: %v", err)
	}
}

func TestFullPartialNotFoundFastErrors(t *testing.T) {
	t.Parallel()
	d, err := New([]Item{
		{Kind: KindRoute, Pattern: mustCompile(t, "/items/{id:int}"), Methods: []string{"GET", "HEAD"}, Handler: text("item")},
		{Kind: KindRoute, Pattern: mustCompile(t, "/any"), Handler: text("any")},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	d.SetFastErrors(true)
	if rec := serve(d, "GET", "/items/5"); rec.Code != 200 || rec.Body.String() != "item" {
		t.Errorf("GET /items/5 = %d %q", rec.Code, rec.Body)
	}
	if rec := serve(d, "DELETE", "/any"); rec.Code != 200 || rec.Body.String() != "any" {
		t.Errorf("DELETE /any = %d %q", rec.Code, rec.Body)
	}
	rec := serve(d, "POST", "/items/5")
	if rec.Code != 405 || rec.Header().Get("Allow") != "GET, HEAD" || rec.Body.String() != `{"detail":"Method Not Allowed"}` {
		t.Errorf("POST /items/5 = %d Allow %q %q", rec.Code, rec.Header().Get("Allow"), rec.Body)
	}
	rec = serve(d, "GET", "/nothing")
	if rec.Code != 404 || rec.Body.String() != `{"detail":"Not Found"}` || rec.Header().Get("Content-Type") != "application/json" {
		t.Errorf("GET /nothing = %d %q %q", rec.Code, rec.Body, rec.Header().Get("Content-Type"))
	}
}

func TestNotFoundAndMethodNotAllowedRaise(t *testing.T) {
	t.Parallel()
	d, err := New([]Item{{Kind: KindRoute, Pattern: mustCompile(t, "/a"), Methods: []string{"GET"}, Handler: text("a")}}, false)
	if err != nil {
		t.Fatal(err)
	}
	var e *exceptions.HTTPException
	v := recovered(func() { serve(d, "GET", "/zzz") })
	if err, _ := v.(error); !errors.As(err, &e) || e.StatusCode != 404 {
		t.Fatalf("404 panic = %#v", v)
	}
	v = recovered(func() { serve(d, "POST", "/a") })
	if err, _ := v.(error); !errors.As(err, &e) || e.StatusCode != 405 || e.Headers["Allow"] != "GET" {
		t.Fatalf("405 panic = %#v", v)
	}
	// redirect_slashes is off: /a/ is a 404, not a 307.
	v = recovered(func() { serve(d, "GET", "/a/") })
	if err, _ := v.(error); !errors.As(err, &e) || e.StatusCode != 404 {
		t.Fatalf("/a/ panic = %#v", v)
	}
}

func TestRedirectSlashes(t *testing.T) {
	t.Parallel()
	d, err := New([]Item{
		{Kind: KindRoute, Pattern: mustCompile(t, "/with/"), Methods: []string{"GET"}, Handler: text("with")},
		{Kind: KindRoute, Pattern: mustCompile(t, "/without"), Methods: []string{"GET"}, Handler: text("without")},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	d.SetFastErrors(true)
	for target, want := range map[string]string{
		"/with?x=1":  "http://example.com/with/?x=1",
		"/without//": "http://example.com/without?",
	} {
		rec := serve(d, "GET", target)
		got := rec.Header().Get("Location")
		if rec.Code != 307 || (got != want && got+"?" != want) {
			t.Errorf("GET %s = %d Location %q, want %q", target, rec.Code, got, want)
		}
	}
	if rec := serve(d, "GET", "/"); rec.Code != 404 {
		t.Errorf("GET / = %d", rec.Code)
	}
}

type recObserver struct{ routes []string }

func (o *recObserver) RouteSelected(route string, mount bool) {
	if mount {
		route = "mount:" + route
	}
	o.routes = append(o.routes, route)
}

func TestMatchRecordedInConnInfo(t *testing.T) {
	t.Parallel()
	payload := &struct{ name string }{"named"}
	var seen *conninfo.Info
	var pathValue string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen, pathValue = conninfo.Of(r), r.PathValue("b")
	})
	d, err := New([]Item{{
		Kind: KindRoute, Pattern: mustCompile(t, "/u/{a}/{b:int}"), Methods: []string{"GET"},
		Handler: h, PathValues: true, Route: payload, Ext: 7,
	}}, true)
	if err != nil {
		t.Fatal(err)
	}
	obs := &recObserver{}
	ci := &conninfo.Info{Observer: obs}
	req := conninfo.With(httptest.NewRequest("GET", "/u/x/5", nil), ci)
	d.ServeHTTP(httptest.NewRecorder(), req)
	if seen == nil {
		t.Fatal("handler not called")
	}
	it, _ := seen.Route.(*Item)
	if it == nil || it.Route != payload || it.Ext != 7 || it.Kind != KindRoute {
		t.Fatalf("route not recorded: %#v", seen.Route)
	}
	if got := seen.PathParamMap(); len(got) != 2 || got["a"] != "x" || got["b"] != "5" {
		t.Errorf("path params = %v", got)
	}
	if pathValue != "5" {
		t.Errorf("PathValue(b) = %q", pathValue)
	}
	if len(obs.routes) != 1 || obs.routes[0] != "/u/{a}/{b}" {
		t.Errorf("observed routes = %v", obs.routes)
	}
}

func TestMountEnter(t *testing.T) {
	t.Parallel()
	type call struct{ remaining, routePath string }
	var calls []call
	var inner string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inner = r.URL.Path + "|" + conninfo.Of(r).Path
		_, _ = io.WriteString(w, "mounted")
	})
	d, err := New([]Item{{
		Kind: KindMount, Pattern: mustMount(t, "/static/{v}"), Handler: h,
		Enter: func(r *http.Request, ci *conninfo.Info, routePath, remaining string) *http.Request {
			calls = append(calls, call{remaining, routePath})
			nr := r.Clone(r.Context())
			nr.URL.Path = "/" + remaining
			return nr
		},
	}}, true)
	if err != nil {
		t.Fatal(err)
	}
	d.SetFastErrors(true)
	obs := &recObserver{}
	ci := &conninfo.Info{Observer: obs}
	req := conninfo.With(httptest.NewRequest("GET", "/static/x/y/z", nil), ci)
	rec := httptest.NewRecorder()
	d.ServeHTTP(rec, req)
	if rec.Body.String() != "mounted" || inner != "/y/z|/static/x/y/z" || req.URL.Path != "/static/x/y/z" {
		t.Fatalf("body %q, handler saw %q, outer path %q", rec.Body, inner, req.URL.Path)
	}
	if len(calls) != 1 || calls[0].remaining != "y/z" || calls[0].routePath != "/static/x/y/z" {
		t.Fatalf("enter calls = %+v", calls)
	}
	// The path parameter of the mount is recorded, "path" is not.
	if got := ci.PathParamMap(); len(got) != 1 || got["v"] != "x" {
		t.Errorf("mount params = %v", got)
	}
	if len(obs.routes) != 1 || obs.routes[0] != "mount:/static/{v}/{path}" {
		t.Errorf("observed = %v", obs.routes)
	}
	// A mount does not match without the slash: redirect_slashes finds it.
	rec = serve(d, "GET", "/static/x")
	if rec.Code != 307 || rec.Header().Get("Location") != "http://example.com/static/x/" {
		t.Errorf("GET /static/x = %d Location %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestHostItem(t *testing.T) {
	t.Parallel()
	var seen string
	hostH := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = "host:" + conninfo.Of(r).PathParamMap()["sub"]
	})
	routeH := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { seen = "route" })
	d, err := New([]Item{
		{Kind: KindRoute, Pattern: mustCompile(t, "/r/"), Methods: []string{"GET"}, Handler: routeH},
		{Kind: KindHost, Pattern: mustCompile(t, "{sub}.example.org"), Handler: hostH},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	d.SetFastErrors(true)
	for _, tc := range []struct {
		host, target, want string
		code               int
	}{
		{"api.example.org", "/anything", "host:api", 200},
		{"Sub.Example.ORG:8000", "/r/", "route", 200},
		{"Sub.Example.ORG:8000", "/r", "host:sub", 200},
		{"example.com", "/r/", "route", 200},
		{"example.com", "/r", "", 307},
		{"example.com", "/nothing", "", 404},
	} {
		seen = ""
		req := httptest.NewRequest("GET", tc.target, nil)
		req.Host = tc.host
		rec := httptest.NewRecorder()
		d.ServeHTTP(rec, req)
		if seen != tc.want || rec.Code != tc.code {
			t.Errorf("Host %q GET %s: handler %q status %d, want %q %d", tc.host, tc.target, seen, rec.Code, tc.want, tc.code)
		}
	}
}

func TestWebSocketScope(t *testing.T) {
	t.Parallel()
	d, err := New([]Item{
		{Kind: KindRoute, Pattern: mustCompile(t, "/both"), Methods: []string{"GET"}, Handler: text("http")},
		{Kind: KindWebSocket, Pattern: mustCompile(t, "/both"), Handler: text("ws")},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	d.SetFastErrors(true)
	up := func(target string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", target, nil)
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Upgrade", "websocket")
		rec := httptest.NewRecorder()
		d.ServeHTTP(rec, req)
		return rec
	}
	if rec := serve(d, "GET", "/both"); rec.Body.String() != "http" {
		t.Errorf("http = %q", rec.Body)
	}
	if rec := up("/both"); rec.Body.String() != "ws" {
		t.Errorf("ws = %q", rec.Body)
	}
	// Nothing matches the handshake: closed before accept, 403, and no redirect.
	if rec := up("/nothing"); rec.Code != 403 || rec.Body.Len() != 0 {
		t.Errorf("unmatched handshake = %d %q", rec.Code, rec.Body)
	}
}

func TestFrontendLast(t *testing.T) {
	t.Parallel()
	rest := func(path string) func(string) (string, bool) {
		return func(routePath string) (string, bool) {
			if routePath == path {
				return "", true
			}
			if r, ok := trimPrefix(routePath, path+"/"); ok {
				return r, true
			}
			return "", false
		}
	}
	var got []string
	fe := func(name string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got = append(got, name+":"+r.PathValue(FrontendPathKey))
		})
	}
	obs := &recObserver{}
	d, err := New([]Item{
		{Kind: KindFrontend, FrontendPath: "/app", Specificity: 4, FrontendRest: rest("/app"), Handler: fe("short")},
		{Kind: KindFrontend, FrontendPath: "/app/admin", Specificity: 10, FrontendRest: rest("/app/admin"), Handler: fe("long")},
		{Kind: KindRoute, Pattern: mustCompile(t, "/app/api"), Methods: []string{"GET"}, Handler: text("api")},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	d.SetFastErrors(true)
	do := func(target string) *httptest.ResponseRecorder {
		ci := &conninfo.Info{Observer: obs}
		rec := httptest.NewRecorder()
		d.ServeHTTP(rec, conninfo.With(httptest.NewRequest("GET", target, nil), ci))
		return rec
	}
	if rec := do("/app/api"); rec.Body.String() != "api" || len(got) != 0 {
		t.Errorf("the route must win: %q %v", rec.Body, got)
	}
	do("/app/admin/x/y")
	do("/app/other.js")
	if len(got) != 2 || got[0] != "long:x/y" || got[1] != "short:other.js" {
		t.Errorf("frontends served = %v", got)
	}
	if rec := do("/elsewhere"); rec.Code != 404 {
		t.Errorf("/elsewhere = %d", rec.Code)
	}
	// The route is reported, the frontends as non-mounts.
	if want := []string{"/app/api", "/app/admin", "/app"}; len(obs.routes) != 3 || obs.routes[0] != want[0] || obs.routes[1] != want[1] || obs.routes[2] != want[2] {
		t.Errorf("observed = %v, want %v", obs.routes, want)
	}
}

func trimPrefix(s, prefix string) (string, bool) {
	if len(s) >= len(prefix) && s[:len(prefix)] == prefix {
		return s[len(prefix):], true
	}
	return "", false
}
