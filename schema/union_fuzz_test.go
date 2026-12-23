package schema

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// fzUnionPool is the building blocks of FuzzCompileUnion: scalars, containers,
// structs, valid and invalid unions (every kind of definition error).
var fzUnionPool = []reflect.Type{
	reflect.TypeFor[int](), reflect.TypeFor[string](), reflect.TypeFor[bool](), reflect.TypeFor[float64](),
	reflect.TypeFor[any](), reflect.TypeFor[json.RawMessage](), reflect.TypeFor[chan int](),
	reflect.TypeFor[unCat](), reflect.TypeFor[unDog](), reflect.TypeFor[unV1](), reflect.TypeFor[unV2](),
	reflect.TypeFor[unCreated](), reflect.TypeFor[unDeleted](), reflect.TypeFor[unNoMark](), reflect.TypeFor[unNoLit1](),
	reflect.TypeFor[unSameCat](), reflect.TypeFor[unTwoMarks](), reflect.TypeFor[unMarkOnUnion](), reflect.TypeFor[unLeaf](),
	reflect.TypeFor[unTree](), reflect.TypeFor[unOwner](), reflect.TypeFor[unEvents](), reflect.TypeFor[color](),
	reflect.TypeFor[Union2[int, string]](), reflect.TypeFor[Union2[unCat, unDog]](), reflect.TypeFor[unEvent](),
	reflect.TypeFor[Union3[int, string, []int]](), reflect.TypeFor[Union2[int, *int]](), reflect.TypeFor[Union2[int, int]](),
	reflect.TypeFor[Union2[Union2[int, string], bool]](), reflect.TypeFor[Union2[unCreated, unNoMark]](),
	reflect.TypeFor[Union8[int, string, bool, float64, []int, map[string]int, unCat, unDog]](),
	reflect.TypeFor[Union2[umCat, umPlain]](), reflect.TypeFor[Union2[umCat, []umCat]](), reflect.TypeFor[Union2[umCat, umDog]](),
	reflect.TypeFor[umRecNode](), reflect.TypeFor[umRecDash](),
	reflect.TypeFor[unDefined](), reflect.TypeFor[Opt[Union2[int, string]]](), reflect.TypeFor[*Union2[unCat, unDog]](),
}

// fzUnionTags are the tags a field of the fuzzed struct may carry.
var fzUnionTags = []reflect.StructTag{
	``, `json:"f"`, `json:"f" discriminator:"pet_type"`, `json:"f" discriminator:"type"`, `json:"f" discriminator:"kind"`, `json:"f" discriminator:"version"`,
	`json:"f" discriminator:"-"`, `json:"f" discriminator:""`, `json:"f" union_mode:"left_to_right"`,
	`json:"f" union_mode:"smart"`, `json:"f" discriminator:"-" union_mode:"left_to_right"`,
	`json:"f" discriminator:"pet_type" union_mode:"smart"`, `json:"f" gt:"1"`, `json:"f" enum:"a,b"`,
	`json:"f" default:"1"`, `json:"f" max_length:"3" discriminator:"x"`,
	`json:"f" enum:"a" discriminator:""`, `json:"f" enum:"1" discriminator:""`,
}

// fzTag gives the field its own json name, so that two fields do not collide.
func fzTag(tag reflect.StructTag, name string) reflect.StructTag {
	return reflect.StructTag(strings.Replace(string(tag), `"f"`, `"`+name+`"`, 1))
}

// fzWrap applies the wrapper selected by sel to t.
func fzWrap(t reflect.Type, sel byte) reflect.Type {
	switch sel % 7 {
	case 1:
		return reflect.PointerTo(t)
	case 2:
		return reflect.SliceOf(t)
	case 3:
		return reflect.MapOf(reflect.TypeFor[string](), t)
	case 4:
		return reflect.ArrayOf(2, t)
	case 5:
		return reflect.PointerTo(reflect.SliceOf(t))
	}
	return t
}

// FuzzCompileUnion compiles random compositions of the pool types as the field of
// a struct, with random tags, and as a root type. Compile must report a definition
// error as an error, never panic, and be repeatable (an error is not cached as a
// success, a success is cached).
func FuzzCompileUnion(f *testing.F) {
	f.Add(byte(0), byte(0), byte(0), byte(0))
	f.Add(byte(23), byte(1), byte(2), byte(2))
	f.Add(byte(25), byte(5), byte(6), byte(0))
	f.Add(byte(31), byte(2), byte(3), byte(1))
	f.Add(byte(33), byte(9), byte(0), byte(3))
	f.Fuzz(func(t *testing.T, a, b, tag, w byte) {
		ta := fzWrap(fzUnionPool[int(a)%len(fzUnionPool)], w)
		tb := fzWrap(fzUnionPool[int(b)%len(fzUnionPool)], w>>3)
		st := reflect.StructOf([]reflect.StructField{
			{Name: "A", Type: ta, Tag: fzTag(fzUnionTags[int(tag)%len(fzUnionTags)], "fa")},
			{Name: "B", Type: tb, Tag: fzTag(fzUnionTags[int(tag>>4)%len(fzUnionTags)], "fb")},
		})
		for _, typ := range []reflect.Type{ta, st} {
			ct1, err1 := Compile(typ)
			ct2, err2 := Compile(typ)
			if (err1 == nil) != (err2 == nil) {
				t.Fatalf("Compile(%v) is not repeatable: %v / %v", typ, err1, err2)
			}
			if err1 != nil {
				if ct1 != nil {
					t.Fatalf("Compile(%v) returned a node with the error %v", typ, err1)
				}
				continue
			}
			if ct1 != ct2 {
				t.Fatalf("Compile(%v) returned two nodes", typ)
			}
			checkUnionNode(t, ct1, map[*Type]bool{})
		}
		for i := range st.NumField() {
			// CompileField must not panic either (the tags are reused as parameter tags).
			_, _ = CompileField(st.Field(i))
		}
	})
}

// checkUnionNode verifies the invariants of every union node reachable from n.
func checkUnionNode(t *testing.T, n *Type, seen map[*Type]bool) {
	t.Helper()
	if n == nil || seen[n] {
		return
	}
	seen[n] = true
	if n.Kind == KindUnion {
		if len(n.Members) < 2 || len(n.Members) > maxUnionMembers {
			t.Fatalf("%v has %d members", n.GoType, len(n.Members))
		}
		for _, m := range n.Members {
			switch m.Kind {
			case KindUnion, KindPtr, KindOpt, KindAny:
				t.Fatalf("%v has a %v member", n.GoType, m.Kind)
			}
			if m.Constraints != nil {
				t.Fatalf("%v has a member with constraints", n.GoType)
			}
		}
		if d := n.Discriminator; d != nil {
			if n.UnionMode != UnionSmart {
				t.Fatalf("%v: a tagged union has a mode", n.GoType)
			}
			if len(d.Choices) == 0 {
				t.Fatalf("%v: a discriminator without choices", n.GoType)
			}
			for _, c := range d.Choices {
				if c.Member < 0 || c.Member >= len(n.Members) {
					t.Fatalf("%v: choice %v has member %d", n.GoType, c.Value, c.Member)
				}
				switch c.Value.(type) {
				case string, int64:
				default:
					t.Fatalf("%v: choice value %T", n.GoType, c.Value)
				}
			}
		}
	} else if n.Discriminator != nil || n.Members != nil {
		t.Fatalf("%v (%v) has union fields", n.GoType, n.Kind)
	}
	for _, c := range []*Type{n.Elem, n.Key} {
		checkUnionNode(t, c, seen)
	}
	for _, m := range n.Members {
		checkUnionNode(t, m, seen)
	}
	for _, f := range n.Fields {
		checkUnionNode(t, f.Type, seen)
	}
}
