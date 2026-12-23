package middleware_test

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
	"github.com/shibuiwilliam/fastapi-go/middleware"
)

// The tests of Starlette's tests/test_authentication.py. The app is the same: a basic auth
// backend, a homepage, and endpoints that need the scope "authenticated".

type basicAuth struct{}

// Authenticate is the BasicAuth backend of the test.
func (basicAuth) Authenticate(_ context.Context, conn *fastapi.Request) (*middleware.Authentication, error) {
	auth := conn.HTTPRequest().Header.Get("Authorization")
	if auth == "" {
		return nil, nil
	}
	parts := strings.Fields(auth)
	if len(parts) != 2 {
		return nil, middleware.NewAuthenticationError("Invalid basic auth credentials")
	}
	raw, err := base64.StdEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, middleware.NewAuthenticationError("Invalid basic auth credentials")
	}
	for _, c := range raw {
		if c >= 0x80 {
			return nil, middleware.NewAuthenticationError("Invalid basic auth credentials")
		}
	}
	username, _, _ := strings.Cut(string(raw), ":")
	return &middleware.Authentication{
		Credentials: middleware.NewAuthCredentials("authenticated"),
		User:        middleware.SimpleUser{Username: username},
	}, nil
}

func userJSON(_ context.Context, in struct{ Req *fastapi.Request }) (map[string]any, error) {
	u := middleware.UserOf(in.Req.HTTPRequest())
	return map[string]any{"authenticated": u.IsAuthenticated(), "user": u.DisplayName()}, nil
}

func homepage(_ context.Context, in struct{ Req *fastapi.Request }) (map[string]any, error) {
	u := middleware.UserOf(in.Req.HTTPRequest())
	return map[string]any{"authenticated": u.IsAuthenticated(), "user": u.DisplayName(), "identity": u.Identity()}, nil
}

// protected is an app with one route "/" (what @requires decorates in Starlette), behind Requires.
func protected(mw fastapi.Middleware) http.Handler {
	app := fastapi.New()
	fastapi.Get(app, "/", userJSON, fastapi.Name("endpoint"))
	return mw(app)
}

func authApp(opts ...middleware.AuthenticationOption) *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/", homepage, fastapi.Name("homepage"))
	app.Mount("/dashboard", protected(middleware.Requires([]string{"authenticated"})))
	app.Mount("/admin", protected(middleware.Requires([]string{"authenticated"}, middleware.RequiresRedirect("homepage"))))
	app.Mount("/ws", websocketEndpoint(middleware.Requires([]string{"authenticated"})))
	app.AddMiddleware(middleware.AuthenticationMiddleware(basicAuth{}, opts...))
	return app
}

// websocketEndpoint accepts the handshake (101) of an authenticated user.
func websocketEndpoint(mw fastapi.Middleware) http.Handler {
	return mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := middleware.UserOf(r)
		w.Header().Set("X-User", u.DisplayName())
		w.WriteHeader(http.StatusSwitchingProtocols)
	}))
}

func TestUserInterface(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, authApp())
	c.Get("/").AssertStatus(200).AssertJSON(`{"authenticated":false,"user":"","identity":""}`)
	c.Get("/", fastapitest.BasicAuth("tomchristie", "example")).AssertStatus(200).
		AssertJSON(`{"authenticated":true,"user":"tomchristie","identity":"tomchristie"}`)
}

func TestAuthenticationRequired(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, authApp())
	r := c.Get("/dashboard/").AssertStatus(403)
	if r.Header.Get("Content-Type") != "application/json" || r.Text() != `{"detail":"Forbidden"}` {
		t.Errorf("got %q %q", r.Header.Get("Content-Type"), r.Text())
	}
	c.Get("/dashboard/", fastapitest.BasicAuth("tomchristie", "example")).AssertStatus(200).AssertJSON(`{"authenticated":true,"user":"tomchristie"}`)
	c.Get("/dashboard/", fastapitest.Header("Authorization", "basic foobar")).AssertStatus(400).AssertText("Invalid basic auth credentials").
		AssertHeader("Content-Type", "text/plain; charset=utf-8")
}

func TestAuthenticationRedirect(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, authApp(), fastapitest.BaseURL("http://testserver"), fastapitest.FollowRedirects(false))
	r := c.Get("/admin/").AssertStatus(303)
	want := "http://testserver/?" + url.Values{"next": {"http://testserver/admin/"}}.Encode()
	if got := r.Header.Get("Location"); got != want {
		t.Errorf("Location = %q, want %q", got, want)
	}
	c.Get("/admin/", fastapitest.BasicAuth("tomchristie", "example")).AssertStatus(200).AssertJSON(`{"authenticated":true,"user":"tomchristie"}`)

	// With the redirects followed, as Starlette's test does: the homepage is what is answered.
	f := fastapitest.New(t, authApp(), fastapitest.BaseURL("http://testserver"))
	f.Get("/admin/").AssertStatus(200).AssertJSON(`{"authenticated":false,"user":"","identity":""}`)
}

func TestWebSocketAuthenticationRequired(t *testing.T) {
	t.Parallel()
	app := authApp()
	connect := func(auth string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/ws/", nil)
		r.Header.Set("Upgrade", "websocket")
		r.Header.Set("Connection", "Upgrade")
		if auth != "" {
			r.Header.Set("Authorization", auth)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w
	}
	// The connection is closed before it is accepted: the handshake is refused with 403.
	if w := connect(""); w.Code != http.StatusForbidden || w.Body.Len() != 0 {
		t.Errorf("anonymous: %d %q", w.Code, w.Body)
	}
	if w := connect("basic foobar"); w.Code != http.StatusForbidden || w.Body.Len() != 0 {
		t.Errorf("bad credentials: %d %q", w.Code, w.Body)
	}
	w := connect("Basic " + base64.StdEncoding.EncodeToString([]byte("tomchristie:example")))
	if w.Code != http.StatusSwitchingProtocols || w.Header().Get("X-User") != "tomchristie" {
		t.Errorf("authenticated: %d %v", w.Code, w.Header())
	}
}

func TestCustomOnError(t *testing.T) {
	t.Parallel()
	app := fastapi.New()
	fastapi.Get(app, "/control-panel", userJSON, fastapi.Name("control_panel"))
	var seen string
	app.AddMiddleware(middleware.AuthenticationMiddleware(basicAuth{}, middleware.AuthenticationOnError(
		func(r *fastapi.Request, err *middleware.AuthenticationError) fastapi.Responder {
			seen = r.HTTPRequest().URL.Path
			return fastapi.NewJSONResponse(http.StatusUnauthorized, map[string]string{"error": err.Error()})
		})))
	c := fastapitest.New(t, app)
	c.Get("/control-panel", fastapitest.BasicAuth("tomchristie", "example")).AssertStatus(200).AssertJSON(`{"authenticated":true,"user":"tomchristie"}`)
	c.Get("/control-panel", fastapitest.Header("Authorization", "basic foobar")).AssertStatus(401).AssertJSON(`{"error":"Invalid basic auth credentials"}`)
	if seen != "/control-panel" {
		t.Errorf("on_error saw %q", seen)
	}
}

func TestRequiresStatusAndScopes(t *testing.T) {
	t.Parallel()
	backend := middleware.AuthenticationBackendFunc(func(_ context.Context, conn *fastapi.Request) (*middleware.Authentication, error) {
		scopes := conn.HTTPRequest().Header.Values("X-Scope")
		if len(scopes) == 0 {
			return nil, nil
		}
		return &middleware.Authentication{Credentials: middleware.NewAuthCredentials(scopes...), User: middleware.SimpleUser{Username: "u"}}, nil
	})
	build := func(scopes []string, opts ...middleware.RequiresOption) http.Handler {
		return middleware.AuthenticationMiddleware(backend)(middleware.Requires(scopes, opts...)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("ok"))
		})))
	}
	do := func(h http.Handler, scopes ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/", nil)
		for _, s := range scopes {
			r.Header.Add("X-Scope", s)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	all := build([]string{"a", "b"})
	if w := do(all, "a"); w.Code != 403 {
		t.Errorf("one of two scopes: %d", w.Code)
	}
	if w := do(all, "b", "a", "c"); w.Code != 200 {
		t.Errorf("both scopes: %d", w.Code)
	}
	if w := do(all); w.Code != 403 {
		t.Errorf("none: %d", w.Code)
	}
	// Scopes are compared as they are.
	if w := do(all, "A", "B"); w.Code != 403 {
		t.Errorf("another case: %d", w.Code)
	}
	if w := do(build(nil)); w.Code != 200 {
		t.Errorf("no scope needed: %d", w.Code)
	}
	if w := do(build([]string{"a"}, middleware.RequiresStatus(401))); w.Code != 401 || w.Body.String() != `{"detail":"Unauthorized"}` {
		t.Errorf("status 401: %d %s", w.Code, w.Body)
	}
	if w := do(build([]string{"a"}, middleware.RequiresStatus(404))); w.Code != 404 || w.Body.String() != `{"detail":"Not Found"}` {
		t.Errorf("status 404: %d %s", w.Code, w.Body)
	}
	// The detail is Python's phrase, as HTTPException(status) gives; 204 and 304 have no body.
	for code, want := range map[int]string{
		403: "Forbidden", 413: "Content Too Large", 414: "URI Too Long", 416: "Range Not Satisfiable",
		418: "I'm a Teapot", 422: "Unprocessable Content",
	} {
		w := do(build([]string{"a"}, middleware.RequiresStatus(code)))
		if w.Code != code || w.Body.String() != `{"detail":"`+want+`"}` {
			t.Errorf("status %d: %d %s", code, w.Code, w.Body)
		}
	}
	for _, code := range []int{204, 304} {
		w := do(build([]string{"a"}, middleware.RequiresStatus(code)))
		if w.Code != code || w.Body.Len() != 0 || w.Header().Get("Content-Type") != "" {
			t.Errorf("status %d: %d %q %v", code, w.Code, w.Body, w.Header())
		}
	}
	for _, bad := range []int{0, 99, 600, -1} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("status %d did not panic", bad)
				}
			}()
			middleware.Requires([]string{"a"}, middleware.RequiresStatus(bad))
		}()
	}
}

func TestHasRequiredScope(t *testing.T) {
	t.Parallel()
	var got []bool
	h := middleware.AuthenticationMiddleware(basicAuth{})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = []bool{
			middleware.HasRequiredScope(r), middleware.HasRequiredScope(r, "authenticated"),
			middleware.HasRequiredScope(r, "authenticated", "admin"),
		}
	}))
	r := httptest.NewRequest("GET", "/", nil)
	r.SetBasicAuth("u", "p")
	h.ServeHTTP(httptest.NewRecorder(), r)
	if len(got) != 3 || !got[0] || !got[1] || got[2] {
		t.Errorf("got %v", got)
	}
}

// A backend that fails with something that is not an AuthenticationError is a server error, as in
// Starlette, and not a 400 that tells the client about the failure.
func TestBackendErrorIsServerError(t *testing.T) {
	t.Parallel()
	app := fastapi.New()
	fastapi.Get(app, "/", homepage, fastapi.Name("homepage"))
	app.AddMiddleware(middleware.AuthenticationMiddleware(middleware.AuthenticationBackendFunc(
		func(context.Context, *fastapi.Request) (*middleware.Authentication, error) {
			return nil, errors.New("database is down: password=hunter2")
		})))
	r := fastapitest.New(t, app, fastapitest.RaiseServerExceptions(false)).Get("/").AssertStatus(500)
	if strings.Contains(r.Text(), "hunter2") {
		t.Errorf("the failure was shown to the client: %q", r.Text())
	}
}

// An AuthenticationError that is wrapped is still one.
func TestWrappedAuthenticationError(t *testing.T) {
	t.Parallel()
	app := fastapi.New()
	fastapi.Get(app, "/", homepage, fastapi.Name("homepage"))
	app.AddMiddleware(middleware.AuthenticationMiddleware(middleware.AuthenticationBackendFunc(
		func(context.Context, *fastapi.Request) (*middleware.Authentication, error) {
			return nil, errors.Join(errors.New("context"), middleware.NewAuthenticationError("expired token"))
		})))
	fastapitest.New(t, app).Get("/").AssertStatus(400).AssertText("expired token")
}

func TestUserOfWithoutMiddleware(t *testing.T) {
	t.Parallel()
	for name, f := range map[string]func(){
		"user": func() { middleware.UserOf(httptest.NewRequest("GET", "/", nil)) },
		"auth": func() { middleware.AuthOf(httptest.NewRequest("GET", "/", nil)) },
		"has":  func() { middleware.HasRequiredScope(httptest.NewRequest("GET", "/", nil), "a") },
		"requires": func() {
			middleware.Requires([]string{"a"})(http.NotFoundHandler()).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
		},
	} {
		func() {
			defer func() {
				v := recover()
				if s, _ := v.(string); !strings.Contains(s, "AuthenticationMiddleware must be installed") {
					t.Errorf("%s: panic %v", name, v)
				}
			}()
			f()
		}()
	}
}

func TestAuthFromContext(t *testing.T) {
	t.Parallel()
	var creds *middleware.AuthCredentials
	var user middleware.User
	var ok, okNone bool
	h := middleware.AuthenticationMiddleware(basicAuth{})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		creds, user, ok = middleware.AuthFromContext(r.Context())
		_, _, okNone = middleware.AuthFromContext(context.Background())
	}))
	r := httptest.NewRequest("GET", "/", nil)
	r.SetBasicAuth("ann", "x")
	h.ServeHTTP(httptest.NewRecorder(), r)
	if !ok || okNone || user.Identity() != "ann" || len(creds.Scopes) != 1 || creds.Scopes[0] != "authenticated" {
		t.Errorf("got %v %v %v %v", creds, user, ok, okNone)
	}
	// No credentials: the default pair, as in Starlette (AuthCredentials(), UnauthenticatedUser()).
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	if !ok || user.IsAuthenticated() || user.DisplayName() != "" || user.Identity() != "" || len(creds.Scopes) != 0 {
		t.Errorf("anonymous: got %v %v", creds, user)
	}
}

func TestAuthCredentialsAreCopied(t *testing.T) {
	t.Parallel()
	scopes := []string{"a", "b"}
	c := middleware.NewAuthCredentials(scopes...)
	scopes[0] = "changed"
	if c.Scopes[0] != "a" {
		t.Error("the scopes of the credentials are shared with the caller")
	}
	if c := middleware.NewAuthCredentials(); c.Scopes == nil || len(c.Scopes) != 0 {
		t.Errorf("empty credentials: %#v", c.Scopes)
	}
}

func TestAuthenticationMiddlewarePanicsWithoutBackend(t *testing.T) {
	t.Parallel()
	defer func() {
		if recover() == nil {
			t.Error("a nil backend did not panic")
		}
	}()
	middleware.AuthenticationMiddleware(nil)
}

// Requests are authenticated one by one; under -race, with the same middleware.
func TestAuthenticationConcurrent(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, authApp())
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			if i%2 == 0 {
				c.Get("/dashboard/", fastapitest.BasicAuth("u", "p")).AssertStatus(200)
			} else {
				c.Get("/dashboard/").AssertStatus(403)
			}
		})
	}
	wg.Wait()
}

func TestSessionAndAuthenticationTogether(t *testing.T) {
	t.Parallel()
	app := fastapi.New()
	fastapi.Get(app, "/", func(_ context.Context, in sessionBody) (map[string]any, error) {
		s := sessionOf(in)
		n, _ := s.Get("visits")
		count, _ := n.(int64)
		_ = s.Set("visits", count+1)
		return map[string]any{"user": middleware.UserOf(in.Req.HTTPRequest()).DisplayName(), "visits": count + 1}, nil
	}, fastapi.Name("home"))
	app.AddMiddleware(middleware.AuthenticationMiddleware(basicAuth{}))
	app.AddMiddleware(middleware.SessionMiddleware("secret"))
	c := fastapitest.New(t, app)
	c.Get("/", fastapitest.BasicAuth("ann", "x")).AssertJSON(`{"user":"ann","visits":1}`)
	c.Get("/", fastapitest.BasicAuth("ann", "x")).AssertJSON(`{"user":"ann","visits":2}`)
}
