package schema

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// The items_ tags (P1-15): constraints on the elements of a slice, array or map.

func TestItemsCompileErrors(t *testing.T) {
	t.Parallel()
	type unionElem struct {
		A int `json:"a"`
	}
	tests := []struct {
		name string
		typ  reflect.Type
		want string
	}{
		{"on a scalar", itemsStruct(`json:"x" items_gt:"0"`, reflect.TypeFor[int]()), "items_"},
		{"on a string", itemsStruct(`json:"x" items_min_length:"1"`, reflect.TypeFor[string]()), "items_"},
		{"on bytes", itemsStruct(`json:"x" items_min_length:"1"`, reflect.TypeFor[[]byte]()), "items_"},
		{"on a struct", itemsStruct(`json:"x" items_gt:"1"`, reflect.TypeFor[unionElem]()), "items_"},
		{"on a pointer to a scalar", itemsStruct(`json:"x" items_gt:"0"`, reflect.TypeFor[*int]()), "items_"},
		{"gt on string elements", itemsStruct(`json:"x" items_gt:"0"`, reflect.TypeFor[[]string]()), `"gt"`},
		{"pattern on int elements", itemsStruct(`json:"x" items_pattern:"a"`, reflect.TypeFor[[]int]()), `"pattern"`},
		{"min_length on int elements", itemsStruct(`json:"x" items_min_length:"1"`, reflect.TypeFor[[]int]()), `"min_length"`},
		{"gt on list elements", itemsStruct(`json:"x" items_gt:"0"`, reflect.TypeFor[[][]int]()), `"gt"`},
		{"gt on struct elements", itemsStruct(`json:"x" items_gt:"0"`, reflect.TypeFor[[]unionElem]()), `"gt"`},
		{"enum with another", itemsStruct(`json:"x" items_enum:"1,2" items_gt:"0"`, reflect.TypeFor[[]int]()), "enum"},
		{"enum member of the wrong type", itemsStruct(`json:"x" items_enum:"a"`, reflect.TypeFor[[]int]()), "enum"},
		{"enum on lists", itemsStruct(`json:"x" items_enum:"a"`, reflect.TypeFor[[][]string]()), "enum"},
		{"min above max", itemsStruct(`json:"x" items_min_length:"5" items_max_length:"2"`, reflect.TypeFor[[]string]()), "greater than max_length"},
		{"fraction bound on int elements", itemsStruct(`json:"x" items_gt:"0.5"`, reflect.TypeFor[[]int]()), "items_"},
		{"two levels", itemsStruct(`json:"x" items_items_gt:"0"`, reflect.TypeFor[[][]int]()), "one level"},
		{"unknown item tag", itemsStruct(`json:"x" items_format:"x"`, reflect.TypeFor[[]int]()), "items_format"},
		{"own constraint does not suit", itemsStruct(`json:"x" gt:"0" items_gt:"0"`, reflect.TypeFor[[]int]()), `"gt"`},
		{"too many elements per length", itemsStruct(`json:"x" min_length:"3" max_length:"1" items_gt:"0"`, reflect.TypeFor[[]int]()), "greater than max_length"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := Compile(tc.typ)
			if err == nil {
				t.Fatalf("Compile(%v) succeeded, want an error containing %q", tc.typ, tc.want)
			}
			var ce *CompileError
			if !errors.As(err, &ce) {
				t.Fatalf("error %T %v is not a CompileError", err, err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want containing %q", err, tc.want)
			}
		})
	}
}

// structOf builds struct{ F typ `tag` }.
func itemsStruct(tag string, typ reflect.Type) reflect.Type {
	return reflect.StructOf([]reflect.StructField{{Name: "F", Type: typ, Tag: reflect.StructTag(tag)}})
}

func TestItemsCompileField(t *testing.T) {
	t.Parallel()
	type in struct {
		Ns []int `query:"n" items_ge:"1" items_le:"10" max_length:"5"`
	}
	sf, _ := reflect.TypeFor[in]().FieldByName("Ns")
	f, err := CompileField(sf)
	if err != nil {
		t.Fatal(err)
	}
	if f.Type.Kind != KindSlice || f.Type.Constraints == nil || *f.Type.Constraints.MaxLength != 5 || f.Type.Constraints.Items != nil {
		t.Fatalf("the list node = kind %v, constraints %+v", f.Type.Kind, f.Type.Constraints)
	}
	el := f.Type.Elem
	if el.Constraints == nil || el.Constraints.Ge == nil || el.Constraints.Le == nil || el.Base == nil {
		t.Fatalf("the element node = %+v", el.Constraints)
	}
	errs := f.Type.SetFromStrings(reflect.New(f.Type.GoType).Elem(), []string{"1", "0", "x", "11", "5"})
	wantTypes := []string{"greater_than_equal", "int_parsing", "less_than_equal"}
	wantLocs := []int{1, 2, 3}
	if len(errs) != 3 {
		t.Fatalf("errs = %+v", errs)
	}
	for i, e := range errs {
		if e.Type != wantTypes[i] || len(e.Loc) != 1 || e.Loc[0] != wantLocs[i] {
			t.Errorf("error %d = %+v, want %s at %d", i, e, wantTypes[i], wantLocs[i])
		}
	}
	// max_length is checked before the elements, which then report nothing
	errs = f.Type.SetFromStrings(reflect.New(f.Type.GoType).Elem(), []string{"0", "0", "0", "0", "0", "0"})
	if len(errs) != 1 || errs[0].Type != "too_long" {
		t.Errorf("errs = %+v, want one too_long", errs)
	}
}

// Constraints on the elements leave the canonical nodes alone: they are shared
// between all fields of the type.
func TestItemsKeepsCanonicalNodes(t *testing.T) {
	t.Parallel()
	type S struct {
		A []int `json:"a" items_gt:"0"`
		B []int `json:"b"`
	}
	ct, err := Compile(reflect.TypeFor[S]())
	if err != nil {
		t.Fatal(err)
	}
	a, b := fieldOf(t, ct, "a").Type, fieldOf(t, ct, "b").Type
	if a == b || a.Base != b || a.Elem == b.Elem || a.Elem.Base != b.Elem {
		t.Errorf("a.Base == b: %v, a.Elem.Base == b.Elem: %v", a.Base == b, a.Elem.Base == b.Elem)
	}
	if b.Elem.Constraints != nil || b.Constraints != nil || b.Elem.cons != nil {
		t.Error("the canonical []int has constraints")
	}
	canon, err := Compile(reflect.TypeFor[[]int]())
	if err != nil {
		t.Fatal(err)
	}
	if canon != b || canon.Elem.Constraints != nil {
		t.Error("[]int changed")
	}
	if a.Constraints != nil {
		t.Errorf("the list has no constraint of its own: %+v", a.Constraints)
	}
}

func TestItemsWrappers(t *testing.T) {
	t.Parallel()
	type S struct {
		Ptrs  []*int           `json:"ptrs" items_gt:"0"`
		Opts  []Opt[int]       `json:"opts" items_gt:"0"`
		PList *[]int           `json:"plist" items_gt:"0"`
		OList Opt[[]int]       `json:"olist" items_gt:"0"`
		Named map[string][]int `json:"named" items_min_length:"1"`
		Lits  []string         `json:"lits" items_enum:"a,b"`
	}
	ct, err := Compile(reflect.TypeFor[S]())
	if err != nil {
		t.Fatal(err)
	}
	d, err := ct.Decoder()
	if err != nil {
		t.Fatal(err)
	}
	run := func(text string) (S, []ErrorDetail) {
		in, err := jsonx.ParseOrdered([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		var s S
		errs := d.Decode(reflect.ValueOf(&s).Elem(), in, nil)
		return s, errs
	}
	type want struct {
		typ string
		loc Loc
	}
	cases := []struct {
		text string
		want []want
	}{
		{`{"ptrs":[1,null,2],"opts":[1,null],"plist":[1],"olist":[1],"named":{"a":[1]},"lits":["a"]}`, nil},
		{`{"ptrs":[0],"opts":[],"plist":null,"olist":null,"named":{},"lits":[]}`,
			[]want{{"greater_than", Loc{"ptrs", 0}}}},
		{`{"ptrs":[],"opts":[1,0],"plist":[0,1],"olist":[2,-1],"named":{"a":[],"b":[1]},"lits":["a","c"]}`,
			[]want{{"greater_than", Loc{"opts", 1}}, {"greater_than", Loc{"plist", 0}}, {"greater_than", Loc{"olist", 1}},
				{"too_short", Loc{"named", "a"}}, {"literal_error", Loc{"lits", 1}}}},
	}
	for _, c := range cases {
		_, errs := run(c.text)
		if len(errs) != len(c.want) {
			t.Errorf("%s: errs = %+v, want %d", c.text, errs, len(c.want))
			continue
		}
		for i, e := range errs {
			if e.Type != c.want[i].typ || !reflect.DeepEqual(e.Loc, c.want[i].loc) {
				t.Errorf("%s: error %d = %s at %v, want %s at %v", c.text, i, e.Type, e.Loc, c.want[i].typ, c.want[i].loc)
			}
		}
	}
}

func TestItemsLiteralNeverMatchesString(t *testing.T) {
	t.Parallel()
	type S struct {
		Ints   []int     `json:"ints" items_enum:"1,2"`
		Strs   []string  `json:"strs" items_enum:"a,b"`
		Ptrs   []*int    `json:"ptrs" items_enum:"1"`
		Arr    [2]bool   `json:"arr" items_enum:"true"`
		Plain  []int     `json:"plain" items_gt:"0"`
		PList  *[]int    `json:"plist" items_enum:"1"`
		Floats []float64 `json:"floats" items_enum:"1.5"`
	}
	ct, err := Compile(reflect.TypeFor[S]())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"ints": true, "strs": false, "ptrs": true, "arr": true, "plain": false, "plist": true, "floats": true}
	for name, w := range want {
		if got := fieldOf(t, ct, name).Type.LiteralNeverMatchesString(); got != w {
			t.Errorf("%s: LiteralNeverMatchesString = %v, want %v", name, got, w)
		}
	}
}

func TestItemsJSONSchema(t *testing.T) {
	t.Parallel()
	type S struct {
		Ns []int          `json:"ns" min_length:"1" items_ge:"1"`
		M  map[string]int `json:"m" items_lt:"5"`
	}
	ct, err := Compile(reflect.TypeFor[S]())
	if err != nil {
		t.Fatal(err)
	}
	got, err := JSONSchema(ct, ModeValidation)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"properties":{"ns":{"items":{"minimum":1,"type":"integer"},"minItems":1,"title":"Ns","type":"array"},` +
		`"m":{"additionalProperties":{"exclusiveMaximum":5,"type":"integer"},"title":"M","type":"object"}},"required":["ns","m"],"title":"S","type":"object"}`
	if have := jsonText(t, got); have != want {
		t.Errorf("schema\n want %s\n  got %s", want, have)
	}
}

// A Validate method on the element type runs after the element's constraint tags.
type itemsEven int

func (p itemsEven) Validate() error {
	if p%2 != 0 {
		return errors.New("must be even")
	}
	return nil
}

func TestItemsWithElementValidate(t *testing.T) {
	t.Parallel()
	type S struct {
		Ns []itemsEven `json:"ns" items_ge:"2"`
	}
	ct, err := Compile(reflect.TypeFor[S]())
	if err != nil {
		t.Fatal(err)
	}
	d, err := ct.Decoder()
	if err != nil {
		t.Fatal(err)
	}
	in, _ := jsonx.ParseOrdered([]byte(`{"ns":[2,3,0,4]}`))
	var s S
	errs := d.Decode(reflect.ValueOf(&s).Elem(), in, nil)
	if len(errs) != 2 || errs[0].Type != "value_error" || errs[1].Type != "greater_than_equal" {
		t.Errorf("errs = %+v", errs)
	}
}

// FuzzItems runs arbitrary text through the list, tuple and map types of the items
// golden, as a JSON value and as the strings of a repeated parameter. It must not
// panic, give the same answer twice, name only error types of the catalog, and a
// value that passed has elements that satisfy the constraint tags (checked for the
// numeric ones here, where the oracle is a comparison).
func FuzzItems(f *testing.F) {
	for _, s := range []string{"[]", "[1]", "[0]", "[1,2,3]", "[1,0,-1]", `["a","b"]`, `["a","c"]`, `["abc","ab"]`,
		`{"a":1}`, `{"a":0}`, `{"a":"x"}`, "[1,2,3,4]", "[null]", "[[1],[]]", "1e3", `["1","2"]`, "[1.5]", "[200,201]",
		"[9223372036854775808]", `{"a":1,"b":2,"c":3}`, "null", `[{"a":1},{}]`, `[{"a":1,"b":2}]`} {
		for i := uint8(0); i < 22; i += 3 {
			f.Add(s, i)
		}
	}
	model, err := Compile(reflect.TypeFor[IgFields]())
	if err != nil {
		f.Fatal(err)
	}
	decs := make([]*Decoder, len(model.Fields))
	for i, fl := range model.Fields {
		decs[i], err = fl.Type.Decoder()
		if err != nil {
			f.Fatal(err)
		}
	}
	f.Fuzz(func(t *testing.T, text string, which uint8) {
		i := int(which) % len(model.Fields)
		fl, dec := model.Fields[i], decs[i]
		check := func(errs []ErrorDetail) {
			for _, e := range errs {
				if lookupError(e.Type) == nil {
					t.Fatalf("unknown error type %q", e.Type)
				}
			}
		}
		if in, err := jsonx.ParseOrdered([]byte(text)); err == nil {
			run := func() (string, bool, reflect.Value) {
				dst := reflect.New(fl.Type.GoType).Elem()
				errs := dec.Decode(dst, in, nil)
				check(errs)
				return fmt.Sprintf("%+v", errs), errs == nil, dst
			}
			a, ok, dst := run()
			if b, _, _ := run(); a != b {
				t.Fatalf("not deterministic: %s vs %s", a, b)
			}
			if ok {
				checkItemsOracle(t, fl.Name, dst)
			}
		}
		// the same text split into strings is a repeated parameter
		ss := strings.Split(text, ",")
		if fl.Type.Kind == KindSlice || fl.Type.Kind == KindArray {
			dst := reflect.New(fl.Type.GoType).Elem()
			errs := fl.Type.SetFromStrings(dst, ss)
			check(errs)
			if errs == nil {
				checkItemsOracle(t, fl.Name, dst)
			}
		}
	})
}

// checkItemsOracle checks the decoded value of a spec of IgFields against what its
// tags say about the elements.
func checkItemsOracle(t *testing.T, name string, v reflect.Value) {
	t.Helper()
	switch name {
	case "l_ge", "p_list":
		if v.Kind() == reflect.Pointer {
			if v.IsNil() {
				return
			}
			v = v.Elem()
		}
		for i := 0; i < v.Len(); i++ {
			if v.Index(i).Int() < 1 {
				t.Fatalf("%s: element %d = %d passed items_ge:1", name, i, v.Index(i).Int())
			}
		}
	case "l_gt8":
		for i := 0; i < v.Len(); i++ {
			if v.Index(i).Int() <= 0 {
				t.Fatalf("%s: element %d passed items_gt:0", name, i)
			}
		}
	case "l_mult":
		for i := 0; i < v.Len(); i++ {
			if n := v.Index(i).Int(); n%5 != 0 || n > 100 {
				t.Fatalf("%s: element %d = %d passed", name, i, n)
			}
		}
	case "l_minlen":
		for i := 0; i < v.Len(); i++ {
			if n := len([]rune(v.Index(i).String())); n < 3 {
				t.Fatalf("%s: element %d has %d characters", name, i, n)
			}
		}
	case "l_lit":
		for i := 0; i < v.Len(); i++ {
			if s := v.Index(i).String(); s != "a" && s != "b" {
				t.Fatalf("%s: element %d = %q passed items_enum:a,b", name, i, s)
			}
		}
	case "m_gt":
		for _, k := range v.MapKeys() {
			if v.MapIndex(k).Int() <= 0 {
				t.Fatalf("%s: value of %v passed items_gt:0", name, k)
			}
		}
	case "l_both":
		if n := v.Len(); n < 1 || n > 3 {
			t.Fatalf("%s: %d elements passed min_length:1 max_length:3", name, n)
		}
	}
}
