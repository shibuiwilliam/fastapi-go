package core

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
)

// Expectations come from starlette/middleware/errors.py (ServerErrorMiddleware),
// FastAPI.build_middleware_stack and Starlette.add_middleware.

// terminal returns a middleware that ignores next and serves h, so a test can
// stand in for the router.
func terminal(h http.HandlerFunc) Middleware {
	return func(http.Handler) http.Handler { return h }
}

func do(a *App, method, target string, hdr ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, req)
	return rec
}

// reporting installs a Reporter on the request context, collecting errors.
type collector struct {
	mu   sync.Mutex
	errs []error
}

func (c *collector) report(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.errs = append(c.errs, err)
}

func (c *collector) wrap() Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(srverr.WithReporter(r.Context(), c.report)))
		})
	}
}

// serve runs h behind the reporter so that the test sees reported errors. The
// reporter middleware must be outermost, but user middleware is inside the
// server-error layer, so the collector is injected by wrapping the app.
func serveWithReporter(a *App, c *collector, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req = req.WithContext(srverr.WithReporter(req.Context(), c.report))
	a.ServeHTTP(rec, req)
	return rec
}

func TestNotFoundPlaceholder(t *testing.T) {
	t.Parallel()
	rec := do(New(), "GET", "/nothing")
	if rec.Code != 404 {
		t.Fatalf("status = %d", rec.Code)
	}
	if rec.Body.String() != `{"detail":"Not Found"}` {
		t.Fatalf("body = %q", rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q", ct)
	}
	if cl := rec.Header().Get("Content-Length"); cl != "22" {
		t.Fatalf("Content-Length = %q", cl)
	}
}

func TestMiddlewareOrderLastAddedIsOutermost(t *testing.T) {
	t.Parallel()
	var order []string
	mw := func(name string) Middleware {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				order = append(order, name+":in")
				next.ServeHTTP(w, r)
				order = append(order, name+":out")
			})
		}
	}
	a := New()
	a.AddMiddleware(mw("first"))
	a.AddMiddleware(mw("second"))
	a.AddMiddleware(mw("third"))
	do(a, "GET", "/")
	want := []string{"third:in", "second:in", "first:in", "first:out", "second:out", "third:out"}
	if strings.Join(order, ",") != strings.Join(want, ",") {
		t.Fatalf("order = %v, want %v", order, want)
	}
}

func TestConnInfoInstalled(t *testing.T) {
	t.Parallel()
	a := New(MaxFormFields(5), MaxFormFiles(6), MaxFormPartSize(7))
	var got *conninfo.Info
	var req *Request
	a.AddMiddleware(terminal(func(w http.ResponseWriter, r *http.Request) {
		got = conninfo.Of(r)
		req = NewRequest(r)
	}))
	do(a, "GET", "/")
	if got == nil {
		t.Fatal("no conninfo.Info in the request context")
	}
	if req.App() != a {
		t.Fatal("Request.App() is not the app")
	}
	if got.FormLimits != (conninfo.FormLimits{}).WithFields(5).WithFiles(6).WithPartSize(7) {
		t.Fatalf("formLimits = %+v", got.FormLimits)
	}
	if got.AppRootPath != "" || got.RootPath != "" {
		t.Fatalf("root paths = %q %q", got.RootPath, got.AppRootPath)
	}
}

func TestConnInfoZeroFormLimitsMeanDefaults(t *testing.T) {
	t.Parallel()
	a := New()
	var got conninfo.FormLimits
	a.AddMiddleware(terminal(func(w http.ResponseWriter, r *http.Request) { got = conninfo.Of(r).FormLimits }))
	do(a, "GET", "/")
	if got != (conninfo.FormLimits{}) {
		t.Fatalf("formLimits = %+v, want the zero value (Starlette defaults)", got)
	}
}

func TestConnInfoPerRequestStateIsShallowCopy(t *testing.T) {
	t.Parallel()
	a := New(Lifespan(func(ctx context.Context, app *App) (datastructures.State, ShutdownFunc, error) {
		return datastructures.State{"db": "pool"}, nil, nil
	}))
	var seen []*datastructures.RequestState
	var mu sync.Mutex
	a.AddMiddleware(terminal(func(w http.ResponseWriter, r *http.Request) {
		st := NewRequest(r).State()
		mu.Lock()
		seen = append(seen, st)
		mu.Unlock()
		st.Set("per-request", true)
	}))
	if err := a.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	do(a, "GET", "/")
	do(a, "GET", "/")
	if len(seen) != 2 {
		t.Fatalf("seen %d states", len(seen))
	}
	for _, st := range seen {
		if v, _ := st.Get("db"); v != "pool" {
			t.Fatalf("request state lacks the lifespan state: %v", st.Map())
		}
	}
	// Mutating one request's state leaks neither to the other nor to the lifespan state.
	seen[0].Delete("db")
	if v, _ := seen[1].Get("db"); v != "pool" {
		t.Fatal("states of two requests share a map")
	}
	if a.lifespan.state()["db"] != "pool" || len(a.lifespan.state()) != 1 {
		t.Fatalf("lifespan state was modified: %v", a.lifespan.state())
	}
}

func TestConnInfoReusesOuterOverrides(t *testing.T) {
	t.Parallel()
	a := New()
	var got *conninfo.Info
	a.AddMiddleware(terminal(func(w http.ResponseWriter, r *http.Request) { got = conninfo.Of(r) }))
	outer := &conninfo.Info{Scheme: "https", RootPath: "/api", Client: &datastructures.Address{Host: "1.2.3.4", Port: 9}}
	req := conninfo.With(httptest.NewRequest("GET", "/", nil), outer)
	a.ServeHTTP(httptest.NewRecorder(), req)
	if got == nil || got.App != a {
		t.Fatalf("conninfo.Info = %+v", got)
	}
	if got.Scheme != "https" || got.RootPath != "/api" || got.Client == nil || got.Client.Host != "1.2.3.4" {
		t.Fatalf("outer overrides lost: %+v", got)
	}
	if got.AppRootPath != "/api" {
		t.Fatalf("appRootPath = %q, want the outer rootPath", got.AppRootPath)
	}
}

func TestNestedAppKeepsOuterConnInfoIntact(t *testing.T) {
	t.Parallel()
	inner := New()
	var innerApp *App
	inner.AddMiddleware(terminal(func(w http.ResponseWriter, r *http.Request) { innerApp = NewRequest(r).App() }))
	outer := New()
	var outerAfter *App
	outer.AddMiddleware(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Starlette's Mount: the sub-application serves the same scope.
			inner.ServeHTTP(w, r)
			outerAfter = NewRequest(r).App()
		})
	})
	do(outer, "GET", "/")
	if innerApp != inner {
		t.Fatal("the mounted app must see itself as the app")
	}
	if outerAfter != outer {
		t.Fatal("the outer request's conninfo.Info was modified by the mounted app")
	}
}

func TestNestedAppMergesFormLimitsPerKey(t *testing.T) {
	t.Parallel()
	inner := New(MaxFormFiles(2))
	var got conninfo.FormLimits
	inner.AddMiddleware(terminal(func(w http.ResponseWriter, r *http.Request) { got = conninfo.Of(r).FormLimits }))
	outer := New(MaxFormFields(10), MaxFormFiles(20))
	outer.AddMiddleware(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { inner.ServeHTTP(w, r) })
	})
	do(outer, "GET", "/")
	if got.MaxFields != 10 || got.MaxFiles != 2 || got.MaxPartSize != 0 {
		t.Fatalf("formLimits = %+v, want fields from outer and files from inner", got)
	}
}

func TestServerErrorPanicIs500PlainText(t *testing.T) {
	t.Parallel()
	for _, v := range []any{"boom", errors.New("boom"), 42} {
		a := New()
		a.AddMiddleware(terminal(func(w http.ResponseWriter, r *http.Request) { panic(v) }))
		c := &collector{}
		rec := serveWithReporter(a, c, httptest.NewRequest("GET", "/", nil))
		if rec.Code != 500 || rec.Body.String() != "Internal Server Error" {
			t.Fatalf("panic(%v): %d %q", v, rec.Code, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); ct != "text/plain; charset=utf-8" {
			t.Fatalf("Content-Type = %q", ct)
		}
		if cl := rec.Header().Get("Content-Length"); cl != "21" {
			t.Fatalf("Content-Length = %q", cl)
		}
		if len(c.errs) != 1 {
			t.Fatalf("panic(%v): %d errors reported", v, len(c.errs))
		}
		var pe *srverr.PanicError
		if err, ok := v.(error); ok {
			if !errors.Is(c.errs[0], err) {
				t.Fatalf("reported %v, want the panicked error", c.errs[0])
			}
		} else if !errors.As(c.errs[0], &pe) || pe.Value != v {
			t.Fatalf("reported %v, want a PanicError for %v", c.errs[0], v)
		}
	}
}

func TestServerErrorNoReporterDoesNotPanic(t *testing.T) {
	t.Parallel()
	a := New()
	a.AddMiddleware(terminal(func(w http.ResponseWriter, r *http.Request) { panic("boom") }))
	rec := do(a, "GET", "/")
	if rec.Code != 500 {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestServerErrorAfterResponseStartedAbortsTheConnection(t *testing.T) {
	t.Parallel()
	a := New()
	a.AddMiddleware(terminal(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte("partial"))
		panic("late")
	}))
	c := &collector{}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/", nil)
	req = req.WithContext(srverr.WithReporter(req.Context(), c.report))
	var recovered any
	func() {
		defer func() { recovered = recover() }()
		a.ServeHTTP(rec, req)
	}()
	if recovered != http.ErrAbortHandler {
		t.Fatalf("recovered %v, want http.ErrAbortHandler", recovered)
	}
	if rec.Code != 200 || rec.Body.String() != "partial" {
		t.Fatalf("got %d %q, want the partial response untouched", rec.Code, rec.Body.String())
	}
	if len(c.errs) != 1 {
		t.Fatalf("%d errors reported, want 1", len(c.errs))
	}
}

// With a real server the client must see the truncated chunked response as an
// error, not as a cleanly finished 200.
func TestServerErrorAfterResponseStartedTruncatesOnTheWire(t *testing.T) {
	t.Parallel()
	a := New()
	a.AddMiddleware(terminal(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		_, _ = w.Write([]byte("data: 1\n\n"))
		w.(http.Flusher).Flush()
		panic("producer failed")
	}))
	c := &collector{}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.ServeHTTP(w, r.WithContext(srverr.WithReporter(r.Context(), c.report)))
	}))
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.Start()
	defer srv.Close()
	res, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err == nil {
		t.Fatalf("body %q read cleanly, want an unexpected EOF", body)
	}
	if string(body) != "data: 1\n\n" {
		t.Fatalf("body = %q", body)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.errs) != 1 {
		t.Fatalf("%d errors reported, want 1", len(c.errs))
	}
}

func TestServerErrorBeforeResponseDoesNotAbort(t *testing.T) {
	t.Parallel()
	a := New()
	a.AddMiddleware(terminal(func(w http.ResponseWriter, r *http.Request) { panic("early") }))
	srv := httptest.NewServer(a)
	defer srv.Close()
	res, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != 500 || string(body) != "Internal Server Error" {
		t.Fatalf("got %d %q, %v", res.StatusCode, body, err)
	}
}

func TestServerErrorDropsHeadersOfTheFailedResponse(t *testing.T) {
	t.Parallel()
	a := New()
	a.AddMiddleware(terminal(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Set-Cookie", "session=abc")
		h.Set("ETag", `"x"`)
		h.Set("Content-Encoding", "gzip")
		h.Set("Content-Length", "1000")
		h.Add("X-Outer", "inner-added")
		panic("boom")
	}))
	outerSet := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Outer", "kept")
			w.Header().Set("Server", "uvicorn")
			next.ServeHTTP(w, r)
		})
	}
	rec := httptest.NewRecorder()
	outerSet(a).ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 500 {
		t.Fatalf("status = %d", rec.Code)
	}
	h := rec.Header()
	for _, k := range []string{"Set-Cookie", "Etag", "Content-Encoding"} {
		if v := h.Values(k); len(v) != 0 {
			t.Errorf("%s = %v leaked into the 500", k, v)
		}
	}
	if cl := h.Get("Content-Length"); cl != "21" {
		t.Errorf("Content-Length = %q, want the 500 body's", cl)
	}
	if v := h.Values("X-Outer"); len(v) != 1 || v[0] != "kept" {
		t.Errorf("X-Outer = %v, want [kept]", v)
	}
	if h.Get("Server") != "uvicorn" {
		t.Errorf("headers set by an outer layer were dropped: %v", h)
	}
}

// fakeWriter records calls without net/http's header-state machine.
type fakeWriter struct {
	hdr    http.Header
	codes  []int
	body   strings.Builder
	closed bool
}

func (f *fakeWriter) Header() http.Header {
	if f.hdr == nil {
		f.hdr = http.Header{}
	}
	return f.hdr
}
func (f *fakeWriter) WriteHeader(c int)           { f.codes = append(f.codes, c) }
func (f *fakeWriter) Write(p []byte) (int, error) { return f.body.Write(p) }

func TestServerErrorInterimResponseDoesNotCountAsStarted(t *testing.T) {
	t.Parallel()
	a := New()
	a.AddMiddleware(terminal(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(103) // Early Hints
		panic("boom")
	}))
	fw := &fakeWriter{}
	a.ServeHTTP(fw, httptest.NewRequest("GET", "/", nil))
	if len(fw.codes) != 2 || fw.codes[0] != 103 || fw.codes[1] != 500 {
		t.Fatalf("status codes = %v, want [103 500]", fw.codes)
	}
}

func TestServerErrorSwitchingProtocolsCountsAsStarted(t *testing.T) {
	t.Parallel()
	a := New()
	a.AddMiddleware(terminal(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(101)
		panic("boom")
	}))
	fw := &fakeWriter{}
	var recovered any
	func() {
		defer func() { recovered = recover() }()
		a.ServeHTTP(fw, httptest.NewRequest("GET", "/", nil))
	}()
	if len(fw.codes) != 1 || fw.codes[0] != 101 {
		t.Fatalf("status codes = %v, want [101]", fw.codes)
	}
	if recovered != http.ErrAbortHandler {
		t.Fatalf("recovered %v, want http.ErrAbortHandler (the response had started)", recovered)
	}
}

func TestServerErrorAbortHandlerIsRepanicked(t *testing.T) {
	t.Parallel()
	a := New()
	a.AddMiddleware(terminal(func(w http.ResponseWriter, r *http.Request) { panic(http.ErrAbortHandler) }))
	c := &collector{}
	var rec *httptest.ResponseRecorder
	var recovered any
	func() {
		defer func() { recovered = recover() }()
		rec = serveWithReporter(a, c, httptest.NewRequest("GET", "/", nil))
	}()
	if recovered != http.ErrAbortHandler {
		t.Fatalf("recovered %v, want http.ErrAbortHandler", recovered)
	}
	if len(c.errs) != 0 {
		t.Fatalf("ErrAbortHandler must not be reported, got %v", c.errs)
	}
	_ = rec
}

func TestServerErrorCustomHandler(t *testing.T) {
	t.Parallel()
	a := New()
	var gotErr error
	var gotApp *App
	a.serverError = func(ctx context.Context, r *Request, err error) (responses.Responder, error) {
		gotErr, gotApp = err, r.App()
		return responses.NewJSONResponse(500, map[string]string{"message": "oops"}), nil
	}
	a.AddMiddleware(terminal(func(w http.ResponseWriter, r *http.Request) { panic(errors.New("inner")) }))
	rec := do(a, "GET", "/")
	if rec.Code != 500 || rec.Body.String() != `{"message":"oops"}` {
		t.Fatalf("got %d %q", rec.Code, rec.Body.String())
	}
	if gotErr == nil || gotErr.Error() != "inner" {
		t.Fatalf("handler error = %v", gotErr)
	}
	if gotApp != a {
		t.Fatal("handler request has no app")
	}
}

func TestServerErrorCustomHandlerFailureFallsBack(t *testing.T) {
	t.Parallel()
	for name, h := range map[string]func(context.Context, *Request, error) (responses.Responder, error){
		"error": func(context.Context, *Request, error) (responses.Responder, error) {
			return nil, errors.New("handler failed")
		},
		"nil responder": func(context.Context, *Request, error) (responses.Responder, error) { return nil, nil },
		"panic":         func(context.Context, *Request, error) (responses.Responder, error) { panic("handler panicked") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := New()
			a.serverError = h
			a.AddMiddleware(terminal(func(w http.ResponseWriter, r *http.Request) { panic("inner") }))
			c := &collector{}
			rec := serveWithReporter(a, c, httptest.NewRequest("GET", "/", nil))
			if rec.Code != 500 || rec.Body.String() != "Internal Server Error" {
				t.Fatalf("got %d %q", rec.Code, rec.Body.String())
			}
			if len(c.errs) == 0 {
				t.Fatal("nothing reported")
			}
		})
	}
}

func TestServerErrorDebugPages(t *testing.T) {
	t.Parallel()
	mk := func() *App {
		a := New(Debug(true))
		a.serverError = func(context.Context, *Request, error) (responses.Responder, error) {
			t.Error("debug mode must not call the custom handler (Starlette checks debug first)")
			return nil, nil
		}
		a.AddMiddleware(terminal(func(w http.ResponseWriter, r *http.Request) { panic("<script>boom</script>") }))
		return a
	}
	t.Run("html", func(t *testing.T) {
		t.Parallel()
		rec := do(mk(), "GET", "/", "Accept", "text/html,application/xhtml+xml")
		if rec.Code != 500 {
			t.Fatalf("status = %d", rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
			t.Fatalf("Content-Type = %q", ct)
		}
		body := rec.Body.String()
		if !strings.Contains(body, "<h1>500 Server Error</h1>") {
			t.Errorf("no heading in %q", body)
		}
		if !strings.Contains(body, "&lt;script&gt;boom&lt;/script&gt;") || strings.Contains(body, "<script>boom") {
			t.Errorf("error text is not escaped")
		}
		if !strings.Contains(body, "app_servehttp_test.go") {
			t.Errorf("stack frames missing")
		}
	})
	t.Run("plain", func(t *testing.T) {
		t.Parallel()
		rec := do(mk(), "GET", "/", "Accept", "application/json")
		if rec.Code != 500 {
			t.Fatalf("status = %d", rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "text/plain; charset=utf-8" {
			t.Fatalf("Content-Type = %q", ct)
		}
		body := rec.Body.String()
		if !strings.Contains(body, "panic: <script>boom</script>") || !strings.Contains(body, "app_servehttp_test.go") {
			t.Errorf("body = %q", body)
		}
	})
	t.Run("no accept header", func(t *testing.T) {
		t.Parallel()
		rec := do(mk(), "GET", "/")
		if ct := rec.Header().Get("Content-Type"); ct != "text/plain; charset=utf-8" {
			t.Fatalf("Content-Type = %q", ct)
		}
	})
}

// flushRecorder is an httptest.ResponseRecorder that is also a Hijacker.
type hijackWriter struct {
	*httptest.ResponseRecorder
	hijacked bool
}

func (h *hijackWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h.hijacked = true
	return nil, nil, nil
}

func TestWriterWrapperPassesThroughFlushAndHijack(t *testing.T) {
	t.Parallel()
	a := New()
	var flusher, hijacker bool
	a.AddMiddleware(terminal(func(w http.ResponseWriter, r *http.Request) {
		_, flusher = w.(http.Flusher)
		_, hijacker = w.(http.Hijacker)
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Errorf("Flush: %v", err)
		}
	}))
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if !flusher || !hijacker {
		t.Fatalf("flusher=%v hijacker=%v, want both", flusher, hijacker)
	}
	if !rec.Flushed {
		t.Fatal("Flush did not reach the underlying writer")
	}
}

func TestHijackedConnectionIsNotWrittenAfterPanic(t *testing.T) {
	t.Parallel()
	a := New()
	a.AddMiddleware(terminal(func(w http.ResponseWriter, r *http.Request) {
		if _, _, err := http.NewResponseController(w).Hijack(); err != nil {
			t.Errorf("Hijack: %v", err)
		}
		panic("after hijack")
	}))
	hw := &hijackWriter{ResponseRecorder: httptest.NewRecorder()}
	a.ServeHTTP(hw, httptest.NewRequest("GET", "/", nil))
	if !hw.hijacked {
		t.Fatal("Hijack did not reach the underlying writer")
	}
	if hw.Body.Len() != 0 || hw.Code != 200 && hw.Code != 0 {
		t.Fatalf("a response was written to a hijacked connection: %d %q", hw.Code, hw.Body.String())
	}
}

func TestWriterWrapperUnwrap(t *testing.T) {
	t.Parallel()
	a := New()
	var unwrapped http.ResponseWriter
	a.AddMiddleware(terminal(func(w http.ResponseWriter, r *http.Request) {
		if u, ok := w.(interface{ Unwrap() http.ResponseWriter }); ok {
			unwrapped = u.Unwrap()
		}
	}))
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if unwrapped != http.ResponseWriter(rec) {
		t.Fatalf("Unwrap() = %v, want the original writer", unwrapped)
	}
}

func TestServeHTTPConcurrent(t *testing.T) {
	t.Parallel()
	a := New(Lifespan(func(ctx context.Context, app *App) (datastructures.State, ShutdownFunc, error) {
		return datastructures.State{"k": "v"}, nil, nil
	}))
	a.AddMiddleware(terminal(func(w http.ResponseWriter, r *http.Request) {
		st := NewRequest(r).State()
		st.Set("n", 1)
		if v, _ := st.Get("k"); v != "v" {
			panic("lifespan state missing")
		}
		w.WriteHeader(204)
	}))
	if err := a.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 64 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := do(a, "GET", "/")
			if rec.Code != 204 {
				t.Errorf("status = %d", rec.Code)
			}
		}()
	}
	wg.Wait()
}

// plainWriter implements only http.ResponseWriter.
type plainWriter struct{ h http.Header }

func (p *plainWriter) Header() http.Header         { return p.h }
func (p *plainWriter) WriteHeader(int)             {}
func (p *plainWriter) Write(b []byte) (int, error) { return len(b), nil }

type rfWriter struct {
	plainWriter
	readFrom bool
}

func (r *rfWriter) ReadFrom(src io.Reader) (int64, error) {
	r.readFrom = true
	return io.Copy(io.Discard, src)
}

type pushWriter struct {
	plainWriter
	pushed string
}

func (p *pushWriter) Push(target string, _ *http.PushOptions) error { p.pushed = target; return nil }

func TestWriterWrapperInterfacesFollowTheWrappedWriter(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name             string
		w                http.ResponseWriter
		wantRF, wantPush bool
	}{
		{"plain", &plainWriter{h: http.Header{}}, false, false},
		{"readfrom", &rfWriter{plainWriter: plainWriter{h: http.Header{}}}, true, false},
		{"pusher", &pushWriter{plainWriter: plainWriter{h: http.Header{}}}, false, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := New()
			var rf, ps bool
			a.AddMiddleware(terminal(func(w http.ResponseWriter, r *http.Request) {
				_, rf = w.(io.ReaderFrom)
				_, ps = w.(http.Pusher)
				if f, ok := w.(io.ReaderFrom); ok {
					if _, err := f.ReadFrom(strings.NewReader("x")); err != nil {
						t.Error(err)
					}
				}
				if p, ok := w.(http.Pusher); ok {
					if err := p.Push("/style.css", nil); err != nil {
						t.Error(err)
					}
				}
			}))
			a.ServeHTTP(tc.w, httptest.NewRequest("GET", "/", nil))
			if rf != tc.wantRF || ps != tc.wantPush {
				t.Fatalf("ReaderFrom=%v Pusher=%v, want %v %v", rf, ps, tc.wantRF, tc.wantPush)
			}
			if w, ok := tc.w.(*rfWriter); ok && !w.readFrom {
				t.Error("ReadFrom was not forwarded")
			}
			if w, ok := tc.w.(*pushWriter); ok && w.pushed != "/style.css" {
				t.Error("Push was not forwarded")
			}
		})
	}
}

func TestWriterWrapperBothInterfaces(t *testing.T) {
	t.Parallel()
	a := New()
	var rf, ps bool
	a.AddMiddleware(terminal(func(w http.ResponseWriter, r *http.Request) {
		_, rf = w.(io.ReaderFrom)
		_, ps = w.(http.Pusher)
	}))
	a.ServeHTTP(&bothWriter{rfWriter{plainWriter: plainWriter{h: http.Header{}}}}, httptest.NewRequest("GET", "/", nil))
	if !rf || !ps {
		t.Fatalf("ReaderFrom=%v Pusher=%v, want both", rf, ps)
	}
}

type bothWriter struct{ rfWriter }

func (*bothWriter) Push(string, *http.PushOptions) error { return nil }

func TestFlushErrorReachesTheCaller(t *testing.T) {
	t.Parallel()
	a := New()
	var err error
	a.AddMiddleware(terminal(func(w http.ResponseWriter, r *http.Request) {
		err = http.NewResponseController(w).Flush()
	}))
	a.ServeHTTP(&plainWriter{h: http.Header{}}, httptest.NewRequest("GET", "/", nil))
	if !errors.Is(err, http.ErrNotSupported) {
		t.Fatalf("Flush() = %v, want http.ErrNotSupported", err)
	}
}

func TestFlushOnUnsupportedWriterDoesNotStartTheResponse(t *testing.T) {
	t.Parallel()
	a := New()
	a.AddMiddleware(terminal(func(w http.ResponseWriter, r *http.Request) {
		_ = http.NewResponseController(w).Flush()
		panic("boom")
	}))
	fw := &fakeWriter{}
	a.ServeHTTP(fw, httptest.NewRequest("GET", "/", nil))
	if len(fw.codes) != 1 || fw.codes[0] != 500 {
		t.Fatalf("codes = %v, want [500]", fw.codes)
	}
}

func TestFormLimitsExplicitZeroSurvivesTheStack(t *testing.T) {
	t.Parallel()
	inner := New(MaxFormFiles(0))
	var got conninfo.FormLimits
	inner.AddMiddleware(terminal(func(w http.ResponseWriter, r *http.Request) { got = conninfo.Of(r).FormLimits }))
	outer := New(MaxFormFiles(50), MaxFormFields(10))
	outer.AddMiddleware(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { inner.ServeHTTP(w, r) })
	})
	do(outer, "GET", "/")
	if !got.HasFiles() || got.MaxFiles != 0 || got.MaxFields != 10 {
		t.Fatalf("formLimits = %+v, want files=0 (explicit) and fields=10", got)
	}
	if d := got.WithDefaults(); d.MaxFiles != 0 || d.MaxFields != 10 || d.MaxPartSize != conninfo.DefaultMaxPartSize {
		t.Fatalf("withDefaults = %+v", d)
	}
}

func TestFormDataExplicitZeroFieldLimit(t *testing.T) {
	t.Parallel()
	a := New(MaxFormFields(0))
	var err error
	a.AddMiddleware(terminal(func(w http.ResponseWriter, r *http.Request) {
		_, err = NewRequest(r).FormData()
	}))
	req := httptest.NewRequest("POST", "/", strings.NewReader("a=1"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	a.ServeHTTP(httptest.NewRecorder(), req)
	var he *exceptions.HTTPException
	if !errors.As(err, &he) || he.StatusCode != 400 || he.Detail != "Too many fields. Maximum number of fields is 0." {
		t.Fatalf("FormData error = %#v", err)
	}
}

func TestFormLimitsUnsetStillMeansDefaults(t *testing.T) {
	t.Parallel()
	a := New()
	var err error
	a.AddMiddleware(terminal(func(w http.ResponseWriter, r *http.Request) {
		_, err = NewRequest(r).FormData()
	}))
	req := httptest.NewRequest("POST", "/", strings.NewReader("a=1"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	a.ServeHTTP(httptest.NewRecorder(), req)
	if err != nil {
		t.Fatal(err)
	}
}
