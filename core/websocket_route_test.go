package core

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/wsproto"
	"github.com/shibuiwilliam/fastapi-go/openapi"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// WebSocket routes (P9-05; FastAPI: APIWebSocketRoute, get_websocket_app and
// websocket_session in routing.py, tests/test_ws_router.py and
// tests/test_tutorial/test_websockets). The client is the client side of
// internal/wsproto over a real connection: the TestClient of fastapitest comes with
// P9-06.

// appServer serves a over a real listener.
func appServer(t *testing.T, a *App) *wsTestServer {
	t.Helper()
	wsLeakCheck(t)
	s := &wsTestServer{Server: httptest.NewServer(a)}
	t.Cleanup(func() {
		s.Close()
		s.wg.Wait()
	})
	return s
}

// wsDenied dials and requires that the handshake was refused with status.
func wsDenied(t *testing.T, s *wsTestServer, o wsDialOpts, status int) {
	t.Helper()
	c, resp, _, nc := wsDial(t, s, o)
	defer nc.Close()
	if c != nil {
		c.CloseNow()
		t.Fatalf("handshake accepted, want %d", status)
	}
	if resp.StatusCode != status {
		t.Fatalf("handshake status = %d, want %d", resp.StatusCode, status)
	}
}

type wrEchoIn struct {
	ItemID string  `path:"item_id"`
	Q      *int    `query:"q"`
	Agent  string  `header:"x-agent"`
	Sess   *string `cookie:"session"`
}

func wrEchoApp() *App {
	a := New()
	WebSocketRoute(a, "/items/{item_id}/ws", func(ctx context.Context, ws *WebSocket, in wrEchoIn) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		q, sess := "none", "none"
		if in.Q != nil {
			q = itoa(*in.Q)
		}
		if in.Sess != nil {
			sess = *in.Sess
		}
		return ws.SendText(ctx, in.ItemID+"|"+q+"|"+in.Agent+"|"+sess)
	}, Name("echo"), Name("ws1"))
	return a
}

func TestWebSocketRouteBindsPathQueryHeaderCookie(t *testing.T) {
	t.Parallel()
	s := appServer(t, wrEchoApp())
	c, _ := wsConnect(t, s, wsDialOpts{
		path:  "/items/foo/ws?q=3",
		extra: http.Header{"X-Agent": {"bot"}, "Cookie": {"session=abc"}},
	})
	if got := wsMustReadText(t, c); got != "foo|3|bot|abc" {
		t.Fatalf("got %q", got)
	}
}

// A validation error is raised before the handler runs, so before Accept: the
// handshake is refused with 403 (uvicorn: websocket.close before websocket.accept).
// The TestClient shows it as a disconnect with code 1008 (test_websocket_invalid_data).
func TestWebSocketRouteValidationErrorRefusesTheHandshake(t *testing.T) {
	t.Parallel()
	s := appServer(t, wrEchoApp())
	wsDenied(t, s, wsDialOpts{path: "/items/foo/ws?q=bar", extra: http.Header{"X-Agent": {"bot"}}}, http.StatusForbidden)
	wsDenied(t, s, wsDialOpts{path: "/items/foo/ws"}, http.StatusForbidden) // missing header
}

// The handler is not called when the input is invalid.
func TestWebSocketRouteValidationErrorSkipsTheHandler(t *testing.T) {
	t.Parallel()
	called := make(chan struct{}, 1)
	a := New()
	WebSocketRoute(a, "/ws", func(context.Context, *WebSocket, struct {
		N int `query:"n"`
	}) error {
		called <- struct{}{}
		return nil
	}, Name("ws2"))
	s := appServer(t, a)
	wsDenied(t, s, wsDialOpts{path: "/ws?n=x"}, http.StatusForbidden)
	select {
	case <-called:
		t.Fatal("the handler ran")
	default:
	}
}

type wrDep struct{ V string }

// WebSocketException before Accept: 403. After Accept: the close frame carries the
// code and the reason.
func TestWebSocketRouteWebSocketException(t *testing.T) {
	t.Parallel()
	a := New()
	WebSocketRoute(a, "/before", func(context.Context, *WebSocket, struct{}) error {
		return exceptions.NewWebSocketException(1008, "nope")
	}, Name("ws3"))
	WebSocketRoute(a, "/after", func(ctx context.Context, ws *WebSocket, _ struct{}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		return exceptions.NewWebSocketException(4001, "custom")
	}, Name("ws4"))
	WebSocketRoute(a, "/wrapped", func(ctx context.Context, ws *WebSocket, _ struct{}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		return errors.Join(errors.New("context"), exceptions.NewWebSocketException(1011, "wrapped"))
	}, Name("ws5"))
	s := appServer(t, a)
	wsDenied(t, s, wsDialOpts{path: "/before"}, http.StatusForbidden)
	for path, want := range map[string]struct {
		code   int
		reason string
	}{"/after": {4001, "custom"}, "/wrapped": {1011, "wrapped"}} {
		c, _ := wsConnect(t, s, wsDialOpts{path: path})
		code, reason := wsClientCloseCode(t, c)
		if code != want.code || reason != want.reason {
			t.Fatalf("%s: closed with %d %q, want %d %q", path, code, reason, want.code, want.reason)
		}
	}
}

// A dependency raises a WebSocketException (tutorial002: get_cookie_or_token).
func TestWebSocketRouteDependencyWebSocketException(t *testing.T) {
	t.Parallel()
	a := New()
	Provide(a, func(_ context.Context, in struct {
		Session *string `cookie:"session"`
		Token   *string `query:"token"`
	}) (wrDep, error) {
		switch {
		case in.Session != nil:
			return wrDep{*in.Session}, nil
		case in.Token != nil:
			return wrDep{*in.Token}, nil
		}
		return wrDep{}, exceptions.NewWebSocketException(1008, "")
	})
	WebSocketRoute(a, "/ws", func(ctx context.Context, ws *WebSocket, in struct {
		D wrDep `depends:""`
	}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		return ws.SendText(ctx, in.D.V)
	}, Name("ws6"))
	s := appServer(t, a)
	wsDenied(t, s, wsDialOpts{path: "/ws"}, http.StatusForbidden)
	c, _ := wsConnect(t, s, wsDialOpts{path: "/ws?token=t1"})
	if got := wsMustReadText(t, c); got != "t1" {
		t.Fatalf("got %q", got)
	}
	c2, _ := wsConnect(t, s, wsDialOpts{path: "/ws?token=t1", extra: http.Header{"Cookie": {"session=s1"}}})
	if got := wsMustReadText(t, c2); got != "s1" {
		t.Fatalf("got %q", got)
	}
}

// The validation error that happens after Accept (the handler did it itself; a
// dependency cannot accept) closes with 1008 and the JSON of the errors that fits the
// frame.
func TestWebSocketRouteValidationErrorAfterAcceptCloses1008(t *testing.T) {
	t.Parallel()
	a := New()
	WebSocketRoute(a, "/ws", func(ctx context.Context, ws *WebSocket, _ struct{}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		return exceptions.NewWebSocketRequestValidationError([]schema.ErrorDetail{
			{Type: "missing", Loc: schema.Loc{"query", "q"}, Msg: "Field required", Input: nil},
		})
	}, Name("ws7"))
	s := appServer(t, a)
	c, _ := wsConnect(t, s, wsDialOpts{path: "/ws"})
	code, reason := wsClientCloseCode(t, c)
	if code != 1008 {
		t.Fatalf("code = %d", code)
	}
	if reason != `[{"type":"missing","loc":["query","q"],"msg":"Field required","input":null}]` {
		t.Fatalf("reason = %q", reason)
	}
}

func TestValidationReasonFitsTheFrame(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("x", 300)
	mk := func(n int, msg string, input any) []schema.ErrorDetail {
		var out []schema.ErrorDetail
		for i := 0; i < n; i++ {
			out = append(out, schema.ErrorDetail{Type: "int_parsing", Loc: schema.Loc{"query", "q"}, Msg: msg, Input: input})
		}
		return out
	}
	for _, tc := range []struct {
		name string
		errs []schema.ErrorDetail
		want string // exact when set
		n    int    // number of errors expected when not empty
	}{
		{"empty", nil, "[]", 0},
		{"as pydantic", mk(1, "Field required", nil), `[{"type":"int_parsing","loc":["query","q"],"msg":"Field required","input":null}]`, 1},
		{"input dropped", mk(1, "Input should be a valid integer", long), "", 1},
		{"two without input", mk(2, "Input should be a valid integer", long), "", 2},
		{"as many as fit", mk(10, "Input should be a valid integer", long), "", -1},
		{"msg too long", mk(1, long, nil), `[{"type":"int_parsing","loc":["query","q"]}]`, 1},
		{"non-ascii", mk(3, "値は整数である必要があります", "あ"), "", -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := validationReason(tc.errs)
			if len(got) > 123 {
				t.Fatalf("%d bytes: %s", len(got), got)
			}
			if !utf8.ValidString(got) {
				t.Fatalf("not UTF-8: %q", got)
			}
			var v []map[string]any
			if err := json.Unmarshal([]byte(got), &v); err != nil {
				t.Fatalf("not JSON: %v: %s", err, got)
			}
			if tc.want != "" && got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
			if tc.n >= 0 && len(v) != tc.n {
				t.Fatalf("%d errors in %s, want %d", len(v), got, tc.n)
			}
			if tc.n < 0 && (len(v) < 1 || len(v) >= len(tc.errs)) {
				t.Fatalf("%d errors in %s, want some but not all of %d", len(v), got, len(tc.errs))
			}
			if tc.name == "input dropped" {
				if _, ok := v[0]["input"]; ok {
					t.Fatalf("input kept: %s", got)
				}
			}
		})
	}
}

type wrLog struct {
	mu sync.Mutex
	s  []string
}

func (l *wrLog) add(s string) { l.mu.Lock(); l.s = append(l.s, s); l.mu.Unlock() }
func (l *wrLog) get() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.s...)
}

// The cleanups run when the connection ends: function scope first, then request
// scope, each last to first (FastAPI: function_stack inside request_stack), and not
// before.
func TestWebSocketRouteCleanupOrderAfterTheConnection(t *testing.T) {
	t.Parallel()
	type (
		reqA struct{}
		reqB struct{}
		fnC  struct{}
	)
	log := &wrLog{}
	done := make(chan struct{})
	a := New()
	ProvideWithCleanup(a, func(context.Context, struct{}) (reqA, di.Cleanup, error) {
		return reqA{}, func(_ context.Context, err error) error { log.add("close A"); return nil }, nil
	})
	ProvideWithCleanup(a, func(context.Context, struct {
		A reqA `depends:""`
	}) (reqB, di.Cleanup, error) {
		return reqB{}, func(_ context.Context, err error) error { log.add("close B"); return nil }, nil
	})
	ProvideWithCleanup(a, func(context.Context, struct{}) (fnC, di.Cleanup, error) {
		return fnC{}, func(_ context.Context, err error) error { log.add("close C"); return nil }, nil
	}, di.ProvideScope(di.ScopeFunction))
	WebSocketRoute(a, "/ws", func(ctx context.Context, ws *WebSocket, _ struct {
		B reqB `depends:""`
		C fnC  `depends:""`
	}) error {
		defer close(done)
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		log.add("handler start")
		if _, err := ws.ReceiveText(ctx); err != nil {
			log.add("handler end")
			return nil // the client left: not an error here
		}
		return nil
	}, Name("ws8"))
	s := appServer(t, a)
	c, _ := wsConnect(t, s, wsDialOpts{path: "/ws"})
	wsMustWrite(t, c, wsproto.MessageText, "hi")
	<-done
	if err := c.Close(1000, ""); err != nil {
		_ = err
	}
	s.Close()
	s.wg.Wait()
	got := strings.Join(log.get(), ",")
	if got != "handler start,close C,close B,close A" {
		t.Fatalf("order = %s", got)
	}
}

// A cleanup gets the error that ended the connection, and the one that a handler
// returns as a WebSocketException still closes the connection afterwards.
func TestWebSocketRouteCleanupSeesTheError(t *testing.T) {
	t.Parallel()
	type res struct{}
	got := newWSResult[error]()
	a := New()
	ProvideWithCleanup(a, func(context.Context, struct{}) (res, di.Cleanup, error) {
		return res{}, func(_ context.Context, err error) error { got.put(err); return nil }, nil
	})
	WebSocketRoute(a, "/ws", func(ctx context.Context, ws *WebSocket, _ struct {
		R res `depends:""`
	}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		return exceptions.NewWebSocketException(4000, "bye")
	}, Name("ws9"))
	s := appServer(t, a)
	c, _ := wsConnect(t, s, wsDialOpts{path: "/ws"})
	code, reason := wsClientCloseCode(t, c)
	if code != 4000 || reason != "bye" {
		t.Fatalf("closed with %d %q", code, reason)
	}
	var we *exceptions.WebSocketException
	if err := got.get(t); !errors.As(err, &we) || we.Code != 4000 {
		t.Fatalf("the cleanup got %v", err)
	}
}

// A cleanup that fails replaces the error that the exception layer handles.
func TestWebSocketRouteCleanupErrorReplacesTheError(t *testing.T) {
	t.Parallel()
	type res struct{}
	a := New()
	ProvideWithCleanup(a, func(context.Context, struct{}) (res, di.Cleanup, error) {
		return res{}, func(context.Context, error) error {
			return exceptions.NewWebSocketException(4002, "from cleanup")
		}, nil
	})
	WebSocketRoute(a, "/ws", func(ctx context.Context, ws *WebSocket, _ struct {
		R res `depends:""`
	}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		return exceptions.NewWebSocketException(4000, "handler")
	}, Name("ws10"))
	s := appServer(t, a)
	c, _ := wsConnect(t, s, wsDialOpts{path: "/ws"})
	if code, reason := wsClientCloseCode(t, c); code != 4002 || reason != "from cleanup" {
		t.Fatalf("closed with %d %q", code, reason)
	}
}

// A validation error of a dependency still runs the cleanups of the dependencies that
// ran before it.
func TestWebSocketRouteCleanupRunsOnValidationError(t *testing.T) {
	t.Parallel()
	type (
		ok  struct{}
		bad struct{}
	)
	got := newWSResult[error]()
	a := New()
	ProvideWithCleanup(a, func(context.Context, struct{}) (ok, di.Cleanup, error) {
		return ok{}, func(_ context.Context, err error) error { got.put(err); return nil }, nil
	})
	Provide(a, func(context.Context, struct {
		N int `query:"n"`
	}) (bad, error) {
		return bad{}, nil
	})
	WebSocketRoute(a, "/ws", func(context.Context, *WebSocket, struct {
		A ok  `depends:""`
		B bad `depends:""`
	}) error {
		return nil
	}, Name("ws11"))
	s := appServer(t, a)
	wsDenied(t, s, wsDialOpts{path: "/ws?n=x"}, http.StatusForbidden)
	var ve *exceptions.WebSocketRequestValidationError
	if err := got.get(t); !errors.As(err, &ve) {
		t.Fatalf("the cleanup got %v", err)
	}
}

// A provider that fails with an ordinary error is a server error: 500 before Accept.
func TestWebSocketRouteProviderErrorIsAServerError(t *testing.T) {
	t.Parallel()
	a := New()
	Provide(a, func(context.Context, struct{}) (wrDep, error) { return wrDep{}, errors.New("db is down") })
	WebSocketRoute(a, "/ws", func(context.Context, *WebSocket, struct {
		D wrDep `depends:""`
	}) error {
		return nil
	}, Name("ws12"))
	s := appServer(t, a)
	wsDenied(t, s, wsDialOpts{path: "/ws"}, http.StatusInternalServerError)
}

// A handler that returns the disconnect error that a receive gave it ends quietly.
func TestWebSocketRouteDisconnectIsNotAServerError(t *testing.T) {
	t.Parallel()
	a := New()
	col := &collector{}
	ended := make(chan struct{})
	WebSocketRoute(a, "/ws", func(ctx context.Context, ws *WebSocket, _ struct{}) error {
		defer close(ended)
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		for {
			if _, err := ws.ReceiveText(ctx); err != nil {
				return err
			}
		}
	}, Name("ws13"))
	h := col.wrap()(a)
	s := &wsTestServer{Server: httptest.NewServer(h)}
	wsLeakCheck(t)
	t.Cleanup(func() { s.Close(); s.wg.Wait() })
	c, _ := wsConnect(t, s, wsDialOpts{path: "/ws"})
	_ = c.Close(1000, "")
	<-ended
	s.Close()
	if len(col.errs) != 0 {
		t.Fatalf("reported %v", col.errs)
	}
}

// Any other error after Accept is raised to the server-error layer and the transport is
// dropped (uvicorn: no close frame, so the client sees 1006).
func TestWebSocketRouteHandlerErrorAfterAcceptAborts(t *testing.T) {
	t.Parallel()
	a := New()
	WebSocketRoute(a, "/ws", func(ctx context.Context, ws *WebSocket, _ struct{}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		return errors.New("boom")
	}, Name("ws14"))
	s := appServer(t, a)
	c, _ := wsConnect(t, s, wsDialOpts{path: "/ws"})
	code, _ := wsClientCloseCode(t, c)
	if code != 1006 {
		t.Fatalf("code = %d, want 1006", code)
	}
}

// The injected values: *WebSocket and HTTPConnection in the input and in a dependency,
// SecurityScopes, and a security scheme that reads the connection.
type wrKeyScheme struct{}

func (wrKeyScheme) Authenticate(_ context.Context, conn HTTPConnection) (string, error) {
	if _, ok := conn.(*WebSocket); !ok {
		return "", errors.New("the scheme did not get the *WebSocket")
	}
	k, _ := conn.QueryParams().Get("api_key")
	if k == "" {
		return "", exceptions.NewWebSocketException(1008, "missing key")
	}
	return k, nil
}
func (wrKeyScheme) SecuritySchemeName() string { return "WrKey" }
func (wrKeyScheme) OpenAPISecurityScheme() SecuritySchemeObject {
	return &openapi.APIKey{In: openapi.APIKeyInQuery, Name: "api_key"}
}

type wrUser struct {
	Name   string
	Scopes []string
}

func TestWebSocketRouteInjectionAndSecurity(t *testing.T) {
	t.Parallel()
	type key string
	a := New()
	ProvideSecurity[key](a, wrSchemeOf[key]{})
	Provide(a, func(_ context.Context, in struct {
		Key key `security:""`
		SC  di.SecurityScopes
		WS  *WebSocket
		C   HTTPConnection
	}) (wrUser, error) {
		if in.WS == nil || in.C != HTTPConnection(in.WS) {
			return wrUser{}, errors.New("the dependency did not get the WebSocket")
		}
		return wrUser{string(in.Key), in.SC.Scopes}, nil
	})
	WebSocketRoute(a, "/ws", func(ctx context.Context, ws *WebSocket, in struct {
		U  wrUser `security:"read write"`
		C  HTTPConnection
		WS *WebSocket
	}) error {
		if in.WS != ws || in.C != HTTPConnection(ws) {
			return errors.New("the input did not get the WebSocket")
		}
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		return ws.SendText(ctx, in.U.Name+":"+strings.Join(in.U.Scopes, ","))
	}, Name("ws1"))
	s := appServer(t, a)
	wsDenied(t, s, wsDialOpts{path: "/ws"}, http.StatusForbidden)
	c, _ := wsConnect(t, s, wsDialOpts{path: "/ws?api_key=k"})
	if got := wsMustReadText(t, c); got != "k:read,write" {
		t.Fatalf("got %q", got)
	}
}

type wrSchemeOf[T ~string] struct{ wrKeyScheme }

func (s wrSchemeOf[T]) Authenticate(ctx context.Context, conn HTTPConnection) (T, error) {
	v, err := s.wrKeyScheme.Authenticate(ctx, conn)
	return T(v), err
}

// Dependency overrides apply (test_router_ws_depends_with_override).
func TestWebSocketRouteOverride(t *testing.T) {
	t.Parallel()
	a := New()
	Provide(a, func(context.Context, struct{}) (wrDep, error) { return wrDep{"Socket Dependency"}, nil })
	WebSocketRoute(a, "/router-ws-depends/", func(ctx context.Context, ws *WebSocket, in struct {
		D wrDep `depends:""`
	}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		return ws.SendText(ctx, in.D.V)
	}, Name("ws16"))
	s := appServer(t, a)
	c, _ := wsConnect(t, s, wsDialOpts{path: "/router-ws-depends/"})
	if got := wsMustReadText(t, c); got != "Socket Dependency" {
		t.Fatalf("got %q", got)
	}
	Override[wrDep](a, func(context.Context, struct{}) (wrDep, error) { return wrDep{"Override"}, nil })
	c2, _ := wsConnect(t, s, wsDialOpts{path: "/router-ws-depends/"})
	if got := wsMustReadText(t, c2); got != "Override" {
		t.Fatalf("got %q", got)
	}
}

// Dependencies(...) of the route and of the router run for a WebSocket route.
func TestWebSocketRouteDependenciesOption(t *testing.T) {
	t.Parallel()
	a := New()
	log := &wrLog{}
	type guard struct{}
	Provide(a, func(context.Context, struct{}) (guard, error) { log.add("guard"); return guard{}, nil })
	r := NewRouter()
	WebSocketRoute(r, "/ws", func(ctx context.Context, ws *WebSocket, _ struct{}) error {
		log.add("handler")
		return ws.Accept(ctx)
	}, Dependencies(di.Dep[guard]()), Name("ws17"))
	a.IncludeRouter(r, Prefix("/p"))
	s := appServer(t, a)
	c, _ := wsConnect(t, s, wsDialOpts{path: "/p/ws"})
	_ = c
	deadline := 0
	for strings.Join(log.get(), ",") != "guard,handler" && deadline < 500 {
		deadline++
		time.Sleep(10 * time.Millisecond)
	}
	if got := strings.Join(log.get(), ","); got != "guard,handler" {
		t.Fatalf("order = %s", got)
	}
}

// The lifespan dependencies are read from what Startup resolved, and a connection can
// run only while the lifespan runs.
func TestWebSocketRouteLifespanDependency(t *testing.T) {
	t.Parallel()
	type pool struct{ id int }
	a := New()
	n := 0
	Provide(a, func(context.Context, struct{}) (*pool, error) { n++; return &pool{n}, nil }, di.ProvideScope(di.ScopeLifespan))
	WebSocketRoute(a, "/ws", func(ctx context.Context, ws *WebSocket, in struct {
		P *pool `depends:""`
	}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		return ws.SendText(ctx, itoa(in.P.id))
	}, Name("ws18"))
	s := appServer(t, a)
	// Not started: the dependency was not initialized, a server error.
	wsDenied(t, s, wsDialOpts{path: "/ws"}, http.StatusInternalServerError)
	ldStartup(t, a)
	for i := 0; i < 2; i++ {
		c, _ := wsConnect(t, s, wsDialOpts{path: "/ws"})
		if got := wsMustReadText(t, c); got != "1" {
			t.Fatalf("got %q, want the pool of Startup", got)
		}
	}
}

// max_concurrency: the slot of a dependency with a cleanup is held for the connection.
func TestWebSocketRouteMaxConcurrencyHeldUntilTheEnd(t *testing.T) {
	t.Parallel()
	type slot struct{}
	a := New()
	ProvideWithCleanup(a, func(context.Context, struct{}) (slot, di.Cleanup, error) {
		return slot{}, func(context.Context, error) error { return nil }, nil
	}, di.ProvideMaxConcurrency(1))
	WebSocketRoute(a, "/ws", func(ctx context.Context, ws *WebSocket, _ struct {
		S slot `depends:""`
	}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		if _, err := ws.ReceiveText(ctx); err != nil {
			return err
		}
		return ws.SendText(ctx, "done")
	}, Name("ws19"))
	s := appServer(t, a)
	first, _ := wsConnect(t, s, wsDialOpts{path: "/ws"})
	type dialed struct {
		c    *wsproto.Conn
		resp *http.Response
		nc   net.Conn
	}
	second := make(chan dialed, 1)
	go func() {
		c, resp, _, nc := wsDial(t, s, wsDialOpts{path: "/ws"})
		second <- dialed{c, resp, nc}
	}()
	// The second connection waits for the slot that the first one holds.
	select {
	case <-second:
		t.Fatal("the second connection was served while the first holds the only slot")
	case <-time.After(150 * time.Millisecond):
	}
	wsMustWrite(t, first, wsproto.MessageText, "go")
	if got := wsMustReadText(t, first); got != "done" {
		t.Fatalf("got %q", got)
	}
	d := <-second
	defer d.nc.Close()
	if d.c == nil {
		t.Fatalf("the second handshake answered %d, want 101 once the slot was free", d.resp.StatusCode)
	}
	d.c.CloseNow()
}

// A BackgroundTasks field, and a Request, cannot be used in a WebSocket route: Build
// reports it (also through a dependency).
func TestWebSocketRouteRejectsRequestAndBackgroundTasks(t *testing.T) {
	t.Parallel()
	type dep struct{}
	for _, tc := range []struct {
		name string
		add  func(a *App)
		want string
	}{
		{"own request", func(a *App) {
			WebSocketRoute(a, "/ws", func(context.Context, *WebSocket, struct{ R *Request }) error { return nil }, Name("ws20"))
		}, "only injected into HTTP routes"},
		{"own background tasks", func(a *App) {
			WebSocketRoute(a, "/ws", func(context.Context, *WebSocket, struct{ B *responses.BackgroundTasks }) error { return nil }, Name("ws21"))
		}, "BackgroundTasks cannot be used in a WebSocket route"},
		{"dependency background tasks", func(a *App) {
			Provide(a, func(context.Context, struct{ B *responses.BackgroundTasks }) (dep, error) { return dep{}, nil })
			WebSocketRoute(a, "/ws", func(context.Context, *WebSocket, struct {
				D dep `depends:""`
			}) error {
				return nil
			}, Name("ws22"))
		}, "BackgroundTasks cannot be used in a WebSocket route"},
		{"dependency request", func(a *App) {
			Provide(a, func(context.Context, struct{ R *Request }) (dep, error) { return dep{}, nil })
			WebSocketRoute(a, "/ws", func(context.Context, *WebSocket, struct {
				D dep `depends:""`
			}) error {
				return nil
			}, Name("ws23"))
		}, "only injected into HTTP routes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := New()
			tc.add(a)
			err := a.Build()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Build() = %v, want an error with %q", err, tc.want)
			}
		})
	}
}

// A *Response is injected and ignored; a WebSocket route is not in the OpenAPI document.
func TestWebSocketRouteResponseInjectedAndNotDocumented(t *testing.T) {
	t.Parallel()
	a := New()
	WebSocketRoute(a, "/ws", func(ctx context.Context, ws *WebSocket, in struct{ R *responses.Response }) error {
		if in.R == nil {
			return errors.New("no response injected")
		}
		return ws.Accept(ctx)
	}, Name("ws24"))
	s := appServer(t, a)
	c, _ := wsConnect(t, s, wsDialOpts{path: "/ws"})
	_ = c
	rec := do(a, "GET", "/openapi.json")
	if strings.Contains(rec.Body.String(), "/ws") {
		t.Fatalf("the WebSocket route is in the document: %s", rec.Body.String())
	}
}

// The parallel resolution works for a WebSocket route too (the branches use the
// WebSocket concurrently: the lazily computed parts are warmed first).
func TestWebSocketRouteParallelDependencies(t *testing.T) {
	t.Parallel()
	type (
		a1 struct{ V string }
		a2 struct{ V string }
	)
	a := New()
	Provide(a, func(_ context.Context, in struct {
		Q string `query:"q"`
		H string `header:"x-h"`
	}) (a1, error) {
		return a1{in.Q + in.H}, nil
	}, di.Concurrent(true))
	Provide(a, func(_ context.Context, in struct {
		WS *WebSocket
		C  string `cookie:"c"`
	}) (a2, error) {
		return a2{in.WS.AbsoluteURL().Path() + in.C}, nil
	}, di.Concurrent(true))
	WebSocketRoute(a, "/ws", func(ctx context.Context, ws *WebSocket, in struct {
		A a1 `depends:""`
		B a2 `depends:""`
	}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		return ws.SendText(ctx, in.A.V+"|"+in.B.V)
	}, Name("ws25"))
	s := appServer(t, a)
	c, _ := wsConnect(t, s, wsDialOpts{path: "/ws?q=1", extra: http.Header{"X-H": {"h"}, "Cookie": {"c=k"}}})
	if got := wsMustReadText(t, c); got != "1h|/wsk" {
		t.Fatalf("got %q", got)
	}
}

// A panic of the handler before Accept is a server error: the server-error layer
// answers 500 (and reports it), and the cleanups of the dependencies see the panic.
func TestWebSocketRoutePanicBeforeAcceptIs500(t *testing.T) {
	t.Parallel()
	type res struct{}
	seen := newWSResult[error]()
	a := New()
	ProvideWithCleanup(a, func(context.Context, struct{}) (res, di.Cleanup, error) {
		return res{}, func(_ context.Context, err error) error { seen.put(err); return nil }, nil
	})
	WebSocketRoute(a, "/ws", func(context.Context, *WebSocket, struct {
		R res `depends:""`
	}) error {
		panic("kaboom")
	}, Name("panics"))
	col := &collector{}
	s := &wsTestServer{Server: httptest.NewServer(col.wrap()(a))}
	wsLeakCheck(t)
	t.Cleanup(func() { s.Close(); s.wg.Wait() })
	c, resp, _, nc := wsDial(t, s, wsDialOpts{path: "/ws"})
	defer nc.Close()
	if c != nil || resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("handshake: conn %v, status %d, want 500", c != nil, resp.StatusCode)
	}
	if err := seen.get(t); err == nil || !strings.Contains(err.Error(), "kaboom") {
		t.Fatalf("the cleanup got %v", err)
	}
	col.mu.Lock()
	defer col.mu.Unlock()
	if len(col.errs) != 1 {
		t.Fatalf("reported %d errors, want 1", len(col.errs))
	}
}

// A large input of a failed validation is not serialised to build the reason.
func TestValidationReasonSkipsLargeInputs(t *testing.T) {
	// Not parallel: the allocation measured below is process-wide, so other tests
	// running at the same time would be counted.
	big := make([]int, 2_000_000)
	for name, in := range map[string]any{
		"slice":   big,
		"string":  strings.Repeat("x", 10<<20),
		"pointer": &big,
		"map":     map[int]int{},
	} {
		if name == "map" {
			m := make(map[int]int, 100)
			for i := 0; i < 100; i++ {
				m[i] = i
			}
			in = m
		}
		errs := []schema.ErrorDetail{{Type: "int_parsing", Loc: schema.Loc{"body"}, Msg: "bad", Input: in}}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		got := validationReason(errs)
		runtime.ReadMemStats(&after)
		if got != `[{"type":"int_parsing","loc":["body"],"msg":"bad"}]` {
			t.Errorf("%s: reason = %s", name, got)
		}
		if alloc := after.TotalAlloc - before.TotalAlloc; alloc > 1<<20 {
			t.Errorf("%s: %d bytes allocated: the input was encoded", name, alloc)
		}
	}
}
