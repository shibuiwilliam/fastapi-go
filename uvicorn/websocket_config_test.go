package uvicorn

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

// P9-08: the --ws-* options of the server reach the WebSocket routes of an App through
// the request context, over a real listener (uvicorn.Run) and a real client socket. The
// protocol details are wsproto's and the pipe based tests of websocket_test.go; these
// tests show that the options of a Config arrive, that a route can override them with
// AcceptConfig, and that without a server (plain net/http) the defaults of
// fastapi.WebSocketConfig apply.

// wsEchoApp has an echo route per way of accepting: "/ws" as the server configured it,
// "/own" with a route configuration, and "/small" with a smaller message limit.
func wsEchoApp(t *testing.T, own fastapi.WebSocketConfig) *fastapi.App {
	t.Helper()
	echo := func(opts ...fastapi.AcceptOption) func(context.Context, *fastapi.WebSocket, struct{}) error {
		return func(ctx context.Context, ws *fastapi.WebSocket, _ struct{}) error {
			if err := ws.Accept(ctx, opts...); err != nil {
				return err
			}
			for {
				s, err := ws.ReceiveText(ctx)
				if err != nil {
					return err // a *WebSocketDisconnect ends the route quietly
				}
				if err := ws.SendText(ctx, s); err != nil {
					return err
				}
			}
		}
	}
	app := fastapi.New()
	fastapi.WebSocketRoute(app, "/ws", echo(), fastapi.Name("ws"))
	fastapi.WebSocketRoute(app, "/own", echo(fastapi.AcceptConfig(own)), fastapi.Name("own"))
	return app
}

// wsHandshake dials path with the extensions offered and returns the 101 response and the
// connection (the deadline keeps a failure from hanging the test).
func wsHandshake(t *testing.T, addr, path, extensions string) (net.Conn, *bufio.Reader, *http.Response) {
	t.Helper()
	nc, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { nc.Close() })
	_ = nc.SetDeadline(time.Now().Add(15 * time.Second))
	req := "GET " + path + " HTTP/1.1\r\nHost: " + addr + "\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n" +
		"Sec-WebSocket-Version: 13\r\nSec-WebSocket-Key: " + wsKey + "\r\n"
	if extensions != "" {
		req += "Sec-WebSocket-Extensions: " + extensions + "\r\n"
	}
	if _, err := nc.Write([]byte(req + "\r\n")); err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(nc)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodGet})
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("%s: status %d, want 101", path, resp.StatusCode)
	}
	return nc, br, resp
}

// wsEcho sends msg and requires it back.
func wsEcho(t *testing.T, nc net.Conn, br *bufio.Reader, msg string) {
	t.Helper()
	if err := writeMasked(nc, 0x1, []byte(msg)); err != nil {
		t.Fatal(err)
	}
	if f, err := readFrame(br); err != nil || f.op != 0x1 || string(f.payload) != msg {
		t.Fatalf("echo %+v err %v, want %q", f, err, msg)
	}
}

// wsExpectClose reads until the close frame and requires its code (pings are skipped).
func wsExpectClose(t *testing.T, br *bufio.Reader, code int, reason string) {
	t.Helper()
	for {
		f, err := readFrame(br)
		if err != nil {
			t.Fatalf("read: %v, want a close with %d", err, code)
		}
		if f.op == opPing {
			continue
		}
		if f.op != opClose || closeCode(f) != code {
			t.Fatalf("frame %+v, want close %d", f, code)
		}
		if reason != "" && string(f.payload[2:]) != reason {
			t.Fatalf("close reason %q, want %q", f.payload[2:], reason)
		}
		return
	}
}

// --ws-max-size: a message beyond it closes the connection with 1009; one within it is
// echoed. A route's AcceptConfig can raise or lower it for itself.
func TestRunWSMaxSizeReachesTheRoute(t *testing.T) {
	app := wsEchoApp(t, fastapi.WebSocketConfig{MaxMessageSize: 64})
	r := startRun(t, app, Config{WSMaxSize: 16, WSPingInterval: -1, NoWSPerMessageDeflate: true})

	nc, br, _ := wsHandshake(t, r.addr, "/ws", "")
	wsEcho(t, nc, br, "0123456789abcdef") // 16 bytes: at the limit
	if err := writeMasked(nc, 0x1, []byte("0123456789abcdefX")); err != nil {
		t.Fatal(err)
	}
	wsExpectClose(t, br, 1009, "")

	// The route that sets its own limit is not held to the server's.
	nc, br, _ = wsHandshake(t, r.addr, "/own", "")
	wsEcho(t, nc, br, strings.Repeat("a", 64))
	if err := writeMasked(nc, 0x1, []byte(strings.Repeat("a", 65))); err != nil {
		t.Fatal(err)
	}
	wsExpectClose(t, br, 1009, "")
}

// --ws-per-message-deflate: the extension is negotiated when it is on (the default) and
// the offer is made, and it is not in the 101 response when it is off or not offered.
func TestRunWSPerMessageDeflateInTheHandshake(t *testing.T) {
	const offer = "permessage-deflate"
	tests := []struct {
		name    string
		cfg     Config
		offer   string
		wantExt bool
	}{
		{"default on", Config{WSPingInterval: -1}, offer, true},
		{"off", Config{WSPingInterval: -1, NoWSPerMessageDeflate: true}, offer, false},
		{"on but not offered", Config{WSPingInterval: -1}, "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := startRun(t, wsEchoApp(t, fastapi.WebSocketConfig{}), tc.cfg)
			_, _, resp := wsHandshake(t, r.addr, "/ws", tc.offer)
			got := resp.Header.Get("Sec-WebSocket-Extensions")
			if tc.wantExt != strings.HasPrefix(got, offer) {
				t.Errorf("Sec-WebSocket-Extensions = %q, want negotiated = %v", got, tc.wantExt)
			}
		})
	}
}

// A route's AcceptConfig turns permessage-deflate on where the server has it off.
func TestRunWSAcceptConfigDeflate(t *testing.T) {
	app := wsEchoApp(t, fastapi.WebSocketConfig{Deflate: &fastapi.WebSocketDeflate{}})
	r := startRun(t, app, Config{WSPingInterval: -1, NoWSPerMessageDeflate: true})
	_, _, resp := wsHandshake(t, r.addr, "/ws", "permessage-deflate")
	if got := resp.Header.Get("Sec-WebSocket-Extensions"); got != "" {
		t.Errorf("/ws: extensions %q, the server has deflate off", got)
	}
	_, _, resp = wsHandshake(t, r.addr, "/own", "permessage-deflate")
	if got := resp.Header.Get("Sec-WebSocket-Extensions"); !strings.HasPrefix(got, "permessage-deflate") {
		t.Errorf("/own: extensions %q, want permessage-deflate", got)
	}
}

// --ws-ping-interval and --ws-ping-timeout: the server pings, and a client that does not
// answer is failed with 1011 "keepalive ping timeout"; the connection that answers stays.
// Real time, with margins: the interval is 100 ms, the timeout 300 ms.
func TestRunWSPingTimeoutDisconnectsAClientThatDoesNotPong(t *testing.T) {
	o := newOutcome()
	r := startRun(t, o.handler(), Config{WSPingInterval: 100 * time.Millisecond, WSPingTimeout: 300 * time.Millisecond})
	nc, br, _ := wsHandshake(t, r.addr, "/", "")
	start := time.Now()
	f, err := readFrame(br)
	if err != nil || f.op != opPing {
		t.Fatalf("frame %+v err %v, want a ping", f, err)
	}
	if d := time.Since(start); d < 50*time.Millisecond {
		t.Errorf("the first ping came after %v, want about the interval", d)
	}
	wsExpectClose(t, br, 1011, "keepalive ping timeout")
	if d := time.Since(start); d < 300*time.Millisecond {
		t.Errorf("the connection failed after %v, before the timeout", d)
	}
	nc.Close()
	<-o.done
	if d := o.disconnect(); d == nil || d.Code != 1011 {
		t.Errorf("the handler saw %v, want a disconnect with 1011", o.err)
	}
}

func TestRunWSAnsweredPingsKeepTheConnection(t *testing.T) {
	o := newOutcome()
	r := startRun(t, o.handler(), Config{WSPingInterval: 50 * time.Millisecond, WSPingTimeout: 200 * time.Millisecond})
	nc, br, _ := wsHandshake(t, r.addr, "/", "")
	start := time.Now()
	pings := 0
	for pings < 8 { // well past the timeout: only the pongs keep it open
		f, err := readFrame(br)
		if err != nil || f.op != opPing {
			t.Fatalf("frame %+v err %v after %d pings", f, err, pings)
		}
		pings++
		if err := writeMasked(nc, opPong, f.payload); err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(start); d < 300*time.Millisecond {
		t.Fatalf("8 pings in %v: the test did not outlast the timeout", d)
	}
	select {
	case <-o.done:
		t.Fatalf("the handler returned while the pongs came: %v", o.err)
	default:
	}
	wsEcho(t, nc, br, "still here")
}

// A route can replace the keepalive of the server with its own (AcceptConfig).
func TestRunWSAcceptConfigPing(t *testing.T) {
	app := wsEchoApp(t, fastapi.WebSocketConfig{PingInterval: 50 * time.Millisecond, PingTimeout: 150 * time.Millisecond})
	r := startRun(t, app, Config{WSPingInterval: -1}) // the server does not ping
	nc, br, _ := wsHandshake(t, r.addr, "/own", "")
	f, err := readFrame(br)
	if err != nil || f.op != opPing {
		t.Fatalf("/own: frame %+v err %v, want a ping", f, err)
	}
	wsExpectClose(t, br, 1011, "keepalive ping timeout")
	_ = nc

	// "/ws" has no keepalive: no frame arrives within a few intervals.
	nc, br, _ = wsHandshake(t, r.addr, "/ws", "")
	_ = nc.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if f, err := readFrame(br); err == nil {
		t.Fatalf("/ws: unexpected frame %+v with pings off", f)
	}
}

// Without a server that installs the options (a plain net/http server) the defaults of
// fastapi.WebSocketConfig apply: messages up to 16 MiB, no keepalive pings, and no
// permessage-deflate even when the client offers it.
func TestPlainNetHTTPUsesTheWebSocketDefaults(t *testing.T) {
	app := wsEchoApp(t, fastapi.WebSocketConfig{})
	srv := httptest.NewServer(app)
	defer srv.Close()
	addr := strings.TrimPrefix(srv.URL, "http://")
	nc, br, resp := wsHandshake(t, addr, "/ws", "permessage-deflate")
	if got := resp.Header.Get("Sec-WebSocket-Extensions"); got != "" {
		t.Errorf("extensions = %q, want none without a server configuration", got)
	}
	wsEcho(t, nc, br, strings.Repeat("a", 100)) // above the limits of the other tests
	_ = nc.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	if f, err := readFrame(br); err == nil {
		t.Fatalf("unexpected frame %+v: pings are off by default", f)
	}
}
