package core

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
)

// Unit tests of Server-Sent Events (P5-06) for what the golden test (sse_golden_test.go)
// cannot show: the keep-alive timing, backpressure, disconnects, channels, invalid events and
// panics.

var sseClass = ResponseClass[responses.EventSourceResponse]()

// The ping comes after 15 seconds without an event, again every 15 seconds, and the clock
// starts again after each event (testing/synctest: the clock is virtual).
func TestSSEKeepAliveTiming(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := New()
		Get(a, "/s", func(ctx context.Context, _ struct{}) (iter.Seq[any], error) {
			return func(yield func(any) bool) {
				time.Sleep(40 * time.Second) // pings at 15 s and 30 s
				if !yield("one") {
					return
				}
				time.Sleep(14 * time.Second) // under 15 s since the event: no ping
				if !yield("two") {
					return
				}
				time.Sleep(16 * time.Second) // one ping, 15 s after "two"
				yield("three")
			}, nil
		}, Name("s"), sseClass)
		if err := a.Build(); err != nil {
			t.Fatal(err)
		}
		type stamp struct {
			at    time.Duration
			chunk string
		}
		var got []stamp
		start := time.Now()
		rec := &stampRecorder{flushRecorder: newFlushRecorder(), onChunk: func(c string) {
			got = append(got, stamp{time.Since(start), c})
		}}
		a.ServeHTTP(rec, httptest.NewRequest("GET", "/s", nil))
		want := []stamp{
			{15 * time.Second, ": ping\n\n"},
			{30 * time.Second, ": ping\n\n"},
			{40 * time.Second, "data: \"one\"\n\n"},
			{54 * time.Second, "data: \"two\"\n\n"},
			{69 * time.Second, ": ping\n\n"},
			{70 * time.Second, "data: \"three\"\n\n"},
		}
		if len(got) != len(want) {
			t.Fatalf("chunks = %v, want %v", got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("chunk %d = %v, want %v", i, got[i], want[i])
			}
		}
	})
}

// stampRecorder reports each flushed chunk with the time it was flushed.
type stampRecorder struct {
	*flushRecorder
	onChunk func(string)
}

func (s *stampRecorder) Flush() {
	n := len(s.chunks)
	s.flushRecorder.Flush()
	for _, c := range s.chunks[n:] {
		s.onChunk(string(c))
	}
}

// Backpressure: a client that does not read stops the iterator after the events that fit in
// the buffers (a channel of one in the iterator's goroutine, one in the response, the
// socket), and it stops for good when the client goes away.
func TestSSEBackpressureAndDisconnect(t *testing.T) {
	t.Parallel()
	streamLeakCheck(t)
	var yielded atomic.Int64
	returned := make(chan struct{})
	payload := strings.Repeat("x", 64<<10)
	a := New()
	Get(a, "/inf", func(context.Context, struct{}) (iter.Seq[string], error) {
		return func(yield func(string) bool) {
			defer close(returned)
			for {
				yielded.Add(1)
				if !yield(payload) {
					return
				}
			}
		}, nil
	}, Name("inf"), sseClass)
	srv := slServer(t, a)
	resp, err := http.Get(srv.URL + "/inf")
	if err != nil {
		t.Fatal(err)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream; charset=utf-8" {
		t.Fatalf("Content-Type = %q", ct)
	}
	if resp.Header.Get("Cache-Control") != "no-cache" || resp.Header.Get("X-Accel-Buffering") != "no" {
		t.Fatalf("headers = %v", resp.Header)
	}
	// Close the body on every path: a failed assertion must not leave the connection open,
	// or the cleanup of the test server waits for it forever.
	defer resp.Body.Close()
	var last int64 = -1
	stable := 0
	for range 500 { // wait until it has not advanced for a while (a busy machine can stall it briefly)
		time.Sleep(20 * time.Millisecond)
		if n := yielded.Load(); n == last {
			if stable++; stable >= 10 {
				break
			}
		} else {
			last, stable = n, 0
		}
	}
	n1 := yielded.Load()
	time.Sleep(100 * time.Millisecond)
	if n2 := yielded.Load(); n2 != n1 {
		t.Fatalf("the iterator kept going without a reader: %d then %d", n1, n2)
	}
	resp.Body.Close()
	select {
	case <-returned:
	case <-time.After(5 * time.Second):
		t.Fatal("the iterator was not stopped after the client went away")
	}
}

// Every event is delivered as soon as it is yielded.
func TestSSEFlushesEachEvent(t *testing.T) {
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
	}, Name("s"), sseClass)
	srv := slServer(t, a)
	resp, err := http.Get(srv.URL + "/s")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	br := bufio.NewReader(resp.Body)
	for i := 1; i <= 3; i++ {
		line, err := br.ReadString('\n')
		if err != nil || line != fmt.Sprintf("data: {\"n\":%d}\n", i) {
			t.Fatalf("line %d = %q, %v", i, line, err)
		}
		if blank, err := br.ReadString('\n'); err != nil || blank != "\n" {
			t.Fatalf("event %d is not ended by a blank line: %q, %v", i, blank, err)
		}
		if i < 3 {
			step <- struct{}{}
		}
	}
	if rest, err := io.ReadAll(br); err != nil || len(rest) != 0 {
		t.Fatalf("rest = %q, %v", rest, err)
	}
}

// An event that breaks the rules of ServerSentEvent ends the stream like any error of the
// iterator: the events before it are delivered, then the connection is cut and the
// violation is reported. A value with a newline could otherwise add fields to the event.
func TestSSEInvalidEventEndsTheStream(t *testing.T) {
	t.Parallel()
	streamLeakCheck(t)
	neg := -1
	for _, tc := range []struct {
		name string
		ev   responses.ServerSentEvent
		want string
	}{
		{"event with a newline", responses.ServerSentEvent{Data: "x", Event: "a\ndata: injected"}, "SSE 'event' must be a single line"},
		{"id with a newline", responses.ServerSentEvent{Data: "x", ID: "1\r\nevent: x"}, "SSE 'id' must be a single line"},
		{"id with a NUL", responses.ServerSentEvent{Data: "x", ID: "a\x00"}, "null characters"},
		{"negative retry", responses.ServerSentEvent{Retry: &neg}, "greater than or equal to 0"},
		{"data and raw data", responses.ServerSentEvent{Data: "a", RawData: "b"}, "cannot set both"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := New()
			Get(a, "/s", func(context.Context, struct{}) (iter.Seq[responses.ServerSentEvent], error) {
				return jlSeq(responses.ServerSentEvent{Data: "ok"}, tc.ev, responses.ServerSentEvent{Data: "never"}), nil
			}, Name("s"), sseClass)
			if err := a.Build(); err != nil {
				t.Fatal(err)
			}
			rec := newFlushRecorder()
			c := &collector{}
			if !rec.serve(a, "/s", c) {
				t.Fatal("the connection was not aborted")
			}
			if got := rec.chunksText(); len(got) != 1 || got[0] != "data: \"ok\"\n\n" {
				t.Fatalf("chunks = %q", got)
			}
			if len(c.errs) != 1 || !strings.Contains(c.errs[0].Error(), tc.want) {
				t.Fatalf("reported = %v", c.errs)
			}
		})
	}
}

// A pointer to a ServerSentEvent is an event, too; a nil one is an error.
func TestSSEPointerItems(t *testing.T) {
	t.Parallel()
	streamLeakCheck(t)
	a := New()
	Get(a, "/p", func(context.Context, struct{}) (iter.Seq[*responses.ServerSentEvent], error) {
		return jlSeq(&responses.ServerSentEvent{Data: 1, Event: "n"}, nil), nil
	}, Name("p"), sseClass)
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
	rec := newFlushRecorder()
	c := &collector{}
	if !rec.serve(a, "/p", c) {
		t.Fatal("the connection was not aborted")
	}
	if got := rec.chunksText(); len(got) != 1 || got[0] != "event: n\ndata: 1\n\n" {
		t.Fatalf("chunks = %q", got)
	}
	if len(c.errs) != 1 || !strings.Contains(c.errs[0].Error(), "nil *ServerSentEvent") {
		t.Fatalf("reported = %v", c.errs)
	}
}

// A panic of the iterator, which runs in a goroutine of its own, is recovered and reported
// like the panic of a handler; the events before it are delivered.
func TestSSEPanicInIterator(t *testing.T) {
	t.Parallel()
	streamLeakCheck(t)
	a := New()
	Get(a, "/p", func(context.Context, struct{}) (iter.Seq[int], error) {
		return func(yield func(int) bool) {
			yield(1)
			panic("kaboom")
		}, nil
	}, Name("p"), sseClass)
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
	rec := newFlushRecorder()
	c := &collector{}
	if !rec.serve(a, "/p", c) {
		t.Fatal("the connection was not aborted")
	}
	if got := rec.chunksText(); len(got) != 1 || got[0] != "data: 1\n\n" {
		t.Fatalf("chunks = %q", got)
	}
	var pe *srverr.PanicError
	if len(c.errs) != 1 || !errors.As(c.errs[0], &pe) || !strings.Contains(pe.Error(), "kaboom") {
		t.Fatalf("reported = %v", c.errs)
	}
}

// A <-chan T is an SSE stream, too; an open one is left when the response stops for a
// reason other than the cancellation of the request (a failed write).
func TestSSEChannel(t *testing.T) {
	streamLeakCheckAll(t) // not parallel: the iterator waits in the framework
	a := New()
	Get(a, "/c", func(context.Context, struct{}) (<-chan slItem, error) {
		ch := make(chan slItem, 2)
		ch <- slItem{1}
		ch <- slItem{2}
		close(ch)
		return ch, nil
	}, Name("c"), sseClass)
	Get(a, "/open", func(context.Context, struct{}) (<-chan slItem, error) {
		ch := make(chan slItem, 1)
		ch <- slItem{1}
		return ch, nil // never closed
	}, Name("open"), sseClass)
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
	if rec := do(a, "GET", "/c"); rec.Code != 200 || rec.Body.String() != "data: {\"n\":1}\n\ndata: {\"n\":2}\n\n" {
		t.Fatalf("/c = %d %q", rec.Code, rec.Body)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.ServeHTTP(&failingWriter{nullStreamWriter{h: http.Header{}}}, httptest.NewRequest("GET", "/open", nil))
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the request hangs: the iterator that waits for the channel was not stopped")
	}
}

// The injected Response's status and headers come after the two that the class sets, and the
// BackgroundTasks run after the stream.
func TestSSEBackgroundRunsAfterTheStream(t *testing.T) {
	t.Parallel()
	streamLeakCheck(t)
	var order []string
	a := New()
	Get(a, "/b", func(_ context.Context, in struct{ BG *responses.BackgroundTasks }) (iter.Seq[int], error) {
		in.BG.AddTask(func(context.Context) error { order = append(order, "task"); return nil })
		return func(yield func(int) bool) {
			order = append(order, "item")
			yield(1)
		}, nil
	}, Name("b"), sseClass)
	rec := do(a, "GET", "/b")
	if err := a.WaitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
	if rec.Body.String() != "data: 1\n\n" || strings.Join(order, ",") != "item,task" {
		t.Fatalf("body %q, order %v", rec.Body, order)
	}
}
