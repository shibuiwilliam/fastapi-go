package core

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/core/di"
)

// Sequential against parallel resolution of sibling dependencies (P3-09, Q-03).
//
// "io" providers wait (a sleep stands for a database or HTTP call), "cpu" providers do
// a few hundred nanoseconds of arithmetic and return. The expectation, which the
// numbers confirm (docs/benchmarks.md, recorded by the orchestrator): parallel wins by
// about the number of siblings when the providers wait, and loses by the price of the
// goroutines (a few microseconds and a few allocations per branch) when they do not.
// That is why the default stays sequential and parallel is opt-in.

type (
	bpA string
	bpB string
	bpC string
	bpD string
)

type bpIn4 struct {
	A bpA `depends:""`
	B bpB `depends:""`
	C bpC `depends:""`
	D bpD `depends:""`
}

var bpSink int

func bpWork(kind string, d time.Duration) {
	if kind == "io" {
		time.Sleep(d)
		return
	}
	n := 0
	for i := range 300 {
		n += i * i
	}
	bpSink = n
}

func benchParallelApp(kind string, parallel bool, d time.Duration) *App {
	a := New(ParallelDependencies(parallel))
	Provide(a, func(context.Context, struct{}) (bpA, error) { bpWork(kind, d); return "a", nil })
	Provide(a, func(context.Context, struct{}) (bpB, error) { bpWork(kind, d); return "b", nil })
	Provide(a, func(context.Context, struct{}) (bpC, error) { bpWork(kind, d); return "c", nil })
	Provide(a, func(context.Context, struct{}) (bpD, error) { bpWork(kind, d); return "d", nil })
	Get(a, "/", func(context.Context, bpIn4) (benchHello, error) {
		return benchHello{Message: "Hello World"}, nil
	}, Name("root"))
	return a
}

// BenchmarkParallelSiblings: four independent siblings, resolved one after the other and
// concurrently, with providers that wait 200 microseconds (io) and that only compute
// (cpu).
func BenchmarkParallelSiblings(b *testing.B) {
	for _, kind := range []string{"io", "cpu"} {
		for _, parallel := range []bool{false, true} {
			name := fmt.Sprintf("%s/%s", kind, map[bool]string{false: "sequential", true: "parallel"}[parallel])
			b.Run(name, func(b *testing.B) {
				a := benchParallelApp(kind, parallel, 200*time.Microsecond)
				req := httptest.NewRequest("GET", "/", nil)
				benchServe(b, a, func() *http.Request { return req })
			})
		}
	}
}

// BenchmarkParallelDI3Levels is BenchmarkDI3Levels with the route opted in: the handler's
// siblings (the chain, and L3 inside it) are cheap and share work, so this is the price of
// the option on a route that gains nothing from it: the guarded cache, the branches, and
// the request values that are computed before they start.
func BenchmarkParallelDI3Levels(b *testing.B) {
	a := New(ParallelDependencies(true))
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

// BenchmarkParallelConcurrentProviders: only the providers marked Concurrent run together.
func BenchmarkParallelConcurrentProviders(b *testing.B) {
	a := New()
	Provide(a, func(context.Context, struct{}) (bpA, error) { bpWork("io", 200*time.Microsecond); return "a", nil }, di.Concurrent(true))
	Provide(a, func(context.Context, struct{}) (bpB, error) { bpWork("io", 200*time.Microsecond); return "b", nil }, di.Concurrent(true))
	Provide(a, func(context.Context, struct{}) (bpC, error) { bpWork("cpu", 0); return "c", nil })
	Provide(a, func(context.Context, struct{}) (bpD, error) { bpWork("cpu", 0); return "d", nil })
	Get(a, "/", func(context.Context, bpIn4) (benchHello, error) {
		return benchHello{Message: "Hello World"}, nil
	}, Name("root"))
	req := httptest.NewRequest("GET", "/", nil)
	benchServe(b, a, func() *http.Request { return req })
}
