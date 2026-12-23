package core

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
)

type (
	ofModel struct {
		Name  string   `json:"name"`
		Price float64  `json:"price" gt:"0"`
		Tags  []string `json:"tags" default:"[]"`
		Next  *ofModel `json:"next"`
	}
	ofOther struct {
		ID    int      `json:"id"`
		Model ofModel  `json:"model"`
		Opt   *ofModel `json:"opt"`
	}
)

// ofPool is the registrations the fuzz test combines: every kind of input and output the
// generator knows. n is the route number, flags choose the options.
var ofPool = []func(r Registrar, n int, opts []RouteOption){
	func(r Registrar, n int, o []RouteOption) { oafAdd[oatNone, any](r, "", n, o) },
	func(r Registrar, n int, o []RouteOption) {
		oafAdd[struct {
			ID int `path:"id" ge:"1"`
		}, ofModel](r, "/{id}", n, o)
	},
	func(r Registrar, n int, o []RouteOption) {
		oafAdd[struct {
			Q    *string   `query:"q" max_length:"5"`
			L    []int     `query:"l" default:"[]"`
			H    string    `header:""`
			C    *int      `cookie:"c"`
			Tags *[]string `query:"tags"`
		}, []ofModel](r, "", n, o)
	},
	func(r Registrar, n int, o []RouteOption) {
		oafAdd[struct {
			M ofModel `body:""`
		}, ofOther](r, "", n, o)
	},
	func(r Registrar, n int, o []RouteOption) {
		oafAdd[struct {
			A ofModel  `body:""`
			B *ofOther `body:""`
			N int      `body:"" gt:"0"`
		}, any](r, "", n, o)
	},
	func(r Registrar, n int, o []RouteOption) {
		oafAdd[struct {
			U string `form:"u"`
			P string `form:"p"`
		}, any](r, "", n, o)
	},
	func(r Registrar, n int, o []RouteOption) {
		oafAdd[struct {
			F  *datastructures.UploadFile   `file:"f"`
			Fs []*datastructures.UploadFile `file:"fs,optional"`
			B  []byte                       `file:"b"`
			T  string                       `form:"t"`
		}, map[string]ofModel](r, "", n, o)
	},
	func(r Registrar, n int, o []RouteOption) {
		oafAdd[struct {
			Q ofQueryModel `query:""`
		}, any](r, "", n, o)
	},
}

type ofQueryModel struct {
	A string  `json:"a"`
	B *int    `json:"b"`
	C []int64 `json:"c" default:"[]"`
}

func oafAdd[In, Out any](r Registrar, suffix string, n int, opts []RouteOption) {
	Get(r, fmt.Sprintf("/r%d%s", n, suffix), oatHandler[In, Out], append([]RouteOption{Name(fmt.Sprintf("r%d", n))}, opts...)...)
}

// ofOptions decodes the option bits of a route.
func ofOptions(b byte) []RouteOption {
	var o []RouteOption
	if b&1 != 0 {
		o = append(o, Tags("t1", "t2"))
	}
	if b&2 != 0 {
		o = append(o, Deprecated(true))
	}
	if b&4 != 0 {
		o = append(o, Responses(map[string]ResponseSpec{"404": {Model: reflect.TypeFor[ofModel](), Description: "nf"}, "4XX": {}}))
	}
	if b&8 != 0 {
		o = append(o, Status(201))
	}
	if b&16 != 0 {
		o = append(o, OpenAPIExtra(map[string]any{"x-n": 1, "tags": []any{"extra"}}))
	}
	if b&32 != 0 {
		o = append(o, ResponseClass[responses.HTMLResponse]())
	}
	if b&64 != 0 {
		o = append(o, Summary("s"), Description("d\fcut"), ResponseDescription("rd"))
	}
	return o
}

func ofRefs(t *testing.T, v any, refs *[]string) {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			if s, ok := e.(string); ok && k == "$ref" {
				*refs = append(*refs, s)
			}
			ofRefs(t, e, refs)
		}
	case []any:
		for _, e := range x {
			ofRefs(t, e, refs)
		}
	}
}

// FuzzOpenAPIGenerate builds apps of random routes: the generator must not panic, the
// document must be valid JSON that the model accepts again, and every $ref must name a
// component.
func FuzzOpenAPIGenerate(f *testing.F) {
	f.Add([]byte{0, 1, 2, 3, 4, 5, 6, 7})
	f.Add([]byte{0xff, 0xfe, 0x7d, 0x3b, 0x11, 0x22})
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 24 {
			data = data[:24]
		}
		a := New()
		for i := 0; i+1 < len(data); i += 2 {
			ofPool[int(data[i])%len(ofPool)](a, i/2, ofOptions(data[i+1]))
		}
		b, err := a.OpenAPIJSON()
		if err != nil {
			t.Fatalf("OpenAPIJSON: %v", err)
		}
		if !json.Valid(b) {
			t.Fatalf("invalid JSON: %s", b)
		}
		var doc map[string]any
		if err := json.Unmarshal(b, &doc); err != nil {
			t.Fatal(err)
		}
		var refs []string
		ofRefs(t, doc, &refs)
		schemas := map[string]any{}
		if c, ok := doc["components"].(map[string]any); ok {
			schemas, _ = c["schemas"].(map[string]any)
		}
		for _, r := range refs {
			name, ok := strings.CutPrefix(r, "#/components/schemas/")
			if !ok {
				t.Fatalf("a $ref outside components.schemas: %q", r)
			}
			if _, ok := schemas[name]; !ok {
				t.Fatalf("$ref %q does not resolve", r)
			}
		}
	})
}

// BenchmarkOpenAPI1000Routes is the cost of generating the document of 1000 routes (Build
// time only; the result is cached).
func BenchmarkOpenAPI1000Routes(b *testing.B) {
	a := New()
	for i := range 1000 {
		ofPool[i%len(ofPool)](a, i, ofOptions(byte(i*37)))
	}
	if err := a.Build(); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := a.generateOpenAPI(); err != nil {
			b.Fatal(err)
		}
	}
}
