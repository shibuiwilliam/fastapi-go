package schema

import (
	"errors"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
)

type headerModel struct {
	XRequestID string `json:""`
	UserAgent  string
	XToken     string `json:"X_Token"`
	Count      *int
}

type paramIn struct {
	ItemID int         `path:"item_id" ge:"1"`
	Q      *string     `query:"q" max_length:"50" description:"search"`
	XToken string      `header:""`
	Page   headerModel `header:""`
	Tags   []string    `query:"tag" min_length:"1"`
	Since  time.Time   `query:"since" ge:"1"`
	Member string      `json:"member_name" min_length:"1"`
	Bad    int         `path:"x" default:"1"`
	BadGt  string      `query:"bad" gt:"1"`
	Dep    Item        `depends:""`
	Sec    string      `security:"me"`
	Tmp    *Item       `query:""`
	Opt1   Opt[int]    `query:"opt1" le:"5"`
}

func paramField(t *testing.T, name string) (*Field, error) {
	t.Helper()
	sf, ok := reflect.TypeFor[paramIn]().FieldByName(name)
	if !ok {
		t.Fatalf("no field %s", name)
	}
	return CompileField(sf)
}

func TestCompileWithHeaderModel(t *testing.T) {
	t.Parallel()
	typ := reflect.TypeFor[headerModel]()
	h, err := CompileWith(typ, SourceHeader)
	if err != nil {
		t.Fatal(err)
	}
	// "XRequestID" has an empty json name, so it is derived: kebab-case.
	var names []string
	for _, f := range h.Fields {
		names = append(names, f.Name)
	}
	want := []string{"x-request-id", "user-agent", "X_Token", "count"}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("header names = %v, want %v", names, want)
	}
	// The same struct as a body model uses snake_case; the cache must not mix them.
	b, err := CompileWith(typ, SourceBody)
	if err != nil {
		t.Fatal(err)
	}
	if b == h {
		t.Fatal("body and header compilations share a node")
	}
	if b.Fields[0].Name != "x_request_id" || b.Fields[1].Name != "user_agent" {
		t.Errorf("body names = %q %q", b.Fields[0].Name, b.Fields[1].Name)
	}
	if got, _ := Compile(typ); got != b {
		t.Error("Compile(t) is not the body node")
	}
	if got, _ := CompileWith(typ, SourceNone); got != b {
		t.Error("SourceNone is not the body node")
	}
	if got, _ := CompileWith(typ, SourceHeader); got != h {
		t.Error("header node not cached")
	}
	q, err := CompileWith(typ, SourceQuery)
	if err != nil || q == h || q == b || q.Fields[0].Name != "x_request_id" {
		t.Errorf("query model = %+v, %v", q, err)
	}
	// Field types are shared canonical nodes.
	if h.Fields[0].Type != b.Fields[0].Type {
		t.Error("member type nodes differ between sources")
	}
}

func TestCompileWithErrors(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		typ  reflect.Type
		src  Source
	}{
		{"int as header model", reflect.TypeFor[int](), SourceHeader},
		{"time as query model", reflect.TypeFor[time.Time](), SourceQuery},
		{"depends source", reflect.TypeFor[Item](), reflectx.SourceDepends},
		{"nil", nil, SourceBody},
	} {
		if _, err := CompileWith(tt.typ, tt.src); err == nil {
			t.Errorf("%s: want an error", tt.name)
		}
	}
}

func TestCompileWithConcurrentSources(t *testing.T) {
	t.Parallel()
	type conc struct {
		A int `json:""`
		B string
	}
	typ := reflect.TypeFor[conc]()
	srcs := []Source{SourceBody, SourceHeader, SourceQuery, SourceCookie}
	var wg sync.WaitGroup
	got := make([]*Type, 4*8)
	for i := range got {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, err := CompileWith(typ, srcs[i%4])
			if err != nil {
				t.Error(err)
			}
			got[i] = n
		}()
	}
	wg.Wait()
	for i := range got {
		if got[i] != got[i%4] {
			t.Errorf("worker %d got another node for %v", i, srcs[i%4])
		}
	}
}

func TestCompileField(t *testing.T) {
	t.Parallel()
	f, err := paramField(t, "ItemID")
	if err != nil {
		t.Fatal(err)
	}
	if f.Name != "item_id" || f.GoName != "ItemID" || !f.Required || f.Source != SourcePath || !reflect.DeepEqual(f.Index, []int{0}) {
		t.Errorf("ItemID = %+v", f)
	}
	if f.Type.Kind != KindInt || f.Type.Constraints == nil || f.Type.Constraints.Ge.Int != 1 {
		t.Errorf("ItemID type = %+v", f.Type)
	}
	intNode := mustCompile(t, reflect.TypeFor[int]())
	if f.Type.Base != intNode || intNode.Constraints != nil {
		t.Error("the shared int node must be unchanged and be the Base")
	}

	f, err = paramField(t, "Q")
	if err != nil {
		t.Fatal(err)
	}
	if f.Name != "q" || f.Required || f.Source != SourceQuery || f.Type.Kind != KindPtr ||
		*f.Type.Elem.Constraints.MaxLength != 50 || f.Meta.Description == nil || *f.Meta.Description != "search" {
		t.Errorf("Q = %+v / %+v", f, f.Type)
	}

	f, err = paramField(t, "XToken")
	if err != nil || f.Name != "x-token" || f.Source != SourceHeader || f.Type.Constraints != nil {
		t.Errorf("XToken = %+v, %v", f, err)
	}
	if f.Type != mustCompile(t, reflect.TypeFor[string]()) {
		t.Error("an unconstrained parameter shares the canonical node")
	}

	f, err = paramField(t, "Tags")
	if err != nil || f.Type.Kind != KindSlice || *f.Type.Constraints.MinLength != 1 || f.Type.Elem.Constraints != nil {
		t.Errorf("Tags = %+v, %v", f, err)
	}
	f, err = paramField(t, "Since")
	if err != nil || f.Type.Kind != KindTime || f.Type.Constraints.Ge == nil {
		t.Errorf("Since = %+v, %v", f, err)
	}
	f, err = paramField(t, "Member")
	if err != nil || f.Name != "member_name" || f.Source != SourceNone || !f.Required {
		t.Errorf("Member = %+v, %v", f, err)
	}
	f, err = paramField(t, "Opt1")
	if err != nil || f.Type.Kind != KindOpt || f.Type.Elem.Constraints.Le.Int != 5 || f.Required {
		t.Errorf("Opt1 = %+v, %v", f, err)
	}

	// A param model field gets the source-specific model node.
	f, err = paramField(t, "Page")
	if err != nil {
		t.Fatal(err)
	}
	want, _ := CompileWith(reflect.TypeFor[headerModel](), SourceHeader)
	if f.Type != want || f.Name != "" || f.Source != SourceHeader {
		t.Errorf("Page = %+v", f)
	}

	for _, name := range []string{"Bad", "BadGt", "Dep", "Sec", "Tmp"} {
		_, err := paramField(t, name)
		var ce *CompileError
		if name == "Tmp" {
			continue // a *Item under `query:""` is a valid param model
		}
		if err == nil || !errors.As(err, &ce) || ce.Field != name {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if _, err := paramField(t, "BadGt"); err == nil || !strings.Contains(err.Error(), "gt") {
		t.Errorf("BadGt err = %v", err)
	}
}

func TestFieldValue(t *testing.T) {
	t.Parallel()
	ct := mustCompile(t, reflect.TypeFor[embedPtr]())
	id := fieldOf(t, ct, "id")
	var v embedPtr
	if _, ok := id.Value(reflect.ValueOf(&v).Elem(), false); ok {
		t.Error("a nil embedded pointer without alloc must report !ok")
	}
	fv, ok := id.Value(reflect.ValueOf(&v).Elem(), true)
	if !ok || v.Base == nil {
		t.Fatalf("alloc: ok=%v base=%v", ok, v.Base)
	}
	fv.SetInt(7)
	if v.ID != 7 {
		t.Errorf("ID = %d", v.ID)
	}
}

func TestCompileErrorFromModelOfIsCompileError(t *testing.T) {
	t.Parallel()
	type in struct {
		ID int `path:"id"`
	}
	_, err := Compile(reflect.TypeFor[in]())
	var ce *CompileError
	if !errors.As(err, &ce) || !strings.HasPrefix(err.Error(), "schema: ") {
		t.Fatalf("err = %v", err)
	}
}

func TestPydanticConstraintPairings(t *testing.T) {
	t.Parallel()
	type ok struct {
		T time.Time     `json:"t" gt:"1" le:"9"`
		D time.Duration `json:"d" ge:"1" multiple_of:"2"`
		U url.URL       `json:"u" max_length:"2083"`
	}
	ct := mustCompile(t, reflect.TypeFor[ok]())
	if c := fieldOf(t, ct, "t").Type.Constraints; c == nil || c.Gt == nil || c.Le == nil {
		t.Errorf("t = %+v", c)
	}
	if c := fieldOf(t, ct, "d").Type.Constraints; c == nil || c.MultipleOf == nil {
		t.Errorf("d = %+v", c)
	}
	if c := fieldOf(t, ct, "u").Type.Constraints; c == nil || *c.MaxLength != 2083 {
		t.Errorf("u = %+v", c)
	}
	type bad1 struct {
		T time.Time `json:"t" multiple_of:"2"`
	}
	type bad2 struct {
		U url.URL `json:"u" min_length:"1"`
	}
	type bad3 struct {
		M map[string]int `json:"m" gt:"1"`
	}
	for _, typ := range []reflect.Type{reflect.TypeFor[bad1](), reflect.TypeFor[bad2](), reflect.TypeFor[bad3]()} {
		if _, err := Compile(typ); err == nil {
			t.Errorf("%v: want an error", typ)
		}
	}
}

type f32Enum float32

func (f32Enum) EnumValues() []any { return []any{0.1, 0.25} }

func TestEnumFloat32CanonicalValue(t *testing.T) {
	t.Parallel()
	ct := mustCompile(t, reflect.TypeFor[f32Enum]())
	if got := ct.Enum.Values[0].Value; got != float64(float32(0.1)) {
		t.Errorf("Value = %v, want %v", got, float64(float32(0.1)))
	}
}

func TestOptAccessor(t *testing.T) {
	t.Parallel()
	var o Opt[int]
	a, ok := optAccess(reflect.ValueOf(&o).Elem())
	if !ok {
		t.Fatal("no accessor")
	}
	if a.optStateOf() != optUnset {
		t.Error("zero Opt must be unset")
	}
	*(a.optValuePtr().(*int)) = 5
	a.optSetState(optValue)
	if v, ok := o.Get(); !ok || v != 5 || !o.IsSet() {
		t.Errorf("after set: %v %v", v, ok)
	}
	a.optSetState(optNull)
	if !o.IsNull() {
		t.Error("want null")
	}
	if v, _ := o.Get(); v != 0 {
		t.Error("null must clear the value")
	}
	a.optSetState(optUnset)
	if o.IsSet() {
		t.Error("want unset")
	}
	if _, ok := optAccess(reflect.ValueOf(o)); ok {
		t.Error("a non-addressable value has no accessor")
	}
	if _, ok := optAccess(reflect.ValueOf(&Item{}).Elem()); ok {
		t.Error("Item is not an Opt")
	}
}

// ---- property test over a catalogue of types ---------------------------------

func catalogue() []reflect.Type {
	return []reflect.Type{
		reflect.TypeFor[int](), reflect.TypeFor[*int](), reflect.TypeFor[[]string](), reflect.TypeFor[[2]float32](),
		reflect.TypeFor[map[string][]*Item](), reflect.TypeFor[map[UUID]Opt[int]](),
		reflect.TypeFor[Item](), reflect.TypeFor[Page[Item]](), reflect.TypeFor[Pair[string, []Item]](),
		reflect.TypeFor[tree](), reflect.TypeFor[mutA](), reflect.TypeFor[mutB](), reflect.TypeFor[selfSlice](),
		reflect.TypeFor[selfMap](), reflect.TypeFor[embedPtr](), reflect.TypeFor[embedVal](),
		reflect.TypeFor[withOpt](), reflect.TypeFor[constrained](), reflect.TypeFor[configured](),
		reflect.TypeFor[color](), reflect.TypeFor[prio](), reflect.TypeFor[semver](), reflect.TypeFor[time.Time](),
		reflect.TypeFor[[]*tree](), reflect.TypeFor[Opt[[]Opt[Item]]](), reflect.TypeFor[any](),
		reflect.TypeFor[c1](), reflect.TypeFor[c2](),
	}
}

func TestCompileProperties(t *testing.T) {
	t.Parallel()
	for _, typ := range catalogue() {
		t.Run(typ.String(), func(t *testing.T) {
			t.Parallel()
			root := mustCompile(t, typ)
			if again := mustCompile(t, typ); again != root {
				t.Error("Compile is not idempotent")
			}
			seen := map[*Type]bool{}
			var walk func(n *Type)
			walk = func(n *Type) {
				if n == nil {
					t.Fatalf("nil node reached from %v", typ)
				}
				if seen[n] {
					return
				}
				seen[n] = true
				if n.GoType == nil {
					t.Fatalf("node without GoType: %+v", n)
				}
				// Canonical nodes are the cached ones; derived ones point at them.
				canon := n
				if n.Base != nil {
					canon = n.Base
					if canon.Base != nil || n.GoType != canon.GoType || n.Kind != canon.Kind {
						t.Errorf("bad derived node for %v", n.GoType)
					}
				}
				if got, _ := Compile(n.GoType); got != canon {
					t.Errorf("node of %v is not the cached node", n.GoType)
				}
				switch n.Kind {
				case KindPtr, KindSlice, KindArray:
					if n.Elem == nil || n.Elem.GoType != n.GoType.Elem() {
						t.Fatalf("%v: Elem = %v", n.GoType, n.Elem)
					}
					walk(n.Elem)
				case KindMap:
					if n.Elem == nil || n.Key == nil || n.Elem.GoType != n.GoType.Elem() || n.Key.GoType != n.GoType.Key() {
						t.Fatalf("%v: Key/Elem wrong", n.GoType)
					}
					walk(n.Key)
					walk(n.Elem)
				case KindOpt:
					if n.Elem == nil {
						t.Fatalf("%v: Opt without Elem", n.GoType)
					}
					walk(n.Elem)
				case KindStruct:
					for _, f := range n.Fields {
						ft := f.Type
						if ft.GoType == nil || f.Index == nil || n.FieldByName(f.Name) != f {
							t.Fatalf("%v.%s: bad field", n.GoType, f.Name)
						}
						sf := n.GoType.FieldByIndex(f.Index)
						if sf.Type != ft.GoType {
							t.Errorf("%v.%s: field type %v, node type %v", n.GoType, f.Name, sf.Type, ft.GoType)
						}
						walk(ft)
					}
				case KindEnum:
					if n.Enum == nil || len(n.Enum.Values) == 0 {
						t.Errorf("%v: enum without values", n.GoType)
					}
				case KindInvalid:
					t.Errorf("%v: invalid kind", n.GoType)
				}
			}
			walk(root)
		})
	}
}

func TestCompileCycleClosesOnSelf(t *testing.T) {
	t.Parallel()
	tr := mustCompile(t, reflect.TypeFor[tree]())
	// Every path back to tree ends in the very same node: count distinct nodes.
	seen := map[*Type]bool{}
	var walk func(*Type)
	walk = func(n *Type) {
		if seen[n] {
			return
		}
		seen[n] = true
		if n.Elem != nil {
			walk(n.Elem)
		}
		for _, f := range n.Fields {
			walk(f.Type)
		}
	}
	walk(tr)
	structs := 0
	for n := range seen {
		if n.Kind == KindStruct {
			structs++
		}
	}
	if structs != 1 {
		t.Errorf("tree reaches %d struct nodes, want exactly itself", structs)
	}
}

func BenchmarkCompileHitParallel(b *testing.B) {
	typ := reflect.TypeFor[Page[Item]]()
	if _, err := Compile(typ); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if _, err := Compile(typ); err != nil {
				b.Fatal(err)
			}
		}
	})
}
