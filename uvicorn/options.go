package uvicorn

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// optKind is how an option takes its value, named after the click types of
// uvicorn's main.py.
type optKind int

const (
	kText    optKind = iota // --opt TEXT
	kInt                    // --opt INTEGER
	kFloat                  // --opt FLOAT
	kBool                   // --opt BOOLEAN
	kFlag                   // --opt (is_flag)
	kToggle                 // --opt / --no-opt
	kChoice                 // --opt [a|b|c]
	kPath                   // --opt PATH (must exist)
	kRange                  // --opt INTEGER RANGE (min=0)
	kHeader                 // --header Name:Value
	kHelp                   // --help
	kVersion                // --version
)

// optValue is a converted option value; the field that is set depends on the
// option's kind.
type optValue struct {
	s string
	n int
	f float64
	b bool
}

// option is one command-line option of uvicorn (main.py, in its order). The
// table below is also the single source of the --help text and of the
// UVICORN_* environment variables.
type option struct {
	flag    string // primary name, "--host"
	neg     string // the "--no-..." name of a kToggle
	param   string // click parameter name; the variable is UVICORN_<PARAM>
	kind    optKind
	metavar string // overrides the metavar of the kind
	help    string
	// goHelp replaces help in this package's --help where uvicorn's text names the Python
	// implementation (*.py, watchfiles, OpenSSL). The test compares help with uvicorn's.
	goHelp  string
	def     string // shown as "[default: ...]"; empty when uvicorn shows none
	choices []string
	multi   bool
	// apply stores the converted value in c. nil for options that Go accepts
	// and ignores because they only exist for the Python implementation.
	apply func(c *Config, v optValue) error
}

// envName is the environment variable of the option (click's
// auto_envvar_prefix="UVICORN": the parameter name, upper-cased).
func (o *option) envName() string { return "UVICORN_" + strings.ToUpper(o.param) }

func (o *option) takesValue() bool {
	switch o.kind {
	case kFlag, kToggle, kHelp, kVersion:
		return false
	}
	return true
}

// secondsOption converts the integer seconds of an option whose 0 is a real
// value to a Duration under the convention of Config: a negative Duration is 0
// seconds, because the zero Duration means the default.
func secondsOption(n int) time.Duration {
	if n <= 0 {
		return -1
	}
	return time.Duration(n) * time.Second
}

func floatSecondsOption(f float64) time.Duration {
	if f <= 0 {
		return -1
	}
	return time.Duration(f * float64(time.Second))
}

func set[T any](dst func(*Config) *T, conv func(optValue) T) func(*Config, optValue) error {
	return func(c *Config, v optValue) error {
		*dst(c) = conv(v)
		return nil
	}
}

func str(v optValue) string  { return v.s }
func num(v optValue) int     { return v.n }
func flagOn(v optValue) bool { return v.b }
func flagOff(v optValue) bool {
	return !v.b
}

func allOptions() []*option { return optionTable }

var optionTable = []*option{
	{flag: "--host", param: "host", kind: kText, def: "127.0.0.1", help: "Bind socket to this host.",
		apply: set(func(c *Config) *string { return &c.Host }, str)},
	{flag: "--port", param: "port", kind: kInt, def: "8000", help: "Bind socket to this port. If 0, an available port will be picked.",
		apply: func(c *Config, v optValue) error {
			c.Port, c.EphemeralPort = v.n, v.n == 0
			return nil
		}},
	{flag: "--uds", param: "uds", kind: kText, help: "Bind to a UNIX domain socket.",
		apply: set(func(c *Config) *string { return &c.UDS }, str)},
	{flag: "--fd", param: "fd", kind: kInt, help: "Bind to socket from this file descriptor.",
		apply: func(c *Config, v optValue) error {
			n := v.n
			c.FD = &n
			return nil
		}},
	{flag: "--reload", param: "reload", kind: kFlag, help: "Enable auto-reload.",
		apply: set(func(c *Config) *bool { return &c.Reload }, flagOn)},
	{flag: "--reload-dir", param: "reload_dirs", kind: kPath, multi: true,
		help: "Set reload directories explicitly, instead of using the current working directory.",
		apply: func(c *Config, v optValue) error {
			c.ReloadDirs = append(c.ReloadDirs, v.s)
			return nil
		}},
	{flag: "--reload-include", param: "reload_includes", kind: kText, multi: true,
		help: "Set glob patterns to include while watching for files. Includes '*.py' " +
			"by default; these defaults can be overridden with `--reload-exclude`. " +
			"This option has no effect unless watchfiles is installed.",
		goHelp: "Set glob patterns to include while watching for files. Includes '*.go', " +
			"'go.mod', 'go.sum' and 'go.work' by default; these defaults can be overridden " +
			"with `--reload-exclude`.",
		apply: func(c *Config, v optValue) error {
			c.ReloadIncludes = append(c.ReloadIncludes, v.s)
			return nil
		}},
	{flag: "--reload-exclude", param: "reload_excludes", kind: kText, multi: true,
		help: "Set glob patterns to exclude while watching for files. Includes " +
			"'.*, .py[cod], .sw.*, ~*' by default; these defaults can be overridden " +
			"with `--reload-include`. This option has no effect unless watchfiles is " +
			"installed.",
		goHelp: "Set glob patterns to exclude while watching for files. Includes " +
			"'.*', '*_test.go', '.sw.*' and '~*' by default; these defaults can be overridden " +
			"with `--reload-include`.",
		apply: func(c *Config, v optValue) error {
			c.ReloadExcludes = append(c.ReloadExcludes, v.s)
			return nil
		}},
	{flag: "--reload-delay", param: "reload_delay", kind: kFloat, def: "0.25",
		help: "Delay between previous and next check if application needs to be. Defaults to 0.25s.",
		apply: func(c *Config, v optValue) error {
			c.ReloadDelay = floatSecondsOption(v.f)
			return nil
		}},
	{flag: "--workers", param: "workers", kind: kInt,
		help: "Number of worker processes. Defaults to the $WEB_CONCURRENCY environment" +
			" variable if available, or 1. Not valid with --reload.",
		apply: func(c *Config, v optValue) error {
			c.Workers = v.n
			if v.n == 0 {
				c.Workers = 1 // uvicorn: workers or 1
			}
			return nil
		}},
	{flag: "--loop", param: "loop", kind: kText, metavar: "[auto|asyncio|uvloop|zuvloop]", def: "auto",
		help: "Event loop factory implementation."},
	{flag: "--http", param: "http", kind: kText, metavar: "[auto|h11|httptools|zttp]", def: "auto",
		help: "HTTP protocol implementation."},
	{flag: "--http2", param: "http2", kind: kFlag, help: "Enable HTTP/2 support. Requires --http zttp.",
		apply: set(func(c *Config) *bool { return &c.HTTP2 }, flagOn)},
	{flag: "--ws", param: "ws", kind: kText, metavar: "[auto|websockets|websockets-sansio|wsproto]", def: "auto",
		help:  "WebSocket protocol implementation.",
		apply: set(func(c *Config) *string { return &c.WS }, str)},
	{flag: "--ws-max-size", param: "ws_max_size", kind: kInt, def: "16777216", help: "WebSocket max size message in bytes",
		apply: func(c *Config, v optValue) error {
			c.WSMaxSize = int64(v.n)
			return nil
		}},
	{flag: "--ws-max-queue", param: "ws_max_queue", kind: kInt, def: "32", help: "The maximum length of the WebSocket message queue.",
		apply: set(func(c *Config) *int { return &c.WSMaxQueue }, num)},
	{flag: "--ws-ping-interval", param: "ws_ping_interval", kind: kFloat, def: "20.0", help: "WebSocket ping interval in seconds.",
		apply: func(c *Config, v optValue) error {
			c.WSPingInterval = floatSecondsOption(v.f)
			return nil
		}},
	{flag: "--ws-ping-timeout", param: "ws_ping_timeout", kind: kFloat, def: "20.0", help: "WebSocket ping timeout in seconds.",
		apply: func(c *Config, v optValue) error {
			c.WSPingTimeout = floatSecondsOption(v.f)
			return nil
		}},
	{flag: "--ws-per-message-deflate", param: "ws_per_message_deflate", kind: kBool, def: "True",
		help:  "WebSocket per-message-deflate compression",
		apply: set(func(c *Config) *bool { return &c.NoWSPerMessageDeflate }, flagOff)},
	{flag: "--lifespan", param: "lifespan", kind: kChoice, choices: lifespanNames, def: "auto", help: "Lifespan implementation.",
		apply: set(func(c *Config) *string { return &c.Lifespan }, str)},
	{flag: "--interface", param: "interface", kind: kChoice, choices: interfaceNames, def: "auto",
		help: "Select ASGI3 or WSGI as the application interface.",
		apply: func(c *Config, v optValue) error {
			if v.s == "wsgi" {
				return &ConfigError{Option: "--interface", Msg: "'wsgi' is not supported: there is no WSGI in Go, serve an http.Handler."}
			}
			return nil
		}},
	{flag: "--env-file", param: "env_file", kind: kPath, help: "Environment configuration file.",
		apply: set(func(c *Config) *string { return &c.EnvFile }, str)},
	{flag: "--log-config", param: "log_config", kind: kPath, help: "Logging configuration file. Supported formats: .ini, .json, .yaml.",
		apply: set(func(c *Config) *string { return &c.LogConfig }, str)},
	{flag: "--log-level", param: "log_level", kind: kChoice, choices: logLevelNames, help: "Log level. [default: info]",
		apply: set(func(c *Config) *string { return &c.LogLevel }, str)},
	{flag: "--access-log", neg: "--no-access-log", param: "access_log", kind: kToggle, help: "Enable/Disable access log.",
		apply: set(func(c *Config) *bool { return &c.NoAccessLog }, flagOff)},
	{flag: "--use-colors", neg: "--no-use-colors", param: "use_colors", kind: kToggle, help: "Enable/Disable colorized logging.",
		apply: func(c *Config, v optValue) error {
			b := v.b
			c.UseColors = &b
			return nil
		}},
	{flag: "--proxy-headers", neg: "--no-proxy-headers", param: "proxy_headers", kind: kToggle,
		help:  "Enable/Disable X-Forwarded-Proto, X-Forwarded-For to populate url scheme and remote address info.",
		apply: set(func(c *Config) *bool { return &c.NoProxyHeaders }, flagOff)},
	{flag: "--server-header", neg: "--no-server-header", param: "server_header", kind: kToggle, help: "Enable/Disable default Server header.",
		apply: set(func(c *Config) *bool { return &c.NoServerHeader }, flagOff)},
	{flag: "--date-header", neg: "--no-date-header", param: "date_header", kind: kToggle, help: "Enable/Disable default Date header.",
		apply: set(func(c *Config) *bool { return &c.NoDateHeader }, flagOff)},
	{flag: "--forwarded-allow-ips", param: "forwarded_allow_ips", kind: kText,
		help: "Comma separated list of IP Addresses, IP Networks, or literals " +
			"(e.g. UNIX Socket path) to trust with proxy headers. Defaults to the " +
			"$FORWARDED_ALLOW_IPS environment variable if available, or '127.0.0.1,::1'. " +
			"The literal '*' means trust everything.",
		apply: func(c *Config, v optValue) error {
			c.ForwardedAllowIPs = splitForwardedAllowIPs(v.s)
			c.forwardedText = v.s
			return nil
		}},
	{flag: "--root-path", param: "root_path", kind: kText,
		help:  "Set the ASGI 'root_path' for applications submounted below a given URL path.",
		apply: set(func(c *Config) *string { return &c.RootPath }, str)},
	{flag: "--limit-concurrency", param: "limit_concurrency", kind: kInt,
		help:  "Maximum number of concurrent connections or tasks to allow, before issuing HTTP 503 responses.",
		apply: set(func(c *Config) *int { return &c.LimitConcurrency }, num)},
	{flag: "--backlog", param: "backlog", kind: kInt, help: "Maximum number of connections to hold in backlog",
		apply: set(func(c *Config) *int { return &c.Backlog }, num)},
	{flag: "--limit-max-requests", param: "limit_max_requests", kind: kInt,
		help:  "Maximum number of requests to service before terminating the process.",
		apply: set(func(c *Config) *int { return &c.LimitMaxRequests }, num)},
	{flag: "--limit-max-requests-jitter", param: "limit_max_requests_jitter", kind: kRange, def: "0",
		help: "Maximum jitter to add to limit_max_requests." +
			" Staggers worker restarts to avoid all workers restarting simultaneously.",
		apply: set(func(c *Config) *int { return &c.LimitMaxRequestsJitter }, num)},
	{flag: "--limit-connection-max-age", param: "limit_connection_max_age", kind: kRange,
		help: "Close an HTTP connection after the response to the first request it receives once it is this many" +
			" seconds old, minus a random jitter of up to 10%.",
		apply: func(c *Config, v optValue) error {
			c.LimitConnectionMaxAge = secondsOption(v.n)
			return nil
		}},
	{flag: "--timeout-keep-alive", param: "timeout_keep_alive", kind: kInt, def: "5",
		help: "Close Keep-Alive connections if no new data is received within this timeout (in seconds).",
		apply: func(c *Config, v optValue) error {
			c.TimeoutKeepAlive = secondsOption(v.n)
			return nil
		}},
	{flag: "--timeout-graceful-shutdown", param: "timeout_graceful_shutdown", kind: kInt,
		help: "Maximum number of seconds to wait for graceful shutdown.",
		apply: func(c *Config, v optValue) error {
			c.TimeoutGracefulShutdown = secondsOption(v.n)
			return nil
		}},
	{flag: "--timeout-lame-duck", param: "timeout_lame_duck", kind: kRange, def: "0",
		help: "Seconds to keep accepting connections at shutdown, while each one closes after its next response.",
		apply: func(c *Config, v optValue) error {
			c.TimeoutLameDuck = time.Duration(v.n) * time.Second
			return nil
		}},
	{flag: "--timeout-worker-healthcheck", param: "timeout_worker_healthcheck", kind: kInt, def: "5",
		help: "Maximum number of seconds to wait for a worker to respond to a healthcheck.",
		apply: func(c *Config, v optValue) error {
			c.TimeoutWorkerHealthcheck = secondsOption(v.n)
			return nil
		}},
	{flag: "--ssl-keyfile", param: "ssl_keyfile", kind: kText, help: "SSL key file",
		apply: set(func(c *Config) *string { return &c.SSLKeyfile }, str)},
	{flag: "--ssl-certfile", param: "ssl_certfile", kind: kText, help: "SSL certificate file",
		apply: set(func(c *Config) *string { return &c.SSLCertfile }, str)},
	{flag: "--ssl-keyfile-password", param: "ssl_keyfile_password", kind: kText, help: "SSL keyfile password",
		apply: set(func(c *Config) *string { return &c.SSLKeyfilePassword }, str)},
	{flag: "--ssl-version", param: "ssl_version", kind: kInt, def: "17", help: "SSL version to use (see stdlib ssl module's)",
		apply: set(func(c *Config) *int { return &c.SSLVersion }, num)},
	{flag: "--ssl-cert-reqs", param: "ssl_cert_reqs", kind: kInt, def: "0",
		help:  "Whether client certificate is required (see stdlib ssl module's)",
		apply: set(func(c *Config) *int { return &c.SSLCertReqs }, num)},
	{flag: "--ssl-ca-certs", param: "ssl_ca_certs", kind: kText, help: "CA certificates file",
		apply: set(func(c *Config) *string { return &c.SSLCACerts }, str)},
	{flag: "--ssl-ciphers", param: "ssl_ciphers", kind: kText,
		help:   "Ciphers to use (see stdlib ssl module's). Defaults to OpenSSL's safe defaults.",
		goHelp: "Ciphers to use, as an OpenSSL cipher list. Defaults to the safe defaults of Go's crypto/tls.",
		apply:  set(func(c *Config) *string { return &c.SSLCiphers }, str)},
	{flag: "--header", param: "headers", kind: kHeader, multi: true,
		help: "Specify custom default HTTP response headers as a Name:Value pair",
		apply: func(c *Config, v optValue) error {
			name, value, _ := strings.Cut(v.s, ":") // the value is not stripped
			c.Headers = append(c.Headers, [2]string{name, value})
			return nil
		}},
	{flag: "--version", param: "version", kind: kVersion, help: "Display the uvicorn version and exit."},
	{flag: "--app-dir", param: "app_dir", kind: kText, def: `""`,
		help: "Look for APP in the specified directory, by adding this to the PYTHONPATH." +
			" Defaults to the current working directory."},
	{flag: "--h11-max-incomplete-event-size", param: "h11_max_incomplete_event_size", kind: kInt,
		help:  "For h11, the maximum number of bytes to buffer of an incomplete event.",
		apply: set(func(c *Config) *int { return &c.H11MaxIncompleteEventSize }, num)},
	{flag: "--reset-contextvars", param: "reset_contextvars", kind: kFlag,
		help: "Run each ASGI request in a fresh contextvars.Context. Hides context set in the lifespan."},
	{flag: "--factory", param: "factory", kind: kFlag,
		help: "Treat APP as an application factory, i.e. a () -> <ASGI app> callable."},
	{flag: "--help", param: "help", kind: kHelp, help: "Show this message and exit."},
}

// convert turns the text of an option into its value, with click's error
// messages. env says the text came from the environment (the messages are the
// same).
func (o *option) convert(raw string) (optValue, error) {
	bad := func(format string, args ...any) (optValue, error) {
		return optValue{}, &ConfigError{Option: o.flag, Msg: fmt.Sprintf(format, args...)}
	}
	switch o.kind {
	case kText:
		return optValue{s: raw}, nil
	case kInt, kRange:
		n, ok := pyInt(raw)
		if !ok {
			if o.kind == kRange {
				return bad("'%s' is not a valid integer range.", raw)
			}
			return bad("'%s' is not a valid integer.", raw)
		}
		if o.kind == kRange && n < 0 {
			return bad("%d is not in the range x>=0.", n)
		}
		return optValue{n: n}, nil
	case kFloat:
		f, ok := pyFloat(raw)
		if !ok {
			return bad("'%s' is not a valid float.", raw)
		}
		return optValue{f: f}, nil
	case kBool, kFlag, kToggle:
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "1", "true", "t", "yes", "y", "on":
			return optValue{b: true}, nil
		case "0", "false", "f", "no", "n", "off", "":
			return optValue{b: false}, nil
		}
		return bad("'%s' is not a valid boolean. Recognized values: , 0, 1, f, false, n, no, off, on, t, true, y, yes", raw)
	case kChoice:
		if !contains(o.choices, raw) {
			return optValue{}, notOneOf(o.flag, raw, o.choices)
		}
		return optValue{s: raw}, nil
	case kPath:
		if _, err := statPath(raw); err != nil {
			return bad("Path '%s' does not exist.", raw)
		}
		return optValue{s: raw}, nil
	case kHeader:
		if name, _, ok := strings.Cut(raw, ":"); !ok || name == "" {
			return bad("Expected 'Name:Value' format, got '%s'.", raw)
		}
		return optValue{s: raw}, nil
	}
	return optValue{}, nil
}

// pyInt is Python's int(text) for the text of an integer option: surrounding
// white space, a sign, and digits that may be separated by single underscores.
// A value that does not fit in an int is rejected, which Python would accept.
func pyInt(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if !validDigits(strings.TrimLeft(s, "+-"), len(s)-len(strings.TrimLeft(s, "+-")) <= 1) {
		return 0, false
	}
	n, err := strconv.Atoi(strings.ReplaceAll(s, "_", ""))
	return n, err == nil
}

// pyFloat is Python's float(text) minus "nan", "inf" and "infinity" (which
// would need a meaning for every option): white space, a sign, digits with
// single underscores, a decimal point and an exponent. Go's hexadecimal
// floats are not Python's.
func pyFloat(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	body := strings.TrimLeft(s, "+-")
	if len(s)-len(body) > 1 || body == "" {
		return 0, false
	}
	mant, exp, hasExp := strings.Cut(strings.ToLower(body), "e")
	whole, frac, hasPoint := strings.Cut(mant, ".")
	if whole == "" && frac == "" {
		return 0, false
	}
	if (whole != "" && !validDigits(whole, true)) || (hasPoint && frac != "" && !validDigits(frac, true)) {
		return 0, false
	}
	if hasExp {
		if sign := strings.TrimLeft(exp, "+-"); len(exp)-len(sign) > 1 || !validDigits(sign, true) {
			return 0, false
		}
	}
	f, err := strconv.ParseFloat(strings.ReplaceAll(s, "_", ""), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

// validDigits reports whether s is ASCII digits with single underscores
// between them. ok lets a caller fold a failed earlier check into the result.
func validDigits(s string, ok bool) bool {
	if !ok || s == "" || s[0] == '_' || s[len(s)-1] == '_' || strings.Contains(s, "__") {
		return false
	}
	for i := 0; i < len(s); i++ {
		if (s[i] < '0' || s[i] > '9') && s[i] != '_' {
			return false
		}
	}
	return true
}
