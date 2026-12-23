package uvicorn

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// Tests of the server lifecycle that P8-04 adds to server_test.go: the
// Started / Addr / ForceExit API, the lame duck, the shutdown notification of
// hijacked connections and the order of the shutdown steps (uvicorn:
// Server.serve, startup, shutdown).
//
// These tests do not call t.Parallel: they are about the order of events and
// about time (a lame duck of a fraction of a second, a graceful timeout, a
// request that must still be running when a signal arrives), and they start
// whole servers and processes. Run concurrently on a loaded machine the
// margins that they assert (a server that must not have stopped after 100ms)
// would turn into flakes, so they run one after the other.

func TestServerStartedAndAddr(t *testing.T) {
	logs := &syncBuf{}
	s := NewServer(plainHandler(), Config{EphemeralPort: true, LogWriter: logs})
	if s.Addr() != nil {
		t.Errorf("Addr before start = %v", s.Addr())
	}
	select {
	case <-s.Started():
		t.Fatal("Started is closed before Serve")
	default:
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx) }()
	select {
	case <-s.Started():
	case <-time.After(5 * time.Second):
		t.Fatal("Started was not closed")
	}
	addr := s.Addr()
	if addr == nil {
		t.Fatal("Addr is nil after Started")
	}
	if _, port, _ := net.SplitHostPort(addr.String()); port == "" || port == "0" {
		t.Fatalf("Addr = %v: want the port that was chosen", addr)
	}
	// The log line and the listener agree.
	if !strings.Contains(logs.String(), "http://"+addr.String()) {
		t.Errorf("log does not name %v:\n%s", addr, logs.String())
	}
	if code, body := get(t, "http://"+addr.String()+"/"); code != 200 || body != "hello" {
		t.Errorf("got %d %q", code, body)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if s.Addr() == nil {
		t.Error("Addr is cleared after Serve returned; it must stay readable")
	}
}

func TestServerStartedIsNotClosedOnStartupFailure(t *testing.T) {
	s := NewServer(&lifecycleHandler{startupErr: errors.New("boom")}, Config{Listener: mustListen(t), LogWriter: &syncBuf{}})
	err := s.Serve(context.Background())
	if c := exitCode(t, err); c != 3 {
		t.Fatalf("code = %d", c)
	}
	select {
	case <-s.Started():
		t.Error("Started must stay open when the server never listened (uvicorn: started=False)")
	default:
	}
}

func TestServerServeTwiceFails(t *testing.T) {
	s := NewServer(plainHandler(), Config{Listener: mustListen(t), LogWriter: &syncBuf{}})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.Serve(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Serve(context.Background()); err == nil || !strings.Contains(err.Error(), "once") {
		t.Errorf("second Serve = %v", err)
	}
}

func TestServerForceExit(t *testing.T) {
	started := make(chan struct{})
	h := &lifecycleHandler{handler: func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}}
	logs := &syncBuf{}
	s := NewServer(h, Config{Listener: mustListen(t), LogWriter: logs})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx) }()
	<-s.Started()
	go func() {
		if resp, err := noKeepAlive.Get("http://" + s.Addr().String() + "/hang"); err == nil {
			resp.Body.Close()
		}
	}()
	<-started
	cancel()
	logs.waitFor(t, "Waiting for connections to close.")
	select {
	case err := <-done:
		t.Fatalf("Serve returned before ForceExit: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	s.ForceExit()
	s.ForceExit() // idempotent
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ForceExit did not end the shutdown")
	}
	if slices.Contains(h.Events(), "shutdown") {
		t.Errorf("lifespan shutdown ran after ForceExit: %v", h.Events())
	}
}

// slowStartup is a Lifespan whose Startup waits for gate.
type slowStartup struct {
	*lifecycleHandler
	entered chan struct{}
	gate    chan struct{}
}

func (s slowStartup) Startup(ctx context.Context) error {
	s.record("startup")
	close(s.entered)
	<-s.gate
	return nil
}

func TestSignalDuringStartupFinishesStartupThenShutsDown(t *testing.T) {
	// uvicorn lets the startup finish; the lifespan shutdown then runs, because
	// the application did start.
	lh := &lifecycleHandler{}
	h := slowStartup{lifecycleHandler: lh, entered: make(chan struct{}), gate: make(chan struct{})}
	sigs := make(chan os.Signal, 2)
	logs := &syncBuf{}
	done := make(chan error, 1)
	go func() {
		done <- Run(h, Config{Listener: mustListen(t), LogWriter: logs, Signals: sigs})
	}()
	<-h.entered
	sigs <- syscall.SIGTERM
	select {
	case err := <-done:
		t.Fatalf("Run returned during startup: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(h.gate)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("Run did not return; log:\n%s", logs.String())
	}
	if got, want := lh.Events(), []string{"startup", "shutdown"}; !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
	if strings.Count(logs.String(), "Application startup complete.") != 1 {
		t.Errorf("log:\n%s", logs.String())
	}
}

func TestLifespanOnBeforeBind(t *testing.T) {
	// The lifespan startup runs before the listener is created: with a host and
	// port, nothing listens while Startup is still running.
	tmp := mustListen(t)
	addr := tmp.Addr().String()
	tmp.Close()
	_, ps, _ := net.SplitHostPort(addr)
	var port int
	fmt.Sscan(ps, &port)

	lh := &lifecycleHandler{}
	h := slowStartup{lifecycleHandler: lh, entered: make(chan struct{}), gate: make(chan struct{})}
	sigs := make(chan os.Signal, 2)
	logs := &syncBuf{}
	done := make(chan error, 1)
	go func() { done <- Run(h, Config{Host: "127.0.0.1", Port: port, LogWriter: logs, Signals: sigs}) }()
	<-h.entered
	if c, err := net.DialTimeout("tcp", addr, 200*time.Millisecond); err == nil {
		c.Close()
		t.Fatal("the port is open while the lifespan startup is running")
	}
	if strings.Contains(logs.String(), "Uvicorn running") {
		t.Errorf("log:\n%s", logs.String())
	}
	close(h.gate)
	logs.waitFor(t, "Uvicorn running on")
	sigs <- os.Interrupt
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestLifespanAutoLogsOnlyWhenUnsupported(t *testing.T) {
	r := startRun(t, &lifecycleHandler{}, Config{Lifespan: "auto"})
	r.sigs <- os.Interrupt
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(r.logs.String(), "appears unsupported") {
		t.Errorf("a handler with a lifespan is supported:\n%s", r.logs.String())
	}

	r = startRun(t, plainHandler(), Config{Lifespan: "off"})
	r.sigs <- os.Interrupt
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(r.logs.String(), "startup") || strings.Contains(r.logs.String(), "unsupported") {
		t.Errorf("off logs nothing about the lifespan:\n%s", r.logs.String())
	}
}

func TestShuttingDownWithoutServer(t *testing.T) {
	if ch := ShuttingDown(context.Background()); ch != nil {
		t.Errorf("ShuttingDown outside a server = %v, want nil (blocks for ever)", ch)
	}
}

func TestShuttingDownFiresWhenShutdownBegins(t *testing.T) {
	chans := make(chan (<-chan struct{}), 1)
	started := make(chan struct{})
	release := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chans <- ShuttingDown(r.Context())
		close(started)
		<-release
		fmt.Fprint(w, "done")
	})
	r := startRun(t, h, Config{})
	resc := make(chan string, 1)
	go func() { _, b := get(t, r.url+"/"); resc <- b }()
	<-started
	ch := <-chans
	if ch == nil {
		t.Fatal("ShuttingDown(request context) = nil")
	}
	select {
	case <-ch:
		t.Fatal("ShuttingDown fired before the shutdown")
	default:
	}
	r.sigs <- syscall.SIGTERM
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal("ShuttingDown did not fire")
	}
	// A request that is still running is not cancelled by the notification.
	select {
	case <-r.done:
		t.Fatal("Run returned with a request in flight")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	if b := <-resc; b != "done" {
		t.Errorf("body = %q", b)
	}
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
}

// hijacker returns a handler that hijacks the connection, tells the client it
// is ready and then runs body with the connection. The handler's return ends
// the "task".
func hijacker(ready chan<- struct{}, body func(ctx context.Context, c net.Conn)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		defer c.Close()
		fmt.Fprint(c, "ready\n")
		ready <- struct{}{}
		body(r.Context(), c)
	})
}

// dialHijack opens a connection to the hijacking handler and reads its
// greeting.
func dialHijack(t *testing.T, addr string) (net.Conn, *bufio.Reader) {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	fmt.Fprint(c, "GET /ws HTTP/1.1\r\nHost: x\r\n\r\n")
	br := bufio.NewReader(c)
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if line, err := br.ReadString('\n'); err != nil || line != "ready\n" {
		t.Fatalf("greeting = %q, %v", line, err)
	}
	return c, br
}

func TestShutdownNotifiesHijackedHandlers(t *testing.T) {
	ready := make(chan struct{}, 1)
	lh := &lifecycleHandler{}
	h := &hijackLifecycle{lifecycleHandler: lh, next: hijacker(ready, func(ctx context.Context, c net.Conn) {
		select {
		case <-ShuttingDown(ctx):
			fmt.Fprint(c, "bye\n") // the WebSocket layer sends close frame 1012 here
		case <-time.After(5 * time.Second):
		}
	})}
	r := startRun(t, h, Config{}) // no graceful timeout: only the notification can end it
	c, br := dialHijack(t, r.addr)
	<-ready
	r.notDone(50 * time.Millisecond)
	r.sigs <- syscall.SIGTERM
	if line, err := br.ReadString('\n'); err != nil || line != "bye\n" {
		t.Fatalf("hijacked connection was not told about the shutdown: %q, %v", line, err)
	}
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatalf("Run: %v\n%s", err, r.logs.String())
	}
	c.Close()
	// The lifespan shutdown comes after the hijacked handler finished.
	if ev := lh.Events(); ev[len(ev)-1] != "shutdown" {
		t.Errorf("events = %v", ev)
	}
}

// hijackLifecycle serves requests with next and has the lifespan hooks of lh.
type hijackLifecycle struct {
	*lifecycleHandler
	next http.Handler
}

func (h *hijackLifecycle) ServeHTTP(w http.ResponseWriter, r *http.Request) { h.next.ServeHTTP(w, r) }

func TestHijackedHandlerThatIgnoresShutdownWaitsForSecondSIGINT(t *testing.T) {
	// TimeoutGracefulShutdown 0 waits for ever: a hijacked handler that does not
	// watch ShuttingDown holds the shutdown until the second SIGINT (documented
	// on Config.TimeoutGracefulShutdown).
	ready := make(chan struct{}, 1)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	lh := &lifecycleHandler{}
	h := &hijackLifecycle{lifecycleHandler: lh, next: hijacker(ready, func(ctx context.Context, c net.Conn) {
		<-release
	})}
	r := startRun(t, h, Config{})
	dialHijack(t, r.addr)
	<-ready
	r.sigs <- syscall.SIGTERM
	r.logs.waitFor(t, "Waiting for background tasks to complete. (CTRL+C to force quit)")
	r.notDone(150 * time.Millisecond)
	r.sigs <- os.Interrupt
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(lh.Events(), "shutdown") {
		t.Errorf("a forced exit skips the lifespan shutdown: %v", lh.Events())
	}
}

func TestHijackedHandlerIsCancelledAfterTheGracefulTimeout(t *testing.T) {
	ready := make(chan struct{}, 1)
	cancelled := make(chan struct{})
	lh := &lifecycleHandler{}
	h := &hijackLifecycle{lifecycleHandler: lh, next: hijacker(ready, func(ctx context.Context, c net.Conn) {
		<-ctx.Done() // does not watch ShuttingDown
		close(cancelled)
	})}
	r := startRun(t, h, Config{TimeoutGracefulShutdown: 150 * time.Millisecond})
	dialHijack(t, r.addr)
	<-ready
	r.sigs <- syscall.SIGTERM
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("the hijacked handler's context was not cancelled")
	}
	if !strings.Contains(r.logs.String(), "ERROR:    Cancel 1 running task(s), timeout graceful shutdown exceeded") {
		t.Errorf("log:\n%s", r.logs.String())
	}
	if ev := lh.Events(); ev[len(ev)-1] != "shutdown" {
		t.Errorf("the lifespan shutdown still runs after a timeout: %v", ev)
	}
}

func TestShutdownClosesIdleKeepAliveConnections(t *testing.T) {
	r := startRun(t, plainHandler(), Config{TimeoutKeepAlive: time.Minute})
	c, err := net.Dial("tcp", r.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	br := bufio.NewReader(c)
	fmt.Fprint(c, "GET / HTTP/1.1\r\nHost: x\r\n\r\n")
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.Close {
		t.Fatal("the connection should be kept alive")
	}
	r.sigs <- os.Interrupt
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := br.ReadByte(); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("idle connection was not closed by the shutdown: %v", err)
	}
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
}

func TestShutdownRefusesNewConnectionsWhileDraining(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
	})
	r := startRun(t, h, Config{})
	go func() {
		if resp, err := noKeepAlive.Get(r.url + "/"); err == nil {
			resp.Body.Close()
		}
	}()
	<-started
	r.sigs <- os.Interrupt
	deadline := time.Now().Add(5 * time.Second)
	for {
		c, err := net.DialTimeout("tcp", r.addr, time.Second)
		if err != nil {
			break // the listener is closed
		}
		c.Close()
		if time.Now().After(deadline) {
			t.Fatal("the listener is still open while draining")
		}
		time.Sleep(5 * time.Millisecond)
	}
	r.notDone(50 * time.Millisecond)
	close(release)
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
}

func TestShutdownLogOrder(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	h := &lifecycleHandler{handler: func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		fmt.Fprint(w, "done")
	}}
	r := startRun(t, h, Config{})
	go func() {
		if resp, err := noKeepAlive.Get(r.url + "/"); err == nil {
			resp.Body.Close()
		}
	}()
	<-started
	r.sigs <- os.Interrupt
	r.logs.waitFor(t, "Waiting for connections to close.")
	close(release)
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	golden(t, "run_shutdown_inflight.golden.log", normalizeLog(r.logs.String(), r.addr))
}

// Lame duck (uvicorn --timeout-lame-duck): the server keeps accepting for the
// period, every response carries Connection: close, then the usual shutdown.

func readResponse(t *testing.T, c net.Conn, br *bufio.Reader, path string) *http.Response {
	t.Helper()
	fmt.Fprintf(c, "GET %s HTTP/1.1\r\nHost: x\r\n\r\n", path)
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	resp.Body.Close()
	return resp
}

func TestLameDuck(t *testing.T) {
	const period = 600 * time.Millisecond
	var mu sync.Mutex
	var last <-chan struct{}
	lastShutdownCh := func() <-chan struct{} {
		mu.Lock()
		defer mu.Unlock()
		return last
	}
	lh := &lifecycleHandler{handler: func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		last = ShuttingDown(r.Context())
		mu.Unlock()
		fmt.Fprint(w, "ok")
	}}
	r := startRun(t, lh, Config{TimeoutLameDuck: period, TimeoutKeepAlive: time.Minute})

	// An open keep-alive connection before the shutdown.
	c, err := net.Dial("tcp", r.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	br := bufio.NewReader(c)
	if resp := readResponse(t, c, br, "/"); resp.Close || resp.StatusCode != 200 {
		t.Fatalf("before the shutdown: close=%v status=%d", resp.Close, resp.StatusCode)
	}

	begin := time.Now()
	r.sigs <- syscall.SIGTERM
	r.logs.waitFor(t, "Lame duck for 0.6 seconds")

	// Still serving: on the open connection and on a new one; both are told to close.
	if resp := readResponse(t, c, br, "/"); resp.StatusCode != 200 || !resp.Close {
		t.Errorf("open connection during the lame duck: status=%d close=%v", resp.StatusCode, resp.Close)
	}
	c2, err := net.Dial("tcp", r.addr)
	if err != nil {
		t.Fatalf("the listener must still accept during the lame duck: %v", err)
	}
	defer c2.Close()
	if resp := readResponse(t, c2, bufio.NewReader(c2), "/"); resp.StatusCode != 200 || !resp.Close {
		t.Errorf("new connection during the lame duck: status=%d close=%v", resp.StatusCode, resp.Close)
	}
	// The connection is closed after that response.
	c2.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := bufio.NewReader(c2).ReadByte(); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("connection stayed open after Connection: close: %v", err)
	}
	if slices.Contains(lh.Events(), "shutdown") {
		t.Errorf("the lifespan shutdown ran during the lame duck: %v", lh.Events())
	}
	select {
	case <-lastShutdownCh():
		t.Error("the shutdown notification fired during the lame duck")
	default:
	}

	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(begin); d < period-50*time.Millisecond {
		t.Errorf("Run returned after %v, before the lame duck period of %v", d, period)
	}
	if c3, err := net.DialTimeout("tcp", r.addr, time.Second); err == nil {
		c3.Close()
		t.Error("the listener is open after the lame duck")
	}
	if ev := lh.Events(); ev[len(ev)-1] != "shutdown" {
		t.Errorf("events = %v", ev)
	}
}

func TestLameDuckEndsOnForceExit(t *testing.T) {
	lh := &lifecycleHandler{}
	r := startRun(t, lh, Config{TimeoutLameDuck: time.Minute})
	r.sigs <- syscall.SIGTERM
	r.logs.waitFor(t, "Lame duck for 60 seconds")
	r.notDone(100 * time.Millisecond)
	r.sigs <- os.Interrupt // uvicorn: the lame duck ends on force_exit
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(lh.Events(), "shutdown") {
		t.Errorf("a forced exit skips the lifespan shutdown: %v", lh.Events())
	}
}

func TestLameDuckOffByDefault(t *testing.T) {
	r := startRun(t, plainHandler(), Config{})
	r.sigs <- os.Interrupt
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(r.logs.String(), "Lame duck") {
		t.Errorf("log:\n%s", r.logs.String())
	}
}

func TestLameDuckHTTP2StopsReusingTheConnection(t *testing.T) {
	// HTTP/2 has no Connection header; net/http turns Connection: close into a
	// GOAWAY, so the client opens a new connection for the next request.
	var mu sync.Mutex
	var peers []string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		peers = append(peers, r.RemoteAddr)
		mu.Unlock()
		fmt.Fprint(w, "ok")
	})
	r, c := startMode(t, allModes[1], h, Config{TimeoutLameDuck: 800 * time.Millisecond})
	if _, body := getBody(t, c, r.url+"/"); body != "ok" {
		t.Fatalf("body %q", body)
	}
	r.sigs <- os.Interrupt
	r.logs.waitFor(t, "Lame duck for")
	for range 2 {
		if resp, _ := getBody(t, c, r.url+"/"); resp.StatusCode != 200 {
			t.Fatalf("status %d during the lame duck", resp.StatusCode)
		}
	}
	mu.Lock()
	got := slices.Clone(peers)
	mu.Unlock()
	if len(got) != 3 {
		t.Fatalf("peers = %v", got)
	}
	if got[0] != got[1] {
		t.Errorf("first two requests should share the connection: %v", got)
	}
	if got[1] == got[2] {
		t.Errorf("the connection was reused after the GOAWAY: %v", got)
	}
	if err := r.wait(10 * time.Second); err != nil {
		t.Fatal(err)
	}
}
