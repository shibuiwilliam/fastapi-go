package schema

import (
	"encoding/json"
	"errors"
	"net/netip"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
)

// ---- fixtures ---------------------------------------------------------------

type (
	token  string
	tags   []string
	counts map[string]int
	level  uint8
)

type color string

func (color) EnumValues() []any { return []any{"red", "green", "blue"} }

type prio int

func (prio) EnumValues() []any { return []any{1, 2, 3} }

type ratio float32

func (ratio) EnumValues() []any { return []any{0.5, 1.0} }

// ptrEnum implements Enum with a pointer receiver.
type ptrEnum string

func (*ptrEnum) EnumValues() []any { return []any{"a", "b"} }

type boolEnum bool

func (boolEnum) EnumValues() []any { return []any{true} }

type emptyEnum string

func (emptyEnum) EnumValues() []any { return nil }

type dupEnum string

func (dupEnum) EnumValues() []any { return []any{"a", "a"} }

type wrongKindEnum string

func (wrongKindEnum) EnumValues() []any { return []any{"a", 1} }

// typedEnum returns values of its own type.
type typedEnum string

const typedA typedEnum = "a"

func (typedEnum) EnumValues() []any { return []any{typedA, typedEnum("b")} }

type semver struct{ Major, Minor int }

func (s *semver) UnmarshalText(b []byte) error { return nil }
func (s semver) MarshalText() ([]byte, error)  { return nil, nil }

type validated string

func (v validated) Validate() error { return nil }

type jsonish struct{ A int }

func (j *jsonish) UnmarshalJSON([]byte) error  { return nil }
func (j jsonish) MarshalJSON() ([]byte, error) { return nil, nil }

type Item struct {
	Name  string   `json:"name" min_length:"1" description:"The name"`
	Price float64  `json:"price" gt:"0"`
	Tax   *float64 `json:"tax,omitempty"`
}

type Page[T any] struct {
	Items []T `json:"items"`
	Total int `json:"total"`
}

type Pair[K comparable, V any] struct {
	Key K `json:"key"`
	Val V `json:"val"`
}

type Base struct {
	ID int `json:"id"`
}

type embedPtr struct {
	*Base
	Name string `json:"name"`
}

type embedVal struct {
	Base
	Name string `json:"name"`
	skip int
	Drop string `json:"-"`
}

type untagged struct {
	UnitPrice float64
	ItemID    int
}

type configured struct {
	_    struct{} `extra:"forbid" title:"Cfg" description:"A configured model"`
	Name string   `json:"name"`
}

type withOpt struct {
	A Opt[int]     `json:"a"`
	B Opt[string]  `json:"b" max_length:"3"`
	C Opt[[]int]   `json:"c"`
	D Opt[*Item]   `json:"d"`
	E *Opt[string] `json:"e"`
}

type tree struct {
	Value    int              `json:"value"`
	Children []tree           `json:"children"`
	Parent   *tree            `json:"parent"`
	Index    map[string]*tree `json:"index"`
}

type (
	mutA struct {
		B *mutB `json:"b"`
	}
	mutB struct {
		As []mutA `json:"as"`
	}
)

type (
	selfSlice []selfSlice
	selfMap   map[string]selfMap
)

type constrained struct {
	Age    int            `json:"age" ge:"0" le:"150"`
	Code   string         `json:"code" pattern:"^[a-z]+$" min_length:"2" max_length:"8"`
	Ptr    *string        `json:"ptr" max_length:"5"`
	O      Opt[int]       `json:"o" gt:"1"`
	List   []int          `json:"list" min_length:"1" max_length:"3"`
	Dict   map[string]int `json:"dict" max_length:"2"`
	Blob   []byte         `json:"blob" max_length:"10"`
	Kind   string         `json:"kind" enum:"a,b,c"`
	Num    int            `json:"num" enum:"1,2"`
	F      float64        `json:"f" multiple_of:"0.5" lt:"10.5"`
	Flag   bool           `json:"flag" enum:"true"`
	Plain  string         `json:"plain"`
	Custom semver         `json:"custom" min_length:"1"`
}

type (
	c1 struct {
		A int
		B *c2 `json:"b"`
	}
	c2 struct {
		C []c1          `json:"c"`
		D map[string]c2 `json:"d"`
	}
)

// ---- helpers ----------------------------------------------------------------

func mustCompile(t *testing.T, typ reflect.Type) *Type {
	t.Helper()
	ct, err := Compile(typ)
	if err != nil {
		t.Fatalf("Compile(%v): %v", typ, err)
	}
	if ct == nil {
		t.Fatalf("Compile(%v) returned nil without error", typ)
	}
	return ct
}

func fieldOf(t *testing.T, ct *Type, name string) *Field {
	t.Helper()
	f := ct.FieldByName(name)
	if f == nil {
		names := make([]string, 0, len(ct.Fields))
		for _, f := range ct.Fields {
			names = append(names, f.Name)
		}
		t.Fatalf("%v has no field %q (fields: %v)", ct.GoType, name, names)
	}
	return f
}

// ---- tests ------------------------------------------------------------------

func TestCompileScalars(t *testing.T) {
	t.Parallel()
	tests := []struct {
		typ  reflect.Type
		kind Kind
		bits int
	}{
		{reflect.TypeFor[bool](), KindBool, 0},
		{reflect.TypeFor[int](), KindInt, reflect.TypeFor[int]().Bits()},
		{reflect.TypeFor[int8](), KindInt, 8},
		{reflect.TypeFor[int16](), KindInt, 16},
		{reflect.TypeFor[int32](), KindInt, 32},
		{reflect.TypeFor[int64](), KindInt, 64},
		{reflect.TypeFor[uint](), KindUint, reflect.TypeFor[uint]().Bits()},
		{reflect.TypeFor[uint8](), KindUint, 8},
		{reflect.TypeFor[uint16](), KindUint, 16},
		{reflect.TypeFor[uint32](), KindUint, 32},
		{reflect.TypeFor[uint64](), KindUint, 64},
		{reflect.TypeFor[float32](), KindFloat, 32},
		{reflect.TypeFor[float64](), KindFloat, 64},
		{reflect.TypeFor[string](), KindString, 0},
		{reflect.TypeFor[[]byte](), KindBytes, 0},
		{reflect.TypeFor[time.Time](), KindTime, 0},
		{reflect.TypeFor[time.Duration](), KindDuration, 0},
		{reflect.TypeFor[UUID](), KindUUID, 0},
		{reflect.TypeFor[netip.Addr](), KindIP, 0},
		{reflect.TypeFor[netip.Prefix](), KindPrefix, 0},
		{reflect.TypeFor[url.URL](), KindURL, 0},
		{reflect.TypeFor[any](), KindAny, 0},
		{reflect.TypeFor[json.RawMessage](), KindAny, 0},
		{reflect.TypeFor[token](), KindString, 0},
		{reflect.TypeFor[level](), KindUint, 8},
		{reflect.TypeFor[validated](), KindString, 0},
		{reflect.TypeFor[semver](), KindText, 0},
	}
	for _, tt := range tests {
		t.Run(tt.typ.String(), func(t *testing.T) {
			t.Parallel()
			ct := mustCompile(t, tt.typ)
			if ct.Kind != tt.kind {
				t.Errorf("Kind = %v, want %v", ct.Kind, tt.kind)
			}
			if ct.Bits != tt.bits {
				t.Errorf("Bits = %d, want %d", ct.Bits, tt.bits)
			}
			if ct.GoType != tt.typ {
				t.Errorf("GoType = %v, want %v", ct.GoType, tt.typ)
			}
			if ct.Constraints != nil || ct.Base != nil {
				t.Errorf("canonical node must carry no constraints: %+v", ct)
			}
		})
	}
}

func TestCompilePointers(t *testing.T) {
	t.Parallel()
	ct := mustCompile(t, reflect.TypeFor[*int]())
	if ct.Kind != KindPtr || ct.Elem == nil || ct.Elem.Kind != KindInt {
		t.Fatalf("*int = %+v", ct)
	}
	ct = mustCompile(t, reflect.TypeFor[**string]())
	if ct.Kind != KindPtr || ct.Elem.Kind != KindPtr || ct.Elem.Elem.Kind != KindString {
		t.Fatalf("**string = %v / %v", ct.Kind, ct.Elem.Kind)
	}
	ct = mustCompile(t, reflect.TypeFor[*url.URL]())
	if ct.Kind != KindPtr || ct.Elem.Kind != KindURL {
		t.Fatalf("*url.URL = %v / %v", ct.Kind, ct.Elem.Kind)
	}
	if !ct.Nullable() || mustCompile(t, reflect.TypeFor[int]()).Nullable() {
		t.Error("Nullable: pointer must be nullable and int must not")
	}
}

func TestCompileContainers(t *testing.T) {
	t.Parallel()
	t.Run("slice", func(t *testing.T) {
		t.Parallel()
		ct := mustCompile(t, reflect.TypeFor[[]string]())
		if ct.Kind != KindSlice || ct.Elem.Kind != KindString {
			t.Fatalf("got %v of %v", ct.Kind, ct.Elem)
		}
	})
	t.Run("nested slice", func(t *testing.T) {
		t.Parallel()
		ct := mustCompile(t, reflect.TypeFor[[][]int]())
		if ct.Kind != KindSlice || ct.Elem.Kind != KindSlice || ct.Elem.Elem.Kind != KindInt {
			t.Fatalf("got %v", ct)
		}
	})
	t.Run("array", func(t *testing.T) {
		t.Parallel()
		ct := mustCompile(t, reflect.TypeFor[[3]int]())
		if ct.Kind != KindArray || ct.Len != 3 || ct.Elem.Kind != KindInt {
			t.Fatalf("got %+v", ct)
		}
		// A byte array is an array, not bytes (only slices are bytes).
		ct = mustCompile(t, reflect.TypeFor[[4]byte]())
		if ct.Kind != KindArray || ct.Len != 4 {
			t.Fatalf("[4]byte = %v", ct.Kind)
		}
	})
	t.Run("map", func(t *testing.T) {
		t.Parallel()
		ct := mustCompile(t, reflect.TypeFor[map[string][]*Item]())
		if ct.Kind != KindMap || ct.Key.Kind != KindString || ct.Elem.Kind != KindSlice ||
			ct.Elem.Elem.Kind != KindPtr || ct.Elem.Elem.Elem.Kind != KindStruct {
			t.Fatalf("got %+v", ct)
		}
	})
	t.Run("map with int, uuid and enum keys", func(t *testing.T) {
		t.Parallel()
		for _, typ := range []reflect.Type{
			reflect.TypeFor[map[int]string](), reflect.TypeFor[map[uint8]bool](),
			reflect.TypeFor[map[UUID]int](), reflect.TypeFor[map[color]int](),
			reflect.TypeFor[map[token]int](),
		} {
			ct := mustCompile(t, typ)
			if ct.Kind != KindMap || ct.Key == nil {
				t.Errorf("%v: %+v", typ, ct)
			}
		}
	})
	t.Run("named containers keep their name", func(t *testing.T) {
		t.Parallel()
		ct := mustCompile(t, reflect.TypeFor[tags]())
		if ct.Kind != KindSlice || ct.Name.Name != "tags" || ct.Name.PkgPath != reflect.TypeFor[tags]().PkgPath() {
			t.Fatalf("tags = %+v", ct)
		}
		ct = mustCompile(t, reflect.TypeFor[counts]())
		if ct.Kind != KindMap || ct.Name.Name != "counts" {
			t.Fatalf("counts = %+v", ct)
		}
	})
	t.Run("unnamed types have a zero name", func(t *testing.T) {
		t.Parallel()
		for _, typ := range []reflect.Type{reflect.TypeFor[int](), reflect.TypeFor[[]int](), reflect.TypeFor[*Item](), reflect.TypeFor[struct{ A int }]()} {
			if n := mustCompile(t, typ).Name; n.Name != "" || n.PkgPath != "" {
				t.Errorf("%v: Name = %+v", typ, n)
			}
		}
	})
}

func TestCompileUnsupported(t *testing.T) {
	t.Parallel()
	type withChan struct {
		C chan int `json:"c"`
	}
	type badKey struct {
		M map[Item]int `json:"m"`
	}
	tests := []struct {
		name string
		typ  reflect.Type
		want string
	}{
		{"chan", reflect.TypeFor[chan int](), "chan"},
		{"func", reflect.TypeFor[func()](), "func"},
		{"complex", reflect.TypeFor[complex128](), "complex128"},
		{"uintptr", reflect.TypeFor[uintptr](), "uintptr"},
		{"non-empty interface", reflect.TypeFor[error](), "interface"},
		{"slice of chan", reflect.TypeFor[[]chan int](), "chan"},
		{"struct with chan", reflect.TypeFor[withChan](), "chan"},
		{"struct map key", reflect.TypeFor[map[Item]int](), "key"},
		{"struct member with bad map key", reflect.TypeFor[badKey](), "key"},
		{"nil", nil, "nil"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ct, err := Compile(tt.typ)
			if err == nil {
				t.Fatalf("Compile succeeded: %+v", ct)
			}
			if ct != nil {
				t.Errorf("a failed Compile returned a node: %+v", ct)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %q does not mention %q", err, tt.want)
			}
		})
	}
}

func TestCompileEnum(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		typ  reflect.Type
		base Kind
		vals []any
	}{
		{"string", reflect.TypeFor[color](), KindString, []any{"red", "green", "blue"}},
		{"int", reflect.TypeFor[prio](), KindInt, []any{int64(1), int64(2), int64(3)}},
		{"float", reflect.TypeFor[ratio](), KindFloat, []any{0.5, 1.0}},
		{"pointer receiver", reflect.TypeFor[ptrEnum](), KindString, []any{"a", "b"}},
		{"values of the named type", reflect.TypeFor[typedEnum](), KindString, []any{"a", "b"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ct := mustCompile(t, tt.typ)
			if ct.Kind != KindEnum {
				t.Fatalf("Kind = %v, want enum", ct.Kind)
			}
			if ct.Enum == nil || ct.Enum.Base != tt.base {
				t.Fatalf("Enum = %+v, want base %v", ct.Enum, tt.base)
			}
			if len(ct.Enum.Values) != len(tt.vals) {
				t.Fatalf("Values = %+v", ct.Enum.Values)
			}
			for i, v := range ct.Enum.Values {
				if v.Value != tt.vals[i] {
					t.Errorf("Values[%d].Value = %#v, want %#v", i, v.Value, tt.vals[i])
				}
				if v.Go.Type() != tt.typ {
					t.Errorf("Values[%d].Go has type %v, want %v", i, v.Go.Type(), tt.typ)
				}
			}
			if ct.Name.Name == "" {
				t.Error("enum type lost its name")
			}
		})
	}

	bad := []struct {
		name string
		typ  reflect.Type
		want string
	}{
		{"bool base", reflect.TypeFor[boolEnum](), "bool"},
		{"no values", reflect.TypeFor[emptyEnum](), "no values"},
		{"duplicate", reflect.TypeFor[dupEnum](), "duplicate"},
		{"value of another kind", reflect.TypeFor[wrongKindEnum](), "kind"},
	}
	for _, tt := range bad {
		t.Run("error/"+tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := Compile(tt.typ)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want mention of %q", err, tt.want)
			}
		})
	}
}

func TestCompileOpt(t *testing.T) {
	t.Parallel()
	ct := mustCompile(t, reflect.TypeFor[Opt[int]]())
	if ct.Kind != KindOpt || ct.Elem.Kind != KindInt {
		t.Fatalf("Opt[int] = %+v", ct)
	}
	ct = mustCompile(t, reflect.TypeFor[Opt[[]string]]())
	if ct.Kind != KindOpt || ct.Elem.Kind != KindSlice {
		t.Fatalf("Opt[[]string] = %+v", ct)
	}
	if !ct.Nullable() {
		t.Error("Opt must be nullable")
	}
	w := mustCompile(t, reflect.TypeFor[withOpt]())
	if got := fieldOf(t, w, "d").Type; got.Kind != KindOpt || got.Elem.Kind != KindPtr || got.Elem.Elem.Kind != KindStruct {
		t.Errorf("Opt[*Item] field = %v", got)
	}
	if got := fieldOf(t, w, "e").Type; got.Kind != KindPtr || got.Elem.Kind != KindOpt {
		t.Errorf("*Opt[string] field = %v", got)
	}
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		if f := fieldOf(t, w, name); f.Required {
			t.Errorf("field %s: Opt and pointer fields are optional", name)
		}
	}
	// A constraint on Opt[T] applies to T.
	b := fieldOf(t, w, "b").Type
	if b.Kind != KindOpt || b.Elem.Constraints == nil || *b.Elem.Constraints.MaxLength != 3 {
		t.Errorf("Opt[string] max_length not applied to the element: %+v", b)
	}
	if b.Constraints != nil {
		t.Error("the Opt wrapper itself must carry no constraints")
	}
}

func TestCompileGenericNames(t *testing.T) {
	t.Parallel()
	pkg := reflect.TypeFor[Item]().PkgPath()
	item := TypeName{PkgPath: pkg, Name: "Item"}

	page := mustCompile(t, reflect.TypeFor[Page[Item]]())
	if page.Kind != KindStruct {
		t.Fatalf("Kind = %v", page.Kind)
	}
	want := TypeName{PkgPath: pkg, Name: "Page", Args: []TypeName{item}}
	if !reflect.DeepEqual(page.Name, want) {
		t.Errorf("Name = %+v, want %+v", page.Name, want)
	}
	if got := fieldOf(t, page, "items").Type; got.Kind != KindSlice || got.Elem.Kind != KindStruct {
		t.Errorf("items = %v", got)
	}

	pair := mustCompile(t, reflect.TypeFor[Pair[string, []Item]]())
	want = TypeName{PkgPath: pkg, Name: "Pair", Args: []TypeName{
		{Name: "string"}, {Name: "[]", Args: []TypeName{item}},
	}}
	if !reflect.DeepEqual(pair.Name, want) {
		t.Errorf("Name = %+v, want %+v", pair.Name, want)
	}
	if pair.Name.String() != "Pair[string,[]Item]" {
		t.Errorf("String() = %q", pair.Name.String())
	}

	// Different instantiations are different nodes.
	if mustCompile(t, reflect.TypeFor[Page[int]]()) == mustCompile(t, reflect.TypeFor[Page[string]]()) {
		t.Error("Page[int] and Page[string] share a node")
	}

	// Opt[T] carries its own type name too.
	opt := mustCompile(t, reflect.TypeFor[Opt[int]]())
	if opt.Name.Name != "Opt" || !reflect.DeepEqual(opt.Name.Args, []TypeName{{Name: "int"}}) {
		t.Errorf("Opt[int] name = %+v", opt.Name)
	}
	// Nested generics, maps and pointers.
	nested := mustCompile(t, reflect.TypeFor[Pair[*Item, map[string]Page[Item]]]())
	if got := nested.Name.String(); got != "Pair[*Item,map[string]Page[Item]]" {
		t.Errorf("nested name = %q", got)
	}
}

func TestParseTypeName(t *testing.T) {
	t.Parallel()
	item := TypeName{PkgPath: "github.com/x/m", Name: "Item"}
	tests := []struct {
		in   string
		want TypeName
		str  string
	}{
		{"Item", TypeName{PkgPath: "p", Name: "Item"}, "Item"},
		{"Page[int]", TypeName{PkgPath: "p", Name: "Page", Args: []TypeName{{Name: "int"}}}, "Page[int]"},
		{"Page[github.com/x/m.Item]", TypeName{PkgPath: "p", Name: "Page", Args: []TypeName{item}}, "Page[Item]"},
		{"Pair[string,[]github.com/x/m.Item]", TypeName{PkgPath: "p", Name: "Pair", Args: []TypeName{
			{Name: "string"}, {Name: "[]", Args: []TypeName{item}}}}, "Pair[string,[]Item]"},
		{"Pair[map[string]int,*x.T]", TypeName{PkgPath: "p", Name: "Pair", Args: []TypeName{
			{Name: "map", Args: []TypeName{{Name: "string"}, {Name: "int"}}},
			{Name: "*", Args: []TypeName{{PkgPath: "x", Name: "T"}}}}}, "Pair[map[string]int,*T]"},
		{"Page[x.Page[y.Z]]", TypeName{PkgPath: "p", Name: "Page", Args: []TypeName{
			{PkgPath: "x", Name: "Page", Args: []TypeName{{PkgPath: "y", Name: "Z"}}}}}, "Page[Page[Z]]"},
		{"Page[[3]int]", TypeName{PkgPath: "p", Name: "Page", Args: []TypeName{
			{Name: "[3]", Args: []TypeName{{Name: "int"}}}}}, "Page[[3]int]"},
		{"Page[gopkg.in/yaml%2ev3.Node]", TypeName{PkgPath: "p", Name: "Page", Args: []TypeName{
			{PkgPath: "gopkg.in/yaml.v3", Name: "Node"}}}, "Page[Node]"},
		{"Page[struct { A int; B string }]", TypeName{PkgPath: "p", Name: "Page", Args: []TypeName{
			{Name: "struct { A int; B string }"}}}, "Page[struct { A int; B string }]"},
		{"F[func(int, string) bool,int]", TypeName{PkgPath: "p", Name: "F", Args: []TypeName{
			{Name: "func(int, string) bool"}, {Name: "int"}}}, "F[func(int, string) bool,int]"},
		{"Broken[int", TypeName{PkgPath: "p", Name: "Broken[int"}, "Broken[int"},
		{"", TypeName{PkgPath: "p"}, ""},
	}
	for _, tt := range tests {
		got := parseTypeName("p", tt.in)
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("parseTypeName(%q) = %+v, want %+v", tt.in, got, tt.want)
		}
		if got.String() != tt.str {
			t.Errorf("parseTypeName(%q).String() = %q, want %q", tt.in, got.String(), tt.str)
		}
	}
}

func FuzzParseTypeName(f *testing.F) {
	for _, s := range []string{"", "A", "A[", "A[]", "A[b,c]", "A[B[C]]", "A[struct { X int }]", "]]]", "[[[", "A[,]"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		n := parseTypeName("p", s)
		if n.Name == "" && s != "" {
			t.Errorf("parseTypeName(%q) lost the name", s)
		}
	})
}

func TestCompileStruct(t *testing.T) {
	t.Parallel()
	ct := mustCompile(t, reflect.TypeFor[Item]())
	if ct.Kind != KindStruct || len(ct.Fields) != 3 {
		t.Fatalf("Item = %+v", ct)
	}
	wantNames := []string{"name", "price", "tax"}
	for i, f := range ct.Fields {
		if f.Name != wantNames[i] {
			t.Errorf("Fields[%d].Name = %q, want %q (declaration order)", i, f.Name, wantNames[i])
		}
	}
	name, price, tax := ct.Fields[0], ct.Fields[1], ct.Fields[2]
	if name.GoName != "Name" || !reflect.DeepEqual(name.Index, []int{0}) {
		t.Errorf("name: GoName=%q Index=%v", name.GoName, name.Index)
	}
	if !name.Required || !price.Required || tax.Required {
		t.Errorf("Required = %v %v %v, want true true false", name.Required, price.Required, tax.Required)
	}
	if name.Type.Kind != KindString || name.Type.Constraints == nil || *name.Type.Constraints.MinLength != 1 {
		t.Errorf("name type = %+v", name.Type)
	}
	if name.Meta.Description == nil || *name.Meta.Description != "The name" {
		t.Errorf("name meta = %+v", name.Meta)
	}
	if price.Type.Kind != KindFloat || price.Type.Constraints.Gt == nil || price.Type.Constraints.Gt.Float != 0 {
		t.Errorf("price type = %+v", price.Type)
	}
	if tax.Type.Kind != KindPtr || tax.Type.Elem.Kind != KindFloat || !tax.JSON.OmitEmpty {
		t.Errorf("tax = %+v", tax)
	}
	if ct.FieldByName("nope") != nil {
		t.Error("FieldByName(nope) != nil")
	}
	// The canonical float node stays unconstrained: derived nodes are copies.
	if f := mustCompile(t, reflect.TypeFor[float64]()); f.Constraints != nil {
		t.Errorf("shared float64 node was mutated: %+v", f.Constraints)
	}
	if price.Type.Base != mustCompile(t, reflect.TypeFor[float64]()) {
		t.Error("derived node must point at the canonical node via Base")
	}
}

func TestCompileStructNames(t *testing.T) {
	t.Parallel()
	// Without a json tag the external name is snake_case (api.md §4.1, the
	// member name rule of param models), not the Go name encoding/json uses.
	ct := mustCompile(t, reflect.TypeFor[untagged]())
	if len(ct.Fields) != 2 || ct.Fields[0].Name != "unit_price" || ct.Fields[1].Name != "item_id" {
		t.Fatalf("fields = %+v", ct.Fields)
	}
}

func TestCompileEmbedded(t *testing.T) {
	t.Parallel()
	ct := mustCompile(t, reflect.TypeFor[embedVal]())
	if len(ct.Fields) != 2 {
		t.Fatalf("fields = %+v", ct.Fields)
	}
	id := fieldOf(t, ct, "id")
	if !reflect.DeepEqual(id.Index, []int{0, 0}) || id.Type.Kind != KindInt {
		t.Errorf("id: Index=%v Type=%v", id.Index, id.Type)
	}
	if fieldOf(t, ct, "name").Index[0] != 1 {
		t.Errorf("name Index = %v", fieldOf(t, ct, "name").Index)
	}
	for _, f := range ct.Fields {
		if f.GoName == "skip" || f.GoName == "Drop" {
			t.Errorf("field %s must be skipped", f.GoName)
		}
	}

	ct = mustCompile(t, reflect.TypeFor[embedPtr]())
	id = fieldOf(t, ct, "id")
	if !reflect.DeepEqual(id.Index, []int{0, 0}) {
		t.Errorf("embedded pointer: id Index = %v", id.Index)
	}
}

func TestCompileModelConfig(t *testing.T) {
	t.Parallel()
	ct := mustCompile(t, reflect.TypeFor[configured]())
	if ct.Config.Extra != reflectx.ExtraForbid || ct.Config.Title == nil || *ct.Config.Title != "Cfg" ||
		ct.Config.Description == nil || *ct.Config.Description != "A configured model" {
		t.Errorf("Config = %+v", ct.Config)
	}
	if len(ct.Fields) != 1 {
		t.Errorf("the blank field must not become a member: %+v", ct.Fields)
	}
}

func TestCompileHooks(t *testing.T) {
	t.Parallel()
	tests := []struct {
		typ  reflect.Type
		want Hooks
	}{
		{reflect.TypeFor[validated](), Hooks{Validate: true}},
		{reflect.TypeFor[semver](), Hooks{TextUnmarshal: true, TextMarshal: true}},
		{reflect.TypeFor[jsonish](), Hooks{JSONUnmarshal: true, JSONMarshal: true}},
		{reflect.TypeFor[Item](), Hooks{}},
		{reflect.TypeFor[int](), Hooks{}},
	}
	for _, tt := range tests {
		if got := mustCompile(t, tt.typ).Hooks; got != tt.want {
			t.Errorf("%v: Hooks = %+v, want %+v", tt.typ, got, tt.want)
		}
	}
	// A type with a custom JSON codec is still analysed as a struct.
	if ct := mustCompile(t, reflect.TypeFor[jsonish]()); ct.Kind != KindStruct || len(ct.Fields) != 1 {
		t.Errorf("jsonish = %+v", ct)
	}
}

func TestCompileConstraints(t *testing.T) {
	t.Parallel()
	ct := mustCompile(t, reflect.TypeFor[constrained]())

	age := fieldOf(t, ct, "age").Type
	if c := age.Constraints; c == nil || c.Ge.Int != 0 || c.Le.Int != 150 || !c.Ge.IsInt {
		t.Errorf("age = %+v", c)
	}
	code := fieldOf(t, ct, "code").Type.Constraints
	if code == nil || *code.Pattern != "^[a-z]+$" || *code.MinLength != 2 || *code.MaxLength != 8 {
		t.Errorf("code = %+v", code)
	}
	ptr := fieldOf(t, ct, "ptr").Type
	if ptr.Kind != KindPtr || ptr.Constraints != nil || ptr.Elem.Constraints == nil || *ptr.Elem.Constraints.MaxLength != 5 {
		t.Errorf("ptr = %+v / %+v", ptr, ptr.Elem)
	}
	if o := fieldOf(t, ct, "o").Type; o.Kind != KindOpt || o.Elem.Constraints.Gt.Int != 1 {
		t.Errorf("o = %+v", o)
	}
	if l := fieldOf(t, ct, "list").Type; l.Kind != KindSlice || *l.Constraints.MaxLength != 3 || l.Elem.Constraints != nil {
		t.Errorf("list = %+v", l)
	}
	if d := fieldOf(t, ct, "dict").Type; d.Kind != KindMap || *d.Constraints.MaxLength != 2 {
		t.Errorf("dict = %+v", d)
	}
	if b := fieldOf(t, ct, "blob").Type; b.Kind != KindBytes || *b.Constraints.MaxLength != 10 {
		t.Errorf("blob = %+v", b)
	}
	if f := fieldOf(t, ct, "f").Type.Constraints; f == nil || f.MultipleOf.Float != 0.5 || f.Lt.Float != 10.5 || f.Lt.IsInt {
		t.Errorf("f = %+v", f)
	}
	if c := fieldOf(t, ct, "custom").Type; c.Kind != KindText || *c.Constraints.MinLength != 1 {
		t.Errorf("custom = %+v", c)
	}
	if p := fieldOf(t, ct, "plain").Type; p.Constraints != nil || p.Base != nil {
		t.Errorf("an unconstrained field must reuse the canonical node: %+v", p)
	}
	if fieldOf(t, ct, "plain").Type != mustCompile(t, reflect.TypeFor[string]()) {
		t.Error("an unconstrained field must share the canonical node")
	}
}

func TestCompileLiteralTag(t *testing.T) {
	t.Parallel()
	ct := mustCompile(t, reflect.TypeFor[constrained]())
	kind := fieldOf(t, ct, "kind").Type
	if !reflect.DeepEqual(kind.Literal, []any{"a", "b", "c"}) {
		t.Errorf("kind.Literal = %#v", kind.Literal)
	}
	if num := fieldOf(t, ct, "num").Type; !reflect.DeepEqual(num.Literal, []any{int64(1), int64(2)}) {
		t.Errorf("num.Literal = %#v", num.Literal)
	}
	if flag := fieldOf(t, ct, "flag").Type; !reflect.DeepEqual(flag.Literal, []any{true}) {
		t.Errorf("flag.Literal = %#v", flag.Literal)
	}
}

func TestCompileConstraintErrors(t *testing.T) {
	t.Parallel()
	type (
		gtOnString struct {
			S string `json:"s" gt:"1"`
		}
		patOnInt struct {
			I int `json:"i" pattern:"x"`
		}
		lenOnInt struct {
			I int `json:"i" min_length:"1"`
		}
		lenOnStruct struct {
			S Item `json:"s" max_length:"1"`
		}
		gtOnList struct {
			L []int `json:"l" ge:"1"`
		}
		gtOnBool struct {
			B bool `json:"b" gt:"0"`
		}
		gtOnTime struct {
			T UUID `json:"t" gt:"0"`
		}
		lenOnArray struct {
			A [2]int `json:"a" min_length:"1"`
		}
		minGtMax struct {
			S string `json:"s" min_length:"5" max_length:"2"`
		}
		enumBadInt struct {
			I int `json:"i" enum:"1,x"`
		}
		enumOverflow struct {
			I int8 `json:"i" enum:"1,300"`
		}
		enumUint struct {
			U uint `json:"u" enum:"-1"`
		}
		enumBadBool struct {
			B bool `json:"b" enum:"maybe"`
		}
		enumDup struct {
			S string `json:"s" enum:"a,a"`
		}
		enumAndGt struct {
			I int `json:"i" enum:"1" gt:"0"`
		}
		enumOnList struct {
			L []string `json:"l" enum:"a"`
		}
		enumOnEnum struct {
			C color `json:"c" enum:"red"`
		}
		constrEnum struct {
			C color `json:"c" min_length:"1"`
		}
		patOnPtrInt struct {
			P *int `json:"p" pattern:"x"`
		}
	)
	tests := []struct {
		name string
		typ  reflect.Type
		want string
	}{
		{"gt on string", reflect.TypeFor[gtOnString](), "gt"},
		{"pattern on int", reflect.TypeFor[patOnInt](), "pattern"},
		{"min_length on int", reflect.TypeFor[lenOnInt](), "min_length"},
		{"max_length on struct", reflect.TypeFor[lenOnStruct](), "max_length"},
		{"ge on list", reflect.TypeFor[gtOnList](), "ge"},
		{"gt on bool", reflect.TypeFor[gtOnBool](), "gt"},
		{"gt on uuid", reflect.TypeFor[gtOnTime](), "gt"},
		{"min_length on array", reflect.TypeFor[lenOnArray](), "min_length"},
		{"min > max", reflect.TypeFor[minGtMax](), "min_length"},
		{"enum member not an int", reflect.TypeFor[enumBadInt](), "enum"},
		{"enum member overflows", reflect.TypeFor[enumOverflow](), "enum"},
		{"enum negative uint", reflect.TypeFor[enumUint](), "enum"},
		{"enum member not a bool", reflect.TypeFor[enumBadBool](), "enum"},
		{"enum duplicate", reflect.TypeFor[enumDup](), "duplicate"},
		{"enum with gt", reflect.TypeFor[enumAndGt](), "enum"},
		{"enum on list", reflect.TypeFor[enumOnList](), "enum"},
		{"enum tag on an Enum type", reflect.TypeFor[enumOnEnum](), "enum"},
		{"length on an Enum type", reflect.TypeFor[constrEnum](), "min_length"},
		{"pattern on *int", reflect.TypeFor[patOnPtrInt](), "pattern"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := Compile(tt.typ)
			if err == nil {
				t.Fatal("Compile succeeded")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %q does not mention %q", err, tt.want)
			}
			var ce *CompileError
			if !errors.As(err, &ce) {
				t.Fatalf("error %T is not a *CompileError", err)
			}
			if ce.Field == "" {
				t.Errorf("CompileError has no field: %+v", ce)
			}
		})
	}
}

func TestCompileErrorsAreAggregated(t *testing.T) {
	t.Parallel()
	type twoBad struct {
		A string `json:"a" gt:"1"`
		B int    `json:"b" pattern:"x"`
		C chan int
		D string `json:"d" min_length:"1"`
	}
	_, err := Compile(reflect.TypeFor[twoBad]())
	if err == nil {
		t.Fatal("want an error")
	}
	msg := err.Error()
	for _, want := range []string{"gt", "pattern"} {
		if !strings.Contains(msg, want) {
			t.Errorf("aggregated error lacks %q: %v", want, msg)
		}
	}
	// The unexported-field-free struct reports each bad member separately.
	var j interface{ Unwrap() []error }
	if !errors.As(err, &j) || len(j.Unwrap()) < 2 {
		t.Errorf("want a joined error with at least 2 members, got %T: %v", err, err)
	}
}

func TestCompileSourceTagInModelIsAnError(t *testing.T) {
	t.Parallel()
	type in struct {
		ID int `path:"id"`
	}
	_, err := Compile(reflect.TypeFor[in]())
	if err == nil || !strings.Contains(err.Error(), "source tag") {
		t.Fatalf("err = %v", err)
	}
}

func TestCompileRecursive(t *testing.T) {
	t.Parallel()
	t.Run("tree", func(t *testing.T) {
		t.Parallel()
		tr := mustCompile(t, reflect.TypeFor[tree]())
		children := fieldOf(t, tr, "children").Type
		if children.Kind != KindSlice || children.Elem != tr {
			t.Errorf("children.Elem is not the tree node itself: %p vs %p", children.Elem, tr)
		}
		parent := fieldOf(t, tr, "parent").Type
		if parent.Kind != KindPtr || parent.Elem != tr {
			t.Errorf("parent.Elem is not the tree node itself")
		}
		index := fieldOf(t, tr, "index").Type
		if index.Kind != KindMap || index.Elem.Elem != tr {
			t.Errorf("index values are not *tree")
		}
	})
	t.Run("mutual", func(t *testing.T) {
		t.Parallel()
		a := mustCompile(t, reflect.TypeFor[mutA]())
		b := fieldOf(t, a, "b").Type.Elem
		if b.GoType != reflect.TypeFor[mutB]() {
			t.Fatalf("b = %v", b.GoType)
		}
		if got := fieldOf(t, b, "as").Type.Elem; got != a {
			t.Error("mutB.as does not lead back to the mutA node")
		}
		// Compiling the other side afterwards reuses the same nodes.
		if mustCompile(t, reflect.TypeFor[mutB]()) != b {
			t.Error("mutB compiled twice")
		}
	})
	t.Run("self-referencing named containers", func(t *testing.T) {
		t.Parallel()
		s := mustCompile(t, reflect.TypeFor[selfSlice]())
		if s.Kind != KindSlice || s.Elem != s {
			t.Error("selfSlice")
		}
		m := mustCompile(t, reflect.TypeFor[selfMap]())
		if m.Kind != KindMap || m.Elem != m {
			t.Error("selfMap")
		}
	})
	t.Run("a recursive failure does not hang and is reported", func(t *testing.T) {
		t.Parallel()
		type node struct {
			Next *node
			Bad  chan int
		}
		if _, err := Compile(reflect.TypeFor[node]()); err == nil {
			t.Fatal("want an error")
		}
	})
}

func TestCompileCache(t *testing.T) {
	t.Parallel()
	a := mustCompile(t, reflect.TypeFor[Item]())
	b := mustCompile(t, reflect.TypeFor[Item]())
	if a != b {
		t.Error("Compile did not return the cached node")
	}
	// Types reached through another type are cached as well.
	pg := mustCompile(t, reflect.TypeFor[Page[Item]]())
	if got := fieldOf(t, pg, "items").Type.Elem; got != a {
		t.Error("the Item node reached through Page[Item] differs from Compile(Item)")
	}
	if mustCompile(t, reflect.TypeFor[[]Item]()).Elem != a {
		t.Error("[]Item does not share the Item node")
	}
}

func TestCompileFailureIsNotCachedAsASuccess(t *testing.T) {
	t.Parallel()
	type bad struct {
		C chan int `json:"c"`
	}
	for range 2 {
		if _, err := Compile(reflect.TypeFor[bad]()); err == nil {
			t.Fatal("want an error each time")
		}
	}
	// A failing struct must not leave half-built nodes of its members behind.
	type holder struct {
		Ok  Item `json:"ok"`
		Bad bad  `json:"bad"`
	}
	if _, err := Compile(reflect.TypeFor[holder]()); err == nil {
		t.Fatal("want an error")
	}
	if _, ok := compiled.Load(reflect.TypeFor[holder]()); ok {
		t.Error("a failed type was cached")
	}
}

func TestCompileConcurrent(t *testing.T) {
	t.Parallel()
	types := []reflect.Type{
		reflect.TypeFor[c1](), reflect.TypeFor[c2](), reflect.TypeFor[[]c1](),
		reflect.TypeFor[map[string]c2](), reflect.TypeFor[Page[c1]](), reflect.TypeFor[*c2](),
	}
	const workers = 16
	results := make([][]*Type, workers)
	done := make(chan struct{})
	for w := range workers {
		go func() {
			defer func() { done <- struct{}{} }()
			out := make([]*Type, len(types))
			for i := range types {
				// Different goroutines start from different types.
				idx := (i + w) % len(types)
				ct, err := Compile(types[idx])
				if err != nil {
					t.Errorf("Compile(%v): %v", types[idx], err)
					return
				}
				out[idx] = ct
			}
			results[w] = out
		}()
	}
	for range workers {
		<-done
	}
	for w := 1; w < workers; w++ {
		for i := range types {
			if results[w] == nil || results[0] == nil {
				t.Fatal("a worker failed")
			}
			if results[w][i] != results[0][i] {
				t.Errorf("type %v: workers %d and 0 got different nodes", types[i], w)
			}
		}
	}
}

func TestCompileFor(t *testing.T) {
	t.Parallel()
	ct, err := CompileFor[Item]()
	if err != nil || ct != mustCompile(t, reflect.TypeFor[Item]()) {
		t.Fatalf("CompileFor[Item] = %v, %v", ct, err)
	}
}

func TestDeriveCopiesEveryField(t *testing.T) {
	t.Parallel()
	// Adding a field to Type must be a conscious decision about derive.
	if n := reflect.TypeFor[Type]().NumField(); n != 22 {
		t.Fatalf("Type has %d fields; update derive and this test", n)
	}
	src := &Type{
		Kind: KindStruct, GoType: reflect.TypeFor[int](), Name: TypeName{PkgPath: "p", Name: "N", Args: []TypeName{{Name: "a"}}},
		Bits: 3, Len: 4, Elem: &Type{}, Key: &Type{}, Fields: []*Field{{Name: "x"}},
		Config: reflectx.ModelConfig{Extra: reflectx.ExtraForbid}, Enum: &EnumInfo{Base: KindInt},
		Constraints: &reflectx.Constraints{}, Literal: []any{1}, Hooks: Hooks{Validate: true},
		ValBytes: BytesBase64, SerBytes: BytesHex,
		byName: map[string]int{"x": 0}, cons: &constraintPlan{},
	}
	d := src.derive()
	if d == src || d.Base != src {
		t.Fatalf("derive: d == src is %v, Base == src is %v", d == src, d.Base == src)
	}
	d.Base = nil
	if !reflect.DeepEqual(d.Kind, src.Kind) || d.GoType != src.GoType || !reflect.DeepEqual(d.Name, src.Name) ||
		d.Bits != src.Bits || d.Len != src.Len || d.Elem != src.Elem || d.Key != src.Key ||
		!reflect.DeepEqual(d.Fields, src.Fields) || !reflect.DeepEqual(d.Config, src.Config) ||
		d.Enum != src.Enum || d.Constraints != src.Constraints || !reflect.DeepEqual(d.Literal, src.Literal) ||
		d.Hooks != src.Hooks || d.ValBytes != src.ValBytes || d.SerBytes != src.SerBytes || d.cons != src.cons || !reflect.DeepEqual(d.byName, src.byName) {
		t.Errorf("derive lost a field: %+v vs %+v", d, src)
	}
}

func TestKindString(t *testing.T) {
	t.Parallel()
	for k := KindInvalid; k <= KindUnion; k++ {
		if s := k.String(); s == "" || strings.HasPrefix(s, "Kind(") {
			t.Errorf("Kind(%d).String() = %q", k, s)
		}
	}
	if s := Kind(250).String(); s != "Kind(250)" {
		t.Errorf("out of range = %q", s)
	}
}

func TestCompileCacheHitDoesNotAllocate(t *testing.T) {
	typ := reflect.TypeFor[Item]()
	mustCompile(t, typ)
	allocs := testing.AllocsPerRun(100, func() {
		if _, err := Compile(typ); err != nil {
			t.Fatal(err)
		}
	})
	if allocs != 0 {
		t.Errorf("a cache hit allocates %v times", allocs)
	}
}

func BenchmarkCompileHit(b *testing.B) {
	typ := reflect.TypeFor[Page[Item]]()
	if _, err := Compile(typ); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Compile(typ); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCompileMiss(b *testing.B) {
	typ := reflect.TypeFor[constrained]()
	b.ReportAllocs()
	for b.Loop() {
		compiled.Delete(typ)
		if _, err := Compile(typ); err != nil {
			b.Fatal(err)
		}
	}
}

type (
	panicEnum  string
	intEnumBad int8
	uintEnum   uint8
	floatBad   float32
	selfPtr    *selfPtr
)

func (panicEnum) EnumValues() []any  { panic("boom") }
func (intEnumBad) EnumValues() []any { return []any{1, 300} }
func (uintEnum) EnumValues() []any   { return []any{uint8(1), uint8(2)} }
func (floatBad) EnumValues() []any   { return []any{1.5, "x"} }

func TestCompileEnumEdgeCases(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		typ  reflect.Type
		want string
	}{
		{reflect.TypeFor[panicEnum](), "panicked"},
		{reflect.TypeFor[selfPtr](), "does not lead to a value"},
		{reflect.TypeFor[intEnumBad](), "overflows"},
		{reflect.TypeFor[floatBad](), "kind"},
		{reflect.TypeFor[struct {
			E *wrongKindEnum `json:"e"`
		}](), "kind"},
	} {
		if _, err := Compile(tt.typ); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%v: err = %v, want %q", tt.typ, err, tt.want)
		}
	}
	ct := mustCompile(t, reflect.TypeFor[uintEnum]())
	if ct.Enum.Base != KindUint || ct.Enum.Values[1].Value != uint64(2) || ct.Bits != 8 {
		t.Errorf("uintEnum = %+v bits %d", ct.Enum, ct.Bits)
	}
}

func TestCompileLiteralKinds(t *testing.T) {
	t.Parallel()
	type lit struct {
		U uint8   `json:"u" enum:"1,200"`
		F float32 `json:"f" enum:"0.5,2"`
		T bool    `json:"t" enum:"true,false"`
		N *int    `json:"n" enum:"3"`
	}
	ct := mustCompile(t, reflect.TypeFor[lit]())
	if got := fieldOf(t, ct, "u").Type.Literal; !reflect.DeepEqual(got, []any{uint64(1), uint64(200)}) {
		t.Errorf("u = %#v", got)
	}
	if got := fieldOf(t, ct, "f").Type.Literal; !reflect.DeepEqual(got, []any{0.5, 2.0}) {
		t.Errorf("f = %#v", got)
	}
	if got := fieldOf(t, ct, "t").Type.Literal; !reflect.DeepEqual(got, []any{true, false}) {
		t.Errorf("t = %#v", got)
	}
	if n := fieldOf(t, ct, "n").Type; n.Kind != KindPtr || !reflect.DeepEqual(n.Elem.Literal, []any{int64(3)}) {
		t.Errorf("n = %+v", n)
	}
}

func TestCompilePointerChainWithConstraints(t *testing.T) {
	t.Parallel()
	type holder struct {
		P selfPtr `json:"p" max_length:"1"`
	}
	_, err := Compile(reflect.TypeFor[holder]())
	if err == nil || !strings.Contains(err.Error(), "does not lead") {
		t.Fatalf("err = %v", err)
	}
	var ce *CompileError
	if !errors.As(err, &ce) || ce.Unwrap() == nil || ce.GoType != reflect.TypeFor[holder]() || ce.Field != "P" {
		t.Errorf("CompileError = %+v", ce)
	}
}
