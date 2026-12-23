package core

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
)

// BenchmarkMountDispatch measures the router with mounts: the request goes through
// the router of the App only (a conninfo.Info is installed once and reset, as in
// BenchmarkDispatcher), so the numbers are the cost of the mount and not of the
// stack around it. "raw route" is the comparison: the same path served by AddRoute.
//
//   - "net/http handler" pays for the request copy that gives the handler the rest
//     of the path (two allocations), and for the root path;
//   - "sub-app" hands the request to an App as it is, which builds its own
//     conninfo.Info (the cost of a sub-application, not of the mount);
//   - "host" matches the Host header only.
func BenchmarkMountDispatch(b *testing.B) {
	nop := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	sub := New()
	sub.AddRoute("/items/{id}", nil, nop)
	a := benchRouterApp(b)
	a.AddRoute("/raw/items/{id}", nil, nop)
	a.Mount("/static", nop)
	a.Mount("/{tenant}/api", nop)
	a.Mount("/sub", sub)
	a.Host("{x}.example.org", nop)
	if err := a.Build(); err != nil {
		b.Fatal(err)
	}
	d, err := a.routerHandler()
	if err != nil {
		b.Fatal(err)
	}
	for _, tc := range []struct{ name, target, host string }{
		{"raw route", "/raw/items/7", ""},
		{"net/http handler", "/static/css/site.css", ""},
		{"net/http handler with parameter", "/acme/api/v1/items", ""},
		{"sub-app", "/sub/items/7", ""},
		{"host", "/nothing/here", "tenant.example.org"},
		{"redirect to the slash", "/static", ""},
	} {
		b.Run(tc.name, func(b *testing.B) {
			ci := &conninfo.Info{}
			req := conninfo.With(httptest.NewRequest("GET", tc.target, nil), ci)
			if tc.host != "" {
				req.Host = tc.host
			}
			w := &discardWriter{h: http.Header{}}
			b.ReportAllocs()
			for b.Loop() {
				clear(w.h)
				*ci = conninfo.Info{}
				d.ServeHTTP(w, req)
			}
		})
	}
}
