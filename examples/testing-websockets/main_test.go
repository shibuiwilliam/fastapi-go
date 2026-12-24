package main

import (
	"context"
	"errors"
	"net/http"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// test_websocket of docs_src/app_testing/tutorial002
// (tests/test_tutorial/test_testing/test_tutorial002.py, advanced/testing-websockets.md):
//
//	with client.websocket_connect("/ws") as websocket:
//	    data = websocket.receive_json()
//	    assert data == {"msg": "Hello WebSocket"}
//
// The "with" block becomes the session of the test: WebSocketConnect opens it and
// t.Cleanup closes it (call Close to close it earlier).
//
//docs:start test-websocket
func TestWebSocket(t *testing.T) {
	t.Parallel()
	client := fastapitest.New(t, newApp())
	websocket := client.WebSocketConnect("/ws")
	var data Message
	websocket.ReceiveJSON(&data)
	if data != (Message{Msg: "Hello WebSocket"}) {
		t.Fatalf("data = %+v", data)
	}
}

//docs:end test-websocket

// test_read_main of the same file: the same client tests the HTTP routes.
//
//docs:start test-read-main
func TestReadMain(t *testing.T) {
	t.Parallel()
	client := fastapitest.New(t, newApp())
	client.Get("/").AssertStatus(http.StatusOK).AssertJSON(`{"msg":"Hello World"}`)
}

//docs:end test-read-main

// The server closes after the message: Receive reports the close as an error, the
// way WebSocketTestSession raises WebSocketDisconnect.
//
//docs:start test-closed
func TestWebSocketClosedByTheServer(t *testing.T) {
	t.Parallel()
	client := fastapitest.New(t, newApp())
	websocket := client.WebSocketConnect("/ws")
	websocket.ReceiveText() // {"msg":"Hello WebSocket"}
	closed := websocket.ReceiveClose()
	if closed.Code != 1000 {
		t.Fatalf("close code = %d, want 1000", closed.Code)
	}
}

//docs:end test-closed

// A path without a WebSocket route is closed before it is accepted (the
// WebSocketDisconnect of "test_wrong_uri"); TryWebSocketConnect returns it instead of
// failing the test.
//
//docs:start test-refused
func TestWebSocketRefused(t *testing.T) {
	t.Parallel()
	client := fastapitest.New(t, newApp())
	_, err := client.TryWebSocketConnect("/nowhere")
	var denial *fastapitest.WebSocketDenialError
	if !errors.As(err, &denial) {
		t.Fatalf("err = %v, want a *fastapitest.WebSocketDenialError", err)
	}
	if !denial.Closed || denial.Code != 1000 {
		t.Fatalf("denial = %+v", denial)
	}
}

//docs:end test-refused

// The session sends and receives as well: an echo route written for the test.
//
//docs:start test-echo
func TestWebSocketSendAndReceive(t *testing.T) {
	t.Parallel()
	app := fastapi.New()
	fastapi.WebSocketRoute(app, "/echo", func(ctx context.Context, ws *fastapi.WebSocket, _ struct{}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		for {
			text, err := ws.ReceiveText(ctx)
			if err != nil {
				return err // *WebSocketDisconnect when the client closes
			}
			if err := ws.SendText(ctx, "Message text was: "+text); err != nil {
				return err
			}
		}
	}, fastapi.Name("echo"))
	client := fastapitest.New(t, app)
	websocket := client.WebSocketConnect("/echo")
	websocket.SendText("hi")
	if got := websocket.ReceiveText(); got != "Message text was: hi" {
		t.Fatalf("got %q", got)
	}
	websocket.Close()
}

//docs:end test-echo
