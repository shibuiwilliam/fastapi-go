package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/middleware"
)

func corsAll() func(http.Handler) http.Handler {
	return middleware.CORS(middleware.CORSAllowOrigins("https://example.org"), middleware.CORSAllowCredentials(true))
}

func gzipDefault() func(http.Handler) http.Handler {
	return middleware.GZip(middleware.GZipMinimumSize(0))
}

func okHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("Homepage"))
	})
}

func do(h http.Handler, method string, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/", nil)
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Add(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func preflight(h http.Handler, origin, method string, extra ...string) *httptest.ResponseRecorder {
	hs := []string{"Origin", origin, "Access-Control-Request-Method", method}
	return do(h, "OPTIONS", append(hs, extra...)...)
}

// test_cors_allow_origin_regex_fullmatch: the expression must match the whole origin.
func TestCORSOriginRegexFullMatch(t *testing.T) {
	h := middleware.CORS(middleware.CORSAllowOriginRegex(`https://.*\.example.org`))(okHandler())
	for origin, allowed := range map[string]bool{
		"https://subdomain.example.org":               true,
		"https://subdomain.example.org.hacker.com":    false,
		"xhttps://subdomain.example.org":              false,
		"https://subdomain.example.org\n":             false,
		"https://a.example.org/https://b.example.org": true, // the .* is greedy: allowed by the expression, as it is by Python's
	} {
		got := do(h, "GET", "Origin", origin).Header().Get("Access-Control-Allow-Origin") != ""
		if got != allowed {
			t.Errorf("origin %q: allowed = %v, want %v", origin, got, allowed)
		}
	}
	// An alternation is matched as a whole too: "a|ab" fullmatches "ab".
	h = middleware.CORS(middleware.CORSAllowOriginRegex(`https://a|https://ab`))(okHandler())
	for _, origin := range []string{"https://a", "https://ab"} {
		if do(h, "GET", "Origin", origin).Header().Get("Access-Control-Allow-Origin") != origin {
			t.Errorf("%q not allowed by an alternation", origin)
		}
	}
	if do(h, "GET", "Origin", "https://abc").Header().Get("Access-Control-Allow-Origin") != "" {
		t.Error("https://abc allowed")
	}
	// Inline flags and anchors of the user's expression stay inside.
	h = middleware.CORS(middleware.CORSAllowOriginRegex(`(?i)https://EXAMPLE\.org$`))(okHandler())
	if do(h, "GET", "Origin", "https://example.ORG").Header().Get("Access-Control-Allow-Origin") == "" {
		t.Error("(?i) not applied")
	}
}

func TestCORSBadRegexPanics(t *testing.T) {
	// "a)|(b" compiles once it is wrapped in "^(?:...)$", but not as it is given (Python: re.error).
	for _, re := range []string{`(`, `(?=x)`, `(a)\1`, `[`, `a)|(b`, `)`, `a)(b`} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("CORSAllowOriginRegex(%q) did not panic", re)
				}
			}()
			middleware.CORS(middleware.CORSAllowOriginRegex(re))
		}()
	}
}

// An expression that takes exponential time in a backtracking engine takes linear time here,
// and an origin as long as a header can be does not slow the middleware down.
func TestCORSRegexNoReDoS(t *testing.T) {
	h := middleware.CORS(middleware.CORSAllowOriginRegex(`(a+)+$`))(okHandler())
	origin := strings.Repeat("a", 60000) + "!"
	start := time.Now()
	if do(h, "GET", "Origin", origin).Header().Get("Access-Control-Allow-Origin") != "" {
		t.Error("allowed")
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %v", d)
	}
}

// With credentials, "*" is never answered; the origin is, and Vary says so.
func TestCORSCredentialsNeverWildcard(t *testing.T) {
	h := middleware.CORS(middleware.CORSAllowOrigins("*"), middleware.CORSAllowCredentials(true),
		middleware.CORSAllowMethods("*"), middleware.CORSAllowHeaders("*"))(okHandler())
	for _, rec := range []*httptest.ResponseRecorder{
		do(h, "GET", "Origin", "https://a.example"),
		preflight(h, "https://a.example", "PUT", "Access-Control-Request-Headers", "X-A"),
	} {
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "https://a.example" {
			t.Errorf("Access-Control-Allow-Origin = %q", got)
		}
		if !strings.Contains(rec.Header().Get("Vary"), "Origin") {
			t.Errorf("Vary = %q", rec.Header().Get("Vary"))
		}
		if rec.Header().Get("Access-Control-Allow-Credentials") != "true" {
			t.Errorf("no credentials header: %v", rec.Header())
		}
	}
	// The "null" origin is an origin like any other: allowed by "*" and by being listed.
	if got := do(h, "GET", "Origin", "null").Header().Get("Access-Control-Allow-Origin"); got != "null" {
		t.Errorf("null origin: %q", got)
	}
	h = middleware.CORS(middleware.CORSAllowOrigins("https://example.org"))(okHandler())
	if got := do(h, "GET", "Origin", "null").Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("null origin allowed by a list without it: %q", got)
	}
}

// A request header value that carries a control character (the net/http server cannot deliver
// one, but a handler can be called directly) is not copied into the response.
func TestCORSNoHeaderInjection(t *testing.T) {
	h := middleware.CORS(middleware.CORSAllowOrigins("*"), middleware.CORSAllowCredentials(true), middleware.CORSAllowHeaders("*"))(okHandler())
	evil := "https://a.example\r\nSet-Cookie: x=1"
	rec := do(h, "GET", "Origin", evil)
	if v := rec.Header().Get("Access-Control-Allow-Origin"); v != "" {
		t.Errorf("reflected %q", v)
	}
	if rec.Header().Get("Set-Cookie") != "" {
		t.Error("injected a header")
	}
	rec = preflight(h, "https://a.example", "GET", "Access-Control-Request-Headers", "x-a\r\nSet-Cookie: y=1")
	if rec.Code != 400 || rec.Body.String() != "Disallowed CORS headers" {
		t.Errorf("preflight: %d %q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Set-Cookie") != "" || strings.ContainsAny(rec.Header().Get("Access-Control-Allow-Headers"), "\r\n") {
		t.Errorf("injected: %v", rec.Header())
	}
	rec = preflight(h, evil, "GET")
	if rec.Code != 400 || strings.ContainsAny(rec.Header().Get("Access-Control-Allow-Origin"), "\r\n") {
		t.Errorf("origin in preflight: %d %v", rec.Code, rec.Header())
	}
}

// The preflight request is answered by the middleware without a call to what is inside,
// whatever Access-Control-Request-Headers is (a header of the size of the limit of net/http
// is linear work).
func TestCORSPreflightBigHeader(t *testing.T) {
	called := false
	inner := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true })
	big := strings.Repeat("x-a, ", 200000)
	for _, allowAll := range []bool{false, true} {
		var opts []middleware.CORSOption
		opts = append(opts, middleware.CORSAllowOrigins("*"))
		if allowAll {
			opts = append(opts, middleware.CORSAllowHeaders("*"))
		}
		rec := preflight(middleware.CORS(opts...)(inner), "https://a", "GET", "Access-Control-Request-Headers", big)
		if called {
			t.Fatal("the handler was called for a preflight")
		}
		if allowAll && rec.Code != 200 || !allowAll && rec.Code != 400 {
			t.Errorf("allowAll=%v: status %d", allowAll, rec.Code)
		}
	}
}

// The headers of a response are not shared between requests: the static values are, but
// changing a response header (Add, Set, Del) cannot change what the next response gets.
func TestCORSNoStateBetweenRequests(t *testing.T) {
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Accept-Encoding")
		w.WriteHeader(200)
	})
	// An outer layer that edits the headers when the response starts, after ours did.
	outer := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(&lateEditor{ResponseWriter: w}, r)
		})
	}
	h := outer(middleware.CORS(middleware.CORSAllowOrigins("https://example.org"), middleware.CORSExposeHeaders("X-One"))(inner))
	for range 3 {
		rec := do(h, "GET", "Origin", "https://example.org")
		if got := rec.Header().Values("Access-Control-Expose-Headers"); len(got) != 2 || got[0] != "X-One" || got[1] != "X-Late" {
			t.Fatalf("Expose-Headers = %q", got)
		}
		if got := rec.Header().Values("Vary"); len(got) != 1 || got[0] != "Accept-Encoding, Origin" {
			t.Fatalf("Vary = %q", got)
		}
	}
	// A preflight response's headers are the middleware's, so adding to or deleting one
	// (what net/http's Header methods do) leaves the next intact.
	h = middleware.CORS(middleware.CORSAllowOrigins("*"))(inner)
	first := preflight(h, "https://a", "GET")
	first.Header().Add("Vary", "Mutated")
	first.Header().Add("Access-Control-Max-Age", "0")
	first.Header().Del("Access-Control-Allow-Methods")
	second := preflight(h, "https://a", "GET")
	if second.Header().Get("Access-Control-Max-Age") != "600" || len(second.Header().Values("Vary")) != 1 {
		t.Errorf("state leaked: %v", second.Header())
	}
}

type lateEditor struct{ http.ResponseWriter }

func (l *lateEditor) WriteHeader(code int) {
	l.Header().Add("Access-Control-Expose-Headers", "X-Late")
	l.ResponseWriter.WriteHeader(code)
}

// Interim responses (early hints) go through without CORS headers; the final one has them.
func TestCORSInterimResponse(t *testing.T) {
	var interim http.Header
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Link", "</style.css>; rel=preload")
		w.WriteHeader(http.StatusEarlyHints)
		w.WriteHeader(200)
	})
	rec := newRecorder()
	trace := &interimRecorder{recorder: rec, onInterim: func(h http.Header) { interim = h.Clone() }}
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Origin", "https://example.org")
	corsAll()(inner).ServeHTTP(trace, req)
	if interim.Get("Access-Control-Allow-Origin") != "" || interim.Get("Vary") != "" {
		t.Errorf("the early hints have CORS headers: %v", interim)
	}
	if rec.snap.Get("Access-Control-Allow-Origin") != "https://example.org" {
		t.Errorf("the response has none: %v", rec.snap)
	}
}

type interimRecorder struct {
	*recorder
	onInterim func(http.Header)
}

func (r *interimRecorder) WriteHeader(code int) {
	if code >= 100 && code < 200 && code != 101 {
		r.onInterim(r.Header())
		return
	}
	r.recorder.WriteHeader(code)
}

// A WebSocket handshake is not touched.
func TestCORSWebSocketUntouched(t *testing.T) {
	var seen http.ResponseWriter
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { seen = w })
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Origin", "https://example.org")
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Connection", "keep-alive, Upgrade")
	corsAll()(inner).ServeHTTP(rec, req)
	if seen != http.ResponseWriter(rec) {
		t.Error("a WebSocket handshake got a wrapped writer")
	}
}

func TestCORSConcurrent(t *testing.T) {
	h := middleware.CORS(middleware.CORSAllowOrigins("https://a.example", "https://b.example"), middleware.CORSExposeHeaders("X"))(okHandler())
	var wg sync.WaitGroup
	for i := range 64 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			origin := []string{"https://a.example", "https://b.example", "https://c.example"}[i%3]
			for range 200 {
				rec := do(h, "GET", "Origin", origin)
				if got := rec.Header().Get("Access-Control-Allow-Origin"); (got == origin) != (i%3 != 2) || (got != "" && got != origin) {
					t.Errorf("origin %s got %q", origin, got)
					return
				}
				pre := preflight(h, origin, "GET")
				if (pre.Code == 200) != (i%3 != 2) {
					t.Errorf("preflight %s: %d", origin, pre.Code)
					return
				}
			}
		}()
	}
	wg.Wait()
}

// A handler that returns without writing, or only writes the status, or only flushes, still
// gets the CORS headers on the response (Starlette always sends http.response.start).
func TestCORSNothingWritten(t *testing.T) {
	for name, inner := range map[string]http.HandlerFunc{
		"nothing":      func(http.ResponseWriter, *http.Request) {},
		"status only":  func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) },
		"flush only":   func(w http.ResponseWriter, r *http.Request) { _ = http.NewResponseController(w).Flush() },
		"empty write":  func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(nil) },
		"implicit 200": func(w http.ResponseWriter, r *http.Request) { w.Header().Set("X-A", "b") },
	} {
		h := middleware.CORS(middleware.CORSAllowOrigins("https://example.org"))(inner)
		rec := newRecorder()
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("Origin", "https://example.org")
		h.ServeHTTP(rec, req)
		// The recorder is net/http without its implicit 200: what is in the map at the end is
		// what the client gets.
		got := rec.header
		if rec.snap != nil {
			got = rec.snap
		}
		if got.Get("Access-Control-Allow-Origin") != "https://example.org" || got.Get("Vary") != "Origin" {
			t.Errorf("%s: headers %v", name, got)
		}
	}
	// A panic is not answered by the middleware: the layer outside does.
	h := middleware.CORS(middleware.CORSAllowOrigins("*"))(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }))
	rec := newRecorder()
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Origin", "https://example.org")
	func() {
		defer func() { _ = recover() }()
		h.ServeHTTP(rec, req)
	}()
	if rec.header.Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("headers after a panic: %v", rec.header)
	}
}
