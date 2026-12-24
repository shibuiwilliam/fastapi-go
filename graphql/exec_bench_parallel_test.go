package graphql

// Benchmarks of what the executor's concurrency buys (P10-10, docs/benchmarks.md section 9):
// resolvers that wait (a database, another service) run side by side, a DataLoader turns the
// N+1 calls of a list into one, and the costs that remain when nothing waits.

import (
	"context"
	"fmt"
	"iter"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/graphql/internal/exec"
)

// ioLatency is the time a "database call" takes in the benchmarks below.
const ioLatency = time.Millisecond

func withParallelism(n int) func(*exec.Config) {
	return func(c *exec.Config) { c.MaxParallelism = n }
}

// slowFieldsSchema has n root fields that each wait ioLatency.
func slowFieldsSchema(n int) (*Schema, string) {
	s := NewSchema()
	var q strings.Builder
	q.WriteString("{")
	for i := range n {
		name := fmt.Sprintf("f%d", i)
		Query(s, name, func(context.Context, struct{}) (int, error) {
			time.Sleep(ioLatency)
			return 1, nil
		})
		q.WriteString(" " + name)
	}
	q.WriteString(" }")
	return s, q.String()
}

// N resolvers that each wait 1 ms: the operation takes about ceil(N / parallelism) ms
// (a sequential executor takes N ms).
func BenchmarkParallelRootResolvers(b *testing.B) {
	for _, n := range []int{1, 8, 64} {
		for _, par := range []int{1, 4, 64} {
			b.Run(fmt.Sprintf("n=%d/maxpar=%d", n, par), func(b *testing.B) {
				s, query := slowFieldsSchema(n)
				e := engineOf(b, s, withParallelism(par))
				req := exec.Request{Query: query}
				ctx := context.Background()
				b.ReportAllocs()
				for b.Loop() {
					if r := e.Execute(ctx, req); len(r.Errors) > 0 {
						b.Fatal(r.Errors[0])
					}
				}
			})
		}
	}
}

type benchListItem struct {
	ID int `json:"id"`
}

// A list of N items whose field resolver waits 1 ms: one goroutine for each element.
func BenchmarkParallelListElements(b *testing.B) {
	for _, n := range []int{8, 64} {
		for _, par := range []int{1, 64} {
			b.Run(fmt.Sprintf("n=%d/maxpar=%d", n, par), func(b *testing.B) {
				s := NewSchema()
				Query(s, "items", func(context.Context, struct{}) ([]benchListItem, error) {
					out := make([]benchListItem, n)
					for i := range out {
						out[i].ID = i
					}
					return out, nil
				})
				Field[benchListItem](s, "slow", func(context.Context, *benchListItem, struct{}) (int, error) {
					time.Sleep(ioLatency)
					return 1, nil
				})
				e := engineOf(b, s, withParallelism(par))
				req := exec.Request{Query: `{ items { id slow } }`}
				ctx := context.Background()
				b.ReportAllocs()
				for b.Loop() {
					if r := e.Execute(ctx, req); len(r.Errors) > 0 {
						b.Fatal(r.Errors[0])
					}
				}
			})
		}
	}
}

// users { name } with 100 users where name is loaded from a "database" (a call costs
// ioLatency): one call for each user, then one call for all of them with a DataLoader.
func BenchmarkDataLoader(b *testing.B) {
	const users = 100
	usersField := func(s *Schema) {
		Query(s, "users", func(context.Context, struct{}) ([]ldUser, error) {
			out := make([]ldUser, users)
			for i := range out {
				out[i] = ldUser{i + 1}
			}
			return out, nil
		})
	}
	cases := []struct {
		name   string
		par    int
		loader bool
	}{
		{"n+1/maxpar=64", 64, false},
		{"n+1/maxpar=1", 1, false},
		{"loader/maxpar=64", 64, true},
		{"loader/maxpar=1", 1, true},
	}
	for _, c := range cases {
		b.Run(c.name, func(b *testing.B) {
			var calls atomic.Int64
			s := NewSchema()
			usersField(s)
			if c.loader {
				// A loader belongs to one request in an application; this one is shared by
				// all the iterations, so it does not keep the values it loaded.
				l := NewLoader(func(_ context.Context, keys []int) ([]string, []error) {
					calls.Add(1)
					time.Sleep(ioLatency)
					return make([]string, len(keys)), make([]error, len(keys))
				}, LoaderCache(false))
				Field[ldUser](s, "name", func(ctx context.Context, u *ldUser, _ struct{}) (string, error) { return l.Load(ctx, u.ID) })
			} else {
				Field[ldUser](s, "name", func(_ context.Context, u *ldUser, _ struct{}) (string, error) {
					calls.Add(1)
					time.Sleep(ioLatency)
					return "", nil
				})
			}
			e := engineOf(b, s, withParallelism(c.par))
			req := exec.Request{Query: `{ users { id name } }`}
			ctx := context.Background()
			b.ReportAllocs()
			for b.Loop() {
				if r := e.Execute(ctx, req); len(r.Errors) > 0 {
					b.Fatal(r.Errors[0])
				}
			}
			b.ReportMetric(float64(calls.Load())/float64(b.N), "db-calls/op")
		})
	}
}

// The introspection query of GraphiQL against the "shop" schema of the tests, with the
// document in the cache: the work of a client that fetches the schema.
func BenchmarkIntrospection(b *testing.B) {
	query := string(readTestdata(b, "introspection_query.graphql"))
	e := engineOf(b, schemaByName(b, "shop"))
	req := exec.Request{Query: query}
	ctx := context.Background()
	if r := e.Execute(ctx, req); len(r.Errors) > 0 {
		b.Fatal(r.Errors[0])
	}
	b.ReportAllocs()
	for b.Loop() {
		if r := e.Execute(ctx, req); len(r.Errors) > 0 {
			b.Fatal(r.Errors[0])
		}
	}
}

// A subscription whose source makes 1000 events at once: the cost of an event (one
// result, executed with its own scheduler) as ns/event, with and without a selection
// below the event.
func BenchmarkSubscriptionEvents(b *testing.B) {
	const events = 1000
	s := NewSchema()
	Query(s, "hello", func(context.Context, struct{}) (string, error) { return "hi", nil })
	Subscription(s, "ticks", func(context.Context, struct{}) (iter.Seq2[int, error], error) {
		return func(yield func(int, error) bool) {
			for i := range events {
				if !yield(i, nil) {
					return
				}
			}
		}, nil
	})
	Subscription(s, "items", func(context.Context, struct{}) (iter.Seq2[bRow, error], error) {
		return func(yield func(bRow, error) bool) {
			for i := range events {
				if !yield(bRow{ID: i, Name: "row", Tags: []string{"a", "b"}}, nil) {
					return
				}
			}
		}, nil
	})
	e := engineOf(b, s)
	for _, c := range []struct{ name, query string }{
		{"scalar", `subscription { ticks }`},
		{"object", `subscription { items { id name tags } }`},
	} {
		b.Run(c.name, func(b *testing.B) {
			ctx := context.Background()
			b.ReportAllocs()
			total := 0
			for b.Loop() {
				st, resp := e.Start(ctx, exec.Request{Query: c.query})
				if resp != nil {
					b.Fatal(resp.Errors[0])
				}
				n := 0
				for {
					_, ev := st.Next()
					if ev != exec.EventResult {
						break
					}
					n++
				}
				st.Close()
				if n != events {
					b.Fatalf("%d events", n)
				}
				total += n
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(total), "ns/event")
		})
	}
}

// nopTracer is a tracer that does nothing: what remains is the cost of the hooks.
type nopTracer struct{ fields bool }

func (nopTracer) Start(ctx context.Context, _ string) context.Context { return ctx }
func (nopTracer) Phase(context.Context, string) func()                { return func() {} }
func (t nopTracer) Fields() bool                                      { return t.fields }
func (nopTracer) Field(ctx context.Context, _ exec.FieldTrace) (context.Context, func(error)) {
	return ctx, func(error) {}
}
func (nopTracer) Failed(context.Context, error)                        {}
func (nopTracer) RequestFailed(context.Context, []*exec.ResponseError) {}
func (nopTracer) Finish(string, string)                                {}

// The cost of telling a tracer about an operation of 1000 objects that each have a
// resolver: nothing (no tracer in the context), the operation only, and every resolver.
func BenchmarkTracerOverhead(b *testing.B) {
	e := engineOf(b, benchSchema(1000))
	req := exec.Request{Query: `{ rows { id upper } }`}
	for _, c := range []struct {
		name string
		ctx  context.Context
	}{
		{"none", context.Background()},
		{"operation", exec.WithTracer(context.Background(), nopTracer{})},
		{"fields", exec.WithTracer(context.Background(), nopTracer{fields: true})},
	} {
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if r := e.Execute(c.ctx, req); len(r.Errors) > 0 {
					b.Fatal(r.Errors[0])
				}
			}
		})
	}
}
