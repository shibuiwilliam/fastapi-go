package uvicorn

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/shibuiwilliam/fastapi-go/internal/wsconfig"
)

// WebSocket support of the server (uvicorn: protocols/websockets/*).
//
// The protocol itself (handshake, frames, permessage-deflate, ping and pong) is
// internal/wsproto, driven by *fastapi.WebSocket, which a handler makes with
// fastapi.NewWebSocket and the route of a *fastapi.App makes itself. What belongs to the
// server is the configuration of every connection (--ws-max-size, --ws-max-queue,
// --ws-ping-interval, --ws-ping-timeout, --ws-per-message-deflate, the default headers
// of the 101 response), which the guard installs on the request of an upgrade with
// fastapi.WithWebSocketConfig, and the registry of the live connections, which the
// shutdown uses to say goodbye with 1012 (uvicorn: connection.shutdown()). A handler that
// does not use fastapi.WebSocket has to watch ShuttingDown itself.

// wsShutdownCode is the close code that uvicorn sends to the WebSocket connections when
// the server shuts down (1012 "Service Restart"). uvicorn sends no reason text.
const wsShutdownCode = 1012

// wsConfig is the WebSocketConfig of the server for the prepared Config c (without the
// headers, which the response of each request has, and without the registry).
func wsConfig(c Config) wsconfig.Config {
	cfg := wsconfig.Config{
		MaxMessageSize: c.WSMaxSize,
		MaxQueue:       c.WSMaxQueue,
		PingInterval:   max(c.WSPingInterval, 0), // negative: disabled (uvicorn: None)
		PingTimeout:    max(c.WSPingTimeout, 0),
		Deflate:        !c.NoWSPerMessageDeflate,
	}
	return cfg
}

// wsRegistry is the set of the live WebSocket connections, so that the shutdown can close
// them (uvicorn: server_state.connections, whose shutdown() each protocol implements).
// Every goroutine that it starts ends when the Shutdown of its connection returns, which
// is bounded by the close timeout of the connection; wait joins them.
type wsRegistry struct {
	mu      sync.Mutex
	conns   map[wsconfig.Closer]struct{}
	closing bool
	// ctx bounds the wait of every goodbye (the time left of the graceful shutdown); it
	// is set by shutdown and read under mu.
	ctx context.Context
	wg  sync.WaitGroup
}

func newWSRegistry() *wsRegistry {
	return &wsRegistry{conns: map[wsconfig.Closer]struct{}{}}
}

// track is wsconfig.Config.Track: it registers an accepted connection and returns what
// unregisters it. After shutdown has begun a connection that is accepted late (the
// handshake was in progress) is closed at once. It does not block.
func (r *wsRegistry) track(ws wsconfig.Closer) (untrack func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closing {
		r.goodbye(ws)
		return func() {}
	}
	r.conns[ws] = struct{}{}
	return func() {
		r.mu.Lock()
		delete(r.conns, ws)
		r.mu.Unlock()
	}
}

// goodbye closes ws with the shutdown code in a goroutine of its own (the call waits for
// the answer of the peer, and track runs under the lock of ws). The caller holds r.mu.
func (r *wsRegistry) goodbye(ws wsconfig.Closer) {
	ctx := r.ctx
	r.wg.Go(func() { _ = ws.Shutdown(ctx, wsShutdownCode, "") })
}

// shutdown closes every connection with 1012 and makes the later ones do the same. ctx
// bounds how long each goodbye waits for the peer's answer (besides the close timeout of
// the connection): the graceful shutdown's context.
func (r *wsRegistry) shutdown(ctx context.Context) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closing {
		return
	}
	r.closing = true
	r.ctx = ctx
	for ws := range r.conns {
		r.goodbye(ws)
	}
}

// wait returns when every goodbye has finished, or when stop is closed (the graceful
// timeout, or a forced exit: neither waits for the peers; the goroutines still end by
// themselves, within the close timeout of their connections).
func (r *wsRegistry) wait(stop <-chan struct{}) {
	done := make(chan struct{})
	go func() { // ends when the goodbyes have
		r.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-stop:
	}
}

// wsFlushGrace is how long the shutdown waits, after the graceful timeout has run out, for
// the goodbyes to write their close frames (the write of a peer that does not read can block).
const wsFlushGrace = time.Second

// wsFlushWindow returns a channel that is closed after wsFlushGrace or when force is closed
// (a forced exit does not wait). The goroutine that closes it ends with either.
func wsFlushWindow(force <-chan struct{}) <-chan struct{} {
	stop := make(chan struct{})
	t := time.NewTimer(wsFlushGrace)
	go func() {
		defer t.Stop()
		select {
		case <-t.C:
		case <-force:
		}
		close(stop)
	}()
	return stop
}

// count is the number of live connections (tests).
func (r *wsRegistry) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.conns)
}

// upgrade prepares r, a WebSocket handshake, for the handler: with --ws none the upgrade
// is declined, and the request goes on as a plain HTTP request (uvicorn:
// _should_upgrade_to_ws is false, so the application is called with an http scope);
// otherwise the configuration of the connections is put on the request.
func (g *httpGuard) upgrade(r *http.Request) *http.Request {
	if g.wsOff {
		return withoutUpgrade(r)
	}
	cfg := g.wsCfg
	cfg.Track = g.wsReg.track
	// The 101 is written by the WebSocket itself: it gets the default headers that every
	// other response gets (Server, --header) and the date.
	h := http.Header{}
	for _, grp := range g.defs.groups {
		for _, v := range grp.values {
			h.Add(grp.name, v)
		}
	}
	if !g.defs.noDate {
		h.Set("Date", time.Now().UTC().Format(http.TimeFormat))
	}
	cfg.Header = h
	return wsconfig.With(r, &cfg)
}

// withoutUpgrade returns r without the headers that ask for the upgrade, as a copy.
func withoutUpgrade(r *http.Request) *http.Request {
	r2 := r.Clone(r.Context())
	r2.Header.Del("Upgrade")
	var keep []string
	for _, v := range r2.Header["Connection"] {
		for part := range strings.SplitSeq(v, ",") {
			if p := strings.TrimSpace(part); p != "" && !strings.EqualFold(p, "upgrade") {
				keep = append(keep, p)
			}
		}
	}
	r2.Header.Del("Connection")
	if len(keep) > 0 {
		r2.Header.Set("Connection", strings.Join(keep, ", "))
	}
	return r2
}
