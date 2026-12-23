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
	// integer tags
	unV1 struct {
		Version int    `json:"version" enum:"1"`
		A       string `json:"a"`
	}
	unV2 struct {
		Version int    `json:"version" enum:"2,3"`
		B       string `json:"b"`
	}

	// the tag field is marked on the member (type-level discriminator)
	unCreated struct {
		Type string `json:"type" enum:"created" discriminator:""`
		ID   int    `json:"id"`
	}
	unDeleted struct {
		Type string `json:"type" enum:"deleted" discriminator:""`
		ID   int    `json:"id"`
	}
	unEvent = Union2[unCreated, unDeleted]

	unEvents struct {
		List  []unEvent          `json:"list"`
		Map   map[string]unEvent `json:"map"`
		One   unEvent            `json:"one"`
		Maybe *unEvent           `json:"maybe"`
		Opt   Opt[unEvent]       `json:"opt"`
		Smart unEvent            `json:"smart" discriminator:"-"`
		Order unEvent            `json:"order" discriminator:"-" union_mode:"left_to_right"`
	}

	unOwner struct {
		Pet   Union2[unCat, unDog]  `json:"pet" discriminator:"pet_type"`
		Spare *Union2[unCat, unDog] `json:"spare" discriminator:"pet_type"`
		Any   Union2[unCat, unDog]  `json:"any"`
		Left  Union2[int, string]   `json:"left" union_mode:"left_to_right"`
		Smart Union2[int, string]   `json:"smart" union_mode:"smart"`
	}

	// a recursive type through a union
	unTree struct {
		Kids []Union2[unTree, unLeaf] `json:"kids"`
		Next *Union2[unTree, unLeaf]  `json:"next"`
	}
	unLeaf struct {
		V int `json:"v"`
	}
)

// ---- Compile ----------------------------------------------------------------

func TestCompileUnionScalars(t *testing.T) {
	t.Parallel()
	ct := mustCompile(t, reflect.TypeFor[Union2[int, string]]())
	if ct.Kind != KindUnion {
		t.Fatalf("Kind = %v, want union", ct.Kind)
	}
	if ct.Kind.String() != "union" {
		t.Errorf("Kind.String() = %q", ct.Kind.String())
	}
	if len(ct.Members) != 2 || ct.Members[0].Kind != KindInt || ct.Members[1].Kind != KindString {
		t.Fatalf("Members = %v", ct.Members)
	}
	if ct.Discriminator != nil || ct.UnionMode != UnionSmart {
		t.Errorf("Discriminator = %v, UnionMode = %v; want smart", ct.Discriminator, ct.UnionMode)
	}
	if ct.Nullable() {
		t.Error("a union is not nullable")
	}
	if !reflect.DeepEqual(ct.Name, TypeName{}) {
		t.Errorf("Name = %+v, want the zero name: a union has none", ct.Name)
	}
	if !ct.Hooks.JSONMarshal || !ct.Hooks.JSONUnmarshal {
		t.Errorf("Hooks = %+v, want the json hooks recorded", ct.Hooks)
	}
	// The members are the canonical nodes.
	if ct.Members[0] != mustCompile(t, reflect.TypeFor[int]()) {
		t.Error("member 0 is not the canonical int node")
	}
}

func TestCompileUnionMemberKinds(t *testing.T) {
	t.Parallel()
	ct := mustCompile(t, reflect.TypeFor[Union8[unCat, []int, map[string]float64, [2]string, color, unLeaf, bool, []unDog]]())
	got := make([]Kind, len(ct.Members))
	for i, m := range ct.Members {
		got[i] = m.Kind
	}
	want := []Kind{KindStruct, KindSlice, KindMap, KindArray, KindEnum, KindStruct, KindBool, KindSlice}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("member kinds = %v, want %v", got, want)
	}
	for i, m := range ct.Members {
		if m != mustCompile(t, m.GoType) {
			t.Errorf("member %d is not the canonical node", i)
		}
	}
}

func TestCompileUnionAliasIsTheSameNode(t *testing.T) {
	t.Parallel()
	a := mustCompile(t, reflect.TypeFor[unAlias]())
	b := mustCompile(t, reflect.TypeFor[Union2[int, string]]())
	if a != b {
		t.Error("an alias gives a different node")
	}
	if c := mustCompile(t, reflect.TypeFor[Union2[string, int]]()); c == a {
		t.Error("member order does not matter to the node identity")
	}
}

func TestCompileUnionFieldWithUseSiteDiscriminator(t *testing.T) {
	t.Parallel()
	ct := mustCompile(t, reflect.TypeFor[unOwner]())
	pet := fieldOf(t, ct, "pet").Type
	if pet.Kind != KindUnion || pet.Discriminator == nil {
		t.Fatalf("pet: Kind = %v, Discriminator = %v", pet.Kind, pet.Discriminator)
	}
	if pet.Base == nil || pet.Base.Kind != KindUnion || pet.Base.Discriminator != nil {
		t.Errorf("pet.Base = %+v: want the shared canonical union (smart)", pet.Base)
	}
	d := pet.Discriminator
	if d.Name != "pet_type" {
		t.Errorf("Name = %q", d.Name)
	}
	wantChoices := []DiscriminatorChoice{{Value: "cat", Member: 0}, {Value: "dog", Member: 1}}
	if !reflect.DeepEqual(d.Choices, wantChoices) {
		t.Errorf("Choices = %+v, want %+v", d.Choices, wantChoices)
	}
	if pet.Members[0] != mustCompile(t, reflect.TypeFor[unCat]()) {
		t.Error("derived union does not share the canonical member nodes")
	}

	spare := fieldOf(t, ct, "spare").Type
	if spare.Kind != KindPtr || spare.Elem.Kind != KindUnion || spare.Elem.Discriminator == nil || spare.Elem.Discriminator.Name != "pet_type" {
		t.Errorf("spare = %v / %+v: the tag must reach the union behind the pointer", spare.Kind, spare.Elem)
	}
	if spare.Base == nil {
		t.Error("the pointer wrapper was modified in place: want a derived copy")
	}

	// Without a tag the field shares the canonical node, which stays smart.
	anyPet := fieldOf(t, ct, "any").Type
	if anyPet.Discriminator != nil || anyPet != mustCompile(t, reflect.TypeFor[Union2[unCat, unDog]]()) {
		t.Errorf("an untagged union field is not the canonical smart node")
	}
}

func TestCompileUnionIntegerTags(t *testing.T) {
	t.Parallel()
	type in struct {
		V Union2[unV1, unV2] `json:"v" discriminator:"version"`
	}
	d := fieldOf(t, mustCompile(t, reflect.TypeFor[in]()), "v").Type.Discriminator
	if d == nil {
		t.Fatal("no discriminator")
	}
	want := []DiscriminatorChoice{{Value: int64(1), Member: 0}, {Value: int64(2), Member: 1}, {Value: int64(3), Member: 1}}
	if !reflect.DeepEqual(d.Choices, want) {
		t.Errorf("Choices = %#v, want %#v", d.Choices, want)
	}
}

func TestCompileUnionUnionMode(t *testing.T) {
	t.Parallel()
	ct := mustCompile(t, reflect.TypeFor[unOwner]())
	if m := fieldOf(t, ct, "left").Type; m.UnionMode != UnionLeftToRight || m.Base == nil || m.Discriminator != nil {
		t.Errorf("left: UnionMode = %v, Base = %v", m.UnionMode, m.Base)
	}
	if m := fieldOf(t, ct, "smart").Type; m.UnionMode != UnionSmart {
		t.Errorf("smart: UnionMode = %v", m.UnionMode)
	}
	if UnionSmart.String() != "smart" || UnionLeftToRight.String() != "left_to_right" || UnionMode(9).String() == "" {
		t.Error("UnionMode.String")
	}
}

func TestCompileUnionMemberMarks(t *testing.T) {
	t.Parallel()
	canon := mustCompile(t, reflect.TypeFor[unEvent]())
	if canon.Discriminator == nil || canon.Discriminator.Name != "type" {
		t.Fatalf("canonical Discriminator = %+v, want the one from the member marks", canon.Discriminator)
	}
	want := []DiscriminatorChoice{{Value: "created", Member: 0}, {Value: "deleted", Member: 1}}
	if !reflect.DeepEqual(canon.Discriminator.Choices, want) {
		t.Errorf("Choices = %+v", canon.Discriminator.Choices)
	}
	if f := mustCompile(t, reflect.TypeFor[unCreated]()).FieldByName("type"); !f.DiscriminatorMark {
		t.Error("the marked field does not report DiscriminatorMark")
	}
	if f := mustCompile(t, reflect.TypeFor[unCreated]()).FieldByName("id"); f.DiscriminatorMark {
		t.Error("an unmarked field reports DiscriminatorMark")
	}

	ct := mustCompile(t, reflect.TypeFor[unEvents]())
	if l := fieldOf(t, ct, "list").Type; l.Kind != KindSlice || l.Elem != canon {
		t.Errorf("list element is not the canonical tagged union: %+v", l.Elem)
	}
	if m := fieldOf(t, ct, "map").Type; m.Elem != canon {
		t.Error("map value is not the canonical tagged union")
	}
	if one := fieldOf(t, ct, "one").Type; one != canon {
		t.Error("an untagged field does not share the canonical node")
	}
	if p := fieldOf(t, ct, "maybe").Type; p.Kind != KindPtr || p.Elem != canon {
		t.Error("pointer to a tagged union")
	}
	if o := fieldOf(t, ct, "opt").Type; o.Kind != KindOpt || o.Elem != canon {
		t.Error("Opt of a tagged union")
	}
	smart := fieldOf(t, ct, "smart").Type
	if smart.Discriminator != nil || smart.Kind != KindUnion || smart.Base != canon {
		t.Errorf(`discriminator:"-" must give a smart derived node: %+v`, smart.Discriminator)
	}
	if order := fieldOf(t, ct, "order").Type; order.Discriminator != nil || order.UnionMode != UnionLeftToRight {
		t.Errorf("order: %+v / %v", order.Discriminator, order.UnionMode)
	}
	// The canonical node is never modified by a field that overrides it.
	if canon.Discriminator == nil || canon.UnionMode != UnionSmart {
		t.Error("the canonical node was changed")
	}
}

func TestCompileUnionWrappers(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		typ  reflect.Type
		want []Kind // kinds from the outside in; the last is KindUnion
	}{
		{"pointer", reflect.TypeFor[*Union2[int, string]](), []Kind{KindPtr, KindUnion}},
		{"Opt", reflect.TypeFor[Opt[Union2[int, string]]](), []Kind{KindOpt, KindUnion}},
		{"slice", reflect.TypeFor[[]Union2[int, string]](), []Kind{KindSlice, KindUnion}},
		{"array", reflect.TypeFor[[2]Union2[int, string]](), []Kind{KindArray, KindUnion}},
		{"map", reflect.TypeFor[map[string]Union2[int, string]](), []Kind{KindMap, KindUnion}},
		{"slice of pointers to Opt", reflect.TypeFor[[]*Opt[Union2[int, string]]](), []Kind{KindSlice, KindPtr, KindOpt, KindUnion}},
		{"union of slices", reflect.TypeFor[Union2[[]int, map[string]string]](), []Kind{KindUnion}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := mustCompile(t, tc.typ)
			for i, k := range tc.want {
				if n.Kind != k {
					t.Fatalf("level %d: Kind = %v, want %v", i, n.Kind, k)
				}
				if i < len(tc.want)-1 {
					n = n.Elem
				}
			}
		})
	}
}

func TestCompileUnionRecursive(t *testing.T) {
	t.Parallel()
	ct := mustCompile(t, reflect.TypeFor[unTree]())
	kids := fieldOf(t, ct, "kids").Type
	if kids.Kind != KindSlice || kids.Elem.Kind != KindUnion {
		t.Fatalf("kids = %v / %v", kids.Kind, kids.Elem.Kind)
	}
	if kids.Elem.Members[0] != ct {
		t.Error("the recursive member does not refer back to the struct node")
	}
	if kids.Elem.Members[1].Kind != KindStruct {
		t.Error("leaf member")
	}
}

func TestCompileUnionInStructWithMeta(t *testing.T) {
	t.Parallel()
	type ok struct {
		U Union2[int, string]  `json:"u" default:"1" title:"A union" description:"d" examples:"[1,\"a\"]" union_mode:"left_to_right"`
		P *Union2[int, string] `json:"p" required:"true"`
	}
	ct := mustCompile(t, reflect.TypeFor[ok]())
	u := fieldOf(t, ct, "u")
	if u.Required || u.Meta.Default == nil || *u.Meta.Default != "1" || u.Type.UnionMode != UnionLeftToRight {
		t.Errorf("u = %+v", u)
	}
	if p := fieldOf(t, ct, "p"); !p.Required {
		t.Error("a required pointer to a union is not required")
	}
}

func TestCompileUnionIsCachedAndShared(t *testing.T) {
	t.Parallel()
	typ := reflect.TypeFor[Union3[unLeaf, []unLeaf, map[string]unLeaf]]()
	a, b := mustCompile(t, typ), mustCompile(t, typ)
	if a != b {
		t.Error("two Compile calls gave different nodes")
	}
}

func TestDecoderOfAUnionIsNotImplemented(t *testing.T) {
	t.Parallel()
	for _, typ := range []reflect.Type{
		reflect.TypeFor[Union2[int, string]](),
		reflect.TypeFor[unOwner](),
		reflect.TypeFor[[]unEvent](),
		reflect.TypeFor[Opt[unEvent]](),
	} {
		ct := mustCompile(t, typ)
		d, err := ct.Decoder()
		if err == nil || !errors.Is(err, errUnionDecode) {
			t.Errorf("%v: Decoder() = %v, %v; want the unimplemented-union error", typ, d, err)
		}
		if err != nil && !strings.Contains(err.Error(), "P1-19") {
			t.Errorf("%v: the error does not say where it is planned: %v", typ, err)
		}
	}
	// A type without a union still builds.
	if _, err := mustCompile(t, reflect.TypeFor[unLeaf]()).Decoder(); err != nil {
		t.Errorf("Decoder of a plain struct: %v", err)
	}
}

// ---- derive and kinds -------------------------------------------------------

func TestDeriveCopiesUnionFields(t *testing.T) {
	t.Parallel()
	src := &Type{
		Kind: KindUnion, Members: []*Type{{}, {}},
		Discriminator: &Discriminator{Name: "k"}, UnionMode: UnionLeftToRight,
	}
	d := src.derive()
	if len(d.Members) != 2 || d.Discriminator != src.Discriminator || d.UnionMode != UnionLeftToRight {
		t.Errorf("derive lost a union field: %+v", d)
	}
}

// ---- definition errors ------------------------------------------------------

type (
	unNoLit1 struct {
		PetType string `json:"pet_type"`
		A       int    `json:"a"`
	}
	unNoLit2 struct {
		PetType string `json:"pet_type" enum:"b"`
	}
	unFloatTag struct {
		PetType float64 `json:"pet_type" enum:"1.5"`
	}
	unBoolTag struct {
		PetType bool `json:"pet_type" enum:"true"`
	}
	unPtrTag struct {
		PetType *string `json:"pet_type" enum:"cat"`
	}
	unSameCat struct {
		PetType string `json:"pet_type" enum:"cat"`
		X       int    `json:"x"`
	}
	unOtherTag struct {
		Kind string `json:"kind" enum:"cat" discriminator:""`
		ID   int    `json:"id"`
	}
	unNoMark struct {
		Type string `json:"type" enum:"other"`
	}
	unTwoMarks struct {
		A string `json:"a" enum:"x" discriminator:""`
		B string `json:"b" enum:"y" discriminator:""`
	}
	unMarkNoEnum struct {
		T string `json:"t" discriminator:""`
	}
	unMarkFloat struct {
		T float64 `json:"t" enum:"1.5" discriminator:""`
	}
	unMarkOnUnion struct {
		T Union2[int, string] `json:"t" discriminator:""`
	}
	unMarkMode struct {
		T string `json:"t" enum:"a" discriminator:"" union_mode:"smart"`
	}
	unMarkBigUint struct {
		T uint64 `json:"t" enum:"18446744073709551615" discriminator:""`
	}
)

func TestCompileUnionDefinitionErrors(t *testing.T) {
	t.Parallel()
	type (
		nullablePtr struct {
			U Union2[int, *string] `json:"u"`
		}
		nullableOpt struct {
			U Union2[int, Opt[string]] `json:"u"`
		}
		memberAny struct {
			U Union2[int, any] `json:"u"`
		}
		memberRaw struct {
			U Union2[int, json.RawMessage] `json:"u"`
		}
		nested struct {
			U Union2[int, Union2[string, bool]] `json:"u"`
		}
		nestedPtr struct {
			U Union2[int, *Union2[string, bool]] `json:"u"`
		}
		duplicate struct {
			U Union2[int, int] `json:"u"`
		}
		duplicate3 struct {
			U Union3[int, string, int] `json:"u"`
		}
		unsupported struct {
			U Union2[int, chan int] `json:"u"`
		}
		defined struct {
			U unDefined `json:"u"`
		}
		notStruct struct {
			U Union2[unCat, int] `json:"u" discriminator:"pet_type"`
		}
		missingField struct {
			U Union2[unCat, unDog] `json:"u" discriminator:"kind"`
		}
		noLiteral struct {
			U Union2[unCat, unNoLit1] `json:"u" discriminator:"pet_type"`
		}
		floatTag struct {
			U Union2[unCat, unFloatTag] `json:"u" discriminator:"pet_type"`
		}
		boolTag struct {
			U Union2[unCat, unBoolTag] `json:"u" discriminator:"pet_type"`
		}
		ptrTag struct {
			U Union2[unCat, unPtrTag] `json:"u" discriminator:"pet_type"`
		}
		dupTag struct {
			U Union2[unCat, unSameCat] `json:"u" discriminator:"pet_type"`
		}
		partialMarks struct {
			U Union2[unCreated, unNoMark] `json:"u"`
		}
		partialMarksNotStruct struct {
			U Union2[unCreated, int] `json:"u"`
		}
		markNameMismatch struct {
			U Union2[unCreated, unOtherTag] `json:"u"`
		}
		discAndMode struct {
			U Union2[unCat, unDog] `json:"u" discriminator:"pet_type" union_mode:"left_to_right"`
		}
		modeOnMarked struct {
			U unEvent `json:"u" union_mode:"left_to_right"`
		}
		discOnInt struct {
			N int `json:"n" discriminator:"x"`
		}
		discOnSlice struct {
			L []Union2[unCat, unDog] `json:"l" discriminator:"pet_type"`
		}
		modeOnStruct struct {
			S unLeaf `json:"s" union_mode:"left_to_right"`
		}
		smartOnInt struct {
			N int `json:"n" discriminator:"-"`
		}
		markOnUnionField struct {
			U Union2[int, string] `json:"u" discriminator:""`
		}
		cGt struct {
			U Union2[int, string] `json:"u" gt:"1"`
		}
		cMaxLen struct {
			U *Union2[int, string] `json:"u" max_length:"3"`
		}
		cPattern struct {
			U Opt[Union2[int, string]] `json:"u" pattern:"^a"`
		}
		cEnum struct {
			U Union2[int, string] `json:"u" enum:"1,2"`
		}
		badMarks1 struct {
			U unTwoMarks `json:"u"`
		}
		badMarks2 struct {
			U unMarkNoEnum `json:"u"`
		}
		badMarks3 struct {
			U unMarkFloat `json:"u"`
		}
		badMarks4 struct {
			U unMarkOnUnion `json:"u"`
		}
		badMarks5 struct {
			U unMarkMode `json:"u"`
		}
		badMarks6 struct {
			U unMarkBigUint `json:"u"`
		}
	)
	for _, tc := range []struct {
		name string
		typ  reflect.Type
		want string
	}{
		{"nullable pointer member", reflect.TypeFor[nullablePtr](), "nullable"},
		{"nullable Opt member", reflect.TypeFor[nullableOpt](), "nullable"},
		{"any member", reflect.TypeFor[memberAny](), "any"},
		{"RawMessage member", reflect.TypeFor[memberRaw](), "any"},
		{"nested union", reflect.TypeFor[nested](), "itself a union"},
		{"nested pointer to union", reflect.TypeFor[nestedPtr](), "nullable"},
		{"duplicate member", reflect.TypeFor[duplicate](), "more than once"},
		{"duplicate member of three", reflect.TypeFor[duplicate3](), "more than once"},
		{"unsupported member", reflect.TypeFor[unsupported](), "unsupported type chan int"},
		{"defined type over a union", reflect.TypeFor[defined](), "type alias"},
		{"discriminator member is not a struct", reflect.TypeFor[notStruct](), "is not a valid discriminated union variant"},
		{"discriminator field missing", reflect.TypeFor[missingField](), "needs field 'kind' to be of type Literal"},
		{"discriminator field without enum", reflect.TypeFor[noLiteral](), "needs field 'pet_type' to be of type Literal"},
		{"discriminator field is a float", reflect.TypeFor[floatTag](), "needs field 'pet_type' to be of type Literal"},
		{"discriminator field is a bool", reflect.TypeFor[boolTag](), "needs field 'pet_type' to be of type Literal"},
		{"discriminator field is a pointer", reflect.TypeFor[ptrTag](), "needs field 'pet_type' to be of type Literal"},
		{"duplicate tag value", reflect.TypeFor[dupTag](), "Value 'cat' for discriminator 'pet_type' mapped to multiple choices"},
		{"marks on some members only", reflect.TypeFor[partialMarks](), "discriminator"},
		{"marks and a non-struct member", reflect.TypeFor[partialMarksNotStruct](), "discriminator"},
		{"marks with different names", reflect.TypeFor[markNameMismatch](), "discriminator"},
		{"discriminator and union_mode", reflect.TypeFor[discAndMode](), "cannot be combined"},
		{"union_mode on a marked union", reflect.TypeFor[modeOnMarked](), `discriminator:"-"`},
		{"discriminator on an int", reflect.TypeFor[discOnInt](), "not a union"},
		{"discriminator on a slice of unions", reflect.TypeFor[discOnSlice](), "not a union"},
		{"union_mode on a struct", reflect.TypeFor[modeOnStruct](), "not a union"},
		{`discriminator:"-" on an int`, reflect.TypeFor[smartOnInt](), "not a union"},
		{"mark on a union field", reflect.TypeFor[markOnUnionField](), "discriminator"},
		{"gt on a union", reflect.TypeFor[cGt](), "union"},
		{"max_length on a pointer to a union", reflect.TypeFor[cMaxLen](), "union"},
		{"pattern on an Opt of a union", reflect.TypeFor[cPattern](), "union"},
		{"enum on a union", reflect.TypeFor[cEnum](), "union"},
		{"two marks in one struct", reflect.TypeFor[badMarks1](), "more than one"},
		{"a mark without an enum tag", reflect.TypeFor[badMarks2](), "enum"},
		{"a mark on a float field", reflect.TypeFor[badMarks3](), "string or integer"},
		{"a mark on a union field of a member", reflect.TypeFor[badMarks4](), "string or integer"},
		{"a mark with union_mode", reflect.TypeFor[badMarks5](), "union_mode"},
		{"a mark with a uint64 that overflows int64", reflect.TypeFor[badMarks6](), "int64"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ct, err := Compile(tc.typ)
			if err == nil {
				t.Fatalf("Compile(%v) succeeded: %+v", tc.typ, ct)
			}
			var ce *CompileError
			if !errors.As(err, &ce) {
				t.Fatalf("error %T is not a *CompileError: %v", err, err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v\nwant it to contain %q", err, tc.want)
			}
			if ct != nil {
				t.Error("Compile returned a node together with an error")
			}
			// A failed compile is not cached as a success.
			if _, err2 := Compile(tc.typ); err2 == nil {
				t.Error("the second Compile succeeded")
			}
		})
	}
}

func TestCompileUnionMoreThanEightMembers(t *testing.T) {
	t.Parallel()
	c := &compiler{local: map[srcKey]*Type{}}
	members := []reflect.Type{
		reflect.TypeFor[int](), reflect.TypeFor[int8](), reflect.TypeFor[int16](), reflect.TypeFor[int32](),
		reflect.TypeFor[int64](), reflect.TypeFor[uint](), reflect.TypeFor[uint8](), reflect.TypeFor[uint16](),
		reflect.TypeFor[uint32](),
	}
	if c.checkUnionMembers(site{typ: reflect.TypeFor[int]()}, reflect.TypeFor[int](), members) {
		t.Error("9 members were accepted")
	}
	if err := errors.Join(c.errs...); err == nil || !strings.Contains(err.Error(), "at most 8") {
		t.Errorf("error = %v", err)
	}
	c = &compiler{local: map[srcKey]*Type{}}
	if !c.checkUnionMembers(site{typ: reflect.TypeFor[int]()}, reflect.TypeFor[int](), members[:8]) || len(c.errs) != 0 {
		t.Errorf("8 members were rejected: %v", c.errs)
	}
}

func TestCompileUnionErrorsAreAggregated(t *testing.T) {
	t.Parallel()
	type bad struct {
		A Union2[int, *int]           `json:"a"`
		B Union2[string, string]      `json:"b"`
		C Union2[unCat, unNoLit1]     `json:"c" discriminator:"pet_type"`
		D Union2[int, string]         `json:"d" gt:"1"`
		E int                         `json:"e" union_mode:"smart"`
		F Union2[unCreated, unNoMark] `json:"f"`
	}
	_, err := Compile(reflect.TypeFor[bad]())
	if err == nil {
		t.Fatal("no error")
	}
	for _, want := range []string{"nullable", "more than once", "needs field 'pet_type'", "union", "not a union", "discriminator"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not mention %q:\n%v", want, err)
		}
	}
	if n := strings.Count(err.Error(), "\n") + 1; n < 6 {
		t.Errorf("only %d errors were reported:\n%v", n, err)
	}
}

func TestCompileUnionErrorNamesTheField(t *testing.T) {
	t.Parallel()
	type holder struct {
		Pets Union2[unCat, int] `json:"pets" discriminator:"pet_type"`
	}
	_, err := Compile(reflect.TypeFor[holder]())
	var ce *CompileError
	if !errors.As(err, &ce) || ce.Field != "Pets" || ce.GoType != reflect.TypeFor[holder]() {
		t.Errorf("error = %#v, want a CompileError for holder.Pets", err)
	}
}

// ---- CompileField -----------------------------------------------------------

func TestCompileFieldUnion(t *testing.T) {
	t.Parallel()
	type in struct {
		Q    Union2[int, string]   `query:"q"`
		L    Union2[int, string]   `query:"l" union_mode:"left_to_right"`
		Pet  Union2[unCat, unDog]  `body:"" discriminator:"pet_type"`
		Opt  *Union2[unCat, unDog] `body:"opt" discriminator:"pet_type"`
		Evts []unEvent             `body:"evts"`
		Bad  int                   `query:"bad" discriminator:"x"`
		Both Union2[unCat, unDog]  `body:"both" discriminator:"pet_type" union_mode:"smart"`
		Cons Union2[int, string]   `query:"cons" ge:"1"`
		Mark Union2[int, string]   `query:"mark" discriminator:""`
	}
	rt := reflect.TypeFor[in]()
	field := func(name string) (*Field, error) {
		sf, _ := rt.FieldByName(name)
		return CompileField(sf)
	}
	f, err := field("Q")
	if err != nil || f.Type.Kind != KindUnion || f.Source != SourceQuery || f.Name != "q" || !f.Required {
		t.Fatalf("Q = %+v, %v", f, err)
	}
	if f.Type != mustCompile(t, reflect.TypeFor[Union2[int, string]]()) {
		t.Error("an untagged union parameter does not share the canonical node")
	}
	if f, err = field("L"); err != nil || f.Type.UnionMode != UnionLeftToRight {
		t.Fatalf("L = %+v, %v", f, err)
	}
	if f, err = field("Pet"); err != nil || f.Type.Discriminator == nil || f.Type.Discriminator.Name != "pet_type" {
		t.Fatalf("Pet = %+v, %v", f, err)
	}
	if f, err = field("Opt"); err != nil || f.Type.Kind != KindPtr || f.Type.Elem.Discriminator == nil {
		t.Fatalf("Opt = %+v, %v", f, err)
	}
	if f, err = field("Evts"); err != nil || f.Type.Elem.Discriminator == nil {
		t.Fatalf("Evts = %+v, %v", f, err)
	}
	for _, name := range []string{"Bad", "Both", "Cons", "Mark"} {
		if f, err = field(name); err == nil {
			t.Errorf("%s: CompileField succeeded: %+v", name, f)
		}
	}
}
