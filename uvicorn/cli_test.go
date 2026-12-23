package uvicorn

import (
	"bytes"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
)

// goldenFlagNames returns every long option name that `uvicorn --help` lists
// (testdata/help_uvicorn.golden.txt, generated from the reference).
func goldenFlagNames(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile("testdata/help_uvicorn.golden.txt")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`--[a-z0-9-]+`)
	var names []string
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, "  --") {
			continue // a wrapped help line or a heading
		}
		label, _, _ := strings.Cut(line[2:], "  ") // the label ends at the first two blanks
		names = append(names, re.FindAllString(label, -1)...)
	}
	sort.Strings(names)
	return names
}

// TestCLIFlagNamesMatchUvicornHelp compares the flag names of uvicorn's real
// --help with the option table and with the rows of the test table, in both
// directions, so that a missing or misspelled flag cannot slip through.
func TestCLIFlagNamesMatchUvicornHelp(t *testing.T) {
	t.Parallel()
	golden := goldenFlagNames(t)
	if len(golden) < 50 {
		t.Fatalf("golden parse found only %d flags: %v", len(golden), golden)
	}

	var table []string
	for _, o := range optionTable {
		table = append(table, o.flag)
		if o.neg != "" {
			table = append(table, o.neg)
		}
	}
	sort.Strings(table)
	if !reflect.DeepEqual(table, golden) {
		t.Errorf("option table flags differ from uvicorn --help\n table: %v\ngolden: %v", table, golden)
	}

	// Every flag of the golden help is exercised by a row, and every row names
	// a flag that exists (rows of toggles name their "--no-" form).
	rowFlags := map[string]bool{}
	for _, row := range optionRows() {
		if row.flag != "" {
			rowFlags[row.flag] = true
		}
	}
	for _, o := range optionTable {
		switch o.kind {
		case kHelp, kVersion:
			continue
		}
		if !rowFlags[o.flag] && !rowFlags[o.neg] {
			t.Errorf("no test row for %s", o.flag)
		}
	}
	known := map[string]bool{}
	for _, n := range golden {
		known[n] = true
	}
	for f := range rowFlags {
		if !known[f] {
			t.Errorf("test row for %s, which uvicorn does not have", f)
		}
	}
}

// TestCLIEnvNames: the variable of every option is UVICORN_ and the upper-cased
// click parameter name (auto_envvar_prefix).
func TestCLIEnvNames(t *testing.T) {
	t.Parallel()
	byFlag := map[string]string{}
	for _, row := range optionRows() {
		if row.flag != "" && row.env != "" {
			byFlag[row.flag] = row.env
		}
	}
	for _, o := range optionTable {
		switch o.kind {
		case kHelp, kVersion:
			if o.apply != nil {
				t.Errorf("%s must not store anything", o.flag)
			}
			continue
		}
		want, ok := byFlag[o.flag]
		if !ok {
			want, ok = byFlag[o.neg]
		}
		if !ok {
			t.Errorf("no row for %s", o.flag)
			continue
		}
		if got := o.envName(); got != want {
			t.Errorf("%s: env %s, want %s", o.flag, got, want)
		}
		if strings.ContainsAny(o.envName(), "-abcdefghijklmnopqrstuvwxyz") {
			t.Errorf("%s: env name %q must be upper case with underscores", o.flag, o.envName())
		}
	}
}

// TestCLIAcceptedAndIgnored: a flag that is accepted but ignored is a
// deliberate, listed exception.
func TestCLIAcceptedAndIgnored(t *testing.T) {
	t.Parallel()
	var ignored []string
	for _, o := range optionTable {
		if o.apply == nil && o.kind != kHelp && o.kind != kVersion {
			ignored = append(ignored, o.flag)
		}
	}
	sort.Strings(ignored)
	// --interface is not in the list: it is validated, and wsgi is rejected.
	want := []string{"--app-dir", "--factory", "--http", "--loop", "--reset-contextvars"}
	if !reflect.DeepEqual(ignored, want) {
		t.Errorf("accepted and ignored options = %v, want %v", ignored, want)
	}
}

// TestCLINoSuchOptionSuggestions: click reports the close matches of an unknown
// long option (difflib.get_close_matches over every long name, n=3, cutoff 0.6,
// shown sorted). The expectations were produced with Python's difflib over the
// names of the real --help.
func TestCLINoSuchOptionSuggestions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		word string
		want []string
	}{
		{"--nope", []string{"--loop"}},
		{"--hots", []string{"--host", "--http", "--port"}},
		{"--rel", []string{"--help", "--reload"}},
		{"--reloa", []string{"--reload", "--reload-delay", "--reload-dir"}},
		{"--no-reloadd", []string{"--reload", "--reload-delay", "--reload-dir"}},
		{"--prt", []string{"--port"}},
		{"--worker", []string{"--workers"}},
		{"--workerz", []string{"--workers"}},
		{"--log", []string{"--backlog", "--log-level", "--loop"}},
		{"--loglevel", []string{"--log-level"}},
		{"--log-levl", []string{"--log-level"}},
		{"--ssl", []string{"--uds", "--ws"}},
		{"--ssl-key", []string{"--ssl-ciphers", "--ssl-keyfile", "--ssl-version"}},
		{"--timeout", []string{"--timeout-keep-alive", "--timeout-lame-duck", "--ws-ping-timeout"}},
		{"--no-server", []string{"--log-level", "--no-server-header", "--server-header"}},
		{"--proxy", []string{"--port", "--proxy-headers"}},
		{"--forwarded-ips", []string{"--forwarded-allow-ips"}},
		{"--h", []string{"--help", "--host", "--http"}},
		{"--hel", []string{"--header", "--help", "--reload"}},
		{"--versio", []string{"--ssl-version", "--version"}},
		{"--env", []string{"--env-file"}},
		{"--envfile", []string{"--env-file", "--ssl-certfile", "--ssl-keyfile"}},
		{"--header-x", []string{"--date-header", "--header", "--server-header"}},
		{"--limit", nil},
		{"--reset-contextvar", []string{"--reset-contextvars"}},
		{"--facto", []string{"--backlog", "--factory"}},
		{"--app_dir", []string{"--app-dir"}},
		{"--ws-ping", []string{"--ws", "--ws-ping-interval", "--ws-ping-timeout"}},
		{"--max-requests", []string{"--limit-max-requests", "--limit-max-requests-jitter", "--ws-max-queue"}},
		{"--keep-alive", []string{"--timeout-keep-alive"}},
		{"--access", []string{"--access-log", "--no-access-log"}},
		{"--no-access", []string{"--access-log", "--no-access-log"}},
		{"--colors", []string{"--no-use-colors", "--use-colors"}},
		{"--uds-path", []string{"--root-path", "--uds"}},
		{"--x", nil},
		{"--lifespans", []string{"--lifespan"}},
		{"--interfaces", []string{"--interface"}},
		{"--reload-dirs", []string{"--reload", "--reload-delay", "--reload-dir"}},
		{"--limit-concurrency-x", []string{"--limit-concurrency", "--limit-connection-max-age"}},
		{"--a", nil},
	}
	for _, tt := range tests {
		t.Run(tt.word, func(t *testing.T) {
			t.Parallel()
			_, err := parseFlags([]string{tt.word}, envFunc(nil))
			want := "No such option '" + tt.word + "'."
			switch len(tt.want) {
			case 0:
			case 1:
				want += " Did you mean '" + tt.want[0] + "'?"
			default:
				want += " (Did you mean one of: '" + strings.Join(tt.want, "', '") + "'?)"
			}
			if err == nil || !strings.HasSuffix(err.Error(), want) || !strings.HasPrefix(err.Error(), "No such option") {
				t.Errorf("err = %v\nwant   %s", err, want)
			}
		})
	}
	// A value after = does not take part in the lookup.
	_, err := parseFlags([]string{"--hots=1"}, envFunc(nil))
	if err == nil || err.Error() != "No such option '--hots'. (Did you mean one of: '--host', '--http', '--port'?)" {
		t.Errorf("err = %v", err)
	}
	// Short options get no suggestions.
	_, err = parseFlags([]string{"-p"}, envFunc(nil))
	if err == nil || err.Error() != "No such option '-p'." {
		t.Errorf("err = %v", err)
	}
}

// TestCLIClickCornerCases pins behaviour that was checked against the real
// uvicorn 0.54 / click 8.5 (exit code 2 and the text after "Error: ").
func TestCLIClickCornerCases(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	bad := []struct {
		name string
		args []string
		env  map[string]string
		want string
	}{
		{"range option, not an integer", []string{"--limit-max-requests-jitter", "1.5"}, nil,
			"Invalid value for '--limit-max-requests-jitter': '1.5' is not a valid integer range."},
		{"range option, text", []string{"--limit-connection-max-age", "x"}, nil,
			"Invalid value for '--limit-connection-max-age': 'x' is not a valid integer range."},
		{"range option, text in the env", nil, map[string]string{"UVICORN_TIMEOUT_LAME_DUCK": "x"},
			"Invalid value for '--timeout-lame-duck': 'x' is not a valid integer range."},
		{"hex is not an integer", []string{"--port", "0x10"}, nil, "Invalid value for '--port': '0x10' is not a valid integer."},
		{"hex float", []string{"--ws-ping-interval", "0x1p-2"}, nil, "Invalid value for '--ws-ping-interval': '0x1p-2' is not a valid float."},
		{"double underscore", []string{"--port", "1__0"}, nil, "Invalid value for '--port': '1__0' is not a valid integer."},
		{"leading underscore", []string{"--port", "_10"}, nil, "Invalid value for '--port': '_10' is not a valid integer."},
		{"trailing underscore", []string{"--port", "10_"}, nil, "Invalid value for '--port': '10_' is not a valid integer."},
		{"bare dash is a positional", []string{"-"}, nil, "Got unexpected extra argument (-)"},
		{"clustered short options report the first", []string{"-foo"}, nil, "No such option '-f'."},
		{"bad env bool for a toggle", nil, map[string]string{"UVICORN_ACCESS_LOG": "x"},
			"Invalid value for '--access-log': 'x' is not a valid boolean."},
		{"bad env fd", nil, map[string]string{"UVICORN_FD": "x"}, "Invalid value for '--fd': 'x' is not a valid integer."},
		{"missing env path", nil, map[string]string{"UVICORN_RELOAD_DIRS": filepath.Join(dir, "none")},
			"Invalid value for '--reload-dir': Path '" + filepath.Join(dir, "none") + "' does not exist."},
		{"a bad value after a good one", []string{"--port", "1", "--port", "x"}, nil, "Invalid value for '--port': 'x' is not a valid integer."},
	}
	for _, tt := range bad {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := parseFlags(tt.args, envFunc(tt.env))
			if err == nil || !strings.HasPrefix(err.Error(), tt.want[:min(len(tt.want), 60)]) || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v\nwant   %s", err, tt.want)
			}
		})
	}

	good := []struct {
		name string
		args []string
		env  map[string]string
		get  func(Config) any
		want any
	}{
		{"underscores in an integer", []string{"--port", "1_000"}, nil, func(c Config) any { return c.Port }, 1000},
		{"white space around an integer", []string{"--port", " 5 "}, nil, func(c Config) any { return c.Port }, 5},
		{"plus sign", []string{"--port", "+5"}, nil, func(c Config) any { return c.Port }, 5},
		{"white space in the env", nil, map[string]string{"UVICORN_PORT": " 7 "}, func(c Config) any { return c.Port }, 7},
		{"value with equals signs", []string{"--host=a=b"}, nil, func(c Config) any { return c.Host }, "a=b"},
		{"dot float", []string{"--reload-delay", ".5"}, nil, func(c Config) any { return c.ReloadDelay.Seconds() }, 0.5},
		{"trailing dot float", []string{"--reload-delay", "5."}, nil, func(c Config) any { return c.ReloadDelay.Seconds() }, 5.0},
		{"exponent float", []string{"--reload-delay", "1e2"}, nil, func(c Config) any { return c.ReloadDelay.Seconds() }, 100.0},
		{"underscores in a float", []string{"--reload-delay", "1_0.5"}, nil, func(c Config) any { return c.ReloadDelay.Seconds() }, 10.5},
		{"-- ends the options", []string{"--"}, nil, func(c Config) any { return c.Host }, ""},
	}
	for _, tt := range good {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg, err := parseFlags(tt.args, envFunc(tt.env))
			if err != nil {
				t.Fatal(err)
			}
			if got := tt.get(cfg); got != tt.want {
				t.Errorf("got %#v, want %#v", got, tt.want)
			}
		})
	}
}

// TestCLIUsageBlock: click prints "Usage: ... Try ..." before the error when
// it has a context (an unknown option, a bad value, extra arguments), and
// nothing but the error line for "requires an argument" and "does not take a
// value", which it raises from the parser without one.
func TestCLIUsageBlock(t *testing.T) {
	t.Parallel()
	prog := progName()
	usage := "Usage: " + prog + " [OPTIONS]\nTry '" + prog + " --help' for help.\n\n"
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"no such option", []string{"--nope"}, usage + "Error: No such option '--nope'. Did you mean '--loop'?\n"},
		{"bad value", []string{"--port", "x"}, usage + "Error: Invalid value for '--port': 'x' is not a valid integer.\n"},
		{"extra argument", []string{"app"}, usage + "Error: Got unexpected extra argument (app)\n"},
		{"requires an argument", []string{"--port"}, "Error: Option '--port' requires an argument.\n"},
		{"does not take a value", []string{"--reload=1"}, "Error: Option '--reload' does not take a value.\n"},
		{"does not take a value (toggle)", []string{"--no-access-log=x"}, "Error: Option '--no-access-log' does not take a value.\n"},
		{"semantic error", []string{"--port", "70000"}, usage + "Error: Invalid value for '--port': 70000 is not in the range 0<=x<=65535.\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var out, errOut bytes.Buffer
			if code := runMain(plainHandler(), tt.args, &out, &errOut); code != 2 {
				t.Errorf("code = %d", code)
			}
			if errOut.String() != tt.want {
				t.Errorf("stderr = %q\nwant     %q", errOut.String(), tt.want)
			}
			if out.Len() != 0 {
				t.Errorf("stdout = %q", out.String())
			}
		})
	}
}

// TestCLIPrecedence: flag, then UVICORN_* variable, then the default; the
// variables WEB_CONCURRENCY and FORWARDED_ALLOW_IPS are the fallbacks of
// --workers and --forwarded-allow-ips, below their own UVICORN_ variable.
func TestCLIPrecedence(t *testing.T) {
	t.Parallel()
	resolve := func(args []string, env map[string]string) Config {
		t.Helper()
		cfg, err := parseFlags(args, envFunc(env))
		if err != nil {
			t.Fatal(err)
		}
		c, _, _, err := cfg.prepare(mapEnv(copyMap(env)))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	t.Run("workers", func(t *testing.T) {
		t.Parallel()
		if got := resolve(nil, nil).Workers; got != 1 {
			t.Errorf("default = %d", got)
		}
		if got := resolve(nil, map[string]string{"WEB_CONCURRENCY": "3"}).Workers; got != 3 {
			t.Errorf("WEB_CONCURRENCY = %d", got)
		}
		if got := resolve(nil, map[string]string{"WEB_CONCURRENCY": "3", "UVICORN_WORKERS": "5"}).Workers; got != 5 {
			t.Errorf("UVICORN_WORKERS = %d", got)
		}
		if got := resolve([]string{"--workers", "7"}, map[string]string{"WEB_CONCURRENCY": "3", "UVICORN_WORKERS": "5"}).Workers; got != 7 {
			t.Errorf("--workers = %d", got)
		}
		// uvicorn: "workers or 1", so an explicit 0 does not fall back to WEB_CONCURRENCY.
		if got := resolve([]string{"--workers", "0"}, map[string]string{"WEB_CONCURRENCY": "3"}).Workers; got != 1 {
			t.Errorf("--workers 0 = %d", got)
		}
	})
	t.Run("forwarded allow ips", func(t *testing.T) {
		t.Parallel()
		if got := resolve(nil, nil).ForwardedAllowIPs; !reflect.DeepEqual(got, []string{"127.0.0.1", "::1"}) {
			t.Errorf("default = %q", got)
		}
		if got := resolve(nil, map[string]string{"FORWARDED_ALLOW_IPS": "10.0.0.1"}).ForwardedAllowIPs; !reflect.DeepEqual(got, []string{"10.0.0.1"}) {
			t.Errorf("FORWARDED_ALLOW_IPS = %q", got)
		}
		env := map[string]string{"FORWARDED_ALLOW_IPS": "10.0.0.1", "UVICORN_FORWARDED_ALLOW_IPS": "10.0.0.2"}
		if got := resolve(nil, env).ForwardedAllowIPs; !reflect.DeepEqual(got, []string{"10.0.0.2"}) {
			t.Errorf("UVICORN_FORWARDED_ALLOW_IPS = %q", got)
		}
		if got := resolve([]string{"--forwarded-allow-ips", "*"}, env).ForwardedAllowIPs; !reflect.DeepEqual(got, []string{"*"}) {
			t.Errorf("--forwarded-allow-ips = %q", got)
		}
	})
	t.Run("log level and port", func(t *testing.T) {
		t.Parallel()
		c := resolve(nil, nil)
		if c.LogLevel != "info" || c.Port != 8000 || c.Host != "127.0.0.1" {
			t.Errorf("defaults: %q %d %q", c.LogLevel, c.Port, c.Host)
		}
		env := map[string]string{"UVICORN_LOG_LEVEL": "debug", "UVICORN_PORT": "9000"}
		c = resolve(nil, env)
		if c.LogLevel != "debug" || c.Port != 9000 {
			t.Errorf("env: %q %d", c.LogLevel, c.Port)
		}
		c = resolve([]string{"--log-level", "error", "--port", "9100"}, env)
		if c.LogLevel != "error" || c.Port != 9100 {
			t.Errorf("flags: %q %d", c.LogLevel, c.Port)
		}
	})
	t.Run("a toggle flag beats the variable in either direction", func(t *testing.T) {
		t.Parallel()
		if c := resolve([]string{"--access-log"}, map[string]string{"UVICORN_ACCESS_LOG": "false"}); c.NoAccessLog {
			t.Error("--access-log must win over UVICORN_ACCESS_LOG=false")
		}
		if c := resolve([]string{"--no-access-log"}, map[string]string{"UVICORN_ACCESS_LOG": "true"}); !c.NoAccessLog {
			t.Error("--no-access-log must win over UVICORN_ACCESS_LOG=true")
		}
		if c := resolve(nil, map[string]string{"UVICORN_ACCESS_LOG": "0"}); !c.NoAccessLog {
			t.Error("UVICORN_ACCESS_LOG=0 must disable the access log")
		}
	})
}

func copyMap(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// TestCLIEnvFile: --env-file is loaded when the Config is prepared, after the
// command line has been read (uvicorn Config.__init__). It fills in variables
// that are not set, never overrides the real environment, and cannot change
// what a UVICORN_* variable meant to the parser.
func TestCLIEnvFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	file := filepath.Join(dir, ".env")
	writeFile(t, file, "# a comment\nexport WEB_CONCURRENCY=\"4\"\nFORWARDED_ALLOW_IPS='10.9.9.9' # trailing\nUVICORN_PORT=9999\nAPP_NAME=demo\n")

	prepare := func(args []string, env map[string]string) (Config, map[string]string) {
		t.Helper()
		e := copyMap(env)
		cfg, err := parseFlags(args, envFunc(e))
		if err != nil {
			t.Fatal(err)
		}
		c, _, _, err := cfg.prepare(mapEnv(e))
		if err != nil {
			t.Fatal(err)
		}
		return c, e
	}

	c, e := prepare([]string{"--env-file", file}, nil)
	if c.Workers != 4 || !reflect.DeepEqual(c.ForwardedAllowIPs, []string{"10.9.9.9"}) {
		t.Errorf("workers = %d, ips = %q", c.Workers, c.ForwardedAllowIPs)
	}
	if e["APP_NAME"] != "demo" {
		t.Errorf("the file must populate the environment for the application: %v", e)
	}
	if c.Port != 8000 {
		t.Errorf("UVICORN_PORT in the env file must not reach the parser (uvicorn parses first): port = %d", c.Port)
	}

	// The real environment wins over the file (python-dotenv override=False).
	c, e = prepare([]string{"--env-file", file}, map[string]string{"WEB_CONCURRENCY": "2", "APP_NAME": "real"})
	if c.Workers != 2 || e["APP_NAME"] != "real" {
		t.Errorf("workers = %d, APP_NAME = %q", c.Workers, e["APP_NAME"])
	}
	// The command line wins over both.
	c, _ = prepare([]string{"--env-file", file, "--workers", "6", "--forwarded-allow-ips", "*"}, nil)
	if c.Workers != 6 || !reflect.DeepEqual(c.ForwardedAllowIPs, []string{"*"}) {
		t.Errorf("workers = %d, ips = %q", c.Workers, c.ForwardedAllowIPs)
	}
	// UVICORN_ENV_FILE is the variable of --env-file.
	c, _ = prepare(nil, map[string]string{"UVICORN_ENV_FILE": file})
	if c.Workers != 4 {
		t.Errorf("UVICORN_ENV_FILE: workers = %d", c.Workers)
	}
}

// TestCLIMainFlow drives runMain end to end for the outcomes that depend on the
// parsed and resolved Config.
func TestCLIMainFlow(t *testing.T) {
	// Workers above 1 start a supervisor that runs the program again (supervisor_unix_test.go
	// covers it with real processes): not from here. With --reload the workers are ignored, as
	// in uvicorn, so the option that is reported is the reload.
	t.Run("--env-file with WEB_CONCURRENCY above 1 and --reload reports the unimplemented option", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), ".env")
		writeFile(t, file, "WEB_CONCURRENCY=2\n")
		// python-dotenv keeps a variable that is already set, even an empty one.
		t.Setenv("WEB_CONCURRENCY", "") // registers the restore
		os.Unsetenv("WEB_CONCURRENCY")
		var out, errOut bytes.Buffer
		code := runMain(plainHandler(), []string{"--env-file", file, "--port", "0", "--reload"}, &out, &errOut)
		if code == 0 || !strings.Contains(errOut.String(), "reload") {
			t.Errorf("code = %d, stderr = %q", code, errOut.String())
		}
	})
	t.Run("an unimplemented option is an error, not a no-op", func(t *testing.T) {
		for _, args := range [][]string{
			{"--reload"}, {"--reload", "--workers", "2"},
		} {
			var out, errOut bytes.Buffer
			code := runMain(plainHandler(), append([]string{"--port", "0"}, args...), &out, &errOut)
			if code == 0 || errOut.Len() == 0 {
				t.Errorf("%v: code = %d, stderr = %q", args, code, errOut.String())
			}
		}
	})
	t.Run("the limits and the logging options reach the Config", func(t *testing.T) {
		cfg, err := parseFlags([]string{"--limit-concurrency", "5", "--limit-max-requests", "7", "--limit-max-requests-jitter", "3",
			"--limit-connection-max-age", "9", "--log-level", "trace", "--no-access-log", "--use-colors"}, func(string) string { return "" })
		if err != nil {
			t.Fatal(err)
		}
		if cfg.LimitConcurrency != 5 || cfg.LimitMaxRequests != 7 || cfg.LimitMaxRequestsJitter != 3 ||
			cfg.LimitConnectionMaxAge != 9*time.Second || cfg.LogLevel != "trace" || !cfg.NoAccessLog ||
			cfg.UseColors == nil || !*cfg.UseColors {
			t.Errorf("%+v", cfg)
		}
		cfg, err = parseFlags([]string{"--limit-connection-max-age", "0"}, func(string) string { return "" })
		if err != nil || cfg.LimitConnectionMaxAge >= 0 {
			t.Errorf("0 seconds is a negative Duration: %v %v", cfg.LimitConnectionMaxAge, err)
		}
		env := map[string]string{"UVICORN_LIMIT_CONCURRENCY": "4", "UVICORN_LIMIT_MAX_REQUESTS": "8", "UVICORN_LOG_CONFIG": ""}
		cfg, err = parseFlags(nil, func(k string) string { return env[k] })
		if err != nil || cfg.LimitConcurrency != 4 || cfg.LimitMaxRequests != 8 {
			t.Errorf("env: %+v %v", cfg, err)
		}
	})
	t.Run("a bad ssl option is a startup error naming the option", func(t *testing.T) {
		var out, errOut bytes.Buffer
		code := runMain(plainHandler(), []string{"--port", "0", "--ssl-certfile", "nope.pem", "--ssl-keyfile", "nope.key"}, &out, &errOut)
		if code != 1 || !strings.Contains(errOut.String(), "Invalid value for '--ssl-certfile'") {
			t.Errorf("code = %d, stderr = %q", code, errOut.String())
		}
	})
	t.Run("help lists every flag of uvicorn", func(t *testing.T) {
		var out, errOut bytes.Buffer
		if code := runMain(plainHandler(), []string{"--help"}, &out, &errOut); code != 0 {
			t.Fatalf("code = %d", code)
		}
		for _, name := range goldenFlagNames(t) {
			if !strings.Contains(out.String(), name) {
				t.Errorf("--help lacks %s", name)
			}
		}
		if errOut.Len() != 0 {
			t.Errorf("stderr = %q", errOut.String())
		}
	})
	t.Run("version is eager", func(t *testing.T) {
		var out, errOut bytes.Buffer
		if code := runMain(plainHandler(), []string{"--port", "x", "--version"}, &out, &errOut); code != 0 || !strings.HasPrefix(out.String(), "Running uvicorn ") {
			t.Errorf("code = %d, out = %q, err = %q", code, out.String(), errOut.String())
		}
	})
}

func TestCLIParseFlagsPublic(t *testing.T) {
	t.Parallel()
	if _, err := ParseFlags([]string{"--help"}); !errors.Is(err, flag.ErrHelp) {
		t.Errorf("err = %v", err)
	}
}

func FuzzParseFlagsEnv(f *testing.F) {
	f.Add("--port\x00x", "UVICORN_PORT", "1")
	f.Add("--header\x00a:b", "UVICORN_HEADERS", "c:d e:f")
	f.Add("--no-access-log", "UVICORN_ACCESS_LOG", "maybe")
	f.Add("--hots=\x00--", "UVICORN_RELOAD_DIRS", "")
	f.Add("-\x00--=\x00-x", "UVICORN_WORKERS", "1_0")
	f.Fuzz(func(t *testing.T, argv, key, val string) {
		env := envFunc(map[string]string{key: val})
		// The parser must not panic, and every error has a message.
		cfg, err := parseFlags(strings.Split(argv, "\x00"), env)
		if err == nil {
			if _, _, _, err = cfg.prepare(noEnv()); err == nil {
				return
			}
		}
		if err.Error() == "" {
			t.Errorf("empty error for %q", argv)
		}
	})
}

// TestCloseMatchesIsDifflib: values from Python's difflib.
func TestCloseMatchesIsDifflib(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		a, b string
		want float64
	}{
		{"abcd", "bcde", 0.75},
		{"private", "pirate", 0.769231},
		{"--reload", "--reloa", 0.933333},
		{"aaaa", "aa", 0.666667},
		{"abxcd", "abcd", 0.888889},
		{"", "", 1},
		{"a", "", 0},
		{"--ws-ping-timeout", "--ws-ping", 0.692308},
	} {
		if got := matchRatio([]rune(tt.a), []rune(tt.b)); got < tt.want-1e-6 || got > tt.want+1e-6 {
			t.Errorf("ratio(%q, %q) = %f, want %f", tt.a, tt.b, got, tt.want)
		}
	}
	if got := closeMatches("appel", []string{"ape", "apple", "peach", "puppy"}); !reflect.DeepEqual(got, []string{"apple", "ape"}) {
		t.Errorf("got %v", got)
	}
	// Equal scores: the larger string first, at most three.
	if got := closeMatches("ab", []string{"abc", "abd", "abe", "abf", "abg"}); !reflect.DeepEqual(got, []string{"abg", "abf", "abe"}) {
		t.Errorf("got %v", got)
	}
}
