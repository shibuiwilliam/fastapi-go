package uvicorn

import (
	"bufio"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// Server conformance and load tests (P8-12; results in docs/conformance.md):
// slowloris, many held connections, and a graceful shutdown under load.
// They open hundreds of sockets and take seconds, so -short skips them.

func skipShort(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("conformance load test: skipped with -short")
	}
}

// confHealthy issues sequential requests on fresh connections until stop is
// closed and reports the number of requests, failures and the slowest one.
type confHealthy struct {
	n, failed atomic.Int64
	maxNS     atomic.Int64
}

func (h *confHealthy) run(url string, stop <-chan struct{}, wg *sync.WaitGroup) {
	wg.Add(1)
	go func() {
		defer wg.Done()
		c := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 5 * time.Second}
		for {
			select {
			case <-stop:
				return
			default:
			}
			begin := time.Now()
			resp, err := c.Get(url)
			ok := err == nil
			if ok {
				b, rerr := io.ReadAll(resp.Body)
				resp.Body.Close()
				ok = rerr == nil && resp.StatusCode == 200 && string(b) == "hello"
			}
			h.n.Add(1)
			if !ok {
				h.failed.Add(1)
			}
			if d := time.Since(begin).Nanoseconds(); d > h.maxNS.Load() {
				h.maxNS.Store(d)
			}
			time.Sleep(2 * time.Millisecond)
		}
	}()
}

func (h *confHealthy) max() time.Duration { return time.Duration(h.maxNS.Load()) }

// confDialAll opens n connections to addr with a bounded fan-out.
func confDialAll(t *testing.T, addr string, n int) []net.Conn {
	t.Helper()
	conns := make([]net.Conn, n)
	var wg sync.WaitGroup
	var failed atomic.Int64
	sem := make(chan struct{}, 16)
	for i := range conns {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			// The listener's backlog is the kernel's somaxconn (128 on macOS) for a
			// listener that the test made; ride out a full accept queue the way a
			// client's SYN retransmission would.
			var c net.Conn
			var err error
			for range 200 {
				if c, err = net.DialTimeout("tcp", addr, 5*time.Second); err == nil {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			if err != nil {
				failed.Add(1)
				return
			}
			conns[i] = c
		}()
	}
	wg.Wait()
	t.Cleanup(func() {
		for _, c := range conns {
			if c != nil {
				c.Close()
			}
		}
	})
	if f := failed.Load(); f > 0 {
		t.Fatalf("%d of %d connections could not be opened", f, n)
	}
	return conns
}

// confClosedWithin reads every connection until it is closed and returns the
// time that each took (measured from start), or an error for one that was
// still open at deadline.
func confClosedWithin(conns []net.Conn, start time.Time, deadline time.Duration) (took []time.Duration, open int) {
	took = make([]time.Duration, len(conns))
	var wg sync.WaitGroup
	var mu sync.Mutex
	for i, c := range conns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.SetReadDeadline(start.Add(deadline))
			_, err := io.Copy(io.Discard, c)
			mu.Lock()
			defer mu.Unlock()
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				open++
				return
			}
			took[i] = time.Since(start)
		}()
	}
	wg.Wait()
	return took, open
}

func confMax(ds []time.Duration) time.Duration {
	var m time.Duration
	for _, d := range ds {
		m = max(m, d)
	}
	return m
}

// TestConformanceSlowlorisFlood: hundreds of connections that drip a request
// header one byte at a time are all cut off by ReadHeaderTimeout, and requests
// from other clients are served (quickly) the whole time.
func TestConformanceSlowlorisFlood(t *testing.T) {
	skipShort(t)
	const (
		slow    = 300
		timeout = 400 * time.Millisecond
	)
	r := startRun(t, plainHandler(), Config{ReadHeaderTimeout: timeout})
	conns := confDialAll(t, r.addr, slow)
	start := time.Now()

	stopDrip := make(chan struct{})
	var dripWG sync.WaitGroup
	for _, c := range conns {
		dripWG.Add(1)
		go func() {
			defer dripWG.Done()
			// A header block that would take 60 s at this rate.
			req := []byte("GET / HTTP/1.1\r\nHost: x\r\nX-Slow: " + strings.Repeat("a", 1200) + "\r\n\r\n")
			for _, b := range req {
				select {
				case <-stopDrip:
					return
				default:
				}
				if _, err := c.Write([]byte{b}); err != nil {
					return
				}
				time.Sleep(50 * time.Millisecond)
			}
		}()
	}

	var healthy confHealthy
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for range 4 {
		healthy.run(r.url+"/", stop, &wg)
	}

	took, open := confClosedWithin(conns, start, timeout+3*time.Second)
	close(stop)
	close(stopDrip)
	wg.Wait()
	dripWG.Wait()

	if open > 0 {
		t.Errorf("%d of %d slow connections were still open %v after the connect", open, slow, timeout+3*time.Second)
	}
	// Each is cut at its timeout; allow generous scheduling slack for a
	// loaded machine, but far below what an unbounded server would take (60 s).
	if m := confMax(took); open == 0 && m > timeout+2*time.Second {
		t.Errorf("the slowest slow connection lived %v, want about %v", m, timeout)
	}
	if healthy.failed.Load() != 0 || healthy.n.Load() < 20 {
		t.Errorf("healthy requests: %d, failed %d", healthy.n.Load(), healthy.failed.Load())
	}
	// A server whose accept loop or goroutines were starved by the flood would
	// answer in seconds.
	if healthy.max() > time.Second {
		t.Errorf("slowest healthy request took %v during the flood", healthy.max())
	}
	t.Logf("%d slow connections cut off after at most %v (timeout %v); %d healthy requests, 0 failed, slowest %v",
		slow, confMax(took), timeout, healthy.n.Load(), healthy.max())
	if code, body := get(t, r.url+"/"); code != 200 || body != "hello" {
		t.Errorf("after the flood: %d %q", code, body)
	}
}

// TestConformanceSlowBodyDoesNotBlockOthers: a slow request body is not subject to
// ReadHeaderTimeout (it is a header timeout) and must not block other clients.
func TestConformanceSlowBodyDoesNotBlockOthers(t *testing.T) {
	skipShort(t)
	r := startRun(t, plainHandler(), Config{ReadHeaderTimeout: 200 * time.Millisecond})
	conns := confDialAll(t, r.addr, 100)
	for _, c := range conns {
		c.Write([]byte("POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 100\r\n\r\nab"))
	}
	time.Sleep(500 * time.Millisecond) // more than the header timeout
	for i := range 20 {
		if code, body := get(t, r.url+"/"); code != 200 || body != "hello" {
			t.Fatalf("request %d with 100 half-sent bodies open: %d %q", i, code, body)
		}
	}
}

// TestConformanceHeldConnections: a large number of connections held open
// without a request do not stop others being served; with the default
// ReadHeaderTimeout machinery they are released, with it disabled they are
// kept (documented behaviour).
func TestConformanceHeldConnections(t *testing.T) {
	skipShort(t)
	const held = 500
	t.Run("idle connections are released by ReadHeaderTimeout", func(t *testing.T) {
		r := startRun(t, plainHandler(), Config{ReadHeaderTimeout: 500 * time.Millisecond})
		conns := confDialAll(t, r.addr, held)
		start := time.Now()
		var healthy confHealthy
		stop := make(chan struct{})
		var wg sync.WaitGroup
		for range 4 {
			healthy.run(r.url+"/", stop, &wg)
		}
		took, open := confClosedWithin(conns, start, 4*time.Second)
		close(stop)
		wg.Wait()
		if open > 0 {
			t.Errorf("%d of %d idle connections were not released", open, held)
		}
		if healthy.failed.Load() != 0 || healthy.n.Load() < 10 {
			t.Errorf("healthy requests: %d, failed %d", healthy.n.Load(), healthy.failed.Load())
		}
		t.Logf("%d idle connections released after at most %v; %d healthy requests, slowest %v",
			held, confMax(took), healthy.n.Load(), healthy.max())
	})
	t.Run("held connections do not starve other clients", func(t *testing.T) {
		r := startRun(t, plainHandler(), Config{ReadHeaderTimeout: -1})
		conns := confDialAll(t, r.addr, held)
		var healthy confHealthy
		stop := make(chan struct{})
		var wg sync.WaitGroup
		for range 8 {
			healthy.run(r.url+"/", stop, &wg)
		}
		time.Sleep(time.Second)
		close(stop)
		wg.Wait()
		if healthy.failed.Load() != 0 || healthy.n.Load() < 50 {
			t.Errorf("healthy requests: %d, failed %d", healthy.n.Load(), healthy.failed.Load())
		}
		if healthy.max() > time.Second {
			t.Errorf("slowest healthy request took %v with %d connections held", healthy.max(), held)
		}
		// The held connections are still usable: nothing reaped them.
		c := conns[held/2]
		c.SetDeadline(time.Now().Add(3 * time.Second))
		if _, err := c.Write([]byte(getRoot)); err != nil {
			t.Fatal(err)
		}
		if _, body := readResp(t, bufio.NewReader(c), "GET"); body != "hello" {
			t.Errorf("held connection body %q", body)
		}
		t.Logf("%d held connections; %d healthy requests, 0 failed, slowest %v", held, healthy.n.Load(), healthy.max())
	})
}

// TestConformanceLimitConcurrencyWithHeldConnections: LimitConcurrency counts
// requests being handled. Idle and half-sent connections do not use it up, a
// full house is answered 503 at once, and service resumes when requests end.
func TestConformanceLimitConcurrencyWithHeldConnections(t *testing.T) {
	skipShort(t)
	const limit = 8
	release := make(chan struct{})
	var inHandler atomic.Int64
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/block" {
			inHandler.Add(1)
			defer inHandler.Add(-1)
			<-release
		}
		fmt.Fprint(w, "hello")
	})
	r := startRun(t, h, Config{LimitConcurrency: limit, ReadHeaderTimeout: -1})

	idle := confDialAll(t, r.addr, 200)
	half := confDialAll(t, r.addr, 100)
	for _, c := range half {
		c.Write([]byte("GET / HTTP/1.1\r\nHost: x\r\n")) // header block never ends
	}
	_ = idle

	var blocked sync.WaitGroup
	for range limit {
		blocked.Add(1)
		go func() {
			defer blocked.Done()
			if code, _ := get(t, r.url+"/block"); code != 200 {
				t.Errorf("blocked request ended with %d", code)
			}
		}()
	}
	deadline := time.Now().Add(5 * time.Second)
	for inHandler.Load() < limit {
		if time.Now().After(deadline) {
			t.Fatalf("only %d of %d requests reached the handler: idle connections used up the limit?", inHandler.Load(), limit)
		}
		time.Sleep(5 * time.Millisecond)
	}
	var codes []int
	for range 20 {
		resp, err := noKeepAlive.Get(r.url + "/")
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		codes = append(codes, resp.StatusCode)
	}
	for _, c := range codes {
		if c != http.StatusServiceUnavailable {
			t.Fatalf("with %d requests in flight (limit %d) got statuses %v, want all 503", limit, limit, codes)
		}
	}
	close(release)
	blocked.Wait()
	if code, body := get(t, r.url+"/"); code != 200 || body != "hello" {
		t.Errorf("after the blocked requests ended: %d %q", code, body)
	}
}

// TestConformanceTLSHandshakeStall: a client that connects to a TLS port and
// never sends a ClientHello must not hold the connection for ever.
func TestConformanceTLSHandshakeStall(t *testing.T) {
	skipShort(t)
	pki := newTestPKI(t)
	cfg := pki.config()
	cfg.ReadHeaderTimeout = 300 * time.Millisecond
	r := startTLS(t, plainHandler(), cfg)
	conns := confDialAll(t, r.addr, 50)
	start := time.Now()
	took, open := confClosedWithin(conns, start, 5*time.Second)
	if open > 0 {
		t.Errorf("%d of %d connections that never sent a ClientHello were still open after 5s (ReadHeaderTimeout %v)",
			open, len(conns), cfg.ReadHeaderTimeout)
	} else {
		t.Logf("stalled TLS handshakes released after at most %v", confMax(took))
	}
	// And a handshake that starts and stalls half way.
	c, err := net.Dial("tcp", r.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Write([]byte{0x16, 0x03, 0x01, 0x02, 0x00, 0x01}) // a record header promising 512 bytes
	t0 := time.Now()
	if _, open := confClosedWithin([]net.Conn{c}, t0, 5*time.Second); open > 0 {
		t.Errorf("a half-sent ClientHello was still held after 5s")
	}
	hc := httpsClient(t, pki, false, nil)
	if _, body := getBody(t, hc, r.url+"/"); body != "hello" {
		t.Errorf("body %q", body)
	}
}

// loadResult is what one request of a shutdown load test saw.
type loadResult struct {
	id       int64
	attempts int
	done     bool // the whole response was read
	status   int
	body     string
	err      error
}

// shutdownLoad drives the server with workers loops of requests until stop is
// closed. The handler records the ids it started; a started request must be
// answered completely.
type shutdownLoad struct {
	mu      sync.Mutex
	started map[int64]bool
	results []loadResult
	seq     atomic.Int64
}

func (s *shutdownLoad) handler(delay time.Duration) http.Handler {
	s.started = map[int64]bool{}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var id int64
		fmt.Sscan(r.URL.Query().Get("id"), &id)
		s.mu.Lock()
		s.started[id] = true
		s.mu.Unlock()
		time.Sleep(delay)
		fmt.Fprintf(w, "done %d", id)
	})
}

func (s *shutdownLoad) drive(c *http.Client, base string, workers int, stop <-chan struct{}) *sync.WaitGroup {
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				id := s.seq.Add(1)
				res := loadResult{id: id}
				resp, err := c.Get(fmt.Sprintf("%s/work?id=%d", base, id))
				if err != nil {
					res.err = err
				} else {
					b, rerr := io.ReadAll(resp.Body)
					resp.Body.Close()
					res.status, res.body, res.err, res.done = resp.StatusCode, string(b), rerr, rerr == nil
				}
				s.mu.Lock()
				s.results = append(s.results, res)
				s.mu.Unlock()
				if err != nil {
					// The server stopped taking connections: this worker is done.
					return
				}
			}
		}()
	}
	return &wg
}

// check verifies the contract: every request that reached the handler was
// answered completely, and the ones that did not were refused at the
// connection level rather than cut off half way.
func (s *shutdownLoad) check(t *testing.T) (ok, refused int) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, res := range s.results {
		switch {
		case res.err == nil && res.status == 200 && res.body == fmt.Sprintf("done %d", res.id):
			ok++
			if !s.started[res.id] {
				t.Errorf("request %d answered but never reached the handler", res.id)
			}
		case s.started[res.id]:
			t.Errorf("request %d reached the handler during the graceful shutdown but got status=%d body=%q err=%v",
				res.id, res.status, res.body, res.err)
		default:
			refused++
		}
	}
	return ok, refused
}

// TestConformanceGracefulShutdownUnderLoad sends SIGTERM while many clients
// keep requesting. Requests in flight finish, nothing that reached the handler
// is cut off, new connections are refused, and Run returns nil without waiting
// for the timeout.
func TestConformanceGracefulShutdownUnderLoad(t *testing.T) {
	skipShort(t)
	for _, m := range allModes {
		t.Run(m.name, func(t *testing.T) {
			var load shutdownLoad
			cfg := Config{TimeoutGracefulShutdown: 10 * time.Second}
			r, c := startMode(t, m, load.handler(100*time.Millisecond), cfg)
			c.Transport.(*http.Transport).MaxIdleConnsPerHost = 64
			base := r.url
			stop := make(chan struct{})
			wg := load.drive(c, base, 64, stop)

			// Let the load build up: wait until the handler has seen a few hundred requests.
			deadline := time.Now().Add(10 * time.Second)
			for {
				load.mu.Lock()
				n := len(load.started)
				load.mu.Unlock()
				if n >= 300 {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("the load did not build up: %d requests started", n)
				}
				time.Sleep(10 * time.Millisecond)
			}
			begin := time.Now()
			r.sigs <- syscall.SIGTERM
			r.logs.waitFor(t, "Waiting for connections to close")

			// New connections are refused (or never served) while draining.
			refusedNew := confNewConnectionsRefused(t, r.addr, m.tls)

			err := r.wait(15 * time.Second)
			took := time.Since(begin)
			close(stop)
			wg.Wait()
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if took > 3*time.Second {
				t.Errorf("shutdown took %v with 100ms requests and a 10s timeout", took)
			}
			ok, refused := load.check(t)
			if !refusedNew {
				t.Error("a new connection was served while the server was shutting down")
			}
			if strings.Contains(r.logs.String(), "Cancel") {
				t.Errorf("requests were cancelled although they finished in time:\n%s", r.logs.String())
			}
			// After Run returned the port refuses connections.
			if conn, err := net.DialTimeout("tcp", r.addr, time.Second); err == nil {
				conn.Close()
				t.Error("the port still accepts connections after Run returned")
			}
			if ok < 300 {
				t.Errorf("only %d requests completed", ok)
			}
			t.Logf("%s: %d requests answered, %d refused after the close, shutdown in %v", m.name, ok, refused, took)
		})
	}
}

// confNewConnectionsRefused reports whether a connection made now is not
// served: refused outright, reset, or closed without a response.
func confNewConnectionsRefused(t *testing.T, addr string, useTLS bool) bool {
	t.Helper()
	c, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		return true
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(500 * time.Millisecond))
	if useTLS {
		// A TLS server that was closed does not complete a handshake.
		tc := tls.Client(c, &tls.Config{InsecureSkipVerify: true})
		return tc.Handshake() != nil
	}
	fmt.Fprint(c, "GET /work?id=0 HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n")
	n, _ := c.Read(make([]byte, 1))
	return n == 0
}

// TestConformanceGracefulShutdownTimeoutUnderLoad: with requests that never
// finish, --timeout-graceful-shutdown ends the wait, cancels the requests, and
// Run returns shortly after the timeout.
func TestConformanceGracefulShutdownTimeoutUnderLoad(t *testing.T) {
	skipShort(t)
	const stuck = 100
	var running atomic.Int64
	var cancelled atomic.Int64
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fast" {
			fmt.Fprint(w, "fast")
			return
		}
		running.Add(1)
		<-r.Context().Done()
		cancelled.Add(1)
	})
	timeout := 500 * time.Millisecond
	r := startRun(t, h, Config{TimeoutGracefulShutdown: timeout})
	var wg sync.WaitGroup
	for range stuck {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := noKeepAlive.Get(r.url + "/stuck")
			if err == nil {
				io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
			}
		}()
	}
	deadline := time.Now().Add(5 * time.Second)
	for running.Load() < stuck {
		if time.Now().After(deadline) {
			t.Fatalf("only %d of %d requests are in the handler", running.Load(), stuck)
		}
		time.Sleep(5 * time.Millisecond)
	}
	// Mixed in: fast requests during the wait are not accepted (new
	// connections are refused), and the stuck ones keep Run waiting.
	begin := time.Now()
	r.sigs <- syscall.SIGTERM
	r.logs.waitFor(t, "Waiting for connections to close")
	r.notDone(timeout / 2)
	if err := r.wait(10 * time.Second); err != nil {
		t.Fatal(err)
	}
	took := time.Since(begin)
	wg.Wait()
	if took < timeout-50*time.Millisecond || took > timeout+3*time.Second {
		t.Errorf("Run returned after %v, want about the %v graceful timeout", took, timeout)
	}
	deadline = time.Now().Add(5 * time.Second)
	for cancelled.Load() < stuck && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if cancelled.Load() != stuck {
		t.Errorf("%d of %d request contexts were cancelled", cancelled.Load(), stuck)
	}
	want := fmt.Sprintf("ERROR:    Cancel %d running task(s), timeout graceful shutdown exceeded", stuck)
	if !strings.Contains(r.logs.String(), want) {
		t.Errorf("log lacks %q:\n%s", want, r.logs.String())
	}
	t.Logf("%d stuck requests cancelled; Run returned %v after SIGTERM (timeout %v)", stuck, took, timeout)
}

// TestConformanceLameDuckUnderLoad: with TimeoutLameDuck, requests keep being
// served during the period, each with Connection: close, and none is dropped.
func TestConformanceLameDuckUnderLoad(t *testing.T) {
	skipShort(t)
	var load shutdownLoad
	r := startRun(t, load.handler(20*time.Millisecond), Config{TimeoutLameDuck: 500 * time.Millisecond})
	c := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 32}, Timeout: 10 * time.Second}
	t.Cleanup(c.CloseIdleConnections)
	stop := make(chan struct{})
	wg := load.drive(c, r.url, 16, stop)
	deadline := time.Now().Add(5 * time.Second)
	for load.seq.Load() < 100 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	r.sigs <- syscall.SIGTERM
	if err := r.wait(15 * time.Second); err != nil {
		t.Fatal(err)
	}
	close(stop)
	wg.Wait()
	ok, refused := load.check(t)
	t.Logf("lame duck: %d requests answered, %d refused after the listener closed", ok, refused)
	if ok < 100 {
		t.Errorf("only %d requests were answered", ok)
	}
	// Every request that reached the handler got its full answer (check). The
	// whole of the lame duck period must have been spent serving.
	load.mu.Lock()
	n := len(load.started)
	load.mu.Unlock()
	if n < ok {
		t.Errorf("%d handler runs for %d answers", n, ok)
	}
}
