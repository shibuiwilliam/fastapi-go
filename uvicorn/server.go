package uvicorn

import (
	"context"
	"net/http"
)

// Lifespan is implemented by handlers with startup and shutdown hooks (ASGI
// lifespan). *fastapi.App implements it. With Config.Lifespan "auto" (the
// default) and "on", Startup runs before the listener accepts connections and
// Shutdown runs after in-flight requests have finished.
type Lifespan interface {
	Startup(ctx context.Context) error
	Shutdown(ctx context.Context) error
}

// Run serves h until SIGINT or SIGTERM and performs uvicorn's graceful shutdown.
// It calls h's Startup and Shutdown when h implements Lifespan, and h.Build()
// first when h has a Build() error method (*fastapi.App). A startup failure is
// returned as an *ExitError with Code 3.
//
// A second SIGINT during the shutdown forces the exit (uvicorn: force_exit).
//
// The listener is the one that Config describes (Listener, FD, UDS,
// SystemdActivation, or Host and Port). TLS is on when SSLCertfile, SSLKeyfile
// or TLSConfigFactory is set (a bad certificate, key, CA or cipher list is a
// *ConfigError before the server listens); HTTP/2 is on with Config.HTTP2 or
// when the handler implements HTTP2Requirer. Options of Config that are not
// implemented yet (Workers > 1, LimitConcurrency, LimitMaxRequests, ...) make
// Run return an error; the others that are not implemented (NoAccessLog, proxy
// options, WS*) are ignored until they land.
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
// (uvicorn: Server). It does not install signal handlers.
type Server struct {
	h    http.Handler
	cfg  Config
	lenv *listenEnv // socket activation environment; nil is the process's (tests set it)
}

// NewServer returns a Server for h.
func NewServer(h http.Handler, cfg Config) *Server {
	return &Server{h: h, cfg: cfg}
}

// Serve runs the server until ctx is cancelled, then shuts down gracefully.
// Cancelling ctx is the equivalent of the first SIGINT / SIGTERM of Run.
func (s *Server) Serve(ctx context.Context) error {
	return s.serve(ctx, nil)
}

// ExitError carries uvicorn's process exit code (3 for a startup failure).
type ExitError struct {
	Code int
	Err  error
}

// Error implements error.
func (e *ExitError) Error() string { return e.Err.Error() }

// Unwrap returns the cause.
func (e *ExitError) Unwrap() error { return e.Err }
