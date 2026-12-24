package wsproto

import (
	"bufio"
	"context"
	cryptorand "crypto/rand"
	"errors"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"sync"
	"time"
	"unicode/utf8"
)

// Defaults for zero Options fields.
const (
	// DefaultMaxMessageSize is uvicorn's ws_max_size default (16 MiB).
	DefaultMaxMessageSize int64 = 16 * 1024 * 1024
	// DefaultCloseTimeout is how long Close waits for the peer's close
	// frame (uvicorn's close_timeout).
	DefaultCloseTimeout = 10 * time.Second
	// DefaultMaxQueue is the number of complete messages the reader may
	// hold ahead of ReadMessage before it pauses.
	DefaultMaxQueue = 1
)

// MessageType is the type of a data message.
type MessageType uint8

// Message types.
const (
	MessageText   MessageType = MessageType(OpText)
	MessageBinary MessageType = MessageType(OpBinary)
)

// String returns "text", "binary" or "invalid".
func (t MessageType) String() string {
	switch t {
	case MessageText:
		return "text"
	case MessageBinary:
		return "binary"
	}
	return "invalid"
}

// Role selects which side of the protocol a Conn plays. Servers expect
// masked frames and send unmasked ones; clients do the opposite.
type Role uint8

// Roles.
const (
	RoleServer Role = iota
	RoleClient
)

// Extension is the hook for RFC 7692 style per-message extensions
// (permessage-deflate). Decode is called by the reader goroutine and Encode by
// writers, so implementations must be safe for concurrent use.
//
// Encode runs with the Conn's write lock held. That serializes the calls and
// keeps them in wire order, which extensions with context takeover rely on,
// but it also means that a slow Encode (compressing a large message) delays
// every other writer, pongs and the close frame until it returns.
//
// An Extension that also implements io.Closer is closed once, when the
// transport of its Conn is closed, so that it can return pooled buffers. It may
// then be called concurrently with Encode or Decode and must cope with that;
// after Close, Encode and Decode return ErrClosed.
type Extension interface {
	// RSVMask returns the RSV bits (rsv1 = 0x40, rsv2 = 0x20, rsv3 = 0x10)
	// the extension may set on the first frame of a data message.
	RSVMask() byte
	// Decode transforms a received data message whose first frame carried
	// the RSV bits rsv (never 0 here). Decoded output larger than maxSize
	// (when maxSize >= 0) must fail with ErrMessageTooBig, and should stop
	// producing output as soon as the limit is crossed. Messages are decoded
	// one at a time in wire order. Text messages are UTF-8 validated by the
	// Conn after Decode.
	//
	// Errors: a *CloseError is used as the failure of the connection;
	// ErrMessageTooBig fails it with 1009; ErrClosed means the extension was
	// closed because the connection is already ending, so the Conn silently
	// drops the message and keeps the error that ended the connection (it does
	// not fail it with 1002); any other error fails it with 1002.
	Decode(rsv byte, data []byte, maxSize int64) ([]byte, error)
	// Encode transforms an outgoing data message and returns the RSV bits to
	// set on its frame. It is called with the write lock held (see above), and
	// the payload only has to stay valid until the next call. An error other
	// than ErrClosed fails the connection, because the extension state is then
	// unknown.
	//
	// If the caller's context ends while Encode runs, the Conn does not send
	// the frame. It then keeps the connection only when it knows that Encode
	// did not change any state that the peer depends on (see WriteMessage);
	// extensions it does not know are assumed to have changed state.
	Encode(op Opcode, data []byte) (payload []byte, rsv byte, err error)
}

// stateTracker is implemented by extensions that can tell whether an Encode
// call that returned rsv changed state shared with the peer (a compression
// context). The Conn uses it to decide whether a write that was abandoned
// after Encode leaves the connection usable.
type stateTracker interface {
	keepsState(rsv byte) bool
}

// Options configures [Upgrade] and [NewConn]. The zero value is usable.
type Options struct {
	// MaxMessageSize limits the size of a received message (after
	// decompression). 0 selects DefaultMaxMessageSize, a negative value
	// disables the limit. Exceeding it fails the connection with 1009.
	MaxMessageSize int64
	// MaxQueue is the number of complete messages buffered ahead of
	// ReadMessage. 0 selects DefaultMaxQueue.
	MaxQueue int
	// PingInterval enables keepalive pings (uvicorn ws_ping_interval). The
	// zero value disables them.
	PingInterval time.Duration
	// PingTimeout is how long to wait for the matching pong before failing
	// the connection with 1011 "keepalive ping timeout" (uvicorn
	// ws_ping_timeout). Zero means pings are sent but never time out.
	PingTimeout time.Duration
	// CloseTimeout is how long Close waits for the peer's close frame, and
	// the write deadline for control frames. 0 selects DefaultCloseTimeout.
	CloseTimeout time.Duration
	// Extension is the negotiated extension used by NewConn. Upgrade
	// overwrites it with the result of Negotiate.
	Extension Extension

	// The remaining fields are only used by Upgrade.

	// Subprotocol is the subprotocol to select; it must have been offered
	// by the client (see Subprotocols). Empty selects none.
	Subprotocol string
	// Header holds extra headers for the 101 response (uvicorn default
	// headers, headers given to websocket.accept). Handshake headers
	// cannot be overridden.
	Header http.Header
	// CheckOrigin, when set, decides whether the handshake is allowed (403
	// otherwise). nil allows every origin, like uvicorn and Starlette.
	CheckOrigin func(r *http.Request) bool
	// Negotiate is called with the values of the client's
	// Sec-WebSocket-Extensions headers. It returns the extension to use and
	// the header value for the response, or a nil Extension to decline.
	// [DeflateNegotiator] provides permessage-deflate.
	Negotiate func(offers []string) (ext Extension, header string, err error)
}

type message struct {
	typ  MessageType
	data []byte
}

// Conn is a WebSocket connection. See the package documentation for the
// concurrency rules.
type Conn struct {
	nc   net.Conn
	role Role
	opts Options
	ext  Extension
	dec  *decoder

	maxSize      int64
	closeTimeout time.Duration

	wsem chan struct{} // write lock (cap 1) so waiting can honour contexts
	msgs chan message  // reader -> ReadMessage; closed when the reader exits

	ctx    context.Context // cancelled when the transport is closed
	cancel context.CancelFunc
	done   chan struct{} // closed when the transport is closed

	closing    chan struct{} // closed when a close frame is queued for sending
	peerClosed chan struct{} // closed when the peer's close frame (or EOF) was seen
	peerOnce   sync.Once
	msgsOnce   sync.Once
	netOnce    sync.Once

	mu        sync.Mutex // guards the fields below
	closeSent bool
	readErr   error // first terminal error
	pongs     map[string]chan struct{}
}

// NewConn wraps an established connection whose handshake is complete. br
// holds bytes already read from nc (it may be nil; otherwise its buffer must be at least 16 bytes). It starts the reader
// goroutine, and the keepalive goroutine when opts.PingInterval is set; both
// stop when the connection is closed.
func NewConn(nc net.Conn, br *bufio.Reader, role Role, opts Options) *Conn {
	if br == nil {
		br = bufio.NewReader(nc)
	}
	c := &Conn{
		nc: nc, role: role, opts: opts, ext: opts.Extension,
		maxSize:      opts.MaxMessageSize,
		closeTimeout: opts.CloseTimeout,
		wsem:         make(chan struct{}, 1),
		done:         make(chan struct{}),
		closing:      make(chan struct{}),
		peerClosed:   make(chan struct{}),
		pongs:        make(map[string]chan struct{}),
	}
	if c.maxSize == 0 {
		c.maxSize = DefaultMaxMessageSize
	}
	if c.closeTimeout <= 0 {
		c.closeTimeout = DefaultCloseTimeout
	}
	queue := opts.MaxQueue
	if queue <= 0 {
		queue = DefaultMaxQueue
	}
	var mask byte
	if c.ext != nil {
		mask = c.ext.RSVMask()
	}
	c.msgs = make(chan message, queue)
	c.dec = newFrameDecoder(br, role == RoleServer, c.maxSize, mask)
	c.ctx, c.cancel = context.WithCancel(context.Background())
	go c.readLoop(br)
	if opts.PingInterval > 0 {
		go c.keepalive(opts.PingInterval, opts.PingTimeout)
	}
	return c
}

// Subprotocol returns the subprotocol selected in the handshake ("" if none).
func (c *Conn) Subprotocol() string { return c.opts.Subprotocol }

// ReadMessage returns the next complete data message. It is meant to be
// called by one goroutine at a time. Cancelling ctx returns ctx.Err() and
// leaves the connection intact. While MaxQueue messages are waiting, the
// reader is paused and pings/pongs are not processed (see the package
// documentation); keep calling ReadMessage.
//
// When the connection ends it returns a *CloseError after queued messages
// were delivered: the peer's status for a close handshake (by then the echo
// of the peer's close frame has been written and the transport is closed), 1006
// for a lost transport, or the local failure.
func (c *Conn) ReadMessage(ctx context.Context) (MessageType, []byte, error) {
	select {
	case m, ok := <-c.msgs:
		if !ok {
			return 0, nil, c.terminalErr()
		}
		return m.typ, m.data, nil
	case <-ctx.Done():
		return 0, nil, ctx.Err()
	}
}

func (c *Conn) terminalErr() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.readErr == nil {
		return &CloseError{Code: CloseAbnormal, Err: ErrClosed}
	}
	return c.readErr
}

// setReadErr records the first terminal error.
func (c *Conn) setReadErr(err error) {
	c.mu.Lock()
	if c.readErr == nil {
		c.readErr = err
	}
	c.mu.Unlock()
}

// WriteMessage sends a data message as a single frame. It is safe for
// concurrent use. The caller must ensure that text messages are valid UTF-8;
// the data is not validated. It returns ErrClosed once a close frame was sent or the
// connection is gone. If ctx ends before the frame is written (including
// while waiting for the write lock) nothing is sent, ctx's error is returned
// and the connection stays usable. If ctx ends while the frame is on the
// wire the connection is failed, because a partial frame cannot be completed.
//
// With an extension, the data is encoded (compressed) after the write lock was
// taken, so a large message delays other writers, pongs and the close frame
// until it is encoded; ctx is not consulted while that runs. If ctx ended in
// the meantime nothing is sent and ctx's error is returned. The connection
// then stays usable unless the encoding changed the compression context the
// peer must mirror (permessage-deflate with context takeover, for a message
// that was compressed); in that case the connection is failed, because the
// message cannot be sent any more and the contexts would diverge.
func (c *Conn) WriteMessage(ctx context.Context, typ MessageType, data []byte) error {
	if typ != MessageText && typ != MessageBinary {
		return errors.New("wsproto: invalid message type")
	}
	return c.writeFrame(ctx, 0, Opcode(typ), data, c.ext)
}

// Ping sends a ping and waits for the pong carrying the same payload
// (at most 125 bytes). The reader goroutine matches pongs, so Ping works
// while ReadMessage is idle.
func (c *Conn) Ping(ctx context.Context, payload []byte) error {
	_, err := c.ping(ctx, payload)
	return err
}

func (c *Conn) ping(ctx context.Context, payload []byte) (time.Duration, error) {
	if len(payload) > maxControlPayload {
		return 0, ErrControlTooLong
	}
	key := string(payload)
	ch := make(chan struct{})
	c.mu.Lock()
	if _, busy := c.pongs[key]; busy {
		c.mu.Unlock()
		return 0, ErrPingInFlight
	}
	c.pongs[key] = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pongs, key)
		c.mu.Unlock()
	}()
	start := time.Now()
	if err := c.writeFrame(ctx, 0, OpPing, payload, nil); err != nil {
		return 0, err
	}
	select {
	case <-ch:
		return time.Since(start), nil
	case <-ctx.Done():
		return 0, ctx.Err()
	case <-c.done:
		return 0, ErrClosed
	}
}

func (c *Conn) handlePong(payload []byte) {
	c.mu.Lock()
	ch, ok := c.pongs[string(payload)]
	if ok {
		delete(c.pongs, string(payload))
	}
	c.mu.Unlock()
	if ok {
		close(ch)
	}
}

// Close performs the closing handshake: it sends a close frame with the given
// status code and reason, then waits up to Options.CloseTimeout for the
// peer's close frame, and finally closes the transport. It returns
// ErrCloseTimeout if the peer did not answer in time (the transport is closed
// regardless) and nil if the connection is already gone. The reason must be
// valid UTF-8 (not validated) and at most 123 bytes. Close may be called
// more than once and concurrently; messages that arrive while waiting are
// discarded.
func (c *Conn) Close(code int, reason string) error {
	return c.CloseContext(context.Background(), code, reason)
}

// CloseContext is Close with a bound on the wait: the close frame is always sent (its
// write is bounded by Options.CloseTimeout only, also when ctx is done already), and when
// ctx ends while the peer's answer is awaited, the transport is closed and ctx's error is
// returned. The connection ends the same way it does when the wait times out.
func (c *Conn) CloseContext(ctx context.Context, code int, reason string) error {
	if !validCloseCode(code) {
		return ErrInvalidCloseCode
	}
	if len(reason) > maxControlPayload-2 {
		return ErrCloseReasonTooLong
	}
	if _, err := c.sendClose(code, reason); err != nil {
		// A transport that was closed under the write (the reader saw the peer's close
		// frame and ended the connection, or the peer hung up) is a connection that is
		// already gone, not a failure of this close. A write that timed out is.
		gone := false
		select {
		case <-c.done:
			gone = !errors.Is(err, os.ErrDeadlineExceeded) && !errors.Is(err, context.DeadlineExceeded)
		default:
		}
		c.closeNet()
		if gone || errors.Is(err, ErrClosed) {
			return nil
		}
		return err
	}
	t := time.NewTimer(c.closeTimeout)
	defer t.Stop()
	select {
	case <-c.peerClosed:
	case <-c.done:
	case <-t.C:
		c.setReadErr(&CloseError{Code: CloseAbnormal, Err: ErrCloseTimeout})
		c.closeNet()
		return ErrCloseTimeout
	case <-ctx.Done():
		c.setReadErr(&CloseError{Code: CloseAbnormal, Err: ctx.Err(), Local: true})
		c.closeNet()
		return ctx.Err()
	}
	c.closeNet()
	return nil
}

// CloseNow closes the transport immediately without a close handshake.
func (c *Conn) CloseNow() {
	c.setReadErr(&CloseError{Code: CloseAbnormal, Err: ErrClosed, Local: true})
	c.closeNet()
}

// closeNet closes the transport once and wakes everything waiting on it.
func (c *Conn) closeNet() {
	c.netOnce.Do(func() {
		// done first: a writer that fails because of the closing below finds it closed.
		close(c.done)
		c.cancel()
		c.nc.Close()
		if cl, ok := c.ext.(io.Closer); ok {
			cl.Close()
		}
	})
}

// fail sends a close frame with code (best effort) and drops the transport.
func (c *Conn) fail(code int, reason string) {
	c.setReadErr(&CloseError{Code: code, Reason: reason, Local: true})
	c.sendClose(code, reason)
	c.closeNet()
}

// sendClose queues the close frame at most once. sent is false when a close
// frame had already been sent.
func (c *Conn) sendClose(code int, reason string) (sent bool, err error) {
	c.mu.Lock()
	if c.closeSent {
		c.mu.Unlock()
		return false, nil
	}
	c.closeSent = true
	c.mu.Unlock()
	close(c.closing)
	var payload []byte
	if code != CloseNoStatus {
		payload = append([]byte{byte(code >> 8), byte(code)}, reason...)
	}
	return true, c.writeControl(OpClose, payload)
}

func (c *Conn) writeControl(op Opcode, payload []byte) error {
	ctx, cancel := context.WithTimeout(c.ctx, c.closeTimeout)
	defer cancel()
	return c.writeFrame(ctx, 0, op, payload, nil)
}

// writeFrame writes one frame under the write lock. Only the close frame may
// follow the sending of a close frame. When enc is not nil the payload is run
// through enc.Encode after the lock was taken and every check that can still
// abort the write has passed, so that a stateful extension (compression
// context) sees exactly the messages that reach the wire, in wire order.
func (c *Conn) writeFrame(ctx context.Context, rsv byte, op Opcode, payload []byte, enc Extension) error {
	select {
	case <-c.done:
		return ErrClosed
	default:
	}
	select {
	case c.wsem <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	case <-c.done:
		return ErrClosed
	}
	defer func() { <-c.wsem }()
	// A context that ended while waiting for the lock must not touch the
	// wire: nothing was written, so the connection stays usable.
	if err := ctx.Err(); err != nil {
		return err
	}
	if op != OpClose {
		select {
		case <-c.closing:
			return ErrClosed
		default:
		}
	}

	if enc != nil {
		var err error
		if payload, rsv, err = enc.Encode(op, payload); err != nil {
			if !errors.Is(err, ErrClosed) {
				// The extension state is unknown; nothing more can be sent.
				c.setReadErr(&CloseError{Code: CloseInternalError, Err: err, Local: true})
				c.closeNet()
			}
			return err
		}
		// Encoding can take long. If ctx ended meanwhile nothing has been
		// sent; the connection is only lost when the extension's state moved
		// on without the peer seeing the message.
		if err := ctx.Err(); err != nil {
			if st, ok := enc.(stateTracker); !ok || st.keepsState(rsv) {
				c.setReadErr(&CloseError{Code: CloseAbnormal, Err: err, Local: true})
				c.closeNet()
			}
			return err
		}
	}

	if dl, ok := ctx.Deadline(); ok {
		_ = c.nc.SetWriteDeadline(dl)
	} else {
		_ = c.nc.SetWriteDeadline(time.Time{})
	}
	if ctx.Done() != nil {
		fired := make(chan struct{})
		stop := context.AfterFunc(ctx, func() {
			defer close(fired)
			_ = c.nc.SetWriteDeadline(time.Unix(1, 0))
		})
		defer func() {
			if !stop() {
				<-fired
			}
		}()
	}

	var buf []byte
	var hdr [14]byte
	if c.role == RoleClient {
		var key [4]byte
		cryptorand.Read(key[:]) // never fails (Go 1.24+)
		buf = appendHeader(hdr[:0], true, rsv, op, len(payload), &key)
		start := len(buf)
		buf = append(buf, payload...)
		maskBytes(key, 0, buf[start:])
	} else {
		buf = appendHeader(hdr[:0], true, rsv, op, len(payload), nil)
		if len(payload) <= 1024 {
			buf = append(buf, payload...)
		}
	}
	var err error
	if c.role == RoleServer && len(payload) > 1024 {
		bufs := net.Buffers{buf, payload}
		_, err = bufs.WriteTo(c.nc)
	} else {
		_, err = c.nc.Write(buf)
	}
	if err != nil {
		if errors.Is(err, os.ErrDeadlineExceeded) {
			if cerr := ctx.Err(); cerr != nil {
				err = cerr
			} else {
				err = context.DeadlineExceeded
			}
		}
		// A partially written frame cannot be repaired.
		c.setReadErr(&CloseError{Code: CloseAbnormal, Err: err})
		c.closeNet()
		return err
	}
	return nil
}

// readLoop is the single reader goroutine. It exits when the transport
// fails, the peer closes, or the local side closes the transport.
func (c *Conn) readLoop(br *bufio.Reader) {
	linger := false
	defer func() {
		if linger {
			// The failure close frame is out; report the error now and keep
			// the socket open briefly so the peer can read the frame.
			c.closeMsgs()
			c.drain(br)
		}
		c.peerOnce.Do(func() { close(c.peerClosed) })
		c.closeNet()
		c.closeMsgs() // after closeNet, so ReadMessage returning implies writes fail with ErrClosed
	}()
	for {
		ev, err := c.dec.next()
		if err != nil {
			var ce *CloseError
			if errors.As(err, &ce) {
				c.setReadErr(ce)
				c.sendClose(ce.Code, ce.Reason)
				linger = true
			} else {
				c.setReadErr(&CloseError{Code: CloseAbnormal, Err: err})
			}
			return
		}
		switch ev.kind {
		case evMessage:
			if ce := c.deliver(ev); ce != nil {
				c.setReadErr(ce)
				c.sendClose(ce.Code, ce.Reason)
				linger = true
				return
			}
		case evPing:
			if err := c.writeControl(OpPong, ev.data); err != nil && !errors.Is(err, ErrClosed) {
				return
			}
		case evPong:
			c.handlePong(ev.data)
		case evClose:
			c.setReadErr(&CloseError{Code: ev.code, Reason: ev.reason})
			// Echo the close frame (RFC 6455 section 5.5.1) unless we already
			// sent our own. This completes before ReadMessage reports the
			// close, so a handler that returns on that error (and closes the
			// transport) never cuts the handshake short.
			c.sendClose(ev.code, ev.reason)
			c.peerOnce.Do(func() { close(c.peerClosed) })
			return
		}
	}
}

// closeMsgs ends the message stream so that ReadMessage reports the terminal
// error. It runs only after any close frame the reader owes was written.
func (c *Conn) closeMsgs() { c.msgsOnce.Do(func() { close(c.msgs) }) }

// deliver applies the extension, validates and queues a message. It returns
// a CloseError when the message violates the protocol.
func (c *Conn) deliver(ev event) *CloseError {
	data := ev.data
	if ev.rsv != 0 {
		var err error
		data, err = c.ext.Decode(ev.rsv, data, c.maxSize)
		if err != nil {
			var ce *CloseError
			switch {
			case errors.As(err, &ce):
				return ce
			case errors.Is(err, ErrMessageTooBig):
				return &CloseError{Code: CloseMessageTooBig, Reason: "Message exceeds the maximum size", Local: true}
			case errors.Is(err, ErrClosed):
				// The extension was closed because the connection is ending;
				// the error that ended it (readErr) wins, so just drop the message.
				return nil
			}
			return &CloseError{Code: CloseProtocolError, Reason: "invalid compressed message", Local: true}
		}
		if ev.op == OpText && !utf8.Valid(data) {
			return &CloseError{Code: CloseInvalidPayload, Reason: "text message is not valid UTF-8", Local: true}
		}
	}
	if data == nil {
		data = []byte{}
	}
	select {
	case c.msgs <- message{MessageType(ev.op), data}:
	case <-c.closing: // closing: discard
	case <-c.done:
	}
	return nil
}

// drain discards what the peer still sends for a short while so that closing
// the socket with unread data does not turn into a reset that destroys the
// close frame we just sent.
func (c *Conn) drain(br *bufio.Reader) {
	d := min(c.closeTimeout, time.Second)
	_ = c.nc.SetReadDeadline(time.Now().Add(d))
	_, _ = io.Copy(io.Discard, io.LimitReader(br, 1<<20))
}

// keepalive sends pings every interval (less the last round trip time) and
// fails the connection when a pong does not arrive within timeout.
func (c *Conn) keepalive(interval, timeout time.Duration) {
	t := time.NewTimer(interval)
	defer t.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-t.C:
		}
		var payload [4]byte
		v := rand.Uint32()
		payload[0], payload[1], payload[2], payload[3] = byte(v>>24), byte(v>>16), byte(v>>8), byte(v)
		var rtt time.Duration
		if timeout > 0 {
			ctx, cancel := context.WithTimeout(c.ctx, timeout)
			var err error
			rtt, err = c.ping(ctx, payload[:])
			timedOut := errors.Is(err, context.DeadlineExceeded) && c.ctx.Err() == nil
			cancel()
			if timedOut {
				c.fail(CloseInternalError, "keepalive ping timeout")
				return
			}
			if err != nil {
				return
			}
		} else if err := c.writeControl(OpPing, payload[:]); err != nil {
			return
		}
		t.Reset(max(0, interval-rtt))
	}
}
