package compat_test

import (
	"context"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/compat/golden"
)

// TestOpenAPIAgainstGolden compares App.OpenAPIJSON of the Go ports with the
// openapi.json that real FastAPI wrote for the specification app of the case (key order
// included). Ports are declared here because examples/* are package main. The /openapi.json
// route itself is not served yet (P4-04), so the document is taken from the app.
//
// The OpenAPI generator is also compared with real FastAPI on 27 apps of every shape in
// core/testdata/openapi_golden.json.gz (core/openapi_golden_test.go).
func TestOpenAPIAgainstGolden(t *testing.T) {
	ports := map[string]func() *fastapi.App{
		"first-steps/001": func() *fastapi.App {
			app := fastapi.New()
			fastapi.Get(app, "/", func(context.Context, struct{}) (any, error) {
				return map[string]string{"message": "Hello World"}, nil
			}, fastapi.Name("root"))
			return app
		},
	}
	byName := map[string]*golden.Case{}
	for _, c := range loadAll(t) {
		byName[c.Name] = c
	}
	for name, mk := range ports {
		t.Run(name, func(t *testing.T) {
			c := byName[name]
			if c == nil {
				t.Fatalf("no case %q", name)
			}
			got, err := mk().OpenAPIJSON()
			if err != nil {
				t.Fatal(err)
			}
			if diffs := golden.CompareOpenAPI(c.OpenAPI, got); len(diffs) != 0 {
				t.Errorf("openapi.json differs from FastAPI's:\n%v\ngot %s", diffs, got)
			}
		})
	}
}
