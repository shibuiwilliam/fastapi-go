package uvicorn

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	defaultHost              = "127.0.0.1"
	defaultPort              = 8000
	defaultKeepAlive         = 5 * time.Second
	defaultReadHeaderTimeout = 10 * time.Second
	exitStartupFailure       = 3 // uvicorn: STARTUP_FAILURE
)

// resolve validates c and fills in uvicorn's defaults. It also returns the
// numeric log level.
func (c Config) resolve() (Config, int, error) {
	if c.Host == "" {
		c.Host = defaultHost
	}
	switch {
	case c.Port == 0:
		c.Port = defaultPort
	case c.Port < 0 || c.Port > 65535:
		return c, 0, fmt.Errorf("uvicorn: invalid port %d", c.Port)
	}
	if c.LogLevel == "" {
		c.LogLevel = "info"
	}
	level, ok := logLevels[c.LogLevel]
	if !ok {
		return c, 0, fmt.Errorf("uvicorn: invalid log level %q", c.LogLevel)
	}
	switch c.Lifespan {
	case "":
		c.Lifespan = "auto"
	case "auto", "on", "off":
	default:
		return c, 0, fmt.Errorf("uvicorn: invalid lifespan %q (want auto, on or off)", c.Lifespan)
	}
	if c.Workers < 0 {
		return c, 0, fmt.Errorf("uvicorn: invalid workers %d", c.Workers)
	}
	for _, u := range []struct {
		set  bool
		name string
	}{
		{c.Workers > 1, "workers > 1"},
		{c.UDS != "", "uds"},
		{c.FD != 0, "fd"},
		{c.HTTP2, "http2"},
		{c.SSLCertfile != "" || c.SSLKeyfile != "", "ssl-certfile / ssl-keyfile"},
		{c.LimitConcurrency != 0, "limit-concurrency"},
		{c.LimitMaxRequests != 0, "limit-max-requests"},
	} {
		if u.set {
			return c, 0, fmt.Errorf("uvicorn: %s is not implemented yet", u.name)
		}
	}
	if c.TimeoutKeepAlive == 0 {
		c.TimeoutKeepAlive = defaultKeepAlive
	}
	if c.ReadHeaderTimeout == 0 {
		c.ReadHeaderTimeout = defaultReadHeaderTimeout
	}
	return c, level, nil
}

// newHTTPServer builds the net/http server for resolved cfg. Request contexts
// are derived from base through BaseContext when it is set by the caller.
func newHTTPServer(c Config, h http.Handler) *http.Server {
	srv := &http.Server{
		Handler:     h,
		IdleTimeout: c.TimeoutKeepAlive,
	}
	if c.ReadHeaderTimeout > 0 {
		srv.ReadHeaderTimeout = c.ReadHeaderTimeout
	}
	return srv
}

// inflight counts the requests being handled (uvicorn: server_state.tasks).
// Unlike http.Server.Shutdown it also covers handlers of hijacked connections.
type inflight struct {
	h http.Handler
	n atomic.Int64
}

func (f *inflight) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.n.Add(1)
	defer f.n.Add(-1)
	f.h.ServeHTTP(w, r)
}

// run is Run that also reports the signal that stopped the server.
func run(h http.Handler, cfg Config) (os.Signal, error) {
	sigs := cfg.Signals
	if sigs == nil {
		ch := make(chan os.Signal, 4)
		signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
		defer signal.Stop(ch)
		sigs = ch
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	force := make(chan struct{})
	done := make(chan struct{})
	var (
		mu    sync.Mutex
		first os.Signal
		wg    sync.WaitGroup
	)
	// The forwarder ends when the server is done (done is closed below).
	wg.Go(func() {
		forced := false
		for {
			select {
			case <-done:
				return
			case sig := <-sigs:
				mu.Lock()
				isFirst := first == nil
				if isFirst {
					first = sig
				}
				mu.Unlock()
				switch {
				case isFirst:
					cancel() // uvicorn: should_exit
				case sig == os.Interrupt && !forced:
					forced = true
					close(force) // uvicorn: a second SIGINT sets force_exit
				}
			}
		}
	})

	err := NewServer(h, cfg).serve(ctx, force)
	close(done)
	wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	return first, err
}

// serve is the server lifecycle (uvicorn: Server.serve / _serve / startup /
// shutdown). ctx ending starts the graceful shutdown; force (may be nil)
// closing aborts it.
func (s *Server) serve(ctx context.Context, force <-chan struct{}) error {
	cfg, level, err := s.cfg.resolve()
	ln := cfg.Listener
	closeListener := func() {
		if ln != nil {
			ln.Close()
		}
	}
	if err != nil {
		closeListener()
		return err
	}
	w := cfg.LogWriter
	if w == nil {
		w = os.Stderr
	}
	lg := &logger{w: w, min: level}
	fail := func(err error) error {
		closeListener()
		return &ExitError{Code: exitStartupFailure, Err: err}
	}

	// *fastapi.App compiles routes, dependencies and OpenAPI here; a definition
	// error is reported before anything is served (CLAUDE.md §3.3).
	if b, ok := s.h.(interface{ Build() error }); ok {
		if err := callHook(b.Build); err != nil {
			lg.errorf("%v", err)
			return fail(err)
		}
	}

	// Hooks run with a context that only the forced exit cancels: a signal
	// during startup does not abort it (uvicorn finishes it, then shuts down).
	hookCtx, stopHooks := forceContext(context.WithoutCancel(ctx), force)
	defer stopHooks()

	pid := os.Getpid()
	lg.infof("Started server process [%d]", pid)

	// Lifespan startup runs before the listener is created (uvicorn.Server.startup).
	ls, supported := s.h.(Lifespan)
	lifespanOn := false
	if cfg.Lifespan != "off" {
		lg.infof("Waiting for application startup.")
		switch {
		case !supported && cfg.Lifespan == "on":
			err := errors.New("uvicorn: lifespan is \"on\" but the handler does not implement uvicorn.Lifespan")
			lg.errorf("%v", err)
			lg.errorf("Application startup failed. Exiting.")
			return fail(err)
		case !supported:
			lg.infof("ASGI 'lifespan' protocol appears unsupported.")
			lg.infof("Application startup complete.")
		default:
			if err := callHook(func() error { return ls.Startup(hookCtx) }); err != nil {
				lg.errorf("%v", err)
				lg.errorf("Application startup failed. Exiting.")
				return fail(err)
			}
			lifespanOn = true
			lg.infof("Application startup complete.")
		}
	}
	lifespanShutdown := func() {
		if !lifespanOn {
			return
		}
		lg.infof("Waiting for application shutdown.")
		if err := callHook(func() error { return ls.Shutdown(hookCtx) }); err != nil {
			lg.errorf("%v", err)
			lg.errorf("Application shutdown failed. Exiting.")
			return
		}
		lg.infof("Application shutdown complete.")
	}

	if ln == nil {
		addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
		var err error
		ln, err = net.Listen("tcp", addr)
		if err != nil {
			lg.errorf("%v", err)
			lifespanShutdown()
			return &ExitError{Code: exitStartupFailure, Err: err}
		}
	}

	baseCtx, cancelBase := context.WithCancel(context.WithoutCancel(ctx))
	defer cancelBase()
	tracker := &inflight{h: s.h}
	srv := newHTTPServer(cfg, tracker)
	srv.BaseContext = func(net.Listener) context.Context { return baseCtx }
	srv.ErrorLog = lg.stdlog()

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }() // ends when Shutdown or Close closes ln
	logRunning(lg, ln.Addr())

	select {
	case <-ctx.Done():
	case err := <-serveErr:
		// The listener failed: nothing is left to drain.
		lg.errorf("%v", err)
		cancelBase()
		srv.Close()
		lifespanShutdown()
		return err
	}

	// Graceful shutdown (uvicorn: Server.shutdown).
	lg.infof("Shutting down")
	if tracker.n.Load() > 0 {
		lg.infof("Waiting for connections to close. (CTRL+C to force quit)")
	}
	shutBase, stopBase := context.WithCancel(context.Background())
	defer stopBase()
	shutCtx, stopShut := context.WithCancel(shutBase)
	if t := cfg.TimeoutGracefulShutdown; t > 0 {
		shutCtx, stopShut = context.WithTimeout(shutBase, t)
	}
	go func() { // aborts the wait on a forced exit; ends when shutCtx does
		select {
		case <-force:
			stopShut()
		case <-shutCtx.Done():
		}
	}()
	err = srv.Shutdown(shutCtx) // stop accepting, close idle connections, wait for active ones
	if err == nil {
		err = waitNoRequests(shutCtx, &tracker.n) // handlers of hijacked connections
	}
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			lg.errorf("Cancel %d running task(s), timeout graceful shutdown exceeded", tracker.n.Load())
		}
		cancelBase() // cancels the request contexts (uvicorn: task.cancel)
		srv.Close()
	}
	stopShut()
	<-serveErr

	forced := false
	select {
	case <-force:
		forced = true
	default:
	}
	if !forced {
		lifespanShutdown()
	}
	lg.infof("Finished server process [%d]", pid)
	return nil
}

// logRunning logs "Uvicorn running on ..." (uvicorn: _log_started_message).
func logRunning(lg *logger, addr net.Addr) {
	if tcp, ok := addr.(*net.TCPAddr); ok {
		host := tcp.IP.String()
		if tcp.IP == nil {
			host = "0.0.0.0"
		}
		lg.infof("Uvicorn running on http://%s (Press CTRL+C to quit)", net.JoinHostPort(host, strconv.Itoa(tcp.Port)))
		return
	}
	lg.infof("Uvicorn running on %s %s (Press CTRL+C to quit)", addr.Network(), addr.String())
}

// waitNoRequests polls until no handler is running or ctx ends.
func waitNoRequests(ctx context.Context, n *atomic.Int64) error {
	if n.Load() == 0 {
		return nil
	}
	t := time.NewTicker(10 * time.Millisecond)
	defer t.Stop()
	for n.Load() != 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
	return nil
}

// forceContext returns a child of parent that is also cancelled when done
// closes (done may be nil). Its goroutine ends when the returned cancel is
// called.
func forceContext(parent context.Context, done <-chan struct{}) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	go func() {
		select {
		case <-done:
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
}

// callHook runs fn and turns a panic into an error: a panicking startup hook is
// a startup failure, as an exception in the ASGI lifespan task is in uvicorn.
func callHook(fn func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return fn()
}
