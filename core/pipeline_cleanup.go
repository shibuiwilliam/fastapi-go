package core

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/internal/exitstack"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
)

// The cleanup phase of the request: the code after the yield of the dependencies
// (FastAPI: the exit of function_astack and request_astack, get_request_handler and
// request_response in routing.py), api.md §5.3.
//
// FastAPI's route does
//
//	async with request_stack:                    # the dependencies of scope "request"
//	    async with function_stack:               # the dependencies of scope "function"
//	        response = await f(request)          # body, dependencies, handler, serialization
//	    await response(scope, receive, send)     # sending, then the background tasks
//
// inside wrap_app_handling_exceptions, so an exception of the handler reaches the exits
// of both stacks first and the handler for exceptions answers last, while a response that
// succeeded is sent between the two exits. The uploaded files of a form are closed by
// the exit stack of the middleware, which is outside of all that.
//
// Here the solver (pipeline_solve.go) keeps the cleanups of the dependencies that ran, in
// the order they were resolved, in injectValues.cleanups; node.Computed says which stack
// each belongs to (function, or request for everything else; a lifespan dependency is not
// held by a request: Shutdown cleans it up, lifespan_deps.go). They run LIFO per scope, through
// exitstack.Unwind, which is what exitstack.Stack.Close does for a stack that was filled
// one callback at a time, without the stack:
//
//	function scope  beforeSend, when the response is built and not yet written; or the
//	                deferred function of ServeHTTP when the handler, the solver or the
//	                serialization failed
//	request scope   after the response was written, on a tracked goroutine so that the
//	                client does not wait (D-043): started when ServeHTTP is done, or, when
//	                the response has background tasks, the goroutine of the tasks after the
//	                last one (runAfter); the deferred function of ServeHTTP when anything
//	                failed, before the exception layer answers
//	form files      after the request scope, and on a failure after the exception layer
//	                answered (trackedWriter.deferClose)
//
// What a cleanup is given and what its result means (C-3, D-031): err is the error in
// flight: nil on success, the error that failed the request otherwise (a panic is its
// value if it is an error, else a *srverr.PanicError), or what an inner cleanup returned.
// A cleanup that returns a different non-nil error replaces the error in flight: it is
// what the exception layer handles next (FastAPI: the exception that the exit raises
// replaces the one being handled). It cannot clear it: nil, or the error it was given,
// changes nothing.
//
// A failure of a cleanup after the response is on the wire cannot change the answer: it
// is reported to the srverr.Reporter, or logged (FastAPI: the exception reaches the
// server, which logs it).
//
// The context of a cleanup carries the values of the request and no cancellation, so a
// cleanup runs to completion when the client is gone or the request timed out.

// replacedError is the error that a cleanup returned in place of the error being
// handled. The exception layer sees only the new error (Unwrap), the way FastAPI's
// handler for exceptions only sees the exception raised by the exit; the message keeps
// what was replaced, for the log (Python chains it as __context__).
type replacedError struct {
	err   error
	cause error
}

func (e *replacedError) Error() string {
	return e.err.Error() + " (while handling: " + e.cause.Error() + ")"
}

func (e *replacedError) Unwrap() error { return e.err }

// Cause returns the error that the cleanup replaced.
func (e *replacedError) Cause() error { return e.cause }

// errorOf is the error that the cleanups of a request that panicked with v are given.
func errorOf(v any) error {
	val, pe := panicValue(v)
	if err, ok := val.(error); ok {
		return err
	}
	if pe != nil {
		return pe // the stack of the goroutine where the panic happened
	}
	return srverr.NewPanicError(v)
}

// replace is the error in flight after the failures of the cleanups were applied to err.
func replace(err, failures error) error {
	newest := failures
	if j, ok := failures.(interface{ Unwrap() []error }); ok {
		if es := j.Unwrap(); len(es) > 0 {
			newest = es[0]
		}
	}
	if err == nil {
		return newest
	}
	return &replacedError{err: newest, cause: err}
}

// unwind runs the held cleanups of one scope in reverse order of resolution with err in
// flight, and returns the error in flight afterwards. changed is false when no cleanup
// changed it, in which case the result is err itself.
func (iv *injectValues) unwind(ctx context.Context, function bool, err error) (changed bool, out error) {
	var buf [4]func(context.Context, error) error
	fns := buf[:0]
	for i := range iv.cleanups {
		pc := &iv.cleanups[i]
		if (pc.node != nil && pc.node.Computed == di.ScopeFunction) == function {
			fns = append(fns, pc.fn)
		}
	}
	failures := exitstack.Unwind(ctx, fns, err)
	if failures == nil {
		return false, err
	}
	return true, replace(err, failures)
}

// beforeSend runs the function-scoped cleanups of the request. The pipeline calls it
// when the response is built and before the first byte of it is written. A failure is
// raised: the exception layer answers it instead of the response, and the request-scoped
// cleanups see it.
func (iv *injectValues) beforeSend(ctx context.Context) {
	if iv.fnDone {
		return
	}
	iv.fnDone = true
	if len(iv.cleanups) == 0 {
		return
	}
	if changed, err := iv.unwind(ctx, true, nil); changed {
		panic(err)
	}
}

// finishRequest runs the request-scoped cleanups and then closes the uploaded files of a
// form (FastAPI: the exit of request_astack, then of the middleware's file_stack).
func (iv *injectValues) finishRequest(ctx context.Context, err error) (changed bool, out error) {
	changed, out = iv.unwind(ctx, false, err)
	if iv.request != nil {
		_ = iv.request.Close()
	}
	return changed, out
}

// detach hands the request-scoped part of the cleanup phase to another goroutine (the one
// that runs the background tasks): the request keeps nothing to do.
func (iv *injectValues) detach() *injectValues {
	iv.handed = true
	return &injectValues{request: iv.request, cleanups: iv.cleanups, fnDone: true}
}

// errGoexit is the error of the cleanups of a request whose goroutine called
// runtime.Goexit (the same case as exitstack.Stack.Run): the request did not succeed.
var errGoexit = errors.New("fastapi: the goroutine of the request exited via runtime.Goexit")

// finishDeferred is called by the deferred function of routePlan.ServeHTTP when the
// request has something to clean up, with what it recovered (v is nil when the request
// did not panic) and whether ServeHTTP got to its end. A panic is recovered only to run
// the cleanups with it and is raised again: unchanged when the cleanups did not change
// it, else as the error that they left. endErr is the error with which a request that
// did not panic ended (a disconnect), nil on success.
func (p *routePlan) finishDeferred(w http.ResponseWriter, r *http.Request, iv *injectValues, endErr error, v any, completed bool) {
	ctx := r.Context()
	goexit := v == nil && !completed
	err := endErr
	switch {
	case v != nil:
		err = errorOf(v)
	case goexit:
		err = errGoexit
	case err == nil:
		err = iv.taskErr
	}
	var changed bool
	if !iv.fnDone {
		iv.fnDone = true
		changed, err = iv.unwind(ctx, true, err)
	}
	if v == nil && !goexit {
		p.app.finishRequest(r, iv, err, changed)
		return
	}
	c, err := iv.unwind(ctx, false, err)
	changed = changed || c
	if goexit {
		// Nothing will answer: the goroutine is going away.
		_ = iv.request.Close()
		if changed {
			p.app.reportCleanup(r, err)
		}
		return
	}
	// The files stay open for the exception handler; closed at once when no layer takes
	// them over.
	if iv.request != nil && !deferClose(w, iv.request) {
		_ = iv.request.Close()
	}
	if changed {
		panic(err)
	}
	panic(v)
}

// finishRequest ends a request that was answered, or that nothing will answer (the client
// is gone): the request-scoped cleanups and the closing of the files run on a tracked
// goroutine, so that the response is complete for the client (HTTP/1.1 keep-alive and the
// end of a chunked body, HTTP/2 END_STREAM: net/http finishes them when the handler
// returns) without waiting for the cleanups, as in FastAPI where the response is sent
// before request_astack unwinds. The goroutine is only made for a request that holds a
// request-scoped cleanup. err is the error in flight, changed whether the cleanups
// have already changed it.
func (a *App) finishRequest(r *http.Request, iv *injectValues, err error, changed bool) {
	if !iv.hasRequestScope() {
		_ = iv.request.Close() // only the form's files: nothing to wait for
		if changed {
			a.reportCleanup(r, err)
		}
		return
	}
	end := iv.detach()
	a.tasks.spawn(r.Context(), false, func(ctx context.Context) {
		c, e := end.finishRequest(ctx, err)
		if changed || c {
			a.reportCleanup(r, e)
		}
	})
}

// hasRequestScope reports whether a request-scoped cleanup is held.
func (iv *injectValues) hasRequestScope() bool {
	for i := range iv.cleanups {
		if n := iv.cleanups[i].node; n == nil || n.Computed != di.ScopeFunction {
			return true
		}
	}
	return false
}

// requestCloser is implemented by the layer that closes the form files of a request when
// it is done with it (trackedWriter).
type requestCloser interface{ deferClose(req *Request) bool }

// deferClose asks the nearest layer around w that closes request files to close req's
// when it is done. It reports whether one took it.
func deferClose(w http.ResponseWriter, req *Request) bool {
	for {
		if c, ok := w.(requestCloser); ok {
			return c.deferClose(req)
		}
		u, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return false
		}
		w = u.Unwrap()
	}
}

// reportCleanup reports the failure of a cleanup that ran after the response was sent.
func (a *App) reportCleanup(r *http.Request, err error) {
	if srverr.Report(r.Context(), err) {
		return
	}
	var pe *exitstack.PanicError
	if errors.As(err, &pe) && len(pe.Stack) > 0 {
		slog.ErrorContext(r.Context(), "fastapi: a cleanup of a dependency panicked after the response was sent", "error", err.Error(), "stack", string(pe.Stack))
		return
	}
	slog.ErrorContext(r.Context(), "fastapi: a cleanup of a dependency failed after the response was sent", "error", err)
}
