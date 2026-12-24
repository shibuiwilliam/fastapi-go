package core

import (
	"compress/flate"
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
	"github.com/shibuiwilliam/fastapi-go/internal/wsconfig"
	"github.com/shibuiwilliam/fastapi-go/internal/wsproto"
)

// Errors reported by WebSocket methods. They correspond to the exceptions that
// Starlette raises for a wrong sequence of calls; the value returned wraps the
// sentinel with the details, so test with errors.Is.
var (
	// ErrWebSocketDisconnected is returned when a WebSocket is used after the
	// connection ended: sending after Close, receiving after the disconnect was
	// delivered, or receiving before Accept (Starlette: WebSocketDisconnected, a
	// RuntimeError subclass).
	ErrWebSocketDisconnected = errors.New("fastapi: websocket is disconnected")
	// ErrWebSocketUsage is returned for a call that the current state or the
	// arguments do not allow: sending before Accept, accepting twice, an
	// invalid JSON mode or close code (Starlette: RuntimeError).
	ErrWebSocketUsage = errors.New("fastapi: invalid websocket operation")
	// ErrWebSocketMessageType is returned when the client sent a message of
	// the other type than the receive method expects (a binary message to
	// ReceiveText, a text message to ReceiveBytes). Starlette returns None in
	// that case.
	ErrWebSocketMessageType = errors.New("fastapi: unexpected websocket message type")
)

func disconnectedError(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrWebSocketDisconnected, fmt.Sprintf(format, a...))
}

func usageError(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrWebSocketUsage, fmt.Sprintf(format, a...))
}

// WebSocketMode is the frame type JSON is exchanged in (Starlette: the mode
// argument of send_json / receive_json).
type WebSocketMode int

// JSON modes. WebSocketModeText is the default of SendJSON and ReceiveJSON.
const (
	WebSocketModeText WebSocketMode = iota
	WebSocketModeBinary
)

// WebSocketDeflate configures permessage-deflate (RFC 7692) in
// [WebSocketConfig]. The zero value uses the default compression level and
// context takeover.
type WebSocketDeflate struct {
	// Level is the compress/flate level: flate.HuffmanOnly (-2) to
	// flate.BestCompression (9); 0 selects flate.DefaultCompression. Other values
	// are rejected by [WebSocketConfig.Validate].
	Level int
	// ServerNoContextTakeover resets the server's compression context after every
	// message and tells the client so; it saves about 1 MiB per connection.
	ServerNoContextTakeover bool
	// ClientNoContextTakeover asks the client to reset its compression context
	// after every message.
	ClientNoContextTakeover bool
	// Threshold is the smallest message (in bytes) that is compressed; 0
	// compresses everything.
	Threshold int
}

func (d WebSocketDeflate) options() wsproto.DeflateOptions {
	return wsproto.DeflateOptions{
		Level:                   d.Level,
		ServerNoContextTakeover: d.ServerNoContextTakeover,
		ClientNoContextTakeover: d.ClientNoContextTakeover,
		Threshold:               d.Threshold,
	}
}

// WebSocketConfig is the server side configuration of WebSocket connections,
// the part of uvicorn's Config that concerns WebSockets (ws_max_size,
// ws_max_queue, ws_ping_interval, ws_ping_timeout, ws_per_message_deflate and
// the default response headers). The server (uvicorn.Server) installs it on the
// request with [WithWebSocketConfig]; [AcceptConfig] overrides single fields
// for one connection. The zero value is usable: 16 MiB messages, no keepalive
// pings, no compression, every Origin allowed. Call [WebSocketConfig.Validate]
// where a configuration is built.
//
// Security: like uvicorn and Starlette, WebSocket handshakes are accepted from
// any Origin unless CheckOrigin is set. Browsers do not apply the same-origin
// policy to WebSockets, so an endpoint that authenticates with cookies (or any
// other ambient credential) is open to cross-site WebSocket hijacking unless it
// verifies the Origin header, with CheckOrigin or in its own code.
type WebSocketConfig struct {
	// MaxMessageSize limits a received message (uvicorn: ws_max_size). 0 selects
	// 16 MiB, a negative value removes the limit. A larger message closes the
	// connection with 1009.
	MaxMessageSize int64
	// MaxQueue is the number of messages read ahead of the application
	// (uvicorn: ws_max_queue). 0 selects 1.
	MaxQueue int
	// PingInterval is the interval of keepalive pings (uvicorn:
	// ws_ping_interval); 0 disables them.
	PingInterval time.Duration
	// PingTimeout fails the connection with 1011 when the pong is missing for
	// this long (uvicorn: ws_ping_timeout); 0 never times out.
	PingTimeout time.Duration
	// CloseTimeout is how long Close waits for the peer's close frame (uvicorn:
	// close_timeout). 0 selects 10 s.
	CloseTimeout time.Duration
	// Deflate enables permessage-deflate (uvicorn: ws_per_message_deflate, on by
	// default there); nil disables it. An invalid Level is reported by Validate
	// and, if it is still used, by Accept.
	Deflate *WebSocketDeflate
	// CheckOrigin, when set, decides whether a handshake is allowed; Accept then
	// refuses with HTTP 403 and an error. nil allows every Origin (uvicorn).
	// See the security note above.
	CheckOrigin func(r *http.Request) bool
	// Header holds the default headers of the 101 response (uvicorn: the date,
	// server and custom headers).
	Header http.Header
	// Track, when set, is called once a connection is accepted. The returned
	// function is called when the connection is released (the handler
	// returned, see [WebSocket.Abort]). The server uses the pair to keep a
	// registry of live connections and calls [WebSocket.Shutdown] on each of them
	// when it shuts down. Track runs while the WebSocket is locked: it must not
	// block or call methods of ws other than keeping the pointer.
	Track func(ws *WebSocket) (untrack func())
}

// Validate reports a configuration error: a Deflate level that compress/flate
// does not know, or negative durations and queue sizes. A server calls it when
// it is configured, so that Accept never has to fail for it.
func (c WebSocketConfig) Validate() error {
	if d := c.Deflate; d != nil {
		if d.Level < flate.HuffmanOnly || d.Level > flate.BestCompression {
			return fmt.Errorf("fastapi: invalid websocket deflate level %d", d.Level)
		}
		if d.Threshold < 0 {
			return fmt.Errorf("fastapi: negative websocket deflate threshold %d", d.Threshold)
		}
	}
	if c.MaxQueue < 0 || c.PingInterval < 0 || c.PingTimeout < 0 || c.CloseTimeout < 0 {
		return errors.New("fastapi: negative websocket queue size, interval or timeout")
	}
	return nil
}

// merge returns c with every field that is set in o replaced by o's value; the
// headers of o are added to those of c.
func (c WebSocketConfig) merge(o WebSocketConfig) WebSocketConfig {
	if o.MaxMessageSize != 0 {
		c.MaxMessageSize = o.MaxMessageSize
	}
	if o.MaxQueue != 0 {
		c.MaxQueue = o.MaxQueue
	}
	if o.PingInterval != 0 {
		c.PingInterval = o.PingInterval
	}
	if o.PingTimeout != 0 {
		c.PingTimeout = o.PingTimeout
	}
	if o.CloseTimeout != 0 {
		c.CloseTimeout = o.CloseTimeout
	}
	if o.Deflate != nil {
		c.Deflate = o.Deflate
	}
	if o.CheckOrigin != nil {
		c.CheckOrigin = o.CheckOrigin
	}
	if o.Track != nil {
		c.Track = o.Track
	}
	if len(o.Header) > 0 {
		h := c.Header.Clone()
		if h == nil {
			h = http.Header{}
		}
		for k, vs := range o.Header {
			for _, v := range vs {
				h.Add(k, v)
			}
		}
		c.Header = h
	}
	return c
}

type wsConfigKey struct{}

// WithWebSocketConfig returns a shallow copy of r whose context carries cfg for
// [NewWebSocket]. It is meant for servers and middleware.
func WithWebSocketConfig(r *http.Request, cfg WebSocketConfig) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), wsConfigKey{}, &cfg))
}

// WebSocket is a server-side WebSocket connection (Starlette: WebSocket).
// Methods that do I/O take a context and honour its cancellation; cancelling
// the context of a receive leaves the connection intact.
//
// A WebSocket starts in the CONNECTING state; the handler has to Accept,
// Close (a 403 response) or SendDenialResponse before it can do anything else.
// Receive methods may be used from one goroutine at a time and the send and
// Close methods from several (the usual reader and writer goroutine pattern).
// The state accessors are safe for concurrent use.
//
// The handler that owns a WebSocket must release it with [WebSocket.Abort]
// when it is done. The WebSocket route of [App] does this itself; a handler
// that creates a WebSocket with NewWebSocket calls it.
type WebSocket struct {
	w   http.ResponseWriter
	req *http.Request
	cfg WebSocketConfig

	mu      sync.Mutex // guards the fields below
	client  WebSocketState
	app     WebSocketState
	conn    *wsproto.Conn
	forced  *WebSocketDisconnect // set by Shutdown; reported instead of the peer's close
	untrack func()
	aborted bool
	// handshaking is true while Accept runs wsproto.Upgrade outside the lock.
	handshaking bool

	headersOnce sync.Once
	headers     datastructures.Headers
	queryOnce   sync.Once
	query       datastructures.QueryParams
	cookieOnce  sync.Once
	cookies     map[string]string
	urlOnce     sync.Once
	absURL      datastructures.URL
	baseOnce    sync.Once
	baseURL     datastructures.URL
	stateOnce   sync.Once
	state       *datastructures.RequestState
	paramsOnce  sync.Once
	emptyParams map[string]string
}

var _ HTTPConnection = (*WebSocket)(nil)

// NewWebSocket wraps a WebSocket handshake request (Starlette:
// WebSocket(scope, receive, send)). The server wraps every WebSocket request
// itself; NewWebSocket is for plain http.Handler code and tests. The returned
// WebSocket must be released with Abort. The configuration installed with
// [WithWebSocketConfig] is used.
func NewWebSocket(w http.ResponseWriter, r *http.Request) *WebSocket {
	ws := &WebSocket{w: w, req: r}
	if cfg, ok := r.Context().Value(wsConfigKey{}).(*WebSocketConfig); ok {
		ws.cfg = *cfg
	} else if sc := wsconfig.From(r.Context()); sc != nil {
		ws.cfg = fromServerConfig(sc)
	}
	return ws
}

// fromServerConfig is the WebSocketConfig of a server that installed its configuration
// with internal/wsconfig (the uvicorn package, which does not import this one).
func fromServerConfig(sc *wsconfig.Config) WebSocketConfig {
	cfg := WebSocketConfig{
		MaxMessageSize: sc.MaxMessageSize,
		MaxQueue:       sc.MaxQueue,
		PingInterval:   sc.PingInterval,
		PingTimeout:    sc.PingTimeout,
		Header:         sc.Header,
	}
	if sc.Deflate {
		cfg.Deflate = &WebSocketDeflate{}
	}
	if sc.Track != nil {
		cfg.Track = func(ws *WebSocket) func() { return sc.Track(ws) }
	}
	return cfg
}

// WebSocketState is the state of one side of a WebSocket (Starlette:
// WebSocketState).
type WebSocketState int

// WebSocket states.
const (
	WebSocketConnecting WebSocketState = iota
	WebSocketConnected
	WebSocketDisconnected
	WebSocketResponse
)

// String returns the Starlette name: CONNECTING, CONNECTED, DISCONNECTED or
// RESPONSE.
func (s WebSocketState) String() string {
	switch s {
	case WebSocketConnecting:
		return "CONNECTING"
	case WebSocketConnected:
		return "CONNECTED"
	case WebSocketDisconnected:
		return "DISCONNECTED"
	case WebSocketResponse:
		return "RESPONSE"
	}
	return "WebSocketState(" + strconv.Itoa(int(s)) + ")"
}

// WebSocketDisconnect is returned by receive methods when the client closes the
// connection (Starlette: WebSocketDisconnect). It is also returned by the send
// methods, with Code 1006, when the connection is found to be gone.
//
// The codes follow uvicorn: the peer's close code and reason; 1005 when the
// transport was lost after the handshake (the peer sent no close frame); the
// code the server sent for a protocol failure such as 1009 (message too big) or
// 1011 (keepalive timeout); 1012 after [WebSocket.Shutdown].
type WebSocketDisconnect struct {
	// Code is the close code (Starlette: code).
	Code int
	// Reason is the close reason (Starlette: reason).
	Reason string
}

// Error implements error.
func (e *WebSocketDisconnect) Error() string {
	s := "websocket disconnected: code " + strconv.Itoa(e.Code)
	if e.Reason != "" {
		s += " (" + e.Reason + ")"
	}
	return s
}

// AcceptOption configures WebSocket.Accept.
type AcceptOption interface{ applyAccept(c *acceptConfig) }

type acceptConfig struct {
	subprotocol string
	headers     http.Header
	server      *WebSocketConfig
}

type acceptOption func(c *acceptConfig)

func (o acceptOption) applyAccept(c *acceptConfig) { o(c) }

// AcceptSubprotocol selects the subprotocol (Starlette: accept(subprotocol=)).
// It must be one of those offered by the client, see [WebSocket.Subprotocols].
func AcceptSubprotocol(p string) AcceptOption {
	return acceptOption(func(c *acceptConfig) { c.subprotocol = p })
}

// AcceptHeaders adds handshake response headers (Starlette: accept(headers=)).
// The headers that belong to the handshake itself cannot be overridden.
func AcceptHeaders(h http.Header) AcceptOption {
	return acceptOption(func(c *acceptConfig) { c.headers = h })
}

// AcceptConfig overrides, for this connection, the fields that are set (not
// the zero value) in cfg over the server configuration installed with
// [WithWebSocketConfig]; unset fields, Track and the default headers of the
// server stay. Headers in cfg are added to the server's.
func AcceptConfig(cfg WebSocketConfig) AcceptOption {
	return acceptOption(func(c *acceptConfig) { c.server = &cfg })
}

// ---- HTTPConnection

func (ws *WebSocket) info() *conninfo.Info { return conninfo.Of(ws.req) }

// HTTPRequest implements HTTPConnection (the handshake request).
func (ws *WebSocket) HTTPRequest() *http.Request { return ws.req }

// App implements HTTPConnection. It is nil for a WebSocket that is not served
// by an App.
func (ws *WebSocket) App() *App {
	if ci := ws.info(); ci != nil {
		app, _ := ci.App.(*App)
		return app
	}
	return nil
}

// State implements HTTPConnection (Starlette: websocket.state).
func (ws *WebSocket) State() *datastructures.RequestState {
	ws.stateOnce.Do(func() {
		if ci := ws.info(); ci != nil {
			ws.state = ci.RequestState()
			return
		}
		ws.state = datastructures.NewRequestState(nil)
	})
	return ws.state
}

// Client implements HTTPConnection.
func (ws *WebSocket) Client() datastructures.Address {
	return conninfo.RequestClient(ws.req, ws.info())
}

// Headers implements HTTPConnection.
func (ws *WebSocket) Headers() datastructures.Headers {
	ws.headersOnce.Do(func() { ws.headers = conninfo.Headers(ws.req) })
	return ws.headers
}

// QueryParams implements HTTPConnection.
func (ws *WebSocket) QueryParams() datastructures.QueryParams {
	ws.queryOnce.Do(func() { ws.query = conninfo.Query(ws.req) })
	return ws.query
}

// CookieMap implements HTTPConnection.
func (ws *WebSocket) CookieMap() map[string]string {
	ws.cookieOnce.Do(func() { ws.cookies = conninfo.Cookies(ws.Headers()) })
	return ws.cookies
}

// AbsoluteURL implements HTTPConnection (scheme ws or wss).
func (ws *WebSocket) AbsoluteURL() datastructures.URL {
	ws.urlOnce.Do(func() { ws.absURL = conninfo.AbsoluteURL(ws.req, ws.info(), true) })
	return ws.absURL
}

// BaseURL implements HTTPConnection.
func (ws *WebSocket) BaseURL() datastructures.URL {
	ws.baseOnce.Do(func() { ws.baseURL = conninfo.BaseURL(ws.req, ws.info(), true) })
	return ws.baseURL
}

// PathParams implements HTTPConnection.
func (ws *WebSocket) PathParams() map[string]string {
	if ci := ws.info(); ci != nil {
		if m := ci.PathParamMap(); m != nil {
			return m
		}
	}
	ws.paramsOnce.Do(func() { ws.emptyParams = map[string]string{} })
	return ws.emptyParams
}

// URLFor implements HTTPConnection (Starlette: websocket.url_for). The result
// has the ws or wss scheme for a WebSocket route. Like Request.URLFor it is built
// from the Host header of the request: use the TrustedHost middleware before
// handing such a URL to anyone else.
func (ws *WebSocket) URLFor(name string, params map[string]string) (datastructures.URL, error) {
	return urlFor(ws.info(), ws.BaseURL(), name, params)
}

// RootPath returns the root path of the application that is serving the
// connection (Starlette: scope["root_path"]). See Request.RootPath.
func (ws *WebSocket) RootPath() string {
	if ci := ws.info(); ci != nil {
		return ci.RootPath
	}
	return ""
}

// Subprotocols returns the subprotocols offered by the client, in order
// (Starlette: websocket["subprotocols"]).
func (ws *WebSocket) Subprotocols() []string { return wsproto.Subprotocols(ws.req) }

// ---- state

// ClientState returns the client side state (Starlette: client_state). It is
// CONNECTING until the handshake request was answered, CONNECTED after, and
// DISCONNECTED once the disconnect was delivered by a receive method.
func (ws *WebSocket) ClientState() WebSocketState {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	return ws.client
}

// ApplicationState returns the application side state (Starlette:
// application_state): CONNECTING before Accept, CONNECTED after, RESPONSE while
// a denial response is written and DISCONNECTED after Close, a denial response
// or a failed send.
func (ws *WebSocket) ApplicationState() WebSocketState {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	return ws.app
}

// ---- handshake

// Accept completes the handshake (Starlette: accept). The 101 response also
// carries the default headers of the server configuration, the headers given by
// AcceptHeaders and the selected subprotocol. Header names that are not valid
// HTTP tokens are dropped, and CR and LF in values become spaces.
//
// Security: any Origin may open the connection unless WebSocketConfig.CheckOrigin
// is set (uvicorn and Starlette behave the same). A WebSocket endpoint that
// authenticates with cookies or other ambient credentials must check the Origin
// header, otherwise any web page can open it on behalf of a logged in user
// (cross-site WebSocket hijacking).
//
// If the request is not a valid WebSocket handshake, the Origin is refused, or
// the subprotocol was not offered, the HTTP error response has already been
// written and the error is returned; the WebSocket is then DISCONNECTED. A
// cancelled ctx is returned without touching the connection. The handshake
// itself runs without holding the state lock; while it runs Close, Accept and
// SendDenialResponse fail with ErrWebSocketUsage and Abort defers the release
// until it ends.
func (ws *WebSocket) Accept(ctx context.Context, opts ...AcceptOption) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var ac acceptConfig
	for _, o := range opts {
		o.applyAccept(&ac)
	}
	cfg := ws.cfg
	if ac.server != nil {
		cfg = cfg.merge(*ac.server)
	}
	if err := cfg.Validate(); err != nil {
		return err
	}

	ws.mu.Lock()
	switch {
	case ws.handshaking:
		ws.mu.Unlock()
		return usageError("the handshake is already in progress")
	case ws.app == WebSocketConnecting:
	case ws.app == WebSocketDisconnected:
		ws.mu.Unlock()
		return disconnectedError(`cannot call "accept" once a close message has been sent`)
	default:
		app := ws.app
		ws.mu.Unlock()
		return usageError(`expected "send" or "close", but the WebSocket is already %s`, app)
	}
	ws.handshaking = true
	ws.mu.Unlock()

	header := cfg.Header.Clone()
	for k, vs := range ac.headers {
		if !validHeaderName(k) {
			continue
		}
		if header == nil {
			header = http.Header{}
		}
		for _, v := range vs {
			header.Add(k, v)
		}
	}
	o := wsproto.Options{
		MaxMessageSize: cfg.MaxMessageSize,
		MaxQueue:       cfg.MaxQueue,
		PingInterval:   cfg.PingInterval,
		PingTimeout:    cfg.PingTimeout,
		CloseTimeout:   cfg.CloseTimeout,
		Subprotocol:    ac.subprotocol,
		Header:         header,
		CheckOrigin:    cfg.CheckOrigin,
	}
	if cfg.Deflate != nil {
		o.Negotiate = wsproto.DeflateNegotiator(cfg.Deflate.options())
	}
	conn, err := wsproto.Upgrade(ws.w, ws.req, o)

	ws.mu.Lock()
	ws.handshaking = false
	if err != nil {
		// Upgrade wrote the error response (or closed the connection).
		ws.app, ws.client = WebSocketDisconnected, WebSocketDisconnected
		ws.mu.Unlock()
		var he *wsproto.HandshakeError
		if errors.As(err, &he) {
			return fmt.Errorf("fastapi: websocket handshake refused with %d: %w", he.Status, err)
		}
		return err
	}
	if ws.aborted {
		// Abort ran during the handshake: the connection is released now.
		ws.app, ws.client = WebSocketDisconnected, WebSocketDisconnected
		ws.mu.Unlock()
		conn.CloseNow()
		return disconnectedError("the WebSocket was released during the handshake")
	}
	ws.conn = conn
	ws.app, ws.client = WebSocketConnected, WebSocketConnected
	if cfg.Track != nil {
		// Track must not block; it runs under the lock so that Abort sees either
		// no registration or a complete one (and calls untrack exactly once).
		ws.untrack = cfg.Track(ws)
	}
	ws.mu.Unlock()
	return nil
}

// validHeaderName reports whether name is an HTTP token (RFC 9110 section 5.6.2).
func validHeaderName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c >= '0' && c <= '9', c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z':
		case c < 0x80 && strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0:
		default:
			return false
		}
	}
	return true
}

// SendDenialResponse refuses the handshake with an ordinary HTTP response
// (Starlette: send_denial_response, the "websocket.http.response" extension;
// the response classes replace the start and body messages). It is only allowed
// before Accept. The WebSocket is DISCONNECTED afterwards. The connection is
// closed after the response.
func (ws *WebSocket) SendDenialResponse(ctx context.Context, resp responses.Responder) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	ws.mu.Lock()
	switch {
	case ws.handshaking:
		ws.mu.Unlock()
		return usageError("the handshake is in progress")
	case ws.app == WebSocketConnecting:
	case ws.app == WebSocketDisconnected:
		ws.mu.Unlock()
		return disconnectedError(`cannot send a denial response once a close message has been sent`)
	default:
		ws.mu.Unlock()
		return usageError("a denial response can only be sent before the connection is accepted")
	}
	ws.app = WebSocketResponse
	ws.client = WebSocketConnected
	ws.mu.Unlock()

	ws.w.Header().Set("Connection", "close")
	err := resp.WriteResponse(ws.w, ws.req)

	ws.mu.Lock()
	ws.app, ws.client = WebSocketDisconnected, WebSocketDisconnected
	ws.mu.Unlock()
	return err
}

// ---- receive

// disconnectOf converts the error that ends ReadMessage into the disconnect the
// application sees.
func (ws *WebSocket) disconnectOf(err error) *WebSocketDisconnect {
	ws.mu.Lock()
	forced := ws.forced
	ws.mu.Unlock()
	if forced != nil {
		d := *forced
		return &d
	}
	var ce *wsproto.CloseError
	if errors.As(err, &ce) {
		code := ce.Code
		if code == wsproto.CloseAbnormal {
			// uvicorn: "1005 if the handshake completed, else 1006". WebSocket
			// only reads after the handshake.
			code = wsproto.CloseNoStatus
		}
		return &WebSocketDisconnect{Code: code, Reason: ce.Reason}
	}
	return &WebSocketDisconnect{Code: wsproto.CloseNoStatus}
}

// receive reads the next data message, ensuring valid state transitions
// (Starlette: receive_text / receive_bytes / receive_json).
func (ws *WebSocket) receive(ctx context.Context) (wsproto.MessageType, []byte, error) {
	ws.mu.Lock()
	if ws.app != WebSocketConnected {
		ws.mu.Unlock()
		return 0, nil, disconnectedError(`WebSocket is not connected. Need to call "Accept" first`)
	}
	if ws.client == WebSocketDisconnected {
		ws.mu.Unlock()
		return 0, nil, disconnectedError(`cannot call "receive" once a disconnect message has been received`)
	}
	conn := ws.conn
	ws.mu.Unlock()

	typ, data, err := conn.ReadMessage(ctx)
	if err == nil {
		return typ, data, nil
	}
	if cerr := ctx.Err(); cerr != nil && errors.Is(err, cerr) {
		return 0, nil, err
	}
	d := ws.disconnectOf(err)
	ws.mu.Lock()
	ws.client = WebSocketDisconnected
	ws.mu.Unlock()
	return 0, nil, d
}

func (ws *WebSocket) receiveType(ctx context.Context, want wsproto.MessageType) ([]byte, error) {
	typ, data, err := ws.receive(ctx)
	if err != nil {
		return nil, err
	}
	if typ != want {
		return nil, fmt.Errorf("%w: expected a %s message, got %s", ErrWebSocketMessageType, want, typ)
	}
	return data, nil
}

// ReceiveText receives a text message (Starlette: receive_text). It returns a
// *WebSocketDisconnect when the client disconnects.
func (ws *WebSocket) ReceiveText(ctx context.Context) (string, error) {
	data, err := ws.receiveType(ctx, wsproto.MessageText)
	return string(data), err
}

// ReceiveBytes receives a binary message (Starlette: receive_bytes).
func (ws *WebSocket) ReceiveBytes(ctx context.Context) ([]byte, error) {
	return ws.receiveType(ctx, wsproto.MessageBinary)
}

// ReceiveJSON receives a text message and decodes it as JSON into v (Starlette:
// receive_json). A message that is not valid JSON is an error and leaves the
// connection usable.
//
// For a *any the document is parsed like Python's json.loads: integers are int64
// or *big.Int, other numbers float64 (1e400 is +Inf), objects map[string]any; NaN
// and Infinity are rejected. Any other v is decoded with encoding/json (it is not
// validated by the schema decoder).
func (ws *WebSocket) ReceiveJSON(ctx context.Context, v any) error {
	return ws.ReceiveJSONMode(ctx, v, WebSocketModeText)
}

// ReceiveJSONMode is ReceiveJSON for a given mode (Starlette: receive_json(mode=)):
// with WebSocketModeBinary the JSON arrives in a binary message.
func (ws *WebSocket) ReceiveJSONMode(ctx context.Context, v any, mode WebSocketMode) error {
	want, err := modeType(mode)
	if err != nil {
		return err
	}
	data, err := ws.receiveType(ctx, want)
	if err != nil {
		return err
	}
	if want == wsproto.MessageBinary && !utf8.Valid(data) {
		return errors.New("fastapi: binary JSON message is not valid UTF-8")
	}
	if p, ok := v.(*any); ok && p != nil {
		// Python json.loads semantics (jsonx.Parse): int64 or *big.Int for
		// integers, float64 (1e400 is +Inf), map[string]any, []any. NaN and
		// Infinity literals are rejected.
		x, err := jsonx.Parse(data)
		if err != nil {
			return err
		}
		*p = x
		return nil
	}
	return jsonx.Unmarshal(data, v)
}

func modeType(mode WebSocketMode) (wsproto.MessageType, error) {
	switch mode {
	case WebSocketModeText:
		return wsproto.MessageText, nil
	case WebSocketModeBinary:
		return wsproto.MessageBinary, nil
	}
	return 0, usageError(`the mode argument should be text or binary`)
}

// iterate turns a receive function into an iterator that ends normally on a
// disconnect, whatever its code, like Starlette's iter_* generators. Other
// errors (a cancelled ctx, a wrong state, a decode error) are yielded once and
// end the iteration.
func iterate[T any](recv func() (T, error)) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		for {
			v, err := recv()
			if err != nil {
				var d *WebSocketDisconnect
				if !errors.As(err, &d) {
					var zero T
					yield(zero, err)
				}
				return
			}
			if !yield(v, nil) {
				return
			}
		}
	}
}

// IterText iterates text messages until the client disconnects (Starlette:
// iter_text). A normal disconnect ends the iteration without an error.
func (ws *WebSocket) IterText(ctx context.Context) iter.Seq2[string, error] {
	return iterate(func() (string, error) { return ws.ReceiveText(ctx) })
}

// IterBytes iterates binary messages (Starlette: iter_bytes).
func (ws *WebSocket) IterBytes(ctx context.Context) iter.Seq2[[]byte, error] {
	return iterate(func() ([]byte, error) { return ws.ReceiveBytes(ctx) })
}

// IterJSON iterates JSON text messages decoded into any (Starlette: iter_json).
// See the package function IterJSON to decode into a type.
func (ws *WebSocket) IterJSON(ctx context.Context) iter.Seq2[any, error] {
	return IterJSON[any](ctx, ws)
}

// IterJSON iterates JSON text messages decoded into T (Starlette: iter_json).
// A message that does not decode yields the error and ends the iteration.
func IterJSON[T any](ctx context.Context, ws *WebSocket) iter.Seq2[T, error] {
	return iterate(func() (T, error) {
		var v T
		err := ws.ReceiveJSON(ctx, &v)
		return v, err
	})
}

// ---- send

// send writes one data message, ensuring valid state transitions (Starlette:
// send). When the transport turns out to be gone the WebSocket becomes
// DISCONNECTED and a *WebSocketDisconnect with code 1006 is returned.
func (ws *WebSocket) send(ctx context.Context, typ wsproto.MessageType, data []byte) error {
	ws.mu.Lock()
	switch ws.app {
	case WebSocketConnected:
	case WebSocketDisconnected:
		ws.mu.Unlock()
		return disconnectedError(`cannot call "send" once a close message has been sent`)
	default:
		ws.mu.Unlock()
		return usageError(`expected the WebSocket to be accepted before sending, but it is %s`, ws.app)
	}
	conn := ws.conn
	ws.mu.Unlock()

	err := conn.WriteMessage(ctx, typ, data)
	if err == nil {
		return nil
	}
	if cerr := ctx.Err(); cerr != nil && errors.Is(err, cerr) {
		return err
	}
	ws.mu.Lock()
	ws.app = WebSocketDisconnected
	ws.mu.Unlock()
	return &WebSocketDisconnect{Code: wsproto.CloseAbnormal}
}

// SendText sends a text message (Starlette: send_text). A string that is not
// valid UTF-8 is ErrWebSocketUsage and nothing is sent (use SendBytes).
func (ws *WebSocket) SendText(ctx context.Context, s string) error {
	if !utf8.ValidString(s) {
		// A peer would fail the connection with 1007; nothing is sent.
		return usageError("a text message must be valid UTF-8")
	}
	return ws.send(ctx, wsproto.MessageText, []byte(s))
}

// SendBytes sends a binary message (Starlette: send_bytes).
func (ws *WebSocket) SendBytes(ctx context.Context, b []byte) error {
	return ws.send(ctx, wsproto.MessageBinary, b)
}

// SendJSON sends v as a compact JSON text message (Starlette: send_json). Like
// Python's json.dumps(ensure_ascii=False) it keeps non-ASCII characters as they
// are.
func (ws *WebSocket) SendJSON(ctx context.Context, v any) error {
	return ws.SendJSONMode(ctx, v, WebSocketModeText)
}

// SendJSONMode is SendJSON for a given mode (Starlette: send_json(mode=)).
func (ws *WebSocket) SendJSONMode(ctx context.Context, v any, mode WebSocketMode) error {
	typ, err := modeType(mode)
	if err != nil {
		return err
	}
	b, err := jsonx.Marshal(v)
	if err != nil {
		return err
	}
	return ws.send(ctx, typ, b)
}

// ---- close

func validCloseArgs(code int, reason string) error {
	if (code < 1000 || code > 1003) && (code < 1007 || code > 1014) && (code < 3000 || code > 4999) {
		return fmt.Errorf("%w: %w (%d)", ErrWebSocketUsage, wsproto.ErrInvalidCloseCode, code)
	}
	if len(reason) > 123 {
		return fmt.Errorf("%w: %w", ErrWebSocketUsage, wsproto.ErrCloseReasonTooLong)
	}
	if !utf8.ValidString(reason) {
		return usageError("the close reason must be valid UTF-8")
	}
	return nil
}

// Close closes the connection (Starlette: close). Code 1000 is the normal close;
// the code must be one that may be sent in a close frame (1000-1003,
// 1007-1014, 3000-4999) and reason at most 123 bytes of valid UTF-8; otherwise
// ErrWebSocketUsage is returned and nothing is sent.
//
// Before Accept, Close refuses the handshake with HTTP 403 and ignores code and
// reason (uvicorn does the same). After Accept it performs the closing handshake: it sends the close frame and waits
// for the peer's answer, at most the configured close timeout, and returns
// early with ctx's error when ctx ends (the transport is then dropped). A
// connection that is already gone is not an error. Close after Close is
// ErrWebSocketDisconnected.
func (ws *WebSocket) Close(ctx context.Context, code int, reason string) error {
	ws.mu.Lock()
	switch {
	case ws.handshaking:
		ws.mu.Unlock()
		return usageError("the handshake is in progress")
	case ws.app == WebSocketConnecting:
		// uvicorn ignores code and reason when the handshake is refused.
		ws.app, ws.client = WebSocketDisconnected, WebSocketDisconnected
		ws.mu.Unlock()
		wsconfig.Refuse(ws.req.Context(), code, reason)
		writeStatus(ws.w, http.StatusForbidden, "")
		return nil
	case ws.app == WebSocketConnected:
		if err := validCloseArgs(code, reason); err != nil {
			ws.mu.Unlock()
			return err
		}
	case ws.app == WebSocketDisconnected:
		ws.mu.Unlock()
		return disconnectedError(`cannot call "close" once a close message has been sent`)
	default:
		ws.mu.Unlock()
		return usageError("a denial response is being sent")
	}
	ws.app = WebSocketDisconnected
	conn := ws.conn
	ws.mu.Unlock()

	err := closeConn(ctx, conn, code, reason)
	if errors.Is(err, wsproto.ErrCloseTimeout) {
		// The peer did not answer; the transport is closed. uvicorn does not
		// wait for the answer at all.
		return nil
	}
	return err
}

// closeConn runs the closing handshake: the close frame is always sent, and the wait for
// the peer's answer ends with ctx (the transport is then dropped).
func closeConn(ctx context.Context, conn *wsproto.Conn, code int, reason string) error {
	return conn.CloseContext(ctx, code, reason)
}

// Shutdown closes the connection on behalf of the server (uvicorn sends 1012 on
// shutdown). It may be called from any goroutine. The client receives a close
// frame with code and reason, and the application sees a *WebSocketDisconnect
// with the same code from its receive methods; sends fail with a disconnect of
// code 1006 once the close frame is out. Shutdown waits for the peer's answer
// like Close, at most the configured close timeout, and returns an error when
// none arrives in time. The close frame is always sent, also when ctx is done
// already; ctx only bounds the wait for the answer: Shutdown returns ctx's error
// when ctx ends first (the transport is then dropped), so that a server can bound
// the wait by the time left of its graceful shutdown. Before Accept it returns
// ErrWebSocketUsage (the server answers those handshakes with an HTTP error
// itself).
func (ws *WebSocket) Shutdown(ctx context.Context, code int, reason string) error {
	if err := validCloseArgs(code, reason); err != nil {
		return err
	}
	ws.mu.Lock()
	conn := ws.conn
	if conn == nil {
		ws.mu.Unlock()
		return usageError("the WebSocket is not connected")
	}
	if ws.forced == nil {
		ws.forced = &WebSocketDisconnect{Code: code, Reason: reason}
	}
	ws.mu.Unlock()
	return closeConn(ctx, conn, code, reason)
}

// Abort releases the WebSocket: it drops the transport without a closing
// handshake, as uvicorn does when the application returns, and runs the untrack
// function of the server configuration. When the handshake was never answered
// it first answers 500, like uvicorn ("ASGI callable returned without
// completing handshake"). The handler that created the WebSocket must call it
// when it returns (defer ws.Abort()); it is idempotent and safe for concurrent
// use.
func (ws *WebSocket) Abort() { ws.abort(true) }

// abort is Abort. answer500 says whether a handshake that was never answered gets the
// 500 response written here; a route that is raising an error to the server-error layer
// passes false, so that the layer writes the response (its own 500 page, or the handler
// of the app) and nothing is lost when it then aborts the connection.
func (ws *WebSocket) abort(answer500 bool) {
	ws.mu.Lock()
	if ws.aborted {
		ws.mu.Unlock()
		return
	}
	ws.aborted = true
	pending := ws.app == WebSocketConnecting && !ws.handshaking
	if pending {
		ws.app, ws.client = WebSocketDisconnected, WebSocketDisconnected
	}
	conn, untrack := ws.conn, ws.untrack
	ws.untrack = nil
	ws.mu.Unlock()

	if pending && answer500 {
		writeStatus(ws.w, http.StatusInternalServerError, "Internal Server Error")
	}
	if conn != nil {
		conn.CloseNow()
	}
	if untrack != nil {
		untrack()
	}
}

// writeStatus writes a small final text response that closes the connection
// (the 403 and 500 that uvicorn sends for a refused or failed handshake).
func writeStatus(w http.ResponseWriter, status int, body string) {
	h := w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Content-Length", strconv.Itoa(len(body)))
	h.Set("Connection", "close")
	w.WriteHeader(status)
	if body != "" {
		_, _ = io.WriteString(w, body)
	}
}
