package schema

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
)

// ---- default:"null" ----------------------------------------------------------

type nInt struct {
	V Opt[int] `json:"v" default:"null"`
}
type nStr struct {
	V Opt[string] `json:"v" default:"null"`
}
type nList struct {
	V Opt[[]string] `json:"v" default:"null"`
}
type nModel struct {
	V Opt[pInner] `json:"v" default:"null"`
}
type nPtr struct {
	V *string `json:"v" default:"null"`
}

// default:"null" on an Opt is `x: T | None = None`: the member is unset when the
// key is missing, null for null and a value otherwise, for every kind of T.
func TestOptNullDefault(t *testing.T) {
	t.Parallel()
	check := func(t *testing.T, name string, absent, null, value any, state func(any) (set, isNull, ok bool)) {
		t.Helper()
		if set, _, ok := state(absent); set || ok {
			t.Errorf("%s: a missing key is unset (set=%v has value=%v)", name, set, ok)
		}
		if set, isNull, ok := state(null); !set || !isNull || ok {
			t.Errorf("%s: null is set and null (%v %v %v)", name, set, isNull, ok)
		}
		if set, isNull, ok := state(value); !set || isNull || !ok {
			t.Errorf("%s: a value is set (%v %v %v)", name, set, isNull, ok)
		}
		if FieldsSet(absent) != nil || !slices.Equal(FieldsSet(null), []string{"v"}) || !slices.Equal(FieldsSet(value), []string{"v"}) {
			t.Errorf("%s: FieldsSet = %v %v %v", name, FieldsSet(absent), FieldsSet(null), FieldsSet(value))
		}
	}
	st := func(o interface {
		IsSet() bool
		IsNull() bool
	}, ok bool) (bool, bool, bool) {
		return o.IsSet(), o.IsNull(), ok
	}
	t.Run("int", func(t *testing.T) {
		a := mustAdapter[nInt](t)
		get := func(doc string) any { v, err := a.ValidateJSON([]byte(doc)); must(t, err); return v }
		check(t, "int", get(`{}`), get(`{"v":null}`), get(`{"v":0}`), func(x any) (bool, bool, bool) {
			o := x.(nInt).V
			_, ok := o.Get()
			return st(o, ok)
		})
	})
	t.Run("string", func(t *testing.T) {
		a := mustAdapter[nStr](t)
		get := func(doc string) any { v, err := a.ValidateJSON([]byte(doc)); must(t, err); return v }
		check(t, "string", get(`{}`), get(`{"v":null}`), get(`{"v":"null"}`), func(x any) (bool, bool, bool) {
			o := x.(nStr).V
			_, ok := o.Get()
			return st(o, ok)
		})
		// the default is not the text "null"
		v := get(`{}`).(nStr)
		if s, ok := v.V.Get(); ok || s != "" {
			t.Errorf("the default of an Opt[string] is not the string null: %q %v", s, ok)
		}
	})
	t.Run("list", func(t *testing.T) {
		a := mustAdapter[nList](t)
		get := func(doc string) any { v, err := a.ValidateJSON([]byte(doc)); must(t, err); return v }
		check(t, "list", get(`{}`), get(`{"v":null}`), get(`{"v":[]}`), func(x any) (bool, bool, bool) {
			o := x.(nList).V
			_, ok := o.Get()
			return st(o, ok)
		})
	})
	t.Run("model", func(t *testing.T) {
		a := mustAdapter[nModel](t)
		get := func(doc string) any { v, err := a.ValidateJSON([]byte(doc)); must(t, err); return v }
		check(t, "model", get(`{}`), get(`{"v":null}`), get(`{"v":{}}`), func(x any) (bool, bool, bool) {
			o := x.(nModel).V
			_, ok := o.Get()
			return st(o, ok)
		})
	})
	t.Run("pointer", func(t *testing.T) {
		a := mustAdapter[nPtr](t)
		v, err := a.ValidateJSON([]byte(`{}`))
		must(t, err)
		if v.V != nil {
			t.Errorf("a pointer with default:null is nil, got %q", *v.V)
		}
	})
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestOptNullDefaultSchemaAndDump(t *testing.T) {
	t.Parallel()
	for name, typ := range map[string]*Type{
		"int": compileT[nInt](t), "string": compileT[nStr](t), "list": compileT[nList](t),
		"model": compileT[nModel](t), "ptr": compileT[nPtr](t),
	} {
		s := schemaText(t, typ, ModeValidation)
		if !strings.Contains(s, `"default":null`) || !strings.Contains(s, `{"type":"null"}`) {
			t.Errorf("%s: want anyOf [T, null] with default null: %s", name, s)
		}
	}
	// exclude_defaults drops a member that is null, unset or null by default
	got, _ := DumpJSON(nInt{}, ExcludeDefaults(true))
	want := `{}`
	if string(got) != want {
		t.Errorf("unset: %s", got)
	}
	if got, _ = DumpJSON(nInt{V: Null[int]()}, ExcludeDefaults(true)); string(got) != `{}` {
		t.Errorf("null: %s", got)
	}
	if got, _ = DumpJSON(nInt{V: Some(0)}, ExcludeDefaults(true)); string(got) != `{"v":0}` {
		t.Errorf("value: %s", got)
	}
	if got, _ = DumpJSON(nInt{}); string(got) != `{"v":null}` {
		t.Errorf("a plain dump: %s", got)
	}
	if got, _ = DumpJSON(nInt{}, ExcludeUnset(true)); string(got) != `{}` {
		t.Errorf("exclude_unset: %s", got)
	}
	if got, _ = DumpJSON(nInt{V: Null[int]()}, ExcludeUnset(true)); string(got) != `{"v":null}` {
		t.Errorf("exclude_unset keeps a set null: %s", got)
	}
	// the default must not break the decoder of a member of another type
	if _, err := NewTypeAdapter[nStr](); err != nil {
		t.Fatal(err)
	}
}

func TestOptNullDefaultApplyPatch(t *testing.T) {
	t.Parallel()
	stored := nInt{V: Some(5)}
	ApplyPatch(&stored, mustAdapterValue[nInt](t, `{}`))
	if v, _ := stored.V.Get(); v != 5 {
		t.Errorf("an empty patch changed the value: %+v", stored)
	}
	ApplyPatch(&stored, mustAdapterValue[nInt](t, `{"v":null}`))
	if !stored.V.IsNull() {
		t.Errorf("null patch: %+v", stored)
	}
	ApplyPatch(&stored, mustAdapterValue[nInt](t, `{"v":7}`))
	if v, ok := stored.V.Get(); !ok || v != 7 {
		t.Errorf("value patch: %+v", stored)
	}
}

func mustAdapterValue[T any](t testing.TB, doc string) T {
	t.Helper()
	v, err := mustAdapter[T](t).ValidateJSON([]byte(doc))
	must(t, err)
	return v
}

// ---- values built by hand ---------------------------------------------------------

// A Go program that builds Item{Name: Some("x")} gets what pydantic's Item(name="x")
// has: tax and tags hold their defaults, though they are not set.
func TestOptBuiltValueHasDefaults(t *testing.T) {
	t.Parallel()
	built := pItem{Name: Some("x")}
	tests := []struct {
		name string
		opts []DumpOption
		want string
	}{
		{"plain", nil, `{"name":"x","description":null,"price":null,"tax":10.5,"tags":[]}`},
		{"exclude_unset", []DumpOption{ExcludeUnset(true)}, `{"name":"x"}`},
		{"exclude_defaults", []DumpOption{ExcludeDefaults(true)}, `{"name":"x"}`},
		{"exclude_none", []DumpOption{ExcludeNone(true)}, `{"name":"x","tax":10.5,"tags":[]}`},
		{"unset+none", []DumpOption{ExcludeUnset(true), ExcludeNone(true)}, `{"name":"x"}`},
		{"defaults+none", []DumpOption{ExcludeDefaults(true), ExcludeNone(true)}, `{"name":"x"}`},
	}
	for _, tt := range tests {
		got, err := DumpJSON(built, tt.opts...)
		if err != nil || string(got) != tt.want {
			t.Errorf("%s: %s %v, want %s", tt.name, got, err, tt.want)
		}
		// the same through a decoded value
		dec := validatePartial[pItem](t, `{"name":"x"}`)
		got2, _ := DumpJSON(dec, tt.opts...)
		if string(got2) != tt.want {
			t.Errorf("%s (decoded): %s, want %s", tt.name, got2, tt.want)
		}
	}
	// set to the default value: exclude_unset keeps it, exclude_defaults drops it
	set := pItem{Name: Some("x"), Tax: Some(10.5)}
	if got, _ := DumpJSON(set, ExcludeUnset(true)); string(got) != `{"name":"x","tax":10.5}` {
		t.Errorf("exclude_unset: %s", got)
	}
	if got, _ := DumpJSON(set, ExcludeDefaults(true)); string(got) != `{"name":"x"}` {
		t.Errorf("exclude_defaults: %s", got)
	}
	// an explicit null stays null
	if got, _ := DumpJSON(pItem{Tax: Null[float64]()}); !strings.Contains(string(got), `"tax":null`) {
		t.Errorf("explicit null: %s", got)
	}
	// the dump of a built value is what a decode of its own dump gives (JSONable too)
	j, err := JSONable(built)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(j)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	if m["tax"] != 10.5 || m["tags"] == nil {
		t.Errorf("JSONable = %v", m)
	}
	// nested: Opt[Model] and a list of models built by hand
	o := pBuilt{Item: Some(pItem{Name: Some("n")}), List: Some([]pItem{{}, {Price: Some(1.0)}})}
	got, _ := DumpJSON(o, ExcludeUnset(true))
	if string(got) != `{"item":{"name":"n"},"list":[{},{"price":1.0}]}` {
		t.Errorf("nested exclude_unset: %s", got)
	}
	got, _ = DumpJSON(o)
	if !strings.Contains(string(got), `"tax":10.5,"tags":[]`) || strings.Contains(string(got), `"tax":null`) {
		t.Errorf("nested plain: %s", got)
	}
}

type pBuilt struct {
	Item Opt[pItem]   `json:"item"`
	List Opt[[]pItem] `json:"list"`
}

// ---- null is a set value of an Opt that accepts it ----------------------------------

type nAny struct {
	A Opt[any]    `json:"a" default:"1"`
	P Opt[*int]   `json:"p" default:"1"`
	R Opt[[]byte] `json:"r" default:"\"x\""`
	S Opt[int]    `json:"s" default:"2"`
}

func TestOptNotNullDefaultAcceptsNullOfNullableElement(t *testing.T) {
	t.Parallel()
	a := mustAdapter[nAny](t)
	got, err := a.ValidateJSON([]byte(`{"a":null,"p":null}`))
	must(t, err)
	if !got.A.IsNull() || !got.P.IsNull() {
		t.Errorf("null is kept for Opt[any] and Opt[*int]: %+v %+v", got.A, got.P)
	}
	if !slices.Equal(FieldsSet(got), []string{"a", "p"}) {
		t.Errorf("FieldsSet = %v", FieldsSet(got))
	}
	var dst nAny
	ApplyPatch(&dst, got)
	if !dst.A.IsNull() || !dst.P.IsNull() {
		t.Errorf("ApplyPatch copies the nulls: %+v", dst)
	}
	// a type that has no null still rejects it
	_, err = a.ValidateJSON([]byte(`{"s":null}`))
	errs := detailsOf(t, err)
	if len(errs) != 1 || errs[0].Loc[0] != "s" {
		t.Errorf("null for Opt[int] default 2: %v", errs)
	}
	// and a missing key keeps the default
	got, err = a.ValidateJSON([]byte(`{}`))
	must(t, err)
	if v, ok := got.A.Get(); !ok || v != float64(1) && v != int64(1) && v != 1 {
		t.Errorf("default of Opt[any] = %#v %v", v, ok)
	}
	if got.A.IsSet() {
		t.Error("a default is not set")
	}
}

// ---- Patch without compiling the whole destination -----------------------------------

type lockedModel struct {
	Mu   sync.Mutex // exported, and not a schema type: Compile rejects the struct
	Ch   chan int
	Name Opt[string] `json:"name"`
	Tags []string    `json:"tags"`
}

type embBase struct {
	Base Opt[string] `json:"base"`
}

type embOuter struct {
	embBase
	Own Opt[int] `json:"own"`
}

// EmbBase is exported: an embedded pointer to it can be allocated.
type EmbBase struct {
	Base Opt[string] `json:"base"`
}

type embPtrOuter struct {
	*EmbBase
	Own Opt[int] `json:"own"`
}

func TestApplyPatchFromTypeThatCannotBeCompiled(t *testing.T) {
	t.Parallel()
	var dst lockedModel
	if _, err := Compile(reflect.TypeFor[lockedModel]()); err == nil {
		t.Fatal("the test needs a type that Compile rejects")
	}
	type patch struct {
		Name Opt[string] `json:"name"`
	}
	if err := ApplyPatchFrom(&dst, patch{Name: Some("x")}); err != nil {
		t.Fatal(err)
	}
	if v, _ := dst.Name.Get(); v != "x" {
		t.Errorf("dst = %+v", dst.Name)
	}
	// the source need not be compilable either
	if err := ApplyPatchFrom(&patch{}, lockedModel{Name: Null[string]()}); err != nil {
		t.Fatal(err)
	}
	if got := FieldsSet(&lockedModel{Name: Some("n")}); !slices.Equal(got, []string{"name"}) {
		t.Errorf("FieldsSet = %v", got)
	}
}

func TestPatchEmbedded(t *testing.T) {
	t.Parallel()
	var dst embOuter
	ApplyPatch(&dst, embOuter{embBase: embBase{Base: Some("b")}, Own: Some(1)})
	if v, _ := dst.Base.Get(); v != "b" {
		t.Errorf("promoted member: %+v", dst)
	}
	if got := FieldsSet(dst); !slices.Equal(got, []string{"base", "own"}) {
		t.Errorf("FieldsSet = %v", got)
	}
	// a nil embedded pointer in the source has nothing to copy; in the destination it is allocated
	var pd embPtrOuter
	if err := ApplyPatchFrom(&pd, embPtrOuter{Own: Some(2)}); err != nil {
		t.Fatal(err)
	}
	if pd.EmbBase != nil {
		t.Errorf("nothing was set in the embedded struct, but it was allocated: %+v", pd)
	}
	if got := FieldsSet(embPtrOuter{}); !slices.Equal(got, nil) {
		t.Errorf("FieldsSet of a nil embedded pointer = %v", got)
	}
	if err := ApplyPatchFrom(&pd, embPtrOuter{EmbBase: &EmbBase{Base: Some("x")}}); err != nil {
		t.Fatal(err)
	}
	if pd.EmbBase == nil || !pd.Base.IsSet() {
		t.Errorf("the embedded pointer is allocated for a set member: %+v", pd)
	}
}

func TestPatchProperties(t *testing.T) {
	t.Parallel()
	docs := []string{`{}`, `{"name":null}`, `{"name":"a","tax":1,"tags":["x"]}`, `{"description":"d","price":null}`, `{"tax":3}`}
	for _, d1 := range docs {
		for _, d2 := range docs {
			stored := validatePartial[pItem](t, d1)
			patch := validatePartial[pItem](t, d2)
			once := stored
			ApplyPatch(&once, patch)
			twice := once
			ApplyPatch(&twice, patch)
			if !reflect.DeepEqual(once, twice) {
				t.Errorf("%s + %s: not idempotent: %+v vs %+v", d1, d2, once, twice)
			}
			same := stored
			ApplyPatch(&same, pItem{})
			if !reflect.DeepEqual(same, stored) {
				t.Errorf("an empty patch changed %s", d1)
			}
			// what the patch set is what the result has
			for _, name := range FieldsSet(patch) {
				if !slices.Contains(FieldsSet(once), name) {
					t.Errorf("%s + %s: %s lost", d1, d2, name)
				}
			}
		}
	}
	// a mismatch of types is an error and names the member
	type bad struct {
		Name int `json:"name"`
	}
	err := ApplyPatchFrom(&bad{}, pItem{Name: Some("x")})
	if err == nil || !strings.Contains(err.Error(), `"name"`) {
		t.Errorf("err = %v", err)
	}
	if err := ApplyPatchFrom(nil, pItem{}); err == nil {
		t.Error("nil destination")
	}
	if err := ApplyPatchFrom(&pItem{}, 5); err == nil {
		t.Error("source is not a struct")
	}
}

// ApplyPatch on separate values from many goroutines (a shared one needs the
// caller's lock) is race free.
func TestPatchConcurrent(t *testing.T) {
	t.Parallel()
	patch := validatePartial[pItem](t, `{"name":"n","tags":["a"]}`)
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			for range 50 {
				var dst pItem
				ApplyPatch(&dst, patch)
				if v, _ := dst.Name.Get(); v != "n" {
					t.Error("lost")
				}
				_ = FieldsSet(dst)
			}
		})
	}
	wg.Wait()
}

func FuzzApplyPatch(f *testing.F) {
	for _, s := range []string{`{}`, `{"name":null}`, `{"name":"a","tax":1,"tags":["x"]}`, `{"price":2}`} {
		f.Add([]byte(`{"name":"s","tax":2.5}`), []byte(s))
	}
	a, err := NewTypeAdapter[pItem]()
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, d1, d2 []byte) {
		stored, err1 := a.ValidateJSON(d1)
		patch, err2 := a.ValidateJSON(d2)
		if err1 != nil || err2 != nil {
			return
		}
		once := stored
		ApplyPatch(&once, patch)
		twice := once
		ApplyPatch(&twice, patch)
		if !reflect.DeepEqual(once, twice) {
			t.Fatalf("not idempotent")
		}
		same := stored
		ApplyPatch(&same, pItem{})
		if !reflect.DeepEqual(same, stored) {
			t.Fatalf("an empty patch changed the value")
		}
		// the members the patch set are exactly the ones that differ in state or are set
		for _, name := range FieldsSet(patch) {
			if !slices.Contains(FieldsSet(once), name) {
				t.Fatalf("%s lost", name)
			}
		}
	})
}
