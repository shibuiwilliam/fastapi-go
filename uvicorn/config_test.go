package uvicorn

import (
	"context"
	"crypto/tls"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// noEnv is an empty environment for the tests that must not see the real one.
func noEnv() envAccess {
	return envAccess{
		lookup: func(string) (string, bool) { return "", false },
		set:    func(string, string) {},
	}
}

// mapEnv is an environment backed by a map. Set writes into the map.
func mapEnv(m map[string]string) envAccess {
	return envAccess{
		lookup: func(k string) (string, bool) { v, ok := m[k]; return v, ok },
		set:    func(k, v string) { m[k] = v },
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func intp(n int) *int    { return &n }
func boolp(b bool) *bool { return &b }

// optionRow is one row of docs/reference/uvicorn.md section 1 (uvicorn
// Config.__init__ and the click options of main.py), coded as data: the
// default that uvicorn shows, and how the option maps onto Config.
type optionRow struct {
	param string // uvicorn Config parameter
	flag  string // CLI flag ("" when programmatic only)
	env   string // UVICORN_* variable ("" when none)
	// uvDefault is what `uvicorn --help` shows after "[default: ". Empty when
	// uvicorn shows none.
	uvDefault string
	// get reads the Go field; nil for Python-only options that Go accepts and
	// ignores (loop, http, interface, app-dir, factory, reset-contextvars).
	get func(Config) any
	// def is the value of get on DefaultConfig() and on a resolved Config{}.
	def any
	// args set a non-default value on the command line, and envVal does the
	// same through the environment. want is get's result afterwards.
	args   []string
	envVal string
	want   any
}

var secs = func(n int) time.Duration { return time.Duration(n) * time.Second }

func optionRows() []optionRow {
	return []optionRow{
		{param: "host", flag: "--host", env: "UVICORN_HOST", uvDefault: "127.0.0.1",
			get: func(c Config) any { return c.Host }, def: "127.0.0.1",
			args: []string{"--host", "0.0.0.0"}, envVal: "0.0.0.0", want: "0.0.0.0"},
		{param: "port", flag: "--port", env: "UVICORN_PORT", uvDefault: "8000",
			get: func(c Config) any { return c.Port }, def: 8000,
			args: []string{"--port", "9001"}, envVal: "9001", want: 9001},
		{param: "port (0)", flag: "--port", env: "UVICORN_PORT",
			get: func(c Config) any { return c.EphemeralPort }, def: false,
			args: []string{"--port", "0"}, envVal: "0", want: true},
		{param: "uds", flag: "--uds", env: "UVICORN_UDS",
			get: func(c Config) any { return c.UDS }, def: "",
			args: []string{"--uds", "/tmp/a.sock"}, envVal: "/tmp/a.sock", want: "/tmp/a.sock"},
		{param: "fd", flag: "--fd", env: "UVICORN_FD",
			get: func(c Config) any { return c.FD }, def: (*int)(nil),
			args: []string{"--fd", "0"}, envVal: "0", want: intp(0)},
		{param: "reload", flag: "--reload", env: "UVICORN_RELOAD",
			get: func(c Config) any { return c.Reload }, def: false,
			args: []string{"--reload"}, envVal: "true", want: true},
		{param: "reload_dirs", flag: "--reload-dir", env: "UVICORN_RELOAD_DIRS",
			get: func(c Config) any { return c.ReloadDirs }, def: []string(nil),
			args: []string{"--reload-dir", ".", "--reload-dir", ".."}, envVal: ". ..", want: []string{".", ".."}},
		{param: "reload_includes", flag: "--reload-include", env: "UVICORN_RELOAD_INCLUDES",
			get: func(c Config) any { return c.ReloadIncludes }, def: []string(nil),
			args: []string{"--reload-include", "*.html"}, envVal: "*.html *.js", want: []string{"*.html"}},
		{param: "reload_excludes", flag: "--reload-exclude", env: "UVICORN_RELOAD_EXCLUDES",
			get: func(c Config) any { return c.ReloadExcludes }, def: []string(nil),
			args: []string{"--reload-exclude", "*.tmp"}, envVal: "*.tmp", want: []string{"*.tmp"}},
		{param: "reload_delay", flag: "--reload-delay", env: "UVICORN_RELOAD_DELAY", uvDefault: "0.25",
			get: func(c Config) any { return c.ReloadDelay }, def: 250 * time.Millisecond,
			args: []string{"--reload-delay", "1.5"}, envVal: "1.5", want: 1500 * time.Millisecond},
		{param: "workers", flag: "--workers", env: "UVICORN_WORKERS",
			get: func(c Config) any { return c.Workers }, def: 1,
			args: []string{"--workers", "4"}, envVal: "4", want: 4},
		{param: "loop", flag: "--loop", env: "UVICORN_LOOP", uvDefault: "auto",
			args: []string{"--loop", "uvloop"}, envVal: "asyncio"},
		{param: "http", flag: "--http", env: "UVICORN_HTTP", uvDefault: "auto",
			args: []string{"--http", "h11"}, envVal: "httptools"},
		{param: "http2", flag: "--http2", env: "UVICORN_HTTP2",
			get: func(c Config) any { return c.HTTP2 }, def: false,
			args: []string{"--http2"}, envVal: "1", want: true},
		{param: "ws", flag: "--ws", env: "UVICORN_WS", uvDefault: "auto",
			get: func(c Config) any { return c.WS }, def: "auto",
			args: []string{"--ws", "wsproto"}, envVal: "wsproto", want: "wsproto"},
		{param: "ws_max_size", flag: "--ws-max-size", env: "UVICORN_WS_MAX_SIZE", uvDefault: "16777216",
			get: func(c Config) any { return c.WSMaxSize }, def: int64(16777216),
			args: []string{"--ws-max-size", "1024"}, envVal: "1024", want: int64(1024)},
		{param: "ws_max_queue", flag: "--ws-max-queue", env: "UVICORN_WS_MAX_QUEUE", uvDefault: "32",
			get: func(c Config) any { return c.WSMaxQueue }, def: 32,
			args: []string{"--ws-max-queue", "8"}, envVal: "8", want: 8},
		{param: "ws_ping_interval", flag: "--ws-ping-interval", env: "UVICORN_WS_PING_INTERVAL", uvDefault: "20.0",
			get: func(c Config) any { return c.WSPingInterval }, def: secs(20),
			args: []string{"--ws-ping-interval", "2.5"}, envVal: "2.5", want: 2500 * time.Millisecond},
		{param: "ws_ping_timeout", flag: "--ws-ping-timeout", env: "UVICORN_WS_PING_TIMEOUT", uvDefault: "20.0",
			get: func(c Config) any { return c.WSPingTimeout }, def: secs(20),
			args: []string{"--ws-ping-timeout", "3"}, envVal: "3", want: secs(3)},
		{param: "ws_per_message_deflate", flag: "--ws-per-message-deflate", env: "UVICORN_WS_PER_MESSAGE_DEFLATE", uvDefault: "True",
			get: func(c Config) any { return c.NoWSPerMessageDeflate }, def: false,
			args: []string{"--ws-per-message-deflate", "false"}, envVal: "no", want: true},
		{param: "lifespan", flag: "--lifespan", env: "UVICORN_LIFESPAN", uvDefault: "auto",
			get: func(c Config) any { return c.Lifespan }, def: "auto",
			args: []string{"--lifespan", "on"}, envVal: "on", want: "on"},
		{param: "interface", flag: "--interface", env: "UVICORN_INTERFACE", uvDefault: "auto",
			args: []string{"--interface", "asgi3"}, envVal: "asgi3"},
		{param: "env_file", flag: "--env-file", env: "UVICORN_ENV_FILE",
			get: func(c Config) any { return c.EnvFile }, def: "",
			args: []string{"--env-file", "$FILE"}, envVal: "$FILE", want: "$FILE"},
		{param: "log_config", flag: "--log-config", env: "UVICORN_LOG_CONFIG",
			get: func(c Config) any { return c.LogConfig }, def: "",
			args: []string{"--log-config", "$FILE"}, envVal: "$FILE", want: "$FILE"},
		{param: "log_level", flag: "--log-level", env: "UVICORN_LOG_LEVEL",
			get: func(c Config) any { return c.LogLevel }, def: "info",
			args: []string{"--log-level", "trace"}, envVal: "trace", want: "trace"},
		{param: "access_log", flag: "--no-access-log", env: "UVICORN_ACCESS_LOG",
			get: func(c Config) any { return c.NoAccessLog }, def: false,
			args: []string{"--no-access-log"}, envVal: "false", want: true},
		{param: "use_colors", flag: "--use-colors", env: "UVICORN_USE_COLORS",
			get: func(c Config) any { return c.UseColors }, def: (*bool)(nil),
			args: []string{"--use-colors"}, envVal: "1", want: boolp(true)},
		{param: "proxy_headers", flag: "--no-proxy-headers", env: "UVICORN_PROXY_HEADERS",
			get: func(c Config) any { return c.NoProxyHeaders }, def: false,
			args: []string{"--no-proxy-headers"}, envVal: "0", want: true},
		{param: "server_header", flag: "--no-server-header", env: "UVICORN_SERVER_HEADER",
			get: func(c Config) any { return c.NoServerHeader }, def: false,
			args: []string{"--no-server-header"}, envVal: "off", want: true},
		{param: "date_header", flag: "--no-date-header", env: "UVICORN_DATE_HEADER",
			get: func(c Config) any { return c.NoDateHeader }, def: false,
			args: []string{"--no-date-header"}, envVal: "n", want: true},
		{param: "forwarded_allow_ips", flag: "--forwarded-allow-ips", env: "UVICORN_FORWARDED_ALLOW_IPS",
			get: func(c Config) any { return c.ForwardedAllowIPs }, def: []string{"127.0.0.1", "::1"},
			args: []string{"--forwarded-allow-ips", "10.0.0.0/8, 192.168.0.1"}, envVal: "*", want: []string{"10.0.0.0/8", "192.168.0.1"}},
		{param: "root_path", flag: "--root-path", env: "UVICORN_ROOT_PATH",
			get: func(c Config) any { return c.RootPath }, def: "",
			args: []string{"--root-path", "/api"}, envVal: "/api", want: "/api"},
		{param: "limit_concurrency", flag: "--limit-concurrency", env: "UVICORN_LIMIT_CONCURRENCY",
			get: func(c Config) any { return c.LimitConcurrency }, def: 0,
			args: []string{"--limit-concurrency", "100"}, envVal: "100", want: 100},
		{param: "backlog", flag: "--backlog", env: "UVICORN_BACKLOG",
			get: func(c Config) any { return c.Backlog }, def: 2048,
			args: []string{"--backlog", "64"}, envVal: "64", want: 64},
		{param: "limit_max_requests", flag: "--limit-max-requests", env: "UVICORN_LIMIT_MAX_REQUESTS",
			get: func(c Config) any { return c.LimitMaxRequests }, def: 0,
			args: []string{"--limit-max-requests", "1000"}, envVal: "1000", want: 1000},
		{param: "limit_max_requests_jitter", flag: "--limit-max-requests-jitter", env: "UVICORN_LIMIT_MAX_REQUESTS_JITTER", uvDefault: "0; x>=0",
			get: func(c Config) any { return c.LimitMaxRequestsJitter }, def: 0,
			args: []string{"--limit-max-requests-jitter", "50"}, envVal: "50", want: 50},
		{param: "limit_connection_max_age", flag: "--limit-connection-max-age", env: "UVICORN_LIMIT_CONNECTION_MAX_AGE",
			get: func(c Config) any { return c.LimitConnectionMaxAge }, def: time.Duration(0),
			args: []string{"--limit-connection-max-age", "30"}, envVal: "30", want: secs(30)},
		{param: "timeout_keep_alive", flag: "--timeout-keep-alive", env: "UVICORN_TIMEOUT_KEEP_ALIVE", uvDefault: "5",
			get: func(c Config) any { return c.TimeoutKeepAlive }, def: secs(5),
			args: []string{"--timeout-keep-alive", "75"}, envVal: "75", want: secs(75)},
		{param: "timeout_graceful_shutdown", flag: "--timeout-graceful-shutdown", env: "UVICORN_TIMEOUT_GRACEFUL_SHUTDOWN",
			get: func(c Config) any { return c.TimeoutGracefulShutdown }, def: time.Duration(0),
			args: []string{"--timeout-graceful-shutdown", "30"}, envVal: "30", want: secs(30)},
		{param: "timeout_lame_duck", flag: "--timeout-lame-duck", env: "UVICORN_TIMEOUT_LAME_DUCK", uvDefault: "0; x>=0",
			get: func(c Config) any { return c.TimeoutLameDuck }, def: time.Duration(0),
			args: []string{"--timeout-lame-duck", "10"}, envVal: "10", want: secs(10)},
		{param: "timeout_worker_healthcheck", flag: "--timeout-worker-healthcheck", env: "UVICORN_TIMEOUT_WORKER_HEALTHCHECK", uvDefault: "5",
			get: func(c Config) any { return c.TimeoutWorkerHealthcheck }, def: secs(5),
			args: []string{"--timeout-worker-healthcheck", "9"}, envVal: "9", want: secs(9)},
		{param: "timeout_notify", // programmatic only
			get: func(c Config) any { return c.TimeoutNotify }, def: secs(30)},
		{param: "callback_notify", // programmatic only
			get: func(c Config) any { return c.CallbackNotify == nil }, def: true},
		{param: "ssl_keyfile", flag: "--ssl-keyfile", env: "UVICORN_SSL_KEYFILE",
			get: func(c Config) any { return c.SSLKeyfile }, def: "",
			args: []string{"--ssl-keyfile", "k.pem"}, envVal: "k.pem", want: "k.pem"},
		{param: "ssl_certfile", flag: "--ssl-certfile", env: "UVICORN_SSL_CERTFILE",
			get: func(c Config) any { return c.SSLCertfile }, def: "",
			args: []string{"--ssl-certfile", "c.pem"}, envVal: "c.pem", want: "c.pem"},
		{param: "ssl_keyfile_password", flag: "--ssl-keyfile-password", env: "UVICORN_SSL_KEYFILE_PASSWORD",
			get: func(c Config) any { return c.SSLKeyfilePassword }, def: "",
			args: []string{"--ssl-keyfile-password", "pw"}, envVal: "pw", want: "pw"},
		{param: "ssl_version", flag: "--ssl-version", env: "UVICORN_SSL_VERSION", uvDefault: "17",
			get: func(c Config) any { return c.SSLVersion }, def: 17,
			args: []string{"--ssl-version", "5"}, envVal: "5", want: 5},
		{param: "ssl_cert_reqs", flag: "--ssl-cert-reqs", env: "UVICORN_SSL_CERT_REQS", uvDefault: "0",
			get: func(c Config) any { return c.SSLCertReqs }, def: 0,
			args: []string{"--ssl-cert-reqs", "2"}, envVal: "2", want: 2},
		{param: "ssl_ca_certs", flag: "--ssl-ca-certs", env: "UVICORN_SSL_CA_CERTS",
			get: func(c Config) any { return c.SSLCACerts }, def: "",
			args: []string{"--ssl-ca-certs", "ca.pem"}, envVal: "ca.pem", want: "ca.pem"},
		{param: "ssl_ciphers", flag: "--ssl-ciphers", env: "UVICORN_SSL_CIPHERS",
			get: func(c Config) any { return c.SSLCiphers }, def: "",
			args: []string{"--ssl-ciphers", "ECDHE"}, envVal: "ECDHE", want: "ECDHE"},
		{param: "ssl_context_factory", // programmatic only
			get: func(c Config) any { return c.TLSConfigFactory == nil }, def: true},
		{param: "headers", flag: "--header", env: "UVICORN_HEADERS",
			get: func(c Config) any { return c.Headers }, def: [][2]string(nil),
			args:   []string{"--header", "X-A:1", "--header", "x-b: two"},
			envVal: "X-A:1 x-b:two", want: [][2]string{{"X-A", "1"}, {"x-b", " two"}}},
		{param: "app_dir", flag: "--app-dir", env: "UVICORN_APP_DIR", uvDefault: `""`,
			args: []string{"--app-dir", "src"}, envVal: "src"},
		{param: "h11_max_incomplete_event_size", flag: "--h11-max-incomplete-event-size", env: "UVICORN_H11_MAX_INCOMPLETE_EVENT_SIZE",
			get: func(c Config) any { return c.H11MaxIncompleteEventSize }, def: 0,
			args: []string{"--h11-max-incomplete-event-size", "32768"}, envVal: "32768", want: 32768},
		{param: "reset_contextvars", flag: "--reset-contextvars", env: "UVICORN_RESET_CONTEXTVARS",
			args: []string{"--reset-contextvars"}, envVal: "1"},
		{param: "factory", flag: "--factory", env: "UVICORN_FACTORY",
			args: []string{"--factory"}, envVal: "1"},
	}
}

// substituteFile replaces "$FILE" with an existing file path.
func substituteFile(in []string, file string) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = strings.ReplaceAll(s, "$FILE", file)
	}
	return out
}

func TestDefaultsTable(t *testing.T) {
	// The defaults of docs/reference/uvicorn.md section 1, as data. Each row is
	// checked against DefaultConfig, against what a zero Config resolves to and
	// against the flag parser, which must leave the zero value.
	def := DefaultConfig()
	resolved, _, _, err := Config{}.prepare(noEnv())
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := parseFlags(nil, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(parsed, Config{}) {
		t.Errorf("ParseFlags(nil) must be the zero Config, got %+v", parsed)
	}
	if !reflect.DeepEqual(resolved, def) {
		t.Errorf("Config{} resolves to\n%+v\nbut DefaultConfig() is\n%+v", resolved, def)
	}
	for _, row := range optionRows() {
		if row.get == nil {
			continue
		}
		if got := row.get(def); !reflect.DeepEqual(got, row.def) {
			t.Errorf("%s: DefaultConfig = %#v, want %#v", row.param, got, row.def)
		}
		if got := row.get(resolved); !reflect.DeepEqual(got, row.def) {
			t.Errorf("%s: resolved zero Config = %#v, want %#v", row.param, got, row.def)
		}
	}
}

func TestDefaultConfigIsValid(t *testing.T) {
	if err := DefaultConfig().Validate(); err != nil {
		t.Fatal(err)
	}
	if err := (Config{}).Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestConfigValidate(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		cfg  Config
		want string // "" means valid
	}{
		{"zero", Config{}, ""},
		{"max port", Config{Port: 65535}, ""},
		{"port too big", Config{Port: 65536}, "Invalid value for '--port': 65536 is not in the range 0<=x<=65535."},
		{"negative port", Config{Port: -1}, "Invalid value for '--port': -1 is not in the range 0<=x<=65535."},
		{"ephemeral", Config{EphemeralPort: true}, ""},
		{"ephemeral and port", Config{EphemeralPort: true, Port: 80}, "EphemeralPort and Port are mutually exclusive"},
		{"fd 0 (supervisord)", Config{FD: intp(0)}, ""},
		{"negative fd", Config{FD: intp(-1)}, "Invalid value for '--fd': -1 is not a valid file descriptor."},
		{"uds with host and port is fine", Config{UDS: "/tmp/x.sock", Host: "0.0.0.0", Port: 9}, ""},
		{"log level", Config{LogLevel: "loud"}, "Invalid value for '--log-level': 'loud' is not one of 'critical', 'error', 'warning', 'info', 'debug', 'trace'."},
		{"log level is case-insensitive", Config{LogLevel: "DEBUG"}, ""},
		{"lifespan", Config{Lifespan: "x"}, "Invalid value for '--lifespan': 'x' is not one of 'auto', 'on', 'off'."},
		{"ws", Config{WS: "x"}, "Invalid value for '--ws': 'x' is not one of 'auto', 'none', 'websockets', 'websockets-sansio', 'wsproto'."},
		{"ws none", Config{WS: "none"}, ""},
		{"negative workers", Config{Workers: -1}, "Invalid value for '--workers': -1 is not in the range x>=1."},
		{"workers with reload is only a warning", Config{Workers: 4, Reload: true}, ""},
		{"negative backlog", Config{Backlog: -1}, "Invalid value for '--backlog': -1 is not in the range x>=0."},
		{"negative limit concurrency", Config{LimitConcurrency: -1}, "Invalid value for '--limit-concurrency': -1 is not in the range x>=0."},
		{"negative limit max requests", Config{LimitMaxRequests: -1}, "Invalid value for '--limit-max-requests': -1 is not in the range x>=0."},
		{"negative jitter", Config{LimitMaxRequestsJitter: -1}, "Invalid value for '--limit-max-requests-jitter': -1 is not in the range x>=0."},
		{"negative lame duck", Config{TimeoutLameDuck: -time.Second}, "Invalid value for '--timeout-lame-duck': -1 is not in the range x>=0."},
		{"negative max age means zero seconds", Config{LimitConnectionMaxAge: -1}, ""},
		{"negative keep-alive means zero seconds", Config{TimeoutKeepAlive: -1}, ""},
		{"key without cert", Config{SSLKeyfile: "k.pem"}, "Invalid value for '--ssl-certfile': --ssl-certfile is required with --ssl-keyfile."},
		{"cert alone (key inside the cert file)", Config{SSLCertfile: "c.pem"}, ""},
		{"cert and key", Config{SSLCertfile: "c.pem", SSLKeyfile: "k.pem"}, ""},
		{"key with a context factory", Config{SSLKeyfile: "k.pem",
			TLSConfigFactory: func(*Config, func() (*tls.Config, error)) (*tls.Config, error) { return nil, nil }}, ""},
		{"ssl version TLSv1.2", Config{SSLVersion: 5, SSLCertfile: "c.pem"}, ""},
		{"ssl version unknown", Config{SSLVersion: 99}, "Invalid value for '--ssl-version': invalid or unsupported protocol version 99."},
		{"cert reqs required", Config{SSLCertReqs: 2, SSLCertfile: "c.pem"}, ""},
		{"cert reqs unknown", Config{SSLCertReqs: 5}, "Invalid value for '--ssl-cert-reqs': 5 is not a valid VerifyMode."},
		{"header", Config{Headers: [][2]string{{"X-A", "1"}}}, ""},
		{"header without a name", Config{Headers: [][2]string{{"", "v"}}}, "Invalid value for '--header': Expected 'Name:Value' format, got ':v'."},
		{"header name with a space", Config{Headers: [][2]string{{"X A", "1"}}}, "Invalid value for '--header': header name \"X A\" is not a valid HTTP token."},
		{"header name with a colon", Config{Headers: [][2]string{{"X:A", "1"}}}, "Invalid value for '--header': header name \"X:A\" is not a valid HTTP token."},
		{"header name with a line break", Config{Headers: [][2]string{{"X-A\r\nX-B", "1"}}}, "Invalid value for '--header': header name \"X-A\\r\\nX-B\" is not a valid HTTP token."},
		{"header name with token punctuation", Config{Headers: [][2]string{{"X-A_b.c~1", "1"}}}, ""},
		{"header value with CR", Config{Headers: [][2]string{{"X-A", "a\rb"}}}, "Invalid value for '--header': header value of \"X-A\" contains a CR, LF or NUL."},
		{"header value with LF", Config{Headers: [][2]string{{"X-A", "a\nb: c"}}}, "Invalid value for '--header': header value of \"X-A\" contains a CR, LF or NUL."},
		{"header value with NUL", Config{Headers: [][2]string{{"X-A", "a\x00b"}}}, "Invalid value for '--header': header value of \"X-A\" contains a CR, LF or NUL."},
		{"header not latin-1", Config{Headers: [][2]string{{"X-A", "日"}}}, "Invalid value for '--header': header value of \"X-A\" cannot be encoded as latin-1."},
		{"negative h11 size", Config{H11MaxIncompleteEventSize: -1}, "Invalid value for '--h11-max-incomplete-event-size': -1 is not in the range x>=0."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := tt.cfg.Validate()
			switch {
			case tt.want == "" && err != nil:
				t.Errorf("unexpected error: %v", err)
			case tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)):
				t.Errorf("err = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestConfigErrorFormat(t *testing.T) {
	t.Parallel()
	e := &ConfigError{Option: "--port", Msg: "x"}
	if e.Error() != "Invalid value for '--port': x" {
		t.Errorf("got %q", e.Error())
	}
	if (&ConfigError{Msg: "plain"}).Error() != "plain" {
		t.Error("an error without an option is its message")
	}
}

func TestConfigPrepareDefaultsAndEnvironment(t *testing.T) {
	t.Parallel()
	t.Run("WEB_CONCURRENCY applies when Workers is unset", func(t *testing.T) {
		t.Parallel()
		c, _, _, err := Config{}.prepare(mapEnv(map[string]string{"WEB_CONCURRENCY": "3"}))
		if err != nil || c.Workers != 3 {
			t.Errorf("workers = %d, err = %v", c.Workers, err)
		}
	})
	t.Run("an explicit Workers beats WEB_CONCURRENCY", func(t *testing.T) {
		t.Parallel()
		c, _, _, err := Config{Workers: 2}.prepare(mapEnv(map[string]string{"WEB_CONCURRENCY": "3"}))
		if err != nil || c.Workers != 2 {
			t.Errorf("workers = %d, err = %v", c.Workers, err)
		}
	})
	t.Run("an empty WEB_CONCURRENCY is unset", func(t *testing.T) {
		t.Parallel()
		c, _, _, err := Config{}.prepare(mapEnv(map[string]string{"WEB_CONCURRENCY": ""}))
		if err != nil || c.Workers != 1 {
			t.Errorf("workers = %d, err = %v", c.Workers, err)
		}
	})
	t.Run("a bad WEB_CONCURRENCY is an error", func(t *testing.T) {
		t.Parallel()
		_, _, _, err := Config{}.prepare(mapEnv(map[string]string{"WEB_CONCURRENCY": "many"}))
		if err == nil || !strings.Contains(err.Error(), "WEB_CONCURRENCY") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("FORWARDED_ALLOW_IPS", func(t *testing.T) {
		t.Parallel()
		c, _, _, err := Config{}.prepare(mapEnv(map[string]string{"FORWARDED_ALLOW_IPS": "10.0.0.1, ::1"}))
		if err != nil || !reflect.DeepEqual(c.ForwardedAllowIPs, []string{"10.0.0.1", "::1"}) {
			t.Errorf("ips = %q, err = %v", c.ForwardedAllowIPs, err)
		}
	})
	t.Run("explicit ForwardedAllowIPs beats the environment", func(t *testing.T) {
		t.Parallel()
		c, _, _, _ := Config{ForwardedAllowIPs: []string{"*"}}.prepare(mapEnv(map[string]string{"FORWARDED_ALLOW_IPS": "10.0.0.1"}))
		if !reflect.DeepEqual(c.ForwardedAllowIPs, []string{"*"}) {
			t.Errorf("ips = %q", c.ForwardedAllowIPs)
		}
	})
	t.Run("log level is normalised and returned numerically", func(t *testing.T) {
		t.Parallel()
		c, level, _, err := Config{LogLevel: "TRACE"}.prepare(noEnv())
		if err != nil || c.LogLevel != "trace" || level != levelTrace {
			t.Errorf("level = %q/%d, err = %v", c.LogLevel, level, err)
		}
	})
	t.Run("prepare validates", func(t *testing.T) {
		t.Parallel()
		_, _, _, err := Config{Port: 70000}.prepare(noEnv())
		if err == nil {
			t.Error("want an error")
		}
	})
	t.Run("the zero and negative-duration conventions survive", func(t *testing.T) {
		t.Parallel()
		c, _, _, _ := Config{TimeoutKeepAlive: -1, TimeoutGracefulShutdown: -1, WSPingInterval: -1}.prepare(noEnv())
		if c.TimeoutKeepAlive >= 0 || c.TimeoutGracefulShutdown >= 0 || c.WSPingInterval >= 0 {
			t.Errorf("negative values must be kept: %+v", c)
		}
	})
}

func TestConfigPrepareLoadsEnvFile(t *testing.T) {
	t.Parallel()
	// uvicorn Config.__init__ loads env_file first, so the file can set
	// WEB_CONCURRENCY and FORWARDED_ALLOW_IPS (tests/test_config.py:test_env_file).
	dir := t.TempDir()
	path := dir + "/.env"
	writeFile(t, path, "WEB_CONCURRENCY=2\nFORWARDED_ALLOW_IPS=10.1.1.1\n")
	env := map[string]string{}
	c, _, logs, err := Config{EnvFile: path}.prepare(mapEnv(env))
	if err != nil {
		t.Fatal(err)
	}
	if c.Workers != 2 || !reflect.DeepEqual(c.ForwardedAllowIPs, []string{"10.1.1.1"}) {
		t.Errorf("workers = %d, ips = %q", c.Workers, c.ForwardedAllowIPs)
	}
	if len(logs) != 1 || logs[0].level != levelInfo || logs[0].msg != "Loading environment from '"+path+"'" {
		t.Errorf("logs = %+v", logs)
	}
	// A missing file is ignored (python-dotenv's load_dotenv returns False).
	if _, _, _, err := (Config{EnvFile: dir + "/missing"}).prepare(noEnv()); err != nil {
		t.Errorf("missing env file: %v", err)
	}
}

func TestConfigWarnings(t *testing.T) {
	t.Parallel()
	const noReload = "Current configuration will not reload as not all conditions are met, please refer to documentation."
	tests := []struct {
		name string
		cfg  Config
		want []string
	}{
		{"none", Config{}, nil},
		{"reload with workers", Config{Reload: true, Workers: 2}, []string{`"workers" flag is ignored when reloading is enabled.`}},
		{"reload with one worker", Config{Reload: true, Workers: 1}, nil},
		{"reload dirs without reload", Config{ReloadDirs: []string{"."}}, []string{noReload}},
		{"reload includes without reload", Config{ReloadIncludes: []string{"*.html"}}, []string{noReload}},
		{"reload excludes without reload", Config{ReloadExcludes: []string{"*.tmp"}}, []string{noReload}},
		{"reload dirs with reload", Config{Reload: true, ReloadDirs: []string{"."}}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.cfg.warnings(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("warnings = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestConfigNotImplemented(t *testing.T) {
	t.Parallel()
	// Options whose behaviour arrives with P8-02 and later make Run fail
	// instead of being silently ignored.
	tests := []struct {
		name string
		cfg  Config
		want string
	}{
		{"zero", Config{}, ""},
		{"workers", Config{Workers: 2}, "workers"},
		{"http2 is implemented", Config{HTTP2: true}, ""},
		{"ssl options are implemented", Config{SSLCertfile: "c.pem", SSLKeyfile: "k.pem", SSLCertReqs: 2, SSLCACerts: "ca.pem",
			SSLCiphers: "ECDHE", SSLKeyfilePassword: "pw", SSLVersion: 5}, ""},
		{"tls factory is implemented", Config{TLSConfigFactory: func(*Config, func() (*tls.Config, error)) (*tls.Config, error) { return nil, nil }}, ""},
		{"limit concurrency", Config{LimitConcurrency: 10}, "limit-concurrency"},
		{"limit max requests", Config{LimitMaxRequests: 10}, "limit-max-requests"},
		{"reload", Config{Reload: true}, "reload"},
		{"lame duck", Config{TimeoutLameDuck: time.Second}, "timeout-lame-duck"},
		{"max age", Config{LimitConnectionMaxAge: time.Second}, "limit-connection-max-age"},
		{"uds and fd are implemented", Config{UDS: "/tmp/x.sock", FD: intp(0), Backlog: 5, EphemeralPort: true}, ""},
		{"systemd is implemented", Config{SystemdActivation: true}, ""},
		{"implemented ones pass", Config{Host: "0.0.0.0", Port: 9, LogLevel: "debug", Lifespan: "on", TimeoutKeepAlive: time.Second,
			TimeoutGracefulShutdown: time.Second, NoAccessLog: true, Headers: [][2]string{{"a", "b"}}, WS: "none"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := tt.cfg.notImplemented()
			switch {
			case tt.want == "" && err != nil:
				t.Errorf("unexpected error: %v", err)
			case tt.want != "" && (err == nil || !strings.Contains(strings.ToLower(err.Error()), tt.want) ||
				!strings.Contains(err.Error(), "not implemented")):
				t.Errorf("err = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestNewHTTPServerTimeouts(t *testing.T) {
	t.Parallel()
	c, _, _, _ := Config{}.prepare(noEnv())
	srv := newHTTPServer(c, plainHandler())
	if srv.ReadHeaderTimeout <= 0 || srv.IdleTimeout != 5*time.Second {
		t.Errorf("ReadHeaderTimeout=%v IdleTimeout=%v", srv.ReadHeaderTimeout, srv.IdleTimeout)
	}
	c, _, _, _ = Config{ReadHeaderTimeout: -1, TimeoutKeepAlive: 9 * time.Second}.prepare(noEnv())
	srv = newHTTPServer(c, plainHandler())
	if srv.ReadHeaderTimeout != 0 || srv.IdleTimeout != 9*time.Second {
		t.Errorf("ReadHeaderTimeout=%v IdleTimeout=%v", srv.ReadHeaderTimeout, srv.IdleTimeout)
	}
}

func TestServerServeHonoursPrepareDefaults(t *testing.T) {
	t.Parallel()
	// A Server built from a zero Config but a Listener serves and stops on ctx.
	ln := mustListen(t)
	logs := &syncBuf{}
	s := NewServer(plainHandler(), Config{Listener: ln, LogWriter: logs})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx) }()
	logs.waitFor(t, "Uvicorn running on")
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestRunLogsConfigWarnings(t *testing.T) {
	r := startRun(t, plainHandler(), Config{ReloadDirs: []string{"."}})
	r.logs.waitFor(t, "WARNING:  Current configuration will not reload as not all conditions are met, please refer to documentation.")
	r.sigs <- os.Interrupt
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
}
