package telemetry_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// The WebSocket side (test_websockets.py): one span per connection, named
// "WS {route}", with the operation spans of the dependencies and the endpoint; no
// metrics; a normal close is not an error.

func TestWebSocketConnectionSpan(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	app := h.app()
	fastapi.WebSocketRoute(app, "/ws/{room}", func(ctx context.Context, ws *fastapi.WebSocket, in struct {
		Room string `path:"room"`
	}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		if err := ws.SendText(ctx, in.Room); err != nil {
			return err
		}
		return ws.Close(ctx, 1000, "")
	}, fastapi.Name("chat"))
	c := fastapitest.New(t, app)
	s := c.WebSocketConnect("/ws/r1")
	if got := s.ReceiveText(); got != "r1" {
		t.Fatalf("got %q", got)
	}
	s.ReceiveClose()
	s.Close()
	c.Close()

	server := h.server(t)
	if server.Name != "WS /ws/{room}" {
		t.Fatalf("name = %q", server.Name)
	}
	a := attrMap(server.Attributes)
	if a["url.scheme"] != "ws" || a["network.protocol.name"] != "websocket" || a["http.route"] != "/ws/{room}" {
		t.Fatalf("attributes = %v", a)
	}
	if _, ok := a["url.path"]; ok {
		t.Fatalf("a WebSocket span has url.path: %v", a)
	}
	if _, ok := a["http.request.method"]; ok {
		t.Fatalf("a WebSocket span has a method: %v", a)
	}
	if server.Status.Code == codes.Error {
		t.Fatalf("a normal close is an error: %v", server.Status)
	}
	var children []string
	for _, sp := range h.finished() {
		if sp.Name != server.Name {
			children = append(children, sp.Name)
		}
	}
	slices.Sort(children)
	if !slices.Equal(children, []string{"fastapi.dependencies", "fastapi.endpoint"}) {
		t.Fatalf("children = %v", children)
	}
	if n := len(h.metrics(t)); n != 0 {
		t.Fatalf("a WebSocket connection has HTTP metrics: %d", n)
	}
	if n := len(h.logs.all()); n != 0 {
		t.Fatalf("logs for a normal close: %v", h.logs.all())
	}
	_ = tracetest.SpanStubs{}
}

func TestWebSocketFailureIsAnErrorSpanAndALog(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	app := h.app()
	fastapi.WebSocketRoute(app, "/ws", func(ctx context.Context, ws *fastapi.WebSocket, _ struct{}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		return errors.New("handler failed")
	}, fastapi.Name("fails"))
	c := fastapitest.New(t, app, fastapitest.RaiseServerExceptions(false))
	s := c.WebSocketConnect("/ws")
	s.Close()
	c.Close()

	server := h.server(t)
	if server.Status.Code != codes.Error {
		t.Fatalf("status = %v", server.Status)
	}
	if a := attrMap(server.Attributes); a["error.type"] != "errors.errorString" {
		t.Fatalf("attributes = %v", a)
	}
	logs := h.logs.byEvent("fastapi.websocket.exception")
	if len(logs) != 1 || recordAttrs(logs[0])["exception.message"] != "handler failed" {
		t.Fatalf("logs = %v", h.logs.all())
	}
	var endpoint tracetest.SpanStub
	for _, sp := range h.finished() {
		if sp.Name == "fastapi.endpoint" {
			endpoint = sp
		}
	}
	if endpoint.Status.Code != codes.Error {
		t.Fatalf("the endpoint span: %v", endpoint.Status)
	}
}

func TestWebSocketRefusedBeforeAccept(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	app := h.app()
	fastapi.WebSocketRoute(app, "/ws", func(context.Context, *fastapi.WebSocket, struct {
		Token string `query:"token"`
	}) error {
		return nil
	}, fastapi.Name("needs_token"))
	c := fastapitest.New(t, app)
	if _, err := c.TryWebSocketConnect("/ws"); err == nil {
		t.Fatal("the handshake was accepted")
	}
	c.Close()
	// A validation failure of the handshake is a warning, and not an error of the span.
	if n := len(h.logs.byEvent("fastapi.validation.failed")); n != 1 {
		t.Fatalf("%d validation logs", n)
	}
	if server := h.server(t); server.Status.Code == codes.Error {
		t.Fatalf("status = %v", server.Status)
	}
}
