package core

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"

	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/dispatch"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
)

// The request stack (CLAUDE.md §4.3, FastAPI.build_middleware_stack), outermost
// first:
//
//	instrumentation   server span and metrics (Instrumentation.Wrap; only with Telemetry)
//	protocols         requests of the attached ExtProtocols (gRPC); only with one (ext_protocol.go)
//	server error      panic recovery, 500 handler, traceback page in debug mode
//	exception telemetry  reports the errors that no handler answered (only with Telemetry)
//	body limit        max_body_size of the app            (bodylimit.go)
//	user middleware   AddMiddleware; the last added is outermost
//	exception         exception handlers (exception_handlers.go; this file)
//	exit stack        UploadFile cleanup                  (placeholder, P2-08)
//	router            route matching and dispatch         (app_router.go, dispatch.go)
//
// A layer that is a placeholder is a method below that returns nil. The task that
// implements it replaces the method body.
//
// Errors cross the stack the way exceptions cross ASGI middleware: whoever fails
// (a route, the router for a 404, a provider) raises the error by panicking with
// it; standard middleware lets the panic through. The exception layer, the
// innermost, recovers it and answers with the handler of the error's type; when
// there is none, or the handler fails, it panics again and the server-error layer
// recovers that and answers 500. A panic is therefore the way to hand an error to
// the next layer outwards, and http.ErrAbortHandler is passed on to net/http
// untouched. User middleware is between the two layers, so it sees the response of
// a handled exception and the panic of an unhandled one.

// serverErrorHandler is the handler of the server-error layer.
type serverErrorHandler = func(ctx context.Context, r *Request, err error) (responses.Responder, error)

// assemble builds the stack around the router.
func (a *App) assemble(middlewares []Middleware) (http.Handler, error) {
	h, err := a.routerHandler()
	if err != nil {
		return nil, err
	}
	if d, ok := h.(*dispatch.Dispatcher); ok {
		d.SetFastErrors(a.fastErrors())
	}
	for _, layer := range []Middleware{a.exitStackLayer(), a.exceptionLayer(a.excSnapshot())} {
		if layer != nil {
			h = layer(h)
		}
	}
	for i, mw := range middlewares {
		h = mw(h)
		if h == nil {
			return nil, fmt.Errorf("fastapi: middleware #%d (in the order of AddMiddleware) returned a nil handler", i+1)
		}
	}
	if layer := a.bodyLimitLayer(); layer != nil {
		h = layer(h)
	}
	if layer := a.exceptionTelemetryLayer(); layer != nil {
		h = layer(h)
	}
	h = a.serverErrorLayer()(h)
	if layer := a.protocolLayer(); layer != nil {
		// The requests of an attached protocol (gRPC) are served here, before the
		// server-error layer and the middleware, and inside the telemetry wrapper.
		h = layer(h)
	}
	if a.cfg.instr != nil {
		// Outside everything (FastAPI: NativeTelemetry in FastAPI.__call__), so that the
		// span sees the status that the server-error layer wrote.
		if h = a.cfg.instr.Wrap(h); h == nil {
			return nil, errors.New("fastapi: Instrumentation.Wrap returned a nil handler")
		}
	}
	return h, nil
}

// exceptionLayer is Starlette's ExceptionMiddleware (see handleRaised).
func (a *App) exceptionLayer(t *excTable) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tw, out := wrapWriterNoSnap(w)
			defer func() {
				v := recover()
				defer tw.release()
				if v != nil {
					a.handleRaised(t, tw, r, v)
				}
			}()
			next.ServeHTTP(out, r)
		})
	}
}

// handleRaised answers the error that v is with its handler, or raises v again
// for the server-error layer: a value that is not an error, http.ErrAbortHandler,
// an error that has no handler, and any error of a WebSocket handshake (the
// WebSocket route closes the connection itself, see webSocketCloseFor). It is
// called from the deferred function that recovered v, so the stack of the panic
// stays available to the server-error layer.
//
// A handler is not called once the response has started (Starlette: "Caught handled
// exception, but response already started."), and a handler that fails raises its
// own error, which nothing handles again.
func (a *App) handleRaised(t *excTable, tw *trackedWriter, r *http.Request, v any) {
	// A panic that a goroutine of the request raised again (a parallel dependency)
	// carries its stack in a *srverr.PanicError; the handler is chosen by the value.
	val, _ := panicValue(v)
	err, ok := val.(error)
	if !ok || val == http.ErrAbortHandler || dispatch.IsWebSocketUpgrade(r) {
		panic(v)
	}
	call := t.lookup(err)
	if call == nil {
		panic(v)
	}
	if tw.started {
		panic(fmt.Errorf("fastapi: caught handled exception, but response already started: %w", err))
	}
	resp, herr := call(r.Context(), NewRequest(r))
	if herr != nil {
		panic(herr)
	}
	if resp == nil {
		panic(fmt.Errorf("fastapi: the exception handler for %T returned no response", err))
	}
	if werr := resp.WriteResponse(tw, r); werr != nil {
		var be *responses.BackgroundError
		switch {
		case errors.As(werr, &be):
			a.reportBackground(r, werr)
		case isTransportError(werr), r.Context().Err() != nil:
			// The client is gone: nothing to answer.
		default:
			panic(werr)
		}
	}
}

// exitStackLayer is FastAPI's AsyncExitStackMiddleware. Placeholder (P2-08).
func (a *App) exitStackLayer() Middleware { return nil }

// bodyLimitLayer is FastAPI's AppBodyLimitMiddleware (bodylimit.go): the limit of the
// app, MaxBodySize given to New. nil when the app has none.
func (a *App) bodyLimitLayer() Middleware {
	n := a.cfg.common.maxBodySize
	if n == nil {
		return nil
	}
	limit := *n
	return func(next http.Handler) http.Handler { return &limitHandler{next: next, n: limit, app: true} }
}

// withConn returns r with the conninfo.Info of this app installed (the part of the
// ASGI scope that net/http does not carry).
//
// Normally r has none, and a new one is created. If an outer layer installed one
// (a proxy-headers layer that rewrote scheme, client or server, or an enclosing
// App when this app is mounted), its overrides are kept and a copy is made for
// this app, like Starlette's Mount which passes the same scope to the
// sub-application with scope["app"] replaced.
func (a *App) withConn(r *http.Request, b *builtApp) *http.Request {
	ls := a.lifespan.state()
	outer := conninfo.Of(r)
	if outer == nil {
		ci := &conninfo.Info{App: a, RootApp: a, FormLimits: b.formLimits}
		ci.Lifespan = ls // copied by the first Request.State call
		return conninfo.With(r, ci)
	}
	if outer.State == nil && len(outer.Lifespan) > 0 {
		// An enclosing App has a lifespan state that it has not copied yet. The
		// sub-application shares the copy with it (Starlette: one scope["state"]),
		// so it is made now.
		outer.RequestState()
	}
	ci := *outer
	ci.App = a
	if ci.RootApp == nil {
		ci.RootApp = a
	}
	if ci.State == nil && len(ci.Lifespan) == 0 {
		// Nobody above has a state: the state of this app's own lifespan is used.
		ci.Lifespan = ls
	}
	if !ci.HasAppRoot() {
		ci.AppRootPath, ci.AppRootSet = ci.RootPath, true
	}
	ci.FormLimits = ci.FormLimits.Override(b.formLimits)
	return conninfo.With(r, &ci)
}

// ---------------------------------------------------------------------------
// Server-error layer (Starlette: ServerErrorMiddleware).

// trackedWriter records whether the response has started, so that the
// server-error layer does not write a 500 over a response that is already on the
// wire, and remembers the headers that were present before the inner layers
// touched them, so that a 500 does not carry headers (Set-Cookie, ETag,
// Content-Encoding, Content-Length ...) that belong to the response that failed.
// It forwards Flush (with FlushError), Hijack and, when the wrapped writer has
// them, ReadFrom (so sendfile is kept) and Push, and exposes the wrapped writer
// through Unwrap for http.ResponseController.
//
// One of four types is used, depending on which of io.ReaderFrom and
// http.Pusher the wrapped writer implements, so that the wrapper never claims
// an interface it cannot honour.
type trackedWriter struct {
	http.ResponseWriter
	started  bool
	hijacked bool
	snapped  bool
	// snap is a copy of the headers when the first inner layer asked for them;
	// nil when there were none.
	snap http.Header
	// closers are the requests whose uploaded files are closed when the layer is
	// released, after it answered (see deferClose).
	closers []*Request
	// lim is the body limiter of the request when this is the layer that made it,
	// until the response has started (see bodylimit.go).
	lim *bodyLimiter
	// replaced: the body limit answered with its own response; the writes of the handler
	// fail from then on (see guardStart).
	replaced bool

	pool *sync.Pool
	self any
}

type (
	trackedWriterRF struct{ trackedWriter }
	trackedWriterPS struct{ trackedWriter }
	trackedWriterBO struct{ trackedWriter }
)

var (
	poolPlain = sync.Pool{New: func() any { x := new(trackedWriter); x.self = x; return x }}
	poolRF    = sync.Pool{New: func() any { x := new(trackedWriterRF); x.self = x; return x }}
	poolPS    = sync.Pool{New: func() any { x := new(trackedWriterPS); x.self = x; return x }}
	poolBO    = sync.Pool{New: func() any { x := new(trackedWriterBO); x.self = x; return x }}
)

// wrapWriter returns the tracking wrapper around w. Both results are the same
// object: tw for the layer's bookkeeping and out for the handlers below.
func wrapWriter(w http.ResponseWriter) (tw *trackedWriter, out http.ResponseWriter) {
	_, rf := w.(io.ReaderFrom)
	_, ps := w.(http.Pusher)
	switch {
	case rf && ps:
		x := poolBO.Get().(*trackedWriterBO)
		tw, out = &x.trackedWriter, x
		tw.pool = &poolBO
	case rf:
		x := poolRF.Get().(*trackedWriterRF)
		tw, out = &x.trackedWriter, x
		tw.pool = &poolRF
	case ps:
		x := poolPS.Get().(*trackedWriterPS)
		tw, out = &x.trackedWriter, x
		tw.pool = &poolPS
	default:
		tw = poolPlain.Get().(*trackedWriter)
		out = tw
		tw.pool = &poolPlain
	}
	tw.ResponseWriter = w
	tw.started, tw.hijacked, tw.snapped, tw.snap, tw.closers, tw.lim, tw.replaced = false, false, false, nil, nil, nil, false
	return tw, out
}

// wrapWriterNoSnap is wrapWriter for a layer that never restores the headers: it
// only wants to know whether the response has started, so the first call of Header
// does not copy them.
func wrapWriterNoSnap(w http.ResponseWriter) (tw *trackedWriter, out http.ResponseWriter) {
	tw, out = wrapWriter(w)
	tw.snapped = true
	return tw, out
}

// deferClose makes the layer close the uploaded files of req when it is released,
// which is after it answered a failure of the request (FastAPI: the file_stack of
// AsyncExitStackMiddleware is outside of the handlers for exceptions).
func (t *trackedWriter) deferClose(req *Request) bool {
	t.closers = append(t.closers, req)
	return true
}

func (t *trackedWriter) release() {
	for _, req := range t.closers {
		_ = req.Close()
	}
	t.ResponseWriter, t.snap, t.closers = nil, nil, nil
	t.pool.Put(t.self)
}

// Header implements http.ResponseWriter. The first call takes the snapshot
// restoreHeaders goes back to.
func (t *trackedWriter) Header() http.Header {
	h := t.ResponseWriter.Header()
	if !t.snapped {
		t.snapped = true
		if len(h) > 0 {
			t.snap = h.Clone()
		}
	}
	return h
}

// restoreHeaders puts the headers back to what they were before the inner
// layers ran: whatever outer layers or the server set stays, whatever the
// failed response set goes.
func (t *trackedWriter) restoreHeaders() {
	if !t.snapped {
		return
	}
	h := t.ResponseWriter.Header()
	clear(h)
	for k, v := range t.snap {
		h[k] = v
	}
	t.snap = nil
}

// WriteHeader implements http.ResponseWriter. Interim responses (1xx except 101)
// do not start the final response.
func (t *trackedWriter) WriteHeader(code int) {
	if code < 100 || code > 199 || code == http.StatusSwitchingProtocols {
		if t.guardStart() {
			return
		}
		t.started = true
	}
	t.ResponseWriter.WriteHeader(code)
}

// Write implements http.ResponseWriter.
func (t *trackedWriter) Write(p []byte) (int, error) {
	if t.guardStart() {
		return 0, errReplaced
	}
	t.started = true
	return t.ResponseWriter.Write(p)
}

// Flush implements http.Flusher.
func (t *trackedWriter) Flush() { _ = t.FlushError() }

// FlushError makes http.ResponseController.Flush return the error of the
// wrapped writer, including http.ErrNotSupported. A successful flush sends the
// header, so the response has started even if nothing was written.
func (t *trackedWriter) FlushError() error {
	if t.guardStart() {
		return errReplaced
	}
	err := http.NewResponseController(t.ResponseWriter).Flush()
	if err == nil {
		t.started = true
	}
	return err
}

// Hijack implements http.Hijacker. A hijacked connection is not ours to write to.
func (t *trackedWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	c, rw, err := http.NewResponseController(t.ResponseWriter).Hijack()
	if err == nil {
		t.started, t.hijacked = true, true
	}
	return c, rw, err
}

// Unwrap returns the wrapped writer, for http.ResponseController.
func (t *trackedWriter) Unwrap() http.ResponseWriter { return t.ResponseWriter }

// ReadFrom implements io.ReaderFrom for writers that have it.
func (t *trackedWriterRF) ReadFrom(r io.Reader) (int64, error) {
	if t.guardStart() {
		return 0, errReplaced
	}
	t.started = true
	return t.ResponseWriter.(io.ReaderFrom).ReadFrom(r)
}

// Push implements http.Pusher for writers that have it.
func (t *trackedWriterPS) Push(target string, opts *http.PushOptions) error {
	return t.ResponseWriter.(http.Pusher).Push(target, opts)
}

// ReadFrom implements io.ReaderFrom.
func (t *trackedWriterBO) ReadFrom(r io.Reader) (int64, error) {
	if t.guardStart() {
		return 0, errReplaced
	}
	t.started = true
	return t.ResponseWriter.(io.ReaderFrom).ReadFrom(r)
}

// Push implements http.Pusher.
func (t *trackedWriterBO) Push(target string, opts *http.PushOptions) error {
	return t.ResponseWriter.(http.Pusher).Push(target, opts)
}

// serverErrorLayer returns the outermost layer: it recovers panics (the way
// unhandled errors travel, see above), answers with a 500 unless the response
// has already started, and reports the error. Starlette re-raises the exception
// after responding so that the server logs it; here the error is reported to the
// srverr.Reporter of the request context, or logged when there is none.
//
// If the response had already started (and the connection was not hijacked) the
// layer panics with http.ErrAbortHandler after reporting, so that net/http
// aborts the connection and the client sees a truncated response instead of a
// cleanly finished 200 (uvicorn closes the transport; Starlette re-raises).
// net/http does not log ErrAbortHandler, which is why the error is reported
// first. A 500 written here carries only the headers that were present before
// the inner layers ran, never those of the failed response.
//
// The panic value is logged when there is no Reporter, and it may contain
// sensitive data (for example an error that embeds a credential); install a
// Reporter that filters, or keep panic values clean.
func (a *App) serverErrorLayer() Middleware {
	debugMode := a.cfg.debug
	a.mu.Lock()
	handler := a.serverError
	a.mu.Unlock()
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tw, out := wrapWriter(w)
			defer func() {
				abort := false
				if v := recover(); v != nil {
					abort = handleServerError(tw, r, v, debugMode, handler)
				}
				tw.release()
				if abort {
					panic(http.ErrAbortHandler)
				}
			}()
			next.ServeHTTP(out, r)
		})
	}
}

// handleServerError is called from the deferred function that recovered v, so
// the stack of the panic is still available. It reports whether the connection
// must be aborted.
func handleServerError(tw *trackedWriter, r *http.Request, v any, debugMode bool, handler serverErrorHandler) (abort bool) {
	// A panic that was raised again by another goroutine than the one it happened in (a
	// parallel dependency, see capturePanic) comes with the stack of the goroutine where it
	// happened: the report shows that, not the place that raised it again.
	v, pe := panicValue(v)
	if v == http.ErrAbortHandler {
		// net/http's way to abort a response without logging; not an error.
		return true
	}
	if err, ok := v.(error); ok && answerOwnedError(tw, r, err) {
		return false
	}
	if pe == nil {
		pe = srverr.NewPanicError(v)
	}
	err, ok := v.(error)
	if !ok {
		err = pe
	}
	if tw.started {
		reportServerError(r, pe)
		return !tw.hijacked
	}
	var resp responses.Responder
	switch {
	case debugMode:
		resp = debugResponse(r, pe)
	case handler != nil:
		resp = callServerErrorHandler(r, err, handler)
	}
	if resp == nil {
		resp = responses.NewPlainTextResponse(http.StatusInternalServerError, "Internal Server Error")
	}
	tw.restoreHeaders()
	if werr := resp.WriteResponse(tw, r); werr != nil {
		slog.ErrorContext(r.Context(), "fastapi: writing the 500 response failed", "error", werr)
	}
	reportServerError(r, pe)
	return false
}

// callServerErrorHandler runs the user's 500 handler. A handler that fails,
// panics or returns nothing is logged and replaced by the default response.
func callServerErrorHandler(r *http.Request, err error, handler serverErrorHandler) (resp responses.Responder) {
	defer func() {
		if v := recover(); v != nil {
			slog.ErrorContext(r.Context(), "fastapi: the server error handler panicked", "panic", v)
			resp = nil
		}
	}()
	resp, herr := handler(r.Context(), NewRequest(r), err)
	if herr != nil {
		slog.ErrorContext(r.Context(), "fastapi: the server error handler failed", "error", herr)
		return nil
	}
	return resp
}

func reportServerError(r *http.Request, pe *srverr.PanicError) {
	if srverr.Report(r.Context(), pe) {
		return
	}
	slog.ErrorContext(r.Context(), "fastapi: unhandled error while serving "+r.Method+" "+r.URL.Path,
		"error", pe.Error(), "stack", string(pe.Stack))
}
