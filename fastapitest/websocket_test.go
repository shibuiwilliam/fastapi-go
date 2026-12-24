package fastapitest_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// The TestClient of Starlette (websocket_connect, WebSocketTestSession) and of FastAPI
// (docs_src/app_testing/tutorial002.py, tests/test_ws_router.py): in-memory
// WebSocket sessions.

type wsMsg struct {
	Msg string `json:"msg"`
}

// wsApp is an app with the WebSocket routes the tests below use.
func wsApp(handlerDone *atomic.Int32) *fastapi.App {
	app := fastapi.New()
	// docs_src/app_testing/tutorial002.py
	fastapi.WebSocketRoute(app, "/ws", func(ctx context.Context, ws *fastapi.WebSocket, _ struct{}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		if err := ws.SendJSON(ctx, wsMsg{"Hello WebSocket"}); err != nil {
			return err
		}
		return ws.Close(ctx, 1000, "")
	}, fastapi.Name("websocket"))
	fastapi.WebSocketRoute(app, "/echo", func(ctx context.Context, ws *fastapi.WebSocket, _ struct{}) error {
		defer func() {
			if handlerDone != nil {
				time.Sleep(20 * time.Millisecond) // work after the client left
				handlerDone.Add(1)
			}
		}()
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		for {
			data, err := ws.ReceiveText(ctx)
			if err != nil {
				return err
			}
			if err := ws.SendText(ctx, "Message text was: "+data); err != nil {
				return err
			}
		}
	}, fastapi.Name("echo"))
	fastapi.WebSocketRoute(app, "/echo-bytes", func(ctx context.Context, ws *fastapi.WebSocket, _ struct{}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		for {
			b, err := ws.ReceiveBytes(ctx)
			if err != nil {
				return err
			}
			if err := ws.SendBytes(ctx, append([]byte("got:"), b...)); err != nil {
				return err
			}
		}
	}, fastapi.Name("echo_bytes"))
	fastapi.WebSocketRoute(app, "/echo-json", func(ctx context.Context, ws *fastapi.WebSocket, _ struct{}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		for {
			var v map[string]any
			if err := ws.ReceiveJSON(ctx, &v); err != nil {
				return err
			}
			if err := ws.SendJSON(ctx, v); err != nil {
				return err
			}
		}
	}, fastapi.Name("echo_json"))
	fastapi.WebSocketRoute(app, "/echo-json-binary", func(ctx context.Context, ws *fastapi.WebSocket, _ struct{}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		var v map[string]any
		if err := ws.ReceiveJSONMode(ctx, &v, fastapi.WebSocketModeBinary); err != nil {
			return err
		}
		return ws.SendJSONMode(ctx, v, fastapi.WebSocketModeBinary)
	}, fastapi.Name("echo_json_binary"))
	fastapi.WebSocketRoute(app, "/sub", func(ctx context.Context, ws *fastapi.WebSocket, _ struct{}) error {
		offered := ws.Subprotocols()
		var opts []fastapi.AcceptOption
		if len(offered) > 0 {
			opts = append(opts, fastapi.AcceptSubprotocol(offered[len(offered)-1]),
				fastapi.AcceptHeaders(http.Header{"X-Extra": {"yes"}}))
		}
		if err := ws.Accept(ctx, opts...); err != nil {
			return err
		}
		return ws.SendText(ctx, strings.Join(offered, "|"))
	}, fastapi.Name("sub"))
	fastapi.WebSocketRoute(app, "/info", func(ctx context.Context, ws *fastapi.WebSocket, _ struct{}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		hs := ws.Headers()
		h := func(k string) string { v, _ := hs.Get(k); return v }
		for _, s := range []string{
			ws.AbsoluteURL().String(),
			ws.Client().String(),
			ws.CookieMap()["session"],
			h("x-token"),
			h("user-agent"),
			h("connection"),
			h("sec-websocket-version"),
		} {
			if err := ws.SendText(ctx, s); err != nil {
				return err
			}
		}
		return nil
	}, fastapi.Name("info"))
	fastapi.WebSocketRoute(app, "/deny", func(ctx context.Context, ws *fastapi.WebSocket, _ struct{}) error {
		return ws.SendDenialResponse(ctx, fastapi.NewJSONResponse(http.StatusUnauthorized, map[string]string{"detail": "no way"}))
	}, fastapi.Name("deny"))
	fastapi.WebSocketRoute(app, "/refuse", func(ctx context.Context, ws *fastapi.WebSocket, _ struct{}) error {
		return ws.Close(ctx, 1008, "go away")
	}, fastapi.Name("refuse"))
	fastapi.WebSocketRoute(app, "/closes", func(ctx context.Context, ws *fastapi.WebSocket, _ struct{}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		if err := ws.SendText(ctx, "bye"); err != nil {
			return err
		}
		return ws.Close(ctx, 4001, "custom")
	}, fastapi.Name("closes"))
	fastapi.WebSocketRoute(app, "/returns", func(ctx context.Context, ws *fastapi.WebSocket, _ struct{}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		return ws.SendText(ctx, "only this")
	}, fastapi.Name("returns"))
	fastapi.WebSocketRoute(app, "/panic", func(ctx context.Context, ws *fastapi.WebSocket, _ struct{}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		if _, err := ws.ReceiveText(ctx); err != nil {
			return err
		}
		panic("boom")
	}, fastapi.Name("panic"))
	fastapi.WebSocketRoute(app, "/hang", func(ctx context.Context, ws *fastapi.WebSocket, _ struct{}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		<-ctx.Done()
		return nil
	}, fastapi.Name("hang"))
	fastapi.Get(app, "/http", func(ctx context.Context, _ struct{}) (any, error) {
		return wsMsg{"Hello World"}, nil
	}, fastapi.Name("read_main"))
	return app
}

func TestWebSocketConnectTutorial002(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, wsApp(nil))
	c.Get("/http").AssertStatus(200)
	ws := c.WebSocketConnect("/ws")
	var got wsMsg
	ws.ReceiveJSON(&got)
	if got.Msg != "Hello WebSocket" {
		t.Fatalf("got %+v", got)
	}
}

func TestWebSocketSendReceive(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, wsApp(nil))

	ws := c.WebSocketConnect("/echo")
	for _, m := range []string{"one", "two", "café \U0001F600"} {
		ws.SendText(m)
		if got := ws.ReceiveText(); got != "Message text was: "+m {
			t.Fatalf("got %q", got)
		}
	}

	wb := c.WebSocketConnect("/echo-bytes")
	wb.SendBytes([]byte{0, 1, 2, 255})
	if got := wb.ReceiveBytes(); string(got) != "got:\x00\x01\x02\xff" {
		t.Fatalf("got %q", got)
	}

	wj := c.WebSocketConnect("/echo-json")
	wj.SendJSON(map[string]any{"a": 1, "html": "<b>&"})
	var v map[string]any
	wj.ReceiveJSON(&v)
	if v["a"] != float64(1) || v["html"] != "<b>&" {
		t.Fatalf("got %v", v)
	}

	// mode="binary" of send_json / receive_json
	wjb := c.WebSocketConnect("/echo-json-binary")
	wjb.SendJSONBinary(map[string]string{"k": "v"})
	var vb map[string]string
	wjb.ReceiveJSONBinary(&vb)
	if vb["k"] != "v" {
		t.Fatalf("got %v", vb)
	}
}

func TestWebSocketReceiveWrongType(t *testing.T) {
	t.Parallel()
	mustFail(t, "binary message", func(ft *fakeTB) {
		c := fastapitest.New(ft, wsApp(nil))
		ws := c.WebSocketConnect("/echo-bytes")
		ws.SendBytes([]byte("x"))
		ws.ReceiveText()
	})
	mustFail(t, "text message", func(ft *fakeTB) {
		c := fastapitest.New(ft, wsApp(nil))
		ws := c.WebSocketConnect("/echo")
		ws.SendText("x")
		ws.ReceiveBytes()
	})
	mustFail(t, "cannot decode", func(ft *fakeTB) {
		c := fastapitest.New(ft, wsApp(nil))
		ws := c.WebSocketConnect("/echo")
		ws.SendText("x")
		var v map[string]any
		ws.ReceiveJSON(&v)
	})
}

func TestWebSocketReceiveLowLevel(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, wsApp(nil))
	ws := c.WebSocketConnect("/echo-bytes")
	ws.SendBytes([]byte("a"))
	typ, data, err := ws.Receive()
	if err != nil || typ != fastapitest.BinaryMessage || string(data) != "got:a" {
		t.Fatalf("Receive = %v %q %v", typ, data, err)
	}
	ws2 := c.WebSocketConnect("/echo")
	ws2.SendText("a")
	typ, data, err = ws2.Receive()
	if err != nil || typ != fastapitest.TextMessage || string(data) != "Message text was: a" {
		t.Fatalf("Receive = %v %q %v", typ, data, err)
	}
}

func TestWebSocketSubprotocolAndHeaders(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, wsApp(nil))
	ws := c.WebSocketConnect("/sub", fastapitest.WebSocketSubprotocols("v1", "v2"))
	if got := ws.ReceiveText(); got != "v1|v2" {
		t.Fatalf("offered = %q", got)
	}
	if ws.Subprotocol() != "v2" {
		t.Fatalf("Subprotocol = %q", ws.Subprotocol())
	}
	if got := ws.Header().Get("X-Extra"); got != "yes" {
		t.Fatalf("X-Extra = %q (%v)", got, ws.Header())
	}
	if got := ws.Header().Get("Upgrade"); !strings.EqualFold(got, "websocket") {
		t.Fatalf("Upgrade = %q", got)
	}

	none := c.WebSocketConnect("/sub")
	if got := none.ReceiveText(); got != "" || none.Subprotocol() != "" {
		t.Fatalf("no subprotocol: %q %q", got, none.Subprotocol())
	}
}

func TestWebSocketRequestAsTheHandlerSeesIt(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, wsApp(nil), fastapitest.Cookie("session", "s3"))
	ws := c.WebSocketConnect("/info?a=1", fastapitest.Header("X-Token", "tok"))
	want := []string{"ws://testserver/info?a=1", "testclient:50000", "s3", "tok", "testclient", "Upgrade", "13"}
	for i, w := range want {
		if got := ws.ReceiveText(); got != w {
			t.Fatalf("message %d = %q, want %q", i, got, w)
		}
	}
}

func TestWebSocketSchemeIsWSSForHTTPS(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, wsApp(nil), fastapitest.BaseURL("https://example.org"))
	ws := c.WebSocketConnect("/info")
	if got := ws.ReceiveText(); got != "wss://example.org/info" {
		t.Fatalf("url = %q", got)
	}
}

func TestWebSocketConnectAcceptsWSURLs(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, wsApp(nil))
	ws := c.WebSocketConnect("ws://other.example/info")
	if got := ws.ReceiveText(); got != "ws://other.example/info" {
		t.Fatalf("url = %q", got)
	}
}

func TestWebSocketHeadersDefaultsCanBeReplaced(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, wsApp(nil))
	ws := c.WebSocketConnect("/info", fastapitest.Header("User-Agent", "mine"))
	for range 4 {
		ws.ReceiveText()
	}
	if got := ws.ReceiveText(); got != "mine" {
		t.Fatalf("user-agent = %q", got)
	}
}

func TestWebSocketDenialResponse(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, wsApp(nil))
	ws, err := c.TryWebSocketConnect("/deny")
	if ws != nil || err == nil {
		t.Fatalf("session = %v, err = %v", ws, err)
	}
	var d *fastapitest.WebSocketDenialError
	if !errors.As(err, &d) {
		t.Fatalf("err = %T %v", err, err)
	}
	if d.Response.StatusCode != 401 || d.Response.Text() != `{"detail":"no way"}` {
		t.Fatalf("denial = %d %q", d.Response.StatusCode, d.Response.Text())
	}
	if d.Response.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("headers = %v", d.Response.Header)
	}
	if d.Closed {
		t.Fatal("a denial response is not a close")
	}
	if !strings.Contains(err.Error(), "401") {
		t.Fatalf("Error() = %q", err.Error())
	}

	mustFail(t, "401", func(ft *fakeTB) {
		fastapitest.New(ft, wsApp(nil)).WebSocketConnect("/deny")
	})
}

func TestWebSocketClosedBeforeAccept(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, wsApp(nil))
	// Starlette: WebSocketDisconnect(code, reason) from __enter__; a server answers 403.
	_, err := c.TryWebSocketConnect("/refuse")
	var d *fastapitest.WebSocketDenialError
	if !errors.As(err, &d) {
		t.Fatalf("err = %v", err)
	}
	if !d.Closed || d.Code != 1008 || d.Reason != "go away" || d.Response.StatusCode != 403 {
		t.Fatalf("denial = %+v (status %d)", d, d.Response.StatusCode)
	}
	mustFail(t, "1008", func(ft *fakeTB) {
		fastapitest.New(ft, wsApp(nil)).WebSocketConnect("/refuse")
	})
}

// tests/test_ws_router.py: test_wrong_uri.
func TestWebSocketUnknownPathClosesWith1000(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, wsApp(nil))
	_, err := c.TryWebSocketConnect("/no-router/")
	var d *fastapitest.WebSocketDenialError
	if !errors.As(err, &d) {
		t.Fatalf("err = %v", err)
	}
	if !d.Closed || d.Code != 1000 || d.Response.StatusCode != 403 {
		t.Fatalf("denial = %+v (status %d)", d, d.Response.StatusCode)
	}
}

func TestWebSocketServerClose(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, wsApp(nil))
	ws := c.WebSocketConnect("/closes")
	if got := ws.ReceiveText(); got != "bye" {
		t.Fatalf("got %q", got)
	}
	_, _, err := ws.Receive()
	var ce *fastapitest.WebSocketCloseError
	if !errors.As(err, &ce) || ce.Code != 4001 || ce.Reason != "custom" {
		t.Fatalf("err = %v", err)
	}
	// The same close is reported again.
	if _, _, err2 := ws.Receive(); !errors.As(err2, &ce) || ce.Code != 4001 {
		t.Fatalf("second Receive: %v", err2)
	}
	ws.Close() // the session is already over: nothing to do

	w2 := c.WebSocketConnect("/closes")
	w2.ReceiveText()
	cl := w2.ReceiveClose()
	if cl.Code != 4001 || cl.Reason != "custom" {
		t.Fatalf("ReceiveClose = %+v", cl)
	}

	mustFail(t, "4001", func(ft *fakeTB) {
		w := fastapitest.New(ft, wsApp(nil)).WebSocketConnect("/closes")
		w.ReceiveText()
		w.ReceiveText()
	})
	mustFail(t, "want a close", func(ft *fakeTB) {
		w := fastapitest.New(ft, wsApp(nil)).WebSocketConnect("/closes")
		w.ReceiveClose()
	})
}

func TestWebSocketHandlerReturnsWithoutClosing(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, wsApp(nil))
	ws := c.WebSocketConnect("/returns")
	if got := ws.ReceiveText(); got != "only this" {
		t.Fatalf("got %q", got)
	}
	// uvicorn drops the connection when the app returns: no close frame (1006 on
	// the wire).
	_, _, err := ws.Receive()
	var ce *fastapitest.WebSocketCloseError
	if !errors.As(err, &ce) || ce.Code != 1006 {
		t.Fatalf("err = %v", err)
	}
}

func TestWebSocketSendAfterServerClose(t *testing.T) {
	t.Parallel()
	mustFail(t, "closed", func(ft *fakeTB) {
		ws := fastapitest.New(ft, wsApp(nil)).WebSocketConnect("/closes")
		ws.ReceiveText()
		ws.ReceiveClose()
		ws.SendText("late")
	})
}

func TestWebSocketCloseWaitsForTheHandler(t *testing.T) {
	t.Parallel()
	var done atomic.Int32
	c := fastapitest.New(t, wsApp(&done))
	ws := c.WebSocketConnect("/echo")
	ws.SendText("x")
	ws.ReceiveText()
	ws.Close()
	if done.Load() != 1 {
		t.Fatal("Close returned before the handler did")
	}
	ws.Close() // idempotent
	ws.CloseWith(1001, "again")
	if done.Load() != 1 {
		t.Fatal("handler ran twice")
	}
}

func TestWebSocketCloseCodeReachesTheHandler(t *testing.T) {
	t.Parallel()
	var code atomic.Int32
	var reason atomic.Value
	app := fastapi.New()
	fastapi.WebSocketRoute(app, "/ws", func(ctx context.Context, ws *fastapi.WebSocket, _ struct{}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		_, err := ws.ReceiveText(ctx)
		var d *fastapi.WebSocketDisconnect
		if errors.As(err, &d) {
			code.Store(int32(d.Code))
			reason.Store(d.Reason)
			return nil
		}
		return err
	}, fastapi.Name("ws"))
	c := fastapitest.New(t, app)
	c.WebSocketConnect("/ws").CloseWith(4242, "bye now")
	if code.Load() != 4242 || reason.Load() != "bye now" {
		t.Fatalf("handler saw %d %v", code.Load(), reason.Load())
	}
	// Close() is 1000, the default of WebSocketTestSession.close.
	c.WebSocketConnect("/ws").Close()
	if code.Load() != 1000 {
		t.Fatalf("handler saw %d", code.Load())
	}
}

func TestWebSocketClosedInCleanup(t *testing.T) {
	t.Parallel()
	var done atomic.Int32
	t.Run("sub", func(t *testing.T) {
		c := fastapitest.New(t, wsApp(&done))
		ws := c.WebSocketConnect("/echo")
		ws.SendText("x")
		ws.ReceiveText()
		// no Close: t.Cleanup does it
	})
	if done.Load() != 1 {
		t.Fatalf("the session was not closed when the test ended (done = %d)", done.Load())
	}
}

func TestWebSocketServerPanic(t *testing.T) {
	t.Parallel()
	mustFail(t, "boom", func(ft *fakeTB) {
		ws := fastapitest.New(ft, wsApp(nil)).WebSocketConnect("/panic")
		ws.SendText("go")
		ws.Close()
	})
	// RaiseServerExceptions(false): the session just ends.
	c := fastapitest.New(t, wsApp(nil), fastapitest.RaiseServerExceptions(false))
	ws := c.WebSocketConnect("/panic")
	ws.SendText("go")
	if _, _, err := ws.Receive(); err == nil {
		t.Fatal("no close after the panic")
	}
	ws.Close()
}

func TestWebSocketPanicIsReportedWhenTheTestEnds(t *testing.T) {
	t.Parallel()
	ft := expect(t, func(ft *fakeTB) {
		ws := fastapitest.New(ft, wsApp(nil)).WebSocketConnect("/panic")
		ws.SendText("go")
		// never closed: the cleanup reports the panic
	})
	if !ft.Failed() || !strings.Contains(ft.messages(), "boom") {
		t.Fatalf("messages = %q", ft.messages())
	}
}

func TestWebSocketReceiveTimeout(t *testing.T) {
	t.Parallel()
	mustFail(t, "no message", func(ft *fakeTB) {
		c := fastapitest.New(ft, wsApp(nil), fastapitest.WebSocketTimeout(50*time.Millisecond))
		ws := c.WebSocketConnect("/hang")
		ws.ReceiveText()
	})
}

func TestWebSocketClientCloseEndsOpenSessions(t *testing.T) {
	t.Parallel()
	ft := expect(t, func(ft *fakeTB) {
		c := fastapitest.New(ft, wsApp(nil))
		ws := c.WebSocketConnect("/hang")
		c.Close() // the handler is blocked on its context: Close must end it
		_ = ws
	})
	if ft.Failed() {
		t.Fatalf("unexpected failure: %s", ft.messages())
	}
}

func TestWebSocketOnClosedClient(t *testing.T) {
	t.Parallel()
	mustFail(t, "closed", func(ft *fakeTB) {
		c := fastapitest.New(ft, wsApp(nil))
		c.Close()
		c.WebSocketConnect("/ws")
	})
}

func TestWebSocketWithT(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, wsApp(nil))
	for _, name := range []string{"a", "b"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := c.WithT(t)
			ws := c.WebSocketConnect("/echo")
			ws.SendText(name)
			if got := ws.ReceiveText(); got != "Message text was: "+name {
				t.Fatalf("got %q", got)
			}
		})
	}
}

func TestWebSocketMany(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, wsApp(nil))
	var sessions []*fastapitest.WebSocketSession
	for range 5 {
		sessions = append(sessions, c.WebSocketConnect("/echo"))
	}
	for i, ws := range sessions {
		ws.SendText(strings.Repeat("x", i))
	}
	for i, ws := range sessions {
		if got := ws.ReceiveText(); got != "Message text was: "+strings.Repeat("x", i) {
			t.Fatalf("session %d: %q", i, got)
		}
	}
}

func TestWebSocketLargeMessages(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, wsApp(nil))
	ws := c.WebSocketConnect("/echo-bytes")
	big := make([]byte, 300_000)
	for i := range big {
		big[i] = byte(i)
	}
	ws.SendBytes(big)
	got := ws.ReceiveBytes()
	if len(got) != len(big)+4 || string(got[4:]) != string(big) {
		t.Fatalf("got %d bytes", len(got))
	}
}

func TestWebSocketHandshakeRequestFailures(t *testing.T) {
	t.Parallel()
	// A plain http.Handler that never upgrades: the answer is a denial.
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusTeapot)
	})
	c := fastapitest.New(t, h)
	_, err := c.TryWebSocketConnect("/")
	var d *fastapitest.WebSocketDenialError
	if !errors.As(err, &d) || d.Response.StatusCode != http.StatusTeapot || d.Closed {
		t.Fatalf("err = %v", err)
	}
	// A handler that hijacks and then hangs up without a handshake.
	h2 := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nc, _, err := http.NewResponseController(w).Hijack()
		if err == nil {
			nc.Close()
		}
	})
	mustFail(t, "handshake", func(ft *fakeTB) {
		fastapitest.New(ft, h2).WebSocketConnect("/")
	})
}

// A handler that does not read must not block the client's sends for ever.
func TestWebSocketSendDoesNotBlockOnABusyHandler(t *testing.T) {
	t.Parallel()
	app := fastapi.New()
	release := make(chan struct{})
	fastapi.WebSocketRoute(app, "/slow", func(ctx context.Context, ws *fastapi.WebSocket, _ struct{}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		<-release
		for {
			if _, err := ws.ReceiveText(ctx); err != nil {
				return nil
			}
		}
	}, fastapi.Name("slow"))
	c := fastapitest.New(t, app)
	ws := c.WebSocketConnect("/slow")
	done := make(chan struct{})
	go func() {
		defer close(done)
		// the pipe is synchronous, the reader of the server holds a few messages
		// ahead; more than that has to wait for the handler.
		for range 3 {
			ws.SendText("m")
		}
	}()
	time.Sleep(20 * time.Millisecond)
	close(release)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("SendText blocked")
	}
}

func TestWebSocketCloseWithInvalidCode(t *testing.T) {
	t.Parallel()
	mustFail(t, "invalid close status code", func(ft *fakeTB) {
		ws := fastapitest.New(ft, wsApp(nil)).WebSocketConnect("/echo")
		ws.CloseWith(1005, "")
	})
	mustFail(t, "longer than 123 bytes", func(ft *fakeTB) {
		ws := fastapitest.New(ft, wsApp(nil)).WebSocketConnect("/echo")
		ws.CloseWith(1000, strings.Repeat("x", 124))
	})
}

func TestWebSocketPanicBeforeAccept(t *testing.T) {
	t.Parallel()
	app := fastapi.New()
	fastapi.WebSocketRoute(app, "/early", func(ctx context.Context, ws *fastapi.WebSocket, _ struct{}) error {
		panic("early boom")
	}, fastapi.Name("early"))
	mustFail(t, "early boom", func(ft *fakeTB) {
		_, _ = fastapitest.New(ft, app).TryWebSocketConnect("/early")
	})
	// RaiseServerExceptions(false): the 500 is the denial.
	c := fastapitest.New(t, app, fastapitest.RaiseServerExceptions(false))
	_, err := c.TryWebSocketConnect("/early")
	var d *fastapitest.WebSocketDenialError
	if !errors.As(err, &d) || d.Response.StatusCode != 500 || len(d.Response.ServerErrors) != 1 {
		t.Fatalf("err = %v", err)
	}
}

func TestWebSocketGetWithoutUpgradeHeadersIsAnHTTPRequest(t *testing.T) {
	t.Parallel()
	// A WebSocket route does not answer a plain GET: it is the WebSocket scope only.
	c := fastapitest.New(t, wsApp(nil))
	c.Get("/echo").AssertStatus(404)
}
