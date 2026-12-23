package core

import (
	"net/http"

	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
)

// capturePanic is what a goroutine that recovered the panic v, and is about to hand
// it to another goroutine to be raised again, raises instead: a *srverr.PanicError that
// carries the stack of the goroutine where it happened, which raising it again in
// another one would lose. The layers around see through it (see panicValue); a
// *PanicError that v already is is kept as it is, and http.ErrAbortHandler, which
// net/http recognises by identity, is not wrapped. Call it from the deferred function
// that recovered, so that the stack still has the frames of the panic.
func capturePanic(v any) any {
	if v == http.ErrAbortHandler {
		return v
	}
	return capturePanicError(v)
}

// capturePanicError returns v when it is a *srverr.PanicError already (its stack was
// taken where the panic happened), else wraps it with the current stack.
func capturePanicError(v any) *srverr.PanicError {
	if pe, ok := v.(*srverr.PanicError); ok {
		return pe
	}
	return srverr.NewPanicError(v)
}

// panicValue returns the panic value that v stands for: the Value of a *PanicError that
// capturePanic made (what the code that panicked raised, which is what a sequential
// request would have raised), else v. pe is that *PanicError, nil when v is not one.
func panicValue(v any) (val any, pe *srverr.PanicError) {
	if pe, ok := v.(*srverr.PanicError); ok {
		return pe.Value, pe
	}
	return v, nil
}
