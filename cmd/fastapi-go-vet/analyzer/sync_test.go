package analyzer

import (
	"go/types"
	"reflect"
	"testing"

	"golang.org/x/tools/go/analysis"

	"github.com/shibuiwilliam/fastapi-go/internal/params"
)

// TestRulesMatchRuntime keeps the rules of the analyzer, which are a restatement of
// the tag parser (internal/reflectx), the constraint pairings (schema) and the
// parameter analysis (internal/params), in step with them: for every case, the
// analyzer reports a problem exactly when params.DependantOf rejects the struct.
// internal/ packages may be imported from this module because the rule is by
// import path; the analyzer itself must not import them (decision D-093).
func TestRulesMatchRuntime(t *testing.T) {
	type typePair struct {
		goType    reflect.Type
		typesType types.Type
	}
	str := typePair{reflect.TypeFor[string](), types.Typ[types.String]}
	i64 := typePair{reflect.TypeFor[int64](), types.Typ[types.Int64]}
	i8 := typePair{reflect.TypeFor[int8](), types.Typ[types.Int8]}
	u32 := typePair{reflect.TypeFor[uint32](), types.Typ[types.Uint32]}
	f64 := typePair{reflect.TypeFor[float64](), types.Typ[types.Float64]}
	boo := typePair{reflect.TypeFor[bool](), types.Typ[types.Bool]}
	bytes := typePair{reflect.TypeFor[[]byte](), types.NewSlice(types.Typ[types.Byte])}
	strs := typePair{reflect.TypeFor[[]string](), types.NewSlice(types.Typ[types.String])}
	ints := typePair{reflect.TypeFor[[]int](), types.NewSlice(types.Typ[types.Int])}
	arr := typePair{reflect.TypeFor[[3]int](), types.NewArray(types.Typ[types.Int], 3)}
	mp := typePair{reflect.TypeFor[map[string]int](), types.NewMap(types.Typ[types.String], types.Typ[types.Int])}
	ptrInt := typePair{reflect.TypeFor[*int](), types.NewPointer(types.Typ[types.Int])}
	ptrStr := typePair{reflect.TypeFor[*string](), types.NewPointer(types.Typ[types.String])}

	cases := []struct {
		name string
		tag  string
		typ  typePair
		src  string // the source tag; body when empty
	}{
		{"plain", ``, str, ""},
		{"string lengths", `min_length:"1" max_length:"5" pattern:"^a"`, str, ""},
		{"int bounds", `gt:"0" le:"10" multiple_of:"2"`, i64, ""},
		{"uint bounds", `ge:"1" lt:"200"`, u32, ""},
		{"float bounds", `gt:"0.5" multiple_of:"0.25"`, f64, ""},
		{"ints int8", `ge:"-5" le:"5"`, i8, ""},
		{"int fraction", `ge:"1.5"`, i64, ""},
		{"int whole float", `ge:"1.0"`, i64, ""},
		{"int huge", `ge:"99999999999999999999"`, i64, ""},
		{"multiple_of fraction int", `multiple_of:"0.5"`, i64, ""},
		{"multiple_of zero", `multiple_of:"0"`, i64, ""},
		{"multiple_of negative", `multiple_of:"-2"`, f64, ""},
		{"not a number", `gt:"abc"`, i64, ""},
		{"nan", `gt:"nan"`, f64, ""},
		{"min_length on int", `min_length:"1"`, i64, ""},
		{"max_length on float", `max_length:"1"`, f64, ""},
		{"pattern on int", `pattern:"a"`, i64, ""},
		{"pattern on slice", `pattern:"a"`, strs, ""},
		{"pattern bad", `pattern:"(a"`, str, ""},
		{"gt on string", `gt:"1"`, str, ""},
		{"multiple_of on string", `multiple_of:"2"`, str, ""},
		{"ge on bool", `ge:"1"`, boo, ""},
		{"lengths on bytes", `min_length:"1" max_length:"9"`, bytes, ""},
		{"gt on bytes", `gt:"1"`, bytes, ""},
		{"lengths on slice", `min_length:"1"`, strs, ""},
		{"lengths on array", `min_length:"1"`, arr, ""},
		{"lengths on map", `max_length:"3"`, mp, ""},
		{"lt on map", `lt:"3"`, mp, ""},
		{"min greater than max", `min_length:"5" max_length:"2"`, str, ""},
		{"negative length", `min_length:"-1"`, str, ""},
		{"length not number", `max_length:"x"`, str, ""},
		{"ptr int", `ge:"1"`, ptrInt, ""},
		{"ptr int length", `min_length:"1"`, ptrInt, ""},
		{"ptr string", `min_length:"1"`, ptrStr, ""},
		{"enum string", `enum:"a,b"`, str, ""},
		{"enum int", `enum:"1,2"`, i64, ""},
		{"enum int8 range", `enum:"1,300"`, i8, ""},
		{"enum int bad member", `enum:"1,x"`, i64, ""},
		{"enum duplicate", `enum:"a,a"`, str, ""},
		{"enum bool", `enum:"true"`, boo, ""},
		{"enum bool bad", `enum:"yes"`, boo, ""},
		{"enum float", `enum:"1.5,2"`, f64, ""},
		{"enum with constraint", `enum:"a" min_length:"1"`, str, ""},
		{"enum on slice", `enum:"a"`, strs, ""},
		{"enum empty", `enum:""`, str, ""},
		{"enum escape", `enum:"a\\,b,c"`, str, ""},
		{"enum bad escape", `enum:"a\\x"`, str, ""},
		{"items ok", `items_gt:"0" items_le:"9"`, ints, ""},
		{"items strings", `items_min_length:"1" items_pattern:"^a"`, strs, ""},
		{"items on scalar", `items_gt:"0"`, i64, ""},
		{"items on bytes", `items_min_length:"1"`, bytes, ""},
		{"items mismatch", `items_min_length:"1"`, ints, ""},
		{"items map", `items_ge:"1"`, mp, ""},
		{"items array", `items_ge:"1"`, arr, ""},
		{"items fraction", `items_gt:"1.5"`, ints, ""},
		{"items unknown", `items_gte:"1"`, ints, ""},
		{"items nested", `items_items_gt:"1"`, ints, ""},
		{"items enum", `items_enum:"a,b"`, strs, ""},
		{"items enum int on strings", `items_enum:"1"`, ints, ""},
		{"typo", `maxlength:"3"`, str, ""},
		{"typo gte", `gte:"1"`, i64, ""},
		{"typo item_gt", `item_gt:"1"`, ints, ""},
		{"typo quer", `quer:"x"`, str, ""},
		{"foreign keys", `db:"x" validate:"gte=1" xml:"x" pb:"1"`, str, ""},
		{"required ptr", `required:""`, ptrInt, ""},
		{"required plain", `required:""`, i64, ""},
		{"required default", `required:"" default:"1"`, ptrInt, ""},
		{"deprecated bad", `deprecated:"yes"`, str, ""},
		{"deprecated ok", `deprecated:"" hidden:"false"`, str, ""},
		{"examples ok", `examples:"[1,2]"`, i64, ""},
		{"examples bad", `examples:"1"`, i64, ""},
		{"title", `title:"T" description:"D" format:"x" default:"a"`, str, ""},
		{"union_mode bad", `union_mode:"first"`, str, ""},
		{"unknown option query", `a,b`, str, "query"},
		{"enum int in query", `enum:"1,2"`, i64, "query"},
		{"enum bool in query", `enum:"true"`, boo, "query"},
		{"enum float in header", `enum:"1.5"`, f64, "header"},
		{"enum string in query", `enum:"a"`, str, "query"},
		{"enum int in body", `enum:"1"`, i64, "body"},
		{"enum int in form", `enum:"1"`, i64, "form"},
		{"items enum int in query", `items_enum:"1"`, ints, "query"},
		{"items enum string in query", `items_enum:"a"`, strs, "query"},
		{"items enum int in body", `items_enum:"1"`, ints, "body"},
		{"ptr enum int in query", `enum:"1"`, ptrInt, "query"},
		{"path int", `gt:"0"`, i64, "path"},
		{"path ptr", ``, ptrInt, "path"},
		{"path default", `default:"1"`, i64, "path"},
		{"query required plain", `required:""`, i64, "query"},
		{"query required ptr", `required:""`, ptrInt, "query"},
		{"header ints", ``, ints, "header"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := tc.src
			if src == "" {
				src = "body"
			}
			tag := tc.tag
			base := src + `:"a" `
			if tc.name == "unknown option query" {
				base, tag = `query:"`+tc.tag+`" `, ""
			}
			// runtime
			sf := reflect.StructField{Name: "A", Type: tc.typ.goType, Tag: reflect.StructTag(base + tag)}
			rt := reflect.StructOf([]reflect.StructField{sf})
			_, rerr := params.DependantOf(rt)
			// analyzer
			c := &checker{root: DefaultRoot, pass: &analysis.Pass{Pkg: types.NewPackage("x", "x")}}
			pairs, lerr := lexTag(base + tag)
			if lerr != nil {
				t.Fatalf("lex: %v", lerr)
			}
			errs := c.fieldErrors(pairs, tc.typ.typesType)
			if (rerr != nil) != (len(errs) > 0) {
				t.Errorf("runtime error = %v, analyzer errors = %q", rerr, errs)
			}
		})
	}
}
