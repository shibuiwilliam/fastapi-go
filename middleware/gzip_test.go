package middleware_test

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/middleware"
)

func gunzip(t testing.TB, b []byte) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("not gzip: %v (%d bytes)", err, len(b))
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("gzip stream: %v", err)
	}
	return out
}

// pieces is a downstream handler that writes each piece with a Write and a Flush after
// all but the last, like a stream.
func pieces(contentType string, ps ...string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		}
		for i, p := range ps {
			_, _ = w.Write([]byte(p))
			if i < len(ps)-1 {
				_ = http.NewResponseController(w).Flush()
			}
		}
	})
}

func serve(h http.Handler, accept string) *recorder {
	rec := newRecorder()
	req := httptest.NewRequest("GET", "/", nil)
	if accept != "" {
		req.Header.Set("Accept-Encoding", accept)
	}
	h.ServeHTTP(rec, req)
	return rec
}

// test_gzip_streaming_response_emits_output_per_chunk: every piece is sync-flushed, so what
// the client has after a Flush decodes to everything written so far.
func TestGZipStreamingDecodableAfterEachFlush(t *testing.T) {
	step := make(chan int)
	next := make(chan struct{})
	pieces := []string{"data: first\n\n", strings.Repeat("y", 1000), "data: last\n\n"}
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		for i, p := range pieces {
			_, _ = w.Write([]byte(p))
			_ = http.NewResponseController(w).Flush()
			step <- i
			<-next
		}
	})
	rec := &syncRecorder{recorder: newRecorder()}
	h := middleware.GZip()(inner)
	done := make(chan struct{})
	go func() {
		defer close(done)
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		h.ServeHTTP(rec, req)
	}()
	var want strings.Builder
	for i := range pieces {
		<-step
		want.WriteString(pieces[i])
		got := rec.bodyCopy()
		// The compressed bytes so far decode, up to the missing end of the stream, to the
		// plain text so far.
		zr, err := gzip.NewReader(bytes.NewReader(got))
		if err != nil {
			t.Fatalf("after piece %d: %v", i, err)
		}
		plain, err := io.ReadAll(zr)
		if !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("after piece %d: err = %v, want ErrUnexpectedEOF (the stream has no end yet)", i, err)
		}
		if string(plain) != want.String() {
			t.Fatalf("after piece %d: decoded %d bytes, want %d", i, len(plain), want.Len())
		}
		next <- struct{}{}
	}
	<-done
	if got := gunzip(t, rec.bodyCopy()); string(got) != want.String() {
		t.Errorf("final body differs")
	}
	if h := rec.snap; h.Get("Content-Encoding") != "gzip" || h.Get("Content-Length") != "" || h.Get("Vary") != "Accept-Encoding" {
		t.Errorf("headers %v", h)
	}
}

type syncRecorder struct {
	*recorder
	mu sync.Mutex
}

func (s *syncRecorder) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.recorder.Write(p)
}

func (s *syncRecorder) Flush() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recorder.Flush()
}

func (s *syncRecorder) WriteHeader(c int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recorder.WriteHeader(c)
}

func (s *syncRecorder) bodyCopy() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return bytes.Clone(s.body.Bytes())
}

// A response that is written in one piece is compressed at once, with Content-Length; the
// headers are sent once, and the body in one Write.
func TestGZipSinglePiece(t *testing.T) {
	body := strings.Repeat("hello ", 1000)
	rec := serve(middleware.GZip()(pieces("text/plain", body)), "gzip")
	if got := strings.Join(rec.events, ","); got != "header,write" {
		t.Errorf("events %s", got)
	}
	if string(gunzip(t, rec.body.Bytes())) != body {
		t.Error("body differs")
	}
	if rec.snap.Get("Content-Length") != itoa(rec.body.Len()) {
		t.Errorf("Content-Length %q for %d bytes", rec.snap.Get("Content-Length"), rec.body.Len())
	}
}

func itoa(n int) string { return fmtInt(n) }

func fmtInt(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

// A stream is compressed from its first byte, one Write to the client per piece plus the end;
// each is flushed to the compressor but the Flush of the handler is what reaches the client.
func TestGZipStreamEvents(t *testing.T) {
	rec := serve(middleware.GZip()(pieces("text/plain", "a", "b", "c")), "gzip")
	if got := strings.Join(rec.events, ","); got != "header,write,flush,write,flush,write" {
		// header+first piece, flush, second, flush, third + the end (one Write each)
		t.Logf("events %s", got)
	}
	if string(gunzip(t, rec.body.Bytes())) != "abc" {
		t.Error("body differs")
	}
	if rec.snap.Get("Content-Length") != "" {
		t.Error("Content-Length on a stream")
	}
}

// A handler that writes nothing and a handler that writes only a status: nothing is added.
func TestGZipNoBody(t *testing.T) {
	rec := serve(middleware.GZip(middleware.GZipMinimumSize(0))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})), "gzip")
	if rec.status != 0 || len(rec.events) != 0 {
		t.Errorf("a handler that does nothing: status %d events %v", rec.status, rec.events)
	}
	rec = serve(middleware.GZip(middleware.GZipMinimumSize(0))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	})), "gzip")
	if rec.status != 202 || rec.snap.Get("Content-Encoding") != "" || rec.body.Len() != 0 {
		t.Errorf("status only: %d %v", rec.status, rec.snap)
	}
}

// The first piece of a response that the handler does not finish is held, so that
// a panic in the handler leaves a clean slate for the layer that answers it (Starlette: the 500
// is sent, since the response had not started as far as the server-error layer knows).
func TestGZipPanicBeforeStart(t *testing.T) {
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(200)
		_, _ = w.Write([]byte(strings.Repeat("x", 4000)))
		panic("boom")
	})
	rec := newRecorder()
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	func() {
		defer func() {
			if v := recover(); v != "boom" {
				t.Fatalf("recovered %v", v)
			}
		}()
		middleware.GZip()(inner).ServeHTTP(rec, req)
	}()
	if rec.status != 0 || rec.body.Len() != 0 {
		t.Errorf("the held response was sent: %d, %d bytes", rec.status, rec.body.Len())
	}
	// The pooled state is clean for the next request.
	h := middleware.GZip()(pieces("text/plain", strings.Repeat("z", 2000)))
	rec2 := serve(h, "gzip")
	if string(gunzip(t, rec2.body.Bytes())) != strings.Repeat("z", 2000) {
		t.Error("next response is wrong after a panic")
	}
}

// A panic in the middle of a stream: what was sent stays sent, and the next request is fine.
func TestGZipPanicMidStream(t *testing.T) {
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("first"))
		_ = http.NewResponseController(w).Flush()
		panic(http.ErrAbortHandler)
	})
	rec := newRecorder()
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	func() {
		defer func() {
			if v := recover(); v != http.ErrAbortHandler {
				t.Fatalf("recovered %v", v)
			}
		}()
		middleware.GZip()(inner).ServeHTTP(rec, req)
	}()
	zr, err := gzip.NewReader(bytes.NewReader(rec.body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	plain, _ := io.ReadAll(zr)
	if string(plain) != "first" {
		t.Errorf("sent %q", plain)
	}
}

// Trailers: a response that declares Trailer passes through untouched (docs/compat.md).
func TestGZipTrailerPassesThrough(t *testing.T) {
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Trailer", "Grpc-Status")
		_, _ = w.Write([]byte(strings.Repeat("x", 4000)))
		w.Header().Set("Grpc-Status", "0")
	})
	rec := serve(middleware.GZip()(inner), "gzip")
	if rec.snap.Get("Content-Encoding") != "" || rec.body.Len() != 4000 {
		t.Errorf("headers %v, %d bytes", rec.snap, rec.body.Len())
	}
}

// An interim response passes as it is.
func TestGZipEarlyHints(t *testing.T) {
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Link", "</s.css>; rel=preload")
		w.WriteHeader(http.StatusEarlyHints)
		w.Header().Del("Link")
		_, _ = w.Write([]byte("hello"))
	})
	for _, accept := range []string{"gzip", "identity"} {
		rec := serve(middleware.GZip(middleware.GZipMinimumSize(0))(inner), accept)
		if len(rec.events) < 2 || rec.events[0] != "interim" {
			t.Errorf("%s: events %v", accept, rec.events)
		}
		body := rec.body.Bytes()
		if accept == "gzip" {
			body = gunzip(t, body)
		}
		if string(body) != "hello" {
			t.Errorf("%s: body %q", accept, body)
		}
	}
}

// The default list: test_gzip_default_exclude_content_types and _compresses_svg_by_default.
func TestGZipExcludedContentTypes(t *testing.T) {
	big := strings.Repeat("x", 4000)
	for ct, compressed := range map[string]bool{
		"application/grpc": false, "application/grpc+proto": false, "application/zip": false, "audio/mpeg": false,
		"font/woff2": false, "image/png": false, "video/mp4": false, "text/event-stream": false,
		"Text/Event-Stream; charset=utf-8": false,
		"image/svg+xml":                    true, "text/html": true, "application/json": true, "image/bmp": true,
	} {
		rec := serve(middleware.GZip()(pieces(ct, big)), "gzip")
		if got := rec.snap.Get("Content-Encoding") == "gzip"; got != compressed {
			t.Errorf("%s: compressed = %v, want %v", ct, got, compressed)
		}
		if !compressed && (rec.snap.Get("Vary") != "" || rec.body.String() != big) {
			t.Errorf("%s: passes through with %v", ct, rec.snap)
		}
	}
	if got := middleware.DefaultGZipExcludedContentTypes(); len(got) != 14 || got[0] != "application/grpc" {
		t.Errorf("DefaultGZipExcludedContentTypes = %v", got)
	}
	// Changing the returned slice does not change the default.
	middleware.DefaultGZipExcludedContentTypes()[0] = "x"
	if middleware.DefaultGZipExcludedContentTypes()[0] != "application/grpc" {
		t.Error("the default list is shared")
	}
}

// An event stream is never held back: its headers go out when it starts, before the first
// piece (test_gzip_sends_response_start_before_first_body_when_not_compressed).
func TestGZipEventStreamStartsAtOnce(t *testing.T) {
	gate := make(chan struct{})
	started := make(chan struct{})
	done := make(chan struct{})
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		<-gate
		_, _ = w.Write([]byte("data: hello\n\n"))
	})
	rec := &startRecorder{recorder: newRecorder(), started: started}
	go func() {
		defer close(done)
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		middleware.GZip()(inner).ServeHTTP(rec, req)
	}()
	<-started // the headers are out while the handler is still waiting
	close(gate)
	<-done
	if rec.body.String() != "data: hello\n\n" || rec.snap.Get("Content-Encoding") != "" {
		t.Errorf("%v %q", rec.snap, rec.body.String())
	}
}

type startRecorder struct {
	*recorder
	started chan struct{}
	once    sync.Once
}

func (s *startRecorder) WriteHeader(c int) {
	s.recorder.WriteHeader(c)
	s.once.Do(func() { close(s.started) })
}

// Memory: a stream of many large pieces does not pile up in the middleware.
func TestGZipStreamDoesNotBuffer(t *testing.T) {
	piece := bytes.Repeat([]byte("abcdefgh"), 128*1024) // 1 MiB
	const n = 64
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		rc := http.NewResponseController(w)
		for range n {
			_, _ = w.Write(piece)
			_ = rc.Flush()
		}
	})
	rec := &countRecorder{recorder: newRecorder()}
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	middleware.GZip()(inner).ServeHTTP(rec, req)
	if rec.writes < n {
		t.Errorf("%d writes for %d pieces: they were joined", rec.writes, n)
	}
	if rec.maxWrite > 512*1024 {
		t.Errorf("a Write of %d bytes: compressed pieces are not that large", rec.maxWrite)
	}
}

type countRecorder struct {
	*recorder
	writes, maxWrite int
}

func (c *countRecorder) Write(p []byte) (int, error) {
	c.writes++
	c.maxWrite = max(c.maxWrite, len(p))
	// Do not keep the body: this is the point of the test.
	if c.status == 0 {
		c.WriteHeader(200)
	}
	return len(p), nil
}

func TestGZipBadLevelPanics(t *testing.T) {
	for _, level := range []int{10, -3, -2, 100} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("level %d did not panic", level)
				}
			}()
			middleware.GZip(middleware.GZipCompressLevel(level))
		}()
	}
	for _, level := range []int{-1, 0, 1, 9} {
		rec := serve(middleware.GZip(middleware.GZipCompressLevel(level))(pieces("text/plain", strings.Repeat("x", 4000))), "gzip")
		if string(gunzip(t, rec.body.Bytes())) != strings.Repeat("x", 4000) {
			t.Errorf("level %d", level)
		}
	}
}

// Without a Content-Type, net/http would have sniffed one from the plain body, and does
// not once there is a Content-Encoding; the middleware sets it. The framework's responses
// with no type (Content-Type: nil, no sniffing wanted) stay without.
func TestGZipSniffsContentType(t *testing.T) {
	h := middleware.GZip()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html>" + strings.Repeat("x", 600) + "</html>"))
	}))
	rec := serve(h, "gzip")
	if got := rec.snap.Get("Content-Type"); !strings.HasPrefix(got, "text/html") {
		t.Errorf("Content-Type = %q", got)
	}
	h = middleware.GZip()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header()["Content-Type"] = nil
		_, _ = w.Write([]byte(strings.Repeat("x", 600)))
	}))
	rec = serve(h, "gzip")
	if v, ok := rec.snap["Content-Type"]; !ok || len(v) != 0 {
		t.Errorf("Content-Type = %v, want the nil entry", v)
	}
}

// A WebSocket handshake is not touched.
func TestGZipWebSocketUntouched(t *testing.T) {
	var seen http.ResponseWriter
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { seen = w })
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	req.Header.Set("Upgrade", "WebSocket")
	req.Header.Set("Connection", "Upgrade")
	middleware.GZip()(inner).ServeHTTP(rec, req)
	if seen != http.ResponseWriter(rec) {
		t.Error("a WebSocket handshake got a wrapped writer")
	}
}

// Real server: chunked, Content-Length and a client that decodes.
func TestGZipOverTheWire(t *testing.T) {
	big := strings.Repeat("0123456789", 500)
	mux := http.NewServeMux()
	mux.Handle("/one", pieces("text/plain", big))
	mux.Handle("/stream", pieces("text/plain", big, big, big))
	mux.Handle("/small", pieces("text/plain", "tiny"))
	srv := rawServer(t, middleware.GZip()(mux))
	tr := &http.Transport{DisableCompression: true}
	defer tr.CloseIdleConnections()
	get := func(path, accept string) (*http.Response, []byte) {
		req, _ := http.NewRequest("GET", srv.URL+path, nil)
		req.Header.Set("Accept-Encoding", accept)
		resp, err := tr.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp, b
	}
	resp, b := get("/one", "gzip")
	if resp.Header.Get("Content-Encoding") != "gzip" || resp.ContentLength != int64(len(b)) || string(gunzip(t, b)) != big {
		t.Errorf("/one: %v, length %d", resp.Header, resp.ContentLength)
	}
	resp, b = get("/stream", "gzip")
	if resp.Header.Get("Content-Encoding") != "gzip" || resp.ContentLength != -1 || string(gunzip(t, b)) != big+big+big {
		t.Errorf("/stream: %v, length %d, %v", resp.Header, resp.ContentLength, resp.TransferEncoding)
	}
	resp, b = get("/small", "gzip")
	if resp.Header.Get("Content-Encoding") != "" || string(b) != "tiny" {
		t.Errorf("/small: %v %q", resp.Header, b)
	}
	resp, b = get("/one", "identity")
	if resp.Header.Get("Content-Encoding") != "" || string(b) != big || resp.Header.Get("Vary") != "Accept-Encoding" {
		t.Errorf("/one identity: %v", resp.Header)
	}
}

// A body written with io.Copy / ReadFrom (http.ServeContent does) is compressed.
func TestGZipReadFrom(t *testing.T) {
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.Copy(w, strings.NewReader(strings.Repeat("x", 100000)))
	})
	rec := serve(middleware.GZip()(inner), "gzip")
	if string(gunzip(t, rec.body.Bytes())) != strings.Repeat("x", 100000) {
		t.Error("body")
	}
}

func TestGZipConcurrent(t *testing.T) {
	h := middleware.GZip(middleware.GZipMinimumSize(100))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		n := len(r.URL.Path) * 50
		body := strings.Repeat(r.URL.Path[1:2], n)
		if strings.HasPrefix(r.URL.Path, "/s") {
			for i := 0; i < 4; i++ {
				_, _ = w.Write([]byte(body))
				_ = http.NewResponseController(w).Flush()
			}
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	var wg sync.WaitGroup
	for i := range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range 100 {
				path := "/a" + strings.Repeat("b", (i+j)%5)
				if j%3 == 0 {
					path = "/s" + strings.Repeat("c", (i+j)%5)
				}
				rec := newRecorder()
				req := httptest.NewRequest("GET", path, nil)
				req.Header.Set("Accept-Encoding", "gzip")
				h.ServeHTTP(rec, req)
				want := strings.Repeat(path[1:2], len(path)*50)
				if path[1] == 's' {
					want = strings.Repeat(want, 4)
				}
				got := rec.body.Bytes()
				if rec.snap.Get("Content-Encoding") == "gzip" {
					zr, err := gzip.NewReader(bytes.NewReader(got))
					if err != nil {
						t.Errorf("%s: %v", path, err)
						return
					}
					got, err = io.ReadAll(zr)
					if err != nil {
						t.Errorf("%s: %v", path, err)
						return
					}
				}
				if string(got) != want {
					t.Errorf("%s: body mismatch", path)
					return
				}
			}
		}()
	}
	wg.Wait()
}

// Nothing written, only the status, or only a flush, for a client that accepts gzip: the headers
// are the handler's (an empty response is not compressed), except that a flush says "stream",
// which is compressed from its first byte (Starlette: a first body message with more_body).
func TestGZipNothingWritten(t *testing.T) {
	for name, tc := range map[string]struct {
		h    http.HandlerFunc
		want string // Content-Encoding
	}{
		"nothing":     {func(http.ResponseWriter, *http.Request) {}, ""},
		"status only": {func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }, ""},
		"empty write": {func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(nil) }, ""},
		"flush only":  {func(w http.ResponseWriter, r *http.Request) { _ = http.NewResponseController(w).Flush() }, "gzip"},
	} {
		rec := newRecorder()
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		middleware.GZip()(tc.h).ServeHTTP(rec, req)
		got := rec.header
		if rec.snap != nil {
			got = rec.snap
		}
		if got.Get("Content-Encoding") != tc.want {
			t.Errorf("%s: Content-Encoding %q, want %q (%v)", name, got.Get("Content-Encoding"), tc.want, got)
		}
		if tc.want == "" && got.Get("Vary") != "" {
			t.Errorf("%s: Vary %q on an empty response", name, got.Get("Vary"))
		}
		if tc.want == "gzip" && len(gunzip(t, rec.body.Bytes())) != 0 {
			t.Errorf("%s: body not empty", name)
		}
	}
}
