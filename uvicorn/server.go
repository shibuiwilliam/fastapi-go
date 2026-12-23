package uvicorn

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"time"
)

// Lifespan is implemented by handlers with startup and shutdown hooks (ASGI
// lifespan). *fastapi.App implements it. With Config.Lifespan "auto" (the
// default) and "on", Startup runs before the listener accepts connections and
// Shutdown runs after in-flight requests have finished.
type Lifespan interface {
	Startup(ctx context.Context) error
	Shutdown(ctx context.Context) error
}

// Config is the server configuration (uvicorn: Config). The zero value of each
// field means uvicorn's default. Options that default to true in uvicorn are
// expressed as No* fields, named after the uvicorn CLI flags (--no-access-log,
// --no-proxy-headers, ...). See docs/reference/uvicorn.md for every option.
type Config struct {
	// Host to bind (default "127.0.0.1").
	Host string
	// Port to bind (default 8000).
	Port int
	// UDS binds a Unix domain socket instead of Host and Port.
	UDS string
	// FD serves an inherited file descriptor (0 means unset).
	FD int
	// Workers is the number of worker processes (default 1: no supervisor).
	Workers int

	// HTTP2 enables HTTP/2 (h2 over TLS, h2c in cleartext).
	HTTP2 bool

	// Lifespan is "auto" (default), "on" or "off".
	Lifespan string

	// LogLevel is "critical", "error", "warning", "info" (default), "debug"
	// or "trace".
	LogLevel string
	// NoAccessLog disables the access log (uvicorn: --no-access-log).
	NoAccessLog bool
	// NoProxyHeaders disables X-Forwarded-* handling (uvicorn:
	// --no-proxy-headers).
	NoProxyHeaders bool
	// ForwardedAllowIPs lists trusted proxies (default "127.0.0.1").
	ForwardedAllowIPs []string
	// NoServerHeader omits the Server header (uvicorn: --no-server-header).
	NoServerHeader bool
	// NoDateHeader omits the Date header (uvicorn: --no-date-header).
	NoDateHeader bool
	// Headers are default response headers (uvicorn: --header name:value).
	Headers [][2]string
	// RootPath is the ASGI root_path (uvicorn: --root-path).
	RootPath string

	// LimitConcurrency answers 503 above this many concurrent connections and
	// tasks (0: unlimited).
	LimitConcurrency int
	// LimitMaxRequests restarts a worker after this many requests (0: never).
	LimitMaxRequests int
	// Backlog is the listen backlog (default 2048).
	Backlog int

	// TimeoutKeepAlive closes idle keep-alive connections (default 5s).
	TimeoutKeepAlive time.Duration
	// TimeoutGracefulShutdown bounds the graceful shutdown (0: wait forever,
	// as uvicorn's None).
	TimeoutGracefulShutdown time.Duration

	// WSMaxSize is the maximum WebSocket message size (default 16 MiB).
	WSMaxSize int64
	// WSPingInterval is the WebSocket ping interval (default 20s; negative
	// disables).
	WSPingInterval time.Duration
	// WSPingTimeout is the WebSocket pong timeout (default 20s; negative
	// disables).
	WSPingTimeout time.Duration

	// SSLKeyfile and SSLCertfile enable TLS.
	SSLKeyfile  string
	SSLCertfile string

	// ReadHeaderTimeout bounds how long a client may take to send the
	// request headers (default 10s; negative disables). uvicorn has no such
	// option; it is a Go addition against slowloris (docs/compat.md).
	ReadHeaderTimeout time.Duration

	// Listener, when non-nil, is served instead of binding Host and Port
	// (the way to use an ephemeral port: Port 0 means the default 8000, not
	// "any port"). The server owns it and closes it on every exit path.
	Listener net.Listener
	// Signals, when non-nil, replaces the process signal handling of Run:
	// the first value starts the graceful shutdown, a second os.Interrupt
	// forces the exit (uvicorn: SIGINT / SIGTERM). Intended for tests.
	Signals <-chan os.Signal
	// LogWriter receives the server log (default os.Stderr, where uvicorn
	// writes its "uvicorn" and "uvicorn.error" loggers).
	LogWriter io.Writer
}

// Run serves h until SIGINT or SIGTERM and performs uvicorn's graceful shutdown.
// It calls h's Startup and Shutdown when h implements Lifespan, and h.Build()
// first when h has a Build() error method (*fastapi.App). A startup failure is
// returned as an *ExitError with Code 3.
//
// A second SIGINT during the shutdown forces the exit (uvicorn: force_exit).
//
// This is the minimal server of P2-14. Options of Config that are not
// implemented yet (Workers > 1, UDS, FD, HTTP2, SSL*, LimitConcurrency,
// LimitMaxRequests) make Run return an error; the others that are not
// implemented (NoAccessLog, proxy and header options, Backlog, WS*) are
// ignored until P8.
func Run(h http.Handler, cfg Config) error {
	_, err := run(h, cfg)
	return err
}

// Server is a server that can be embedded and controlled programmatically
// (uvicorn: Server). It does not install signal handlers.
type Server struct {
	h   http.Handler
	cfg Config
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
