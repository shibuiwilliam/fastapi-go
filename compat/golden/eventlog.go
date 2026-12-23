package golden

import (
	"context"
	"net/http"
)

// EventAdder is where WithSendLog records "send": the event log of the app under test
// (the app's own events, such as "db:open" or "handler", go into the same log).
type EventAdder interface{ Add(event string) }

// backgroundWaiter is implemented by *fastapi.App (App.WaitBackground).
type backgroundWaiter interface {
	WaitBackground(ctx context.Context) error
}

// WithSendLog wraps app for the scenarios that observe the order of events around the
// response: the cleanups of dependencies with yield, background tasks and streamed
// chunks (compat/cases/dependencies-with-yield/*, dependencies-advanced/013 and 014).
// It is the Go side of the ASGI wrapper that gen.py's apps use (they subclass FastAPI
// and wrap `send`):
//
//   - the first write of a response (its status line or body) adds "send" to log, as
//     the "http.response.start" message does in Python. The responses of the path
//     skip (the app's own /log endpoint, which reads and clears the log) are not
//     recorded.
//   - when app returns, WithSendLog waits for the work that app started after the
//     response (request-scope cleanups and background tasks), as Starlette's
//     TestClient does by running the ASGI call to completion. A later request then
//     sees all the events of the earlier one.
//
// app is usually a *fastapi.App; any http.Handler works, and WaitBackground is used
// when it has one.
func WithSendLog(app http.Handler, log EventAdder, skip string) http.Handler {
	waiter, _ := app.(backgroundWaiter)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != skip {
			w = &sendLogWriter{ResponseWriter: w, log: log}
		}
		app.ServeHTTP(w, r)
		if waiter != nil {
			_ = waiter.WaitBackground(r.Context())
		}
	})
}

// sendLogWriter records "send" at the first WriteHeader, Write or Flush.
type sendLogWriter struct {
	http.ResponseWriter
	log  EventAdder
	done bool
}

func (w *sendLogWriter) mark() {
	if !w.done {
		w.done = true
		w.log.Add("send")
	}
}

func (w *sendLogWriter) WriteHeader(code int) {
	w.mark()
	w.ResponseWriter.WriteHeader(code)
}

func (w *sendLogWriter) Write(p []byte) (int, error) {
	w.mark()
	return w.ResponseWriter.Write(p)
}

// Flush marks and flushes the underlying writer (a streaming response flushes each chunk).
func (w *sendLogWriter) Flush() {
	w.mark()
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (w *sendLogWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
