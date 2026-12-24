package exec

import (
	"context"
	"iter"
	"net/http"
	"reflect"
	"sync"
	"time"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
)

// The execution of subscriptions (docs/design/graphql.md 8.4.9). A streaming
// transport calls [Engine.Start] and reads the results from the [Stream]:
//
//   - the subscribe function of the root field runs once, like a resolver (arguments,
//     dependencies, a slot of the scheduler); an error there is a request error;
//   - the event iterator it returns runs in a producer goroutine that the Stream owns,
//     which hands each event over a channel of capacity one, so the source is at most
//     one event ahead of the reader (back pressure);
//   - Next executes the selection set of the field on each event, with a scheduler of
//     its own (so a DataLoader batches the resolvers of one event) and returns one
//     [Response];
//   - cancelling the context, or Close, stops the producer and Close waits for it.

// Streamer is implemented by the Resolver of a subscription root field: it starts the
// stream of events. The iterator yields the events and, as its last item, may yield
// an error, which ends the stream.
type Streamer interface {
	Stream(ctx context.Context, in any) (iter.Seq2[any, error], error)
}

// StreamEvent says what [Stream.Next] returned.
type StreamEvent int

// The events of a stream.
const (
	// EventResult: the response holds the result of one event of the source (or the
	// result of a query or a mutation).
	EventResult StreamEvent = iota
	// EventDone: the stream has ended.
	EventDone
	// EventFailed: the source failed. The response holds the error (without data);
	// [Stream.Err] is the cause. The stream has ended.
	EventFailed
	// EventCanceled: the context of the stream ended. Nothing more is to be sent.
	EventCanceled
	// EventIdle: the idle channel of [Stream.NextIdle] fired.
	EventIdle
)

// Stream is a started operation of a streaming transport. A query or a mutation is
// executed by Start and is a stream of one result. A Stream is used by one goroutine
// at a time (the owner of the operation), except that cancelling its context is safe
// from anywhere.
type Stream struct {
	e   *Engine
	typ string

	// single is the result of a query or a mutation, until it was read.
	single     *Response
	singleDone bool

	// a subscription
	pr     *prepared
	g      *fieldGroup
	c      *collected
	fp     *path
	memo   *collectMemo
	bctx   context.Context // the context of the stream and of the executions of the events
	cancel context.CancelFunc
	items  chan streamItem
	done   chan struct{} // closed when the producer has returned

	closeOnce sync.Once
	finished  bool
	err       error

	// tr follows the operation (trace.go); Close finishes it, once. name is the name of
	// the operation.
	tr   Tracer
	name string
}

type streamItem struct {
	v     any
	err   error
	abort bool // the source panicked with http.ErrAbortHandler
}

// OperationType is "query", "mutation" or "subscription".
func (s *Stream) OperationType() string { return s.typ }

// Err is the error that ended the stream with [EventFailed].
func (s *Stream) Err() error { return s.err }

// Start begins the operation of req for a streaming transport: it is [Engine.Execute]
// for a query or a mutation (the result is read with Next) and starts the source of a
// subscription. A request error (a malformed or invalid request, an error of the
// subscribe function, an argument that does not validate) is returned as the
// response, without a stream. The caller must Close a stream.
//
// ctx is the context of the operation: ending it stops the stream, and the resolvers
// of the events and the subscribe function see it. It carries the dependency session
// of the operation.
func (e *Engine) Start(ctx context.Context, req Request) (*Stream, *Response) {
	tr := TracerFrom(ctx)
	if tr == nil {
		return e.start(ctx, req)
	}
	// One operation, one span: it ends with the stream (Close), whatever the events.
	ctx = tr.Start(ctx, req.Query)
	st, resp := e.startTraced(ctx, tr, req)
	if st == nil { // a request error: there is no stream to close
		if !resp.told {
			tr.RequestFailed(ctx, resp.Errors)
		}
		tr.Finish(resp.OperationType, resp.OperationName)
		return nil, resp
	}
	st.tr = tr
	return st, nil
}

// startTraced is start with the finish of the operation guaranteed when the start
// panics (a panic of http.ErrAbortHandler goes on).
func (e *Engine) startTraced(ctx context.Context, tr Tracer, req Request) (st *Stream, resp *Response) {
	done := false
	defer func() {
		if !done {
			tr.Finish("", "")
		}
	}()
	pr, resp := e.prepare(ctx, req, true)
	switch {
	case resp != nil:
	case pr.p.op.Operation != ast.Subscription:
		st = &Stream{e: e, typ: pr.opType, name: pr.name(), single: e.run(ctx, pr)}
	default:
		st, resp = e.subscribe(ctx, pr)
	}
	done = true
	return st, resp
}

func (e *Engine) start(ctx context.Context, req Request) (*Stream, *Response) {
	pr, resp := e.prepare(ctx, req, true)
	if resp != nil {
		return nil, resp
	}
	if pr.p.op.Operation != ast.Subscription {
		return &Stream{e: e, typ: pr.opType, name: pr.name(), single: e.run(ctx, pr)}, nil
	}
	return e.subscribe(ctx, pr)
}

// PresentError turns err into the error that a client is sent for it (the presenter,
// then the default mapping), without a position.
func (e *Engine) PresentError(ctx context.Context, err error) *ResponseError {
	pe := e.present(ctx, err)
	return &ResponseError{Message: pe.Message, Extensions: pe.Extensions}
}

func (e *Engine) subscribe(ctx context.Context, pr *prepared) (*Stream, *Response) {
	bctx, cancel := context.WithCancel(ctx)
	x := &execution{eng: e, doc: pr.d, plan: pr.p, vars: pr.vars, memo: pr.d.memo, sched: newScheduler(e.maxPar)}
	if x.memo == nil {
		x.memo = newCollectMemo()
	}
	x.sched.running = 1 // the caller's own task
	x.ftr = fieldTracer(TracerFrom(ctx))
	fail := func(errs ...*ResponseError) (*Stream, *Response) {
		cancel()
		return nil, &Response{Errors: errs, OperationType: pr.opType, OperationName: pr.name()}
	}
	c := x.collectRoot()
	if len(c.groups) != 1 {
		return fail(requestError(CodeValidationFailed, "A subscription must select exactly one top level field."))
	}
	g := c.groups[0]
	if g.typename || g.fi == nil || g.fi.res == nil {
		return fail(requestError(CodeValidationFailed, "A subscription must select a subscription field."))
	}
	sr, ok := g.fi.res.(Streamer)
	if !ok {
		return fail(requestError(CodeInternal, "The field %s has no subscribe function.", g.fi.coord))
	}
	fp := (*path)(nil).field(g.key)

	seq, err := x.openSource(context.WithValue(bctx, keySched, x.sched), bctx, g, fp, sr)
	if x.abort != nil {
		cancel()
		panic(x.abort)
	}
	if err != nil {
		st, resp := fail(x.fieldError(bctx, g, fp, err))
		resp.told = true // the tracer was told about the error of the field
		return st, resp
	}

	s := &Stream{
		e: e, typ: pr.opType, name: pr.name(), pr: pr, g: g, c: c, fp: fp, memo: x.memo,
		bctx: bctx, cancel: cancel,
		items: make(chan streamItem, 1), done: make(chan struct{}),
	}
	go s.produce(seq)
	return s, nil
}

// openSource runs the subscribe function of the field like a resolver: arguments,
// a slot of the scheduler, the dependencies, the call. sctx is the context for the
// work of the executor (it carries the scheduler of this call); base is the one that
// the event iterator is given, which outlives the call and so must not carry the task.
func (x *execution) openSource(sctx, base context.Context, g *fieldGroup, p *path, sr Streamer) (seq iter.Seq2[any, error], err error) {
	if err := sctx.Err(); err != nil {
		return nil, err
	}
	pc, err := x.prepareCall(sctx, g, &objVal{}, p)
	if err != nil {
		return nil, err
	}
	defer pc.task.release()
	ictx := context.WithValue(base, keyField, &fieldCtx{info: pc.info})
	return x.safeStream(ictx, sr, pc.in)
}

func (x *execution) safeStream(ctx context.Context, sr Streamer, in any) (seq iter.Seq2[any, error], err error) {
	defer func() {
		if rec := recover(); rec != nil {
			seq, err = nil, x.panicError(rec)
		}
	}()
	return sr.Stream(ctx, in)
}

// produce runs the event iterator and hands each item over the channel until the
// source ends, fails, panics or the stream is cancelled. It closes the channel and
// done on return.
func (s *Stream) produce(seq iter.Seq2[any, error]) {
	defer close(s.done)
	defer close(s.items)
	send := func(it streamItem) bool {
		select {
		case <-s.bctx.Done():
			return false
		default:
		}
		select {
		case s.items <- it:
			return true
		case <-s.bctx.Done():
			return false
		}
	}
	defer func() {
		if rec := recover(); rec != nil {
			// NewPanicError captures the stack, so it must run here.
			if rec == http.ErrAbortHandler {
				send(streamItem{abort: true})
				return
			}
			send(streamItem{err: srverr.NewPanicError(rec)})
		}
	}()
	for v, err := range seq {
		if !send(streamItem{v: v, err: err}) {
			return
		}
		if err != nil {
			return
		}
	}
}

// Next waits for the next result of the stream; see [Stream.NextIdle].
func (s *Stream) Next() (*Response, StreamEvent) { return s.NextIdle(nil) }

// NextIdle is Next that gives up with [EventIdle] when idle fires first (a transport
// sends a keep-alive then). It returns:
//
//   - the result of one event with [EventResult]; for a query or a mutation, its
//     only result;
//   - nil with [EventDone] once the source has ended (and for ever after);
//   - the error of a failed source, without data, with [EventFailed], once;
//   - nil with [EventCanceled] when the context of the operation ended.
//
// A panic of http.ErrAbortHandler in the source or in a resolver is raised again here.
func (s *Stream) NextIdle(idle <-chan time.Time) (*Response, StreamEvent) {
	if s.pr == nil { // a query or a mutation
		if s.singleDone {
			return nil, EventDone
		}
		s.singleDone = true
		return s.single, EventResult
	}
	if s.finished {
		return nil, EventDone
	}
	if s.bctx.Err() != nil {
		s.finished = true
		return nil, EventCanceled
	}
	select {
	case it, ok := <-s.items:
		if !ok {
			s.finished = true
			if s.bctx.Err() != nil {
				return nil, EventCanceled
			}
			return nil, EventDone
		}
		switch {
		case it.abort:
			s.finished = true
			panic(http.ErrAbortHandler)
		case it.err != nil:
			s.finished = true
			s.err = it.err
			return s.failure(it.err), EventFailed
		}
		return s.event(it.v), EventResult
	case <-s.bctx.Done():
		s.finished = true
		return nil, EventCanceled
	case <-idle:
		return nil, EventIdle
	}
}

// failure is the response for the error that ended the source.
func (s *Stream) failure(err error) *Response {
	x := s.execution()
	return &Response{Errors: []*ResponseError{x.fieldError(s.bctx, s.g, s.fp, err)}, OperationType: s.typ}
}

func (s *Stream) execution() *execution {
	x := &execution{eng: s.e, doc: s.pr.d, plan: s.pr.p, vars: s.pr.vars, memo: s.memo, sched: newScheduler(s.e.maxPar)}
	x.sched.running = 1 // the caller's own task
	x.ftr = fieldTracer(s.tr)
	return x
}

// event executes the selection set of the subscription field on one event of the
// source: the value is the value of the field, and the result is the response for it.
func (s *Stream) event(v any) (resp *Response) {
	x := s.execution()
	fi := s.g.fi
	root := &node{kind: objN, keys: s.c.keys, kids: make([]node, 1)}
	defer func() {
		rec := recover()
		if rec == nil {
			return
		}
		if rec == http.ErrAbortHandler {
			panic(rec)
		}
		// Not a resolver (those are caught where they run): the completion of a value.
		out := &node{}
		err := x.panicError(rec)
		x.failField(s.bctx, out, s.g, s.fp, err)
		resp = &Response{OperationType: s.typ, HasData: true, Data: []byte("null"), Errors: []*ResponseError{out.err}}
	}()
	ctx := context.WithValue(s.bctx, keySched, x.sched)
	x.complete(ctx, fi.typ, s.g, reflect.ValueOf(v), s.fp, &root.kids[0])
	if x.abort != nil {
		panic(x.abort)
	}
	if root.kids[0].isNull() && fi.typ.nonNull {
		root.nullify()
	}
	return &Response{OperationType: s.typ, HasData: true, Data: root.appendJSON(nil), Errors: root.collectErrors(nil)}
}

// Close ends the stream: it cancels the context of the stream and waits for the
// producer goroutine to return (the event iterator is expected to stop when its context
// ends or its yield returns false). It is idempotent. After Close, Next does not
// return another result.
func (s *Stream) Close() {
	s.closeOnce.Do(func() {
		if s.tr != nil {
			defer s.tr.Finish(s.typ, s.name)
		}
		if s.pr == nil {
			return
		}
		s.finished = true
		s.cancel()
		<-s.done
	})
}
