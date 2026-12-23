package schema

import (
	"reflect"
	"testing"
	"time"
)

type benchPlain struct {
	I int32         `json:"i"`
	U uint8         `json:"u"`
	F float64       `json:"f"`
	S string        `json:"s"`
	L []int8        `json:"l"`
	D time.Duration `json:"d"`
}

type benchConstrained struct {
	I int32         `json:"i" ge:"1" le:"1000" multiple_of:"1"`
	U uint8         `json:"u" gt:"0"`
	F float64       `json:"f" ge:"0.5" multiple_of:"0.25"`
	S string        `json:"s" min_length:"2" max_length:"20" pattern:"^[a-z ]+$"`
	L []int8        `json:"l" min_length:"1" max_length:"8"`
	D time.Duration `json:"d" le:"3600"`
}

var benchConstraintInput = map[string]any{
	"i": int64(42), "u": int64(7), "f": 1.5, "s": "hello world", "l": []any{int64(1), int64(2), int64(3)}, "d": int64(5),
}

// TestConstraintDecodeAddsNoAllocations compares the decode of a model with and
// without constraint tags: the checks of a value that passes allocate nothing.
func TestConstraintDecodeAddsNoAllocations(t *testing.T) {
	plainNode, _ := Compile(reflect.TypeFor[benchPlain]())
	consNode, _ := Compile(reflect.TypeFor[benchConstrained]())
	plain, err := plainNode.Decoder()
	if err != nil {
		t.Fatal(err)
	}
	cons, err := consNode.Decoder()
	if err != nil {
		t.Fatal(err)
	}
	run := func(dec *Decoder, typ reflect.Type) float64 {
		dst := reflect.New(typ).Elem()
		if errs := dec.Decode(dst, benchConstraintInput, nil); errs != nil {
			t.Fatalf("%v", errs)
		}
		return testing.AllocsPerRun(200, func() { _ = dec.Decode(dst, benchConstraintInput, nil) })
	}
	a, b := run(plain, plainNode.GoType), run(cons, consNode.GoType)
	if b > a {
		t.Errorf("%v allocs per Decode with constraints, %v without", b, a)
	}
}

func BenchmarkConstraintDecode(b *testing.B) {
	for _, tt := range []struct {
		name string
		typ  reflect.Type
	}{{"plain", reflect.TypeFor[benchPlain]()}, {"constrained", reflect.TypeFor[benchConstrained]()}} {
		node, _ := Compile(tt.typ)
		dec, err := node.Decoder()
		if err != nil {
			b.Fatal(err)
		}
		dst := reflect.New(tt.typ).Elem()
		b.Run(tt.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if errs := dec.Decode(dst, benchConstraintInput, nil); errs != nil {
					b.Fatal(errs)
				}
			}
		})
	}
}

func BenchmarkConstraintSetFromString(b *testing.B) {
	node, _ := Compile(reflect.TypeFor[benchConstrained]())
	for _, c := range []struct{ field, in string }{
		{"i", "42"}, {"u", "7"}, {"f", "1.5"}, {"s", "hello world"}, {"d", "PT5S"},
	} {
		typ := node.FieldByName(c.field).Type
		dst := reflect.New(typ.GoType).Elem()
		b.Run(c.field, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if e := typ.SetFromString(dst, c.in); e != nil {
					b.Fatal(e)
				}
			}
		})
	}
}

func BenchmarkConstraintSetFromStringFailure(b *testing.B) {
	node, _ := Compile(reflect.TypeFor[benchConstrained]())
	typ := node.FieldByName("i").Type
	dst := reflect.New(typ.GoType).Elem()
	b.ReportAllocs()
	for b.Loop() {
		if e := typ.SetFromString(dst, "0"); e == nil {
			b.Fatal("passed")
		}
	}
}
