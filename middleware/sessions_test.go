package middleware_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
	"github.com/shibuiwilliam/fastapi-go/middleware"
)

// The tests of Starlette's tests/middleware/test_session.py, on an App.

type sessionBody struct {
	Req *fastapi.Request
}

func sessionOf(in sessionBody) *middleware.Session { return middleware.SessionOf(in.Req.HTTPRequest()) }

func viewSession(_ context.Context, in sessionBody) (map[string]any, error) {
	return map[string]any{"session": sessionOf(in).Map()}, nil
}

func updateSession(_ context.Context, in sessionBody) (map[string]any, error) {
	var data map[string]any
	if err := in.Req.JSON(&data); err != nil {
		return nil, err
	}
	s := sessionOf(in)
	if err := s.Update(data); err != nil {
		return nil, err
	}
	return map[string]any{"session": s.Map()}, nil
}

func inplaceUpdateSession(ctx context.Context, in sessionBody) (map[string]any, error) {
	return updateSession(ctx, in) // session |= data
}

func popitemSession(_ context.Context, in sessionBody) (map[string]any, error) {
	s := sessionOf(in)
	s.PopItem()
	return map[string]any{"session": s.Map()}, nil
}

func clearSession(_ context.Context, in sessionBody) (map[string]any, error) {
	s := sessionOf(in)
	s.Clear()
	return map[string]any{"session": s.Map()}, nil
}

func noSessionAccess(context.Context, none) (map[string]string, error) {
	return map[string]string{"status": "ok"}, nil
}

func newSessionApp(secret string, opts ...middleware.SessionOption) *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/view_session", viewSession, fastapi.Name("view_session"))
	fastapi.Post(app, "/update_session", updateSession, fastapi.Name("update_session"))
	fastapi.Post(app, "/inplace_update_session", inplaceUpdateSession, fastapi.Name("inplace_update_session"))
	fastapi.Post(app, "/popitem_session", popitemSession, fastapi.Name("popitem_session"))
	fastapi.Post(app, "/clear_session", clearSession, fastapi.Name("clear_session"))
	fastapi.Get(app, "/no_session", noSessionAccess, fastapi.Name("no_session"))
	app.AddMiddleware(middleware.SessionMiddleware(secret, opts...))
	return app
}

func TestSession(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newSessionApp("example"))

	c.Get("/view_session").AssertStatus(200).AssertJSON(`{"session":{}}`)

	r := c.Post("/update_session", fastapitest.JSON(map[string]any{"some": "data"})).AssertStatus(200).AssertJSON(`{"session":{"some":"data"}}`)
	// check cookie max-age
	m := regexp.MustCompile(`; Max-Age=([0-9]+);`).FindStringSubmatch(r.Header.Get("Set-Cookie"))
	if m == nil || m[1] != strconv.Itoa(14*24*3600) {
		t.Fatalf("Set-Cookie: %q", r.Header.Get("Set-Cookie"))
	}

	c.Get("/view_session").AssertJSON(`{"session":{"some":"data"}}`)
	c.Post("/clear_session").AssertJSON(`{"session":{}}`)
	c.Get("/view_session").AssertJSON(`{"session":{}}`)
}

func TestPartitionedSession(t *testing.T) {
	t.Parallel()
	for _, partitioned := range []bool{false, true} {
		app := newSessionApp("example", middleware.SessionHTTPSOnly(true), middleware.SessionSameSite(middleware.SameSiteNone), middleware.SessionPartitioned(partitioned))
		c := fastapitest.New(t, app, fastapitest.BaseURL("https://testserver"))
		has := func(r *fastapitest.Response) bool {
			for _, a := range strings.Split(r.Header.Get("Set-Cookie"), "; ") {
				if a == "partitioned" {
					return true
				}
			}
			return false
		}
		if got := has(c.Post("/update_session", fastapitest.JSON(map[string]any{"some": "data"}))); got != partitioned {
			t.Errorf("update: partitioned = %v, want %v", got, partitioned)
		}
		if got := has(c.Post("/clear_session")); got != partitioned {
			t.Errorf("clear: partitioned = %v, want %v", got, partitioned)
		}
	}
}

func TestSessionExpires(t *testing.T) {
	t.Parallel()
	app := newSessionApp("example", middleware.SessionMaxAge(-time.Second))
	c := fastapitest.New(t, app)
	r := c.Post("/update_session", fastapitest.JSON(map[string]any{"some": "data"})).AssertStatus(200).AssertJSON(`{"session":{"some":"data"}}`)
	// The jar drops an expired cookie: the value is taken from the header and sent by hand.
	m := regexp.MustCompile(`session=([^;]*);`).FindStringSubmatch(r.Header.Get("Set-Cookie"))
	if m == nil {
		t.Fatalf("Set-Cookie: %q", r.Header.Get("Set-Cookie"))
	}
	fastapitest.New(t, app).Get("/view_session", fastapitest.Cookie("session", m[1])).AssertJSON(`{"session":{}}`)
}

func TestSecureSession(t *testing.T) {
	t.Parallel()
	app := newSessionApp("example", middleware.SessionHTTPSOnly(true))
	secure := fastapitest.New(t, app, fastapitest.BaseURL("https://testserver"))
	unsecure := fastapitest.New(t, app, fastapitest.BaseURL("http://testserver"))

	unsecure.Get("/view_session").AssertJSON(`{"session":{}}`)
	unsecure.Post("/update_session", fastapitest.JSON(map[string]any{"some": "data"})).AssertJSON(`{"session":{"some":"data"}}`)
	unsecure.Get("/view_session").AssertJSON(`{"session":{}}`)

	secure.Get("/view_session").AssertJSON(`{"session":{}}`)
	secure.Post("/update_session", fastapitest.JSON(map[string]any{"some": "data"})).AssertJSON(`{"session":{"some":"data"}}`)
	secure.Get("/view_session").AssertJSON(`{"session":{"some":"data"}}`)
	secure.Post("/clear_session").AssertJSON(`{"session":{}}`)
	secure.Get("/view_session").AssertJSON(`{"session":{}}`)
}

func TestSessionCookieSubpath(t *testing.T) {
	t.Parallel()
	second := newSessionApp("example", middleware.SessionPath("/second_app"))
	app := fastapi.New()
	app.Mount("/second_app", second)
	c := fastapitest.New(t, app, fastapitest.BaseURL("http://testserver/second_app"))
	r := c.Post("/update_session", fastapitest.JSON(map[string]any{"some": "data"})).AssertStatus(200)
	m := regexp.MustCompile(`; path=(\S+);`).FindStringSubmatch(r.Header.Get("Set-Cookie"))
	if m == nil || m[1] != "/second_app" {
		t.Fatalf("Set-Cookie: %q", r.Header.Get("Set-Cookie"))
	}
}

func TestInvalidSessionCookie(t *testing.T) {
	t.Parallel()
	app := newSessionApp("example")
	fastapitest.New(t, app).Post("/update_session", fastapitest.JSON(map[string]any{"some": "data"})).AssertJSON(`{"session":{"some":"data"}}`)
	// we expect it to not raise an exception if we provide a bogus session cookie
	fastapitest.New(t, app).Get("/view_session", fastapitest.Cookie("session", "invalid")).AssertJSON(`{"session":{}}`)
}

func TestSessionCookieNoMaxAge(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newSessionApp("example", middleware.SessionNoMaxAge()))
	r := c.Post("/update_session", fastapitest.JSON(map[string]any{"some": "data"})).AssertJSON(`{"session":{"some":"data"}}`)
	if strings.Contains(r.Header.Get("Set-Cookie"), "Max-Age") {
		t.Errorf("Set-Cookie: %q", r.Header.Get("Set-Cookie"))
	}
	fastapitest.New(t, newSessionApp("example", middleware.SessionNoMaxAge())).Get("/view_session").AssertJSON(`{"session":{}}`)
}

func TestSessionZeroMaxAge(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newSessionApp("example", middleware.SessionMaxAge(0)))
	r := c.Post("/update_session", fastapitest.JSON(map[string]any{"some": "data"}))
	if !strings.Contains(r.Header.Get("Set-Cookie"), "; Max-Age=0; ") {
		t.Errorf("Set-Cookie: %q", r.Header.Get("Set-Cookie"))
	}
}

func TestDomainCookie(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newSessionApp("example", middleware.SessionDomain(".example.com")))
	r := c.Post("/update_session", fastapitest.JSON(map[string]any{"some": "data"})).AssertJSON(`{"session":{"some":"data"}}`)
	if !strings.Contains(r.Header.Get("Set-Cookie"), "domain=.example.com") {
		t.Errorf("Set-Cookie: %q", r.Header.Get("Set-Cookie"))
	}
}

func TestSetCookieOnlyOnModification(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newSessionApp("example"))
	if r := c.Post("/update_session", fastapitest.JSON(map[string]any{"some": "data"})); r.Header.Get("Set-Cookie") == "" {
		t.Error("a write sent no Set-Cookie")
	}
	// Read-only access - should NOT send Set-Cookie
	r := c.Get("/view_session").AssertJSON(`{"session":{"some":"data"}}`)
	if v := r.Header.Values("Set-Cookie"); len(v) != 0 {
		t.Errorf("a read sent %q", v)
	}
}

func TestVaryCookieOnAccess(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newSessionApp("example"))
	hasVary := func(r *fastapitest.Response) bool {
		return strings.Contains(strings.ToLower(strings.Join(r.Header.Values("Vary"), ",")), "cookie")
	}
	if !hasVary(c.Post("/update_session", fastapitest.JSON(map[string]any{"some": "data"}))) {
		t.Error("modifying the session did not add Vary: Cookie")
	}
	if !hasVary(c.Get("/view_session")) {
		t.Error("reading the session did not add Vary: Cookie")
	}
	if hasVary(c.Get("/no_session")) {
		t.Error("not using the session added Vary: Cookie")
	}
}

func TestSessionPersistsMutations(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		path string
		data map[string]any
		want string
	}{
		{"/inplace_update_session", map[string]any{"c": "3"}, `{"session":{"a":"1","b":"2","c":"3"}}`},
		{"/popitem_session", nil, `{"session":{"a":"1"}}`},
	} {
		c := fastapitest.New(t, newSessionApp("example"))
		c.Post("/update_session", fastapitest.JSON(map[string]any{"a": "1", "b": "2"})).AssertJSON(`{"session":{"a":"1","b":"2"}}`)
		if tt.data != nil {
			c.Post(tt.path, fastapitest.JSON(tt.data)).AssertJSON(tt.want)
		} else {
			c.Post(tt.path).AssertJSON(tt.want)
		}
		c.Get("/view_session").AssertJSON(tt.want)
	}
}

// --- Behavior that is specific to this implementation ---

func serveSession(t *testing.T, h http.Handler, cookie string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("GET", "/", nil)
	if cookie != "" {
		r.Header.Set("Cookie", cookie)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func setSession(k, v string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = middleware.SessionOf(r).Set(k, v)
	})
}

func TestSessionMiddlewarePanics(t *testing.T) {
	t.Parallel()
	for name, f := range map[string]func(){
		"empty secret":           func() { middleware.SessionMiddleware("") },
		"bad cookie name":        func() { middleware.SessionMiddleware("s", middleware.SessionCookieName("a b")) },
		"empty name":             func() { middleware.SessionMiddleware("s", middleware.SessionCookieName("")) },
		"name with ;":            func() { middleware.SessionMiddleware("s", middleware.SessionCookieName("a;b")) },
		"none w/o secure":        func() { middleware.SessionMiddleware("s", middleware.SessionSameSite(middleware.SameSiteNone)) },
		"partitioned w/o secure": func() { middleware.SessionMiddleware("s", middleware.SessionPartitioned(true)) },
		"bad same site":          func() { middleware.SessionMiddleware("s", middleware.SessionSameSite("Lax; x")) },
		"path with ;":            func() { middleware.SessionMiddleware("s", middleware.SessionPath("/; Domain=evil.test")) },
		"path with CRLF":         func() { middleware.SessionMiddleware("s", middleware.SessionPath("/\r\nSet-Cookie: x=y")) },
		"domain with ;":          func() { middleware.SessionMiddleware("s", middleware.SessionDomain("a.test; Secure")) },
		"domain with a sp":       func() { middleware.SessionMiddleware("s", middleware.SessionDomain("a.test b")) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s did not panic", name)
				}
			}()
			f()
		}()
	}
}

func TestSessionOfWithoutMiddleware(t *testing.T) {
	t.Parallel()
	defer func() {
		v := recover()
		if s, _ := v.(string); !strings.Contains(s, "SessionMiddleware must be installed") {
			t.Errorf("panic %v", v)
		}
	}()
	middleware.SessionOf(httptest.NewRequest("GET", "/", nil))
}

func TestSessionFromContext(t *testing.T) {
	t.Parallel()
	var ok1, ok2 bool
	h := middleware.SessionMiddleware("secret")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, ok1 = middleware.SessionFromContext(r.Context())
	}))
	w := serveSession(t, h, "")
	_, ok2 = middleware.SessionFromContext(context.Background())
	if !ok1 || ok2 {
		t.Errorf("got %v %v", ok1, ok2)
	}
	if w.Header().Get("Vary") != "Cookie" {
		t.Errorf("Vary %q", w.Header().Get("Vary"))
	}
}

// A handler that writes nothing still gets its cookie (net/http's implicit 200), and one
// that streams gets it before the first byte.
func TestSessionCookieOnImplicitAndStreamedResponses(t *testing.T) {
	t.Parallel()
	w := serveSession(t, middleware.SessionMiddleware("secret")(setSession("a", "b")), "")
	if len(w.Header().Values("Set-Cookie")) != 1 {
		t.Errorf("implicit 200: %q", w.Header())
	}
	for name, h := range map[string]http.HandlerFunc{
		"write": func(w http.ResponseWriter, r *http.Request) {
			_ = middleware.SessionOf(r).Set("a", "b")
			_, _ = w.Write([]byte("x"))
		},
		"flush": func(w http.ResponseWriter, r *http.Request) {
			_ = middleware.SessionOf(r).Set("a", "b")
			_ = http.NewResponseController(w).Flush()
		},
		"writeheader": func(w http.ResponseWriter, r *http.Request) {
			_ = middleware.SessionOf(r).Set("a", "b")
			w.WriteHeader(201)
		},
		"info-first": func(w http.ResponseWriter, r *http.Request) {
			_ = middleware.SessionOf(r).Set("a", "b")
			w.WriteHeader(103)
			w.WriteHeader(200)
		},
	} {
		w := serveSession(t, middleware.SessionMiddleware("secret")(h), "")
		if len(w.Header().Values("Set-Cookie")) != 1 {
			t.Errorf("%s: %q", name, w.Header())
		}
	}
}

// The cookie of another secret, or a modified one, is the empty session, and the session
// that is then written replaces it.
func TestSessionRejectsForgedCookies(t *testing.T) {
	t.Parallel()
	a := middleware.SessionMiddleware("secret-a")(setSession("user", "admin"))
	w := serveSession(t, a, "")
	cookie := strings.SplitN(strings.SplitN(w.Header().Get("Set-Cookie"), ";", 2)[0], "=", 2)[1]

	var seen int
	reader := func(secret string) http.Handler {
		return middleware.SessionMiddleware(secret)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			seen = middleware.SessionOf(r).Len()
		}))
	}
	serveSession(t, reader("secret-a"), "session="+cookie)
	if seen != 1 {
		t.Fatalf("the good cookie was not read: %d", seen)
	}
	for name, c := range map[string]string{
		"another secret": "session=" + cookie,
		"tampered":       "session=" + cookie[:len(cookie)-5] + otherChar(cookie[len(cookie)-5]) + cookie[len(cookie)-4:],
		"payload edited": "session=" + "eyJ1c2VyIjogInJvb3QifQ==" + cookie[strings.Index(cookie, "."):],
		"unsigned":       "session=eyJ1c2VyIjogImFkbWluIn0=",
		"empty":          "session=",
		"truncated":      "session=" + cookie[:10],
	} {
		seen = -1
		secret := "secret-a"
		if name == "another secret" {
			secret = "secret-b"
		}
		serveSession(t, reader(secret), c)
		if seen != 0 {
			t.Errorf("%s: the session has %d keys", name, seen)
		}
	}
}

// otherChar is a base64 character that is not c.
func otherChar(c byte) string {
	if c == 'Q' {
		return "g"
	}
	return "Q"
}

// The cookie that the session is read from is the last one of that name, over all Cookie
// headers (Starlette: request.cookies), and others are not mixed in.
func TestSessionCookieSelection(t *testing.T) {
	t.Parallel()
	w := serveSession(t, middleware.SessionMiddleware("s")(setSession("k", "v")), "")
	good := strings.SplitN(strings.SplitN(w.Header().Get("Set-Cookie"), ";", 2)[0], "=", 2)[1]
	var keys []string
	h := middleware.SessionMiddleware("s")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keys = middleware.SessionOf(r).Keys()
	}))
	serveSession(t, h, "x=1; session="+good+"; y=2")
	if len(keys) != 1 {
		t.Errorf("keys %v", keys)
	}
	serveSession(t, h, "session=bad; session="+good)
	if len(keys) != 1 {
		t.Errorf("the last cookie of the name did not win: %v", keys)
	}
	serveSession(t, h, "session="+good+"; session=bad")
	if len(keys) != 0 {
		t.Errorf("the last cookie of the name did not win: %v", keys)
	}
	serveSession(t, h, "xsession="+good+"; Session="+good)
	if len(keys) != 0 {
		t.Errorf("another name was taken for the session: %v", keys)
	}
}

// A WebSocket handshake can read the session and is never given a Set-Cookie.
func TestSessionWebSocketHandshake(t *testing.T) {
	t.Parallel()
	var n int
	h := middleware.SessionMiddleware("s")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := middleware.SessionOf(r)
		_ = s.Set("a", "b")
		n = s.Len()
		w.WriteHeader(http.StatusSwitchingProtocols)
	}))
	r := httptest.NewRequest("GET", "/ws", nil)
	r.Header.Set("Upgrade", "websocket")
	r.Header.Set("Connection", "Upgrade")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if n != 1 || len(w.Header().Values("Set-Cookie")) != 0 || len(w.Header().Values("Vary")) != 0 {
		t.Errorf("n=%d headers %v", n, w.Header())
	}
}

// The session of one request is never the one of another, and a request that does not use it does not
// load it.
func TestSessionIsPerRequestAndLazy(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	seen := map[*middleware.Session]bool{}
	h := middleware.SessionMiddleware("s")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := middleware.SessionOf(r)
		mu.Lock()
		seen[s] = true
		mu.Unlock()
	}))
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() { serveSession(t, h, "session=junk") })
	}
	wg.Wait()
	if len(seen) != 20 {
		t.Errorf("%d sessions for 20 requests", len(seen))
	}
}

// Under -race: a handler that uses the session from several goroutines while the response starts.
func TestSessionConcurrentUse(t *testing.T) {
	t.Parallel()
	h := middleware.SessionMiddleware("s")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := middleware.SessionOf(r)
		var wg sync.WaitGroup
		for i := range 8 {
			wg.Go(func() {
				_ = s.Set("k"+strconv.Itoa(i), i)
				s.Get("k0")
				_ = s.Keys()
				_ = s.Map()
				_, _ = s.MarshalJSON()
			})
		}
		wg.Wait()
		_, _ = w.Write([]byte("ok"))
	}))
	w := serveSession(t, h, "")
	if len(w.Header().Values("Set-Cookie")) != 1 {
		t.Errorf("headers %v", w.Header())
	}
}

// What a value turns into when it is stored, and what is refused.
func TestSessionValues(t *testing.T) {
	t.Parallel()
	type user struct {
		Name string `json:"name"`
		Age  int    `json:"age"`
	}
	var got map[string]any
	var errs []error
	h := middleware.SessionMiddleware("s")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := middleware.SessionOf(r)
		for k, v := range map[string]any{
			"int": 3, "uint8": uint8(7), "f": 1.5, "whole": 2.0, "str": "x", "nil": nil, "bool": true,
			"struct": user{"ann", 30}, "strs": []string{"a", "b"}, "map": map[string]int{"z": 1},
		} {
			if err := s.Set(k, v); err != nil {
				errs = append(errs, err)
			}
		}
		for _, bad := range []any{make(chan int), func() {}, 1.0 / zero(), map[string]any{"c": make(chan int)}} {
			if err := s.Set("bad", bad); err == nil {
				t.Errorf("%T was stored", bad)
			}
		}
		if _, ok := s.Get("bad"); ok {
			t.Error("a refused value was stored")
		}
		got = s.Map()
	}))
	serveSession(t, h, "")
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	checks := map[string]any{
		"int": int64(3), "uint8": int64(7), "f": 1.5, "whole": 2.0, "str": "x", "nil": nil, "bool": true,
	}
	for k, want := range checks {
		if got[k] != want {
			t.Errorf("%s = %#v, want %#v", k, got[k], want)
		}
	}
	if m, _ := got["struct"].(map[string]any); m["name"] != "ann" || m["age"] != int64(30) {
		t.Errorf("struct = %#v", got["struct"])
	}
	if l, _ := got["strs"].([]any); len(l) != 2 || l[0] != "a" {
		t.Errorf("strs = %#v", got["strs"])
	}
}

func zero() float64 { return 0 }

// A value that is read back is the session's own, and one that was passed in is a copy.
func TestSessionValuesAreCopies(t *testing.T) {
	t.Parallel()
	h := middleware.SessionMiddleware("s")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := middleware.SessionOf(r)
		in := map[string]any{"a": []any{"x"}}
		_ = s.Set("m", in)
		in["a"].([]any)[0] = "changed"
		v, _ := s.Get("m")
		if v.(map[string]any)["a"].([]any)[0] != "x" {
			t.Error("the value that was passed in is shared with the session")
		}
	}))
	serveSession(t, h, "")
}

func TestSessionOrderAndMethods(t *testing.T) {
	t.Parallel()
	h := middleware.SessionMiddleware("s")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := middleware.SessionOf(r)
		_ = s.Set("b", 1)
		_ = s.Set("a", 2)
		_ = s.Set("b", 3) // keeps its place
		if k := strings.Join(s.Keys(), ","); k != "b,a" {
			t.Errorf("keys %s", k)
		}
		if k, v, ok := s.PopItem(); k != "a" || v != int64(2) || !ok {
			t.Errorf("popitem %s %v %v", k, v, ok)
		}
		if _, ok := s.Pop("zzz"); ok {
			t.Error("popped a key that is not there")
		}
		if s.Delete("zzz") {
			t.Error("deleted a key that is not there")
		}
		if v, _ := s.SetDefault("b", 99); v != int64(3) {
			t.Errorf("setdefault %v", v)
		}
		if v, _ := s.SetDefault("n", "d"); v != "d" {
			t.Errorf("setdefault %v", v)
		}
		b, _ := s.MarshalJSON()
		if string(b) != `{"b":3,"n":"d"}` {
			t.Errorf("json %s", b)
		}
		var keys []string
		for k := range s.All() {
			keys = append(keys, k)
		}
		if strings.Join(keys, ",") != "b,n" {
			t.Errorf("all %v", keys)
		}
	}))
	serveSession(t, h, "")
}

// The session cookie of an empty cookie value or an expired session: the cleared session of a valid cookie
// deletes it, the one of an invalid cookie sends nothing.
func TestSessionClearedOnlyDeletesAValidCookie(t *testing.T) {
	t.Parallel()
	clearer := middleware.SessionMiddleware("s")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		middleware.SessionOf(r).Clear()
	}))
	if v := serveSession(t, clearer, "session=junk").Header().Values("Set-Cookie"); len(v) != 0 {
		t.Errorf("an invalid cookie was answered with %q", v)
	}
	w := serveSession(t, middleware.SessionMiddleware("s")(setSession("a", "b")), "")
	good := strings.SplitN(strings.SplitN(w.Header().Get("Set-Cookie"), ";", 2)[0], "=", 2)[1]
	v := serveSession(t, clearer, "session="+good).Header().Values("Set-Cookie")
	if len(v) != 1 || !strings.HasPrefix(v[0], "session=null; path=/; expires=Thu, 01 Jan 1970 00:00:00 GMT; httponly; samesite=lax") {
		t.Errorf("got %q", v)
	}
}

// The cookie is replaced when the handler sends its own Set-Cookie, which is kept.
func TestSessionKeepsOtherSetCookie(t *testing.T) {
	t.Parallel()
	h := middleware.SessionMiddleware("s")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "other", Value: "1"})
		_ = middleware.SessionOf(r).Set("a", "b")
	}))
	v := serveSession(t, h, "").Header().Values("Set-Cookie")
	if len(v) != 2 || !strings.HasPrefix(v[0], "other=1") || !strings.HasPrefix(v[1], "session=") {
		t.Errorf("got %q", v)
	}
}

// Vary of the handler is extended, as MutableHeaders.add_vary_header does.
func TestSessionVaryIsExtended(t *testing.T) {
	t.Parallel()
	h := middleware.SessionMiddleware("s")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Vary", "Accept-Encoding")
		middleware.SessionOf(r)
	}))
	if got := serveSession(t, h, "").Header().Get("Vary"); got != "Accept-Encoding, Cookie" {
		t.Errorf("Vary %q", got)
	}
}

// The combinations that browsers drop are accepted once Secure is on.
func TestSessionSecureCombinations(t *testing.T) {
	t.Parallel()
	middleware.SessionMiddleware("s", middleware.SessionSameSite(middleware.SameSiteNone), middleware.SessionHTTPSOnly(true))
	middleware.SessionMiddleware("s", middleware.SessionPartitioned(true), middleware.SessionHTTPSOnly(true))
	middleware.SessionMiddleware("s", middleware.SessionSameSite(middleware.SameSiteStrict), middleware.SessionPartitioned(false))
}
