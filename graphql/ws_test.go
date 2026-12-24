package graphql

// Tests of graphql-transport-ws (P10-09, docs/design/graphql.md 8.6.5). The protocol
// table is checked one row at a time with the in-memory WebSocket client of
// fastapitest, which speaks the client side of internal/wsproto. The wording and the
// close codes are those of the graphql-ws library (src/server.ts, src/common.ts).

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// streamGoroutines lists the goroutines of the streaming transports of this package.
func streamGoroutines() string {
	buf := make([]byte, 1<<20)
	buf = buf[:runtime.Stack(buf, true)]
	var out []string
	for _, g := range strings.Split(string(buf), "\n\n") {
		if strings.Contains(g, "testing.tRunner") {
			continue
		}
		for _, name := range []string{"graphql.(*wsConn)", "graphql.(*streamOp)", "graphql.(*sseSink)", "graphql.(*mount).serveWebSocket", "graphql.(*mount).sse"} {
			if strings.Contains(g, name) {
				out = append(out, g)
				break
			}
		}
	}
	return strings.Join(out, "\n\n")
}

// streamLeakCheck fails the test when a goroutine of a streaming transport is alive after
// it (the executor's are checked by leakCheck).
func streamLeakCheck(t testing.TB) {
	t.Helper()
	t.Cleanup(func() {
		deadline := time.Now().Add(5 * time.Second)
		var leaked string
		for {
			leaked = streamGoroutines()
			if leaked == "" || time.Now().After(deadline) {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		if leaked != "" {
			t.Errorf("leaked transport goroutines:\n%s", leaked)
		}
	})
}

// wsCtl is what the schema of the WebSocket tests does and what the tests control.
type wsCtl struct {
	started atomic.Int32 // subscriptions started
	stopped atomic.Int32 // subscriptions whose source returned
	yielded atomic.Int32

	failCleanup atomic.Bool // the function scoped cleanup of tpFConn fails

	mu    sync.Mutex
	gates map[string]chan int
	loads [][]int
}

// gate is the channel of the controlled subscription name.
func (c *wsCtl) gate(name string) chan int {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.gates == nil {
		c.gates = map[string]chan int{}
	}
	g, ok := c.gates[name]
	if !ok {
		g = make(chan int)
		c.gates[name] = g
	}
	return g
}

// tpFConn is a dependency whose cleanup runs at the function scope.
type tpFConn struct{ ID int }

type wsBook struct {
	ID int `json:"id"`
}

// wsSchema is the schema of the tests: tpSchema's query and mutation fields, the
// subscriptions below, and a field with a loader.
func wsSchema(ev *tpEvents, c *wsCtl) *Schema {
	s := NewSchema()
	Query(s, "hello", func(context.Context, struct{}) (string, error) { return "hi", nil })
	Query(s, "conn", func(_ context.Context, in struct {
		C *tpConn `depends:""`
	}) (int, error) {
		return in.C.ID, nil
	})
	Mutation(s, "setName", func(_ context.Context, in struct {
		Name string `arg:"name"`
	}) (string, error) {
		return in.Name, nil
	})
	// count(to) yields 1..to.
	Subscription(s, "count", func(ctx context.Context, in struct {
		To int `arg:"to"`
	}) (iter.Seq2[int, error], error) {
		c.started.Add(1)
		return func(yield func(int, error) bool) {
			defer c.stopped.Add(1)
			for i := 1; i <= in.To; i++ {
				c.yielded.Add(1)
				if !yield(i, nil) {
					return
				}
			}
		}, nil
	})
	// controlled(name) yields what the test sends on gate(name), until the context ends.
	Subscription(s, "controlled", func(ctx context.Context, in struct {
		Name string `arg:"name"`
	}) (iter.Seq2[string, error], error) {
		c.started.Add(1)
		g := c.gate(in.Name)
		return func(yield func(string, error) bool) {
			defer c.stopped.Add(1)
			for {
				select {
				case n := <-g:
					if !yield(fmt.Sprintf("%s:%d", in.Name, n), nil) {
						return
					}
				case <-ctx.Done():
					return
				}
			}
		}, nil
	})
	// withConn holds a connection (a provider with a cleanup) for its lifetime.
	Subscription(s, "withConn", func(ctx context.Context, in struct {
		C *tpConn `depends:""`
	}) (iter.Seq2[int, error], error) {
		c.started.Add(1)
		return func(yield func(int, error) bool) {
			defer c.stopped.Add(1)
			for i := 0; i < 2; i++ {
				if !yield(in.C.ID, nil) {
					return
				}
			}
		}, nil
	})
	Query(s, "fconn", func(_ context.Context, in struct {
		C *tpFConn `depends:""`
	}) (int, error) {
		return in.C.ID, nil
	})
	Subscription(s, "fconnSub", func(_ context.Context, in struct {
		C *tpFConn `depends:""`
	}) (iter.Seq2[int, error], error) {
		return func(yield func(int, error) bool) { yield(in.C.ID, nil) }, nil
	})
	// heldConn holds a connection until the context ends.
	Subscription(s, "heldConn", func(ctx context.Context, in struct {
		C *tpConn `depends:""`
	}) (iter.Seq2[int, error], error) {
		c.started.Add(1)
		return func(yield func(int, error) bool) {
			defer c.stopped.Add(1)
			<-ctx.Done()
		}, nil
	})
	Subscription(s, "withConnPanics", func(ctx context.Context, in struct {
		C *tpConn `depends:""`
	}) (iter.Seq2[int, error], error) {
		return func(yield func(int, error) bool) {
			yield(in.C.ID, nil)
			panic("the source panicked")
		}, nil
	})
	Subscription(s, "failing", func(ctx context.Context, in struct{}) (iter.Seq2[int, error], error) {
		return func(yield func(int, error) bool) {
			yield(1, nil)
			yield(0, errors.New("the source broke"))
		}, nil
	})
	Subscription(s, "nostart", func(context.Context, struct{}) (iter.Seq2[int, error], error) {
		return nil, &Error{Message: "cannot subscribe", Extensions: map[string]any{"code": "FORBIDDEN"}}
	})
	// token yields the connection_init payload's "token" once.
	Subscription(s, "token", func(ctx context.Context, in struct{}) (iter.Seq2[string, error], error) {
		tok, _ := InitPayloadFromContext(ctx)["token"].(string)
		return func(yield func(string, error) bool) { yield(tok, nil) }, nil
	})
	// who reads the init payload in a provider-style resolver field.
	Subscription(s, "headers", func(_ context.Context, in struct {
		Agent string `header:"x-agent"`
	}) (iter.Seq2[string, error], error) {
		return func(yield func(string, error) bool) { yield(in.Agent, nil) }, nil
	})
	// books yields two lists of books each event; the name of a book is loaded in a batch.
	Subscription(s, "books", func(ctx context.Context, in struct{}) (iter.Seq2[[]wsBook, error], error) {
		return func(yield func([]wsBook, error) bool) {
			for e := 0; e < 2; e++ {
				if !yield([]wsBook{{e*10 + 1}, {e*10 + 2}, {e*10 + 3}}, nil) {
					return
				}
			}
		}, nil
	})
	l := NewLoader(func(_ context.Context, keys []int) ([]string, []error) {
		c.mu.Lock()
		c.loads = append(c.loads, append([]int(nil), keys...))
		c.mu.Unlock()
		out := make([]string, len(keys))
		for i, k := range keys {
			out[i] = fmt.Sprintf("book%d", k)
		}
		return out, nil
	}, LoaderWait(time.Hour), LoaderCache(false))
	Field[wsBook](s, "title", func(ctx context.Context, b *wsBook, _ struct{}) (string, error) {
		return l.Load(ctx, b.ID)
	})
	return s
}

type wsEnv struct {
	*tpEnv
	ctl *wsCtl
}

func wsMount(t *testing.T, opts ...MountOption) *wsEnv {
	t.Helper()
	streamLeakCheck(t)
	ctl := &wsCtl{}
	ev := &tpEvents{}
	s := wsSchema(ev, ctl)
	return &wsEnv{tpEnv: tpMountSchemaEv(t, s, ev, ctl, opts...), ctl: ctl}
}

// tpMountSchemaEv is tpMountSchema with the events of the providers given.
func tpMountSchemaEv(t *testing.T, s *Schema, ev *tpEvents, ctl *wsCtl, opts ...MountOption) *tpEnv {
	t.Helper()
	leakCheck(t)
	app := fastapi.New()
	tpProviders(app, ev)
	fastapi.ProvideWithCleanup(app, func(context.Context, struct{}) (*tpFConn, fastapi.Cleanup, error) {
		return &tpFConn{7}, func(context.Context, error) error {
			ev.add("fclose")
			if ctl.failCleanup.Load() {
				return errors.New("the cleanup failed")
			}
			return nil
		}, nil
	}, fastapi.ProvideScope(fastapi.ScopeFunction))
	Mount(app, "/graphql", s, opts...)
	return &tpEnv{t: t, app: app, s: s, ev: ev,
		c: fastapitest.New(t, app, fastapitest.RaiseServerExceptions(false))}
}

type wsClient struct {
	t *testing.T
	s *fastapitest.WebSocketSession
}

// connect opens a connection with the graphql-transport-ws subprotocol.
func (e *wsEnv) connect(opts ...fastapitest.RequestOption) *wsClient {
	e.t.Helper()
	opts = append([]fastapitest.RequestOption{fastapitest.WebSocketSubprotocols(wsProtocol)}, opts...)
	return &wsClient{t: e.t, s: e.c.WebSocketConnect("/graphql", opts...)}
}

// ready connects and completes the initialisation.
func (e *wsEnv) ready(opts ...fastapitest.RequestOption) *wsClient {
	e.t.Helper()
	c := e.connect(opts...)
	c.send(`{"type":"connection_init"}`)
	c.want(`{"type":"connection_ack"}`)
	return c
}

func (c *wsClient) send(js string) {
	c.t.Helper()
	c.s.SendText(js)
}

func (c *wsClient) recv() string {
	c.t.Helper()
	return c.s.ReceiveText()
}

func (c *wsClient) want(js string) {
	c.t.Helper()
	if got := c.recv(); got != js {
		c.t.Fatalf("message = %s\nwant      %s", got, js)
	}
}

// wantClose expects the server to close with code and reason.
func (c *wsClient) wantClose(code int, reason string) {
	c.t.Helper()
	ce := c.s.ReceiveClose()
	if ce.Code != code || ce.Reason != reason {
		c.t.Fatalf("closed with %d %q, want %d %q", ce.Code, ce.Reason, code, reason)
	}
}

func subscribe(id, query string) string {
	return fmt.Sprintf(`{"id":%q,"type":"subscribe","payload":{"query":%q}}`, id, query)
}

// waitFor polls cond until it holds.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// ---- the table of 8.6.5, one row at a time --------------------------------------

func TestWSProtocolTable(t *testing.T) {
	t.Run("connection_init is acknowledged", func(t *testing.T) {
		e := wsMount(t)
		c := e.connect()
		if got := c.s.Subprotocol(); got != wsProtocol {
			t.Errorf("subprotocol %q", got)
		}
		c.send(`{"type":"connection_init"}`)
		c.want(`{"type":"connection_ack"}`)
	})

	t.Run("connection_init with a payload and no OnConnect", func(t *testing.T) {
		e := wsMount(t)
		c := e.connect()
		c.send(`{"type":"connection_init","payload":{"token":"abc"}}`)
		c.want(`{"type":"connection_ack"}`)
	})

	t.Run("OnConnect sees the payload and its ack is the payload of connection_ack", func(t *testing.T) {
		var got map[string]any
		var agent string
		e := wsMount(t, OnConnect(func(_ context.Context, conn fastapi.HTTPConnection, payload map[string]any) (map[string]any, error) {
			got = payload
			agent, _ = conn.Headers().Get("x-agent")
			return map[string]any{"hello": "client"}, nil
		}))
		c := e.connect(fastapitest.Header("x-agent", "tester"))
		c.send(`{"type":"connection_init","payload":{"token":"abc","n":1,"nested":{"a":[1,2]}}}`)
		c.want(`{"type":"connection_ack","payload":{"hello":"client"}}`)
		if fmt.Sprint(got) != "map[n:1 nested:map[a:[1 2]] token:abc]" {
			t.Errorf("payload = %v", got)
		}
		if agent != "tester" {
			t.Errorf("header seen by OnConnect = %q", agent)
		}
	})

	t.Run("OnConnect error closes with 4403 Forbidden", func(t *testing.T) {
		e := wsMount(t, OnConnect(func(context.Context, fastapi.HTTPConnection, map[string]any) (map[string]any, error) {
			return nil, errors.New("no")
		}))
		c := e.connect()
		c.send(`{"type":"connection_init"}`)
		c.wantClose(4403, "Forbidden")
	})

	t.Run("no connection_init in time closes with 4408", func(t *testing.T) {
		e := wsMount(t, ConnectionInitTimeout(50*time.Millisecond))
		c := e.connect()
		c.wantClose(4408, "Connection initialisation timeout")
	})

	t.Run("a ping before connection_init does not extend the time", func(t *testing.T) {
		e := wsMount(t, ConnectionInitTimeout(80*time.Millisecond))
		c := e.connect()
		c.send(`{"type":"ping"}`)
		c.want(`{"type":"pong"}`)
		c.wantClose(4408, "Connection initialisation timeout")
	})

	t.Run("the init timeout is off after the ack", func(t *testing.T) {
		e := wsMount(t, ConnectionInitTimeout(50*time.Millisecond))
		c := e.ready()
		time.Sleep(120 * time.Millisecond)
		c.send(`{"type":"ping"}`)
		c.want(`{"type":"pong"}`)
	})

	t.Run("a second connection_init closes with 4429", func(t *testing.T) {
		e := wsMount(t)
		c := e.ready()
		c.send(`{"type":"connection_init"}`)
		c.wantClose(4429, "Too many initialisation requests")
	})

	t.Run("subscribe before the ack closes with 4401", func(t *testing.T) {
		e := wsMount(t)
		c := e.connect()
		c.send(subscribe("1", "{ hello }"))
		c.wantClose(4401, "Unauthorized")
	})

	t.Run("a subscribe with a used id closes with 4409", func(t *testing.T) {
		e := wsMount(t)
		c := e.ready()
		c.send(subscribe("a", `subscription { controlled(name: "x") }`))
		waitFor(t, "the subscription", func() bool { return e.ctl.started.Load() == 1 })
		c.send(subscribe("a", "{ hello }"))
		c.wantClose(4409, "Subscriber for a already exists")
	})

	t.Run("a query is one next and complete", func(t *testing.T) {
		e := wsMount(t)
		c := e.ready()
		c.send(subscribe("1", "{ hello }"))
		c.want(`{"id":"1","type":"next","payload":{"data":{"hello":"hi"}}}`)
		c.want(`{"id":"1","type":"complete"}`)
	})

	t.Run("a mutation runs over the WebSocket", func(t *testing.T) {
		e := wsMount(t)
		c := e.ready()
		c.send(`{"id":"m","type":"subscribe","payload":{"query":"mutation($n: String!) { setName(name: $n) }","variables":{"n":"Ann"}}}`)
		c.want(`{"id":"m","type":"next","payload":{"data":{"setName":"Ann"}}}`)
		c.want(`{"id":"m","type":"complete"}`)
	})

	t.Run("operationName selects the operation", func(t *testing.T) {
		e := wsMount(t)
		c := e.ready()
		c.send(`{"id":"1","type":"subscribe","payload":{"query":"query A { hello } query B { conn }","operationName":"A"}}`)
		c.want(`{"id":"1","type":"next","payload":{"data":{"hello":"hi"}}}`)
		c.want(`{"id":"1","type":"complete"}`)
	})

	t.Run("a subscription is one next for each event and complete", func(t *testing.T) {
		e := wsMount(t)
		c := e.ready()
		c.send(subscribe("s", "subscription { count(to: 3) }"))
		c.want(`{"id":"s","type":"next","payload":{"data":{"count":1}}}`)
		c.want(`{"id":"s","type":"next","payload":{"data":{"count":2}}}`)
		c.want(`{"id":"s","type":"next","payload":{"data":{"count":3}}}`)
		c.want(`{"id":"s","type":"complete"}`)
	})

	t.Run("an id can be used again after complete", func(t *testing.T) {
		e := wsMount(t)
		c := e.ready()
		for range 20 {
			c.send(subscribe("same", "{ hello }"))
			c.want(`{"id":"same","type":"next","payload":{"data":{"hello":"hi"}}}`)
			c.want(`{"id":"same","type":"complete"}`)
		}
	})

	t.Run("a request error is an error message and nothing after it", func(t *testing.T) {
		e := wsMount(t)
		c := e.ready()
		c.send(subscribe("1", "subscription {"))
		got := c.recv()
		if !strings.HasPrefix(got, `{"id":"1","type":"error","payload":[{"message":"Expected Name, found <EOF>"`) {
			t.Fatalf("message = %s", got)
		}
		c.send(`{"type":"ping"}`)
		c.want(`{"type":"pong"}`) // nothing was queued between: no complete
	})

	t.Run("an unknown field is an error message", func(t *testing.T) {
		e := wsMount(t)
		c := e.ready()
		c.send(subscribe("1", "{ nope }"))
		got := c.recv()
		if !strings.Contains(got, `"type":"error"`) || !strings.Contains(got, `Cannot query field \"nope\"`) {
			t.Fatalf("message = %s", got)
		}
	})

	t.Run("an error of the subscribe function is an error message", func(t *testing.T) {
		e := wsMount(t)
		c := e.ready()
		c.send(subscribe("1", "subscription { nostart }"))
		c.want(`{"id":"1","type":"error","payload":[{"message":"cannot subscribe","locations":[{"line":1,"column":16}],"path":["nostart"],"extensions":{"code":"FORBIDDEN"}}]}`)
		c.send(`{"type":"ping"}`)
		c.want(`{"type":"pong"}`)
	})

	t.Run("a failing source ends with an error message and no complete", func(t *testing.T) {
		e := wsMount(t)
		c := e.ready()
		c.send(subscribe("f", "subscription { failing }"))
		c.want(`{"id":"f","type":"next","payload":{"data":{"failing":1}}}`)
		c.want(`{"id":"f","type":"error","payload":[{"message":"Internal Server Error","locations":[{"line":1,"column":16}],"path":["failing"],"extensions":{"code":"INTERNAL_SERVER_ERROR"}}]}`)
		c.send(`{"type":"ping"}`)
		c.want(`{"type":"pong"}`)
	})

	t.Run("complete from the client stops the operation and nothing more is sent", func(t *testing.T) {
		e := wsMount(t)
		c := e.ready()
		c.send(subscribe("x", `subscription { controlled(name: "x") }`))
		waitFor(t, "the subscription", func() bool { return e.ctl.started.Load() == 1 })
		e.ctl.gate("x") <- 1
		c.want(`{"id":"x","type":"next","payload":{"data":{"controlled":"x:1"}}}`)
		c.send(`{"id":"x","type":"complete"}`)
		waitFor(t, "the source to stop", func() bool { return e.ctl.stopped.Load() == 1 })
		c.send(`{"type":"ping"}`)
		c.want(`{"type":"pong"}`) // no complete for x, no more next
		// The id is free again.
		c.send(subscribe("x", "{ hello }"))
		c.want(`{"id":"x","type":"next","payload":{"data":{"hello":"hi"}}}`)
		c.want(`{"id":"x","type":"complete"}`)
	})

	t.Run("complete of an unknown or finished id is ignored", func(t *testing.T) {
		e := wsMount(t)
		c := e.ready()
		c.send(`{"id":"nope","type":"complete"}`)
		c.send(subscribe("1", "{ hello }"))
		c.want(`{"id":"1","type":"next","payload":{"data":{"hello":"hi"}}}`)
		c.want(`{"id":"1","type":"complete"}`)
		c.send(`{"id":"1","type":"complete"}`)
		c.send(`{"type":"ping"}`)
		c.want(`{"type":"pong"}`)
	})

	t.Run("ping is answered with pong and no payload", func(t *testing.T) {
		e := wsMount(t)
		c := e.ready()
		c.send(`{"type":"ping","payload":{"a":1}}`)
		c.want(`{"type":"pong"}`)
	})

	t.Run("pong is ignored", func(t *testing.T) {
		e := wsMount(t)
		c := e.ready()
		c.send(`{"type":"pong"}`)
		c.send(`{"type":"pong","payload":{}}`)
		c.send(`{"type":"ping"}`)
		c.want(`{"type":"pong"}`)
	})

	t.Run("the subprotocol is required: 4406", func(t *testing.T) {
		e := wsMount(t)
		c := &wsClient{t: t, s: e.c.WebSocketConnect("/graphql")}
		c.wantClose(4406, "Subprotocol not acceptable")
	})

	t.Run("another subprotocol is refused with 4406", func(t *testing.T) {
		e := wsMount(t)
		c := &wsClient{t: t, s: e.c.WebSocketConnect("/graphql", fastapitest.WebSocketSubprotocols("graphql-ws"))}
		c.wantClose(4406, "Subprotocol not acceptable")
	})

	t.Run("the subprotocol among several is selected", func(t *testing.T) {
		e := wsMount(t)
		s := e.c.WebSocketConnect("/graphql", fastapitest.WebSocketSubprotocols("graphql-ws", wsProtocol))
		if got := s.Subprotocol(); got != wsProtocol {
			t.Errorf("subprotocol %q", got)
		}
	})
}

func TestWSInvalidMessagesCloseWith4400(t *testing.T) {
	for _, tc := range []struct{ name, msg, reason string }{
		{"not JSON", `not json`, invalidMessage},
		{"not an object", `[1,2]`, invalidMessage},
		{"null", `null`, invalidMessage},
		{"no type", `{"id":"1"}`, invalidMessage},
		{"type not a string", `{"type":5}`, invalidMessage},
		{"empty type", `{"type":""}`, invalidMessage},
		{"unknown type", `{"type":"hello"}`, invalidMessage},
		{"subscribe without id", `{"type":"subscribe","payload":{"query":"{ hello }"}}`, invalidMessage},
		{"subscribe with an empty id", `{"id":"","type":"subscribe","payload":{"query":"{ hello }"}}`, invalidMessage},
		{"subscribe with a number id", `{"id":1,"type":"subscribe","payload":{"query":"{ hello }"}}`, invalidMessage},
		{"subscribe without payload", `{"id":"1","type":"subscribe"}`, invalidMessage},
		{"subscribe with a payload that is not an object", `{"id":"1","type":"subscribe","payload":"x"}`, invalidMessage},
		{"subscribe without a query", `{"id":"1","type":"subscribe","payload":{}}`, invalidMessage},
		{"subscribe with a query that is not a string", `{"id":"1","type":"subscribe","payload":{"query":1}}`, invalidMessage},
		{"subscribe with variables that are not an object", `{"id":"1","type":"subscribe","payload":{"query":"{ hello }","variables":[]}}`, invalidMessage},
		{"subscribe with an operationName that is not a string", `{"id":"1","type":"subscribe","payload":{"query":"{ hello }","operationName":1}}`, invalidMessage},
		{"subscribe with extensions that are not an object", `{"id":"1","type":"subscribe","payload":{"query":"{ hello }","extensions":1}}`, invalidMessage},
		{"complete without id", `{"type":"complete"}`, invalidMessage},
		{"ping with a payload that is not an object", `{"type":"ping","payload":1}`, invalidMessage},
		{"connection_ack from a client", `{"type":"connection_ack"}`, "Unexpected message of type connection_ack received"},
		{"next from a client", `{"id":"1","type":"next","payload":{}}`, "Unexpected message of type next received"},
		{"error from a client", `{"id":"1","type":"error","payload":[]}`, "Unexpected message of type error received"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := wsMount(t)
			c := e.ready()
			c.send(tc.msg)
			c.wantClose(4400, tc.reason)
		})
	}

	t.Run("an invalid message before connection_init is 4400, not 4401", func(t *testing.T) {
		e := wsMount(t)
		c := e.connect()
		c.send(`{"id":"1","type":"subscribe"}`)
		c.wantClose(4400, invalidMessage)
	})

	t.Run("a binary message is read as text", func(t *testing.T) {
		e := wsMount(t)
		c := e.connect()
		c.s.SendBytes([]byte(`{"type":"connection_init"}`))
		c.want(`{"type":"connection_ack"}`)
	})
}

func TestWSCloseReasonFitsAFrame(t *testing.T) {
	long := strings.Repeat("é", 100) // 200 bytes
	got := closeReasonOf(long)
	if len(got) > maxCloseReason || !strings.HasPrefix(long, got) || got == "" {
		t.Errorf("reason of %d bytes", len(got))
	}
	e := wsMount(t)
	c := e.ready()
	id := strings.Repeat("i", 300)
	c.send(subscribe(id, `subscription { controlled(name: "x") }`))
	waitFor(t, "the subscription", func() bool { return e.ctl.started.Load() == 1 })
	c.send(subscribe(id, "{ hello }"))
	ce := c.s.ReceiveClose()
	if ce.Code != 4409 || len(ce.Reason) > maxCloseReason || !strings.HasPrefix(ce.Reason, "Subscriber for iii") {
		t.Errorf("close = %d %q", ce.Code, ce.Reason)
	}
}

// ---- operations at the same time ------------------------------------------------

func TestWSOperationsRunConcurrently(t *testing.T) {
	e := wsMount(t)
	c := e.ready()
	c.send(subscribe("a", `subscription { controlled(name: "a") }`))
	c.send(subscribe("b", `subscription { controlled(name: "b") }`))
	waitFor(t, "both subscriptions", func() bool { return e.ctl.started.Load() == 2 })
	// b first, then a: neither waits for the other.
	e.ctl.gate("b") <- 1
	c.want(`{"id":"b","type":"next","payload":{"data":{"controlled":"b:1"}}}`)
	e.ctl.gate("a") <- 1
	c.want(`{"id":"a","type":"next","payload":{"data":{"controlled":"a:1"}}}`)
	// A query completes while both are open.
	c.send(subscribe("q", "{ hello }"))
	c.want(`{"id":"q","type":"next","payload":{"data":{"hello":"hi"}}}`)
	c.want(`{"id":"q","type":"complete"}`)
	// Complete one: the other goes on.
	c.send(`{"id":"a","type":"complete"}`)
	waitFor(t, "a to stop", func() bool { return e.ctl.stopped.Load() == 1 })
	e.ctl.gate("b") <- 2
	c.want(`{"id":"b","type":"next","payload":{"data":{"controlled":"b:2"}}}`)
}

func TestWSManyConcurrentOperations(t *testing.T) {
	e := wsMount(t)
	c := e.ready()
	const n = 25
	for i := range n {
		c.send(subscribe(fmt.Sprint("op", i), "subscription { count(to: 3) }"))
	}
	seen := map[string]int{}
	completes := 0
	for completes < n {
		var m struct {
			ID   string `json:"id"`
			Type string `json:"type"`
		}
		c.s.ReceiveJSON(&m)
		switch m.Type {
		case "next":
			seen[m.ID]++
		case "complete":
			completes++
			if seen[m.ID] != 3 {
				t.Errorf("%s completed after %d events", m.ID, seen[m.ID])
			}
		default:
			t.Fatalf("message %+v", m)
		}
	}
}

func TestWSMaxOperationsPerConnection(t *testing.T) {
	e := wsMount(t, MaxOperationsPerConnection(2))
	c := e.ready()
	c.send(subscribe("a", `subscription { controlled(name: "a") }`))
	c.send(subscribe("b", `subscription { controlled(name: "b") }`))
	waitFor(t, "both subscriptions", func() bool { return e.ctl.started.Load() == 2 })
	c.send(subscribe("c", "{ hello }"))
	c.want(`{"id":"c","type":"error","payload":[{"message":"Too many operations on this connection (the maximum is 2)","extensions":{"code":"TOO_MANY_OPERATIONS"}}]}`)
	// The connection is fine, and there is room again after a complete.
	c.send(`{"id":"a","type":"complete"}`)
	c.send(subscribe("c", "{ hello }"))
	c.want(`{"id":"c","type":"next","payload":{"data":{"hello":"hi"}}}`)
	c.want(`{"id":"c","type":"complete"}`)
}

// ---- the end of the connection --------------------------------------------------

func TestWSDisconnectEndsEveryOperation(t *testing.T) {
	e := wsMount(t)
	c := e.ready()
	c.send(subscribe("a", `subscription { controlled(name: "a") }`))
	c.send(subscribe("b", `subscription { controlled(name: "b") }`))
	c.send(subscribe("h", "subscription { heldConn }"))
	waitFor(t, "the subscriptions", func() bool { return e.ctl.started.Load() == 3 })
	c.s.Close()
	waitFor(t, "every source to stop", func() bool { return e.ctl.stopped.Load() == 3 })
	waitFor(t, "the cleanup", func() bool { return e.ev.all() == "open1,close1" })
}

func TestWSSubscriptionDependencyCleanup(t *testing.T) {
	e := wsMount(t)
	c := e.ready()
	c.send(subscribe("w", "subscription { withConn }"))
	c.want(`{"id":"w","type":"next","payload":{"data":{"withConn":1}}}`)
	c.want(`{"id":"w","type":"next","payload":{"data":{"withConn":1}}}`)
	c.want(`{"id":"w","type":"complete"}`)
	waitFor(t, "the cleanup", func() bool { return e.ev.all() == "open1,close1" })
	// Each operation has its own session: a second one opens a second connection.
	c.send(subscribe("w2", "subscription { withConn }"))
	c.want(`{"id":"w2","type":"next","payload":{"data":{"withConn":2}}}`)
	c.want(`{"id":"w2","type":"next","payload":{"data":{"withConn":2}}}`)
	c.want(`{"id":"w2","type":"complete"}`)
	waitFor(t, "the second cleanup", func() bool { return e.ev.all() == "open1,close1,open2,close2" })
}

func TestWSQueryDependencyCleanup(t *testing.T) {
	e := wsMount(t)
	c := e.ready()
	c.send(subscribe("q", "{ conn }"))
	c.want(`{"id":"q","type":"next","payload":{"data":{"conn":1}}}`)
	c.want(`{"id":"q","type":"complete"}`)
	waitFor(t, "the cleanup", func() bool { return e.ev.all() == "open1,close1" })
}

func TestWSCleanupRunsAfterAClientComplete(t *testing.T) {
	e := wsMount(t)
	c := e.ready()
	c.send(subscribe("h", "subscription { heldConn }"))
	waitFor(t, "the subscription", func() bool { return e.ctl.started.Load() == 1 })
	waitFor(t, "the connection", func() bool { return e.ev.all() == "open1" })
	c.send(`{"id":"h","type":"complete"}`)
	waitFor(t, "the cleanup", func() bool { return e.ev.all() == "open1,close1" })
	c.send(`{"type":"ping"}`)
	c.want(`{"type":"pong"}`)
}

func TestWSCleanupRunsWhenTheSourcePanics(t *testing.T) {
	e := wsMount(t)
	c := e.ready()
	c.send(subscribe("p", "subscription { withConnPanics }"))
	c.want(`{"id":"p","type":"next","payload":{"data":{"withConnPanics":1}}}`)
	got := c.recv()
	if !strings.HasPrefix(got, `{"id":"p","type":"error","payload":[{"message":"Internal Server Error"`) {
		t.Fatalf("message = %s", got)
	}
	waitFor(t, "the cleanup", func() bool { return e.ev.all() == "open1,close1" })
}

func TestWSCleanupRunsWhenThePresenterPanics(t *testing.T) {
	// A panic in the transport's own code (here the error presenter, which runs outside the
	// resolvers) must not leave the session open (D-098).
	e := wsMount(t, WithErrorPresenter(func(_ context.Context, err error) *Error {
		if strings.Contains(err.Error(), "the source panicked") {
			panic("the presenter panicked")
		}
		return nil
	}))
	c := e.ready()
	c.send(subscribe("p", "subscription { withConnPanics }"))
	c.want(`{"id":"p","type":"next","payload":{"data":{"withConnPanics":1}}}`)
	waitFor(t, "the cleanup", func() bool { return e.ev.all() == "open1,close1" })
	// The panic ends the connection: it is raised again by the handler.
	_, _, err := c.s.Receive()
	var ce *fastapitest.WebSocketCloseError
	if !errors.As(err, &ce) {
		t.Errorf("Receive = %v, want the connection to be closed", err)
	}
}

// ---- context of the operations --------------------------------------------------

func TestWSInitPayloadReachesTheOperations(t *testing.T) {
	e := wsMount(t)
	c := e.connect()
	c.send(`{"type":"connection_init","payload":{"token":"secret"}}`)
	c.want(`{"type":"connection_ack"}`)
	c.send(subscribe("t", "subscription { token }"))
	c.want(`{"id":"t","type":"next","payload":{"data":{"token":"secret"}}}`)
	c.want(`{"id":"t","type":"complete"}`)
}

func TestWSInitPayloadIsNilWithoutOne(t *testing.T) {
	e := wsMount(t)
	c := e.ready()
	c.send(subscribe("t", "subscription { token }"))
	c.want(`{"id":"t","type":"next","payload":{"data":{"token":""}}}`)
	c.want(`{"id":"t","type":"complete"}`)
	if InitPayloadFromContext(context.Background()) != nil {
		t.Errorf("a context without a payload gave one")
	}
}

func TestWSHandshakeHeadersAreInputs(t *testing.T) {
	e := wsMount(t)
	c := e.connect(fastapitest.Header("x-agent", "curl"))
	c.send(`{"type":"connection_init"}`)
	c.want(`{"type":"connection_ack"}`)
	c.send(subscribe("h", "subscription { headers }"))
	c.want(`{"id":"h","type":"next","payload":{"data":{"headers":"curl"}}}`)
	c.want(`{"id":"h","type":"complete"}`)
}

// A subscription whose events have resolvers with a DataLoader: each event batches its
// own keys (the scheduler of an event is its own).
func TestWSEachEventBatchesItsLoads(t *testing.T) {
	e := wsMount(t)
	c := e.ready()
	c.send(subscribe("b", "subscription { books { id title } }"))
	c.want(`{"id":"b","type":"next","payload":{"data":{"books":[{"id":1,"title":"book1"},{"id":2,"title":"book2"},{"id":3,"title":"book3"}]}}}`)
	c.want(`{"id":"b","type":"next","payload":{"data":{"books":[{"id":11,"title":"book11"},{"id":12,"title":"book12"},{"id":13,"title":"book13"}]}}}`)
	c.want(`{"id":"b","type":"complete"}`)
	e.ctl.mu.Lock()
	defer e.ctl.mu.Unlock()
	if len(e.ctl.loads) != 2 {
		t.Fatalf("batches = %v, want one for each event", e.ctl.loads)
	}
	for i, b := range e.ctl.loads {
		if len(b) != 3 {
			t.Errorf("batch %d = %v, want the 3 keys of its event", i, b)
		}
	}
}

// ---- back pressure --------------------------------------------------------------

func TestWSSlowClientSlowsTheSource(t *testing.T) {
	e := wsMount(t)
	c := e.ready()
	c.send(subscribe("fast", "subscription { count(to: 1000000) }"))
	time.Sleep(200 * time.Millisecond) // the test never reads
	n := e.ctl.yielded.Load()
	// The in-memory client buffers 1024 messages for the test before it stops reading; the
	// server adds the queue of 16 and the hand-over places (about 20). A million would mean
	// that nothing slows the source down.
	if n < 1 || n > 1024+100 {
		t.Errorf("the source made %d events for a client that reads nothing, want about 1024+16", n)
	}
	c.s.Close()
	waitFor(t, "the source to stop", func() bool { return e.ctl.stopped.Load() == 1 })
}

// ---- options and routes ---------------------------------------------------------

func TestWSTransportOff(t *testing.T) {
	e := wsMount(t, WebSocketTransport(false))
	_, err := e.c.TryWebSocketConnect("/graphql", fastapitest.WebSocketSubprotocols(wsProtocol))
	if err == nil {
		t.Fatal("the WebSocket handshake was accepted although the transport is off")
	}
}

func TestWSRouteIsNotInOpenAPI(t *testing.T) {
	e := wsMount(t)
	r := e.c.Get("/openapi.json")
	if r.StatusCode != 200 {
		t.Fatalf("status %d", r.StatusCode)
	}
	body := r.Text()
	if strings.Contains(body, "handle_websocket") || strings.Contains(body, "websocket") {
		t.Errorf("the WebSocket route is in the OpenAPI document: %s", body)
	}
}

func TestWSRouterWithPrefix(t *testing.T) {
	streamLeakCheck(t)
	leakCheck(t)
	app := fastapi.New()
	s := NewSchema()
	Query(s, "hello", func(context.Context, struct{}) (string, error) { return "hi", nil })
	app.IncludeRouter(NewRouter(s), fastapi.Prefix("/api/graphql"))
	c := fastapitest.New(t, app)
	ws := c.WebSocketConnect("/api/graphql", fastapitest.WebSocketSubprotocols(wsProtocol))
	cl := &wsClient{t: t, s: ws}
	cl.send(`{"type":"connection_init"}`)
	cl.want(`{"type":"connection_ack"}`)
	cl.send(subscribe("1", "{ hello }"))
	cl.want(`{"id":"1","type":"next","payload":{"data":{"hello":"hi"}}}`)
	cl.want(`{"id":"1","type":"complete"}`)
}

func TestWSMessageIsNeverSplit(t *testing.T) {
	// Many events in a row arrive whole and in order.
	e := wsMount(t)
	c := e.ready()
	c.send(subscribe("s", "subscription { count(to: 200) }"))
	for i := 1; i <= 200; i++ {
		c.want(fmt.Sprintf(`{"id":"s","type":"next","payload":{"data":{"count":%d}}}`, i))
	}
	c.want(`{"id":"s","type":"complete"}`)
}

// The server shuts the connection down (uvicorn: 1012 on shutdown): the operations are
// cancelled and their sessions end.
func TestWSServerShutdownEndsTheOperations(t *testing.T) {
	var conn atomic.Pointer[fastapi.WebSocket]
	e := wsMount(t, OnConnect(func(_ context.Context, c fastapi.HTTPConnection, _ map[string]any) (map[string]any, error) {
		conn.Store(c.(*fastapi.WebSocket))
		return nil, nil
	}))
	c := e.ready()
	c.send(subscribe("h", "subscription { heldConn }"))
	c.send(subscribe("a", `subscription { controlled(name: "a") }`))
	waitFor(t, "the subscriptions", func() bool { return e.ctl.started.Load() == 2 })
	waitFor(t, "the connection", func() bool { return e.ev.all() == "open1" })
	go func() { _ = conn.Load().Shutdown(context.Background(), 1012, "Service Restart") }()
	c.wantClose(1012, "Service Restart")
	waitFor(t, "the sources to stop", func() bool { return e.ctl.stopped.Load() == 2 })
	waitFor(t, "the cleanup", func() bool { return e.ev.all() == "open1,close1" })
}

// The function scoped cleanups of an operation run before its result is sent, the request
// scoped ones after complete (docs/design/graphql.md 8.5.4).
func TestWSFunctionScopeCleanupRunsBeforeTheResult(t *testing.T) {
	e := wsMount(t)
	c := e.ready()
	c.send(subscribe("q", "{ fconn }"))
	c.want(`{"id":"q","type":"next","payload":{"data":{"fconn":7}}}`)
	if got := e.ev.all(); got != "fclose" {
		t.Errorf("events when the result arrived: %q, want the function scoped cleanup already run", got)
	}
	c.want(`{"id":"q","type":"complete"}`)
	// A subscription: the cleanup is at the end of the stream, before complete.
	c.send(subscribe("s", "subscription { fconnSub }"))
	c.want(`{"id":"s","type":"next","payload":{"data":{"fconnSub":7}}}`)
	c.want(`{"id":"s","type":"complete"}`)
	if got := e.ev.all(); got != "fclose,fclose" {
		t.Errorf("events when complete arrived: %q", got)
	}
}

func TestWSFunctionCleanupErrorReplacesTheResult(t *testing.T) {
	e := wsMount(t)
	e.ctl.failCleanup.Store(true)
	c := e.ready()
	// A query: an error message in place of next, and no complete.
	c.send(subscribe("q", "{ fconn }"))
	c.want(`{"id":"q","type":"error","payload":[{"message":"Internal Server Error","extensions":{"code":"INTERNAL_SERVER_ERROR"}}]}`)
	// A subscription: the events, then the error in place of complete.
	c.send(subscribe("s", "subscription { fconnSub }"))
	c.want(`{"id":"s","type":"next","payload":{"data":{"fconnSub":7}}}`)
	c.want(`{"id":"s","type":"error","payload":[{"message":"Internal Server Error","extensions":{"code":"INTERNAL_SERVER_ERROR"}}]}`)
	c.send(`{"type":"ping"}`)
	c.want(`{"type":"pong"}`)
}

// A callback that panics ends the connection without leaving the writer or the
// operations behind (the panic goes to the server error layer).
func TestWSOnConnectPanicLeavesNothingBehind(t *testing.T) {
	e := wsMount(t, OnConnect(func(context.Context, fastapi.HTTPConnection, map[string]any) (map[string]any, error) {
		panic("the callback panicked")
	}))
	c := e.connect()
	c.send(`{"type":"connection_init"}`)
	_, _, err := c.s.Receive()
	var ce *fastapitest.WebSocketCloseError
	if !errors.As(err, &ce) {
		t.Errorf("Receive = %v, want the connection to be closed", err)
	}
}
