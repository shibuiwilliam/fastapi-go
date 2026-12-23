package jsonx

import (
	"encoding/json"
	"math"
	"math/big"
	"reflect"
	"slices"
	"sync"
	"testing"
)

func TestObjectOrderAndSet(t *testing.T) {
	t.Parallel()
	o := NewObject()
	o.Set("openapi", "3.1.0").Set("info", 1).Set("paths", NewObject())
	o.Set("info", 2) // replace keeps the original position
	got, err := o.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"openapi":"3.1.0","info":2,"paths":{}}`; string(got) != want {
		t.Errorf("got %s want %s", got, want)
	}
	if o.Len() != 3 {
		t.Errorf("Len = %d", o.Len())
	}
}

func TestObjectGetDeleteLarge(t *testing.T) {
	t.Parallel()
	o := NewObject()
	var keys []string
	for i := range 40 {
		k := "k" + string(rune('A'+i))
		keys = append(keys, k)
		o.Set(k, i)
	}
	for i, k := range keys {
		v, ok := o.Get(k)
		if !ok || v != i {
			t.Fatalf("Get(%q) = %v, %v", k, v, ok)
		}
	}
	if !o.Delete("kC") || o.Delete("kC") {
		t.Fatal("Delete semantics wrong")
	}
	if _, ok := o.Get("kC"); ok {
		t.Fatal("deleted key still found")
	}
	if v, ok := o.Get("kD"); !ok || v != 3 {
		t.Fatalf("index stale after delete: %v %v", v, ok)
	}
	o.Set("kC", "again")
	if got := slices.Collect(o.Keys()); got[len(got)-1] != "kC" || len(got) != 40 {
		t.Errorf("re-added key should go last: %v", got[len(got)-3:])
	}
}

func TestObjectNilSafe(t *testing.T) {
	t.Parallel()
	var o *Object
	if o.Len() != 0 {
		t.Error("nil Len")
	}
	if _, ok := o.Get("a"); ok {
		t.Error("nil Get")
	}
	if b, err := Marshal(o); err != nil || string(b) != "null" {
		t.Errorf("nil Marshal = %q, %v", b, err)
	}
	for range o.All() {
		t.Error("nil All yielded")
	}
}

func TestObjectSortKeys(t *testing.T) {
	t.Parallel()
	o := NewObject(Member{"b", 1}, Member{"a", 2}, Member{"c", 3})
	o.SortKeys()
	got, _ := o.MarshalJSON()
	if string(got) != `{"a":2,"b":1,"c":3}` {
		t.Errorf("got %s", got)
	}
	if v, _ := o.Get("b"); v != 1 {
		t.Errorf("Get after sort = %v", v)
	}
}

func TestObjectAll(t *testing.T) {
	t.Parallel()
	o := NewObject(Member{"x", 1}, Member{"y", 2}, Member{"z", 3})
	var ks []string
	for k := range o.All() {
		ks = append(ks, k)
		if k == "y" {
			break
		}
	}
	if !reflect.DeepEqual(ks, []string{"x", "y"}) {
		t.Errorf("got %v", ks)
	}
}

func TestObjectEncodeValues(t *testing.T) {
	t.Parallel()
	type pt struct {
		X int `json:"x"`
	}
	big1, _ := new(big.Int).SetString("123456789012345678901234567890", 10)
	o := NewObject(
		Member{"null", nil},
		Member{"bool", true},
		Member{"str", "a\"<>&\u2028\n\x00é"},
		Member{"int", -5},
		Member{"i8", int8(-8)},
		Member{"u64", uint64(math.MaxUint64)},
		Member{"f64", 1.0},
		Member{"f64b", 0.1},
		Member{"f32", float32(0.1)},
		Member{"big", big1},
		Member{"num", json.Number("1.50")},
		Member{"raw", json.RawMessage(` { "a" : 1 } `)},
		Member{"slice", []any{1, "a", nil, []any{}}},
		Member{"map", map[string]any{"b": 1, "a": 2}},
		Member{"strs", []string{"p", "q"}},
		Member{"struct", pt{X: 3}},
		Member{"nested", NewObject(Member{"k", NewObject()})},
	)
	got, err := o.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	want := `{"null":null,"bool":true,"str":"a\"<>&` + "\u2028" + `\n\u0000é","int":-5,"i8":-8,"u64":18446744073709551615,` +
		`"f64":1.0,"f64b":0.1,"f32":0.1,"big":123456789012345678901234567890,"num":1.50,"raw":{"a":1},` +
		`"slice":[1,"a",null,[]],"map":{"a":2,"b":1},"strs":["p","q"],"struct":{"x":3},"nested":{"k":{}}}`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if !json.Valid(got) {
		t.Error("invalid JSON")
	}
}

func TestObjectEncodeErrors(t *testing.T) {
	t.Parallel()
	for name, v := range map[string]any{
		"nan":        math.NaN(),
		"inf":        math.Inf(1),
		"f32 nan":    float32(math.NaN()),
		"nested nan": []any{NewObject(Member{"a", math.NaN()})},
		"bad number": json.Number("abc"),
		"chan":       make(chan int),
	} {
		if b, err := NewObject(Member{"k", v}).MarshalJSON(); err == nil {
			t.Errorf("%s: got %q, want error", name, b)
		}
	}
}

func TestObjectUnmarshalJSON(t *testing.T) {
	t.Parallel()
	var o Object
	if err := json.Unmarshal([]byte(`{"b":1,"a":{"z":[1,2.5],"y":null}}`), &o); err != nil {
		t.Fatal(err)
	}
	got, _ := o.MarshalJSON()
	if string(got) != `{"b":1,"a":{"z":[1,2.5],"y":null}}` {
		t.Errorf("got %s", got)
	}
	if err := o.UnmarshalJSON([]byte(`[1]`)); err == nil {
		t.Error("want error for non-object")
	}
	if err := o.UnmarshalJSON([]byte(`{`)); err == nil {
		t.Error("want error for bad JSON")
	}
}

// readAll exercises every read method from many goroutines. Run with -race.
func readAll(t *testing.T, o *Object, keys []string) {
	t.Helper()
	want, err := o.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 50 {
				for _, k := range keys {
					if _, ok := o.Get(k); !ok {
						t.Errorf("Get(%q) missing", k)
						return
					}
				}
				if _, ok := o.Get("absent"); ok {
					t.Error("Get(absent) found")
				}
				if o.Len() != len(keys) {
					t.Errorf("Len = %d", o.Len())
				}
				n := 0
				for range o.All() {
					n++
				}
				for range o.Keys() {
					n++
				}
				if n != 2*len(keys) {
					t.Errorf("iterated %d", n)
				}
				got, err := o.AppendJSON(nil)
				if err != nil || string(got) != string(want) {
					t.Errorf("AppendJSON = %s, %v", got, err)
				}
				if got, err := o.MarshalJSON(); err != nil || string(got) != string(want) {
					t.Errorf("MarshalJSON = %s, %v", got, err)
				}
			}
		})
	}
	wg.Wait()
}

func manyKeys(n int) []string {
	keys := make([]string, n)
	for i := range keys {
		keys[i] = "key" + string(rune('z'-i))
	}
	return keys
}

func TestObjectConcurrentReads(t *testing.T) {
	t.Parallel()
	keys := manyKeys(12)
	build := func() *Object {
		o := NewObject()
		for i, k := range keys {
			o.Set(k, i)
		}
		return o
	}
	t.Run("after SortKeys", func(t *testing.T) {
		t.Parallel()
		o := build()
		o.SortKeys()
		readAll(t, o, keys)
	})
	t.Run("after Delete", func(t *testing.T) {
		t.Parallel()
		o := build()
		o.Set("extra", 1)
		o.Delete("extra")
		o.Delete(keys[3])
		readAll(t, o, slices.Delete(slices.Clone(keys), 3, 4))
	})
	t.Run("after UnmarshalJSON", func(t *testing.T) {
		t.Parallel()
		src, _ := build().MarshalJSON()
		var o Object
		if err := o.UnmarshalJSON(src); err != nil {
			t.Fatal(err)
		}
		readAll(t, &o, keys)
	})
	t.Run("after ParseOrdered", func(t *testing.T) {
		t.Parallel()
		src, _ := build().MarshalJSON()
		v, err := ParseOrdered(src)
		if err != nil {
			t.Fatal(err)
		}
		readAll(t, v.(*Object), keys)
	})
	t.Run("grown past the threshold by Set", func(t *testing.T) {
		t.Parallel()
		readAll(t, build(), keys)
	})
}

func TestObjectIndexMaintenance(t *testing.T) {
	t.Parallel()
	o := NewObject()
	for i, k := range manyKeys(indexThreshold) {
		o.Set(k, i)
	}
	if o.index != nil {
		t.Fatal("index built at the threshold; want it only above")
	}
	o.Set("more", 1)
	if o.index == nil {
		t.Fatal("index not built when growing past the threshold")
	}
	o.Delete("more")
	if o.index != nil {
		t.Fatal("index kept after shrinking to the threshold")
	}
	if _, ok := o.Get("more"); ok {
		t.Fatal("deleted key found")
	}
	// Get must not build an index lazily.
	o2 := &Object{keys: manyKeys(12), vals: make([]any, 12)}
	if _, ok := o2.Get(o2.keys[11]); !ok || o2.index != nil {
		t.Fatalf("Get found=%v, wrote index=%v", ok, o2.index != nil)
	}
}

func TestObjectDeleteClearsTail(t *testing.T) {
	t.Parallel()
	o := NewObject(Member{"a", &struct{}{}}, Member{"b", &struct{}{}}, Member{"c", &struct{}{}})
	keys, vals := o.keys, o.vals
	o.Delete("a")
	if keys[:3][2] != "" || vals[:3][2] != nil {
		t.Errorf("vacated slot not zeroed: %q %v", keys[:3][2], vals[:3][2])
	}
}

func TestObjectUnmarshalNull(t *testing.T) {
	t.Parallel()
	o := NewObject(Member{"keep", 1})
	if err := o.UnmarshalJSON([]byte(` null `)); err != nil {
		t.Fatal(err)
	}
	if v, ok := o.Get("keep"); !ok || v != 1 || o.Len() != 1 {
		t.Errorf("null must leave the object unchanged: %v %v", v, ok)
	}
	var st struct {
		M *Object `json:"m"`
		N Object  `json:"n"`
	}
	if err := json.Unmarshal([]byte(`{"m":null,"n":null}`), &st); err != nil {
		t.Fatal(err)
	}
	if st.M != nil || st.N.Len() != 0 {
		t.Errorf("got %+v", st)
	}
}

func TestObjectUnmarshalDoesNotShareState(t *testing.T) {
	t.Parallel()
	src, _ := NewObject().Set("a", 1).MarshalJSON()
	var o Object
	if err := o.UnmarshalJSON(src); err != nil {
		t.Fatal(err)
	}
	o.Set("b", 2)
	if got, _ := o.MarshalJSON(); string(got) != `{"a":1,"b":2}` {
		t.Errorf("got %s", got)
	}
}

func TestValidNumber(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]bool{
		"0": true, "-0": true, "1": true, "12": true, "1.5": true, "-1.5e+3": true, "1E5": true, "0.1": true,
		"": false, " 1": false, "1 ": false, "1\n": false, "\t1": false, "01": false, "+1": false, ".5": false,
		"1.": false, "1e": false, "1e+": false, "-": false, "NaN": false, "0x1": false, "1_0": false, "1,2": false,
	} {
		if got := validNumber(in); got != want {
			t.Errorf("validNumber(%q) = %v, want %v", in, got, want)
		}
	}
	for _, n := range []json.Number{" 1", "1\n", "\n1"} {
		if b, err := NewObject(Member{"n", n}).MarshalJSON(); err == nil {
			t.Errorf("json.Number(%q): got %s, want error", string(n), b)
		}
	}
}

func TestObjectClone(t *testing.T) {
	t.Parallel()
	inner := NewObject(Member{Key: "x", Value: 1})
	o := NewObject(Member{Key: "b", Value: inner}, Member{Key: "a", Value: []any{inner, "s"}})
	for i := range 20 { // beyond the index threshold
		o.Set("k"+string(rune('a'+i)), i)
	}
	c := o.Clone()
	want, _ := o.MarshalJSON()
	if got, _ := c.MarshalJSON(); string(got) != string(want) {
		t.Fatalf("clone differs: %s vs %s", got, want)
	}
	// modifying the clone leaves the original alone, at every depth
	cb, _ := c.Get("b")
	cb.(*Object).Set("x", 2)
	ca, _ := c.Get("a")
	ca.([]any)[0].(*Object).Set("y", 3)
	c.Set("new", true)
	c.Delete("kc")
	if got, _ := o.MarshalJSON(); string(got) != string(want) {
		t.Errorf("the original changed: %s", got)
	}
	if v, ok := c.Get("kd"); !ok || v != 3 {
		t.Errorf("the clone's index is broken: %v %v", v, ok)
	}
	var nilObj *Object
	if nilObj.Clone() != nil {
		t.Error("nil clones to nil")
	}
}
