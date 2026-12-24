package fastapitest

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
	"github.com/shibuiwilliam/fastapi-go/internal/urlx"
)

// errAborted is what a handler's Write returns after the client closed the
// response before the end.
var errAborted = errors.New("fastapitest: the client closed the response")

// errClientClosed is returned by RoundTrip after Client.Close.
var errClientClosed = errors.New("fastapitest: the client is closed")

// transport is the in-process http.RoundTripper of a Client. It serves a request
// by calling the handler on its own goroutine and returns as soon as the response
// is committed (the header is written and flushed, or the handler returned), with
// a Body that reads the rest through a pipe.
type transport struct{ c *shared }

// RoundTrip implements http.RoundTripper.
func (tr *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	c := tr.c
	if req.URL == nil || (req.URL.Scheme != "http" && req.URL.Scheme != "https") {
		closeBody(req)
		return nil, fmt.Errorf("fastapitest: unsupported protocol scheme %q (only http and https)", schemeOf(req))
	}
	ctx, cancel := context.WithCancel(req.Context())
	ex := &exchange{
		c:      c,
		req:    req,
		cancel: cancel,
		done:   make(chan struct{}),
		ready:  make(chan *http.Response, 1),
	}
	ctx = srverr.WithReporter(ctx, ex.report)
	sreq, err := c.serverRequest(ctx, req)
	if err != nil {
		cancel()
		closeBody(req)
		return nil, err
	}
	ex.pr, ex.pw = io.Pipe()
	ex.rw = &responseWriter{ex: ex, header: http.Header{}, head: req.Method == http.MethodHead}
	if !c.register(ex) {
		cancel()
		closeBody(req)
		return nil, errClientClosed
	}
	go ex.serve(sreq)

	select {
	case resp := <-ex.ready:
		if err := req.Context().Err(); err != nil {
			// Cancelled while the response was being committed: as net/http's
			// client does, the cancellation wins.
			ex.abort()
			return nil, err
		}
		return resp, nil
	case <-req.Context().Done():
		ex.abort()
		return nil, req.Context().Err()
	}
}

func schemeOf(req *http.Request) string {
	if req.URL == nil {
		return ""
	}
	return req.URL.Scheme
}

func closeBody(req *http.Request) {
	if req.Body != nil {
		_ = req.Body.Close()
	}
}

// serverRequest converts a client request into the request a net/http server
// would hand to the handler.
func (c *shared) serverRequest(ctx context.Context, req *http.Request) (*http.Request, error) {
	u := req.URL
	uri := u.RequestURI()
	su, err := url.ParseRequestURI(uri)
	if err != nil {
		return nil, fmt.Errorf("fastapitest: invalid request URI %q: %w", uri, err)
	}
	b := req.Body
	if b == nil {
		b = http.NoBody
	}
	host := req.Host
	if host == "" {
		host = u.Host
	}
	hdr := req.Header.Clone()
	if hdr == nil {
		hdr = http.Header{}
	}
	sreq := &http.Request{
		Method:           req.Method,
		URL:              su,
		Proto:            "HTTP/1.1",
		ProtoMajor:       1,
		ProtoMinor:       1,
		Header:           hdr,
		Body:             b,
		ContentLength:    req.ContentLength,
		TransferEncoding: req.TransferEncoding,
		Host:             host,
		RemoteAddr:       net.JoinHostPort(c.cfg.clientHost, strconv.Itoa(c.cfg.clientPort)),
		RequestURI:       uri,
	}
	if u.Scheme == "https" {
		sreq.TLS = &tls.ConnectionState{Version: tls.VersionTLS13, HandshakeComplete: true, ServerName: u.Hostname()}
	}
	port := defaultPortNumber(u.Scheme)
	if p := u.Port(); p != "" {
		port, _ = strconv.Atoi(p)
	}
	info := &conninfo.Info{
		RootPath: c.cfg.rootPath,
		Server:   &urlx.Server{Host: u.Hostname(), Port: port, Has: true},
	}
	return conninfo.With(sreq.WithContext(ctx), info), nil
}

func defaultPortNumber(scheme string) int {
	if scheme == "https" {
		return 443
	}
	return 80
}

// exchange is one request being served by the handler.
type exchange struct {
	c      *shared
	req    *http.Request // the client request
	cancel context.CancelFunc
	done   chan struct{} // closed when the handler goroutine has returned
	ready  chan *http.Response
	pr     *io.PipeReader
	pw     *io.PipeWriter
	rw     *responseWriter
	resp   *http.Response // set when the response is committed (handler goroutine only)

	mu        sync.Mutex
	errs      []error
	tmplName  string
	tmpl      *template.Template
	tmplCtx   map[string]any
	truncated bool

	// onAbort, when set, is called by abort (a WebSocket session drops its
	// connection there).
	onAbort func()

	finishOnce sync.Once
}

// report records a server error (the srverr.Reporter of the request context).
func (ex *exchange) report(err error) {
	ex.mu.Lock()
	ex.errs = append(ex.errs, err)
	ex.mu.Unlock()
}

func (ex *exchange) errors() []error {
	ex.mu.Lock()
	defer ex.mu.Unlock()
	return append([]error(nil), ex.errs...)
}

// abort tells the handler that the client is gone: its context is cancelled and
// its writes fail.
func (ex *exchange) abort() {
	ex.cancel()
	_ = ex.pr.CloseWithError(errAborted)
	if ex.onAbort != nil {
		ex.onAbort()
	}
}

// serve runs the handler.
func (ex *exchange) serve(sreq *http.Request) { ex.serveWith(ex.rw, sreq) }

// serveWith runs the handler with w, which is ex.rw or a writer that wraps it.
func (ex *exchange) serveWith(w http.ResponseWriter, sreq *http.Request) {
	defer close(ex.done)
	aborted := false
	defer func() {
		v := recover()
		if v != nil {
			if v == http.ErrAbortHandler {
				aborted = true
			} else {
				ex.report(srverr.NewPanicError(v))
			}
		}
		_ = sreq.Body.Close()
		ex.rw.finish(v != nil, aborted)
	}()
	ex.c.h.ServeHTTP(w, sreq)
}

// finish waits until the exchange is over: the handler has returned and the
// background tasks of the app have run. It returns the server errors, those of
// background tasks included. The caller must have read the body to the end or
// called abort.
func (ex *exchange) finish() []error {
	ex.finishOnce.Do(func() {
		<-ex.done
		if w := ex.c.waiter; w != nil {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ex.req.Context()), backgroundTimeout)
			err := w.WaitBackground(ctx)
			cancel()
			if err != nil {
				ex.report(fmt.Errorf("fastapitest: background tasks did not finish: %w", err))
			}
		}
		ex.c.unregister(ex)
		ex.cancel()
	})
	return ex.errors()
}

// responseWriter is the http.ResponseWriter the handler writes to. Like net/http's
// it sends the header with the first Write or Flush (or when the handler returns),
// and it discards the body of HEAD requests and of 1xx, 204 and 304 responses.
type responseWriter struct {
	ex     *exchange
	header http.Header
	head   bool

	wrote     bool
	status    int
	snapshot  http.Header
	committed bool
	// hijacked is set when the handler took over the connection (a WebSocket
	// upgrade): there is no response to commit.
	hijacked bool
}

var (
	_ http.ResponseWriter = (*responseWriter)(nil)
	_ http.Flusher        = (*responseWriter)(nil)
)

// Header implements http.ResponseWriter.
func (rw *responseWriter) Header() http.Header { return rw.header }

// WriteHeader implements http.ResponseWriter.
func (rw *responseWriter) WriteHeader(code int) {
	if code < 100 || code > 999 {
		panic(fmt.Sprintf("invalid WriteHeader code %v", code))
	}
	if rw.wrote {
		return
	}
	if code >= 100 && code <= 199 && code != http.StatusSwitchingProtocols {
		// An interim response; the final one follows.
		return
	}
	rw.wrote, rw.status = true, code
	rw.snapshot = rw.header.Clone()
}

func bodyAllowed(code int) bool {
	return (code < 100 || code > 199) && code != http.StatusNoContent && code != http.StatusNotModified
}

// Write implements http.ResponseWriter.
func (rw *responseWriter) Write(p []byte) (int, error) {
	if !rw.wrote {
		rw.WriteHeader(http.StatusOK)
	}
	if !rw.committed {
		rw.commit(p)
	}
	if !bodyAllowed(rw.status) {
		return 0, http.ErrBodyNotAllowed
	}
	if rw.head {
		return len(p), nil
	}
	if len(p) == 0 {
		return 0, nil
	}
	return rw.ex.pw.Write(p)
}

// Flush implements http.Flusher: the response is sent to the client.
func (rw *responseWriter) Flush() { _ = rw.FlushError() }

// FlushError makes http.ResponseController.Flush work.
func (rw *responseWriter) FlushError() error {
	if !rw.wrote {
		rw.WriteHeader(http.StatusOK)
	}
	if !rw.committed {
		rw.commit(nil)
	}
	return nil
}

// TemplateRendered implements templating.DebugReceiver: the client records the
// template and the context a response was rendered with (Starlette:
// response.template and response.context).
func (rw *responseWriter) TemplateRendered(name string, tmpl *template.Template, tctx map[string]any) {
	ex := rw.ex
	ex.mu.Lock()
	ex.tmplName, ex.tmpl, ex.tmplCtx = name, tmpl, tctx
	ex.mu.Unlock()
}

// commit hands the response to RoundTrip. first is the first chunk of the body,
// used to sniff the Content-Type as net/http does.
func (rw *responseWriter) commit(first []byte) {
	rw.committed = true
	h := rw.snapshot
	if h == nil {
		h = http.Header{}
	}
	if _, has := h["Content-Type"]; !has && h.Get("Content-Encoding") == "" && len(first) > 0 && bodyAllowed(rw.status) {
		h.Set("Content-Type", http.DetectContentType(first))
	}
	resp := &http.Response{
		Status:        fmt.Sprintf("%d %s", rw.status, http.StatusText(rw.status)),
		StatusCode:    rw.status,
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        h,
		Body:          &pipeBody{ex: rw.ex},
		ContentLength: -1,
		Request:       rw.ex.req,
	}
	if cl := h.Get("Content-Length"); cl != "" {
		if n, err := strconv.ParseInt(cl, 10, 64); err == nil && n >= 0 {
			resp.ContentLength = n
		}
	}
	// The map is filled in when the handler returns, before the body ends, so a
	// reader that holds it (Stream) sees the trailers after the last byte.
	resp.Trailer = http.Header{}
	if declared := h.Values("Trailer"); len(declared) > 0 {
		for _, d := range declared {
			for _, k := range strings.Split(d, ",") {
				if k = strings.TrimSpace(k); k != "" {
					resp.Trailer[http.CanonicalHeaderKey(k)] = nil
				}
			}
		}
	}
	rw.ex.resp = resp
	rw.ex.ready <- resp
}

// finish is called when the handler has returned. failed is set after a panic,
// aborted when the panic was http.ErrAbortHandler.
func (rw *responseWriter) finish(failed, aborted bool) {
	ex := rw.ex
	if rw.hijacked {
		_ = ex.pw.Close()
		return
	}
	if !rw.committed {
		if failed && !rw.wrote {
			// The server-error layer of an App answers 500 itself; a plain
			// handler that panics before writing gets the same answer here.
			rw.header = http.Header{}
			rw.header.Set("Content-Type", "text/plain; charset=utf-8")
			rw.WriteHeader(http.StatusInternalServerError)
			if !aborted {
				_, _ = rw.Write([]byte("Internal Server Error"))
			}
		}
		if !rw.wrote {
			rw.WriteHeader(http.StatusOK)
		}
		if !rw.committed {
			rw.commit(nil)
		}
	}
	// Trailers: the declared ones and those set with http.TrailerPrefix.
	if ex.resp != nil {
		for k, vs := range rw.header {
			if name, ok := strings.CutPrefix(k, http.TrailerPrefix); ok {
				ex.resp.Trailer[http.CanonicalHeaderKey(name)] = vs
			}
		}
		for k := range ex.resp.Trailer {
			if vs, ok := rw.header[k]; ok {
				ex.resp.Trailer[k] = vs
			}
		}
	}
	if aborted {
		ex.mu.Lock()
		ex.truncated = true
		ex.mu.Unlock()
		_ = ex.pw.CloseWithError(io.ErrUnexpectedEOF)
		return
	}
	_ = ex.pw.Close()
}

// pipeBody is the Body of the http.Response: it reads what the handler writes.
type pipeBody struct {
	ex  *exchange
	mu  sync.Mutex
	eof bool
}

// Read implements io.Reader.
func (b *pipeBody) Read(p []byte) (int, error) {
	n, err := b.ex.pr.Read(p)
	if err == io.EOF {
		b.mu.Lock()
		b.eof = true
		b.mu.Unlock()
	}
	return n, err
}

// Close implements io.Closer. Closing a body that was not read to the end tells
// the handler that the client is gone (its context is cancelled, as when a
// connection drops); after the end it does nothing, so that the handler is left
// to finish.
func (b *pipeBody) Close() error {
	b.mu.Lock()
	eof := b.eof
	b.mu.Unlock()
	if !eof {
		b.ex.abort()
	}
	return nil
}
