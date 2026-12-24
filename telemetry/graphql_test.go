package telemetry_test

import (
	"context"
	"errors"
	"iter"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/graphql"
	"github.com/shibuiwilliam/fastapi-go/telemetry"
)

// The GraphQL operations of an observed App: an operation span below the endpoint span of
// the route, named like the GraphQL semantic conventions ("{graphql.operation.type}
// {graphql.operation.name}", docs/design/telemetry.md section 4).

type gqlUser struct {
	Name string `json:"name"`
	Age  int    `json:"age"`
}

func gqlSchema() *graphql.Schema {
	s := graphql.NewSchema()
	graphql.Query(s, "user", func(context.Context, struct{}) (gqlUser, error) { return gqlUser{"Patrick", 100}, nil })
	graphql.Field[gqlUser](s, "shout", func(_ context.Context, u *gqlUser, _ struct{}) (string, error) {
		return strings.ToUpper(u.Name), nil
	})
	graphql.Query(s, "hello", func(_ context.Context, in struct {
		Name string `arg:"name" default:"world"`
	}) (string, error) {
		return "hello " + in.Name, nil
	})
	graphql.Query(s, "boom", func(context.Context, struct{}) (*string, error) { return nil, errors.New("database is down") })
	graphql.Query(s, "known", func(context.Context, struct{}) (*string, error) {
		return nil, &graphql.Error{Message: "not allowed", Extensions: map[string]any{"code": "FORBIDDEN"}}
	})
	graphql.Query(s, "positive", func(_ context.Context, in struct {
		N int `arg:"n" gt:"0"`
	}) (int, error) {
		return in.N, nil
	})
	graphql.Mutation(s, "poke", func(context.Context, struct{}) (string, error) { return "poked", nil })
	graphql.Subscription(s, "count", func(_ context.Context, in struct {
		To int `arg:"to"`
	}) (iter.Seq2[int, error], error) {
		return func(yield func(int, error) bool) {
			for i := 1; i <= in.To; i++ {
				if !yield(i, nil) {
					return
				}
			}
		}, nil
	})
	return s
}

func gqlApp(h *harness, mount []graphql.MountOption, opts ...telemetry.Option) *fastapi.App {
	app := h.app(opts...)
	graphql.Mount(app, "/graphql", gqlSchema(), mount...)
	return app
}

func gqlDo(t testing.TB, app *fastapi.App, body string, hdr ...string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptestPost("/graphql", body)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := serve(app, req)
	if rec.Code != 200 {
		t.Fatalf("POST /graphql = %d %s", rec.Code, rec.Body)
	}
	return rec
}

func spanByName(t testing.TB, h *harness, name string) tracetest.SpanStub {
	t.Helper()
	var found []tracetest.SpanStub
	for _, s := range h.finished() {
		if s.Name == name {
			found = append(found, s)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%d spans named %q in %v", len(found), name, spanNames(h.finished()))
	}
	return found[0]
}

func TestGraphQLOperationSpan(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	app := gqlApp(h, nil)
	gqlDo(t, app, `{"query":"query GetUser { user { name } }"}`)

	op := spanByName(t, h, "query GetUser")
	endpoint := spanByName(t, h, "fastapi.endpoint")
	if op.Parent.SpanID() != endpoint.SpanContext.SpanID() {
		t.Errorf("the operation is not below the endpoint span (parent %s)", op.Parent.SpanID())
	}
	if op.SpanKind != trace.SpanKindInternal {
		t.Errorf("kind = %v", op.SpanKind)
	}
	a := attrMap(op.Attributes)
	if a["graphql.operation.type"] != "query" || a["graphql.operation.name"] != "GetUser" || len(a) != 2 {
		t.Errorf("attributes = %v", a)
	}
	if op.Status.Code != codes.Unset {
		t.Errorf("status = %v", op.Status)
	}
	// The compilation of a document that was not in the cache: two spans below the operation.
	for _, name := range []string{"fastapi.graphql.parse", "fastapi.graphql.validate"} {
		s := spanByName(t, h, name)
		if s.Parent.SpanID() != op.SpanContext.SpanID() {
			t.Errorf("%s is not below the operation", name)
		}
		if _, ok := attrMap(s.Attributes)["code.function.name"]; ok {
			t.Errorf("%s has a code.function.name: %v", name, s.Attributes)
		}
	}
	// The server span is the one of the HTTP request.
	if h.server(t).Name != "POST /graphql" {
		t.Errorf("server span = %s", h.server(t).Name)
	}

	// The same document again: it is in the cache, so there is no compilation to see.
	h.spans.Reset()
	gqlDo(t, app, `{"query":"query GetUser { user { name } }"}`)
	if names := spanNames(h.finished()); slices.Contains(names, "fastapi.graphql.parse") || !slices.Contains(names, "query GetUser") {
		t.Errorf("spans of the second request: %v", names)
	}
}

func TestGraphQLAnonymousOperationAndMutation(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	app := gqlApp(h, nil)
	gqlDo(t, app, `{"query":"{ user { name } }"}`)
	gqlDo(t, app, `{"query":"mutation { poke }"}`)
	q, m := spanByName(t, h, "query"), spanByName(t, h, "mutation")
	if a := attrMap(q.Attributes); a["graphql.operation.type"] != "query" || len(a) != 1 {
		t.Errorf("query attributes = %v", a)
	}
	if a := attrMap(m.Attributes); a["graphql.operation.type"] != "mutation" || len(a) != 1 {
		t.Errorf("mutation attributes = %v", a)
	}
}

func TestGraphQLDocumentIsNotExportedUnlessAsked(t *testing.T) {
	t.Parallel()
	body := `{"query":"query Login($password: String!) { hello(name: $password) }","variables":{"password":"hunter2"}}`

	h := newHarness(t)
	gqlDo(t, gqlApp(h, nil), body)
	for _, s := range h.finished() {
		for _, kv := range s.Attributes {
			if strings.Contains(kv.Value.String(), "hunter2") || kv.Key == "graphql.document" {
				t.Fatalf("%s exports %s=%s", s.Name, kv.Key, kv.Value.String())
			}
		}
	}

	h = newHarness(t)
	gqlDo(t, gqlApp(h, nil, telemetry.GraphQLDocument(true)), body)
	a := attrMap(spanByName(t, h, "query Login").Attributes)
	if a["graphql.document"] != "query Login($password: String!) { hello(name: $password) }" {
		t.Errorf("document = %v", a["graphql.document"])
	}
	for _, s := range h.finished() { // the variables are never exported
		for _, kv := range s.Attributes {
			if strings.Contains(kv.Value.String(), "hunter2") {
				t.Fatalf("%s exports %s=%s", s.Name, kv.Key, kv.Value.String())
			}
		}
	}
	for _, r := range h.logs.all() {
		for _, v := range recordAttrs(r) {
			if s, ok := v.(string); ok && strings.Contains(s, "hunter2") {
				t.Fatalf("a log carries a variable: %v", recordAttrs(r))
			}
		}
	}
}

func TestGraphQLResolverFailureMarksTheOperation(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	app := gqlApp(h, nil)
	rec := gqlDo(t, app, `{"query":"query Q { boom }"}`)
	if !strings.Contains(rec.Body.String(), `"errors"`) {
		t.Fatalf("body: %s", rec.Body)
	}
	op := spanByName(t, h, "query Q")
	if op.Status.Code != codes.Error {
		t.Fatalf("status = %v", op.Status)
	}
	if a := attrMap(op.Attributes); a["error.type"] != "errors.errorString" {
		t.Errorf("attributes = %v", a)
	}
	// The error that nothing answered is logged once with the exception, like the 500 of
	// a route. The HTTP request itself answered 200, but its server span is marked like the
	// one of a request that had an unhandled exception (the Exception of the observer).
	logs := h.logs.byEvent("http.server.request.exception")
	if len(logs) != 1 || recordAttrs(logs[0])["exception.message"] != "database is down" {
		t.Fatalf("exception logs: %v", h.logs.all())
	}
	if s := h.server(t); s.Status.Code != codes.Error || attrMap(s.Attributes)["http.response.status_code"] != int64(200) {
		t.Errorf("server span = %v %v", s.Status, s.Attributes)
	}
}

func TestGraphQLAnsweredErrorsAreNotFailures(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	app := gqlApp(h, nil)
	gqlDo(t, app, `{"query":"query Q { known }"}`)
	if op := spanByName(t, h, "query Q"); op.Status.Code != codes.Unset {
		t.Errorf("status = %v", op.Status)
	}
	if n := len(h.logs.all()); n != 0 {
		t.Errorf("logs: %v", h.logs.all())
	}
}

func TestGraphQLValidationFailures(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"syntax":    `{"query":"{ hello"}`,
		"unknown":   `{"query":"{ nope }"}`,
		"variable":  `{"query":"query V($n: Int!) { positive(n: $n) }"}`,
		"argument":  `{"query":"{ positive(n: -1) }"}`,
		"operation": `{"query":"query A { hello }","operationName":"B"}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			gqlDo(t, gqlApp(h, nil), body)
			logs := h.logs.byEvent("fastapi.validation.failed")
			if len(logs) != 1 {
				t.Fatalf("validation logs: %v", h.logs.all())
			}
			attrs := recordAttrs(logs[0])
			if attrs["fastapi.validation.error_count"] != int64(1) || attrs["http.route"] != "/graphql" {
				t.Fatalf("attributes = %v", attrs)
			}
			// The client's mistake is not a failure of the operation.
			for _, s := range h.finished() {
				if s.Status.Code == codes.Error {
					t.Errorf("%s is an error: %v", s.Name, s.Status)
				}
			}
		})
	}
}

func TestGraphQLRequestThatFailsBeforeAnOperationIsSelected(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	gqlDo(t, gqlApp(h, nil), `{"query":"{ hello"}`)
	op := spanByName(t, h, "graphql")
	if len(attrMap(op.Attributes)) != 0 {
		t.Errorf("attributes = %v", op.Attributes)
	}
}

func TestGraphQLFieldSpans(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	app := gqlApp(h, []graphql.MountOption{graphql.TraceFields(true)})
	gqlDo(t, app, `{"query":"query Q { hello user { name shout } boom known }"}`)

	op := spanByName(t, h, "query Q")
	user := spanByName(t, h, "Query.user")
	if user.Parent.SpanID() != op.SpanContext.SpanID() || user.SpanKind != trace.SpanKindInternal {
		t.Errorf("Query.user: parent %s kind %v", user.Parent.SpanID(), user.SpanKind)
	}
	a := attrMap(user.Attributes)
	if a["graphql.field.coordinate"] != "Query.user" || a["graphql.field.name"] != "user" || a["graphql.field.type"] != "gqlUser!" || a["graphql.field.path"] != "user" {
		t.Errorf("attributes = %v", a)
	}
	shout := spanByName(t, h, "gqlUser.shout")
	if a := attrMap(shout.Attributes); a["graphql.field.path"] != "user.shout" {
		t.Errorf("shout attributes = %v", a)
	}
	if st := spanByName(t, h, "Query.boom").Status; st.Code != codes.Error {
		t.Errorf("boom status = %v", st)
	}
	if st := spanByName(t, h, "Query.known").Status; st.Code != codes.Unset {
		t.Errorf("known status = %v", st)
	}
	// A field that reads a struct member runs no code, so it has no span.
	for _, n := range spanNames(h.finished()) {
		if n == "gqlUser.name" {
			t.Errorf("a span for a struct field")
		}
	}
	if op.Status.Code != codes.Error { // the failure of boom
		t.Errorf("operation status = %v", op.Status)
	}
}

func TestGraphQLFieldSpansAreOffByDefault(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	gqlDo(t, gqlApp(h, nil), `{"query":"{ hello user { shout } }"}`)
	for _, n := range spanNames(h.finished()) {
		if strings.HasPrefix(n, "Query.") || strings.Contains(n, ".shout") {
			t.Errorf("field span %q without TraceFields", n)
		}
	}
}

func TestGraphQLSubscriptionIsOneSpan(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	app := gqlApp(h, nil)
	rec := gqlDo(t, app, `{"query":"subscription Count { count(to: 3) }"}`, "Accept", "text/event-stream")
	if strings.Count(rec.Body.String(), "event: next") != 3 {
		t.Fatalf("body: %s", rec.Body)
	}
	var n int
	for _, s := range h.finished() {
		if s.Name == "subscription Count" {
			n++
			if attrMap(s.Attributes)["graphql.operation.type"] != "subscription" {
				t.Errorf("attributes = %v", s.Attributes)
			}
		}
	}
	if n != 1 {
		t.Fatalf("%d subscription spans in %v", n, spanNames(h.finished()))
	}
}

func TestGraphQLBatchHasASpanForEachOperation(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	app := gqlApp(h, []graphql.MountOption{graphql.Batching(3)})
	gqlDo(t, app, `[{"query":"query A { hello }"},{"query":"query B { hello }"}]`)
	spanByName(t, h, "query A")
	spanByName(t, h, "query B")
}

func TestGraphQLSpansFollowTheOptions(t *testing.T) {
	t.Parallel()
	for name, opt := range map[string]telemetry.Option{
		"operation spans off": telemetry.OperationSpans(false),
		"tracing off":         telemetry.Tracing(false),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			gqlDo(t, gqlApp(h, []graphql.MountOption{graphql.TraceFields(true)}, opt), `{"query":"query Q { hello }"}`)
			for _, n := range spanNames(h.finished()) {
				if n == "query Q" || n == "Query.hello" || strings.HasPrefix(n, "fastapi.graphql") {
					t.Errorf("span %q", n)
				}
			}
		})
	}

	// Excluded requests are not observed: there is nothing for GraphQL to report to.
	h := newHarness(t)
	app := gqlApp(h, []graphql.MountOption{graphql.TraceFields(true)}, telemetry.Exclude(func(*http.Request) bool { return true }))
	gqlDo(t, app, `{"query":"query Q { hello }"}`)
	if n := len(h.finished()); n != 0 {
		t.Errorf("spans of an excluded request: %v", spanNames(h.finished()))
	}
}
