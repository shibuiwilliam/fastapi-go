package schema

import (
	"encoding/json"
	"net/netip"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"
)

// jsFuzzBase is the pool of types the fuzzer wraps: scalars of every kind and the
// models of the golden fixtures, including recursive and generic ones.
var jsFuzzBase = []reflect.Type{
	reflect.TypeFor[bool](), reflect.TypeFor[int](), reflect.TypeFor[int8](), reflect.TypeFor[uint16](),
	reflect.TypeFor[float32](), reflect.TypeFor[string](), reflect.TypeFor[[]byte](), reflect.TypeFor[time.Time](),
	reflect.TypeFor[time.Duration](), reflect.TypeFor[UUID](), reflect.TypeFor[netip.Addr](), reflect.TypeFor[netip.Prefix](),
	reflect.TypeFor[url.URL](), reflect.TypeFor[any](), reflect.TypeFor[JsColor](), reflect.TypeFor[JsPriority](),
	reflect.TypeFor[JsInner](), reflect.TypeFor[JsNode](), reflect.TypeFor[JsMutA](), reflect.TypeFor[JsPage[JsInner]](),
	reflect.TypeFor[JsPair[string, []int]](), reflect.TypeFor[JsHooks](), reflect.TypeFor[JsModal](),
	reflect.TypeFor[JsDefaults](), reflect.TypeFor[JsConstrained](), reflect.TypeFor[JsContainers](),
	reflect.TypeFor[Opt[int]](), reflect.TypeFor[JsDoc](), reflect.TypeFor[JsReplacedModel](), reflect.TypeFor[JsTree](), reflect.TypeFor[JsDict](),
	reflect.TypeFor[JsAnon](), reflect.TypeFor[JsEmbedded](), reflect.TypeFor[JsOptModel](), reflect.TypeFor[JsTreeHolder](),
	reflect.TypeFor[Union2[int, string]](), reflect.TypeFor[Union2[ugMCat, ugMDog]](), reflect.TypeFor[*Union3[JsInner, []JsInner, bool]](),
}

// jsFuzzType builds a type from the fuzz input: a base type wrapped in pointers, slices,
// arrays, maps and structs.
func jsFuzzType(data []byte) reflect.Type {
	pos := 0
	next := func() byte {
		if pos >= len(data) {
			return 0
		}
		b := data[pos]
		pos++
		return b
	}
	var build func(depth int) reflect.Type
	build = func(depth int) reflect.Type {
		c := next()
		if depth >= 5 {
			return jsFuzzBase[int(c)%len(jsFuzzBase)]
		}
		switch c % 8 {
		case 0:
			return reflect.PointerTo(build(depth + 1))
		case 1:
			return reflect.SliceOf(build(depth + 1))
		case 2:
			return reflect.ArrayOf(int(next()%4), build(depth+1))
		case 3:
			return reflect.MapOf(reflect.TypeFor[string](), build(depth+1))
		case 4:
			return reflect.StructOf([]reflect.StructField{
				{Name: "A", Type: build(depth + 1), Tag: `json:"a"`},
				{Name: "B", Type: build(depth + 1), Tag: `json:"b"`},
			})
		default:
			return jsFuzzBase[int(next())%len(jsFuzzBase)]
		}
	}
	return build(0)
}

// walkRefs calls f for every "$ref" value of a decoded schema.
func walkRefs(v any, f func(string)) {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			if s, ok := e.(string); ok && k == "$ref" {
				f(s)
				continue
			}
			walkRefs(e, f)
		}
	case []any:
		for _, e := range x {
			walkRefs(e, f)
		}
	}
}

func FuzzJSONSchema(f *testing.F) {
	for _, seed := range [][]byte{{}, {0, 1, 2, 3}, {4, 0, 1, 2, 3, 4, 5}, {1, 1, 1, 1, 1, 17}, {3, 8, 4, 18, 19, 20}, {2, 3, 4, 19}} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		rt := jsFuzzType(data)
		typ, err := Compile(rt)
		if err != nil {
			t.Skip()
		}
		const tmpl = "#/defs/{model}"
		for _, mode := range []Mode{ModeValidation, ModeSerialization} {
			o, err := JSONSchema(typ, mode, WithRefTemplate(tmpl))
			if err != nil {
				t.Fatalf("%v: %v", rt, err)
			}
			text := jsonText(t, o)
			var decoded map[string]any
			if err := json.Unmarshal([]byte(text), &decoded); err != nil {
				// a schema that is not an object (it is always one) or not JSON
				t.Fatalf("%v: invalid JSON %s: %v", rt, text, err)
			}
			defs, _ := decoded["defs"].(map[string]any)
			if d, ok := decoded["$defs"].(map[string]any); ok {
				defs = d
			}
			walkRefs(decoded, func(ref string) {
				name, ok := strings.CutPrefix(ref, "#/defs/")
				if !ok {
					t.Fatalf("%v: odd $ref %q in %s", rt, ref, text)
				}
				if _, ok := defs[name]; !ok {
					t.Fatalf("%v: $ref %q does not resolve in %s", rt, ref, text)
				}
			})
			// the output is deterministic
			if again := schemaText(t, typ, mode, WithRefTemplate(tmpl)); again != text {
				t.Fatalf("%v: not deterministic:\n%s\n%s", rt, text, again)
			}
		}
		// the shared-definitions path agrees with itself and resolves every reference
		g := NewSchemaGenerator(WithRefTemplate(tmpl))
		var roots []*Object
		for _, mode := range []Mode{ModeValidation, ModeSerialization} {
			r, err := g.Add(typ, mode)
			if err != nil {
				t.Fatalf("%v: %v", rt, err)
			}
			roots = append(roots, r)
		}
		defs, err := g.Definitions()
		if err != nil {
			t.Fatalf("%v: %v", rt, err)
		}
		var all []any
		for _, r := range roots {
			var v any
			if err := json.Unmarshal([]byte(jsonText(t, r)), &v); err != nil {
				t.Fatal(err)
			}
			all = append(all, v)
		}
		var dv any
		if err := json.Unmarshal([]byte(jsonText(t, defs)), &dv); err != nil {
			t.Fatal(err)
		}
		all = append(all, dv)
		walkRefs(all, func(ref string) {
			name, _ := strings.CutPrefix(ref, "#/defs/")
			if _, ok := dv.(map[string]any)[name]; !ok {
				t.Fatalf("%v: $ref %q does not resolve in the definitions", rt, ref)
			}
		})
	})
}
