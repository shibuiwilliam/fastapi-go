package schema

import (
	"reflect"
	"testing"
)

type (
	fdWrapSmart struct {
		V Union3[int, string, []int] `json:"v"`
		M Union3[ugA, ugB, ugItem]   `json:"m"`
		O *Union2[bool, float64]     `json:"o"`
	}
	fdWrapL2R struct {
		V Union3[int, string, []int] `json:"v" union_mode:"left_to_right"`
		M Union3[ugA, ugB, ugItem]   `json:"m" union_mode:"left_to_right"`
		O *Union2[bool, float64]     `json:"o" union_mode:"left_to_right"`
	}
	fdList struct {
		L []Union2[ugMCat, ugMDog]      `json:"l"`
		D map[string]Union2[int, []int] `json:"d"`
	}
)

var fdPool = []reflect.Type{
	reflect.TypeFor[Union2[int, string]](), reflect.TypeFor[Union2[string, int]](), reflect.TypeFor[Union3[bool, int, string]](),
	reflect.TypeFor[Union2[ugCat, ugDog]](), reflect.TypeFor[Union2[ugMCat, ugMDog]](), reflect.TypeFor[Union3[ugMCat, ugMDog, ugMBird]](),
	reflect.TypeFor[Union2[ugMV1, ugMV2]](), reflect.TypeFor[Union2[ugD, ugC]](), reflect.TypeFor[Union2[ugItem, []ugItem]](),
	reflect.TypeFor[*Union3[int, string, []byte]](), reflect.TypeFor[udRec](), reflect.TypeFor[fdWrapSmart](),
	reflect.TypeFor[fdList](), reflect.TypeFor[Union2[[]int, map[string]int]](), reflect.TypeFor[Union2[ugColor, ugPrio]](),
}

// FuzzDecodeUnion decodes arbitrary JSON into a pool of union types. The decoder
// must not panic, must be deterministic, must hold a member of the right type after a
// success, and a smart union and a left_to_right union of the same members must
// agree on whether the input is valid.
func FuzzDecodeUnion(f *testing.F) {
	for _, s := range []string{
		`1`, `"1"`, `[1,2]`, `{"x":1}`, `{"pet_type":"cat","meows":1}`, `{"pet_type":"dog"}`, `{"version":1.0,"a":"x"}`,
		`{"inner":{"a":1,"b":2}}`, `{"v":1,"m":{"x":1},"o":true}`, `{"v":"a","m":{"name":"n","price":1}}`, `null`, `{"c":{"c":{"kind":"x"}}}`,
		`{"l":[{"pet_type":"cat","meows":1}],"d":{"a":[1],"b":2}}`, `"red"`, `300`,
	} {
		for i := range fdPool {
			f.Add([]byte(s), byte(i))
		}
	}
	f.Fuzz(func(t *testing.T, data []byte, sel byte) {
		typ := fdPool[int(sel)%len(fdPool)]
		ct, err := Compile(typ)
		if err != nil {
			t.Skip()
		}
		dec, err := ct.Decoder()
		if err != nil {
			t.Skip()
		}
		tree, err := ParseJSON(data)
		if err != nil {
			t.Skip()
		}
		run := func() (reflect.Value, []ErrorDetail) {
			dst := reflect.New(typ).Elem()
			return dst, dec.Decode(dst, tree, nil)
		}
		dst, errs := run()
		dst2, errs2 := run()
		if (errs == nil) != (errs2 == nil) || len(errs) != len(errs2) {
			t.Fatalf("%v %s: not deterministic: %v / %v", typ, data, errs, errs2)
		}
		if errs == nil {
			if !reflect.DeepEqual(dst.Interface(), dst2.Interface()) {
				t.Fatalf("%v %s: not deterministic: %#v / %#v", typ, data, dst, dst2)
			}
			checkHeldMembers(t, dst, ct)
		} else {
			for _, e := range errs {
				if e.Type == "" || e.Msg == "" {
					t.Fatalf("%v %s: incomplete error %+v", typ, data, e)
				}
			}
		}
		if typ == reflect.TypeFor[fdWrapSmart]() {
			ct2 := mustCompile(t, reflect.TypeFor[fdWrapL2R]())
			dec2, err := ct2.Decoder()
			if err != nil {
				t.Fatal(err)
			}
			dst3 := reflect.New(ct2.GoType).Elem()
			errs3 := dec2.Decode(dst3, tree, nil)
			if (errs == nil) != (errs3 == nil) {
				t.Fatalf("%s: smart %v, left_to_right %v", data, errs, errs3)
			}
		}
	})
}

// checkHeldMembers verifies that every union in a decoded value holds a value of the
// type of its member, and is not empty.
func checkHeldMembers(t *testing.T, v reflect.Value, n *Type) {
	t.Helper()
	switch n.Kind {
	case KindUnion:
		i, held := v.Interface().(unionValue).unionGet()
		if i < 1 || i > len(n.Members) {
			t.Fatalf("%v holds member %d of %d", n.GoType, i, len(n.Members))
		}
		if reflect.TypeOf(held) != n.Members[i-1].GoType {
			t.Fatalf("%v holds a %T in member %d (%v)", n.GoType, held, i, n.Members[i-1].GoType)
		}
		checkHeldMembers(t, reflect.ValueOf(held), n.Members[i-1])
	case KindPtr:
		if !v.IsNil() {
			checkHeldMembers(t, v.Elem(), n.Elem)
		}
	case KindSlice, KindArray:
		for i := range v.Len() {
			checkHeldMembers(t, v.Index(i), n.Elem)
		}
	case KindMap:
		for _, k := range v.MapKeys() {
			checkHeldMembers(t, v.MapIndex(k), n.Elem)
		}
	case KindStruct:
		for _, f := range n.Fields {
			if fv, ok := f.Value(v, false); ok {
				checkHeldMembers(t, fv, f.Type)
			}
		}
	}
}
