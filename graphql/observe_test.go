package graphql

// Tests of what a mounted schema tells the RequestObserver of the request
// (P10-10, docs/design/graphql.md 8.6.10): an operation span, the steps of a compilation,
// the resolvers when FieldSpans is on, the validation errors and the exceptions.

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// obsRecorder is a RequestObserver that records the calls.
type obsRecorder struct {
	mu   sync.Mutex
	ops  []string // "op <name> <function>"
	ends []string // "end <name> err=<err>"
	val  []int    // the numbers of errors of the validation failures
	exc  []error
	ctxs []context.Context
}

func (o *obsRecorder) add(l *[]string, s string) {
	o.mu.Lock()
	*l = append(*l, s)
	o.mu.Unlock()
}

func (o *obsRecorder) Operation(ctx context.Context, op fastapi.TelemetryOperation, function string) (context.Context, func(error)) {
	o.add(&o.ops, "op "+string(op)+" "+function)
	return ctx, func(err error) { o.add(&o.ends, "end "+string(op)+" err="+errText(err)) }
}
func (o *obsRecorder) RouteSelected(string, bool) {}
func (o *obsRecorder) ValidationFailed(_ context.Context, err error) {
	var rve *fastapi.RequestValidationError
	if errors.As(err, &rve) {
		o.mu.Lock()
		o.val = append(o.val, len(rve.Errors()))
		o.mu.Unlock()
	}
}
func (o *obsRecorder) Exception(_ context.Context, err error, _ []byte) {
	o.mu.Lock()
	o.exc = append(o.exc, err)
	o.mu.Unlock()
}
func (o *obsRecorder) Data() *fastapi.TelemetryData { return nil }

func errText(err error) string {
	if err == nil {
		return "nil"
	}
	return err.Error()
}

// obsExt is an observer that also implements TraceObserver.
type obsExt struct {
	obsRecorder
	docs   []string
	spans  []string // "operation <type> <name> failure=<err>" when ended
	fields []string // "field <coordinate> <path> failure=<err>"
}

var _ TraceObserver = (*obsExt)(nil)

func (o *obsExt) GraphQLOperation(ctx context.Context, document string) (context.Context, func(string, string, error)) {
	o.mu.Lock()
	o.docs = append(o.docs, document)
	o.mu.Unlock()
	return ctx, func(typ, name string, failure error) {
		o.add(&o.spans, "operation "+typ+" "+name+" failure="+errText(failure))
	}
}

func (o *obsExt) GraphQLField(ctx context.Context, coordinate, parentType, field, returnType, path string) (context.Context, func(error)) {
	return ctx, func(failure error) {
		o.add(&o.fields, "field "+coordinate+" "+parentType+"."+field+":"+returnType+" "+path+" failure="+errText(failure))
	}
}

// observedApp serves app with obs as the observer of every request.
type observedApp struct {
	*fastapi.App
	obs fastapi.RequestObserver
}

func (a observedApp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.App.ServeHTTP(w, fastapi.ObserveRequest(r, a.obs))
}

func obsMount(t *testing.T, obs fastapi.RequestObserver, opts ...MountOption) *fastapitest.Client {
	t.Helper()
	leakCheck(t)
	app := fastapi.New()
	s := traceSchema()
	Mount(app, "/graphql", s, opts...)
	return fastapitest.New(t, observedApp{app, obs}, fastapitest.RaiseServerExceptions(false))
}

func gqlPost(c *fastapitest.Client, body string) *fastapitest.Response {
	return c.Post("/graphql", fastapitest.Body([]byte(body), "application/json"))
}

func (o *obsRecorder) opsText() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return strings.Join(o.ops, "|")
}

func TestObserverPlainGetsOperationAndPhases(t *testing.T) {
	o := &obsRecorder{}
	c := obsMount(t, o)
	if r := gqlPost(c, `{"query":"query Hello { hello }"}`); r.StatusCode != 200 {
		t.Fatalf("%d %s", r.StatusCode, r.Text())
	}
	got := o.opsText()
	// The route's own operations (dependencies, endpoint, serialization) come first and
	// the operation of the query is inside the endpoint.
	for _, want := range []string{"op graphql ", "op graphql.parse ", "op graphql.validate "} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	before := len(o.ops)
	gqlPost(c, `{"query":"query Hello { hello }"}`) // cached: no parse, no validate
	after := strings.Join(o.ops[before:], "|")
	if strings.Contains(after, "graphql.parse") || strings.Contains(after, "graphql.validate") || !strings.Contains(after, "op graphql ") {
		t.Errorf("second request: %s", after)
	}
}

func TestObserverExtensionOperationEnd(t *testing.T) {
	o := &obsExt{}
	c := obsMount(t, o)
	gqlPost(c, `{"query":"query Hello { hello }"}`)
	gqlPost(c, `{"query":"mutation { poke }"}`)
	if len(o.docs) != 2 || o.docs[0] != "query Hello { hello }" {
		t.Fatalf("documents: %q", o.docs)
	}
	if got := strings.Join(o.spans, "|"); got != "operation query Hello failure=nil|operation mutation  failure=nil" {
		t.Fatalf("spans: %s", got)
	}
	// With the extension the generic "graphql" operation is not used.
	if strings.Contains(o.opsText(), "op graphql ") {
		t.Fatalf("both: %s", o.opsText())
	}
	if len(o.exc) != 0 || len(o.val) != 0 {
		t.Fatalf("exceptions %v validation %v", o.exc, o.val)
	}
}

func TestObserverErrorsAreClassified(t *testing.T) {
	o := &obsExt{}
	c := obsMount(t, o)

	// An error that nobody answered is an exception and fails the operation.
	gqlPost(c, `{"query":"{ boom }"}`)
	if len(o.exc) != 1 || o.exc[0].Error() != "secret detail" {
		t.Fatalf("exceptions: %v", o.exc)
	}
	if got := o.spans[len(o.spans)-1]; got != "operation query  failure=secret detail" {
		t.Fatalf("span: %s", got)
	}

	// A graphql.Error is an answer: neither an exception nor a failure.
	gqlPost(c, `{"query":"{ known }"}`)
	if len(o.exc) != 1 {
		t.Fatalf("exceptions: %v", o.exc)
	}
	if got := o.spans[len(o.spans)-1]; got != "operation query  failure=nil" {
		t.Fatalf("span: %s", got)
	}
}

func TestObserverRequestAndArgumentValidation(t *testing.T) {
	o := &obsExt{}
	c := obsMount(t, o)

	// A syntax error, an unknown field and a missing variable are request errors: one
	// validation failure each, and the operation does not fail.
	gqlPost(c, `{"query":"{ hello"}`)
	gqlPost(c, `{"query":"{ nope }"}`)
	gqlPost(c, `{"query":"query V($n: Int!) { echo(n: $n) }"}`)
	if len(o.val) != 3 {
		t.Fatalf("validation failures: %v", o.val)
	}
	for _, s := range o.spans {
		if !strings.HasSuffix(s, "failure=nil") {
			t.Fatalf("a request error failed the operation: %v", o.spans)
		}
	}
	if len(o.exc) != 0 {
		t.Fatalf("exceptions: %v", o.exc)
	}
	// The variables of the request are not in what the observer was told.
	for _, d := range o.docs {
		if strings.Contains(d, "secret") {
			t.Fatalf("document: %s", d)
		}
	}
}

func TestObserverFieldSpansAreOptIn(t *testing.T) {
	o := &obsExt{}
	c := obsMount(t, o)
	gqlPost(c, `{"query":"{ hello }"}`)
	if len(o.fields) != 0 {
		t.Fatalf("field spans by default: %v", o.fields)
	}

	o = &obsExt{}
	c = obsMount(t, o, FieldSpans(true))
	gqlPost(c, `{"query":"{ hello plain { id upper } boom known }"}`)
	got := strings.Join(o.fields, "\n")
	for _, want := range []string{
		"field Query.hello Query.hello:String! hello failure=nil",
		"field Query.plain Query.plain:traceRow! plain failure=nil",
		"field traceRow.upper traceRow.upper:String! plain.upper failure=nil",
		"field Query.boom Query.boom:String boom failure=secret detail",
		"field Query.known Query.known:String known failure=nil", // an answer is not a failure
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "traceRow.id") {
		t.Errorf("a span for a struct field:\n%s", got)
	}
}

// A schema with a list: the path of a resolver below a list element has the index.
func TestObserverFieldPathHasListIndexes(t *testing.T) {
	o := &obsExt{}
	leakCheck(t)
	app := fastapi.New()
	s := NewSchema()
	Query(s, "rows", func(context.Context, struct{}) ([]traceRow, error) {
		return []traceRow{{Name: "a"}, {Name: "b"}}, nil
	})
	Field[traceRow](s, "upper", func(_ context.Context, r *traceRow, _ struct{}) (string, error) { return strings.ToUpper(r.Name), nil })
	Mount(app, "/graphql", s, FieldSpans(true))
	c := fastapitest.New(t, observedApp{app, o})
	gqlPost(c, `{"query":"{ rows { upper } }"}`)
	got := strings.Join(o.fields, "\n")
	for _, want := range []string{" rows.0.upper ", " rows.1.upper "} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}

func TestObserverSubscriptionOverSSEIsOneOperation(t *testing.T) {
	o := &obsExt{}
	c := obsMount(t, o)
	r := c.Post("/graphql", fastapitest.Body([]byte(`{"query":"subscription Count { count(to: 3) }"}`), "application/json"), fastapitest.Header("Accept", "text/event-stream"))
	if r.StatusCode != 200 || strings.Count(r.Text(), "event: next") != 3 {
		t.Fatalf("%d %s", r.StatusCode, r.Text())
	}
	if got := strings.Join(o.spans, "|"); got != "operation subscription Count failure=nil" {
		t.Fatalf("spans: %s", got)
	}
}

func TestObserverBatchHasAnOperationEach(t *testing.T) {
	o := &obsExt{}
	c := obsMount(t, o, Batching(5))
	r := gqlPost(c, `[{"query":"query A { hello }"},{"query":"query B { hello }"},{"query":"{ nope }"}]`)
	if r.StatusCode != 200 {
		t.Fatalf("%d %s", r.StatusCode, r.Text())
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.docs) != 3 || len(o.spans) != 3 {
		t.Fatalf("documents %q spans %v", o.docs, o.spans)
	}
	if len(o.val) != 1 {
		t.Fatalf("validation failures: %v", o.val)
	}
}

// Without an observer (an App without Instrumentation) nothing is made for the request.
func TestNoObserverNoTracer(t *testing.T) {
	leakCheck(t)
	app := fastapi.New()
	Mount(app, "/graphql", traceSchema())
	c := fastapitest.New(t, app)
	if r := gqlPost(c, `{"query":"{ hello }"}`); r.StatusCode != 200 || !strings.Contains(r.Text(), `"hello":"hi <nil>"`) {
		t.Fatalf("%d %s", r.StatusCode, r.Text())
	}
}

func TestObserverSubscriptionOverWebSocketIsOneOperation(t *testing.T) {
	o := &obsExt{}
	leakCheck(t)
	app := fastapi.New()
	Mount(app, "/graphql", traceSchema())
	cl := fastapitest.New(t, observedApp{app, o})
	c := &wsClient{t: t, s: cl.WebSocketConnect("/graphql", fastapitest.WebSocketSubprotocols(wsProtocol))}
	c.send(`{"type":"connection_init"}`)
	c.want(`{"type":"connection_ack"}`)
	c.send(subscribe("s", "subscription Count { count(to: 2) }"))
	c.want(`{"id":"s","type":"next","payload":{"data":{"count":1}}}`)
	c.want(`{"id":"s","type":"next","payload":{"data":{"count":2}}}`)
	c.want(`{"id":"s","type":"complete"}`)
	c.send(subscribe("q", "query Hello { hello }"))
	c.want(`{"id":"q","type":"next","payload":{"data":{"hello":"hi <nil>"}}}`)
	c.want(`{"id":"q","type":"complete"}`)
	waitFor(t, "the spans", func() bool {
		o.mu.Lock()
		defer o.mu.Unlock()
		return len(o.spans) == 2
	})
	o.mu.Lock()
	defer o.mu.Unlock()
	if got := strings.Join(o.spans, "|"); got != "operation subscription Count failure=nil|operation query Hello failure=nil" {
		t.Fatalf("spans: %s", got)
	}
}
