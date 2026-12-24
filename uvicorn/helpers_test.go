package uvicorn

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "update golden files")

// helperEnv makes the test binary act as a program that calls Main (see
// TestMain and TestMainProcess).
const helperEnv = "UVICORN_TEST_MAIN_HELPER"

// helperWorkers is the value of helperEnv that makes the test binary a program that
// serves workersHelperHandler through Main (the supervisor tests).
const helperWorkers = "workers"

// helperReload is the value of helperEnv that makes the test binary a program that
// reloads itself (the reload tests): see reloadHelperMain.
const helperReload = "reload"

// helperHandlerStarted is what the helper process writes to stderr when its
// /hang handler is running.
const helperHandlerStarted = "HANDLER-STARTED"

func TestMain(m *testing.M) {
	if os.Getenv(helperPID1Env) != "" {
		// The helper process behaves as the process with PID 1 of a container.
		isPID1 = func() bool { return true }
	}
	if os.Getenv(helperEnv) == helperBackground {
		Main(backgroundHelperApp()) // never returns
	}
	if os.Getenv(helperEnv) == helperWorkers {
		Main(workersHelperHandler()) // never returns
	}
	if os.Getenv(helperEnv) == helperReload {
		reloadHelperMain() // never returns
	}
	if os.Getenv(helperEnv) != "" {
		Main(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/hang" {
				// A handler that never returns and ignores its context, so only a
				// forced exit can end the process.
				fmt.Fprintln(os.Stderr, helperHandlerStarted)
				select {}
			}
			fmt.Fprint(w, "hello")
		}))
		return // Main never returns
	}
	// os/signal starts one goroutine on first use that lives as long as the
	// process; start it before taking the baseline.
	warm := make(chan os.Signal, 1)
	signal.Notify(warm, os.Interrupt)
	signal.Stop(warm)
	before := runtime.NumGoroutine()
	code := m.Run()
	if code == 0 {
		// Every goroutine started by the server must have exited.
		deadline := time.Now().Add(5 * time.Second)
		for {
			http.DefaultTransport.(*http.Transport).CloseIdleConnections()
			if runtime.NumGoroutine() <= before || time.Now().After(deadline) {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if n := runtime.NumGoroutine(); n > before {
			buf := make([]byte, 1<<20)
			buf = buf[:runtime.Stack(buf, true)]
			fmt.Fprintf(os.Stderr, "goroutine leak: %d goroutines before, %d after\n%s\n", before, n, buf)
			code = 1
		}
	}
	os.Exit(code)
}

// syncBuf is a goroutine-safe log sink that tests can wait on.
type syncBuf struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *syncBuf) waitFor(t *testing.T, substr string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(b.String(), substr) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for log %q; log so far:\n%s", substr, b.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// running is a Run in progress on a loopback listener.
type running struct {
	t    *testing.T
	url  string
	addr string
	sigs chan os.Signal
	logs *syncBuf
	done chan error
}

// startRun starts Run(h, cfg) with an ephemeral loopback listener, an
// injectable signal channel and a captured log, and waits until it is serving.
func startRun(t *testing.T, h http.Handler, cfg Config) *running {
	t.Helper()
	return startRunWith(t, h, cfg, nil)
}

// startRunWith is startRun with the listener that Run serves wrapped by wrap
// (nil: not wrapped). The address stays that of the real listener.
func startRunWith(t *testing.T, h http.Handler, cfg Config, wrap func(net.Listener) net.Listener) *running {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r := &running{
		t:    t,
		addr: ln.Addr().String(),
		sigs: make(chan os.Signal, 4),
		logs: &syncBuf{},
		done: make(chan error, 1),
	}
	r.url = "http://" + r.addr
	cfg.Listener = ln
	if wrap != nil {
		cfg.Listener = wrap(ln)
	}
	cfg.Signals = r.sigs
	cfg.LogWriter = r.logs
	if cfg.AccessLogWriter == nil {
		cfg.AccessLogWriter = io.Discard
	}
	go func() { r.done <- Run(h, cfg) }()
	if cfg.LogLevel == "warning" || cfg.LogLevel == "error" || cfg.LogLevel == "critical" {
		get(t, r.url+"/") // readiness probe: the info line is silenced
	} else {
		r.logs.waitFor(t, "Uvicorn running on")
	}
	t.Cleanup(func() {
		// Do not leave a server behind if the test failed early.
		select {
		case <-r.done:
		default:
			r.sigs <- os.Interrupt
			r.sigs <- os.Interrupt
			select {
			case <-r.done:
			case <-time.After(5 * time.Second):
			}
		}
	})
	return r
}

func (r *running) wait(d time.Duration) error {
	r.t.Helper()
	select {
	case err := <-r.done:
		r.done <- err // allow the cleanup to see it
		return err
	case <-time.After(d):
		r.t.Fatalf("Run did not return within %v; log:\n%s", d, r.logs.String())
		return nil
	}
}

func (r *running) notDone(d time.Duration) {
	r.t.Helper()
	select {
	case err := <-r.done:
		r.t.Fatalf("Run returned early (err=%v); log:\n%s", err, r.logs.String())
	case <-time.After(d):
	}
}

var noKeepAlive = &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}

func get(t *testing.T, url string) (int, string) {
	t.Helper()
	resp, err := noKeepAlive.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

var pidRE = regexp.MustCompile(`\[\d+\]`)

// normalizeLog masks the process id and the ephemeral address.
func normalizeLog(s, addr string) string {
	s = pidRE.ReplaceAllString(s, "[PID]")
	if addr != "" {
		s = strings.ReplaceAll(s, addr, "HOST:PORT")
	}
	return s
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := "testdata/" + name
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to create it)", err)
	}
	if string(want) != got {
		t.Errorf("golden %s mismatch\n--- want\n%s\n--- got\n%s", name, want, got)
	}
}

// lifecycleHandler is an http.Handler with uvicorn.Lifespan hooks that records
// the order of events.
type lifecycleHandler struct {
	mu          sync.Mutex
	events      []string
	startupErr  error
	shutdownErr error
	build       func() error // when non-nil the handler also implements Build
	handler     http.HandlerFunc
}

func (h *lifecycleHandler) record(e string) {
	h.mu.Lock()
	h.events = append(h.events, e)
	h.mu.Unlock()
}

func (h *lifecycleHandler) Events() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.events...)
}

func (h *lifecycleHandler) Startup(ctx context.Context) error {
	h.record("startup")
	return h.startupErr
}

func (h *lifecycleHandler) Shutdown(ctx context.Context) error {
	h.record("shutdown")
	return h.shutdownErr
}

func (h *lifecycleHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.record("request")
	if h.handler != nil {
		h.handler(w, r)
		return
	}
	fmt.Fprint(w, "ok")
}

// buildLifecycleHandler additionally implements Build() error.
type buildLifecycleHandler struct {
	*lifecycleHandler
	err error
}

func (b buildLifecycleHandler) Build() error {
	b.record("build")
	return b.err
}

func exitCode(t *testing.T, err error) int {
	t.Helper()
	var ee *ExitError
	if !errors.As(err, &ee) {
		t.Fatalf("want *ExitError, got %T: %v", err, err)
	}
	return ee.Code
}
