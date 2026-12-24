package graphql

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/graphql/internal/exec"
	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// The graphql-transport-ws server (docs/design/graphql.md 8.6.5). One WebSocket route
// serves a connection:
//
//   - the handler's goroutine reads the messages and starts the operations;
//   - one goroutine writes (the writer): everything that is sent goes through a channel
//     of capacity 16, so the writes are serial and a slow client slows the operations
//     down (they wait for room, with their context);
//   - one goroutine for each running operation (wsConn.ops), which runs the source of a
//     subscription itself in one more (the executor's Stream);
//   - the handler returns only after it has cancelled the operations and waited for all
//     of them, and for the writer.

// wsProtocol is the subprotocol of graphql-ws.
const wsProtocol = "graphql-transport-ws"

// wsQueue is the capacity of the queue of the messages to send.
const wsQueue = 16

// wsCloseWait bounds the end of a connection: the queueing of the close frame and the wait
// for the writer (the closing handshake of a client that does not answer, a client that
// reads nothing). After it the connection is dropped.
const wsCloseWait = 5 * time.Second

// wsWriteTimeout is the default time that one write to a client may take.
const wsWriteTimeout = 30 * time.Second

// The values that SafeLimits sets for a WebSocket connection.
const (
	safeMaxOperations = 32
	safeWSMaxMessage  = 1 << 20
)

// closeInternalError is the close code of a connection that ends because of a panic
// (RFC 6455 section 7.4.1).
const closeInternalError = 1011

type initPayloadKey struct{}

// InitPayloadFromContext returns the payload of the connection_init message of the
// WebSocket connection that the operation of ctx runs on (graphql-ws: connectionParams;
// Strawberry: info.context["connection_params"]), as encoding/json values, or nil
// when the operation does not run on a WebSocket or the client sent none. The context
// of every resolver and every provider of a WebSocket operation carries it; the
// [OnConnect] callback is the place to check it once per connection. The map is shared
// by all the operations of the connection, which run at the same time: treat it as read
// only.
func InitPayloadFromContext(ctx context.Context) map[string]any {
	m, _ := ctx.Value(initPayloadKey{}).(map[string]any)
	return m
}

// wsOut is one item of the queue of the writer: a text message, or the close frame that
// ends the connection.
type wsOut struct {
	data   []byte
	op     *wsOp // the operation that sent it, nil for a message of the connection
	close  bool
	code   int
	reason string
}

// stale reports that the message belongs to an operation that the client has completed
// since it was queued: the writer drops it, so that nothing of the old operation is
// written after the complete (and after a new operation with the same id started).
func (m wsOut) stale() bool { return m.op != nil && m.op.canceled.Load() }

// wsOp is a running operation of a connection.
type wsOp struct {
	id     string
	cancel context.CancelFunc
	// canceled is set by the receive loop when the client completes the operation, before
	// it reads the next message.
	canceled atomic.Bool
}

// wsConn is one connection.
type wsConn struct {
	m      *mount
	ws     *fastapi.WebSocket
	ctx    context.Context // ends when the connection is torn down
	cancel context.CancelFunc

	out        chan wsOut
	writerDone chan struct{}

	// state of the receive loop (its goroutine only)
	initSeen bool
	acked    bool
	base     context.Context // the context of the operations: ctx with the init payload

	mu  sync.Mutex
	ops map[string]*wsOp
	wg  sync.WaitGroup

	panicVal atomic.Pointer[any] // a panic of an operation, raised again by the handler
}

// serveWebSocket is the handler of the WebSocket route (Strawberry: handle_websocket).
func (m *mount) serveWebSocket(ctx context.Context, ws *fastapi.WebSocket, _ struct{}) error {
	// The Origin is checked by Accept, before the handshake is answered, in both cases below:
	// a page of another site gets a 403 and no connection (cross-site WebSocket hijacking).
	cfg := fastapi.AcceptConfig(m.webSocketConfig())
	if !slices.Contains(ws.Subprotocols(), wsProtocol) {
		// graphql-ws: accept, then close with 4406, so that the client gets a close code
		// it can read (a refused handshake is only an HTTP error to a browser).
		if err := ws.Accept(ctx, cfg); err != nil {
			return nil
		}
		_ = ws.Close(ctx, closeSubprotocol, "Subprotocol not acceptable")
		return nil
	}
	if err := ws.Accept(ctx, fastapi.AcceptSubprotocol(wsProtocol), cfg); err != nil {
		return nil // the handshake was refused, and the response is written
	}

	cctx, cancel := context.WithCancel(ctx)
	c := &wsConn{
		m: m, ws: ws, ctx: cctx, cancel: cancel,
		out: make(chan wsOut, wsQueue), writerDone: make(chan struct{}),
		ops: map[string]*wsOp{}, base: cctx,
	}
	go c.writer()
	ended := false
	defer func() {
		if !ended { // the loop panicked (an OnConnect callback, say): end the operations and the writer
			c.shutdown(closeInternalError, internalErrorReason)
		}
	}()
	code, reason := c.loop()
	ended = true
	p := c.panicVal.Load()
	if p != nil && code == 0 {
		code, reason = closeInternalError, internalErrorReason // an operation panicked
	}
	c.shutdown(code, reason)
	if p != nil {
		panic(*p)
	}
	return nil
}

const internalErrorReason = "Internal Server Error"

// webSocketConfig is what the handshake is configured with: the check of the Origin and
// the limit on a message.
func (m *mount) webSocketConfig() fastapi.WebSocketConfig {
	check := m.cfg.checkOrigin
	if check == nil {
		check = sameOrigin
	}
	return fastapi.WebSocketConfig{
		MaxMessageSize: m.cfg.wsMaxMessage,
		CheckOrigin:    func(r *http.Request) bool { return check(r.Header.Get("Origin"), r) },
	}
}

// sameOrigin is the default check of the Origin of a handshake: no Origin header (a client
// that is not a browser) or the host (and port) of the request.
func sameOrigin(origin string, r *http.Request) bool {
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false // "null" (a sandboxed page) and what is not an origin
	}
	return strings.EqualFold(u.Host, r.Host)
}

// allowedOrigins is the check of WebSocketAllowedOrigins: the same origin, or one of the
// listed ones ("*": all).
func allowedOrigins(list []string) func(string, *http.Request) bool {
	all := false
	set := make(map[string]struct{}, len(list))
	for _, o := range list {
		o = strings.ToLower(strings.TrimRight(strings.TrimSpace(o), "/"))
		if o == "*" {
			all = true
		}
		set[o] = struct{}{}
	}
	return func(origin string, r *http.Request) bool {
		if all || sameOrigin(origin, r) {
			return true
		}
		_, ok := set[strings.ToLower(origin)]
		return ok
	}
}

// ---- writing --------------------------------------------------------------------

// send queues one message of op (nil: of the connection); it gives up when ctx or the
// connection ends, or when the client completed op. A select picks at random among the
// ready cases, so the ends are looked at first: nothing is queued for an operation that
// is already cancelled. (An operation that is cancelled after this check may still queue
// one message; the writer drops it, see wsOut.stale.)
func (c *wsConn) send(ctx context.Context, op *wsOp, data []byte) error {
	if op != nil && op.canceled.Load() {
		return context.Canceled
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := c.ctx.Err(); err != nil {
		return err
	}
	select {
	case c.out <- wsOut{data: data, op: op}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-c.ctx.Done():
		return c.ctx.Err()
	}
}

// writer is the only goroutine that writes. It ends when the queue is closed (shutdown),
// after it wrote what was queued. When a write fails it cancels the connection and
// discards the rest, so that nobody waits for room.
func (c *wsConn) writer() {
	defer close(c.writerDone)
	// The writes must outlive the cancellation of the connection (the last messages and the
	// close frame are written after it); an unresponsive client is cut off by shutdown.
	wctx := context.WithoutCancel(c.ctx)
	// withLimit is the context of one write: a client that does not read must not hold the
	// writer for ever (the queue behind it would be full, and so would everything that
	// waits for room).
	withLimit := func() (context.Context, context.CancelFunc) {
		if d := c.m.cfg.writeTimeout; d > 0 {
			return context.WithTimeout(wctx, d)
		}
		return wctx, func() {}
	}
	failed := false
	for m := range c.out {
		if failed || m.stale() {
			continue
		}
		wc, done := withLimit()
		if m.close {
			_ = c.ws.Close(wc, m.code, m.reason)
			done()
			failed = true
			continue
		}
		err := c.ws.SendText(wc, string(m.data))
		done()
		if err != nil {
			failed = true
			c.cancel()
		}
	}
}

// shutdown ends the connection: it cancels the operations, waits for them, queues the
// close frame of a protocol violation (0: the client went away), and waits for the
// writer. What follows the operations has the time of closeWait at most, whatever the
// client does: a client that reads nothing leaves the writer stuck on a write and the queue
// full, so even the queueing of the close frame can wait; when the time is over the
// connection is dropped, which fails the write, and the writer then discards what is queued.
func (c *wsConn) shutdown(code int, reason string) {
	c.cancel()
	c.wg.Wait()
	drop := time.AfterFunc(c.m.cfg.closeWait, c.ws.Abort) // Abort is idempotent
	defer drop.Stop()
	if code != 0 {
		c.out <- wsOut{close: true, code: code, reason: closeReasonOf(reason)}
	}
	close(c.out)
	<-c.writerDone
}

// ---- reading --------------------------------------------------------------------

// loop reads the messages until the client goes away (0) or breaks the protocol (the
// close code and reason).
func (c *wsConn) loop() (int, string) {
	rctx := c.ctx
	stop := func() {}
	if d := c.m.cfg.initTimeout; d > 0 {
		rctx, stop = context.WithTimeout(c.ctx, d)
	}
	defer stop()
	for {
		data, _, err := c.ws.ReceiveMessage(rctx)
		if err != nil {
			if !c.acked && c.ctx.Err() == nil && rctx.Err() != nil {
				return closeInitTimeout, "Connection initialisation timeout"
			}
			return 0, ""
		}
		msg, v := parseWSMessage(data)
		if v != nil {
			return v.code, v.reason
		}
		if v := c.handle(msg); v != nil {
			return v.code, v.reason
		}
		if c.acked && rctx != c.ctx {
			stop() // the time to initialise is over; stop is idempotent, and called again on return
			rctx = c.ctx
		}
	}
}

// handle acts on one message.
func (c *wsConn) handle(msg wsClientMsg) *wsViolation {
	switch msg.typ {
	case msgConnectionInit:
		return c.connectionInit(msg)
	case msgPing:
		return c.sendOrStop(appendServerMsg(nil, "", msgPong, nil))
	case msgPong:
		return nil
	case msgSubscribe:
		if !c.acked {
			return &wsViolation{closeUnauthorized, "Unauthorized"}
		}
		return c.subscribe(msg)
	case msgComplete:
		c.mu.Lock()
		op := c.ops[msg.id]
		delete(c.ops, msg.id)
		c.mu.Unlock()
		if op != nil {
			op.canceled.Store(true) // before anything that follows on this goroutine, a subscribe with the same id included
			op.cancel()             // the operation sends nothing more; an unknown id is ignored
		}
	}
	return nil
}

// sendOrStop queues a message from the reading goroutine; a connection that is going away
// has nothing more to read.
func (c *wsConn) sendOrStop(data []byte) *wsViolation {
	if err := c.send(c.ctx, nil, data); err != nil {
		return &wsViolation{} // code 0: the loop ends as when the client goes away
	}
	return nil
}

func (c *wsConn) connectionInit(msg wsClientMsg) *wsViolation {
	if c.initSeen {
		return &wsViolation{closeTooManyInitialises, "Too many initialisation requests"}
	}
	c.initSeen = true
	payload := plainObject(msg.payload)
	var ack map[string]any
	if fn := c.m.cfg.onConnect; fn != nil {
		a, err := fn(context.WithValue(c.ctx, initPayloadKey{}, payload), c.ws, payload)
		if err != nil {
			slog.WarnContext(c.ctx, "graphql: OnConnect refused a WebSocket connection", "error", err)
			return &wsViolation{closeForbidden, "Forbidden"}
		}
		ack = a
	}
	var body []byte
	if len(ack) > 0 {
		b, err := jsonx.Marshal(ack)
		if err != nil {
			return &wsViolation{closeForbidden, "Forbidden"}
		}
		body = b
	}
	c.base = context.WithValue(c.ctx, initPayloadKey{}, payload)
	c.acked = true
	return c.sendOrStop(appendServerMsg(nil, "", msgConnectionAck, body))
}

// subscribe starts the operation of a subscribe message.
func (c *wsConn) subscribe(msg wsClientMsg) *wsViolation {
	c.mu.Lock()
	if _, exists := c.ops[msg.id]; exists {
		c.mu.Unlock()
		return &wsViolation{closeSubscriberExists, closeReasonOf(fmt.Sprintf("Subscriber for %s already exists", msg.id))}
	}
	if n := c.m.cfg.maxOps; n > 0 && len(c.ops) >= n {
		c.mu.Unlock()
		return c.sendErrors(msg.id, []*exec.ResponseError{{
			Message:    fmt.Sprintf("Too many operations on this connection (the maximum is %d)", n),
			Extensions: map[string]any{"code": "TOO_MANY_OPERATIONS"},
		}})
	}
	c.mu.Unlock()

	p := msg.params
	if resp, herr := c.m.resolveQuery(c.ctx, &p); herr != nil {
		return c.sendErrors(msg.id, []*exec.ResponseError{{Message: herr.msg, Extensions: map[string]any{"code": exec.CodeBadRequest}}})
	} else if resp != nil {
		return c.sendErrors(msg.id, resp.Errors)
	}

	octx, cancel := context.WithCancel(c.base)
	// The session is opened here, one operation after the other on this goroutine: opening
	// it reads the lazily built parts of the connection, which the running operations then
	// only read.
	so, err := c.m.b.openStream(octx, c.ws)
	if err != nil {
		cancel()
		return c.sendErrors(msg.id, []*exec.ResponseError{{Message: "Internal Server Error", Extensions: map[string]any{"code": exec.CodeInternal}}})
	}
	op := &wsOp{id: msg.id, cancel: cancel}
	c.mu.Lock()
	c.ops[msg.id] = op
	c.mu.Unlock()

	req := c.m.execRequest(p, false)
	c.wg.Go(func() {
		defer cancel()
		defer func() {
			if r := recover(); r != nil {
				c.panicVal.CompareAndSwap(nil, &r)
				c.cancel() // the connection ends; the handler raises the panic again
			}
		}()
		defer c.release(op)
		so.run(req, &wsSink{c: c, op: op, ctx: octx})
	})
	return nil
}

// sendErrors sends the error message of an operation that was not started.
func (c *wsConn) sendErrors(id string, errs []*exec.ResponseError) *wsViolation {
	return c.sendOrStop(appendServerMsg(nil, id, msgError, appendErrors(nil, errs)))
}

// release forgets op (if the client's complete did not already).
func (c *wsConn) release(op *wsOp) {
	c.mu.Lock()
	if c.ops[op.id] == op {
		delete(c.ops, op.id)
	}
	c.mu.Unlock()
}

// appendErrors appends the JSON list of errors.
func appendErrors(dst []byte, errs []*exec.ResponseError) []byte {
	dst = append(dst, '[')
	for i, e := range errs {
		if i > 0 {
			dst = append(dst, ',')
		}
		dst = e.AppendJSON(dst)
	}
	return append(dst, ']')
}

// ---- the sink of an operation ---------------------------------------------------

// wsSink writes the results of one operation as next, error and complete messages.
type wsSink struct {
	c   *wsConn
	op  *wsOp
	ctx context.Context
}

func (s *wsSink) next(resp *exec.Response) error {
	return s.c.send(s.ctx, s.op, appendServerMsg(nil, s.op.id, msgNext, resp.AppendJSON(nil)))
}

// fail sends the error message, after which the id is free to be used again, and nothing
// more is sent for the operation (the protocol sends no complete after an error).
func (s *wsSink) fail(errs []*exec.ResponseError) error {
	s.c.release(s.op)
	return s.c.send(s.ctx, s.op, appendServerMsg(nil, s.op.id, msgError, appendErrors(nil, errs)))
}

// complete frees the id before the message is sent: a client that reacts to complete by
// subscribing again with the same id must not find it in use.
func (s *wsSink) complete() error {
	s.c.release(s.op)
	return s.c.send(s.ctx, s.op, appendServerMsg(nil, s.op.id, msgComplete, nil))
}
