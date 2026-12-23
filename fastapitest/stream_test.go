package fastapitest_test

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"context"
	"io"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

const wait = 10 * time.Second

func recvTimeout[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(wait):
		t.Fatalf("timed out waiting for %s", what)
	}
	panic("unreachable")
}

// test_streaming_response_is_available_before_first_chunk
func TestStreamResponseIsAvailableBeforeTheFirstChunk(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Early", "yes")
		w.WriteHeader(http.StatusAccepted)
		w.(http.Flusher).Flush()
		<-release
		_, _ = w.Write([]byte("hello"))
	})
	c := fastapitest.New(t, h)
	s := c.Stream("GET", "/")
	defer s.Close()
	if s.StatusCode != 202 || s.Header.Get("X-Early") != "yes" {
		t.Fatalf("= %d %v", s.StatusCode, s.Header)
	}
	close(release)
	if got := string(s.ReadAll()); got != "hello" {
		t.Fatalf("body = %q", got)
	}
}

// test_streaming_response_applies_backpressure
func TestStreamAppliesBackpressure(t *testing.T) {
	t.Parallel()
	secondStarted := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("one"))
		close(secondStarted)
		_, _ = w.Write([]byte("two"))
	})
	c := fastapitest.New(t, h)
	s := c.Stream("GET", "/")
	defer s.Close()
	// The first Write is blocked until the client reads it, so the handler cannot
	// have started the second chunk yet.
	select {
	case <-secondStarted:
		t.Fatal("the handler ran ahead of the reader")
	case <-time.After(50 * time.Millisecond):
	}
	var chunks []string
	for ch := range s.Chunks() {
		chunks = append(chunks, string(ch))
	}
	if !slices.Equal(chunks, []string{"one", "two"}) {
		t.Fatalf("chunks = %q", chunks)
	}
	recvTimeout(t, secondStarted, "the second chunk")
}

func TestStreamLines(t *testing.T) {
	t.Parallel()
	body := "line one\nline two\r\nline three\rlast without newline"
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, p := range []string{"line one\nline", " two\r", "\nline three", "\rlast without ", "newline"} {
			_, _ = w.Write([]byte(p))
			w.(http.Flusher).Flush()
		}
	})
	c := fastapitest.New(t, h)
	s := c.Stream("GET", "/")
	defer s.Close()
	var got []string
	for l := range s.Lines() {
		got = append(got, l)
	}
	want := []string{"line one", "line two", "line three", "last without newline"}
	if !slices.Equal(got, want) {
		t.Fatalf("lines of %q = %q, want %q", body, got, want)
	}
}

// test_streaming_response_skips_empty_and_head_bodies
func TestStreamHeadHasNoBody(t *testing.T) {
	t.Parallel()
	writes := 0
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for range 1000 {
			if n, err := w.Write([]byte("chunk")); err != nil || n != 5 {
				t.Errorf("Write on HEAD = %d, %v, want the net/http behaviour (accepted, discarded)", n, err)
			}
			writes++
		}
	})
	c := fastapitest.New(t, h)
	s := c.Stream("HEAD", "/")
	if got := s.ReadAll(); len(got) != 0 {
		t.Fatalf("HEAD body = %q", got)
	}
	s.Close()
	if writes != 1000 {
		t.Fatalf("writes = %d", writes)
	}
}

// test_closing_unfinished_response_cancels_application
func TestClosingAnUnfinishedStreamCancelsTheHandler(t *testing.T) {
	t.Parallel()
	cancelled := make(chan error, 1)
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
			cancelled <- r.Context().Err()
		case <-time.After(wait):
			cancelled <- nil
		}
	})
	c := fastapitest.New(t, h)
	s := c.Stream("GET", "/")
	buf := make([]byte, 5)
	if _, err := io.ReadFull(s.Body, buf); err != nil || string(buf) != "hello" {
		t.Fatalf("read %q %v", buf, err)
	}
	s.Close() // waits for the handler
	select {
	case err := <-cancelled:
		if err == nil {
			t.Fatal("the handler was not cancelled")
		}
	default:
		t.Fatal("Close returned before the handler finished")
	}
}

// test_closing_client_cancels_unclosed_response
func TestClosingTheClientCancelsUnclosedStreams(t *testing.T) {
	t.Parallel()
	cancelled := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(cancelled)
	})
	c := fastapitest.New(t, h)
	s := c.Stream("GET", "/")
	buf := make([]byte, 5)
	if _, err := io.ReadFull(s.Body, buf); err != nil {
		t.Fatal(err)
	}
	c.Close()
	select {
	case <-cancelled:
	default:
		t.Fatal("Client.Close returned before the handler was cancelled")
	}
}

func TestClosingTheStreamIsIdempotent(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("x")) }))
	s := c.Stream("GET", "/")
	_ = s.ReadAll()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestStreamRaisesServerExceptionsAtClose(t *testing.T) {
	t.Parallel()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("body"))
		panic("late failure")
	})
	mustFail(t, "late failure", func(ft *fakeTB) {
		s := fastapitest.New(ft, h).Stream("GET", "/")
		if got := string(s.ReadAll()); got != "body" {
			t.Errorf("body = %q", got)
		}
		s.Close()
	})
}

func TestTrailers(t *testing.T) {
	t.Parallel()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Trailer", "X-Item")
		_, _ = w.Write([]byte("hello"))
		w.Header().Set("X-Item", "one")
		w.Header().Set(http.TrailerPrefix+"X-Late", "two")
	})
	r := fastapitest.New(t, h).Get("/")
	if r.Text() != "hello" || r.Trailer.Get("X-Item") != "one" || r.Trailer.Get("X-Late") != "two" {
		t.Fatalf("= %q trailer %v", r.Text(), r.Trailer)
	}
	if r.Header.Get("Trailer") != "X-Item" || r.Header.Get("X-Item") != "" {
		t.Fatalf("header = %v", r.Header)
	}
}

func TestContentSniffingAndContentLength(t *testing.T) {
	t.Parallel()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("<html><body>x</body></html>")) })
	r := fastapitest.New(t, h).Get("/")
	if got := r.Header.Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Fatalf("Content-Type = %q (net/http sniffs it)", got)
	}
}

func TestNoBodyStatuses(t *testing.T) {
	t.Parallel()
	for _, code := range []int{204, 304} {
		var werr error
		h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(code)
			_, werr = w.Write([]byte("x"))
		})
		r := fastapitest.New(t, h).Get("/")
		if r.StatusCode != code || len(r.Body) != 0 || werr != http.ErrBodyNotAllowed {
			t.Errorf("%d: body %q, Write error %v", code, r.Body, werr)
		}
	}
}

func TestInformationalResponsesAreNotTheResponse(t *testing.T) {
	t.Parallel()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Link", "</style.css>; rel=preload")
		w.WriteHeader(http.StatusEarlyHints)
		w.Header().Del("Link")
		_, _ = w.Write([]byte("final"))
	})
	r := fastapitest.New(t, h).Get("/")
	if r.StatusCode != 200 || r.Text() != "final" {
		t.Fatalf("= %d %q", r.StatusCode, r.Body)
	}
}

func TestGzipAndDeflateBodiesAreDecoded(t *testing.T) {
	t.Parallel()
	enc := map[string]func(w io.Writer) io.WriteCloser{
		"gzip":    func(w io.Writer) io.WriteCloser { return gzip.NewWriter(w) },
		"deflate": func(w io.Writer) io.WriteCloser { return zlib.NewWriter(w) },
	}
	for name, mk := range enc {
		h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Encoding", name)
			zw := mk(w)
			_, _ = zw.Write([]byte("hello hello hello"))
			_ = zw.Close()
		})
		r := fastapitest.New(t, h).Get("/")
		if r.Text() != "hello hello hello" || r.Header.Get("Content-Encoding") != name {
			t.Errorf("%s: body %q header %v", name, r.Text(), r.Header)
		}
	}
	// Raw deflate (no zlib header) is accepted too, as httpx does.
	var buf bytes.Buffer
	fw, _ := flate.NewWriter(&buf, flate.BestSpeed)
	_, _ = fw.Write([]byte("raw deflate"))
	_ = fw.Close()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "deflate")
		_, _ = w.Write(buf.Bytes())
	})
	if r := fastapitest.New(t, h).Get("/"); r.Text() != "raw deflate" {
		t.Errorf("raw deflate: %q", r.Text())
	}
}

func TestContextOptionCancelsTheRequest(t *testing.T) {
	t.Parallel()
	started := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { <-started; cancel() }()
	mustFail(t, "context canceled", func(ft *fakeTB) { fastapitest.New(ft, h).Get("/", fastapitest.Context(ctx)) })
}

func TestContextValuesReachTheHandler(t *testing.T) {
	t.Parallel()
	type key struct{}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v, _ := r.Context().Value(key{}).(string)
		_, _ = w.Write([]byte(v))
	})
	ctx := context.WithValue(context.Background(), key{}, "from the test")
	fastapitest.New(t, h).Get("/", fastapitest.Context(ctx)).AssertText("from the test")
}
