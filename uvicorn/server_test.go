package uvicorn

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func plainHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "hello")
	})
}

func TestRunServesAndShutsDownOnSIGTERM(t *testing.T) {
	r := startRun(t, plainHandler(), Config{})
	code, body := get(t, r.url+"/")
	if code != 200 || body != "hello" {
		t.Fatalf("got %d %q", code, body)
	}
	r.sigs <- syscall.SIGTERM
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatalf("Run: %v", err)
	}
	golden(t, "run_plain.golden.log", normalizeLog(r.logs.String(), r.addr))

	// The listener is closed after shutdown.
	if c, err := net.DialTimeout("tcp", r.addr, time.Second); err == nil {
		c.Close()
		t.Error("listener still accepting after shutdown")
	}
}

func TestRunLifespanOrderAndLogs(t *testing.T) {
	h := &lifecycleHandler{}
	r := startRun(t, h, Config{})
	if code, _ := get(t, r.url+"/"); code != 200 {
		t.Fatalf("status %d", code)
	}
	r.sigs <- os.Interrupt
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got, want := h.Events(), []string{"startup", "request", "shutdown"}; !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
	golden(t, "run_lifespan.golden.log", normalizeLog(r.logs.String(), r.addr))
}

func TestRunLifespanModes(t *testing.T) {
	t.Run("off does not call hooks", func(t *testing.T) {
		h := &lifecycleHandler{}
		r := startRun(t, h, Config{Lifespan: "off"})
		r.sigs <- os.Interrupt
		if err := r.wait(5 * time.Second); err != nil {
			t.Fatal(err)
		}
		if ev := h.Events(); len(ev) != 0 {
			t.Errorf("events = %v", ev)
		}
		if strings.Contains(r.logs.String(), "application startup") {
			t.Errorf("unexpected startup log:\n%s", r.logs.String())
		}
	})
	t.Run("on calls hooks", func(t *testing.T) {
		h := &lifecycleHandler{}
		r := startRun(t, h, Config{Lifespan: "on"})
		r.sigs <- os.Interrupt
		if err := r.wait(5 * time.Second); err != nil {
			t.Fatal(err)
		}
		if got, want := h.Events(), []string{"startup", "shutdown"}; !slices.Equal(got, want) {
			t.Errorf("events = %v, want %v", got, want)
		}
	})
	t.Run("on without support fails with exit code 3", func(t *testing.T) {
		logs := &syncBuf{}
		ln := mustListen(t)
		err := Run(plainHandler(), Config{Lifespan: "on", Listener: ln, LogWriter: logs, Signals: make(chan os.Signal)})
		if c := exitCode(t, err); c != 3 {
			t.Errorf("code = %d", c)
		}
		if !strings.Contains(logs.String(), "Application startup failed. Exiting.") {
			t.Errorf("log:\n%s", logs.String())
		}
		assertClosed(t, ln)
	})
	t.Run("invalid mode", func(t *testing.T) {
		ln := mustListen(t)
		err := Run(plainHandler(), Config{Lifespan: "maybe", Listener: ln, LogWriter: io.Discard, Signals: make(chan os.Signal)})
		if err == nil || !strings.Contains(err.Error(), "lifespan") {
			t.Errorf("err = %v", err)
		}
		assertClosed(t, ln)
	})
}

func mustListen(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	return ln
}

// assertClosed checks that the server closed the listener it was given.
func assertClosed(t *testing.T, ln net.Listener) {
	t.Helper()
	if c, err := net.DialTimeout("tcp", ln.Addr().String(), time.Second); err == nil {
		c.Close()
		t.Error("listener was left open")
	}
}

func TestRunStartupFailure(t *testing.T) {
	h := &lifecycleHandler{startupErr: errors.New("db is down")}
	logs := &syncBuf{}
	ln := mustListen(t)
	err := Run(h, Config{Listener: ln, LogWriter: logs, Signals: make(chan os.Signal)})
	if c := exitCode(t, err); c != 3 {
		t.Fatalf("code = %d", c)
	}
	if !errors.Is(err, h.startupErr) {
		t.Errorf("error does not wrap the startup error: %v", err)
	}
	if got, want := h.Events(), []string{"startup"}; !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v (no shutdown after a failed startup)", got, want)
	}
	golden(t, "run_startup_failed.golden.log", normalizeLog(logs.String(), ""))
	assertClosed(t, ln)
}

func TestRunStartupPanicIsAFailure(t *testing.T) {
	h := &panicStartup{}
	err := Run(h, Config{Listener: mustListen(t), LogWriter: io.Discard, Signals: make(chan os.Signal)})
	if c := exitCode(t, err); c != 3 {
		t.Fatalf("code = %d (%v)", c, err)
	}
}

type panicStartup struct{ http.Handler }

func (panicStartup) Startup(context.Context) error  { panic("boom") }
func (panicStartup) Shutdown(context.Context) error { return nil }

func TestRunBindFailure(t *testing.T) {
	busy := mustListen(t)
	_, port, _ := net.SplitHostPort(busy.Addr().String())
	var p int
	fmt.Sscan(port, &p)

	h := &lifecycleHandler{}
	logs := &syncBuf{}
	err := Run(h, Config{Host: "127.0.0.1", Port: p, LogWriter: logs, Signals: make(chan os.Signal)})
	if c := exitCode(t, err); c != 3 {
		t.Fatalf("code = %d (%v)", c, err)
	}
	if !strings.Contains(logs.String(), "address already in use") {
		t.Errorf("log lacks the bind error:\n%s", logs.String())
	}
	// uvicorn runs the lifespan shutdown when the bind fails.
	if got, want := h.Events(), []string{"startup", "shutdown"}; !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
	if strings.Contains(logs.String(), "Finished server process") {
		t.Errorf("a server that never started must not log Finished:\n%s", logs.String())
	}
}

func TestRunBindsHostAndPort(t *testing.T) {
	// Find a free port, release it and let Run bind it.
	tmp := mustListen(t)
	addr := tmp.Addr().String()
	tmp.Close()

	logs := &syncBuf{}
	sigs := make(chan os.Signal, 2)
	done := make(chan error, 1)
	_, ps, _ := net.SplitHostPort(addr)
	var port int
	fmt.Sscan(ps, &port)
	go func() {
		done <- Run(plainHandler(), Config{Host: "127.0.0.1", Port: port, LogWriter: logs, Signals: sigs})
	}()
	logs.waitFor(t, "Uvicorn running on http://"+addr+" (Press CTRL+C to quit)")
	if code, _ := get(t, "http://"+addr+"/"); code != 200 {
		t.Errorf("status %d", code)
	}
	sigs <- os.Interrupt
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestRunInFlightRequestCompletesDuringShutdown(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	h := &lifecycleHandler{handler: func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		fmt.Fprint(w, "slow done")
	}}
	r := startRun(t, h, Config{})

	type result struct {
		code int
		body string
	}
	resc := make(chan result, 1)
	go func() {
		code, body := get(t, r.url+"/slow")
		resc <- result{code, body}
	}()
	<-started
	r.sigs <- syscall.SIGTERM
	r.logs.waitFor(t, "Shutting down")
	r.logs.waitFor(t, "Waiting for connections to close. (CTRL+C to force quit)")
	r.notDone(150 * time.Millisecond)

	// No new connections are accepted while draining.
	if c, err := net.DialTimeout("tcp", r.addr, 300*time.Millisecond); err == nil {
		// A connection may be accepted by the kernel backlog; it must not be served.
		c.SetDeadline(time.Now().Add(200 * time.Millisecond))
		fmt.Fprint(c, "GET / HTTP/1.0\r\n\r\n")
		if n, _ := c.Read(make([]byte, 1)); n > 0 {
			t.Error("a new connection was served during shutdown")
		}
		c.Close()
	}

	// Lifespan shutdown must wait for the in-flight request.
	if ev := h.Events(); slices.Contains(ev, "shutdown") {
		t.Errorf("lifespan shutdown ran before the request finished: %v", ev)
	}
	close(release)
	if res := <-resc; res.code != 200 || res.body != "slow done" {
		t.Errorf("in-flight response = %+v", res)
	}
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	if got, want := h.Events(), []string{"startup", "request", "shutdown"}; !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
}

func TestRunGracefulTimeoutCancelsRequests(t *testing.T) {
	started := make(chan struct{})
	cancelled := make(chan struct{})
	h := &lifecycleHandler{handler: func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
		close(cancelled)
	}}
	r := startRun(t, h, Config{TimeoutGracefulShutdown: 150 * time.Millisecond})

	errc := make(chan error, 1)
	go func() {
		resp, err := noKeepAlive.Get(r.url + "/hang")
		if err == nil {
			resp.Body.Close()
		}
		errc <- err
	}()
	<-started
	begin := time.Now()
	r.sigs <- syscall.SIGTERM
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(begin); d < 100*time.Millisecond {
		t.Errorf("returned after %v, before the graceful timeout", d)
	}
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("the request context was not cancelled after the timeout")
	}
	<-errc // client sees a broken or empty response
	if !strings.Contains(r.logs.String(), "ERROR:    Cancel 1 running task(s), timeout graceful shutdown exceeded") {
		t.Errorf("log:\n%s", r.logs.String())
	}
	// The lifespan shutdown still runs after a timeout (uvicorn: only force_exit skips it).
	if ev := h.Events(); ev[len(ev)-1] != "shutdown" {
		t.Errorf("events = %v", ev)
	}
}

func TestRunSecondSIGINTForcesExit(t *testing.T) {
	started := make(chan struct{})
	h := &lifecycleHandler{handler: func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}}
	r := startRun(t, h, Config{}) // no graceful timeout: waits forever
	go func() {
		if resp, err := noKeepAlive.Get(r.url + "/hang"); err == nil {
			resp.Body.Close()
		}
	}()
	<-started
	r.sigs <- os.Interrupt
	r.logs.waitFor(t, "Waiting for connections to close.")
	r.notDone(150 * time.Millisecond)
	r.sigs <- os.Interrupt
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	// A forced exit skips the lifespan shutdown.
	if ev := h.Events(); slices.Contains(ev, "shutdown") {
		t.Errorf("events = %v: lifespan shutdown must be skipped on force exit", ev)
	}
	if !strings.Contains(r.logs.String(), "Finished server process") {
		t.Errorf("log:\n%s", r.logs.String())
	}
}

func TestRunSecondSIGTERMDoesNotForce(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	h := &lifecycleHandler{handler: func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
	}}
	r := startRun(t, h, Config{})
	go func() {
		if resp, err := noKeepAlive.Get(r.url + "/hang"); err == nil {
			resp.Body.Close()
		}
	}()
	<-started
	r.sigs <- syscall.SIGTERM
	r.sigs <- syscall.SIGTERM // uvicorn: only a second SIGINT forces
	r.notDone(250 * time.Millisecond)
	close(release)
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	if got := h.Events(); got[len(got)-1] != "shutdown" {
		t.Errorf("events = %v", got)
	}
}

func TestServerServeStopsOnContextCancel(t *testing.T) {
	h := &lifecycleHandler{}
	logs := &syncBuf{}
	ln := mustListen(t)
	srv := NewServer(h, Config{Listener: ln, LogWriter: logs})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ctx) }()
	logs.waitFor(t, "Uvicorn running on")
	if code, _ := get(t, "http://"+ln.Addr().String()+"/"); code != 200 {
		t.Fatalf("status %d", code)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not return")
	}
	if got, want := h.Events(), []string{"startup", "request", "shutdown"}; !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
}

func TestBuildIsCalledBeforeStartup(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		lh := &lifecycleHandler{}
		h := buildLifecycleHandler{lifecycleHandler: lh}
		r := startRun(t, h, Config{})
		r.sigs <- os.Interrupt
		if err := r.wait(5 * time.Second); err != nil {
			t.Fatal(err)
		}
		if got, want := lh.Events(), []string{"build", "startup", "shutdown"}; !slices.Equal(got, want) {
			t.Errorf("events = %v, want %v", got, want)
		}
	})
	t.Run("failure exits with 3 and serves nothing", func(t *testing.T) {
		lh := &lifecycleHandler{}
		buildErr := errors.New("duplicate route")
		h := buildLifecycleHandler{lifecycleHandler: lh, err: buildErr}
		logs := &syncBuf{}
		ln := mustListen(t)
		err := Run(h, Config{Listener: ln, LogWriter: logs, Signals: make(chan os.Signal)})
		if c := exitCode(t, err); c != 3 {
			t.Fatalf("code = %d", c)
		}
		if !errors.Is(err, buildErr) {
			t.Errorf("error does not wrap the build error: %v", err)
		}
		if got, want := lh.Events(), []string{"build"}; !slices.Equal(got, want) {
			t.Errorf("events = %v, want %v", got, want)
		}
		if !strings.Contains(logs.String(), "duplicate route") {
			t.Errorf("log:\n%s", logs.String())
		}
		assertClosed(t, ln)
	})
}

func TestRunShutdownFailureIsLogged(t *testing.T) {
	h := &lifecycleHandler{shutdownErr: errors.New("flush failed")}
	r := startRun(t, h, Config{})
	r.sigs <- os.Interrupt
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	log := r.logs.String()
	for _, want := range []string{"ERROR:    flush failed", "ERROR:    Application shutdown failed. Exiting."} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q:\n%s", want, log)
		}
	}
}

func TestRunLogLevel(t *testing.T) {
	r := startRun(t, plainHandler(), Config{LogLevel: "warning"})
	r.sigs <- os.Interrupt
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	if s := r.logs.String(); s != "" {
		t.Errorf("warning level must silence info messages, got:\n%s", s)
	}
}
