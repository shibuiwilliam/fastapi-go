package core

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
)

// RaiseHTTPException hands exc to the exception handlers of the App that serves r
// (Starlette: raise HTTPException(...) in a mounted ASGI app such as StaticFiles;
// the ExceptionMiddleware of the app answers it). It is for an http.Handler that
// is mounted with App.Mount (or APIRouter.Mount) and has to answer 404, 405, 401
// and the like the way the app answers them: with the handler registered by
// ExceptionHandler or StatusExceptionHandler for *HTTPException, by default
// {"detail": ...} as JSON, with the headers of exc.
//
// Inside an App it does not return: it panics with exc, which the exception layer
// of the innermost App that serves r recovers (user middleware outside it sees
// the response, as for any route). Call it before anything is written to w: once
// the response has started the App cannot answer any more: the error goes to
// the server-error layer ("caught handled exception, but response already
// started"), which logs it and aborts the connection. The call must be made on the goroutine that serves the request.
//
// Outside an App (the handler is served by a bare net/http server or in a test
// with httptest) there is no handler to ask, and RaiseHTTPException writes the
// response that Starlette's default handler writes, text/plain with the detail (the
// phrase of the status when exc.Detail is nil) and the headers of exc, and
// returns; the caller returns after it.
//
// It panics when exc is nil or has no StatusCode.
func RaiseHTTPException(w http.ResponseWriter, r *http.Request, exc *exceptions.HTTPException) {
	if exc == nil || exc.StatusCode == 0 {
		panic(errors.New("fastapi: RaiseHTTPException needs an HTTPException with a StatusCode"))
	}
	if ci := conninfo.Of(r); ci != nil && ci.App != nil {
		panic(exc)
	}
	var hdr http.Header
	if len(exc.Headers) > 0 {
		hdr = make(http.Header, len(exc.Headers))
		for k, v := range exc.Headers {
			hdr.Add(k, v)
		}
	}
	var resp responses.Responder
	if bodyAllowedForStatus(exc.StatusCode) {
		detail := exc.Detail
		if detail == nil {
			detail = exceptions.StatusPhrase(exc.StatusCode)
		}
		resp = &responses.PlainTextResponse{StatusCode: exc.StatusCode, Content: fmt.Sprint(detail), Headers: hdr}
	} else {
		bare := responses.NewResponse(exc.StatusCode, nil, "")
		bare.Headers = hdr
		resp = bare
	}
	// The client having gone away is not an error worth reporting here.
	_ = resp.WriteResponse(w, r)
}
