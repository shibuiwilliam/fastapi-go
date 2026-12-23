package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
)

func docsBenchApp(b *testing.B) *App {
	b.Helper()
	a := New()
	for _, p := range []string{"/a", "/b", "/c", "/d"} {
		Get(a, p+"/{id}", func(context.Context, struct {
			ID int `path:"id"`
		}) (oatItem, error) {
			return oatItem{}, nil
		}, Name("n"+p[1:]))
	}
	if err := a.Build(); err != nil {
		b.Fatal(err)
	}
	return a
}

// BenchmarkOpenAPIEndpoint is GET /openapi.json served from the cached bytes: the allocations
// are the ones of the response, not of the document.
func BenchmarkOpenAPIEndpoint(b *testing.B) {
	a := docsBenchApp(b)
	req := httptest.NewRequest(http.MethodGet, "/openapi.json", nil)
	rec := httptest.NewRecorder()
	b.ReportAllocs()
	for b.Loop() {
		rec.Body.Reset()
		a.ServeHTTP(rec, req)
	}
}

// BenchmarkOpenAPIEndpointRootPath is the same with a root path: its bytes are cached too.
func BenchmarkOpenAPIEndpointRootPath(b *testing.B) {
	a := docsBenchApp(b)
	req := conninfo.With(httptest.NewRequest(http.MethodGet, "/openapi.json", nil), &conninfo.Info{RootPath: "/api/v1"})
	rec := httptest.NewRecorder()
	b.ReportAllocs()
	for b.Loop() {
		rec.Body.Reset()
		a.ServeHTTP(rec, req)
	}
}

// BenchmarkOpenAPIJSONRegenerate is what every request cost before the cache: the
// serialisation of the document.
func BenchmarkOpenAPIJSONRegenerate(b *testing.B) {
	a := docsBenchApp(b)
	doc, err := a.OpenAPI()
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := doc.AppendJSON(nil); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSwaggerUIPage(b *testing.B) {
	a := docsBenchApp(b)
	req := httptest.NewRequest(http.MethodGet, "/docs", nil)
	rec := httptest.NewRecorder()
	b.ReportAllocs()
	for b.Loop() {
		rec.Body.Reset()
		a.ServeHTTP(rec, req)
	}
}
