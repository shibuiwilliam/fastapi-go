package uvicorn

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// Tests for P8-05: the HTTP behaviour that uvicorn's h11 / httptools
// protocols give an ASGI app and that net/http does not: default headers, 500
// for a panic or for no response, Content-Length enforcement, and the timeouts
// and size limits wired into net/http.Server.

func dial(t *testing.T, addr string) (net.Conn, *bufio.Reader) {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.SetDeadline(time.Now().Add(5 * time.Second))
	return c, bufio.NewReader(c)
}

// roundTrip sends raw, reads one response and its whole body.
func roundTrip(t *testing.T, addr, raw string) (*http.Response, string) {
	t.Helper()
	c, br := dial(t, addr)
	if _, err := c.Write([]byte(raw)); err != nil {
		t.Fatal(err)
	}
	return readResp(t, br, "GET")
}

func readResp(t *testing.T, br *bufio.Reader, method string) (*http.Response, string) {
	t.Helper()
	resp, err := http.ReadResponse(br, &http.Request{Method: method})
	if err != nil {
		t.Fatalf("reading the response: %v", err)
	}
	b, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Logf("reading the body: %v", err)
	}
	return resp, string(b)
}

const getRoot = "GET / HTTP/1.1\r\nHost: x\r\n\r\n"

// expectClosed fails unless the peer closes the connection (EOF) promptly.
func expectClosed(t *testing.T, c net.Conn, br *bufio.Reader, within time.Duration) {
	t.Helper()
	c.SetReadDeadline(time.Now().Add(within))
	if b, err := br.ReadByte(); err == nil {
		t.Fatalf("expected the connection to be closed, read byte %q", b)
	} else if ne, ok := err.(net.Error); ok && ne.Timeout() {
		t.Fatalf("connection still open after %v", within)
	}
}

// expectCutOff accepts what net/http does when the header timeout fires: a
// 408 or 400 (a partial request) or nothing, and then the close.
func expectCutOff(t *testing.T, c net.Conn, br *bufio.Reader) {
	t.Helper()
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	b, err := io.ReadAll(br)
	if err != nil && !errors.Is(err, syscall.ECONNRESET) {
		// A reset is a close too: bytes the client had sent and the server
		// never read (a dripping writer) make the kernel answer with RST.
		t.Fatalf("the connection was not closed: %v (read %q)", err, b)
	}
	if len(b) > 0 && !bytes.HasPrefix(b, []byte("HTTP/1.1 408")) && !bytes.HasPrefix(b, []byte("HTTP/1.1 400")) {
		t.Errorf("unexpected data before the close: %q", b)
	}
}

// expectOpen fails if the peer closed the connection, and returns once it has
// had d to do so.
func expectOpen(t *testing.T, c net.Conn, br *bufio.Reader, d time.Duration) {
	t.Helper()
	c.SetReadDeadline(time.Now().Add(d))
	_, err := br.ReadByte()
	if ne, ok := err.(net.Error); !ok || !ne.Timeout() {
		t.Fatalf("expected the connection to stay open, got err=%v", err)
	}
}

func values(h http.Header, name string) []string {
	return h.Values(name)
}

func TestDefaultHeaders(t *testing.T) {
	t.Parallel()
	hello := plainHandler()
	t.Run("server and date", func(t *testing.T) {
		t.Parallel()
		r := startRun(t, hello, Config{})
		resp, _ := roundTrip(t, r.addr, getRoot)
		if got := values(resp.Header, "Server"); len(got) != 1 || got[0] != "fastapi-go" {
			t.Errorf("Server = %q", got)
		}
		if got := values(resp.Header, "Date"); len(got) != 1 {
			t.Errorf("Date = %q", got)
		} else if _, err := http.ParseTime(got[0]); err != nil {
			t.Errorf("Date %q: %v", got[0], err)
		}
	})
	t.Run("no server header", func(t *testing.T) {
		t.Parallel()
		r := startRun(t, hello, Config{NoServerHeader: true})
		resp, _ := roundTrip(t, r.addr, getRoot)
		if got := values(resp.Header, "Server"); len(got) != 0 {
			t.Errorf("Server = %q", got)
		}
		if len(values(resp.Header, "Date")) != 1 {
			t.Errorf("Date must stay: %v", resp.Header)
		}
	})
	t.Run("no date header", func(t *testing.T) {
		t.Parallel()
		r := startRun(t, hello, Config{NoDateHeader: true})
		resp, _ := roundTrip(t, r.addr, getRoot)
		if got := values(resp.Header, "Date"); len(got) != 0 {
			t.Errorf("Date = %q", got)
		}
		if len(values(resp.Header, "Server")) != 1 {
			t.Errorf("Server must stay: %v", resp.Header)
		}
	})
	t.Run("custom headers", func(t *testing.T) {
		t.Parallel()
		r := startRun(t, hello, Config{Headers: [][2]string{{"X-Custom", "a"}, {"x-custom", "b"}, {"Cache-Control", "no-store"}}})
		resp, _ := roundTrip(t, r.addr, getRoot)
		if got := values(resp.Header, "X-Custom"); len(got) != 2 || got[0] != "a" || got[1] != "b" {
			t.Errorf("X-Custom = %q", got)
		}
		if got := resp.Header.Get("Cache-Control"); got != "no-store" {
			t.Errorf("Cache-Control = %q", got)
		}
	})
	t.Run("a custom server header replaces the default", func(t *testing.T) {
		t.Parallel()
		// uvicorn: the default server header is not added when --header names
		// one; and --no-server-header does not remove a custom one.
		for _, no := range []bool{false, true} {
			r := startRun(t, hello, Config{NoServerHeader: no, Headers: [][2]string{{"Server", "mine"}}})
			resp, _ := roundTrip(t, r.addr, getRoot)
			if got := values(resp.Header, "Server"); len(got) != 1 || got[0] != "mine" {
				t.Errorf("NoServerHeader=%v: Server = %q", no, got)
			}
		}
	})
	t.Run("the handler wins and nothing is duplicated", func(t *testing.T) {
		t.Parallel()
		h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Server", "app")
			w.Header().Set("Date", "Mon, 01 Jan 2024 00:00:00 GMT")
			w.Header().Set("X-Custom", "app")
			fmt.Fprint(w, "x")
		})
		r := startRun(t, h, Config{Headers: [][2]string{{"X-Custom", "cfg"}}})
		resp, _ := roundTrip(t, r.addr, getRoot)
		for name, want := range map[string]string{"Server": "app", "Date": "Mon, 01 Jan 2024 00:00:00 GMT", "X-Custom": "app"} {
			if got := values(resp.Header, name); len(got) != 1 || got[0] != want {
				t.Errorf("%s = %q, want [%q]", name, got, want)
			}
		}
	})
	t.Run("headers also reach responses the app did not write", func(t *testing.T) {
		t.Parallel()
		h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { panic("boom") })
		r := startRun(t, h, Config{NoDateHeader: true, Headers: [][2]string{{"X-Custom", "a"}}})
		resp, _ := roundTrip(t, r.addr, getRoot)
		if resp.StatusCode != 500 || resp.Header.Get("Server") != "fastapi-go" || resp.Header.Get("X-Custom") != "a" || resp.Header.Get("Date") != "" {
			t.Errorf("status %d headers %v", resp.StatusCode, resp.Header)
		}
	})
	t.Run("1xx responses are untouched", func(t *testing.T) {
		t.Parallel()
		h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Link", "</s.css>; rel=preload")
			w.WriteHeader(http.StatusEarlyHints)
			w.Header().Del("Link")
			fmt.Fprint(w, "final")
		})
		r := startRun(t, h, Config{})
		c, br := dial(t, r.addr)
		c.Write([]byte(getRoot))
		hint, err := http.ReadResponse(br, nil)
		if err != nil || hint.StatusCode != 103 {
			t.Fatalf("hint = %v, %v", hint, err)
		}
		if hint.Header.Get("Server") != "" {
			t.Errorf("1xx must not carry the default headers: %v", hint.Header)
		}
		resp, body := readResp(t, br, "GET")
		if resp.StatusCode != 200 || body != "final" || resp.Header.Get("Server") != "fastapi-go" {
			t.Errorf("final = %d %q %v", resp.StatusCode, body, resp.Header)
		}
	})
}

func TestPanicBecomes500(t *testing.T) {
	t.Parallel()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ok" {
			fmt.Fprint(w, "fine")
			return
		}
		w.Header().Set("Content-Length", "1000") // must not leak into the 500
		w.Header().Set("X-Stale", "1")
		panic("kaboom")
	})
	r := startRun(t, h, Config{})
	c, br := dial(t, r.addr)
	c.Write([]byte("GET /panic HTTP/1.1\r\nHost: x\r\n\r\n"))
	resp, body := readResp(t, br, "GET")
	if resp.StatusCode != 500 || body != "Internal Server Error" {
		t.Fatalf("got %d %q", resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}
	if !resp.Close {
		t.Errorf("a 500 closes the connection (Connection: close): %v", resp.Header)
	}
	if resp.Header.Get("X-Stale") != "" || resp.ContentLength != int64(len("Internal Server Error")) {
		t.Errorf("headers set before the panic must not leak: %v", resp.Header)
	}
	expectClosed(t, c, br, 3*time.Second)

	logs := r.logs.String()
	for _, want := range []string{"ERROR:    Exception in ASGI application", "kaboom", "goroutine"} {
		if !strings.Contains(logs, want) {
			t.Errorf("log lacks %q:\n%s", want, logs)
		}
	}
	// The server survives.
	if code, body := get(t, r.url+"/ok"); code != 200 || body != "fine" {
		t.Errorf("after the panic: %d %q", code, body)
	}
}

func TestPanicErrorValue(t *testing.T) {
	t.Parallel()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { panic(errors.New("an error value")) })
	r := startRun(t, h, Config{})
	resp, body := roundTrip(t, r.addr, getRoot)
	if resp.StatusCode != 500 || body != "Internal Server Error" {
		t.Errorf("got %d %q", resp.StatusCode, body)
	}
	r.logs.waitFor(t, "an error value")
}

func TestPanicAfterTheResponseStartedClosesTheConnection(t *testing.T) {
	t.Parallel()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "partial")
		w.(http.Flusher).Flush()
		panic("late")
	})
	r := startRun(t, h, Config{})
	c, br := dial(t, r.addr)
	c.Write([]byte(getRoot))
	resp, err := http.ReadResponse(br, nil)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("%v %v", resp, err)
	}
	b, err := io.ReadAll(resp.Body)
	if err == nil || string(b) != "partial" {
		t.Errorf("a truncated chunked body must report an error: body %q err %v", b, err)
	}
	r.logs.waitFor(t, "Exception in ASGI application")
	if strings.Contains(r.logs.String(), "Internal Server Error") {
		t.Errorf("no 500 can be sent after the start:\n%s", r.logs.String())
	}
}

func TestErrAbortHandlerIsReraisedQuietly(t *testing.T) {
	t.Parallel()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ok" {
			fmt.Fprint(w, "fine")
			return
		}
		panic(http.ErrAbortHandler)
	})
	r := startRun(t, h, Config{})
	c, br := dial(t, r.addr)
	c.Write([]byte("GET /abort HTTP/1.1\r\nHost: x\r\n\r\n"))
	expectClosed(t, c, br, 3*time.Second) // no 500: the connection is aborted
	if code, _ := get(t, r.url+"/ok"); code != 200 {
		t.Errorf("code = %d", code)
	}
	if l := r.logs.String(); strings.Contains(l, "Exception in ASGI application") || strings.Contains(l, "ERROR") {
		t.Errorf("an abort is not an error:\n%s", l)
	}
}

func TestReturnWithoutResponseIs500(t *testing.T) {
	t.Parallel()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/flush":
			w.(http.Flusher).Flush() // starts the response: 200, empty
		case "/status":
			w.WriteHeader(http.StatusNoContent)
		case "/hijack":
			conn, buf, err := http.NewResponseController(w).Hijack()
			if err != nil {
				panic(err)
			}
			buf.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\nhj")
			buf.Flush()
			conn.Close()
		}
		// everything else returns without writing
	})
	r := startRun(t, h, Config{})

	resp, body := roundTrip(t, r.addr, getRoot)
	if resp.StatusCode != 500 || body != "Internal Server Error" || resp.Header.Get("Content-Type") != "text/plain; charset=utf-8" || !resp.Close {
		t.Errorf("no response: %d %q %v", resp.StatusCode, body, resp.Header)
	}
	r.logs.waitFor(t, "ERROR:    Handler returned without writing a response.")

	for path, want := range map[string]int{"/flush": 200, "/status": 204} {
		resp, _ := roundTrip(t, r.addr, "GET "+path+" HTTP/1.1\r\nHost: x\r\n\r\n")
		if resp.StatusCode != want {
			t.Errorf("%s: status %d, want %d", path, resp.StatusCode, want)
		}
	}
	resp, body = roundTrip(t, r.addr, "GET /hijack HTTP/1.1\r\nHost: x\r\n\r\n")
	if resp.StatusCode != 200 || body != "hj" {
		t.Errorf("hijack: %d %q", resp.StatusCode, body)
	}
	if n := strings.Count(r.logs.String(), "without writing a response"); n != 1 {
		t.Errorf("logged %d times:\n%s", n, r.logs.String())
	}
}

func TestReturnWithoutResponseAfterDisconnectIsQuiet(t *testing.T) {
	t.Parallel()
	started := make(chan struct{})
	release := make(chan struct{})
	finished := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(finished)
		close(started)
		<-r.Context().Done() // the client went away
		<-release
	})
	r := startRun(t, h, Config{})
	c, _ := dial(t, r.addr)
	c.Write([]byte(getRoot))
	<-started
	c.Close()
	close(release)
	<-finished
	time.Sleep(50 * time.Millisecond)
	if strings.Contains(r.logs.String(), "without writing") {
		t.Errorf("a disconnected client is not an error (uvicorn: not self.disconnected):\n%s", r.logs.String())
	}
}

func TestContentLengthEnforcement(t *testing.T) {
	t.Parallel()
	dataFile := filepath.Join(t.TempDir(), "readfrom.txt")
	if err := os.WriteFile(dataFile, []byte(strings.Repeat("0123456789", 20)), 0o644); err != nil {
		t.Fatal(err)
	}
	var (
		mu       sync.Mutex
		writeErr error
	)
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/exact":
			w.Header().Set("Content-Length", "5")
			fmt.Fprint(w, "12345")
		case "/longer":
			w.Header().Set("Content-Length", "3")
			_, err := w.Write([]byte("12345"))
			mu.Lock()
			writeErr = err
			mu.Unlock()
		case "/longer-two-writes":
			w.Header().Set("Content-Length", "6")
			w.Write([]byte("1234"))
			_, err := w.Write([]byte("5678"))
			mu.Lock()
			writeErr = err
			mu.Unlock()
		case "/shorter":
			w.Header().Set("Content-Length", "10")
			fmt.Fprint(w, "123")
		case "/head":
			w.Header().Set("Content-Length", "10") // HEAD: no body is written, CL passes
			w.WriteHeader(http.StatusOK)
		case "/head-write":
			w.Header().Set("Content-Length", "4")
			fmt.Fprint(w, "1234") // a HEAD body is dropped, not an error
		case "/304":
			w.Header().Set("Content-Length", "10")
			w.WriteHeader(http.StatusNotModified)
		case "/readfrom-longer":
			f, err := os.Open(dataFile)
			if err != nil {
				panic(err)
			}
			defer f.Close()
			w.Header().Set("Content-Length", "4")
			_, err = io.Copy(w, f)
			mu.Lock()
			writeErr = err
			mu.Unlock()
		case "/readfrom-shorter":
			f, err := os.Open(dataFile)
			if err != nil {
				panic(err)
			}
			defer f.Close()
			w.Header().Set("Content-Length", "100000")
			io.Copy(w, f)
		}
	})
	r := startRun(t, h, Config{})
	lastErr := func() error {
		mu.Lock()
		defer mu.Unlock()
		e := writeErr
		writeErr = nil
		return e
	}
	req := func(method, path string) string {
		return method + " " + path + " HTTP/1.1\r\nHost: x\r\n\r\n"
	}

	t.Run("exact keeps the connection alive", func(t *testing.T) {
		c, br := dial(t, r.addr)
		for i := 0; i < 2; i++ {
			c.Write([]byte(req("GET", "/exact")))
			resp, body := readResp(t, br, "GET")
			if resp.StatusCode != 200 || body != "12345" || resp.Close {
				t.Fatalf("round %d: %d %q close=%v", i, resp.StatusCode, body, resp.Close)
			}
		}
	})
	for _, tt := range []struct{ name, path string }{
		{"longer", "/longer"},
		{"longer, in two writes", "/longer-two-writes"},
		{"longer through ReadFrom", "/readfrom-longer"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			before := strings.Count(r.logs.String(), "Response content longer than Content-Length")
			c, br := dial(t, r.addr)
			c.Write([]byte(req("GET", tt.path)))
			resp, err := http.ReadResponse(br, &http.Request{Method: "GET"})
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(resp.Body)
			if len(b) >= 5 && tt.path == "/longer" {
				t.Errorf("the excess must not be sent: %q", b)
			}
			if tt.path != "/readfrom-longer" {
				// With ReadFrom the excess is never sent, so the response is
				// complete and net/http may keep the connection.
				expectClosed(t, c, br, 3*time.Second)
			}
			if err := lastErr(); !errors.Is(err, http.ErrContentLength) {
				t.Errorf("the handler must see http.ErrContentLength, got %v", err)
			}
			deadline := time.Now().Add(3 * time.Second)
			for strings.Count(r.logs.String(), "Response content longer than Content-Length") == before {
				if time.Now().After(deadline) {
					t.Fatalf("not logged:\n%s", r.logs.String())
				}
				time.Sleep(5 * time.Millisecond)
			}
			if !strings.Contains(r.logs.String(), "ERROR:    Response content longer than Content-Length") {
				t.Errorf("log:\n%s", r.logs.String())
			}
		})
	}
	for _, path := range []string{"/shorter", "/readfrom-shorter"} {
		t.Run("shorter "+path, func(t *testing.T) {
			before := strings.Count(r.logs.String(), "Response content shorter than Content-Length")
			c, br := dial(t, r.addr)
			c.Write([]byte(req("GET", path)))
			resp, err := http.ReadResponse(br, &http.Request{Method: "GET"})
			if err != nil {
				t.Fatal(err)
			}
			b, err := io.ReadAll(resp.Body)
			if err == nil {
				t.Errorf("a short body must be reported as an error to the client, got %d bytes", len(b))
			}
			expectClosed(t, c, br, 3*time.Second)
			deadline := time.Now().Add(3 * time.Second)
			for strings.Count(r.logs.String(), "Response content shorter than Content-Length") == before {
				if time.Now().After(deadline) {
					t.Fatalf("not logged:\n%s", r.logs.String())
				}
				time.Sleep(5 * time.Millisecond)
			}
		})
	}
	t.Run("HEAD and 304 are not mismatches", func(t *testing.T) {
		before := r.logs.String()
		c, br := dial(t, r.addr)
		for _, rq := range []struct {
			method, path string
			status       int
		}{{"HEAD", "/head", 200}, {"HEAD", "/head-write", 200}, {"GET", "/304", 304}} {
			c.Write([]byte(req(rq.method, rq.path)))
			resp, _ := readResp(t, br, rq.method)
			if resp.StatusCode != rq.status || resp.Close {
				t.Errorf("%s %s: %d close=%v", rq.method, rq.path, resp.StatusCode, resp.Close)
			}
			if rq.status == 200 && resp.Header.Get("Content-Length") == "" {
				t.Errorf("HEAD must keep Content-Length: %v", resp.Header)
			}
		}
		time.Sleep(50 * time.Millisecond)
		if after := r.logs.String(); after != before {
			t.Errorf("nothing may be logged:\n%s", strings.TrimPrefix(after, before))
		}
	})
}

func TestHEADSuppressesTheBody(t *testing.T) {
	t.Parallel()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "5")
		fmt.Fprint(w, "hello")
	})
	r := startRun(t, h, Config{})
	c, br := dial(t, r.addr)
	c.Write([]byte("HEAD / HTTP/1.1\r\nHost: x\r\n\r\n"))
	resp, body := readResp(t, br, "HEAD")
	if resp.StatusCode != 200 || body != "" || resp.ContentLength != 5 {
		t.Errorf("%d %q cl=%d", resp.StatusCode, body, resp.ContentLength)
	}
	// The connection is in sync: the next response is intact.
	c.Write([]byte(getRoot))
	if _, body := readResp(t, br, "GET"); body != "hello" {
		t.Errorf("next body = %q", body)
	}
}

func TestConnectionCloseRequest(t *testing.T) {
	t.Parallel()
	r := startRun(t, plainHandler(), Config{})
	c, br := dial(t, r.addr)
	c.Write([]byte("GET / HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n"))
	resp, body := readResp(t, br, "GET")
	if body != "hello" || !resp.Close {
		t.Errorf("%q close=%v %v", body, resp.Close, resp.Header)
	}
	expectClosed(t, c, br, 3*time.Second)
}

func TestKeepAliveTimeout(t *testing.T) {
	t.Parallel()
	r := startRun(t, plainHandler(), Config{TimeoutKeepAlive: 150 * time.Millisecond})
	c, br := dial(t, r.addr)
	c.Write([]byte(getRoot))
	if _, body := readResp(t, br, "GET"); body != "hello" {
		t.Fatal(body)
	}
	// Reusable within the timeout...
	time.Sleep(50 * time.Millisecond)
	c.Write([]byte(getRoot))
	if _, body := readResp(t, br, "GET"); body != "hello" {
		t.Fatal(body)
	}
	// ...and closed after it (the timer re-arms after each response).
	expectClosed(t, c, br, 3*time.Second)
}

func TestKeepAliveTimerIsNotRunningBeforeTheFirstRequestBodyEnds(t *testing.T) {
	t.Parallel()
	// A slow request body is not an idle connection: TimeoutKeepAlive only
	// counts the time between requests (uvicorn arms it in on_response_complete).
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		fmt.Fprint(w, len(b))
	})
	r := startRun(t, h, Config{TimeoutKeepAlive: 100 * time.Millisecond})
	c, br := dial(t, r.addr)
	c.Write([]byte("POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 4\r\n\r\nab"))
	time.Sleep(300 * time.Millisecond)
	c.Write([]byte("cd"))
	if _, body := readResp(t, br, "POST"); body != "4" {
		t.Errorf("body = %q", body)
	}
}

func TestIdleConnectionBeforeTheFirstRequestIsCutByReadHeaderTimeout(t *testing.T) {
	t.Parallel()
	r := startRun(t, plainHandler(), Config{ReadHeaderTimeout: 150 * time.Millisecond})
	c, br := dial(t, r.addr) // connects and says nothing
	expectCutOff(t, c, br)
}

func TestSlowlorisDrippedHeadersAreCutOff(t *testing.T) {
	t.Parallel()
	r := startRun(t, plainHandler(), Config{ReadHeaderTimeout: 200 * time.Millisecond})
	c, br := dial(t, r.addr)
	// One byte every 40ms never finishes inside 200ms.
	go func() {
		for _, b := range []byte("GET / HTTP/1.1\r\nHost: x\r\nX-A: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\r\n\r\n") {
			if _, err := c.Write([]byte{b}); err != nil {
				return
			}
			time.Sleep(40 * time.Millisecond)
		}
	}()
	expectCutOff(t, c, br)
}

func TestNegativeReadHeaderTimeoutDisablesIt(t *testing.T) {
	t.Parallel()
	r := startRun(t, plainHandler(), Config{ReadHeaderTimeout: -1})
	c, br := dial(t, r.addr)
	c.Write([]byte("GET / HTTP/1.1\r\n"))
	expectOpen(t, c, br, 300*time.Millisecond)
	c.Write([]byte("Host: x\r\n\r\n"))
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, body := readResp(t, br, "GET"); body != "hello" {
		t.Errorf("body = %q", body)
	}
}

func TestHeaderSizeLimit(t *testing.T) {
	t.Parallel()
	big := func(n int) string {
		return "GET / HTTP/1.1\r\nHost: x\r\nX-Big: " + strings.Repeat("a", n) + "\r\n\r\n"
	}
	t.Run("default accepts 64 KiB", func(t *testing.T) {
		t.Parallel()
		r := startRun(t, plainHandler(), Config{})
		resp, body := roundTrip(t, r.addr, big(64*1024))
		if resp.StatusCode != 200 || body != "hello" {
			t.Errorf("%d %q", resp.StatusCode, body)
		}
	})
	t.Run("H11MaxIncompleteEventSize rejects larger headers with 431", func(t *testing.T) {
		t.Parallel()
		r := startRun(t, plainHandler(), Config{H11MaxIncompleteEventSize: 8 * 1024})
		c, br := dial(t, r.addr)
		go c.Write([]byte(big(64 * 1024))) // the server stops reading: do not block on the write
		resp, _ := readResp(t, br, "GET")
		if resp.StatusCode != http.StatusRequestHeaderFieldsTooLarge {
			t.Errorf("status = %d", resp.StatusCode)
		}
		// within the limit still works
		resp, body := roundTrip(t, r.addr, big(1024))
		if resp.StatusCode != 200 || body != "hello" {
			t.Errorf("%d %q", resp.StatusCode, body)
		}
	})
}

func TestInvalidRequestIs400(t *testing.T) {
	t.Parallel()
	r := startRun(t, plainHandler(), Config{})
	c, br := dial(t, r.addr)
	c.Write([]byte("GARBAGE\r\n\r\n"))
	resp, _ := readResp(t, br, "GET")
	if resp.StatusCode != 400 || !resp.Close {
		t.Errorf("%d close=%v", resp.StatusCode, resp.Close)
	}
}

func TestExpect100Continue(t *testing.T) {
	t.Parallel()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ignore" {
			fmt.Fprint(w, "no body read")
			return
		}
		b, _ := io.ReadAll(r.Body)
		fmt.Fprintf(w, "got %s", b)
	})
	r := startRun(t, h, Config{})
	t.Run("sent when the handler reads the body", func(t *testing.T) {
		c, br := dial(t, r.addr)
		c.Write([]byte("POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 5\r\nExpect: 100-continue\r\n\r\n"))
		cont, err := http.ReadResponse(br, nil)
		if err != nil || cont.StatusCode != 100 {
			t.Fatalf("want 100 Continue, got %v, %v", cont, err)
		}
		c.Write([]byte("hello"))
		resp, body := readResp(t, br, "POST")
		if resp.StatusCode != 200 || body != "got hello" {
			t.Errorf("%d %q", resp.StatusCode, body)
		}
	})
	t.Run("not sent when the handler never reads", func(t *testing.T) {
		c, br := dial(t, r.addr)
		c.Write([]byte("POST /ignore HTTP/1.1\r\nHost: x\r\nContent-Length: 5\r\nExpect: 100-continue\r\n\r\n"))
		resp, body := readResp(t, br, "POST")
		if resp.StatusCode != 200 || body != "no body read" {
			t.Errorf("want the final response with no 100 first, got %d %q", resp.StatusCode, body)
		}
	})
}

func TestStreamingFlushThroughTheGuard(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "first")
		if err := http.NewResponseController(w).Flush(); err != nil {
			panic(err)
		}
		<-release
		fmt.Fprint(w, "second")
	})
	r := startRun(t, h, Config{})
	c, br := dial(t, r.addr)
	c.Write([]byte(getRoot))
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 5)
	if _, err := io.ReadFull(resp.Body, buf); err != nil || string(buf) != "first" {
		t.Fatalf("first chunk = %q, %v", buf, err)
	}
	close(release)
	rest, _ := io.ReadAll(resp.Body)
	if string(rest) != "second" {
		t.Errorf("rest = %q", rest)
	}
}

// capsHandler reports which optional interfaces the ResponseWriter has.
func TestResponseWriterKeepsTheOptionalInterfaces(t *testing.T) {
	t.Parallel()
	var got string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var caps []string
		if _, ok := w.(http.Flusher); ok {
			caps = append(caps, "flusher")
		}
		if _, ok := w.(http.Hijacker); ok {
			caps = append(caps, "hijacker")
		}
		if _, ok := w.(io.ReaderFrom); ok {
			caps = append(caps, "readerfrom")
		}
		if _, ok := w.(interface{ Unwrap() http.ResponseWriter }); ok {
			caps = append(caps, "unwrap")
		}
		rc := http.NewResponseController(w)
		if err := rc.SetReadDeadline(time.Now().Add(time.Minute)); err != nil {
			caps = append(caps, "no-setreaddeadline:"+err.Error())
		}
		if err := rc.SetWriteDeadline(time.Now().Add(time.Minute)); err != nil {
			caps = append(caps, "no-setwritedeadline:"+err.Error())
		}
		got = strings.Join(caps, ",")
		fmt.Fprint(w, "ok")
	})
	r := startRun(t, h, Config{})
	roundTrip(t, r.addr, getRoot)
	if got != "flusher,hijacker,readerfrom,unwrap" {
		t.Errorf("capabilities = %q", got)
	}
}

// The guard builds a wrapper that has exactly the optional interfaces of the
// writer it wraps, so that a type assertion on the wrapper gives the same
// answer as on the original (a Hijacker that is not one would send a WebSocket
// upgrade down a path that fails).
type fakeBase struct{ h http.Header }

func (f *fakeBase) Header() http.Header         { return f.h }
func (f *fakeBase) Write(p []byte) (int, error) { return len(p), nil }
func (f *fakeBase) WriteHeader(int)             {}

type fakeFlusher struct{ *fakeBase }

func (fakeFlusher) Flush() {}

type fakeHijacker struct{ *fakeBase }

func (fakeHijacker) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return nil, nil, http.ErrNotSupported
}

type fakePusher struct{ *fakeBase }

func (fakePusher) Push(string, *http.PushOptions) error { return nil }

type fakeReaderFrom struct{ *fakeBase }

func (f fakeReaderFrom) ReadFrom(r io.Reader) (int64, error) { return io.Copy(io.Discard, r) }

func TestWrapperCapabilitiesMatchTheOriginal(t *testing.T) {
	t.Parallel()
	for mask := 0; mask < 16; mask++ {
		base := &fakeBase{h: http.Header{}}
		var w http.ResponseWriter = base
		// Compose a writer with the capabilities named by mask. Go cannot
		// embed conditionally, so build a struct per flag combination.
		w = composeFake(base, mask)
		g, _ := newGuardWriter(w, &http.Request{Method: "GET"}, nil, nil)
		_, f := g.(http.Flusher)
		_, h := g.(http.Hijacker)
		_, p := g.(http.Pusher)
		_, rf := g.(io.ReaderFrom)
		if !f {
			t.Errorf("mask %d: Flusher must always be present", mask)
		}
		if h != (mask&2 != 0) || p != (mask&4 != 0) || rf != (mask&8 != 0) {
			t.Errorf("mask %d: hijacker=%v pusher=%v readerfrom=%v", mask, h, p, rf)
		}
		u, ok := g.(interface{ Unwrap() http.ResponseWriter })
		if !ok || u.Unwrap() != w {
			t.Errorf("mask %d: Unwrap must return the original", mask)
		}
	}
}

// composeFake returns a ResponseWriter that has the interfaces selected by
// mask: 1 Flusher (ignored: always on, see above), 2 Hijacker, 4 Pusher, 8
// ReaderFrom.
func composeFake(b *fakeBase, mask int) http.ResponseWriter {
	type (
		F  = fakeFlusher
		H  = fakeHijacker
		P  = fakePusher
		R  = fakeReaderFrom
		fb = *fakeBase
	)
	switch mask & 14 {
	case 0:
		return flusherOnly{F{b}}
	case 2:
		return struct {
			fb
			F
			H
		}{b, F{b}, H{b}}
	case 4:
		return struct {
			fb
			F
			P
		}{b, F{b}, P{b}}
	case 6:
		return struct {
			fb
			F
			H
			P
		}{b, F{b}, H{b}, P{b}}
	case 8:
		return struct {
			fb
			F
			R
		}{b, F{b}, R{b}}
	case 10:
		return struct {
			fb
			F
			H
			R
		}{b, F{b}, H{b}, R{b}}
	case 12:
		return struct {
			fb
			F
			P
			R
		}{b, F{b}, P{b}, R{b}}
	}
	return struct {
		fb
		F
		H
		P
		R
	}{b, F{b}, H{b}, P{b}, R{b}}
}

type flusherOnly struct{ fakeFlusher }

func TestGuardWriterWithRecorderLikeWriter(t *testing.T) {
	t.Parallel()
	// A writer without Flush at all still works (Flush is a no-op).
	b := &fakeBase{h: http.Header{}}
	g, _ := newGuardWriter(b, &http.Request{Method: "GET"}, nil, nil)
	g.(http.Flusher).Flush()
	if _, err := g.Write([]byte("x")); err != nil {
		t.Error(err)
	}
}

func TestConcurrentRequestsThroughTheGuard(t *testing.T) {
	t.Parallel()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("p") == "1" {
			panic("x")
		}
		w.Header().Set("Content-Length", "2")
		fmt.Fprint(w, "ok")
	})
	r := startRun(t, h, Config{Headers: [][2]string{{"X-A", "1"}}})
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Go(func() {
			path := "/"
			if i%2 == 0 {
				path = "/?p=1"
			}
			resp, err := http.Get(r.url + path)
			if err != nil {
				t.Error(err)
				return
			}
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			want := 200
			if i%2 == 0 {
				want = 500
			}
			if resp.StatusCode != want || resp.Header.Get("X-A") != "1" {
				t.Errorf("%s: %d %v", path, resp.StatusCode, resp.Header)
			}
		})
	}
	wg.Wait()
}

func TestDefaultHeadersPlanIsReusable(t *testing.T) {
	t.Parallel()
	// P9-03 writes the 101 of a WebSocket handshake itself and needs the same
	// default headers.
	c, _, _, _ := Config{NoDateHeader: true, Headers: [][2]string{{"X-A", "1"}}}.prepare(noEnv())
	p := newDefaultHeaders(c)
	h := http.Header{}
	p.apply(h)
	var b bytes.Buffer
	h.Write(&b)
	if h.Get("Server") != "fastapi-go" || h.Get("X-A") != "1" {
		t.Errorf("headers: %q", b.String())
	}
	if v, ok := h["Date"]; !ok || v != nil {
		t.Errorf("a suppressed Date is a nil entry: %v", h)
	}
}

// discardRW is a ResponseWriter with the interfaces of net/http's HTTP/1 one,
// that costs nothing, so the benchmark measures the guard.
type discardRW struct{ h http.Header }

func (d *discardRW) Header() http.Header         { return d.h }
func (d *discardRW) Write(p []byte) (int, error) { return len(p), nil }
func (d *discardRW) WriteHeader(int)             {}
func (d *discardRW) Flush()                      {}
func (d *discardRW) ReadFrom(r io.Reader) (int64, error) {
	return io.Copy(io.Discard, r)
}
func (d *discardRW) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return nil, nil, http.ErrNotSupported
}

func BenchmarkGuard(b *testing.B) {
	c, _, _, _ := Config{Headers: [][2]string{{"X-A", "1"}}}.prepare(noEnv())
	h := newHTTPGuard(c, nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "2")
		io.WriteString(w, "ok")
	}))
	req, _ := http.NewRequest("GET", "http://x/", nil)
	w := &discardRW{h: http.Header{}}
	b.ReportAllocs()
	for b.Loop() {
		clear(w.h)
		h.ServeHTTP(w, req)
	}
}

func TestFlushErrorReportsADisconnectedClient(t *testing.T) {
	t.Parallel()
	started := make(chan struct{})
	result := make(chan error, 1)
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rc := http.NewResponseController(w)
		chunk := bytes.Repeat([]byte("x"), 32*1024)
		close(started)
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := w.Write(chunk); err != nil {
				result <- err
				return
			}
			if err := rc.Flush(); err != nil {
				result <- err
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		result <- nil
	})
	r := startRun(t, h, Config{})
	c, _ := dial(t, r.addr)
	c.Write([]byte(getRoot))
	<-started
	c.Close() // the SSE / JSONL client goes away
	if err := <-result; err == nil {
		t.Error("Flush and Write kept succeeding after the client disconnected")
	}
}

func TestFlushErrorFallbacks(t *testing.T) {
	t.Parallel()
	req := &http.Request{Method: "GET"}
	// no Flusher at all: not supported
	g, _ := newGuardWriter(&fakeBase{h: http.Header{}}, req, nil, nil)
	if err := http.NewResponseController(g).Flush(); !errors.Is(err, http.ErrNotSupported) {
		t.Errorf("no flusher: %v", err)
	}
	// Flusher only: nil
	g, _ = newGuardWriter(fakeFlusher{&fakeBase{h: http.Header{}}}, req, nil, nil)
	if err := http.NewResponseController(g).Flush(); err != nil {
		t.Errorf("flusher: %v", err)
	}
	// FlushError wins over Flush
	want := errors.New("gone")
	g, _ = newGuardWriter(fakeFlushError{&fakeBase{h: http.Header{}}, want}, req, nil, nil)
	if err := http.NewResponseController(g).Flush(); err != want {
		t.Errorf("flush error: %v", err)
	}
}

type fakeFlushError struct {
	*fakeBase
	err error
}

func (f fakeFlushError) Flush()            { panic("FlushError must be preferred") }
func (f fakeFlushError) FlushError() error { return f.err }

func TestDefaultHeaderValuesAreNotSharedBetweenResponses(t *testing.T) {
	t.Parallel()
	c, _, _, _ := Config{Headers: [][2]string{{"X-A", "1"}, {"X-A", "2"}}}.prepare(noEnv())
	p := newDefaultHeaders(c)
	h1, h2 := http.Header{}, http.Header{}
	p.apply(h1)
	h1["Server"][0] = "mutated" // a handler editing the value in place
	h1["X-A"][1] = "mutated"
	h1.Add("X-A", "3") // and appending
	p.apply(h2)
	if h2.Get("Server") != "fastapi-go" || strings.Join(h2["X-A"], ",") != "1,2" {
		t.Errorf("another response saw the edit: %v", h2)
	}
}

// A response that the guard counts as started but to which nothing reached net/http (a
// Write refused for exceeding the declared Content-Length, a zero-byte ReadFrom) keeps
// the status it started with: a later WriteHeader is superfluous, as in net/http, so the
// status that went out is the one the log line and the default headers were made for
// (P13-09).
func TestGuardWriteHeaderAfterStartIsIgnored(t *testing.T) {
	t.Parallel()
	c, _, _, _ := Config{}.prepare(noEnv())
	tests := []struct {
		name string
		do   func(w http.ResponseWriter)
		code int
	}{
		{"refused write", func(w http.ResponseWriter) {
			w.Header().Set("Content-Length", "1")
			_, _ = w.Write([]byte("too long")) // refused: nothing reaches net/http
			w.WriteHeader(http.StatusTeapot)
		}, http.StatusOK},
		{"zero-byte ReadFrom", func(w http.ResponseWriter) {
			_, _ = io.Copy(w, io.LimitReader(strings.NewReader("x"), 0)) // io.ReaderFrom, no WriterTo
			w.WriteHeader(http.StatusTeapot)
			w.Header().Set("X-Late", "1")
		}, http.StatusOK},
		{"final status then another", func(w http.ResponseWriter) {
			w.WriteHeader(http.StatusAccepted)
			w.WriteHeader(http.StatusTeapot)
		}, http.StatusAccepted},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { tc.do(w) })
			rec := httptest.NewRecorder()
			// httptest.ResponseRecorder implements ReadFrom only through the wrapper below.
			newHTTPGuard(c, nil, h).ServeHTTP(rfRecorder{rec}, httptest.NewRequest(http.MethodGet, "/", nil))
			if rec.Code != tc.code {
				t.Fatalf("status %d, want %d", rec.Code, tc.code)
			}
			if rec.Result().Header.Get("X-Late") != "" {
				t.Fatalf("a header set after the start went out: %v", rec.Result().Header)
			}
		})
	}
}

// srcRecorder is the net/http-like ResponseWriter whose ReadFrom records what it was given.
type srcRecorder struct {
	discardRW
	src io.Reader
}

func (s *srcRecorder) ReadFrom(r io.Reader) (int64, error) {
	s.src = r
	return io.Copy(io.Discard, r)
}

// net/http hands a file to sendfile only when the reader it is given is the file (an
// *os.File, or the os.fileWithoutWriteTo that io.Copy makes of it: a syscall.Conn) or a
// single io.LimitedReader around it (net.sendFile looks one level deep). The guard
// limits what a handler writes to its declared Content-Length; it must do that
// without hiding the file under a second io.LimitedReader, or the response is copied
// through user space (P13-02, the static scenario of docs/benchmarks.md).
func TestGuardKeepsSendfilePossible(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "blob")
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		header string // Content-Length declared; "" for none
		wrap   bool   // the handler gives io.Copy a LimitedReader (as FileResponse does)
		limit  int64
	}{
		{"file, declared", "4096", false, 0},
		{"limited file, declared", "4096", true, 4096},
		{"limited file, shorter than declared", "4096", true, 1000},
		{"limited file, longer than declared", "1000", true, 4096},
		{"limited file, not declared", "", true, 1000},
		{"file, not declared", "", false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c, _, _, _ := Config{}.prepare(noEnv())
			var sent int64
			h := newHTTPGuard(c, nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				f, err := os.Open(path)
				if err != nil {
					t.Error(err)
					return
				}
				defer f.Close()
				if tc.header != "" {
					w.Header().Set("Content-Length", tc.header)
				}
				var src io.Reader = f
				if tc.wrap {
					src = &io.LimitedReader{R: f, N: tc.limit}
				}
				sent, _ = io.Copy(w, src)
			}))
			req, _ := http.NewRequest("GET", "http://x/", nil)
			w := &srcRecorder{discardRW: discardRW{h: http.Header{}}}
			h.ServeHTTP(w, req)
			inner := w.src
			if lr, ok := inner.(*io.LimitedReader); ok {
				inner = lr.R
			}
			if _, ok := inner.(syscall.Conn); !ok {
				t.Errorf("the ReadFrom of the wrapped writer got %T (inside at most one io.LimitedReader: %T); sendfile cannot be used", w.src, inner)
			}
			if want := min(4096, tc.limit); tc.wrap && tc.header == "" && sent != want {
				t.Errorf("sent %d bytes, want %d", sent, want)
			}
		})
	}
}
