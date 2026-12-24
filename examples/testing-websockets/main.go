// Command testing-websockets ports the FastAPI page "Testing WebSockets"
// (docs/en/docs/advanced/testing-websockets.md, docs_src/app_testing/tutorial002.py).
//
// The app has a GET route and a WebSocket route that sends {"msg": "Hello WebSocket"}
// and closes. The tests (main_test.go) use fastapitest.WebSocketConnect, which is
// Starlette's TestClient.websocket_connect: the session runs in memory, without a
// listener, and the handler runs on its own goroutine.
//
//	go run ./examples/testing-websockets --port 8000
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// Message is the JSON the app sends.
//
//docs:start message
type Message struct {
	Msg string `json:"msg"`
}

//docs:end message

// newApp is the app of tutorial002.py: read_main and websocket.
//
//docs:start app
func newApp() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/", func(ctx context.Context, _ struct{}) (Message, error) {
		return Message{Msg: "Hello World"}, nil
	}, fastapi.Name("read_main"))
	fastapi.WebSocketRoute(app, "/ws", func(ctx context.Context, ws *fastapi.WebSocket, _ struct{}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		if err := ws.SendJSON(ctx, Message{Msg: "Hello WebSocket"}); err != nil {
			return err
		}
		return ws.Close(ctx, 1000, "")
	}, fastapi.Name("websocket"))
	return app
}

//docs:end app

func main() {
	uvicorn.Main(newApp())
}
