package middleware_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
	"github.com/shibuiwilliam/fastapi-go/middleware"
)

func homeApp(mws ...fastapi.Middleware) *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/", func(context.Context, none) (map[string]string, error) {
		return map[string]string{"message": "Hello World"}, nil
	}, fastapi.Name("main"))
	for _, mw := range mws {
		app.AddMiddleware(mw)
	}
	return app
}

// test_trusted_host_middleware and docs_src/advanced_middleware/tutorial002.py.
func TestTrustedHostTutorial(t *testing.T) {
	app := homeApp(middleware.TrustedHost([]string{"example.com", "*.example.com"}))
	for base, status := range map[string]int{
		"http://example.com":           200,
		"http://subdomain.example.com": 200,
		"http://invalidhost":           400,
		"http://example.org":           400,
	} {
		fastapitest.New(t, app, fastapitest.BaseURL(base)).Get("/").AssertStatus(status)
	}
	fastapitest.New(t, app, fastapitest.BaseURL("http://evil.test")).Get("/").
		AssertStatus(400).AssertText("Invalid host header").AssertHeader("Content-Type", "text/plain; charset=utf-8")
}

func TestTrustedHostWWWRedirect(t *testing.T) {
	app := homeApp(middleware.TrustedHost([]string{"www.example.com"}))
	c := fastapitest.New(t, app, fastapitest.BaseURL("https://example.com"))
	r := c.Get("/?a=1", fastapitest.FollowRedirects(false)).AssertStatus(307).
		AssertHeader("Location", "https://www.example.com/?a=1")
	if r.Header.Get("Content-Length") != "0" {
		t.Errorf("headers %v", r.Header)
	}
	// test_www_redirect: followed.
	c.Get("/").AssertStatus(200).AssertJSON(`{"message":"Hello World"}`)

	app = homeApp(middleware.TrustedHost([]string{"www.example.com"}, middleware.TrustedHostWWWRedirect(false)))
	fastapitest.New(t, app, fastapitest.BaseURL("https://example.com")).Get("/").AssertStatus(400)
}

// test_trusted_host_middleware_ipv6: the Host headers that are valid and those that are not.
func TestTrustedHostHostSyntax(t *testing.T) {
	h := middleware.TrustedHost([]string{"[::1]", "[v1.foo]", "api_service", "*.example.com"})(okHandler())
	for host, status := range map[string]int{
		"[::1]": 200, "[::1]:8000": 200, "[v1.foo]": 200, "[:::]": 400, "[::ffff:999.999.999.999]": 400,
		"[2001:db8::1]": 400, "[::1": 400, "[::1]evil.example.com": 400, "[::1]@attacker": 400, "[::1].": 400,
		"[::1]:evil": 400, "[::1]:": 400, "api_service": 200, "api_service:000080": 200, "api_service:65535": 200,
		"api_service:65536": 400, "api_service:100000": 400, "api_service:8000": 200, "api_service/evil": 400,
		"api_service?evil": 400, "api_service#evil": 400, "api_service@attacker": 400, "api service": 400,
		"[::1]:65536": 400, "": 400,
		// The case does not matter; a subdomain of a wildcard does; the apex does not.
		"API_SERVICE": 200, "a.EXAMPLE.com": 200, "example.com": 400,
		// Bytes that are not ASCII are not host names, whatever a Unicode folding makes of them
		// (the Kelvin sign is a "k" to a case-insensitive regular expression).
		"api_servi\xc3\xa7e": 400, "\xe2\x84\xaa.example.com": 400,
	} {
		req := httptest.NewRequest("GET", "/", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Errorf("Host %q: status %d, want %d", host, rec.Code, status)
		}
	}
}

func TestTrustedHostPatternRules(t *testing.T) {
	for _, bad := range []string{"a*.example.com", "*example.com", "ex*ample", "*.*", "**"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("TrustedHost(%q) did not panic", bad)
				}
			}()
			middleware.TrustedHost([]string{bad})
		}()
	}
	// An empty or nil list is a mistake (an empty setting read from the environment), not
	// "allow everything": it panics, and []string{"*"} says it.
	for name, hosts := range map[string][]string{"nil": nil, "empty": {}} {
		func() {
			defer func() {
				v, _ := recover().(string)
				if !strings.Contains(v, `pass []string{"*"}`) {
					t.Errorf("%s list: recovered %q", name, v)
				}
			}()
			middleware.TrustedHost(hosts)
		}()
	}
	req := httptest.NewRequest("GET", "/", nil)
	req.Host = "anything.example"
	rec0 := httptest.NewRecorder()
	middleware.TrustedHost([]string{"*"})(okHandler()).ServeHTTP(rec0, req)
	if rec0.Code != 200 {
		t.Errorf("explicit *: %d", rec0.Code)
	}
	// "*" lets even a Host header that is not valid through, as Starlette's allow_any does.
	req.Host = "bad host"
	rec := httptest.NewRecorder()
	middleware.TrustedHost([]string{"example.com", "*"})(okHandler()).ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Errorf("allow any: %d", rec.Code)
	}
}

// Only Host counts: X-Forwarded-Host (what a proxy sets, and a client can) is not trusted.
func TestTrustedHostIgnoresForwardedHost(t *testing.T) {
	h := middleware.TrustedHost([]string{"example.com"})(okHandler())
	for _, name := range []string{"X-Forwarded-Host", "Forwarded", "X-Host", "X-Original-Host"} {
		req := httptest.NewRequest("GET", "/", nil)
		req.Host = "evil.example"
		req.Header.Set(name, "example.com")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 400 {
			t.Errorf("%s: status %d", name, rec.Code)
		}
	}
}

// A WebSocket handshake is checked as well, and the redirect keeps the ws scheme.
func TestTrustedHostWebSocket(t *testing.T) {
	h := middleware.TrustedHost([]string{"www.example.com"})(okHandler())
	for host, want := range map[string]int{"www.example.com": 200, "example.com": 307, "evil.test": 400} {
		req := httptest.NewRequest("GET", "/chat?room=1", nil)
		req.Host = host
		req.Header.Set("Upgrade", "websocket")
		req.Header.Set("Connection", "Upgrade")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("%s: %d, want %d", host, rec.Code, want)
		}
		if want == 307 && rec.Header().Get("Location") != "ws://www.example.com/chat?room=1" {
			t.Errorf("Location = %q", rec.Header().Get("Location"))
		}
	}
}

// test_https_redirect_middleware and docs_src/advanced_middleware/tutorial001.py.
func TestHTTPSRedirectTutorial(t *testing.T) {
	app := homeApp(middleware.HTTPSRedirect())
	fastapitest.New(t, app, fastapitest.BaseURL("https://testserver")).Get("/").AssertStatus(200)
	for base, want := range map[string]string{
		"http://testserver":     "https://testserver/",
		"http://testserver:80":  "https://testserver/",
		"http://testserver:443": "https://testserver/",
		"http://testserver:123": "https://testserver:123/",
		"http://[::1]":          "https://[::1]/",
	} {
		fastapitest.New(t, app, fastapitest.BaseURL(base)).Get("/", fastapitest.FollowRedirects(false)).
			AssertStatus(307).AssertHeader("Location", want)
	}
}

// The edge cases of test_https_redirect_middleware: a Host that is not valid falls back to the
// address of the server; without that, 400.
func TestHTTPSRedirectInvalidHost(t *testing.T) {
	h := middleware.HTTPSRedirect()(okHandler())
	for _, host := range []string{"testserver:65536", "[:::]", ""} {
		req := httptest.NewRequest("GET", "/", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 400 || rec.Body.String() != "Invalid host header" {
			t.Errorf("Host %q: %d %q", host, rec.Code, rec.Body.String())
		}
	}
}

// Starlette loses the brackets of "[::1]:80" ("https://::1/"); here they stay.
func TestHTTPSRedirectIPv6Brackets(t *testing.T) {
	h := middleware.HTTPSRedirect()(okHandler())
	for host, want := range map[string]string{"[::1]:80": "https://[::1]/", "[::1]:443": "https://[::1]/", "[::1]:8000": "https://[::1]:8000/", "[::1]": "https://[::1]/"} {
		req := httptest.NewRequest("GET", "/", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Header().Get("Location") != want {
			t.Errorf("Host %q: Location %q, want %q", host, rec.Header().Get("Location"), want)
		}
	}
}

func TestHTTPSRedirectWebSocketAndMethods(t *testing.T) {
	h := middleware.HTTPSRedirect()(okHandler())
	req := httptest.NewRequest("GET", "/ws?a=b", nil)
	req.Host = "example.com"
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Connection", "Upgrade")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 307 || rec.Header().Get("Location") != "wss://example.com/ws?a=b" {
		t.Errorf("ws: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	// 307 keeps the method: it is the same for a POST, and X-Forwarded-Proto is not read.
	req = httptest.NewRequest("POST", "/p", strings.NewReader("x"))
	req.Host = "example.com"
	req.Header.Set("X-Forwarded-Proto", "https")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 307 {
		t.Errorf("POST: %d", rec.Code)
	}
	// A TLS request passes.
	req = httptest.NewRequest("GET", "https://example.com/", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("https: %d", rec.Code)
	}
}
