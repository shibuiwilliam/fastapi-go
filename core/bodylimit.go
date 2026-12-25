package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync/atomic"

	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/dispatch"
)

// The body limit (FastAPI 0.168: max_body_size, fastapi/_body_limit.py and
// starlette/middleware/body_limit.py; docs: advanced/request-body-limits.md).
//
// One bodyLimiter exists per request, made by the outermost layer that has a limit
// (the app layer of app_stack.go, or a route that has one when the app has none) and
// kept in the request context. It replaces the body with a reader that counts the
// bytes read, and it knows the current limit. A layer further in (a route with its own
// MaxBodySize, an include, a mounted App) does not make another one: it sets the limit
// of the existing one, so the bytes already read count towards the new limit (a
// middleware that read the body under the app's limit is checked again by the route).
// The innermost limit that is set wins, as in FastAPI.
//
// What the limit does to a request:
//
//   - A read fails with *http.MaxBytesError as soon as the Content-Length is above the
//     limit (before any byte is read) or the bytes read are. A route that fails this way
//     answers 413 {"detail": "Content Too Large"} through the exception layer (the
//     *http.MaxBytesError of P2-07).
//   - When the response starts and the declared Content-Length is above the limit, the
//     response is replaced by a plain text 413 "Content Too Large", whatever the handler
//     did, even if it never read the body (Starlette: send_with_limit). This is what a
//     client with an honest Content-Length gets for every response, the JSON 413 of the
//     first point included; the JSON form is what a chunked body or a dishonest
//     Content-Length gets.
//   - A *http.MaxBytesError of the limiter that reaches the layer that made it (a
//     middleware that read the body and failed) answers the plain text 413 too, if the
//     response has not started.
//
// The response replacement is done by a trackedWriter (trackedWriter.guardStart). It writes
// the 413 and from then on every write of the handler fails with errReplaced, which counts
// as a lost client (isTransportError), so the handler ends by itself and nothing is logged.
// FastAPI aborts the handler with an exception at that point; no panic is used here because
// a middleware that recovers panics (chi's Recoverer and the like) would log the stack of it
// and try to write a 500 for every request that has an oversized Content-Length. The
// difference: the code of the handler after its response was written (the Background tasks
// of the response are not started, the cleanups of the dependencies run) is as for a
// disconnected client. The writer is the one of the layer that made the limiter when that is the app's layer. When
// it is a layer of a route, an include or a mount, it is the writer of the exception layer
// of the app, which is the one that is just outside the route: FastAPI's limit of a route
// wraps request_response, inside of which the exception handlers of the route run, so the
// responses of the handlers (a 422, the JSON 413) are replaced as well.

// bodyLimitKey is the context key of the bodyLimiter.
type bodyLimitKey struct{}

// errReplaced is what a write fails with after the body limit has replaced the response.
var errReplaced = fmt.Errorf("fastapi: the response was replaced by the 413 of the body limit: %w", io.ErrClosedPipe)

// bodyLimiter is the state of the body limit of one request. It is the replacement of
// the request body as well. It is safe for the use that HTTPMiddleware makes of it
// (the layers of one request run one after the other, possibly on different goroutines).
type bodyLimiter struct {
	body  io.ReadCloser
	limit atomic.Int64
	total atomic.Int64
	// cl is the declared Content-Length, -1 when there is none (chunked).
	cl int64
	// req is the request the layer serves, for the response that replaces the handler's.
	req *http.Request
}

// fail is the error of a read that goes over limit.
func (l *bodyLimiter) fail(limit int64) error {
	return &limitError{l: l, mbe: &http.MaxBytesError{Limit: limit}, he: tooLargeError()}
}

// Read implements io.Reader: it is receive_with_limit. It is not sticky: the limit can be
// set again by a layer further in (a route with a larger limit), and what was read is then
// measured against the new one.
func (l *bodyLimiter) Read(p []byte) (int, error) {
	limit := l.limit.Load()
	if l.cl > limit || l.total.Load() > limit {
		return 0, l.fail(limit)
	}
	n, err := l.body.Read(p)
	if n > 0 {
		if t := l.total.Add(int64(n)); t > limit {
			// Keep the part that fits, like http.MaxBytesReader, and report the error.
			n -= int(min(t-limit, int64(n)))
			return n, l.fail(limit)
		}
	}
	return n, err
}

// Close implements io.Closer.
func (l *bodyLimiter) Close() error { return l.body.Close() }

// setLimit makes n the limit and reports whether the bytes read so far are above it.
func (l *bodyLimiter) setLimit(n int64) (exceeded bool) {
	l.limit.Store(n)
	return l.total.Load() > n
}

// owns reports whether err is an error that l returned.
func (l *bodyLimiter) owns(err error) bool {
	var le *limitError
	return errors.As(err, &le) && le.l == l
}

// limitError is the error of a read that exceeds the limit. It is an
// *http.MaxBytesError for errors.As (what http.MaxBytesReader returns, so that code that
// handles the one handles the other) and wraps the HTTPException(413) that FastAPI's
// limit raises (_RequestBodyTooLarge is an HTTPException), so that the exception layer
// answers it like any other, also when a plain http.Handler panics with it.
type limitError struct {
	l   *bodyLimiter
	mbe *http.MaxBytesError
	he  *exceptions.HTTPException
}

func (e *limitError) Error() string { return e.mbe.Error() }

// Unwrap returns the HTTPException.
func (e *limitError) Unwrap() error { return e.he }

// As makes errors.As find the *http.MaxBytesError.
func (e *limitError) As(target any) bool {
	if t, ok := target.(**http.MaxBytesError); ok {
		*t = e.mbe
		return true
	}
	return false
}

// limiterOf returns the limiter of the request, or nil.
func limiterOf(r *http.Request) *bodyLimiter {
	l, _ := r.Context().Value(bodyLimitKey{}).(*bodyLimiter)
	return l
}

// tooLargeError is the exception that a nested limit raises (Starlette:
// _RequestBodyTooLarge, an HTTPException).
func tooLargeError() *exceptions.HTTPException {
	return exceptions.NewHTTPException(http.StatusRequestEntityTooLarge, "Content Too Large")
}

// limitHandler is the layer that limits the body of the requests it serves to n bytes.
// app is set for the layer of an App (FastAPI: AppBodyLimitMiddleware); a layer of a
// route, an include or a mount is the others (wrap_app_with_body_limit).
type limitHandler struct {
	next http.Handler
	n    int64
	app  bool
}

// withBodyLimit wraps h so that the bodies of its requests are limited to n bytes.
func withBodyLimit(h http.Handler, n int64) http.Handler {
	return &limitHandler{next: h, n: n}
}

func (h *limitHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if dispatch.IsWebSocketUpgrade(r) {
		// Only HTTP requests are limited (Starlette: scope["type"] != "http").
		h.next.ServeHTTP(w, r)
		return
	}
	if l := limiterOf(r); l != nil {
		h.nested(l, w, r)
		return
	}
	h.create(w, r)
}

// nested makes n the limit of the limiter that an outer layer made.
func (h *limitHandler) nested(l *bodyLimiter, w http.ResponseWriter, r *http.Request) {
	if l.setLimit(h.n) {
		if !h.app {
			// The route raises it: the exception layer answers.
			panic(tooLargeError())
		}
		// The layer of an App answers with the default handler, not the app's own
		// (FastAPI: http_exception_handler in AppBodyLimitMiddleware).
		resp, err := httpExceptionResponse(tooLargeError())
		if err == nil {
			err = resp.WriteResponse(w, r)
		}
		if err != nil && !isTransportError(err) && r.Context().Err() == nil {
			panic(err)
		}
		return
	}
	h.next.ServeHTTP(w, r)
}

// create makes the limiter and serves the request through it.
func (h *limitHandler) create(w http.ResponseWriter, r *http.Request) {
	if !h.app {
		if tw := trackedOf(w); tw != nil && tw.lim == nil {
			l := h.newLimiter(r)
			tw.lim = l
			tw.snapshotHeaders()
			h.next.ServeHTTP(w, l.req)
			return
		}
	}
	h.createOwn(w, r)
}

// newLimiter makes the limiter of r and the request that carries it.
func (h *limitHandler) newLimiter(r *http.Request) *bodyLimiter {
	l := &bodyLimiter{cl: r.ContentLength}
	if l.cl < 0 {
		l.cl = -1
	}
	l.limit.Store(h.n)
	r2 := r.WithContext(context.WithValue(r.Context(), bodyLimitKey{}, l))
	if r2.Body != nil && r2.Body != http.NoBody {
		l.body = r2.Body
		r2.Body = l
	}
	l.req = r2
	return l
}

// trackedOf returns the trackedWriter that w is, if it is one of the exception layer or the
// server-error layer.
func trackedOf(w http.ResponseWriter) *trackedWriter {
	switch x := w.(type) {
	case *trackedWriter:
		return x
	case *trackedWriterRF:
		return &x.trackedWriter
	case *trackedWriterPS:
		return &x.trackedWriter
	case *trackedWriterBO:
		return &x.trackedWriter
	}
	return nil
}

// createOwn makes the limiter and serves the request through a writer of its own.
func (h *limitHandler) createOwn(w http.ResponseWriter, r *http.Request) {
	l := h.newLimiter(r)
	tw, out := wrapWriter(w)
	tw.lim = l
	defer func() {
		v := recover()
		defer tw.release()
		if v != nil {
			h.recovered(tw, l, v)
		}
	}()
	h.next.ServeHTTP(out, l.req)
}

// recovered handles a panic that reached the layer that made the limiter: an error of the
// limiter that nothing answered becomes the plain text 413 (Starlette: except
// _RequestBodyTooLarge), and anything else goes on to the server-error layer.
func (h *limitHandler) recovered(tw *trackedWriter, l *bodyLimiter, v any) {
	if err, ok := v.(error); ok && !tw.started && l.owns(err) {
		tw.lim = nil
		tw.restoreHeaders()
		if werr := responses.NewPlainTextResponse(http.StatusRequestEntityTooLarge, "Content Too Large").WriteResponse(tw, l.req); werr != nil && !isTransportError(werr) {
			panic(werr)
		}
		return
	}
	panic(v)
}

// guardStart is called by the trackedWriter of the layer that holds the limiter, before
// the response starts: when the declared Content-Length is above the limit that is
// current then, the response is replaced by the plain text 413 (Starlette:
// send_with_limit) and every write of the handler fails from then on. It reports whether
// the response has been replaced, and so whether the write that called it must be dropped.
func (t *trackedWriter) guardStart() bool {
	if t.replaced {
		return true
	}
	l := t.lim
	if l == nil {
		return false
	}
	t.lim = nil
	if l.cl <= l.limit.Load() {
		return false
	}
	// Only the headers that were there before the handler ran stay (those of the layers
	// outside, such as the CORS headers of a middleware), not the ones of its response.
	t.restoreHeaders()
	// An error of the write is a client that is gone: nothing more to do for it.
	_ = responses.NewPlainTextResponse(http.StatusRequestEntityTooLarge, "Content Too Large").WriteResponse(t, l.req)
	t.replaced = true
	return true
}

// snapshotHeaders makes the headers as they are now the ones that restoreHeaders goes back
// to: the writer of a layer that holds a limiter of a route is made before the middleware
// outside it has run, so what they set was not in its snapshot.
func (t *trackedWriter) snapshotHeaders() {
	t.snapped = true
	t.snap = t.ResponseWriter.Header().Clone()
}

// limitItem wraps the handler of a router item with the limit n of its route, include or
// router. The limit of the app itself is the layer of the whole stack, so a limit equal to
// it needs nothing more.
func (a *App) limitItem(it *dispatch.Item, n *int64) {
	if n == nil || it.Handler == nil || it.Kind == dispatch.KindWebSocket {
		return
	}
	if app := a.cfg.common.maxBodySize; app != nil && *app == *n {
		return
	}
	it.Handler = withBodyLimit(it.Handler, *n)
}

// itemLimit is the limit that applies to the route of a visit: for an operation, the
// innermost level that has one (the levels are merged in the resolved route). A raw
// route (AddRoute) does not take the other settings of its levels, but, as in FastAPI,
// it is in the limit of the includes above it (wrap_app_with_body_limit around the routes
// that are not APIRoutes), with its own on top.
func itemLimit(v routeVisit, rr *resolvedRoute) *int64 {
	if e := v.entry; e.kind == routeRaw {
		return pickPtr(e.common.maxBodySize, levelLimit(v))
	}
	return rr.common.maxBodySize
}

// mountLimit is the limit that applies to a Mount or Host: the one of the includes above
// it (FastAPI: "other routes, including mounts, inherit this inclusion's default").
func mountLimit(mv mountVisit) *int64 { return levelLimit(mv.routeVisit) }

// levelLimit is the limit of the router that owns the entry of v, and, when that is not
// set, of the levels above.
func levelLimit(v routeVisit) *int64 {
	own := v.routers
	if len(own) > 0 {
		if n := own[len(own)-1].cfg.common.maxBodySize; n != nil {
			return n
		}
	}
	return v.parent.maxBodySize
}

// answerOwnedError answers the error of a limiter that reached a server-error layer of
// an App that is mounted below the layer that made the limiter (a middleware of the
// sub-application read the body): the sub-application's body limit layer answers it with
// the default handler of HTTPException, JSON, as in FastAPI (AppBodyLimitMiddleware of
// the sub-application). It reports whether it did.
func answerOwnedError(tw *trackedWriter, r *http.Request, err error) bool {
	if tw.started {
		return false
	}
	l := limiterOf(r)
	if l == nil || !l.owns(err) {
		return false
	}
	resp, rerr := httpExceptionResponse(tooLargeError())
	if rerr != nil {
		return false
	}
	tw.restoreHeaders()
	if werr := resp.WriteResponse(tw, r); werr != nil && !isTransportError(werr) && r.Context().Err() == nil {
		panic(werr)
	}
	return true
}
