package graphql

import (
	"context"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/graphql/internal/exec"
)

type bRow struct {
	ID   int      `json:"id"`
	Name string   `json:"name"`
	Tags []string `json:"tags"`
}

func benchSchema(rows int) *Schema {
	s := NewSchema()
	data := make([]bRow, rows)
	for i := range data {
		data[i] = bRow{ID: i, Name: "row", Tags: []string{"a", "b"}}
	}
	Query(s, "rows", func(ctx context.Context, in struct{}) ([]bRow, error) { return data, nil })
	Query(s, "one", func(ctx context.Context, in struct{}) (bRow, error) { return data[0], nil })
	Field[bRow](s, "upper", func(ctx context.Context, src *bRow, in struct{}) (string, error) { return "ROW", nil })
	return s
}

// A list of 1000 objects whose fields are struct members: no goroutine, no resolver.
func BenchmarkExecuteStructFields(b *testing.B) {
	e := engineOf(b, benchSchema(1000))
	req := exec.Request{Query: `{ rows { id name tags } }`}
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		if r := e.Execute(ctx, req); len(r.Errors) > 0 {
			b.Fatal(r.Errors[0])
		}
	}
}

// 1000 objects with a field resolver each: one task per element.
func BenchmarkExecuteFieldResolvers(b *testing.B) {
	e := engineOf(b, benchSchema(1000))
	req := exec.Request{Query: `{ rows { id upper } }`}
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		if r := e.Execute(ctx, req); len(r.Errors) > 0 {
			b.Fatal(r.Errors[0])
		}
	}
}

// The smallest operation: one root resolver, a cached document.
func BenchmarkExecuteSmall(b *testing.B) {
	e := engineOf(b, benchSchema(1))
	req := exec.Request{Query: `{ one { id name } }`}
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		if r := e.Execute(ctx, req); len(r.Errors) > 0 {
			b.Fatal(r.Errors[0])
		}
	}
}

func BenchmarkExecuteWithVariables(b *testing.B) {
	e := engineOf(b, executorSchema())
	req := exec.Request{Query: `query ($size: Int) { a b pic(size: $size) deep { a deeper { a b } } }`, Variables: map[string]any{"size": 100}}
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		if r := e.Execute(ctx, req); len(r.Errors) > 0 {
			b.Fatal(r.Errors[0])
		}
	}
}
