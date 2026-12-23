package responses

import (
	"context"
	"net/http"
)

// This file holds the identifiers that the framework's own packages (core)
// need from the unexported parts of this package. Each one is marked
// //fastapi:internal: it is not part of the public API and may change at any
// time. The public types get no extra methods for this, because the root
// package re-exports them as aliases.

// Outgoing is the common description of a response written by [WriteOut]: the
// status line, the headers, one body (Body or Text, not both) and the
// background tasks of the raw-body response classes (Starlette: the arguments of
// Response.__init__). The pipeline of the framework uses it to write the
// responses it builds itself.
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
type Outgoing struct {
	// Status is the status code; 0 means 200.
	Status int
	Body   []byte
	Text   string
	// ContentType is the complete Content-Type value, "" for none.
	ContentType string
	// Redirect is set by RedirectResponse: Location (possibly empty) replaces
	// a Location in Headers.
	Redirect   bool
	Location   string
	Headers    http.Header
	Background *BackgroundTasks
}

// WriteOut writes o: init_headers, the status line, the body and the
// background tasks (Starlette: Response.__init__ / __call__). It never modifies
// o or o.Headers.
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
func WriteOut(w http.ResponseWriter, req *http.Request, o *Outgoing) error {
	return writeOut(w, req, o)
}

// RunBackground runs the tasks of b after the response has been written, or
// hands them to the afterresp sink of the request (Starlette: awaiting
// Response.background). The first error or panic stops the remaining tasks and
// is returned as a *BackgroundError.
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
func RunBackground(w http.ResponseWriter, req *http.Request, b *BackgroundTasks) error {
	return runBackground(w, req, b)
}

// MediaTypeHeader is Starlette's Content-Type derivation: the media type, with
// "; charset=utf-8" appended to "text/*" types that do not contain "charset=".
// "" means no Content-Type.
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
func MediaTypeHeader(mediaType string) string { return mediaTypeHeader(mediaType) }

// Tasks returns the tasks of b in order, without copying them (nil for a nil
// b). The caller must not modify the result.
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
func Tasks(b *BackgroundTasks) []func(context.Context) error {
	if b == nil {
		return nil
	}
	return b.tasks
}
