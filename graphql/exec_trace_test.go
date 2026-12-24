package graphql

// Tests of the tracing hook of the executor (P10-10, docs/design/graphql.md 8.6.10): the
// engine tells an exec.Tracer, found in the context, about the operation, the compilation
// of a document, the resolvers and the errors. The tracer is what the graphql package
// builds from the RequestObserver of the request (observe.go).

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"strings"
	"sync"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/graphql/internal/exec"
)

// fakeTracer records what the engine tells it, in order.
type fakeTracer struct {
	mu     sync.Mutex
	ev     []string
	fields bool
	failed []error
}

func (f *fakeTracer) add(format string, a ...any) {
	f.mu.Lock()
	f.ev = append(f.ev, fmt.Sprintf(format, a...))
	f.mu.Unlock()
}

func (f *fakeTracer) events() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.ev, "|")
}

type fakeCtxKey struct{}

func (f *fakeTracer) Start(ctx context.Context, document string) context.Context {
	f.add("start %q", document)
	return context.WithValue(ctx, fakeCtxKey{}, "operation")
}

func (f *fakeTracer) Phase(_ context.Context, name string) func() {
	f.add("begin %s", name)
	return func() { f.add("end %s", name) }
}

func (f *fakeTracer) Fields() bool { return f.fields }

func (f *fakeTracer) Field(ctx context.Context, ft exec.FieldTrace) (context.Context, func(error)) {
	f.add("field %s %s %v", ft.Coordinate, ft.ReturnType, ft.Path)
	return context.WithValue(ctx, fakeCtxKey{}, ft.Coordinate), func(err error) { f.add("field-end %s err=%v", ft.Coordinate, err) }
}

func (f *fakeTracer) Failed(_ context.Context, err error) {
	f.mu.Lock()
	f.failed = append(f.failed, err)
	f.mu.Unlock()
	f.add("failed %v", err)
}

func (f *fakeTracer) RequestFailed(_ context.Context, errs []*exec.ResponseError) {
	codes := make([]string, len(errs))
	for i, e := range errs {
		codes[i], _ = e.Extensions["code"].(string)
	}
	f.add("request-failed %s", strings.Join(codes, ","))
}

func (f *fakeTracer) Finish(opType, opName string) { f.add("finish %q %q", opType, opName) }

func traceSchema() *Schema {
	s := NewSchema()
	Query(s, "hello", func(ctx context.Context, in struct{}) (string, error) {
		return "hi " + fmt.Sprint(ctx.Value(fakeCtxKey{})), nil
	})
	Query(s, "echo", func(_ context.Context, in struct {
		N int `arg:"n"`
	}) (int, error) {
		return in.N, nil
	})
	Query(s, "boom", func(context.Context, struct{}) (*string, error) { return nil, errors.New("secret detail") })
	Query(s, "known", func(context.Context, struct{}) (*string, error) {
		return nil, &Error{Message: "not allowed"}
	})
	Query(s, "plain", func(context.Context, struct{}) (traceRow, error) { return traceRow{ID: 7, Name: "x"}, nil })
	Field[traceRow](s, "upper", func(_ context.Context, r *traceRow, _ struct{}) (string, error) { return strings.ToUpper(r.Name), nil })
	Mutation(s, "poke", func(context.Context, struct{}) (string, error) { return "poked", nil })
	Subscription(s, "count", func(_ context.Context, in struct {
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

type traceRow struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

func traced(f *fakeTracer) context.Context { return exec.WithTracer(context.Background(), f) }

func TestTracerOperationAndPhases(t *testing.T) {
	e := engineOf(t, traceSchema())
	f := &fakeTracer{}
	r := e.Execute(traced(f), exec.Request{Query: `query Hello { hello }`})
	if len(r.Errors) > 0 || string(r.Data) != `{"hello":"hi operation"}` {
		t.Fatalf("response: %s %v", r.Data, r.Errors)
	}
	// The first request compiles the document: parse and validate are phases of the
	// operation; the resolver runs with the context that Start returned.
	want := `start "query Hello { hello }"|begin parse|end parse|begin validate|end validate|finish "query" "Hello"`
	if got := f.events(); got != want {
		t.Fatalf("events:\n got %s\nwant %s", got, want)
	}
	// The second one finds the document in the cache: no phases.
	f2 := &fakeTracer{}
	e.Execute(traced(f2), exec.Request{Query: `query Hello { hello }`})
	if got, want := f2.events(), `start "query Hello { hello }"|finish "query" "Hello"`; got != want {
		t.Fatalf("cached events:\n got %s\nwant %s", got, want)
	}
}

func TestTracerAnonymousAndMutation(t *testing.T) {
	e := engineOf(t, traceSchema())
	f := &fakeTracer{}
	e.Execute(traced(f), exec.Request{Query: `mutation { poke }`})
	if got := f.events(); !strings.HasSuffix(got, `finish "mutation" ""`) {
		t.Fatalf("events: %s", got)
	}
}

func TestTracerRequestErrors(t *testing.T) {
	e := engineOf(t, traceSchema())
	cases := []struct {
		name, query, op string
		vars            any
		want            string
	}{
		{"parse", `{ hello`, "", nil, `start "{ hello"|begin parse|end parse|request-failed GRAPHQL_PARSE_FAILED|finish "" ""`},
		{"validate", `{ nope }`, "", nil, `start "{ nope }"|begin parse|end parse|begin validate|end validate|request-failed GRAPHQL_VALIDATION_FAILED|finish "" ""`},
		{"no operation", `query A { hello }`, "B", nil, `start "query A { hello }"|begin parse|end parse|begin validate|end validate|request-failed OPERATION_RESOLUTION_FAILURE|finish "" ""`},
		{"variables", `query V($n: Int!) { echo(n: $n) }`, "", map[string]any{}, `start "query V($n: Int!) { echo(n: $n) }"|begin parse|end parse|begin validate|end validate|request-failed BAD_USER_INPUT|finish "query" "V"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := &fakeTracer{}
			r := e.Execute(traced(f), exec.Request{Query: c.query, OperationName: c.op, Variables: c.vars})
			if r.HasData {
				t.Fatalf("expected a request error: %s", r.Data)
			}
			if got := f.events(); got != c.want {
				t.Fatalf("events:\n got %s\nwant %s", got, c.want)
			}
		})
	}
}

func TestTracerFieldErrors(t *testing.T) {
	e := engineOf(t, traceSchema())
	f := &fakeTracer{}
	r := e.Execute(traced(f), exec.Request{Query: `{ boom known }`})
	if len(r.Errors) != 2 {
		t.Fatalf("errors: %v", r.Errors)
	}
	// Every error of a field is reported with the error the resolver returned, before
	// the executor presents (masks) it.
	if len(f.failed) != 2 {
		t.Fatalf("failed: %v", f.failed)
	}
	var texts []string
	for _, err := range f.failed {
		texts = append(texts, err.Error())
	}
	if got := strings.Join(texts, ","); got != "secret detail,not allowed" && got != "not allowed,secret detail" {
		t.Fatalf("failed errors: %s", got)
	}
}

func TestTracerFieldSpansOnlyForResolversAndOnlyWhenAsked(t *testing.T) {
	e := engineOf(t, traceSchema())
	q := exec.Request{Query: `query Q { hello plain { id upper } }`}

	off := &fakeTracer{}
	e.Execute(traced(off), q)
	if strings.Contains(off.events(), "field ") {
		t.Fatalf("field spans without Fields(): %s", off.events())
	}

	on := &fakeTracer{fields: true}
	r := e.Execute(traced(on), q)
	if len(r.Errors) > 0 {
		t.Fatal(r.Errors)
	}
	got := on.events()
	for _, want := range []string{
		"field Query.hello String! [hello]", "field-end Query.hello err=<nil>",
		"field Query.plain traceRow! [plain]",
		"field traceRow.upper String! [plain upper]", // the resolver of a field of an object
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %s", want, got)
		}
	}
	// The struct fields (id, name) are not resolvers: no span for them.
	if strings.Contains(got, "traceRow.id") {
		t.Fatalf("a span for a struct field: %s", got)
	}
	if n := strings.Count(got, "field-end"); n != 3 {
		t.Fatalf("want 3 resolver spans (hello, plain, upper), got %d: %s", n, got)
	}
	// The resolver runs with the context of its span.
	if string(r.Data) == "" || !strings.Contains(string(r.Data), `"hello":"hi Query.hello"`) {
		t.Fatalf("the resolver did not see its span's context: %s", r.Data)
	}
}

func TestTracerFieldSpanSeesTheError(t *testing.T) {
	e := engineOf(t, traceSchema())
	f := &fakeTracer{fields: true}
	e.Execute(traced(f), exec.Request{Query: `{ boom }`})
	if got := f.events(); !strings.Contains(got, "field-end Query.boom err=secret detail") {
		t.Fatalf("events: %s", got)
	}
}

func TestTracerSubscriptionIsOneOperation(t *testing.T) {
	e := engineOf(t, traceSchema())
	f := &fakeTracer{}
	st, resp := e.Start(traced(f), exec.Request{Query: `subscription Count { count(to: 3) }`})
	if resp != nil {
		t.Fatal(resp.Errors)
	}
	n := 0
	for {
		_, ev := st.Next()
		if ev != exec.EventResult {
			break
		}
		n++
	}
	if n != 3 {
		t.Fatalf("events: %d", n)
	}
	if strings.Contains(f.events(), "finish") {
		t.Fatalf("the operation ended before Close: %s", f.events())
	}
	st.Close()
	st.Close() // idempotent
	if got := f.events(); strings.Count(got, "finish") != 1 || !strings.HasSuffix(got, `finish "subscription" "Count"`) {
		t.Fatalf("events: %s", got)
	}
}

func TestTracerStartOfAQueryAndOfARequestError(t *testing.T) {
	e := engineOf(t, traceSchema())
	f := &fakeTracer{}
	st, resp := e.Start(traced(f), exec.Request{Query: `query A { hello }`})
	if resp != nil {
		t.Fatal(resp.Errors)
	}
	st.Next()
	st.Close()
	if got := f.events(); !strings.HasSuffix(got, `finish "query" "A"`) {
		t.Fatalf("events: %s", got)
	}

	f = &fakeTracer{}
	_, resp = e.Start(traced(f), exec.Request{Query: `{ nope }`})
	if resp == nil {
		t.Fatal("want a request error")
	}
	if got := f.events(); !strings.Contains(got, "request-failed GRAPHQL_VALIDATION_FAILED") || !strings.HasSuffix(got, `finish "" ""`) {
		t.Fatalf("events: %s", got)
	}
}

func TestTracerParallelFieldsAreSafe(t *testing.T) {
	e := engineOf(t, traceSchema())
	f := &fakeTracer{fields: true}
	r := e.Execute(traced(f), exec.Request{Query: `{ a: hello b: hello c: hello d: boom e: known }`})
	if len(r.Errors) != 2 {
		t.Fatalf("errors: %v", r.Errors)
	}
	if n := strings.Count(f.events(), "field-end"); n != 5 {
		t.Fatalf("spans: %d %s", n, f.events())
	}
}

// Without a tracer in the context the engine asks the context once and allocates nothing
// for it.
func TestNoTracerNoExtraAllocations(t *testing.T) {
	ctx := context.Background()
	if n := testing.AllocsPerRun(100, func() { _ = exec.TracerFrom(ctx) }); n != 0 {
		t.Fatalf("TracerFrom allocates %v", n)
	}
}

// The hooks cost an operation without a tracer nothing: the smallest operation made 30
// allocations before P10-10 (BenchmarkExecuteSmall) and makes 28 now: the optimizations
// of the same task (no join for a selection set that runs no user code, no method value for
// a list that is completed in order) saved more than the hooks cost, which is nothing.
func TestExecuteWithoutATracerAllocatesNoMoreThanBefore(t *testing.T) {
	e := engineOf(t, benchSchema(1))
	req := exec.Request{Query: `{ one { id name } }`}
	ctx := context.Background()
	e.Execute(ctx, req) // the document is compiled and cached
	if n := testing.AllocsPerRun(200, func() { e.Execute(ctx, req) }); n > 30 {
		t.Fatalf("Execute allocates %v times, was 30 before the tracing hooks", n)
	}
}
