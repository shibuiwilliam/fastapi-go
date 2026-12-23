package uvicorn

import (
	"bufio"
	"errors"
	"io"
	"net"
	"net/http"
	"net/textproto"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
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
}

// newHTTPGuard wraps h for the prepared Config c. lg may be nil.
func newHTTPGuard(c Config, lg *logger, h http.Handler) http.Handler {
	return &httpGuard{h: h, defs: newDefaultHeaders(c), lg: lg}
}

const internalServerErrorBody = "Internal Server Error"

// ServeHTTP implements http.Handler.
func (g *httpGuard) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	gw, st := newGuardWriter(w, r, g.defs, g.lg)
	st.lame = g.lame
	defer func() {
		rec := recover()
		if rec == nil {
			return
		}
		if rec == http.ErrAbortHandler { //nolint:errorlint // net/http compares by identity
			panic(rec) // the handler asked to abort the connection: not an error
		}
		st.logf("Exception in ASGI application\n%v\n\n%s", rec, debug.Stack())
		switch {
		case st.hijacked:
			// The connection is the handler's.
		case st.wroteHeader:
			// uvicorn closes the transport. A re-panic with ErrAbortHandler is
			// how a handler closes the connection without a log line.
			panic(http.ErrAbortHandler)
		default:
			st.send500(gw)
		}
	}()
	g.h.ServeHTTP(gw, r)
	st.finish(gw)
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

func (g *guardRW) logf(format string, args ...any) {
	if g.lg != nil {
		g.lg.errorf(format, args...)
	}
}

// Header implements http.ResponseWriter.
func (g *guardRW) Header() http.Header { return g.w.Header() }

// Unwrap returns the wrapped writer (for http.ResponseController).
func (g *guardRW) Unwrap() http.ResponseWriter { return g.w }

// start is the moment the final status is known: the defaults join the header
// map and the framing the handler declared is recorded.
func (g *guardRW) start(code int) {
	g.wroteHeader = true
	h := g.w.Header()
	g.defs.apply(h)
	if g.lame != nil && g.lame.Load() && code != http.StatusSwitchingProtocols {
		// Lame duck (uvicorn: connection.retire): the connection closes after
		// this response. HTTP/2 turns it into a GOAWAY.
		if !slices.ContainsFunc(h.Values("Connection"), func(v string) bool {
			return strings.EqualFold(strings.TrimSpace(v), "close")
		}) {
			h.Add("Connection", "close")
		}
	}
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
	if !g.wroteHeader && (code < 100 || code >= 200 || code == http.StatusSwitchingProtocols) {
		g.start(code)
	}
	g.w.WriteHeader(code) // informational (1xx) responses leave the response unstarted
}

// Write implements http.ResponseWriter. A write beyond the declared
// Content-Length fails with http.ErrContentLength (net/http), which is also
// what uvicorn's RuntimeError is; it is logged once.
func (g *guardRW) Write(p []byte) (int, error) {
	if !g.wroteHeader {
		g.start(http.StatusOK)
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
		g.start(http.StatusOK)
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
		g.start(http.StatusOK)
	}
	src, limit := r, int64(-1)
	if g.declared >= 0 && !g.noBody {
		limit = max(g.declared-g.written, 0)
		src = io.LimitReader(r, limit)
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
	g.written += n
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
		// HTTP/2 has no Connection header (RFC 9113 section 8.2.2): net/http would
		// drop it and close the connection, while uvicorn's HTTP/2 protocol answers
		// the 500 and keeps the connection (the other streams are not affected).
		h.Set("Connection", "close")
	}
	h.Set("Content-Length", strconv.Itoa(len(internalServerErrorBody)))
	gw.WriteHeader(http.StatusInternalServerError)
	_, _ = io.WriteString(gw, internalServerErrorBody)
}
