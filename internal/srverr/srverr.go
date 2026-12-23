// Package srverr connects the server-error layer of a fastapi.App with the
// code that serves it.
//
// Starlette's ServerErrorMiddleware writes the 500 response and then re-raises
// the exception so that the server can log it and the TestClient can raise it
// in the test. A net/http handler cannot re-raise after the response has been
// written (a panic would abort the connection), so the layer hands the error to
// a [Reporter] found in the request context instead. uvicorn installs a
// Reporter that logs the error ("Exception in ASGI application"); the test
// client installs one that fails the test (raise_server_exceptions=True). When
// there is no Reporter the layer logs the error itself.
package srverr

import (
	"context"
	"fmt"
	"runtime/debug"
)

// Reporter receives an error that the server-error layer turned into a 500
// response (or could not turn into one because the response had started).
type Reporter func(err error)

type reporterKey struct{}

// WithReporter returns a context whose server errors are reported to fn. The
// innermost reporter wins.
func WithReporter(ctx context.Context, fn Reporter) context.Context {
	return context.WithValue(ctx, reporterKey{}, fn)
}

// Report hands err to the reporter in ctx. It returns false, doing nothing, when
// there is none.
func Report(ctx context.Context, err error) bool {
	fn, _ := ctx.Value(reporterKey{}).(Reporter)
	if fn == nil {
		return false
	}
	fn(err)
	return true
}

// PanicError is a recovered panic value with the goroutine stack at the panic.
type PanicError struct {
	Value any
	Stack []byte
}

// NewPanicError wraps a recovered value and captures the current stack. Call it
// from the deferred function that recovered, so the stack still contains the
// frames of the panic.
func NewPanicError(v any) *PanicError {
	return &PanicError{Value: v, Stack: debug.Stack()}
}

// Error implements error.
func (e *PanicError) Error() string { return fmt.Sprintf("panic: %v", e.Value) }

// Unwrap returns the panic value when it is an error.
func (e *PanicError) Unwrap() error {
	err, _ := e.Value.(error)
	return err
}
