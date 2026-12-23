package core

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/textproto"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
)

// Tests of HTTPMiddleware and of the writers the stack hands to user middleware. The
// behaviour that FastAPI has is compared with FastAPI in middleware_golden_test.go; here
// are the Go side of it: the net/http interfaces, streaming, panics, the goroutines.

func passThrough() Middleware {
	return HTTPMiddleware(func(ctx context.Context, r *Request, next CallNext) (responses.Responder, error) {
		return next(ctx, r)
	})
}

// settleGoroutines waits for the goroutine count to come back to at most want.
func settleGoroutines(t testing.TB, want int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for runtime.NumGoroutine() > want && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > want {
		buf := make([]byte, 1<<16)
		t.Fatalf("goroutines: %d, want at most %d\n%s", n, want, buf[:runtime.Stack(buf, true)])
	}
}

func TestHTTPMiddlewareNilFunctionPanics(t *testing.T) {
	t.Parallel()
	defer func() {
		if recover() == nil {
			t.Fatal("HTTPMiddleware(nil) did not panic")
		}
	}()
	HTTPMiddleware(nil)
}

func TestHTTPMiddlewareCallNextOnce(t *testing.T) {
	t.Parallel()
	a := New()
	var second error
	a.AddMiddleware(HTTPMiddleware(func(ctx context.Context, r *Request, next CallNext) (responses.Responder, error) {
		res, err := next(ctx, r)
		if err != nil {
			return nil, err
		}
		_, second = next(ctx, r)
		return res, nil
	}))
	a.AddRoute("/x", nil, dpText("x"))
	rec := do(a, "GET", "/x")
	if rec.Code != 200 || rec.Body.String() != "x" {
		t.Fatalf("got %d %q", rec.Code, rec.Body)
	}
	if second == nil {
		t.Fatal("the second call of CallNext succeeded")
	}
}

// The context given to CallNext is the one of the request that the rest of the stack sees
// (Starlette: a ContextVar set by the middleware is visible below it).
func TestHTTPMiddlewareContextReachesTheHandler(t *testing.T) {
	t.Parallel()
	type key struct{}
	a := New()
	a.AddMiddleware(HTTPMiddleware(func(ctx context.Context, r *Request, next CallNext) (responses.Responder, error) {
		return next(context.WithValue(ctx, key{}, "from-middleware"), r)
	}))
	a.AddRoute("/x", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.Context().Value(key{}).(string))
	}))
	if rec := do(a, "GET", "/x"); rec.Body.String() != "from-middleware" {
		t.Fatalf("body = %q", rec.Body)
	}
}

// What the middleware read of the body is what the rest of the stack reads
// (_CachedRequest): the whole body after BodyBytes (twice, too), what is left after a
// partial Stream, nothing after a complete one.
func TestHTTPMiddlewareBodyCache(t *testing.T) {
	t.Parallel()
	read := func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			panic(err)
		}
		_, _ = w.Write(b)
	}
	for _, tc := range []struct {
		name string
		fn   func(r *Request) error
		want string
	}{
		{"nothing read", func(*Request) error { return nil }, "hello world"},
		{"BodyBytes", func(r *Request) error { _, err := r.BodyBytes(); return err }, "hello world"},
		{"BodyBytes twice", func(r *Request) error {
			if _, err := r.BodyBytes(); err != nil {
				return err
			}
			_, err := r.BodyBytes()
			return err
		}, "hello world"},
		{"JSON", func(r *Request) error { var v any; _ = r.JSON(&v); return nil }, "hello world"},
		{"stream consumed", func(r *Request) error {
			for _, err := range r.Stream() {
				if err != nil {
					return err
				}
			}
			return nil
		}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := New()
			a.AddMiddleware(HTTPMiddleware(func(ctx context.Context, r *Request, next CallNext) (responses.Responder, error) {
				if err := tc.fn(r); err != nil {
					return nil, err
				}
				return next(ctx, r)
			}))
			a.AddRoute("/x", []string{"POST"}, http.HandlerFunc(read))
			req := httptest.NewRequest("POST", "/x", strings.NewReader("hello world"))
			rec := httptest.NewRecorder()
			a.ServeHTTP(rec, req)
			if rec.Body.String() != tc.want {
				t.Fatalf("the rest of the stack read %q, want %q", rec.Body, tc.want)
			}
		})
	}
}

// A handler that writes nothing is a 200 with no body, as in net/http.
func TestHTTPMiddlewareNoResponse(t *testing.T) {
	t.Parallel()
	a := New()
	a.AddMiddleware(passThrough())
	a.AddRoute("/x", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Set", "1")
	}))
	rec := do(a, "GET", "/x")
	if rec.Code != 200 || rec.Body.Len() != 0 || rec.Header().Get("X-Set") != "1" {
		t.Fatalf("got %d %v %q", rec.Code, rec.Header(), rec.Body)
	}
}

// Interim responses are sent as they come, and the body streams: a chunk reaches the
// client while the handler is still running.
func TestHTTPMiddlewareStreamsAndSendsInterimResponses(t *testing.T) {
	a := New()
	a.AddMiddleware(passThrough())
	release := make(chan struct{})
	a.AddRoute("/s", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Link", "</style.css>; rel=preload")
		w.WriteHeader(http.StatusEarlyHints)
		w.Header().Del("Link")
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, "a")
		http.NewResponseController(w).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		_, _ = io.WriteString(w, "b")
	}))
	srv := httptest.NewServer(a)
	defer srv.Close()

	var hints atomic.Int32
	ctx := httptrace.WithClientTrace(context.Background(), &httptrace.ClientTrace{
		Got1xxResponse: func(code int, h textproto.MIMEHeader) error {
			if code == http.StatusEarlyHints && strings.Contains(strings.Join(h["Link"], ","), "preload") {
				hints.Add(1)
			}
			return nil
		},
	})
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/s", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	first := make(chan string, 1)
	go func() {
		buf := make([]byte, 1)
		_, _ = io.ReadFull(resp.Body, buf)
		first <- string(buf)
	}()
	select {
	case got := <-first:
		if got != "a" {
			t.Fatalf("first chunk = %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the first chunk did not arrive while the handler was still running: the body is buffered")
	}
	close(release)
	rest, _ := io.ReadAll(resp.Body)
	if string(rest) != "b" {
		t.Fatalf("rest = %q", rest)
	}
	if hints.Load() != 1 {
		t.Fatalf("early hints seen by the client: %d, want 1", hints.Load())
	}
}

// A client that goes away is seen by the rest of the stack through its context, and
// nothing is left running (the coroutine of the rest of the stack ends).
func TestHTTPMiddlewareClientDisconnect(t *testing.T) {
	a := New()
	a.AddMiddleware(passThrough())
	exited := make(chan struct{})
	started := make(chan struct{})
	a.AddRoute("/s", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(exited)
		w.Header().Set("Content-Type", "text/plain")
		close(started)
		for {
			if _, err := io.WriteString(w, "x"); err != nil {
				return
			}
			select {
			case <-r.Context().Done():
				return
			case <-time.After(time.Millisecond):
			}
		}
	}))
	srv := httptest.NewServer(a)
	defer srv.Close()
	before := runtime.NumGoroutine()

	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/s", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	<-started
	_, _ = io.ReadFull(resp.Body, make([]byte, 1))
	cancel()
	resp.Body.Close()
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("the handler below the middleware kept running after the client went away")
	}
	srv.CloseClientConnections()
	settleGoroutines(t, before)
}

// The rest of the stack runs to its end when the middleware answers with something else.
func TestHTTPMiddlewareAbandonedDownstreamRunsToTheEnd(t *testing.T) {
	t.Parallel()
	a := New()
	var log []string
	a.AddMiddleware(HTTPMiddleware(func(ctx context.Context, r *Request, next CallNext) (responses.Responder, error) {
		if _, err := next(ctx, r); err != nil {
			return nil, err
		}
		log = append(log, "swap")
		return responses.NewPlainTextResponse(202, "swapped"), nil
	}))
	a.AddRoute("/x", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log = append(log, "start")
		_, _ = io.WriteString(w, "first")
		http.NewResponseController(w).Flush()
		_, _ = io.WriteString(w, "second")
		log = append(log, "end")
	}))
	rec := do(a, "GET", "/x")
	if rec.Code != 202 || rec.Body.String() != "swapped" {
		t.Fatalf("got %d %q", rec.Code, rec.Body)
	}
	if got := strings.Join(log, ","); got != "start,swap,end" {
		t.Fatalf("log = %s", got)
	}
}

type sentinelErr struct{ msg string }

func (e *sentinelErr) Error() string { return e.msg }

// What the rest of the stack panics with comes out of CallNext as an error; returned
// unchanged it reaches the server-error layer as the original value.
func TestHTTPMiddlewareDownstreamPanics(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		val      any
		wantErr  func(error) bool
		wantAbrt bool
	}{
		{"error", &sentinelErr{"boom"}, func(err error) bool { var s *sentinelErr; return errors.As(err, &s) }, false},
		{"string", "boom", func(err error) bool { return strings.Contains(err.Error(), "boom") }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var nextErr error
			caught := false
			a := New()
			a.AddMiddleware(HTTPMiddleware(func(ctx context.Context, r *Request, next CallNext) (responses.Responder, error) {
				res, err := next(ctx, r)
				nextErr = err
				if r.Header.Get("X-Catch") != "" {
					caught = true
					return responses.NewPlainTextResponse(502, "caught"), nil
				}
				return res, err
			}))
			a.AddRoute("/x", nil, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(tc.val) }))
			c := &collector{}
			rec := serveWithReporter(a, c, httptest.NewRequest("GET", "/x", nil))
			if rec.Code != 500 || nextErr == nil || !tc.wantErr(nextErr) {
				t.Fatalf("status %d, CallNext error %v", rec.Code, nextErr)
			}
			if len(c.errs) != 1 || !tc.wantErr(c.errs[0]) {
				t.Fatalf("reported %v", c.errs)
			}
			// The same value without the middleware is what the server-error layer sees.
			plain := New()
			plain.AddRoute("/x", nil, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(tc.val) }))
			pc := &collector{}
			serveWithReporter(plain, pc, httptest.NewRequest("GET", "/x", nil))
			if len(pc.errs) != 1 || pc.errs[0].Error() != c.errs[0].Error() {
				t.Fatalf("with middleware %v, without %v", c.errs, pc.errs)
			}
			// A middleware that catches it answers the request.
			req := httptest.NewRequest("GET", "/x", nil)
			req.Header.Set("X-Catch", "1")
			cc := &collector{}
			rec = serveWithReporter(a, cc, req)
			if !caught || rec.Code != 502 || len(cc.errs) != 0 {
				t.Fatalf("caught=%v status %d reported %v", caught, rec.Code, cc.errs)
			}
		})
	}
}

func TestHTTPMiddlewareAbortHandlerPassesThrough(t *testing.T) {
	t.Parallel()
	a := New()
	a.AddMiddleware(passThrough())
	a.AddRoute("/x", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { panic(http.ErrAbortHandler) }))
	defer func() {
		if v := recover(); v != http.ErrAbortHandler {
			t.Fatalf("recovered %v, want http.ErrAbortHandler", v)
		}
	}()
	do(a, "GET", "/x")
}

// A failure after the response is complete is raised when the middleware is done, like
// Starlette's "raise app_exc" after the response was sent; the response is delivered and
// the connection is aborted by the server-error layer.
func TestHTTPMiddlewareLateFailure(t *testing.T) {
	t.Parallel()
	a := New()
	a.AddMiddleware(passThrough())
	a.AddRoute("/x", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "complete")
		panic(&sentinelErr{"late"})
	}))
	c := &collector{}
	rec := httptest.NewRecorder()
	func() {
		defer func() {
			if v := recover(); v != http.ErrAbortHandler {
				t.Fatalf("recovered %v, want http.ErrAbortHandler", v)
			}
		}()
		serveInto(a, c, rec, httptest.NewRequest("GET", "/x", nil))
	}()
	var s *sentinelErr
	if rec.Body.String() != "complete" || len(c.errs) != 1 || !errors.As(c.errs[0], &s) {
		t.Fatalf("body %q reported %v", rec.Body, c.errs)
	}
}

func serveInto(a *App, c *collector, rec *httptest.ResponseRecorder, req *http.Request) {
	a.ServeHTTP(rec, req.WithContext(srverr.WithReporter(req.Context(), c.report)))
}

// A function that returns neither a response nor an error is a programming error.
func TestHTTPMiddlewareNoResponseFromTheFunction(t *testing.T) {
	t.Parallel()
	a := New()
	a.AddMiddleware(HTTPMiddleware(func(context.Context, *Request, CallNext) (responses.Responder, error) { return nil, nil }))
	a.AddRoute("/x", nil, dpText("x"))
	c := &collector{}
	rec := serveWithReporter(a, c, httptest.NewRequest("GET", "/x", nil))
	if rec.Code != 500 || len(c.errs) != 1 {
		t.Fatalf("status %d reported %v", rec.Code, c.errs)
	}
}

// WebSocket handshakes do not go through the function.
func TestHTTPMiddlewareSkipsWebSocket(t *testing.T) {
	t.Parallel()
	called := false
	h := HTTPMiddleware(func(ctx context.Context, r *Request, next CallNext) (responses.Responder, error) {
		called = true
		return next(ctx, r)
	})
	reached := false
	hh := h(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached = true }))
	req := httptest.NewRequest("GET", "/ws", nil)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	hh.ServeHTTP(httptest.NewRecorder(), req)
	if called || !reached {
		t.Fatalf("function called=%v, next reached=%v", called, reached)
	}
}

// ---------------------------------------------------------------------------
// The writers that user middleware sees keep Flusher, Hijacker, Unwrap, ReaderFrom and
// Pusher (the trackedWriter of P3-04, the body limit's).

type probeWriter struct {
	*httptest.ResponseRecorder
	hijacked, deadline, pushed, readFrom bool
}

func (p *probeWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	p.hijacked = true
	c1, c2 := net.Pipe()
	go func() { _ = c2.Close() }()
	return c1, bufio.NewReadWriter(bufio.NewReader(c1), bufio.NewWriter(c1)), nil
}
func (p *probeWriter) SetWriteDeadline(time.Time) error { p.deadline = true; return nil }
func (p *probeWriter) Push(string, *http.PushOptions) error {
	p.pushed = true
	return nil
}
func (p *probeWriter) ReadFrom(r io.Reader) (int64, error) {
	p.readFrom = true
	return io.Copy(p.ResponseRecorder, r)
}

// userWrapper is what a middleware of net/http libraries does: wraps the writer and
// exposes the original with Unwrap.
type userWrapper struct{ http.ResponseWriter }

func (u userWrapper) Unwrap() http.ResponseWriter { return u.ResponseWriter }

func TestWritersKeepNetHTTPInterfaces(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		limit, wrap bool
	}{
		{"stack", false, false},
		{"stack with the body limit", true, false},
		{"behind a user wrapper", false, true},
		{"behind a user wrapper with the body limit", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var opts []AppOption
			if tc.limit {
				opts = append(opts, MaxBodySize(1000))
			}
			a := New(opts...)
			if tc.wrap {
				a.AddMiddleware(func(next http.Handler) http.Handler {
					return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { next.ServeHTTP(userWrapper{w}, r) })
				})
			}
			var errs []error
			a.AddRoute("/x", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				rc := http.NewResponseController(w)
				_, isFlusher := w.(http.Flusher)
				p, isPusher := w.(http.Pusher)
				rf, isReaderFrom := w.(io.ReaderFrom)
				// Pusher and ReaderFrom are claimed when the writer below has them, and
				// not when a wrapper of the user hides them (it does not forward them).
				if !isFlusher || isPusher == tc.wrap || isReaderFrom == tc.wrap {
					errs = append(errs, errors.New("the interfaces of the writer are wrong"))
				}
				_, _ = io.WriteString(w, "body")
				errs = append(errs, rc.Flush(), rc.SetWriteDeadline(time.Time{}))
				if isPusher {
					errs = append(errs, p.Push("/p", nil))
				}
				if isReaderFrom {
					_, err := rf.ReadFrom(strings.NewReader("+more"))
					errs = append(errs, err)
				}
				conn, _, err := rc.Hijack()
				errs = append(errs, err)
				if conn != nil {
					_ = conn.Close()
				}
			}))
			pw := &probeWriter{ResponseRecorder: httptest.NewRecorder()}
			a.ServeHTTP(pw, httptest.NewRequest("GET", "/x", nil))
			for _, err := range errs {
				if err != nil {
					t.Error(err)
				}
			}
			if !pw.Flushed || !pw.deadline || !pw.hijacked || pw.pushed == tc.wrap || pw.readFrom == tc.wrap {
				t.Fatalf("flushed=%v deadline=%v hijacked=%v pushed=%v readFrom=%v", pw.Flushed, pw.deadline, pw.hijacked, pw.pushed, pw.readFrom)
			}
		})
	}
}

// With HTTPMiddleware the rest of the stack writes to the middleware, never to the
// connection: it can flush, and cannot hijack.
func TestHTTPMiddlewareWriterCapabilities(t *testing.T) {
	t.Parallel()
	a := New()
	a.AddMiddleware(passThrough())
	var flush, hijack error
	a.AddRoute("/x", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rc := http.NewResponseController(w)
		flush = rc.Flush()
		_, _, hijack = rc.Hijack()
		_, _ = io.WriteString(w, "ok")
	}))
	rec := do(a, "GET", "/x")
	if rec.Body.String() != "ok" || flush != nil || !errors.Is(hijack, http.ErrNotSupported) {
		t.Fatalf("body %q, flush %v, hijack %v", rec.Body, flush, hijack)
	}
}

// The user middleware may wrap the writer: Flush of the response of HTTPMiddleware
// reaches the connection through Unwrap.
func TestHTTPMiddlewareThroughAUserWrapper(t *testing.T) {
	t.Parallel()
	a := New()
	a.AddMiddleware(passThrough())
	a.AddMiddleware(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { next.ServeHTTP(userWrapper{w}, r) })
	})
	a.AddRoute("/x", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	pw := &probeWriter{ResponseRecorder: httptest.NewRecorder()}
	a.ServeHTTP(pw, httptest.NewRequest("GET", "/x", nil))
	if pw.Body.String() != "ok" || !pw.Flushed {
		t.Fatalf("body %q flushed %v", pw.Body, pw.Flushed)
	}
}

func TestHTTPMiddlewareManyRequestsLeaveNoGoroutines(t *testing.T) {
	a := New()
	a.AddMiddleware(passThrough())
	a.AddMiddleware(HTTPMiddleware(func(ctx context.Context, r *Request, next CallNext) (responses.Responder, error) {
		res, err := next(ctx, r)
		if err != nil {
			return nil, err
		}
		if r.Header.Get("X-Drop") != "" { // answer without the body of the rest of the stack
			return responses.NewPlainTextResponse(202, "dropped"), nil
		}
		return res, nil
	}))
	a.AddRoute("/x", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for range 3 {
			_, _ = io.WriteString(w, "chunk")
		}
	}))
	a.AddRoute("/boom", nil, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(errors.New("boom")) }))
	do(a, "GET", "/x") // builds the app
	before := runtime.NumGoroutine()
	for i := range 200 {
		req := httptest.NewRequest("GET", "/x", nil)
		if i%2 == 0 {
			req.Header.Set("X-Drop", "1")
		}
		a.ServeHTTP(httptest.NewRecorder(), req)
		c := &collector{}
		serveWithReporter(a, c, httptest.NewRequest("GET", "/boom", nil))
	}
	settleGoroutines(t, before)
}

// Many requests at once, one app: the race detector checks the hand-over between the
// middleware and the rest of the stack.
func TestHTTPMiddlewareConcurrent(t *testing.T) {
	a := New()
	a.AddMiddleware(passThrough())
	a.AddRoute("/x", []string{"POST"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_, _ = w.Write(bytes.ToUpper(b))
		_, _ = w.Write(b)
	}))
	do(a, "GET", "/x") // builds the app
	done := make(chan string, 32)
	for i := range 32 {
		go func() {
			rec := httptest.NewRecorder()
			body := strings.Repeat("ab", i+1)
			a.ServeHTTP(rec, httptest.NewRequest("POST", "/x", strings.NewReader(body)))
			done <- rec.Body.String()
		}()
	}
	for range 32 {
		got := <-done
		if n := len(got) / 2; got[:n] != strings.ToUpper(got[n:]) {
			t.Fatalf("mixed up body %q", got)
		}
	}
}

// ---------------------------------------------------------------------------
// Fuzz: whatever the rest of the stack writes and whatever the middleware does with it,
// the request ends, the response is consistent and nothing is left running.

func FuzzHTTPMiddleware(f *testing.F) {
	f.Add([]byte{1, 200, 2, 5, 3, 0}, byte(0))
	f.Add([]byte{2, 5, 2, 5, 5}, byte(1))
	f.Add([]byte{0, 4, 7, 1, 201}, byte(2))
	f.Add([]byte{6, 1, 2, 3}, byte(3))
	f.Add([]byte{}, byte(4))
	f.Fuzz(func(t *testing.T, script []byte, mode byte) {
		a := New()
		a.AddMiddleware(HTTPMiddleware(func(ctx context.Context, r *Request, next CallNext) (responses.Responder, error) {
			res, err := next(ctx, r)
			switch mode % 6 {
			case 0:
				return res, err
			case 1:
				if err != nil {
					return responses.NewPlainTextResponse(502, "caught"), nil
				}
				return res, nil
			case 2:
				return responses.NewPlainTextResponse(202, "swapped"), nil
			case 3:
				if err != nil {
					return nil, err
				}
				res.Headers.Set("X-Fuzz", "1")
				res.StatusCode = 201
				return res, nil
			case 4:
				if err != nil {
					return nil, err
				}
				orig := res.Content
				res.Content = func(yield func([]byte, error) bool) {
					for c, err := range orig { // takes the first chunk only
						yield(c, err)
						return
					}
				}
				return res, nil
			}
			return nil, errors.New("middleware error")
		}))
		a.AddRoute("/x", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for i := 0; i < len(script); i++ {
				switch script[i] % 8 {
				case 0:
					w.Header().Add("X-A", "v")
				case 1:
					if i+1 < len(script) {
						i++
						w.WriteHeader(100 + int(script[i])%500)
					}
				case 2:
					n := 1
					if i+1 < len(script) {
						i++
						n = int(script[i]) % 64
					}
					_, _ = w.Write(bytes.Repeat([]byte("x"), n))
				case 3:
					_ = http.NewResponseController(w).Flush()
				case 4:
					panic(errors.New("fuzz"))
				case 5:
					panic("fuzz string")
				case 6:
					return
				case 7:
					_, _ = io.Copy(io.Discard, r.Body)
				}
			}
		}))
		before := runtime.NumGoroutine()
		rec := httptest.NewRecorder()
		func() {
			defer func() {
				if v := recover(); v != nil && v != http.ErrAbortHandler {
					t.Fatalf("unexpected panic %v", v)
				}
			}()
			serveInto(a, &collector{}, rec, httptest.NewRequest("GET", "/x", nil))
		}()
		if rec.Code < 100 || rec.Code > 999 {
			t.Fatalf("status %d", rec.Code)
		}
		settleGoroutines(t, before)
	})
}

// ---------------------------------------------------------------------------
// A response that the middleware does not take to the end.

// A middleware that answers with another response while the rest of the stack streams
// without end ends the request: the rest of the stack sees its context cancelled, and, if it
// does not look at it, its writes fail once more than a normal response has been written.
func TestHTTPMiddlewareAbandonedInfiniteStreamEnds(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(w http.ResponseWriter, r *http.Request)
	}{
		{"looks at the context", func(w http.ResponseWriter, r *http.Request) {
			for r.Context().Err() == nil {
				_, _ = io.WriteString(w, "tick")
				_ = http.NewResponseController(w).Flush()
				time.Sleep(time.Millisecond)
			}
		}},
		{"looks at the errors of its writes only", func(w http.ResponseWriter, r *http.Request) {
			chunk := bytes.Repeat([]byte("x"), 32<<10)
			for {
				if _, err := w.Write(chunk); err != nil {
					return
				}
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := New()
			a.AddMiddleware(HTTPMiddleware(func(ctx context.Context, r *Request, next CallNext) (responses.Responder, error) {
				if _, err := next(ctx, r); err != nil {
					return nil, err
				}
				return responses.NewPlainTextResponse(202, "other"), nil
			}))
			a.AddRoute("/s", nil, http.HandlerFunc(tc.run))
			do(a, "GET", "/healthy") // builds the app
			before := runtime.NumGoroutine()
			done := make(chan *httptest.ResponseRecorder, 1)
			go func() { done <- do(a, "GET", "/s") }()
			select {
			case rec := <-done:
				if rec.Code != 202 || rec.Body.String() != "other" {
					t.Fatalf("got %d %q", rec.Code, rec.Body)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("the request did not end: the rest of the stack streams without end")
			}
			settleGoroutines(t, before)
		})
	}
}
