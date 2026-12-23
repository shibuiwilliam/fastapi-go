package core

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
)

// Tests of the body limit that the golden test (bodylimit_golden_test.go) cannot say:
// what the Go API does (errors, Stream, FormData), what the replaced response carries,
// the resources, WebSocket and the fuzz invariants. The cases of FastAPI's
// tests/test_request_body_limits.py are in the golden test, which compares them with
// FastAPI itself.

// blChunkReader returns its chunks one per Read and counts what was consumed.
type blChunkReader struct {
	chunks   [][]byte
	consumed int
}

func (c *blChunkReader) Read(p []byte) (int, error) {
	if len(c.chunks) == 0 {
		return 0, io.EOF
	}
	n := copy(p, c.chunks[0])
	if n < len(c.chunks[0]) {
		c.chunks[0] = c.chunks[0][n:]
	} else {
		c.chunks = c.chunks[1:]
	}
	c.consumed += n
	return n, nil
}

func postChunked(a *App, path string, body io.Reader, hdr ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", path, body)
	req.ContentLength = -1
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, req)
	return rec
}

// The limit stops the consumption of the body before the endpoint runs
// (test_limit_stops_consumption_before_endpoint).
func TestBodyLimitStopsConsumptionBeforeTheEndpoint(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	a := New(MaxBodySize(5))
	Post(a, "/", func(_ context.Context, in struct {
		Item mwItem `body:""`
	}) (mwItem, error) {
		calls.Add(1)
		return in.Item, nil
	}, Name("p"))
	src := &blChunkReader{chunks: [][]byte{[]byte(`{"name":`), []byte(`"abc"}`), []byte("unread")}}
	rec := postChunked(a, "/", src, "Content-Type", "application/json")
	if rec.Code != 413 || calls.Load() != 0 {
		t.Fatalf("status %d, endpoint calls %d", rec.Code, calls.Load())
	}
	if src.consumed >= len(`{"name":`)+len(`"abc"}`)+len("unread") {
		t.Fatalf("the whole body was consumed (%d bytes)", src.consumed)
	}
	if len(src.chunks) == 0 {
		t.Fatalf("every chunk was read")
	}
	rec = postChunked(a, "/", strings.NewReader(`{"n":1}`), "Content-Type", "application/json")
	if rec.Code != 422 && rec.Code != 413 {
		t.Fatalf("status %d", rec.Code)
	}
	if rec = postChunked(a, "/", strings.NewReader(`{"name":"a"}`), "Content-Type", "application/json"); rec.Code != 413 {
		// 12 bytes under a limit of 5
		t.Fatalf("status %d", rec.Code)
	}
}

// A declared Content-Length above the limit is rejected before a byte is read.
func TestBodyLimitContentLengthRejectsBeforeReading(t *testing.T) {
	t.Parallel()
	a := New(MaxBodySize(5))
	Post(a, "/", func(_ context.Context, in struct{ Req *Request }) (map[string]string, error) {
		_, err := in.Req.BodyBytes()
		return map[string]string{"err": errString(err)}, nil
	}, Name("p"))
	src := &blChunkReader{chunks: [][]byte{[]byte("123456")}}
	req := httptest.NewRequest("POST", "/", src)
	req.ContentLength = 6
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, req)
	if src.consumed != 0 {
		t.Fatalf("%d bytes were read", src.consumed)
	}
	if rec.Code != 413 || rec.Body.String() != "Content Too Large" {
		t.Fatalf("got %d %q", rec.Code, rec.Body)
	}
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// Every way of reading the body is limited, and fails with an error that is an
// *http.MaxBytesError (what http.MaxBytesReader returns) and an HTTPException(413).
func TestBodyLimitEveryReaderFails(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		read func(r *Request) error
		ct   string
	}{
		{"BodyBytes", func(r *Request) error { _, err := r.BodyBytes(); return err }, "text/plain"},
		{"JSON", func(r *Request) error { var v any; return r.JSON(&v) }, "application/json"},
		{"Stream", func(r *Request) error {
			for _, err := range r.Stream() {
				if err != nil {
					return err
				}
			}
			return nil
		}, "text/plain"},
		{"FormData urlencoded", func(r *Request) error { _, err := r.FormData(); return err }, "application/x-www-form-urlencoded"},
		{"io.ReadAll of the body", func(r *Request) error { _, err := io.ReadAll(r.Body); return err }, "text/plain"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var got error
			a := New(MaxBodySize(5))
			Post(a, "/", func(_ context.Context, in struct{ Req *Request }) (map[string]bool, error) {
				got = tc.read(in.Req)
				return nil, got
			}, Name("p"))
			rec := postChunked(a, "/", strings.NewReader(`{"a":"123456"}`), "Content-Type", tc.ct)
			var mbe *http.MaxBytesError
			if !errors.As(got, &mbe) || mbe.Limit != 5 {
				t.Fatalf("error = %v, want an *http.MaxBytesError with Limit 5", got)
			}
			if rec.Code != 413 || rec.Body.String() != `{"detail":"Content Too Large"}` {
				t.Fatalf("got %d %q", rec.Code, rec.Body)
			}
		})
	}
}

// The response that replaces the handler's has only its own headers: not the cookie, the
// content type or the length of the response that was dropped.
func TestBodyLimitReplacedResponseCarriesNoHeadersOfTheHandler(t *testing.T) {
	t.Parallel()
	a := New(MaxBodySize(5))
	Post(a, "/", func(context.Context, none) (*responses.JSONResponse, error) {
		r := responses.NewJSONResponse(200, map[string]string{"a": "b"})
		r.Headers = http.Header{"X-Handler": {"1"}, "Etag": {`"x"`}}
		r.SetCookie(&http.Cookie{Name: "s", Value: "1"})
		return r, nil
	}, Name("p"))
	req := httptest.NewRequest("POST", "/", strings.NewReader("123456"))
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, req)
	if rec.Code != 413 || rec.Body.String() != "Content Too Large" {
		t.Fatalf("got %d %q", rec.Code, rec.Body)
	}
	want := map[string][]string{"content-length": {"17"}, "content-type": {"text/plain; charset=utf-8"}}
	if got := pgHeaders(rec.Result().Header); !pgEqualHeaders(got, want) {
		t.Fatalf("headers = %v, want %v", got, want)
	}
}

// The response that replaces the handler's is the only one that reaches the client: what the
// handler writes is refused with an error that counts as a lost client, and the handler ends
// by itself.
func TestBodyLimitReplacementFailsTheWritesOfTheHandler(t *testing.T) {
	t.Parallel()
	a := New(MaxBodySize(0))
	var werr error
	var wrote string
	a.AddRoute("/", []string{"POST"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, werr = io.WriteString(w, "secret")
		wrote = "done"
	}))
	rec := postChunked(a, "/", nil)
	if rec.Code != 200 || rec.Body.String() != "secret" {
		t.Fatalf("an empty body is within a limit of 0: %d %q", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	a.ServeHTTP(rec, httptest.NewRequest("POST", "/", strings.NewReader("x")))
	if rec.Code != 413 || rec.Body.String() != "Content Too Large" {
		t.Fatalf("got %d %q", rec.Code, rec.Body)
	}
	if !isTransportError(werr) || wrote != "done" {
		t.Fatalf("write error %v (transport: %v), handler ended: %q", werr, isTransportError(werr), wrote)
	}
}

// A mounted app takes the limit of its parent and may set its own.
func TestBodyLimitMountedAppInherits(t *testing.T) {
	t.Parallel()
	child := New()
	Post(child, "/", blEcho(&mwLog{}), Name("p"))
	a := New(MaxBodySize(5))
	a.Mount("/child", child)
	if rec := postChunked(a, "/child/", strings.NewReader("123456")); rec.Code != 413 {
		t.Fatalf("status %d", rec.Code)
	}
	if rec := postChunked(a, "/child/", strings.NewReader("12345")); rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
	// The sub-application served on its own is not limited.
	if rec := postChunked(child, "/", strings.NewReader("123456789")); rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
}

// Only HTTP requests are limited: a WebSocket handshake reaches the handler.
func TestBodyLimitSkipsWebSocket(t *testing.T) {
	t.Parallel()
	reached := false
	h := withBodyLimit(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached = true }), 0)
	req := httptest.NewRequest("GET", "/ws", strings.NewReader("data"))
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if !reached || rec.Code != 200 {
		t.Fatalf("reached=%v status %d", reached, rec.Code)
	}
}

// The lifespan is not affected by a limit.
func TestBodyLimitLifespanUnaffected(t *testing.T) {
	t.Parallel()
	var events []string
	a := New(MaxBodySize(0), Lifespan(func(ctx context.Context, app *App) (datastructures.State, ShutdownFunc, error) {
		events = append(events, "startup")
		return nil, func(context.Context) error { events = append(events, "shutdown"); return nil }, nil
	}))
	if err := a.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := a.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if strings.Join(events, ",") != "startup,shutdown" {
		t.Fatalf("events = %v", events)
	}
}

// A multipart upload that is cut by the limit leaves no open temporary file behind
// (test_multipart_rejection_closes_temporary_files). The parser unlinks its temporary
// files as soon as they are made, so what can leak is the descriptor.
func TestBodyLimitMultipartRejectionClosesTemporaryFiles(t *testing.T) {
	if openFDs() < 0 {
		t.Skip("cannot list the open descriptors on this system")
	}
	upload := func(limit int64, fds *int) *App {
		a := New(MaxBodySize(limit))
		Post(a, "/upload", func(_ context.Context, in struct {
			File *upl `file:"file"`
		}) (map[string]int64, error) {
			*fds = openFDs()
			return map[string]int64{"size": in.File.Size}, nil
		}, Name("upload"))
		return a
	}
	var body bytes.Buffer
	fill := func() {
		body.Reset()
		body.WriteString("--b\r\nContent-Disposition: form-data; name=\"file\"; filename=\"f.bin\"\r\nContent-Type: application/octet-stream\r\n\r\n")
		// 3 MiB: more than the 1 MiB that is kept in memory, so the file spills to disk.
		body.Write(bytes.Repeat([]byte("x"), 3<<20))
		body.WriteString("\r\n--b--\r\n")
	}
	const ct = "multipart/form-data; boundary=b"
	var inHandler int
	ok := upload(4<<20, &inHandler)
	fill()
	before := openFDs()
	if rec := postChunked(ok, "/upload", &body, "Content-Type", ct); rec.Code != 200 || rec.Body.String() != `{"size":3145728}` {
		t.Fatalf("status %d %q", rec.Code, rec.Body)
	}
	if err := ok.waitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
	if inHandler <= before {
		t.Fatalf("the upload did not spill to a temporary file (%d descriptors in the handler, %d before)", inHandler, before)
	}
	if after := openFDs(); after != before {
		t.Fatalf("descriptors: %d before, %d after a successful upload", before, after)
	}
	// Cut at 2 MiB, in the middle of the file.
	var unused int
	cut := upload(2<<20, &unused)
	fill()
	before = openFDs()
	if rec := postChunked(cut, "/upload", &body, "Content-Type", ct); rec.Code != 413 {
		t.Fatalf("status %d (%.100s)", rec.Code, rec.Body)
	}
	if err := cut.waitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
	if after := openFDs(); after != before {
		t.Fatalf("descriptors: %d before, %d after a rejected upload", before, after)
	}
}

// ---------------------------------------------------------------------------
// Fuzz: the outcome of a request under a limit depends only on the sizes.

func FuzzBodyLimit(f *testing.F) {
	f.Add(uint8(5), uint16(6), uint8(0), uint8(0), uint8(3), uint8(0), uint8(0))
	f.Add(uint8(5), uint16(5), uint8(1), uint8(1), uint8(2), uint8(1), uint8(1))
	f.Add(uint8(0), uint16(0), uint8(2), uint8(2), uint8(1), uint8(0), uint8(2))
	f.Add(uint8(200), uint16(300), uint8(3), uint8(3), uint8(255), uint8(1), uint8(2))
	f.Add(uint8(1), uint16(2), uint8(0), uint8(2), uint8(0), uint8(1), uint8(1))
	f.Fuzz(func(t *testing.T, limit uint8, size uint16, cl, handler, chunk, level, mw uint8) {
		appLevel := level%2 == 0
		var a *App
		var ro []RouteOption
		if appLevel {
			a = New(MaxBodySize(int64(limit)))
		} else {
			a = New()
			ro = append(ro, MaxBodySize(int64(limit)))
		}
		switch mw % 3 {
		case 1: // a BaseHTTPMiddleware that adds a header after the rest of the stack
			a.AddMiddleware(HTTPMiddleware(func(ctx context.Context, r *Request, next CallNext) (responses.Responder, error) {
				res, err := next(ctx, r)
				if err != nil {
					return nil, err
				}
				res.Headers.Set("X-Mw", "1")
				return res, nil
			}))
		case 2: // a standard middleware that sets a header before it
			a.AddMiddleware(func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("X-Outer", "1")
					next.ServeHTTP(w, r)
				})
			})
		}
		mark := func(w http.ResponseWriter) { w.Header().Set("X-Handler", "1"); w.Header().Add("Set-Cookie", "s=1") }
		a.AddRoute("/read", []string{"POST"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, err := io.ReadAll(r.Body); err != nil {
				panic(err)
			}
			mark(w) // after the read: a header set before a failure stays in net/http's map
			_, _ = io.WriteString(w, "read")
		}), ro...)
		a.AddRoute("/noread", []string{"POST"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mark(w)
			_, _ = io.WriteString(w, "noread")
		}), ro...)
		a.AddRoute("/stream", []string{"POST"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for _, err := range NewRequest(r).Stream() {
				if err != nil {
					panic(err)
				}
			}
			mark(w)
			_, _ = io.WriteString(w, "stream")
		}), ro...)
		path := [...]string{"/read", "/noread", "/stream", "/read"}[handler%4]
		body := &blChunkReader{}
		for left := int(size); left > 0; {
			n := min(left, int(chunk)%7+1)
			body.chunks = append(body.chunks, bytes.Repeat([]byte("x"), n))
			left -= n
		}
		req := httptest.NewRequest("POST", path, body)
		declared := int64(-1)
		switch cl % 4 {
		case 0: // honest
			declared = int64(size)
		case 1: // chunked
		case 2: // too small a Content-Length: the bytes still count
			declared = int64(size) / 2
		case 3: // too large
			declared = int64(size) + 10
		}
		req.ContentLength = declared
		rec := httptest.NewRecorder()
		c := &collector{}
		serveInto(a, c, rec, req)

		over := int64(size) > int64(limit)
		declaredOver := declared > int64(limit)
		reads := path != "/noread"
		want := 200
		switch {
		case declaredOver:
			want = 413 // the response is replaced, or the read fails
		case reads && over:
			want = 413
		}
		if rec.Code != want {
			t.Fatalf("limit %d size %d declared %d path %s: status %d, want %d (%q)", limit, size, declared, path, rec.Code, want, rec.Body)
		}
		h := rec.Result().Header
		if rec.Code == 413 {
			if b := rec.Body.String(); b != "Content Too Large" && b != `{"detail":"Content Too Large"}` {
				t.Fatalf("413 with body %q", b)
			}
			if declaredOver && rec.Body.String() != "Content Too Large" {
				t.Fatalf("a Content-Length above the limit gets the plain text response, got %q", rec.Body)
			}
			// The headers of the handler are never on a 413; those of the middleware outside the route
			// are, but not when the limit of the app answers above the middleware.
			if h.Get("X-Handler") != "" || h.Get("Set-Cookie") != "" {
				t.Fatalf("headers of the handler on a 413: %v", h)
			}
			if declaredOver && mw%3 == 2 && h.Get("X-Outer") != "" != !appLevel {
				t.Fatalf("X-Outer = %q on a replaced response, app level %v", h.Get("X-Outer"), appLevel)
			}
			if declaredOver && mw%3 == 1 && h.Get("X-Mw") != "" != !appLevel {
				t.Fatalf("X-Mw = %q on a replaced response, app level %v", h.Get("X-Mw"), appLevel)
			}
		} else if h.Get("X-Handler") != "1" {
			t.Fatalf("the headers of the handler are lost: %v", h)
		}
		if len(c.errs) != 0 {
			t.Fatalf("reported %v", c.errs)
		}
	})
}

// The Background tasks of a response that the limit replaced do not run (FastAPI: the exception
// of the send stops the response before them); the cleanups of its dependencies do.
func TestBodyLimitReplacementSkipsBackgroundTasks(t *testing.T) {
	t.Parallel()
	var tasks atomic.Int32
	a := New(MaxBodySize(0))
	Post(a, "/", func(_ context.Context, in struct{ BG *responses.BackgroundTasks }) (map[string]bool, error) {
		in.BG.AddTask(func(context.Context) error { tasks.Add(1); return nil })
		return map[string]bool{"ok": true}, nil
	}, Name("p"))
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, httptest.NewRequest("POST", "/", strings.NewReader("x")))
	if err := a.waitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
	if rec.Code != 413 || tasks.Load() != 0 {
		t.Fatalf("status %d, tasks run %d", rec.Code, tasks.Load())
	}
}
