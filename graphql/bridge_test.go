package graphql

// Tests of the DI and validation integration (P10-05, docs/design/graphql.md 8.5).
//
// The resolvers of a schema are the entries of a core ExtInputs; the tests drive
// the bridge the way Mount (P10-08) will: a route that has the ExtInputs attached
// reads the GraphQL request and calls bridge.execute with the connection that the
// route got. The providers, Override, cleanups, lifespan dependencies and
// max_concurrency are the REST ones.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
	"github.com/shibuiwilliam/fastapi-go/graphql/internal/exec"
	"github.com/shibuiwilliam/fastapi-go/security"
)

type (
	gqUser  string
	gqToken string
	gqDB    struct{ id int }
	gqTx    struct{ id int }
	gqItem  struct {
		ID    int    `json:"id"`
		Name  string `json:"name"`
		Owner string `json:"owner"`
	}
)

type gqEvents struct {
	mu sync.Mutex
	l  []string
}

func (e *gqEvents) add(s string) {
	e.mu.Lock()
	e.l = append(e.l, s)
	e.mu.Unlock()
}

func (e *gqEvents) all() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return strings.Join(e.l, ",")
}

type gqItemIn struct {
	ItemID int    `path:"item_id" ge:"1"`
	User   gqUser `depends:""`
}

func gqGetItem(_ context.Context, in gqItemIn) (*gqItem, error) {
	return &gqItem{ID: in.ItemID, Name: "n", Owner: string(in.User)}, nil
}

// gqEnv is an app with a database that is opened once per operation and closed by a
// cleanup, a transaction with a function scoped cleanup, and a user that depends on
// the database and on a header.
type gqEnv struct {
	t      *testing.T
	app    *fastapi.App
	s      *Schema
	b      *bridge
	ev     *gqEvents
	opened atomic.Int32
	users  atomic.Int32
}

func newGQEnv(t *testing.T, opts ...fastapi.AppOption) *gqEnv {
	t.Helper()
	leakCheck(t)
	e := &gqEnv{t: t, app: fastapi.New(opts...), s: NewSchema(), ev: &gqEvents{}}
	fastapi.ProvideWithCleanup(e.app, func(context.Context, struct{}) (*gqDB, fastapi.Cleanup, error) {
		id := int(e.opened.Add(1))
		e.ev.add(fmt.Sprintf("open%d", id))
		return &gqDB{id}, func(_ context.Context, err error) error {
			e.ev.add(fmt.Sprintf("close%d(%v)", id, err))
			return nil
		}, nil
	})
	fastapi.ProvideWithCleanup(e.app, func(_ context.Context, in struct {
		DB *gqDB `depends:""`
	}) (*gqTx, fastapi.Cleanup, error) {
		e.ev.add(fmt.Sprintf("tx%d", in.DB.id))
		return &gqTx{in.DB.id}, func(context.Context, error) error {
			e.ev.add(fmt.Sprintf("endtx%d", in.DB.id))
			return nil
		}, nil
	}, fastapi.ProvideScope(fastapi.ScopeFunction))
	fastapi.Provide(e.app, func(_ context.Context, in struct {
		DB   *gqDB  `depends:""`
		Name string `header:"x-user"`
	}) (gqUser, error) {
		e.users.Add(1)
		return gqUser(fmt.Sprintf("%s#%d", in.Name, in.DB.id)), nil
	})
	Query(e.s, "item", gqGetItem)
	Query(e.s, "me", func(_ context.Context, in struct {
		U gqUser `depends:""`
	}) (string, error) {
		return string(in.U), nil
	})
	return e
}

type gqReq struct {
	Conn  fastapi.HTTPConnection
	Query string  `query:"query"`
	Vars  *string `query:"variables"`
}

func (e *gqEnv) handler(ctx context.Context, in gqReq) (*fastapi.Response, error) {
	var v any
	if in.Vars != nil {
		v = vars(e.t, *in.Vars)
	}
	resp, err := e.b.execute(ctx, in.Conn, exec.Request{Query: in.Query, Variables: v})
	if err != nil {
		return nil, err
	}
	return fastapi.NewResponse(200, resp.JSON(), "application/json"), nil
}

// start makes the bridge and the route that serves it.
func (e *gqEnv) start(cfg ...bridgeConfig) *gqEnv {
	e.t.Helper()
	var c bridgeConfig
	if len(cfg) > 0 {
		c = cfg[0]
	}
	e.b = newBridge(e.s, c)
	fastapi.Get(e.app, "/gql", e.handler, e.b.routeOption())
	return e
}

func (e *gqEnv) client(opts ...fastapitest.Option) *fastapitest.Client {
	e.t.Helper()
	return fastapitest.New(e.t, e.app, append([]fastapitest.Option{fastapitest.RaiseServerExceptions(false)}, opts...)...)
}

func do(c *fastapitest.Client, query string, hdr ...string) *fastapitest.Response {
	opts := []fastapitest.RequestOption{fastapitest.Query("query", query)}
	for i := 0; i+1 < len(hdr); i += 2 {
		opts = append(opts, fastapitest.Header(hdr[i], hdr[i+1]))
	}
	return c.Get("/gql", opts...)
}

func TestBridgeResolverUsesRESTDependencies(t *testing.T) {
	e := newGQEnv(t).start()
	c := e.client()
	r := do(c, `{ item(itemId: 3) { id name owner } }`, "x-user", "ann")
	r.AssertStatus(200)
	if want := `{"data":{"item":{"id":3,"name":"n","owner":"ann#1"}}}`; r.Text() != want {
		t.Errorf("body = %s\nwant   %s", r.Text(), want)
	}
	// The database was opened for the operation and closed after it.
	if got, want := e.ev.all(), "open1,close1(<nil>)"; got != want {
		t.Errorf("events = %s, want %s", got, want)
	}
}

func TestBridgeVariables(t *testing.T) {
	e := newGQEnv(t).start()
	c := e.client()
	r := c.Get("/gql", fastapitest.Query("query", `query($i: Int!) { item(itemId: $i) { id } }`),
		fastapitest.Query("variables", `{"i": 7}`), fastapitest.Header("x-user", "ann"))
	if want := `{"data":{"item":{"id":7}}}`; r.Text() != want {
		t.Errorf("body = %s", r.Text())
	}
}

func TestBridgeValidationErrorShape(t *testing.T) {
	e := newGQEnv(t).start()
	c := e.client()
	// docs/design/graphql.md 8.5.5.
	r := do(c, `{ item(itemId: 0) { id } }`, "x-user", "ann")
	want := `{"errors":[{"message":"args.itemId: Input should be greater than or equal to 1","locations":[{"line":1,"column":3}],"path":["item"],"extensions":{"code":"BAD_USER_INPUT","detail":[{"type":"greater_than_equal","loc":["args","itemId"],"msg":"Input should be greater than or equal to 1","input":0,"ctx":{"ge":1}}]}}],"data":{"item":null}}`
	if r.Text() != want {
		t.Errorf("body = %s\nwant   %s", r.Text(), want)
	}
}

// detailOf returns the raw "detail" of the first error of a GraphQL response
// (extensions.detail) and of a REST 422 response.
func gqlDetail(t *testing.T, body string) string {
	t.Helper()
	var r struct {
		Errors []struct {
			Extensions struct {
				Detail json.RawMessage `json:"detail"`
			} `json:"extensions"`
		} `json:"errors"`
	}
	if err := json.Unmarshal([]byte(body), &r); err != nil || len(r.Errors) == 0 {
		t.Fatalf("not a GraphQL error response: %s (%v)", body, err)
	}
	return string(r.Errors[0].Extensions.Detail)
}

func restDetail(t *testing.T, body string) string {
	t.Helper()
	var r struct {
		Detail json.RawMessage `json:"detail"`
	}
	if err := json.Unmarshal([]byte(body), &r); err != nil {
		t.Fatalf("not a REST error response: %s (%v)", body, err)
	}
	return string(r.Detail)
}

func TestBridgeHeaderErrorHasTheShapeOfREST422(t *testing.T) {
	e := newGQEnv(t).start()
	fastapi.Get(e.app, "/items/{item_id}", gqGetItem)
	c := e.client()

	// Both fail on the header x-user of the provider.
	rest := c.Get("/items/1")
	rest.AssertStatus(422)
	gql := do(c, `{ item(itemId: 1) { id } }`)
	gql.AssertStatus(200)
	if g, r := gqlDetail(t, gql.Text()), restDetail(t, rest.Text()); g != r {
		t.Errorf("extensions.detail differs from the 422 detail:\n gql  %s\n rest %s", g, r)
	}
	if !strings.HasPrefix(gql.Text(), `{"errors":[{"message":"header.x-user: Field required"`) {
		t.Errorf("body = %s", gql.Text())
	}
}

func TestBridgeValidationErrorOrderDependenciesFirst(t *testing.T) {
	e := newGQEnv(t).start()
	c := e.client()
	// No header and itemId 0: the dependency's error comes before the argument's,
	// as in a REST 422.
	r := do(c, `{ item(itemId: 0) { id } }`)
	d := gqlDetail(t, r.Text())
	i, j := strings.Index(d, `"header"`), strings.Index(d, `"args"`)
	if i < 0 || j < 0 || i > j {
		t.Errorf("detail = %s", d)
	}
	if !strings.Contains(r.Text(), "(and 1 more errors)") {
		t.Errorf("body = %s", r.Text())
	}
}

func TestBridgeCacheIsPerOperation(t *testing.T) {
	e := newGQEnv(t).start()
	c := e.client()
	r := do(c, `{ a: me b: me c: item(itemId: 1) { owner } }`, "x-user", "ann")
	if want := `{"data":{"a":"ann#1","b":"ann#1","c":{"owner":"ann#1"}}}`; r.Text() != want {
		t.Errorf("body = %s", r.Text())
	}
	if e.users.Load() != 1 || e.opened.Load() != 1 {
		t.Errorf("one operation: users=%d opened=%d, want 1 and 1", e.users.Load(), e.opened.Load())
	}
	r = do(c, `{ a: me b: me }`, "x-user", "bob")
	if want := `{"data":{"a":"bob#2","b":"bob#2"}}`; r.Text() != want {
		t.Errorf("second operation: %s", r.Text())
	}
	if e.users.Load() != 2 || e.opened.Load() != 2 {
		t.Errorf("two operations: users=%d opened=%d, want 2 and 2", e.users.Load(), e.opened.Load())
	}
}

func TestBridgeOverride(t *testing.T) {
	e := newGQEnv(t).start()
	fastapi.OverrideValue(e.app, gqUser("root"))
	c := e.client()
	r := do(c, `{ me }`)
	if want := `{"data":{"me":"root"}}`; r.Text() != want {
		t.Errorf("body = %s", r.Text())
	}
	// Clearing the override takes effect for the next operation.
	fastapi.ClearOverride[gqUser](e.app)
	r = do(c, `{ me }`, "x-user", "ann")
	if want := `{"data":{"me":"ann#1"}}`; r.Text() != want {
		t.Errorf("after ClearOverride: %s", r.Text())
	}
}

// orderWriter records "write" in the log at the first byte of the response.
type orderWriter struct {
	http.ResponseWriter
	ev   *gqEvents
	once sync.Once
}

func (o *orderWriter) WriteHeader(code int) {
	o.once.Do(func() { o.ev.add("write") })
	o.ResponseWriter.WriteHeader(code)
}

func (o *orderWriter) Write(b []byte) (int, error) {
	o.once.Do(func() { o.ev.add("write") })
	return o.ResponseWriter.Write(b)
}

func (e *gqEnv) serve(query string, hdr ...string) *httptest.ResponseRecorder {
	e.t.Helper()
	req := httptest.NewRequest("GET", "/gql?query="+urlQuery(query), nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	e.app.ServeHTTP(&orderWriter{ResponseWriter: rec, ev: e.ev}, req)
	if err := e.app.WaitBackground(context.Background()); err != nil {
		e.t.Fatal(err)
	}
	return rec
}

func urlQuery(s string) string {
	r := strings.NewReplacer("%", "%25", " ", "%20", "{", "%7B", "}", "%7D", "(", "%28", ")", "%29", ":", "%3A", ",", "%2C", "\"", "%22", "$", "%24", "!", "%21")
	return r.Replace(s)
}

// The cleanups of an operation that the route serves run as the route's own: the
// function scoped ones before the response is written, the request scoped ones after
// it (docs/design/graphql.md 8.5.4).
func TestBridgeCleanupOrderOnARoute(t *testing.T) {
	e := newGQEnv(t).start()
	// Resolve the database before the transaction: the transaction depends on it.
	Query(e.s, "tx", func(_ context.Context, in struct {
		Tx *gqTx `depends:""`
	}) (int, error) {
		return in.Tx.id, nil
	})
	rec := e.serve(`{ tx }`)
	if rec.Code != 200 || rec.Body.String() != `{"data":{"tx":1}}` {
		t.Fatalf("response %d %s", rec.Code, rec.Body)
	}
	if got, want := e.ev.all(), "open1,tx1,endtx1,write,close1(<nil>)"; got != want {
		t.Errorf("events = %s, want %s", got, want)
	}
}

// A resolver that panics fails its field; the operation's cleanups still run.
func TestBridgeCleanupAfterPanic(t *testing.T) {
	e := newGQEnv(t).start()
	Query(e.s, "boom", func(_ context.Context, in struct {
		DB *gqDB `depends:""`
	}) (*string, error) {
		panic("kaboom")
	})
	c := e.client()
	r := do(c, `{ boom }`)
	if !strings.Contains(r.Text(), `"message":"Internal Server Error"`) || !strings.Contains(r.Text(), `"data":{"boom":null}`) {
		t.Errorf("body = %s", r.Text())
	}
	if got, want := e.ev.all(), "open1,close1(<nil>)"; got != want {
		t.Errorf("events = %s, want %s", got, want)
	}
}

// http.ErrAbortHandler from a resolver is raised again by the executor; the route
// takes the session over and the cleanups still run.
func TestBridgeCleanupAfterAbort(t *testing.T) {
	e := newGQEnv(t).start()
	Query(e.s, "abort", func(_ context.Context, in struct {
		DB *gqDB `depends:""`
	}) (*string, error) {
		panic(http.ErrAbortHandler)
	})
	func() {
		defer func() { _ = recover() }()
		e.serve(`{ abort }`)
	}()
	_ = e.app.WaitBackground(context.Background())
	if got := e.ev.all(); !strings.Contains(got, "close1(") {
		t.Errorf("the cleanup did not run after the abort: events = %s", got)
	}
}

// An owned session (a subscription, a WebSocket operation) is ended by the caller in
// two steps: the function scoped cleanups, then the request scoped ones.
func TestBridgeOwnedSessionTwoStageEnd(t *testing.T) {
	e := newGQEnv(t)
	Query(e.s, "tx", func(_ context.Context, in struct {
		Tx *gqTx `depends:""`
	}) (int, error) {
		return in.Tx.id, nil
	})
	e.b = newBridge(e.s, bridgeConfig{})
	e.b.attach(e.app)
	if err := e.app.Build(); err != nil {
		t.Fatal(err)
	}
	conn := fastapi.NewRequest(httptest.NewRequest("GET", "/", nil))
	ctx, sess, err := e.b.begin(context.Background(), conn, true)
	if err != nil {
		t.Fatal(err)
	}
	eng, err := e.b.engine()
	if err != nil {
		t.Fatal(err)
	}
	resp := eng.Execute(ctx, exec.Request{Query: `{ tx }`})
	if got := string(resp.JSON()); got != `{"data":{"tx":1}}` {
		t.Fatalf("response %s", got)
	}
	if got := e.ev.all(); got != "open1,tx1" {
		t.Errorf("before the end: %s", got)
	}
	if err := sess.EndFunction(nil); err != nil {
		t.Fatal(err)
	}
	if got := e.ev.all(); got != "open1,tx1,endtx1" {
		t.Errorf("after EndFunction: %s", got)
	}
	e.ev.add("sent")
	sess.End(nil)
	if err := e.app.WaitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, want := e.ev.all(), "open1,tx1,endtx1,sent,close1(<nil>)"; got != want {
		t.Errorf("events = %s, want %s", got, want)
	}
}

func TestBridgeOwnedSessionFinish(t *testing.T) {
	e := newGQEnv(t)
	e.b = newBridge(e.s, bridgeConfig{})
	e.b.attach(e.app)
	conn := fastapi.NewRequest(httptest.NewRequest("GET", "/", http.NoBody))
	conn.Header.Set("x-user", "ann")
	ctx, sess, err := e.b.begin(context.Background(), conn, true)
	if err != nil {
		t.Fatal(err)
	}
	eng, _ := e.b.engine()
	if got := string(eng.Execute(ctx, exec.Request{Query: `{ me }`}).JSON()); got != `{"data":{"me":"ann#1"}}` {
		t.Fatalf("response %s", got)
	}
	if err := sess.Finish(nil); err != nil {
		t.Fatal(err)
	}
	if got := e.ev.all(); got != "open1,close1(<nil>)" {
		t.Errorf("events = %s", got)
	}
	// Later calls are ignored.
	if err := sess.Finish(nil); err != nil {
		t.Errorf("second Finish: %v", err)
	}
	sess.End(nil)
}

func TestBridgeLifespanDependency(t *testing.T) {
	e := newGQEnv(t)
	var built atomic.Int32
	type conf struct{ n int32 }
	fastapi.Provide(e.app, func(context.Context, struct{}) (*conf, error) {
		return &conf{built.Add(1)}, nil
	}, fastapi.ProvideScope(fastapi.ScopeLifespan))
	// Only the GraphQL resolver uses it: Startup still starts it.
	Query(e.s, "conf", func(_ context.Context, in struct {
		C *conf `depends:""`
	}) (int, error) {
		return int(in.C.n), nil
	})
	e.start()
	c := e.client() // starts the lifespan
	if built.Load() != 1 {
		t.Fatalf("built after Startup = %d, want 1", built.Load())
	}
	for range 2 {
		if got := do(c, `{ conf }`).Text(); got != `{"data":{"conf":1}}` {
			t.Errorf("body = %s", got)
		}
	}
	if built.Load() != 1 {
		t.Errorf("built = %d after two operations, want 1", built.Load())
	}
}

// A provider with MaxConcurrency runs at most that many at a time across operations.
func TestBridgeMaxConcurrency(t *testing.T) {
	e := newGQEnv(t)
	type slot struct{}
	var cur, peak atomic.Int32
	fastapi.Provide(e.app, func(context.Context, struct{}) (*slot, error) {
		n := cur.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
		cur.Add(-1)
		return &slot{}, nil
	}, fastapi.ProvideMaxConcurrency(1))
	Query(e.s, "slot", func(_ context.Context, in struct {
		S *slot `depends:""`
	}) (bool, error) {
		return in.S != nil, nil
	})
	e.start()
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if rec := e.serve(`{ slot }`); rec.Body.String() != `{"data":{"slot":true}}` {
				t.Errorf("body = %s", rec.Body)
			}
		}()
	}
	wg.Wait()
	if peak.Load() != 1 {
		t.Errorf("peak concurrency = %d, want 1", peak.Load())
	}
}

func TestBridgeConcurrentOperationsAreIndependent(t *testing.T) {
	e := newGQEnv(t).start()
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			name := fmt.Sprintf("u%d", i)
			rec := e.serve(`{ a: me b: me }`, "x-user", name)
			var r struct {
				Data struct{ A, B string }
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil || r.Data.A != r.Data.B || !strings.HasPrefix(r.Data.A, name+"#") {
				t.Errorf("operation %d: %s", i, rec.Body)
			}
		}()
	}
	wg.Wait()
	if e.opened.Load() != 20 || e.users.Load() != 20 {
		t.Errorf("opened=%d users=%d, want 20 each", e.opened.Load(), e.users.Load())
	}
	closed := strings.Count(e.ev.all(), "close")
	if closed != 20 {
		t.Errorf("closed %d databases, want 20", closed)
	}
}

type gqWho struct {
	Conn   fastapi.HTTPConnection
	Scopes fastapi.SecurityScopes
}

func TestBridgeInjectsHTTPConnectionAndSecurityScopes(t *testing.T) {
	e := newGQEnv(t)
	fastapi.Provide(e.app, func(_ context.Context, in gqWho) (gqWho, error) { return in, nil })
	Query(e.s, "who", func(_ context.Context, in struct {
		Conn fastapi.HTTPConnection
		Who  gqWho `security:"read write"`
	}) (string, error) {
		a, _ := in.Conn.Headers().Get("x-who")
		b, _ := in.Who.Conn.Headers().Get("x-who")
		return a + "|" + b + "|" + strings.Join(in.Who.Scopes.Scopes, ","), nil
	})
	e.start()
	r := do(e.client(), `{ who }`, "x-who", "me")
	if want := `{"data":{"who":"me|me|read,write"}}`; r.Text() != want {
		t.Errorf("body = %s", r.Text())
	}
}

func TestBridgeSecurityScheme(t *testing.T) {
	e := newGQEnv(t)
	fastapi.ProvideSecurity[gqToken](e.app, security.OAuth2PasswordBearer[gqToken]{TokenURL: "token"})
	Query(e.s, "secret", func(_ context.Context, in struct {
		T gqToken `security:""`
	}) (*string, error) {
		s := "token=" + string(in.T)
		return &s, nil
	})
	e.start()
	c := e.client()
	// A failing scheme is a field error with the status of the REST response
	// (HTTP stays 200).
	r := do(c, `{ secret }`)
	r.AssertStatus(200)
	want := `{"errors":[{"message":"Not authenticated","locations":[{"line":1,"column":3}],"path":["secret"],"extensions":{"code":"UNAUTHENTICATED","status":401}}],"data":{"secret":null}}`
	if r.Text() != want {
		t.Errorf("body = %s\nwant   %s", r.Text(), want)
	}
	r = do(c, `{ secret }`, "Authorization", "Bearer abc")
	if want := `{"data":{"secret":"token=abc"}}`; r.Text() != want {
		t.Errorf("with a token: %s", r.Text())
	}
}

// A provider's error fails only the fields that use it; they all see the same error.
func TestBridgeProviderErrorFailsFieldsThatUseIt(t *testing.T) {
	e := newGQEnv(t)
	var calls atomic.Int32
	type flaky struct{}
	fastapi.Provide(e.app, func(context.Context, struct{}) (*flaky, error) {
		calls.Add(1)
		return nil, fastapi.NewHTTPException(http.StatusForbidden, "closed")
	})
	Query(e.s, "x", func(_ context.Context, in struct {
		F *flaky `depends:""`
	}) (*string, error) {
		return nil, nil
	})
	Query(e.s, "y", func(_ context.Context, in struct {
		F *flaky `depends:""`
	}) (*string, error) {
		return nil, nil
	})
	e.start()
	r := do(e.client(), `{ x y ok: me }`, "x-user", "ann")
	want := `{"errors":[` +
		`{"message":"closed","locations":[{"line":1,"column":3}],"path":["x"],"extensions":{"code":"FORBIDDEN","status":403}},` +
		`{"message":"closed","locations":[{"line":1,"column":5}],"path":["y"],"extensions":{"code":"FORBIDDEN","status":403}}],` +
		`"data":{"x":null,"y":null,"ok":"ann#1"}}`
	if r.Text() != want {
		t.Errorf("body = %s\nwant   %s", r.Text(), want)
	}
	if calls.Load() != 1 {
		t.Errorf("the provider ran %d times, want 1", calls.Load())
	}
}

func TestBridgeDependenciesOption(t *testing.T) {
	e := newGQEnv(t)
	type guard struct{}
	var ran atomic.Int32
	fastapi.Provide(e.app, func(_ context.Context, in struct {
		Key string `header:"x-key"`
	}) (*guard, error) {
		if in.Key != "ok" {
			return nil, fastapi.NewHTTPException(http.StatusForbidden, "bad key")
		}
		return &guard{}, nil
	})
	Query(e.s, "guarded", func(context.Context, struct{}) (*string, error) {
		ran.Add(1)
		s := "secret"
		return &s, nil
	}, Dependencies(fastapi.Dep[*guard]()))
	e.start()
	c := e.client()
	r := do(c, `{ guarded }`, "x-key", "no")
	if !strings.Contains(r.Text(), `"message":"bad key"`) || !strings.Contains(r.Text(), `"guarded":null`) {
		t.Errorf("rejected: %s", r.Text())
	}
	if ran.Load() != 0 {
		t.Error("the resolver ran although the dependency failed")
	}
	r = do(c, `{ guarded }`, "x-key", "ok")
	if r.Text() != `{"data":{"guarded":"secret"}}` {
		t.Errorf("accepted: %s", r.Text())
	}
	// A missing header of the dependency is a validation error of the field.
	r = do(c, `{ guarded }`)
	if !strings.Contains(r.Text(), `"code":"BAD_USER_INPUT"`) || !strings.Contains(r.Text(), `"loc":["header","x-key"]`) {
		t.Errorf("no header: %s", r.Text())
	}
}

// ---- the mapping of errors ---------------------------------------------------

func TestBridgeErrorMapping(t *testing.T) {
	e := newGQEnv(t)
	fail := func(name string, err error) {
		Query(e.s, name, func(context.Context, struct{}) (*string, error) { return nil, err })
	}
	d404 := fastapi.NewHTTPException(404, "no such item")
	fail("notFound", d404)
	fail("forbidden", &fastapi.HTTPException{StatusCode: 403})
	fail("teapot", fastapi.NewHTTPException(418, "short and stout"))
	fail("unauth", &fastapi.HTTPException{StatusCode: 401, Detail: "login", Headers: map[string]string{"WWW-Authenticate": "Bearer"}})
	fail("structured", &fastapi.HTTPException{StatusCode: 400, Detail: map[string]any{"field": "name"}})
	fail("unprocessable", fastapi.NewHTTPException(422, "bad"))
	fail("wrapped", fmt.Errorf("loading: %w", d404))
	fail("plain", errors.New("boom"))
	fail("custom", &Error{Message: "custom", Extensions: map[string]any{"code": "TEAPOT", "hint": 1}})
	fail("validation", fastapi.NewRequestValidationError(nil, nil))
	fail("canceled", context.Canceled)
	e.start()
	c := e.client()

	tests := []struct{ field, want string }{
		{"notFound", `{"message":"no such item","locations":[{"line":1,"column":3}],"path":["notFound"],"extensions":{"code":"NOT_FOUND","status":404}}`},
		{"wrapped", `{"message":"no such item","locations":[{"line":1,"column":3}],"path":["wrapped"],"extensions":{"code":"NOT_FOUND","status":404}}`},
		{"forbidden", `{"message":"Forbidden","locations":[{"line":1,"column":3}],"path":["forbidden"],"extensions":{"code":"FORBIDDEN","status":403}}`},
		{"teapot", `{"message":"short and stout","locations":[{"line":1,"column":3}],"path":["teapot"],"extensions":{"code":"BAD_REQUEST","status":418}}`},
		{"unauth", `{"message":"login","locations":[{"line":1,"column":3}],"path":["unauth"],"extensions":{"code":"UNAUTHENTICATED","status":401}}`},
		{"structured", `{"message":"Bad Request","locations":[{"line":1,"column":3}],"path":["structured"],"extensions":{"code":"BAD_USER_INPUT","detail":{"field":"name"},"status":400}}`},
		{"unprocessable", `{"message":"bad","locations":[{"line":1,"column":3}],"path":["unprocessable"],"extensions":{"code":"BAD_USER_INPUT","status":422}}`},
		{"custom", `{"message":"custom","locations":[{"line":1,"column":3}],"path":["custom"],"extensions":{"code":"TEAPOT","hint":1}}`},
		{"plain", `{"message":"Internal Server Error","locations":[{"line":1,"column":3}],"path":["plain"],"extensions":{"code":"INTERNAL_SERVER_ERROR"}}`},
		{"canceled", `{"message":"Internal Server Error","locations":[{"line":1,"column":3}],"path":["canceled"],"extensions":{"code":"INTERNAL_SERVER_ERROR"}}`},
	}
	for _, tt := range tests {
		t.Run(tt.field, func(t *testing.T) {
			r := do(c, "{ "+tt.field+" }")
			want := `{"errors":[` + tt.want + `],"data":{"` + tt.field + `":null}}`
			if r.Text() != want {
				t.Errorf("body = %s\nwant   %s", r.Text(), want)
			}
			// Only the unknown error is reported (a 500 in REST).
			wantReported := 0
			if tt.field == "plain" {
				wantReported = 1
			}
			if len(r.ServerErrors) != wantReported {
				t.Errorf("reported %d server errors, want %d: %v", len(r.ServerErrors), wantReported, r.ServerErrors)
			}
		})
	}

	// A validation error that a resolver returns is the field's BAD_USER_INPUT.
	r := do(c, "{ validation }")
	if !strings.Contains(r.Text(), `"code":"BAD_USER_INPUT"`) || !strings.Contains(r.Text(), `"detail":[]`) {
		t.Errorf("validation: %s", r.Text())
	}
}

func TestBridgeServerErrorStatusIsReported(t *testing.T) {
	e := newGQEnv(t)
	Query(e.s, "down", func(context.Context, struct{}) (*string, error) {
		return nil, fastapi.NewHTTPException(503, "maintenance")
	})
	e.start()
	r := do(e.client(), `{ down }`)
	want := `{"errors":[{"message":"maintenance","locations":[{"line":1,"column":3}],"path":["down"],"extensions":{"code":"INTERNAL_SERVER_ERROR","status":503}}],"data":{"down":null}}`
	if r.Text() != want {
		t.Errorf("body = %s", r.Text())
	}
	if len(r.ServerErrors) != 1 {
		t.Errorf("reported %d, want 1", len(r.ServerErrors))
	}
}

func TestBridgeDebugAppShowsUnknownErrors(t *testing.T) {
	e := newGQEnv(t, fastapi.Debug(true))
	Query(e.s, "plain", func(context.Context, struct{}) (*string, error) { return nil, errors.New("boom") })
	e.start()
	r := do(e.client(), `{ plain }`)
	if !strings.Contains(r.Text(), `"message":"boom"`) {
		t.Errorf("a debug app shows the error: %s", r.Text())
	}
}

func TestBridgeMaskErrorsOption(t *testing.T) {
	no := false
	e := newGQEnv(t) // not debug
	Query(e.s, "plain", func(context.Context, struct{}) (*string, error) { return nil, errors.New("boom") })
	e.start(bridgeConfig{maskErrors: &no})
	r := do(e.client(), `{ plain }`)
	if !strings.Contains(r.Text(), `"message":"boom"`) {
		t.Errorf("MaskErrors(false): %s", r.Text())
	}
}

func TestBridgeErrorPresenter(t *testing.T) {
	e := newGQEnv(t)
	Query(e.s, "a", func(context.Context, struct{}) (*string, error) { return nil, fastapi.NewHTTPException(404, "x") })
	Query(e.s, "b", func(context.Context, struct{}) (*string, error) { return nil, errors.New("other") })
	e.start(bridgeConfig{presenter: func(_ context.Context, err error) *Error {
		var he *fastapi.HTTPException
		if errors.As(err, &he) {
			return &Error{Message: "presented", Extensions: map[string]any{"code": "CUSTOM"}}
		}
		return nil // the default mapping
	}})
	c := e.client()
	if r := do(c, `{ a }`); !strings.Contains(r.Text(), `"message":"presented"`) || !strings.Contains(r.Text(), `"code":"CUSTOM"`) {
		t.Errorf("presenter: %s", r.Text())
	}
	if r := do(c, `{ b }`); !strings.Contains(r.Text(), `"message":"Internal Server Error"`) {
		t.Errorf("nil falls back to the default: %s", r.Text())
	}
}

// A required *UploadFile (D-049: REST requires `file` parameters) is a missing
// argument when it is not sent; `optional` makes it optional.
func TestFileArgumentsAreRequiredLikeREST(t *testing.T) {
	s := NewSchema()
	Mutation(s, "upload", func(_ context.Context, in struct {
		Doc  *fastapi.UploadFile `file:"doc"`
		Note *fastapi.UploadFile `file:"note,optional"`
	}) (bool, error) {
		return true, nil
	})
	Query(s, "ok", func(context.Context, struct{}) (bool, error) { return true, nil })
	e := engineOf(t, s)
	got := run(t, e, `mutation { upload }`, "")
	want := `{"errors":[{"message":"args.doc: Field required","locations":[{"line":1,"column":12}],"path":["upload"],"extensions":{"code":"BAD_USER_INPUT","detail":[{"type":"missing","loc":["args","doc"],"msg":"Field required","input":null}]}}],"data":null}`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// ---- Build -------------------------------------------------------------------

func gqNoop(context.Context, struct{}) (bool, error) { return true, nil }

func buildErrors(t *testing.T, app *fastapi.App) []string {
	t.Helper()
	err := app.Build()
	if err == nil {
		return nil
	}
	var be *fastapi.BuildError
	if !errors.As(err, &be) {
		t.Fatalf("Build error is %T, want *fastapi.BuildError: %v", err, err)
	}
	out := make([]string, len(be.Errs))
	for i, e := range be.Errs {
		out[i] = e.Error()
	}
	return out
}

func mustContain(t *testing.T, errs []string, subs ...string) {
	t.Helper()
	all := strings.Join(errs, "\n")
	for _, s := range subs {
		if !strings.Contains(all, s) {
			t.Errorf("the Build errors do not mention %q:\n%s", s, all)
		}
	}
}

func buildEnv(t *testing.T, setup func(app *fastapi.App, s *Schema)) []string {
	t.Helper()
	app := fastapi.New()
	s := NewSchema()
	Query(s, "ok", func(context.Context, struct{}) (bool, error) { return true, nil })
	setup(app, s)
	b := newBridge(s, bridgeConfig{})
	fastapi.Get(app, "/graphql", gqNoop, b.routeOption())
	return buildErrors(t, app)
}

func TestBridgeBuildReportsMissingProvider(t *testing.T) {
	type missing struct{}
	errs := buildEnv(t, func(app *fastapi.App, s *Schema) {
		Query(s, "me", func(_ context.Context, in struct {
			M *missing `depends:""`
		}) (bool, error) {
			return true, nil
		})
	})
	mustContain(t, errs, "graphql field Query.me (GET /graphql)", "no provider for type *graphql.missing")
}

func TestBridgeBuildReportsRequestInjection(t *testing.T) {
	errs := buildEnv(t, func(app *fastapi.App, s *Schema) {
		Query(s, "req", func(_ context.Context, in struct {
			R *fastapi.Request
		}) (bool, error) {
			return true, nil
		})
	})
	mustContain(t, errs, "*fastapi.Request is not available in GraphQL", "fastapi.HTTPConnection")
}

func TestBridgeBuildChecksTheProvidersOfEntries(t *testing.T) {
	type (
		withReq   struct{}
		withQuery struct{}
		withBody  struct{}
		withBG    struct{}
	)
	errs := buildEnv(t, func(app *fastapi.App, s *Schema) {
		fastapi.Provide(app, func(_ context.Context, in struct{ R *fastapi.Request }) (*withReq, error) { return &withReq{}, nil })
		fastapi.Provide(app, func(_ context.Context, in struct {
			Q string `query:"q"`
		}) (*withQuery, error) {
			return &withQuery{}, nil
		})
		fastapi.Provide(app, func(_ context.Context, in struct {
			B string `body:"b"`
		}) (*withBody, error) {
			return &withBody{}, nil
		})
		fastapi.Provide(app, func(_ context.Context, in struct{ T *fastapi.BackgroundTasks }) (*withBG, error) {
			return &withBG{}, nil
		})
		Query(s, "a", func(_ context.Context, in struct {
			P *withReq `depends:""`
		}) (bool, error) {
			return true, nil
		})
		Query(s, "b", func(_ context.Context, in struct {
			P *withQuery `depends:""`
		}) (bool, error) {
			return true, nil
		})
		Query(s, "c", func(_ context.Context, in struct {
			P *withBody `depends:""`
		}) (bool, error) {
			return true, nil
		})
		Query(s, "d", func(_ context.Context, in struct {
			P *withBG `depends:""`
		}) (bool, error) {
			return true, nil
		})
	})
	mustContain(t, errs,
		"graphql field Query.a (GET /graphql)", "*fastapi.Request is not available in GraphQL",
		"graphql field Query.b (GET /graphql)", "query parameter",
		"graphql field Query.c (GET /graphql)", "body",
		"graphql field Query.d (GET /graphql)", "*fastapi.BackgroundTasks is not available in GraphQL",
	)
	if len(errs) < 4 {
		t.Errorf("all four problems are reported at once, got %d: %v", len(errs), errs)
	}
}

func TestBridgeBuildAcceptsHeaderParametersInProviders(t *testing.T) {
	type tenant string
	errs := buildEnv(t, func(app *fastapi.App, s *Schema) {
		fastapi.Provide(app, func(_ context.Context, in struct {
			ID string `header:"x-tenant"`
		}) (tenant, error) {
			return tenant(in.ID), nil
		})
		Query(s, "t", func(_ context.Context, in struct {
			T tenant `depends:""`
		}) (string, error) {
			return string(in.T), nil
		})
	})
	if len(errs) != 0 {
		t.Errorf("Build: %v", errs)
	}
}

func TestBridgeBuildReportsZeroDependency(t *testing.T) {
	errs := buildEnv(t, func(app *fastapi.App, s *Schema) {
		Query(s, "z", func(context.Context, struct{}) (bool, error) { return true, nil }, Dependencies(fastapi.Dependency{}))
	})
	mustContain(t, errs, "graphql field Query.z", "zero Dependency")
}

func TestBridgeBuildReportsCyclesAndScopes(t *testing.T) {
	type (
		a struct{}
		b struct{}
		l struct{}
	)
	errs := buildEnv(t, func(app *fastapi.App, s *Schema) {
		fastapi.Provide(app, func(_ context.Context, in struct {
			B *b `depends:""`
		}) (*a, error) {
			return &a{}, nil
		})
		fastapi.Provide(app, func(_ context.Context, in struct {
			A *a `depends:""`
		}) (*b, error) {
			return &b{}, nil
		})
		// A lifespan dependency may not depend on a request scoped one.
		fastapi.ProvideWithCleanup(app, func(context.Context, struct{}) (*gqDB, fastapi.Cleanup, error) { return &gqDB{}, nil, nil })
		fastapi.Provide(app, func(_ context.Context, in struct {
			DB *gqDB `depends:""`
		}) (*l, error) {
			return &l{}, nil
		}, fastapi.ProvideScope(fastapi.ScopeLifespan))
		Query(s, "cycle", func(_ context.Context, in struct {
			A *a `depends:""`
		}) (bool, error) {
			return true, nil
		})
		Query(s, "scope", func(_ context.Context, in struct {
			L *l `depends:""`
		}) (bool, error) {
			return true, nil
		})
	})
	mustContain(t, errs, "graphql field Query.cycle", "cycle", "graphql field Query.scope")
}

func TestBridgeBuildReportsSchemaAndDependencyErrorsTogether(t *testing.T) {
	type missing struct{}
	app := fastapi.New()
	s := NewSchema() // no Query, only a mutation
	Mutation(s, "m", func(_ context.Context, in struct {
		M *missing `depends:""`
	}) (bool, error) {
		return true, nil
	})
	b := newBridge(s, bridgeConfig{})
	fastapi.Get(app, "/graphql", gqNoop, b.routeOption())
	errs := buildErrors(t, app)
	mustContain(t, errs, "Query", "graphql field Mutation.m (GET /graphql)", "no provider for type")
}

func TestBridgeBuildCombinesWithRouteErrors(t *testing.T) {
	type missing struct{}
	app := fastapi.New()
	s := NewSchema()
	Query(s, "me", func(_ context.Context, in struct {
		M *missing `depends:""`
	}) (bool, error) {
		return true, nil
	})
	b := newBridge(s, bridgeConfig{})
	fastapi.Get(app, "/graphql", gqNoop, b.routeOption())
	fastapi.Get(app, "/rest", func(_ context.Context, in struct {
		M *missing `depends:""`
	}) (bool, error) {
		return true, nil
	}, fastapi.Name("rest"))
	errs := buildErrors(t, app)
	mustContain(t, errs, "graphql field Query.me", "GET /rest")
}

// The ExtInputs may also belong to the App (no route yet): Build checks them.
func TestBridgeAttachChecksTheApp(t *testing.T) {
	type missing struct{}
	app := fastapi.New()
	s := NewSchema()
	Query(s, "me", func(_ context.Context, in struct {
		M *missing `depends:""`
	}) (bool, error) {
		return true, nil
	})
	newBridge(s, bridgeConfig{}).attach(app)
	mustContain(t, buildErrors(t, app), "graphql field Query.me", "no provider for type")
}

func TestBridgeNeedsAnAttachedRoute(t *testing.T) {
	e := newGQEnv(t)
	e.b = newBridge(e.s, bridgeConfig{})
	// Neither a route nor the App has the ExtInputs.
	conn := fastapi.NewRequest(httptest.NewRequest("GET", "/", http.NoBody))
	if _, _, err := e.b.begin(context.Background(), conn, true); err == nil {
		t.Error("begin succeeded without the ExtInputs attached")
	}
}
