package core

import (
	"context"
	"iter"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/responses"
)

// nullStreamWriter discards the body and counts flushes.
type nullStreamWriter struct {
	h       http.Header
	flushes int
}

func (w *nullStreamWriter) Header() http.Header         { return w.h }
func (w *nullStreamWriter) WriteHeader(int)             {}
func (w *nullStreamWriter) Write(b []byte) (int, error) { return len(b), nil }
func (w *nullStreamWriter) Flush()                      { w.flushes++ }

type benchStreamItem struct {
	ID    int      `json:"id"`
	Name  string   `json:"name"`
	Price float64  `json:"price"`
	Tags  []string `json:"tags"`
}

func benchStreamApp(b *testing.B, n int) *App {
	b.Helper()
	a := New()
	item := benchStreamItem{7, "Portal Gun", 42.5, []string{"a", "b"}}
	Get(a, "/typed", func(context.Context, struct{}) (iter.Seq[benchStreamItem], error) {
		return func(yield func(benchStreamItem) bool) {
			for range n {
				if !yield(item) {
					return
				}
			}
		}, nil
	}, Name("typed"))
	Get(a, "/sse", func(context.Context, struct{}) (iter.Seq[benchStreamItem], error) {
		return func(yield func(benchStreamItem) bool) {
			for range n {
				if !yield(item) {
					return
				}
			}
		}, nil
	}, Name("sse"), ResponseClass[responses.EventSourceResponse]())
	Get(a, "/untyped", func(context.Context, struct{}) (iter.Seq[any], error) {
		return func(yield func(any) bool) {
			for range n {
				if !yield(item) {
					return
				}
			}
		}, nil
	}, Name("untyped"))
	if err := a.Build(); err != nil {
		b.Fatal(err)
	}
	return a
}

// BenchmarkStreamJSONL measures the JSON Lines stream of n items: allocs/op divided by n
// (after subtracting the n=0 row, which is the cost of the response itself) is the cost
// of one item. Each item is validated (typed), encoded, handed to the writer goroutine,
// written and flushed.
func BenchmarkStreamJSONL(b *testing.B) {
	for _, tc := range []struct {
		name string
		n    int
	}{{"typed/0", 0}, {"typed/1000", 1000}, {"untyped/0", 0}, {"untyped/1000", 1000}, {"sse/0", 0}, {"sse/1000", 1000}} {
		b.Run(tc.name, func(b *testing.B) {
			a := benchStreamApp(b, tc.n)
			path := "/typed"
			switch tc.name[0] {
			case 'u':
				path = "/untyped"
			case 's':
				path = "/sse"
			}
			req := httptest.NewRequest("GET", path, nil)
			w := &nullStreamWriter{h: http.Header{}}
			b.ReportAllocs()
			for b.Loop() {
				clear(w.h)
				a.ServeHTTP(w, req)
			}
			if tc.n > 0 && w.flushes < tc.n {
				b.Fatalf("flushes = %d", w.flushes)
			}
		})
	}
}
