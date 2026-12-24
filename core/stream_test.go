package core

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
)

// Unit tests of the streaming results (P5-05) for what the golden test
// (stream_golden_test.go) cannot show: backpressure, flushing per item, what happens
// when the client goes away, channels, the build-time checks and the work after the
// stream.

// streamGoroutines returns the stacks of the goroutines that iterate a stream. With a
// non-empty owner only those whose stack has a frame of the test function owner (the
// iterator that the test wrote) count, so that parallel tests do not see each other's.
func streamGoroutines(owner string) string {
	buf := make([]byte, 1<<20)
	buf = buf[:runtime.Stack(buf, true)]
	var out []string
	for _, g := range strings.Split(string(buf), "\n\n") {
		if !strings.Contains(g, "responses.(*StreamingResponse).produce") && !strings.Contains(g, "core.(*streamPlan).each") {
			continue
		}
		if strings.Contains(g, "testing.tRunner") || (owner != "" && !strings.Contains(g, "core."+owner+".")) {
			continue
		}
		out = append(out, g)
	}
	return strings.Join(out, "\n\n")
}

// streamLeakCheck fails the test when a goroutine that iterates a stream of this test's
// iterators is still there at the end. It is for parallel tests; the iterator must be a
// function literal of the test function, which is what puts the test's name on the
// stack. A test whose producer is blocked in the framework (a channel) has no such
// frame and must not be parallel: it uses streamLeakCheckAll.
func streamLeakCheck(t testing.TB) {
	t.Helper()
	owner, _, _ := strings.Cut(t.Name(), "/")
	leakCheck(t, owner)
}

// streamLeakCheckAll counts every stream goroutine of the process. Use it in a test that
// is not parallel: parallel tests have not started while it runs.
func streamLeakCheckAll(t testing.TB) {
	t.Helper()
	leakCheck(t, "")
}

func leakCheck(t testing.TB, owner string) {
	t.Cleanup(func() {
		deadline := time.Now().Add(5 * time.Second)
		var leaked string
		for {
			if leaked = streamGoroutines(owner); leaked == "" || time.Now().After(deadline) {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if leaked != "" {
			t.Errorf("leaked stream goroutines:\n%s", leaked)
		}
	})
}

type slItem struct {
	N int `json:"n"`
}

func slServer(t *testing.T, a *App) *httptest.Server {
	t.Helper()
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer(a)
	t.Cleanup(s.Close)
	return s
}

// An item is flushed as soon as it is yielded: the client reads the first line while the
// handler's iterator waits for permission to yield the second (JSON Lines are
// delivered as they are produced).
func TestStreamFlushesEachItem(t *testing.T) {
	t.Parallel()
	streamLeakCheck(t)
	step := make(chan struct{})
	a := New()
	Get(a, "/s", func(context.Context, struct{}) (iter.Seq[slItem], error) {
		return func(yield func(slItem) bool) {
			for i := 1; i <= 3; i++ {
				if i > 1 {
					<-step
				}
				if !yield(slItem{i}) {
					return
				}
			}
		}, nil
	}, Name("s"))
	srv := slServer(t, a)
	resp, err := http.Get(srv.URL + "/s")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "application/jsonl" {
		t.Fatalf("Content-Type = %q", ct)
	}
	if len(resp.TransferEncoding) != 1 || resp.TransferEncoding[0] != "chunked" {
		t.Fatalf("TransferEncoding = %v, want chunked", resp.TransferEncoding)
	}
	if cl := resp.Header.Get("Content-Length"); cl != "" {
		t.Fatalf("Content-Length = %q", cl)
	}
	br := bufio.NewReader(resp.Body)
	for i := 1; i <= 3; i++ {
		line, err := br.ReadString('\n')
		if err != nil || line != fmt.Sprintf("{\"n\":%d}\n", i) {
			t.Fatalf("line %d = %q, %v", i, line, err)
		}
		if i < 3 {
			step <- struct{}{}
		}
	}
	if rest, err := io.ReadAll(br); err != nil || len(rest) != 0 {
		t.Fatalf("rest = %q, %v", rest, err)
	}
}

// A client that goes away ends the stream: the iterator's yield returns false and the
// producer goroutine exits (no leak), also when the iterator never ends by itself.
func TestStreamClientDisconnectStopsProducer(t *testing.T) {
	t.Parallel()
	streamLeakCheck(t)
	returned := make(chan struct{})
	var yielded atomic.Int64
	a := New()
	Get(a, "/inf", func(context.Context, struct{}) (iter.Seq[slItem], error) {
		return func(yield func(slItem) bool) {
			defer close(returned)
			for i := 0; ; i++ {
				yielded.Add(1)
				if !yield(slItem{i}) {
					return
				}
			}
		}, nil
	}, Name("inf"))
	srv := slServer(t, a)
	resp, err := http.Get(srv.URL + "/inf")
	if err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(resp.Body)
	if _, err := br.ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close() // the client goes away
	select {
	case <-returned:
	case <-time.After(5 * time.Second):
		t.Fatal("the iterator was not stopped after the client went away")
	}
	// Backpressure: an unread stream is not produced without bound (the channel of
	// capacity one, the socket buffers); it cannot have yielded the whole range.
	if n := yielded.Load(); n > 1_000_000 {
		t.Fatalf("yielded %d items", n)
	}
}

// Backpressure: a client that does not read makes the producer wait.
func TestStreamBackpressure(t *testing.T) {
	t.Parallel()
	streamLeakCheck(t)
	var yielded atomic.Int64
	done := make(chan struct{})
	a := New()
	payload := strings.Repeat("x", 64<<10)
	Get(a, "/inf", func(context.Context, struct{}) (iter.Seq[string], error) {
		return func(yield func(string) bool) {
			defer close(done)
			for {
				yielded.Add(1)
				if !yield(payload) {
					return
				}
			}
		}, nil
	}, Name("inf"))
	srv := slServer(t, a)
	resp, err := http.Get(srv.URL + "/inf")
	if err != nil {
		t.Fatal(err)
	}
	// Do not read; wait until the producer stops advancing.
	var last int64 = -1
	for i := 0; i < 100; i++ {
		time.Sleep(20 * time.Millisecond)
		n := yielded.Load()
		if n == last {
			break
		}
		last = n
	}
	n1 := yielded.Load()
	time.Sleep(100 * time.Millisecond)
	if n2 := yielded.Load(); n2 != n1 {
		t.Fatalf("the producer kept going without a reader: %d then %d", n1, n2)
	}
	resp.Body.Close()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the iterator was not stopped")
	}
}

// A <-chan T is a stream, too; closing it ends the response, and the cancellation of the
// request ends the read of an open one.
func TestStreamChannel(t *testing.T) {
	streamLeakCheckAll(t) // not parallel: the producer waits in the framework, see streamLeakCheck
	a := New()
	Get(a, "/c", func(context.Context, struct{}) (<-chan slItem, error) {
		ch := make(chan slItem, 3)
		for i := 1; i <= 3; i++ {
			ch <- slItem{i}
		}
		close(ch)
		return ch, nil
	}, Name("c"))
	Get(a, "/open", func(context.Context, struct{}) (<-chan slItem, error) {
		ch := make(chan slItem, 1)
		ch <- slItem{1}
		return ch, nil // never closed
	}, Name("open"))
	Get(a, "/bidi", func(context.Context, struct{}) (chan slItem, error) {
		ch := make(chan slItem, 1)
		ch <- slItem{7}
		close(ch)
		return ch, nil
	}, Name("bidi"))
	Get(a, "/nil", func(context.Context, struct{}) (<-chan slItem, error) { return nil, nil }, Name("nil"))
	srv := slServer(t, a)

	body := func(path string) string {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		return string(b)
	}
	if got := body("/c"); got != "{\"n\":1}\n{\"n\":2}\n{\"n\":3}\n" {
		t.Errorf("/c = %q", got)
	}
	if got := body("/bidi"); got != "{\"n\":7}\n" {
		t.Errorf("/bidi = %q", got)
	}
	if got := body("/nil"); got != "" {
		t.Errorf("/nil = %q, want an empty stream", got)
	}

	// The open channel: the client goes away after the first line.
	resp, err := http.Get(srv.URL + "/open")
	if err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(resp.Body)
	if line, err := br.ReadString('\n'); err != nil || line != "{\"n\":1}\n" {
		t.Fatalf("line = %q, %v", line, err)
	}
	resp.Body.Close()
}

// The result of a nil iterator function is an empty stream.
func TestStreamNilIterator(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/n", func(context.Context, struct{}) (iter.Seq[slItem], error) { return nil, nil }, Name("n"))
	rec := do(a, "GET", "/n")
	if rec.Code != 200 || rec.Body.Len() != 0 || rec.Header().Get("Content-Type") != "application/jsonl" {
		t.Fatalf("= %d %q %q", rec.Code, rec.Body, rec.Header())
	}
}

// An error that an iter.Seq2 yields before any item: the status line is already sent
// (the stream starts with the headers), the error is reported and the connection is cut.
func TestStreamErrorBeforeFirstItem(t *testing.T) {
	t.Parallel()
	streamLeakCheck(t)
	boom := errors.New("boom")
	a := New()
	Get(a, "/e", func(context.Context, struct{}) (iter.Seq2[slItem, error], error) {
		return func(yield func(slItem, error) bool) { yield(slItem{}, boom) }, nil
	}, Name("e"))
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
	rec := newFlushRecorder()
	c := &collector{}
	if !rec.serve(a, "/e", c) {
		t.Fatal("the connection was not aborted")
	}
	if rec.status != 200 || len(rec.chunks) != 0 {
		t.Fatalf("status %d, chunks %q", rec.status, rec.chunks)
	}
	if len(c.errs) != 1 || !errors.Is(c.errs[0], boom) {
		t.Fatalf("reported = %v", c.errs)
	}
}

// A panic in the iterator is recovered (it runs in another goroutine) and reported like
// the panic of a handler.
func TestStreamPanicInIterator(t *testing.T) {
	t.Parallel()
	streamLeakCheck(t)
	a := New()
	Get(a, "/p", func(context.Context, struct{}) (iter.Seq[slItem], error) {
		return func(yield func(slItem) bool) {
			yield(slItem{1})
			panic("kaboom")
		}, nil
	}, Name("p"))
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
	rec := newFlushRecorder()
	c := &collector{}
	if !rec.serve(a, "/p", c) {
		t.Fatal("the connection was not aborted")
	}
	if len(rec.chunks) != 1 || string(rec.chunks[0]) != "{\"n\":1}\n" {
		t.Fatalf("chunks = %q", rec.chunks)
	}
	var pe *srverr.PanicError
	if len(c.errs) != 1 || !errors.As(c.errs[0], &pe) || !strings.Contains(pe.Error(), "kaboom") {
		t.Fatalf("reported = %v", c.errs)
	}
}

// A nil *T item is not a T: it is a response validation error, as for a handler that
// returns a nil *T.
func TestStreamNilPointerItem(t *testing.T) {
	t.Parallel()
	streamLeakCheck(t)
	a := New()
	Get(a, "/ptr", func(context.Context, struct{}) (iter.Seq[*slItem], error) {
		return jlSeq(&slItem{1}, nil), nil
	}, Name("ptr"))
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
	rec := newFlushRecorder()
	c := &collector{}
	if !rec.serve(a, "/ptr", c) {
		t.Fatal("the connection was not aborted")
	}
	var rve *exceptions.ResponseValidationError
	if len(rec.chunks) != 1 || len(c.errs) != 1 || !errors.As(c.errs[0], &rve) {
		t.Fatalf("chunks %q, reported %v", rec.chunks, c.errs)
	}
}

// The status and the headers of the injected *Response, set before the iterator is
// returned, are applied; the BackgroundTasks run after the stream, not before.
func TestStreamInjectedResponseAndBackground(t *testing.T) {
	t.Parallel()
	streamLeakCheck(t)
	var order []string
	var mu sync.Mutex
	add := func(s string) { mu.Lock(); order = append(order, s); mu.Unlock() }
	a := New()
	Get(a, "/b", func(_ context.Context, in struct {
		Resp *responses.Response
		BG   *responses.BackgroundTasks
	}) (iter.Seq[slItem], error) {
		in.Resp.StatusCode = http.StatusAccepted
		in.Resp.Headers.Set("X-Mine", "1")
		in.BG.AddTask(func(context.Context) error { add("task"); return nil })
		return func(yield func(slItem) bool) {
			add("item1")
			yield(slItem{1})
			add("item2")
			yield(slItem{2})
		}, nil
	}, Name("b"))
	rec := do(a, "GET", "/b")
	if err := a.WaitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
	if rec.Code != 202 || rec.Header().Get("X-Mine") != "1" || rec.Body.String() != "{\"n\":1}\n{\"n\":2}\n" {
		t.Fatalf("= %d %v %q", rec.Code, rec.Header(), rec.Body)
	}
	if got := strings.Join(order, ","); got != "item1,item2,task" {
		t.Fatalf("order = %s", got)
	}
}

// The response class decides what a route that returns a stream may be.
func TestStreamBuildChecks(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		reg  func(r Registrar)
		want string
	}{
		{"raw stream of ints", func(r Registrar) {
			Get(r, "/x", func(context.Context, struct{}) (iter.Seq[int], error) { return nil, nil },
				Name("x"), ResponseClass[responses.StreamingResponse]())
		}, "must yield string or []byte"},
		{"html class", func(r Registrar) {
			Get(r, "/x", func(context.Context, struct{}) (iter.Seq[string], error) { return nil, nil },
				Name("x"), ResponseClass[responses.HTMLResponse]())
		}, "can use the response class StreamingResponse"},
		{"send-only channel", func(r Registrar) {
			Get(r, "/x", func(context.Context, struct{}) (chan<- int, error) { return nil, nil }, Name("x"))
		}, "unsupported response type"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := New()
			tc.reg(a)
			err := a.Build()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Build() = %v, want an error with %q", err, tc.want)
			}
		})
	}
}

// A raw stream with a dynamic item of another type fails when the item arrives.
func TestStreamRawBadItem(t *testing.T) {
	t.Parallel()
	streamLeakCheck(t)
	a := New()
	Get(a, "/r", func(context.Context, struct{}) (iter.Seq[any], error) {
		return jlSeq[any]("ok;", 42), nil
	}, Name("r"), ResponseClass[responses.StreamingResponse]())
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
	rec := newFlushRecorder()
	c := &collector{}
	if !rec.serve(a, "/r", c) {
		t.Fatal("the connection was not aborted")
	}
	if len(rec.chunks) != 1 || string(rec.chunks[0]) != "ok;" || len(c.errs) != 1 ||
		!strings.Contains(c.errs[0].Error(), "must yield string or []byte") {
		t.Fatalf("chunks %q, reported %v", rec.chunks, c.errs)
	}
}

// Many streams at once, each with its own iterator state (under -race).
func TestStreamConcurrent(t *testing.T) {
	t.Parallel()
	streamLeakCheck(t)
	a := New()
	Get(a, "/n/{count}", func(_ context.Context, in struct {
		Count int `path:"count"`
	}) (iter.Seq[slItem], error) {
		return func(yield func(slItem) bool) {
			for i := 0; i < in.Count; i++ {
				if !yield(slItem{i}) {
					return
				}
			}
		}, nil
	}, Name("n"))
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := do(a, "GET", fmt.Sprintf("/n/%d", i))
			var want strings.Builder
			for j := 0; j < i; j++ {
				fmt.Fprintf(&want, "{\"n\":%d}\n", j)
			}
			if rec.Code != 200 || rec.Body.String() != want.String() {
				t.Errorf("/n/%d = %d %q", i, rec.Code, rec.Body)
			}
		}()
	}
	wg.Wait()
}

func TestAppendPyJSON(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ in, want string }{
		{`{"a":1,"b":[1,2],"c":{"d":"x"}}`, `{"a": 1, "b": [1, 2], "c": {"d": "x"}}`},
		{`"a,b:c"`, `"a,b:c"`},
		{`"é☕😀"`, `"\u00e9\u2615\ud83d\ude00"`},
		{`"\"\\,:\n\u001f"`, `"\"\\,:\n\u001f"`},
		{"\"\x7f\"", `"\u007f"`},
		{`[]`, `[]`},
		{`{}`, `{}`},
		{`[[],{}]`, `[[], {}]`},
		{`"\\"`, `"\\"`},
	} {
		if got := string(appendPyJSON(nil, []byte(tc.in))); got != tc.want {
			t.Errorf("appendPyJSON(%s) = %s, want %s", tc.in, got, tc.want)
		}
	}
}

// An iterator may reuse the buffer it yields (it keeps filling one []byte): the response
// copies each chunk, so no later byte shows up in an earlier chunk (a data race under
// -race if it did not).
func TestStreamRawChunkBufferReuse(t *testing.T) {
	t.Parallel()
	streamLeakCheck(t)
	const n = 200
	a := New()
	Get(a, "/r", func(context.Context, struct{}) (iter.Seq[[]byte], error) {
		return func(yield func([]byte) bool) {
			buf := make([]byte, 5)
			for i := range n {
				copy(buf, fmt.Sprintf("%04d;", i))
				if !yield(buf) {
					return
				}
			}
		}, nil
	}, Name("r"), ResponseClass[responses.StreamingResponse]())
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
	rec := newFlushRecorder()
	if rec.serve(a, "/r", &collector{}) {
		t.Fatal("aborted")
	}
	// The flushes may merge neighbouring chunks (see coalescedEqual), so compare the bytes.
	var want strings.Builder
	for i := range n {
		fmt.Fprintf(&want, "%04d;", i)
	}
	if got := string(bytes.Join(rec.chunks, nil)); got != want.String() {
		t.Fatalf("body = %q, want %q", got, want.String())
	}
}

// A user-defined class that embeds StreamingResponse is a raw stream class, with the
// media type that its ResponseClass method gives.
type slVideo struct{ responses.StreamingResponse }

func (slVideo) ResponseClass() responses.ResponseClassInfo {
	return responses.ResponseClassInfo{MediaType: "video/mp4"}
}

func TestStreamEmbeddedStreamingResponseClass(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/v", func(context.Context, struct{}) (iter.Seq[string], error) {
		return jlSeq("a", "b"), nil
	}, Name("v"), ResponseClass[slVideo]())
	rec := do(a, "GET", "/v")
	if rec.Code != 200 || rec.Body.String() != "ab" || rec.Header().Get("Content-Type") != "video/mp4" {
		t.Fatalf("= %d %q %v", rec.Code, rec.Body, rec.Header())
	}
}

// failingWriter accepts the headers and fails the first body write, as a connection that
// was reset does, without the request context being cancelled.
type failingWriter struct{ nullStreamWriter }

func (w *failingWriter) Write([]byte) (int, error) { return 0, errors.New("connection reset") }

// A producer that waits for a channel must return when the response stops for a reason
// other than the cancellation of the request (here a failed write): the response waits
// for the producer, so a producer that did not hear about it would hang the request.
func TestStreamChannelProducerStopsWhenTheResponseStops(t *testing.T) {
	streamLeakCheckAll(t) // not parallel: the producer waits in the framework
	a := New()
	Get(a, "/open", func(context.Context, struct{}) (<-chan slItem, error) {
		ch := make(chan slItem, 1)
		ch <- slItem{1}
		return ch, nil // an open channel that never sends again
	}, Name("open"))
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		w := &failingWriter{nullStreamWriter{h: http.Header{}}}
		a.ServeHTTP(w, httptest.NewRequest("GET", "/open", nil))
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the request hangs: the producer that waits for the channel was not stopped")
	}
}

// A response class that renders a stream cannot be used by a handler that returns a model:
// that is a definition error at Build, not a failure of the first request.
func TestStreamClassNeedsAStream(t *testing.T) {
	t.Parallel()
	for name, class := range map[string]RouteOption{
		"EventSourceResponse": ResponseClass[responses.EventSourceResponse](),
		"StreamingResponse":   ResponseClass[responses.StreamingResponse](),
	} {
		a := New()
		Get(a, "/x", func(context.Context, struct{}) (slItem, error) { return slItem{}, nil }, Name("x"), class)
		err := a.Build()
		if err == nil || !strings.Contains(err.Error(), "renders a stream") || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: Build() = %v", name, err)
		}
		// any and a Responder may return a response of their own: not an error.
		b := New()
		Get(b, "/y", func(context.Context, struct{}) (any, error) { return nil, nil }, Name("y"), class)
		if err := b.Build(); err != nil {
			t.Errorf("%s with any: %v", name, err)
		}
	}
}
