package fastapitest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
)

// backgroundWaiter is implemented by *fastapi.App (App.WaitBackground).
type backgroundWaiter interface {
	WaitBackground(ctx context.Context) error
}

const (
	// maxRedirects is httpx's default max_redirects.
	maxRedirects = 20
	// backgroundTimeout bounds the wait for background tasks after a request, and
	// the lifespan shutdown. A task that takes longer is a bug in the test.
	backgroundTimeout = 30 * time.Second
)

// Client is an in-process test client (Starlette: TestClient). Requests are
// served by calling the handler directly, without a network listener. Failed
// assertions, transport errors and (unless disabled) server exceptions fail the
// test through t. A Client is safe for concurrent use.
//
// A Client reports failures to the testing.TB it was made with, and t.Fatalf must
// be called from the goroutine of that test. To use a client made in a parent
// test inside a subtest, take a view with WithT.
type Client struct {
	*shared
	t testing.TB
}

// shared is the state that a Client and its WithT views have in common.
type shared struct {
	root   testing.TB // the test New was called with: Close reports to it
	h      http.Handler
	cfg    config
	base   *url.URL
	jar    *jar
	rt     *transport
	waiter backgroundWaiter
	ls     Lifespan
	life   *lifeEntry

	mu      sync.Mutex
	open    map[*exchange]struct{}
	started bool
	closed  bool
}

// New returns a Client for h. If h has a Build() error method (as *fastapi.App
// does), New calls it and fails the test on error. If h has Startup and Shutdown
// methods (Lifespan, as *fastapi.App does), New runs Startup and registers
// Shutdown with t.Cleanup (see NoLifespan); a failing Startup fails the test.
// Several clients of the same app share one lifespan: the first New starts it and
// the last Close shuts it down. Close, also registered with t.Cleanup, aborts the
// responses still open.
func New(t testing.TB, h http.Handler, opts ...Option) *Client {
	t.Helper()
	if h == nil {
		t.Fatal("fastapitest: New: nil handler")
	}
	cfg := defaultConfig()
	for _, o := range opts {
		if o != nil {
			o.apply(&cfg)
		}
	}
	base, err := parseBase(cfg.baseURL)
	if err != nil {
		t.Fatalf("fastapitest: invalid base URL %q: %v", cfg.baseURL, err)
	}
	sh := &shared{root: t, h: h, cfg: cfg, base: base, jar: newJar(), open: map[*exchange]struct{}{}}
	c := &Client{shared: sh, t: t}
	sh.rt = &transport{c: sh}
	sh.waiter, _ = h.(backgroundWaiter)
	for _, p := range cfg.req.cookies {
		sh.jar.setDefault(p.k, p.v)
	}
	t.Cleanup(c.Close)

	if b, ok := h.(interface{ Build() error }); ok {
		if err := b.Build(); err != nil {
			t.Fatalf("fastapitest: building the app failed: %v", err)
		}
	}
	if ls, ok := h.(Lifespan); ok && cfg.lifespan {
		sh.ls = ls
		life, err := startLifespan(context.WithoutCancel(t.Context()), ls)
		if err != nil {
			t.Fatalf("fastapitest: lifespan startup failed: %v (an app whose lifespan was started elsewhere needs fastapitest.NoLifespan())", err)
		}
		sh.life, sh.started = life, true
	}
	return c
}

// WithT returns a view of the client that reports failures to t, and shares
// everything else with c: the cookie jar, the transport, the lifespan and the
// open responses. Use it when a client made in a parent test is used inside a
// subtest, because a failure calls t.Fatalf, which must run on the goroutine of
// the test that owns t (calling the parent's t.Fatalf from a subtest breaks the
// test runner):
//
//	c := fastapitest.New(t, app)
//	for _, tc := range cases {
//		t.Run(tc.name, func(t *testing.T) {
//			t.Parallel()
//			c := c.WithT(t) // a failure now fails this subtest only
//			c.Get(tc.path).AssertStatus(tc.status)
//		})
//	}
//
// The responses of the view report to t as well. Close on a view closes the
// shared client, like Close on c; the cleanup registered by New does it once.
func (c *Client) WithT(t testing.TB) *Client {
	if t == nil {
		c.t.Fatal("fastapitest: WithT: nil testing.TB")
	}
	t.Helper()
	return &Client{shared: c.shared, t: t}
}

// Close ends the client (Starlette: TestClient.close and leaving the
// "with TestClient(app)" block). It cancels the responses that were not read to
// the end and waits for their handlers, then runs the lifespan shutdown. It is
// called by t.Cleanup, and calling it earlier is allowed: a second call does
// nothing. Server exceptions that surface here fail the test.
func (c *Client) Close() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	exs := make([]*exchange, 0, len(c.open))
	for ex := range c.open {
		exs = append(exs, ex)
	}
	c.mu.Unlock()

	t := c.root
	t.Helper()
	var errs []error
	for _, ex := range exs {
		ex.abort()
		errs = append(errs, ex.finish()...)
	}
	if c.cfg.raise {
		for _, err := range errs {
			t.Errorf("fastapitest: unhandled server error:\n%s", describe(err))
		}
	}
	if c.started {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), backgroundTimeout)
		defer cancel()
		if err := stopLifespan(ctx, c.ls, c.life); err != nil {
			t.Errorf("fastapitest: lifespan shutdown failed: %v", err)
		}
	}
}

// register adds ex to the open exchanges; it fails when the client is closed.
func (c *shared) register(ex *exchange) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return false
	}
	c.open[ex] = struct{}{}
	return true
}

func (c *shared) unregister(ex *exchange) {
	c.mu.Lock()
	delete(c.open, ex)
	c.mu.Unlock()
}

// Transport returns the in-process http.RoundTripper of the client. It serves
// requests for any host with the handler, so an *http.Client that uses it can run
// code that takes one against the app. It does not keep cookies, follow redirects
// or decode bodies (see HTTPClient), and server exceptions of requests made
// through it fail the test when the client is closed.
func (c *Client) Transport() http.RoundTripper { return c.rt }

// HTTPClient returns an *http.Client that uses Transport and the cookie jar of
// the client, with net/http's redirect policy.
func (c *Client) HTTPClient() *http.Client {
	return &http.Client{Transport: c.rt, Jar: c.jar}
}

// Cookies returns the cookies the client holds (httpx: client.cookies): those
// given to New and the ones servers set, whether or not they would be sent to the
// base URL. A value is as the server wrote it, quotes included.
func (c *Client) Cookies() []*http.Cookie { return c.jar.all() }

// Get sends a GET request.
func (c *Client) Get(path string, opts ...RequestOption) *Response {
	c.t.Helper()
	return c.Request(http.MethodGet, path, opts...)
}

// Post sends a POST request.
func (c *Client) Post(path string, opts ...RequestOption) *Response {
	c.t.Helper()
	return c.Request(http.MethodPost, path, opts...)
}

// Put sends a PUT request.
func (c *Client) Put(path string, opts ...RequestOption) *Response {
	c.t.Helper()
	return c.Request(http.MethodPut, path, opts...)
}

// Patch sends a PATCH request.
func (c *Client) Patch(path string, opts ...RequestOption) *Response {
	c.t.Helper()
	return c.Request(http.MethodPatch, path, opts...)
}

// Delete sends a DELETE request.
func (c *Client) Delete(path string, opts ...RequestOption) *Response {
	c.t.Helper()
	return c.Request(http.MethodDelete, path, opts...)
}

// Head sends a HEAD request.
func (c *Client) Head(path string, opts ...RequestOption) *Response {
	c.t.Helper()
	return c.Request(http.MethodHead, path, opts...)
}

// Options sends an OPTIONS request.
func (c *Client) Options(path string, opts ...RequestOption) *Response {
	c.t.Helper()
	return c.Request(http.MethodOptions, path, opts...)
}

// Request sends a request with any method and returns the response once its body
// has been read, the handler has returned and the background tasks have run
// (httpx: client.request). path is relative to the base URL, or an absolute
// http(s) URL.
func (c *Client) Request(method, path string, opts ...RequestOption) *Response {
	c.t.Helper()
	s := c.send(method, path, opts)
	return s.buffer()
}

// Stream sends a request and returns as soon as the response header is
// available, with the body still to be read (httpx: client.stream). The caller
// reads Body, Chunks or Lines and calls Close; closing before the end cancels
// the request. Close is also called when the client is closed.
func (c *Client) Stream(method, path string, opts ...RequestOption) *StreamResponse {
	c.t.Helper()
	return c.send(method, path, opts).stream()
}

// sent is a response whose header has arrived and whose body has not been read.
type sent struct {
	c       *Client
	req     *http.Request
	resp    *http.Response
	ex      *exchange
	url     *url.URL
	history []*Response
}

// spec is a request that can be sent again (for a redirect).
type spec struct {
	method  string
	url     *url.URL
	host    string // an explicit Host header; "" means the host of the URL
	header  http.Header
	body    []byte
	hasBody bool
	follow  bool
	cookies []pair
	ctx     context.Context
}

// prepare turns the arguments of a request method into a spec; it fails the test
// when the request is invalid.
func (c *Client) prepare(method, path string, opts []RequestOption) *spec {
	c.t.Helper()
	rc := &requestConfig{}
	for _, o := range opts {
		if o != nil {
			o.applyRequest(rc)
		}
	}
	u, err := mergeURL(c.base, path, rc.query)
	if err != nil {
		c.t.Fatalf("fastapitest: %v", err)
	}
	b, err := rc.encode()
	if err != nil {
		c.t.Fatalf("fastapitest: %s %s: %v", method, path, err)
	}

	h := http.Header{}
	h.Set("Accept", "*/*")
	h.Set("Accept-Encoding", "gzip, deflate")
	h.Set("Connection", "keep-alive")
	h.Set("User-Agent", "testclient")
	// Client defaults, then the request's: a request header replaces the
	// defaults of the same name, and repeated headers of one request add up.
	apply := func(ps []pair, replace bool) {
		if replace {
			seen := map[string]bool{}
			for _, p := range ps {
				k := http.CanonicalHeaderKey(p.k)
				if !seen[k] {
					seen[k] = true
					h.Del(k)
				}
			}
		}
		for _, p := range ps {
			h.Add(p.k, p.v)
		}
	}
	apply(c.cfg.req.headers, true)
	apply(rc.headers, true)
	// Credentials of an auth option replace an Authorization header, as httpx's auth
	// flow does; the request's own win over the client's.
	switch {
	case rc.auth != "":
		h.Set("Authorization", rc.auth)
	case c.cfg.req.auth != "":
		h.Set("Authorization", c.cfg.req.auth)
	}
	// An explicit Host header is the Host the handler sees (httpx sends it as is;
	// Starlette's TestClient uses it instead of the one of the URL). In net/http it
	// is http.Request.Host, not a header.
	host := h.Get("Host")
	h.Del("Host")
	if b.present && b.contentType != "" && h.Get("Content-Type") == "" {
		h.Set("Content-Type", b.contentType)
	}
	switch {
	case b.present:
		h.Set("Content-Length", strconv.Itoa(len(b.data)))
	case method == http.MethodPost || method == http.MethodPut || method == http.MethodPatch:
		h.Set("Content-Length", "0")
	}

	follow := c.cfg.followRedirects
	if rc.follow != nil {
		follow = *rc.follow
	}
	ctx := rc.ctx
	if ctx == nil {
		ctx = c.t.Context()
	}
	return &spec{method: method, url: u, host: host, header: h, body: b.data, hasBody: b.present, follow: follow, cookies: rc.cookies, ctx: ctx}
}

// build makes the client request of one hop.
func (c *Client) build(s *spec) *http.Request {
	c.t.Helper()
	var rdr io.Reader
	if s.hasBody {
		rdr = strings.NewReader(string(s.body))
	}
	req, err := http.NewRequestWithContext(s.ctx, s.method, s.url.String(), rdr)
	if err != nil {
		c.t.Fatalf("fastapitest: invalid request %s %s: %v", s.method, s.url, err)
	}
	req.Header = s.header.Clone()
	if s.host != "" {
		req.Host = s.host
	}
	if ck := c.cookieHeader(s.url, s.cookies, req.Header.Get("Cookie")); ck != "" {
		req.Header.Set("Cookie", ck)
	}
	if s.hasBody {
		req.ContentLength = int64(len(s.body))
	}
	return req
}

// cookieHeader merges the cookies of the jar for u with the cookies of the
// request (which replace a cookie of the same name).
func (c *Client) cookieHeader(u *url.URL, extra []pair, existing string) string {
	override := map[string]bool{}
	for _, p := range extra {
		override[p.k] = true
	}
	var parts []string
	if existing != "" {
		parts = append(parts, existing)
	}
	for _, ck := range c.jar.matching(u) {
		if !override[ck.name] {
			parts = append(parts, ck.name+"="+ck.value)
		}
	}
	for _, p := range extra {
		parts = append(parts, p.k+"="+p.v)
	}
	return strings.Join(parts, "; ")
}

// send sends the request and follows redirects. Every response but the last is
// read to the end and kept in the history.
func (c *Client) send(method, path string, opts []RequestOption) *sent {
	c.t.Helper()
	c.mu.Lock()
	closed := c.closed
	c.mu.Unlock()
	if closed {
		c.t.Fatalf("fastapitest: %s %s: the client is closed", method, path)
	}
	sp := c.prepare(method, path, opts)
	var history []*Response
	for hops := 0; ; hops++ {
		req := c.build(sp)
		resp, err := c.rt.RoundTrip(req)
		if err != nil {
			c.t.Fatalf("fastapitest: %s %s: %v", sp.method, sp.url, err)
		}
		if sc := resp.Header.Values("Set-Cookie"); len(sc) > 0 {
			c.jar.extract(sp.url, sc)
		}
		s := &sent{c: c, req: req, resp: resp, ex: resp.Body.(*pipeBody).ex, url: sp.url, history: history}
		loc := resp.Header.Get("Location")
		if !sp.follow || !isRedirect(resp.StatusCode) || loc == "" {
			return s
		}
		history = append(history, s.buffer())
		if hops >= maxRedirects {
			c.t.Fatalf("fastapitest: %s %s: too many redirects (more than %d)", method, path, maxRedirects)
		}
		next, err := sp.url.Parse(loc)
		if err != nil {
			c.t.Fatalf("fastapitest: %s %s: invalid redirect location %q: %v", sp.method, sp.url, loc, err)
		}
		sp = redirect(sp, resp.StatusCode, next)
	}
}

func isRedirect(code int) bool {
	switch code {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return true
	}
	return false
}

// redirect is the request that follows a redirect response, with httpx's rules
// (Client._redirect_method, _redirect_headers, _redirect_stream).
func redirect(prev *spec, code int, next *url.URL) *spec {
	s := *prev
	next = normalized(next)
	method := s.method
	switch {
	case code == http.StatusSeeOther && method != http.MethodHead,
		code == http.StatusFound && method != http.MethodHead,
		code == http.StatusMovedPermanently && method == http.MethodPost:
		method = http.MethodGet
	}
	s.header = prev.header.Clone()
	if method != prev.method {
		// The body goes with the method change, and so do the headers that describe
		// it; httpx keeps Content-Type.
		s.method, s.body, s.hasBody = method, nil, false
		s.header.Del("Content-Length")
		s.header.Del("Transfer-Encoding")
	}
	if !sameOrigin(prev.url, next) {
		// Authorization does not follow a redirect to another origin, except the
		// upgrade of the same host from http to https; the Host header is the
		// one of the new URL.
		if !isHTTPSUpgrade(prev.url, next) {
			s.header.Del("Authorization")
		}
		s.host = ""
	}
	s.url = next
	s.header.Del("Cookie")
	s.cookies = nil
	return &s
}

// isHTTPSUpgrade reports whether next is prev with the scheme changed from http
// to https (default ports): httpx's _is_https_redirect.
func isHTTPSUpgrade(prev, next *url.URL) bool {
	port := func(u *url.URL) string {
		if p := u.Port(); p != "" {
			return p
		}
		return defaultPort(u.Scheme)
	}
	return prev.Hostname() == next.Hostname() && prev.Scheme == "http" && port(prev) == "80" &&
		next.Scheme == "https" && port(next) == "443"
}

func normalized(u *url.URL) *url.URL {
	c := *u
	c.Fragment, c.RawFragment = "", ""
	normalizeHost(&c)
	return &c
}

func sameOrigin(a, b *url.URL) bool {
	port := func(u *url.URL) string {
		if p := u.Port(); p != "" {
			return p
		}
		return defaultPort(u.Scheme)
	}
	return a.Scheme == b.Scheme && a.Hostname() == b.Hostname() && port(a) == port(b)
}

// buffer reads the body to the end, waits for the handler and the background
// tasks and returns the Response.
func (s *sent) buffer() *Response {
	c := s.c
	c.t.Helper()
	data, rerr := io.ReadAll(newDecoder(s.resp.Header, s.resp.Body))
	_ = s.resp.Body.Close()
	errs := s.ex.finish()
	truncated := s.ex.wasTruncated()
	r := s.response(errs, truncated)
	r.Body = data
	c.raise(s.req, errs)
	if rerr != nil && (!truncated || !errors.Is(rerr, io.ErrUnexpectedEOF)) {
		c.t.Fatalf("fastapitest: reading the response of %s %s: %v", s.req.Method, s.url, rerr)
	}
	return r
}

func (s *sent) response(errs []error, truncated bool) *Response {
	ex := s.ex
	ex.mu.Lock()
	name, tmpl, tctx := ex.tmplName, ex.tmpl, ex.tmplCtx
	ex.mu.Unlock()
	return &Response{
		StatusCode:   s.resp.StatusCode,
		Header:       s.resp.Header,
		Trailer:      s.resp.Trailer,
		URL:          s.url,
		Request:      s.req,
		History:      s.history,
		ServerErrors: errs,
		Truncated:    truncated,
		TemplateName: name,
		Template:     tmpl,
		Context:      tctx,
		t:            s.c.t,
	}
}

// raise fails the test for the server errors of a request, unless the client was
// configured with RaiseServerExceptions(false).
func (c *Client) raise(req *http.Request, errs []error) {
	if !c.cfg.raise || len(errs) == 0 {
		return
	}
	c.t.Helper()
	var sb strings.Builder
	for _, err := range errs {
		sb.WriteString(describe(err))
		sb.WriteByte('\n')
	}
	c.t.Fatalf("fastapitest: unhandled server error while serving %s %s (RaiseServerExceptions(false) returns the 500 response instead):\n%s",
		req.Method, req.URL, sb.String())
}

// wasTruncated reports whether the handler aborted the response with
// http.ErrAbortHandler.
func (ex *exchange) wasTruncated() bool {
	ex.mu.Lock()
	defer ex.mu.Unlock()
	return ex.truncated
}

// describe formats a server error with its stack when it has one.
func describe(err error) string {
	var pe *srverr.PanicError
	if errors.As(err, &pe) {
		return fmt.Sprintf("%v\n%s", err, pe.Stack)
	}
	return err.Error()
}
