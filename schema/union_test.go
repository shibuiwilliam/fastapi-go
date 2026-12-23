package schema

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// ---- fixtures ---------------------------------------------------------------

type (
	unCat struct {
		PetType string `json:"pet_type" enum:"cat"`
		Meows   int    `json:"meows"`
	}
	unDog struct {
		PetType string  `json:"pet_type" enum:"dog"`
		Barks   float64 `json:"barks"`
	}
)

// ---- value semantics --------------------------------------------------------

func TestUnionZeroValue(t *testing.T) {
	t.Parallel()
	var u Union2[int, string]
	if !u.IsZero() || u.Value() != nil {
		t.Errorf("zero value: IsZero = %v, Value = %v", u.IsZero(), u.Value())
	}
	if _, ok := u.Get1(); ok {
		t.Error("zero value: Get1 reports a value")
	}
	if _, ok := u.Get2(); ok {
		t.Error("zero value: Get2 reports a value")
	}
	b, err := json.Marshal(u)
	if err != nil || string(b) != "null" {
		t.Errorf("Marshal(empty) = %s, %v; want null", b, err)
	}
}

func TestUnionSetGet(t *testing.T) {
	t.Parallel()
	var u Union2[int, string]
	u.Set1(7)
	if v, ok := u.Get1(); !ok || v != 7 {
		t.Errorf("Get1 = %v, %v", v, ok)
	}
	if v, ok := u.Get2(); ok || v != "" {
		t.Errorf("Get2 after Set1 = %q, %v; want the zero value and false", v, ok)
	}
	if u.IsZero() {
		t.Error("IsZero after Set1")
	}
	switch v := u.Value().(type) {
	case int:
		if v != 7 {
			t.Errorf("Value = %v", v)
		}
	default:
		t.Errorf("Value has type %T, want int", v)
	}
	u.Set2("x") // the second Set replaces the first: exactly one member is held
	if _, ok := u.Get1(); ok {
		t.Error("Get1 still reports a value after Set2")
	}
	if v, ok := u.Get2(); !ok || v != "x" {
		t.Errorf("Get2 = %q, %v", v, ok)
	}
	if s, ok := u.Value().(string); !ok || s != "x" {
		t.Errorf("Value = %#v", u.Value())
	}
}

// TestUnionSetGetEveryMember drives every accessor of every Union type through
// the sealed interfaces the decoder and the serializer use.
func TestUnionSetGetEveryMember(t *testing.T) {
	t.Parallel()
	type pair struct {
		typ reflect.Type
		n   int
	}
	for _, p := range []pair{
		{reflect.TypeFor[Union2[int, string]](), 2},
		{reflect.TypeFor[Union3[int, string, bool]](), 3},
		{reflect.TypeFor[Union4[int, string, bool, float64]](), 4},
		{reflect.TypeFor[Union5[int, string, bool, float64, []int]](), 5},
		{reflect.TypeFor[Union6[int, string, bool, float64, []int, map[string]int]](), 6},
		{reflect.TypeFor[Union7[int, string, bool, float64, []int, map[string]int, uint8]](), 7},
		{reflect.TypeFor[Union8[int, string, bool, float64, []int, map[string]int, uint8, int8]](), 8},
	} {
		t.Run(p.typ.Name(), func(t *testing.T) {
			if !p.typ.Implements(typeUnionValue) || !reflect.PointerTo(p.typ).Implements(typeUnionSetter) {
				t.Fatalf("%v does not implement the sealed interfaces", p.typ)
			}
			members := reflect.Zero(p.typ).Interface().(unionValue).unionMembers()
			if len(members) != p.n {
				t.Fatalf("unionMembers has %d entries, want %d", len(members), p.n)
			}
			for i, m := range members {
				ptr := reflect.New(p.typ)
				val := reflect.Zero(m).Interface()
				ptr.Interface().(unionSetter).unionSet(i+1, val)
				idx, held := ptr.Elem().Interface().(unionValue).unionGet()
				if idx != i+1 {
					t.Errorf("member %d: unionGet index = %d", i+1, idx)
				}
				if !reflect.DeepEqual(held, val) {
					t.Errorf("member %d: unionGet value = %#v, want %#v", i+1, held, val)
				}
				got := ptr.Elem().MethodByName("Value").Call(nil)[0].Interface()
				if !reflect.DeepEqual(got, val) {
					t.Errorf("member %d: Value = %#v, want %#v", i+1, got, val)
				}
				// GetN reports exactly the held member.
				for j := range members {
					out := ptr.Elem().MethodByName("Get" + string(rune('1'+j))).Call(nil)
					if ok := out[1].Bool(); ok != (j == i) {
						t.Errorf("member %d: Get%d ok = %v", i+1, j+1, ok)
					}
				}
				// SetN with the typed value.
				ptr2 := reflect.New(p.typ)
				ptr2.MethodByName("Set" + string(rune('1'+i))).Call([]reflect.Value{reflect.Zero(m)})
				if idx, _ := ptr2.Elem().Interface().(unionValue).unionGet(); idx != i+1 {
					t.Errorf("Set%d: index = %d", i+1, idx)
				}
			}
		})
	}
}

func TestUnionSetOutOfRangePanics(t *testing.T) {
	t.Parallel()
	defer func() {
		if recover() == nil {
			t.Error("unionSet(3) on a Union2 did not panic")
		}
	}()
	var u Union2[int, string]
	u.unionSet(3, 1)
}

func TestUnionCopyDoesNotShareTheMember(t *testing.T) {
	t.Parallel()
	var a Union2[unCat, int]
	a.Set1(unCat{PetType: "cat", Meows: 1})
	b := a
	b.Set1(unCat{PetType: "cat", Meows: 2})
	if v, _ := a.Get1(); v.Meows != 1 {
		t.Errorf("the original changed to %d", v.Meows)
	}
}

func TestUnionMembersAreTheTypeArguments(t *testing.T) {
	t.Parallel()
	got := Union3[unCat, []unDog, map[string]int]{}.unionMembers()
	want := []reflect.Type{reflect.TypeFor[unCat](), reflect.TypeFor[[]unDog](), reflect.TypeFor[map[string]int]()}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("unionMembers = %v, want %v", got, want)
	}
}

// ---- reflection -------------------------------------------------------------

// A defined type loses the methods; a type alias is the same type.
type (
	unAlias   = Union2[int, string]
	unDefined Union2[int, string]
)

func TestUnionDetectionByReflection(t *testing.T) {
	t.Parallel()
	if !isUnionType(reflect.TypeFor[unAlias]()) {
		t.Error("an alias of Union2 is not detected")
	}
	if isUnionType(reflect.TypeFor[unDefined]()) {
		t.Error("a defined type over Union2 is detected as a union (it has no methods)")
	}
	if !isUnionShape(reflect.TypeFor[unDefined]()) {
		t.Error("a defined type over Union2 is not recognised by its fields")
	}
	if isUnionShape(reflect.TypeFor[unCat]()) || isUnionShape(reflect.TypeFor[Opt[int]]()) || isUnionShape(reflect.TypeFor[int]()) {
		t.Error("isUnionShape matches an ordinary type")
	}
	if isUnionType(reflect.TypeFor[*unAlias]()) || isUnionType(reflect.TypeFor[int]()) {
		t.Error("isUnionType matches a non-union")
	}
	// A struct that embeds a union has its methods promoted but is not a union.
	type wrapper struct {
		Union2[int, string]
		X int
	}
	if isUnionType(reflect.TypeFor[wrapper]()) {
		t.Error("a struct embedding a union is detected as a union")
	}
	// reflect reads and writes the held value through the sealed interfaces.
	u := reflect.New(reflect.TypeFor[unAlias]())
	u.Interface().(unionSetter).unionSet(2, "s")
	if i, v := u.Elem().Interface().(unionValue).unionGet(); i != 2 || v != "s" {
		t.Errorf("unionGet = %d, %v", i, v)
	}
}

// ---- encoding/json ----------------------------------------------------------

func TestUnionMarshalJSON(t *testing.T) {
	t.Parallel()
	type holder struct {
		A Union2[int, string]            `json:"a"`
		B Union2[unCat, []unDog]         `json:"b"`
		C *Union2[int, string]           `json:"c"`
		D Union2[int, string]            `json:"d,omitzero"`
		E Opt[Union2[int, string]]       `json:"e"`
		F []Union2[int, bool]            `json:"f"`
		G map[string]Union2[int, string] `json:"g"`
	}
	var h holder
	h.A.Set2("hi")
	h.B.Set2([]unDog{{PetType: "dog", Barks: 1.5}})
	h.E = Some(Union2[int, string]{})
	h.E = Some(func() Union2[int, string] { var u Union2[int, string]; u.Set1(3); return u }())
	var f Union2[int, bool]
	f.Set2(true)
	h.F = []Union2[int, bool]{f}
	var g Union2[int, string]
	g.Set1(5)
	h.G = map[string]Union2[int, string]{"k": g}
	b, err := json.Marshal(h)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"a":"hi","b":[{"pet_type":"dog","barks":1.5}],"c":null,"e":3,"f":[true],"g":{"k":5}}`
	if string(b) != want {
		t.Errorf("Marshal =\n%s\nwant\n%s", b, want)
	}
}

func TestUnionMarshalJSONError(t *testing.T) {
	t.Parallel()
	var u Union2[chan int, string]
	u.Set1(make(chan int))
	if _, err := json.Marshal(u); err == nil {
		t.Error("marshalling an unmarshalable member succeeded")
	}
}

// TestUnionUnmarshalJSON pins the encoding/json path while the union decoder
// (P1-19) does not exist: the call fails loudly and stores nothing, instead of
// guessing a member.
//
// P1-19: replace this test with the round trip (`"x"` is the string member, `1`
// the int member, `[]` an error), which is what the decoder will make true.
func TestUnionUnmarshalJSON(t *testing.T) {
	t.Parallel()
	var u Union2[int, string]
	err := json.Unmarshal([]byte(`"x"`), &u)
	if !errors.Is(err, errUnionDecode) {
		t.Fatalf("Unmarshal error = %v, want errUnionDecode", err)
	}
	if !strings.Contains(err.Error(), "P1-19") {
		t.Errorf("the error does not say where it is planned: %v", err)
	}
	if !u.IsZero() {
		t.Error("a failed Unmarshal stored a value")
	}
	// A field of a struct goes through the same path.
	var h struct {
		U Union2[int, string] `json:"u"`
	}
	if err := json.Unmarshal([]byte(`{"u": 1}`), &h); !errors.Is(err, errUnionDecode) {
		t.Errorf("Unmarshal of a struct with a union = %v, want errUnionDecode", err)
	}
}

func TestUnionIsNotComparable(t *testing.T) {
	t.Parallel()
	// == on a union holding a slice or map would panic at run time, so the type is
	// not comparable at all (a blank [0]func() field): the compiler rejects ==.
	for _, typ := range []reflect.Type{
		reflect.TypeFor[Union2[int, string]](), reflect.TypeFor[Union3[[]int, int, bool]](),
		reflect.TypeFor[Union8[int, string, bool, float64, []int, map[string]int, uint8, int8]](),
	} {
		if typ.Comparable() {
			t.Errorf("%v is comparable", typ)
		}
	}
	if reflect.TypeFor[struct{ U Union2[int, string] }]().Comparable() {
		t.Error("a struct holding a union is comparable")
	}
}

// The serializer of unions is P1-20: until then it fails with a clear error
// rather than going through MarshalJSON (which ignores the schema's rules).
// UnionN.MarshalJSON itself keeps working (TestUnionMarshalJSON).
func TestSerializingAUnionIsNotImplemented(t *testing.T) {
	t.Parallel()
	type out struct {
		U Union2[int, string] `json:"u"`
	}
	var o out
	o.U.Set1(1)
	for name, v := range map[string]any{
		"the union":     o.U,
		"a struct":      o,
		"a slice":       []Union2[int, string]{o.U},
		"a pointer":     &o,
		"a map":         map[string]Union2[int, string]{"k": o.U},
		"an empty one":  Union2[int, string]{},
		"an Opt member": struct{ O Opt[Union2[int, string]] }{Some(o.U)},
	} {
		b, err := AppendJSON(nil, v)
		if !errors.Is(err, errUnionEncode) {
			t.Errorf("%s: AppendJSON = %s, %v; want errUnionEncode", name, b, err)
		} else if !strings.Contains(err.Error(), "P1-20") {
			t.Errorf("%s: the error does not say where it is planned: %v", name, err)
		}
	}
	if b, err := json.Marshal(o); err != nil || string(b) != `{"u":1}` {
		t.Errorf("encoding/json on a struct with a union = %s, %v", b, err)
	}
}

// A union filled from a single string (a query or header value) is reported
// clearly; the parameter compiler rejects such a field at Build time (P2-17).
func TestUnionFromStringIsNotImplemented(t *testing.T) {
	t.Parallel()
	ct := mustCompile(t, reflect.TypeFor[Union2[int, string]]())
	dst := reflect.New(ct.GoType).Elem()
	d := ct.SetFromString(dst, "1")
	if d == nil || d.Type != "value_error" || !strings.Contains(d.Msg, "P2-17") {
		t.Fatalf("SetFromString = %+v, want a value_error that names P2-17", d)
	}
	if !dst.Interface().(Union2[int, string]).IsZero() {
		t.Error("a failed conversion stored a value")
	}
	for _, typ := range []reflect.Type{reflect.TypeFor[*Union2[int, string]](), reflect.TypeFor[Opt[Union2[int, string]]]()} {
		n := mustCompile(t, typ)
		if d := n.SetFromString(reflect.New(typ).Elem(), "1"); d == nil || !strings.Contains(d.Msg, "P2-17") {
			t.Errorf("%v: SetFromString = %+v", typ, d)
		}
	}
}

func TestUnionUnmarshalNullIsANoOp(t *testing.T) {
	t.Parallel()
	var u Union2[int, string]
	u.Set1(4)
	if err := u.UnmarshalJSON([]byte(" null ")); err != nil {
		t.Fatal(err)
	}
	if n, ok := u.Get1(); !ok || n != 4 {
		t.Errorf("null changed the union to %#v", u.Value())
	}
}

func TestUnionUnmarshalInvalidJSON(t *testing.T) {
	t.Parallel()
	var u Union2[int, string]
	err := u.UnmarshalJSON([]byte(`{`))
	if err == nil {
		t.Error("invalid JSON accepted")
	}
	if err != nil && errors.Is(err, errUnionDecode) {
		t.Errorf("a syntax error is reported as an unimplemented decoder: %v", err)
	}
}

func TestUnionUnmarshalUncompilableUnion(t *testing.T) {
	t.Parallel()
	var u Union2[int, *string]
	err := u.UnmarshalJSON([]byte(`1`))
	if err == nil || !strings.Contains(err.Error(), "nullable") {
		t.Errorf("UnmarshalJSON on a union with a nullable member: %v", err)
	}
}
