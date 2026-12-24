package core

import (
	"context"

	"github.com/shibuiwilliam/fastapi-go/internal/wsproto"
)

// ReceiveMessage receives the next data message whatever its type and reports
// whether it is a binary message (Starlette: receive, which returns the
// "websocket.receive" message with either a "text" or a "bytes" key). A text
// message is returned as its UTF-8 bytes. Like the other receive methods it
// returns a *WebSocketDisconnect when the client disconnects.
//
// Use it for code that does not know the type in advance, such as a proxy or an
// echo server; ReceiveText and ReceiveBytes reject the other type.
func (ws *WebSocket) ReceiveMessage(ctx context.Context) (data []byte, binary bool, err error) {
	typ, data, err := ws.receive(ctx)
	if err != nil {
		return nil, false, err
	}
	return data, typ == wsproto.MessageBinary, nil
}
