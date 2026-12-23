package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
)

// BenchmarkHelloWithState is BenchmarkHello on an app whose lifespan returns a
// State of 10 keys that the handler does not read: the per-request copy is lazy, so
// the allocations equal BenchmarkHello's.
func BenchmarkHelloWithState(b *testing.B) {
	a := New(Lifespan(func(context.Context, *App) (datastructures.State, ShutdownFunc, error) {
		st := datastructures.State{}
		for i := range 10 {
			st["key"+strconv.Itoa(i)] = i
		}
		return st, nil, nil
	}))
	Get(a, "/", func(context.Context, struct{}) (benchHello, error) { return benchHello{"Hello World"}, nil }, Name("root"))
	if err := a.Startup(context.Background()); err != nil {
		b.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/", nil)
	benchServe(b, a, func() *http.Request { return req })
}
