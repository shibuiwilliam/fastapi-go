package fastapitest_test

import (
	"context"
	"net/http"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

func BenchmarkGetPlainHandler(b *testing.B) {
	c := fastapitest.New(b, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("ok"))
	}))
	b.ReportAllocs()
	for b.Loop() {
		c.Get("/")
	}
}

func BenchmarkGetApp(b *testing.B) {
	app := fastapi.New()
	fastapi.Get(app, "/", func(ctx context.Context, _ struct{}) (any, error) {
		return map[string]string{"message": "Hello World"}, nil
	}, fastapi.Name("root"))
	c := fastapitest.New(b, app)
	b.ReportAllocs()
	for b.Loop() {
		c.Get("/")
	}
}

func BenchmarkPostJSONApp(b *testing.B) {
	app := fastapi.New()
	type item struct {
		Name  string  `json:"name"`
		Price float64 `json:"price"`
	}
	fastapi.Post(app, "/items", func(ctx context.Context, in struct {
		Body item `body:""`
	}) (item, error) {
		return in.Body, nil
	}, fastapi.Name("create"))
	c := fastapitest.New(b, app)
	b.ReportAllocs()
	for b.Loop() {
		c.Post("/items", fastapitest.JSON(item{"Foo", 1.5}))
	}
}
