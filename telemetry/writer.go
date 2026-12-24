package telemetry

import (
	"io"
	"net/http"
)

// statusWriter records the status that the response was started with. It is the layer
// outside the server-error layer, so it sees the 500 that an unhandled error became. It
// passes Flush, Hijack (through Unwrap, for http.ResponseController and the WebSocket
// upgrade) and, when the wrapped writer has them, ReadFrom (sendfile) and Push; one of
// four types is used so that it never claims an interface that it cannot honour.
type statusWriter struct {
	http.ResponseWriter
	code int
}

type (
	statusWriterRF struct{ *statusWriter }
	statusWriterPS struct{ *statusWriter }
	statusWriterBO struct{ *statusWriter }
)

// newStatusWriter returns the wrapper of w: sw holds the status, out is what the handlers
// below are given (both are the same object, or a thin type around it).
func newStatusWriter(w http.ResponseWriter) (sw *statusWriter, out http.ResponseWriter) {
	sw = &statusWriter{ResponseWriter: w}
	_, rf := w.(io.ReaderFrom)
	_, ps := w.(http.Pusher)
	switch {
	case rf && ps:
		return sw, statusWriterBO{sw}
	case rf:
		return sw, statusWriterRF{sw}
	case ps:
		return sw, statusWriterPS{sw}
	}
	return sw, sw
}

func (w *statusWriter) status() int { return w.code }

func (w *statusWriter) WriteHeader(code int) {
	// Interim responses (1xx, except 101) do not start the final one.
	if (code < 100 || code > 199 || code == http.StatusSwitchingProtocols) && w.code == 0 {
		w.code = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(p []byte) (int, error) {
	if w.code == 0 {
		w.code = http.StatusOK
	}
	return w.ResponseWriter.Write(p)
}

// Flush implements http.Flusher. A flush sends the header, so the response has started.
func (w *statusWriter) Flush() { _ = w.FlushError() }

// FlushError makes http.ResponseController.Flush return the error of the wrapped writer.
func (w *statusWriter) FlushError() error {
	err := http.NewResponseController(w.ResponseWriter).Flush()
	if err == nil && w.code == 0 {
		w.code = http.StatusOK
	}
	return err
}

// Unwrap returns the wrapped writer, for http.ResponseController.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w statusWriterRF) ReadFrom(r io.Reader) (int64, error) {
	if w.code == 0 {
		w.code = http.StatusOK
	}
	return w.ResponseWriter.(io.ReaderFrom).ReadFrom(r)
}

func (w statusWriterPS) Push(target string, opts *http.PushOptions) error {
	return w.ResponseWriter.(http.Pusher).Push(target, opts)
}

func (w statusWriterBO) ReadFrom(r io.Reader) (int64, error) {
	if w.code == 0 {
		w.code = http.StatusOK
	}
	return w.ResponseWriter.(io.ReaderFrom).ReadFrom(r)
}

func (w statusWriterBO) Push(target string, opts *http.PushOptions) error {
	return w.ResponseWriter.(http.Pusher).Push(target, opts)
}
