package core

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/dispatch"
)

// Expectations come from starlette/routing.py (Mount, Host, Router.app,
// URLPath), starlette/tests/test_routing.py (replayed against the real code in
// mount_golden_test.go) and fastapi/tests/test_tutorial/test_sub_applications and
// test_behind_a_proxy. The tests here cover what the golden cannot express in
// Starlette terms: net/http handlers, the request copy, registration and
// definition errors.

// seen is what a mounted handler saw.
type seen struct {
	mu                      sync.Mutex
	path, rawPath, rawQuery string
	requestURI              string
	abs, base, root         string
	params                  map[string]string
	pathValue               string
	calls                   int
}

func (s *seen) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := NewRequest(r)
		s.mu.Lock()
		defer s.mu.Unlock()
		s.calls++
		s.path, s.rawPath, s.rawQuery, s.requestURI = r.URL.Path, r.URL.RawPath, r.URL.RawQuery, r.RequestURI
		s.abs, s.base, s.root = req.AbsoluteURL().String(), req.BaseURL().String(), req.RootPath()
		s.params = req.PathParams()
		s.pathValue = r.PathValue("tenant")
		_, _ = io.WriteString(w, "mounted")
	})
}

func TestMountStripsPrefixForNetHTTPHandler(t *testing.T) {
	t.Parallel()
	var s seen
	app := New()
	app.Mount("/static", s.handler())
	var afterPath, afterRaw string
	app.AddMiddleware(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r)
			afterPath, afterRaw = r.URL.Path, r.URL.RawPath
		})
	})
	rec := dpGet(app, "GET", "/static/a%2Fb/c%20d?x=1")
	if rec.Code != 200 || rec.Body.String() != "mounted" {
		t.Fatalf("status %d %q", rec.Code, rec.Body)
	}
	if s.path != "/a/b/c d" || s.rawPath != "" || s.rawQuery != "x=1" {
		t.Errorf("handler saw path %q raw %q query %q", s.path, s.rawPath, s.rawQuery)
	}
	if s.requestURI != "/static/a%2Fb/c%20d?x=1" {
		t.Errorf("RequestURI = %q: it is the request as received", s.requestURI)
	}
	// The whole path stays in the absolute URL (staticfiles builds its 307 from it).
	if s.abs != "http://example.com/static/a/b/c d?x=1" || s.base != "http://example.com/" || s.root != "/static" {
		t.Errorf("AbsoluteURL %q BaseURL %q RootPath %q", s.abs, s.base, s.root)
	}
	// The layers outside the mount keep the request they were given.
	if afterPath != "/static/a/b/c d" || afterRaw != "/static/a%2Fb/c%20d" {
		t.Errorf("outer request after the mount: path %q raw %q", afterPath, afterRaw)
	}
}

func TestMountPrefixRootAndParameters(t *testing.T) {
	t.Parallel()
	var s seen
	app := New()
	app.Mount("/{tenant}/api", s.handler())
	if rec := dpGet(app, "GET", "/acme/api/v1/x"); rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
	if s.path != "/v1/x" || s.root != "/acme/api" {
		t.Errorf("path %q root %q", s.path, s.root)
	}
	// The parameters of the mount path are path parameters, the rest of the path
	// is not one.
	if len(s.params) != 1 || s.params["tenant"] != "acme" || s.pathValue != "acme" {
		t.Errorf("params %v PathValue %q", s.params, s.pathValue)
	}
	// "/acme/api" alone is redirected, "/acme/api/" is the root of the mount.
	rec := dpGet(app, "GET", "/acme/api?q=1")
	if rec.Code != 307 || rec.Header().Get("Location") != "http://example.com/acme/api/?q=1" {
		t.Errorf("GET /acme/api = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	dpGet(app, "GET", "/acme/api/")
	if s.path != "/" {
		t.Errorf("path of the mount root = %q", s.path)
	}
}

func TestMountAtRootAndEmptyPath(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"/", ""} {
		var s seen
		app := New()
		app.AddRoute("/own", nil, dpText("own"))
		app.Mount(path, s.handler())
		if rec := dpGet(app, "GET", "/own"); rec.Body.String() != "own" {
			t.Errorf("Mount(%q): a route registered first wins: %q", path, rec.Body)
		}
		if rec := dpGet(app, "GET", "/a/b"); rec.Body.String() != "mounted" || s.path != "/a/b" || s.root != "" {
			t.Errorf("Mount(%q): GET /a/b = %q, path %q root %q", path, rec.Body, s.path, s.root)
		}
		if rec := dpGet(app, "GET", "/"); rec.Body.String() != "mounted" || s.path != "/" {
			t.Errorf("Mount(%q): GET / = %q, path %q", path, rec.Body, s.path)
		}
	}
}

func TestMountOrderIsRegistrationOrder(t *testing.T) {
	t.Parallel()
	// D-013: routes and mounts are matched in the order of registration, whatever
	// their kind; a mount before a route shadows it.
	app := New()
	app.Mount("/a", dpText("mount-a"))
	app.AddRoute("/a/x", nil, dpText("route-a-x"))
	app.AddRoute("/b/x", nil, dpText("route-b-x"))
	app.Mount("/b", dpText("mount-b"))
	for target, want := range map[string]string{"/a/x": "mount-a", "/b/x": "route-b-x", "/b/y": "mount-b"} {
		if got := dpGet(app, "GET", target).Body.String(); got != want {
			t.Errorf("GET %s = %q, want %q", target, got, want)
		}
	}
}

func TestMountRedirectSlashesOff(t *testing.T) {
	t.Parallel()
	app := New(RedirectSlashes(false))
	app.Mount("/sub", dpText("sub"))
	if rec := dpGet(app, "GET", "/sub"); rec.Code != 404 {
		t.Errorf("GET /sub = %d, want 404 without redirect_slashes", rec.Code)
	}
	if rec := dpGet(app, "GET", "/sub/"); rec.Body.String() != "sub" {
		t.Errorf("GET /sub/ = %d %q", rec.Code, rec.Body)
	}
}

func TestMountedAppIsIndependent(t *testing.T) {
	t.Parallel()
	// FastAPI sub-applications (docs/advanced/sub-applications.md): the sub-app has
	// its own middleware; the parent's middleware wraps the whole mount.
	sub := New()
	var rawPath string
	sub.AddRoute("/hello", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawPath = r.URL.Path
		_, _ = io.WriteString(w, "sub hello")
	}))
	sub.AddMiddleware(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Sub", "1")
			next.ServeHTTP(w, r)
		})
	})
	app := New()
	app.AddRoute("/hello", nil, dpText("main hello"))
	app.Mount("/subapi", sub)
	app.AddMiddleware(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Parent", "1")
			next.ServeHTTP(w, r)
		})
	})

	rec := dpGet(app, "GET", "/subapi/hello")
	if rec.Body.String() != "sub hello" || rec.Header().Get("X-Sub") != "1" || rec.Header().Get("X-Parent") != "1" {
		t.Errorf("sub hello: %q %v", rec.Body, rec.Header())
	}
	// An App routes by the whole path, so the handlers inside it see the request
	// as it came in.
	if rawPath != "/subapi/hello" {
		t.Errorf("raw route in the sub-app saw %q", rawPath)
	}
	rec = dpGet(app, "GET", "/hello")
	if rec.Body.String() != "main hello" || rec.Header().Get("X-Sub") != "" {
		t.Errorf("main hello: %q %v", rec.Body, rec.Header())
	}
	// The sub-app answers its own 404 and redirects with the whole path.
	if rec := dpGet(app, "GET", "/subapi/nope"); rec.Code != 404 || rec.Header().Get("X-Sub") != "1" {
		t.Errorf("GET /subapi/nope = %d %v", rec.Code, rec.Header())
	}
	rec = dpGet(app, "GET", "/subapi/hello/")
	if rec.Code != 307 || rec.Header().Get("Location") != "http://example.com/subapi/hello" {
		t.Errorf("GET /subapi/hello/ = %d %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestMountedAppRoutesWebSocketAndAPIRoutes(t *testing.T) {
	t.Parallel()
	sub := New()
	Get(sub, "/items/{item_id}", func(_ context.Context, _ struct{}) (map[string]string, error) {
		return map[string]string{"ok": "1"}, nil
	}, Name("read_item"))
	var wsPath, wsRoot string
	sub.AddRoute("/ws", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wsPath, wsRoot = dispatch.ScopePath(r, conninfo.Of(r)), NewRequest(r).RootPath()
		w.WriteHeader(http.StatusTeapot)
	}))
	app := New()
	app.Mount("/v1", sub, Name("v1"))
	if rec := dpGet(app, "GET", "/v1/items/3"); rec.Code != 200 || rec.Body.String() != `{"ok":"1"}` {
		t.Errorf("GET /v1/items/3 = %d %q", rec.Code, rec.Body)
	}
	// A handshake is matched in the WebSocket scope: the sub-app has no WebSocket
	// route, so it is closed before accept (403).
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, dpUpgrade("GET", "/v1/ws"))
	if rec.Code != http.StatusForbidden || wsPath != "" {
		t.Errorf("handshake = %d (path %q root %q)", rec.Code, wsPath, wsRoot)
	}
}

func TestMountWebSocketHandshakeReachesHandler(t *testing.T) {
	t.Parallel()
	var s seen
	app := New()
	app.Mount("/chat", s.handler())
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, dpUpgrade("GET", "/chat/room/1"))
	if s.calls != 1 || s.path != "/room/1" || s.root != "/chat" {
		t.Errorf("calls %d path %q root %q", s.calls, s.path, s.root)
	}
}

func TestMountInIncludedRouter(t *testing.T) {
	t.Parallel()
	// FastAPI _IncludedRouter: a Mount of the child router is served at the include
	// prefix + its own path; the prefix of the router itself is not used (Starlette's
	// router.mount does not take it), and the include's tags and dependencies do not
	// apply to it.
	var s seen
	child := NewRouter(Prefix("/child"))
	child.Mount("/static", s.handler(), Name("static"))
	Get(child, "/after", func(_ context.Context, _ struct{}) (map[string]string, error) {
		return map[string]string{"ok": "1"}, nil
	}, Name("after"))
	app := New()
	app.IncludeRouter(child, Prefix("/v1"))
	if rec := dpGet(app, "GET", "/v1/static/f.txt"); rec.Body.String() != "mounted" || s.path != "/f.txt" || s.root != "/v1/static" {
		t.Errorf("GET /v1/static/f.txt = %q path %q root %q", rec.Body, s.path, s.root)
	}
	if rec := dpGet(app, "GET", "/v1/child/after"); rec.Code != 200 {
		t.Errorf("GET /v1/child/after = %d", rec.Code)
	}
	if rec := dpGet(app, "GET", "/v1/child/static/f.txt"); rec.Code != 404 {
		t.Errorf("the prefix of the router must not apply to the mount: %d", rec.Code)
	}
	p, err := app.URLPathFor("static", map[string]string{"path": "f.txt"})
	if err != nil || p.Path != "/v1/static/f.txt" {
		t.Errorf("URLPathFor(static) = %+v, %v", p, err)
	}
	p, err = app.URLPathFor("after", nil)
	if err != nil || p.Path != "/v1/child/after" || p.Protocol != "http" {
		t.Errorf("URLPathFor(after) = %+v, %v", p, err)
	}
	// Live inclusion: a mount added to the router after the build is served.
	var late seen
	child.Mount("/late", late.handler())
	if rec := dpGet(app, "GET", "/v1/late/x"); rec.Body.String() != "mounted" || late.path != "/x" {
		t.Errorf("late mount: %d %q path %q", rec.Code, rec.Body, late.path)
	}
}

func TestHostInIncludedRouterWithPrefix(t *testing.T) {
	t.Parallel()
	// FastAPI serves a Host of an included router, behind an include prefix, with a
	// Router that mounts the handler at the prefix.
	sub := New()
	sub.AddRoute("/items", nil, dpText("items"), Name("items"))
	child := NewRouter()
	child.Host("api.example.org", sub, Name("api"))
	app := New()
	app.IncludeRouter(child, Prefix("/v1"))
	rec := dpGet(app, "GET", "/v1/items", "Host", "api.example.org")
	if rec.Body.String() != "items" {
		t.Fatalf("GET /v1/items = %d %q", rec.Code, rec.Body)
	}
	if rec := dpGet(app, "GET", "/items", "Host", "api.example.org"); rec.Code != 404 {
		t.Errorf("GET /items (without the prefix) = %d", rec.Code)
	}
	p, err := app.URLPathFor("api:items", nil)
	if err != nil || p.Path != "/v1/items" || p.Host != "api.example.org" {
		t.Errorf("URLPathFor(api:items) = %+v, %v", p, err)
	}
	// Without a prefix the handler is served directly, and a Host never trips the
	// "prefix and path cannot be both empty" check.
	app2 := New()
	app2.IncludeRouter(child)
	if err := app2.Build(); err != nil {
		t.Fatalf("Build = %v", err)
	}
	if rec := dpGet(app2, "GET", "/items", "Host", "api.example.org"); rec.Body.String() != "items" {
		t.Errorf("no prefix: GET /items = %d %q", rec.Code, rec.Body)
	}
}

func TestHostParametersAndPriority(t *testing.T) {
	t.Parallel()
	var s seen
	app := New()
	app.Host("{tenant}.example.org", s.handler())
	app.AddRoute("/other", nil, dpText("route"))
	if rec := dpGet(app, "GET", "/other", "Host", "Acme.Example.ORG:8000"); rec.Body.String() != "mounted" ||
		s.params["tenant"] != "acme" || s.pathValue != "" || s.path != "/other" || s.root != "" {
		t.Errorf("host match: %q params %v path %q root %q", rec.Body, s.params, s.path, s.root)
	}
	// The path is not looked at; another host falls through to the next item.
	if rec := dpGet(app, "GET", "/other", "Host", "example.org"); rec.Body.String() != "route" {
		t.Errorf("other host: %q", rec.Body)
	}
	// redirect_slashes asks the hosts too.
	if rec := dpGet(app, "GET", "/other/", "Host", "example.org"); rec.Code != 307 {
		t.Errorf("GET /other/ = %d", rec.Code)
	}
}

func TestMountDefinitionErrors(t *testing.T) {
	t.Parallel()
	h := dpText("h")
	for _, tc := range []struct {
		name string
		do   func(a *App)
		want string
	}{
		{"mount without slash", func(a *App) { a.Mount("users", h) }, `must start with "/"`},
		{"host starting with slash", func(a *App) { a.Host("/x", h) }, `must not start with "/"`},
		{"duplicate parameter", func(a *App) { a.Mount("/{a}/x/{a}", h) }, "Duplicated param name"},
		{"unknown convertor", func(a *App) { a.Mount("/{a:nope}", h) }, "Unknown path convertor"},
		{"host with unknown convertor", func(a *App) { a.Host("{a:nope}.example.org", h) }, "Unknown path convertor"},
		{"root mount in an include without prefix", func(a *App) {
			r := NewRouter()
			r.Mount("/", h)
			a.IncludeRouter(r)
		}, "Prefix and path cannot be both empty"},
		{"include prefix clashes with the mount parameter", func(a *App) {
			r := NewRouter()
			r.Mount("/{a}", h)
			a.IncludeRouter(r, Prefix("/{a}"))
		}, "Duplicated param name"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := New()
			tc.do(a)
			err := a.Build()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Build = %v, want an error with %q", err, tc.want)
			}
		})
	}
	// A valid mount in an include with a prefix is fine, also at "/".
	a := New()
	r := NewRouter()
	r.Mount("/", h)
	a.IncludeRouter(r, Prefix("/v1"))
	if err := a.Build(); err != nil {
		t.Errorf("Build = %v", err)
	}
	if rec := dpGet(a, "GET", "/v1/x"); rec.Body.String() != "h" {
		t.Errorf("GET /v1/x = %d %q", rec.Code, rec.Body)
	}
}

func TestMountMisusePanics(t *testing.T) {
	t.Parallel()
	h := dpText("h")
	for _, tc := range []struct {
		name string
		do   func()
	}{
		{"Mount nil", func() { New().Mount("/x", nil) }},
		{"Host nil", func() { New().Host("x.org", nil) }},
		{"Mount Tags", func() { New().Mount("/x", h, Tags("a")) }},
		{"Mount Status", func() { New().Mount("/x", h, Status(201)) }},
		{"Mount Dependencies", func() { New().Mount("/x", h, Dependencies(di.Dep[struct{}]())) }},
		{"Host Deprecated", func() { New().Host("x.org", h, Deprecated(true)) }},
		{"router Mount nil", func() { NewRouter().Mount("/x", nil) }},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s did not panic", tc.name)
				}
			}()
			tc.do()
		}()
	}
	// Name is accepted.
	New().Mount("/x", h, Name("x"))
	New().Host("x.org", h, Name("x"))
}

func TestMountLateRegistrationAfterBuild(t *testing.T) {
	t.Parallel()
	app := New()
	app.AddRoute("/a", nil, dpText("a"))
	if err := app.Build(); err != nil {
		t.Fatal(err)
	}
	app.Mount("/late", dpText("late"), Name("late"))
	if rec := dpGet(app, "GET", "/late/x"); rec.Body.String() != "late" {
		t.Errorf("GET /late/x = %d %q", rec.Code, rec.Body)
	}
	if p, err := app.URLPathFor("late", map[string]string{"path": "q"}); err != nil || p.Path != "/late/q" {
		t.Errorf("URLPathFor = %+v, %v", p, err)
	}
}

func TestURLPathForBuildsTheApp(t *testing.T) {
	t.Parallel()
	app := New()
	Get(app, "/x", func(_ context.Context, _ struct{}) (map[string]string, error) { return nil, nil }) // a closure without Name
	_, err := app.URLPathFor("x", nil)
	var be *exceptions.BuildError
	if !errors.As(err, &be) {
		t.Fatalf("err = %v, want the *BuildError of the build", err)
	}
}

func TestURLPathForRoutesAndProtocols(t *testing.T) {
	t.Parallel()
	app := New()
	Get(app, "/items/{item_id}", func(_ context.Context, _ struct{}) (map[string]string, error) { return nil, nil }, Name("read_item"))
	WebSocketRoute(app, "/ws/{room}", func(context.Context, *WebSocket, struct{}) error { return nil }, Name("chat"))
	app.AddRoute("/raw", nil, dpText("raw"), Name("raw"))
	p, err := app.URLPathFor("read_item", map[string]string{"item_id": "5"})
	if err != nil || p != (datastructures.URLPath{Path: "/items/5", Protocol: "http"}) {
		t.Errorf("read_item = %+v, %v", p, err)
	}
	p, err = app.URLPathFor("chat", map[string]string{"room": "a b"})
	if err != nil || p != (datastructures.URLPath{Path: "/ws/a b", Protocol: "websocket"}) {
		t.Errorf("chat = %+v, %v", p, err)
	}
	if got := p.MakeAbsoluteURL(datastructures.NewURL("https://example.org/root/")).String(); got != "wss://example.org/root/ws/a b" {
		t.Errorf("absolute = %q", got)
	}
	if got := p.MakeAbsoluteURL(datastructures.NewURL("http://example.org")).String(); got != "ws://example.org/ws/a b" {
		t.Errorf("absolute = %q", got)
	}
	for _, tc := range []struct {
		name   string
		params map[string]string
	}{
		{"read_item", nil}, // missing parameter
		{"read_item", map[string]string{"item_id": "1", "x": "2"}}, // extra parameter
		{"read_item", map[string]string{"id": "1"}},                // another parameter
		{"nope", nil},
	} {
		_, err := app.URLPathFor(tc.name, tc.params)
		var nm *datastructures.NoMatchFoundError
		if !errors.As(err, &nm) || nm.Name != tc.name {
			t.Errorf("URLPathFor(%q, %v) = %v, want NoMatchFound", tc.name, tc.params, err)
		}
	}
	// The message is Starlette's.
	_, err = app.URLPathFor("broken", map[string]string{"key2": "v", "key": "v"})
	if err == nil || err.Error() != `No route exists for name "broken" and params "key, key2".` {
		t.Errorf("message = %v", err)
	}
	// A path that cannot be parsed as a relative reference is neutralised.
	app2 := New()
	app2.AddRoute("/{path:path}", nil, dpText("c"), Name("catchall"))
	for in, want := range map[string]string{"/example.org/a": "/%2Fexample.org/a", `\example.org/a`: "/%5Cexample.org/a"} {
		p, err := app2.URLPathFor("catchall", map[string]string{"path": in})
		if err != nil || p.Path != want {
			t.Errorf("catchall %q = %+v, %v; want %q", in, p, err, want)
		}
	}
}

func TestURLForInsideMountedApp(t *testing.T) {
	t.Parallel()
	// request.url_for looks names up in the router the request entered first, and
	// builds the URL from the root path of the top level app, so a route of a
	// mounted app is "mount:name" from inside it too.
	sub := New()
	var got map[string]string
	sub.AddRoute("/item", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := NewRequest(r)
		got = map[string]string{}
		for _, name := range []string{"item", "sub:item", "home"} {
			u, err := req.URLFor(name, nil)
			if err != nil {
				got[name] = "err"
				continue
			}
			got[name] = u.String()
		}
		got["base"] = req.BaseURL().String()
	}), Name("item"))
	app := New()
	app.AddRoute("/", nil, dpText("home"), Name("home"))
	app.Mount("/sub", sub, Name("sub"))
	req := conninfo.With(httptest.NewRequest("GET", "https://www.example.org/proxy/sub/item", nil), &conninfo.Info{RootPath: "/proxy"})
	app.ServeHTTP(httptest.NewRecorder(), req)
	want := map[string]string{
		"item":     "err",
		"sub:item": "https://www.example.org/proxy/sub/item",
		"home":     "https://www.example.org/proxy/",
		"base":     "https://www.example.org/proxy/",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
}

func TestRequestRootPath(t *testing.T) {
	t.Parallel()
	if got := NewRequest(httptest.NewRequest("GET", "/", nil)).RootPath(); got != "" {
		t.Errorf("RootPath outside an app = %q", got)
	}
	var s seen
	app := New()
	app.AddRoute("/top", nil, s.handler())
	app.Mount("/a", s.handler())
	req := conninfo.With(httptest.NewRequest("GET", "/base/top", nil), &conninfo.Info{RootPath: "/base"})
	app.ServeHTTP(httptest.NewRecorder(), req)
	if s.root != "/base" {
		t.Errorf("RootPath of a route = %q", s.root)
	}
	req = conninfo.With(httptest.NewRequest("GET", "/base/a/b", nil), &conninfo.Info{RootPath: "/base"})
	app.ServeHTTP(httptest.NewRecorder(), req)
	if s.root != "/base/a" || s.path != "/b" || s.base != "http://example.com/base/" {
		t.Errorf("RootPath in the mount = %q, path %q, base %q", s.root, s.path, s.base)
	}
}

func TestMountedHandlerSeesTheRequestOnceAndConcurrently(t *testing.T) {
	t.Parallel()
	// -race: the mount copies the request, the original is shared with the outer
	// layers and must not be written.
	var wg sync.WaitGroup
	app := New()
	app.Mount("/{t}/m", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.URL.Path+"|"+NewRequest(r).RootPath()+"|"+r.PathValue("t"))
	}))
	for i := range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := dpGet(app, "GET", "/"+string(rune('a'+i%26))+"/m/x/y")
			want := "/x/y|/" + string(rune('a'+i%26)) + "/m|" + string(rune('a'+i%26))
			if rec.Body.String() != want {
				t.Errorf("got %q, want %q", rec.Body, want)
			}
		}()
	}
	wg.Wait()
}

func TestMountPathStaysUnderThePrefix(t *testing.T) {
	t.Parallel()
	// Whatever the path looks like, the handler is only called for the paths below
	// the prefix and sees exactly the rest of it; "..", "//" and "%2f" do not move
	// the boundary (the path is the decoded one, as Starlette's scope["path"]).
	for _, target := range []string{
		"/m/../secret", "/m/%2e%2e/secret", "/m//x", "/m/%2fx", "/m%2fx", "/m/", "/mx", "/m", "/M/x",
		"//m/x", "/./m/x", "/m/./x", "/x/../m/x", "/m/x/..", "/m/%00", "/m/\xff",
	} {
		var s seen
		app := New()
		app.Mount("/m", s.handler())
		req := httptest.NewRequest("GET", "/", nil)
		req.URL.Path = decodeForTest(target)
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		full := req.URL.Path
		switch {
		case s.calls == 0:
			if strings.HasPrefix(full, "/m/") {
				t.Errorf("%q: not served although it is under /m/", target)
			}
		case !strings.HasPrefix(full, "/m/"):
			t.Errorf("%q: served although it is not under /m/ (handler path %q)", target, s.path)
		case "/m"+s.path != full:
			t.Errorf("%q: handler path %q does not complete the prefix to %q", target, s.path, full)
		}
	}
}

func decodeForTest(target string) string {
	if p, err := url.PathUnescape(target); err == nil {
		return p
	}
	return target
}

func FuzzMountPath(f *testing.F) {
	for _, s := range []string{"/m/x", "/m/../x", "/m//", "/m", "/", "//", "/m/%2f", "/m/\x00", "/{a}/m/x"} {
		f.Add(s)
	}
	var s seen
	app := New()
	app.Mount("/m", s.handler())
	app.Mount("/{a}/n", s.handler())
	app.Host("{h}.example.org", dpText("host"))
	f.Fuzz(func(t *testing.T, path string) {
		req := httptest.NewRequest("GET", "/", nil)
		req.URL.Path = path
		if i := strings.IndexByte(path, 0); i >= 0 {
			req.Host = "a.example.org"
		}
		s.mu.Lock()
		s.calls, s.path = 0, ""
		s.mu.Unlock()
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.calls == 0 {
			return
		}
		// The handler saw a path that completes some mount prefix of the request.
		if !strings.HasSuffix(path, s.path) || !strings.HasPrefix(s.path, "/") {
			t.Fatalf("path %q: the handler saw %q", path, s.path)
		}
		if got := strings.TrimSuffix(path, s.path); got != s.root || !strings.HasPrefix(path, s.root) {
			t.Fatalf("path %q: root path %q does not match the prefix %q", path, s.root, got)
		}
	})
}

func TestMountJSONSubApp(t *testing.T) {
	t.Parallel()
	// A tutorial-style sub application with an API route answers with JSON.
	sub := New()
	Get(sub, "/app", func(_ context.Context, _ struct{}) (map[string]string, error) {
		return map[string]string{"message": "Hello World from sub API"}, nil
	}, Name("sub_api"))
	app := New()
	Get(app, "/app", func(_ context.Context, _ struct{}) (map[string]string, error) {
		return map[string]string{"message": "Hello World from main app"}, nil
	}, Name("main"))
	app.Mount("/subapi", sub)
	var got map[string]string
	rec := dpGet(app, "GET", "/subapi/app")
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got["message"] != "Hello World from sub API" {
		t.Errorf("sub: %d %q", rec.Code, rec.Body)
	}
	rec = dpGet(app, "GET", "/app")
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got["message"] != "Hello World from main app" {
		t.Errorf("main: %d %q", rec.Code, rec.Body)
	}
}

func TestMountedAppDefinitionErrorsReachTheParent(t *testing.T) {
	t.Parallel()
	// A closure has no name to derive: a definition error of the sub-application.
	sub := New()
	Get(sub, "/x", func(context.Context, struct{}) (map[string]string, error) { return nil, nil })
	parent := New()
	parent.Mount("/s", sub)
	err := parent.Build()
	var be *exceptions.BuildError
	if !errors.As(err, &be) || !strings.Contains(err.Error(), `mounted app at "/s"`) || !strings.Contains(err.Error(), "use fastapi.Name") {
		t.Fatalf("parent Build = %v, want the error of the sub-app with the mount path", err)
	}
	// The sub-application reports the same error by itself.
	if sub.Build() == nil {
		t.Error("sub.Build() = nil")
	}
	// A Host is checked too.
	p2 := New()
	p2.Host("api.example.org", sub)
	if err := p2.Build(); err == nil || !strings.Contains(err.Error(), `app of the host "api.example.org"`) {
		t.Errorf("Host: Build = %v", err)
	}
	// Behind an include.
	r := NewRouter()
	r.Mount("/s", sub)
	p3 := New()
	p3.IncludeRouter(r, Prefix("/v1"))
	if err := p3.Build(); err == nil || !strings.Contains(err.Error(), `mounted app at "/v1/s"`) {
		t.Errorf("include: Build = %v", err)
	}
}

func TestMountedAppChangesInvalidateTheParent(t *testing.T) {
	t.Parallel()
	sub := New()
	sub.AddRoute("/ok", nil, dpText("ok"))
	child := NewRouter()
	sub.IncludeRouter(child)
	parent := New()
	parent.Mount("/s", sub)
	if err := parent.Build(); err != nil {
		t.Fatal(err)
	}
	if rec := dpGet(parent, "GET", "/s/ok"); rec.Body.String() != "ok" {
		t.Fatalf("GET /s/ok = %d %q", rec.Code, rec.Body)
	}
	// A registration on the sub-application, or on a router it includes, that makes
	// it invalid is seen by the parent's next Build.
	Get(sub, "/bad", func(context.Context, struct{}) (map[string]string, error) { return nil, nil })
	if err := parent.Build(); err == nil || !strings.Contains(err.Error(), `mounted app at "/s"`) {
		t.Fatalf("after a bad route on the sub-app: Build = %v", err)
	}
	sub2 := New()
	child2 := NewRouter()
	sub2.IncludeRouter(child2)
	parent2 := New()
	parent2.Mount("/s", sub2)
	if err := parent2.Build(); err != nil {
		t.Fatal(err)
	}
	Get(child2, "/bad", func(context.Context, struct{}) (map[string]string, error) { return nil, nil })
	if err := parent2.Build(); err == nil {
		t.Fatal("a bad route on an included router of the sub-app was not seen by the parent")
	}
	// Nested: the grandparent watches too.
	g := New()
	mid := New()
	leaf := New()
	mid.Mount("/leaf", leaf)
	g.Mount("/mid", mid)
	if err := g.Build(); err != nil {
		t.Fatal(err)
	}
	Get(leaf, "/bad", func(context.Context, struct{}) (map[string]string, error) { return nil, nil })
	if err := g.Build(); err == nil || !strings.Contains(err.Error(), `mounted app at "/mid"`) {
		t.Fatalf("grandparent Build = %v", err)
	}
}

func TestMountOfAnAppOnItselfIsABuildError(t *testing.T) {
	t.Parallel()
	app := New()
	app.AddRoute("/r", nil, dpText("r"), Name("r"))
	app.Mount("/x", app, Name("x"))
	err := app.Build()
	if err == nil || !strings.Contains(err.Error(), "cannot be mounted on itself") {
		t.Fatalf("Build = %v", err)
	}
	// Nothing recurses: URL generation and serving report the build error.
	if _, err := app.URLPathFor("x:r", nil); err == nil {
		t.Error("URLPathFor on an app that mounts itself must fail")
	}
	if rec := dpGet(app, "GET", "/r"); rec.Code != 500 {
		t.Errorf("GET /r = %d", rec.Code)
	}
	// Through another App.
	a, b := New(), New()
	a.Mount("/b", b)
	b.Mount("/a", a)
	for name, x := range map[string]*App{"a": a, "b": b} {
		if err := x.Build(); err == nil || !strings.Contains(err.Error(), "cannot be mounted on itself") {
			t.Errorf("%s.Build = %v", name, err)
		}
	}
}

func TestMountTypedNilAppPanics(t *testing.T) {
	t.Parallel()
	var nilApp *App
	for name, f := range map[string]func(){
		"Mount": func() { New().Mount("/x", nilApp) },
		"Host":  func() { New().Host("x.org", nilApp) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s with a nil *App did not panic", name)
				}
			}()
			f()
		}()
	}
}

func TestMountedAppLifespanIsNotStarted(t *testing.T) {
	t.Parallel()
	// Starlette's Mount does not run the lifespan of the mounted app, and neither
	// does the parent's Startup; the caller starts it.
	var started, stopped int
	sub := New(Lifespan(func(ctx context.Context, app *App) (datastructures.State, ShutdownFunc, error) {
		started++
		return datastructures.State{"from": "sub"}, func(context.Context) error { stopped++; return nil }, nil
	}))
	sub.AddRoute("/state", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v, _ := NewRequest(r).State().Map()["from"].(string)
		_, _ = io.WriteString(w, v)
	}))
	parent := New()
	parent.Mount("/s", sub)
	ctx := context.Background()
	if err := parent.Startup(ctx); err != nil {
		t.Fatal(err)
	}
	if started != 0 {
		t.Fatalf("the lifespan of the sub-app ran %d time(s) at the parent's Startup", started)
	}
	if err := parent.Shutdown(ctx); err != nil || stopped != 0 {
		t.Fatalf("Shutdown: %v, stopped %d", err, stopped)
	}
	// The parent has no lifespan state, so the state of the sub-app, once it is
	// started, is the request state inside it.
	if err := sub.Startup(ctx); err != nil {
		t.Fatal(err)
	}
	if rec := dpGet(parent, "GET", "/s/state"); rec.Body.String() != "sub" {
		t.Errorf("state in the sub-app = %q", rec.Body)
	}
	if err := sub.Shutdown(ctx); err != nil || stopped != 1 {
		t.Fatalf("sub.Shutdown: %v, stopped %d", err, stopped)
	}
}

func TestMountNameEmptyIsUnnamed(t *testing.T) {
	t.Parallel()
	// Known difference: Starlette's Mount(name="") is a mount whose name is the
	// empty string (it answers "" with a path, and ":child"); here Name("") is no
	// name, and the mount lets every name through. See docs/compat.md.
	sub := New()
	sub.AddRoute("/leaf", nil, dpText("leaf"), Name("leaf"))
	app := New()
	app.Mount("/e", sub, Name(""))
	if p, err := app.URLPathFor("leaf", nil); err != nil || p.Path != "/e/leaf" {
		t.Errorf("URLPathFor(leaf) = %+v, %v", p, err)
	}
	if _, err := app.URLPathFor(":leaf", nil); err == nil {
		t.Error(`URLPathFor(":leaf") must not match`)
	}
}
