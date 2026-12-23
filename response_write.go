package fastapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/internal/afterresp"
)

// outgoing is the common description of a response written by writeOut. Only
// one of body and text is set.
type outgoing struct {
	status int // 0 means 200
	body   []byte
	text   string
	// contentType is the complete Content-Type value, "" for none.
	contentType string
	// redirect is set by RedirectResponse: location (possibly empty) replaces
	// a Location in headers.
	redirect   bool
	location   string
	headers    http.Header
	background *BackgroundTasks
}

// writeOut implements the part of Starlette's Response.__init__ / __call__ that
// all the raw-body response classes share: init_headers, the status line, the
// body and the background task. It never modifies o or o.headers.
func writeOut(w http.ResponseWriter, req *http.Request, o *outgoing) error {
	status := o.status
	if status == 0 {
		status = http.StatusOK
	}
	// Nothing is written, not even a header, before the status is known to be
	// usable: net/http panics on codes outside 100..999 and treats 1xx other
	// than 101 as interim responses that never finish the exchange.
	if status < 100 || status > 999 || (status < 200 && status != http.StatusSwitchingProtocols) {
		return fmt.Errorf("fastapi: invalid final response status %d", status)
	}
	h := w.Header()
	var hasLength, hasType bool
	for k, vs := range o.headers {
		// Canonical keys: net/http looks up Content-Type and Content-Length
		// by their canonical names only.
		ck := http.CanonicalHeaderKey(k)
		switch ck {
		case "Content-Length":
			hasLength = true
		case "Content-Type":
			hasType = true
		case "Location":
			if o.redirect {
				continue
			}
		}
		h[ck] = append(h[ck], vs...)
	}
	if o.redirect {
		h.Set("Location", o.location)
	}
	if !hasType {
		if o.contentType != "" {
			h.Set("Content-Type", o.contentType)
		} else if _, ok := h["Content-Type"]; !ok {
			// Starlette sends no Content-Type; keep net/http from sniffing one.
			h["Content-Type"] = nil
		}
	}
	// The body is empty for 1xx, 204, 205 and 304. Starlette leaves the
	// content-length out for status < 200, 204 and 304 only.
	bodyAllowed := status >= 200 && status != http.StatusNoContent && status != http.StatusResetContent && status != http.StatusNotModified
	if !hasLength && status >= 200 && status != http.StatusNoContent && status != http.StatusNotModified {
		n := len(o.body) + len(o.text)
		if !bodyAllowed {
			n = 0
		}
		h.Set("Content-Length", strconv.Itoa(n))
	}
	w.WriteHeader(status)
	if bodyAllowed {
		var err error
		switch {
		case len(o.body) > 0:
			_, err = w.Write(o.body)
		case o.text != "":
			_, err = io.WriteString(w, o.text)
		}
		if err != nil {
			return err
		}
	}
	return runBackground(w, req, o.background)
}

// BackgroundError is returned by the WriteResponse of the response classes when
// a Background task fails or panics. The response itself was written and
// flushed completely before the task ran, so the caller should log the error
// and must not abort the connection (Starlette: the exception from the
// background task surfaces after the response is sent). Remaining tasks of the
// list were not run.
type BackgroundError struct {
	// Err is the task's error; for a panic it describes the panic value and
	// wraps it when the value is an error.
	Err error
	// Panic is the recovered value when the task panicked, otherwise nil.
	Panic any
	// Stack is the goroutine stack at the panic, otherwise nil.
	Stack []byte
}

// Error implements error.
func (e *BackgroundError) Error() string { return "fastapi: background task failed: " + e.Err.Error() }

// Unwrap returns the task's error.
func (e *BackgroundError) Unwrap() error { return e.Err }

// runBackground is called by the response classes after the response was
// written completely. When the request context carries an afterresp.Sink (the
// App installs one) the tasks are handed to it and run after the handler
// returned, so that the end of a chunked or HTTP/2 body does not wait for them;
// the call returns at once with nil. Without a Sink it flushes the response so
// that the client sees it complete, then runs the tasks of b in order on the
// calling goroutine (Starlette: Response.__call__ awaits self.background after
// the body is sent). The first error or panic stops the remaining tasks; it is
// returned as a *BackgroundError when the tasks ran here, and given to the Sink
// owner (reported or logged) when they did not. The tasks get a context that is
// not cancelled with the request.
func runBackground(w http.ResponseWriter, req *http.Request, b *BackgroundTasks) error {
	if b == nil || len(b.tasks) == 0 {
		return nil
	}
	if handOffBackground(req, b) {
		return nil
	}
	if err := http.NewResponseController(w).Flush(); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	return runTasks(context.WithoutCancel(req.Context()), b.tasks)
}

// runBackgroundNoFlush is runBackground for a connection that is already gone:
// Starlette still awaits the background task after a disconnect (ASGI spec 2.3,
// which uvicorn passes for HTTP), and flushing would only fail.
func runBackgroundNoFlush(req *http.Request, b *BackgroundTasks) error {
	if b == nil || len(b.tasks) == 0 || handOffBackground(req, b) {
		return nil
	}
	return runTasks(context.WithoutCancel(req.Context()), b.tasks)
}

// handOffBackground gives the tasks to the Sink of the request, if any. The
// task list is copied: tasks added later are not part of this response.
func handOffBackground(req *http.Request, b *BackgroundTasks) bool {
	sink, ok := afterresp.FromContext(req.Context())
	if !ok {
		return false
	}
	tasks := slices.Clone(b.tasks)
	sink(func(ctx context.Context) error { return runTasks(ctx, tasks) })
	return true
}

func runTasks(ctx context.Context, tasks []func(context.Context) error) error {
	for _, task := range tasks {
		if err := runTask(ctx, task); err != nil {
			return err
		}
	}
	return nil
}

// runTask runs one task, converting a panic into a *BackgroundError.
func runTask(ctx context.Context, task func(context.Context) error) (err error) {
	defer func() {
		if v := recover(); v != nil {
			perr, ok := v.(error)
			if !ok {
				perr = fmt.Errorf("panic: %v", v)
			} else {
				perr = fmt.Errorf("panic: %w", perr)
			}
			err = &BackgroundError{Err: perr, Panic: v, Stack: debug.Stack()}
		}
	}()
	if terr := task(ctx); terr != nil {
		return &BackgroundError{Err: terr}
	}
	return nil
}

// mediaTypeHeader is Starlette's Content-Type derivation: the media type, with
// "; charset=utf-8" appended to "text/*" types that do not contain "charset="
// (compared case-insensitively). "" means no Content-Type.
func mediaTypeHeader(mediaType string) string {
	switch mediaType {
	case "":
		return ""
	case "text/plain":
		return "text/plain; charset=utf-8"
	case "text/html":
		return "text/html; charset=utf-8"
	}
	if strings.HasPrefix(mediaType, "text/") && !containsFold(mediaType, "charset=") {
		return mediaType + "; charset=utf-8"
	}
	return mediaType
}

// containsFold reports whether s contains the lowercase ASCII string sub,
// ignoring ASCII case in s.
func containsFold(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		j := 0
		for ; j < len(sub); j++ {
			c := s[i+j]
			if 'A' <= c && c <= 'Z' {
				c += 'a' - 'A'
			}
			if c != sub[j] {
				break
			}
		}
		if j == len(sub) {
			return true
		}
	}
	return false
}
