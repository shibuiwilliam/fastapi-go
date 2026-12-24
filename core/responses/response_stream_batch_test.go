package responses

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// opWriter is a ResponseWriter that records what was written and what has been
// flushed, so a test can tell which bytes would still sit in a buffer.
type opWriter struct {
	mu        sync.Mutex
	h         http.Header
	body      bytes.Buffer
	flushedTo int // len(body) at the last Flush
	flushes   int
	onFlush   chan struct{}
}

func newOpWriter() *opWriter {
	return &opWriter{h: http.Header{}, onFlush: make(chan struct{}, 4096)}
}

func (w *opWriter) Header() http.Header { return w.h }
func (w *opWriter) WriteHeader(int)     {}
func (w *opWriter) Write(b []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.body.Write(b)
}
func (w *opWriter) Flush() {
	w.mu.Lock()
	w.flushes++
	w.flushedTo = w.body.Len()
	w.mu.Unlock()
	select {
	case w.onFlush <- struct{}{}:
	default:
	}
}

// state returns the bytes written, the bytes flushed and the number of flushes.
func (w *opWriter) state() (written, flushed, flushes int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.body.Len(), w.flushedTo, w.flushes
}

// A producer that does not wait gets its chunks written in batches: the flushes
// are far fewer than the chunks (one per chunk would be one write system call
// per line of a JSON Lines stream), every byte arrives in order, and nothing is
// left unflushed when WriteResponse returns.
func TestStreamingResponseBatchesFlushes(t *testing.T) {
	t.Parallel()
	const n = 2000
	var want bytes.Buffer
	content := func(yield func([]byte, error) bool) {
		for i := range n {
			if !yield([]byte(fmt.Sprintf("line %05d\n", i)), nil) {
				return
			}
		}
	}
	for i := range n {
		fmt.Fprintf(&want, "line %05d\n", i)
	}
	w := newOpWriter()
	if err := NewStreamingResponse(guard(t, content), "text/plain").WriteResponse(w, httptest.NewRequest("GET", "/", nil)); err != nil {
		t.Fatal(err)
	}
	written, flushed, flushes := w.state()
	if !bytes.Equal(w.body.Bytes(), want.Bytes()) {
		t.Fatalf("body differs (%d bytes, want %d)", written, want.Len())
	}
	if flushed != written {
		t.Errorf("%d of %d bytes were left unflushed at the end", written-flushed, written)
	}
	// 22 KB in total: at least the headers' flush and the final one; far fewer than a flush per chunk.
	if flushes > n/10 {
		t.Errorf("%d flushes for %d chunks: the flushes are not batched", flushes, n)
	}
}

// When the producer waits, what was produced so far is flushed before the wait
// is over: every chunk is observable (flushed) while the producer still holds
// back the next one.
func TestStreamingResponseFlushesBeforeTheProducerWaits(t *testing.T) {
	t.Parallel()
	const n = 5
	w := newOpWriter()
	content := func(yield func([]byte, error) bool) {
		for i := range n {
			if !yield([]byte(fmt.Sprintf("c%d\n", i)), nil) {
				return
			}
			// Wait for the chunk to be flushed; a response that held it back would hang here.
			deadline := time.After(20 * time.Second)
			for {
				if _, flushed, _ := w.state(); flushed >= 3*(i+1) {
					break
				}
				select {
				case <-w.onFlush:
				case <-deadline:
					t.Errorf("chunk %d was not flushed while the producer waited", i)
					return
				}
			}
		}
	}
	if err := NewStreamingResponse(guard(t, content), "text/plain").WriteResponse(w, httptest.NewRequest("GET", "/", nil)); err != nil {
		t.Fatal(err)
	}
	if got := w.body.String(); got != "c0\nc1\nc2\nc3\nc4\n" {
		t.Errorf("body = %q", got)
	}
}

// A chunk of at least the flush size is flushed even when more chunks follow
// without a wait.
func TestStreamingResponseFlushesLargeChunks(t *testing.T) {
	t.Parallel()
	big := bytes.Repeat([]byte("x"), 64<<10)
	content := func(yield func([]byte, error) bool) {
		for range 8 {
			if !yield(big, nil) {
				return
			}
		}
	}
	w := newOpWriter()
	if err := NewStreamingResponse(guard(t, content), "").WriteResponse(w, httptest.NewRequest("GET", "/", nil)); err != nil {
		t.Fatal(err)
	}
	if _, _, flushes := w.state(); flushes < 8 {
		t.Errorf("%d flushes for 8 chunks of 64 KiB", flushes)
	}
}

// An error of the producer in the middle of the stream: the chunks before it
// are flushed (not left in a buffer that the aborted connection drops) before
// the error is returned.
func TestStreamingResponseFlushesBeforeAProducerError(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	content := func(yield func([]byte, error) bool) {
		for i := range 10 {
			if !yield([]byte(fmt.Sprintf("c%d\n", i)), nil) {
				return
			}
		}
		yield(nil, boom)
	}
	w := newOpWriter()
	err := NewStreamingResponse(guard(t, content), "text/plain").WriteResponse(w, httptest.NewRequest("GET", "/", nil))
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	written, flushed, _ := w.state()
	if written != 30 || flushed != written {
		t.Errorf("written %d, flushed %d: the chunks before the error must all be flushed", written, flushed)
	}
}

// The same for the ending of a stream that has a Content-Length which it does not meet.
func TestStreamingResponseFlushesBeforeALengthError(t *testing.T) {
	t.Parallel()
	content := func(yield func([]byte, error) bool) {
		for range 10 {
			if !yield([]byte("abc"), nil) {
				return
			}
		}
	}
	w := newOpWriter()
	r := &StreamingResponse{Content: guard(t, content), Headers: http.Header{"Content-Length": {"100"}}}
	if err := r.WriteResponse(w, httptest.NewRequest("GET", "/", nil)); err == nil {
		t.Fatal("want an error: the stream is shorter than its Content-Length")
	}
	written, flushed, _ := w.state()
	if written != 30 || flushed != written {
		t.Errorf("written %d, flushed %d", written, flushed)
	}
}

// A stream that exceeds its Content-Length: the bytes that fit were flushed before the error.
func TestStreamingResponseFlushesBeforeAnOverflow(t *testing.T) {
	t.Parallel()
	content := func(yield func([]byte, error) bool) {
		for range 10 {
			if !yield([]byte("abc"), nil) {
				return
			}
		}
	}
	rec := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r := &StreamingResponse{Content: guard(t, content), Headers: http.Header{"Content-Length": {"7"}}}
		if err := r.WriteResponse(w, req); !errors.Is(err, http.ErrContentLength) {
			t.Errorf("err = %v, want http.ErrContentLength", err)
		}
	}))
	defer rec.Close()
	res, err := streamClient.Get(rec.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if string(b) != "abcabc" && string(b) != "abcabca" {
		t.Errorf("the client received %q: the bytes within the declared length must arrive", b)
	}
}

// slowWriter is an opWriter whose Write, from the second call on, blocks until the
// context ends (a client that stopped reading), so a deadline expires with bytes pending.
type slowWriter struct {
	*opWriter
	ctx   context.Context
	calls int
}

func (w *slowWriter) Write(b []byte) (int, error) {
	if w.calls++; w.calls > 1 {
		<-w.ctx.Done()
	}
	return w.opWriter.Write(b)
}

// A deadline that expires while chunks are written but not flushed: they are flushed
// before the error is returned (a cancellation is a disconnect and flushes nothing).
func TestStreamingResponseFlushesBeforeADeadline(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		slow bool // the writer blocks until the deadline (the loop sees it with bytes pending)
	}{{"producer waits", false}, {"deadline at the loop", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
			defer cancel()
			req := httptest.NewRequest("GET", "/", nil).WithContext(ctx)
			content := func(yield func([]byte, error) bool) {
				for range 5 {
					if !yield([]byte("abc"), nil) {
						return
					}
				}
				<-ctx.Done()
			}
			op := newOpWriter()
			var w http.ResponseWriter = op
			if tc.slow {
				w = &slowWriter{opWriter: op, ctx: ctx}
			}
			err := NewStreamingResponse(guard(t, content), "text/plain").WriteResponse(w, req)
			if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrClientDisconnect) {
				t.Fatalf("err = %v", err)
			}
			written, flushed, _ := op.state()
			if written < 6 || flushed != written {
				t.Errorf("written %d, flushed %d: the bytes written before the deadline must be flushed", written, flushed)
			}
		})
	}
}

// The wait for a producer that has nothing ready ends at the time limit even when
// the number of yields would allow more (a saturated machine makes each one slow),
// and ends at once when the producer delivers or the stream is closed.
func TestAwaitProducer(t *testing.T) {
	t.Parallel()
	items := make(chan streamItem, 1)
	start := time.Now()
	if _, _, ready := awaitProducer(items, 1<<30, 2*time.Millisecond); ready {
		t.Fatal("nothing was delivered")
	}
	if d := time.Since(start); d < 2*time.Millisecond || d > 5*time.Second {
		t.Errorf("waited %v, want about 2ms", d)
	}
	items <- streamItem{chunk: []byte("x")}
	if it, ok, ready := awaitProducer(items, 4, time.Hour); !ready || !ok || string(it.chunk) != "x" {
		t.Errorf("= %v %v %v", it, ok, ready)
	}
	close(items)
	if _, ok, ready := awaitProducer(items, 4, time.Hour); !ready || ok {
		t.Errorf("closed: ok %v ready %v", ok, ready)
	}
}
