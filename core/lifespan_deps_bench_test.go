package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/di"
)

// BenchmarkLifespanDependency is a route that uses a lifespan dependency (resolved by
// Startup, read by the request: a map lookup) next to the hello world route of
// BenchmarkHello: it costs no more than a fixed-value dependency.
func BenchmarkLifespanDependency(b *testing.B) {
	a := New()
	Provide(a, func(context.Context, struct{}) (*bdDB, error) { return &bdDB{n: 1}, nil }, di.ProvideScope(di.ScopeLifespan))
	Get(a, "/", func(_ context.Context, in struct {
		DB *bdDB `depends:""`
	}) (benchHello, error) {
		return benchHello{Message: "Hello World"}, nil
	}, Name("root"))
	if err := a.Startup(context.Background()); err != nil {
		b.Fatal(err)
	}
	defer a.Shutdown(context.Background())
	req := httptest.NewRequest("GET", "/", nil)
	benchServe(b, a, func() *http.Request { return req })
}

// BenchmarkMaxConcurrency is a dependency with a limit that nobody competes for: the
// semaphore costs a channel send and receive.
func BenchmarkMaxConcurrency(b *testing.B) {
	a := New()
	Provide(a, func(context.Context, struct{}) (*bdDB, error) { return &bdDB{n: 1}, nil }, di.ProvideMaxConcurrency(8))
	Get(a, "/", func(_ context.Context, in struct {
		DB *bdDB `depends:""`
	}) (benchHello, error) {
		return benchHello{Message: "Hello World"}, nil
	}, Name("root"))
	req := httptest.NewRequest("GET", "/", nil)
	benchServe(b, a, func() *http.Request { return req })
}

// BenchmarkMaxConcurrencyParallel is the same under contention: the requests of every
// CPU wait for 4 units.
func BenchmarkMaxConcurrencyParallel(b *testing.B) {
	a := New()
	Provide(a, func(context.Context, struct{}) (*bdDB, error) { return &bdDB{n: 1}, nil }, di.ProvideMaxConcurrency(4))
	Get(a, "/", func(_ context.Context, in struct {
		DB *bdDB `depends:""`
	}) (benchHello, error) {
		return benchHello{Message: "Hello World"}, nil
	}, Name("root"))
	if err := a.Build(); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		req := httptest.NewRequest("GET", "/", nil)
		for pb.Next() {
			rec := httptest.NewRecorder()
			a.ServeHTTP(rec, req)
		}
	})
}
