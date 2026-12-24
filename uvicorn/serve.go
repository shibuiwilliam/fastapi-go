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

// run is Run that also reports the last signal that it captured. uvicorn
// re-raises the captured signals last in, first out; Python turns a SIGINT into
// a KeyboardInterrupt that run() swallows, so the process ends by SIGTERM only
// when SIGTERM was the last signal (Main re-raises it, see runMainSignal).
func run(h http.Handler, cfg Config) (os.Signal, error) {
	// A worker of a supervisor serves the sockets that the supervisor bound; a
	// process with Workers > 1 is the supervisor (uvicorn: main.run).
	w, err := takeWorker()
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR:    %v\n", err)
		return nil, &ExitError{Code: exitStartupFailure, Err: err}
	}
	switch {
	case w != nil:
		defer w.close()
		cfg.Listener, cfg.FD, cfg.UDS, cfg.SystemdActivation = w.listener(), nil, "", false
	case cfg.Reload:
		// The reloader runs the program as a child, builds it again when a file changes and
		// never serves itself (uvicorn: ChangeReload). Workers is ignored then, as in uvicorn.
		if pc, _, plogs, err := cfg.prepare(osEnv()); err == nil {
			return reloadRun(cfg, pc, plogs, ReloadTarget{})
		}
	case cfg.Workers != 1:
		if pc, _, plogs, err := cfg.prepare(osEnv()); err == nil && pc.Workers > 1 {
			return superviseRun(cfg, pc, plogs)
		}
	}

	sigs := cfg.Signals
	if sigs == nil {
		// Go's runtime reports Ctrl+C and Ctrl+Break (uvicorn: SIGBREAK) on
		// Windows as SIGINT, and a closing console as SIGTERM.
		ch := make(chan os.Signal, 4)
		signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
		defer signal.Stop(ch)
		sigs = ch
	}

	srv := NewServer(h, cfg)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if w != nil {
		srv.worker = true
		// The supervisor's pings are answered from the start (uvicorn: always_pong),
		// and its disappearance is the first signal: a graceful shutdown.
		// An orphan (the supervisor is gone) shuts down gracefully, and is forced out when
		// that takes longer than a supervisor would have allowed.
		limit := shutdownLimit(cfg)
		go w.serveHealth(srv.Started(), func() {
			cancel()
			time.AfterFunc(limit, srv.ForceExit) // a timer, not a goroutine: it ends with the process
		})
	}
	done := make(chan struct{})
	var (
		mu   sync.Mutex
		last os.Signal
		wg   sync.WaitGroup
	)
	// The forwarder ends when the server is done (done is closed below). It is
	// uvicorn's handle_exit: the first signal is should_exit, a later SIGINT is
	// force_exit; a later SIGTERM changes nothing.
	wg.Go(func() {
		first := true
		for {
			select {
			case <-done:
				return
			case sig := <-sigs:
				mu.Lock()
				last = sig
				mu.Unlock()
				switch {
				case first:
					first = false
					cancel() // should_exit
				case sig == os.Interrupt:
					srv.ForceExit()
				}
			}
		}
	})

	err = srv.Serve(ctx)
	close(done)
	wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	return last, err
}

// shutdownLimit is how long a process may take to stop after it was asked to, before it
// is killed: the graceful timeout (30 s when there is none, 0 when it is "0 seconds")
// and 5 s more, so that the server's own timeout always fires first.
func shutdownLimit(c Config) time.Duration {
	grace := c.TimeoutGracefulShutdown
	switch {
	case grace == 0:
		grace = 30 * time.Second
	case grace < 0:
		grace = 0
	}
	return grace + 5*time.Second
}

// newRunLogger builds the logger of a run from the prepared Config: the
// --log-config file is loaded here (uvicorn: configure_logging), so a file that
// cannot be loaded stops the process before it listens. override replaces the
// log destinations (tests).
func newRunLogger(cfg Config, override *logEnv) (*logger, error) {
	var logCfg *dictConfig
	if cfg.LogConfig != "" {
		var err error
		logCfg, err = loadLogConfig(cfg.LogConfig)
		if err != nil {
			return nil, err
		}
	}
	lenv := logEnv{stderr: cfg.LogWriter, stdout: cfg.AccessLogWriter}
	if override != nil {
		lenv = *override
	}
	spec := logSpec{config: logCfg, noAccess: cfg.NoAccessLog, useColors: cfg.UseColors}
	if cfg.logLevelSet {
		spec.level = cfg.LogLevel
	}
	lg, err := newLogger(spec, lenv)
	if err != nil {
		return nil, &ConfigError{Option: "--log-config", Msg: err.Error()}
	}
	return lg, nil
}

// serve is the server lifecycle (uvicorn: Server.serve / _serve / startup /
// shutdown). ctx ending starts the graceful shutdown; ForceExit aborts it.
func (s *Server) serve(ctx context.Context) error {
	force := s.force
	cfg, _, prepared, err := s.cfg.prepare(osEnv())
	if err == nil && cfg.Workers > 1 && !s.worker {
		err = &ConfigError{Option: "--workers", Msg: "Server serves in the calling process: use Run or Main for Workers > 1 (the supervisor)."}
	}
	if err == nil && cfg.Reload && !s.worker {
		err = &ConfigError{Option: "--reload", Msg: "Server serves in the calling process: use Run, Main or Reload for Reload (the reloader)."}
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
	lg, err := newRunLogger(cfg, s.logEnv)
	if err != nil {
		closeListener()
		return err
	}
	defer lg.Close()
	for _, l := range prepared {
		lg.logf(l.level, "%s", l.msg)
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
	lg.infoc(fmt.Sprintf("Started server process [%d]", pid),
		fmt.Sprintf("Started server process [%s]", ansiStyle(strconv.Itoa(pid), 36, false)))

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
	// The wait for the background work is bounded by the graceful timeout, counted from the
	// start of the shutdown (uvicorn: the background tasks are part of the ASGI task, which the
	// timeout cancels), and by the forced exit. It is a separate step before the lifespan
	// shutdown, which is not bounded by the timeout (uvicorn: lifespan.shutdown runs after the
	// tasks were cancelled), so the shutdown functions keep a context that only a forced exit ends.
	// *fastapi.App has WaitBackground: it cancels its BackgroundTasks with the cause of ctx.
	bg, _ := s.h.(backgroundWaiter)
	bgCtx, bgCancel := context.WithCancelCause(hookCtx)
	defer bgCancel(nil)
	waitBackground := func() {
		if bg == nil {
			return
		}
		err := callHook(func() error { return bg.WaitBackground(bgCtx) })
		// An error that says that ctx ended (the cause, wrapped or not, or ctx.Err()) is the
		// end of the budget, not a failure.
		ended, rest := splitShutdownCauses(err, bgCtx.Err() != nil)
		if ended && errors.Is(context.Cause(bgCtx), ErrGracefulTimeout) {
			lg.errorf("Cancel the application's background work, timeout graceful shutdown exceeded")
		}
		if rest != nil {
			lg.errorf("%v", rest)
		}
	}
	lifespanShutdown := func() {
		if !lifespanOn {
			return
		}
		lg.infof("Waiting for application shutdown.")
		err := callHook(func() error { return ls.Shutdown(hookCtx) })
		forced := isClosed(force)
		// A context that ended is not a failure of the lifespan: what the forced exit
		// aborted is reported as that.
		causes, rest := splitShutdownCauses(err, forced)
		switch {
		case rest != nil:
			lg.errorf("%v", rest)
			lg.errorf("Application shutdown failed. Exiting.")
		case causes:
			lg.infof("Application shutdown aborted by a forced exit.")
		default:
			lg.infof("Application shutdown complete.")
		}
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

	// Request contexts end only when the graceful timeout or a forced exit
	// cancels them (uvicorn: task.cancel). ShuttingDown tells handlers earlier.
	shutting := &shutdownState{ch: make(chan struct{})}
	baseCtx, cancelBaseCause := context.WithCancelCause(context.WithValue(context.WithoutCancel(ctx), shutdownKey{}, shutting))
	defer cancelBaseCause(nil)
	var lameDuck atomic.Bool // uvicorn: server_state.lame_duck
	guard := newHTTPGuard(cfg, lg, s.h).(*httpGuard)
	guard.lame = &lameDuck
	lim := newLimits(cfg, s.rt)
	guard.lim = lim
	tracker := &inflight{h: guard}
	srv := newHTTPServer(cfg, tracker)
	srv.BaseContext = func(net.Listener) context.Context { return baseCtx }
	srv.ErrorLog = lg.stdlog()
	if lim != nil && lim.hasMaxAge {
		srv.ConnContext = lim.connContext
	}
	fresh := &freshConns{set: map[net.Conn]struct{}{}}
	srv.ConnState = fresh.state
	if lg.traceOn() {
		trace := traceConnState(lg)
		srv.ConnState = func(c net.Conn, st http.ConnState) {
			fresh.state(c, st)
			trace(c, st)
		}
	}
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
	switch {
	case s.worker:
		// The supervisor logged it when it bound the socket (uvicorn: a server
		// that is given sockets does not).
	case strings.HasPrefix(what, "http"):
		lg.infoc(fmt.Sprintf("Uvicorn running on %s (Press CTRL+C to quit)", what),
			fmt.Sprintf("Uvicorn running on %s (Press CTRL+C to quit)", ansiStyle(what, 0, true)))
	default:
		lg.infof("Uvicorn running on %s (Press CTRL+C to quit)", what)
	}
	s.markStarted(ln.Addr())

	var listenErr error
	serveDone := false // serveErr has been received
	select {
	case <-ctx.Done():
	case <-lim.reachedCh():
		// uvicorn: on_tick sees total_requests >= limit_max_requests and
		// exits the main loop; the shutdown that follows is the usual one.
		lg.infof("Maximum request limit of %d exceeded. Terminating process.", lim.maxRequests)
	case err := <-serveErr:
		// The listener failed (Accept returned an error that is not temporary):
		// nothing more will be accepted, but the requests in progress are still
		// owed their graceful shutdown, so the usual path follows without the
		// lame duck, and the failure is the result.
		lg.errorf("%v", err)
		listenErr, serveDone = err, true
	}

	// Graceful shutdown (uvicorn: Server.shutdown). The order is: lame duck,
	// stop accepting, tell the connections (idle ones close, handlers of
	// hijacked ones are notified), wait for the requests and the tasks under
	// the graceful timeout, cancel what is left, and then the lifespan shutdown.
	lg.infof("Shutting down")
	if d := cfg.TimeoutLameDuck; d > 0 && listenErr == nil {
		// The flag is set before the line is logged: a client or a test that
		// reacts to the line must already get Connection: close.
		lameDuck.Store(true) // every response now says Connection: close
		lg.infof("Lame duck for %s seconds", strconv.FormatFloat(d.Seconds(), 'f', -1, 64))
		t := time.NewTimer(d)
		select {
		case <-t.C:
		case <-force:
		}
		t.Stop()
	}
	if !serveDone {
		// Stop accepting (the sockets of a supervisor or a reloader stay open in the parent, so
		// the next process gets what is still queued), and let the connections that were
		// accepted just before send their request: net/http drops a connection whose request is
		// read after Shutdown has begun, which a restart under load would turn into resets.
		ln.Close()
		<-serveErr
		serveDone = true
		fresh.wait(freshGrace, force)
	}
	shutting.begin()
	shutBase, stopBase := context.WithCancel(context.Background())
	defer stopBase()
	shutCtx, stopShut := context.WithCancel(shutBase)
	switch t := cfg.TimeoutGracefulShutdown; {
	case t > 0:
		shutCtx, stopShut = context.WithTimeout(shutBase, t)
	case t < 0: // uvicorn --timeout-graceful-shutdown 0: do not wait
		shutCtx, stopShut = context.WithTimeout(shutBase, 0)
	}
	// The WebSocket connections are told 1012 (uvicorn: connection.shutdown()); their wait for
	// the peers' answers ends with the graceful timeout, like the rest of the shutdown.
	guard.wsReg.shutdown(shutCtx)
	if tracker.n.Load() > 0 {
		lg.infof("Waiting for connections to close. (CTRL+C to force quit)")
	}
	go func() { // aborts the wait on a forced exit; ends when shutCtx does
		select {
		case <-force:
			stopShut()
		case <-shutCtx.Done():
		}
	}()
	// The wait for the background work ends when the graceful timeout does, as shutCtx does,
	// but it must outlive shutCtx (which is cancelled when the wait for the requests is over).
	switch t := cfg.TimeoutGracefulShutdown; {
	case t > 0:
		timer := time.AfterFunc(t, func() { bgCancel(ErrGracefulTimeout) })
		defer timer.Stop()
	case t < 0:
		bgCancel(ErrGracefulTimeout)
	}
	err = srv.Shutdown(shutCtx) // stop accepting, close idle connections, wait for active ones
	if err == nil && tracker.n.Load() > 0 {
		// Only the handlers of hijacked connections are left (uvicorn: tasks).
		lg.infof("Waiting for background tasks to complete. (CTRL+C to force quit)")
		err = waitNoRequests(shutCtx, &tracker.n)
	}
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			lg.errorf("Cancel %d running task(s), timeout graceful shutdown exceeded", tracker.n.Load())
		}
		if errors.Is(err, context.DeadlineExceeded) {
			// The goodbyes were given the graceful context, which has run out: each of them
			// writes its 1012 close frame and gives up the wait for the answer. Let them write
			// before the handlers are cancelled, which drops the transports (uvicorn sends the
			// frame before it cancels the tasks), but not for long and not past a forced exit.
			guard.wsReg.wait(wsFlushWindow(force))
			cancelBaseCause(ErrGracefulTimeout) // cancels the request contexts (uvicorn: task.cancel)
		} else {
			cancelBaseCause(ErrForcedExit)
		}
		srv.Close()
	}
	guard.wsReg.wait(shutCtx.Done()) // ends with the graceful timeout and a forced exit
	stopShut()
	if !serveDone {
		<-serveErr
	}

	// The background work is waited for, and cancelled when the timeout has run out or the exit
	// was forced (also when the forced exit skips the lifespan shutdown below).
	waitBackground()
	if !isClosed(force) {
		lifespanShutdown()
	}
	lg.infoc(fmt.Sprintf("Finished server process [%d]", pid),
		fmt.Sprintf("Finished server process [%s]", ansiStyle(strconv.Itoa(pid), 36, false)))
	if listenErr != nil {
		// Already logged: Main must not print it a second time.
		return &ExitError{Code: exitListenerFailure, Err: listenErr}
	}
	return nil
}

// backgroundWaiter is implemented by handlers that run work after the response
// (*fastapi.App: BackgroundTasks). The server calls WaitBackground with a context that ends
// at the graceful timeout or on a forced exit, before the lifespan shutdown; the handler
// waits for its work, cancels it when ctx ends and returns context.Cause(ctx).
type backgroundWaiter interface {
	WaitBackground(ctx context.Context) error
}

// isClosed says whether ch is closed.
func isClosed(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

// splitShutdownCauses removes from err, which may be a joined error, the errors that only say
// that a shutdown context ended: those for which errors.Is finds ErrGracefulTimeout or
// ErrForcedExit (wrapped with %w too), and context.Canceled when canceled is true. It returns
// whether it removed anything and what is left (nil when nothing is).
func splitShutdownCauses(err error, canceled bool) (removed bool, rest error) {
	if err == nil {
		return false, nil
	}
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		var keep []error
		for _, e := range j.Unwrap() {
			rm, r := splitShutdownCauses(e, canceled)
			removed = removed || rm
			if r != nil {
				keep = append(keep, r)
			}
		}
		return removed, errors.Join(keep...)
	}
	if errors.Is(err, ErrGracefulTimeout) || errors.Is(err, ErrForcedExit) || (canceled && errors.Is(err, context.Canceled)) {
		return true, nil
	}
	return false, err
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

// forceContext returns a child of parent that is also cancelled, with the cause
// ErrForcedExit, when done closes (done may be nil). Its goroutine ends when the
// returned cancel is called.
func forceContext(parent context.Context, done <-chan struct{}) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(parent)
	go func() {
		select {
		case <-done:
			cancel(ErrForcedExit)
		case <-ctx.Done():
		}
	}()
	return ctx, func() { cancel(context.Canceled) }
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

// freshGrace bounds the wait for the connections that were accepted just before the listener
// closed to send their first request (see freshConns).
const freshGrace = 250 * time.Millisecond

// freshConns tracks the connections that net/http has accepted and has not read a byte from
// yet (http.StateNew): a request that is on its way to one of them is lost when the graceful
// shutdown begins, so the shutdown waits a moment for them.
type freshConns struct {
	n   atomic.Int64
	mu  sync.Mutex
	set map[net.Conn]struct{}
}

// state is the ConnState hook.
func (f *freshConns) state(c net.Conn, st http.ConnState) {
	switch st {
	case http.StateNew:
		f.mu.Lock()
		f.set[c] = struct{}{}
		f.n.Add(1)
		f.mu.Unlock()
	case http.StateActive, http.StateClosed, http.StateHijacked:
		if f.n.Load() == 0 {
			return // the common case: no connection is waiting for its first request
		}
		f.mu.Lock()
		if _, ok := f.set[c]; ok {
			delete(f.set, c)
			f.n.Add(-1)
		}
		f.mu.Unlock()
	}
}

// wait returns when no connection is fresh, after at most d, or when abort is closed.
func (f *freshConns) wait(d time.Duration, abort <-chan struct{}) {
	if f.n.Load() == 0 {
		return
	}
	t := time.NewTimer(d)
	defer t.Stop()
	tick := time.NewTicker(2 * time.Millisecond)
	defer tick.Stop()
	for f.n.Load() > 0 {
		select {
		case <-t.C:
			return
		case <-abort:
			return
		case <-tick.C:
		}
	}
}
