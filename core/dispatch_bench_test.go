package core

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
)

// benchRouterApp has 100 static routes, 50 routes with parameters and a few
// with several methods, all raw handlers that do nothing, so that the benchmark
// measures the router and not the handlers.
func benchRouterApp(b testing.TB) *App {
	b.Helper()
	nop := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	a := New()
	for i := range 100 {
		a.AddRoute(fmt.Sprintf("/static%d/list", i), nil, nop)
	}
	for i := range 50 {
		a.AddRoute(fmt.Sprintf("/param%d/{id:int}/items/{name}", i), nil, nop)
	}
	a.AddRoute("/slash/", []string{"GET", "POST"}, nop)
	if err := a.Build(); err != nil {
		b.Fatal(err)
	}
	return a
}

// BenchmarkDispatch runs requests through the whole stack (server-error layer,
// conninfo.Info, router) with a writer that discards. The P2-03 placeholder stack
// answered a 404 in 5 allocs/op (BenchmarkServeHTTPStack/middlewares=0).
func BenchmarkDispatch(b *testing.B) {
	a := benchRouterApp(b)
	for _, tc := range []struct{ name, method, target string }{
		{"static hit", "GET", "/static50/list"},
		{"param hit", "GET", "/param25/12345/items/widget"},
		{"405", "DELETE", "/static50/list"},
		{"404", "GET", "/nothing/here"},
		{"redirect_slashes", "GET", "/slash"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			req := httptest.NewRequest(tc.method, tc.target, nil)
			w := &discardWriter{h: http.Header{}}
			b.ReportAllocs()
			for b.Loop() {
				clear(w.h)
				a.ServeHTTP(w, req)
			}
		})
	}
}

// BenchmarkDispatcher isolates the router: a conninfo.Info is installed once and
// reset for every iteration. The request is reused, so the "param hit" of a raw
// route does not pay for the map that (*http.Request).SetPathValue creates (it
// keeps it between iterations); "param hit, fresh request" builds a request for
// every iteration and shows that cost, which only raw routes have.
func BenchmarkDispatcher(b *testing.B) {
	a := benchRouterApp(b)
	d, err := a.routerHandler()
	if err != nil {
		b.Fatal(err)
	}
	for _, tc := range []struct{ name, method, target string }{
		{"static hit", "GET", "/static50/list"},
		{"param hit", "GET", "/param25/12345/items/widget"},
		{"404", "GET", "/nothing/here"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			ci := &conninfo.Info{}
			req := conninfo.With(httptest.NewRequest(tc.method, tc.target, nil), ci)
			w := &discardWriter{h: http.Header{}}
			// The 404 is an HTTPException that the exception layer answers (it is
			// part of the cost of a 404).
			h := withExceptions(a, d)
			if tc.name != "404" {
				h = d
			}
			b.ReportAllocs()
			for b.Loop() {
				clear(w.h)
				*ci = conninfo.Info{}
				h.ServeHTTP(w, req)
			}
		})
	}
}

func BenchmarkDispatcherFreshRequest(b *testing.B) {
	a := benchRouterApp(b)
	d, err := a.routerHandler()
	if err != nil {
		b.Fatal(err)
	}
	u := &url.URL{Path: "/param25/12345/items/widget"}
	h := http.Header{}
	w := &discardWriter{h: http.Header{}}
	b.ReportAllocs()
	for b.Loop() {
		clear(w.h)
		ci := &conninfo.Info{}
		req := conninfo.With(&http.Request{Method: "GET", URL: u, Host: "example.com", Header: h}, ci)
		d.ServeHTTP(w, req)
	}
}
