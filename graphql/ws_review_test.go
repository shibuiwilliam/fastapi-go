package graphql

// Tests for the findings of the review of P10-09: a connection that cannot be written to
// must still end, the WebSocket route must refuse a cross-site handshake, a cancelled
// operation must send nothing more, and an event stream whose response is replaced must
// still end its session (docs/design/graphql.md 8.6.1, 8.6.5, 8.6.6, 8.6.8).

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// testCloseWait shortens the time that a connection gets to close (a test double of
// the 5 seconds of wsCloseWait).
func testCloseWait(d time.Duration) MountOption {
	return mountOption(func(c *mountConfig) { c.closeWait = d })
}

// waitNoTransportGoroutines waits until the goroutines of the streaming transports are
// gone, within d.
func waitNoTransportGoroutines(t *testing.T, d time.Duration, what string) {
	t.Helper()
	deadline := time.Now().Add(d)
	for streamGoroutines() != "" {
		if time.Now().After(deadline) {
			t.Fatalf("%s: the goroutines of the connection are still there after %v:\n%s", what, d, streamGoroutines())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// stalled waits until the source of the connection stops making events (the writer is
// stuck on a client that reads nothing).
func stalled(t *testing.T, e *wsEnv) {
	t.Helper()
	last, still := int32(-1), 0
	deadline := time.Now().Add(5 * time.Second)
	for still < 10 {
		if time.Now().After(deadline) {
			t.Fatal("the source never stalled")
		}
		time.Sleep(10 * time.Millisecond)
		n := e.ctl.yielded.Load()
		if n == last && n > 0 {
			still++
		} else {
			still, last = 0, n
		}
	}
}

// ---- the end of a connection whose client reads nothing -------------------------

// The queue is full and the writer is blocked on the transport (back pressure from a client
// that does not read); a protocol violation then has to close the connection all the
// same: the close frame waits for room for wsCloseWait at most, and the connection is
// dropped after it.
func TestWSViolationOnAFullQueueStillEndsTheConnection(t *testing.T) {
	e := wsMount(t, testCloseWait(100*time.Millisecond), WebSocketWriteTimeout(time.Hour))
	c := e.ready()
	c.send(subscribe("fast", "subscription { count(to: 100000000) }"))
	stalled(t, e)
	c.send(`{"type":"nonsense"}`) // 4400: the close frame must be queued behind 16 messages
	waitNoTransportGoroutines(t, 3*time.Second, "violation on a full queue")
	waitFor(t, "the source to stop", func() bool { return e.ctl.stopped.Load() == 1 })
}

// The same with a duplicate id (4409), the case of the report.
func TestWSDuplicateIDOnAFullQueueStillEndsTheConnection(t *testing.T) {
	e := wsMount(t, testCloseWait(100*time.Millisecond), WebSocketWriteTimeout(time.Hour))
	c := e.ready()
	c.send(subscribe("fast", "subscription { count(to: 100000000) }"))
	stalled(t, e)
	c.send(subscribe("fast", "subscription { count(to: 3) }"))
	waitNoTransportGoroutines(t, 3*time.Second, "duplicate id on a full queue")
}

// A write that does not finish in WebSocketWriteTimeout cuts the connection off, even if the
// client sends nothing that would end it.
func TestWSWriteTimeoutCutsOffAClientThatReadsNothing(t *testing.T) {
	e := wsMount(t, testCloseWait(100*time.Millisecond), WebSocketWriteTimeout(100*time.Millisecond))
	c := e.ready()
	c.send(subscribe("fast", "subscription { count(to: 100000000) }"))
	stalled(t, e)
	waitNoTransportGoroutines(t, 3*time.Second, "write timeout")
	waitFor(t, "the source to stop", func() bool { return e.ctl.stopped.Load() == 1 })
}

func TestWSWriteTimeoutDoesNotCutOffAClientThatReads(t *testing.T) {
	e := wsMount(t, WebSocketWriteTimeout(time.Second))
	c := e.ready()
	c.send(subscribe("s", "subscription { count(to: 50) }"))
	for i := 1; i <= 50; i++ {
		c.recv()
	}
	c.want(`{"id":"s","type":"complete"}`)
}

// ---- cross-site WebSocket hijacking ---------------------------------------------

func originStatus(t *testing.T, e *wsEnv, origin string) int {
	t.Helper()
	var opts []fastapitest.RequestOption
	if origin != "" {
		opts = append(opts, fastapitest.Header("Origin", origin))
	}
	opts = append(opts, fastapitest.WebSocketSubprotocols(wsProtocol))
	s, err := e.c.TryWebSocketConnect("/graphql", opts...)
	if err == nil {
		s.Close()
		return 101
	}
	var d *fastapitest.WebSocketDenialError
	if !errors.As(err, &d) {
		t.Fatalf("handshake failed with %v", err)
	}
	return d.Response.StatusCode
}

func TestWSDefaultOriginCheckIsSameOrigin(t *testing.T) {
	e := wsMount(t)
	for origin, want := range map[string]int{
		"":                           101, // not a browser: no Origin header
		"http://testserver":          101, // the page of the same host
		"https://testserver":         101, // (the check is on the host, as gorilla/websocket does)
		"HTTP://TestServer":          101,
		"https://evil.example":       403,
		"http://testserver.evil.com": 403,
		"http://testserver:8080":     403, // another port is another origin
		"null":                       403, // a sandboxed or file page
		"not a url":                  403,
	} {
		if got := originStatus(t, e, origin); got != want {
			t.Errorf("Origin %q: status %d, want %d", origin, got, want)
		}
	}
}

func TestWSOriginIsRefusedBeforeAccept(t *testing.T) {
	// The handler must not run its protocol at all: a cross-site page gets no connection_ack
	// and OnConnect is never called.
	var called atomic.Bool
	e := wsMount(t, OnConnect(func(context.Context, fastapi.HTTPConnection, map[string]any) (map[string]any, error) {
		called.Store(true)
		return nil, nil
	}))
	if got := originStatus(t, e, "https://evil.example"); got != 403 {
		t.Fatalf("status %d, want 403", got)
	}
	if called.Load() {
		t.Error("OnConnect ran for a refused origin")
	}
}

func TestWSOriginIsRefusedForAClientWithoutTheSubprotocolToo(t *testing.T) {
	// The 4406 path accepts the handshake to be able to close with a code; it must not do so for
	// a refused origin.
	e := wsMount(t)
	_, err := e.c.TryWebSocketConnect("/graphql", fastapitest.Header("Origin", "https://evil.example"))
	var d *fastapitest.WebSocketDenialError
	if !errors.As(err, &d) || d.Response.StatusCode != 403 {
		t.Fatalf("handshake = %v, want a 403 denial", err)
	}
}

func TestWSAllowedOrigins(t *testing.T) {
	e := wsMount(t, WebSocketAllowedOrigins("https://app.example", "https://Admin.example:8443"))
	for origin, want := range map[string]int{
		"":                           101,
		"https://app.example":        101,
		"https://APP.example":        101,
		"https://admin.example:8443": 101,
		"http://testserver":          101, // the same origin stays allowed
		"http://app.example":         403, // the scheme counts
		"https://app.example:444":    403,
		"https://evil.example":       403,
		"https://app.example.evil":   403,
		"null":                       403,
	} {
		if got := originStatus(t, e, origin); got != want {
			t.Errorf("Origin %q: status %d, want %d", origin, got, want)
		}
	}
}

func TestWSAllowedOriginsWildcard(t *testing.T) {
	e := wsMount(t, WebSocketAllowedOrigins("*"))
	for _, origin := range []string{"", "https://evil.example", "null"} {
		if got := originStatus(t, e, origin); got != 101 {
			t.Errorf("Origin %q: status %d, want 101", origin, got)
		}
	}
}

func TestWSCheckOrigin(t *testing.T) {
	var gotOrigin, gotHost atomic.Value
	e := wsMount(t, WebSocketCheckOrigin(func(origin string, r *http.Request) bool {
		gotOrigin.Store(origin)
		gotHost.Store(r.Host)
		return strings.HasSuffix(origin, ".example")
	}))
	if got := originStatus(t, e, "https://a.example"); got != 101 {
		t.Errorf("status %d, want 101", got)
	}
	if got := gotOrigin.Load(); got != "https://a.example" {
		t.Errorf("the function saw origin %v", got)
	}
	if got := gotHost.Load(); got != "testserver" {
		t.Errorf("the function saw host %v", got)
	}
	if got := originStatus(t, e, "https://a.test"); got != 403 {
		t.Errorf("status %d, want 403", got)
	}
	// The function decides everything, the same origin included (a custom check replaces the
	// default).
	if got := originStatus(t, e, "http://testserver"); got != 403 {
		t.Errorf("same origin: status %d, want 403 from the custom function", got)
	}
}

func TestWSOnConnectSeesTheOriginHeader(t *testing.T) {
	var origin atomic.Value
	e := wsMount(t, WebSocketAllowedOrigins("*"), OnConnect(func(_ context.Context, conn fastapi.HTTPConnection, _ map[string]any) (map[string]any, error) {
		v, _ := conn.Headers().Get("origin")
		origin.Store(v)
		return nil, nil
	}))
	c := e.ready(fastapitest.Header("Origin", "https://other.example"))
	c.send(`{"type":"ping"}`)
	c.want(`{"type":"pong"}`)
	if got := origin.Load(); got != "https://other.example" {
		t.Errorf("OnConnect saw origin %v", got)
	}
}

// ---- a cancelled operation sends nothing more -----------------------------------

func TestWSSendOfACancelledOperationQueuesNothing(t *testing.T) {
	// send chose at random between the room in the queue and the end of the context, so that
	// a stale next could follow the client's complete.
	c := &wsConn{out: make(chan wsOut, wsQueue)}
	c.ctx, c.cancel = context.WithCancel(context.Background())
	defer c.cancel()
	octx, cancel := context.WithCancel(context.Background())
	cancel()
	op := &wsOp{id: "x", cancel: cancel}
	for i := 0; i < 1000; i++ {
		if err := c.send(octx, op, []byte("stale")); err == nil {
			t.Fatalf("send %d of a cancelled operation succeeded", i)
		}
	}
	if n := len(c.out); n != 0 {
		t.Errorf("%d messages of a cancelled operation were queued", n)
	}
}

func TestWSMessageOfACompletedOperationIsDropped(t *testing.T) {
	op := &wsOp{id: "x"}
	live := wsOut{data: []byte("a"), op: op}
	if live.stale() {
		t.Error("a message of a running operation is stale")
	}
	op.canceled.Store(true)
	if !live.stale() {
		t.Error("a message of an operation that the client completed must be dropped by the writer")
	}
	if (wsOut{data: []byte("pong")}).stale() || (wsOut{close: true}).stale() {
		t.Error("a message of the connection is never stale")
	}
}

func TestWSSubscribeAgainWithTheIDOfACompletedOperation(t *testing.T) {
	e := wsMount(t)
	c := e.ready()
	for round := 0; round < 20; round++ {
		c.send(subscribe("same", `subscription { controlled(name: "r") }`))
		c.send(`{"id":"same","type":"complete"}`)
	}
	c.send(subscribe("same", "{ hello }"))
	// Anything from the 20 old operations that is still in flight is a protocol-conformant
	// crossing, but nothing queued after their complete may follow the new result.
	for {
		got := c.recv()
		if strings.Contains(got, `"hello":"hi"`) {
			break
		}
		if !strings.Contains(got, `"id":"same"`) {
			t.Fatalf("unexpected message %s", got)
		}
	}
	c.want(`{"id":"same","type":"complete"}`)
	c.send(`{"type":"ping"}`)
	c.want(`{"type":"pong"}`)
}

// ---- a panic ends the connection with a close frame -----------------------------

func TestWSPanickedOperationClosesWith1011(t *testing.T) {
	e := wsMount(t, WithErrorPresenter(func(_ context.Context, err error) *Error {
		if strings.Contains(err.Error(), "the source panicked") {
			panic("the presenter panicked")
		}
		return nil
	}))
	c := e.ready()
	c.send(subscribe("p", "subscription { withConnPanics }"))
	c.want(`{"id":"p","type":"next","payload":{"data":{"withConnPanics":1}}}`)
	c.wantClose(1011, "Internal Server Error")
}

// ---- a replaced response ends the session of an event stream --------------------

type sseFnDep struct{}

func TestSSESessionEndsWhenTheResponseIsReplaced(t *testing.T) {
	// A dependency of the route whose function scoped cleanup fails: the framework answers 500
	// instead of the stream, and the stream's Content and Background never run. The session of
	// the operation was opened in the handler, and must still be ended (D-098).
	leakCheck(t)
	streamLeakCheck(t)
	ev := &tpEvents{}
	ctl := &wsCtl{}
	app := fastapi.New()
	tpProviders(app, ev)
	fastapi.ProvideValue(app, &tpFConn{7}) // the schema has fields that use it
	fastapi.ProvideWithCleanup(app, func(context.Context, struct{}) (*sseFnDep, fastapi.Cleanup, error) {
		return &sseFnDep{}, func(context.Context, error) error { return errors.New("the cleanup failed") }, nil
	}, fastapi.ProvideScope(fastapi.ScopeFunction))
	Mount(app, "/graphql", wsSchema(ev, ctl), RouteOptions(fastapi.Dependencies(fastapi.Dep[*sseFnDep]())))
	c := fastapitest.New(t, app, fastapitest.RaiseServerExceptions(false))
	r := c.Post("/graphql", fastapitest.Body([]byte(`{"query":"{ conn }"}`), mtJSON), fastapitest.Header("Accept", mtSSE))
	if r.StatusCode != 500 {
		t.Fatalf("status %d, want the 500 that replaces the stream; body %s", r.StatusCode, r.Text())
	}
	waitFor(t, "the request scoped cleanup of the operation", func() bool { return ev.all() == "open1,close1" })
}

// ---- limits ---------------------------------------------------------------------

func TestSafeLimitsBoundsAWebSocketConnection(t *testing.T) {
	cfg := defaultMountConfig()
	SafeLimits().applyMount(&cfg)
	if cfg.maxOps != 32 {
		t.Errorf("SafeLimits: MaxOperationsPerConnection = %d, want 32", cfg.maxOps)
	}
	if cfg.wsMaxMessage != 1<<20 {
		t.Errorf("SafeLimits: WebSocketMaxMessageSize = %d, want 1 MiB", cfg.wsMaxMessage)
	}
	// An individual option after it replaces the value.
	MaxOperationsPerConnection(5).applyMount(&cfg)
	WebSocketMaxMessageSize(1024).applyMount(&cfg)
	if cfg.maxOps != 5 || cfg.wsMaxMessage != 1024 {
		t.Errorf("after the options: %d, %d", cfg.maxOps, cfg.wsMaxMessage)
	}
}

func TestWSMaxMessageSize(t *testing.T) {
	e := wsMount(t, WebSocketMaxMessageSize(512))
	c := e.connect()
	c.send(`{"type":"connection_init","payload":{"x":"` + strings.Repeat("a", 2000) + `"}}`)
	ce := c.s.ReceiveClose()
	if ce.Code != 1009 {
		t.Errorf("closed with %d %q, want 1009 (message too big)", ce.Code, ce.Reason)
	}
	// A message within the limit is fine.
	e2 := wsMount(t, WebSocketMaxMessageSize(512))
	c2 := e2.ready()
	c2.send(subscribe("1", "{ hello }"))
	c2.want(`{"id":"1","type":"next","payload":{"data":{"hello":"hi"}}}`)
}
