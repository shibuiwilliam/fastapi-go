package wsproto

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAcceptKey(t *testing.T) {
	t.Parallel()
	// RFC 6455 section 1.3.
	if got := AcceptKey("dGhlIHNhbXBsZSBub25jZQ=="); got != "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=" {
		t.Fatalf("got %q", got)
	}
}

func TestSubprotocols(t *testing.T) {
	t.Parallel()
	h := http.Header{}
	h.Add("Sec-WebSocket-Protocol", "chat, superchat")
	h.Add("Sec-WebSocket-Protocol", " v2 ,,")
	got := strings.Join(Subprotocols(&http.Request{Header: h}), "|")
	if got != "chat|superchat|v2" {
		t.Fatalf("got %q", got)
	}
	if n := len(Subprotocols(&http.Request{Header: http.Header{}})); n != 0 {
		t.Fatalf("got %d", n)
	}
}

const goodKey = "dGhlIHNhbXBsZSBub25jZQ=="

func goodHeaders() http.Header {
	return http.Header{
		"Connection":            {"Upgrade"},
		"Upgrade":               {"websocket"},
		"Sec-Websocket-Key":     {goodKey},
		"Sec-Websocket-Version": {"13"},
	}
}

// handshake sends a raw upgrade request and returns the response.
func handshake(t *testing.T, srv *httptest.Server, method string, h http.Header) (net.Conn, *bufio.Reader, *http.Response) {
	t.Helper()
	nc, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { nc.Close() })
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s /ws?x=1 HTTP/1.1\r\nHost: example.test\r\n", method)
	for k, vs := range h {
		for _, v := range vs {
			fmt.Fprintf(&sb, "%s: %s\r\n", k, v)
		}
	}
	sb.WriteString("\r\n")
	nc.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := nc.Write([]byte(sb.String())); err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(nc)
	resp, err := http.ReadResponse(br, &http.Request{Method: method})
	if err != nil {
		t.Fatal(err)
	}
	return nc, br, resp
}

func echoHandler(opts func(*http.Request) Options) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := Upgrade(w, r, opts(r))
		if err != nil {
			return
		}
		defer c.CloseNow()
		for {
			typ, data, err := c.ReadMessage(context.Background())
			if err != nil {
				return
			}
			if err := c.WriteMessage(context.Background(), typ, data); err != nil {
				return
			}
		}
	})
}

func TestUpgradeSuccess(t *testing.T) {
	defer leakCheck(t)()
	var offered []string
	srv := httptest.NewServer(echoHandler(func(r *http.Request) Options {
		offered = Subprotocols(r)
		return Options{
			Subprotocol: "chat",
			Header:      http.Header{"Server": {"fastapi-go"}, "X-Custom": {"a\r\nInjected: 1"}, "Upgrade": {"evil"}},
		}
	}))
	defer srv.Close()
	h := goodHeaders()
	h.Set("Connection", "keep-alive, UPGRADE")
	h.Set("Upgrade", "WebSocket")
	h.Set("Sec-WebSocket-Protocol", "superchat, chat")
	nc, br, resp := handshake(t, srv, "GET", h)
	if resp.StatusCode != 101 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if resp.Header.Get("Sec-WebSocket-Accept") != "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=" {
		t.Errorf("accept: %q", resp.Header.Get("Sec-WebSocket-Accept"))
	}
	if resp.Header.Get("Sec-WebSocket-Protocol") != "chat" || resp.Header.Get("Server") != "fastapi-go" {
		t.Errorf("headers: %v", resp.Header)
	}
	if resp.Header.Get("Injected") != "" || resp.Header.Get("Upgrade") != "websocket" {
		t.Errorf("unsafe header handling: %v", resp.Header)
	}
	if strings.Join(offered, ",") != "superchat,chat" {
		t.Errorf("offered: %v", offered)
	}
	cli := NewConn(nc, br, RoleClient, Options{})
	if cli.Subprotocol() != "" {
		t.Errorf("client Options carried no subprotocol")
	}
	mustWrite(t, cli, MessageText, []byte("hi"))
	typ, data := mustRead(t, cli)
	if typ != MessageText || string(data) != "hi" {
		t.Fatalf("echo: %v %q", typ, data)
	}
	if err := cli.Close(CloseNormal, "done"); err != nil {
		t.Fatalf("close: %v", err)
	}
}

func TestUpgradeFailures(t *testing.T) {
	defer leakCheck(t)()
	errc := make(chan error, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		opts := Options{}
		switch r.URL.Query().Get("mode") {
		case "origin":
			opts.CheckOrigin = func(r *http.Request) bool { return r.Header.Get("Origin") == "https://ok.test" }
		case "badsub":
			opts.Subprotocol = "nope"
		}
		_, err := Upgrade(w, r, opts)
		errc <- err
	}))
	defer srv.Close()
	mod := func(f func(http.Header)) http.Header {
		h := goodHeaders()
		f(h)
		return h
	}
	cases := []struct {
		name   string
		method string
		query  string
		h      http.Header
		status int
		check  func(*http.Response)
	}{
		{"wrong method", "POST", "", goodHeaders(), 405, func(r *http.Response) {
			if r.Header.Get("Allow") != "GET" {
				t.Errorf("Allow: %q", r.Header.Get("Allow"))
			}
		}},
		{"missing upgrade", "GET", "", mod(func(h http.Header) { h.Del("Upgrade") }), 426, nil},
		{"wrong upgrade", "GET", "", mod(func(h http.Header) { h.Set("Upgrade", "h2c") }), 426, nil},
		{"missing connection", "GET", "", mod(func(h http.Header) { h.Del("Connection") }), 426, nil},
		{"connection without upgrade", "GET", "", mod(func(h http.Header) { h.Set("Connection", "keep-alive") }), 426, nil},
		{"missing version", "GET", "", mod(func(h http.Header) { h.Del("Sec-WebSocket-Version") }), 426, func(r *http.Response) {
			if r.Header.Get("Sec-WebSocket-Version") != "13" {
				t.Errorf("version header: %v", r.Header)
			}
		}},
		{"old version", "GET", "", mod(func(h http.Header) { h.Set("Sec-WebSocket-Version", "8") }), 426, func(r *http.Response) {
			if r.Header.Get("Sec-WebSocket-Version") != "13" {
				t.Errorf("version header: %v", r.Header)
			}
		}},
		{"missing key", "GET", "", mod(func(h http.Header) { h.Del("Sec-WebSocket-Key") }), 400, nil},
		{"key not base64", "GET", "", mod(func(h http.Header) { h.Set("Sec-WebSocket-Key", "!!!") }), 400, nil},
		{"key wrong length", "GET", "", mod(func(h http.Header) { h.Set("Sec-WebSocket-Key", "YWJj") }), 400, nil},
		{"origin rejected", "GET", "?mode=origin", mod(func(h http.Header) { h.Set("Origin", "https://evil.test") }), 403, nil},
		{"subprotocol not offered", "GET", "?mode=badsub", goodHeaders(), 500, nil},
	}
	for _, c := range cases {
		nc, err := net.Dial("tcp", srv.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		var sb strings.Builder
		fmt.Fprintf(&sb, "%s /ws%s HTTP/1.1\r\nHost: x\r\nConnection-Dummy: 1\r\n", c.method, c.query)
		for k, vs := range c.h {
			for _, v := range vs {
				fmt.Fprintf(&sb, "%s: %s\r\n", k, v)
			}
		}
		sb.WriteString("\r\n")
		nc.SetDeadline(time.Now().Add(5 * time.Second))
		nc.Write([]byte(sb.String()))
		resp, err := http.ReadResponse(bufio.NewReader(nc), &http.Request{Method: c.method})
		nc.Close()
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		upgradeErr := <-errc
		if resp.StatusCode != c.status {
			t.Errorf("%s: status %d want %d", c.name, resp.StatusCode, c.status)
		}
		var he *HandshakeError
		if !errors.As(upgradeErr, &he) || he.Status != c.status {
			t.Errorf("%s: err %v", c.name, upgradeErr)
		}
		if c.check != nil {
			c.check(resp)
		}
	}
}

func TestUpgradeNotHijackable(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder() // does not implement http.Hijacker
	r := httptest.NewRequest("GET", "/ws", nil)
	r.Header = goodHeaders()
	_, err := Upgrade(rec, r, Options{})
	var he *HandshakeError
	if !errors.As(err, &he) || he.Status != 500 || rec.Code != 500 {
		t.Fatalf("err=%v code=%d", err, rec.Code)
	}
}

func TestUpgradeRejectsHTTP2(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/ws", nil)
	r.Header = goodHeaders()
	r.Proto, r.ProtoMajor, r.ProtoMinor = "HTTP/2.0", 2, 0
	_, err := Upgrade(rec, r, Options{})
	var he *HandshakeError
	if !errors.As(err, &he) || he.Status != 400 {
		t.Fatalf("err=%v", err)
	}
}

func TestUpgradeNegotiateHook(t *testing.T) {
	defer leakCheck(t)()
	srv := httptest.NewServer(echoHandler(func(r *http.Request) Options {
		return Options{Negotiate: func(offers []string) (Extension, string, error) {
			for _, o := range offers {
				if strings.HasPrefix(o, "x-test") {
					return xorExt{}, "x-test", nil
				}
			}
			return nil, "", nil
		}}
	}))
	defer srv.Close()
	h := goodHeaders()
	h.Set("Sec-WebSocket-Extensions", "x-test; foo=1")
	nc, br, resp := handshake(t, srv, "GET", h)
	if resp.StatusCode != 101 || resp.Header.Get("Sec-WebSocket-Extensions") != "x-test" {
		t.Fatalf("status=%d headers=%v", resp.StatusCode, resp.Header)
	}
	cli := NewConn(nc, br, RoleClient, Options{Extension: xorExt{}})
	mustWrite(t, cli, MessageBinary, []byte("compress me"))
	typ, data := mustRead(t, cli)
	if typ != MessageBinary || string(data) != "compress me" {
		t.Fatalf("got %v %q", typ, data)
	}
	cli.Close(CloseNormal, "")
}

// A control character other than CR, LF and tab in the subprotocol, in a header value or
// in the extension header fails the handshake with 500 instead of being written to the
// client (P13-09). CR and LF are still turned into spaces, and tab is kept.
func TestUpgradeRejectsControlCharacters(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		opts Options
		want int
	}{
		{"header value NUL", Options{Header: http.Header{"X-A": {"a\x00b"}}}, 500},
		{"header value ESC", Options{Header: http.Header{"X-A": {"a\x1bb"}}}, 500},
		{"header value DEL", Options{Header: http.Header{"X-A": {"a\x7fb"}}}, 500},
		{"header key control", Options{Header: http.Header{"X-\x01": {"a"}}}, 500},
		{"subprotocol", Options{Subprotocol: "cha\x01t"}, 500},
		{"extension header", Options{Negotiate: func([]string) (Extension, string, error) { return xorExt{}, "x\x00", nil }}, 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rec := httptest.NewRecorder()
			r := httptest.NewRequest("GET", "/ws", nil)
			r.Header = goodHeaders()
			r.Header.Set("Sec-WebSocket-Protocol", "cha\x01t")
			_, err := Upgrade(rec, r, tc.opts)
			var he *HandshakeError
			if !errors.As(err, &he) || he.Status != tc.want || rec.Code != tc.want {
				t.Fatalf("err=%v code=%d", err, rec.Code)
			}
			if !strings.Contains(he.Message, "control character") { // not the recorder's "cannot hijack"
				t.Fatalf("rejected for another reason: %v", he)
			}
			if rec.Result().Header.Get("Upgrade") != "" {
				t.Fatalf("the handshake went on: %v", rec.Result().Header)
			}
		})
	}
}

func TestHasControl(t *testing.T) {
	t.Parallel()
	for s, want := range map[string]bool{"": false, "plain text": false, "tab\there": false, "cr\r\nlf": false,
		"nul\x00": true, "bell\a": true, "esc\x1b": true, "del\x7f": true, "café": false, "\u0085": false} {
		if got := hasControl(s); got != want {
			t.Errorf("hasControl(%q) = %v, want %v", s, got, want)
		}
	}
}

// net/http cancels the context of a request when a read of its connection fails, also
// after Hijack when the reader of the hijacked connection is the one that net/http
// made. The Conn of Upgrade must not read through it: a client that goes away must be
// reported by ReadMessage as a lost transport, not as the cancellation of the context of
// the handshake request (which a handler that passes that context to ReadMessage
// would see instead, half of the time).
func TestUpgradeLostTransportDoesNotCancelTheRequest(t *testing.T) {
	t.Parallel()
	type result struct {
		err    error
		ctxErr error
	}
	got := make(chan result, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := Upgrade(w, r, Options{})
		if err != nil {
			got <- result{err: err}
			return
		}
		defer c.CloseNow()
		_, _, err = c.ReadMessage(r.Context())
		got <- result{err: err, ctxErr: r.Context().Err()}
	}))
	defer srv.Close()
	nc, _, resp := handshake(t, srv, http.MethodGet, goodHeaders())
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("status %d", resp.StatusCode)
	}
	nc.Close() // no close frame: the transport is lost
	select {
	case res := <-got:
		var ce *CloseError
		if !errors.As(res.err, &ce) || ce.Code != CloseAbnormal {
			t.Errorf("ReadMessage error = %v, want a CloseError with 1006", res.err)
		}
		if res.ctxErr != nil {
			t.Errorf("the request context was cancelled by the read of the hijacked connection: %v", res.ctxErr)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timeout")
	}
}

// A client may send its first frame in the same write as the handshake request: the
// bytes that net/http already read are not lost when the connection is detached from it.
func TestUpgradeKeepsBytesReadAheadWithTheHandshake(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(echoHandler(func(*http.Request) Options { return Options{} }))
	defer srv.Close()
	nc, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	req := "GET /ws HTTP/1.1\r\nHost: example.test\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n" +
		"Sec-WebSocket-Version: 13\r\nSec-WebSocket-Key: " + goodKey + "\r\n\r\n"
	// A masked text frame "hi" with a zero mask, right behind the request.
	_ = nc.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := nc.Write(append([]byte(req), 0x81, 0x82, 0, 0, 0, 0, 'h', 'i')); err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(nc)
	if _, err := http.ReadResponse(br, &http.Request{Method: http.MethodGet}); err != nil {
		t.Fatal(err)
	}
	f := readRaw(t, br)
	if f.op != OpText || string(f.payload) != "hi" {
		t.Fatalf("echo = %+v", f)
	}
}
