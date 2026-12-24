package schema

import (
	"reflect"
	"testing"
)

type accCat struct {
	Name string `json:"name"`
}

type accDog struct {
	Bark bool `json:"bark"`
}

type accItem struct {
	A Opt[int]       `json:"a"`
	B Opt[string]    `json:"b" default:"x"`
	C Opt[int]       `json:"c" default:"null"`
	D int            `json:"d" default:"7"`
	E []string       `json:"e" default:"[\"p\",\"q\"]"`
	F *accCat        `json:"f" default:"{\"name\":\"n\"}"`
	G Opt[accCat]    `json:"g" default:"{\"name\":\"og\"}"`
	H string         `json:"h"`
	I map[string]int `json:"i" default:"{\"k\":1}"`
}

func TestOptAccess(t *testing.T) {
	t.Parallel()

	t.Run("state of a value that is not an Opt", func(t *testing.T) {
		if _, ok := OptStateOf(reflect.ValueOf(1)); ok {
			t.Fatal("int is not an Opt")
		}
		if _, ok := OptInner(reflect.ValueOf("x")); ok {
			t.Fatal("string is not an Opt")
		}
		var s string
		if _, ok := OptSetValue(reflect.ValueOf(&s).Elem()); ok {
			t.Fatal("string is not an Opt")
		}
		if OptSetNull(reflect.ValueOf(&s).Elem()) || OptClear(reflect.ValueOf(&s).Elem()) || OptMarkDefault(reflect.ValueOf(&s).Elem()) {
			t.Fatal("string is not an Opt")
		}
	})

	t.Run("read through a value that is not addressable", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			o     Opt[int]
			state OptState
			has   bool
			val   int
		}{
			{"unset", Opt[int]{}, OptStateUnset, false, 0},
			{"null", Null[int](), OptStateNull, false, 0},
			{"value", Some(0), OptStateValue, true, 0},
			{"value 5", Some(5), OptStateValue, true, 5},
		} {
			v := reflect.ValueOf(tc.o)
			st, ok := OptStateOf(v)
			if !ok || st != tc.state {
				t.Errorf("%s: state = %v %v, want %v", tc.name, st, ok, tc.state)
			}
			inner, has := OptInner(v)
			if has != tc.has {
				t.Errorf("%s: has = %v", tc.name, has)
			}
			if has && int(inner.Int()) != tc.val {
				t.Errorf("%s: inner = %v", tc.name, inner)
			}
		}
	})

	t.Run("write", func(t *testing.T) {
		var o Opt[string]
		v := reflect.ValueOf(&o).Elem()
		inner, ok := OptSetValue(v)
		if !ok || !inner.CanSet() || inner.Kind() != reflect.String {
			t.Fatalf("OptSetValue = %v %v", inner, ok)
		}
		inner.SetString("hello")
		if got, ok := o.Get(); !ok || got != "hello" || !o.IsSet() || o.IsNull() {
			t.Fatalf("after OptSetValue: %+v", o)
		}
		if o != Some("hello") {
			t.Fatalf("o = %+v, want Some(hello)", o)
		}
		// a second call starts from the zero value again
		inner, _ = OptSetValue(v)
		if inner.String() != "" {
			t.Fatalf("inner not reset: %q", inner.String())
		}
		inner.SetString("z")

		if !OptSetNull(v) || !o.IsNull() || !o.IsSet() {
			t.Fatalf("OptSetNull: %+v", o)
		}
		if _, has := OptInner(v); has {
			t.Fatal("a null Opt has no value")
		}

		inner, _ = OptSetValue(v)
		inner.SetString("w")
		if !OptClear(v) || o.IsSet() || !o.IsZero() {
			t.Fatalf("OptClear: %+v", o)
		}

		inner, _ = OptSetValue(v)
		inner.SetString("d")
		if !OptMarkDefault(v) {
			t.Fatal("OptMarkDefault")
		}
		if o.IsSet() || o.IsZero() {
			t.Fatalf("a defaulted Opt is not set and not zero: %+v", o)
		}
		if got, ok := o.Get(); !ok || got != "d" {
			t.Fatalf("defaulted Get = %q %v", got, ok)
		}
		if st, _ := OptStateOf(v); st != OptStateDefault {
			t.Fatalf("state = %v", st)
		}
	})

	t.Run("a value that is not addressable cannot be written", func(t *testing.T) {
		v := reflect.ValueOf(Opt[int]{})
		if _, ok := OptSetValue(v); ok {
			t.Fatal("OptSetValue on a non-addressable value")
		}
		if OptSetNull(v) {
			t.Fatal("OptSetNull on a non-addressable value")
		}
	})

	t.Run("struct inner", func(t *testing.T) {
		var o Opt[accCat]
		inner, ok := OptSetValue(reflect.ValueOf(&o).Elem())
		if !ok {
			t.Fatal("OptSetValue")
		}
		inner.Field(0).SetString("tom")
		if got, _ := o.Get(); got.Name != "tom" {
			t.Fatalf("got %+v", got)
		}
	})
}

func TestUnionAccess(t *testing.T) {
	t.Parallel()
	type Pet = Union2[accCat, accDog]
	type Prim = Union3[int64, string, bool]

	t.Run("not a union", func(t *testing.T) {
		if _, _, ok := UnionHeld(reflect.ValueOf(1)); ok {
			t.Fatal("int is not a union")
		}
		var x accCat
		if err := UnionSet(reflect.ValueOf(&x).Elem(), 0, reflect.ValueOf(1)); err == nil {
			t.Fatal("expected an error")
		}
	})

	t.Run("empty", func(t *testing.T) {
		var p Pet
		i, _, ok := UnionHeld(reflect.ValueOf(p))
		if !ok || i != -1 {
			t.Fatalf("empty: %d %v", i, ok)
		}
	})

	t.Run("read by value and by address", func(t *testing.T) {
		var p Pet
		p.Set2(accDog{Bark: true})
		for _, v := range []reflect.Value{reflect.ValueOf(p), reflect.ValueOf(&p).Elem()} {
			i, m, ok := UnionHeld(v)
			if !ok || i != 1 {
				t.Fatalf("held = %d %v", i, ok)
			}
			if m.Type() != reflect.TypeFor[accDog]() || !m.Field(0).Bool() {
				t.Fatalf("member = %v", m)
			}
		}
	})

	t.Run("write", func(t *testing.T) {
		var p Pet
		v := reflect.ValueOf(&p).Elem()
		if err := UnionSet(v, 0, reflect.ValueOf(accCat{Name: "tom"})); err != nil {
			t.Fatal(err)
		}
		if c, ok := p.Get1(); !ok || c.Name != "tom" {
			t.Fatalf("p = %+v", p)
		}
		if err := UnionSet(v, 1, reflect.ValueOf(accDog{Bark: true})); err != nil {
			t.Fatal(err)
		}
		if d, ok := p.Get2(); !ok || !d.Bark {
			t.Fatalf("p = %+v", p)
		}
	})

	t.Run("write errors", func(t *testing.T) {
		var p Pet
		v := reflect.ValueOf(&p).Elem()
		if err := UnionSet(v, 2, reflect.ValueOf(accDog{})); err == nil {
			t.Error("index out of range")
		}
		if err := UnionSet(v, -1, reflect.ValueOf(accDog{})); err == nil {
			t.Error("negative index")
		}
		if err := UnionSet(v, 0, reflect.ValueOf(accDog{})); err == nil {
			t.Error("wrong member type")
		}
		if err := UnionSet(v, 0, reflect.Value{}); err == nil {
			t.Error("invalid value")
		}
		if !reflect.ValueOf(p).IsZero() {
			t.Error("a failed UnionSet must leave the union as it was")
		}
		if err := UnionSet(reflect.ValueOf(p), 0, reflect.ValueOf(accCat{})); err == nil {
			t.Error("a value that is not addressable")
		}
	})

	t.Run("scalar members", func(t *testing.T) {
		var p Prim
		v := reflect.ValueOf(&p).Elem()
		if err := UnionSet(v, 1, reflect.ValueOf("s")); err != nil {
			t.Fatal(err)
		}
		i, m, ok := UnionHeld(v)
		if !ok || i != 1 || m.String() != "s" {
			t.Fatalf("held = %d %v %v", i, m, ok)
		}
		if err := UnionSet(v, 0, reflect.ValueOf(int64(9))); err != nil {
			t.Fatal(err)
		}
		i, m, _ = UnionHeld(v)
		if i != 0 || m.Int() != 9 {
			t.Fatalf("held = %d %v", i, m)
		}
		if err := UnionSet(v, 0, reflect.ValueOf(9)); err == nil {
			t.Error("int is not int64")
		}
	})
}

func TestFieldDefault(t *testing.T) {
	t.Parallel()
	typ, err := Compile(reflect.TypeFor[accItem]())
	must(t, err)
	dec, err := typ.Decoder()
	must(t, err)

	apply := func(name string) (accItem, bool) {
		t.Helper()
		f := typ.FieldByName(name)
		if f == nil {
			t.Fatalf("no field %q", name)
		}
		fn, ok := dec.FieldDefault(f)
		if !ok {
			return accItem{}, false
		}
		var it accItem
		fv, _ := f.Value(reflect.ValueOf(&it).Elem(), false)
		fn(fv)
		return it, true
	}

	t.Run("no default", func(t *testing.T) {
		for _, n := range []string{"a", "h"} {
			if _, ok := apply(n); ok {
				t.Errorf("%s has no default", n)
			}
		}
	})
	t.Run("scalar", func(t *testing.T) {
		it, ok := apply("d")
		if !ok || it.D != 7 {
			t.Fatalf("d = %+v %v", it, ok)
		}
	})
	t.Run("Opt with a default is defaulted, not set", func(t *testing.T) {
		it, ok := apply("b")
		if !ok {
			t.Fatal("b has a default")
		}
		if v, has := it.B.Get(); !has || v != "x" || it.B.IsSet() {
			t.Fatalf("b = %+v", it.B)
		}
	})
	t.Run("default null", func(t *testing.T) {
		it, ok := apply("c")
		if !ok || it.C.IsSet() || !it.C.IsZero() {
			t.Fatalf("c = %+v %v", it.C, ok)
		}
	})
	t.Run("composite defaults are decoded afresh", func(t *testing.T) {
		a, _ := apply("e")
		b, _ := apply("e")
		if !reflect.DeepEqual(a.E, []string{"p", "q"}) {
			t.Fatalf("e = %v", a.E)
		}
		a.E[0] = "changed"
		if b.E[0] != "p" {
			t.Fatal("two uses share a slice")
		}
		again, _ := apply("e")
		if again.E[0] != "p" {
			t.Fatal("the default was modified")
		}
		it, _ := apply("f")
		if it.F == nil || it.F.Name != "n" {
			t.Fatalf("f = %+v", it.F)
		}
		it, _ = apply("g")
		if got, has := it.G.Get(); !has || got.Name != "og" || it.G.IsSet() {
			t.Fatalf("g = %+v", it.G)
		}
		it, _ = apply("i")
		if it.I["k"] != 1 {
			t.Fatalf("i = %v", it.I)
		}
	})
	t.Run("same as the decoder", func(t *testing.T) {
		var want accItem
		if errs := dec.Decode(reflect.ValueOf(&want).Elem(), map[string]any{"h": "z"}, nil); errs != nil {
			t.Fatal(errs)
		}
		var got accItem
		gv := reflect.ValueOf(&got).Elem()
		for _, f := range typ.Fields {
			if fn, ok := dec.FieldDefault(f); ok {
				fv, _ := f.Value(gv, false)
				fn(fv)
			}
		}
		got.H = "z"
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got  %+v\nwant %+v", got, want)
		}
	})
	t.Run("a field of another type", func(t *testing.T) {
		other, err := Compile(reflect.TypeFor[accCat]())
		must(t, err)
		if _, ok := dec.FieldDefault(other.Fields[0]); ok {
			t.Fatal("a field that is not a member of the type has no default here")
		}
	})
	t.Run("a decoder of a type that is not a struct", func(t *testing.T) {
		it, err := Compile(reflect.TypeFor[int]())
		must(t, err)
		d, err := it.Decoder()
		must(t, err)
		if _, ok := d.FieldDefault(typ.Fields[0]); ok {
			t.Fatal("not a struct")
		}
	})
}
