package core

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"net/http"
	"reflect"
	"time"

	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// Server-Sent Events (FastAPI: the is_sse_stream branch of get_request_handler and
// fastapi/sse.py). A handler whose Out is an iter.Seq, an iter.Seq2 or a channel and whose
// response class is EventSourceResponse streams text/event-stream:
//
//   - Every item is one event, written by responses.FormatSSEEvent and flushed. An item
//     that is a ServerSentEvent (a value or a pointer) decides the fields; any other item is
//     the data, serialized like an item of a JSON Lines stream (validated against T and
//     written compactly when T is a type, as json.dumps writes it when T is any).
//   - The iterator runs in a goroutine of its own and hands the events over a channel of
//     capacity one (FastAPI: a producer task and a memory stream of size one), and the
//     response goroutine of StreamingResponse hands them to the writer over another one, so
//     a slow client slows the iterator after two events are waiting.
//   - After 15 seconds without an event a ping comment is sent (FastAPI: the keep-alive
//     task), and again every 15 seconds of silence.
//   - The iterator stops when the response stops (yield returns false, the context is
//     cancelled) and is waited for, as in every stream.

const (
	// sseMediaType is the media type of the response (StreamingResponse adds the charset).
	sseMediaType = "text/event-stream"
	// sseKeepAliveInterval is the idle time after which a ping is sent (FastAPI:
	// _PING_INTERVAL).
	sseKeepAliveInterval = 15 * time.Second
)

// sseHeaders returns the headers of an SSE response: the two that FastAPI sets, then the
// ones of the injected Response.
func sseHeaders(injected http.Header) http.Header {
	h := http.Header{"Cache-Control": {"no-cache"}, "X-Accel-Buffering": {"no"}}
	for k, vs := range injected {
		h[k] = append(h[k], vs...)
	}
	return h
}

// sseMsg is what the iterator goroutine hands over: an event, or the error that ends the
// stream.
type sseMsg struct {
	b   []byte
	err error
}

// sseContent turns the result of the handler into the chunks of an SSE StreamingResponse.
// The returned function runs in the producer goroutine of the StreamingResponse.
func (p *routePlan) sseContent(ctx context.Context, out any) iter.Seq2[[]byte, error] {
	interval := p.app.sseKeepAlive
	if interval <= 0 {
		interval = sseKeepAliveInterval
	}
	return func(yield func([]byte, error) bool) {
		ictx, cancel := context.WithCancel(ctx)
		msgs := make(chan sseMsg, 1)
		quit := make(chan struct{})
		done := make(chan struct{})
		go p.sseIterate(ictx, out, msgs, quit, done)
		defer func() {
			close(quit) // the iterator's yield returns false
			cancel()    // an iterator that waits for something else sees the context end
			<-done
		}()

		timer := time.NewTimer(interval)
		defer timer.Stop()
		for {
			select {
			case m, ok := <-msgs:
				if !ok {
					return
				}
				if m.err != nil {
					yield(nil, m.err)
					return
				}
				if !yield(m.b, nil) {
					return
				}
			case <-timer.C:
				if !yield([]byte(responses.SSEKeepAliveComment), nil) {
					return
				}
			}
			timer.Reset(interval)
		}
	}
}

// sseIterate runs the iterator of the handler and sends the serialized events on msgs
// until it ends, fails, panics or quit is closed. It closes msgs and done on return.
func (p *routePlan) sseIterate(ctx context.Context, out any, msgs chan<- sseMsg, quit <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	defer close(msgs)
	send := func(m sseMsg) bool {
		select {
		case <-quit:
			return false
		default:
		}
		select {
		case msgs <- m:
			return true
		case <-quit:
			return false
		}
	}
	defer func() {
		if v := recover(); v != nil {
			// NewPanicError must run here, in the deferred function, to capture the stack.
			send(sseMsg{err: srverr.NewPanicError(v)})
		}
	}()
	p.stream.each(ctx, out, func(item any, err error) bool {
		if err != nil {
			send(sseMsg{err: err})
			return false
		}
		b, err := p.sseEvent(item)
		if err != nil {
			send(sseMsg{err: err})
			return false
		}
		return send(sseMsg{b: b})
	})
}

// sseEvent serializes one item as the bytes of an event (FastAPI: _serialize_sse_item).
func (p *routePlan) sseEvent(item any) ([]byte, error) {
	switch e := item.(type) {
	case responses.ServerSentEvent:
		return p.formatEvent(&e)
	case *responses.ServerSentEvent:
		if e == nil {
			return nil, errors.New("fastapi: " + p.label + ": the stream yielded a nil *ServerSentEvent")
		}
		return p.formatEvent(e)
	}
	// A plain item is the data: validated against the item type when there is one.
	bp := getBodyBuf()
	defer putBodyBuf(bp)
	b, err := p.appendItemJSON(*bp, item)
	if err != nil {
		return nil, err
	}
	*bp = b
	data := string(b)
	return responses.FormatSSEEvent(responses.SSEFields{Data: &data}), nil
}

// formatEvent is the case of an item that is a ServerSentEvent: not validated against the
// item type, its fields written as they are.
func (p *routePlan) formatEvent(e *responses.ServerSentEvent) ([]byte, error) {
	if err := e.Validate(); err != nil {
		return nil, fmt.Errorf("fastapi: %s: %w", p.label, err)
	}
	var f responses.SSEFields
	switch {
	case e.RawData != "":
		f.Data = &e.RawData
	case e.EmptyData:
		empty := ""
		f.Data = &empty
	case e.HasData():
		s, err := sseDataString(e.Data)
		if err != nil {
			return nil, err
		}
		f.Data = &s
	}
	if e.Event != "" {
		f.Event = &e.Event
	}
	if e.ID != "" || e.ResetID {
		f.ID = &e.ID
	}
	f.Retry = e.Retry
	if e.Comment != "" {
		f.Comment = &e.Comment
	}
	return responses.FormatSSEEvent(f), nil
}

// sseDataString is the JSON of the data of a ServerSentEvent (FastAPI: model_dump_json()
// for a model, json.dumps(jsonable_encoder(data)) for anything else).
func sseDataString(data any) (string, error) {
	rv := reflect.ValueOf(data)
	for rv.Kind() == reflect.Pointer {
		rv = rv.Elem()
	}
	if rv.Kind() == reflect.Struct {
		b, err := schema.AppendJSON(nil, data)
		return string(b), err
	}
	b, err := appendPyDumps(nil, data)
	return string(b), err
}
