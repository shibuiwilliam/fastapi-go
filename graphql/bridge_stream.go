package graphql

import (
	"context"
	"fmt"
	"sync"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/graphql/internal/exec"
)

// The operations of the streaming transports (docs/design/graphql.md 8.4.9, 8.5.4,
// 8.6.5 and 8.6.6): graphql-transport-ws and graphql-sse run an operation with a
// dependency session that the operation owns, for as long as the operation lasts. A
// transport opens the session ([bridge.openStream]), starts the operation
// ([streamOp.start]) and drives it ([streamOp.drive]); drive sends the results to the
// transport's [opSink] and ends the session in the order that 8.5.4 gives:
//
//   - a query or a mutation: the function scoped cleanups, then the result (or, when a
//     cleanup failed, the error in its place), then complete, then the request scoped
//     cleanups;
//   - a subscription: the same, with the cleanups at the end of the stream, before
//     complete.
//
// The session is ended however the operation ends, a panic included (D-098: the
// contract of an owned session is the extension's).

// opSink receives what an operation produces. The transport decides the wire format. A
// method returns an error when the client cannot be written to any more (or the
// operation was cancelled); the operation then stops and sends nothing else.
type opSink interface {
	// next sends one result.
	next(resp *exec.Response) error
	// fail sends the errors that end the operation: a request error, or the failure of
	// the source (docs/design/graphql.md 8.4.9). Nothing follows, except what the
	// transport's protocol says (graphql-sse sends complete).
	fail(errs []*exec.ResponseError) error
	// complete ends the operation.
	complete() error
}

// keepAliver is implemented by a sink whose transport needs a sign of life while a
// subscription is idle (graphql-sse).
type keepAliver interface {
	keepAliveEvery() time.Duration
	keepAlive() error
}

// streamOp is one operation of a streaming transport with its dependency session.
type streamOp struct {
	b    *bridge
	eng  *exec.Engine
	ctx  context.Context
	sess *operationSession

	mu         sync.Mutex
	st         *exec.Stream
	funcEnded  bool
	sessEnded  bool
	streamDone bool
	driven     bool // drive has begun: it ends the session
}

// openStream starts the session of one operation of conn (the *fastapi.WebSocket or
// *fastapi.Request of a route that has the bridge attached). The session starts the
// lazily built caches of the connection, so a transport that runs operations on
// several goroutines must open them one after the other on one goroutine, before any
// of them runs. ctx is the context of the operation.
func (b *bridge) openStream(ctx context.Context, conn fastapi.HTTPConnection) (*streamOp, error) {
	eng, err := b.engine()
	if err != nil {
		return nil, err
	}
	ctx, sess, err := b.begin(ctx, conn, true)
	if err != nil {
		return nil, err
	}
	return &streamOp{b: b, eng: eng, ctx: ctx, sess: sess}, nil
}

// start begins the operation. A request error is the response; otherwise the stream is
// kept and drive runs it.
func (o *streamOp) start(req exec.Request) (*exec.Stream, *exec.Response) {
	st, resp := o.eng.Start(o.ctx, req)
	o.mu.Lock()
	o.st = st
	o.mu.Unlock()
	return st, resp
}

// presentErr is the response error for err, which has no position of its own (an error
// of the session, of a cleanup).
func (o *streamOp) presentErr(err error) []*exec.ResponseError {
	return []*exec.ResponseError{o.eng.PresentError(o.ctx, err)}
}

// endFunction runs the function scoped cleanups, once, with err in flight, and returns
// the error that a cleanup left in its place.
func (o *streamOp) endFunction(err error) error {
	o.mu.Lock()
	if o.funcEnded || o.sessEnded {
		o.mu.Unlock()
		return nil
	}
	o.funcEnded = true
	o.mu.Unlock()
	return o.sess.EndFunction(err)
}

// endRequest runs the request scoped cleanups on a goroutine that the App tracks, once.
func (o *streamOp) endRequest(err error) {
	o.mu.Lock()
	if o.sessEnded {
		o.mu.Unlock()
		return
	}
	o.sessEnded, o.funcEnded = true, true
	o.mu.Unlock()
	o.sess.End(err)
}

// abandon ends the session of an operation that is dropped (for example a response
// that was never written): both scopes, on the calling goroutine, and the stream is
// closed first so that nothing that the cleanups close is still in use. Idempotent.
func (o *streamOp) abandon(err error) {
	o.mu.Lock()
	st := o.st
	o.mu.Unlock()
	if st != nil {
		st.Close()
	}
	o.mu.Lock()
	if o.sessEnded {
		o.mu.Unlock()
		return
	}
	o.sessEnded, o.funcEnded = true, true
	o.mu.Unlock()
	if ferr := o.sess.Finish(err); ferr != nil {
		reportServerError(o.ctx, ferr)
	}
}

// abandonUndriven is abandon for an operation that nothing drives (see the response of the
// event stream that is replaced); once drive has begun, drive ends the session.
func (o *streamOp) abandonUndriven() {
	o.mu.Lock()
	driven := o.driven
	o.mu.Unlock()
	if !driven {
		o.abandon(nil)
	}
}

// guard is deferred by the code that drives the operation: whatever happens, a panic
// included (it is raised again), the session ends.
func (o *streamOp) guard() {
	o.mu.Lock()
	ended := o.sessEnded
	o.mu.Unlock()
	if ended {
		return
	}
	r := recover()
	var err error
	if r != nil {
		err = fmt.Errorf("graphql: the operation panicked: %v", r)
	}
	o.abandon(err)
	if r != nil {
		panic(r)
	}
}

// run starts the operation and drives it.
func (o *streamOp) run(req exec.Request, sink opSink) {
	defer o.guard()
	st, resp := o.start(req)
	o.drive(st, resp, sink)
}

// drive sends the results of the started operation (st, or the request error resp) to
// the sink and ends the session.
func (o *streamOp) drive(st *exec.Stream, resp *exec.Response, sink opSink) {
	defer o.guard()
	o.mu.Lock()
	o.driven = true
	o.mu.Unlock()
	if resp != nil { // a request error
		if ferr := o.endFunction(resp.Errors[0]); ferr != nil {
			reportServerError(o.ctx, ferr)
		}
		_ = sink.fail(resp.Errors)
		o.endRequest(resp.Errors[0])
		return
	}
	defer st.Close()
	if st.OperationType() != "subscription" {
		res, _ := st.Next()
		st.Close()
		if ferr := o.endFunction(nil); ferr != nil {
			// A cleanup failed: its error replaces the result (docs/design/graphql.md 8.5.4).
			_ = sink.fail(o.presentErr(ferr))
			o.endRequest(ferr)
			return
		}
		if sink.next(res) == nil {
			_ = sink.complete()
		}
		o.endRequest(nil)
		return
	}
	o.driveSubscription(st, sink)
}

func (o *streamOp) driveSubscription(st *exec.Stream, sink opSink) {
	var (
		idle  <-chan time.Time
		timer *time.Timer
		every time.Duration
	)
	ka, _ := sink.(keepAliver)
	if ka != nil {
		every = ka.keepAliveEvery()
		timer = time.NewTimer(every)
		defer timer.Stop()
		idle = timer.C
	}
	// stop ends the stream (and waits for its source) before the cleanups run: the
	// source may use what they close.
	stop := func(err error) {
		st.Close()
		if ferr := o.endFunction(err); ferr != nil {
			reportServerError(o.ctx, ferr)
		}
		o.endRequest(err)
	}
	for {
		res, ev := st.NextIdle(idle)
		switch ev {
		case exec.EventResult:
			if sink.next(res) != nil {
				stop(nil)
				return
			}
		case exec.EventIdle:
			if ka.keepAlive() != nil {
				stop(nil)
				return
			}
		case exec.EventDone:
			st.Close()
			if ferr := o.endFunction(nil); ferr != nil {
				_ = sink.fail(o.presentErr(ferr))
				o.endRequest(ferr)
				return
			}
			_ = sink.complete()
			o.endRequest(nil)
			return
		case exec.EventFailed:
			st.Close()
			if ferr := o.endFunction(st.Err()); ferr != nil {
				reportServerError(o.ctx, ferr)
			}
			_ = sink.fail(res.Errors)
			o.endRequest(st.Err())
			return
		case exec.EventCanceled:
			stop(nil)
			return
		}
		if timer != nil {
			timer.Reset(every)
		}
	}
}
