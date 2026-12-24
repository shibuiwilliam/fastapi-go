package core

import (
	"errors"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/internal/wsproto"
)

// ReceiveMessage returns text and binary messages alike (Starlette: receive()
// returns a message with either "text" or "bytes") and the disconnect as an error.
func TestWebSocketReceiveMessage(t *testing.T) {
	wsLeakCheck(t)
	got := newWSResult[string]()
	srv := newWSServer(t, func(ws *WebSocket) {
		_ = ws.Accept(wsCtx)
		for {
			data, bin, err := ws.ReceiveMessage(wsCtx)
			if err != nil {
				var d *WebSocketDisconnect
				if errors.As(err, &d) {
					got.put("disconnect")
				} else {
					got.put("error: " + err.Error())
				}
				return
			}
			if bin {
				got.put("binary:" + string(data))
				_ = ws.SendBytes(wsCtx, data)
			} else {
				got.put("text:" + string(data))
				_ = ws.SendText(wsCtx, string(data))
			}
		}
	})
	c, _ := wsConnect(t, srv, wsDialOpts{path: "/"})
	wsMustWrite(t, c, wsproto.MessageText, "héllo")
	wsMustWrite(t, c, wsproto.MessageBinary, "\x00\xff")
	if g := wsMustReadText(t, c); g != "héllo" {
		t.Fatalf("text echo = %q", g)
	}
	if g := wsMustReadBinary(t, c); string(g) != "\x00\xff" {
		t.Fatalf("binary echo = %q", g)
	}
	for _, want := range []string{"text:héllo", "binary:\x00\xff"} {
		if g := got.get(t); g != want {
			t.Fatalf("handler saw %q, want %q", g, want)
		}
	}
	_ = c.Close(1000, "")
	if g := got.get(t); g != "disconnect" {
		t.Fatalf("after close: %q", g)
	}
}
