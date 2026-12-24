package graphql

// Tests of graphql-sse, distinct connections mode (P10-09, docs/design/graphql.md 8.6.6;
// the protocol: graphql-sse PROTOCOL.md).

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"strings"
	"testing"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

const mtSSE = "text/event-stream"

// sseNext is the next event of a result and sseDone the complete event.
func sseNext(js string) string { return "event: next\ndata: " + js + "\n\n" }

const sseDone = "event: complete\ndata: \n\n"

func (e *wsEnv) sseGet(query string, hdr ...string) *fastapitest.Response {
	e.t.Helper()
	return e.get([]string{"query", query}, append([]string{"Accept", mtSSE}, hdr...)...)
}

func (e *wsEnv) ssePost(body string, hdr ...string) *fastapitest.Response {
	e.t.Helper()
	return e.post(body, append([]string{"Accept", mtSSE}, hdr...)...)
}

func TestSSEQueryOverPOST(t *testing.T) {
	e := wsMount(t)
	r := e.ssePost(`{"query":"{ hello }"}`)
	wantBody(t, r, 200, sseNext(`{"data":{"hello":"hi"}}`)+sseDone)
	wantHeader(t, r, "Content-Type", "text/event-stream; charset=utf-8")
	wantHeader(t, r, "Cache-Control", "no-cache")
	wantHeader(t, r, "X-Accel-Buffering", "no")
}

func TestSSEQueryOverGET(t *testing.T) {
	e := wsMount(t)
	r := e.sseGet("{ hello }")
	wantBody(t, r, 200, sseNext(`{"data":{"hello":"hi"}}`)+sseDone)
	wantHeader(t, r, "Content-Type", "text/event-stream; charset=utf-8")
}

func TestSSEMutationOverPOST(t *testing.T) {
	e := wsMount(t)
	r := e.ssePost(`{"query":"mutation($n: String!) { setName(name: $n) }","variables":{"n":"Ann"}}`)
	wantBody(t, r, 200, sseNext(`{"data":{"setName":"Ann"}}`)+sseDone)
}

func TestSSEMutationOverGETIs405(t *testing.T) {
	e := wsMount(t)
	r := e.sseGet(`mutation { setName(name: "x") }`)
	wantBody(t, r, 405, `{"errors":[{"message":"Can only perform a mutation operation from a POST request."}]}`)
	wantHeader(t, r, "Allow", "POST")
}

func TestSSESubscriptionOverGETAndPOST(t *testing.T) {
	e := wsMount(t)
	want := sseNext(`{"data":{"count":1}}`) + sseNext(`{"data":{"count":2}}`) + sseNext(`{"data":{"count":3}}`) + sseDone
	wantBody(t, e.sseGet("subscription { count(to: 3) }"), 200, want)
	wantBody(t, e.ssePost(`{"query":"subscription { count(to: 3) }"}`), 200, want)
}

func TestSSEPrefersEventStreamOverJSON(t *testing.T) {
	e := wsMount(t)
	r := e.get([]string{"query", "{ hello }"}, "Accept", "text/event-stream, application/json;q=0.5")
	wantBody(t, r, 200, sseNext(`{"data":{"hello":"hi"}}`)+sseDone)
	// application/json first, event-stream less liked: JSON.
	r = e.get([]string{"query", "{ hello }"}, "Accept", "application/json, text/event-stream;q=0.5")
	wantBody(t, r, 200, `{"data":{"hello":"hi"}}`)
}

func TestSSERequestErrorIsNextAndComplete(t *testing.T) {
	e := wsMount(t)
	for name, tc := range map[string]struct{ post, want string }{
		"syntax":  {`{"query":"subscription {"}`, `{"errors":[{"message":"Expected Name, found <EOF>","locations":[{"line":1,"column":15}],"extensions":{"code":"GRAPHQL_PARSE_FAILED"}}]}`},
		"unknown": {`{"query":"{ nope }"}`, ``},
		"start":   {`{"query":"subscription { nostart }"}`, `{"errors":[{"message":"cannot subscribe","locations":[{"line":1,"column":16}],"path":["nostart"],"extensions":{"code":"FORBIDDEN"}}]}`},
	} {
		t.Run(name, func(t *testing.T) {
			r := e.ssePost(tc.post)
			if r.StatusCode != 200 {
				t.Fatalf("status %d: a request error must not be a 400 (EventSource would give up); body %s", r.StatusCode, r.Text())
			}
			body := r.Text()
			if !strings.HasPrefix(body, "event: next\ndata: {\"errors\":[") || !strings.HasSuffix(body, "\n\n"+sseDone) {
				t.Fatalf("body = %q", body)
			}
			if tc.want != "" && body != sseNext(tc.want)+sseDone {
				t.Errorf("body = %q\nwant   %q", body, sseNext(tc.want)+sseDone)
			}
			wantHeader(t, r, "Content-Type", "text/event-stream; charset=utf-8")
		})
	}
}

func TestSSESourceFailureIsNextThenComplete(t *testing.T) {
	e := wsMount(t)
	r := e.ssePost(`{"query":"subscription { failing }"}`)
	want := sseNext(`{"data":{"failing":1}}`) +
		sseNext(`{"errors":[{"message":"Internal Server Error","locations":[{"line":1,"column":16}],"path":["failing"],"extensions":{"code":"INTERNAL_SERVER_ERROR"}}]}`) +
		sseDone
	wantBody(t, r, 200, want)
}

func TestSSETheHTTPLevelErrorsStayHTTPErrors(t *testing.T) {
	e := wsMount(t)
	// Not JSON: a 400 before the stream starts.
	r := e.postRaw(`not json`, mtJSON, "Accept", mtSSE)
	wantBody(t, r, 400, `{"errors":[{"message":"Unparsable JSON body"}]}`)
	// A body that is not an object, and a missing query.
	wantBody(t, e.ssePost(`[]`), 400, `{"errors":[{"message":"JSON body must be an object"}]}`)
	wantBody(t, e.ssePost(`{}`), 400, `{"errors":[{"message":"Missing query"}]}`)
	// Unsupported Content-Type.
	r = e.postRaw(`x`, "text/plain", "Accept", mtSSE)
	if r.StatusCode != 415 {
		t.Errorf("status %d, want 415", r.StatusCode)
	}
}

func TestSSEOff(t *testing.T) {
	e := wsMount(t, SSETransport(false))
	r := e.sseGet("{ hello }")
	if r.StatusCode != 406 {
		t.Errorf("status %d, want 406; body %s", r.StatusCode, r.Text())
	}
	// A client that accepts JSON too is answered with JSON.
	r = e.get([]string{"query", "{ hello }"}, "Accept", "text/event-stream, application/json")
	wantBody(t, r, 200, `{"data":{"hello":"hi"}}`)
}

func TestSSEBatchIsRefused(t *testing.T) {
	e := wsMount(t, Batching(5))
	r := e.ssePost(`[{"query":"{ hello }"}]`)
	wantBody(t, r, 400, `{"errors":[{"message":"A batch is not supported over graphql-sse"}]}`)
}

func TestSSEKeepAliveCommentsAreSentWhenIdle(t *testing.T) {
	e := wsMount(t, mountOption(func(c *mountConfig) { c.sseKeepAlive = 15 * time.Millisecond }))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		time.Sleep(120 * time.Millisecond)
		e.ctl.gate("k") <- 1
		time.Sleep(60 * time.Millisecond)
		cancel()
	}()
	r := e.c.Post("/graphql",
		fastapitest.Body([]byte(`{"query":"subscription { controlled(name: \"k\") }"}`), mtJSON),
		fastapitest.Header("Accept", mtSSE), fastapitest.Context(ctx))
	body := r.Text()
	if n := strings.Count(body, ": ping\n\n"); n < 3 {
		t.Errorf("%d keep-alive comments in %q, want several", n, body)
	}
	if !strings.Contains(body, sseNext(`{"data":{"controlled":"k:1"}}`)) {
		t.Errorf("the event is missing in %q", body)
	}
	waitFor(t, "the source to stop", func() bool { return e.ctl.stopped.Load() == 1 })
}

func TestSSEClientDisconnectStopsTheSource(t *testing.T) {
	e := wsMount(t)
	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		waitFor(t, "the subscription", func() bool { return e.ctl.started.Load() == 1 })
		cancel()
	}()
	_ = e.c.Post("/graphql",
		fastapitest.Body([]byte(`{"query":"subscription { heldConn }"}`), mtJSON),
		fastapitest.Header("Accept", mtSSE), fastapitest.Context(ctx))
	waitFor(t, "the source to stop", func() bool { return e.ctl.stopped.Load() == 1 })
	waitFor(t, "the cleanup", func() bool { return e.ev.all() == "open1,close1" })
}

func TestSSEDependencyCleanup(t *testing.T) {
	e := wsMount(t)
	r := e.ssePost(`{"query":"subscription { withConn }"}`)
	wantBody(t, r, 200, sseNext(`{"data":{"withConn":1}}`)+sseNext(`{"data":{"withConn":1}}`)+sseDone)
	waitFor(t, "the cleanup", func() bool { return e.ev.all() == "open1,close1" })
	r = e.ssePost(`{"query":"{ conn }"}`)
	wantBody(t, r, 200, sseNext(`{"data":{"conn":2}}`)+sseDone)
	waitFor(t, "the second cleanup", func() bool { return e.ev.all() == "open1,close1,open2,close2" })
}

func TestSSEHeadersAreInputs(t *testing.T) {
	e := wsMount(t)
	r := e.ssePost(`{"query":"subscription { headers }"}`, "x-agent", "curl")
	wantBody(t, r, 200, sseNext(`{"data":{"headers":"curl"}}`)+sseDone)
}

func TestSSEEachEventBatchesItsLoads(t *testing.T) {
	e := wsMount(t)
	r := e.ssePost(`{"query":"subscription { books { id title } }"}`)
	if r.StatusCode != 200 || strings.Count(r.Text(), "event: next") != 2 || !strings.HasSuffix(r.Text(), sseDone) {
		t.Fatalf("response %d %s", r.StatusCode, r.Text())
	}
	e.ctl.mu.Lock()
	defer e.ctl.mu.Unlock()
	if len(e.ctl.loads) != 2 {
		t.Errorf("batches %v, want one for each event", e.ctl.loads)
	}
}

func TestSSEFunctionCleanupErrorReplacesTheResult(t *testing.T) {
	leakCheck(t)
	streamLeakCheck(t)
	ev := &tpEvents{}
	app := fastapi.New()
	fastapi.ProvideWithCleanup(app, func(context.Context, struct{}) (*tpConn, fastapi.Cleanup, error) {
		return &tpConn{1}, func(context.Context, error) error {
			ev.add("close")
			return errors.New("the cleanup failed")
		}, nil
	}, fastapi.ProvideScope(fastapi.ScopeFunction))
	s := NewSchema()
	Query(s, "conn", func(_ context.Context, in struct {
		C *tpConn `depends:""`
	}) (int, error) {
		return in.C.ID, nil
	})
	Subscription(s, "ticks", func(_ context.Context, in struct {
		C *tpConn `depends:""`
	}) (iter.Seq2[int, error], error) {
		return func(yield func(int, error) bool) { yield(1, nil) }, nil
	})
	Mount(app, "/graphql", s)
	c := fastapitest.New(t, app, fastapitest.RaiseServerExceptions(false))
	for _, q := range []string{"{ conn }", "subscription { ticks }"} {
		r := c.Post("/graphql", fastapitest.Body([]byte(fmt.Sprintf(`{"query":%q}`, q)), mtJSON), fastapitest.Header("Accept", mtSSE))
		body := r.Text()
		// A cleanup that fails turns the result into an error (8.5.4): next with the error
		// and complete; the data of the query is not sent.
		if strings.Contains(body, `"data"`) && strings.HasPrefix(q, "{") {
			t.Errorf("%s: the result was sent although a cleanup failed: %s", q, body)
		}
		if !strings.Contains(body, "the cleanup failed") && !strings.Contains(body, "Internal Server Error") {
			t.Errorf("%s: no error in %s", q, body)
		}
		if !strings.HasSuffix(body, sseDone) {
			t.Errorf("%s: no complete in %s", q, body)
		}
	}
}
