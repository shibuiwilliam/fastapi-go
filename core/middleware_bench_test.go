package core

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

// Benchmarks of the middleware layers and of the body limit on the hello world of
// BenchmarkHello (8 allocs/op without any of them).

func benchHelloApp(opts ...AppOption) *App {
	a := New(opts...)
	Get(a, "/", func(context.Context, struct{}) (benchHello, error) { return benchHello{"Hello World"}, nil }, Name("root"))
	return a
}

// BenchmarkHTTPMiddleware measures n HTTPMiddleware functions (BaseHTTPMiddleware) in
// front of the hello world, and the same number of standard middleware.
func BenchmarkHTTPMiddleware(b *testing.B) {
	req := httptest.NewRequest("GET", "/", nil)
	for _, n := range []int{0, 1, 2, 3} {
		b.Run("http="+strconv.Itoa(n), func(b *testing.B) {
			a := benchHelloApp()
			for range n {
				a.AddMiddleware(passThrough())
			}
			benchServe(b, a, func() *http.Request { return req })
		})
		b.Run("std="+strconv.Itoa(n), func(b *testing.B) {
			a := benchHelloApp()
			for range n {
				a.AddMiddleware(func(next http.Handler) http.Handler {
					return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { next.ServeHTTP(w, r) })
				})
			}
			benchServe(b, a, func() *http.Request { return req })
		})
	}
}

// BenchmarkBodyLimit measures a request with a body under a limit of the app, of the
// route, and without (the target: no cost for what has no limit).
func BenchmarkBodyLimit(b *testing.B) {
	body := []byte(`{"id":1,"customer":"c","lines":[{"sku":"a","quantity":1,"price":2.5}],"note":null}`)
	mk := func(opts ...AppOption) *App {
		a := New(opts...)
		Post(a, "/orders", func(_ context.Context, in benchOrderIn) (benchOrder, error) { return in.Order, nil }, Name("orders"))
		return a
	}
	req := func() *http.Request {
		r := httptest.NewRequest("POST", "/orders", bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		return r
	}
	b.Run("none", func(b *testing.B) { benchServe(b, mk(), req) })
	b.Run("app", func(b *testing.B) { benchServe(b, mk(MaxBodySize(1<<20)), req) })
	b.Run("hello-none", func(b *testing.B) {
		r := httptest.NewRequest("GET", "/", nil)
		benchServe(b, benchHelloApp(), func() *http.Request { return r })
	})
	b.Run("hello-app", func(b *testing.B) {
		r := httptest.NewRequest("GET", "/", nil)
		benchServe(b, benchHelloApp(MaxBodySize(1<<20)), func() *http.Request { return r })
	})
	b.Run("route", func(b *testing.B) {
		a := New()
		Post(a, "/orders", func(_ context.Context, in benchOrderIn) (benchOrder, error) { return in.Order, nil }, Name("orders"), MaxBodySize(1<<20))
		benchServe(b, a, req)
	})
}
