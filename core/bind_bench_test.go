package core

import (
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/params"
)

type benchBody struct {
	Name  string   `json:"name" min_length:"1"`
	Price float64  `json:"price" gt:"0"`
	Tax   *float64 `json:"tax"`
	Tags  []string `json:"tags"`
}

type benchIn struct {
	ID    int       `path:"item_id" ge:"1"`
	Q     *string   `query:"q" max_length:"50"`
	Limit int       `query:"limit" default:"10" le:"100"`
	Token string    `header:"x-token"`
	Sess  *string   `cookie:"session"`
	Item  benchBody `body:"item"`
}

type benchQueryOnly struct {
	ID    int     `path:"item_id" ge:"1"`
	Q     *string `query:"q" max_length:"50"`
	Limit int     `query:"limit" default:"10" le:"100"`
}

func benchBind[T any](b *testing.B, mk func() *Request) {
	dep, err := params.DependantOf(reflect.TypeFor[T]())
	if err != nil {
		b.Fatal(err)
	}
	if err := dep.Prepare(); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		req := mk()
		res, err := params.BindInput(req, dep, params.BindOptions{})
		if err != nil || len(res.Errs) > 0 {
			b.Fatalf("err = %v, errs = %v", err, res.Errs)
		}
	}
}

func benchRequest(method, target, body string, hdr ...string) func() *Request {
	return func() *Request {
		r := httptest.NewRequest(method, target, strings.NewReader(body))
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		return withPath(NewRequest(r), map[string]string{"item_id": "7"})
	}
}

func withPath(r *Request, params map[string]string) *Request {
	return r.withConn(&conninfo.Info{PathParams: params})
}

func BenchmarkBindQueryOnly(b *testing.B) {
	benchBind[benchQueryOnly](b, benchRequest("GET", "/items/7?q=hello&limit=20", ""))
}

func BenchmarkBindFullRequest(b *testing.B) {
	benchBind[benchIn](b, benchRequest("POST", "/items/7?q=hello&limit=20",
		`{"name":"Foo","price":1.5,"tax":0.1,"tags":["a","b"]}`,
		"Content-Type", "application/json", "X-Token", "secret", "Cookie", "session=abc"))
}

// BenchmarkBindBaseline is the cost of building the request itself, which the
// two benchmarks above include.
func BenchmarkBindBaseline(b *testing.B) {
	mk := benchRequest("POST", "/items/7?q=hello&limit=20", `{}`, "Content-Type", "application/json")
	b.ReportAllocs()
	for b.Loop() {
		_ = mk()
	}
}

type benchBase struct {
	Limit int `query:"limit" default:"10"`
}

type benchEmbedded struct {
	benchBase
	Q  *string `query:"q"`
	ID int     `path:"item_id"`
}

// BenchmarkBindEmbeddedFields: fields reached through an embedded struct (the slot
// walks the index path without allocating).
func BenchmarkBindEmbeddedFields(b *testing.B) {
	benchBind[benchEmbedded](b, benchRequest("GET", "/items/7?q=hello&limit=20", ""))
}
