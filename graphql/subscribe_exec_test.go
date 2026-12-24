package graphql

// Tests of the subscription execution path of the executor (P10-09,
// docs/design/graphql.md 8.4.9): Engine.Start, the source stream, one result for
// each event, the ends of a stream and the goroutines.

import (
	"context"
	"errors"
	"iter"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/graphql/internal/exec"
)

func masked(c *exec.Config) { c.MaskErrors = true }

type subItem struct {
	N    int    `json:"n"`
	Name string `json:"name"`
}

type subCtl struct {
	yielded atomic.Int32 // events the source made
	stopped atomic.Bool  // the source returned
	startN  atomic.Int32 // calls of the subscribe function
}

// subSchema has the subscriptions of the tests and a query.
func subSchema(c *subCtl) *Schema {
	s := NewSchema()
	Query(s, "hello", func(context.Context, struct{}) (string, error) { return "hi", nil })
	Mutation(s, "poke", func(context.Context, struct{}) (string, error) { return "poked", nil })
	Field[subItem](s, "boom", func(_ context.Context, it *subItem, _ struct{}) (string, error) {
		if it.N%2 == 0 {
			return "", errors.New("even is bad")
		}
		return "ok", nil
	})
	// count(to) yields 1..to.
	Subscription(s, "count", func(ctx context.Context, in struct {
		To int `arg:"to" ge:"0"`
	}) (iter.Seq2[int, error], error) {
		c.startN.Add(1)
		return func(yield func(int, error) bool) {
			defer c.stopped.Store(true)
			for i := 1; i <= in.To; i++ {
				c.yielded.Add(1)
				if !yield(i, nil) {
					return
				}
			}
		}, nil
	})
	Subscription(s, "items", func(ctx context.Context, in struct {
		To int `arg:"to"`
	}) (iter.Seq2[*subItem, error], error) {
		return func(yield func(*subItem, error) bool) {
			for i := 1; i <= in.To; i++ {
				if !yield(&subItem{N: i, Name: "item"}, nil) {
					return
				}
			}
		}, nil
	})
	// failing yields 1, 2 and then an error.
	Subscription(s, "failing", func(ctx context.Context, in struct{}) (iter.Seq2[int, error], error) {
		return func(yield func(int, error) bool) {
			if !yield(1, nil) || !yield(2, nil) {
				return
			}
			yield(0, errors.New("the source broke"))
		}, nil
	})
	Subscription(s, "nostart", func(context.Context, struct{}) (iter.Seq2[int, error], error) {
		return nil, &Error{Message: "cannot subscribe", Extensions: map[string]any{"code": "FORBIDDEN"}}
	})
	Subscription(s, "panicky", func(context.Context, struct{}) (iter.Seq2[int, error], error) {
		return func(yield func(int, error) bool) {
			yield(1, nil)
			panic("source panic")
		}, nil
	})
	// forever waits for the context.
	Subscription(s, "forever", func(ctx context.Context, in struct{}) (iter.Seq2[int, error], error) {
		return func(yield func(int, error) bool) {
			defer c.stopped.Store(true)
			<-ctx.Done()
		}, nil
	})
	return s
}

// drain reads the events of a stream until it ends.
func drain(t *testing.T, st *exec.Stream) (results []string, end exec.StreamEvent, last *exec.Response) {
	t.Helper()
	for {
		resp, ev := st.Next()
		switch ev {
		case exec.EventResult:
			results = append(results, string(resp.JSON()))
		default:
			return results, ev, resp
		}
	}
}

func startSub(ctx context.Context, t *testing.T, e *exec.Engine, q string, vars string) (*exec.Stream, *exec.Response) {
	t.Helper()
	return e.Start(ctx, exec.Request{Query: q, Variables: vars_(t, vars)})
}

func vars_(t testing.TB, js string) any { return vars(t, js) }

func TestStartSubscriptionEvents(t *testing.T) {
	leakCheck(t)
	c := &subCtl{}
	e := engineOf(t, subSchema(c))
	st, resp := startSub(t.Context(), t, e, `subscription { count(to: 3) }`, "")
	if resp != nil {
		t.Fatalf("request error: %s", resp.JSON())
	}
	defer st.Close()
	if st.OperationType() != "subscription" {
		t.Errorf("operation type %q", st.OperationType())
	}
	got, end, _ := drain(t, st)
	want := []string{`{"data":{"count":1}}`, `{"data":{"count":2}}`, `{"data":{"count":3}}`}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("results %v, want %v", got, want)
	}
	if end != exec.EventDone {
		t.Errorf("end = %v, want EventDone", end)
	}
	if _, ev := st.Next(); ev != exec.EventDone {
		t.Errorf("Next after the end = %v, want EventDone again", ev)
	}
}

func TestSubscriptionEachEventRunsTheSelection(t *testing.T) {
	leakCheck(t)
	e := engineOf(t, subSchema(&subCtl{}), masked)
	st, resp := startSub(t.Context(), t, e, `subscription { x: items(to: 2) { n name boom } }`, "")
	if resp != nil {
		t.Fatalf("request error: %s", resp.JSON())
	}
	defer st.Close()
	got, end, _ := drain(t, st)
	want := []string{
		`{"data":{"x":{"n":1,"name":"item","boom":"ok"}}}`,
		// boom is String!, so its failure makes x (nullable) null, with the error of boom
		// at its path: the errors of each event are the event's own.
		`{"errors":[{"message":"Internal Server Error","locations":[{"line":1,"column":41}],"path":["x","boom"],"extensions":{"code":"INTERNAL_SERVER_ERROR"}}],"data":{"x":null}}`,
	}
	if len(got) != 2 {
		t.Fatalf("results %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("event %d = %s\nwant     %s", i+1, got[i], want[i])
		}
	}
	if end != exec.EventDone {
		t.Errorf("end = %v", end)
	}
}

func TestSubscriptionVariablesAndAlias(t *testing.T) {
	leakCheck(t)
	e := engineOf(t, subSchema(&subCtl{}))
	st, resp := startSub(t.Context(), t, e, `subscription S($n: Int!) { total: count(to: $n) }`, `{"n": 2}`)
	if resp != nil {
		t.Fatalf("request error: %s", resp.JSON())
	}
	defer st.Close()
	got, _, _ := drain(t, st)
	if len(got) != 2 || got[1] != `{"data":{"total":2}}` {
		t.Errorf("results %v", got)
	}
}

func TestSubscriptionNilEventIsNull(t *testing.T) {
	leakCheck(t)
	s := NewSchema()
	Query(s, "hello", func(context.Context, struct{}) (string, error) { return "hi", nil })
	Subscription(s, "maybe", func(context.Context, struct{}) (iter.Seq2[*subItem, error], error) {
		return func(yield func(*subItem, error) bool) { yield(nil, nil) }, nil
	})
	e := engineOf(t, s)
	st, resp := startSub(t.Context(), t, e, `subscription { maybe { n } }`, "")
	if resp != nil {
		t.Fatalf("request error: %s", resp.JSON())
	}
	defer st.Close()
	got, _, _ := drain(t, st)
	if len(got) != 1 || got[0] != `{"data":{"maybe":null}}` {
		t.Errorf("results %v", got)
	}
}

func TestSubscriptionSourceError(t *testing.T) {
	leakCheck(t)
	ctx, rep := quiet()
	e := engineOf(t, subSchema(&subCtl{}), masked)
	st, resp := startSub(ctx, t, e, `subscription { failing }`, "")
	if resp != nil {
		t.Fatalf("request error: %s", resp.JSON())
	}
	defer st.Close()
	got, end, last := drain(t, st)
	if len(got) != 2 {
		t.Fatalf("results %v, want the two events before the error", got)
	}
	if end != exec.EventFailed {
		t.Fatalf("end = %v, want EventFailed", end)
	}
	if last == nil || last.HasData {
		t.Fatalf("failure response %v: want errors without data", last)
	}
	want := `{"errors":[{"message":"Internal Server Error","locations":[{"line":1,"column":16}],"path":["failing"],"extensions":{"code":"INTERNAL_SERVER_ERROR"}}]}`
	if string(last.JSON()) != want {
		t.Errorf("failure = %s\nwant      %s", last.JSON(), want)
	}
	if st.Err() == nil || st.Err().Error() != "the source broke" {
		t.Errorf("Err() = %v", st.Err())
	}
	if rep.count() != 1 {
		t.Errorf("reported %d errors, want 1", rep.count())
	}
	if _, ev := st.Next(); ev != exec.EventDone {
		t.Errorf("after a failure Next = %v, want EventDone", ev)
	}
}

func TestSubscriptionStartErrorIsARequestError(t *testing.T) {
	leakCheck(t)
	e := engineOf(t, subSchema(&subCtl{}))
	st, resp := startSub(t.Context(), t, e, `subscription { nostart }`, "")
	if st != nil {
		t.Fatalf("a stream was made")
	}
	want := `{"errors":[{"message":"cannot subscribe","locations":[{"line":1,"column":16}],"path":["nostart"],"extensions":{"code":"FORBIDDEN"}}]}`
	if got := string(resp.JSON()); got != want {
		t.Errorf("response = %s\nwant       %s", got, want)
	}
	if resp.HasData {
		t.Errorf("a request error has no data")
	}
	if resp.OperationType != "subscription" {
		t.Errorf("OperationType = %q", resp.OperationType)
	}
}

func TestSubscriptionArgumentValidationIsARequestError(t *testing.T) {
	leakCheck(t)
	c := &subCtl{}
	e := engineOf(t, subSchema(c))
	st, resp := startSub(t.Context(), t, e, `subscription { count(to: -1) }`, "")
	if st != nil {
		t.Fatalf("a stream was made")
	}
	if !strings.Contains(string(resp.JSON()), `"code":"BAD_USER_INPUT"`) {
		t.Errorf("response = %s", resp.JSON())
	}
	if c.startN.Load() != 0 {
		t.Errorf("the subscribe function ran")
	}
}

func TestStartRequestErrors(t *testing.T) {
	leakCheck(t)
	e := engineOf(t, subSchema(&subCtl{}))
	for name, q := range map[string]string{
		"syntax":     `subscription {`,
		"unknown":    `subscription { nope }`,
		"two fields": `subscription { count(to: 1) failing }`,
		"empty":      ``,
	} {
		t.Run(name, func(t *testing.T) {
			st, resp := startSub(t.Context(), t, e, q, "")
			if st != nil || resp == nil || resp.HasData || len(resp.Errors) == 0 {
				t.Errorf("stream %v, response %v: want a request error", st, resp)
			}
		})
	}
}

func TestExecuteStillRefusesSubscriptions(t *testing.T) {
	e := engineOf(t, subSchema(&subCtl{}))
	got := run(t, e, `subscription { count(to: 1) }`, "")
	if !strings.Contains(got, "streaming transport") {
		t.Errorf("response = %s", got)
	}
}

func TestStartRunsAQueryAsOneResult(t *testing.T) {
	leakCheck(t)
	e := engineOf(t, subSchema(&subCtl{}))
	for q, typ := range map[string]string{`{ hello }`: "query", `mutation { poke }`: "mutation"} {
		st, resp := startSub(t.Context(), t, e, q, "")
		if resp != nil {
			t.Fatalf("%s: request error %s", q, resp.JSON())
		}
		if st.OperationType() != typ {
			t.Errorf("%s: type %q", q, st.OperationType())
		}
		got, end, _ := drain(t, st)
		if len(got) != 1 || end != exec.EventDone {
			t.Errorf("%s: results %v, end %v", q, got, end)
		}
		st.Close()
	}
}

func TestSubscriptionCancelStopsTheSource(t *testing.T) {
	leakCheck(t)
	c := &subCtl{}
	e := engineOf(t, subSchema(c))
	ctx, cancel := context.WithCancel(t.Context())
	st, resp := startSub(ctx, t, e, `subscription { forever }`, "")
	if resp != nil {
		t.Fatalf("request error: %s", resp.JSON())
	}
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()
	if _, ev := st.Next(); ev != exec.EventCanceled {
		t.Errorf("Next = %v, want EventCanceled", ev)
	}
	st.Close()
	if !c.stopped.Load() {
		t.Errorf("Close returned before the source did")
	}
}

func TestSubscriptionCloseStopsAnEagerSource(t *testing.T) {
	leakCheck(t)
	c := &subCtl{}
	e := engineOf(t, subSchema(c))
	st, resp := startSub(t.Context(), t, e, `subscription { count(to: 1000000) }`, "")
	if resp != nil {
		t.Fatalf("request error: %s", resp.JSON())
	}
	if _, ev := st.Next(); ev != exec.EventResult {
		t.Fatalf("Next = %v", ev)
	}
	st.Close()
	st.Close() // idempotent
	if !c.stopped.Load() {
		t.Errorf("Close returned before the source did")
	}
	if n := c.yielded.Load(); n > 10 {
		t.Errorf("the source made %d events although nobody read them", n)
	}
	if _, ev := st.Next(); ev == exec.EventResult {
		t.Errorf("a closed stream gave an event")
	}
}

// The source runs at most one event ahead of the reader (a channel of one, like the
// streaming response).
func TestSubscriptionBackpressure(t *testing.T) {
	leakCheck(t)
	c := &subCtl{}
	e := engineOf(t, subSchema(c))
	st, resp := startSub(t.Context(), t, e, `subscription { count(to: 1000) }`, "")
	if resp != nil {
		t.Fatalf("request error: %s", resp.JSON())
	}
	defer st.Close()
	time.Sleep(100 * time.Millisecond)
	// One in the channel, one waiting to be put in.
	if n := c.yielded.Load(); n < 1 || n > 2 {
		t.Errorf("the source ran %d events ahead of an idle reader, want 1 or 2", n)
	}
	for i := 1; i <= 3; i++ {
		resp, ev := st.Next()
		if ev != exec.EventResult || !strings.Contains(string(resp.JSON()), `"count":`) {
			t.Fatalf("event %d: %v %v", i, ev, resp)
		}
	}
}

func TestSubscriptionSourcePanicIsAFailure(t *testing.T) {
	leakCheck(t)
	ctx, rep := quiet()
	e := engineOf(t, subSchema(&subCtl{}), masked)
	st, resp := startSub(ctx, t, e, `subscription { panicky }`, "")
	if resp != nil {
		t.Fatalf("request error: %s", resp.JSON())
	}
	defer st.Close()
	got, end, last := drain(t, st)
	if len(got) != 1 || end != exec.EventFailed {
		t.Fatalf("results %v, end %v", got, end)
	}
	if !strings.Contains(string(last.JSON()), `"Internal Server Error"`) {
		t.Errorf("failure = %s", last.JSON())
	}
	if rep.count() != 1 {
		t.Errorf("reported %d, want 1", rep.count())
	}
}

func TestSubscriptionIdleTick(t *testing.T) {
	leakCheck(t)
	e := engineOf(t, subSchema(&subCtl{}))
	st, resp := startSub(t.Context(), t, e, `subscription { forever }`, "")
	if resp != nil {
		t.Fatalf("request error: %s", resp.JSON())
	}
	defer st.Close()
	tick := time.After(10 * time.Millisecond)
	if _, ev := st.NextIdle(tick); ev != exec.EventIdle {
		t.Errorf("NextIdle = %v, want EventIdle", ev)
	}
}
