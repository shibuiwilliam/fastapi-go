// Command websockets ports the FastAPI page "WebSockets"
// (docs/en/docs/advanced/websockets.md, docs_src/websockets_/tutorial001.py to
// tutorial003.py).
//
// A WebSocket route is registered with fastapi.WebSocketRoute. Its input struct is declared
// as for an HTTP handler (path, query, header and cookie parameters, depends and security
// fields) and is validated before the handler runs; an invalid input refuses the handshake
// (the TestClient of FastAPI shows it as a disconnect with code 1008, a real server answers
// 403 because the connection was closed before it was accepted). The handler gets the
// *fastapi.WebSocket and accepts the connection itself. A receive method returns
// *fastapi.WebSocketDisconnect when the client leaves, which the handler can handle or
// return: a handler that returns it ends the connection without a report.
//
//	go run ./examples/websockets
package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"sync"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// html001 is the page of tutorial001.
const html001 = `
<!DOCTYPE html>
<html>
    <head>
        <title>Chat</title>
    </head>
    <body>
        <h1>WebSocket Chat</h1>
        <form action="" onsubmit="sendMessage(event)">
            <input type="text" id="messageText" autocomplete="off"/>
            <button>Send</button>
        </form>
        <ul id='messages'>
        </ul>
        <script>
            var ws = new WebSocket("ws://localhost:8000/ws");
            ws.onmessage = function(event) {
                var messages = document.getElementById('messages')
                var message = document.createElement('li')
                var content = document.createTextNode(event.data)
                message.appendChild(content)
                messages.appendChild(message)
            };
            function sendMessage(event) {
                var input = document.getElementById("messageText")
                ws.send(input.value)
                input.value = ''
                event.preventDefault()
            }
        </script>
    </body>
</html>
`

// tutorial001: @app.websocket("/ws") that echoes "Message text was: ...".
//
//docs:start echo
func tutorial001() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/", func(ctx context.Context, in struct{}) (fastapi.Responder, error) {
		return fastapi.NewHTMLResponse(200, html001), nil
	}, fastapi.Name("get"))
	fastapi.WebSocketRoute(app, "/ws", func(ctx context.Context, ws *fastapi.WebSocket, in struct{}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		for {
			data, err := ws.ReceiveText(ctx)
			if err != nil {
				return err // *WebSocketDisconnect: the client left
			}
			if err := ws.SendText(ctx, "Message text was: "+data); err != nil {
				return err
			}
		}
	}, fastapi.Name("websocket_endpoint"))
	return app
}

//docs:end echo

// html002 is the page of tutorial002.
const html002 = `
<!DOCTYPE html>
<html>
    <head>
        <title>Chat</title>
    </head>
    <body>
        <h1>WebSocket Chat</h1>
        <form action="" onsubmit="sendMessage(event)">
            <label>Item ID: <input type="text" id="itemId" autocomplete="off" value="foo"/></label>
            <label>Token: <input type="text" id="token" autocomplete="off" value="some-key-token"/></label>
            <button onclick="connect(event)">Connect</button>
            <hr>
            <label>Message: <input type="text" id="messageText" autocomplete="off"/></label>
            <button>Send</button>
        </form>
        <ul id='messages'>
        </ul>
        <script>
        var ws = null;
            function connect(event) {
                var itemId = document.getElementById("itemId")
                var token = document.getElementById("token")
                ws = new WebSocket("ws://localhost:8000/items/" + itemId.value + "/ws?token=" + token.value);
                ws.onmessage = function(event) {
                    var messages = document.getElementById('messages')
                    var message = document.createElement('li')
                    var content = document.createTextNode(event.data)
                    message.appendChild(content)
                    messages.appendChild(message)
                };
                event.preventDefault()
            }
            function sendMessage(event) {
                var input = document.getElementById("messageText")
                ws.send(input.value)
                input.value = ''
                event.preventDefault()
            }
        </script>
    </body>
</html>
`

// cookieOrToken is the value of the dependency get_cookie_or_token:
// session: Annotated[str | None, Cookie()] = None, token: Annotated[str | None, Query()] = None.
//
//docs:start cookie-or-token-type
type cookieOrToken string

//docs:end cookie-or-token-type

// tutorial002: path, query and cookie parameters and a dependency that raises a
// WebSocketException (policy violation) when there are no credentials.
//
//docs:start params
func tutorial002() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/", func(ctx context.Context, in struct{}) (fastapi.Responder, error) {
		return fastapi.NewHTMLResponse(200, html002), nil
	}, fastapi.Name("get"))
	fastapi.Provide(app, func(ctx context.Context, in struct {
		Session *string `cookie:"session"`
		Token   *string `query:"token"`
	}) (cookieOrToken, error) {
		switch {
		case in.Session != nil && *in.Session != "":
			return cookieOrToken(*in.Session), nil
		case in.Token != nil && *in.Token != "":
			return cookieOrToken(*in.Token), nil
		}
		// status.WS_1008_POLICY_VIOLATION
		return "", fastapi.NewWebSocketException(1008, "")
	})
	fastapi.WebSocketRoute(app, "/items/{item_id}/ws", func(ctx context.Context, ws *fastapi.WebSocket, in struct {
		ItemID        string        `path:"item_id"`
		Q             *int          `query:"q"`
		CookieOrToken cookieOrToken `depends:""`
	}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		for {
			data, err := ws.ReceiveText(ctx)
			if err != nil {
				return err
			}
			if err := ws.SendText(ctx, "Session cookie or query token value is: "+string(in.CookieOrToken)); err != nil {
				return err
			}
			if in.Q != nil {
				if err := ws.SendText(ctx, "Query parameter q is: "+strconv.Itoa(*in.Q)); err != nil {
					return err
				}
			}
			if err := ws.SendText(ctx, fmt.Sprintf("Message text was: %s, for item ID: %s", data, in.ItemID)); err != nil {
				return err
			}
		}
	}, fastapi.Name("websocket_endpoint"))
	return app
}

//docs:end params

// html003 is the page of tutorial003.
const html003 = `
<!DOCTYPE html>
<html>
    <head>
        <title>Chat</title>
    </head>
    <body>
        <h1>WebSocket Chat</h1>
        <h2>Your ID: <span id="ws-id"></span></h2>
        <form action="" onsubmit="sendMessage(event)">
            <input type="text" id="messageText" autocomplete="off"/>
            <button>Send</button>
        </form>
        <ul id='messages'>
        </ul>
        <script>
            var client_id = Date.now()
            document.querySelector("#ws-id").textContent = client_id;
            var ws = new WebSocket(` + "`" + `ws://localhost:8000/ws/${client_id}` + "`" + `);
            ws.onmessage = function(event) {
                var messages = document.getElementById('messages')
                var message = document.createElement('li')
                var content = document.createTextNode(event.data)
                message.appendChild(content)
                messages.appendChild(message)
            };
            function sendMessage(event) {
                var input = document.getElementById("messageText")
                ws.send(input.value)
                input.value = ''
                event.preventDefault()
            }
        </script>
    </body>
</html>
`

// connectionManager is the ConnectionManager of tutorial003.
//
//docs:start manager
type connectionManager struct {
	mu          sync.Mutex
	connections []*fastapi.WebSocket
}

func (m *connectionManager) connect(ctx context.Context, ws *fastapi.WebSocket) error {
	if err := ws.Accept(ctx); err != nil {
		return err
	}
	m.mu.Lock()
	m.connections = append(m.connections, ws)
	m.mu.Unlock()
	return nil
}

func (m *connectionManager) disconnect(ws *fastapi.WebSocket) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.connections = slices.DeleteFunc(m.connections, func(c *fastapi.WebSocket) bool { return c == ws })
}

func (m *connectionManager) sendPersonalMessage(ctx context.Context, message string, ws *fastapi.WebSocket) error {
	return ws.SendText(ctx, message)
}

// broadcast sends message to every connection. A connection that cannot be written to is
// gone: its own handler notices that and disconnects it, so the error is not the
// concern of the sender (Python's version would raise it in the sender's handler).
func (m *connectionManager) broadcast(ctx context.Context, message string) {
	m.mu.Lock()
	conns := slices.Clone(m.connections)
	m.mu.Unlock()
	for _, c := range conns {
		_ = c.SendText(ctx, message)
	}
}

//docs:end manager

// tutorial003: several clients and a broadcast, with the handling of the disconnect. The
// manager belongs to the app (the Python module keeps it as a global).
//
//docs:start chat
func tutorial003() *fastapi.App {
	app := fastapi.New()
	manager := &connectionManager{}
	fastapi.Get(app, "/", func(ctx context.Context, in struct{}) (fastapi.Responder, error) {
		return fastapi.NewHTMLResponse(200, html003), nil
	}, fastapi.Name("get"))
	fastapi.WebSocketRoute(app, "/ws/{client_id}", func(ctx context.Context, ws *fastapi.WebSocket, in struct {
		ClientID int `path:"client_id"`
	}) error {
		if err := manager.connect(ctx, ws); err != nil {
			return err
		}
		for {
			data, err := ws.ReceiveText(ctx)
			if err != nil {
				var disconnect *fastapi.WebSocketDisconnect
				if errors.As(err, &disconnect) {
					manager.disconnect(ws)
					manager.broadcast(ctx, fmt.Sprintf("Client #%d left the chat", in.ClientID))
					return nil
				}
				return err
			}
			if err := manager.sendPersonalMessage(ctx, "You wrote: "+data, ws); err != nil {
				return err
			}
			manager.broadcast(ctx, fmt.Sprintf("Client #%d says: %s", in.ClientID, data))
		}
	}, fastapi.Name("websocket_endpoint"))
	return app
}

//docs:end chat

// originChecked is tutorial001 with an allowed Origin. It is not in the tutorial of FastAPI:
// a browser sends the cookies of the user with the handshake from any site, so a route that
// a cookie authenticates must say which origins may open it. A handshake from another origin
// is answered with 403 and the handler gets the error from Accept.
//
//docs:start origin
func originChecked() *fastapi.App {
	app := fastapi.New()
	allowed := fastapi.WebSocketConfig{CheckOrigin: func(r *http.Request) bool {
		return r.Header.Get("Origin") == "https://app.example.com"
	}}
	fastapi.WebSocketRoute(app, "/ws", func(ctx context.Context, ws *fastapi.WebSocket, in struct{}) error {
		if err := ws.Accept(ctx, fastapi.AcceptConfig(allowed)); err != nil {
			// The Origin was refused and the 403 has been sent: there is nothing to
			// report, and returning the error would make it a server error.
			return nil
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
	}, fastapi.Name("websocket_endpoint"))
	return app
}

//docs:end origin

// tutorials maps the tutorial number to its app.
var tutorials = map[string]func() *fastapi.App{"001": tutorial001, "002": tutorial002, "003": tutorial003}

func main() {
	uvicorn.Main(tutorial001())
}
