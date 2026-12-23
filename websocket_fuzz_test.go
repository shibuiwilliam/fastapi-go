package fastapi

import (
	"context"
	"net"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
	"github.com/shibuiwilliam/fastapi-go/internal/wsproto"
)

// FuzzWebSocketReceiveJSON feeds arbitrary text messages to ReceiveJSON(*any): it
// must never panic, must accept exactly the documents jsonx accepts (no
// tolerated differences), and must leave the connection usable after a decode
// error.
func FuzzWebSocketReceiveJSON(f *testing.F) {
	for _, s := range []string{`{"a":1}`, `[1,2,3]`, `"x"`, `null`, ``, `{`, `{"a":}`, "\xff", `1e999`, `[[[[[[[[[[]]]]]]]]]]`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if !utf8.Valid(data) {
			t.Skip("text messages must be UTF-8")
		}
		a, b := net.Pipe()
		srv := wsproto.NewConn(a, nil, wsproto.RoleServer, wsproto.Options{})
		cli := wsproto.NewConn(b, nil, wsproto.RoleClient, wsproto.Options{})
		defer srv.CloseNow()
		defer cli.CloseNow()
		ws := &WebSocket{conn: srv, app: WebSocketConnected, client: WebSocketConnected}

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		go func() {
			_ = cli.WriteMessage(ctx, wsproto.MessageText, data)
			_ = cli.WriteMessage(ctx, wsproto.MessageText, []byte("true"))
		}()
		// A *any is parsed with Python json.loads semantics, so the oracle is
		// jsonx.Valid (same rules and errors as jsonx.Parse).
		var v any
		err := ws.ReceiveJSON(ctx, &v)
		if valid := jsonx.Valid(data) == nil; valid != (err == nil) {
			t.Fatalf("valid=%v but err=%v for %q", valid, err, data)
		}
		var next bool
		if err := ws.ReceiveJSON(ctx, &next); err != nil || !next {
			t.Fatalf("connection unusable after %q: %v", data, err)
		}
	})
}
