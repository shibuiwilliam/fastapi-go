package jsonx

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

type benchItem struct {
	ID    int      `json:"id"`
	Name  string   `json:"name"`
	Price float64  `json:"price"`
	Tags  []string `json:"tags"`
	Owner *struct {
		Name string `json:"name"`
	} `json:"owner"`
}

var benchValue = benchItem{ID: 7, Name: "Foo <bar> & é", Price: 12.5, Tags: []string{"a", "b", "c"}}

const benchDoc = `{"id":7,"name":"Foo","price":12.5,"tags":["a","b","c"],"owner":null,"nested":{"x":[1,2,3,{"y":"z"}],"flag":true,"none":null},"text":"hello \"world\" é"}`

func benchOpenAPI() *Object {
	paths := NewObject()
	for _, p := range []string{"/items", "/items/{id}", "/users", "/users/{id}", "/health"} {
		op := NewObject(
			Member{"summary", "Read Item"},
			Member{"operationId", "read_item" + p},
			Member{"parameters", []any{NewObject(Member{"name", "id"}, Member{"in", "path"}, Member{"required", true},
				Member{"schema", NewObject(Member{"type", "integer"}, Member{"minimum", 1.0}, Member{"title", "Id"})})}},
			Member{"responses", NewObject(Member{"200", NewObject(Member{"description", "Successful Response"})})},
		)
		paths.Set(p, NewObject(Member{"get", op}))
	}
	return NewObject(Member{"openapi", "3.1.0"}, Member{"info", NewObject(Member{"title", "API"}, Member{"version", "0.1.0"})}, Member{"paths", paths})
}

func BenchmarkMarshal(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Marshal(&benchValue); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkMarshalStd(b *testing.B) { // baseline: plain encoding/json
	b.ReportAllocs()
	for b.Loop() {
		if _, err := json.Marshal(&benchValue); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkAppendMarshal(b *testing.B) {
	b.ReportAllocs()
	buf := make([]byte, 0, 256)
	for b.Loop() {
		var err error
		if buf, err = AppendMarshal(buf[:0], &benchValue); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkAppendString(b *testing.B) {
	s := strings.Repeat("hello world ", 20)
	b.ReportAllocs()
	buf := make([]byte, 0, 512)
	for b.Loop() {
		buf = AppendString(buf[:0], s)
	}
}

func BenchmarkAppendPyFloat(b *testing.B) {
	b.ReportAllocs()
	buf := make([]byte, 0, 32)
	for b.Loop() {
		buf, _ = AppendPyFloat(buf[:0], 12345.678)
	}
}

func BenchmarkObjectMarshal(b *testing.B) {
	o := benchOpenAPI()
	b.ReportAllocs()
	buf := make([]byte, 0, 4096)
	for b.Loop() {
		var err error
		if buf, err = o.AppendJSON(buf[:0]); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkParse(b *testing.B) {
	data := []byte(benchDoc)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Parse(data); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkParseStd(b *testing.B) {
	data := []byte(benchDoc)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	for b.Loop() {
		var v any
		if err := json.Unmarshal(data, &v); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkParseOrdered(b *testing.B) {
	data := []byte(benchDoc)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	for b.Loop() {
		if _, err := ParseOrdered(data); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkValid(b *testing.B) {
	data := []byte(benchDoc)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	for b.Loop() {
		if err := Valid(data); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkStripNulls(b *testing.B) {
	data := []byte(benchDoc)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	for b.Loop() {
		if _, err := StripNulls(data); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkStripNullsLarge(b *testing.B) {
	data, err := benchOpenAPI().MarshalJSON()
	if err != nil {
		b.Fatal(err)
	}
	data = bytes.ReplaceAll(data, []byte(`"title":"Id"`), []byte(`"title":"Id","default":null`))
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	for b.Loop() {
		if _, err := StripNulls(data); err != nil {
			b.Fatal(err)
		}
	}
}
