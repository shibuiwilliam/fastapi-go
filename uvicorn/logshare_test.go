package uvicorn

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// The destinations of the logs are shared: the writers that a logger is given
// are not goroutine-safe in general (a bytes.Buffer), and several handlers
// can write to the same one.

func TestLogWriterGivenToBothStreamsIsSerialised(t *testing.T) {
	var buf bytes.Buffer // not goroutine-safe: the server must serialise
	ln := mustListen(t)
	s := NewServer(plainHandler(), Config{Listener: ln, LogWriter: &buf, AccessLogWriter: &buf})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx) }()
	if err := s.WaitStarted(ctx); err != nil {
		t.Fatal(err)
	}
	const clients, perClient = 20, 10
	var wg sync.WaitGroup
	c := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: clients}}
	defer c.Transport.(*http.Transport).CloseIdleConnections()
	for range clients {
		wg.Go(func() {
			for range perClient {
				resp, err := c.Get("http://" + ln.Addr().String() + "/")
				if err == nil {
					io.Copy(io.Discard, resp.Body)
					resp.Body.Close()
				}
			}
		})
	}
	wg.Wait()
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	access := 0
	for _, line := range strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n") {
		if !strings.HasPrefix(line, "INFO:     ") {
			t.Fatalf("garbled line %q", line)
		}
		if strings.HasSuffix(line, `"GET / HTTP/1.1" 200 OK`) {
			access++
		}
	}
	if access != clients*perClient {
		t.Errorf("%d access lines, want %d", access, clients*perClient)
	}
	writers.mu.Lock()
	defer writers.mu.Unlock()
	if _, ok := writers.m[&buf]; ok {
		t.Error("the writer is still registered after the server stopped")
	}
}

func TestTwoHandlersOnTheSameStderrAreSerialised(t *testing.T) {
	var buf bytes.Buffer
	cfg := mustParse(t, `{"version": 1, "disable_existing_loggers": false,
		"formatters": {"f": {"format": "%(name)s %(message)s"}},
		"handlers": {"a": {"class": "logging.StreamHandler", "formatter": "f"},
		             "b": {"class": "logging.StreamHandler", "formatter": "f", "stream": "ext://sys.stderr"}},
		"loggers": {"uvicorn": {"handlers": ["a", "b"], "level": "INFO", "propagate": false}}}`)
	lg, err := newLogger(logSpec{config: cfg}, logEnv{stderr: &buf, stdout: io.Discard, isatty: func() bool { return false }, now: fixedClock})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			for range 50 {
				lg.infof("line %d", i)
			}
		})
	}
	wg.Wait()
	lg.Close()
	lines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
	if len(lines) != 2*20*50 {
		t.Fatalf("%d lines", len(lines))
	}
	for _, l := range lines {
		if !strings.HasPrefix(l, "uvicorn.error line ") {
			t.Fatalf("garbled line %q", l)
		}
	}
}

func TestLastResortSharesTheStderrLock(t *testing.T) {
	var buf bytes.Buffer
	// uvicorn.access has a handler on stderr; uvicorn.error has none and falls
	// back to the last resort handler, which writes to the same stderr.
	cfg := mustParse(t, `{"version": 1, "disable_existing_loggers": false,
		"formatters": {"f": {"format": "access %(message)s"}},
		"handlers": {"a": {"class": "logging.StreamHandler", "formatter": "f"}},
		"loggers": {"uvicorn.access": {"handlers": ["a"], "level": "INFO", "propagate": false}}}`)
	lg, err := newLogger(logSpec{config: cfg}, logEnv{stderr: &buf, stdout: io.Discard, isatty: func() bool { return false }, now: fixedClock})
	if err != nil {
		t.Fatal(err)
	}
	req := &http.Request{Method: "GET", RequestURI: "/", ProtoMajor: 1, ProtoMinor: 1, RemoteAddr: "1.1.1.1:1"}
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			for range 100 {
				lg.warnf("last resort")
			}
		})
		wg.Go(func() {
			for range 100 {
				lg.logAccess(req, 200)
			}
		})
	}
	wg.Wait()
	lg.Close()
	last, acc := 0, 0
	for _, l := range strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n") {
		switch {
		case l == "last resort":
			last++
		case strings.HasPrefix(l, `access 1.1.1.1:1 - "GET / HTTP/1.1" 200`):
			acc++
		default:
			t.Fatalf("garbled line %q", l)
		}
	}
	if last != 1000 || acc != 1000 {
		t.Errorf("last resort lines %d, access lines %d", last, acc)
	}
}

// nonComparableWriter cannot be a map key: the registry must cope.
type nonComparableWriter struct {
	_   []int
	out *bytes.Buffer
}

func (w nonComparableWriter) Write(p []byte) (int, error) { return w.out.Write(p) }

func TestWriterThatCannotBeRegistered(t *testing.T) {
	var out bytes.Buffer
	lg := newTestLogger(t, nonComparableWriter{out: &out})
	lg.infof("hello")
	if out.String() != "INFO:     hello\n" {
		t.Errorf("%q", out.String())
	}
}

func TestWriterRegistryIsRefCounted(t *testing.T) {
	var buf bytes.Buffer
	a, b := acquireWriter(&buf), acquireWriter(&buf)
	if a != b {
		t.Fatal("the same writer gets the same lock")
	}
	a.release()
	writers.mu.Lock()
	_, ok := writers.m[&buf]
	writers.mu.Unlock()
	if !ok {
		t.Fatal("still in use")
	}
	b.release()
	writers.mu.Lock()
	_, ok = writers.m[&buf]
	writers.mu.Unlock()
	if ok {
		t.Fatal("released")
	}
}

// ---------------------------------------------------------------------------

func TestLimitMaxRequestsDoesNotCountAGoneClient(t *testing.T) {
	entered := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			close(entered)
			<-r.Context().Done() // the client goes away
		}
		fmt.Fprint(w, "ok")
	})
	r := startRun(t, h, Config{LimitMaxRequests: 1})
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, "GET", r.url+"/slow", nil)
	go func() {
		if resp, err := noKeepAlive.Do(req); err == nil {
			resp.Body.Close()
		}
	}()
	<-entered
	cancel()
	// The handler returned after the client left: not a response that went out.
	r.notDone(300 * time.Millisecond)
	if code, _ := get(t, r.url+"/"); code != 200 {
		t.Fatalf("status %d", code)
	}
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
}

// ---------------------------------------------------------------------------
// The client address that a layer inside the server reports (P8-09).

func TestSetClientAddrChangesTheAccessLog(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !setClientAddr(w, "203.0.113.7:4000") {
			t.Error("no guard found")
		}
		fmt.Fprint(w, "ok")
	})
	r, access := runWithAccessLog(t, h, Config{LogLevel: "trace"})
	get(t, r.url+"/x")
	access.waitFor(t, `INFO:     203.0.113.7:4000 - "GET /x HTTP/1.1" 200 OK`)
	r.logs.waitFor(t, "203.0.113.7:4000 - ASGI [1] Send {'type': 'http.response.start'")
	r.sigs <- os.Interrupt
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
}

func TestSetClientAddrThroughWrappersAndWithoutGuard(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	lg, _ := newLogger(logSpec{}, logEnv{stderr: io.Discard, stdout: &buf, isatty: func() bool { return false }, now: fixedClock})
	req := &http.Request{Method: "GET", RequestURI: "/", ProtoMajor: 1, ProtoMinor: 1, RemoteAddr: "10.0.0.1:1"}
	gw, st := newGuardWriter(&fakeBase{h: http.Header{}}, req, nil, lg)
	if st.clientAddr() != "10.0.0.1:1" {
		t.Errorf("default client %q", st.clientAddr())
	}
	wrapped := &unwrapper{gw}
	if !setClientAddr(wrapped, "") { // an empty client: no client at all
		t.Fatal("not found through Unwrap")
	}
	gw.WriteHeader(200)
	if got := buf.String(); got != "INFO:      - \"GET / HTTP/1.1\" 200 OK\n" {
		t.Errorf("access = %q", got)
	}
	if setClientAddr(&fakeBase{h: http.Header{}}, "x") {
		t.Error("a writer without a guard")
	}
	if setClientAddr(&loopWriter{}, "x") {
		t.Error("a loop of Unwrap must end")
	}
}

type unwrapper struct{ http.ResponseWriter }

func (u *unwrapper) Unwrap() http.ResponseWriter { return u.ResponseWriter }

type loopWriter struct{ http.ResponseWriter }

func (l *loopWriter) Unwrap() http.ResponseWriter { return l }

func TestScopeReprEscapesBackslashAndQuote(t *testing.T) {
	t.Parallel()
	r := &http.Request{Method: "GET", RequestURI: `/a\b'c?q=\`, URL: &url.URL{Path: `/a\b'c`}, ProtoMajor: 1, ProtoMinor: 1}
	got := scopeRepr(r)
	for _, want := range []string{`'path': '/a\\b\'c'`, `'raw_path': b'/a\\b\'c'`, `'query_string': b'q=\\'`} {
		if !strings.Contains(got, want) {
			t.Errorf("scope %s lacks %s", got, want)
		}
	}
}

type panickyStringer struct{}

func (panickyStringer) String() string { panic("no") }

func TestSafeSprintSurvivesAPanickingValue(t *testing.T) {
	t.Parallel()
	if got := safeSprint(panickyStringer{}); got == "" {
		t.Error("empty")
	}
	if safeSprint("plain") != "plain" {
		t.Error("plain")
	}
}
