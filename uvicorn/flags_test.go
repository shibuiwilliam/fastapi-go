package uvicorn

import (
	"errors"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func envFunc(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestParseFlagsEveryOption(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "x.env")
	writeFile(t, file, "")
	for _, row := range optionRows() {
		if row.flag == "" {
			continue
		}
		t.Run(row.param+"/flag", func(t *testing.T) {
			t.Parallel()
			cfg, err := parseFlags(substituteFile(row.args, file), envFunc(nil))
			if err != nil {
				t.Fatal(err)
			}
			if row.get == nil {
				return // accepted and ignored
			}
			if got := row.get(cfg); !reflect.DeepEqual(got, substituteAny(row.want, file)) {
				t.Errorf("%v: got %#v, want %#v", row.args, got, row.want)
			}
		})
		t.Run(row.param+"/env", func(t *testing.T) {
			t.Parallel()
			cfg, err := parseFlags(nil, envFunc(map[string]string{row.env: strings.ReplaceAll(row.envVal, "$FILE", file)}))
			if err != nil {
				t.Fatalf("%s=%s: %v", row.env, row.envVal, err)
			}
			if row.get == nil {
				return
			}
			want := substituteAny(row.want, file)
			if row.param == "forwarded_allow_ips" { // the env row uses "*"
				want = []string{"*"}
			}
			if row.param == "reload_includes" { // multi-value variables split on whitespace
				want = []string{"*.html", "*.js"}
			}
			if row.param == "headers" {
				want = [][2]string{{"X-A", "1"}, {"x-b", "two"}}
			}
			if got := row.get(cfg); !reflect.DeepEqual(got, want) {
				t.Errorf("%s=%s: got %#v, want %#v", row.env, row.envVal, got, want)
			}
		})
		t.Run(row.param+"/flag beats env", func(t *testing.T) {
			t.Parallel()
			if row.get == nil || row.envVal == "" {
				return
			}
			cfg, err := parseFlags(substituteFile(row.args, file), envFunc(map[string]string{row.env: "!!garbage!!"}))
			if err != nil {
				t.Fatalf("a flag must shadow its environment variable: %v", err)
			}
			if got := row.get(cfg); !reflect.DeepEqual(got, substituteAny(row.want, file)) {
				t.Errorf("got %#v, want %#v", got, row.want)
			}
		})
	}
}

func substituteAny(v any, file string) any {
	if s, ok := v.(string); ok {
		return strings.ReplaceAll(s, "$FILE", file)
	}
	return v
}

func TestParseFlagsHelpDefaultsMatchUvicorn(t *testing.T) {
	t.Parallel()
	// The "[default: ...]" text of every option in `--help` must be the one
	// uvicorn shows for the same row.
	help := helpText("uvicorn")
	for _, row := range optionRows() {
		if row.flag == "" || row.uvDefault == "" {
			continue
		}
		want := "[default: " + row.uvDefault + "]"
		if row.param == "log_level" {
			continue
		}
		// A long help text wraps, so compare with whitespace collapsed.
		if !strings.Contains(strings.Join(strings.Fields(help), " "), want) {
			t.Errorf("%s: --help lacks %q", row.flag, want)
		}
	}
}

func TestParseFlagsOddities(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		env  map[string]string
		want Config
	}{
		{"equals form", []string{"--host=::", "--port=1"}, nil, Config{Host: "::", Port: 1}},
		{"workers 0 means 1 (workers or 1)", []string{"--workers", "0"}, nil, Config{Workers: 1}},
		{"UVICORN_WORKERS", nil, map[string]string{"UVICORN_WORKERS": "2"}, Config{Workers: 2}},
		{"the last repeated flag wins", []string{"--port", "1", "--port", "2"}, nil, Config{Port: 2}},
		{"port back from ephemeral", []string{"--port", "0", "--port", "5"}, nil, Config{Port: 5}},
		{"empty env is unset", nil, map[string]string{"UVICORN_PORT": "", "UVICORN_HOST": ""}, Config{}},
		{"timeout 0 is zero seconds, not the default", []string{"--timeout-keep-alive", "0"}, nil, Config{TimeoutKeepAlive: -1}},
		{"graceful 0 is zero seconds, not forever", []string{"--timeout-graceful-shutdown", "0"}, nil, Config{TimeoutGracefulShutdown: -1}},
		{"max age 0 is zero seconds", []string{"--limit-connection-max-age", "0"}, nil, Config{LimitConnectionMaxAge: -1}},
		{"reload delay 0", []string{"--reload-delay", "0"}, nil, Config{ReloadDelay: -1}},
		{"ping interval 0 disables", []string{"--ws-ping-interval", "0"}, nil, Config{WSPingInterval: -1}},
		{"toggle pair, last wins", []string{"--no-access-log", "--access-log"}, nil, Config{}},
		{"no-use-colors", []string{"--no-use-colors"}, nil, Config{UseColors: boolp(false)}},
		{"bool values", []string{"--ws-per-message-deflate", "OFF"}, nil, Config{NoWSPerMessageDeflate: true}},
		{"empty bool value is false", []string{"--ws-per-message-deflate", ""}, nil, Config{NoWSPerMessageDeflate: true}},
		{"header keeps the value verbatim after the first colon", []string{"--header", "A:b:c"}, nil, Config{Headers: [][2]string{{"A", "b:c"}}}},
		{"negative value is taken as the argument", []string{"--ws-ping-timeout", "-1"}, nil, Config{WSPingTimeout: -1}},
		{"unknown UVICORN_ variables are ignored", nil, map[string]string{"UVICORN_NOPE": "1"}, Config{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := parseFlags(tt.args, envFunc(tt.env))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestParseFlagsWEBConcurrencyIsNotResolvedHere(t *testing.T) {
	t.Parallel()
	// WEB_CONCURRENCY and FORWARDED_ALLOW_IPS are read by Config (after the env
	// file), not by the flag parser: the zero value stays the zero value.
	cfg, err := parseFlags(nil, envFunc(map[string]string{"WEB_CONCURRENCY": "3", "FORWARDED_ALLOW_IPS": "*"}))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cfg, Config{}) {
		t.Errorf("got %+v", cfg)
	}
}

// TestParseFlagsErrors expects the messages click prints for the same input
// (verified against click 8.5 and uvicorn's main.py).
func TestParseFlagsErrors(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing")
	tests := []struct {
		name string
		args []string
		env  map[string]string
		want string
	}{
		{"bad int", []string{"--port", "abc"}, nil, "Invalid value for '--port': 'abc' is not a valid integer."},
		{"float is not an int", []string{"--workers", "1.5"}, nil, "Invalid value for '--workers': '1.5' is not a valid integer."},
		{"exponent is not an int", []string{"--port", "1e3"}, nil, "Invalid value for '--port': '1e3' is not a valid integer."},
		{"bad float", []string{"--ws-ping-interval", "z"}, nil, "Invalid value for '--ws-ping-interval': 'z' is not a valid float."},
		{"bad bool", []string{"--ws-per-message-deflate", "maybe"}, nil,
			"Invalid value for '--ws-per-message-deflate': 'maybe' is not a valid boolean. Recognized values: , 0, 1, f, false, n, no, off, on, t, true, y, yes"},
		{"bad choice", []string{"--log-level", "loud"}, nil, "Invalid value for '--log-level': 'loud' is not one of 'critical', 'error', 'warning', 'info', 'debug', 'trace'."},
		{"choice is case sensitive", []string{"--lifespan", "ON"}, nil, "Invalid value for '--lifespan': 'ON' is not one of 'auto', 'on', 'off'."},
		{"bad interface", []string{"--interface", "x"}, nil, "Invalid value for '--interface': 'x' is not one of 'auto', 'asgi3', 'wsgi'."},
		{"wsgi is not supported", []string{"--interface", "wsgi"}, nil, "Invalid value for '--interface': 'wsgi' is not supported"},
		{"range jitter", []string{"--limit-max-requests-jitter", "-1"}, nil, "Invalid value for '--limit-max-requests-jitter': -1 is not in the range x>=0."},
		{"range max age", []string{"--limit-connection-max-age", "-3"}, nil, "Invalid value for '--limit-connection-max-age': -3 is not in the range x>=0."},
		{"range lame duck", []string{"--timeout-lame-duck", "-1"}, nil, "Invalid value for '--timeout-lame-duck': -1 is not in the range x>=0."},
		{"env-file must exist", []string{"--env-file", missing}, nil, "Invalid value for '--env-file': Path '" + missing + "' does not exist."},
		{"log-config must exist", []string{"--log-config", missing}, nil, "Invalid value for '--log-config': Path '" + missing + "' does not exist."},
		{"reload-dir must exist", []string{"--reload-dir", missing}, nil, "Invalid value for '--reload-dir': Path '" + missing + "' does not exist."},
		{"header without a colon", []string{"--header", "abc"}, nil, "Invalid value for '--header': Expected 'Name:Value' format, got 'abc'."},
		{"header without a name", []string{"--header", ":bar"}, nil, "Invalid value for '--header': Expected 'Name:Value' format, got ':bar'."},
		{"unknown option", []string{"--nope"}, nil, "No such option '--nope'."},
		{"short help is not an option", []string{"-h"}, nil, "No such option '-h'."},
		{"no- prefix of a plain flag", []string{"--no-reload"}, nil, "No such option '--no-reload'."},
		{"missing argument", []string{"--host"}, nil, "Option '--host' requires an argument."},
		{"missing argument at the end", []string{"--port", "1", "--uds"}, nil, "Option '--uds' requires an argument."},
		{"flag with a value", []string{"--reload=1"}, nil, "Option '--reload' does not take a value."},
		{"toggle with a value", []string{"--access-log=no"}, nil, "Option '--access-log' does not take a value."},
		{"negated toggle with a value", []string{"--no-access-log=no"}, nil, "Option '--no-access-log' does not take a value."},
		{"positional", []string{"main:app"}, nil, "Got unexpected extra argument (main:app)"},
		{"positionals", []string{"a", "b"}, nil, "Got unexpected extra arguments (a b)"},
		{"after --", []string{"--", "--host"}, nil, "Got unexpected extra argument (--host)"},
		{"bad env int", nil, map[string]string{"UVICORN_PORT": "x"}, "Invalid value for '--port': 'x' is not a valid integer."},
		{"bad env bool", nil, map[string]string{"UVICORN_RELOAD": "x"}, "Invalid value for '--reload': 'x' is not a valid boolean."},
		{"bad env choice", nil, map[string]string{"UVICORN_LIFESPAN": "x"}, "Invalid value for '--lifespan': 'x' is not one of 'auto', 'on', 'off'."},
		{"bad env header", nil, map[string]string{"UVICORN_HEADERS": "a:b nocolon"}, "Invalid value for '--header': Expected 'Name:Value' format, got 'nocolon'."},
		{"the first error wins", []string{"--port", "x", "--workers", "y"}, nil, "'--port'"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := parseFlags(tt.args, envFunc(tt.env))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
			var ce *ConfigError
			if !errors.As(err, &ce) {
				t.Errorf("want a *ConfigError, got %T", err)
			}
		})
	}
}

func TestParseFlagsHelpAndVersion(t *testing.T) {
	t.Parallel()
	if _, err := parseFlags([]string{"--help"}, envFunc(nil)); !errors.Is(err, flag.ErrHelp) {
		t.Errorf("--help: %v", err)
	}
	// --help is eager: a later (or earlier) bad value does not hide it.
	if _, err := parseFlags([]string{"--port", "x", "--help"}, envFunc(nil)); !errors.Is(err, flag.ErrHelp) {
		t.Errorf("--port x --help: %v", err)
	}
	if _, err := parseFlags([]string{"--version"}, envFunc(nil)); !errors.Is(err, errVersion) {
		t.Errorf("--version: %v", err)
	}
	// ...but an unknown option is a parse error that comes first.
	if _, err := parseFlags([]string{"--nope", "--help"}, envFunc(nil)); errors.Is(err, flag.ErrHelp) {
		t.Errorf("--nope --help: %v", err)
	}
}

func TestParseFlagsUsesProcessEnvironment(t *testing.T) {
	t.Setenv("UVICORN_PORT", "8123")
	t.Setenv("UVICORN_HOST", "")
	cfg, err := ParseFlags([]string{"--log-level", "debug"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 8123 || cfg.LogLevel != "debug" || cfg.Host != "" {
		t.Errorf("cfg = %+v", cfg)
	}
}

func TestEnvVarNamesFollowClick(t *testing.T) {
	t.Parallel()
	// click derives the variable from the parameter name, not the flag:
	// --reload-dir is UVICORN_RELOAD_DIRS and --header is UVICORN_HEADERS.
	for flagName, env := range map[string]string{
		"--reload-dir": "UVICORN_RELOAD_DIRS", "--reload-include": "UVICORN_RELOAD_INCLUDES",
		"--reload-exclude": "UVICORN_RELOAD_EXCLUDES", "--header": "UVICORN_HEADERS",
		"--access-log": "UVICORN_ACCESS_LOG", "--no-access-log": "UVICORN_ACCESS_LOG",
		"--h11-max-incomplete-event-size": "UVICORN_H11_MAX_INCOMPLETE_EVENT_SIZE",
	} {
		var found bool
		for _, o := range allOptions() {
			if o.flag == flagName || o.neg == flagName {
				found = true
				if got := o.envName(); got != env {
					t.Errorf("%s: env = %q, want %q", flagName, got, env)
				}
			}
		}
		if !found {
			t.Errorf("no option %s", flagName)
		}
	}
}

func TestHelpTextMatchesUvicorn(t *testing.T) {
	t.Parallel()
	// testdata/help_uvicorn.golden.txt is `uvicorn --help` of the reference
	// (uvicorn 0.54 with click 8.5, 80 columns). Only the usage line differs:
	// there is no APP argument here.
	want, err := os.ReadFile("testdata/help_uvicorn.golden.txt")
	if err != nil {
		t.Fatal(err)
	}
	wantBody := string(want)[strings.Index(string(want), "\n\nOptions:")+2:]
	got := renderHelp("PROG", true)
	if !strings.HasPrefix(got, "Usage: PROG [OPTIONS]\n\n") {
		t.Fatalf("usage line: %q", got[:min(len(got), 60)])
	}
	gotBody := got[strings.Index(got, "\n\nOptions:")+2:]
	if gotBody != wantBody {
		gl, wl := strings.Split(gotBody, "\n"), strings.Split(wantBody, "\n")
		for i := 0; i < len(gl) && i < len(wl); i++ {
			if gl[i] != wl[i] {
				t.Fatalf("help differs at line %d\n got: %q\nwant: %q", i+1, gl[i], wl[i])
			}
		}
		t.Fatalf("help differs in length: got %d lines, want %d", len(gl), len(wl))
	}
}

func TestHelpTextNamesNothingFromPython(t *testing.T) {
	t.Parallel()
	// The option texts that are specific to the Python implementation say what Go does.
	got := helpText("PROG")
	for _, bad := range []string{"*.py", ".py[cod]", "watchfiles", "OpenSSL's"} {
		if strings.Contains(got, bad) {
			t.Errorf("--help still says %q:\n%s", bad, got)
		}
	}
	for _, want := range []string{"'*.go'", "'*_test.go'", "crypto/tls"} {
		if !strings.Contains(got, want) {
			t.Errorf("--help lacks %q", want)
		}
	}
}

func TestPythonTextwrap(t *testing.T) {
	t.Parallel()
	// Behaviour of textwrap.wrap(width=44, replace_whitespace=False) that the
	// help formatter relies on.
	tests := []struct {
		in    string
		width int
		want  []string
	}{
		{"Bind socket to this host.  [default: 127.0.0.1]", 44, []string{"Bind socket to this host.  [default:", "127.0.0.1]"}},
		{"see `--reload-exclude` here", 14, []string{"see `--reload-", "exclude` here"}},
		{"aaaa bbbb", 4, []string{"aaaa", "bbbb"}},
		{"abcdefghij", 4, []string{"abcd", "efgh", "ij"}},
		{"", 10, nil},
		{"X-Forwarded-Proto, X-Forwarded-For", 20, []string{"X-Forwarded-Proto,", "X-Forwarded-For"}},
	}
	for _, tt := range tests {
		if got := pyWrap(tt.in, tt.width); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("pyWrap(%q, %d) = %q, want %q", tt.in, tt.width, got, tt.want)
		}
	}
}

func TestRunMainVersion(t *testing.T) {
	t.Parallel()
	var out, errOut strings.Builder
	if code := runMain(plainHandler(), []string{"--version"}, &out, &errOut); code != 0 {
		t.Errorf("code = %d", code)
	}
	if !strings.HasPrefix(out.String(), "Running uvicorn ") {
		t.Errorf("out = %q", out.String())
	}
}

func TestRunMainUsageErrorFormat(t *testing.T) {
	t.Parallel()
	var out, errOut strings.Builder
	code := runMain(plainHandler(), []string{"--port", "abc"}, &out, &errOut)
	if code != 2 {
		t.Errorf("code = %d", code)
	}
	prog := progName()
	want := "Usage: " + prog + " [OPTIONS]\nTry '" + prog + " --help' for help.\n\nError: Invalid value for '--port': 'abc' is not a valid integer.\n"
	if errOut.String() != want {
		t.Errorf("stderr = %q\nwant     %q", errOut.String(), want)
	}
	if out.Len() != 0 {
		t.Errorf("stdout = %q", out.String())
	}
}

func TestRunMainValidatesTheConfig(t *testing.T) {
	t.Parallel()
	// Semantic errors of Config.Validate are usage errors (exit 2) too.
	for _, args := range [][]string{{"--port", "70000"}, {"--ssl-keyfile", "k.pem"}, {"--ws", "x"}, {"--ssl-cert-reqs", "9"}} {
		var out, errOut strings.Builder
		if code := runMain(plainHandler(), args, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "Error: Invalid value for") {
			t.Errorf("%v: code = %d, stderr = %q", args, code, errOut.String())
		}
	}
}

func TestSecondsConversions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		got, want time.Duration
	}{
		{secondsOption(0), -1},
		{secondsOption(-5), -1},
		{secondsOption(3), 3 * time.Second},
		{floatSecondsOption(0), -1},
		{floatSecondsOption(0.25), 250 * time.Millisecond},
		{floatSecondsOption(-1), -1},
	}
	for i, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("case %d: got %v, want %v", i, tt.got, tt.want)
		}
	}
}

func FuzzParseFlags(f *testing.F) {
	f.Add("--host\x00127.0.0.1\x00--port\x008000")
	f.Add("--no-access-log\x00--header\x00a:b")
	f.Add("--port=1\x00--")
	f.Add("--workers\x00x")
	f.Add("-\x00--\x00--=")
	f.Add("--ws-ping-interval\x00nan")
	env := envFunc(nil)
	f.Fuzz(func(t *testing.T, s string) {
		args := strings.Split(s, "\x00")
		// Must never panic; a Config that parses must also validate or fail
		// cleanly.
		cfg, err := parseFlags(args, env)
		if err == nil {
			_ = cfg.Validate()
		}
	})
}
