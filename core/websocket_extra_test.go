package core

import (
	"context"
	"errors"
	"math"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/internal/wsproto"
)

// ---- UTF-8 is validated before anything is sent

func TestWebSocketInvalidUTF8NotSent(t *testing.T) {
	wsLeakCheck(t)
	res := newWSResult[[3]error]()
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		e1 := ws.SendText(wsCtx, "\xff")
		e2 := ws.Close(wsCtx, 1000, "\xff")
		// Nothing was sent and the state did not change: the connection works.
		e3 := ws.SendText(wsCtx, "after")
		res.put([3]error{e1, e2, e3})
		_ = ws.Close(wsCtx, 1000, "bye")
	})
	c, _ := wsConnect(t, srv, wsDialOpts{})
	if got := wsMustReadText(t, c); got != "after" {
		t.Fatalf("first message %q, want the one sent after the rejected calls", got)
	}
	got := res.get(t)
	if !errors.Is(got[0], ErrWebSocketUsage) || !errors.Is(got[1], ErrWebSocketUsage) || got[2] != nil {
		t.Fatalf("errors %v", got)
	}
	if code, reason := wsClientCloseCode(t, c); code != 1000 || reason != "bye" {
		t.Fatalf("close %d %q", code, reason)
	}
}

func TestWebSocketCloseArgumentValidation(t *testing.T) {
	wsLeakCheck(t)
	res := newWSResult[[]error]()
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		var errs []error
		for _, code := range []int{0, 999, 1004, 1005, 1006, 1015, 2999, 5000} {
			errs = append(errs, ws.Close(wsCtx, code, ""))
		}
		errs = append(errs, ws.Close(wsCtx, 1000, strings.Repeat("x", 124)))
		errs = append(errs, ws.Shutdown(wsCtx, 1006, ""))
		// Still connected after all the rejected calls.
		errs = append(errs, ws.SendText(wsCtx, "alive"))
		res.put(errs)
		_ = ws.Close(wsCtx, 1000, strings.Repeat("x", 123))
	})
	c, _ := wsConnect(t, srv, wsDialOpts{})
	if got := wsMustReadText(t, c); got != "alive" {
		t.Fatalf("got %q", got)
	}
	errs := res.get(t)
	for i, err := range errs[:len(errs)-1] {
		if !errors.Is(err, ErrWebSocketUsage) {
			t.Errorf("call %d: %v, want ErrWebSocketUsage", i, err)
		}
	}
	if err := errs[len(errs)-1]; err != nil {
		t.Errorf("SendText: %v", err)
	}
	if code, reason := wsClientCloseCode(t, c); code != 1000 || len(reason) != 123 {
		t.Fatalf("close %d, %d byte reason", code, len(reason))
	}
}

// Before Accept the code and reason are ignored (uvicorn): 403 whatever they are.
func TestWebSocketCloseBeforeAcceptIgnoresArguments(t *testing.T) {
	wsLeakCheck(t)
	res := newWSResult[error]()
	srv := newWSServer(t, func(ws *WebSocket) {
		res.put(ws.Close(wsCtx, 1005, "\xff"))
	})
	c, resp, _, nc := wsDial(t, srv, wsDialOpts{})
	defer nc.Close()
	if c != nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status %d, want 403", resp.StatusCode)
	}
	if err := res.get(t); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

// ---- AcceptConfig overrides single fields

func TestWebSocketAcceptConfigKeepsServerConfig(t *testing.T) {
	wsLeakCheck(t)
	var tracked, untracked atomic.Int32
	reg := make(chan *WebSocket, 1)
	res := newWSResult[*WebSocketDisconnect]()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = WithWebSocketConfig(r, WebSocketConfig{
			Header: http.Header{"Server": {"fastapi-go"}},
			Track: func(ws *WebSocket) func() {
				tracked.Add(1)
				reg <- ws
				return func() { untracked.Add(1) }
			},
		})
		ws := NewWebSocket(w, r)
		defer ws.Abort()
		_ = ws.Accept(wsCtx, AcceptConfig(WebSocketConfig{MaxMessageSize: 8}), AcceptHeaders(http.Header{"X-Own": {"1"}}))
		_, err := ws.ReceiveText(wsCtx)
		var d *WebSocketDisconnect
		_ = errors.As(err, &d)
		res.put(d)
	}))
	defer srv.Close()
	c, resp := wsConnect(t, &wsTestServer{Server: srv}, wsDialOpts{})
	if resp.Header.Get("Server") != "fastapi-go" || resp.Header.Get("X-Own") != "1" {
		t.Fatalf("server default headers lost: %v", resp.Header)
	}
	ws := <-reg
	// The MaxMessageSize override is in effect...
	wsMustWrite(t, c, wsproto.MessageText, "0123456789")
	if d := res.get(t); d == nil || d.Code != 1009 {
		t.Fatalf("disconnect %+v, want 1009", d)
	}
	// ...and Track from the server configuration was kept, so the registry can
	// reach the connection.
	if tracked.Load() != 1 {
		t.Fatalf("tracked %d, want 1", tracked.Load())
	}
	_ = ws.Shutdown(wsCtx, 1012, "")
	waitFor(t, func() bool { return untracked.Load() == 1 })
}

func waitFor(t testing.TB, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not reached")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestWebSocketAcceptConfigShutdownTarget(t *testing.T) {
	wsLeakCheck(t)
	reg := make(chan *WebSocket, 1)
	res := newWSResult[*WebSocketDisconnect]()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = WithWebSocketConfig(r, WebSocketConfig{Track: func(ws *WebSocket) func() { reg <- ws; return func() {} }})
		ws := NewWebSocket(w, r)
		defer ws.Abort()
		_ = ws.Accept(wsCtx, AcceptConfig(WebSocketConfig{PingInterval: time.Hour}))
		_, err := ws.ReceiveText(wsCtx)
		var d *WebSocketDisconnect
		_ = errors.As(err, &d)
		res.put(d)
	}))
	defer srv.Close()
	c, _ := wsConnect(t, &wsTestServer{Server: srv}, wsDialOpts{})
	if err := (<-reg).Shutdown(wsCtx, 1012, "restart"); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if code, _ := wsClientCloseCode(t, c); code != 1012 {
		t.Fatalf("client saw %d", code)
	}
	if d := res.get(t); d == nil || d.Code != 1012 {
		t.Fatalf("disconnect %+v", d)
	}
}

func TestWebSocketConfigMerge(t *testing.T) {
	base := WebSocketConfig{MaxMessageSize: 1, MaxQueue: 2, PingInterval: 3, Header: http.Header{"A": {"1"}}}
	d := &WebSocketDeflate{}
	got := base.merge(WebSocketConfig{MaxMessageSize: 9, Deflate: d, Header: http.Header{"B": {"2"}}})
	if got.MaxMessageSize != 9 || got.MaxQueue != 2 || got.PingInterval != 3 || got.Deflate != d {
		t.Fatalf("merge: %+v", got)
	}
	if got.Header.Get("A") != "1" || got.Header.Get("B") != "2" {
		t.Fatalf("headers %v", got.Header)
	}
	if base.Header.Get("B") != "" {
		t.Fatal("merge modified the receiver's headers")
	}
}

func TestWebSocketConfigValidate(t *testing.T) {
	for name, cfg := range map[string]WebSocketConfig{
		"level too high": {Deflate: &WebSocketDeflate{Level: 10}},
		"level too low":  {Deflate: &WebSocketDeflate{Level: -3}},
		"threshold":      {Deflate: &WebSocketDeflate{Threshold: -1}},
		"queue":          {MaxQueue: -1},
		"interval":       {PingInterval: -1},
	} {
		if cfg.Validate() == nil {
			t.Errorf("%s: Validate accepted %+v", name, cfg)
		}
	}
	if err := (WebSocketConfig{Deflate: &WebSocketDeflate{Level: -2}}).Validate(); err != nil {
		t.Errorf("HuffmanOnly: %v", err)
	}
	if err := (WebSocketConfig{}).Validate(); err != nil {
		t.Errorf("zero value: %v", err)
	}
	// An invalid level that reaches Accept is an error, not a panic.
	res := newWSResult[error]()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws := NewWebSocket(w, r)
		defer ws.Abort()
		res.put(ws.Accept(wsCtx, AcceptConfig(WebSocketConfig{Deflate: &WebSocketDeflate{Level: 42}})))
	}))
	defer srv.Close()
	_, _, _, nc := wsDial(t, &wsTestServer{Server: srv}, wsDialOpts{})
	defer nc.Close()
	if err := res.get(t); err == nil {
		t.Fatal("Accept accepted an invalid deflate level")
	}
}

// ---- Origin

func TestWebSocketCheckOrigin(t *testing.T) {
	wsLeakCheck(t)
	res := newWSResult[error]()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = WithWebSocketConfig(r, WebSocketConfig{CheckOrigin: func(r *http.Request) bool {
			return r.Header.Get("Origin") == "https://ok.test"
		}})
		ws := NewWebSocket(w, r)
		defer ws.Abort()
		err := ws.Accept(wsCtx)
		res.put(err)
		if err == nil {
			_ = ws.Close(wsCtx, 1000, "")
		}
	}))
	defer srv.Close()
	s := &wsTestServer{Server: srv}

	c, resp, _, nc := wsDial(t, s, wsDialOpts{extra: http.Header{"Origin": {"https://evil.test"}}})
	defer nc.Close()
	if c != nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status %d, want 403", resp.StatusCode)
	}
	if err := res.get(t); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("Accept: %v", err)
	}

	c2, _ := wsConnect(t, s, wsDialOpts{extra: http.Header{"Origin": {"https://ok.test"}}})
	if err := res.get(t); err != nil {
		t.Fatalf("Accept with a good origin: %v", err)
	}
	wsClientCloseCode(t, c2)

	// No CheckOrigin: every origin is allowed (uvicorn).
	srv2 := newWSServer(t, func(ws *WebSocket) { _ = ws.Accept(wsCtx); _ = ws.Close(wsCtx, 1000, "") })
	wsConnect(t, srv2, wsDialOpts{extra: http.Header{"Origin": {"https://evil.test"}}})
}

// ---- JSON semantics

func TestWebSocketReceiveJSONAnyIsPythonLike(t *testing.T) {
	wsLeakCheck(t)
	res := newWSResult[any]()
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		for range 4 {
			var v any
			err := ws.ReceiveJSON(wsCtx, &v)
			if err != nil {
				res.put(err)
				continue
			}
			res.put(v)
		}
	})
	c, _ := wsConnect(t, srv, wsDialOpts{})
	wsMustWrite(t, c, wsproto.MessageText, `[12345678901234567890123, 1e400, 7, {"a": 1}]`)
	wsMustWrite(t, c, wsproto.MessageText, `NaN`)
	wsMustWrite(t, c, wsproto.MessageText, `Infinity`)
	wsMustWrite(t, c, wsproto.MessageText, `{"a":1} x`)
	arr, ok := res.get(t).([]any)
	if !ok || len(arr) != 4 {
		t.Fatalf("got %#v", arr)
	}
	if n, ok := arr[0].(*big.Int); !ok || n.String() != "12345678901234567890123" {
		t.Errorf("big integer: %#v", arr[0])
	}
	if f, ok := arr[1].(float64); !ok || !math.IsInf(f, 1) {
		t.Errorf("1e400: %#v", arr[1])
	}
	if n, ok := arr[2].(int64); !ok || n != 7 {
		t.Errorf("small integer: %#v", arr[2])
	}
	if m, ok := arr[3].(map[string]any); !ok || m["a"] != int64(1) {
		t.Errorf("object: %#v", arr[3])
	}
	for _, in := range []string{"NaN", "Infinity", "extra data"} {
		if err, ok := res.get(t).(error); !ok || err == nil {
			t.Errorf("%s: want an error", in)
		}
	}
}

// Other targets are decoded with encoding/json.
func TestWebSocketReceiveJSONTyped(t *testing.T) {
	wsLeakCheck(t)
	type msg struct {
		N int `json:"n"`
	}
	res := newWSResult[msg]()
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		var m msg
		if err := ws.ReceiveJSON(wsCtx, &m); err != nil {
			t.Errorf("ReceiveJSON: %v", err)
		}
		res.put(m)
	})
	c, _ := wsConnect(t, srv, wsDialOpts{})
	wsMustWrite(t, c, wsproto.MessageText, `{"n": 5}`)
	if got := res.get(t); got.N != 5 {
		t.Fatalf("got %+v", got)
	}
}

func TestWebSocketReceiveJSONBinaryInvalidUTF8(t *testing.T) {
	wsLeakCheck(t)
	res := newWSResult[error]()
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		var v any
		res.put(ws.ReceiveJSONMode(wsCtx, &v, WebSocketModeBinary))
		// The connection is still usable.
		res.put(ws.ReceiveJSONMode(wsCtx, &v, WebSocketModeBinary))
	})
	c, _ := wsConnect(t, srv, wsDialOpts{})
	wsMustWrite(t, c, wsproto.MessageBinary, "{\"a\":\"\xff\"}")
	wsMustWrite(t, c, wsproto.MessageBinary, `{"a":1}`)
	if err := res.get(t); err == nil || !strings.Contains(err.Error(), "UTF-8") {
		t.Fatalf("got %v, want an invalid UTF-8 error", err)
	}
	if err := res.get(t); err != nil {
		t.Fatalf("second: %v", err)
	}
}

// ---- Header injection through AcceptHeaders

func TestWebSocketAcceptHeadersInjection(t *testing.T) {
	wsLeakCheck(t)
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx, AcceptHeaders(http.Header{
			"X-Value":              {"a\r\nInjected: 1"},
			"X-Name\r\nInjected-2": {"b"},
			"Bad Name":             {"c"},
			"":                     {"d"},
			"X-Fine":               {"ok"},
		}))
		_ = ws.Close(wsCtx, 1000, "")
	})
	_, resp := wsConnect(t, srv, wsDialOpts{})
	for k := range resp.Header {
		if strings.HasPrefix(k, "Injected") || strings.Contains(k, " ") || k == "" {
			t.Errorf("injected or invalid header %q", k)
		}
	}
	if resp.Header.Get("X-Fine") != "ok" || resp.Header.Get("X-Value") == "" {
		t.Errorf("legitimate headers lost: %v", resp.Header)
	}
}

// ---- wrapped ResponseWriter

type unwrapOnlyWriter struct{ http.ResponseWriter }

func (w unwrapOnlyWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func TestWebSocketThroughWrappedResponseWriter(t *testing.T) {
	wsLeakCheck(t)
	var wg sync.WaitGroup
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wg.Add(1)
		defer wg.Done()
		ws := NewWebSocket(unwrapOnlyWriter{w}, r)
		defer ws.Abort()
		if err := ws.Accept(wsCtx); err != nil {
			t.Errorf("Accept: %v", err)
			return
		}
		_ = ws.SendText(wsCtx, "hello")
		_ = ws.Close(wsCtx, 1000, "")
	}))
	defer srv.Close()
	defer wg.Wait()
	c, _ := wsConnect(t, &wsTestServer{Server: srv}, wsDialOpts{})
	if got := wsMustReadText(t, c); got != "hello" {
		t.Fatalf("got %q", got)
	}
}

// ---- concurrency

// Abort racing with Accept: the connection is always released, Track and untrack
// pair up, and nothing leaks.
func TestWebSocketAbortRacesAccept(t *testing.T) {
	wsLeakCheck(t)
	var tracked, untracked atomic.Int32
	var wg sync.WaitGroup
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wg.Add(1)
		defer wg.Done()
		r = WithWebSocketConfig(r, WebSocketConfig{Track: func(*WebSocket) func() {
			tracked.Add(1)
			return func() { untracked.Add(1) }
		}})
		ws := NewWebSocket(w, r)
		var inner sync.WaitGroup
		inner.Go(func() { _ = ws.Accept(wsCtx) })
		inner.Go(ws.Abort)
		inner.Wait()
		ws.Abort()
		if got := ws.ApplicationState(); got != WebSocketDisconnected && got != WebSocketConnected {
			t.Errorf("state %v", got)
		}
	}))
	defer srv.Close()
	defer wg.Wait()
	for range 40 {
		_, resp, _, nc := wsDial(t, &wsTestServer{Server: srv}, wsDialOpts{})
		if resp.StatusCode == http.StatusSwitchingProtocols {
			// A client Conn was started by wsDial; the server dropped the transport.
			_ = nc.Close()
		} else {
			nc.Close()
		}
	}
	waitFor(t, func() bool { return tracked.Load() == untracked.Load() })
}

func TestWebSocketShutdownRacesAbort(t *testing.T) {
	wsLeakCheck(t)
	var wg sync.WaitGroup
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wg.Add(1)
		defer wg.Done()
		ws := NewWebSocket(w, r)
		defer ws.Abort()
		if err := ws.Accept(wsCtx, AcceptConfig(WebSocketConfig{CloseTimeout: 200 * time.Millisecond})); err != nil {
			return
		}
		var inner sync.WaitGroup
		inner.Go(func() { _ = ws.Shutdown(wsCtx, 1012, "restart") })
		inner.Go(ws.Abort)
		inner.Go(func() { _, _ = ws.ReceiveText(wsCtx) })
		inner.Go(func() { _ = ws.SendText(wsCtx, "x") })
		inner.Wait()
	}))
	defer srv.Close()
	defer wg.Wait()
	for range 20 {
		c, _ := wsConnect(t, &wsTestServer{Server: srv}, wsDialOpts{})
		wsClientCloseCode(t, c)
	}
}

// Accept holds no lock during the handshake: the state accessors answer while a
// client is slow to read the 101 (here: they just must not deadlock).
func TestWebSocketStateReadableDuringHandshake(t *testing.T) {
	wsLeakCheck(t)
	done := make(chan struct{})
	srv := newWSServer(t, func(ws *WebSocket) {
		go func() {
			defer close(done)
			for range 100 {
				_ = ws.ApplicationState()
				_ = ws.ClientState()
			}
		}()
		_ = ws.Accept(wsCtx)
		<-done
		_ = ws.Close(wsCtx, 1000, "")
	})
	c, _ := wsConnect(t, srv, wsDialOpts{})
	wsClientCloseCode(t, c)
}

// Shutdown(ctx, ...) stops waiting for the peer's close frame when ctx ends: the
// transport is dropped and the error is ctx's, long before the close timeout. The close
// frame was sent first, and the application sees the same 1012.
func TestWebSocketShutdownContext(t *testing.T) {
	wsLeakCheck(t)
	reg := make(chan *WebSocket, 1)
	res := newWSResult[*WebSocketDisconnect]()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = WithWebSocketConfig(r, WebSocketConfig{Track: func(ws *WebSocket) func() { reg <- ws; return func() {} }})
		ws := NewWebSocket(w, r)
		defer ws.Abort()
		if err := ws.Accept(wsCtx, AcceptConfig(WebSocketConfig{CloseTimeout: time.Minute})); err != nil {
			return
		}
		_, err := ws.ReceiveText(wsCtx)
		var d *WebSocketDisconnect
		_ = errors.As(err, &d)
		res.put(d)
	}))
	defer srv.Close()
	// A raw client: nothing reads yet, so nothing answers the close frame.
	_, _, br, nc := wsDial(t, &wsTestServer{Server: srv}, wsDialOpts{rawOnly: true})
	defer nc.Close()
	ws := <-reg
	ctx, cancel := context.WithTimeout(wsCtx, 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := ws.Shutdown(ctx, 1012, "restart")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Shutdown with an expiring ctx = %v, want context.DeadlineExceeded", err)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("Shutdown took %v, want it to return when ctx ended (close timeout is a minute)", d)
	}
	// The client reads now: the close frame was written before the wait ended.
	c := wsproto.NewConn(nc, br, wsproto.RoleClient, wsproto.Options{})
	if code, reason := wsClientCloseCode(t, c); code != 1012 || reason != "restart" {
		t.Fatalf("client saw %d %q, want 1012 \"restart\"", code, reason)
	}
	if d := res.get(t); d == nil || d.Code != 1012 {
		t.Fatalf("application disconnect %+v, want 1012", d)
	}
}

// A ctx that is already done must not drop the close frame (a server whose graceful
// timeout is zero still says goodbye with 1012): the frame is sent, only the wait for the
// peer's answer is given up.
func TestWebSocketShutdownCancelledContext(t *testing.T) {
	wsLeakCheck(t)
	for _, silent := range []bool{true, false} {
		reg := make(chan *WebSocket, 1)
		res := newWSResult[*WebSocketDisconnect]()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r = WithWebSocketConfig(r, WebSocketConfig{Track: func(ws *WebSocket) func() { reg <- ws; return func() {} }})
			ws := NewWebSocket(w, r)
			defer ws.Abort()
			if err := ws.Accept(wsCtx, AcceptConfig(WebSocketConfig{CloseTimeout: time.Minute})); err != nil {
				return
			}
			_, err := ws.ReceiveText(wsCtx)
			var d *WebSocketDisconnect
			_ = errors.As(err, &d)
			res.put(d)
		}))
		ctx, cancel := context.WithCancel(wsCtx)
		cancel()
		var c *wsproto.Conn
		if silent {
			_, _, br, nc := wsDial(t, &wsTestServer{Server: srv}, wsDialOpts{rawOnly: true})
			ws := <-reg
			if err := ws.Shutdown(ctx, 1012, "bye"); !errors.Is(err, context.Canceled) {
				t.Fatalf("silent peer: Shutdown with a cancelled ctx = %v, want context.Canceled", err)
			}
			c = wsproto.NewConn(nc, br, wsproto.RoleClient, wsproto.Options{})
			defer nc.Close()
		} else {
			// A reading client may answer before ctx is looked at, so the error is nil or
			// context.Canceled; what must hold is that the frame arrives.
			c, _ = wsConnect(t, &wsTestServer{Server: srv}, wsDialOpts{})
			ws := <-reg
			if err := ws.Shutdown(ctx, 1012, "bye"); err != nil && !errors.Is(err, context.Canceled) {
				t.Fatalf("reading peer: Shutdown = %v", err)
			}
		}
		if code, reason := wsClientCloseCode(t, c); code != 1012 || reason != "bye" {
			t.Fatalf("silent=%v: client saw %d %q, want 1012 \"bye\"", silent, code, reason)
		}
		if d := res.get(t); d == nil || d.Code != 1012 {
			t.Fatalf("silent=%v: application disconnect %+v, want 1012", silent, d)
		}
		srv.Close()
	}
}
