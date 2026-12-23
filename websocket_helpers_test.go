package fastapi

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/internal/wsproto"
)

// wsLeakCheck registers a cleanup that fails the test when goroutines started
// by a wsproto.Conn are still alive shortly after the test and everything
// registered later with t.Cleanup (servers, clients) are done. Call it first.
func wsLeakCheck(t testing.TB) {
	t.Helper()
	t.Cleanup(func() {
		deadline := time.Now().Add(5 * time.Second)
		var leaked string
		for {
			leaked = wsConnGoroutines()
			if leaked == "" || time.Now().After(deadline) {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if leaked != "" {
			t.Errorf("leaked wsproto goroutines:\n%s", leaked)
		}
	})
}

func wsConnGoroutines() string {
	buf := make([]byte, 1<<20)
	buf = buf[:runtime.Stack(buf, true)]
	var out []string
	for _, g := range strings.Split(string(buf), "\n\n") {
		if strings.Contains(g, "wsproto.(*Conn).") && !strings.Contains(g, "testing.tRunner") {
			out = append(out, g)
		}
	}
	return strings.Join(out, "\n\n")
}

// wsTestServer serves fn with a fresh *WebSocket for each connection. The
// handler is the shape of an uvicorn-served ASGI app: the WebSocket is released
// when fn returns. The returned function waits for every handler to finish.
type wsTestServer struct {
	*httptest.Server
	wg sync.WaitGroup
}

func newWSServer(t *testing.T, fn func(ws *WebSocket)) *wsTestServer {
	t.Helper()
	s := &wsTestServer{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.wg.Add(1)
		defer s.wg.Done()
		ws := NewWebSocket(w, r)
		defer ws.Abort()
		fn(ws)
	}))
	t.Cleanup(func() {
		s.Close()
		s.wg.Wait()
	})
	return s
}

// wsDialOpts configures wsDial.
type wsDialOpts struct {
	path         string
	host         string // Host header; default is the server address
	subprotocols []string
	extensions   string
	extra        http.Header
	noUpgrade    bool
	clientOpts   wsproto.Options
	rawOnly      bool // do not start a client Conn after the 101: nothing reads or answers
}

// wsDial performs a raw WebSocket handshake. The returned Conn is nil when the
// server did not answer 101; resp is always set.
func wsDial(t testing.TB, s *wsTestServer, o wsDialOpts) (*wsproto.Conn, *http.Response, *bufio.Reader, net.Conn) {
	t.Helper()
	nc, err := net.Dial("tcp", s.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	if o.path == "" {
		o.path = "/"
	}
	host := o.host
	if host == "" {
		host = s.Listener.Addr().String()
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "GET %s HTTP/1.1\r\nHost: %s\r\n", o.path, host)
	if !o.noUpgrade {
		sb.WriteString("Connection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Version: 13\r\n")
		sb.WriteString("Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n")
	}
	if len(o.subprotocols) > 0 {
		sb.WriteString("Sec-WebSocket-Protocol: " + strings.Join(o.subprotocols, ", ") + "\r\n")
	}
	if o.extensions != "" {
		sb.WriteString("Sec-WebSocket-Extensions: " + o.extensions + "\r\n")
	}
	for k, vs := range o.extra {
		for _, v := range vs {
			sb.WriteString(k + ": " + v + "\r\n")
		}
	}
	sb.WriteString("\r\n")
	_ = nc.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := nc.Write([]byte(sb.String())); err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(nc)
	resp, err := http.ReadResponse(br, &http.Request{Method: "GET"})
	if err != nil {
		nc.Close()
		t.Fatalf("read handshake response: %v", err)
	}
	_ = nc.SetDeadline(time.Time{})
	if resp.StatusCode != http.StatusSwitchingProtocols || o.rawOnly {
		return nil, resp, br, nc
	}
	return wsproto.NewConn(nc, br, wsproto.RoleClient, o.clientOpts), resp, br, nc
}

// wsConnect dials and requires a 101.
func wsConnect(t testing.TB, s *wsTestServer, o wsDialOpts) (*wsproto.Conn, *http.Response) {
	t.Helper()
	c, resp, _, nc := wsDial(t, s, o)
	if c == nil {
		nc.Close()
		t.Fatalf("handshake status %d, want 101", resp.StatusCode)
	}
	t.Cleanup(c.CloseNow)
	return c, resp
}

var wsCtx = context.Background()

func wsMustRead(t testing.TB, c *wsproto.Conn) (wsproto.MessageType, []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(wsCtx, 10*time.Second)
	defer cancel()
	typ, data, err := c.ReadMessage(ctx)
	if err != nil {
		t.Fatalf("client ReadMessage: %v", err)
	}
	return typ, data
}

func wsMustReadText(t testing.TB, c *wsproto.Conn) string {
	t.Helper()
	typ, data := wsMustRead(t, c)
	if typ != wsproto.MessageText {
		t.Fatalf("client got a %v message %q, want text", typ, data)
	}
	return string(data)
}

func wsMustReadBinary(t testing.TB, c *wsproto.Conn) []byte {
	t.Helper()
	typ, data := wsMustRead(t, c)
	if typ != wsproto.MessageBinary {
		t.Fatalf("client got a %v message %q, want binary", typ, data)
	}
	return data
}

func wsMustWrite(t testing.TB, c *wsproto.Conn, typ wsproto.MessageType, data string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(wsCtx, 10*time.Second)
	defer cancel()
	if err := c.WriteMessage(ctx, typ, []byte(data)); err != nil {
		t.Fatalf("client WriteMessage: %v", err)
	}
}

// wsClientCloseCode reads until the client Conn reports the end and returns the
// close code and reason that were seen.
func wsClientCloseCode(t testing.TB, c *wsproto.Conn) (int, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(wsCtx, 10*time.Second)
	defer cancel()
	for {
		_, _, err := c.ReadMessage(ctx)
		if err == nil {
			continue
		}
		var ce *wsproto.CloseError
		if !errors.As(err, &ce) {
			t.Fatalf("client ReadMessage: %v, want a close error", err)
		}
		return ce.Code, ce.Reason
	}
}

// wsResult collects what a server side handler observed so that the test goroutine
// can assert after the connection ended (t.Fatal is not allowed in handlers).
type wsResult[T any] struct{ ch chan T }

func newWSResult[T any]() *wsResult[T] { return &wsResult[T]{ch: make(chan T, 4)} }

func (r *wsResult[T]) put(v T) { r.ch <- v }

func (r *wsResult[T]) get(t testing.TB) T {
	t.Helper()
	select {
	case v := <-r.ch:
		return v
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for the server handler")
		var zero T
		return zero
	}
}
