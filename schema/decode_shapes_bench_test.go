package schema

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// Benchmarks for the decode side by body shape (P1-13): small, medium and large
// documents, deep nesting, scalar arrays and maps, and the parallel case.
//
// As in decode_bench_test.go the encoding/json cases are orientation only. They
// neither validate nor collect errors, so they are not a like for like
// comparison and must not be quoted as a speed-up claim.
//
// Decode plus constraint validation (gt, min_length, ...) is not measured here
// yet: the constraint engine (P1-05) was still in flight when this file was
// written. Add a "decode+validate" group once it is committed.

// shapeSmall is a flat three-field body, the typical "create" payload.
type shapeSmall struct {
	Name  string  `json:"name"`
	Price float64 `json:"price"`
	Qty   int     `json:"qty"`
}

const shapeSmallJSON = `{"name": "widget", "price": 12.5, "qty": 3}`

// shapeNode is a chain of nested objects, to measure depth rather than width.
type shapeNode struct {
	Name  string     `json:"name"`
	Value int        `json:"value"`
	Child *shapeNode `json:"child"`
}

func shapeNestedJSON(depth int) []byte {
	var b strings.Builder
	for i := 0; i < depth; i++ {
		fmt.Fprintf(&b, `{"name": "n%d", "value": %d, "child": `, i, i)
	}
	b.WriteString("null")
	b.WriteString(strings.Repeat("}", depth))
	return []byte(b.String())
}

func shapeJSONArray(n int, elem func(i int) string) []byte {
	var b strings.Builder
	b.WriteByte('[')
	for i := 0; i < n; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(elem(i))
	}
	b.WriteByte(']')
	return []byte(b.String())
}

func shapeJSONMap(n int) []byte {
	var b strings.Builder
	b.WriteByte('{')
	for i := 0; i < n; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `"key%d": %d`, i, i)
	}
	b.WriteByte('}')
	return []byte(b.String())
}

// benchValidateJSON runs ValidateJSON and the encoding/json reference over data.
func benchValidateJSON[T any](b *testing.B, data []byte) {
	b.Helper()
	a, err := NewTypeAdapter[T]()
	if err != nil {
		b.Fatal(err)
	}
	if _, err := a.ValidateJSON(data); err != nil { // the input must be valid, or we measure the error path
		b.Fatal(err)
	}
	b.Run("schema", func(b *testing.B) {
		b.SetBytes(int64(len(data)))
		b.ReportAllocs()
		for b.Loop() {
			if _, err := a.ValidateJSON(data); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("encoding-json", func(b *testing.B) {
		b.SetBytes(int64(len(data)))
		b.ReportAllocs()
		for b.Loop() {
			var out T
			if err := json.Unmarshal(data, &out); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// BenchmarkDecodeBody covers whole-body decoding by document shape and size.
func BenchmarkDecodeBody(b *testing.B) {
	b.Run("small", func(b *testing.B) { benchValidateJSON[shapeSmall](b, []byte(shapeSmallJSON)) })
	for _, n := range []int{10, 1000} {
		b.Run(fmt.Sprintf("items=%d", n), func(b *testing.B) { benchValidateJSON[benchBody](b, benchJSON(n)) })
	}
	for _, d := range []int{4, 16} {
		b.Run(fmt.Sprintf("nested/depth=%d", d), func(b *testing.B) { benchValidateJSON[shapeNode](b, shapeNestedJSON(d)) })
	}
}

// BenchmarkDecodeArray covers arrays of scalars and of strings.
func BenchmarkDecodeArray(b *testing.B) {
	for _, n := range []int{100, 1000} {
		b.Run(fmt.Sprintf("int/n=%d", n), func(b *testing.B) {
			benchValidateJSON[[]int](b, shapeJSONArray(n, func(i int) string { return fmt.Sprint(i) }))
		})
		b.Run(fmt.Sprintf("float64/n=%d", n), func(b *testing.B) {
			benchValidateJSON[[]float64](b, shapeJSONArray(n, func(i int) string { return fmt.Sprintf("%d.25", i) }))
		})
		b.Run(fmt.Sprintf("string/n=%d", n), func(b *testing.B) {
			benchValidateJSON[[]string](b, shapeJSONArray(n, func(i int) string { return fmt.Sprintf("%q", fmt.Sprint("value-", i)) }))
		})
		b.Run(fmt.Sprintf("struct/n=%d", n), func(b *testing.B) {
			benchValidateJSON[[]shapeSmall](b, shapeJSONArray(n, func(int) string { return shapeSmallJSON }))
		})
	}
}

// BenchmarkDecodeMap covers a map with scalar values and the untyped any case.
func BenchmarkDecodeMap(b *testing.B) {
	for _, n := range []int{10, 100} {
		b.Run(fmt.Sprintf("string-int/n=%d", n), func(b *testing.B) {
			benchValidateJSON[map[string]int](b, shapeJSONMap(n))
		})
	}
	b.Run("any/items=10", func(b *testing.B) { benchValidateJSON[map[string]any](b, benchJSON(10)) })
}

// BenchmarkDecodeParallel decodes the same medium body from GOMAXPROCS goroutines,
// to see whether decoding scales (shared plans, no global lock). Compare ns/op
// with the sequential items=10 case: it should fall roughly by the core count.
func BenchmarkDecodeParallel(b *testing.B) {
	data := benchJSON(10)
	a, err := NewTypeAdapter[benchBody]()
	if err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if _, err := a.ValidateJSON(data); err != nil {
				b.Error(err)
				return
			}
		}
	})
}
