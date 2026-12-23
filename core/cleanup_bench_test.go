package core

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/di"
)

// Benchmarks of the cleanup phase (P3-04). A route without a cleanup stays at the
// allocations of BenchmarkHello (8); the others show what a dependency with yield costs.

type bcDB struct{ n int }

func benchCleanupApp(scope string, handler func(context.Context, struct {
	DB *bcDB `depends:""`
}) (benchHello, error)) *App {
	a := New()
	ProvideWithCleanup(a, func(context.Context, struct{}) (*bcDB, di.Cleanup, error) {
		return &bcDB{n: 1}, func(context.Context, error) error { return nil }, nil
	})
	if scope == "function" {
		// The use-site tag decides the scope; this variant has its own route.
		Get(a, "/", func(ctx context.Context, in struct {
			DB *bcDB `depends:"scope=function"`
		}) (benchHello, error) {
			return handler(ctx, struct {
				DB *bcDB `depends:""`
			}{in.DB})
		}, Name("root"))
		return a
	}
	Get(a, "/", handler, Name("root"))
	return a
}

func bcOK(context.Context, struct {
	DB *bcDB `depends:""`
}) (benchHello, error) {
	return benchHello{Message: "Hello World"}, nil
}

// BenchmarkCleanupRequestScope is a handler with one dependency with yield (the default,
// request scope: cleaned up after the response is written).
func BenchmarkCleanupRequestScope(b *testing.B) {
	a := benchCleanupApp("request", bcOK)
	req := httptest.NewRequest("GET", "/", nil)
	benchServe(b, a, func() *http.Request { return req })
}

// BenchmarkCleanupFunctionScope is the same with scope=function (before the response).
func BenchmarkCleanupFunctionScope(b *testing.B) {
	a := benchCleanupApp("function", bcOK)
	req := httptest.NewRequest("GET", "/", nil)
	benchServe(b, a, func() *http.Request { return req })
}

// BenchmarkCleanupBaseline is the same handler with a provider that returns no cleanup,
// to read the cost of the cleanup off BenchmarkCleanupRequestScope.
func BenchmarkCleanupBaseline(b *testing.B) {
	a := New()
	Provide(a, func(context.Context, struct{}) (*bcDB, error) { return &bcDB{n: 1}, nil })
	Get(a, "/", bcOK, Name("root"))
	req := httptest.NewRequest("GET", "/", nil)
	benchServe(b, a, func() *http.Request { return req })
}

// BenchmarkCleanupHandlerError is the error path: the handler fails, the cleanup sees the
// error, the exception layer answers.
func BenchmarkCleanupHandlerError(b *testing.B) {
	a := benchCleanupApp("request", func(context.Context, struct {
		DB *bcDB `depends:""`
	}) (benchHello, error) {
		return benchHello{}, errBenchCleanup
	})
	req := httptest.NewRequest("GET", "/", nil)
	benchServe(b, a, func() *http.Request { return req })
}

var errBenchCleanup = errors.New("handler failed")
