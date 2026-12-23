package core

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Benchmarks of the whole request path (server-error layer, conninfo.Info, router,
// pipeline) with a writer that discards. The target of P2-08 is a hello world
// answered in 10 allocs/op or fewer; the dispatcher alone costs 5.

type benchHello struct {
	Message string `json:"message"`
}

type benchItemIn struct {
	ItemID int     `path:"item_id"`
	Q      *string `query:"q"`
	Limit  int     `query:"limit" default:"10" ge:"1" le:"100"`
}

type benchItemOut struct {
	ItemID int     `json:"item_id"`
	Q      *string `json:"q"`
	Limit  int     `json:"limit"`
}

type benchLine struct {
	SKU      string  `json:"sku" min_length:"1"`
	Quantity int     `json:"quantity" ge:"1"`
	Price    float64 `json:"price" gt:"0"`
}

type benchOrder struct {
	ID       int         `json:"id"`
	Customer string      `json:"customer"`
	Lines    []benchLine `json:"lines"`
	Note     *string     `json:"note"`
}

type benchOrderIn struct {
	Order benchOrder `body:""`
}

func benchServe(b *testing.B, a *App, mk func() *http.Request) {
	b.Helper()
	if err := a.Build(); err != nil {
		b.Fatal(err)
	}
	w := &discardWriter{h: http.Header{}}
	b.ReportAllocs()
	for b.Loop() {
		clear(w.h)
		a.ServeHTTP(w, mk())
	}
}

func BenchmarkHello(b *testing.B) {
	a := New()
	Get(a, "/", func(context.Context, struct{}) (benchHello, error) { return benchHello{"Hello World"}, nil }, Name("root"))
	req := httptest.NewRequest("GET", "/", nil)
	benchServe(b, a, func() *http.Request { return req })
}

func BenchmarkHelloAny(b *testing.B) {
	a := New()
	Get(a, "/", func(context.Context, struct{}) (any, error) { return map[string]string{"message": "Hello World"}, nil }, Name("root"))
	req := httptest.NewRequest("GET", "/", nil)
	benchServe(b, a, func() *http.Request { return req })
}

func BenchmarkPathQuery(b *testing.B) {
	a := New()
	Get(a, "/items/{item_id}", func(_ context.Context, in benchItemIn) (benchItemOut, error) {
		return benchItemOut(in), nil
	}, Name("read_item"))
	req := httptest.NewRequest("GET", "/items/42?q=hello&limit=20", nil)
	benchServe(b, a, func() *http.Request { return req })
}

func BenchmarkNestedBody(b *testing.B) {
	a := New()
	Post(a, "/orders", func(_ context.Context, in benchOrderIn) (benchOrder, error) {
		return in.Order, nil
	}, Name("create_order"))
	payload := []byte(`{"id":7,"customer":"Ada","lines":[{"sku":"a-1","quantity":2,"price":9.5},{"sku":"b-2","quantity":1,"price":20}],"note":null}`)
	benchServe(b, a, func() *http.Request {
		req := httptest.NewRequest("POST", "/orders", io.NopCloser(bytes.NewReader(payload)))
		req.Header.Set("Content-Type", "application/json")
		return req
	})
}

// BenchmarkResponseValidated is a response model with constraint tags: the result is
// validated on every request.
func BenchmarkResponseValidated(b *testing.B) {
	a := New()
	Get(a, "/order", func(context.Context, struct{}) (benchOrder, error) {
		return benchOrder{ID: 1, Customer: "Ada", Lines: []benchLine{{"a-1", 2, 9.5}}}, nil
	}, Name("get_order"))
	req := httptest.NewRequest("GET", "/order", nil)
	benchServe(b, a, func() *http.Request { return req })
}

// BenchmarkHelloAllocs is the allocation budget of the hello world, checked on every
// test run.
func TestHelloAllocations(t *testing.T) {
	a := New()
	Get(a, "/", func(context.Context, struct{}) (benchHello, error) { return benchHello{"Hello World"}, nil }, Name("root"))
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/", nil)
	w := &discardWriter{h: http.Header{}}
	n := testing.AllocsPerRun(200, func() {
		clear(w.h)
		a.ServeHTTP(w, req)
	})
	budget := 8.0 // measured: 8 allocs/op
	if raceEnabled {
		budget = 9 // under -race sync.Pool drops items, which costs one allocation
	}
	if n > budget {
		t.Fatalf("hello world: %v allocs/op, budget %v", n, budget)
	}
	t.Logf("hello world: %v allocs/op", n)
}
