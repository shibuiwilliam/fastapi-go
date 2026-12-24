package graphql

import (
	"context"
	"net/http"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/graphql/internal/exec"
	"github.com/shibuiwilliam/fastapi-go/graphql/internal/model"
)

// graphql-sse, distinct connections mode (docs/design/graphql.md 8.6.6): one
// operation, one text/event-stream response. The events are
//
//	event: next
//	data: <the result: {"data":..., "errors":...}>
//
// and, last, "event: complete" with an empty data field. A request error is a next
// event that carries only errors, followed by complete (a 400 would make EventSource
// give up reconnecting). The response goes through a fastapi.StreamingResponse, which
// owns the goroutine that runs the content, ends it when the client goes away and writes
// the events with a flush each.

// sseKeepAliveInterval is the time without an event after which a comment is sent
// (the interval of the REST event streams).
const sseKeepAliveInterval = 15 * time.Second

// sseMediaType is the Content-Type of the response (the framework adds the charset).
const sseMediaType = "text/event-stream"

// sse answers one operation as an event stream. get is a GET request: a mutation is
// refused with the 405 of 8.6.2 (EventSource sends GET and cannot be told apart from a
// link a page was tricked into following, so a GET must not change anything).
func (m *mount) sse(ctx context.Context, req *fastapi.Request, p gqlParams, get bool) (any, error) {
	if resp, herr := m.resolveQuery(ctx, &p); herr != nil {
		return herr.response(), nil
	} else if resp != nil {
		return sseBody(resp.Errors), nil
	}
	so, err := m.b.openStream(ctx, req)
	if err != nil {
		return nil, err
	}
	er := m.execRequest(p, false)
	if get {
		er.AllowedOperations = []model.Op{model.OpQuery, model.OpSubscription}
	}
	st, resp := so.start(er)
	if resp != nil && get {
		if herr := refuseOperation(resp, true); herr != nil {
			so.abandon(nil)
			return herr.response(), nil
		}
	}

	interval := m.cfg.sseKeepAlive
	if interval <= 0 {
		interval = sseKeepAliveInterval
	}
	out := &fastapi.StreamingResponse{
		MediaType: sseMediaType,
		Headers:   http.Header{"Cache-Control": {"no-cache"}, "X-Accel-Buffering": {"no"}},
		Content: func(yield func([]byte, error) bool) {
			so.drive(st, resp, &sseSink{yield: yield, every: interval})
		},
		Background: fastapi.NewBackgroundTasks(),
	}
	// A response that is never written (the client left before the first byte) does not run
	// the content, but runs the background tasks: the session must end all the same. And a
	// response that is replaced runs neither (a function scoped cleanup of the route failed,
	// and the framework answers 500 instead): the end of the request does it, unless the
	// content is already driving the operation, which then ends the session itself.
	stop := context.AfterFunc(ctx, so.abandonUndriven)
	out.Background.AddTask(func(context.Context) error {
		stop()
		so.abandon(nil)
		return nil
	})
	return out, nil
}

// sseBody is the whole response for a request that failed before anything ran: next with
// the errors, then complete.
func sseBody(errs []*exec.ResponseError) *fastapi.Response {
	body := sseEvent(nil, "next", appendJSONErrors(errs))
	body = append(body, sseComplete...)
	r := fastapi.NewResponse(http.StatusOK, body, sseMediaType+"; charset=utf-8")
	r.Headers = http.Header{"Cache-Control": {"no-cache"}, "X-Accel-Buffering": {"no"}}
	return r
}

func appendJSONErrors(errs []*exec.ResponseError) []byte {
	return (&exec.Response{Errors: errs}).AppendJSON(nil)
}

var sseComplete = []byte("event: complete\ndata: \n\n")

// sseEvent appends one event with the data as a single line (the JSON of a result has no
// line break).
func sseEvent(dst []byte, event string, data []byte) []byte {
	dst = append(dst, "event: "...)
	dst = append(dst, event...)
	dst = append(dst, "\ndata: "...)
	dst = append(dst, data...)
	return append(dst, "\n\n"...)
}

// sseSink writes the events of one operation through the yield function of the content.
type sseSink struct {
	yield func([]byte, error) bool
	every time.Duration
}

func (s *sseSink) write(b []byte) error {
	if !s.yield(b, nil) {
		return context.Canceled // the client is gone
	}
	return nil
}

func (s *sseSink) next(resp *exec.Response) error {
	return s.write(sseEvent(nil, "next", resp.AppendJSON(nil)))
}

func (s *sseSink) fail(errs []*exec.ResponseError) error {
	if err := s.write(sseEvent(nil, "next", appendJSONErrors(errs))); err != nil {
		return err
	}
	return s.complete()
}

func (s *sseSink) complete() error { return s.write(sseComplete) }

func (s *sseSink) keepAliveEvery() time.Duration { return s.every }

func (s *sseSink) keepAlive() error { return s.write([]byte(fastapi.SSEKeepAliveComment)) }
