package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/dispatch"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
)

// Middleware is a standard net/http middleware. Any func(http.Handler)
// http.Handler, including those of package middleware and third-party
// libraries, can be passed to App.AddMiddleware.
//
// It corresponds to a Starlette middleware class (a pure ASGI middleware): it sees
// the request before the app and the response as the app writes it. The panics of
// the code below it pass through it, and the server-error layer outside of it answers
// them with a 500; the exceptions the app handles are already responses when they reach
// it (see App.AddMiddleware).
type Middleware = func(http.Handler) http.Handler

// CallNext calls the rest of the stack from an HTTPMiddleware (Starlette:
// call_next). The returned response streams the downstream body; its status and
// headers can be changed before it is returned.
//
// The request given to CallNext is the one the rest of the stack receives, with ctx
// as its context if that is not the request's own. It may be called once; a second call
// returns an error. The error of CallNext is what the code below raised and nothing
// handled (Starlette: the exception that call_next raises): an error value that was
// returned or panicked, or a *srverr.PanicError-like error for another panic value. A
// function that returns it unchanged passes the original panic value on to the
// server-error layer; a function that returns a response instead of it answers the
// request itself.
type CallNext func(ctx context.Context, r *Request) (*responses.StreamingResponse, error)

// HTTPMiddleware adapts a function middleware (FastAPI: @app.middleware("http"),
// Starlette: BaseHTTPMiddleware).
//
//	app.AddMiddleware(fastapi.HTTPMiddleware(func(ctx context.Context, r *fastapi.Request, next fastapi.CallNext) (fastapi.Responder, error) {
//		start := time.Now()
//		res, err := next(ctx, r)
//		if err != nil {
//			return nil, err
//		}
//		res.Headers.Set("X-Process-Time", time.Since(start).String())
//		return res, nil
//	}))
//
// The behaviour of BaseHTTPMiddleware that matters:
//
//   - The function sees the response as the rest of the stack (the exception handlers
//     included) wrote it, without waiting for the body: the response of next streams, and
//     the body is produced as it is written to the client. The status, headers (Headers
//     keeps repeated values, such as Set-Cookie) and Content can be changed. Returning
//     another response instead answers the request with it; whatever the rest of the
//     stack still writes is dropped, but it runs to its end; if it has not ended by then
//     its context is cancelled, so a handler that streams without end stops (Starlette:
//     it gets http.disconnect).
//   - The body is cached when the function reads it (Request.BodyBytes, Request.JSON,
//     Request.FormData): the rest of the stack reads the same bytes. After
//     Request.Stream has delivered the body, the rest of the stack sees an empty one.
//   - The function is inside the server-error layer and outside the exception layer.
//     An error that it returns, or an error of the rest of the stack that it returns
//     unchanged, is not handled by the exception handlers of the app: it is raised to the
//     server-error layer, which answers 500 (also for an *HTTPException, as in
//     Starlette). Return a response (a JSONResponse with the status) to answer an
//     error from a middleware.
//   - A handler that returns without writing anything is a 200 with no body, as in
//     net/http; Starlette's "RuntimeError: No response returned" is an ASGI-only
//     failure. The rest of the stack is a net/http handler, so it can also stream, flush
//     and write informational (1xx) responses, which are sent as they come.
//   - The Background tasks of the response run after the whole stack, so after the
//     function has returned.
//   - WebSocket handshakes do not go through the function (Starlette: scope["type"] !=
//     "http").
//
// The rest of the stack runs on the same goroutine of the request except for the
// production of the body, which follows the rules of StreamingResponse. The function
// must not call next from another goroutine.
func HTTPMiddleware(fn func(ctx context.Context, r *Request, next CallNext) (responses.Responder, error)) Middleware {
	if fn == nil {
		panic("fastapi: HTTPMiddleware: nil function")
	}
	return func(next http.Handler) http.Handler { return &httpMiddleware{fn: fn, next: next} }
}

type httpMiddleware struct {
	fn   func(ctx context.Context, r *Request, next CallNext) (responses.Responder, error)
	next http.Handler
}

func (m *httpMiddleware) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if dispatch.IsWebSocketUpgrade(r) {
		m.next.ServeHTTP(w, r)
		return
	}
	d := &downstream{next: m.next, w: w}
	// failed: this middleware is unwinding because of an error of its own, so a late
	// panic of the rest of the stack is not raised over it.
	failed := true
	defer func() {
		late := d.finish()
		if late != nil && !failed {
			// The rest of the stack failed after the response was complete (Starlette:
			// raise app_exc once the response was sent).
			panic(late.pe.Value)
		}
	}()
	resp, err := m.fn(r.Context(), NewRequest(r), d.call)
	if err != nil {
		panic(raised(err))
	}
	if resp == nil || isNilPointer(resp) {
		panic(errors.New("fastapi: the function of HTTPMiddleware returned no response"))
	}
	var err2 error
	if sr, ok := d.direct(resp); ok {
		err2 = d.writeDirect(w, r, sr)
	} else {
		err2 = resp.WriteResponse(w, r)
	}
	if err := err2; err != nil {
		var be *responses.BackgroundError
		switch {
		case errors.As(err, &be):
			reportBackground(r, err)
		case isTransportError(err), r.Context().Err() != nil:
			// The client is gone: nothing to answer.
		default:
			panic(raised(err))
		}
	}
	failed = false
}

// raised turns the error that came out of the function back into what the server-error
// layer should see: the panic value of the rest of the stack if the error is that
// panic, else the error.
func raised(err error) any {
	if dp, ok := err.(*downstreamPanic); ok {
		return dp.pe.Value
	}
	return err
}

// reportBackground reports the failure of a background task of a response that a
// middleware wrote, to the app that serves the request.
func reportBackground(r *http.Request, err error) {
	if ci := conninfo.Of(r); ci != nil {
		if a, ok := ci.App.(*App); ok && a != nil {
			a.reportBackground(r, err)
			return
		}
	}
	if srverr.Report(r.Context(), err) {
		return
	}
	slog.ErrorContext(r.Context(), "fastapi: a background task failed", "error", err)
}

// downstreamPanic is the error that CallNext returns for a panic of the rest of the stack.
type downstreamPanic struct{ pe *srverr.PanicError }

func (e *downstreamPanic) Error() string { return e.pe.Error() }
func (e *downstreamPanic) Unwrap() error { return e.pe }

// event is what the rest of the stack hands to the middleware: the start of the response
// or a piece of its body.
type event struct {
	head   bool
	status int
	hdr    http.Header
	chunk  []byte
}

// downstream runs the rest of the stack for one HTTPMiddleware call as a coroutine
// (iter.Pull): it runs until it writes something, and then waits until the middleware
// takes it. There is no goroutine to leak: finish resumes it until it ends.
type downstream struct {
	next http.Handler
	w    http.ResponseWriter

	called bool
	pull   func() (event, bool)
	stop   func()
	cw     captureWriter
	// panicked is the panic of the rest of the stack, recovered in the coroutine;
	// reported says that CallNext or the body already returned it.
	panicked *downstreamPanic
	reported bool
	// resp is the response that CallNext returned.
	resp responses.StreamingResponse
	// hasResp is set when resp is the response that CallNext returned.
	hasResp bool
	// cancel ends the context of the rest of the stack; ended is set when it returned.
	cancel context.CancelFunc
	ended  bool
}

// call is the CallNext of the function.
func (d *downstream) call(ctx context.Context, req *Request) (*responses.StreamingResponse, error) {
	if d.called {
		return nil, errors.New("fastapi: CallNext was already called")
	}
	d.called = true
	r := req.Request
	if ctx == nil {
		ctx = r.Context()
	}
	// The rest of the stack runs under a context of its own, which finish cancels when the
	// rest of the stack has not ended: a response that the middleware does not take to the
	// end (it answered with another one, or stopped reading) is then a client that left, for
	// a handler that streams without end (Starlette: the response is done, so receive
	// returns http.disconnect and the streaming response stops).
	ctx, d.cancel = context.WithCancel(ctx)
	r = r.WithContext(ctx)
	d.cw = captureWriter{real: d.w, hdr: http.Header{}, method: r.Method}
	d.pull, d.stop = iter.Pull(func(yield func(event) bool) {
		d.cw.yield = yield
		defer func() {
			d.ended = true
			if v := recover(); v != nil {
				// Recovered here, where the stack of the panic is still available.
				d.panicked = &downstreamPanic{pe: capturePanicError(v)}
			}
		}()
		d.next.ServeHTTP(&d.cw, r)
	})
	ev, ok := d.pull()
	if !ok {
		if d.panicked != nil {
			d.reported = true
			return nil, d.panicked
		}
		// The rest of the stack returned without writing: a 200 with no body, as
		// net/http answers it.
		return &responses.StreamingResponse{StatusCode: http.StatusOK, Headers: d.cw.hdr, Content: func(func([]byte, error) bool) {}}, nil
	}
	d.resp = responses.StreamingResponse{StatusCode: ev.status, Headers: ev.hdr, Content: d.content}
	d.hasResp = true
	return &d.resp, nil
}

// direct reports whether resp is the response that CallNext returned (its status, headers
// and body may have been changed by the function). Such a response is written by
// writeDirect, in the goroutine of the request, instead of by
// StreamingResponse.WriteResponse, which runs the body in a goroutine of its own and hands
// it chunk by chunk over a channel: the rest of the stack already runs as a coroutine
// here, and the hand-over between goroutines costs more than the whole request of a small
// response. A response that the function made itself, or one that has Background tasks,
// is the business of its own WriteResponse.
func (d *downstream) direct(resp responses.Responder) (*responses.StreamingResponse, bool) {
	sr, ok := resp.(*responses.StreamingResponse)
	if !ok || !d.hasResp || sr != &d.resp || sr.Background != nil || sr.MediaType != "" || sr.Content == nil {
		return nil, false
	}
	return sr, true
}

// writeDirect is StreamingResponse.WriteResponse for the response of CallNext, with the
// body iterated in the goroutine of the request (see direct). The rules are the same: the
// status line and the headers are sent and flushed before the first chunk, every non-empty
// chunk is written and flushed, a HEAD request and the statuses without a body get no
// body, a Content-Length in the headers is enforced, a panic of Content is an error, and a
// client that is gone ends the response with an error that wraps responses.ErrClientDisconnect.
// Unlike the generic one it cannot stop a Content that blocks without reading from the rest
// of the stack; the rest of the stack sees the context of the request.
func (d *downstream) writeDirect(w http.ResponseWriter, r *http.Request, sr *responses.StreamingResponse) error {
	status := sr.StatusCode
	if status == 0 {
		status = http.StatusOK
	}
	if status < 100 || status > 999 || (status < 200 && status != http.StatusSwitchingProtocols) {
		return fmt.Errorf("fastapi: invalid final response status %d", status)
	}
	h := w.Header()
	hasType := false
	for k, vs := range sr.Headers {
		ck := http.CanonicalHeaderKey(k)
		if ck == "Content-Type" {
			hasType = true
		}
		h[ck] = append(h[ck], vs...)
	}
	if _, ok := h["Content-Type"]; !hasType && !ok {
		// No Content-Type is sent, and net/http must not sniff one.
		h["Content-Type"] = nil
	}
	declared := int64(-1)
	if v := h.Get("Content-Length"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n >= 0 {
			declared = n
		}
	}
	w.WriteHeader(status)
	if status < 200 || status == http.StatusNoContent || status == http.StatusResetContent || status == http.StatusNotModified ||
		r.Method == http.MethodHead {
		return nil
	}
	rc := http.NewResponseController(w)
	if err := flushResponse(rc); err != nil {
		return err
	}
	written, werr := pump(w, r, rc, sr.Content)
	if werr != nil {
		return werr
	}
	if declared >= 0 && written != declared {
		return fmt.Errorf("fastapi: StreamingResponse ended after %d bytes but Content-Length is %d", written, declared)
	}
	return nil
}

// flushResponse flushes the response; a writer that cannot flush is not an error.
func flushResponse(rc *http.ResponseController) error {
	if err := rc.Flush(); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return fmt.Errorf("%w: %w", responses.ErrClientDisconnect, err)
	}
	return nil
}

// pump writes and flushes the chunks of content, and returns the number of bytes written
// and the error that ended the body (see writeDirect).
func pump(w http.ResponseWriter, r *http.Request, rc *http.ResponseController, content iter.Seq2[[]byte, error]) (written int64, werr error) {
	defer func() {
		if v := recover(); v != nil {
			werr = capturePanicError(v)
		}
	}()
	for chunk, err := range content {
		if err != nil {
			var dp *downstreamPanic
			var pe *srverr.PanicError
			if errors.As(err, &dp) || errors.As(err, &pe) {
				return written, err
			}
			return written, fmt.Errorf("fastapi: streaming response: %w", err)
		}
		if len(chunk) == 0 {
			continue
		}
		if cerr := r.Context().Err(); cerr != nil {
			if errors.Is(cerr, context.Canceled) {
				return written, fmt.Errorf("%w: %w", responses.ErrClientDisconnect, cerr)
			}
			return written, cerr
		}
		n, err := w.Write(chunk)
		written += int64(n)
		if err != nil {
			if errors.Is(err, http.ErrContentLength) {
				return written, fmt.Errorf("fastapi: streaming response: %w", err)
			}
			return written, fmt.Errorf("%w: %w", responses.ErrClientDisconnect, err)
		}
		if err := flushResponse(rc); err != nil {
			return written, err
		}
	}
	return written, nil
}

// content is the body of the response of CallNext.
func (d *downstream) content(yield func([]byte, error) bool) {
	for {
		ev, ok := d.pull()
		if !ok {
			if d.panicked != nil && !d.reported {
				d.reported = true
				yield(nil, d.panicked)
			}
			return
		}
		if ev.head || len(ev.chunk) == 0 {
			continue
		}
		if !yield(ev.chunk, nil) {
			return
		}
	}
}

// finish lets the rest of the stack end, discarding what it still writes, and returns
// its panic if nothing has returned it yet.
func (d *downstream) finish() *downstreamPanic {
	if d.stop == nil {
		return nil
	}
	if !d.ended {
		d.cancel()
	}
	d.stop()
	d.cancel()
	if d.panicked != nil && !d.reported {
		d.reported = true
		return d.panicked
	}
	return nil
}

// abandonedBudget is the number of bytes that the rest of the stack may still write after
// the middleware has stopped taking the response, before its writes fail.
const abandonedBudget = 1 << 20

// errAbandoned is what the rest of the stack gets from a write after the middleware has
// stopped taking the response: the client is gone, as far as it can tell.
var errAbandoned = fmt.Errorf("fastapi: the middleware stopped taking the response: %w: %w", context.Canceled, io.ErrClosedPipe)

// captureWriter is the ResponseWriter of the rest of the stack under HTTPMiddleware. It
// does not implement http.Hijacker, io.ReaderFrom or Unwrap: what the rest of the stack
// writes goes to the middleware, never to the connection.
type captureWriter struct {
	real   http.ResponseWriter
	hdr    http.Header
	method string
	yield  func(event) bool

	wrote     bool
	status    int
	abandoned bool
	discarded int
}

// Header implements http.ResponseWriter.
func (c *captureWriter) Header() http.Header { return c.hdr }

func (c *captureWriter) send(ev event) {
	if c.abandoned {
		return
	}
	if !c.yield(ev) {
		// The middleware does not take the rest of the response: it is written to
		// nowhere.
		c.abandoned = true
	}
}

// WriteHeader implements http.ResponseWriter.
func (c *captureWriter) WriteHeader(code int) {
	if c.wrote {
		return
	}
	if code >= 100 && code <= 199 && code != http.StatusSwitchingProtocols {
		c.informational(code)
		return
	}
	c.wrote, c.status = true, code
	c.send(event{head: true, status: code, hdr: c.hdr.Clone()})
}

// informational sends an interim response (Starlette: http.response.early_hint) straight
// to the client.
func (c *captureWriter) informational(code int) {
	if c.abandoned {
		return
	}
	h := c.real.Header()
	var added []string
	for k, vs := range c.hdr {
		if _, had := h[k]; !had {
			added = append(added, k)
		}
		h[k] = append(h[k], vs...)
	}
	c.real.WriteHeader(code)
	for _, k := range added {
		delete(h, k)
	}
}

// Write implements http.ResponseWriter. The first write sends the header with status
// 200, with a Content-Type sniffed from the data when there is none, like net/http.
func (c *captureWriter) Write(p []byte) (int, error) {
	if !c.wrote {
		if _, ok := c.hdr["Content-Type"]; !ok && c.hdr.Get("Content-Encoding") == "" && len(p) > 0 {
			c.hdr.Set("Content-Type", http.DetectContentType(p))
		}
		c.WriteHeader(http.StatusOK)
	}
	if c.status == http.StatusNoContent || c.status == http.StatusNotModified {
		return 0, http.ErrBodyNotAllowed
	}
	if c.abandoned {
		// Starlette's send is silent once the response is done, so a handler that ends
		// by itself (and its Background tasks) is not disturbed; one that streams without
		// end sees the context cancelled and, if it does not look at it, an error once
		// what it wrote since is more than a response of a normal size.
		c.discarded += len(p)
		if c.discarded > abandonedBudget {
			return 0, errAbandoned
		}
		return len(p), nil
	}
	if len(p) == 0 {
		return 0, nil
	}
	// The consumer takes the chunk after the writer went on, so it is copied.
	c.send(event{chunk: append([]byte(nil), p...)})
	return len(p), nil
}

// Flush implements http.Flusher. A flush sends the header, as in net/http; the body is
// flushed by whoever writes it to the client.
func (c *captureWriter) Flush() { _ = c.FlushError() }

// FlushError makes http.ResponseController.Flush work.
func (c *captureWriter) FlushError() error {
	if !c.wrote {
		c.WriteHeader(http.StatusOK)
	}
	return nil
}
