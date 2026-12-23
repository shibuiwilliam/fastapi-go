package schema

import (
	"reflect"
	"testing"
)

type (
	bdScalar struct {
		V Union2[int, string] `json:"v"`
	}
	bdModels struct {
		V Union2[ugA, ugB] `json:"v"`
	}
	bdFour struct {
		V Union4[ugA, ugB, ugItem, ugCat] `json:"v"`
	}
	bdTagged struct {
		V Union2[ugCat, ugDog] `json:"v" discriminator:"pet_type"`
	}
	bdPlain struct {
		V int    `json:"v"`
		W string `json:"w"`
	}
)

// BenchmarkDecodeUnion measures the union decoder against the same shape without a
// union (bdPlain): the cost of trying the members is what the numbers show.
func BenchmarkDecodeUnion(b *testing.B) {
	cases := []struct {
		name string
		typ  reflect.Type
		in   string
	}{
		{"plain", reflect.TypeFor[bdPlain](), `{"v": 1, "w": "x"}`},
		{"scalar_int", reflect.TypeFor[bdScalar](), `{"v": 1}`},
		{"scalar_str", reflect.TypeFor[bdScalar](), `{"v": "abc"}`},
		{"models2_second", reflect.TypeFor[bdModels](), `{"v": {"x": "abc"}}`},
		{"models4_strict_tie", reflect.TypeFor[bdFour](), `{"v": {"x": 1}}`},
		{"tagged", reflect.TypeFor[bdTagged](), `{"v": {"pet_type": "dog", "barks": 1.5}}`},
		{"scalar_fail", reflect.TypeFor[bdScalar](), `{"v": []}`},
	}
	for _, c := range cases {
		b.Run(c.name, func(b *testing.B) {
			ct, err := Compile(c.typ)
			if err != nil {
				b.Fatal(err)
			}
			dec, err := ct.Decoder()
			if err != nil {
				b.Fatal(err)
			}
			tree, err := ParseJSON([]byte(c.in))
			if err != nil {
				b.Fatal(err)
			}
			dst := reflect.New(c.typ).Elem()
			b.ReportAllocs()
			for b.Loop() {
				dec.Decode(dst, tree, nil)
			}
		})
	}
}
