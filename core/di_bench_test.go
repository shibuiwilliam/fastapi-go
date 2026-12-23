package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Benchmarks of the dependency solver. A route without dependencies stays at the
// allocations of BenchmarkHello (the solver costs nothing when there is nothing to
// resolve); the others show what a dependency costs.

type (
	bdL1 int
	bdL2 int
	bdL3 int
	bdDB struct{ n int }
)

func benchDIApp() *App {
	a := New()
	ProvideValue(a, &bdDB{n: 1})
	Provide(a, func(_ context.Context, in struct {
		DB *bdDB `depends:""`
		Q3 int   `query:"q3" default:"1"`
	}) (bdL3, error) {
		return bdL3(in.Q3 + in.DB.n), nil
	})
	Provide(a, func(_ context.Context, in struct {
		V  bdL3 `depends:""`
		Q2 int  `query:"q2" default:"1"`
	}) (bdL2, error) {
		return bdL2(in.Q2 + int(in.V)), nil
	})
	Provide(a, func(_ context.Context, in struct {
		V  bdL2 `depends:""`
		Q1 int  `query:"q1" default:"1"`
	}) (bdL1, error) {
		return bdL1(in.Q1 + int(in.V)), nil
	})
	return a
}

// BenchmarkDI3Levels is a handler that depends on a chain of three providers, each
// with a query parameter, the last of which also uses a shared value (the DB):
// handler -> L1 -> L2 -> L3 -> DB, and the handler uses L3 and DB again (cache hits).
func BenchmarkDI3Levels(b *testing.B) {
	a := benchDIApp()
	Get(a, "/", func(_ context.Context, in struct {
		V  bdL1  `depends:""`
		L3 bdL3  `depends:""`
		DB *bdDB `depends:""`
	}) (benchHello, error) {
		return benchHello{Message: "Hello World"}, nil
	}, Name("root"))
	req := httptest.NewRequest("GET", "/?q1=2&q2=3&q3=4", nil)
	benchServe(b, a, func() *http.Request { return req })
}

// BenchmarkDIOneValue is a handler with one fixed value as its only dependency.
func BenchmarkDIOneValue(b *testing.B) {
	a := benchDIApp()
	Get(a, "/", func(_ context.Context, in struct {
		DB *bdDB `depends:""`
	}) (benchHello, error) {
		return benchHello{Message: "Hello World"}, nil
	}, Name("root"))
	req := httptest.NewRequest("GET", "/", nil)
	benchServe(b, a, func() *http.Request { return req })
}
