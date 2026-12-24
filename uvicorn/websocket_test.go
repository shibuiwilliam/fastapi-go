package uvicorn

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/internal/wsproto"
)

// The server side of WebSockets (P9-03): the configuration of each connection (uvicorn's
// --ws-*), the keepalive, and the goodbye (1012) at shutdown. The protocol is wsproto's;
// these tests are about the wiring and the timing.

const wsKey = "dGhlIHNhbXBsZSBub25jZQ=="

// pipeWriter is a ResponseWriter whose Hijack returns one end of a net.Pipe, so that a
// handshake can be driven without a network (and inside a synctest bubble).
type pipeWriter struct {
	h  http.Header
	nc net.Conn
}

func (p *pipeWriter) Header() http.Header         { return p.h }
func (p *pipeWriter) Write(b []byte) (int, error) { return len(b), nil }
func (p *pipeWriter) WriteHeader(int)             {}
func (p *pipeWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return p.nc, bufio.NewReadWriter(bufio.NewReader(p.nc), bufio.NewWriter(p.nc)), nil
}

func upgradeRequest() *http.Request {
	r, _ := http.NewRequest(http.MethodGet, "http://example.com/ws", nil)
	r.RequestURI = "/ws"
	r.Proto, r.ProtoMajor, r.ProtoMinor = "HTTP/1.1", 1, 1
	r.RemoteAddr = "127.0.0.1:5000"
	r.Header.Set("Connection", "Upgrade")
	r.Header.Set("Upgrade", "websocket")
	r.Header.Set("Sec-WebSocket-Version", "13")
	r.Header.Set("Sec-WebSocket-Key", wsKey)
	r.Header.Set("Sec-WebSocket-Extensions", "permessage-deflate")
	return r
}

// wsHandler accepts the connection and reads until it ends, recording how.
type wsOutcome struct {
	mu   sync.Mutex
	err  error
	done chan struct{}
}

func newOutcome() *wsOutcome { return &wsOutcome{done: make(chan struct{})} }

func (o *wsOutcome) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(o.done)
		ws := fastapi.NewWebSocket(w, r)
		defer ws.Abort()
		if err := ws.Accept(r.Context()); err != nil {
			o.set(err)
			return
		}
		for {
			s, err := ws.ReceiveText(r.Context())
			if err != nil {
				o.set(err)
				return
			}
			_ = ws.SendText(r.Context(), s)
		}
	})
}

func (o *wsOutcome) set(err error) {
	o.mu.Lock()
	o.err = err
	o.mu.Unlock()
}

func (o *wsOutcome) disconnect() *fastapi.WebSocketDisconnect {
	o.mu.Lock()
	defer o.mu.Unlock()
	var d *fastapi.WebSocketDisconnect
	if errors.As(o.err, &d) {
		return d
	}
	return nil
}

// rawFrame is a frame as the client reads it (server frames are not masked).
type rawFrame struct {
	op      byte
	payload []byte
}

func readFrame(br *bufio.Reader) (rawFrame, error) {
	var h [2]byte
	if _, err := io.ReadFull(br, h[:]); err != nil {
		return rawFrame{}, err
	}
	n := int(h[1] & 0x7f)
	if n >= 126 {
		return rawFrame{}, errors.New("test: long frames are not expected")
	}
	p := make([]byte, n)
	if _, err := io.ReadFull(br, p); err != nil {
		return rawFrame{}, err
	}
	return rawFrame{op: h[0] & 0x0f, payload: p}, nil
}

// writeMasked sends a masked client frame (a mask of zeros keeps the payload as it is).
func writeMasked(nc net.Conn, op byte, payload []byte) error {
	f := append([]byte{0x80 | op, 0x80 | byte(len(payload)), 0, 0, 0, 0}, payload...)
	_, err := nc.Write(f)
	return err
}

const (
	opClose = 0x8
	opPing  = 0x9
	opPong  = 0xa
)

func closeCode(f rawFrame) int {
	if len(f.payload) < 2 {
		return 1005
	}
	return int(f.payload[0])<<8 | int(f.payload[1])
}

// serveWS runs the guard for an upgrade on a pipe and returns the client end, with the
// 101 response read.
func serveWS(t *testing.T, g *httpGuard) (client net.Conn, br *bufio.Reader, resp *http.Response) {
	t.Helper()
	a, b := net.Pipe()
	w := &pipeWriter{h: http.Header{}, nc: a}
	go g.ServeHTTP(w, upgradeRequest())
	br = bufio.NewReader(b)
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatal(err)
	}
	return b, br, resp
}

func wsGuard(t *testing.T, c Config, o *wsOutcome) *httpGuard {
	t.Helper()
	pc, _, _, err := c.prepare(noEnv())
	if err != nil {
		t.Fatal(err)
	}
	return newHTTPGuard(pc, nil, o.handler()).(*httpGuard)
}

// The keepalive of uvicorn (ws_ping_interval, ws_ping_timeout, both 20 s): a ping every
// interval (less the round trip), and a connection whose pong does not come within the
// timeout fails with 1011 "keepalive ping timeout".
func TestWebSocketPingTimeoutClosesWith1011(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := newOutcome()
		g := wsGuard(t, Config{}, o) // the defaults: 20 s and 20 s
		client, br, resp := serveWS(t, g)
		defer client.Close()
		if resp.StatusCode != http.StatusSwitchingProtocols {
			t.Fatalf("status %d", resp.StatusCode)
		}
		start := time.Now()
		f, err := readFrame(br)
		if err != nil || f.op != opPing {
			t.Fatalf("frame %+v err %v, want a ping", f, err)
		}
		if d := time.Since(start); d != 20*time.Second {
			t.Errorf("the ping came after %v, want 20s", d)
		}
		// No pong: 20 s later the connection fails.
		f, err = readFrame(br)
		if err != nil || f.op != opClose || closeCode(f) != 1011 || string(f.payload[2:]) != "keepalive ping timeout" {
			t.Fatalf("frame %+v err %v, want close 1011 keepalive ping timeout", f, err)
		}
		if d := time.Since(start); d != 40*time.Second {
			t.Errorf("the close came after %v, want 40s", d)
		}
		client.Close()
		synctest.Wait()
		<-o.done
		if d := o.disconnect(); d == nil || d.Code != 1011 {
			t.Errorf("the handler saw %v, want a disconnect with 1011", o.err)
		}
	})
}

// Answered pings keep the connection open for as long as it lasts, one every interval.
func TestWebSocketAnsweredPingsKeepItOpen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := newOutcome()
		g := wsGuard(t, Config{WSPingInterval: 10 * time.Second, WSPingTimeout: 5 * time.Second}, o)
		client, br, _ := serveWS(t, g)
		defer client.Close()
		start := time.Now()
		for i := 1; i <= 5; i++ {
			f, err := readFrame(br)
			if err != nil || f.op != opPing {
				t.Fatalf("frame %d: %+v err %v", i, f, err)
			}
			if want := time.Duration(i) * 10 * time.Second; time.Since(start) != want {
				t.Errorf("ping %d at %v, want %v", i, time.Since(start), want)
			}
			if err := writeMasked(client, opPong, f.payload); err != nil {
				t.Fatal(err)
			}
		}
		select {
		case <-o.done:
			t.Fatal("the handler returned while the pongs came")
		default:
		}
		client.Close()
		synctest.Wait()
		<-o.done
	})
}

// A negative interval is uvicorn's ws_ping_interval=None: no pings at all.
func TestWebSocketPingCanBeDisabled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := newOutcome()
		g := wsGuard(t, Config{WSPingInterval: -1}, o)
		client, br, _ := serveWS(t, g)
		got := make(chan rawFrame, 1)
		go func() {
			if f, err := readFrame(br); err == nil {
				got <- f
			}
		}()
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		select {
		case f := <-got:
			t.Fatalf("a frame arrived with pings disabled: %+v", f)
		default:
		}
		client.Close()
		synctest.Wait()
		<-o.done
	})
}

// A negative timeout is ws_ping_timeout=None: pings are sent and never time out.
func TestWebSocketPingWithoutATimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := newOutcome()
		g := wsGuard(t, Config{WSPingInterval: 10 * time.Second, WSPingTimeout: -1}, o)
		client, br, _ := serveWS(t, g)
		for range 3 { // three pings, none answered, and the connection is still there
			f, err := readFrame(br)
			if err != nil || f.op != opPing {
				t.Fatalf("frame %+v err %v", f, err)
			}
		}
		select {
		case <-o.done:
			t.Fatal("the connection failed without a timeout")
		default:
		}
		client.Close()
		synctest.Wait()
		<-o.done
	})
}

// The 101 response carries the default headers of the server (Server, --header) and the
// date, like the other responses, and negotiates permessage-deflate unless it is off.
func TestWebSocketHandshakeResponse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := newOutcome()
		g := wsGuard(t, Config{Headers: [][2]string{{"x-app", "1"}}, WSPingInterval: -1}, o)
		client, _, resp := serveWS(t, g)
		if got := resp.Header.Get("Server"); got != defaultServerHeader {
			t.Errorf("Server = %q", got)
		}
		if got := resp.Header.Get("X-App"); got != "1" {
			t.Errorf("X-App = %q", got)
		}
		if _, err := time.Parse(http.TimeFormat, resp.Header.Get("Date")); err != nil {
			t.Errorf("Date = %q: %v", resp.Header.Get("Date"), err)
		}
		if got := resp.Header.Get("Sec-WebSocket-Extensions"); !strings.HasPrefix(got, "permessage-deflate") {
			t.Errorf("extensions = %q, want permessage-deflate", got)
		}
		client.Close()
		synctest.Wait()
		<-o.done
	})
	synctest.Test(t, func(t *testing.T) {
		o := newOutcome()
		g := wsGuard(t, Config{NoWSPerMessageDeflate: true, NoDateHeader: true, NoServerHeader: true, WSPingInterval: -1}, o)
		client, _, resp := serveWS(t, g)
		if got := resp.Header.Get("Sec-WebSocket-Extensions"); got != "" {
			t.Errorf("extensions = %q with --ws-per-message-deflate false", got)
		}
		if resp.Header.Get("Date") != "" || resp.Header.Get("Server") != "" {
			t.Errorf("headers = %v", resp.Header)
		}
		client.Close()
		synctest.Wait()
		<-o.done
	})
}

// --ws-max-size: a message beyond it closes the connection with 1009.
func TestWebSocketMaxSize(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := newOutcome()
		g := wsGuard(t, Config{WSMaxSize: 10, WSPingInterval: -1, NoWSPerMessageDeflate: true}, o)
		client, br, _ := serveWS(t, g)
		if err := writeMasked(client, 0x1, []byte("0123456789A")); err != nil { // 11 bytes
			t.Fatal(err)
		}
		f, err := readFrame(br)
		if err != nil || f.op != opClose || closeCode(f) != 1009 {
			t.Fatalf("frame %+v err %v, want close 1009", f, err)
		}
		client.Close()
		synctest.Wait()
		<-o.done
		if d := o.disconnect(); d == nil || d.Code != 1009 {
			t.Errorf("handler saw %v", o.err)
		}
	})
}

// At shutdown every live connection is told 1012 (uvicorn: connection.shutdown()), the
// handler sees the disconnect with that code, and the registry is empty after.
func TestWebSocketShutdownSends1012(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := newOutcome()
		g := wsGuard(t, Config{WSPingInterval: -1}, o)
		client, br, _ := serveWS(t, g)
		synctest.Wait()
		if n := g.wsReg.count(); n != 1 {
			t.Fatalf("%d connections registered, want 1", n)
		}
		g.wsReg.shutdown(context.Background())
		f, err := readFrame(br)
		if err != nil || f.op != opClose || closeCode(f) != 1012 {
			t.Fatalf("frame %+v err %v, want close 1012", f, err)
		}
		if len(f.payload) != 2 {
			t.Errorf("reason %q: uvicorn sends none", f.payload[2:])
		}
		// The client answers the close frame, and the handshake ends.
		if err := writeMasked(client, opClose, f.payload); err != nil {
			t.Fatal(err)
		}
		g.wsReg.wait(nil)
		<-o.done
		if d := o.disconnect(); d == nil || d.Code != 1012 {
			t.Errorf("the handler saw %v, want a disconnect with 1012", o.err)
		}
		synctest.Wait()
		if n := g.wsReg.count(); n != 0 {
			t.Errorf("%d connections still registered", n)
		}
		client.Close()
	})
}

// A connection that finishes its handshake after the shutdown began is closed at once.
func TestWebSocketAcceptedAfterShutdownIsClosed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := newOutcome()
		g := wsGuard(t, Config{WSPingInterval: -1}, o)
		g.wsReg.shutdown(context.Background())
		client, br, _ := serveWS(t, g)
		f, err := readFrame(br)
		if err != nil || f.op != opClose || closeCode(f) != 1012 {
			t.Fatalf("frame %+v err %v, want close 1012", f, err)
		}
		_ = writeMasked(client, opClose, f.payload)
		g.wsReg.wait(nil)
		<-o.done
		client.Close()
	})
}

// A peer that never answers the close frame does not hold the shutdown for longer than
// the close timeout of the connection; a forced exit does not wait for it at all.
func TestWebSocketShutdownWaitIsBounded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := newOutcome()
		g := wsGuard(t, Config{WSPingInterval: -1}, o)
		client, br, _ := serveWS(t, g)
		synctest.Wait()
		start := time.Now()
		g.wsReg.shutdown(context.Background())
		if f, err := readFrame(br); err != nil || closeCode(f) != 1012 {
			t.Fatalf("frame %+v err %v", f, err)
		}
		g.wsReg.wait(nil) // the peer is silent: ends at the close timeout
		if d := time.Since(start); d != wsproto.DefaultCloseTimeout {
			t.Errorf("waited %v, want %v", d, wsproto.DefaultCloseTimeout)
		}
		<-o.done
		client.Close()
	})
	synctest.Test(t, func(t *testing.T) {
		o := newOutcome()
		g := wsGuard(t, Config{WSPingInterval: -1}, o)
		client, br, _ := serveWS(t, g)
		synctest.Wait()
		g.wsReg.shutdown(context.Background())
		_, _ = readFrame(br)
		force := make(chan struct{})
		close(force)
		start := time.Now()
		g.wsReg.wait(force)
		if d := time.Since(start); d != 0 {
			t.Errorf("a forced exit waited %v", d)
		}
		client.Close() // lets the goodbye goroutine end
		synctest.Wait()
		<-o.done
	})
}

// --ws none: the upgrade is declined and the application sees an ordinary request.
func TestWebSocketNoneDeclinesTheUpgrade(t *testing.T) {
	t.Parallel()
	var seen *http.Request
	g := newHTTPGuard(Config{WS: "none"}, nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r
		w.WriteHeader(http.StatusNotFound)
	}))
	r := upgradeRequest()
	r.Header.Set("Connection", "keep-alive, Upgrade")
	g.ServeHTTP(&pipeWriter{h: http.Header{}}, r)
	if seen == nil {
		t.Fatal("the handler was not called")
	}
	if seen.Header.Get("Upgrade") != "" || seen.Header.Get("Connection") != "keep-alive" {
		t.Errorf("the handler still sees the upgrade: %v", seen.Header)
	}
	if r.Header.Get("Upgrade") == "" {
		t.Error("the caller's request was changed")
	}
}

// ---------------------------------------------------------------------------
// With a real server: the graceful shutdown says goodbye to a WebSocket with 1012 and
// waits for its handler.

func dialWS(t *testing.T, addr string) (net.Conn, *bufio.Reader) {
	t.Helper()
	nc, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { nc.Close() })
	_ = nc.SetDeadline(time.Now().Add(15 * time.Second)) // a failure must not hang the test
	req := "GET /ws HTTP/1.1\r\nHost: " + addr + "\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n" +
		"Sec-WebSocket-Version: 13\r\nSec-WebSocket-Key: " + wsKey + "\r\n\r\n"
	if _, err := nc.Write([]byte(req)); err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(nc)
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("status %d", resp.StatusCode)
	}
	return nc, br
}

func TestServerShutdownClosesWebSocketsWith1012(t *testing.T) {
	o := newOutcome()
	r := startRun(t, o.handler(), Config{WSPingInterval: -1})
	nc, br := dialWS(t, r.addr)

	// An echo first: the connection works.
	if err := writeMasked(nc, 0x1, []byte("hi")); err != nil {
		t.Fatal(err)
	}
	if f, err := readFrame(br); err != nil || f.op != 0x1 || string(f.payload) != "hi" {
		t.Fatalf("echo %+v err %v", f, err)
	}

	r.sigs <- os.Interrupt
	f, err := readFrame(br)
	if err != nil || f.op != opClose || closeCode(f) != 1012 {
		t.Fatalf("frame %+v err %v, want close 1012", f, err)
	}
	r.notDone(100 * time.Millisecond) // the server waits for the handler
	if err := writeMasked(nc, opClose, f.payload); err != nil {
		t.Fatal(err)
	}
	if err := r.wait(10 * time.Second); err != nil {
		t.Fatalf("Run: %v\n%s", err, r.logs.String())
	}
	if d := o.disconnect(); d == nil || d.Code != 1012 {
		t.Errorf("the handler saw %v", o.err)
	}
	if strings.Contains(r.logs.String(), "Cancel") {
		t.Errorf("a task was cancelled:\n%s", r.logs.String())
	}
}

// --timeout-graceful-shutdown 0 does not wait for the peers, but the goodbye is still sent:
// the graceful context is done before shutdown begins, and the 1012 close frame goes out
// all the same (only the wait for the answer is given up).
func TestServerShutdownWithZeroGracefulTimeoutStillSends1012(t *testing.T) {
	o := newOutcome()
	r := startRun(t, o.handler(), Config{WSPingInterval: -1, TimeoutGracefulShutdown: -1})
	nc, br := dialWS(t, r.addr)
	if err := writeMasked(nc, 0x1, []byte("hi")); err != nil {
		t.Fatal(err)
	}
	if f, err := readFrame(br); err != nil || f.op != 0x1 || string(f.payload) != "hi" {
		t.Fatalf("echo %+v err %v", f, err)
	}
	r.sigs <- os.Interrupt
	f, err := readFrame(br)
	if err != nil || f.op != opClose || closeCode(f) != 1012 {
		t.Fatalf("frame %+v err %v, want close 1012", f, err)
	}
	// The peer never answers; the timeout is zero, so Run does not wait for it (the request
	// contexts are cancelled, so what the handler sees here is the cancellation).
	if err := r.wait(10 * time.Second); err != nil {
		t.Logf("Run: %v", err)
	}
}

// ---------------------------------------------------------------------------
// The configuration that the guard derives from the Config.

func TestWSConfigFromConfig(t *testing.T) {
	t.Parallel()
	pc, _, _, _ := Config{}.prepare(noEnv())
	cfg := wsConfig(pc)
	if cfg.MaxMessageSize != 16*1024*1024 || cfg.MaxQueue != 32 || cfg.PingInterval != 20*time.Second ||
		cfg.PingTimeout != 20*time.Second || !cfg.Deflate {
		t.Errorf("defaults: %+v", cfg)
	}
	pc, _, _, _ = Config{WSMaxSize: 5, WSMaxQueue: 2, WSPingInterval: -1, WSPingTimeout: -1, NoWSPerMessageDeflate: true}.prepare(noEnv())
	cfg = wsConfig(pc)
	if cfg.MaxMessageSize != 5 || cfg.MaxQueue != 2 || cfg.PingInterval != 0 || cfg.PingTimeout != 0 || cfg.Deflate {
		t.Errorf("explicit: %+v", cfg)
	}
}

// wait also ends when the graceful timeout does (its channel closes): a peer that does not
// answer cannot keep the server past it.
func TestWebSocketShutdownWaitEndsWithTheGracefulTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := newOutcome()
		g := wsGuard(t, Config{WSPingInterval: -1}, o)
		client, br, _ := serveWS(t, g)
		synctest.Wait()
		g.wsReg.shutdown(context.Background())
		if f, err := readFrame(br); err != nil || closeCode(f) != 1012 {
			t.Fatalf("frame %+v err %v", f, err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		start := time.Now()
		g.wsReg.wait(ctx.Done())
		if d := time.Since(start); d != 3*time.Second {
			t.Errorf("waited %v, want 3s", d)
		}
		client.Close() // the goodbye goroutine ends with the connection
		synctest.Wait()
		<-o.done
	})
}

// The context that shutdown is given bounds the wait of each goodbye: a peer that does not
// answer the close frame is let go when the graceful shutdown has run out of time, which is
// before the close timeout of the connection.
func TestWebSocketShutdownContextBoundsTheGoodbye(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := newOutcome()
		g := wsGuard(t, Config{WSPingInterval: -1}, o)
		client, br, _ := serveWS(t, g)
		synctest.Wait()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		start := time.Now()
		g.wsReg.shutdown(ctx)
		if f, err := readFrame(br); err != nil || closeCode(f) != 1012 {
			t.Fatalf("frame %+v err %v", f, err)
		}
		g.wsReg.wait(nil) // the peer is silent: ends when ctx does, not at the close timeout
		if d := time.Since(start); d != time.Second {
			t.Errorf("waited %v, want 1s (the close timeout is %v)", d, wsproto.DefaultCloseTimeout)
		}
		<-o.done
		client.Close()
	})
}
