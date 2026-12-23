package middleware

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

// corsAllMethods is starlette.middleware.cors.ALL_METHODS, what "*" in the allowed
// methods stands for.
var corsAllMethods = []string{"DELETE", "GET", "HEAD", "OPTIONS", "PATCH", "POST", "PUT", "QUERY"}

// corsSafelisted are the request headers that a browser always allows
// (SAFELISTED_HEADERS), added to the allowed headers.
var corsSafelisted = []string{"Accept", "Accept-Language", "Content-Language", "Content-Type"}

type corsConfig struct {
	origins        []string
	methods        []string
	headers        []string
	credentials    bool
	originRegex    string
	hasOriginRegex bool
	privateNetwork bool
	expose         []string
	maxAge         int
}

// CORSOption configures [CORS].
type CORSOption func(*corsConfig)

// CORSAllowOrigins sets the origins that may make cross-origin requests, for example
// "https://example.org". "*" allows any origin (Starlette: allow_origins; the default is
// none).
func CORSAllowOrigins(origins ...string) CORSOption {
	return func(c *corsConfig) { c.origins = slices.Clone(origins) }
}

// CORSAllowOriginRegex sets a regular expression that an allowed origin must match in
// full, "https://.*\.example\.org" for example (Starlette: allow_origin_regex, which
// uses re.fullmatch). The expression is compiled with package regexp (RE2), so it
// cannot take long to match, and it has no lookahead, backreferences or Python's \Z;
// an expression that does not compile panics here, as regexp.MustCompile does.
// \d, \w and \s match ASCII only.
func CORSAllowOriginRegex(pattern string) CORSOption {
	return func(c *corsConfig) { c.originRegex, c.hasOriginRegex = pattern, true }
}

// CORSAllowMethods sets the methods allowed for cross-origin requests (Starlette:
// allow_methods; the default is GET). "*" stands for every standard method: DELETE,
// GET, HEAD, OPTIONS, PATCH, POST, PUT and QUERY.
func CORSAllowMethods(methods ...string) CORSOption {
	return func(c *corsConfig) { c.methods = slices.Clone(methods) }
}

// CORSAllowHeaders sets the request headers allowed for cross-origin requests
// (Starlette: allow_headers). "*" allows any: the headers a preflight request asks for
// are mirrored back. Accept, Accept-Language, Content-Language and Content-Type are always
// allowed.
func CORSAllowHeaders(headers ...string) CORSOption {
	return func(c *corsConfig) { c.headers = slices.Clone(headers) }
}

// CORSAllowCredentials tells browsers that cookies and authorization headers may be
// sent (Starlette: allow_credentials; the default is false). With it, an allowed origin
// is always answered with its own name, never "*".
func CORSAllowCredentials(allow bool) CORSOption {
	return func(c *corsConfig) { c.credentials = allow }
}

// CORSAllowPrivateNetwork answers a preflight request that asks for private network
// access (Starlette: allow_private_network; the default is false, which refuses such
// a request).
func CORSAllowPrivateNetwork(allow bool) CORSOption {
	return func(c *corsConfig) { c.privateNetwork = allow }
}

// CORSExposeHeaders sets the response headers that the browser may show to the script
// (Starlette: expose_headers).
func CORSExposeHeaders(headers ...string) CORSOption {
	return func(c *corsConfig) { c.expose = slices.Clone(headers) }
}

// CORSMaxAge sets how long, in seconds, a browser may cache the answer to a preflight
// request (Starlette: max_age; the default is 600).
func CORSMaxAge(seconds int) CORSOption {
	return func(c *corsConfig) { c.maxAge = seconds }
}

type headerValue struct {
	key string
	val []string
}

type cors struct {
	allowOrigins   map[string][]string // each origin: the shared value of its Access-Control-Allow-Origin
	allowMethods   []string
	allowHeaders   map[string]struct{} // lower-cased
	allowAllOrigin bool
	allowAllHeader bool
	credentials    bool
	explicitOrigin bool // preflight_explicit_allow_origin
	originRegex    *regexp.Regexp
	privateNetwork bool

	simple    []headerValue
	preflight []headerValue
}

// static is a header whose value never changes. The one-element slice is shared by all the
// responses that get the header, so it has capacity 1 (Header.Add reallocates and cannot
// write into it); nothing may assign to its element.
func static(key, value string) headerValue {
	return headerValue{key, []string{value}[:1:1]}
}

// CORS returns the middleware of Cross-Origin Resource Sharing (FastAPI:
// fastapi.middleware.cors.CORSMiddleware, which is Starlette's).
//
// A request with an Origin header gets the CORS headers on its response, as long as the
// origin is allowed; a response to a request from an origin that is not allowed carries no
// Access-Control-Allow-Origin, which is how a browser knows to refuse it. A preflight
// request (OPTIONS with Origin and Access-Control-Request-Method) is answered by the
// middleware itself, 200 "OK", or 400 "Disallowed CORS origin, method, headers" naming
// what it refused (origin, method, headers, private-network). The Vary header names Origin
// wherever the answer depends on it.
//
// The defaults are restrictive: no origin, only GET, no extra headers, no credentials,
// max age 600. The middleware must be outside the code that raises errors for the
// error responses to carry the headers; App.AddMiddleware puts it outside the exception
// handlers, so a 404, a 422 and a handled exception do.
//
// A WebSocket handshake passes through untouched, as in Starlette.
//
// CORS panics if CORSAllowOriginRegex does not compile.
func CORS(opts ...CORSOption) fastapi.Middleware {
	cfg := corsConfig{methods: []string{"GET"}, maxAge: 600}
	for _, o := range opts {
		o(&cfg)
	}
	c := newCORS(&cfg)
	return func(next http.Handler) http.Handler {
		return &corsHandler{c: c, next: next}
	}
}

func newCORS(cfg *corsConfig) *cors {
	c := &cors{credentials: cfg.credentials, privateNetwork: cfg.privateNetwork}
	methods := cfg.methods
	if slices.Contains(methods, "*") {
		methods = corsAllMethods
	}
	c.allowMethods = slices.Clone(methods)
	if cfg.hasOriginRegex {
		// The expression as given must compile on its own (Python's re.compile): wrapping it
		// first would let an unbalanced one such as "a)|(b" through.
		if _, err := regexp.Compile(cfg.originRegex); err != nil {
			panic(fmt.Sprintf("middleware: CORSAllowOriginRegex %q: %v", cfg.originRegex, err))
		}
		re, err := regexp.Compile(`^(?:` + cfg.originRegex + `)$`)
		if err != nil {
			panic(fmt.Sprintf("middleware: CORSAllowOriginRegex %q: %v", cfg.originRegex, err))
		}
		c.originRegex = re
	}
	c.allowAllOrigin = slices.Contains(cfg.origins, "*")
	c.allowAllHeader = slices.Contains(cfg.headers, "*")
	c.explicitOrigin = !c.allowAllOrigin || cfg.credentials
	c.allowOrigins = make(map[string][]string, len(cfg.origins))
	for _, o := range cfg.origins {
		c.allowOrigins[o] = []string{o}[:1:1]
	}

	if c.allowAllOrigin {
		c.simple = append(c.simple, static("Access-Control-Allow-Origin", "*"))
	}
	if cfg.credentials {
		c.simple = append(c.simple, static("Access-Control-Allow-Credentials", "true"))
	}
	if len(cfg.expose) > 0 {
		c.simple = append(c.simple, static("Access-Control-Expose-Headers", strings.Join(cfg.expose, ", ")))
	}

	c.preflight = append(c.preflight, static("Vary",
		"Origin, Access-Control-Request-Method, Access-Control-Request-Headers, Access-Control-Request-Private-Network"))
	if !c.explicitOrigin {
		c.preflight = append(c.preflight, static("Access-Control-Allow-Origin", "*"))
	}
	c.preflight = append(c.preflight,
		static("Access-Control-Allow-Methods", strings.Join(methods, ", ")),
		static("Access-Control-Max-Age", strconv.Itoa(cfg.maxAge)))
	// sorted(SAFELISTED_HEADERS | set(allow_headers)): a set, then code point order.
	headers := slices.Clone(corsSafelisted)
	for _, h := range cfg.headers {
		if !slices.Contains(headers, h) {
			headers = append(headers, h)
		}
	}
	slices.Sort(headers)
	c.allowHeaders = make(map[string]struct{}, len(headers))
	for _, h := range headers {
		c.allowHeaders[asciiLower(h)] = struct{}{}
	}
	if !c.allowAllHeader {
		c.preflight = append(c.preflight, static("Access-Control-Allow-Headers", strings.Join(headers, ", ")))
	}
	if cfg.credentials {
		c.preflight = append(c.preflight, static("Access-Control-Allow-Credentials", "true"))
	}
	return c
}

func (c *cors) isAllowedOrigin(origin string) bool {
	if c.allowAllOrigin {
		return true
	}
	if c.originRegex != nil && c.originRegex.MatchString(origin) {
		return true
	}
	_, ok := c.allowOrigins[origin]
	return ok
}

// originValue is the value of Access-Control-Allow-Origin that answers origin.
func (c *cors) originValue(origin string) []string {
	if v, ok := c.allowOrigins[origin]; ok {
		return v
	}
	return []string{origin}
}

type corsHandler struct {
	c    *cors
	next http.Handler
}

func (h *corsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if isWebSocketUpgrade(r) {
		h.next.ServeHTTP(w, r)
		return
	}
	origin, hasOrigin := first(r.Header["Origin"])
	if hasOrigin && r.Method == http.MethodOptions && len(r.Header["Access-Control-Request-Method"]) > 0 {
		h.c.preflightResponse(w, r, origin)
		return
	}
	cw := corsWriterPool.Get().(*corsWriter)
	cw.ResponseWriter, cw.c, cw.origin, cw.hasOrigin, cw.started = w, h.c, origin, hasOrigin, false
	defer cw.release()
	h.next.ServeHTTP(cw, r)
	// A handler that returns without writing anything gets net/http's implicit 200, which
	// has the headers of the map at this point (Starlette always sends http.response.start).
	cw.start()
}

// preflightResponse is CORSMiddleware.preflight_response.
func (c *cors) preflightResponse(w http.ResponseWriter, r *http.Request, origin string) {
	h := w.Header()
	for _, kv := range c.preflight {
		h[kv.key] = kv.val
	}
	const (
		fOrigin = 1 << iota
		fMethod
		fHeaders
		fPrivate
	)
	var failures int

	if c.isAllowedOrigin(origin) && !hasCTL(origin) {
		if c.explicitOrigin {
			h["Access-Control-Allow-Origin"] = c.originValue(origin)
		}
	} else {
		failures |= fOrigin
	}

	method, _ := first(r.Header["Access-Control-Request-Method"])
	if !slices.Contains(c.allowMethods, method) {
		failures |= fMethod
	}

	if requested, ok := first(r.Header["Access-Control-Request-Headers"]); ok {
		if c.allowAllHeader {
			// Any header is allowed: they are mirrored back.
			if hasCTL(requested) {
				failures |= fHeaders
			} else {
				h["Access-Control-Allow-Headers"] = []string{requested}
			}
		} else if !c.headersAllowed(requested) {
			failures |= fHeaders
		}
	}

	if _, ok := first(r.Header["Access-Control-Request-Private-Network"]); ok {
		if c.privateNetwork {
			h["Access-Control-Allow-Private-Network"] = []string{"true"}
		} else {
			failures |= fPrivate
		}
	}

	if failures == 0 {
		plainText(w, http.StatusOK, "OK")
		return
	}
	var sb strings.Builder
	sb.WriteString("Disallowed CORS ")
	sep := ""
	for _, f := range [...]struct {
		bit  int
		name string
	}{{fOrigin, "origin"}, {fMethod, "method"}, {fHeaders, "headers"}, {fPrivate, "private-network"}} {
		if failures&f.bit != 0 {
			sb.WriteString(sep)
			sb.WriteString(f.name)
			sep = ", "
		}
	}
	plainText(w, http.StatusBadRequest, sb.String())
}

// headersAllowed checks the comma separated Access-Control-Request-Headers against
// the allowed headers: each name, stripped and lower-cased, must be one of them. An
// empty name (an empty header, "a,,b") is not.
func (c *cors) headersAllowed(requested string) bool {
	for {
		var name string
		i := strings.IndexByte(requested, ',')
		if i < 0 {
			name = requested
		} else {
			name = requested[:i]
		}
		if _, ok := c.allowHeaders[asciiLower(pyStrip(name))]; !ok {
			return false
		}
		if i < 0 {
			return true
		}
		requested = requested[i+1:]
	}
}

// simpleHeaders is CORSMiddleware.send for the start of a response: the headers a
// response to a request from origin (if the request has an Origin) gets.
func (c *cors) simpleHeaders(h http.Header, origin string, hasOrigin bool) {
	if hasOrigin {
		for _, kv := range c.simple {
			h[kv.key] = kv.val
		}
	}
	switch {
	case hasOrigin && c.allowAllOrigin && c.credentials,
		hasOrigin && !c.allowAllOrigin && c.isAllowedOrigin(origin):
		// With credentials the specific origin is answered instead of "*", and when only
		// some origins are allowed, the one that asked.
		if hasCTL(origin) {
			delete(h, "Access-Control-Allow-Origin")
			addVary(h, "Origin", sharedVaryOrigin)
			return
		}
		h["Access-Control-Allow-Origin"] = c.originValue(origin)
		addVary(h, "Origin", sharedVaryOrigin)
	default:
		addVary(h, "Origin", sharedVaryOrigin)
	}
}

// corsWriter applies the CORS headers when the response starts. It keeps Flush,
// ReadFrom, Hijack and Unwrap of the writer below.
type corsWriter struct {
	http.ResponseWriter
	c         *cors
	origin    string
	hasOrigin bool
	started   bool
}

var corsWriterPool = sync.Pool{New: func() any { return new(corsWriter) }}

func (w *corsWriter) release() {
	*w = corsWriter{}
	corsWriterPool.Put(w)
}

func (w *corsWriter) start() {
	if !w.started {
		w.started = true
		w.c.simpleHeaders(w.Header(), w.origin, w.hasOrigin)
	}
}

// WriteHeader implements http.ResponseWriter; interim responses pass untouched.
func (w *corsWriter) WriteHeader(code int) {
	if !informational(code) {
		w.start()
	}
	w.ResponseWriter.WriteHeader(code)
}

// Write implements http.ResponseWriter.
func (w *corsWriter) Write(p []byte) (int, error) {
	w.start()
	return w.ResponseWriter.Write(p)
}

// Flush implements http.Flusher.
func (w *corsWriter) Flush() { _ = w.FlushError() }

// FlushError is used by http.ResponseController.
func (w *corsWriter) FlushError() error {
	w.start()
	return flush(w.ResponseWriter)
}

// ReadFrom implements io.ReaderFrom (it keeps sendfile).
func (w *corsWriter) ReadFrom(r io.Reader) (int64, error) {
	w.start()
	return readFrom(w.ResponseWriter, r)
}

// Hijack implements http.Hijacker.
func (w *corsWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return http.NewResponseController(w.ResponseWriter).Hijack()
}

// Unwrap returns the writer below, for http.ResponseController.
func (w *corsWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
