package uvicorn

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The limits of P8-06: limit_concurrency, limit_max_requests with its jitter,
// and limit_connection_max_age. Expectations come from uvicorn's
// tests/protocols/test_http.py, test_http2.py and test_server.py.

// fakeClock is a clock that tests move by hand.
type fakeClock struct{ ns atomic.Int64 }

func newFakeClock() *fakeClock {
	c := &fakeClock{}
	c.ns.Store(time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC).UnixNano())
	return c
}
func (c *fakeClock) now() time.Time          { return time.Unix(0, c.ns.Load()).UTC() }
func (c *fakeClock) advance(d time.Duration) { c.ns.Add(int64(d)) }

// started is a Server running on a loopback listener, with hooks that Run does
// not give.
type started struct {
	t    *testing.T
	s    *Server
	url  string
	addr string
	logs *syncBuf
	done chan error
	stop context.CancelFunc
}

func startServer(t *testing.T, h http.Handler, cfg Config, rt limitRuntime) *started {
	t.Helper()
	ln := mustListen(t)
	logs := &syncBuf{}
	cfg.Listener, cfg.LogWriter, cfg.AccessLogWriter = ln, logs, io.Discard
	s := NewServer(h, cfg)
	s.rt = rt
	ctx, cancel := context.WithCancel(context.Background())
	st := &started{t: t, s: s, addr: ln.Addr().String(), url: "http://" + ln.Addr().String(), logs: logs, done: make(chan error, 1), stop: cancel}
	go func() { st.done <- s.Serve(ctx) }()
	select {
	case <-s.Started():
	case err := <-st.done:
		t.Fatalf("Serve returned %v\n%s", err, logs.String())
	case <-time.After(5 * time.Second):
		t.Fatal("the server did not start")
	}
	t.Cleanup(func() {
		cancel()
		s.ForceExit()
		select {
		case <-s.finished: // Serve may have been waited for by the test already
		case <-time.After(5 * time.Second):
		}
	})
	return st
}

func (s *started) shutdown() error {
	s.t.Helper()
	s.stop()
	select {
	case err := <-s.done:
		return err
	case <-time.After(5 * time.Second):
		s.t.Fatalf("Serve did not return; log:\n%s", s.logs.String())
		return nil
	}
}

// blocker is a handler that holds its requests until released.
type blocker struct {
	enter   chan struct{}
	release chan struct{}
	calls   atomic.Int64
}

func newBlocker() *blocker {
	return &blocker{enter: make(chan struct{}, 64), release: make(chan struct{})}
}

func (b *blocker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b.calls.Add(1)
	b.enter <- struct{}{}
	if r.URL.Path != "/fast" {
		select {
		case <-b.release:
		case <-r.Context().Done():
		}
	}
	fmt.Fprint(w, "done")
}

func (b *blocker) waitEntered(t *testing.T, n int) {
	t.Helper()
	for range n {
		select {
		case <-b.enter:
		case <-time.After(5 * time.Second):
			t.Fatal("the handler was not entered")
		}
	}
}

type result struct {
	code  int
	body  string
	close bool
	hdr   http.Header
	err   error
}

func fetch(c *http.Client, url string) <-chan result {
	ch := make(chan result, 1)
	go func() {
		resp, err := c.Get(url)
		if err != nil {
			ch <- result{err: err}
			return
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		ch <- result{code: resp.StatusCode, body: string(b), close: resp.Close, hdr: resp.Header}
	}()
	return ch
}

func await(t *testing.T, ch <-chan result) result {
	t.Helper()
	select {
	case r := <-ch:
		if r.err != nil {
			t.Fatal(r.err)
		}
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("no response")
		return result{}
	}
}

// ---------------------------------------------------------------------------
// limit_concurrency

func TestLimitConcurrency503(t *testing.T) {
	for _, m := range allModes {
		t.Run(m.name, func(t *testing.T) {
			b := newBlocker()
			r, c := startMode(t, m, b, Config{LimitConcurrency: 2})
			first, second := fetch(c, r.url+"/a"), fetch(c, r.url+"/b")
			b.waitEntered(t, 2)

			// The third request is refused without reaching the handler.
			res := await(t, fetch(c, r.url+"/c"))
			if res.code != 503 || res.body != "Service Unavailable" {
				t.Fatalf("status %d body %q", res.code, res.body)
			}
			if got := res.hdr.Get("Content-Type"); got != "text/plain; charset=utf-8" {
				t.Errorf("Content-Type = %q", got)
			}
			if got := res.hdr.Get("Content-Length"); got != "19" {
				t.Errorf("Content-Length = %q", got)
			}
			if m.major == 1 && !res.close {
				t.Error("HTTP/1.1: the 503 must say Connection: close")
			}
			if res.hdr.Get("Server") == "" || res.hdr.Get("Date") == "" {
				t.Errorf("the 503 has the default headers: %v", res.hdr)
			}
			if b.calls.Load() != 2 {
				t.Errorf("the handler ran %d times, want 2", b.calls.Load())
			}
			r.logs.waitFor(t, "WARNING:  Exceeded concurrency limit.")

			// The requests in progress are not disturbed, and when they are
			// done the server accepts again.
			close(b.release)
			if res := await(t, first); res.code != 200 || res.body != "done" {
				t.Errorf("first: %+v", res)
			}
			if res := await(t, second); res.code != 200 || res.body != "done" {
				t.Errorf("second: %+v", res)
			}
			if res := await(t, fetch(c, r.url+"/d")); res.code != 200 {
				t.Errorf("after the release: %+v", res)
			}
		})
	}
}

func TestLimitConcurrencyOneServesNoMoreThanOne(t *testing.T) {
	// uvicorn with limit_concurrency=1 refuses even a lone request (its count
	// includes the connection itself); here a limit of 1 serves one request.
	b := newBlocker()
	r := startRun(t, b, Config{LimitConcurrency: 1})
	first := fetch(noKeepAlive, r.url+"/a")
	b.waitEntered(t, 1)
	if res := await(t, fetch(noKeepAlive, r.url+"/b")); res.code != 503 {
		t.Errorf("status %d", res.code)
	}
	close(b.release)
	if res := await(t, first); res.code != 200 {
		t.Errorf("first: %+v", res)
	}
	if code, _ := get(t, r.url+"/c"); code != 200 {
		t.Errorf("a lone request: %d", code)
	}
}

func TestLimitConcurrencyIgnoresIdleConnections(t *testing.T) {
	r := startRun(t, plainHandler(), Config{LimitConcurrency: 1, TimeoutKeepAlive: time.Minute})
	// Three idle keep-alive connections do not count (uvicorn counts them).
	for range 3 {
		c, err := net.Dial("tcp", r.addr)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		fmt.Fprintf(c, "GET / HTTP/1.1\r\nHost: x\r\n\r\n")
		resp, err := http.ReadResponse(bufio.NewReader(c), nil)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("%v %v", resp, err)
		}
		io.Copy(io.Discard, resp.Body)
	}
}

func TestLimitConcurrencyRefusesUpgradeRequestsToo(t *testing.T) {
	// uvicorn lets a WebSocket upgrade through the limit; here the request that
	// says "Upgrade: websocket" is counted and refused like any other, because
	// two headers that any client can add would otherwise get round the limit.
	for _, ws := range []string{"", "none"} {
		t.Run("ws="+ws, func(t *testing.T) {
			b := newBlocker()
			r := startRun(t, b, Config{LimitConcurrency: 1, WS: ws})
			first := fetch(noKeepAlive, r.url+"/a")
			b.waitEntered(t, 1)
			raw := rawGet(t, r.addr, "GET /api/items HTTP/1.1\r\nHost: x\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
			if !strings.HasPrefix(raw, "HTTP/1.1 503 Service Unavailable") {
				t.Fatalf("a request that only says upgrade is refused:\n%s", raw)
			}
			if b.calls.Load() != 1 {
				t.Errorf("the handler ran %d times", b.calls.Load())
			}
			close(b.release)
			await(t, first)
		})
	}
}

func TestLimitConcurrencyCountsAHijackedHandlerUntilItReturns(t *testing.T) {
	enter := make(chan struct{}, 1)
	release := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/hijack" {
			fmt.Fprint(w, "ok")
			return
		}
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		enter <- struct{}{}
		<-release
	})
	r := startRun(t, h, Config{LimitConcurrency: 1})
	c, err := net.Dial("tcp", r.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	fmt.Fprintf(c, "GET /hijack HTTP/1.1\r\nHost: x\r\n\r\n")
	<-enter
	if code, _ := get(t, r.url+"/other"); code != 503 {
		t.Errorf("while the hijacked handler runs: %d", code)
	}
	close(release)
	deadline := time.Now().Add(5 * time.Second)
	for {
		code, _ := get(t, r.url+"/other")
		if code == 200 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("still %d after the hijacked handler returned", code)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestLimitConcurrencyNeverExceedsTheLimit(t *testing.T) {
	const limit = 5
	var cur, peak atomic.Int64
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := cur.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(2 * time.Millisecond)
		cur.Add(-1)
		fmt.Fprint(w, "ok")
	})
	r := startRun(t, h, Config{LimitConcurrency: limit})
	c := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 64}, Timeout: 10 * time.Second}
	defer c.Transport.(*http.Transport).CloseIdleConnections()
	var wg sync.WaitGroup
	var ok, refused atomic.Int64
	for range 40 {
		wg.Go(func() {
			for range 10 {
				resp, err := c.Get(r.url + "/")
				if err != nil {
					continue
				}
				io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
				switch resp.StatusCode {
				case 200:
					ok.Add(1)
				case 503:
					refused.Add(1)
				}
			}
		})
	}
	wg.Wait()
	if peak.Load() > limit {
		t.Errorf("%d requests ran at once, limit %d", peak.Load(), limit)
	}
	if ok.Load() == 0 || refused.Load() == 0 {
		t.Errorf("ok=%d refused=%d: expected both", ok.Load(), refused.Load())
	}
	if n := cur.Load(); n != 0 {
		t.Errorf("%d handlers still running", n)
	}
}

func TestLimitsSlotsAreReturned(t *testing.T) {
	t.Parallel()
	l := newLimits(Config{LimitConcurrency: 2}, limitRuntime{})
	req := &http.Request{Header: http.Header{}}
	first, second, third := l.admit(), l.admit(), l.admit()
	if !first || !second || third {
		t.Fatal("two slots")
	}
	l.done()
	if !l.admit() {
		t.Fatal("a returned slot is free")
	}
	var nilLimits *limits
	if !nilLimits.admit() {
		t.Error("nil admits")
	}
	nilLimits.done()
	nilLimits.completed()
	if nilLimits.expired(req) || nilLimits.reachedCh() != nil {
		t.Error("nil has no limits")
	}
	if newLimits(Config{}, limitRuntime{}) != nil {
		t.Error("no limits configured: nil")
	}
}

// ---------------------------------------------------------------------------
// limit_max_requests

func TestLimitMaxRequestsTerminatesWithExitCodeZero(t *testing.T) {
	r := startRun(t, plainHandler(), Config{LimitMaxRequests: 3})
	for i := 1; i <= 3; i++ {
		if code, _ := get(t, r.url+"/"); code != 200 {
			t.Fatalf("request %d: %d", i, code)
		}
	}
	// No signal was sent: the limit ends the server, gracefully.
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatalf("Run = %v, want nil (exit code 0)", err)
	}
	logs := r.logs.String()
	for _, want := range []string{
		"INFO:     Maximum request limit of 3 exceeded. Terminating process.\n",
		"INFO:     Shutting down\n",
		"INFO:     Finished server process [",
	} {
		if !strings.Contains(logs, want) {
			t.Errorf("log lacks %q:\n%s", want, logs)
		}
	}
	if strings.Index(logs, "Maximum request") > strings.Index(logs, "Shutting down") {
		t.Errorf("order:\n%s", logs)
	}
}

func TestLimitMaxRequestsReturnsNilSoMainExitsZero(t *testing.T) {
	ln := mustListen(t)
	cfg := Config{Listener: ln, LimitMaxRequests: 1, LogWriter: io.Discard, AccessLogWriter: io.Discard, Signals: make(chan os.Signal)}
	done := make(chan error, 1)
	go func() { done <- Run(plainHandler(), cfg) }()
	get(t, "http://"+ln.Addr().String()+"/")
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("did not stop")
	}
}

func TestLimitMaxRequestsLetsRequestsInFlightFinish(t *testing.T) {
	// uvicorn test_request_than_limit_max_requests_warn_log: two concurrent
	// requests with a limit of 1 both complete.
	b := newBlocker()
	r := startRun(t, b, Config{LimitMaxRequests: 1})
	slow := fetch(noKeepAlive, r.url+"/slow")
	b.waitEntered(t, 1)
	if res := await(t, fetch(noKeepAlive, r.url+"/fast")); res.code != 200 {
		t.Fatalf("fast: %+v", res)
	}
	r.logs.waitFor(t, "Maximum request limit of 1 exceeded.")
	r.notDone(100 * time.Millisecond) // the slow request keeps the shutdown waiting
	close(b.release)
	if res := await(t, slow); res.code != 200 || res.body != "done" {
		t.Errorf("slow: %+v", res)
	}
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
}

func TestLimitMaxRequestsCountsRefusedAndFailedResponsesNotHijacks(t *testing.T) {
	var calls atomic.Int64
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/panic":
			panic("boom")
		case "/hijack":
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
		}
		fmt.Fprint(w, "ok")
	})
	r := startRun(t, h, Config{LimitMaxRequests: 3})
	if resp, err := noKeepAlive.Get(r.url + "/hijack"); err == nil { // not a response: does not count
		resp.Body.Close()
	}
	if code, _ := get(t, r.url+"/panic"); code != 500 {
		t.Fatalf("panic: %d", code)
	}
	get(t, r.url+"/")
	r.notDone(100 * time.Millisecond) // 2 of 3
	get(t, r.url+"/")
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
}

func TestLimitMaxRequestsJitter(t *testing.T) {
	t.Parallel()
	// intn is asked once, for jitter+1 values, and its answer is added.
	var asked []int
	rt := limitRuntime{intn: func(n int) int { asked = append(asked, n); return n - 1 }}
	l := newLimits(Config{LimitMaxRequests: 5, LimitMaxRequestsJitter: 3}, rt)
	if l.maxRequests != 8 || len(asked) != 1 || asked[0] != 4 {
		t.Errorf("limit %d, intn asked %v", l.maxRequests, asked)
	}
	// The real random numbers stay in [limit, limit+jitter] (uvicorn: 1 <= limit <= 3).
	seen := map[int64]bool{}
	for range 500 {
		l := newLimits(Config{LimitMaxRequests: 1, LimitMaxRequestsJitter: 2}, limitRuntime{})
		if l.maxRequests < 1 || l.maxRequests > 3 {
			t.Fatalf("limit %d out of range", l.maxRequests)
		}
		seen[l.maxRequests] = true
	}
	if len(seen) != 3 {
		t.Errorf("only saw %v", seen)
	}
	// No jitter: no random numbers, and the jitter alone limits nothing.
	called := false
	l = newLimits(Config{LimitMaxRequests: 4}, limitRuntime{intn: func(int) int { called = true; return 0 }})
	if called || l.maxRequests != 4 {
		t.Errorf("limit %d called=%v", l.maxRequests, called)
	}
	if l := newLimits(Config{LimitMaxRequestsJitter: 5, LimitConcurrency: 1}, limitRuntime{}); l.maxRequests != 0 || l.reachedCh() != nil {
		t.Errorf("jitter without a limit: %d", l.maxRequests)
	}
}

func TestLimitMaxRequestsJitterInAServer(t *testing.T) {
	st := startServer(t, plainHandler(), Config{LimitMaxRequests: 1, LimitMaxRequestsJitter: 2}, limitRuntime{intn: func(n int) int { return n - 1 }})
	for range 2 {
		get(t, st.url+"/")
	}
	select {
	case err := <-st.done:
		t.Fatalf("the server stopped after 2 requests, the limit is 1+2: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	get(t, st.url+"/")
	st.logs.waitFor(t, "Maximum request limit of 3 exceeded. Terminating process.")
	if err := <-st.done; err != nil {
		t.Fatal(err)
	}
}

// ---------------------------------------------------------------------------
// limit_connection_max_age

func remoteAddrHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, r.RemoteAddr)
	})
}

func TestLimitConnectionMaxAgeHTTP1(t *testing.T) {
	clock := newFakeClock()
	st := startServer(t, remoteAddrHandler(), Config{LimitConnectionMaxAge: 10 * time.Second, TimeoutKeepAlive: time.Minute},
		limitRuntime{now: clock.now, uniform: func() float64 { return 0 }}) // deadline: 9s
	c := h1Client(t)

	res := await(t, fetch(c, st.url+"/"))
	conn1 := res.body
	if res.close || res.code != 200 {
		t.Fatalf("a young connection stays open: %+v", res)
	}
	clock.advance(8 * time.Second)
	res = await(t, fetch(c, st.url+"/"))
	if res.close || res.body != conn1 {
		t.Fatalf("8s < 9s: still the same open connection: %+v (first %s)", res, conn1)
	}
	// Nothing happens to an idle connection that grows old...
	clock.advance(time.Minute)
	// ...but the response to the next request closes it.
	res = await(t, fetch(c, st.url+"/"))
	if !res.close || res.body != conn1 {
		t.Fatalf("past the age: the response closes the connection: %+v", res)
	}
	// The client opens a new connection, whose clock starts now.
	res = await(t, fetch(c, st.url+"/"))
	if res.close || res.body == conn1 {
		t.Fatalf("a new connection: %+v", res)
	}
}

func TestLimitConnectionMaxAgeZeroClosesAfterTheFirstResponse(t *testing.T) {
	// uvicorn test_limit_connection_max_age with 0 (a negative Duration here).
	r := startRun(t, plainHandler(), Config{LimitConnectionMaxAge: -1})
	c := h1Client(t)
	res := await(t, fetch(c, r.url+"/"))
	if res.code != 200 || !res.close {
		t.Errorf("%+v", res)
	}
}

func TestLimitConnectionMaxAgeNotReached(t *testing.T) {
	r := startRun(t, plainHandler(), Config{LimitConnectionMaxAge: time.Hour, TimeoutKeepAlive: time.Minute})
	c := h1Client(t)
	for range 3 {
		if res := await(t, fetch(c, r.url+"/")); res.close {
			t.Fatalf("%+v", res)
		}
	}
}

// rawGet sends one request over a fresh connection and returns everything the
// server writes until it closes the connection.
func rawGet(t *testing.T, addr, request string) string {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	io.WriteString(c, request)
	b, _ := io.ReadAll(c)
	return string(b)
}

func TestLimitConnectionMaxAgeKeepsAnAppConnectionCloseHeader(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Connection", "Close")
		fmt.Fprint(w, "x")
	})
	r := startRun(t, h, Config{LimitConnectionMaxAge: -1})
	raw := rawGet(t, r.addr, "GET / HTTP/1.1\r\nHost: x\r\n\r\n")
	if n := strings.Count(strings.ToLower(raw), "connection: close"); n != 1 {
		t.Errorf("%d Connection: close headers:\n%s", n, raw)
	}
}

func TestLimitConnectionMaxAgeAddsTheHeaderOnTheWire(t *testing.T) {
	r := startRun(t, plainHandler(), Config{LimitConnectionMaxAge: -1})
	raw := rawGet(t, r.addr, "GET / HTTP/1.1\r\nHost: x\r\n\r\n")
	if !strings.Contains(raw, "Connection: close\r\n") || !strings.HasPrefix(raw, "HTTP/1.1 200 OK") {
		t.Errorf("%s", raw)
	}
}

func TestServiceUnavailableOnTheWire(t *testing.T) {
	// uvicorn test_max_concurrency: 503, content-type, content-length 19,
	// connection: close and the body.
	b := newBlocker()
	r := startRun(t, b, Config{LimitConcurrency: 1})
	first := fetch(noKeepAlive, r.url+"/a")
	b.waitEntered(t, 1)
	raw := rawGet(t, r.addr, "GET / HTTP/1.1\r\nHost: x\r\n\r\n")
	for _, want := range []string{
		"HTTP/1.1 503 Service Unavailable\r\n",
		"Content-Type: text/plain; charset=utf-8\r\n",
		"Content-Length: 19\r\n",
		"Connection: close\r\n",
		"\r\n\r\nService Unavailable",
	} {
		if !strings.Contains(raw, want) {
			t.Errorf("missing %q in:\n%s", want, raw)
		}
	}
	close(b.release)
	await(t, first)
}

func TestLimitConnectionMaxAgeJitterStaysBelowTheAge(t *testing.T) {
	t.Parallel()
	clock := newFakeClock()
	for _, u := range []float64{0, 0.5, 0.999} {
		l := newLimits(Config{LimitConnectionMaxAge: 100 * time.Second}, limitRuntime{now: clock.now, uniform: func() float64 { return u }})
		ctx := l.connContext(context.Background(), nil)
		req := (&http.Request{}).WithContext(ctx)
		clock.advance(89 * time.Second)
		if l.expired(req) {
			t.Errorf("u=%v: expired at 89s", u)
		}
		clock.advance(11 * time.Second) // 100s after the start
		if !l.expired(req) {
			t.Errorf("u=%v: not expired at 100s", u)
		}
		clock.advance(-100 * time.Second)
		clock.advance(100 * time.Second)
	}
	// uvicorn: deadline = now + age * uniform(0.9, 1): between 90s and 100s.
	l := newLimits(Config{LimitConnectionMaxAge: 100 * time.Second}, limitRuntime{now: clock.now, uniform: func() float64 { return 0 }})
	req := (&http.Request{}).WithContext(l.connContext(context.Background(), nil))
	clock.advance(90*time.Second - time.Nanosecond)
	if l.expired(req) {
		t.Error("expired before 90s")
	}
	clock.advance(time.Nanosecond)
	if !l.expired(req) {
		t.Error("not expired at exactly 90s with the minimum jitter")
	}
	// A request without a stamped connection is never expired.
	if l.expired(&http.Request{}) {
		t.Error("unstamped")
	}
}

func TestLimitConnectionMaxAgeHTTP2SendsGoAway(t *testing.T) {
	clock := newFakeClock()
	st := startServer(t, remoteAddrHandler(), Config{HTTP2: true, LimitConnectionMaxAge: 10 * time.Second},
		limitRuntime{now: clock.now, uniform: func() float64 { return 0 }})
	c := h2cClient(t)

	res := await(t, fetch(c, st.url+"/"))
	conn1 := res.body
	if res.code != 200 || res.hdr.Get("Connection") != "" {
		t.Fatalf("%+v", res)
	}
	res = await(t, fetch(c, st.url+"/"))
	if res.body != conn1 {
		t.Fatalf("a young connection is reused: %s vs %s", res.body, conn1)
	}
	clock.advance(time.Minute)
	// The stream that arrives after the deadline is still answered; the GOAWAY
	// that follows makes the client move on.
	res = await(t, fetch(c, st.url+"/"))
	if res.code != 200 || res.body != conn1 {
		t.Fatalf("the request past the age is answered on the old connection: %+v", res)
	}
	res = await(t, fetch(c, st.url+"/"))
	if res.code != 200 || res.body == conn1 {
		t.Fatalf("after the GOAWAY a new connection is used: %+v (old %s)", res, conn1)
	}
}

func BenchmarkGuardWithLimits(b *testing.B) {
	for _, tt := range []struct {
		name string
		cfg  Config
	}{
		{"none", Config{}},
		{"limits", Config{LimitConcurrency: 1 << 20, LimitMaxRequests: 1 << 40, LimitConnectionMaxAge: time.Hour}},
	} {
		b.Run(tt.name, func(b *testing.B) {
			lg, _ := newLogger(logSpec{noAccess: true}, logEnv{stderr: io.Discard, stdout: io.Discard, isatty: func() bool { return false }})
			g := newHTTPGuard(tt.cfg, lg, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, "ok")
			})).(*httpGuard)
			g.lim = newLimits(tt.cfg, limitRuntime{})
			req := &http.Request{Method: "GET", RequestURI: "/", ProtoMajor: 1, ProtoMinor: 1, Header: http.Header{}, RemoteAddr: "1.1.1.1:1"}
			req = req.WithContext(g.lim.connContext(context.Background(), nil))
			b.ReportAllocs()
			for b.Loop() {
				g.ServeHTTP(&discardRW{h: http.Header{}}, req)
			}
		})
	}
}

func BenchmarkAccessLog(b *testing.B) {
	lg, _ := newLogger(logSpec{}, logEnv{stderr: io.Discard, stdout: io.Discard, isatty: func() bool { return false }})
	req := &http.Request{Method: "GET", RequestURI: "/items?q=1", ProtoMajor: 1, ProtoMinor: 1, RemoteAddr: "127.0.0.1:5000"}
	b.ReportAllocs()
	for b.Loop() {
		lg.logAccess(req, 200)
	}
}
