package schema

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// The encoding/json cases are for orientation only: they decode without
// validating and without collecting errors, so they are not a like for like
// comparison. Decoding is two passes (parse to a value tree, then assign); P13-02
// adds DecodeJSON, which fuses them for a document that needs no conversion
// ("parse+decode" is ValidateJSON, which takes it; "parse+tree+decode" is the two passes).

type benchItem struct {
	ID    int32    `json:"id"`
	Name  string   `json:"name"`
	Price float64  `json:"price"`
	Tags  []string `json:"tags"`
	Tax   *float64 `json:"tax"`
}

type benchBody struct {
	Order int32       `json:"order"`
	Note  *string     `json:"note"`
	Items []benchItem `json:"items"`
}

func benchJSON(items int) []byte {
	var b strings.Builder
	b.WriteString(`{"order": 7, "note": "hello", "items": [`)
	for i := 0; i < items; i++ {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, `{"id": %d, "name": "item %d", "price": %d.25, "tags": ["a", "b", "c"], "tax": 0.5}`, i, i, i)
	}
	b.WriteString(`]}`)
	return []byte(b.String())
}

func BenchmarkDecode(b *testing.B) {
	for _, n := range []int{1, 100} {
		data := benchJSON(n)
		node, _ := Compile(reflect.TypeFor[benchBody]())
		dec, err := node.Decoder()
		if err != nil {
			b.Fatal(err)
		}
		tree, err := jsonx.ParseOrdered(data)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(fmt.Sprintf("tree/items=%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				var out benchBody
				if errs := dec.Decode(reflect.ValueOf(&out).Elem(), tree, nil); errs != nil {
					b.Fatal(errs)
				}
			}
		})
		a, _ := NewTypeAdapter[benchBody]()
		b.Run(fmt.Sprintf("parse+tree+decode/items=%d", n), func(b *testing.B) {
			// the path of a document that DecodeJSON does not take: the value tree, then the decoder
			b.SetBytes(int64(len(data)))
			b.ReportAllocs()
			for b.Loop() {
				v, err := ParseJSON(data)
				if err != nil {
					b.Fatal(err)
				}
				var out benchBody
				if errs := dec.Decode(reflect.ValueOf(&out).Elem(), v, nil); errs != nil {
					b.Fatal(errs)
				}
			}
		})
		b.Run(fmt.Sprintf("parse+decode/items=%d", n), func(b *testing.B) {
			b.SetBytes(int64(len(data)))
			b.ReportAllocs()
			for b.Loop() {
				if _, err := a.ValidateJSON(data); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(fmt.Sprintf("encoding-json/items=%d", n), func(b *testing.B) {
			b.SetBytes(int64(len(data)))
			b.ReportAllocs()
			for b.Loop() {
				var out benchBody
				if err := json.Unmarshal(data, &out); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkDecodeErrors(b *testing.B) {
	data := []byte(`{"order": "x", "items": [{"id": "a", "name": 1, "price": "p", "tags": [1, 2]}, {}, 5]}`)
	a, _ := NewTypeAdapter[benchBody]()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := a.ValidateJSON(data); err == nil {
			b.Fatal("want errors")
		}
	}
}

func BenchmarkDecodeScalarList(b *testing.B) {
	var sb strings.Builder
	sb.WriteByte('[')
	for i := 0; i < 1000; i++ {
		if i > 0 {
			sb.WriteByte(',')
		}
		fmt.Fprintf(&sb, "%d", i)
	}
	sb.WriteByte(']')
	data := []byte(sb.String())
	a, _ := NewTypeAdapter[[]int32]()
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	for b.Loop() {
		if _, err := a.ValidateJSON(data); err != nil {
			b.Fatal(err)
		}
	}
}
