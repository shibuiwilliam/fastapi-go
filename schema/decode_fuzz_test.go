package schema

import (
	"bytes"
	"errors"
	"reflect"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
)

// fzModel is a model with scalars, containers, Opt, pointers and a recursive
// member: the shape of a typical request body, without floats and times so that
// a decoded value can be serialized and decoded again to the same value.
type fzModel struct {
	ID    int32            `json:"id"`
	Name  string           `json:"name" default:"anon"`
	Tags  []string         `json:"tags" default:"[]"`
	Count Opt[uint8]       `json:"count"`
	Next  *fzModel         `json:"next"`
	Kids  []fzModel        `json:"kids" default:"[]"`
	M     map[string]int64 `json:"m" default:"{}"`
	Pair  [2]int8          `json:"pair"`
	Flag  *bool            `json:"flag"`
	Any   any              `json:"any" default:"null"`
	Mode  string           `json:"mode" enum:"a,b,c" default:"a"`
}

type fzForbid struct {
	_ struct{} `extra:"forbid"`
	A int      `json:"a"`
	B []string `json:"b"`
}

// locFits reports whether loc can be a location inside a value of type t: names
// of fields, keys of maps, indexes of lists, "[key]" after a map key.
func locFits(t *Type, loc Loc) bool {
	for t.Kind == KindPtr || t.Kind == KindOpt {
		t = t.Elem
	}
	if len(loc) == 0 {
		return true
	}
	switch t.Kind {
	case KindStruct:
		name, ok := loc[0].(string)
		if !ok {
			return false
		}
		f := t.FieldByName(name)
		if f == nil {
			return t.Config.Extra == reflectx.ExtraForbid && len(loc) == 1
		}
		return locFits(f.Type, loc[1:])
	case KindSlice, KindArray:
		i, ok := loc[0].(int)
		if !ok || i < 0 || (t.Kind == KindArray && i >= t.Len) {
			return false
		}
		return locFits(t.Elem, loc[1:])
	case KindMap:
		if _, ok := loc[0].(string); !ok {
			return false
		}
		if len(loc) == 2 && loc[1] == "[key]" {
			return true
		}
		return locFits(t.Elem, loc[1:])
	}
	return false
}

func FuzzDecode(f *testing.F) {
	for _, s := range []string{
		`{}`, `{"id": 1, "name": "x", "tags": ["a"], "count": 3, "next": {"id": 2}, "kids": [{"id": 3}], "m": {"k": 1}, "pair": [1, 2], "flag": true, "any": [1, {"a": null}], "mode": "b"}`,
		`{"id": "x", "tags": [1, null], "count": 300, "next": [], "kids": {}, "m": {"k": "v"}, "pair": [1], "flag": 2, "mode": "z"}`,
		`[]`, `null`, `1`, `"s"`, `{"id": 1e400}`, `{"id": 9223372036854775808}`, `{"kids": [{"kids": [{"kids": [{}]}]}]}`,
		`{"a": 1, "b": ["x", 2]}`, `{"a": 1, "b": null, "c": 3}`, `[1, 2, 3, 4]`, `{"1": "a", "x": 1}`,
	} {
		f.Add([]byte(s), byte(0))
		f.Add([]byte(s), byte(1))
	}
	nodeOf := func(typ reflect.Type) (*Type, *Decoder) {
		n, err := Compile(typ)
		if err != nil {
			f.Fatal(err)
		}
		d, err := n.Decoder()
		if err != nil {
			f.Fatal(err)
		}
		return n, d
	}
	types := []reflect.Type{
		reflect.TypeFor[fzModel](), reflect.TypeFor[fzForbid](), reflect.TypeFor[[]fzModel](),
		reflect.TypeFor[map[int16][]int8](), reflect.TypeFor[[3]uint8](), reflect.TypeFor[*fzModel](),
		reflect.TypeFor[any](), reflect.TypeFor[Opt[[]string]](),
	}
	nodes := make([]*Type, len(types))
	decs := make([]*Decoder, len(types))
	for i, typ := range types {
		nodes[i], decs[i] = nodeOf(typ)
	}
	f.Fuzz(func(t *testing.T, data []byte, sel byte) {
		in, err := ParseJSON(data, "body")
		if err != nil {
			var ve *ValidationError
			var pe *JSONParseError
			if !errors.As(err, &ve) && !errors.As(err, &pe) {
				t.Fatalf("ParseJSON error %T", err)
			}
			return
		}
		i := int(sel) % len(types)
		node, dec := nodes[i], decs[i]
		run := func() (reflect.Value, []ErrorDetail) {
			dst := reflect.New(node.GoType).Elem()
			return dst, dec.Decode(dst, in, Loc{"body"})
		}
		dst, errs := run()
		_, errs2 := run()
		if !reflect.DeepEqual(errs, errs2) {
			t.Fatalf("not deterministic:\n%v\n%v", errs, errs2)
		}
		for _, e := range errs {
			if len(e.Loc) == 0 || e.Loc[0] != "body" {
				t.Fatalf("loc %v does not start with the prefix", e.Loc)
			}
			if !locFits(node, e.Loc[1:]) {
				t.Fatalf("loc %v does not fit %v (input %s)", e.Loc, node.GoType, data)
			}
			if e.Type == "" || e.Msg == "" || lookupError(e.Type) == nil {
				t.Fatalf("bad error %+v", e)
			}
		}
		if errs != nil {
			return
		}
		// A decoded value serializes and decodes again to the same value.
		enc, err := AppendJSON(nil, dst.Interface())
		if err != nil {
			return // e.g. a map key the serializer cannot write; not a decoder matter
		}
		in2, err := jsonx.ParseOrdered(enc)
		if err != nil {
			t.Fatalf("serialized value is not JSON: %s: %v", enc, err)
		}
		dst2 := reflect.New(node.GoType).Elem()
		if errs := dec.Decode(dst2, in2, nil); errs != nil {
			t.Fatalf("re-decoding %s: %v", bytes.TrimSpace(enc), errs)
		}
		enc2, err := AppendJSON(nil, dst2.Interface())
		if err != nil || !bytes.Equal(enc, enc2) {
			t.Fatalf("round trip changed the value:\n%s\n%s (%v)", enc, enc2, err)
		}
	})
}
