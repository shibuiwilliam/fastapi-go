package uvicorn

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config is the server configuration (uvicorn: Config, and the options of the
// uvicorn command line). It has one field for every uvicorn option that means
// something to a Go server; docs/reference/uvicorn.md section 1 lists them all
// and the table in config_test.go checks the defaults against that list.
//
// # Zero value
//
// The zero value of every field is uvicorn's default, so Config{} is a valid
// configuration and a struct literal names only what it changes. DefaultConfig
// returns the same configuration with the defaults spelled out. Options that
// default to true in uvicorn are expressed as No* fields named after the
// "--no-..." flag (NoAccessLog, NoProxyHeaders, NoServerHeader, NoDateHeader,
// NoWSPerMessageDeflate).
//
// Where the zero value of a field collides with a value that uvicorn accepts,
// the field is built so that both stay expressible:
//
//   - Port: 0 means 8000. uvicorn's "--port 0" (an available port) is
//     EphemeralPort, an explicit field, so that Port: 8000 and Port: 0 stay
//     the obvious spellings. Ephemeral ports are also what Listener is for.
//   - FD is a *int: file descriptor 0 is meaningful (supervisord passes
//     "--fd 0") and cannot be the "unset" value.
//   - UseColors is a *bool: uvicorn distinguishes "auto" (None), true and false.
//   - Durations that are int seconds in uvicorn and where 0 is a real value
//     (TimeoutKeepAlive, TimeoutGracefulShutdown, LimitConnectionMaxAge,
//     TimeoutWorkerHealthcheck, ReloadDelay): the zero Duration is the
//     default, and any negative Duration means 0 seconds. For example
//     TimeoutKeepAlive: -1 closes a connection right after its response and
//     TimeoutGracefulShutdown: -1 does not wait for requests at all, while
//     TimeoutGracefulShutdown: 0 waits for ever (uvicorn: None).
//   - WSPingInterval and WSPingTimeout: 0 is the default (20s) and a negative
//     value disables the ping (uvicorn: None, which only the API can set).
//   - LimitConcurrency and LimitMaxRequests: 0 means unlimited (uvicorn: None).
//     uvicorn's literal 0 would answer 503 to everything or exit at once, which
//     nobody asks for.
//
// # Validation
//
// Validate checks a Config the way uvicorn's Config.__init__ and its click
// options do, with the same messages. Run, NewServer and ParseFlags callers
// get the errors without asking; Validate is for code that wants them earlier.
//
// # Not here
//
// Options that only make sense for a Python process are accepted by the command
// line (so that uvicorn command lines keep working) and have no field: --loop,
// --http, --interface, --app-dir, --factory, --reset-contextvars (docs/compat.md).
type Config struct {
	// Host to bind (uvicorn: --host; default "127.0.0.1"). A ":" in the host
	// selects IPv6.
	Host string
	// Port to bind (uvicorn: --port; default 8000). See EphemeralPort for
	// "--port 0".
	Port int
	// EphemeralPort binds any available port, as uvicorn does for "--port 0";
	// the port that was chosen is logged. Port must be 0.
	EphemeralPort bool
	// UDS binds a Unix domain socket instead of Host and Port (uvicorn:
	// --uds). Like uvicorn, FD wins over UDS and UDS wins over Host and Port;
	// none of this is an error. A stale socket file is replaced, the file gets
	// mode 0666 (an existing file keeps its mode) and is removed when the server
	// stops. Proxy headers are trusted over a Unix socket only with "*".
	UDS string
	// FD serves the inherited file descriptor (uvicorn: --fd, for example
	// "--fd 0" under supervisord). nil means not set. The server owns the
	// descriptor: it duplicates the socket and closes the original (except for
	// 0, 1 and 2), calls listen with Backlog and closes the socket when it stops.
	// The socket file of a Unix socket is not removed.
	FD *int
	// Backlog is the listen backlog (uvicorn: --backlog; default 2048). The
	// kernel caps it at its own limit (somaxconn), as it does for uvicorn.
	Backlog int
	// SystemdActivation serves the socket that systemd passes to the process
	// (sd_listen_fds(3): LISTEN_PID, LISTEN_FDS and LISTEN_FDNAMES, descriptor
	// 3). The unit must pass exactly one socket, and the unit's Backlog= is kept.
	// It replaces Host and Port, is an error together with UDS or FD, and is
	// programmatic only: with the command line, "--fd 3" does the same.
	// uvicorn has no such option.
	SystemdActivation bool

	// HTTP2 enables HTTP/2 (uvicorn: --http2, which needs "--http zttp"; here it
	// does not depend on another HTTP implementation being selected). Over TLS
	// the listener offers "h2" and "http/1.1" by ALPN; in cleartext it serves
	// HTTP/2 with prior knowledge (the client starts with the HTTP/2 connection
	// preface) next to HTTP/1.1. "Upgrade: h2c" is not supported, as in uvicorn.
	// Without it the server speaks HTTP/1.1 only, also over TLS. A handler that
	// implements HTTP2Requirer and returns true (gRPC) enables it too. The
	// stream limits are fixed (see http2.go).
	HTTP2 bool
	// WS selects the WebSocket implementation (uvicorn: --ws). "auto" (the
	// default) enables WebSockets; "none" disables the upgrade (the handler gets
	// the request without its Upgrade headers, as an ordinary request), and the
	// remaining uvicorn names ("websockets", "websockets-sansio", "wsproto")
	// are accepted for compatibility and all mean the Go implementation.
	WS string
	// Lifespan is "auto" (default), "on" or "off" (uvicorn: --lifespan).
	Lifespan string

	// WSMaxSize is the largest WebSocket message in bytes (uvicorn:
	// --ws-max-size; default 16777216).
	WSMaxSize int64
	// WSMaxQueue is the WebSocket message queue length (uvicorn:
	// --ws-max-queue; default 32).
	WSMaxQueue int
	// WSPingInterval is the WebSocket ping interval (uvicorn:
	// --ws-ping-interval; default 20s, negative disables).
	WSPingInterval time.Duration
	// WSPingTimeout is how long to wait for the pong (uvicorn:
	// --ws-ping-timeout; default 20s, negative disables).
	WSPingTimeout time.Duration
	// NoWSPerMessageDeflate turns permessage-deflate off (uvicorn:
	// --ws-per-message-deflate false).
	NoWSPerMessageDeflate bool
	// H11MaxIncompleteEventSize limits the bytes buffered for an incomplete
	// event such as the request headers (uvicorn: --h11-max-incomplete-event-size;
	// default: h11's 16 KiB, here net/http's 1 MiB when 0, which is also what
	// uvicorn's httptools implementation does in practice). It is
	// http.Server.MaxHeaderBytes, so a request line and headers that exceed it
	// (plus net/http's 4 KiB of slack) are answered with 431 where h11 answers 400.
	H11MaxIncompleteEventSize int
	// LimitConcurrency answers 503 "Service Unavailable" (text/plain, and
	// "Connection: close" over HTTP/1.1) to a request that arrives while this
	// many requests are being handled (uvicorn: --limit-concurrency; 0 is
	// unlimited). Requests are counted, an HTTP/1.1 request or an HTTP/2
	// stream, until their handler returns (a hijacked connection's handler
	// included). A request that asks for a WebSocket upgrade is counted and
	// refused like any other; uvicorn lets it through, but two request headers
	// would then be enough for any client to get round the limit (the WebSocket
	// implementation, P9-04, may revisit this). uvicorn
	// counts connections, idle keep-alive ones too, and refuses when the
	// count reaches the limit including the request itself, so it serves
	// at most N-1 connections; here N requests are served (docs/compat.md).
	LimitConcurrency int
	// LimitMaxRequests shuts the server down gracefully after this many
	// responses, logging "Maximum request limit of N exceeded. Terminating
	// process." (uvicorn: --limit-max-requests; 0 is unlimited). Serve returns
	// nil, so Main exits with 0 and a supervisor restarts the process.
	LimitMaxRequests int
	// LimitMaxRequestsJitter adds a random 0..jitter to LimitMaxRequests, once
	// per server (uvicorn: --limit-max-requests-jitter; default 0).
	LimitMaxRequestsJitter int
	// LimitConnectionMaxAge closes a connection after the response to the
	// first request that arrives once the connection is this old, minus up to
	// 10% jitter (uvicorn: --limit-connection-max-age; 0 is unlimited, a
	// negative value means 0 seconds). An idle connection is not closed for
	// its age. HTTP/1.1: that response carries "Connection: close". HTTP/2:
	// the response carries it too, which net/http turns into a GOAWAY once
	// the connection's streams have finished; uvicorn announces the GOAWAY
	// before the response, with a final one after it (docs/compat.md).
	LimitConnectionMaxAge time.Duration

	// TimeoutKeepAlive closes idle keep-alive connections (uvicorn:
	// --timeout-keep-alive; default 5s, negative means 0s).
	TimeoutKeepAlive time.Duration
	// TimeoutGracefulShutdown bounds the graceful shutdown (uvicorn:
	// --timeout-graceful-shutdown; 0 waits for ever, uvicorn's None, and a
	// negative value means 0s): the wait for the requests in flight and for
	// the handlers of hijacked connections. When it ends, the request contexts
	// are cancelled, "Cancel N running task(s), timeout graceful shutdown
	// exceeded" is logged, and the connections that net/http tracks are closed.
	//
	// Warning: with 0 the shutdown waits for ever for a handler of a hijacked
	// connection (WebSocket, which net/http does not track) that neither
	// returns nor watches ShuttingDown; only a second SIGINT (or
	// Server.ForceExit) then ends it. Set a timeout in production.
	TimeoutGracefulShutdown time.Duration
	// TimeoutLameDuck keeps accepting connections for this long at shutdown
	// while each one closes after its next response (uvicorn:
	// --timeout-lame-duck; default 0, which is off). Every response in the
	// period has Connection: close (HTTP/2: a GOAWAY), so that a load balancer
	// that has not noticed the shutdown yet moves its connections away. Unlike
	// uvicorn, idle keep-alive connections are not retired at a random time
	// within half of the period: they stay until their next request or the
	// keep-alive timeout. A second SIGINT ends the period.
	TimeoutLameDuck time.Duration
	// TimeoutWorkerHealthcheck is how long a worker may take to answer the
	// supervisor's ping (uvicorn: --timeout-worker-healthcheck; default 5s).
	TimeoutWorkerHealthcheck time.Duration
	// TimeoutNotify is the heartbeat interval of CallbackNotify (uvicorn:
	// timeout_notify; default 30s). Programmatic only.
	TimeoutNotify time.Duration
	// CallbackNotify, when non-nil, is called every TimeoutNotify while the
	// server runs (uvicorn: callback_notify, the gunicorn heartbeat).
	// Programmatic only.
	CallbackNotify func(ctx context.Context) error

	// LogConfig is the path of a logging configuration file (uvicorn:
	// --log-config). Empty is the default configuration.
	LogConfig string
	// LogLevel is "critical", "error", "warning", "info", "debug" or "trace"
	// (uvicorn: --log-level; default "info"). The names are case-insensitive
	// here, as they are in uvicorn's API.
	LogLevel string
	// NoAccessLog disables the access log (uvicorn: --no-access-log).
	NoAccessLog bool
	// UseColors forces colored logs on or off (uvicorn: --use-colors /
	// --no-use-colors). nil colors when the output is a terminal.
	UseColors *bool

	// NoProxyHeaders disables X-Forwarded-For and X-Forwarded-Proto handling
	// (uvicorn: --no-proxy-headers).
	NoProxyHeaders bool
	// ForwardedAllowIPs lists the proxies that may set the headers (uvicorn:
	// --forwarded-allow-ips): IP addresses, CIDR networks and literals such as
	// UNIX socket paths. "*" as the only element trusts everything. nil means
	// $FORWARDED_ALLOW_IPS, then "127.0.0.1" and "::1".
	ForwardedAllowIPs []string
	// RootPath is the root_path of an application mounted below a URL prefix
	// (uvicorn: --root-path).
	RootPath string
	// NoServerHeader omits the default "Server: fastapi-go" (uvicorn:
	// --no-server-header, whose default header is "server: uvicorn"). A Server
	// header named in Headers replaces the default and is kept either way.
	NoServerHeader bool
	// NoDateHeader omits the Date header (uvicorn: --no-date-header).
	NoDateHeader bool
	// Headers are extra default response headers (uvicorn: --header
	// Name:Value), added to every response. Unlike uvicorn, which sends them
	// next to the app's own, a header that the handler sets itself (Server and
	// Date included) wins and is not duplicated.
	Headers [][2]string

	// SSLKeyfile and SSLCertfile enable TLS (uvicorn: --ssl-keyfile,
	// --ssl-certfile): PEM files, the certificate chain with the leaf first. The
	// key may be in SSLCertfile, so SSLCertfile alone is enough; SSLKeyfile
	// without SSLCertfile is an error. Files that cannot be read or parsed, or a
	// key that does not match the certificate, stop the server at startup with a
	// *ConfigError naming the option. The files are read once: there is no
	// reload of a renewed certificate. Any other SSL* option (SSLKeyfilePassword,
	// SSLVersion, SSLCertReqs, SSLCACerts, SSLCiphers) without a certificate or
	// key file is an error (Validate), where uvicorn ignores it and serves
	// cleartext; TLSConfigFactory counts as TLS being on.
	SSLKeyfile  string
	SSLCertfile string
	// SSLKeyfilePassword decrypts SSLKeyfile (uvicorn: --ssl-keyfile-password).
	// Supported: PKCS#8 "ENCRYPTED PRIVATE KEY" with PBES2/PBKDF2 (AES-CBC or
	// 3DES-CBC; what "openssl pkcs8 -topk8" and Python's cryptography write) and
	// the traditional PEM encryption ("Proc-Type: 4,ENCRYPTED"). Not supported,
	// with an error: scrypt and the PKCS#12 PBES1 algorithms. An encrypted key
	// without the password is an error here, where OpenSSL would prompt on the
	// terminal. The password stays in this Config, and the decrypted key in the
	// served *tls.Config, for the life of the process (they are not wiped).
	SSLKeyfilePassword string
	// SSLVersion is a Python ssl.PROTOCOL_* number (uvicorn: --ssl-version;
	// default 17, PROTOCOL_TLS_SERVER, which is 0 here). 2 (PROTOCOL_TLS) and 17
	// negotiate TLS 1.2 or later. 3, 4 and 5 are the version-specific methods
	// PROTOCOL_TLSv1, _1 and _2: exactly TLS 1.0, 1.1 and 1.2, as in Python.
	// 16 (PROTOCOL_TLS_CLIENT) is a client context: in Python it cannot serve (it
	// refuses CERT_NONE, and fails every handshake with the other modes), so it is
	// a startup error here. 3 and 4 (TLS 1.0 and 1.1) are accepted for uvicorn
	// compatibility and logged as a warning.
	SSLVersion int
	// SSLCertReqs is a Python ssl.CERT_* number (uvicorn: --ssl-cert-reqs):
	// 0 none (default: no client certificate is asked for), 1 optional (verified
	// when the client sends one), 2 required. Client certificates are verified
	// against SSLCACerts only: without it nothing is trusted, as for a Python
	// server context that loaded no CA.
	SSLCertReqs int
	// SSLCACerts is the client CA bundle (uvicorn: --ssl-ca-certs).
	SSLCACerts string
	// SSLCiphers is an OpenSSL cipher list (uvicorn: --ssl-ciphers). Aliases,
	// "!", "-", "+" and "A+B" follow ciphers(1); the TLS 1.2 suites that crypto/tls
	// implements can be selected, other names are ignored with a warning and a
	// list that selects none is an error. Go cannot configure TLS 1.3 suites, and
	// ignores the order of the list. Empty is Go's default list.
	SSLCiphers string
	// TLSConfigFactory builds the *tls.Config itself (uvicorn:
	// ssl_context_factory). def builds the one the SSL* options describe and
	// fails when SSLCertfile is not set. The result is served as returned, except
	// that net/http adds the ALPN protocols. Programmatic only.
	TLSConfigFactory func(cfg *Config, def func() (*tls.Config, error)) (*tls.Config, error)

	// Reload restarts the server when files change (uvicorn: --reload). A
	// compiled Go program cannot reload itself, so with Reload Run and Main make the
	// process a reloader: it binds the listeners, runs the program again as a child that
	// serves them, and when a watched file changes builds the program with "go build ."
	// and replaces the child (see Reload to build another way). The listening sockets
	// stay with the reloader, so connections made meanwhile are not refused. Workers is
	// ignored. Unix only. This is what "fastapi-go dev" uses; it is for development.
	Reload bool
	// ReloadDirs, ReloadIncludes and ReloadExcludes (uvicorn: --reload-dir,
	// --reload-include, --reload-exclude) choose what to watch. The directories
	// are the working directory by default. The default includes are *.go, go.mod,
	// go.sum and go.work (uvicorn: *.py), and the default excludes are .*, *_test.go,
	// .sw.* and ~*. The patterns are fnmatch patterns matched like Python's
	// Path.match; one that names a directory (or a glob that matches directories)
	// adds it to the watched directories, or to the skipped ones for ReloadExcludes.
	// Hidden directories and node_modules are not walked.
	ReloadDirs     []string
	ReloadIncludes []string
	ReloadExcludes []string
	// ReloadDelay is the time between checks (uvicorn: --reload-delay; default
	// 250ms, negative means 0s, which is polled every 10ms). The files are
	// compared by modification time and size, and a change is acted on once a
	// check finds nothing more.
	ReloadDelay time.Duration
	// Workers is the number of worker processes (uvicorn: --workers). 0 means
	// $WEB_CONCURRENCY, then 1. With more than one, Run and Main make the process a
	// supervisor (uvicorn: Multiprocess): it binds the socket, starts the workers by
	// running this program again with the same arguments and environment (the workers
	// call Run or Main as the parent did, and serve the inherited sockets), keeps them
	// alive, and handles SIGHUP (rolling restart), SIGTTIN and SIGTTOU (one more or
	// fewer). It needs the program to be started from its main and Config that
	// does not hold a listener the program made (Listener), is not supported on
	// Windows, and is not available through Server. See supervisor_unix.go.
	Workers int
	// EnvFile is a dotenv file loaded into the process environment before the
	// server starts (uvicorn: --env-file). Variables that are already set are
	// kept. A missing file is ignored.
	EnvFile string

	// ReadHeaderTimeout bounds how long a client may take to send the request
	// headers, counted from the accept of a new connection or from the first
	// byte of the next request of a kept-alive one (default 10s; negative
	// disables). uvicorn has no such option and waits for ever; it is a Go
	// addition against slowloris (docs/compat.md).
	ReadHeaderTimeout time.Duration

	// Listener, when non-nil, is served instead of creating one from Host and
	// Port, UDS, FD or SystemdActivation, which are then ignored. The server
	// owns it and closes it on every exit path.
	Listener net.Listener
	// Signals, when non-nil, replaces the process signal handling of Run: the
	// first value starts the graceful shutdown, a later os.Interrupt forces
	// the exit (uvicorn: SIGINT / SIGTERM; any other later value does
	// nothing). Intended for tests.
	Signals <-chan os.Signal
	// LogWriter receives the server log (default os.Stderr, where uvicorn
	// writes its "uvicorn" and "uvicorn.error" loggers): what a --log-config
	// file calls ext://sys.stderr.
	LogWriter io.Writer
	// AccessLogWriter receives the access log (default os.Stdout, where
	// uvicorn's "uvicorn.access" handler writes): what a --log-config file
	// calls ext://sys.stdout. Go addition: uvicorn has no such option because
	// Python code can swap sys.stdout.
	// Writes are synchronous and serialised per destination (a writer that
	// LogWriter or a log configuration also uses shares one lock): the access
	// log is written from the request's goroutine, so a slow writer slows the
	// requests down. Give it a buffered or asynchronous writer if that matters,
	// or turn the access log off (NoAccessLog).
	AccessLogWriter io.Writer

	// logLevelSet records that LogLevel was given (it is filled in with its
	// default by prepare): only then does it override the levels of a
	// --log-config file, as --log-level does in uvicorn.
	logLevelSet bool
	// forwardedText is the comma separated text that ForwardedAllowIPs was split
	// from (--forwarded-allow-ips, $FORWARDED_ALLOW_IPS). Only the whole text "*"
	// trusts every peer; " * " splits to the same list ["*"] and must not
	// (see trustedPeers).
	forwardedText string
}

// Defaults of the options that are not zero (docs/reference/uvicorn.md section 1).
const (
	defaultHost                     = "127.0.0.1"
	defaultPort                     = 8000
	defaultBacklog                  = 2048
	defaultWSMaxSize                = 16 * 1024 * 1024
	defaultWSMaxQueue               = 32
	defaultWSPing                   = 20 * time.Second
	defaultKeepAlive                = 5 * time.Second
	defaultNotify                   = 30 * time.Second
	defaultWorkerHealthcheck        = 5 * time.Second
	defaultReloadDelay              = 250 * time.Millisecond
	defaultReadHeaderTimeout        = 10 * time.Second
	defaultSSLVersion               = 17 // ssl.PROTOCOL_TLS_SERVER
	exitStartupFailure              = 3  // uvicorn: STARTUP_FAILURE
	exitListenerFailure             = 1  // the listener failed while serving
	defaultForwardedAllowIPsLiteral = "127.0.0.1,::1"
)

// DefaultConfig returns the configuration that a zero Config stands for, with
// every default spelled out. Reading it is the way to see the effective values;
// DefaultConfig().Validate() is always nil.
func DefaultConfig() Config {
	return Config{
		Host:                     defaultHost,
		Port:                     defaultPort,
		Backlog:                  defaultBacklog,
		WS:                       "auto",
		Lifespan:                 "auto",
		WSMaxSize:                defaultWSMaxSize,
		WSMaxQueue:               defaultWSMaxQueue,
		WSPingInterval:           defaultWSPing,
		WSPingTimeout:            defaultWSPing,
		TimeoutKeepAlive:         defaultKeepAlive,
		TimeoutWorkerHealthcheck: defaultWorkerHealthcheck,
		TimeoutNotify:            defaultNotify,
		LogLevel:                 "info",
		ForwardedAllowIPs:        splitForwardedAllowIPs(defaultForwardedAllowIPsLiteral),
		forwardedText:            defaultForwardedAllowIPsLiteral,
		SSLVersion:               defaultSSLVersion,
		ReloadDelay:              defaultReloadDelay,
		Workers:                  1,
		ReadHeaderTimeout:        defaultReadHeaderTimeout,
	}
}

// ConfigError is a configuration problem, worded like the click error of the
// same option in uvicorn ("Invalid value for '--port': ...").
type ConfigError struct {
	// Option is the command-line flag, for example "--port". Empty for a
	// problem that is not about one option.
	Option string
	// Msg is the problem.
	Msg string

	// noUsage marks the errors that click raises from its parser without a
	// context, which it prints without the usage block.
	noUsage bool
}

// Error implements error.
func (e *ConfigError) Error() string {
	if e.Option == "" {
		return e.Msg
	}
	return fmt.Sprintf("Invalid value for '%s': %s", e.Option, e.Msg)
}

func badRange(opt string, n int64, rng string) error {
	return &ConfigError{Option: opt, Msg: fmt.Sprintf("%d is not in the range %s.", n, rng)}
}

func notOneOf(opt, got string, choices []string) error {
	q := make([]string, len(choices))
	for i, c := range choices {
		q[i] = "'" + c + "'"
	}
	return &ConfigError{Option: opt, Msg: fmt.Sprintf("'%s' is not one of %s.", got, strings.Join(q, ", "))}
}

var (
	logLevelNames  = []string{"critical", "error", "warning", "info", "debug", "trace"}
	lifespanNames  = []string{"auto", "on", "off"}
	wsNames        = []string{"auto", "none", "websockets", "websockets-sansio", "wsproto"}
	interfaceNames = []string{"auto", "asgi3", "wsgi"}
)

// sslProtocols are the ssl.PROTOCOL_* values that ssl.SSLContext accepts for a
// server: PROTOCOL_TLS (2), PROTOCOL_TLSv1 (3), PROTOCOL_TLSv1_1 (4),
// PROTOCOL_TLSv1_2 (5), PROTOCOL_TLS_CLIENT (16), PROTOCOL_TLS_SERVER (17).
var sslProtocols = map[int]bool{2: true, 3: true, 4: true, 5: true, 16: true, 17: true}

// Validate checks c the way uvicorn's Config.__init__ and its click options
// do, with their messages, and returns the first problem as a *ConfigError. It
// does not touch the file system or the environment: files named by the SSL*
// options are opened when the server starts.
//
// A Config that does not pass is rejected by Run, NewServer's Serve and Main
// (as a usage error, exit code 2) before anything is started.
func (c Config) Validate() error {
	if c.Port < 0 || c.Port > 65535 {
		return badRange("--port", int64(c.Port), "0<=x<=65535")
	}
	if c.EphemeralPort && c.Port != 0 {
		return &ConfigError{Option: "--port", Msg: "EphemeralPort and Port are mutually exclusive."}
	}
	if c.FD != nil && *c.FD < 0 {
		return &ConfigError{Option: "--fd", Msg: fmt.Sprintf("%d is not a valid file descriptor.", *c.FD)}
	}
	if c.Backlog < 0 {
		return badRange("--backlog", int64(c.Backlog), "x>=0")
	}
	if c.SystemdActivation && (c.UDS != "" || c.FD != nil) {
		return &ConfigError{Msg: "SystemdActivation cannot be combined with UDS or FD: the socket comes from only one of them."}
	}
	if c.Lifespan != "" && !contains(lifespanNames, c.Lifespan) {
		return notOneOf("--lifespan", c.Lifespan, lifespanNames)
	}
	if c.WS != "" && !contains(wsNames, c.WS) {
		return notOneOf("--ws", c.WS, wsNames)
	}
	if c.LogLevel != "" && !contains(logLevelNames, strings.ToLower(c.LogLevel)) {
		return notOneOf("--log-level", c.LogLevel, logLevelNames)
	}
	if c.Workers < 0 {
		return badRange("--workers", int64(c.Workers), "x>=1")
	}
	if c.LimitConcurrency < 0 {
		return badRange("--limit-concurrency", int64(c.LimitConcurrency), "x>=0")
	}
	if c.LimitMaxRequests < 0 {
		return badRange("--limit-max-requests", int64(c.LimitMaxRequests), "x>=0")
	}
	if c.LimitMaxRequestsJitter < 0 {
		return badRange("--limit-max-requests-jitter", int64(c.LimitMaxRequestsJitter), "x>=0")
	}
	if c.TimeoutLameDuck < 0 {
		return badRange("--timeout-lame-duck", int64(c.TimeoutLameDuck/time.Second), "x>=0")
	}
	if c.H11MaxIncompleteEventSize < 0 {
		return badRange("--h11-max-incomplete-event-size", int64(c.H11MaxIncompleteEventSize), "x>=0")
	}
	if c.SSLKeyfile != "" && c.SSLCertfile == "" && c.TLSConfigFactory == nil {
		return &ConfigError{Option: "--ssl-certfile", Msg: "--ssl-certfile is required with --ssl-keyfile."}
	}
	if c.SSLVersion != 0 && !sslProtocols[c.SSLVersion] {
		return &ConfigError{Option: "--ssl-version", Msg: fmt.Sprintf("invalid or unsupported protocol version %d.", c.SSLVersion)}
	}
	if c.SSLCertReqs < 0 || c.SSLCertReqs > 2 {
		return &ConfigError{Option: "--ssl-cert-reqs", Msg: fmt.Sprintf("%d is not a valid VerifyMode.", c.SSLCertReqs)}
	}
	if !c.tlsEnabled() {
		// uvicorn's is_ssl is false without a key or certificate file, so these
		// options would be ignored and the server would listen in cleartext, where
		// the caller expected TLS (client certificates, a CA, ciphers).
		for _, o := range []struct {
			set  bool
			name string
		}{
			{c.SSLKeyfilePassword != "", "--ssl-keyfile-password"},
			{c.SSLVersion != 0 && c.SSLVersion != defaultSSLVersion, "--ssl-version"},
			{c.SSLCertReqs != 0, "--ssl-cert-reqs"},
			{c.SSLCACerts != "", "--ssl-ca-certs"},
			{c.SSLCiphers != "", "--ssl-ciphers"},
		} {
			if o.set {
				return &ConfigError{Option: o.name, Msg: "--ssl-certfile (or --ssl-keyfile) is required with " + o.name +
					": without it the server would listen without TLS and ignore the option."}
			}
		}
	}
	for _, h := range c.Headers {
		if h[0] != "" && !isHeaderToken(h[0]) {
			return &ConfigError{Option: "--header", Msg: fmt.Sprintf("header name %q is not a valid HTTP token.", h[0])}
		}
		if strings.ContainsAny(h[1], "\r\n\x00") {
			return &ConfigError{Option: "--header", Msg: fmt.Sprintf("header value of %q contains a CR, LF or NUL.", h[0])}
		}
		if h[0] == "" {
			return &ConfigError{Option: "--header", Msg: fmt.Sprintf("Expected 'Name:Value' format, got '%s:%s'.", h[0], h[1])}
		}
		for i, part := range h {
			if !isLatin1(part) {
				what := "name"
				if i == 1 {
					what = "value"
				}
				return &ConfigError{Option: "--header", Msg: fmt.Sprintf("header %s of %q cannot be encoded as latin-1.", what, h[0])}
			}
		}
	}
	return nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// isHeaderToken reports whether s is an RFC 9110 token, the only thing that a
// header field name may be (net/http would drop or mangle anything else when
// it writes the response, so it is refused at startup).
func isHeaderToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0:
		default:
			return false
		}
	}
	return true
}

func isLatin1(s string) bool {
	for _, r := range s {
		if r > 0xFF {
			return false
		}
	}
	return true
}

// warnings returns the messages that uvicorn logs at WARNING level when it
// builds a Config.
func (c Config) warnings() []string {
	var w []string
	if (len(c.ReloadDirs) > 0 || len(c.ReloadIncludes) > 0 || len(c.ReloadExcludes) > 0) && !c.Reload {
		w = append(w, "Current configuration will not reload as not all conditions are met, please refer to documentation.")
	}
	if c.Reload && c.Workers > 1 {
		w = append(w, `"workers" flag is ignored when reloading is enabled.`)
	}
	return w
}

// logLine is a message that prepare wants logged once the logger exists.
type logLine struct {
	level int
	msg   string
}

// envAccess is the environment that Config reads and the env file writes.
type envAccess struct {
	lookup func(string) (string, bool)
	set    func(key, value string)
}

func osEnv() envAccess {
	return envAccess{
		lookup: os.LookupEnv,
		set:    func(k, v string) { _ = os.Setenv(k, v) },
	}
}

// prepare is what uvicorn's Config.__init__ does with its arguments: it loads
// the env file, reads WEB_CONCURRENCY and FORWARDED_ALLOW_IPS from the
// environment, validates, and fills in the defaults. It returns the Config
// with every default spelled out, the numeric log level, and the messages to
// log.
func (c Config) prepare(env envAccess) (Config, int, []logLine, error) {
	var logs []logLine
	if c.EnvFile != "" {
		logs = append(logs, logLine{levelInfo, fmt.Sprintf("Loading environment from '%s'", c.EnvFile)})
		if _, err := loadEnvFile(c.EnvFile, env); err != nil {
			return c, 0, nil, err
		}
	}
	if c.Workers == 0 {
		c.Workers = 1
		if v, ok := env.lookup("WEB_CONCURRENCY"); ok && v != "" {
			n, err := strconv.Atoi(strings.TrimSpace(v))
			if err != nil {
				return c, 0, nil, fmt.Errorf("WEB_CONCURRENCY must be an integer, got %q", v)
			}
			c.Workers = n
		}
	}
	if c.ForwardedAllowIPs == nil {
		v, ok := env.lookup("FORWARDED_ALLOW_IPS")
		if !ok {
			v = defaultForwardedAllowIPsLiteral
		}
		c.ForwardedAllowIPs = splitForwardedAllowIPs(v)
		c.forwardedText = v
	}
	if err := c.Validate(); err != nil {
		return c, 0, nil, err
	}

	d := DefaultConfig()
	if c.Host == "" {
		c.Host = d.Host
	}
	if c.Port == 0 && !c.EphemeralPort {
		c.Port = d.Port
	}
	if c.Backlog == 0 {
		c.Backlog = d.Backlog
	}
	if c.WS == "" {
		c.WS = d.WS
	}
	if c.Lifespan == "" {
		c.Lifespan = d.Lifespan
	}
	if c.WSMaxSize == 0 {
		c.WSMaxSize = d.WSMaxSize
	}
	if c.WSMaxQueue == 0 {
		c.WSMaxQueue = d.WSMaxQueue
	}
	if c.WSPingInterval == 0 {
		c.WSPingInterval = d.WSPingInterval
	}
	if c.WSPingTimeout == 0 {
		c.WSPingTimeout = d.WSPingTimeout
	}
	if c.TimeoutKeepAlive == 0 {
		c.TimeoutKeepAlive = d.TimeoutKeepAlive
	}
	if c.TimeoutWorkerHealthcheck == 0 {
		c.TimeoutWorkerHealthcheck = d.TimeoutWorkerHealthcheck
	}
	if c.TimeoutNotify == 0 {
		c.TimeoutNotify = d.TimeoutNotify
	}
	if c.SSLVersion == 0 {
		c.SSLVersion = d.SSLVersion
	}
	if c.ReloadDelay == 0 {
		c.ReloadDelay = d.ReloadDelay
	}
	if c.ReadHeaderTimeout == 0 {
		c.ReadHeaderTimeout = d.ReadHeaderTimeout
	}
	c.logLevelSet = c.LogLevel != ""
	if c.LogLevel == "" {
		c.LogLevel = d.LogLevel
	}
	c.LogLevel = strings.ToLower(c.LogLevel)
	for _, w := range c.warnings() {
		logs = append(logs, logLine{levelWarning, w})
	}
	return c, logLevels[c.LogLevel], logs, nil
}
