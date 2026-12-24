package fastapitest_test

import (
	"context"
	"errors"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// tests/test_ws_router.py of FastAPI, replayed with WebSocketConnect. The cases that
// use Starlette's pure ASGI middleware (test_depend_err_middleware and the
// middleware of test_depend_validation) have no counterpart: an http.Handler
// middleware sees the handshake as an ordinary request.

type socketDep string

type routerValidateIn struct {
	XMissing string `header:"x-missing"`
}

type routerTestDeps struct {
	app *fastapi.App
}

func routerApp() routerTestDeps {
	router := fastapi.NewRouter()
	prefixRouter := fastapi.NewRouter()
	nativePrefix := fastapi.NewRouter(fastapi.Prefix("/native"))
	app := fastapi.New()

	hello := func(msg string) func(context.Context, *fastapi.WebSocket, struct{}) error {
		return func(ctx context.Context, ws *fastapi.WebSocket, _ struct{}) error {
			if err := ws.Accept(ctx); err != nil {
				return err
			}
			if err := ws.SendText(ctx, msg); err != nil {
				return err
			}
			return ws.Close(ctx, 1000, "")
		}
	}
	fastapi.WebSocketRoute(app, "/", hello("Hello, world!"), fastapi.Name("index"))
	fastapi.WebSocketRoute(router, "/router", hello("Hello, router!"), fastapi.Name("routerindex"))
	fastapi.WebSocketRoute(prefixRouter, "/", hello("Hello, router with prefix!"), fastapi.Name("routerprefixindex"))
	fastapi.WebSocketRoute(router, "/router2", hello("Hello, router!"), fastapi.Name("routerindex2"))
	fastapi.WebSocketRoute(router, "/router/{pathparam:path}", func(ctx context.Context, ws *fastapi.WebSocket, in struct {
		PathParam  string `path:"pathparam"`
		QueryParam string `query:"queryparam"`
	}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		if err := ws.SendText(ctx, in.PathParam); err != nil {
			return err
		}
		if err := ws.SendText(ctx, in.QueryParam); err != nil {
			return err
		}
		return ws.Close(ctx, 1000, "")
	}, fastapi.Name("routerindexparams"))
	fastapi.Provide(router, func(context.Context, struct{}) (socketDep, error) {
		return "Socket Dependency", nil
	})
	fastapi.WebSocketRoute(router, "/router-ws-depends/", func(ctx context.Context, ws *fastapi.WebSocket, in struct {
		Data socketDep `depends:""`
	}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		if err := ws.SendText(ctx, string(in.Data)); err != nil {
			return err
		}
		return ws.Close(ctx, 1000, "")
	}, fastapi.Name("router_ws_decorator_depends"))
	fastapi.WebSocketRoute(nativePrefix, "/", hello("Hello, router with native prefix!"), fastapi.Name("router_native_prefix_ws"))

	type validateDep string
	fastapi.Provide(router, func(context.Context, routerValidateIn) (validateDep, error) { return "", nil })
	fastapi.WebSocketRoute(router, "/depends-validate/", func(ctx context.Context, ws *fastapi.WebSocket, in struct {
		Data validateDep `depends:""`
	}) error {
		return errors.New("unreachable")
	}, fastapi.Name("router_ws_depends_validate"))

	app.IncludeRouter(router)
	app.IncludeRouter(prefixRouter, fastapi.Prefix("/prefix"))
	app.IncludeRouter(nativePrefix)
	return routerTestDeps{app: app}
}

func TestWSRouterTexts(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, routerApp().app)
	for _, tc := range []struct{ path, want string }{
		{"/", "Hello, world!"},
		{"/router", "Hello, router!"},
		{"/prefix/", "Hello, router with prefix!"},
		{"/native/", "Hello, router with native prefix!"},
		{"/router2", "Hello, router!"},
		{"/router-ws-depends/", "Socket Dependency"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			t.Parallel()
			ws := c.WithT(t).WebSocketConnect(tc.path)
			if got := ws.ReceiveText(); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestWSRouterDependencyOverride(t *testing.T) {
	t.Parallel()
	app := routerApp().app
	fastapi.OverrideValue(app, socketDep("Override"))
	c := fastapitest.New(t, app)
	if got := c.WebSocketConnect("/router-ws-depends/").ReceiveText(); got != "Override" {
		t.Fatalf("got %q", got)
	}
}

func TestWSRouterParams(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, routerApp().app)
	ws := c.WebSocketConnect("/router/path/to/file?queryparam=a_query_param")
	if got := ws.ReceiveText(); got != "path/to/file" {
		t.Fatalf("got %q", got)
	}
	if got := ws.ReceiveText(); got != "a_query_param" {
		t.Fatalf("got %q", got)
	}
}

// A connection to a path without a route closes with 1000 (test_wrong_uri).
func TestWSRouterWrongURI(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, routerApp().app)
	_, err := c.TryWebSocketConnect("/no-router/")
	var d *fastapitest.WebSocketDenialError
	if !errors.As(err, &d) || !d.Closed || d.Code != 1000 {
		t.Fatalf("err = %v", err)
	}
}

// A validation error in a dependency closes with 1008 and no handler runs
// (test_depend_validation).
func TestWSRouterDependencyValidation(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, routerApp().app)
	_, err := c.TryWebSocketConnect("/depends-validate/")
	var d *fastapitest.WebSocketDenialError
	if !errors.As(err, &d) || !d.Closed || d.Code != 1008 {
		t.Fatalf("err = %v", err)
	}
	if d.Reason == "" {
		t.Fatal("the close of a validation error carries the errors as its reason")
	}
}

// A WebSocketException of a handler is a close with its code (test_depend_err_handler
// has a custom handler close with 1002 "foo"; the exception is the Go way to ask).
func TestWSRouterCustomClose(t *testing.T) {
	t.Parallel()
	app := fastapi.New()
	fastapi.WebSocketRoute(app, "/custom_error/", func(ctx context.Context, ws *fastapi.WebSocket, _ struct{}) error {
		return fastapi.NewWebSocketException(1002, "foo")
	}, fastapi.Name("router_ws_custom_error"))
	c := fastapitest.New(t, app)
	_, err := c.TryWebSocketConnect("/custom_error/")
	var d *fastapitest.WebSocketDenialError
	if !errors.As(err, &d) || !d.Closed || d.Code != 1002 || d.Reason != "foo" {
		t.Fatalf("err = %v", err)
	}
}
