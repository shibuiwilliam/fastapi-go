package schema

import (
	"fmt"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

// The tests of the union decoder that the pydantic golden (union_golden_test.go)
// does not cover: behaviours of the Go design (Validate hooks, state restore,
// recursion) and the invariants the fuzz test relies on.

type (
	udHookA struct {
		X int `json:"x"`
	}
	udHookB struct {
		X string `json:"x"`
	}
	// udRec holds a union of itself and a leaf: a recursive type through a union.
	udRec struct {
		C Union2[udRec, udRecLeaf] `json:"c" discriminator:"-" union_mode:"left_to_right"`
	}
	udRecLeaf struct {
		Kind string `json:"kind"`
	}
	udAnyU struct {
		V Union2[any2, int] `json:"v"`
	}
	any2 struct {
		K map[string]any `json:"k"`
	}
)

var udHookCalls atomic.Int64

// Validate counts the calls: pydantic runs the validators of every member it
// tries, also of the one that does not win.
func (a *udHookA) Validate() error { udHookCalls.Add(1); return nil }

func udDecoder(t *testing.T, typ reflect.Type) (*Type, *Decoder) {
	t.Helper()
	ct := mustCompile(t, typ)
	dec, err := ct.Decoder()
	if err != nil {
		t.Fatal(err)
	}
	return ct, dec
}

func udDecode(t *testing.T, typ reflect.Type, text string) (reflect.Value, []ErrorDetail) {
	t.Helper()
	ct, dec := udDecoder(t, typ)
	dst, errs, err := ugRunDecode(dec, ct, text)
	if err != nil {
		t.Fatal(err)
	}
	return dst, errs
}

func TestUnionDecodeValidateHookRunsOnTheLosingMember(t *testing.T) {
	// not parallel: it counts calls of a package-level counter
	udHookCalls.Store(0)
	// A takes "1" for its int (a lax match), B takes it as the str it is (strict
	// for the model, exact for the field), so B wins; A's hook has run all the same.
	dst, errs := udDecode(t, reflect.TypeFor[Union2[udHookA, udHookB]](), `{"x": "1"}`)
	if errs != nil {
		t.Fatal(errs)
	}
	if _, ok := dst.Interface().(Union2[udHookA, udHookB]).Get2(); !ok {
		t.Errorf("the winner is %#v, want B", dst.Interface())
	}
	if n := udHookCalls.Load(); n != 1 {
		t.Errorf("A's Validate ran %d times, want 1 (pydantic validates every member it tries)", n)
	}
}

func TestUnionDecodeTagOfAnObjectKeepsTheInputOrder(t *testing.T) {
	t.Parallel()
	_, errs := udDecode(t, reflect.TypeFor[Union2[ugMCat, ugMDog]](), `{"pet_type": {"b": 1, "a": [true, null, "x"]}}`)
	if len(errs) != 1 || errs[0].Type != "union_tag_invalid" {
		t.Fatalf("errors = %v", errs)
	}
	if got, want := errs[0].Ctx["tag"], "{'b': 1, 'a': [True, None, 'x']}"; got != want {
		t.Errorf("tag = %q, want %q", got, want)
	}
}

func TestUnionDecodeKeepsTheOuterState(t *testing.T) {
	t.Parallel()
	// A union nested in a model that is itself a member of a union: the inner union
	// returns at once on an exact match and must give the outer state back, or the
	// outer comparison sees fields that were not set (nested_union_in_model).
	type inner struct {
		U Union2[int, string] `json:"u"`
		N int                 `json:"n" default:"7"`
	}
	type other struct {
		U map[string]int `json:"u"`
	}
	dst, errs := udDecode(t, reflect.TypeFor[Union2[inner, other]](), `{"u": 1}`)
	if errs != nil {
		t.Fatal(errs)
	}
	got := dst.Interface().(Union2[inner, other])
	if v, ok := got.Get1(); !ok || v.N != 7 {
		t.Errorf("decoded %#v", got.Value())
	}
}

func TestUnionDecodeDoesNotCountDefaultsAsFieldsSet(t *testing.T) {
	t.Parallel()
	// Both members take {"a": 1}; F2 has one more field with a default, which does
	// not count: the fields set are equal, so the first member wins.
	dst, errs := udDecode(t, reflect.TypeFor[Union2[ugF2, ugF1]](), `{"a": 1}`)
	if errs != nil {
		t.Fatal(errs)
	}
	if _, ok := dst.Interface().(Union2[ugF2, ugF1]).Get1(); !ok {
		t.Errorf("the winner is %#v, want the first member", dst.Interface())
	}
}

func TestUnionDecodeRecursiveTypeIsBounded(t *testing.T) {
	t.Parallel()
	text := strings.Repeat(`{"c":`, 400) + `{"kind":"leaf"}` + strings.Repeat(`}`, 400)
	_, errs := udDecode(t, reflect.TypeFor[udRec](), text)
	if len(errs) == 0 {
		t.Fatal("a body nested 400 levels deep decoded without the recursion limit")
	}
	found := false
	for _, e := range errs {
		if e.Type == "recursion_depth_exceeded" {
			found = true
		}
	}
	if !found {
		t.Errorf("errors = %v..., want recursion_depth_exceeded", errs[0])
	}
	if _, errs = udDecode(t, reflect.TypeFor[udRec](), `{"c":{"c":{"kind":"leaf"}}}`); errs != nil {
		t.Errorf("a shallow body fails: %v", errs)
	}
}

func TestUnionDecodeIntoAnUnaddressableValue(t *testing.T) {
	t.Parallel()
	// setUnion falls back to a scratch value when dst cannot be addressed (a caller
	// passing reflect.ValueOf(&u).Elem() is addressable; a settable-only value is
	// not constructible in reflect, so the helper is tested directly).
	var u Union2[int, string]
	rv := reflect.ValueOf(&u).Elem()
	setUnion(rv, 1, reflect.ValueOf("x"))
	if s, ok := u.Get2(); !ok || s != "x" {
		t.Errorf("setUnion stored %#v", u.Value())
	}
}

// ---- the invariants of the matching modes -----------------------------------

type (
	udSmart3 struct {
		V Union3[int, string, []int] `json:"v"`
	}
	udL2R3 struct {
		V Union3[int, string, []int] `json:"v" union_mode:"left_to_right"`
	}
	udSmartM struct {
		V Union3[ugA, ugB, ugItem] `json:"v"`
	}
	udL2RM struct {
		V Union3[ugA, ugB, ugItem] `json:"v" union_mode:"left_to_right"`
	}
)

// TestUnionDecodeModesAgreeOnSuccess: a smart and a left_to_right union of the same
// members accept the same inputs, and the member smart picks decodes the input to the
// same value on its own.
func TestUnionDecodeModesAgreeOnSuccess(t *testing.T) {
	t.Parallel()
	inputs := []string{
		`{"v": 1}`, `{"v": "1"}`, `{"v": [1, 2]}`, `{"v": 1.5}`, `{"v": true}`, `{"v": null}`, `{"v": []}`,
		`{"v": {"x": 1}}`, `{"v": {"x": "s"}}`, `{"v": {"name": "n", "price": 1}}`, `{"v": {"x": 1, "name": "n", "price": 2}}`, `{"v": {}}`, `{}`,
	}
	for _, pair := range [][2]reflect.Type{
		{reflect.TypeFor[udSmart3](), reflect.TypeFor[udL2R3]()},
		{reflect.TypeFor[udSmartM](), reflect.TypeFor[udL2RM]()},
	} {
		for _, in := range inputs {
			s, serrs := udDecode(t, pair[0], in)
			l, lerrs := udDecode(t, pair[1], in)
			if (serrs == nil) != (lerrs == nil) {
				t.Errorf("%v %s: smart errors %v, left_to_right errors %v", pair[0], in, serrs, lerrs)
				continue
			}
			if serrs != nil {
				if len(serrs) != len(lerrs) {
					t.Errorf("%v %s: %d vs %d errors", pair[0], in, len(serrs), len(lerrs))
				}
				continue
			}
			// the winner of smart, decoded alone, gives the same value
			su := s.Field(0).Interface().(unionValue)
			idx, held := su.unionGet()
			ct := mustCompile(t, pair[0])
			member := ct.Fields[0].Type.Members[idx-1]
			_, mdec := udDecoder(t, member.GoType)
			alone := reflect.New(member.GoType).Elem()
			text := in[len(`{"v": `) : len(in)-1]
			tree, _ := ParseJSON([]byte(text))
			if errs := mdec.Decode(alone, tree, nil); errs != nil {
				t.Errorf("%v %s: the member smart chose fails alone: %v", pair[0], in, errs)
				continue
			}
			if !reflect.DeepEqual(alone.Interface(), held) {
				t.Errorf("%v %s: smart holds %#v, the member alone gives %#v", pair[0], in, held, alone.Interface())
			}
			_ = l
		}
	}
}

func TestUnionDecodeAllMembersFailGivesOneGroupPerMember(t *testing.T) {
	t.Parallel()
	for _, typ := range []reflect.Type{reflect.TypeFor[udSmart3](), reflect.TypeFor[udL2R3]()} {
		_, errs := udDecode(t, typ, `{"v": {}}`)
		labels := make([]string, len(errs))
		for i, e := range errs {
			labels[i] = fmt.Sprint(e.Loc)
		}
		if got := strings.Join(labels, " "); got != "[v int] [v str] [v list[int]]" {
			t.Errorf("%v: locs = %s", typ, got)
		}
	}
}

func TestUnionLabels(t *testing.T) {
	t.Parallel()
	cases := []struct {
		typ  reflect.Type
		want string
	}{
		{reflect.TypeFor[int8](), "int"},
		{reflect.TypeFor[[]*Union2[int, string]](), "list[nullable[union[int,str]]]"},
		{reflect.TypeFor[map[string][2]float64](), "dict[str,tuple[float, float]]"},
		{reflect.TypeFor[Opt[[]byte]](), "nullable[bytes]"},
		{reflect.TypeFor[Union2[ugMCat, ugMDog]](), "tagged-union[ugMCat,ugMDog]"},
		{reflect.TypeFor[ugColor](), "str-enum[ugColor]"},
		{reflect.TypeFor[ugPrio](), "int-enum[ugPrio]"},
		{reflect.TypeFor[ugRatio](), "float-enum[ugRatio]"},
		{reflect.TypeFor[ugShort](), "function-after[Validate(), str]"},
		{reflect.TypeFor[ugValM](), "function-after[Validate(), ugValM]"},
		{reflect.TypeFor[ugPage[int]](), "ugPage[int]"},
	}
	for _, c := range cases {
		if got := memberLabel(mustCompile(t, c.typ), 0); got != c.want {
			t.Errorf("label of %v = %q, want %q", c.typ, got, c.want)
		}
	}
}

// DecodeUnionMembers hands each member its own input, which a form model needs (every
// member reads the form fields that are its own); the discriminator is read from the
// input of the union, and a union inside a member is not affected.
func TestDecodeUnionMembers(t *testing.T) {
	t.Parallel()
	type cat struct {
		Kind  string `json:"kind" enum:"cat"`
		Lives int    `json:"lives"`
	}
	type dog struct {
		Kind string `json:"kind" enum:"dog"`
		Bark string `json:"bark"`
	}
	type holder struct {
		U Union2[cat, dog] `json:"u" discriminator:"kind"`
	}
	node, err := CompileFor[holder]()
	if err != nil {
		t.Fatal(err)
	}
	un := node.Fields[0].Type
	dec, err := un.Decoder()
	if err != nil {
		t.Fatal(err)
	}
	in := NewObject(Member{Key: "kind", Value: "dog"}, Member{Key: "cat_lives", Value: "9"}, Member{Key: "bark", Value: "wow"})
	var seen []int
	var u Union2[cat, dog]
	errs := dec.DecodeUnionMembers(reflect.ValueOf(&u).Elem(), in, Loc{"body"}, func(i int, in any) any {
		seen = append(seen, i)
		o := in.(*Object)
		if i == 1 {
			return NewObject(Member{Key: "kind", Value: "dog"}, Member{Key: "bark", Value: "own " + mustStr(o.Get("bark"))})
		}
		return in
	})
	if len(errs) != 0 {
		t.Fatalf("errors: %v", errs)
	}
	if d, ok := u.Get2(); !ok || d.Bark != "own wow" || len(seen) != 1 || seen[0] != 1 {
		t.Errorf("got %#v (member inputs asked for %v)", u.Value(), seen)
	}
	// The tag is read from the input of the union: a function that changes it is not
	// consulted, and the error shows the input of the union.
	errs = dec.DecodeUnionMembers(reflect.ValueOf(&u).Elem(), NewObject(Member{Key: "kind", Value: "bird"}), Loc{"body"}, func(i int, in any) any {
		t.Error("no member was chosen")
		return in
	})
	if len(errs) != 1 || errs[0].Type != "union_tag_invalid" || !reflect.DeepEqual(errs[0].Loc, Loc{"body"}) {
		t.Errorf("errors = %+v", errs)
	}
}

func mustStr(v any, _ bool) string { s, _ := v.(string); return s }
