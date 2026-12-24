package core

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/wsproto"
)

// The tests below port tests/test_websockets.py of Starlette. The server side
// runs the code under test behind a real TCP listener; the client side is the
// wsproto client Conn.

func TestWebSocketURL(t *testing.T) {
	wsLeakCheck(t)
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		_ = ws.SendJSON(wsCtx, map[string]string{"url": ws.AbsoluteURL().String()})
		_ = ws.Close(wsCtx, 1000, "")
	})
	c, _ := wsConnect(t, srv, wsDialOpts{path: "/123?a=abc", host: "testserver"})
	if got, want := wsMustReadText(t, c), `{"url":"ws://testserver/123?a=abc"}`; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestWebSocketPort(t *testing.T) {
	wsLeakCheck(t)
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		_ = ws.SendJSON(wsCtx, map[string]any{"port": wsPortOf(ws.AbsoluteURL())})
		_ = ws.Close(wsCtx, 1000, "")
	})
	c, _ := wsConnect(t, srv, wsDialOpts{path: "/123?a=abc", host: "example.com:123"})
	if got, want := wsMustReadText(t, c), `{"port":123}`; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestWebSocketBinaryJSON(t *testing.T) {
	wsLeakCheck(t)
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		var msg map[string]any
		if err := ws.ReceiveJSONMode(wsCtx, &msg, WebSocketModeBinary); err != nil {
			t.Errorf("ReceiveJSONMode: %v", err)
			return
		}
		_ = ws.SendJSONMode(wsCtx, msg, WebSocketModeBinary)
		_ = ws.Close(wsCtx, 1000, "")
	})
	c, _ := wsConnect(t, srv, wsDialOpts{path: "/123?a=abc"})
	wsMustWrite(t, c, wsproto.MessageBinary, `{"test":"data"}`)
	if got := string(wsMustReadBinary(t, c)); got != `{"test":"data"}` {
		t.Fatalf("got %s", got)
	}
}

func TestWebSocketEnsureUnicodeOnSendJSON(t *testing.T) {
	wsLeakCheck(t)
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		var msg map[string]any
		if err := ws.ReceiveJSON(wsCtx, &msg); err != nil {
			t.Errorf("ReceiveJSON: %v", err)
			return
		}
		_ = ws.SendJSON(wsCtx, msg)
		_ = ws.Close(wsCtx, 1000, "")
	})
	c, _ := wsConnect(t, srv, wsDialOpts{})
	wsMustWrite(t, c, wsproto.MessageText, `{"test": "数据"}`)
	// json.dumps(separators=(",", ":"), ensure_ascii=False)
	if got, want := wsMustReadText(t, c), `{"test":"数据"}`; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestWebSocketSendJSONDoesNotEscapeHTML(t *testing.T) {
	wsLeakCheck(t)
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		_ = ws.SendJSON(wsCtx, map[string]string{"a": "<b>&</b>"})
		_ = ws.Close(wsCtx, 1000, "")
	})
	c, _ := wsConnect(t, srv, wsDialOpts{})
	if got, want := wsMustReadText(t, c), `{"a":"<b>&</b>"}`; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestWebSocketQueryParams(t *testing.T) {
	wsLeakCheck(t)
	srv := newWSServer(t, func(ws *WebSocket) {
		qp := ws.QueryParams()
		_ = ws.Accept(wsCtx)
		_ = ws.SendJSON(wsCtx, map[string]string{"a": wsGetQ(qp, "a"), "b": wsGetQ(qp, "b")})
		_ = ws.Close(wsCtx, 1000, "")
	})
	c, _ := wsConnect(t, srv, wsDialOpts{path: "/?a=abc&b=456"})
	if got, want := wsMustReadText(t, c), `{"a":"abc","b":"456"}`; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestWebSocketHeadersAndCookies(t *testing.T) {
	wsLeakCheck(t)
	srv := newWSServer(t, func(ws *WebSocket) {
		h := ws.Headers()
		_ = ws.Accept(wsCtx)
		_ = ws.SendJSON(wsCtx, map[string]any{
			"host":    wsGetH(h, "host"),
			"upgrade": wsGetH(h, "upgrade"),
			"version": wsGetH(h, "sec-websocket-version"),
			"key":     wsGetH(h, "Sec-WebSocket-Key"),
			"x":       wsGetH(h, "x-token"),
			"cookies": ws.CookieMap(),
		})
		_ = ws.Close(wsCtx, 1000, "")
	})
	c, _ := wsConnect(t, srv, wsDialOpts{host: "testserver", extra: http.Header{
		"X-Token": {"abc"}, "Cookie": {"a=1; b=2"},
	}})
	want := `{"cookies":{"a":"1","b":"2"},"host":"testserver","key":"dGhlIHNhbXBsZSBub25jZQ==","upgrade":"websocket","version":"13","x":"abc"}`
	if got := wsMustReadText(t, c); got != want {
		t.Fatalf("got %s\nwant %s", got, want)
	}
}

func TestWebSocketSendAndReceiveText(t *testing.T) {
	wsLeakCheck(t)
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		s, err := ws.ReceiveText(wsCtx)
		if err != nil {
			t.Errorf("ReceiveText: %v", err)
			return
		}
		_ = ws.SendText(wsCtx, "Message was: "+s)
		_ = ws.Close(wsCtx, 1000, "")
	})
	c, _ := wsConnect(t, srv, wsDialOpts{})
	wsMustWrite(t, c, wsproto.MessageText, "Hello, world!")
	if got := wsMustReadText(t, c); got != "Message was: Hello, world!" {
		t.Fatalf("got %q", got)
	}
}

func TestWebSocketSendAndReceiveBytes(t *testing.T) {
	wsLeakCheck(t)
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		b, err := ws.ReceiveBytes(wsCtx)
		if err != nil {
			t.Errorf("ReceiveBytes: %v", err)
			return
		}
		_ = ws.SendBytes(wsCtx, append([]byte("Message was: "), b...))
		_ = ws.Close(wsCtx, 1000, "")
	})
	c, _ := wsConnect(t, srv, wsDialOpts{})
	wsMustWrite(t, c, wsproto.MessageBinary, "Hello, world!")
	if got := string(wsMustReadBinary(t, c)); got != "Message was: Hello, world!" {
		t.Fatalf("got %q", got)
	}
}

func TestWebSocketSendAndReceiveJSON(t *testing.T) {
	wsLeakCheck(t)
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		var data any
		if err := ws.ReceiveJSON(wsCtx, &data); err != nil {
			t.Errorf("ReceiveJSON: %v", err)
			return
		}
		_ = ws.SendJSON(wsCtx, map[string]any{"message": data})
		_ = ws.Close(wsCtx, 1000, "")
	})
	c, _ := wsConnect(t, srv, wsDialOpts{})
	wsMustWrite(t, c, wsproto.MessageText, `{"hello":"world"}`)
	if got, want := wsMustReadText(t, c), `{"message":{"hello":"world"}}`; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestWebSocketIterText(t *testing.T) {
	wsLeakCheck(t)
	ended := newWSResult[error]()
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		var err error
		for s, e := range ws.IterText(wsCtx) {
			if e != nil {
				err = e
				break
			}
			_ = ws.SendText(wsCtx, "Message was: "+s)
		}
		ended.put(err)
	})
	c, _ := wsConnect(t, srv, wsDialOpts{})
	wsMustWrite(t, c, wsproto.MessageText, "Hello, world!")
	if got := wsMustReadText(t, c); got != "Message was: Hello, world!" {
		t.Fatalf("got %q", got)
	}
	// A disconnect ends the iteration normally, whatever the close code.
	if err := c.Close(1001, "bye"); err != nil {
		t.Fatalf("client Close: %v", err)
	}
	if err := ended.get(t); err != nil {
		t.Fatalf("iteration ended with %v, want a normal end", err)
	}
}

func TestWebSocketIterBytes(t *testing.T) {
	wsLeakCheck(t)
	ended := newWSResult[error]()
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		var err error
		for b, e := range ws.IterBytes(wsCtx) {
			if e != nil {
				err = e
				break
			}
			_ = ws.SendBytes(wsCtx, append([]byte("Message was: "), b...))
		}
		ended.put(err)
	})
	c, _ := wsConnect(t, srv, wsDialOpts{})
	wsMustWrite(t, c, wsproto.MessageBinary, "Hello, world!")
	if got := string(wsMustReadBinary(t, c)); got != "Message was: Hello, world!" {
		t.Fatalf("got %q", got)
	}
	c.CloseNow() // lost transport: reported as 1005, still a normal end
	if err := ended.get(t); err != nil {
		t.Fatalf("iteration ended with %v, want a normal end", err)
	}
}

func TestWebSocketIterJSON(t *testing.T) {
	wsLeakCheck(t)
	type msg struct {
		Hello string `json:"hello"`
	}
	ended := newWSResult[error]()
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		var err error
		for v, e := range IterJSON[msg](wsCtx, ws) {
			if e != nil {
				err = e
				break
			}
			_ = ws.SendJSON(wsCtx, map[string]msg{"message": v})
		}
		ended.put(err)
	})
	c, _ := wsConnect(t, srv, wsDialOpts{})
	wsMustWrite(t, c, wsproto.MessageText, `{"hello":"world"}`)
	if got, want := wsMustReadText(t, c), `{"message":{"hello":"world"}}`; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
	// Not JSON: the iteration yields the decode error and stops.
	wsMustWrite(t, c, wsproto.MessageText, `{nope`)
	if err := ended.get(t); err == nil {
		t.Fatal("want a decode error")
	}
}

func TestWebSocketIterJSONAny(t *testing.T) {
	wsLeakCheck(t)
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		for v, err := range ws.IterJSON(wsCtx) {
			if err != nil {
				return
			}
			_ = ws.SendJSON(wsCtx, map[string]any{"message": v})
		}
	})
	c, _ := wsConnect(t, srv, wsDialOpts{})
	wsMustWrite(t, c, wsproto.MessageText, `[1,2]`)
	if got, want := wsMustReadText(t, c), `{"message":[1,2]}`; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestWebSocketIterBreakStopsReading(t *testing.T) {
	wsLeakCheck(t)
	got := newWSResult[string]()
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		for s := range ws.IterText(wsCtx) {
			got.put(s)
			break
		}
		// The iterator is finished but the connection is still usable.
		s, err := ws.ReceiveText(wsCtx)
		if err != nil {
			t.Errorf("ReceiveText after break: %v", err)
		}
		got.put(s)
	})
	c, _ := wsConnect(t, srv, wsDialOpts{})
	wsMustWrite(t, c, wsproto.MessageText, "one")
	wsMustWrite(t, c, wsproto.MessageText, "two")
	if a, b := got.get(t), got.get(t); a != "one" || b != "two" {
		t.Fatalf("got %q %q", a, b)
	}
}

func TestWebSocketIterContextCancel(t *testing.T) {
	wsLeakCheck(t)
	res := newWSResult[error]()
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		ctx, cancel := context.WithTimeout(wsCtx, 50*time.Millisecond)
		defer cancel()
		for _, err := range ws.IterText(ctx) {
			res.put(err)
			return
		}
		res.put(nil)
	})
	c, _ := wsConnect(t, srv, wsDialOpts{})
	_ = c
	if err := res.get(t); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v, want context.DeadlineExceeded", err)
	}
}

// test_websocket_concurrency_pattern: a reader and a writer goroutine share the
// connection.
func TestWebSocketConcurrencyPattern(t *testing.T) {
	wsLeakCheck(t)
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		ch := make(chan any)
		var wg sync.WaitGroup
		wg.Go(func() {
			defer close(ch)
			for v, err := range ws.IterJSON(wsCtx) {
				if err != nil {
					return
				}
				ch <- v
			}
		})
		for v := range ch {
			_ = ws.SendJSON(wsCtx, v)
		}
		wg.Wait()
		_ = ws.Close(wsCtx, 1000, "")
	})
	c, _ := wsConnect(t, srv, wsDialOpts{})
	wsMustWrite(t, c, wsproto.MessageText, `{"hello": "world"}`)
	if got, want := wsMustReadText(t, c), `{"hello":"world"}`; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
	_ = c.Close(1000, "")
}

func TestWebSocketConcurrentSenders(t *testing.T) {
	wsLeakCheck(t)
	const n = 50
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		var wg sync.WaitGroup
		for i := range n {
			wg.Go(func() {
				if err := ws.SendText(wsCtx, strings.Repeat("x", i)); err != nil {
					t.Errorf("SendText: %v", err)
				}
			})
		}
		wg.Wait()
		_ = ws.Close(wsCtx, 1000, "")
	})
	c, _ := wsConnect(t, srv, wsDialOpts{})
	seen := map[int]bool{}
	for range n {
		seen[len(wsMustReadText(t, c))] = true
	}
	if len(seen) != n {
		t.Fatalf("got %d distinct messages, want %d", len(seen), n)
	}
}

func TestWebSocketClientClose(t *testing.T) {
	wsLeakCheck(t)
	res := newWSResult[*WebSocketDisconnect]()
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		_, err := ws.ReceiveText(wsCtx)
		var d *WebSocketDisconnect
		if !errors.As(err, &d) {
			t.Errorf("ReceiveText: %v, want *WebSocketDisconnect", err)
		}
		res.put(d)
		if got := ws.ClientState(); got != WebSocketDisconnected {
			t.Errorf("client state %v, want disconnected", got)
		}
	})
	c, _ := wsConnect(t, srv, wsDialOpts{})
	if err := c.Close(1001, "Going Away"); err != nil {
		t.Fatalf("client Close: %v", err)
	}
	d := res.get(t)
	if d == nil || d.Code != 1001 || d.Reason != "Going Away" {
		t.Fatalf("disconnect = %+v, want 1001 Going Away", d)
	}
}

// The transport disappears without a close handshake: uvicorn reports 1005 once
// the handshake completed (1006 is what wsproto says).
func TestWebSocketLostTransportIs1005(t *testing.T) {
	wsLeakCheck(t)
	res := newWSResult[*WebSocketDisconnect]()
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		_, err := ws.ReceiveText(wsCtx)
		var d *WebSocketDisconnect
		_ = errors.As(err, &d)
		res.put(d)
		// Sending to a client that is gone is a 1006 disconnect
		// (test_client_disconnect_on_send).
		err = ws.SendText(wsCtx, "Hello, world!")
		d = nil
		_ = errors.As(err, &d)
		res.put(d)
		if got := ws.ApplicationState(); got != WebSocketDisconnected {
			t.Errorf("application state %v, want disconnected", got)
		}
	})
	c, _ := wsConnect(t, srv, wsDialOpts{})
	c.CloseNow()
	if d := res.get(t); d == nil || d.Code != 1005 {
		t.Fatalf("receive disconnect = %+v, want 1005", d)
	}
	if d := res.get(t); d == nil || d.Code != 1006 {
		t.Fatalf("send disconnect = %+v, want 1006", d)
	}
}

func TestWebSocketMessageTooBigIs1009(t *testing.T) {
	wsLeakCheck(t)
	res := newWSResult[*WebSocketDisconnect]()
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx, AcceptConfig(WebSocketConfig{MaxMessageSize: 8}))
		_, err := ws.ReceiveText(wsCtx)
		var d *WebSocketDisconnect
		_ = errors.As(err, &d)
		res.put(d)
	})
	c, _ := wsConnect(t, srv, wsDialOpts{})
	wsMustWrite(t, c, wsproto.MessageText, "0123456789")
	if d := res.get(t); d == nil || d.Code != 1009 {
		t.Fatalf("disconnect = %+v, want 1009", d)
	}
	if code, _ := wsClientCloseCode(t, c); code != 1009 {
		t.Fatalf("client saw %d, want 1009", code)
	}
}

func TestWebSocketApplicationClose(t *testing.T) {
	wsLeakCheck(t)
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		if err := ws.Close(wsCtx, 1001, "Going Away"); err != nil {
			t.Errorf("Close: %v", err)
		}
		if got := ws.ApplicationState(); got != WebSocketDisconnected {
			t.Errorf("application state %v, want disconnected", got)
		}
	})
	c, _ := wsConnect(t, srv, wsDialOpts{})
	if code, reason := wsClientCloseCode(t, c); code != 1001 || reason != "Going Away" {
		t.Fatalf("client saw %d %q, want 1001 Going Away", code, reason)
	}
}

func TestWebSocketApplicationCloseDefaultCode(t *testing.T) {
	wsLeakCheck(t)
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		_ = ws.Close(wsCtx, 1000, "")
	})
	c, _ := wsConnect(t, srv, wsDialOpts{})
	if code, reason := wsClientCloseCode(t, c); code != 1000 || reason != "" {
		t.Fatalf("client saw %d %q", code, reason)
	}
}

// Close does not wait forever for a peer that never answers.
func TestWebSocketCloseHonoursContext(t *testing.T) {
	wsLeakCheck(t)
	res := newWSResult[error]()
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		ctx, cancel := context.WithTimeout(wsCtx, 100*time.Millisecond)
		defer cancel()
		start := time.Now()
		err := ws.Close(ctx, 1000, "")
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("Close took %v with a 100ms context", d)
		}
		res.put(err)
		if got := ws.ApplicationState(); got != WebSocketDisconnected {
			t.Errorf("application state %v, want disconnected", got)
		}
	})
	// A client that never reads: its Conn is not created, only the TCP socket.
	_, _, _, nc := wsDial(t, srv, wsDialOpts{rawOnly: true})
	defer nc.Close()
	// The close handshake is abandoned with the context's error (it must not
	// be nil: the peer never answered) and its goroutine ends (wsLeakCheck).
	if err := res.get(t); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Close: %v, want context.DeadlineExceeded", err)
	}
}

// test_rejected_connection: closing before accepting is an HTTP 403.
func TestWebSocketRejectedConnection(t *testing.T) {
	wsLeakCheck(t)
	states := newWSResult[[2]WebSocketState]()
	srv := newWSServer(t, func(ws *WebSocket) {
		if err := ws.Close(wsCtx, 1001, ""); err != nil {
			t.Errorf("Close: %v", err)
		}
		states.put([2]WebSocketState{ws.ClientState(), ws.ApplicationState()})
	})
	c, resp, _, nc := wsDial(t, srv, wsDialOpts{})
	defer nc.Close()
	if c != nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status %d, want 403", resp.StatusCode)
	}
	if got := states.get(t); got[1] != WebSocketDisconnected {
		t.Fatalf("states %v, want the application side disconnected", got)
	}
}

func TestWebSocketSendDenialResponse(t *testing.T) {
	wsLeakCheck(t)
	states := newWSResult[WebSocketState]()
	srv := newWSServer(t, func(ws *WebSocket) {
		if err := ws.SendDenialResponse(wsCtx, responses.NewResponse(404, []byte("foo"), "text/plain")); err != nil {
			t.Errorf("SendDenialResponse: %v", err)
		}
		states.put(ws.ApplicationState())
	})
	c, resp, br, nc := wsDial(t, srv, wsDialOpts{})
	defer nc.Close()
	if c != nil || resp.StatusCode != 404 {
		t.Fatalf("status %d, want 404", resp.StatusCode)
	}
	if body := wsReadAll(t, resp); body != "foo" {
		t.Fatalf("body %q, want foo", body)
	}
	_ = br
	if got := states.get(t); got != WebSocketDisconnected {
		t.Fatalf("application state %v, want disconnected", got)
	}
}

func TestWebSocketSendDenialResponseStreaming(t *testing.T) {
	wsLeakCheck(t)
	srv := newWSServer(t, func(ws *WebSocket) {
		err := ws.SendDenialResponse(wsCtx, responses.ResponderFunc(func(w http.ResponseWriter, r *http.Request) error {
			w.WriteHeader(403)
			_, _ = w.Write([]byte("hello"))
			w.(http.Flusher).Flush()
			_, _ = w.Write([]byte("world"))
			return nil
		}))
		if err != nil {
			t.Errorf("SendDenialResponse: %v", err)
		}
	})
	c, resp, _, nc := wsDial(t, srv, wsDialOpts{})
	defer nc.Close()
	if c != nil || resp.StatusCode != 403 {
		t.Fatalf("status %d, want 403", resp.StatusCode)
	}
	if body := wsReadAll(t, resp); body != "helloworld" {
		t.Fatalf("body %q", body)
	}
}

func TestWebSocketSendDenialResponseHeaders(t *testing.T) {
	wsLeakCheck(t)
	srv := newWSServer(t, func(ws *WebSocket) {
		r := responses.NewResponse(404, []byte("hardbody"), "text/plain")
		r.Headers = http.Header{"Foo": {"bar"}}
		_ = ws.SendDenialResponse(wsCtx, r)
	})
	_, resp, _, nc := wsDial(t, srv, wsDialOpts{})
	defer nc.Close()
	if resp.StatusCode != 404 || resp.Header.Get("foo") != "bar" || wsReadAll(t, resp) != "hardbody" {
		t.Fatalf("response %d %v", resp.StatusCode, resp.Header)
	}
}

// test_send_response_duplicate_start: after a denial response the WebSocket is
// done.
func TestWebSocketDenialThenMisuse(t *testing.T) {
	wsLeakCheck(t)
	res := newWSResult[[3]error]()
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.SendDenialResponse(wsCtx, responses.NewResponse(404, []byte("foo"), "text/plain"))
		res.put([3]error{
			ws.SendDenialResponse(wsCtx, responses.NewResponse(404, nil, "")),
			ws.Accept(wsCtx),
			ws.SendText(wsCtx, "x"),
		})
	})
	_, _, _, nc := wsDial(t, srv, wsDialOpts{})
	defer nc.Close()
	for i, err := range res.get(t) {
		if !errors.Is(err, ErrWebSocketDisconnected) {
			t.Errorf("call %d: %v, want ErrWebSocketDisconnected", i, err)
		}
	}
}

func TestWebSocketDenialAfterAccept(t *testing.T) {
	wsLeakCheck(t)
	res := newWSResult[error]()
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		res.put(ws.SendDenialResponse(wsCtx, responses.NewResponse(404, nil, "")))
	})
	c, _ := wsConnect(t, srv, wsDialOpts{})
	_ = c
	if err := res.get(t); !errors.Is(err, ErrWebSocketUsage) {
		t.Fatalf("got %v, want ErrWebSocketUsage", err)
	}
}

func TestWebSocketSubprotocol(t *testing.T) {
	wsLeakCheck(t)
	offered := newWSResult[[]string]()
	srv := newWSServer(t, func(ws *WebSocket) {
		offered.put(ws.Subprotocols())
		_ = ws.Accept(wsCtx, AcceptSubprotocol("wamp"))
		_ = ws.Close(wsCtx, 1000, "")
	})
	_, resp := wsConnect(t, srv, wsDialOpts{subprotocols: []string{"soap", "wamp"}})
	if got := resp.Header.Get("Sec-WebSocket-Protocol"); got != "wamp" {
		t.Fatalf("accepted subprotocol %q, want wamp", got)
	}
	if got := strings.Join(offered.get(t), ","); got != "soap,wamp" {
		t.Fatalf("offered %q", got)
	}
}

func TestWebSocketAdditionalHeaders(t *testing.T) {
	wsLeakCheck(t)
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx, AcceptHeaders(http.Header{"Additional": {"header"}}))
		_ = ws.Close(wsCtx, 1000, "")
	})
	_, resp := wsConnect(t, srv, wsDialOpts{})
	if got := resp.Header.Get("additional"); got != "header" {
		t.Fatalf("additional header %q", got)
	}
}

func TestWebSocketNoAdditionalHeaders(t *testing.T) {
	wsLeakCheck(t)
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		_ = ws.Close(wsCtx, 1000, "")
	})
	_, resp := wsConnect(t, srv, wsDialOpts{})
	for k := range resp.Header {
		switch k {
		case "Upgrade", "Connection", "Sec-Websocket-Accept":
		default:
			t.Errorf("unexpected header %q", k)
		}
	}
	if resp.Header.Get("Sec-WebSocket-Protocol") != "" {
		t.Errorf("subprotocol selected without being asked")
	}
}

func TestWebSocketDefaultHeadersFromConfig(t *testing.T) {
	wsLeakCheck(t)
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = WithWebSocketConfig(r, WebSocketConfig{Header: http.Header{"Server": {"fastapi-go"}}})
		ws := NewWebSocket(w, r)
		defer ws.Abort()
		_ = ws.Accept(wsCtx, AcceptHeaders(http.Header{"X-Own": {"1"}}))
		_ = ws.Close(wsCtx, 1000, "")
	}))
	defer srv2.Close()
	c, resp, _, nc := wsDial(t, &wsTestServer{Server: srv2}, wsDialOpts{})
	if c == nil {
		t.Fatalf("status %d", resp.StatusCode)
	}
	defer nc.Close()
	if resp.Header.Get("Server") != "fastapi-go" || resp.Header.Get("X-Own") != "1" {
		t.Fatalf("headers %v", resp.Header)
	}
}

func TestWebSocketPerMessageDeflateFromConfig(t *testing.T) {
	wsLeakCheck(t)
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = WithWebSocketConfig(r, WebSocketConfig{Deflate: &WebSocketDeflate{}})
		ws := NewWebSocket(w, r)
		defer ws.Abort()
		_ = ws.Accept(wsCtx)
		_ = ws.Close(wsCtx, 1000, "")
	}))
	defer srv2.Close()
	s := &wsTestServer{Server: srv2}
	_, resp, _, nc := wsDial(t, s, wsDialOpts{extensions: "permessage-deflate; client_max_window_bits"})
	defer nc.Close()
	if got := resp.Header.Get("Sec-WebSocket-Extensions"); !strings.HasPrefix(got, "permessage-deflate") {
		t.Fatalf("extensions %q", got)
	}
	// Without the config nothing is negotiated.
	srv3 := newWSServer(t, func(ws *WebSocket) { _ = ws.Accept(wsCtx); _ = ws.Close(wsCtx, 1000, "") })
	_, resp3, _, nc3 := wsDial(t, srv3, wsDialOpts{extensions: "permessage-deflate"})
	defer nc3.Close()
	if got := resp3.Header.Get("Sec-WebSocket-Extensions"); got != "" {
		t.Fatalf("extensions %q without config", got)
	}
}

// A request that is not a WebSocket handshake: Accept reports the failure after
// wsproto wrote the HTTP error.
func TestWebSocketAcceptHandshakeFailure(t *testing.T) {
	wsLeakCheck(t)
	res := newWSResult[error]()
	srv := newWSServer(t, func(ws *WebSocket) {
		res.put(ws.Accept(wsCtx))
		res.put(ws.Accept(wsCtx))
	})
	c, resp, _, nc := wsDial(t, srv, wsDialOpts{noUpgrade: true})
	defer nc.Close()
	if c != nil || resp.StatusCode != http.StatusUpgradeRequired {
		t.Fatalf("status %d, want 426", resp.StatusCode)
	}
	if err := res.get(t); err == nil || !strings.Contains(err.Error(), "426") {
		t.Fatalf("Accept: %v", err)
	}
	if err := res.get(t); !errors.Is(err, ErrWebSocketDisconnected) {
		t.Fatalf("second Accept: %v, want ErrWebSocketDisconnected", err)
	}
}

func TestWebSocketAcceptSubprotocolNotOffered(t *testing.T) {
	wsLeakCheck(t)
	res := newWSResult[error]()
	srv := newWSServer(t, func(ws *WebSocket) {
		res.put(ws.Accept(wsCtx, AcceptSubprotocol("nope")))
	})
	c, resp, _, nc := wsDial(t, srv, wsDialOpts{subprotocols: []string{"a"}})
	defer nc.Close()
	if c != nil || resp.StatusCode != 500 {
		t.Fatalf("status %d, want 500", resp.StatusCode)
	}
	if err := res.get(t); err == nil {
		t.Fatal("want an error")
	}
}

func TestWebSocketAcceptContextCancelled(t *testing.T) {
	wsLeakCheck(t)
	res := newWSResult[error]()
	srv := newWSServer(t, func(ws *WebSocket) {
		ctx, cancel := context.WithCancel(wsCtx)
		cancel()
		res.put(ws.Accept(ctx))
		// The handshake did not happen; the connection can still be accepted.
		res.put(ws.Accept(wsCtx))
		_ = ws.Close(wsCtx, 1000, "")
	})
	_, _ = wsConnect(t, srv, wsDialOpts{})
	if err := res.get(t); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
	if err := res.get(t); err != nil {
		t.Fatalf("got %v", err)
	}
}

func TestWebSocketStates(t *testing.T) {
	wsLeakCheck(t)
	var got []WebSocketState
	done := newWSResult[struct{}]()
	srv := newWSServer(t, func(ws *WebSocket) {
		got = append(got, ws.ClientState(), ws.ApplicationState())
		_ = ws.Accept(wsCtx)
		got = append(got, ws.ClientState(), ws.ApplicationState())
		_, _ = ws.ReceiveText(wsCtx) // the client closes
		got = append(got, ws.ClientState(), ws.ApplicationState())
		_ = ws.Close(wsCtx, 1000, "")
		got = append(got, ws.ClientState(), ws.ApplicationState())
		done.put(struct{}{})
	})
	c, _ := wsConnect(t, srv, wsDialOpts{})
	_ = c.Close(1000, "")
	done.get(t)
	want := []WebSocketState{
		WebSocketConnecting, WebSocketConnecting,
		WebSocketConnected, WebSocketConnected,
		WebSocketDisconnected, WebSocketConnected,
		WebSocketDisconnected, WebSocketDisconnected,
	}
	if len(got) != len(want) {
		t.Fatalf("states %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("states %v, want %v", got, want)
		}
	}
}

func TestWebSocketExceptionBeforeAcceptIs500(t *testing.T) {
	wsLeakCheck(t)
	// The handler returns without completing the handshake: uvicorn answers 500
	// ("ASGI callable returned without completing handshake.").
	srv := newWSServer(t, func(ws *WebSocket) {})
	c, resp, _, nc := wsDial(t, srv, wsDialOpts{})
	defer nc.Close()
	if c != nil || resp.StatusCode != 500 {
		t.Fatalf("status %d, want 500", resp.StatusCode)
	}
}

func TestWebSocketReturnAfterAcceptDropsTransport(t *testing.T) {
	wsLeakCheck(t)
	srv := newWSServer(t, func(ws *WebSocket) { _ = ws.Accept(wsCtx) })
	c, _ := wsConnect(t, srv, wsDialOpts{})
	// uvicorn closes the transport without a close frame: 1006 for the client.
	if code, _ := wsClientCloseCode(t, c); code != 1006 {
		t.Fatalf("client saw %d, want 1006", code)
	}
}

func TestWebSocketAbortIsIdempotent(t *testing.T) {
	wsLeakCheck(t)
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		ws.Abort()
		ws.Abort()
	})
	c, _ := wsConnect(t, srv, wsDialOpts{})
	wsClientCloseCode(t, c)
}

// ---- misuse (test_duplicate_close and friends)

func TestWebSocketDuplicateClose(t *testing.T) {
	wsLeakCheck(t)
	res := newWSResult[error]()
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		_ = ws.Close(wsCtx, 1000, "")
		res.put(ws.Close(wsCtx, 1000, ""))
	})
	c, _ := wsConnect(t, srv, wsDialOpts{})
	_ = c
	if err := res.get(t); !errors.Is(err, ErrWebSocketDisconnected) {
		t.Fatalf("got %v, want ErrWebSocketDisconnected", err)
	}
}

func TestWebSocketDuplicateDisconnect(t *testing.T) {
	wsLeakCheck(t)
	res := newWSResult[[2]error]()
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		_, e1 := ws.ReceiveText(wsCtx)
		_, e2 := ws.ReceiveText(wsCtx)
		res.put([2]error{e1, e2})
	})
	c, _ := wsConnect(t, srv, wsDialOpts{})
	_ = c.Close(1000, "")
	got := res.get(t)
	var d *WebSocketDisconnect
	if !errors.As(got[0], &d) {
		t.Fatalf("first receive: %v", got[0])
	}
	if !errors.Is(got[1], ErrWebSocketDisconnected) {
		t.Fatalf("second receive: %v, want ErrWebSocketDisconnected", got[1])
	}
}

func TestWebSocketReceiveBeforeAccept(t *testing.T) {
	wsLeakCheck(t)
	res := newWSResult[[3]error]()
	srv := newWSServer(t, func(ws *WebSocket) {
		_, e1 := ws.ReceiveText(wsCtx)
		_, e2 := ws.ReceiveBytes(wsCtx)
		e3 := ws.ReceiveJSON(wsCtx, new(any))
		res.put([3]error{e1, e2, e3})
		_ = ws.Accept(wsCtx)
		_ = ws.Close(wsCtx, 1000, "")
	})
	_, _ = wsConnect(t, srv, wsDialOpts{})
	for i, err := range res.get(t) {
		if !errors.Is(err, ErrWebSocketDisconnected) {
			t.Errorf("call %d: %v, want ErrWebSocketDisconnected", i, err)
		}
	}
}

func TestWebSocketSendBeforeAccept(t *testing.T) {
	wsLeakCheck(t)
	res := newWSResult[[3]error]()
	srv := newWSServer(t, func(ws *WebSocket) {
		res.put([3]error{ws.SendText(wsCtx, "x"), ws.SendBytes(wsCtx, nil), ws.SendJSON(wsCtx, 1)})
		_ = ws.Accept(wsCtx)
		_ = ws.Close(wsCtx, 1000, "")
	})
	_, _ = wsConnect(t, srv, wsDialOpts{})
	for i, err := range res.get(t) {
		if !errors.Is(err, ErrWebSocketUsage) {
			t.Errorf("call %d: %v, want ErrWebSocketUsage", i, err)
		}
	}
}

func TestWebSocketAcceptTwice(t *testing.T) {
	wsLeakCheck(t)
	res := newWSResult[error]()
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		res.put(ws.Accept(wsCtx))
		_ = ws.Close(wsCtx, 1000, "")
	})
	_, _ = wsConnect(t, srv, wsDialOpts{})
	if err := res.get(t); !errors.Is(err, ErrWebSocketUsage) {
		t.Fatalf("got %v, want ErrWebSocketUsage", err)
	}
}

func TestWebSocketInvalidMode(t *testing.T) {
	wsLeakCheck(t)
	res := newWSResult[[2]error]()
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		e1 := ws.SendJSONMode(wsCtx, map[string]any{}, WebSocketMode(99))
		e2 := ws.ReceiveJSONMode(wsCtx, new(any), WebSocketMode(99))
		res.put([2]error{e1, e2})
		_ = ws.Close(wsCtx, 1000, "")
	})
	_, _ = wsConnect(t, srv, wsDialOpts{})
	for i, err := range res.get(t) {
		if !errors.Is(err, ErrWebSocketUsage) {
			t.Errorf("call %d: %v, want ErrWebSocketUsage", i, err)
		}
	}
}

func TestWebSocketWrongMessageType(t *testing.T) {
	wsLeakCheck(t)
	res := newWSResult[[3]error]()
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		_, e1 := ws.ReceiveBytes(wsCtx)       // gets text
		_, e2 := ws.ReceiveText(wsCtx)        // gets binary
		e3 := ws.ReceiveJSON(wsCtx, new(any)) // gets binary
		res.put([3]error{e1, e2, e3})
		_ = ws.Close(wsCtx, 1000, "")
	})
	c, _ := wsConnect(t, srv, wsDialOpts{})
	wsMustWrite(t, c, wsproto.MessageText, "t")
	wsMustWrite(t, c, wsproto.MessageBinary, "b")
	wsMustWrite(t, c, wsproto.MessageBinary, "{}")
	for i, err := range res.get(t) {
		if !errors.Is(err, ErrWebSocketMessageType) {
			t.Errorf("call %d: %v, want ErrWebSocketMessageType", i, err)
		}
	}
}

func TestWebSocketReceiveJSONInvalid(t *testing.T) {
	wsLeakCheck(t)
	res := newWSResult[error]()
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		res.put(ws.ReceiveJSON(wsCtx, new(any)))
		// The connection is still usable after a decode error.
		s, err := ws.ReceiveText(wsCtx)
		if err != nil || s != "next" {
			t.Errorf("ReceiveText: %q %v", s, err)
		}
	})
	c, _ := wsConnect(t, srv, wsDialOpts{})
	wsMustWrite(t, c, wsproto.MessageText, "{nope")
	wsMustWrite(t, c, wsproto.MessageText, "next")
	if err := res.get(t); err == nil {
		t.Fatal("want a decode error")
	}
}

func TestWebSocketSendJSONUnsupportedValue(t *testing.T) {
	wsLeakCheck(t)
	res := newWSResult[error]()
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		res.put(ws.SendJSON(wsCtx, make(chan int)))
		_ = ws.Close(wsCtx, 1000, "")
	})
	_, _ = wsConnect(t, srv, wsDialOpts{})
	if err := res.get(t); err == nil || errors.Is(err, ErrWebSocketDisconnected) {
		t.Fatalf("got %v, want an encoding error", err)
	}
}

// ---- server shutdown (uvicorn: 1012 to the client and to the app)

func TestWebSocketShutdown(t *testing.T) {
	wsLeakCheck(t)
	var mu sync.Mutex
	var tracked, untracked int
	reg := make(chan *WebSocket, 1)
	res := newWSResult[*WebSocketDisconnect]()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = WithWebSocketConfig(r, WebSocketConfig{
			Track: func(ws *WebSocket) func() {
				mu.Lock()
				tracked++
				mu.Unlock()
				reg <- ws
				return func() {
					mu.Lock()
					untracked++
					mu.Unlock()
				}
			},
		})
		ws := NewWebSocket(w, r)
		defer ws.Abort()
		_ = ws.Accept(wsCtx)
		_, err := ws.ReceiveText(wsCtx)
		var d *WebSocketDisconnect
		_ = errors.As(err, &d)
		res.put(d)
	}))
	defer srv.Close()
	c, _ := wsConnect(t, &wsTestServer{Server: srv}, wsDialOpts{})
	ws := <-reg
	if err := ws.Shutdown(wsCtx, 1012, "Service Restart"); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if code, reason := wsClientCloseCode(t, c); code != 1012 || reason != "Service Restart" {
		t.Fatalf("client saw %d %q", code, reason)
	}
	if d := res.get(t); d == nil || d.Code != 1012 {
		t.Fatalf("app disconnect %+v, want 1012", d)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		tr, un := tracked, untracked
		mu.Unlock()
		if tr == 1 && un == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("tracked %d untracked %d, want 1 1", tr, un)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestWebSocketShutdownBeforeAccept(t *testing.T) {
	wsLeakCheck(t)
	res := newWSResult[error]()
	srv := newWSServer(t, func(ws *WebSocket) {
		res.put(ws.Shutdown(wsCtx, 1012, ""))
	})
	_, _, _, nc := wsDial(t, srv, wsDialOpts{})
	defer nc.Close()
	if err := res.get(t); !errors.Is(err, ErrWebSocketUsage) {
		t.Fatalf("got %v, want ErrWebSocketUsage", err)
	}
}

// ---- HTTPConnection

func TestWebSocketHTTPConnection(t *testing.T) {
	wsLeakCheck(t)
	res := newWSResult[string]()
	srv := newWSServer(t, func(ws *WebSocket) {
		var conn HTTPConnection = ws
		_, err := conn.URLFor("x", nil)
		res.put(conn.BaseURL().String())
		res.put(conn.HTTPRequest().URL.Path)
		res.put(wsErrString(err))
		res.put(strings.Join(wsMapKeys(conn.PathParams()), ","))
		if conn.App() != nil {
			t.Errorf("App() = %v outside an App", conn.App())
		}
		conn.State().Set("k", 1) // usable without a server-provided state
		if v, _ := conn.State().Get("k"); v != 1 {
			t.Errorf("State is not stable")
		}
		if conn.Client().Host == "" {
			t.Errorf("Client() unknown")
		}
		_ = ws.Accept(wsCtx)
		_ = ws.Close(wsCtx, 1000, "")
	})
	_, _ = wsConnect(t, srv, wsDialOpts{path: "/a/b", host: "testserver"})
	if got := res.get(t); got != "ws://testserver/" {
		t.Errorf("BaseURL %q", got)
	}
	if got := res.get(t); got != "/a/b" {
		t.Errorf("path %q", got)
	}
	if got := res.get(t); got == "" {
		t.Errorf("URLFor outside an App must fail")
	}
	if got := res.get(t); got != "" {
		t.Errorf("PathParams %q", got)
	}
}

func wsErrString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func wsMapKeys(m map[string]string) []string {
	var ks []string
	for k := range m {
		ks = append(ks, k)
	}
	return ks
}

func TestWebSocketDisconnectError(t *testing.T) {
	e := &WebSocketDisconnect{Code: 1001, Reason: "Going Away"}
	if got := e.Error(); !strings.Contains(got, "1001") || !strings.Contains(got, "Going Away") {
		t.Fatalf("Error() = %q", got)
	}
	if got := (&WebSocketDisconnect{Code: 1000}).Error(); !strings.Contains(got, "1000") {
		t.Fatalf("Error() = %q", got)
	}
}

func TestWebSocketStateString(t *testing.T) {
	for s, want := range map[WebSocketState]string{
		WebSocketConnecting: "CONNECTING", WebSocketConnected: "CONNECTED",
		WebSocketDisconnected: "DISCONNECTED", WebSocketResponse: "RESPONSE",
	} {
		if s.String() != want {
			t.Errorf("%d.String() = %q, want %q", int(s), s.String(), want)
		}
	}
}

func wsPortOf(u datastructures.URL) int {
	p, _ := u.Port()
	return p
}

func wsGetQ(q datastructures.QueryParams, k string) string {
	v, _ := q.Get(k)
	return v
}

func wsGetH(h datastructures.Headers, k string) string {
	v, _ := h.Get(k)
	return v
}

func wsReadAll(t testing.TB, resp *http.Response) string {
	t.Helper()
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return string(b)
}
