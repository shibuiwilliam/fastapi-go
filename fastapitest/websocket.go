package fastapitest

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
	"github.com/shibuiwilliam/fastapi-go/internal/wsconfig"
	"github.com/shibuiwilliam/fastapi-go/internal/wsproto"
)

// WebSocket sessions (Starlette: TestClient.websocket_connect and
// WebSocketTestSession; FastAPI re-exports them).
//
// A session is an in-memory connection: WebSocketConnect makes a net.Pipe, serves
// the handshake request with the handler on its own goroutine (as every other
// request of the client) and gives the handler one end of the pipe through a
// ResponseWriter whose Hijack returns it. The handler upgrades the connection
// itself (the WebSocket of the core package uses wsproto.Upgrade, which writes the
// 101 response to the hijacked connection), and the client reads that response from
// the other end and speaks the client side of internal/wsproto (masked frames, real
// close handshake). Any other answer (an HTTP response written without hijacking) is
// a refusal of the handshake. Nothing touches the network.
//
// The session is an exchange that stays registered in the client until the handler
// returns, so Client.Close ends it (the pipe is closed and the context of the request
// is cancelled) and waits for the handler, and the panics and errors of the handler
// are reported like those of any request (RaiseServerExceptions).

// defaultWebSocketTimeout bounds one operation of a session; see WebSocketTimeout.
const defaultWebSocketTimeout = 30 * time.Second

// wsClientKey is the Sec-WebSocket-Key the client sends (the sample key of RFC 6455
// section 1.3; Starlette's "testserver==" is not a valid key and does not need to be
// one, because no handshake is run there).
const wsClientKey = "dGhlIHNhbXBsZSBub25jZQ=="

// wsQueue is the number of messages a session buffers for the test before the
// reader of the connection pauses (Starlette's streams are unbounded).
const wsQueue = 1024

// MessageType is the kind of a WebSocket data message.
type MessageType int

// Message types.
const (
	TextMessage MessageType = iota + 1
	BinaryMessage
)

// String returns "text" or "binary".
func (m MessageType) String() string {
	switch m {
	case TextMessage:
		return "text"
	case BinaryMessage:
		return "binary"
	}
	return "invalid"
}

// WebSocketCloseError is the error of a receive on a session whose server side
// closed: the close frame's code and reason (Starlette: WebSocketDisconnect(code,
// reason)). Code is 1005 when the frame had none and 1006 when the connection
// ended without a close frame (the handler returned without closing it).
type WebSocketCloseError struct {
	Code   int
	Reason string
}

// Error implements error.
func (e *WebSocketCloseError) Error() string {
	s := fmt.Sprintf("the WebSocket was closed by the server with code %d", e.Code)
	if e.Reason != "" {
		s += fmt.Sprintf(" (%q)", e.Reason)
	}
	return s
}

// WebSocketDenialError is the error of a handshake that was not accepted (Starlette:
// WebSocketDisconnect when the app closes before accepting, and its subclass
// WebSocketDenialResponse when it sends a denial response). Response is the HTTP
// answer: the status, headers and body of a denial response, or the 403 that a server
// sends when the app closes a WebSocket that it has not accepted.
//
// In the second case Closed is set and Code and Reason are what the app asked
// for: a real server drops them (uvicorn answers 403), the in-memory client keeps
// them, as Starlette's does. A path that no WebSocket route matches is a close with
// code 1000, as Starlette's router closes it. Code is 0 for a 403 that did not come
// from a close of the app (for example a refused Origin).
type WebSocketDenialError struct {
	Response *Response
	Closed   bool
	Code     int
	Reason   string
}

// Error implements error.
func (d *WebSocketDenialError) Error() string {
	s := fmt.Sprintf("the WebSocket handshake was refused with status %d", d.Response.StatusCode)
	if d.Closed {
		s += fmt.Sprintf(": the app closed it before accepting with code %d", d.Code)
		if d.Reason != "" {
			s += fmt.Sprintf(" (%q)", d.Reason)
		}
	} else if len(d.Response.Body) > 0 {
		s += ": " + snippet(d.Response.Body)
	}
	return s
}

// WebSocketSubprotocols offers subprotocols in the handshake (Starlette:
// websocket_connect(url, subprotocols=...); the Sec-WebSocket-Protocol header).
func WebSocketSubprotocols(protocols ...string) RequestOption {
	return requestOption(func(r *requestConfig) {
		r.headers = append(r.headers, pair{"Sec-WebSocket-Protocol", strings.Join(protocols, ", ")})
	})
}

// WebSocketConnect opens a WebSocket session (Starlette: TestClient.websocket_connect
// used as a context manager). path is relative to the base URL, or an absolute
// ws(s):// or http(s):// URL. The request is a GET with the headers of a WebSocket
// handshake (Connection: Upgrade, Upgrade: websocket, Sec-WebSocket-Version: 13 and a
// key; a header of the same name given with Header replaces them); the cookies of the
// client are sent, and the handler sees the scheme ws (wss when the base URL is
// https). WebSocketSubprotocols offers subprotocols.
//
// A handshake that the app does not accept fails the test (Starlette raises
// WebSocketDisconnect or WebSocketDenialResponse); TryWebSocketConnect returns it
// as an error instead. The session is closed with code 1000 by t.Cleanup if the
// test does not close it (the "with" block of Starlette does that), and a panic or
// error of the handler fails the test then, unless RaiseServerExceptions(false).
func (c *Client) WebSocketConnect(path string, opts ...RequestOption) *WebSocketSession {
	c.t.Helper()
	s, err := c.TryWebSocketConnect(path, opts...)
	if err != nil {
		var d *WebSocketDenialError
		if errors.As(err, &d) {
			c.t.Fatalf("fastapitest: WebSocketConnect(%q): %v\nheaders: %v", path, d, d.Response.Header)
		}
		c.t.Fatalf("fastapitest: WebSocketConnect(%q): %v", path, err)
	}
	return s
}

// TryWebSocketConnect is WebSocketConnect for a test that expects the handshake to
// fail: when the app does not accept it, it returns a *WebSocketDenialError (find it with
// errors.As) instead of failing the test. Anything else that goes wrong (an invalid
// request, a handler that breaks the handshake) still fails the test.
func (c *Client) TryWebSocketConnect(path string, opts ...RequestOption) (*WebSocketSession, error) {
	c.t.Helper()
	c.mu.Lock()
	closed := c.closed
	c.mu.Unlock()
	if closed {
		c.t.Fatalf("fastapitest: WebSocketConnect %s: the client is closed", path)
	}
	switch {
	case strings.HasPrefix(path, "ws://"):
		path = "http://" + path[len("ws://"):]
	case strings.HasPrefix(path, "wss://"):
		path = "https://" + path[len("wss://"):]
	}

	// The handshake headers are defaults of the request, as Starlette's setdefault.
	rc := &requestConfig{}
	for _, o := range opts {
		if o != nil {
			o.applyRequest(rc)
		}
	}
	has := func(name string) bool {
		for _, p := range rc.headers {
			if strings.EqualFold(p.k, name) {
				return true
			}
		}
		return false
	}
	all := append([]RequestOption(nil), opts...)
	for _, d := range [][2]string{
		{"Connection", "Upgrade"}, {"Upgrade", "websocket"},
		{"Sec-WebSocket-Key", wsClientKey}, {"Sec-WebSocket-Version", "13"},
	} {
		if !has(d[0]) {
			all = append(all, Header(d[0], d[1]))
		}
	}
	sp := c.prepare(http.MethodGet, path, all)
	if rc.ctx == nil {
		// A session outlives the test body (it is closed in t.Cleanup), and the context
		// of the test is done before the cleanups run: the handler must not see that as
		// a disconnect.
		sp.ctx = context.WithoutCancel(sp.ctx)
	}
	sp.follow = false
	req := c.build(sp)

	ctx, cancel := context.WithCancel(req.Context())
	ex := &exchange{
		c:      c.shared,
		req:    req,
		cancel: cancel,
		done:   make(chan struct{}),
		ready:  make(chan *http.Response, 1),
	}
	ctx = srverr.WithReporter(ctx, ex.report)
	sreq, err := c.serverRequest(ctx, req)
	if err != nil {
		cancel()
		c.t.Fatalf("fastapitest: WebSocketConnect %s: %v", path, err)
	}
	scheme := "ws"
	if sp.url.Scheme == "https" {
		scheme = "wss"
	}
	conninfo.Of(sreq).Scheme = scheme
	ex.pr, ex.pw = io.Pipe()
	w := &wsWriter{responseWriter: &responseWriter{ex: ex, header: http.Header{}}, hij: make(chan net.Conn, 1)}
	ex.rw = w.responseWriter
	ex.onAbort = w.hangUp
	sreq = wsconfig.With(sreq, &wsconfig.Config{Refused: w.refuse})
	if !c.register(ex) {
		cancel()
		c.t.Fatalf("fastapitest: WebSocketConnect %s: the client is closed", path)
	}
	go ex.serveWith(w, sreq)

	timeout := c.wsTimeout()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case resp := <-ex.ready:
		// A response instead of an upgrade: the handshake is refused.
		s := &sent{c: c, req: req, resp: resp, ex: ex, url: sp.url}
		r := s.buffer()
		d := &WebSocketDenialError{Response: r}
		if rf := w.refusal(); rf != nil {
			d.Closed, d.Code, d.Reason = true, rf.Code, rf.Reason
		}
		return nil, d
	case nc := <-w.hij:
		return c.finishHandshake(ex, w, nc, req, sp, timeout), nil
	case <-timer.C:
		ex.abort()
		ex.finish()
		c.t.Fatalf("fastapitest: WebSocketConnect %s: the handler did not answer the handshake within %v", path, timeout)
	case <-req.Context().Done():
		ex.abort()
		ex.finish()
		c.t.Fatalf("fastapitest: WebSocketConnect %s: %v", path, req.Context().Err())
	}
	return nil, nil
}

func (c *Client) wsTimeout() time.Duration {
	if c.cfg.wsTimeout > 0 {
		return c.cfg.wsTimeout
	}
	return defaultWebSocketTimeout
}

// finishHandshake reads the 101 response from the hijacked connection and starts the
// session.
func (c *Client) finishHandshake(ex *exchange, w *wsWriter, nc net.Conn, req *http.Request, sp *spec, timeout time.Duration) *WebSocketSession {
	c.t.Helper()
	fail := func(format string, args ...any) {
		_ = nc.Close()
		ex.abort()
		errs := ex.finish()
		c.raise(req, errs)
		c.t.Fatalf("fastapitest: WebSocketConnect %s: "+format, append([]any{sp.url.Path}, args...)...)
	}
	br := bufio.NewReader(nc)
	_ = nc.SetReadDeadline(time.Now().Add(timeout))
	resp, err := http.ReadResponse(br, req)
	if err != nil {
		fail("the handler took over the connection but did not complete the handshake: %v", err)
	}
	_ = nc.SetReadDeadline(time.Time{})
	if resp.StatusCode != http.StatusSwitchingProtocols {
		fail("the handler answered %d on the upgraded connection, want 101", resp.StatusCode)
	}
	if got, want := resp.Header.Get("Sec-WebSocket-Accept"), wsproto.AcceptKey(wsClientKey); got != want {
		fail("Sec-WebSocket-Accept = %q, want %q", got, want)
	}
	sub := resp.Header.Get("Sec-WebSocket-Protocol")
	conn := wsproto.NewConn(nc, br, wsproto.RoleClient, wsproto.Options{
		MaxMessageSize: -1,
		MaxQueue:       wsQueue,
		CloseTimeout:   timeout,
		Subprotocol:    sub,
	})
	s := &WebSocketSession{c: c, ex: ex, conn: conn, sub: sub, header: resp.Header, req: req, timeout: timeout}
	c.t.Cleanup(func() { s.closeSession(1000, "", false) })
	return s
}

// wsWriter is the ResponseWriter of a handshake: the writer of an ordinary exchange
// that can also be hijacked. Hijacking makes a pipe, gives the handler one end and
// hands the other to the client.
type wsWriter struct {
	*responseWriter
	hij chan net.Conn // the client end, once

	mu      sync.Mutex
	cli     net.Conn
	refused *WebSocketCloseError
}

var _ http.Hijacker = (*wsWriter)(nil)

// Hijack implements http.Hijacker.
func (w *wsWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if w.hijacked {
		return nil, nil, http.ErrHijacked
	}
	if w.wrote || w.committed {
		return nil, nil, errors.New("fastapitest: Hijack after the response header was written")
	}
	srv, cli := net.Pipe()
	w.hijacked = true
	w.mu.Lock()
	w.cli = cli
	w.mu.Unlock()
	w.hij <- cli
	return srv, bufio.NewReadWriter(bufio.NewReader(srv), bufio.NewWriter(srv)), nil
}

// hangUp drops the client end of the connection (the exchange was aborted).
func (w *wsWriter) hangUp() {
	w.mu.Lock()
	cli := w.cli
	w.mu.Unlock()
	if cli != nil {
		_ = cli.Close()
	}
}

// refuse records the close of a WebSocket before it was accepted (the Refused hook of
// the server configuration of the request).
func (w *wsWriter) refuse(code int, reason string) {
	w.mu.Lock()
	if w.refused == nil {
		w.refused = &WebSocketCloseError{Code: code, Reason: reason}
	}
	w.mu.Unlock()
}

func (w *wsWriter) refusal() *WebSocketCloseError {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.refused
}

// WebSocketSession is the client side of an accepted WebSocket (Starlette:
// WebSocketTestSession). Its methods fail the test on errors, like the rest of the
// client, and must be called from the goroutine of the test (see Client.WithT); a
// session may be used by one goroutine at a time.
type WebSocketSession struct {
	c       *Client
	ex      *exchange
	conn    *wsproto.Conn
	sub     string
	header  http.Header
	req     *http.Request
	timeout time.Duration

	mu     sync.Mutex
	closed bool                 // Close ran
	peer   *WebSocketCloseError // the close the server sent, once seen
}

// Subprotocol is the subprotocol the app selected in Accept ("" if none; Starlette:
// accepted_subprotocol).
func (s *WebSocketSession) Subprotocol() string { return s.sub }

// Header returns the headers of the handshake response (Starlette: extra_headers,
// the headers given to accept).
func (s *WebSocketSession) Header() http.Header { return s.header.Clone() }

// op returns a context for one operation.
func (s *WebSocketSession) op() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), s.timeout)
}

// unusable fails the test when the session cannot send.
func (s *WebSocketSession) mustBeOpen(what string) {
	s.c.t.Helper()
	s.mu.Lock()
	closed, peer := s.closed, s.peer
	s.mu.Unlock()
	switch {
	case closed:
		s.c.t.Fatalf("fastapitest: %s: the WebSocket session is closed", what)
	case peer != nil:
		s.c.t.Fatalf("fastapitest: %s: the WebSocket session is closed (%v)", what, peer)
	}
}

func (s *WebSocketSession) send(what string, typ wsproto.MessageType, data []byte) {
	s.c.t.Helper()
	s.mu.Lock()
	closed, peer := s.closed, s.peer
	s.mu.Unlock()
	if closed || peer != nil {
		s.mustBeOpen(what)
	}
	ctx, cancel := s.op()
	defer cancel()
	if err := s.conn.WriteMessage(ctx, typ, data); err != nil {
		switch {
		case errors.Is(err, wsproto.ErrClosed):
			s.c.t.Fatalf("fastapitest: %s: the WebSocket session is closed (the server dropped the connection)", what)
		case errors.Is(err, context.DeadlineExceeded):
			s.c.t.Fatalf("fastapitest: %s: the handler did not read the message within %v", what, s.timeout)
		}
		s.c.t.Fatalf("fastapitest: %s: %v", what, err)
	}
}

// SendText sends a text message (Starlette: send_text).
func (s *WebSocketSession) SendText(text string) {
	s.c.t.Helper()
	s.send("SendText", wsproto.MessageText, []byte(text))
}

// SendBytes sends a binary message (Starlette: send_bytes).
func (s *WebSocketSession) SendBytes(b []byte) {
	s.c.t.Helper()
	s.send("SendBytes", wsproto.MessageBinary, b)
}

// SendJSON sends v as JSON in a text message (Starlette: send_json). The encoding is
// compact and not HTML-escaped, like json.dumps(separators=(",", ":"),
// ensure_ascii=False).
func (s *WebSocketSession) SendJSON(v any) {
	s.c.t.Helper()
	b, err := marshalJSON(v)
	if err != nil {
		s.c.t.Fatalf("fastapitest: SendJSON: %v", err)
	}
	s.send("SendJSON", wsproto.MessageText, b)
}

// SendJSONBinary sends v as JSON in a binary message (Starlette:
// send_json(mode="binary")).
func (s *WebSocketSession) SendJSONBinary(v any) {
	s.c.t.Helper()
	b, err := marshalJSON(v)
	if err != nil {
		s.c.t.Fatalf("fastapitest: SendJSONBinary: %v", err)
	}
	s.send("SendJSONBinary", wsproto.MessageBinary, b)
}

// Receive waits for the next data message. When the server closed the session it
// returns a *WebSocketCloseError (again on every later call), which is what the
// Receive methods below turn into a failure of the test; use Receive to test that the
// server closes (see also ReceiveClose). It fails the test when no message arrives
// within the timeout (see WebSocketTimeout).
func (s *WebSocketSession) Receive() (MessageType, []byte, error) {
	s.c.t.Helper()
	s.mu.Lock()
	closed, peer := s.closed, s.peer
	s.mu.Unlock()
	if peer != nil {
		return 0, nil, peer
	}
	if closed {
		s.c.t.Fatalf("fastapitest: Receive: the WebSocket session is closed")
	}
	ctx, cancel := s.op()
	defer cancel()
	typ, data, err := s.conn.ReadMessage(ctx)
	if err != nil {
		var ce *wsproto.CloseError
		if errors.As(err, &ce) {
			pe := &WebSocketCloseError{Code: ce.Code, Reason: ce.Reason}
			s.mu.Lock()
			s.peer = pe
			s.mu.Unlock()
			return 0, nil, pe
		}
		if errors.Is(err, context.DeadlineExceeded) {
			s.c.t.Fatalf("fastapitest: Receive: no message from the server within %v", s.timeout)
		}
		s.c.t.Fatalf("fastapitest: Receive: %v", err)
	}
	if typ == wsproto.MessageText {
		return TextMessage, data, nil
	}
	return BinaryMessage, data, nil
}

// receiveOf is Receive that fails the test on a close and on the wrong type.
func (s *WebSocketSession) receiveOf(what string, want MessageType) []byte {
	s.c.t.Helper()
	typ, data, err := s.Receive()
	if err != nil {
		s.c.t.Fatalf("fastapitest: %s: %v", what, err)
	}
	if typ != want {
		s.c.t.Fatalf("fastapitest: %s: received a %s message, want a %s message: %s", what, typ, want, snippet(data))
	}
	return data
}

// ReceiveText receives a text message (Starlette: receive_text).
func (s *WebSocketSession) ReceiveText() string {
	s.c.t.Helper()
	return string(s.receiveOf("ReceiveText", TextMessage))
}

// ReceiveBytes receives a binary message (Starlette: receive_bytes).
func (s *WebSocketSession) ReceiveBytes() []byte {
	s.c.t.Helper()
	return s.receiveOf("ReceiveBytes", BinaryMessage)
}

// ReceiveJSON receives a text message and decodes it into v (Starlette:
// receive_json).
func (s *WebSocketSession) ReceiveJSON(v any) {
	s.c.t.Helper()
	s.decode("ReceiveJSON", s.receiveOf("ReceiveJSON", TextMessage), v)
}

// ReceiveJSONBinary receives a binary message and decodes it into v (Starlette:
// receive_json(mode="binary")).
func (s *WebSocketSession) ReceiveJSONBinary(v any) {
	s.c.t.Helper()
	data := s.receiveOf("ReceiveJSONBinary", BinaryMessage)
	if !utf8.Valid(data) {
		s.c.t.Fatalf("fastapitest: ReceiveJSONBinary: the message is not valid UTF-8: %s", snippet(data))
	}
	s.decode("ReceiveJSONBinary", data, v)
}

func (s *WebSocketSession) decode(what string, data []byte, v any) {
	s.c.t.Helper()
	if err := json.Unmarshal(data, v); err != nil {
		s.c.t.Fatalf("fastapitest: %s: cannot decode the message as JSON: %v\nmessage: %s", what, err, snippet(data))
	}
}

// ReceiveClose waits for the server to close the session and returns the close. A data
// message that arrives first fails the test.
func (s *WebSocketSession) ReceiveClose() *WebSocketCloseError {
	s.c.t.Helper()
	typ, data, err := s.Receive()
	if err == nil {
		s.c.t.Fatalf("fastapitest: ReceiveClose: received a %s message, want a close: %s", typ, snippet(data))
	}
	return err.(*WebSocketCloseError)
}

// Close closes the session with code 1000 (Starlette: close(), which the "with" block
// calls on exit). It sends the close frame, waits for the server's answer, and waits
// until the handler has returned and the background tasks have run; a panic or error of
// the handler fails the test (unless RaiseServerExceptions(false)). Calling it again, or
// after the server closed, does nothing. t.Cleanup calls it if the test did not.
func (s *WebSocketSession) Close() {
	s.c.t.Helper()
	s.closeSession(1000, "", true)
}

// CloseWith is Close with a close code and reason (Starlette: close(code, reason)).
// code must be one that may be sent (1000 to 1003, 1007 to 1014, 3000 to 4999) and
// reason at most 123 bytes.
func (s *WebSocketSession) CloseWith(code int, reason string) {
	s.c.t.Helper()
	s.closeSession(code, reason, true)
}

// closeSession ends the session. explicit is false in t.Cleanup, where the failures are
// reported with Errorf.
func (s *WebSocketSession) closeSession(code int, reason string, explicit bool) {
	c := s.c
	t := c.t
	t.Helper()
	fail := t.Errorf
	if explicit {
		fail = t.Fatalf
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.mu.Unlock()

	// An error other than a bad argument means the server had already dropped the
	// connection (the handler returned), which is not a failure of the close.
	if err := s.conn.Close(code, reason); errors.Is(err, wsproto.ErrInvalidCloseCode) || errors.Is(err, wsproto.ErrCloseReasonTooLong) {
		s.conn.CloseNow()
		defer fail("fastapitest: closing the WebSocket session: %v", err)
	}
	timer := time.NewTimer(s.timeout)
	defer timer.Stop()
	select {
	case <-s.ex.done:
	case <-timer.C:
		s.ex.abort()
		errs := s.ex.finish()
		s.reportSession(fail, errs)
		fail("fastapitest: the WebSocket handler did not return within %v after the close (the session was dropped)", s.timeout)
		return
	}
	s.reportSession(fail, s.ex.finish())
}

// reportSession fails the test for the server errors of a session.
func (s *WebSocketSession) reportSession(fail func(string, ...any), errs []error) {
	c := s.c
	if !c.cfg.raise || len(errs) == 0 {
		return
	}
	c.t.Helper()
	var sb strings.Builder
	for _, err := range errs {
		sb.WriteString(describe(err))
		sb.WriteByte('\n')
	}
	fail("fastapitest: unhandled server error in the WebSocket session %s (RaiseServerExceptions(false) ignores it):\n%s",
		s.req.URL, sb.String())
}
