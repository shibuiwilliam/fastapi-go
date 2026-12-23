package uvicorn

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

// This file tests the logging of P8-08: uvicorn's formats (testdata/log_golden.json
// is what the real uvicorn prints, see gen_log_golden.py), the dictConfig subset
// that --log-config reads, and the escaping of untrusted text.

type goldenCall struct {
	Logger       string `json:"logger"`
	Level        int    `json:"level"`
	Msg          string `json:"msg"`
	Args         []any  `json:"args"`
	ColorMessage string `json:"color_message"`
	Access       []any  `json:"access"`
}

type goldenCase struct {
	Name      string          `json:"name"`
	UseColors *bool           `json:"use_colors"`
	LogLevel  string          `json:"log_level"`
	AccessLog *bool           `json:"access_log"`
	TTY       bool            `json:"tty"`
	LogConfig json.RawMessage `json:"log_config"`
	Calls     []goldenCall    `json:"calls"`
	Stdout    string          `json:"stdout"`
	Stderr    string          `json:"stderr"`
}

type goldenBad struct {
	Name      string          `json:"name"`
	LogConfig json.RawMessage `json:"log_config"`
	PyError   string          `json:"python_error"`
}

type logGolden struct {
	Python  string            `json:"python"`
	Phrases map[string]string `json:"phrases"`
	Cases   []goldenCase      `json:"cases"`
	Bad     []goldenBad       `json:"bad"`
}

func loadLogGolden(t testing.TB) logGolden {
	t.Helper()
	data, err := os.ReadFile("testdata/log_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var g logGolden
	if err := json.Unmarshal(data, &g); err != nil {
		t.Fatal(err)
	}
	return g
}

// jsonArgs turns the JSON numbers of a call back into ints so that %d works.
func jsonArgs(args []any) []any {
	out := make([]any, len(args))
	for i, a := range args {
		if f, ok := a.(float64); ok && f == float64(int64(f)) {
			out[i] = int(f)
			continue
		}
		out[i] = a
	}
	return out
}

// fixedClock is the time of the golden: 2026-12-23 10:11:12.345 UTC.
func fixedClock() time.Time {
	return time.Date(2026, 12, 23, 10, 11, 12, 345_000_000, time.UTC)
}

// replay logs the calls of c through the Go logger and returns what it wrote to
// stdout and stderr.
func replay(t testing.TB, c goldenCase) (stdout, stderr string, err error) {
	t.Helper()
	var spec logSpec
	if len(c.LogConfig) > 0 {
		spec.config, err = parseLogConfig(c.LogConfig)
		if err != nil {
			return "", "", err
		}
	}
	spec.level = c.LogLevel
	spec.noAccess = c.AccessLog != nil && !*c.AccessLog
	spec.useColors = c.UseColors
	var out, errb bytes.Buffer
	lg, err := newLogger(spec, logEnv{stderr: &errb, stdout: &out, isatty: func() bool { return c.TTY }, now: fixedClock})
	if err != nil {
		return "", "", err
	}
	defer lg.Close()
	ctx := context.Background()
	for _, call := range c.Calls {
		l := lg.byName(call.Logger)
		if call.Access != nil {
			a := call.Access
			l.LogAttrs(ctx, toSlog(call.Level), "", accessAttrs(a[0].(string), a[1].(string), a[2].(string), a[3].(string), int(a[4].(float64)))...)
			continue
		}
		var attrs []slog.Attr
		msg := fmt.Sprintf(call.Msg, jsonArgs(call.Args)...)
		if call.ColorMessage != "" {
			attrs = append(attrs, slog.String("color_message", fmt.Sprintf(call.ColorMessage, jsonArgs(call.Args)...)))
		}
		l.LogAttrs(ctx, toSlog(call.Level), msg, attrs...)
	}
	return out.String(), errb.String(), nil
}

func TestLogGolden(t *testing.T) {
	t.Parallel()
	g := loadLogGolden(t)
	if len(g.Cases) < 25 {
		t.Fatalf("golden has only %d cases", len(g.Cases))
	}
	for _, c := range g.Cases {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			stdout, stderr, err := replay(t, c)
			if err != nil {
				t.Fatalf("configuration rejected: %v", err)
			}
			if stdout != c.Stdout {
				t.Errorf("stdout differs\n got: %q\nwant: %q", stdout, c.Stdout)
			}
			if stderr != c.Stderr {
				t.Errorf("stderr differs\n got: %q\nwant: %q", stderr, c.Stderr)
			}
		})
	}
}

func TestLogGoldenRejectedConfigs(t *testing.T) {
	t.Parallel()
	g := loadLogGolden(t)
	for _, b := range g.Bad {
		t.Run(b.Name, func(t *testing.T) {
			t.Parallel()
			if _, err := parseLogConfig(b.LogConfig); err == nil {
				t.Errorf("Python raises %s for %s but the Go loader accepted it", b.PyError, b.LogConfig)
			}
		})
	}
}

func TestStatusPhrasesMatchPython(t *testing.T) {
	t.Parallel()
	g := loadLogGolden(t)
	if len(g.Phrases) != len(pyStatusPhrases) {
		t.Errorf("%d phrases in Go, %d in Python", len(pyStatusPhrases), len(g.Phrases))
	}
	for k, want := range g.Phrases {
		var code int
		fmt.Sscan(k, &code)
		if got := statusPhrase(code); got != want {
			t.Errorf("phrase(%d) = %q, want %q", code, got, want)
		}
	}
	if statusPhrase(599) != "" || statusPhrase(0) != "" {
		t.Error("unknown codes have no phrase")
	}
}

// ---------------------------------------------------------------------------
// The level prefix, the colors and TRACE.

func newTestLogger(t testing.TB, w io.Writer) *logger {
	t.Helper()
	lg, err := newLogger(logSpec{}, logEnv{stderr: w, stdout: io.Discard, isatty: func() bool { return false }, now: fixedClock})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lg.Close() })
	return lg
}

func TestLevelPrefixIsNineCharactersWide(t *testing.T) {
	t.Parallel()
	var b bytes.Buffer
	lg, err := newLogger(logSpec{level: "trace"}, logEnv{stderr: &b, stdout: io.Discard, isatty: func() bool { return false }, now: fixedClock})
	if err != nil {
		t.Fatal(err)
	}
	lg.tracef("a")
	lg.debugf("a")
	lg.infof("a")
	lg.warnf("a")
	lg.errorf("a")
	lg.logf(levelCritical, "a")
	want := "TRACE:    a\nDEBUG:    a\nINFO:     a\nWARNING:  a\nERROR:    a\nCRITICAL: a\n"
	if b.String() != want {
		t.Errorf("got %q want %q", b.String(), want)
	}
	for _, line := range strings.Split(strings.TrimSpace(b.String()), "\n") {
		if strings.Index(line, "a") != 10 {
			t.Errorf("the message of %q does not start in column 10", line)
		}
	}
}

func TestColorsFollowTheTerminalWhenAuto(t *testing.T) {
	t.Parallel()
	for _, tty := range []bool{false, true} {
		var b bytes.Buffer
		lg, err := newLogger(logSpec{}, logEnv{stderr: &b, stdout: io.Discard, isatty: func() bool { return tty }, now: fixedClock})
		if err != nil {
			t.Fatal(err)
		}
		lg.infof("hi")
		colored := strings.Contains(b.String(), "\x1b[32mINFO\x1b[0m:     hi")
		if colored != tty {
			t.Errorf("tty=%v: %q", tty, b.String())
		}
	}
}

func TestExplicitColorsIgnoreTheTerminal(t *testing.T) {
	t.Parallel()
	yes, no := true, false
	var b bytes.Buffer
	lg, _ := newLogger(logSpec{useColors: &yes}, logEnv{stderr: &b, stdout: io.Discard, isatty: func() bool { return false }, now: fixedClock})
	lg.infof("hi")
	if !strings.HasPrefix(b.String(), "\x1b[32mINFO") {
		t.Errorf("--use-colors: %q", b.String())
	}
	b.Reset()
	lg, _ = newLogger(logSpec{useColors: &no}, logEnv{stderr: &b, stdout: io.Discard, isatty: func() bool { return true }, now: fixedClock})
	lg.infof("hi")
	if strings.Contains(b.String(), "\x1b") {
		t.Errorf("--no-use-colors: %q", b.String())
	}
}

func TestInfoColorMessage(t *testing.T) {
	t.Parallel()
	yes := true
	var b bytes.Buffer
	lg, _ := newLogger(logSpec{useColors: &yes}, logEnv{stderr: &b, stdout: io.Discard, isatty: func() bool { return false }, now: fixedClock})
	lg.infoc("Started server process [7]", "Started server process [\x1b[36m7\x1b[0m]")
	want := "\x1b[32mINFO\x1b[0m:     Started server process [\x1b[36m7\x1b[0m]\n"
	if b.String() != want {
		t.Errorf("got %q want %q", b.String(), want)
	}
	b.Reset()
	lg, _ = newLogger(logSpec{}, logEnv{stderr: &b, stdout: io.Discard, isatty: func() bool { return false }, now: fixedClock})
	lg.infoc("Started server process [7]", "Started server process [\x1b[36m7\x1b[0m]")
	if b.String() != "INFO:     Started server process [7]\n" {
		t.Errorf("plain: %q", b.String())
	}
}

func TestLogLevelFlagSetsTheServerLoggers(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		level string
		want  []string // the levels that get through
	}{
		{"trace", []string{"TRACE", "DEBUG", "INFO", "WARNING", "ERROR", "CRITICAL"}},
		{"debug", []string{"DEBUG", "INFO", "WARNING", "ERROR", "CRITICAL"}},
		{"info", []string{"INFO", "WARNING", "ERROR", "CRITICAL"}},
		{"", []string{"INFO", "WARNING", "ERROR", "CRITICAL"}},
		{"warning", []string{"WARNING", "ERROR", "CRITICAL"}},
		{"error", []string{"ERROR", "CRITICAL"}},
		{"critical", []string{"CRITICAL"}},
	} {
		var b bytes.Buffer
		lg, _ := newLogger(logSpec{level: tt.level}, logEnv{stderr: &b, stdout: io.Discard, isatty: func() bool { return false }, now: fixedClock})
		lg.tracef("m")
		lg.debugf("m")
		lg.infof("m")
		lg.warnf("m")
		lg.errorf("m")
		lg.logf(levelCritical, "m")
		var got []string
		for _, l := range strings.Split(strings.TrimSpace(b.String()), "\n") {
			if l != "" {
				got = append(got, strings.TrimSuffix(strings.Fields(l)[0], ":"))
			}
		}
		if strings.Join(got, ",") != strings.Join(tt.want, ",") {
			t.Errorf("level %q: got %v want %v", tt.level, got, tt.want)
		}
	}
}

func TestNilLoggerIsSilent(t *testing.T) {
	t.Parallel()
	var lg *logger
	lg.infof("x")
	lg.warnf("x")
	lg.errorf("x")
	lg.tracef("x")
	lg.logAccess(&http.Request{Method: "GET"}, 200)
	if lg.traceOn() || lg.accessOn() {
		t.Error("a nil logger has nothing on")
	}
	if err := lg.Close(); err != nil {
		t.Error(err)
	}
}

func TestSlogLevelMapping(t *testing.T) {
	t.Parallel()
	for py, want := range map[int]slog.Level{5: -8, 10: -4, 20: 0, 30: 4, 40: 8, 50: 12} {
		if got := toSlog(py); got != want {
			t.Errorf("toSlog(%d) = %d, want %d", py, got, want)
		}
		if got := fromSlog(want); got != py {
			t.Errorf("fromSlog(%d) = %d, want %d", want, got, py)
		}
	}
	if levelName(fromSlog(slog.LevelWarn)) != "WARNING" || levelName(5) != "TRACE" {
		t.Error("level names")
	}
}

// ---------------------------------------------------------------------------
// The access log line.

func TestAccessLine(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		req  *http.Request
		code int
		want string
	}{
		{"plain", &http.Request{Method: "GET", RequestURI: "/path", Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1, RemoteAddr: "127.0.0.1:12345"},
			200, `INFO:     127.0.0.1:12345 - "GET /path HTTP/1.1" 200 OK`},
		{"query", &http.Request{Method: "POST", RequestURI: "/p?q=1&r=2", ProtoMajor: 1, ProtoMinor: 1, RemoteAddr: "10.0.0.1:80"},
			404, `INFO:     10.0.0.1:80 - "POST /p?q=1&r=2 HTTP/1.1" 404 Not Found`},
		{"empty query is dropped", &http.Request{Method: "GET", RequestURI: "/p?", ProtoMajor: 1, ProtoMinor: 1, RemoteAddr: "10.0.0.1:80"},
			200, `INFO:     10.0.0.1:80 - "GET /p HTTP/1.1" 200 OK`},
		{"http 1.0", &http.Request{Method: "GET", RequestURI: "/", ProtoMajor: 1, ProtoMinor: 0, RemoteAddr: "10.0.0.1:80"},
			200, `INFO:     10.0.0.1:80 - "GET / HTTP/1.0" 200 OK`},
		{"http 2", &http.Request{Method: "GET", RequestURI: "/", ProtoMajor: 2, ProtoMinor: 0, RemoteAddr: "10.0.0.1:80"},
			200, `INFO:     10.0.0.1:80 - "GET / HTTP/2" 200 OK`},
		{"ipv6 has no brackets", &http.Request{Method: "GET", RequestURI: "/", ProtoMajor: 1, ProtoMinor: 1, RemoteAddr: "[::1]:5000"},
			200, `INFO:     ::1:5000 - "GET / HTTP/1.1" 200 OK`},
		{"unix socket has no client", &http.Request{Method: "GET", RequestURI: "/", ProtoMajor: 1, ProtoMinor: 1, RemoteAddr: "@"},
			200, `INFO:      - "GET / HTTP/1.1" 200 OK`},
		{"quote is escaped", &http.Request{Method: "GET", RequestURI: `/a"b`, ProtoMajor: 1, ProtoMinor: 1, RemoteAddr: "1.1.1.1:1"},
			200, `INFO:     1.1.1.1:1 - "GET /a%22b HTTP/1.1" 200 OK`},
		{"latin1 bytes become characters", &http.Request{Method: "GET", RequestURI: "/caf\xe9", ProtoMajor: 1, ProtoMinor: 1, RemoteAddr: "1.1.1.1:1"},
			200, "INFO:     1.1.1.1:1 - \"GET /caf\u00e9 HTTP/1.1\" 200 OK"},
		{"control characters are escaped", &http.Request{Method: "GET", RequestURI: "/a\x1b[31m\r\nINFO:     forged", ProtoMajor: 1, ProtoMinor: 1, RemoteAddr: "1.1.1.1:1"},
			200, `INFO:     1.1.1.1:1 - "GET /a\x1b[31m\r\nINFO:     forged HTTP/1.1" 200 OK`},
		{"C1 controls are escaped", &http.Request{Method: "GET", RequestURI: "/a\x9b31m", ProtoMajor: 1, ProtoMinor: 1, RemoteAddr: "1.1.1.1:1"},
			200, `INFO:     1.1.1.1:1 - "GET /a\x9b31m HTTP/1.1" 200 OK`},
		{"unknown status has an empty phrase", &http.Request{Method: "GET", RequestURI: "/", ProtoMajor: 1, ProtoMinor: 1, RemoteAddr: "1.1.1.1:1"},
			599, "INFO:     1.1.1.1:1 - \"GET / HTTP/1.1\" 599 "},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			lg, err := newLogger(logSpec{}, logEnv{stderr: io.Discard, stdout: &out, isatty: func() bool { return false }, now: fixedClock})
			if err != nil {
				t.Fatal(err)
			}
			lg.logAccess(tt.req, tt.code)
			if got := strings.TrimSuffix(out.String(), "\n"); got != tt.want {
				t.Errorf("\n got %q\nwant %q", got, tt.want)
			}
			if strings.Count(out.String(), "\n") != 1 {
				t.Errorf("an access record is one line: %q", out.String())
			}
		})
	}
}

func TestAccessLogOffAndLevel(t *testing.T) {
	t.Parallel()
	req := &http.Request{Method: "GET", RequestURI: "/", ProtoMajor: 1, ProtoMinor: 1, RemoteAddr: "1.1.1.1:1"}
	for _, tt := range []struct {
		name string
		spec logSpec
		want bool
	}{
		{"on", logSpec{}, true},
		{"off", logSpec{noAccess: true}, false},
		{"warning level silences it", logSpec{level: "warning"}, false},
		{"debug keeps it", logSpec{level: "debug"}, true},
	} {
		var out bytes.Buffer
		lg, _ := newLogger(tt.spec, logEnv{stderr: io.Discard, stdout: &out, isatty: func() bool { return false }, now: fixedClock})
		if lg.accessOn() != tt.want {
			t.Errorf("%s: accessOn = %v", tt.name, lg.accessOn())
		}
		lg.logAccess(req, 200)
		if (out.Len() > 0) != tt.want {
			t.Errorf("%s: output %q", tt.name, out.String())
		}
	}
}

func TestAccessGoesToStdoutAndTheRestToStderr(t *testing.T) {
	t.Parallel()
	var out, errb bytes.Buffer
	lg, _ := newLogger(logSpec{}, logEnv{stderr: &errb, stdout: &out, isatty: func() bool { return false }, now: fixedClock})
	lg.infof("server")
	lg.logAccess(&http.Request{Method: "GET", RequestURI: "/", ProtoMajor: 1, ProtoMinor: 1, RemoteAddr: "1.1.1.1:1"}, 200)
	if out.String() != "INFO:     1.1.1.1:1 - \"GET / HTTP/1.1\" 200 OK\n" || errb.String() != "INFO:     server\n" {
		t.Errorf("stdout=%q stderr=%q", out.String(), errb.String())
	}
}

// ---------------------------------------------------------------------------
// Escaping of untrusted text.

func TestSafeText(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ in, want string }{
		{"plain text é 日本", "plain text é 日本"},
		{"a\nb", `a\nb`},
		{"a\r\nb", `a\r\nb`},
		{"a\tb", `a\tb`},
		{"\x1b[31mred", `\x1b[31mred`},
		{"nul\x00", `nul\x00`},
		{"del\x7f", `del\x7f`},
		{"c1\u009b", `c1\x9b`},
		{"line\u2028sep", `line\u2028sep`},
		{"para\u2029sep", `para\u2029sep`},
		{"next\u0085line", `next\x85line`},
		{"bad\xffutf8", `bad\xffutf8`},
		{"", ""},
	} {
		if got := safeText(tt.in); got != tt.want {
			t.Errorf("safeText(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func FuzzSafeText(f *testing.F) {
	for _, s := range []string{"", "a", "a\nb", "\x1b[0m", "\xff", "\u2028", "INFO:     forged\r\n", "\u009b"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		got := safeText(s)
		if !utf8.ValidString(got) && utf8.ValidString(s) {
			t.Fatalf("valid input made invalid output %q", got)
		}
		for _, r := range got {
			if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) || r == 0x2028 || r == 0x2029 {
				t.Fatalf("safeText(%q) = %q still has the control character %U", s, got, r)
			}
		}
		if got2 := safeText(got); got2 != got {
			t.Fatalf("safeText is not idempotent: %q -> %q -> %q", s, got, got2)
		}
	})
}

func TestMessageEscapesControlCharactersButKeepsLines(t *testing.T) {
	t.Parallel()
	var b bytes.Buffer
	lg := newTestLogger(t, &b)
	lg.infof("a\x1b[31mb\nc\td\x00")
	if got, want := b.String(), "INFO:     a\\x1b[31mb\nc\td\\x00\n"; got != want {
		t.Errorf("got %q want %q", got, want)
	}
}

func TestStdlogAdapterEscapes(t *testing.T) {
	t.Parallel()
	var b bytes.Buffer
	lg := newTestLogger(t, &b)
	lg.stdlog().Printf("http: TLS handshake error from 1.2.3.4:5: bad\nINFO:     forged\x1b[0m")
	got := b.String()
	if strings.Count(got, "\n") != 1 || !strings.HasPrefix(got, "ERROR:    http: TLS handshake error") || strings.Contains(got, "\x1b") {
		t.Errorf("got %q", got)
	}
}

// ---------------------------------------------------------------------------
// --log-config: the dictConfig subset.

func mustParse(t *testing.T, s string) *dictConfig {
	t.Helper()
	c, err := parseLogConfig([]byte(s))
	if err != nil {
		t.Fatalf("%v\n%s", err, s)
	}
	return c
}

func TestLogConfigRejects(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, cfg, want string
	}{
		{"not json", `{`, "JSON"},
		{"array", `[1]`, "object"},
		{"no version", `{}`, "version"},
		{"version 2", `{"version": 2}`, "version"},
		{"version string", `{"version": "1"}`, "version"},
		{"incremental", `{"version": 1, "incremental": true}`, "incremental"},
		{"top-level filters", `{"version": 1, "filters": {"f": {"name": "x"}}}`, "filters"},
		{"handler filters", `{"version": 1, "handlers": {"h": {"class": "logging.StreamHandler", "filters": ["f"]}}}`, "filters"},
		{"logger filters", `{"version": 1, "loggers": {"uvicorn": {"filters": ["f"]}}}`, "filters"},
		{"custom handler class", `{"version": 1, "handlers": {"h": {"class": "logging.handlers.RotatingFileHandler"}}}`, "RotatingFileHandler"},
		{"handler factory", `{"version": 1, "handlers": {"h": {"()": "my.Handler"}}}`, `"()"`},
		{"custom formatter factory", `{"version": 1, "formatters": {"f": {"()": "my.Formatter"}}}`, "my.Formatter"},
		{"custom formatter class", `{"version": 1, "formatters": {"f": {"class": "my.Formatter", "format": "%(message)s"}}}`, "my.Formatter"},
		{"brace style", `{"version": 1, "formatters": {"f": {"format": "{message}", "style": "{"}}}`, "style"},
		{"unknown stream", `{"version": 1, "handlers": {"h": {"class": "logging.StreamHandler", "stream": "ext://sys.stdin"}}}`, "stream"},
		{"stream not ext", `{"version": 1, "handlers": {"h": {"class": "logging.StreamHandler", "stream": "stderr"}}}`, "stream"},
		{"unknown handler key", `{"version": 1, "handlers": {"h": {"class": "logging.StreamHandler", "bogus": 1}}}`, "bogus"},
		{"file handler without a filename", `{"version": 1, "handlers": {"h": {"class": "logging.FileHandler"}}}`, "filename"},
		{"unknown field in a format", `{"version": 1, "formatters": {"f": {"format": "%(lineno)d %(message)s"}}}`, "lineno"},
		{"format without a field", `{"version": 1, "formatters": {"f": {"format": "static"}}}`, "format"},
		{"unterminated field", `{"version": 1, "formatters": {"f": {"format": "%(message"}}}`, "format"},
		{"bad conversion", `{"version": 1, "formatters": {"f": {"format": "%(message)x"}}}`, "format"},
		{"star width", `{"version": 1, "formatters": {"f": {"format": "%(message)*s"}}}`, "format"},
		{"unsupported strftime", `{"version": 1, "formatters": {"f": {"format": "%(asctime)s", "datefmt": "%Q"}}}`, "datefmt"},
		{"factory with format", `{"version": 1, "formatters": {"f": {"()": "uvicorn.logging.DefaultFormatter", "format": "%(message)s"}}}`, "format"},
		{"unknown level", `{"version": 1, "loggers": {"uvicorn": {"level": "info"}}}`, "level"},
		{"level float", `{"version": 1, "loggers": {"uvicorn": {"level": 1.5}}}`, "level"},
		{"level negative", `{"version": 1, "loggers": {"uvicorn": {"level": -1}}}`, "level"},
		{"propagate not bool", `{"version": 1, "loggers": {"uvicorn": {"propagate": "no"}}}`, "propagate"},
		{"handler list not strings", `{"version": 1, "loggers": {"uvicorn": {"handlers": [1]}}}`, "handlers"},
		{"unknown handler", `{"version": 1, "loggers": {"uvicorn": {"handlers": ["x"]}}}`, `"x"`},
		{"unknown formatter", `{"version": 1, "handlers": {"h": {"class": "logging.StreamHandler", "formatter": "x"}}}`, `"x"`},
		{"root handler unknown", `{"version": 1, "root": {"handlers": ["x"]}}`, `"x"`},
		{"handlers not an object", `{"version": 1, "handlers": []}`, "handlers"},
		{"use_colors not bool", `{"version": 1, "formatters": {"f": {"()": "uvicorn.logging.DefaultFormatter", "use_colors": "yes"}}}`, "use_colors"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := parseLogConfig([]byte(tt.cfg))
			if err == nil {
				t.Fatalf("accepted %s", tt.cfg)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %q does not mention %q", err, tt.want)
			}
		})
	}
}

func TestLogConfigAccepts(t *testing.T) {
	t.Parallel()
	for name, cfg := range map[string]string{
		"minimal":               `{"version": 1}`,
		"ignored top-level":     `{"version": 1, "disable_existing_loggers": false, "something_else": 3}`,
		"null sections":         `{"version": 1, "formatters": null, "handlers": null, "loggers": null, "root": null}`,
		"empty filters":         `{"version": 1, "filters": {}}`,
		"null handler filters":  `{"version": 1, "handlers": {"h": {"class": "logging.NullHandler", "filters": []}}}`,
		"level NOTSET":          `{"version": 1, "loggers": {"uvicorn": {"level": "NOTSET"}}}`,
		"level WARN and TRACE":  `{"version": 1, "loggers": {"uvicorn": {"level": "WARN"}, "uvicorn.error": {"level": "TRACE"}}}`,
		"level FATAL":           `{"version": 1, "root": {"level": "FATAL"}}`,
		"unknown logger names":  `{"version": 1, "loggers": {"myapp": {"level": "DEBUG"}, "myapp.db": {}}}`,
		"class and format":      `{"version": 1, "formatters": {"f": {"class": "uvicorn.logging.DefaultFormatter", "format": "%(levelprefix)s %(message)s"}}}`,
		"validate and defaults": `{"version": 1, "formatters": {"f": {"format": "%(message)s", "validate": true, "defaults": {}}}}`,
		"stderr by default":     `{"version": 1, "handlers": {"h": {"class": "logging.StreamHandler"}}}`,
		"null stream":           `{"version": 1, "handlers": {"h": {"class": "logging.StreamHandler", "stream": null}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := parseLogConfig([]byte(cfg)); err != nil {
				t.Errorf("rejected: %v\n%s", err, cfg)
			}
		})
	}
}

func TestLogConfigFileExtensions(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write := func(name, data string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if c, err := loadLogConfig(write("a.json", `{"version": 1}`)); err != nil || c == nil {
		t.Errorf("json: %v", err)
	}
	for _, name := range []string{"a.yaml", "a.yml", "a.ini", "a.cfg", "a.JSON", "noext"} {
		_, err := loadLogConfig(write(name, `{"version": 1}`))
		ce, ok := err.(*ConfigError)
		if !ok || ce.Option != "--log-config" {
			t.Errorf("%s: want *ConfigError for --log-config, got %v", name, err)
			continue
		}
		if !strings.Contains(err.Error(), "not supported") {
			t.Errorf("%s: %v", name, err)
		}
	}
	_, err := loadLogConfig(filepath.Join(dir, "missing.json"))
	if ce, ok := err.(*ConfigError); !ok || ce.Option != "--log-config" {
		t.Errorf("a missing file: %v", err)
	}
	_, err = loadLogConfig(write("bad.json", `{"version": 2}`))
	if ce, ok := err.(*ConfigError); !ok || ce.Option != "--log-config" || !strings.Contains(err.Error(), "version") {
		t.Errorf("a bad file: %v", err)
	}
}

func TestLogConfigFileHandler(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "server.log")
	cfg := fmt.Sprintf(`{"version": 1, "disable_existing_loggers": false,
		"formatters": {"f": {"format": "%%(levelname)s|%%(name)s|%%(message)s"}},
		"handlers": {"file": {"class": "logging.FileHandler", "filename": %q, "formatter": "f"}},
		"root": {"level": "INFO", "handlers": ["file"]}}`, path)
	var out, errb bytes.Buffer
	lg, err := newLogger(logSpec{config: mustParse(t, cfg)}, logEnv{stderr: &errb, stdout: &out, isatty: func() bool { return false }, now: fixedClock})
	if err != nil {
		t.Fatal(err)
	}
	lg.infof("first")
	if err := lg.Close(); err != nil {
		t.Fatal(err)
	}
	// Reopened in append mode: a second server run keeps the first lines.
	lg, err = newLogger(logSpec{config: mustParse(t, cfg)}, logEnv{stderr: &errb, stdout: &out, isatty: func() bool { return false }, now: fixedClock})
	if err != nil {
		t.Fatal(err)
	}
	lg.warnf("second")
	lg.Close()
	data, _ := os.ReadFile(path)
	if want := "INFO|uvicorn.error|first\nWARNING|uvicorn.error|second\n"; string(data) != want {
		t.Errorf("file = %q, want %q", data, want)
	}
	if out.Len() != 0 || errb.Len() != 0 {
		t.Errorf("nothing goes to the terminal: %q %q", out.String(), errb.String())
	}
}

func TestLogConfigFileHandlerErrors(t *testing.T) {
	t.Parallel()
	cfg := `{"version": 1, "handlers": {"f": {"class": "logging.FileHandler", "filename": "/nonexistent-dir-xyz/a.log"}}}`
	_, err := newLogger(logSpec{config: mustParse(t, cfg)}, logEnv{stderr: io.Discard, stdout: io.Discard, isatty: func() bool { return false }, now: fixedClock})
	if err == nil || !strings.Contains(err.Error(), "a.log") {
		t.Errorf("err = %v", err)
	}
}

func TestLogConfigNullHandlerAndDelay(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "later.log")
	cfg := fmt.Sprintf(`{"version": 1, "disable_existing_loggers": false,
		"handlers": {"n": {"class": "logging.NullHandler"},
		             "f": {"class": "logging.FileHandler", "filename": %q, "delay": true, "mode": "w"}},
		"root": {"level": "INFO", "handlers": ["n", "f"]}}`, path)
	lg, err := newLogger(logSpec{config: mustParse(t, cfg)}, logEnv{stderr: io.Discard, stdout: io.Discard, isatty: func() bool { return false }, now: fixedClock})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("delay=true opens the file on the first record")
	}
	lg.infof("hello")
	lg.Close()
	if data, _ := os.ReadFile(path); string(data) != "hello\n" {
		t.Errorf("file = %q", data)
	}
}

func TestUseColorsFlagOnlyTouchesTheDefaultConfig(t *testing.T) {
	t.Parallel()
	yes := true
	fileCfg := mustParse(t, `{"version": 1, "disable_existing_loggers": false,
		"formatters": {"d": {"()": "uvicorn.logging.DefaultFormatter", "fmt": "%(levelprefix)s %(message)s"}},
		"handlers": {"h": {"class": "logging.StreamHandler", "formatter": "d"}},
		"root": {"level": "INFO", "handlers": ["h"]}}`)
	var b bytes.Buffer
	lg, _ := newLogger(logSpec{config: fileCfg, useColors: &yes}, logEnv{stderr: &b, stdout: io.Discard, isatty: func() bool { return false }, now: fixedClock})
	lg.infof("x")
	if strings.Contains(b.String(), "\x1b") {
		t.Errorf("a file configuration ignores --use-colors, as in uvicorn: %q", b.String())
	}
}

func FuzzParseLogConfig(f *testing.F) {
	g := loadLogGolden(f)
	for _, c := range g.Cases {
		if len(c.LogConfig) > 0 {
			f.Add([]byte(c.LogConfig))
		}
	}
	for _, b := range g.Bad {
		f.Add([]byte(b.LogConfig))
	}
	f.Add([]byte(`{"version":1,"formatters":{"f":{"format":"%(message)-5.3s %(asctime)s","datefmt":"%Y%"}}}`))
	f.Add([]byte(`{"version":1,"loggers":{"uvicorn":{"level":99999999999999999999}}}`))
	f.Add([]byte(`{"version":1,"handlers":{"h":{"class":"logging.StreamHandler","stream":"ext://sys.stdout"}},"root":{"handlers":["h","h"]}}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		c, err := parseLogConfig(data)
		if err != nil {
			return
		}
		// A configuration that loads must also run: build the loggers (without
		// files) and log through every one of them.
		for _, h := range c.handlers {
			if h.filename != "" {
				return
			}
		}
		var out, errb bytes.Buffer
		lg, err := newLogger(logSpec{config: c}, logEnv{stderr: &errb, stdout: &out, isatty: func() bool { return false }, now: fixedClock})
		if err != nil {
			t.Fatalf("a parsed configuration failed to build: %v", err)
		}
		defer lg.Close()
		lg.infof("m")
		lg.errorf("m")
		lg.logAccess(&http.Request{Method: "GET", RequestURI: "/", ProtoMajor: 1, ProtoMinor: 1, RemoteAddr: "1.1.1.1:1"}, 200)
	})
}

// ---------------------------------------------------------------------------
// asctime and the other fields of a format.

func TestFormatFields(t *testing.T) {
	t.Parallel()
	cfg := `{"version": 1, "disable_existing_loggers": false,
		"formatters": {"f": {"format": %q, "datefmt": %q}},
		"handlers": {"h": {"class": "logging.StreamHandler", "formatter": "f"}},
		"root": {"level": "DEBUG", "handlers": ["h"]}}`
	for _, tt := range []struct {
		format, datefmt, want string
	}{
		{"%(asctime)s", "", "2026-12-23 10:11:12,345"},
		{"%(asctime)s", "%Y/%m/%d %H:%M:%S", "2026/12/23 10:11:12"},
		{"%(asctime)s", "%a %A %b %B %d %j %y %p %I %z %Z %%", "Wed Wednesday Dec December 23 357 26 AM 10 +0000 UTC %"},
		{"%(levelno)d|%(levelname)s|%(name)s|%(message)s", "", "30|WARNING|uvicorn.error|m"},
		{"%(msg)s", "", "m"},
		{"%(processName)s", "", "MainProcess"},
		{"%(levelname)-9s|%(levelname)9s|%(levelno)05d|%(levelno)-4d|", "", "WARNING  |  WARNING|00030|30  |"},
		{"100%% %(message).1s", "", "100% m"},
	} {
		var b bytes.Buffer
		lg, err := newLogger(logSpec{config: mustParse(t, fmt.Sprintf(cfg, tt.format, tt.datefmt))},
			logEnv{stderr: &b, stdout: io.Discard, isatty: func() bool { return false }, now: fixedClock})
		if err != nil {
			t.Fatalf("%q: %v", tt.format, err)
		}
		lg.warnf("m")
		if got := strings.TrimSuffix(b.String(), "\n"); got != tt.want {
			t.Errorf("format %q datefmt %q: got %q want %q", tt.format, tt.datefmt, got, tt.want)
		}
	}
	// %(process)d is the process id.
	var b bytes.Buffer
	lg, _ := newLogger(logSpec{config: mustParse(t, fmt.Sprintf(cfg, "%(process)d", ""))},
		logEnv{stderr: &b, stdout: io.Discard, isatty: func() bool { return false }, now: fixedClock})
	lg.warnf("m")
	if got, want := strings.TrimSpace(b.String()), fmt.Sprint(os.Getpid()); got != want {
		t.Errorf("process = %q, want %q", got, want)
	}
}

// ---------------------------------------------------------------------------
// Through a real server.

// accessSink collects the access log of a server.
func runWithAccessLog(t *testing.T, h http.Handler, cfg Config) (*running, *syncBuf) {
	t.Helper()
	access := &syncBuf{}
	cfg.AccessLogWriter = access
	return startRun(t, h, cfg), access
}

func TestServerWritesTheAccessLogAtTheResponseStart(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
		w.(http.Flusher).Flush()
		close(started)
		<-release
		io.WriteString(w, "late body")
	})
	r, access := runWithAccessLog(t, h, Config{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		resp, err := noKeepAlive.Get(r.url + "/tea?x=1")
		if err == nil {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
	}()
	<-started
	// The handler is still running, and the line is there already.
	access.waitFor(t, `"GET /tea?x=1 HTTP/1.1" 418 I'm a Teapot`)
	close(release)
	<-done
	if !strings.HasPrefix(access.String(), "INFO:     127.0.0.1:") {
		t.Errorf("access log = %q", access.String())
	}
	r.sigs <- os.Interrupt
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(r.logs.String(), `"GET /tea`) {
		t.Errorf("the access log is not in the server log:\n%s", r.logs.String())
	}
	if n := strings.Count(access.String(), "\n"); n != 1 {
		t.Errorf("%d lines in the access log: %q", n, access.String())
	}
}

func TestServerNoAccessLog(t *testing.T) {
	r, access := runWithAccessLog(t, plainHandler(), Config{NoAccessLog: true})
	get(t, r.url+"/")
	r.sigs <- os.Interrupt
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	if access.String() != "" || strings.Contains(r.logs.String(), "GET /") {
		t.Errorf("access=%q logs=%q", access.String(), r.logs.String())
	}
}

func TestServerLogLevelWarningSilencesAccessAndInfo(t *testing.T) {
	r, access := runWithAccessLog(t, plainHandler(), Config{LogLevel: "warning"})
	get(t, r.url+"/")
	r.sigs <- os.Interrupt
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	if access.String() != "" || r.logs.String() != "" {
		t.Errorf("access=%q logs=%q", access.String(), r.logs.String())
	}
}

func TestServerUseColors(t *testing.T) {
	yes := true
	r, access := runWithAccessLog(t, plainHandler(), Config{UseColors: &yes})
	get(t, r.url+"/")
	access.waitFor(t, "\x1b[32m200 OK\x1b[0m")
	r.sigs <- os.Interrupt
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	logs := r.logs.String()
	for _, want := range []string{
		"\x1b[32mINFO\x1b[0m:     Started server process [\x1b[36m",
		"\x1b[32mINFO\x1b[0m:     Uvicorn running on \x1b[1mhttp://127.0.0.1:",
		"\x1b[0m (Press CTRL+C to quit)",
		"\x1b[32mINFO\x1b[0m:     Finished server process [\x1b[36m",
	} {
		if !strings.Contains(logs, want) {
			t.Errorf("log lacks %q:\n%q", want, logs)
		}
	}
	if !strings.Contains(access.String(), `"`+"\x1b[1mGET / HTTP/1.1\x1b[0m"+`"`) {
		t.Errorf("access = %q", access.String())
	}
}

func TestServerTraceLogsConnectionsAndMessages(t *testing.T) {
	r, _ := runWithAccessLog(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "hello")
	}), Config{LogLevel: "trace"})
	get(t, r.url+"/p?q=1")
	r.logs.waitFor(t, "HTTP connection lost")
	r.sigs <- os.Interrupt
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	logs := r.logs.String()
	for _, want := range []string{
		"TRACE:    127.0.0.1:", " - HTTP connection made",
		" - HTTP connection lost",
		" - ASGI [1] Started scope=",
		"'method': 'GET'", "'path': '/p'", "'query_string': b'q=1'",
		" - ASGI [1] Send {'type': 'http.response.start', 'status': 200, 'headers': '<...>'}",
		" - ASGI [1] Send {'type': 'http.response.body', 'body': '<5 bytes>', 'more_body': True}",
		" - ASGI [1] Send {'type': 'http.response.body', 'body': '<0 bytes>', 'more_body': False}",
		" - ASGI [1] Completed",
	} {
		if !strings.Contains(logs, want) {
			t.Errorf("TRACE log lacks %q:\n%s", want, logs)
		}
	}
	// Below TRACE none of it is logged.
	r2, _ := runWithAccessLog(t, plainHandler(), Config{LogLevel: "debug"})
	get(t, r2.url+"/")
	r2.sigs <- os.Interrupt
	if err := r2.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(r2.logs.String(), "TRACE") || strings.Contains(r2.logs.String(), "ASGI [") {
		t.Errorf("debug level logs trace:\n%s", r2.logs.String())
	}
}

func TestServerTraceLogsARaisedException(t *testing.T) {
	r, _ := runWithAccessLog(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { panic("boom") }), Config{LogLevel: "trace"})
	if code, _ := get(t, r.url+"/"); code != 500 {
		t.Fatalf("status %d", code)
	}
	r.logs.waitFor(t, "ASGI [1] Raised exception")
	r.sigs <- os.Interrupt
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
}

func TestServerPanicValueCannotForgeLogLines(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("oops\nINFO:     Application startup complete.\x1b[2J")
	})
	r, _ := runWithAccessLog(t, h, Config{})
	if code, _ := get(t, r.url+"/"); code != 500 {
		t.Fatalf("status %d", code)
	}
	r.sigs <- os.Interrupt
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	logs := r.logs.String()
	forged := 0
	for _, line := range strings.Split(logs, "\n") {
		if strings.HasPrefix(line, "INFO:     Application startup complete.") {
			forged++
		}
	}
	if forged != 1 {
		t.Errorf("%d lines start with the startup message, a forged one got in:\n%s", forged, logs)
	}
	if strings.Contains(logs, "\x1b") {
		t.Errorf("an escape sequence got in:\n%q", logs)
	}
	if !strings.Contains(logs, `oops\nINFO:     Application startup complete.\x1b[2J`) {
		t.Errorf("the panic value is logged escaped:\n%s", logs)
	}
}

func TestServerRequestLineCannotForgeAccessLines(t *testing.T) {
	r, access := runWithAccessLog(t, plainHandler(), Config{})
	// net/http refuses raw control characters in the target, so a client has
	// to use what it may: a quote, non-ASCII bytes.
	conn, err := net.Dial("tcp", r.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprintf(conn, "GET /a\"b\xe9\xff HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n")
	io.Copy(io.Discard, conn)
	access.waitFor(t, "\n")
	line := access.String()
	if strings.Count(line, "\n") != 1 || !strings.Contains(line, `"GET /a%22b`+"\u00e9\u00ff"+` HTTP/1.1" 200 OK`) {
		t.Errorf("access = %q", line)
	}
	r.sigs <- os.Interrupt
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
}

func TestServerLogConfigFile(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "log.json")
	cfg := `{"version": 1, "disable_existing_loggers": false,
		"formatters": {"f": {"format": "%(name)s %(levelname)s %(message)s"}},
		"handlers": {"out": {"class": "logging.StreamHandler", "stream": "ext://sys.stdout", "formatter": "f"},
		             "err": {"class": "logging.StreamHandler", "formatter": "f"}},
		"loggers": {"uvicorn": {"handlers": ["err"], "level": "INFO", "propagate": false},
		            "uvicorn.access": {"handlers": ["out"], "level": "INFO", "propagate": false}}}`
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	r, access := runWithAccessLog(t, plainHandler(), Config{LogConfig: cfgPath})
	get(t, r.url+"/")
	access.waitFor(t, `uvicorn.access INFO 127.0.0.1:`)
	r.sigs <- os.Interrupt
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.logs.String(), "uvicorn.error INFO Started server process [") {
		t.Errorf("the server log uses the configured format:\n%s", r.logs.String())
	}
}

func TestServerBadLogConfigStopsStartup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "log.yaml")
	os.WriteFile(path, []byte("version: 1\n"), 0o644)
	ln := mustListen(t)
	err := Run(plainHandler(), Config{Listener: ln, LogConfig: path, LogWriter: io.Discard, Signals: make(chan os.Signal)})
	ce, ok := err.(*ConfigError)
	if !ok || ce.Option != "--log-config" {
		t.Fatalf("err = %v", err)
	}
	if c, derr := net.DialTimeout("tcp", ln.Addr().String(), time.Second); derr == nil {
		c.Close()
		t.Error("the listener must be closed after a startup error")
	}
}

func TestLogWritesAreSerialised(t *testing.T) {
	t.Parallel()
	var b syncBuf
	lg := newTestLogger(t, &b)
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Go(func() {
			for range 20 {
				lg.infof("line %d", i)
			}
		})
	}
	wg.Wait()
	lines := strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n")
	if len(lines) != 1000 {
		t.Fatalf("%d lines", len(lines))
	}
	for _, l := range lines {
		if !strings.HasPrefix(l, "INFO:     line ") {
			t.Fatalf("garbled line %q", l)
		}
	}
}
