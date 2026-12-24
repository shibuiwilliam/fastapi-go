package responses

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"runtime"
	"strconv"
	"time"

	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
	"github.com/shibuiwilliam/fastapi-go/internal/streamstop"
)

// ErrClientDisconnect is returned (wrapped) when the client goes away while the
// request body is being read (Starlette: ClientDisconnect).
var ErrClientDisconnect = errors.New("fastapi: client disconnected")

// streamItem is what the producer goroutine hands to the writer.
type streamItem struct {
	chunk []byte
	err   error
}

// WriteResponse implements Responder (Starlette: StreamingResponse.__call__ and
// stream_response).
//
// The status line and headers are sent and flushed first, before Content is
// iterated, as Starlette sends http.response.start before reading the body
// iterator; so every error of Content is an error "after the first write" in the
// sense of Responder (the caller aborts the connection), and a slow first
// chunk does not delay the headers. Status and header rules are those of
// Response.WriteResponse, except that no Content-Length is added (a
// Content-Length in Headers is kept, see below) and a response without
// MediaType has no Content-Type. Nothing is written when the status is invalid
// (see Response.WriteResponse) or Content is nil.
//
// Content is iterated in a producer goroutine that hands each chunk over a
// channel of capacity one, so a client that reads slowly makes the producer
// wait (backpressure) instead of buffering without bound. Every non-empty chunk
// is written as it arrives, and the response is flushed when 16 KiB are waiting,
// when the producer has nothing ready (it is waiting for I/O, a timer or another
// goroutine, after a short grace of a few microseconds for a producer that is only
// computing its next chunk), and before the stream ends or fails: a producer that
// waits between chunks is delivered chunk by chunk, and one that does not is
// delivered in a few large writes, in which neighbouring chunks share a flush
// (so the HTTP chunk boundaries are not those of Content; the bytes are). A
// ResponseWriter that cannot flush buffers instead, and the stream is then only
// delivered as it fills or ends.
// Ownership of a chunk passes to the response when Content yields it: Content
// must not modify or reuse the slice afterwards. A (chunk, err) pair with a
// non-nil err ends the stream and the error is returned, wrapped. A panic in
// Content is recovered in the goroutine (it would otherwise crash the process)
// and returned as an error whose message starts with "panic: " and which
// unwraps to the panic value when that is an error, so the caller reports it
// like a handler panic; a panic with http.ErrAbortHandler therefore arrives
// wrapped and is no longer recognised by net/http as a request to abort
// silently. Background does not run after a producer error or panic (Starlette:
// the exception propagates).
//
// A client disconnect ends the stream: when the request context is cancelled
// or a write or flush fails, the producer is told to stop (its yield returns
// false), WriteResponse waits for it to return and then returns an error that
// wraps ErrClientDisconnect. Background still runs, as in Starlette, whose
// disconnect path awaits the background task (uvicorn speaks ASGI spec 2.3 for
// HTTP); if a task fails too, both errors are returned (errors.Join). Because a
// Go producer cannot be interrupted from outside, a Content that blocks must
// also watch the request context (ctx.Done()) to return; WriteResponse waits
// for the producer so that anything the producer uses, such as request-scoped
// resources, is not released under it. Other context errors, such as an
// expired deadline, are returned as they are.
//
// A Content-Length in Headers declares the body size, and net/http enforces it:
// a write beyond it fails with http.ErrContentLength, which is returned as it is
// (not a disconnect: it is a programming error), and a stream that ends short
// is an error as well, because net/http would silently close the connection.
// Background does not run after either.
//
// For a HEAD request, and for 1xx, 204, 205 and 304, the headers are sent but
// Content is not iterated and no body is written. WriteResponse does not modify
// the receiver, so a StreamingResponse may be written more than once if Content
// can be iterated more than once.
//
// Background tasks are handed to the afterresp.Sink of the request context when
// the App installed one, and then run after the handler returned, so that the
// end of the chunked or HTTP/2 body is not delayed by them (see
// runBackground); otherwise they run here, after the last chunk was flushed.
func (r *StreamingResponse) WriteResponse(w http.ResponseWriter, req *http.Request) error {
	if r.Content == nil {
		return errors.New("fastapi: StreamingResponse has no Content")
	}
	status := r.StatusCode
	if status == 0 {
		status = http.StatusOK
	}
	if status < 100 || status > 999 || (status < 200 && status != http.StatusSwitchingProtocols) {
		return fmt.Errorf("fastapi: invalid final response status %d", status)
	}
	r.initHeaders(w.Header())
	declared := declaredLength(w.Header())
	w.WriteHeader(status)

	var err error
	bodyAllowed := status >= 200 && status != http.StatusNoContent && status != http.StatusResetContent && status != http.StatusNotModified
	if bodyAllowed && req.Method != http.MethodHead {
		rc := http.NewResponseController(w)
		if err = flushStream(rc); err == nil {
			err = r.stream(req.Context(), w, rc, declared)
		}
	}
	if err != nil {
		if !errors.Is(err, ErrClientDisconnect) {
			return err
		}
		if berr := runBackgroundNoFlush(req, r.Background); berr != nil {
			return errors.Join(err, berr)
		}
		return err
	}
	return runBackground(w, req, r.Background)
}

// declaredLength returns the Content-Length in h, or -1 when there is none.
func declaredLength(h http.Header) int64 {
	v := h.Get("Content-Length")
	if v == "" {
		return -1
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 {
		return -1
	}
	return n
}

// initHeaders is Starlette's init_headers for a response without a body
// attribute: the caller's headers, the Content-Type from the media type, and
// no Content-Length. net/http looks up Content-Type and Content-Length by their
// canonical names only, so all keys are canonicalised.
func (r *StreamingResponse) initHeaders(h http.Header) {
	var hasType bool
	for k, vs := range r.Headers {
		ck := http.CanonicalHeaderKey(k)
		if ck == "Content-Type" {
			hasType = true
		}
		h[ck] = append(h[ck], vs...)
	}
	if hasType {
		return
	}
	if ct := mediaTypeHeader(r.MediaType); ct != "" {
		h.Set("Content-Type", ct)
	} else if _, ok := h["Content-Type"]; !ok {
		// Starlette sends no Content-Type; keep net/http from sniffing one.
		h["Content-Type"] = nil
	}
}

// flushStream flushes the response; a writer that cannot flush is not an error.
func flushStream(rc *http.ResponseController) error {
	if err := rc.Flush(); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return disconnected(err)
	}
	return nil
}

// disconnected wraps a failed write or flush: the connection is gone.
func disconnected(err error) error {
	return fmt.Errorf("%w: %w", ErrClientDisconnect, err)
}

// stream runs the producer and copies its chunks to w until the end, an error
// or a disconnect. declared is the Content-Length in the headers, or -1. It
// returns only after the producer goroutine has exited.
func (r *StreamingResponse) stream(ctx context.Context, w http.ResponseWriter, rc *http.ResponseController, declared int64) error {
	items := make(chan streamItem, 1)
	done := make(chan struct{})
	finished := make(chan struct{})
	go r.produce(items, done, finished)
	defer func() {
		close(done) // the producer's yield now returns false
		<-finished
	}()
	if stop := streamstop.From(ctx); stop != nil {
		// Runs before the deferred wait above: a producer that is blocked outside of
		// yield learns here that nobody reads its output any more.
		defer stop()
	}

	var written int64
	// pending is the number of bytes written to w since its last Flush. They are
	// flushed when they reach streamFlushBytes, when the producer has nothing
	// ready (it is waiting, so the client must see what exists), and before the
	// stream ends or fails, so a fast producer costs a few writes and not one
	// write per chunk and a slow one is delivered chunk by chunk as before.
	pending := 0
	flushPending := func() error {
		if pending == 0 {
			return nil
		}
		pending = 0
		return flushStream(rc)
	}
	// stopped is the end of the request context. The client is gone when it was
	// cancelled; any other end (an expired deadline) is an ordinary failure, and
	// what was written goes out first, as for the other failures below.
	stopped := func(err error) error {
		err = contextStopped(err)
		if !errors.Is(err, ErrClientDisconnect) {
			_ = flushPending()
		}
		return err
	}
	for {
		// Decide deterministically when the client is already gone.
		if err := ctx.Err(); err != nil {
			return stopped(err)
		}
		it, ok, err := nextItem(ctx, items, flushPending, pending > 0)
		if err != nil {
			if cerr := ctx.Err(); cerr != nil && errors.Is(err, cerr) {
				return stopped(cerr)
			}
			return err
		}
		if !ok {
			if err := flushPending(); err != nil {
				return err
			}
			if declared >= 0 && written != declared {
				return fmt.Errorf("fastapi: StreamingResponse ended after %d bytes but Content-Length is %d", written, declared)
			}
			return nil
		}
		if it.err != nil {
			var pe *srverr.PanicError
			if errors.As(it.err, &pe) {
				_ = flushPending()
				return it.err
			}
			// A context error that the producer itself returned (for
			// example StreamReader after a cancellation) is the
			// disconnect, whichever select case happened to win.
			if cerr := ctx.Err(); cerr != nil {
				return stopped(cerr)
			}
			_ = flushPending()
			return fmt.Errorf("fastapi: streaming response: %w", it.err)
		}
		if len(it.chunk) == 0 {
			continue
		}
		n, err := w.Write(it.chunk)
		written += int64(n)
		pending += n
		if err != nil {
			if errors.Is(err, http.ErrContentLength) {
				_ = flushPending() // what was within the declared length goes out
				return fmt.Errorf("fastapi: streaming response: %w", err)
			}
			return disconnected(err)
		}
		if pending >= streamFlushBytes {
			if err := flushPending(); err != nil {
				return err
			}
		}
	}
}

// streamFlushBytes is the number of unflushed bytes at which the response is
// flushed even though the producer keeps delivering.
const streamFlushBytes = 16 << 10

// streamGrace is how long the writer waits for a producer that has nothing ready
// before it calls the producer "waiting" and flushes: it yields the processor to it
// up to streamGraceYields times, but for no longer than streamGraceTime. A producer
// that computes its next chunk in microseconds (the lines of a JSON Lines stream) is
// given the time; one that waits for I/O, a timer or another goroutine is not (the
// cost of the loop is a few microseconds, a flush is a system call). The time limit
// keeps the delay of a live stream bounded when the machine is saturated and every
// Gosched takes a whole scheduler round: the last chunk before a pause waits at most
// about streamGraceTime for its flush.
const (
	streamGraceYields = 32
	streamGraceTime   = 250 * time.Microsecond
)

// nextItem receives the next item of the producer. When it has nothing ready
// and bytes are pending, it gives the producer the grace described at
// streamGrace and then calls flush before it blocks. The error is the end of
// ctx (see contextStopped) or the one of flush.
func nextItem(ctx context.Context, items <-chan streamItem, flush func() error, pending bool) (it streamItem, ok bool, err error) {
	select {
	case it, ok = <-items:
		return it, ok, nil
	default:
	}
	if pending {
		var ready bool
		if it, ok, ready = awaitProducer(items, streamGraceYields, streamGraceTime); ready {
			return it, ok, nil
		}
		if ferr := flush(); ferr != nil {
			return it, false, ferr
		}
	}
	select {
	case it, ok = <-items:
		return it, ok, nil
	case <-ctx.Done():
		return it, false, contextStopped(ctx.Err())
	}
}

// awaitProducer polls items for the next chunk of a producer that is not ready
// yet, for at most maxYields yields of the processor and maxWait of time, whichever
// ends first. ready reports whether it delivered one (or closed the channel) in time.
func awaitProducer(items <-chan streamItem, maxYields int, maxWait time.Duration) (it streamItem, ok, ready bool) {
	start := time.Now()
	for range maxYields {
		runtime.Gosched()
		select {
		case it, ok = <-items:
			return it, ok, true
		default:
		}
		if time.Since(start) >= maxWait {
			break
		}
	}
	return it, false, false
}

// contextStopped maps the end of the request context: cancellation is a client
// disconnect (net/http cancels the context when the connection closes); an
// expired deadline is not.
func contextStopped(err error) error {
	if errors.Is(err, context.Canceled) {
		return disconnected(err)
	}
	return err
}

// produce iterates Content and sends its items on items until Content ends,
// returns an error, panics, or done is closed. It owns items and finished and
// closes both on exit. Exactly one goroutine runs it per stream, and stream
// waits for finished before returning.
func (r *StreamingResponse) produce(items chan<- streamItem, done <-chan struct{}, finished chan<- struct{}) {
	defer close(finished)
	defer close(items)
	send := func(it streamItem) bool {
		select {
		case <-done:
			return false
		default:
		}
		select {
		case items <- it:
			return true
		case <-done:
			return false
		}
	}
	defer func() {
		if v := recover(); v != nil {
			// NewPanicError must run here, in the deferred function, to capture the stack of the panic.
			send(streamItem{err: srverr.NewPanicError(v)})
		}
	}()
	for chunk, err := range r.Content {
		if !send(streamItem{chunk: chunk, err: err}) || err != nil {
			return
		}
	}
}
