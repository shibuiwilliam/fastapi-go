package wsproto

import (
	"bufio"
	"bytes"
	"crypto/sha1" //nolint:gosec // mandated by RFC 6455 section 4.2.2
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// handshakeGUID is the constant from RFC 6455 section 1.3.
const handshakeGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

// AcceptKey computes the Sec-WebSocket-Accept value for a
// Sec-WebSocket-Key (RFC 6455 section 4.2.2).
func AcceptKey(key string) string {
	h := sha1.New() //nolint:gosec // see handshakeGUID
	h.Write([]byte(key))
	h.Write([]byte(handshakeGUID))
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

// Subprotocols returns the subprotocols offered by the client in the
// Sec-WebSocket-Protocol header(s), in order. It corresponds to the
// "subprotocols" key of the ASGI websocket scope.
func Subprotocols(r *http.Request) []string {
	return headerTokens(r.Header, "Sec-WebSocket-Protocol")
}

// HandshakeError describes a refused handshake. [Upgrade] has already written
// the corresponding HTTP response when it returns one.
type HandshakeError struct {
	Status  int
	Message string
	// Header holds the extra response headers that were sent.
	Header http.Header
}

// Error implements error.
func (e *HandshakeError) Error() string {
	return fmt.Sprintf("websocket: handshake refused: %d %s", e.Status, e.Message)
}

// Upgrade validates a WebSocket handshake request (RFC 6455 section 4.2.1),
// takes over the connection and returns the server side [Conn]. It needs an
// HTTP/1.1 request and a ResponseWriter that implements [http.Hijacker];
// WebSockets over HTTP/2 (RFC 8441) are not supported.
//
// On failure Upgrade writes the error response (400, 403, 405, 426 or 500),
// returns a *HandshakeError and leaves nothing for the caller to do. To
// deny a handshake yourself (uvicorn's "websocket.close before accept" is
// 403, a denial response is any status) write a normal response and do not
// call Upgrade.
func Upgrade(w http.ResponseWriter, r *http.Request, opts Options) (*Conn, error) {
	if err := checkRequest(r, opts); err != nil {
		return nil, reject(w, err)
	}
	if err := checkResponseText(opts); err != nil {
		return nil, reject(w, err)
	}
	var ext Extension
	var extHeader string
	if opts.Negotiate != nil {
		var err error
		ext, extHeader, err = opts.Negotiate(r.Header.Values("Sec-WebSocket-Extensions"))
		if err != nil {
			return nil, reject(w, &HandshakeError{Status: http.StatusBadRequest, Message: err.Error()})
		}
		if ext == nil {
			extHeader = ""
		}
		if hasControl(extHeader) {
			return nil, reject(w, &HandshakeError{Status: http.StatusInternalServerError,
				Message: "the extension header has a control character"})
		}
	}
	var resp bytes.Buffer
	resp.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n")
	resp.WriteString("Sec-WebSocket-Accept: " + AcceptKey(r.Header.Get("Sec-WebSocket-Key")) + "\r\n")
	if opts.Subprotocol != "" {
		resp.WriteString("Sec-WebSocket-Protocol: " + sanitize(opts.Subprotocol) + "\r\n")
	}
	if extHeader != "" {
		resp.WriteString("Sec-WebSocket-Extensions: " + sanitize(extHeader) + "\r\n")
	}
	extra := opts.Header.Clone()
	for _, k := range []string{"Upgrade", "Connection", "Sec-WebSocket-Accept", "Sec-WebSocket-Protocol",
		"Sec-WebSocket-Extensions", "Content-Length", "Transfer-Encoding"} {
		extra.Del(k)
	}
	if err := extra.Write(&resp); err != nil {
		return nil, reject(w, &HandshakeError{Status: http.StatusInternalServerError, Message: err.Error()})
	}
	resp.WriteString("\r\n")

	// ResponseController finds the Hijacker through Unwrap() chains, so
	// middleware that wraps the ResponseWriter does not break the upgrade.
	nc, brw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		msg := err.Error()
		if errors.Is(err, http.ErrNotSupported) {
			msg = "the ResponseWriter does not support hijacking"
		}
		return nil, reject(w, &HandshakeError{Status: http.StatusInternalServerError, Message: msg})
	}
	// The server's read/write timeouts must not apply to the upgraded
	// connection, but the 101 itself must not hang forever.
	_ = nc.SetDeadline(time.Now().Add(writeTimeoutOf(opts)))
	if _, err := nc.Write(resp.Bytes()); err != nil {
		nc.Close()
		return nil, err
	}
	_ = nc.SetDeadline(time.Time{})
	opts.Extension = ext
	return NewConn(nc, detachReader(nc, brw.Reader), RoleServer, opts), nil
}

// detachReader returns a reader of the hijacked connection that does not read through
// the reader that net/http made. net/http cancels the context of the request when a
// read through its reader fails (the peer is gone, or the connection was closed), which
// would end a handler's ReadMessage with the cancellation of the handshake request in
// place of the close error. The bytes that the reader already holds (a client may send
// frames right behind the handshake) are read first.
func detachReader(nc net.Conn, br *bufio.Reader) *bufio.Reader {
	buffered, _ := br.Peek(br.Buffered())
	if len(buffered) == 0 {
		return bufio.NewReader(nc)
	}
	return bufio.NewReader(io.MultiReader(bytes.NewReader(bytes.Clone(buffered)), nc))
}

func writeTimeoutOf(opts Options) time.Duration {
	if opts.CloseTimeout > 0 {
		return opts.CloseTimeout
	}
	return DefaultCloseTimeout
}

// hasControl reports whether s has a control character other than CR, LF and tab: the
// bytes below 0x20 and 0x7f. (CR and LF are turned into spaces where the response is
// written, and tab is legal in a header value.)
func hasControl(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i]; (c < 0x20 && c != '\t' && c != '\r' && c != '\n') || c == 0x7f {
			return true
		}
	}
	return false
}

// checkResponseText refuses the values of the 101 response that the caller chose
// (Options.Subprotocol and Options.Header) when they have a control character: such a
// value would be sent to the client as it is, and a client or proxy may read it as
// something else. The handshake fails with 500, the status for a bad choice of the
// application, as for a subprotocol that the client did not offer.
func checkResponseText(opts Options) *HandshakeError {
	bad := hasControl(opts.Subprotocol)
	for k, vs := range opts.Header {
		if hasControl(k) {
			bad = true
		}
		for _, v := range vs {
			if hasControl(v) {
				bad = true
			}
		}
	}
	if bad {
		return &HandshakeError{Status: http.StatusInternalServerError,
			Message: "a handshake response header has a control character"}
	}
	return nil
}

func sanitize(s string) string {
	return strings.NewReplacer("\r", " ", "\n", " ").Replace(s)
}

// checkRequest validates the handshake request per RFC 6455 section 4.2.1.
func checkRequest(r *http.Request, opts Options) *HandshakeError {
	if r.Method != http.MethodGet {
		return &HandshakeError{Status: http.StatusMethodNotAllowed, Message: "WebSocket handshake requires GET",
			Header: http.Header{"Allow": {http.MethodGet}}}
	}
	if r.ProtoMajor != 1 || r.ProtoMinor < 1 {
		return &HandshakeError{Status: http.StatusBadRequest,
			Message: "WebSocket requires HTTP/1.1 (WebSocket over HTTP/2 is not supported)"}
	}
	upgradeHdr := http.Header{"Upgrade": {"websocket"}, "Connection": {"Upgrade"}}
	if !hasToken(r.Header, "Connection", "upgrade") || !hasToken(r.Header, "Upgrade", "websocket") {
		return &HandshakeError{Status: http.StatusUpgradeRequired, Message: "Upgrade Required", Header: upgradeHdr}
	}
	if !hasToken(r.Header, "Sec-WebSocket-Version", "13") {
		upgradeHdr.Set("Sec-WebSocket-Version", "13")
		return &HandshakeError{Status: http.StatusUpgradeRequired, Message: "unsupported WebSocket version, expected 13",
			Header: upgradeHdr}
	}
	key := r.Header.Get("Sec-WebSocket-Key")
	if raw, err := base64.StdEncoding.DecodeString(key); err != nil || len(raw) != 16 {
		return &HandshakeError{Status: http.StatusBadRequest, Message: "missing or invalid Sec-WebSocket-Key"}
	}
	if opts.CheckOrigin != nil && !opts.CheckOrigin(r) {
		return &HandshakeError{Status: http.StatusForbidden, Message: "origin not allowed"}
	}
	if opts.Subprotocol != "" {
		found := false
		for _, p := range Subprotocols(r) {
			if p == opts.Subprotocol {
				found = true
				break
			}
		}
		if !found {
			return &HandshakeError{Status: http.StatusInternalServerError,
				Message: "selected subprotocol was not offered by the client"}
		}
	}
	return nil
}

func reject(w http.ResponseWriter, he *HandshakeError) error {
	h := w.Header()
	for k, v := range he.Header {
		h[k] = v
	}
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(he.Status)
	fmt.Fprintln(w, he.Message)
	return he
}

// headerTokens returns all comma separated tokens of the named header, in
// order, with surrounding whitespace removed and empty tokens dropped.
func headerTokens(h http.Header, name string) []string {
	var out []string
	for _, v := range h.Values(name) {
		for _, tok := range strings.Split(v, ",") {
			if tok = strings.TrimSpace(tok); tok != "" {
				out = append(out, tok)
			}
		}
	}
	return out
}

func hasToken(h http.Header, name, token string) bool {
	for _, t := range headerTokens(h, name) {
		if strings.EqualFold(t, token) {
			return true
		}
	}
	return false
}
