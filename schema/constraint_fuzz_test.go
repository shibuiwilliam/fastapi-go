package schema

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// FuzzConstraints runs arbitrary text through every constrained type of the golden:
// as a string parameter (SetFromString) and as a JSON value (Decode). It must not
// panic, give the same answer twice, and name only error types of the catalog; and
// a value that passed is a value ValidateValue accepts, so that the one check and
// the check of a stored value agree.
func FuzzConstraints(f *testing.F) {
	for _, s := range []string{"", "0", "1", "-1", "5", "10", "100", "127", "128", "255", "256", "1e3", "1.5", "0.1",
		"0.30000000001", "nan", "inf", "-inf", "abc", "ab", "abcd", "abcde", "٣٣", "日本語", "😀😀😀", "a b",
		"2020-01-01", "2020-01-01T00:00:00Z", "2019-12-31T23:59:59Z", "1577836800", "1577836800.5", "PT5S", "PT6S",
		"-PT3S", "http://example.com", "http://example.com/a/very/long/path/that/is/long", "99999999999999999999",
		"-99999999999999999999", `"abc"`, `[1,2,3,4]`, `{"a":1,"b":2,"c":3}`, `{"a":1,"b":"ab"}`, `["a","b"]`, "null"} {
		f.Add(s, uint8(0))
		f.Add(s, uint8(7))
		f.Add(s, uint8(21))
	}
	node, err := Compile(reflect.TypeFor[cgFields]())
	if err != nil {
		f.Fatal(err)
	}
	var nodes []*Type
	for _, fl := range node.Fields {
		nodes = append(nodes, fl.Type)
	}
	model, err := Compile(reflect.TypeFor[cgModel]())
	if err != nil {
		f.Fatal(err)
	}
	nodes = append(nodes, model)
	decs := make([]*Decoder, len(nodes))
	for i, n := range nodes {
		decs[i], err = n.Decoder()
		if err != nil {
			f.Fatal(err)
		}
	}
	f.Fuzz(func(t *testing.T, in string, which uint8) {
		i := int(which) % len(nodes)
		typ, dec := nodes[i], decs[i]

		check := func(path string, errs []ErrorDetail) {
			for _, e := range errs {
				if lookupError(e.Type) == nil {
					t.Fatalf("%s: unknown error type %q", path, e.Type)
				}
			}
		}
		run := func() (string, []ErrorDetail, reflect.Value) {
			if stringConvertible(typ) {
				dst := reflect.New(typ.GoType).Elem()
				var errs []ErrorDetail
				if e := typ.SetFromString(dst, in); e != nil {
					errs = []ErrorDetail{*e}
				}
				check("string", errs)
				if errs == nil {
					if vs := typ.ValidateValue(dst, in, nil); vs != nil {
						t.Fatalf("SetFromString(%q) passed %v but ValidateValue says %v", in, typ.GoType, vs)
					}
				}
				b, _ := json.Marshal(errs)
				return string(b), errs, dst
			}
			return "", nil, reflect.Value{}
		}
		a, _, got := run()
		b, _, _ := run()
		if a != b {
			t.Fatalf("not deterministic: %s vs %s", a, b)
		}
		if stringConvertible(typ) {
			// a string parameter and the same text as a JSON string are one conversion
			dst := reflect.New(typ.GoType).Elem()
			errs := dec.Decode(dst, in, nil)
			check("decode string", errs)
			eb, _ := json.Marshal(errs)
			if string(eb) != a && (a != "null" || len(errs) != 0) {
				t.Fatalf("SetFromString(%q) gives %s, Decode of the JSON string gives %s", in, a, eb)
			}
			if errs == nil {
				gb, _ := json.Marshal(encodeConstraintValue(got))
				db, _ := json.Marshal(encodeConstraintValue(dst))
				if string(gb) != string(db) {
					t.Fatalf("SetFromString(%q) stores %s, Decode stores %s", in, gb, db)
				}
			}
		}

		v, err := jsonx.ParseOrdered([]byte(in))
		if err != nil {
			return
		}
		decode := func() string {
			dst := reflect.New(typ.GoType).Elem()
			errs := dec.Decode(dst, v, nil)
			check("decode", errs)
			if errs == nil && typ.Kind != KindStruct {
				if vs := typ.ValidateValue(dst, v, nil); vs != nil {
					t.Fatalf("Decode(%q) passed %v but ValidateValue says %v", in, typ.GoType, vs)
				}
			}
			b, _ := json.Marshal(errs)
			return string(b)
		}
		if x, y := decode(), decode(); x != y {
			t.Fatalf("decode not deterministic: %s vs %s", x, y)
		}
	})
}
