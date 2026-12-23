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
