package uvicorn

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// newHTTPServer builds the net/http server for resolved cfg. Request contexts
// are derived from base through BaseContext when it is set by the caller.
func newHTTPServer(c Config, h http.Handler) *http.Server {
	srv := &http.Server{
		Handler:     h,
		IdleTimeout: c.TimeoutKeepAlive,
		HTTP2:       http2Config(),
	}
	if c.TimeoutKeepAlive < 0 {
		// uvicorn --timeout-keep-alive 0: close the connection after each response.
		srv.IdleTimeout = 0
		srv.SetKeepAlivesEnabled(false)
	}
	if c.ReadHeaderTimeout > 0 {
		srv.ReadHeaderTimeout = c.ReadHeaderTimeout
	}
	if c.H11MaxIncompleteEventSize > 0 {
		srv.MaxHeaderBytes = c.H11MaxIncompleteEventSize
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
	cfg, level, prepared, err := s.cfg.prepare(osEnv())
	if err == nil {
		err = cfg.notImplemented()
	}
	ln := s.cfg.Listener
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
	for _, l := range prepared {
		lg.logf(l.level, levelName(l.level), "%s", l.msg)
	}
	fail := func(err error) error {
		closeListener()
		return &ExitError{Code: exitStartupFailure, Err: err}
	}

	// The certificate, key, CA and ciphers are read before anything else, so
	// that a bad ssl_* option stops the server before it listens (uvicorn:
	// Config.load).
	tlsCfg, err := cfg.buildTLS(lg)
	if err != nil {
		lg.errorf("%v", err)
		closeListener()
		return err
	}

	// *fastapi.App compiles routes, dependencies and OpenAPI here; a definition
	// error is reported before anything is served (CLAUDE.md §3.3).
	if b, ok := s.h.(interface{ Build() error }); ok {
		if err := callHook(b.Build); err != nil {
			lg.errorf("%v", err)
			return fail(err)
		}
	}

	// HTTP/2 is decided after Build: a handler may require it only once its
	// routes (a gRPC service) are registered.
	useHTTP2, err := cfg.planHTTP2(s.h, tlsCfg, lg)
	if err != nil {
		lg.errorf("%v", err)
		closeListener()
		return err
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

	var what string
	if ln == nil {
		env := s.lenv
		if env == nil {
			env = osListenEnv()
		}
		var err error
		ln, what, err = cfg.openListener(env, lg)
		if err != nil {
			lg.errorf("%v", err)
			lifespanShutdown()
			return &ExitError{Code: exitStartupFailure, Err: err}
		}
	} else {
		what = describeAddr(ln.Addr())
	}

	baseCtx, cancelBase := context.WithCancel(context.WithoutCancel(ctx))
	defer cancelBase()
	tracker := &inflight{h: newHTTPGuard(cfg, lg, s.h)}
	srv := newHTTPServer(cfg, tracker)
	srv.BaseContext = func(net.Listener) context.Context { return baseCtx }
	srv.ErrorLog = lg.stdlog()
	setProtocols(srv, tlsCfg != nil, useHTTP2)
	if tlsCfg != nil {
		srv.TLSConfig = tlsCfg
		if strings.HasPrefix(what, "http://") {
			what = "https://" + strings.TrimPrefix(what, "http://") // uvicorn: protocol_name
		}
	}

	serveErr := make(chan error, 1)
	go func() { // ends when Shutdown or Close closes ln
		if tlsCfg != nil {
			// The certificates are in TLSConfig, so there are no file names.
			serveErr <- srv.ServeTLS(ln, "", "")
			return
		}
		serveErr <- srv.Serve(ln)
	}()
	lg.infof("Uvicorn running on %s (Press CTRL+C to quit)", what)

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
	switch t := cfg.TimeoutGracefulShutdown; {
	case t > 0:
		shutCtx, stopShut = context.WithTimeout(shutBase, t)
	case t < 0: // uvicorn --timeout-graceful-shutdown 0: do not wait
		shutCtx, stopShut = context.WithTimeout(shutBase, 0)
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
