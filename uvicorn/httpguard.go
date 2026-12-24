package uvicorn

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/textproto"
	"runtime/debug"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/shibuiwilliam/fastapi-go/internal/proxyheaders"
	"github.com/shibuiwilliam/fastapi-go/internal/wsconfig"
)

// defaultServerHeader is the value of the Server header that the server adds
// (uvicorn: "uvicorn"). It names this server rather than uvicorn, because that
// is what answers; the header is volatile in the compat comparison. See
// docs/plan/risks.md Q-01.
const defaultServerHeader = "fastapi-go"

// defaultHeaders is the set of response headers that every response gets
// (uvicorn: server_state.default_headers = date + server + --header).
//
// uvicorn prepends them to the app's headers with no de-duplication, so an app
// that sets its own Server or Date sends the header twice. Here the handler
// wins: a default is added only when the handler has not set a header of that
// name (docs/compat.md).
type defaultHeaders struct {
	groups []headerGroup
	noDate bool
}

// headerGroup is every configured value of one header name, in order.
type headerGroup struct {
	name   string // canonical
	values []string
}

// newDefaultHeaders builds the plan from a prepared Config.
func newDefaultHeaders(c Config) *defaultHeaders {
	d := &defaultHeaders{noDate: c.NoDateHeader}
	index := map[string]int{}
	add := func(name, value string) {
		name = textproto.CanonicalMIMEHeaderKey(name)
		i, ok := index[name]
		if !ok {
			i = len(d.groups)
			index[name] = i
			d.groups = append(d.groups, headerGroup{name: name})
		}
		d.groups[i].values = append(d.groups[i].values, value)
	}
	custom := false
	for _, h := range c.Headers {
		if strings.EqualFold(h[0], "server") {
			custom = true
		}
	}
	if !c.NoServerHeader && !custom {
		add("Server", defaultServerHeader)
	}
	for _, h := range c.Headers {
		add(latin1Bytes(h[0]), latin1Bytes(h[1]))
	}
	return d
}

// latin1Bytes returns s with every rune (all <= U+00FF, see Config.Validate)
// as one byte, which is how uvicorn encodes the header ("latin1").
func latin1Bytes(s string) string {
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return s
	}
	b := make([]byte, 0, len(s))
	for _, r := range s {
		b = append(b, byte(r))
	}
	return string(b)
}

// apply adds the defaults that h lacks. A nil receiver adds nothing. The
// Date header is left to net/http, which formats it as uvicorn does (RFC 9110
// IMF-fixdate, GMT); with NoDateHeader a nil entry stops net/http from adding
// it.
func (d *defaultHeaders) apply(h http.Header) {
	if d == nil {
		return
	}
	// One backing array per response holds the values of every default that is
	// added, so a handler that edits a value in place cannot touch what other
	// responses see, at the cost of one allocation however many headers there are.
	need := 0
	for _, g := range d.groups {
		if _, set := h[g.name]; !set {
			need += len(g.values)
		}
	}
	if need > 0 {
		buf := make([]string, 0, need)
		for _, g := range d.groups {
			if _, set := h[g.name]; set {
				continue
			}
			start := len(buf)
			buf = append(buf, g.values...)
			h[g.name] = buf[start:len(buf):len(buf)]
		}
	}
	if d.noDate {
		if _, set := h["Date"]; !set {
			h["Date"] = nil
		}
	}
}

// httpGuard is the outermost layer around the served http.Handler. It does for
// an arbitrary handler what uvicorn's HTTP protocol does for an ASGI app:
// default headers, a 500 for a panic or for no response, and Content-Length
// enforcement. *fastapi.App recovers its own panics first (ServerError layer);
// this is the backstop for plain handlers.
type httpGuard struct {
	h    http.Handler
	defs *defaultHeaders
	lg   *logger
	lame *atomic.Bool // when set and true, every response closes its connection
	lim  *limits      // nil: no limits
	seq  atomic.Int64 // the request counter of the TRACE messages

	proxy    *proxyheaders.Trusted // nil: --no-proxy-headers
	rootPath string                // --root-path

	wsOff bool            // --ws none
	wsCfg wsconfig.Config // --ws-* (see wsConfig)
	wsReg *wsRegistry     // the live WebSocket connections
}

// newHTTPGuard wraps h for the prepared Config c. lg may be nil.
func newHTTPGuard(c Config, lg *logger, h http.Handler) http.Handler {
	g := &httpGuard{h: h, defs: newDefaultHeaders(c), lg: lg, rootPath: c.RootPath,
		wsOff: c.WS == "none", wsCfg: wsConfig(c), wsReg: newWSRegistry()}
	if !c.NoProxyHeaders {
		g.proxy = c.trustedPeers()
	}
	return g
}

const internalServerErrorBody = "Internal Server Error"

// ServeHTTP implements http.Handler.
func (g *httpGuard) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	gw, st := newGuardWriter(w, r, g.defs, g.lg)
	// --root-path and --proxy-headers: the scope the logs show and the handler gets.
	r, sc := g.scope(r)
	if isWebSocketUpgrade(r) {
		r = g.upgrade(r)
	}
	st.root = sc.rootPath
	if sc.hasClient {
		st.setClient(sc.client)
	}
	st.lame = g.lame
	st.retire = g.lim.expired(r) // limit_connection_max_age
	if g.lg.asgiOn() {
		st.seq = g.seq.Add(1)
		st.tracef("Started scope=%s", sc.repr(r))
	}
	h := g.h
	if g.lim.admit() {
		defer g.lim.done()
	} else {
		// limit_concurrency: the application is replaced by the 503.
		g.lg.warnf("Exceeded concurrency limit.")
		h = http.HandlerFunc(serviceUnavailable)
	}
	counted := false
	defer func() {
		rec := recover()
		if rec == nil {
			return
		}
		if rec == http.ErrAbortHandler { //nolint:errorlint // net/http compares by identity
			panic(rec) // the handler asked to abort the connection: not an error
		}
		st.tracef("Raised exception")
		st.logf("Exception in ASGI application\n%s\n\n%s", safeText(safeSprint(rec)), debug.Stack())
		switch {
		case st.hijacked:
			// The connection is the handler's.
		case st.wroteHeader:
			// uvicorn closes the transport. A re-panic with ErrAbortHandler is
			// how a handler closes the connection without a log line.
			panic(http.ErrAbortHandler)
		default:
			st.send500(gw)
			if !counted && r.Context().Err() == nil {
				counted = true
				g.lim.completed()
			}
		}
	}()
	h.ServeHTTP(gw, r)
	st.finish(gw)
	st.tracef("Completed")
	// uvicorn: on_response_complete, which only a response that went out
	// completes: not a hijack, and not one whose client was gone.
	if !st.hijacked && r.Context().Err() == nil {
		counted = true
		g.lim.completed()
	}
}

// guardRW is the ResponseWriter that httpGuard hands to the handler. The
// optional interfaces (Hijacker, Pusher, io.ReaderFrom) are added by
// newGuardWriter only when the wrapped writer has them.
type guardRW struct {
	w    http.ResponseWriter
	req  *http.Request
	defs *defaultHeaders
	lg   *logger
	lame *atomic.Bool

	client    string // the client address that replaces r.RemoteAddr (see setClientAddr)
	clientSet bool
	root      string // --root-path: in front of the raw path in the access log

	retire bool  // limit_connection_max_age: the connection is too old, close it
	seq    int64 // the TRACE number of the request; 0 when not traced

	wroteHeader bool
	hijacked    bool
	noBody      bool  // HEAD, 1xx, 204, 304: no body goes out, a Content-Length is not a promise
	declared    int64 // Content-Length the handler declared; -1 when none
	written     int64
	lengthError bool // a Content-Length violation has been logged
}

type (
	hijackMixin   struct{ g *guardRW }
	pushMixin     struct{ g *guardRW }
	readFromMixin struct{ g *guardRW }
)

func (m hijackMixin) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := m.g.w.(http.Hijacker).Hijack()
	if err == nil {
		m.g.hijacked = true
	}
	return conn, rw, err
}

func (m pushMixin) Push(target string, opts *http.PushOptions) error {
	return m.g.w.(http.Pusher).Push(target, opts)
}

func (m readFromMixin) ReadFrom(r io.Reader) (int64, error) { return m.g.readFrom(r) }

// newGuardWriter wraps w. The result has exactly the optional interfaces of w
// (Flusher is always present; w without one makes Flush a no-op), and Unwrap
// so that http.NewResponseController reaches w. defs and lg may be nil.
func newGuardWriter(w http.ResponseWriter, r *http.Request, defs *defaultHeaders, lg *logger) (http.ResponseWriter, *guardRW) {
	g := &guardRW{w: w, req: r, defs: defs, lg: lg, declared: -1}
	_, hj := w.(http.Hijacker)
	_, ps := w.(http.Pusher)
	_, rf := w.(io.ReaderFrom)
	h, p, f := hijackMixin{g}, pushMixin{g}, readFromMixin{g}
	switch {
	case hj && ps && rf:
		return struct {
			*guardRW
			hijackMixin
			pushMixin
			readFromMixin
		}{g, h, p, f}, g
	case hj && ps:
		return struct {
			*guardRW
			hijackMixin
			pushMixin
		}{g, h, p}, g
	case hj && rf:
		return struct {
			*guardRW
			hijackMixin
			readFromMixin
		}{g, h, f}, g
	case ps && rf:
		return struct {
			*guardRW
			pushMixin
			readFromMixin
		}{g, p, f}, g
	case hj:
		return struct {
			*guardRW
			hijackMixin
		}{g, h}, g
	case ps:
		return struct {
			*guardRW
			pushMixin
		}{g, p}, g
	case rf:
		return struct {
			*guardRW
			readFromMixin
		}{g, f}, g
	}
	return g, g
}

// tracef logs a TRACE message about the request on uvicorn.asgi
// (MessageLoggerMiddleware); it does nothing unless the request is traced.
func (g *guardRW) tracef(format string, args ...any) {
	if g.seq == 0 {
		return
	}
	g.lg.asgiTracef("%s [%d] %s", asgiPrefix(g.clientAddr()), g.seq, fmt.Sprintf(format, args...))
}

func (g *guardRW) logf(format string, args ...any) {
	if g.lg != nil {
		g.lg.errorf(format, args...)
	}
}

// Header implements http.ResponseWriter.
func (g *guardRW) Header() http.Header { return g.w.Header() }

// Unwrap returns the wrapped writer (for http.ResponseController).
func (g *guardRW) Unwrap() http.ResponseWriter { return g.w }

// begin starts the response with the final status code: start, and the status goes
// to the wrapped writer at once. A response that the guard counts as started but to which
// nothing is written (a zero-byte ReadFrom, a Write refused for exceeding the declared
// Content-Length) must still have the status, and the header map as start left it, that
// the log line and the default headers were made for: a later WriteHeader or header edit
// of the handler is as superfluous as it is in net/http.
func (g *guardRW) begin(code int) {
	g.start(code)
	g.w.WriteHeader(code)
}

// start is the moment the final status is known: the defaults join the header
// map and the framing the handler declared is recorded.
func (g *guardRW) start(code int) {
	g.wroteHeader = true
	h := g.w.Header()
	g.defs.apply(h)
	if code != http.StatusSwitchingProtocols {
		// Lame duck (uvicorn: connection.retire) and a connection past its
		// limit_connection_max_age: the connection closes after this
		// response. HTTP/2 turns it into a GOAWAY.
		if (g.lame != nil && g.lame.Load()) || g.retire {
			// Normalised to exactly "close": net/http's HTTP/2 server sends the
			// GOAWAY only for that spelling, not for "Close" or "keep-alive, close".
			h.Set("Connection", "close")
		}
		// The access log line is written when the response starts, as in
		// uvicorn's send(); a WebSocket handshake (101) is logged by the
		// WebSocket implementation.
		if g.lg.accessOn() { // the client address is not worked out for nothing
			g.lg.logAccessFrom(g.req, g.clientAddr(), g.root, code)
		}
	}
	g.tracef("Send {'type': 'http.response.start', 'status': %d, 'headers': '<...>'}", code)
	g.noBody = g.req.Method == http.MethodHead || code < 200 || code == http.StatusNoContent || code == http.StatusNotModified
	// uvicorn: Transfer-Encoding wins over Content-Length.
	if len(h["Transfer-Encoding"]) == 0 {
		if v := strings.TrimSpace(h.Get("Content-Length")); v != "" {
			if n, err := strconv.ParseInt(v, 10, 64); err == nil && n >= 0 {
				g.declared = n
			}
		}
	}
}

// WriteHeader implements http.ResponseWriter.
func (g *guardRW) WriteHeader(code int) {
	if g.wroteHeader {
		// net/http's "superfluous WriteHeader call": ignored. It must not reach the wrapped
		// writer, which may not have been told the status yet (see begin).
		return
	}
	if code < 100 || code >= 200 || code == http.StatusSwitchingProtocols {
		g.begin(code)
		return
	}
	g.w.WriteHeader(code) // informational (1xx) responses leave the response unstarted
}

// Write implements http.ResponseWriter. A write beyond the declared
// Content-Length fails with http.ErrContentLength (net/http), which is also
// what uvicorn's RuntimeError is; it is logged once.
func (g *guardRW) Write(p []byte) (int, error) {
	if !g.wroteHeader {
		g.begin(http.StatusOK)
	}
	if g.declared >= 0 && !g.noBody && g.written+int64(len(p)) > g.declared {
		// net/http answers an overrun with ErrContentLength on HTTP/1.1 only;
		// the HTTP/2 writer has its own error. Refusing the write here makes the
		// behaviour, the error and the log line the same for both.
		g.longer()
		return 0, http.ErrContentLength
	}
	n, err := g.w.Write(p)
	g.written += int64(n)
	if n > 0 {
		g.tracef("Send {'type': 'http.response.body', 'body': '<%d bytes>', 'more_body': True}", n)
	}
	if err != nil && errors.Is(err, http.ErrContentLength) {
		g.longer()
	}
	return n, err
}

// Flush implements http.Flusher.
func (g *guardRW) Flush() { _ = g.FlushError() }

// FlushError flushes and reports the failure, which is how a streaming handler
// learns that the client is gone: http.ResponseController.Flush calls it in
// preference to Flush. The wrapped writer's own FlushError is used when it has
// one, its Flush otherwise, and http.ErrNotSupported when it has neither.
func (g *guardRW) FlushError() error {
	if !g.wroteHeader {
		g.begin(http.StatusOK)
	}
	switch f := g.w.(type) {
	case interface{ FlushError() error }:
		return f.FlushError()
	case http.Flusher:
		f.Flush()
		return nil
	}
	return http.ErrNotSupported
}

func (g *guardRW) longer() {
	if g.req.Method == http.MethodHead || g.lengthError {
		return
	}
	g.lengthError = true
	g.logf("Response content longer than Content-Length")
}

// readFrom is io.ReaderFrom. With a declared Content-Length the source is
// limited to what is left, so that net/http's sendfile path stays usable and
// the excess is detected instead of sent.
func (g *guardRW) readFrom(r io.Reader) (int64, error) {
	if !g.wroteHeader {
		g.begin(http.StatusOK)
	}
	src, limit := r, int64(-1)
	// inner is the reader the caller gave when it is an io.LimitedReader whose limit
	// is replaced by ours (see below), repl the one that stands in for it, and
	// replN the limit repl started with: what repl consumed is taken off inner.N
	// afterwards, from repl.N and not from the count that ReadFrom reports.
	var (
		inner, repl *io.LimitedReader
		replN       int64
	)
	if g.declared >= 0 && !g.noBody {
		limit = max(g.declared-g.written, 0)
		if lr, ok := r.(*io.LimitedReader); ok {
			// net's sendfile looks through one io.LimitedReader to the file, not two:
			// a file response that is already limited (FileResponse) must stay one
			// layer, or it is copied through user space. The limit is the smaller one.
			inner = lr
			replN = min(lr.N, limit)
			repl = &io.LimitedReader{R: lr.R, N: replN}
			src = repl
		} else {
			src = io.LimitReader(r, limit)
		}
	}
	var (
		n   int64
		err error
	)
	if rf, ok := g.w.(io.ReaderFrom); ok {
		n, err = rf.ReadFrom(src)
	} else {
		n, err = io.Copy(struct{ io.Writer }{g.w}, src)
	}
	if inner != nil {
		inner.N -= replN - repl.N
	}
	g.written += n
	if n > 0 {
		g.tracef("Send {'type': 'http.response.body', 'body': '<%d bytes>', 'more_body': True}", n)
	}
	if err == nil && limit >= 0 && n == limit {
		var one [1]byte
		if m, _ := io.ReadFull(r, one[:]); m > 0 {
			g.longer()
			return n, http.ErrContentLength
		}
	}
	if err != nil && errors.Is(err, http.ErrContentLength) {
		g.longer()
	}
	return n, err
}

// finish is the check after the handler returned normally.
func (g *guardRW) finish(gw http.ResponseWriter) {
	if g.hijacked {
		return
	}
	disconnected := g.req.Context().Err() != nil
	if g.wroteHeader {
		g.tracef("Send {'type': 'http.response.body', 'body': '<0 bytes>', 'more_body': False}")
	}
	if !g.wroteHeader {
		if disconnected {
			return // uvicorn: "and not self.disconnected"
		}
		g.logf("Handler returned without writing a response.")
		g.send500(gw)
		return
	}
	if g.declared >= 0 && !g.noBody && g.written < g.declared && !g.lengthError && !disconnected {
		// net/http closes the connection itself: the framing is lost.
		g.lengthError = true
		g.logf("Response content shorter than Content-Length")
	}
}

// send500 is uvicorn's send_500_response: text/plain, Connection: close, and
// none of the headers the handler had set. The response goes out through gw so
// that the default headers are added.
func (g *guardRW) send500(gw http.ResponseWriter) {
	h := g.w.Header()
	clear(h)
	h.Set("Content-Type", "text/plain; charset=utf-8")
	if g.req.ProtoMajor < 2 {
		// HTTP/2 has no Connection header (RFC 9113 section 8.2.2): net/http turns
		// "close" into a graceful GOAWAY after the streams in progress, so every
		// 500 would make the client reconnect, while uvicorn's HTTP/2 protocol
		// strips the header, answers the 500 and keeps the connection. As for the
		// 503 of the concurrency limit, a lame duck or a connection past its age
		// still gets the header from start().
		h.Set("Connection", "close")
	}
	h.Set("Content-Length", strconv.Itoa(len(internalServerErrorBody)))
	gw.WriteHeader(http.StatusInternalServerError)
	_, _ = io.WriteString(gw, internalServerErrorBody)
}

// asgiPrefix is the prefix of the uvicorn.asgi messages: "host:port - ASGI",
// or "ASGI" without a client.
func asgiPrefix(client string) string {
	if client != "" {
		return safeText(client) + " - ASGI"
	}
	return "ASGI"
}

// setClient replaces the client address that the access log and the TRACE
// messages show (uvicorn: the "client" of the scope, which ProxyHeadersMiddleware
// rewrites). The guard is the outermost layer and keeps the request that it
// was given, so a layer inside it cannot change what it logs by changing the
// request; it calls setClientAddr instead. Not a method of the exported API.
func (g *guardRW) setClient(addr string) { g.client, g.clientSet = addr, true }

// clientAddr is the client of the request: the replacement if there is one.
func (g *guardRW) clientAddr() string {
	if g.clientSet {
		return g.client
	}
	return clientAddr(g.req)
}

// setClientAddr tells the guard that wraps w (found through Unwrap, at most
// maxUnwrapDepth levels) the real client of the request, "host:port" or "" for
// none, as a proxy-headers layer inside the server does (P8-09). It reports
// whether a guard was found. It costs nothing when it is not called: no context
// value and no request copy per request.
func setClientAddr(w http.ResponseWriter, addr string) bool {
	for range maxUnwrapDepth {
		if c, ok := w.(interface{ setClient(string) }); ok {
			c.setClient(addr)
			return true
		}
		u, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return false
		}
		w = u.Unwrap()
	}
	return false
}

// scopeRepr is the scope of a request as the TRACE message shows it (see
// scopeInfo.repr), for a request that the server did not change.
func scopeRepr(r *http.Request) string { return scopeInfo{}.repr(r) }

// repr is the scope of a request as the TRACE message shows it: the fields of an ASGI
// HTTP scope that exist here, in Python's dict notation, with what --root-path and the
// proxy headers changed.
func (sc scopeInfo) repr(r *http.Request) string {
	q := func(s string) string {
		s = strings.ReplaceAll(safeText(s), `\`, `\\`)
		return "'" + strings.ReplaceAll(s, "'", `\'`) + "'"
	}
	uri := r.RequestURI
	if uri == "" && r.URL != nil {
		uri = r.URL.RequestURI()
	}
	rawPath, query, _ := strings.Cut(uri, "?")
	scheme := sc.scheme
	if scheme == "" {
		scheme = "http"
		if r.TLS != nil {
			scheme = "https"
		}
	}
	var b strings.Builder
	b.WriteString("{'type': 'http', 'http_version': " + q(httpVersion(r)))
	switch {
	case sc.hasClient:
		b.WriteString(", 'client': (" + q(sc.host) + ", " + strconv.Itoa(sc.port) + ")")
	default:
		if host, port, err := net.SplitHostPort(r.RemoteAddr); err == nil {
			b.WriteString(", 'client': (" + q(host) + ", " + port + ")")
		}
	}
	b.WriteString(", 'scheme': " + q(scheme) + ", 'method': " + q(r.Method))
	path := ""
	if r.URL != nil {
		path = r.URL.Path
	}
	if sc.rootPath != "" {
		b.WriteString(", 'root_path': " + q(sc.rootPath))
	}
	b.WriteString(", 'path': " + q(sc.rootPath+path) + ", 'raw_path': b" + q(sc.rootPath+rawPath))
	b.WriteString(", 'query_string': b" + q(query) + ", 'headers': '<...>'}")
	return b.String()
}

// safeSprint is fmt.Sprint(v) for a value that may be a panic from a String or
// Error method: the logging of a failure must not fail.
func safeSprint(v any) (s string) {
	defer func() {
		if r := recover(); r != nil {
			s = "<panic while formatting the value>"
		}
	}()
	return fmt.Sprint(v)
}
