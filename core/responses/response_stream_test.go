package responses

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"iter"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/internal/afterresp"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
)

// Expectations come from Starlette's tests/test_responses.py (the
// test_streaming_response*, test_sync_streaming_response and
// test_streaming_response_*_size tests, and the two disconnect tests) and from
// FastAPI's docs_src/custom_response/tutorial007/008 and stream_data/*.

// streamClient does not share connections with other tests: parallel tests
// would otherwise reuse (and race on) the pooled connections of http.DefaultClient
// when the OS hands a closed server's port to the next one.
var streamClient = &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}

// guard wraps content so that the test fails when an iteration of it is still
// running at the end of the test: a producer that was not stopped. The count is
// per call, so parallel tests do not see each other's producers.
func guard(t testing.TB, content iter.Seq2[[]byte, error]) iter.Seq2[[]byte, error] {
	t.Helper()
	var active atomic.Int32
	t.Cleanup(func() {
		deadline := time.Now().Add(30 * time.Second)
		for active.Load() != 0 {
			if time.Now().After(deadline) {
				t.Error("a streaming producer is still running")
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	})
	return func(yield func([]byte, error) bool) {
		active.Add(1)
		defer active.Add(-1)
		content(yield)
	}
}

// serveStream runs the Responder that mk builds for each request on a real
// server. The error of WriteResponse is delivered on the returned channel.
func serveStream(t *testing.T, mk func(r *http.Request) Responder) (*httptest.Server, <-chan error) {
	t.Helper()
	errc := make(chan error, 16)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		errc <- mk(req).WriteResponse(w, req)
	}))
	t.Cleanup(srv.Close)
	return srv, errc
}

func recvErr(t *testing.T, errc <-chan error) error {
	t.Helper()
	select {
	case err := <-errc:
		return err
	case <-time.After(30 * time.Second):
		t.Fatal("WriteResponse did not return")
		return nil
	}
}

func chunks(parts ...string) iter.Seq2[[]byte, error] {
	return func(yield func([]byte, error) bool) {
		for _, p := range parts {
			if !yield([]byte(p), nil) {
				return
			}
		}
	}
}

func get(t *testing.T, url, method string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := streamClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, string(b)
}

// test_streaming_response and test_sync_streaming_response
func TestStreamingResponseBody(t *testing.T) {
	t.Parallel()
	var numbers iter.Seq2[[]byte, error] = func(yield func([]byte, error) bool) {
		for i := 1; i <= 5; i++ {
			if !yield([]byte(strconv.Itoa(i)), nil) {
				return
			}
			if i != 5 && !yield([]byte(", "), nil) {
				return
			}
		}
	}
	srv, errc := serveStream(t, func(*http.Request) Responder { return NewStreamingResponse(guard(t, numbers), "text/plain") })
	res, body := get(t, srv.URL, http.MethodGet)
	if err := recvErr(t, errc); err != nil {
		t.Fatal(err)
	}
	if body != "1, 2, 3, 4, 5" {
		t.Errorf("body = %q", body)
	}
	if res.StatusCode != 200 {
		t.Errorf("status = %d", res.StatusCode)
	}
	if got := res.Header.Get("Content-Type"); got != "text/plain; charset=utf-8" {
		t.Errorf("Content-Type = %q", got)
	}
	// test_streaming_response_unknown_size
	if _, ok := res.Header["Content-Length"]; ok {
		t.Errorf("Content-Length = %q, want none", res.Header["Content-Length"])
	}
	if len(res.TransferEncoding) != 1 || res.TransferEncoding[0] != "chunked" {
		t.Errorf("TransferEncoding = %v, want chunked", res.TransferEncoding)
	}
}

// test_streaming_response_known_size
func TestStreamingResponseKnownSize(t *testing.T) {
	t.Parallel()
	srv, errc := serveStream(t, func(*http.Request) Responder {
		r := NewStreamingResponse(guard(t, chunks("hello", "world")), "")
		r.Headers = http.Header{"content-length": {"10"}}
		return r
	})
	res, body := get(t, srv.URL, http.MethodGet)
	if err := recvErr(t, errc); err != nil {
		t.Fatal(err)
	}
	if body != "helloworld" || res.Header.Get("Content-Length") != "10" {
		t.Errorf("body %q, Content-Length %q", body, res.Header.Get("Content-Length"))
	}
	if res.Header.Get("Content-Type") != "" {
		t.Errorf("Content-Type = %q, want none (Starlette sets no default)", res.Header.Get("Content-Type"))
	}
}

func TestStreamingResponseHeadersAndStatus(t *testing.T) {
	t.Parallel()
	original := http.Header{"X-A": {"1"}, "set-cookie": {"a=b", "c=d"}}
	r := &StreamingResponse{StatusCode: 201, Content: guard(t, chunks("x")), MediaType: "application/octet-stream", Headers: original}
	srv, errc := serveStream(t, func(*http.Request) Responder { return r })
	res, body := get(t, srv.URL, http.MethodGet)
	if err := recvErr(t, errc); err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 201 || body != "x" {
		t.Errorf("status %d body %q", res.StatusCode, body)
	}
	if res.Header.Get("X-A") != "1" || len(res.Header.Values("Set-Cookie")) != 2 {
		t.Errorf("headers = %v", res.Header)
	}
	if res.Header.Get("Content-Type") != "application/octet-stream" {
		t.Errorf("Content-Type = %q", res.Header.Get("Content-Type"))
	}
	if len(original) != 2 || original.Get("Content-Type") != "" {
		t.Errorf("Headers was modified: %v", original)
	}
	// A Content-Type in Headers wins over MediaType.
	r2 := &StreamingResponse{Content: guard(t, chunks("x")), MediaType: "text/plain", Headers: http.Header{"content-type": {"image/png"}}}
	srv2, errc2 := serveStream(t, func(*http.Request) Responder { return r2 })
	res2, _ := get(t, srv2.URL, http.MethodGet)
	recvErr(t, errc2)
	if got := res2.Header.Values("Content-Type"); len(got) != 1 || got[0] != "image/png" {
		t.Errorf("Content-Type = %v", got)
	}
}

// A StreamingResponse may be written more than once when Content can be iterated again.
func TestStreamingResponseReusable(t *testing.T) {
	t.Parallel()
	r := NewStreamingResponse(guard(t, chunks("a", "b")), "text/plain")
	for range 2 {
		rec := httptest.NewRecorder()
		if err := r.WriteResponse(rec, httptest.NewRequest("GET", "/", nil)); err != nil {
			t.Fatal(err)
		}
		if rec.Body.String() != "ab" {
			t.Fatalf("body = %q", rec.Body.String())
		}
	}
}

func TestStreamingResponseEmpty(t *testing.T) {
	t.Parallel()
	for _, c := range []iter.Seq2[[]byte, error]{chunks(), chunks("", "")} {
		srv, errc := serveStream(t, func(*http.Request) Responder { return NewStreamingResponse(guard(t, c), "text/plain") })
		res, body := get(t, srv.URL, http.MethodGet)
		if err := recvErr(t, errc); err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != 200 || body != "" {
			t.Errorf("status %d body %q", res.StatusCode, body)
		}
	}
}

func TestStreamingResponseNilContent(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	err := (&StreamingResponse{}).WriteResponse(rec, httptest.NewRequest("GET", "/", nil))
	if err == nil {
		t.Fatal("want an error")
	}
	if rec.Flushed || rec.Body.Len() != 0 || len(rec.Header()) != 0 {
		t.Errorf("something was written before the error: %v", rec.Header())
	}
}

func TestStreamingResponseInvalidStatus(t *testing.T) {
	t.Parallel()
	for _, status := range []int{-1, 99, 100, 102, 103, 1000} {
		var ran atomic.Bool
		r := &StreamingResponse{StatusCode: status, Content: func(yield func([]byte, error) bool) { ran.Store(true) }}
		rec := httptest.NewRecorder()
		if err := r.WriteResponse(rec, httptest.NewRequest("GET", "/", nil)); err == nil {
			t.Errorf("status %d: want an error", status)
		}
		if len(rec.Header()) != 0 || ran.Load() {
			t.Errorf("status %d: wrote or iterated before failing", status)
		}
	}
}

// 204 and 304 have no body: the producer is not run, Background still is.
func TestStreamingResponseBodylessStatus(t *testing.T) {
	t.Parallel()
	for _, status := range []int{204, 205, 304} {
		var ran, bg atomic.Bool
		r := &StreamingResponse{
			StatusCode: status,
			Content:    func(yield func([]byte, error) bool) { ran.Store(true); yield([]byte("x"), nil) },
			Background: &BackgroundTasks{},
		}
		r.Background.AddTask(func(context.Context) error { bg.Store(true); return nil })
		srv, errc := serveStream(t, func(*http.Request) Responder { return r })
		res, body := get(t, srv.URL, http.MethodGet)
		if err := recvErr(t, errc); err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != status || body != "" || ran.Load() || !bg.Load() {
			t.Errorf("status %d: got %d body %q producer ran %v background ran %v", status, res.StatusCode, body, ran.Load(), bg.Load())
		}
	}
}

func TestStreamingResponseHead(t *testing.T) {
	t.Parallel()
	var ran, bg atomic.Bool
	r := &StreamingResponse{
		MediaType:  "text/plain",
		Content:    func(yield func([]byte, error) bool) { ran.Store(true); yield([]byte("x"), nil) },
		Background: &BackgroundTasks{},
	}
	r.Background.AddTask(func(context.Context) error { bg.Store(true); return nil })
	srv, errc := serveStream(t, func(*http.Request) Responder { return r })
	res, body := get(t, srv.URL, http.MethodHead)
	if err := recvErr(t, errc); err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 200 || body != "" || res.Header.Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Errorf("status %d body %q headers %v", res.StatusCode, body, res.Header)
	}
	if ran.Load() || !bg.Load() {
		t.Errorf("producer ran %v (want false), background ran %v (want true)", ran.Load(), bg.Load())
	}
}

// The background tasks run after the last chunk, in order, with a context that
// outlives the request.
func TestStreamingResponseBackground(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var log []string
	add := func(s string) {
		mu.Lock()
		defer mu.Unlock()
		log = append(log, s)
	}
	bt := &BackgroundTasks{}
	bt.AddTask(func(context.Context) error { add("bg1"); return nil })
	bt.AddTask(func(context.Context) error { add("bg2"); return nil })
	content := func(yield func([]byte, error) bool) {
		for _, s := range []string{"a", "b"} {
			add("chunk " + s)
			if !yield([]byte(s), nil) {
				return
			}
		}
	}
	srv, errc := serveStream(t, func(*http.Request) Responder {
		return &StreamingResponse{Content: guard(t, content), MediaType: "text/plain", Background: bt}
	})
	_, body := get(t, srv.URL, http.MethodGet)
	if err := recvErr(t, errc); err != nil {
		t.Fatal(err)
	}
	if body != "ab" {
		t.Errorf("body = %q", body)
	}
	mu.Lock()
	defer mu.Unlock()
	if got := strings.Join(log, ","); got != "chunk a,chunk b,bg1,bg2" {
		t.Errorf("order = %s", got)
	}
}

func TestStreamingResponseBackgroundError(t *testing.T) {
	t.Parallel()
	bt := &BackgroundTasks{}
	bt.AddTask(func(context.Context) error { return errors.New("boom") })
	srv, errc := serveStream(t, func(*http.Request) Responder {
		return &StreamingResponse{Content: guard(t, chunks("a")), Background: bt}
	})
	_, body := get(t, srv.URL, http.MethodGet)
	var be *BackgroundError
	if err := recvErr(t, errc); !errors.As(err, &be) {
		t.Fatalf("err = %v, want *BackgroundError", err)
	}
	if body != "a" {
		t.Errorf("body = %q", body)
	}
}

// Every chunk is flushed as soon as it is produced.
func TestStreamingResponseFlushesEachChunk(t *testing.T) {
	t.Parallel()
	gate := make(chan struct{})
	content := func(yield func([]byte, error) bool) {
		if !yield([]byte("first\n"), nil) {
			return
		}
		select { // the second chunk is only produced once the client has seen the first
		case <-gate:
		case <-time.After(30 * time.Second):
		}
		yield([]byte("second\n"), nil)
	}
	srv, errc := serveStream(t, func(*http.Request) Responder { return NewStreamingResponse(guard(t, content), "text/plain") })
	res, err := streamClient.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	br := bufio.NewReader(res.Body)
	line, err := br.ReadString('\n')
	if err != nil || line != "first\n" {
		t.Fatalf("first line %q, %v", line, err)
	}
	close(gate)
	line, err = br.ReadString('\n')
	if err != nil || line != "second\n" {
		t.Fatalf("second line %q, %v", line, err)
	}
	if err := recvErr(t, errc); err != nil {
		t.Fatal(err)
	}
}

// The headers are sent before the first chunk is produced (Starlette sends
// http.response.start first).
func TestStreamingResponseHeadersBeforeFirstChunk(t *testing.T) {
	t.Parallel()
	gate := make(chan struct{})
	content := func(yield func([]byte, error) bool) {
		select {
		case <-gate:
		case <-time.After(30 * time.Second):
		}
		yield([]byte("late"), nil)
	}
	srv, errc := serveStream(t, func(*http.Request) Responder { return NewStreamingResponse(guard(t, content), "text/plain") })
	res, err := streamClient.Get(srv.URL) // returns when the headers arrive
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	close(gate)
	b, _ := io.ReadAll(res.Body)
	if string(b) != "late" {
		t.Errorf("body = %q", b)
	}
	recvErr(t, errc)
}

// An error from the producer after the response started is returned and the
// chunks before it were delivered; Background does not run.
func TestStreamingResponseProducerError(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	var bg atomic.Bool
	bt := &BackgroundTasks{}
	bt.AddTask(func(context.Context) error { bg.Store(true); return nil })
	content := func(yield func([]byte, error) bool) {
		if !yield([]byte("a"), nil) {
			return
		}
		if !yield([]byte("b"), nil) {
			return
		}
		if yield(nil, boom) {
			t.Error("the producer was not stopped by its error")
		}
	}
	srv, errc := serveStream(t, func(*http.Request) Responder {
		return &StreamingResponse{Content: guard(t, content), MediaType: "text/plain", Background: bt}
	})
	res, err := streamClient.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if got := recvErr(t, errc); !errors.Is(got, boom) {
		t.Errorf("err = %v, want boom", got)
	}
	if string(b) != "ab" || bg.Load() {
		t.Errorf("body %q background ran %v", b, bg.Load())
	}
}

// A panic in the producer must not crash the process: it is returned as an error.
func TestStreamingResponseProducerPanic(t *testing.T) {
	t.Parallel()
	cause := errors.New("cause")
	for _, v := range []any{"text", cause} {
		content := func(yield func([]byte, error) bool) {
			yield([]byte("a"), nil)
			panic(v)
		}
		rec := httptest.NewRecorder()
		err := NewStreamingResponse(guard(t, content), "text/plain").WriteResponse(rec, httptest.NewRequest("GET", "/", nil))
		var pe *srverr.PanicError
		if !errors.As(err, &pe) || pe.Value != v || len(pe.Stack) == 0 {
			t.Fatalf("err = %v, want *srverr.PanicError with value %v and a stack", err, v)
		}
		if isCause := v == any(cause); errors.Is(err, cause) != isCause {
			t.Errorf("errors.Is(cause) = %v for panic value %v", !isCause, v)
		}
	}
}

// test_streaming_response_stops_if_receiving_http_disconnect: an endless
// stream stops when the client goes away, the producer returns, and Background still runs.
func TestStreamingResponseClientDisconnect(t *testing.T) {
	t.Parallel()
	for name, waitsOnCtx := range map[string]bool{"producer ignores ctx": false, "producer waits on ctx": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			exited := make(chan struct{})
			var bg atomic.Bool
			bt := &BackgroundTasks{}
			bt.AddTask(func(context.Context) error { bg.Store(true); return nil })
			srv, errc := serveStream(t, func(req *http.Request) Responder {
				content := func(yield func([]byte, error) bool) {
					defer close(exited)
					for {
						if waitsOnCtx {
							// chunk, then wait for the disconnect without ever yielding again
							if !yield([]byte("chunk "), nil) {
								return
							}
							<-req.Context().Done()
							return
						}
						if !yield([]byte("chunk "), nil) {
							return
						}
					}
				}
				return &StreamingResponse{Content: guard(t, content), MediaType: "text/plain", Background: bt}
			})
			res, err := streamClient.Get(srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			buf := make([]byte, 6)
			if _, err := io.ReadFull(res.Body, buf); err != nil {
				t.Fatal(err)
			}
			res.Body.Close() // closes the connection
			err = recvErr(t, errc)
			if !errors.Is(err, ErrClientDisconnect) {
				t.Errorf("err = %v, want ErrClientDisconnect", err)
			}
			select {
			case <-exited:
			case <-time.After(30 * time.Second):
				t.Fatal("the producer did not stop")
			}
			// Starlette awaits the background task after the stream was
			// cancelled by a disconnect (the ASGI 2.3 path uvicorn uses for HTTP).
			if !bg.Load() {
				t.Error("Background did not run after a disconnect")
			}
		})
	}
}

// streamFailWriter is a ResponseWriter whose Write fails after n bytes
// (test_streaming_response_on_client_disconnects: the second send raises OSError).
type streamFailWriter struct {
	h     http.Header
	n     int
	wrote bytes.Buffer
}

func (f *streamFailWriter) Header() http.Header { return f.h }
func (f *streamFailWriter) WriteHeader(int)     {}
func (f *streamFailWriter) Write(p []byte) (int, error) {
	if f.wrote.Len() >= f.n {
		return 0, io.ErrClosedPipe
	}
	return f.wrote.Write(p)
}

func TestStreamingResponseWriteError(t *testing.T) {
	t.Parallel()
	exited := make(chan struct{})
	content := func(yield func([]byte, error) bool) {
		defer close(exited)
		for yield([]byte("chunk"), nil) {
		}
	}
	w := &streamFailWriter{h: http.Header{}, n: 1}
	err := NewStreamingResponse(guard(t, content), "").WriteResponse(w, httptest.NewRequest("GET", "/", nil))
	if !errors.Is(err, ErrClientDisconnect) || !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("err = %v, want ErrClientDisconnect wrapping the write error", err)
	}
	if w.wrote.String() != "chunk" {
		t.Errorf("wrote %q", w.wrote.String())
	}
	select {
	case <-exited:
	default:
		t.Error("WriteResponse returned before the producer exited")
	}
}

// A cancelled request context stops a producer that is waiting for data.
func TestStreamingResponseCancelledContext(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest("GET", "/", nil).WithContext(ctx)
	exited := make(chan struct{})
	content := func(yield func([]byte, error) bool) {
		defer close(exited)
		<-ctx.Done()
		yield([]byte("x"), nil)
	}
	go func() { time.Sleep(20 * time.Millisecond); cancel() }()
	rec := httptest.NewRecorder()
	err := NewStreamingResponse(guard(t, content), "").WriteResponse(rec, req)
	if !errors.Is(err, ErrClientDisconnect) || !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
	if rec.Body.Len() != 0 {
		t.Errorf("body = %q", rec.Body.String())
	}
	<-exited
}

// An expired (not cancelled) context is not a disconnect.
func TestStreamingResponseDeadline(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	req := httptest.NewRequest("GET", "/", nil).WithContext(ctx)
	content := func(yield func([]byte, error) bool) {
		<-ctx.Done()
		yield([]byte("x"), nil)
	}
	err := NewStreamingResponse(guard(t, content), "").WriteResponse(httptest.NewRecorder(), req)
	if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrClientDisconnect) {
		t.Errorf("err = %v", err)
	}
}

// Backpressure: a client that does not read stalls the producer after a
// bounded number of chunks (the channel holds one).
func TestStreamingResponseBackpressure(t *testing.T) {
	t.Parallel()
	const chunkSize = 4 << 20
	var produced atomic.Int64
	exited := make(chan struct{})
	content := func(yield func([]byte, error) bool) {
		defer close(exited)
		chunk := make([]byte, chunkSize)
		for {
			produced.Add(1)
			if !yield(chunk, nil) {
				return
			}
		}
	}
	srv, errc := serveStream(t, func(*http.Request) Responder { return NewStreamingResponse(guard(t, content), "") })
	res, err := streamClient.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	// Nobody reads: the count must settle. Sample until it has not changed for
	// 300 ms (convergence, not a fixed delay, so a loaded machine only makes
	// the test slower).
	settled := waitSettled(t, &produced, 300*time.Millisecond)
	// 64 chunks would be 256 MiB: far more than socket buffers, the channel and
	// the in-flight chunk can absorb.
	if settled > 32 {
		t.Errorf("produced %d chunks while nobody read: no backpressure", settled)
	}
	// Reading makes it progress again.
	if _, err := io.CopyN(io.Discard, res.Body, 3*chunkSize); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(30 * time.Second)
	for produced.Load() <= settled && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if produced.Load() <= settled {
		t.Errorf("no progress after reading: still %d chunks", settled)
	}
	res.Body.Close()
	if err := recvErr(t, errc); !errors.Is(err, ErrClientDisconnect) {
		t.Errorf("err = %v", err)
	}
	<-exited
}

// waitSettled returns the value of n once it has stayed the same for quiet.
func waitSettled(t *testing.T, n *atomic.Int64, quiet time.Duration) int64 {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	last, since := n.Load(), time.Now()
	for time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		if v := n.Load(); v != last {
			last, since = v, time.Now()
		} else if time.Since(since) >= quiet {
			return last
		}
	}
	t.Fatalf("the counter did not settle (at %d)", last)
	return last
}

// A slow consumer receives every chunk, in order.
func TestStreamingResponseSlowConsumer(t *testing.T) {
	t.Parallel()
	const n = 50
	content := func(yield func([]byte, error) bool) {
		for i := range n {
			if !yield([]byte(fmt.Sprintf("%03d\n", i)), nil) {
				return
			}
		}
	}
	srv, errc := serveStream(t, func(*http.Request) Responder { return NewStreamingResponse(guard(t, content), "text/plain") })
	res, err := streamClient.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	sc := bufio.NewScanner(res.Body)
	i := 0
	for sc.Scan() {
		if sc.Text() != fmt.Sprintf("%03d", i) {
			t.Fatalf("line %d = %q", i, sc.Text())
		}
		i++
		if i%10 == 0 {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if i != n {
		t.Errorf("got %d lines, want %d", i, n)
	}
	if err := recvErr(t, errc); err != nil {
		t.Fatal(err)
	}
}

// A single chunk much larger than any buffer.
func TestStreamingResponseHugeChunk(t *testing.T) {
	t.Parallel()
	big := make([]byte, 48<<20+7)
	for i := range big {
		big[i] = byte(i * 31)
	}
	content := func(yield func([]byte, error) bool) {
		yield(big, nil)
		yield([]byte("tail"), nil)
	}
	srv, errc := serveStream(t, func(*http.Request) Responder {
		return NewStreamingResponse(guard(t, content), "application/octet-stream")
	})
	res, err := streamClient.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	h := crc32.NewIEEE()
	n, err := io.Copy(h, res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if n != int64(len(big)+4) {
		t.Errorf("received %d bytes, want %d", n, len(big)+4)
	}
	if err := recvErr(t, errc); err != nil {
		t.Fatal(err)
	}
	h2 := crc32.NewIEEE()
	h2.Write(big)
	h2.Write([]byte("tail"))
	if h.Sum32() != h2.Sum32() {
		t.Error("body differs")
	}
}

// tutorial007: the same chunk 10 times.
func TestStreamingResponseTutorial007(t *testing.T) {
	t.Parallel()
	content := func(yield func([]byte, error) bool) {
		for range 10 {
			if !yield([]byte("some fake video bytes"), nil) {
				return
			}
		}
	}
	srv, errc := serveStream(t, func(*http.Request) Responder { return NewStreamingResponse(guard(t, content), "") })
	_, body := get(t, srv.URL, http.MethodGet)
	if err := recvErr(t, errc); err != nil {
		t.Fatal(err)
	}
	if body != strings.Repeat("some fake video bytes", 10) {
		t.Errorf("body = %q", body)
	}
}

// tutorial008 / stream_data tutorial002: a reader streamed with a media type.
func TestStreamingResponseReader(t *testing.T) {
	t.Parallel()
	data := bytes.Repeat([]byte("0123456789"), 20000) // several 32 KiB chunks
	rc := &closeSpy{Reader: bytes.NewReader(data)}
	srv, errc := serveStream(t, func(req *http.Request) Responder {
		return NewStreamingResponse(StreamReader(req.Context(), rc), "image/png")
	})
	res, body := get(t, srv.URL, http.MethodGet)
	if err := recvErr(t, errc); err != nil {
		t.Fatal(err)
	}
	if body != string(data) || res.Header.Get("Content-Type") != "image/png" {
		t.Errorf("body length %d, Content-Type %q", len(body), res.Header.Get("Content-Type"))
	}
	if rc.closed.Load() != 1 {
		t.Errorf("reader closed %d times, want 1", rc.closed.Load())
	}
}

type closeSpy struct {
	io.Reader
	closed atomic.Int32
}

func (c *closeSpy) Close() error { c.closed.Add(1); return nil }

// A reader error is returned by WriteResponse.
func TestStreamingResponseReaderError(t *testing.T) {
	t.Parallel()
	boom := errors.New("read failed")
	r := io.MultiReader(strings.NewReader("abc"), &streamErrReader{boom})
	rec := httptest.NewRecorder()
	err := NewStreamingResponse(StreamReader(context.Background(), r), "text/plain").
		WriteResponse(rec, httptest.NewRequest("GET", "/", nil))
	if !errors.Is(err, boom) {
		t.Errorf("err = %v", err)
	}
	if rec.Body.String() != "abc" {
		t.Errorf("body = %q", rec.Body.String())
	}
}

type streamErrReader struct{ err error }

func (e *streamErrReader) Read([]byte) (int, error) { return 0, e.err }

// A disconnect closes a reader that is blocked in Read, so that the producer
// stops (io.Pipe never returns on its own).
func TestStreamingResponseReaderBlockedAtDisconnect(t *testing.T) {
	t.Parallel()
	pr, pw := io.Pipe()
	go func() { pw.Write([]byte("hello")) }()
	srv, errc := serveStream(t, func(req *http.Request) Responder {
		return NewStreamingResponse(StreamReader(req.Context(), pr), "text/plain")
	})
	res, err := streamClient.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 5)
	if _, err := io.ReadFull(res.Body, buf); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if err := recvErr(t, errc); !errors.Is(err, ErrClientDisconnect) {
		t.Errorf("err = %v", err)
	}
	if _, err := pw.Write([]byte("x")); !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("the pipe was not closed: %v", err)
	}
}

// StreamReader returns every chunk in its own slice: the consumer may keep it.
func TestStreamReaderChunksAreIndependent(t *testing.T) {
	t.Parallel()
	var kept [][]byte
	for c, err := range StreamReader(context.Background(), io.MultiReader(strings.NewReader("ab"), strings.NewReader("cd"))) {
		if err != nil {
			t.Fatal(err)
		}
		kept = append(kept, c)
	}
	if got := string(bytes.Join(kept, nil)); got != "abcd" {
		t.Errorf("joined = %q", got)
	}
	if len(kept) > 1 && &kept[0][0] == &kept[1][0] {
		t.Error("chunks share storage")
	}
}

// Leaving the loop early closes the reader.
func TestStreamReaderBreakCloses(t *testing.T) {
	t.Parallel()
	rc := &closeSpy{Reader: strings.NewReader(strings.Repeat("x", 200000))}
	for range StreamReader(context.Background(), rc) {
		break
	}
	if rc.closed.Load() != 1 {
		t.Errorf("closed %d times", rc.closed.Load())
	}
}

func TestStreamReaderCancelledContext(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rc := &closeSpy{Reader: strings.NewReader("data")}
	var got error
	for _, err := range StreamReader(ctx, rc) {
		got = err
	}
	if !errors.Is(got, context.Canceled) {
		t.Errorf("err = %v", got)
	}
	if rc.closed.Load() != 1 {
		t.Errorf("closed %d times", rc.closed.Load())
	}
}

func TestStreamChunks(t *testing.T) {
	t.Parallel()
	// iter.Seq of strings and of []byte (stream_data tutorial001: str and bytes).
	lines := func(yield func(string) bool) {
		for _, l := range []string{"Rick", "Morty"} {
			if !yield(l) {
				return
			}
		}
	}
	rec := httptest.NewRecorder()
	if err := NewStreamingResponse(guard(t, StreamChunks(lines)), "text/plain").WriteResponse(rec, httptest.NewRequest("GET", "/", nil)); err != nil {
		t.Fatal(err)
	}
	if rec.Body.String() != "RickMorty" {
		t.Errorf("body = %q", rec.Body.String())
	}
	bs := func(yield func([]byte) bool) { _ = yield([]byte("a")) && yield([]byte("b")) }
	rec = httptest.NewRecorder()
	if err := NewStreamingResponse(guard(t, StreamChunks(bs)), "").WriteResponse(rec, httptest.NewRequest("GET", "/", nil)); err != nil {
		t.Fatal(err)
	}
	if rec.Body.String() != "ab" {
		t.Errorf("body = %q", rec.Body.String())
	}
	// Early exit propagates to the source.
	var stopped bool
	src := func(yield func(string) bool) {
		defer func() { stopped = true }()
		for yield("x") {
		}
	}
	for range StreamChunks(src) {
		break
	}
	if !stopped {
		t.Error("source was not stopped")
	}
}

func TestStreamChunksErr(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	src := func(yield func(string, error) bool) { _ = yield("a", nil) && yield("", boom) }
	rec := httptest.NewRecorder()
	err := NewStreamingResponse(guard(t, StreamChunksErr(src)), "").WriteResponse(rec, httptest.NewRequest("GET", "/", nil))
	if !errors.Is(err, boom) || rec.Body.String() != "a" {
		t.Errorf("err %v body %q", err, rec.Body.String())
	}
}

func BenchmarkStreamingResponse(b *testing.B) {
	chunk := bytes.Repeat([]byte("x"), 1024)
	content := func(yield func([]byte, error) bool) {
		for range 64 {
			if !yield(chunk, nil) {
				return
			}
		}
	}
	r := NewStreamingResponse(content, "application/octet-stream")
	req := httptest.NewRequest("GET", "/", nil)
	b.ReportAllocs()
	for b.Loop() {
		rec := httptest.NewRecorder()
		if err := r.WriteResponse(rec, req); err != nil {
			b.Fatal(err)
		}
	}
}

// --- afterresp.Sink -------------------------------------------------------

// sinkCtx returns a request whose context has a Sink that records the run
// function it receives.
func sinkRequest(got *[]func(context.Context) error) *http.Request {
	ctx := afterresp.WithSink(context.Background(), func(run func(context.Context) error) {
		*got = append(*got, run)
	})
	return httptest.NewRequest("GET", "/", nil).WithContext(ctx)
}

// With a Sink the tasks are handed over, not run, and WriteResponse returns.
func TestStreamingResponseBackgroundSink(t *testing.T) {
	t.Parallel()
	var order []string
	bt := &BackgroundTasks{}
	bt.AddTask(func(context.Context) error { order = append(order, "1"); return nil })
	bt.AddTask(func(context.Context) error { order = append(order, "2"); return errors.New("stop") })
	bt.AddTask(func(context.Context) error { order = append(order, "3"); return nil })
	var got []func(context.Context) error
	req := sinkRequest(&got)
	rec := httptest.NewRecorder()
	r := &StreamingResponse{Content: guard(t, chunks("a", "b")), Background: bt}
	if err := r.WriteResponse(rec, req); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || len(order) != 0 || rec.Body.String() != "ab" {
		t.Fatalf("handed over %d, ran %v, body %q", len(got), order, rec.Body.String())
	}
	bt.AddTask(func(context.Context) error { order = append(order, "late"); return nil })
	err := got[0](context.Background())
	var be *BackgroundError
	if !errors.As(err, &be) || strings.Join(order, ",") != "1,2" {
		t.Errorf("err = %v, ran %v; want *BackgroundError after tasks 1,2", err, order)
	}
}

// A task that takes 10 s must not delay the end of the stream.
func TestStreamingResponseSinkDoesNotDelayEnd(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	var mu sync.Mutex
	var runs []func(context.Context) error
	bt := &BackgroundTasks{}
	bt.AddTask(func(context.Context) error { <-release; return nil })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		ctx := afterresp.WithSink(req.Context(), func(run func(context.Context) error) {
			mu.Lock()
			runs = append(runs, run)
			mu.Unlock()
		})
		r := &StreamingResponse{Content: guard(t, chunks("a", "b")), Background: bt, MediaType: "text/plain"}
		_ = r.WriteResponse(w, req.WithContext(ctx))
	}))
	t.Cleanup(srv.Close)
	done := make(chan string, 1)
	go func() {
		res, err := streamClient.Get(srv.URL)
		if err != nil {
			done <- err.Error()
			return
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		if err != nil {
			done <- err.Error()
			return
		}
		done <- string(b)
	}()
	select {
	case got := <-done:
		if got != "ab" {
			t.Errorf("body = %q", got)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the end of the stream waited for the background task")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(runs) != 1 {
		t.Errorf("handed over %d task lists", len(runs))
	}
}

// Without a Sink a producer error still skips the tasks; with one, nothing is handed over.
func TestStreamingResponseSinkSkippedOnProducerError(t *testing.T) {
	t.Parallel()
	bt := &BackgroundTasks{}
	bt.AddTask(func(context.Context) error { return nil })
	var got []func(context.Context) error
	content := func(yield func([]byte, error) bool) { yield(nil, errors.New("boom")) }
	r := &StreamingResponse{Content: guard(t, content), Background: bt}
	if err := r.WriteResponse(httptest.NewRecorder(), sinkRequest(&got)); err == nil || len(got) != 0 {
		t.Errorf("err = %v, handed over %d", err, len(got))
	}
}

// After a disconnect the tasks are handed to the Sink, too, and the
// disconnect error is returned as it is.
func TestStreamingResponseSinkAfterDisconnect(t *testing.T) {
	t.Parallel()
	bt := &BackgroundTasks{}
	bt.AddTask(func(context.Context) error { return nil })
	var got []func(context.Context) error
	content := func(yield func([]byte, error) bool) {
		for yield([]byte("x"), nil) {
		}
	}
	w := &streamFailWriter{h: http.Header{}, n: 1}
	r := &StreamingResponse{Content: guard(t, content), Background: bt}
	err := r.WriteResponse(w, sinkRequest(&got))
	if !errors.Is(err, ErrClientDisconnect) || len(got) != 1 {
		t.Errorf("err = %v, handed over %d", err, len(got))
	}
}

// Without a Sink and after a disconnect a failing task is joined to the disconnect error.
func TestStreamingResponseDisconnectBackgroundError(t *testing.T) {
	t.Parallel()
	bt := &BackgroundTasks{}
	bt.AddTask(func(context.Context) error { return errors.New("task failed") })
	content := func(yield func([]byte, error) bool) {
		for yield([]byte("x"), nil) {
		}
	}
	w := &streamFailWriter{h: http.Header{}, n: 1}
	err := (&StreamingResponse{Content: guard(t, content), Background: bt}).WriteResponse(w, httptest.NewRequest("GET", "/", nil))
	var be *BackgroundError
	if !errors.Is(err, ErrClientDisconnect) || !errors.As(err, &be) {
		t.Errorf("err = %v", err)
	}
}

// --- Content-Length -------------------------------------------------------

func TestStreamingResponseContentLengthTooShort(t *testing.T) {
	t.Parallel()
	var bg atomic.Bool
	bt := &BackgroundTasks{}
	bt.AddTask(func(context.Context) error { bg.Store(true); return nil })
	srv, errc := serveStream(t, func(*http.Request) Responder {
		return &StreamingResponse{Content: guard(t, chunks("abc")), Background: bt, Headers: http.Header{"Content-Length": {"10"}}}
	})
	res, err := streamClient.Get(srv.URL)
	if err == nil {
		io.Copy(io.Discard, res.Body)
		res.Body.Close()
	}
	got := recvErr(t, errc)
	if got == nil || errors.Is(got, ErrClientDisconnect) || bg.Load() {
		t.Errorf("err = %v, background ran %v; want a plain error and no background", got, bg.Load())
	}
}

func TestStreamingResponseContentLengthTooLong(t *testing.T) {
	t.Parallel()
	srv, errc := serveStream(t, func(*http.Request) Responder {
		return &StreamingResponse{Content: guard(t, chunks("abc", "def")), Headers: http.Header{"Content-Length": {"4"}}}
	})
	res, err := streamClient.Get(srv.URL)
	if err == nil {
		io.Copy(io.Discard, res.Body)
		res.Body.Close()
	}
	got := recvErr(t, errc)
	if !errors.Is(got, http.ErrContentLength) || errors.Is(got, ErrClientDisconnect) {
		t.Errorf("err = %v, want http.ErrContentLength and not a disconnect", got)
	}
}

// --- determinism ----------------------------------------------------------

// A context error that the producer yields after a cancellation is always the disconnect.
func TestStreamingResponseProducerContextErrorIsDisconnect(t *testing.T) {
	t.Parallel()
	for range 200 {
		ctx, cancel := context.WithCancel(context.Background())
		req := httptest.NewRequest("GET", "/", nil).WithContext(ctx)
		content := func(yield func([]byte, error) bool) {
			cancel()
			yield(nil, ctx.Err())
		}
		err := NewStreamingResponse(guard(t, content), "").WriteResponse(httptest.NewRecorder(), req)
		if !errors.Is(err, ErrClientDisconnect) {
			t.Fatalf("err = %v, want ErrClientDisconnect", err)
		}
	}
}

// --- cookies --------------------------------------------------------------

func TestStreamingResponseCookies(t *testing.T) {
	t.Parallel()
	r := NewStreamingResponse(guard(t, chunks("x")), "")
	r.SetCookie(&http.Cookie{Name: "a", Value: "b"})
	r.DeleteCookie("c", "", "")
	rec := record(t, r)
	got := rec.Header().Values("Set-Cookie")
	if len(got) != 2 || got[0] != "a=b; Path=/; SameSite=lax" || !strings.Contains(got[1], "Max-Age=0") {
		t.Errorf("Set-Cookie = %q", got)
	}
}

// --- adapters -------------------------------------------------------------

// A reader that must stay open is not closed, at the end or at a cancellation.
func TestStreamReaderKeepOpen(t *testing.T) {
	t.Parallel()
	rc := &closeSpy{Reader: strings.NewReader("data")}
	var out []byte
	for c, err := range StreamReader(context.Background(), rc, StreamReaderKeepOpen()) {
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, c...)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for range StreamReader(ctx, rc, StreamReaderKeepOpen()) {
	}
	time.Sleep(20 * time.Millisecond) // an AfterFunc would have run by now
	if string(out) != "data" || rc.closed.Load() != 0 {
		t.Errorf("out %q, closed %d times", out, rc.closed.Load())
	}
}

func TestStreamChan(t *testing.T) {
	t.Parallel()
	ch := make(chan string, 3)
	ch <- "a"
	ch <- "b"
	close(ch)
	var got []byte
	for c, err := range StreamChan(context.Background(), ch) {
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, c...)
	}
	if string(got) != "ab" {
		t.Errorf("got %q", got)
	}
	// A cancellation ends a stream that waits for data.
	ctx, cancel := context.WithCancel(context.Background())
	never := make(chan []byte)
	go func() { time.Sleep(10 * time.Millisecond); cancel() }()
	var last error
	for _, err := range StreamChan(ctx, never) {
		last = err
	}
	if !errors.Is(last, context.Canceled) {
		t.Errorf("err = %v", last)
	}
	// Stopping the iteration returns.
	one := make(chan string, 1)
	one <- "x"
	for range StreamChan(context.Background(), one) {
		break
	}
}
