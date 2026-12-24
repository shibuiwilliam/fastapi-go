package uvicorn

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
)

// ErrGracefulTimeout is the cause (context.Cause) of the contexts that the graceful shutdown
// cancels when Config.TimeoutGracefulShutdown has run out: the context of the background work
// (see Lifespan) and the contexts of the requests that are still running (uvicorn: the ASGI
// tasks are cancelled, "timeout graceful shutdown exceeded"). The BackgroundTasks of
// *fastapi.App see it as the cause of their contexts.
var ErrGracefulTimeout = errors.New("uvicorn: graceful shutdown timeout exceeded")

// ErrForcedExit is the cause (context.Cause) of the same contexts when the shutdown is
// forced (the second SIGINT, or Server.ForceExit) before the timeout, and of the context of
// Lifespan.Shutdown when the exit is forced while it runs.
var ErrForcedExit = errors.New("uvicorn: shutdown forced")

// Lifespan is implemented by handlers with startup and shutdown hooks (ASGI
// lifespan). *fastapi.App implements it. With Config.Lifespan "auto" (the
// default) and "on", Startup runs before the listener accepts connections and
// Shutdown runs after in-flight requests have finished.
//
// The context of Shutdown ends only on a forced exit (the second SIGINT or ForceExit), with
// the cause ErrForcedExit: the graceful timeout does not bound the lifespan shutdown (uvicorn:
// lifespan.shutdown runs after the tasks were cancelled, and a Shutdown that closes a pool may
// take longer than what is left of the timeout). A Lifespan therefore needs no care with its
// context. The error that Shutdown returns because the context ended (ErrForcedExit, wrapped or
// not) is logged as an aborted shutdown, not as a failed one.
//
// A handler that also has WaitBackground(ctx context.Context) error (*fastapi.App does) has
// its background work bounded by the timeout: before Shutdown the server calls WaitBackground
// with a context that ends at the graceful timeout, counted from the start of the shutdown
// (cause ErrGracefulTimeout), or on a forced exit (cause ErrForcedExit), also when the forced
// exit skips Shutdown. WaitBackground waits for the work, cancels it when ctx ends (with
// context.Cause(ctx) as the cause) and returns that cause, wrapped or not, or ctx.Err(); the
// server logs it as the end of the budget, not as a failure.
type Lifespan interface {
	Startup(ctx context.Context) error
	Shutdown(ctx context.Context) error
}

// Run serves h until SIGINT or SIGTERM and performs uvicorn's graceful shutdown.
// It calls h's Startup and Shutdown when h implements Lifespan, and h.Build()
// first when h has a Build() error method (*fastapi.App). A startup failure is
// returned as an *ExitError with Code 3, and a listener that fails while
// serving (after a graceful shutdown of the requests in progress) as an
// *ExitError with Code 1 that was already logged.
//
// A second SIGINT during the shutdown forces the exit (uvicorn: force_exit).
// SIGINT and SIGTERM are the signals handled (on Windows the Go runtime turns
// Ctrl+Break, uvicorn's SIGBREAK, into SIGINT). Run returns nil after a signal
// and does not re-raise it: that is what Main does for SIGTERM, so that code
// after Run still runs.
//
// The listener is the one that Config describes (Listener, FD, UDS,
// SystemdActivation, or Host and Port). TLS is on when SSLCertfile, SSLKeyfile
// or TLSConfigFactory is set (a bad certificate, key, CA or cipher list is a
// *ConfigError before the server listens); HTTP/2 is on with Config.HTTP2 or
// when the handler implements HTTP2Requirer. With Workers > 1 the process is a
// supervisor that runs the program again as its workers (see Config.Workers);
// with Reload the process is a reloader that builds the program again and restarts it
// when a watched file changes (see Config.Reload and Reload). The WS* options are
// in force: they configure every WebSocket connection (ping interval and timeout,
// maximum size, queue, permessage-deflate), WS "none" declines the upgrade, and
// a graceful shutdown closes the connections of *fastapi.WebSocket with 1012.
//
// The proxy headers are on (NoProxyHeaders turns them off): X-Forwarded-For and
// X-Forwarded-Proto of a peer in ForwardedAllowIPs (default 127.0.0.1 and ::1)
// give the client and the scheme that the handler sees (a conninfo that
// *fastapi.App reads: Request.Client, Request.AbsoluteURL), that the access log
// shows and that the TRACE messages of the scope show. RootPath (--root-path)
// is the ASGI root_path: the handler's scope path is RootPath + the path of the
// request, which *fastapi.App strips again to route, and Request.RootPath,
// the servers of /openapi.json and the openapi_url of /docs use it. The access
// log shows the path with the root path in front of it, as uvicorn's raw_path does.
//
// The limits are enforced: LimitConcurrency (503), LimitMaxRequests (Run
// returns nil once the limit is reached, after the graceful shutdown) and
// LimitConnectionMaxAge. The server log goes to Config.LogWriter, the access
// log to Config.AccessLogWriter, in uvicorn's formats (LogLevel, NoAccessLog,
// UseColors, LogConfig).
//
// Every response gets the default headers (Server, Date, Config.Headers). A
// handler that panics gets a 500 "Internal Server Error" (text/plain) when it
// has not started the response, and so does one that returns without writing
// anything; both are logged. A response whose body does not match its
// Content-Length is logged, and the connection is closed.
func Run(h http.Handler, cfg Config) error {
	_, err := run(h, cfg)
	return err
}

// Server is a server that can be embedded and controlled programmatically
// (uvicorn: Server). It does not install signal handlers: cancel the context of
// Serve for the first SIGINT / SIGTERM of Run (the graceful shutdown), and call
// ForceExit for the second SIGINT. A Server serves once.
//
//	s := uvicorn.NewServer(app, uvicorn.Config{Port: 0, EphemeralPort: true})
//	go s.Serve(ctx)
//	<-s.Started()
//	addr := s.Addr() // the address that was bound
type Server struct {
	h    http.Handler
	cfg  Config
	lenv *listenEnv // socket activation environment; nil is the process's (tests set it)
	// rt and logEnv replace the clock, the random numbers and the log
	// destinations (tests set them).
	rt     limitRuntime
	logEnv *logEnv
	// worker says that this server is a worker process of a supervisor: it serves
	// the listeners that the supervisor bound (Config.Listener), does not log
	// "Uvicorn running on" and accepts Workers > 1.
	worker bool

	served    atomic.Bool
	started   chan struct{}
	startOnce sync.Once
	force     chan struct{}
	forceOnce sync.Once

	finished chan struct{} // closed when Serve returns
	mu       sync.Mutex
	addr     net.Addr
	result   error // what Serve returned
}

// NewServer returns a Server for h.
func NewServer(h http.Handler, cfg Config) *Server {
	return &Server{h: h, cfg: cfg, started: make(chan struct{}), force: make(chan struct{}), finished: make(chan struct{})}
}

// Serve runs the server until ctx is cancelled, then shuts down gracefully
// (uvicorn: Server.serve). Cancelling ctx is the equivalent of the first SIGINT
// / SIGTERM of Run. It returns nil after a graceful shutdown, an *ExitError
// with Code 3 when the startup failed (the lifespan startup, Build, or the
// listener), and a *ConfigError for a bad Config. A second call returns an
// error.
func (s *Server) Serve(ctx context.Context) error {
	if !s.served.CompareAndSwap(false, true) {
		return errors.New("uvicorn: Server.Serve can be called once")
	}
	err := s.serve(ctx)
	s.mu.Lock()
	s.result = err
	s.mu.Unlock()
	close(s.finished)
	return err
}

// WaitStarted waits until the server listens (Started is closed) and returns
// nil, or until Serve has returned without ever listening and returns what
// Serve returned (an *ExitError with Code 3, say), or until ctx ends and
// returns its error, whichever comes first. It saves the select of Started and
// the result of Serve:
//
//	go s.Serve(ctx)
//	if err := s.WaitStarted(ctx); err != nil { ... }
func (s *Server) WaitStarted(ctx context.Context) error {
	select {
	case <-s.started:
		return nil
	default:
	}
	select {
	case <-s.started:
		return nil
	case <-s.finished:
		select {
		case <-s.started: // it started and was stopped at once
			return nil
		default:
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.result != nil {
			return s.result
		}
		return errors.New("uvicorn: the server stopped before it started listening")
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Started returns a channel that is closed once the server listens and has
// logged "Uvicorn running on ..." (uvicorn: Server.started becoming true). It
// stays open when the startup fails: also wait for Serve to return, or use
// WaitStarted, which does both:
//
//	select {
//	case <-s.Started():
//	case err := <-serveResult: // Serve's result, sent by the goroutine that calls it
//	}
func (s *Server) Started() <-chan struct{} { return s.started }

// Addr returns the address the server listens on, or nil before Started is
// closed. It stays valid after Serve returned. For Port 0 (EphemeralPort) it
// is the port the system chose.
func (s *Server) Addr() net.Addr {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.addr
}

// ForceExit aborts a graceful shutdown that is waiting (uvicorn: force_exit,
// which the second SIGINT sets): the wait for requests, hijacked connections
// and the lame duck ends at once, the request contexts are cancelled and the
// lifespan shutdown is skipped. It may be called at any time, any number of
// times.
func (s *Server) ForceExit() { s.forceOnce.Do(func() { close(s.force) }) }

func (s *Server) markStarted(addr net.Addr) {
	s.mu.Lock()
	s.addr = addr
	s.mu.Unlock()
	s.startOnce.Do(func() { close(s.started) })
}

// ShuttingDown returns a channel that is closed when the server begins to shut
// down gracefully, for a ctx that is (derived from) a request context of this
// package's server; it returns nil, which blocks for ever, for any other
// context.
//
// net/http does not track hijacked connections (WebSocket): Server.Shutdown
// neither closes them nor waits for them. The server does wait for the
// handler of a hijacked connection to return (uvicorn: it waits for the
// tasks), so such a handler has to watch ShuttingDown, say goodbye (a
// WebSocket close frame 1012) and return. A *fastapi.WebSocket needs none of
// that: the server keeps a registry of the connections that were accepted and
// closes each with 1012 (no reason, as uvicorn does) at that moment, so the
// handler sees a disconnect with code 1012 from its receive methods. It is closed after
// the lame duck, together with the listener, as uvicorn calls
// connection.shutdown() at that point. A handler that does not return before
// the graceful timeout has its request context cancelled
// (Config.TimeoutGracefulShutdown; with 0 it blocks the shutdown until a
// second SIGINT).
//
//	select {
//	case <-uvicorn.ShuttingDown(r.Context()):
//		// send the close frame, return
//	case msg := <-incoming:
//	}
func ShuttingDown(ctx context.Context) <-chan struct{} {
	if st, ok := ctx.Value(shutdownKey{}).(*shutdownState); ok {
		return st.ch
	}
	return nil
}

type shutdownKey struct{}

type shutdownState struct {
	ch   chan struct{}
	once sync.Once
}

func (s *shutdownState) begin() { s.once.Do(func() { close(s.ch) }) }

// ExitError carries uvicorn's process exit code (3 for a startup failure).
type ExitError struct {
	Code int
	Err  error
}

// Error implements error.
func (e *ExitError) Error() string { return e.Err.Error() }

// Unwrap returns the cause.
func (e *ExitError) Unwrap() error { return e.Err }
