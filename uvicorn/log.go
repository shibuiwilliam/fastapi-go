package uvicorn

import (
	"context"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Log levels, numbered like Python's logging (uvicorn adds TRACE = 5). The
// numbers are what the configuration files use; slog's own levels are mapped
// from and to them (toSlog, fromSlog).
const (
	levelTrace    = 5
	levelDebug    = 10
	levelInfo     = 20
	levelWarning  = 30
	levelError    = 40
	levelCritical = 50
)

// slog levels of the two that slog has no name for.
const (
	slogTrace    = slog.Level(-8)
	slogCritical = slog.Level(12)
)

var logLevels = map[string]int{
	"trace":    levelTrace,
	"debug":    levelDebug,
	"info":     levelInfo,
	"warning":  levelWarning,
	"error":    levelError,
	"critical": levelCritical,
}

func levelName(level int) string {
	switch {
	case level >= levelCritical:
		return "CRITICAL"
	case level >= levelError:
		return "ERROR"
	case level >= levelWarning:
		return "WARNING"
	case level >= levelInfo:
		return "INFO"
	case level >= levelDebug:
		return "DEBUG"
	}
	return "TRACE"
}

// toSlog maps a Python level to slog's: TRACE -8, DEBUG -4, INFO 0, WARNING 4,
// ERROR 8, CRITICAL 12.
func toSlog(level int) slog.Level {
	switch {
	case level >= levelCritical:
		return slogCritical
	case level >= levelError:
		return slog.LevelError
	case level >= levelWarning:
		return slog.LevelWarn
	case level >= levelInfo:
		return slog.LevelInfo
	case level >= levelDebug:
		return slog.LevelDebug
	}
	return slogTrace
}

// fromSlog is the inverse of toSlog; a level between two names counts as the
// one below.
func fromSlog(l slog.Level) int {
	switch {
	case l >= slogCritical:
		return levelCritical
	case l >= slog.LevelError:
		return levelError
	case l >= slog.LevelWarn:
		return levelWarning
	case l >= slog.LevelInfo:
		return levelInfo
	case l >= slog.LevelDebug:
		return levelDebug
	}
	return levelTrace
}

// logSpec is what configure_logging is given.
type logSpec struct {
	config    *dictConfig // nil: the built-in default
	level     string      // --log-level; "" leaves the configuration's levels alone
	noAccess  bool        // --no-access-log
	useColors *bool       // --use-colors / --no-use-colors; nil is auto
}

// logEnv is the outside world of the loggers.
type logEnv struct {
	stderr io.Writer // sys.stderr
	stdout io.Writer // sys.stdout
	isatty func() bool
	now    func() time.Time
}

// stdoutIsTTY is sys.stdout.isatty().
func stdoutIsTTY() bool { return isTerminal(os.Stdout) }

// outHandler is a logging handler: a destination, a level and a formatter.
type outHandler struct {
	lw     atomic.Pointer[syncWriter]
	openMu sync.Mutex
	open   func() (io.WriteCloser, error) // a FileHandler with delay
	level  int
	f      *formatter
	null   bool
}

func (h *outHandler) emit(rec *logRecord) {
	if h.null || rec.level < h.level {
		return
	}
	lw := h.lw.Load()
	if lw == nil {
		if lw = h.openLazily(); lw == nil {
			return
		}
	}
	lw.writeString(h.f.format(rec) + "\n")
}

// openLazily opens the file of a FileHandler with delay on its first record.
func (h *outHandler) openLazily() *syncWriter {
	h.openMu.Lock()
	defer h.openMu.Unlock()
	if lw := h.lw.Load(); lw != nil {
		return lw
	}
	if h.open == nil {
		return nil
	}
	f, err := h.open()
	h.open = nil // one attempt
	if err != nil {
		return nil
	}
	lw := fileWriter(f)
	h.lw.Store(lw)
	return lw
}

func (h *outHandler) close() error {
	h.openMu.Lock()
	h.open = nil
	h.openMu.Unlock()
	if lw := h.lw.Swap(nil); lw != nil {
		return lw.release()
	}
	return nil
}

// pyLogger is a logging.Logger: a level, handlers, propagation to its parent.
type pyLogger struct {
	name      string
	level     int // 0: NOTSET
	handlers  []*outHandler
	propagate bool
	parent    *pyLogger
	disabled  bool
}

func (l *pyLogger) effectiveLevel() int {
	for c := l; c != nil; c = c.parent {
		if c.level != 0 {
			return c.level
		}
	}
	return 0
}

func (l *pyLogger) enabledFor(level int) bool {
	return !l.disabled && level >= l.effectiveLevel()
}

// hasHandlers is Logger.hasHandlers.
func (l *pyLogger) hasHandlers() bool {
	for c := l; c != nil; c = c.parent {
		if len(c.handlers) > 0 {
			return true
		}
		if !c.propagate {
			break
		}
	}
	return false
}

// handle is Logger.callHandlers, with logging.lastResort (stderr, WARNING and
// above, the bare message) when no handler is found.
func (l *pyLogger) handle(rec *logRecord, lastResort *syncWriter) {
	found := false
	for c := l; c != nil; c = c.parent {
		for _, h := range c.handlers {
			found = true
			h.emit(rec)
		}
		if !c.propagate {
			break
		}
	}
	if !found && rec.level >= levelWarning && lastResort != nil {
		lastResort.writeString(rec.msg + "\n")
	}
}

// logger is the logging of one server: uvicorn.error, uvicorn.access and
// uvicorn.asgi as slog loggers over the handlers of the configuration. A nil
// *logger logs nothing. Safe for concurrent use.
type logger struct {
	err, access, asgi *slog.Logger
	byLogger          map[string]*slog.Logger
	handlers          []*outHandler
	lastResort        *syncWriter
	accessH           *slogHandler // the handler of uvicorn.access, for the access fast path
}

// slogHandler is the slog.Handler of one logger. It turns slog records into
// logRecords, and the Python logger tree decides what is written where.
type slogHandler struct {
	lg         *pyLogger
	env        *logEnv
	stderr     *syncWriter // logging.lastResort
	accessOnly bool
	attrs      []slog.Attr
}

func (h *slogHandler) Enabled(_ context.Context, l slog.Level) bool {
	// The access log is also skipped without any handler: uvicorn only logs
	// access when access_logger.hasHandlers().
	return h.lg.enabledFor(fromSlog(l)) && (!h.accessOnly || h.lg.hasHandlers())
}

func (h *slogHandler) Handle(_ context.Context, r slog.Record) error {
	rec := &logRecord{name: h.lg.name, level: fromSlog(r.Level), msg: r.Message, clock: h.env.now}
	var (
		a         accessInfo
		hasAccess bool
	)
	visit := func(at slog.Attr) bool {
		switch at.Key {
		case "color_message":
			rec.colorMsg = at.Value.String()
		case "client_addr":
			a.clientAddr = at.Value.String()
		case "method":
			a.method = at.Value.String()
		case "path":
			a.path = at.Value.String()
		case "http_version":
			a.httpVersion = at.Value.String()
		case "status":
			a.status, hasAccess = int(at.Value.Int64()), true
		}
		return true
	}
	for _, at := range h.attrs {
		visit(at)
	}
	r.Attrs(visit)
	if hasAccess {
		rec.access = &a
		rec.msg = fmt.Sprintf(`%s - "%s %s HTTP/%s" %d`, a.clientAddr, a.method, a.path, a.httpVersion, a.status)
	}
	h.lg.handle(rec, h.stderr)
	return nil
}

func (h *slogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	c := *h
	c.attrs = append(append([]slog.Attr(nil), h.attrs...), attrs...)
	return &c
}

func (h *slogHandler) WithGroup(string) slog.Handler { return h }

// accessAttrs is the slog form of an access record (uvicorn: the args of
// access_logger.info('%s - "%s %s HTTP/%s" %d', ...)).
func accessAttrs(clientAddr, method, path, httpVersion string, status int) []slog.Attr {
	return []slog.Attr{
		slog.String("client_addr", clientAddr),
		slog.String("method", method),
		slog.String("path", path),
		slog.String("http_version", httpVersion),
		slog.Int("status", status),
	}
}

// newLogger is Config.configure_logging: it builds the loggers from the
// configuration (the default one, or a --log-config file), then applies
// --log-level and --no-access-log. Handlers on files are opened here; Close
// releases them.
func newLogger(spec logSpec, env logEnv) (*logger, error) {
	if env.stderr == nil {
		env.stderr = os.Stderr
	}
	if env.stdout == nil {
		env.stdout = os.Stdout
	}
	if env.isatty == nil {
		env.isatty = stdoutIsTTY
	}
	if env.now == nil {
		env.now = time.Now
	}
	cfg := spec.config
	if cfg == nil {
		cfg = defaultLogConfig()
	}
	if cfg.isDefault && spec.useColors != nil {
		// uvicorn applies the flag to a dict configuration only.
		for _, n := range []string{"default", "access"} {
			cfg.formatters[n].useColors = spec.useColors
		}
	}

	tty, ttyKnown := false, false
	colors := func(want *bool) bool {
		if want != nil {
			return *want
		}
		if !ttyKnown {
			tty, ttyKnown = env.isatty(), true
		}
		return tty
	}
	l := &logger{byLogger: map[string]*slog.Logger{}, lastResort: acquireWriter(env.stderr)}
	closeAll := func() { _ = l.Close() }

	handlers := map[string]*outHandler{}
	for _, name := range sortedKeys(cfg.handlers) {
		hs := cfg.handlers[name]
		h := &outHandler{level: hs.level}
		fspec := &formatterSpec{kind: fmtPlain}
		var err error
		fspec.segs, err = parseFormat("%(message)s")
		if err != nil {
			panic(err)
		}
		if hs.formatter != "" {
			fspec = cfg.formatters[hs.formatter]
		}
		useColors := false
		if fspec.kind != fmtPlain {
			useColors = colors(fspec.useColors)
		}
		h.f = newFormatter(fspec.kind, fspec.segs, fspec.datefmt, useColors)
		switch hs.kind {
		case handlerNull:
			h.null = true
		case handlerStream:
			dst := env.stderr
			if hs.stdout {
				dst = env.stdout
			}
			h.lw.Store(acquireWriter(dst))
		case handlerFile:
			flags := os.O_WRONLY | os.O_CREATE
			if hs.appendTo {
				flags |= os.O_APPEND
			} else {
				flags |= os.O_TRUNC
			}
			open := func() (io.WriteCloser, error) { return os.OpenFile(hs.filename, flags, 0o666) }
			if hs.delay {
				h.open = open
			} else {
				f, err := open()
				if err != nil {
					closeAll()
					return nil, fmt.Errorf("handler %q: %w", name, err)
				}
				h.lw.Store(fileWriter(f))
			}
		}
		handlers[name] = h
		l.handlers = append(l.handlers, h)
	}
	pick := func(names []string) []*outHandler {
		var out []*outHandler
		for _, n := range names {
			out = append(out, handlers[n])
		}
		return out
	}

	root := &pyLogger{name: "root", level: levelWarning, propagate: true}
	apply := func(lg *pyLogger, s *loggerSpec) {
		if s == nil {
			return
		}
		if s.hasLevel {
			lg.level = s.level
		}
		lg.handlers = pick(s.handlers)
		lg.propagate = s.propagate
	}
	if cfg.root != nil {
		apply(root, cfg.root)
		root.propagate = true
	}
	mk := func(name string, parent *pyLogger) *pyLogger {
		lg := &pyLogger{name: name, propagate: true, parent: parent}
		apply(lg, cfg.loggers[name])
		return lg
	}
	uv := mk("uvicorn", root)
	errLog := mk("uvicorn.error", uv)
	accessLog := mk("uvicorn.access", uv)
	asgiLog := mk("uvicorn.asgi", uv)

	// dictConfig disables the loggers that exist when it runs and are not
	// named by it (nor children of a named one). Of uvicorn's loggers only
	// uvicorn.error exists then; uvicorn.access and uvicorn.asgi are created
	// later.
	_, namesUV := cfg.loggers["uvicorn"]
	_, namesErr := cfg.loggers["uvicorn.error"]
	errLog.disabled = cfg.disableExisting && !namesUV && !namesErr

	if spec.level != "" {
		n := logLevels[strings.ToLower(spec.level)]
		errLog.level, accessLog.level, asgiLog.level = n, n, n
	}
	if spec.noAccess {
		accessLog.handlers = nil
		accessLog.propagate = false
	}

	sh := func(lg *pyLogger, access bool) *slog.Logger {
		e := env
		h := &slogHandler{lg: lg, env: &e, stderr: l.lastResort, accessOnly: access}
		if access {
			l.accessH = h
		}
		s := slog.New(h)
		l.byLogger[lg.name] = s
		return s
	}
	l.err, l.access, l.asgi = sh(errLog, false), sh(accessLog, true), sh(asgiLog, false)
	return l, nil
}

// Close releases the files of the handlers. It is safe on a nil logger.
func (l *logger) Close() error {
	if l == nil {
		return nil
	}
	var first error
	for _, h := range l.handlers {
		if err := h.close(); err != nil && first == nil {
			first = err
		}
	}
	if lr := l.lastResort; lr != nil {
		l.lastResort = nil
		_ = lr.release()
	}
	return first
}

// byName returns the slog logger of "uvicorn.error", "uvicorn.access" or
// "uvicorn.asgi".
func (l *logger) byName(name string) *slog.Logger { return l.byLogger[name] }

func (l *logger) logf(level int, format string, args ...any) {
	if l == nil {
		return
	}
	ctx := context.Background()
	sl := toSlog(level)
	if !l.err.Enabled(ctx, sl) {
		return
	}
	msg := format
	if len(args) > 0 {
		msg = fmt.Sprintf(format, args...)
	}
	l.err.Log(ctx, sl, safeMessage(msg))
}

func (l *logger) tracef(format string, args ...any) { l.logf(levelTrace, format, args...) }
func (l *logger) debugf(format string, args ...any) { l.logf(levelDebug, format, args...) }
func (l *logger) infof(format string, args ...any)  { l.logf(levelInfo, format, args...) }
func (l *logger) warnf(format string, args ...any)  { l.logf(levelWarning, format, args...) }
func (l *logger) errorf(format string, args ...any) { l.logf(levelError, format, args...) }

// infoc logs msg at INFO; with colors on, colorMsg is shown instead
// (uvicorn: extra={"color_message": ...}).
func (l *logger) infoc(msg, colorMsg string) {
	if l == nil {
		return
	}
	l.err.LogAttrs(context.Background(), slog.LevelInfo, safeMessage(msg), slog.String("color_message", colorMsg))
}

func (l *logger) traceOn() bool {
	return l != nil && l.err.Enabled(context.Background(), slogTrace)
}

func (l *logger) accessOn() bool {
	return l != nil && l.access.Enabled(context.Background(), slog.LevelInfo)
}

func (l *logger) asgiOn() bool {
	return l != nil && l.asgi.Enabled(context.Background(), slogTrace)
}

// asgiTracef logs on uvicorn.asgi at TRACE (uvicorn: MessageLoggerMiddleware).
func (l *logger) asgiTracef(format string, args ...any) {
	if !l.asgiOn() {
		return
	}
	l.asgi.Log(context.Background(), slogTrace, safeMessage(fmt.Sprintf(format, args...)))
}

// logAccess writes the access log line of r, whose response is starting with
// status: client, request line and status, as uvicorn's
// '%(client_addr)s - "%(request_line)s" %(status_code)s'.
func (l *logger) logAccess(r *http.Request, status int) {
	l.logAccessFrom(r, clientAddr(r), "", status)
}

// logAccessFrom is logAccess with the client address and the root path (--root-path, in
// front of the raw path) given (see setClientAddr).
// The access log is on by default and runs for every request, so it does not
// build a slog.Record: the handler of uvicorn.access gets the record directly,
// after one Enabled check, and the time is read only if a format asks for it.
func (l *logger) logAccessFrom(r *http.Request, client, root string, status int) {
	if !l.accessOn() {
		return
	}
	rec := &struct {
		logRecord
		info accessInfo
	}{}
	rec.info = accessInfo{
		clientAddr:  safeText(client),
		method:      safeText(r.Method),
		path:        accessPath(r, root),
		httpVersion: httpVersion(r),
		status:      status,
	}
	a := &rec.info
	rec.logRecord = logRecord{
		name: l.accessH.lg.name, level: levelInfo, access: a, clock: l.accessH.env.now,
		msg: a.clientAddr + ` - "` + a.method + " " + a.path + " HTTP/" + a.httpVersion + `" ` + strconv.Itoa(status),
	}
	l.accessH.lg.handle(&rec.logRecord, l.accessH.stderr)
}

// clientAddr is uvicorn's get_client_addr: "host:port" with no brackets around
// an IPv6 host, and "" when there is no client (a Unix socket).
func clientAddr(r *http.Request) string {
	host, port, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return ""
	}
	return host + ":" + port
}

func httpVersion(r *http.Request) string {
	switch r.ProtoMajor {
	case 0:
		return "1.1"
	case 2, 3:
		return strconv.Itoa(r.ProtoMajor)
	}
	return fmt.Sprintf("%d.%d", r.ProtoMajor, r.ProtoMinor)
}

// accessPath is uvicorn's get_path_with_query_string: the raw path as latin-1
// text, "?" and the query when there is one, with the quote escaped as %22. The
// text is also made safe for a log line (safe against control characters).
func accessPath(r *http.Request, root string) string {
	uri := r.RequestURI
	if uri == "" && r.URL != nil {
		uri = r.URL.RequestURI()
	}
	raw, query, _ := strings.Cut(uri, "?")
	p := latin1Safe(root + raw)
	if query != "" {
		p += "?" + latin1Safe(query)
	}
	return strings.ReplaceAll(p, `"`, "%22")
}

// latin1Safe reads s as latin-1 bytes (Python: raw_path.decode("latin1")) and
// escapes the control characters, C1 included.
func latin1Safe(s string) string {
	plain := true
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] >= 0x7f {
			plain = false
			break
		}
	}
	if plain {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\n':
			b.WriteString(`\n`)
		case c == '\r':
			b.WriteString(`\r`)
		case c == '\t':
			b.WriteString(`\t`)
		case c < 0x20 || (c >= 0x7f && c <= 0x9f):
			fmt.Fprintf(&b, `\x%02x`, c)
		case c >= 0xa0:
			b.WriteRune(rune(c))
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// stdlog adapts the logger for http.Server.ErrorLog (connection-level errors
// such as TLS handshake failures), which uvicorn logs on uvicorn.error.
func (l *logger) stdlog() *log.Logger {
	return log.New(errorWriter{l}, "", 0)
}

type errorWriter struct{ l *logger }

// Write logs the message on one line: what net/http reports can contain text
// from the client.
func (e errorWriter) Write(p []byte) (int, error) {
	e.l.errorf("%s", safeText(strings.TrimRight(string(p), "\n")))
	return len(p), nil
}

// traceConnState logs "HTTP connection made" and "HTTP connection lost" at
// TRACE (uvicorn: connection_made and connection_lost of the protocol). A
// connection that is hijacked (WebSocket) is no longer an HTTP connection.
func traceConnState(lg *logger) func(net.Conn, http.ConnState) {
	return func(c net.Conn, st http.ConnState) {
		var what string
		switch st {
		case http.StateNew:
			what = "HTTP connection made"
		case http.StateClosed, http.StateHijacked:
			what = "HTTP connection lost"
		default:
			return
		}
		prefix := ""
		if host, port, err := net.SplitHostPort(c.RemoteAddr().String()); err == nil {
			prefix = safeText(host) + ":" + port + " - "
		}
		lg.tracef("%s%s", prefix, what)
	}
}
