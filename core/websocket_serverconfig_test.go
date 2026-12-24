package core

import (
	"net/http"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/internal/wsconfig"
)

// P9-08: the configuration that a server (uvicorn) installs with internal/wsconfig is
// what NewWebSocket uses; WithWebSocketConfig wins when both are there; without either
// the zero WebSocketConfig applies (a plain net/http server).

func TestNewWebSocketUsesTheServerConfigOfTheContext(t *testing.T) {
	t.Parallel()
	r, _ := http.NewRequest(http.MethodGet, "http://x/ws", nil)
	hdr := http.Header{"Server": {"s"}}
	var tracked *WebSocket
	r = wsconfig.With(r, &wsconfig.Config{
		MaxMessageSize: 10, MaxQueue: 3, PingInterval: time.Second, PingTimeout: 2 * time.Second,
		Deflate: true, Header: hdr,
		Track: func(c wsconfig.Closer) func() { tracked, _ = c.(*WebSocket); return func() {} },
	})
	ws := NewWebSocket(nil, r)
	c := ws.cfg
	if c.MaxMessageSize != 10 || c.MaxQueue != 3 || c.PingInterval != time.Second || c.PingTimeout != 2*time.Second {
		t.Errorf("config = %+v", c)
	}
	if c.Deflate == nil || c.Header.Get("Server") != "s" || c.Track == nil {
		t.Errorf("deflate, headers or track missing: %+v", c)
	}
	c.Track(ws)
	if tracked != ws {
		t.Error("Track did not get the WebSocket")
	}

	r2, _ := http.NewRequest(http.MethodGet, "http://x/ws", nil)
	r2 = wsconfig.With(r2, &wsconfig.Config{}) // deflate off
	if ws := NewWebSocket(nil, r2); ws.cfg.Deflate != nil {
		t.Error("deflate on although the server has it off")
	}
}

func TestNewWebSocketWithoutServerConfigUsesTheZeroValue(t *testing.T) {
	t.Parallel()
	r, _ := http.NewRequest(http.MethodGet, "http://x/ws", nil)
	ws := NewWebSocket(nil, r)
	if c := ws.cfg; c.MaxMessageSize != 0 || c.PingInterval != 0 || c.PingTimeout != 0 || c.Deflate != nil || c.Track != nil {
		t.Errorf("config = %+v, want the zero value", c)
	}
}

func TestWithWebSocketConfigWinsOverTheServerConfig(t *testing.T) {
	t.Parallel()
	r, _ := http.NewRequest(http.MethodGet, "http://x/ws", nil)
	r = wsconfig.With(r, &wsconfig.Config{MaxMessageSize: 10, Deflate: true})
	r = WithWebSocketConfig(r, WebSocketConfig{MaxMessageSize: 20})
	ws := NewWebSocket(nil, r)
	if ws.cfg.MaxMessageSize != 20 || ws.cfg.Deflate != nil {
		t.Errorf("config = %+v, want only the WithWebSocketConfig one", ws.cfg)
	}
}
