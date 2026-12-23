package schema

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// A discriminator tag on a field replaces the discriminator marks of the union's
// members (docs/design/union.md §3.3, rules 1 and 2): only a use of the union
// without such a tag has its marks checked. These tests cover each combination of
// a (partly) marked union with the tags and the places a union can be used.

type (
	umCat struct {
		Kind string `json:"kind" enum:"cat" discriminator:""`
		A    int    `json:"a"`
	}
	umDog struct {
		Kind string `json:"kind" enum:"dog" discriminator:""`
	}
	// umPlain has a Literal "kind" field but no mark.
	umPlain struct {
		Kind string `json:"kind" enum:"plain"`
	}
)

func umCompile(t *testing.T, typ reflect.Type) (*Type, error) {
	t.Helper()
	return Compile(typ)
}

func TestUnionMarksAreReplacedByTheFieldTag(t *testing.T) {
	t.Parallel()
	type (
		// (a) a member that is not a struct, marks on the other
		notStructDash struct {
			U Union2[umCat, []umCat] `json:"u" discriminator:"-"`
		}
		notStructDashMode struct {
			U Union2[umCat, []umCat] `json:"u" discriminator:"-" union_mode:"left_to_right"`
		}
		notStructPlain struct {
			U Union2[umCat, []umCat] `json:"u"`
		}
		notStructMode struct {
			U Union2[umCat, []umCat] `json:"u" union_mode:"left_to_right"`
		}
		notStructName struct {
			U Union2[umCat, []umCat] `json:"u" discriminator:"kind"`
		}
		// (b) a member without the mark
		partialName struct {
			U Union2[umCat, umPlain] `json:"u" discriminator:"kind"`
		}
		partialDash struct {
			U Union2[umCat, umPlain] `json:"u" discriminator:"-"`
		}
		partialPlain struct {
			U Union2[umCat, umPlain] `json:"u"`
		}
		partialMode struct {
			U Union2[umCat, umPlain] `json:"u" union_mode:"smart"`
		}
		// a name that the members do not have (marks on the others do not help)
		partialOtherName struct {
			U Union2[umCat, umPlain] `json:"u" discriminator:"type"`
		}
		// containers and pointers
		ptrName struct {
			U *Union2[umCat, umPlain] `json:"u" discriminator:"kind"`
		}
		ptrDash struct {
			U *Union2[umCat, umPlain] `json:"u" discriminator:"-"`
		}
		ptrPlain struct {
			U *Union2[umCat, umPlain] `json:"u"`
		}
		optPlain struct {
			U Opt[Union2[umCat, umPlain]] `json:"u"`
		}
		optDash struct {
			U Opt[Union2[umCat, umPlain]] `json:"u" discriminator:"-"`
		}
		slicePlain struct {
			U []Union2[umCat, umPlain] `json:"u"`
		}
		mapPlain struct {
			U map[string]Union2[umCat, umPlain] `json:"u"`
		}
		arrayPlain struct {
			U [2]Union2[umCat, umPlain] `json:"u"`
		}
		slicePtrPlain struct {
			U []*Union2[umCat, umPlain] `json:"u"`
		}
		sliceDash struct { // a tag cannot reach the elements of a slice
			U []Union2[umCat, umPlain] `json:"u" discriminator:"-"`
		}
		// a consistent marking needs no tag
		goodPlain struct {
			U Union2[umCat, umDog]   `json:"u"`
			L []Union2[umCat, umDog] `json:"l"`
		}
		goodDash struct {
			U Union2[umCat, umDog] `json:"u" discriminator:"-"`
		}
	)
	for _, tc := range []struct {
		name    string
		typ     reflect.Type
		wantErr string // "" for success
	}{
		{"non-struct member, dash", reflect.TypeFor[notStructDash](), ""},
		{"non-struct member, dash and mode", reflect.TypeFor[notStructDashMode](), ""},
		{"non-struct member, no tag", reflect.TypeFor[notStructPlain](), "is not a struct"},
		{"non-struct member, mode only", reflect.TypeFor[notStructMode](), "is not a struct"},
		{"non-struct member, a name", reflect.TypeFor[notStructName](), "is not a valid discriminated union variant"},
		{"partial marks, a name", reflect.TypeFor[partialName](), ""},
		{"partial marks, dash", reflect.TypeFor[partialDash](), ""},
		{"partial marks, no tag", reflect.TypeFor[partialPlain](), "has no discriminator mark"},
		{"partial marks, mode only", reflect.TypeFor[partialMode](), "has no discriminator mark"},
		{"partial marks, a name the members lack", reflect.TypeFor[partialOtherName](), "needs field 'type'"},
		{"pointer, a name", reflect.TypeFor[ptrName](), ""},
		{"pointer, dash", reflect.TypeFor[ptrDash](), ""},
		{"pointer, no tag", reflect.TypeFor[ptrPlain](), "has no discriminator mark"},
		{"Opt, no tag", reflect.TypeFor[optPlain](), "has no discriminator mark"},
		{"Opt, dash", reflect.TypeFor[optDash](), ""},
		{"slice element, no tag", reflect.TypeFor[slicePlain](), "has no discriminator mark"},
		{"map value, no tag", reflect.TypeFor[mapPlain](), "has no discriminator mark"},
		{"array element, no tag", reflect.TypeFor[arrayPlain](), "has no discriminator mark"},
		{"pointer in a slice, no tag", reflect.TypeFor[slicePtrPlain](), "has no discriminator mark"},
		{"slice, dash (cannot reach the elements)", reflect.TypeFor[sliceDash](), "not a union"},
		{"consistent marks, no tag", reflect.TypeFor[goodPlain](), ""},
		{"consistent marks, dash", reflect.TypeFor[goodDash](), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ct, err := umCompile(t, tc.typ)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("Compile: %v", err)
				}
				if ct != mustCompile(t, tc.typ) {
					t.Error("the success is not cached")
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Compile error = %v, want containing %q", err, tc.wantErr)
			}
			var ce *CompileError
			if !errors.As(err, &ce) || ce.Field != "U" {
				t.Errorf("error %#v: want a CompileError of the field U", err)
			}
			// the failure is stable: never cached as a success
			if _, err := Compile(tc.typ); err == nil {
				t.Error("the second Compile succeeded")
			}
		})
	}
}

// The tagged nodes themselves.
func TestUnionMarksTaggedNodes(t *testing.T) {
	t.Parallel()
	type in struct {
		Name Union2[umCat, umPlain]  `json:"name" discriminator:"kind"`
		Dash Union2[umCat, []umCat]  `json:"dash" discriminator:"-" union_mode:"left_to_right"`
		Ptr  *Union2[umCat, umPlain] `json:"ptr" discriminator:"kind"`
	}
	ct := mustCompile(t, reflect.TypeFor[in]())
	d := fieldOf(t, ct, "name").Type.Discriminator
	want := []DiscriminatorChoice{{Value: "cat", Member: 0}, {Value: "plain", Member: 1}}
	if d == nil || d.Name != "kind" || !reflect.DeepEqual(d.Choices, want) {
		t.Errorf("name: Discriminator = %+v, want kind %+v", d, want)
	}
	dash := fieldOf(t, ct, "dash").Type
	if dash.Discriminator != nil || dash.UnionMode != UnionLeftToRight || len(dash.Members) != 2 {
		t.Errorf("dash: %+v", dash)
	}
	if p := fieldOf(t, ct, "ptr").Type; p.Kind != KindPtr || p.Elem.Discriminator == nil {
		t.Errorf("ptr: %+v", p)
	}
	// A union with invalid marks is not shared through the cache: the field that
	// compiled it works, the type used directly is still an error.
	if _, err := Compile(reflect.TypeFor[Union2[umCat, umPlain]]()); err == nil {
		t.Error("Compile of the partly marked union succeeded after a tagged use")
	}
	if _, err := Compile(reflect.TypeFor[[]Union2[umCat, umPlain]]()); err == nil {
		t.Error("Compile of a slice of the partly marked union succeeded after a tagged use")
	}
	if _, err := Compile(reflect.TypeFor[in]()); err != nil {
		t.Errorf("the struct stopped compiling: %v", err)
	}
}

func TestUnionMarksAtTheRoot(t *testing.T) {
	t.Parallel()
	for _, typ := range []reflect.Type{
		reflect.TypeFor[Union2[umCat, umPlain]](),
		reflect.TypeFor[*Union2[umCat, umPlain]](),
		reflect.TypeFor[[]Union2[umCat, umPlain]](),
		reflect.TypeFor[map[string][]Union2[umCat, umPlain]](),
		reflect.TypeFor[Opt[Union2[umCat, []umCat]]](),
	} {
		for i := range 2 { // twice: a failure is not cached as a success
			if _, err := Compile(typ); err == nil || !strings.Contains(err.Error(), "discriminator") {
				t.Errorf("Compile(%v) #%d = %v, want the marks error", typ, i, err)
			}
		}
	}
	if _, err := Compile(reflect.TypeFor[[]Union2[umCat, umDog]]()); err != nil {
		t.Errorf("consistent marks: %v", err)
	}
}

func TestCompileFieldUnionMarks(t *testing.T) {
	t.Parallel()
	type in struct {
		Dash  Union2[umCat, umPlain]   `body:"" discriminator:"-"`
		Name  Union2[umCat, umPlain]   `body:"n" discriminator:"kind"`
		Ptr   *Union2[umCat, umPlain]  `body:"p" discriminator:"-"`
		Plain Union2[umCat, umPlain]   `body:"plain"`
		Mode  Union2[umCat, umPlain]   `body:"mode" union_mode:"left_to_right"`
		List  []Union2[umCat, umPlain] `body:"list"`
		DashM Union2[umCat, umPlain]   `body:"dm" discriminator:"-" union_mode:"left_to_right"`
	}
	rt := reflect.TypeFor[in]()
	for _, tc := range []struct {
		name string
		ok   bool
	}{{"Dash", true}, {"Name", true}, {"Ptr", true}, {"DashM", true}, {"Plain", false}, {"Mode", false}, {"List", false}} {
		sf, _ := rt.FieldByName(tc.name)
		for range 2 {
			f, err := CompileField(sf)
			if tc.ok && (err != nil || f.Type == nil) {
				t.Errorf("%s: %v", tc.name, err)
			}
			if !tc.ok && err == nil {
				t.Errorf("%s: CompileField succeeded", tc.name)
			}
		}
	}
}

// The scenario of a recursive type: the result must not depend on the order in
// which the types are first compiled.
type (
	umRecNode struct {
		C Union2[umRecNode, umRecLeaf] `json:"c" union_mode:"left_to_right"`
	}
	umRecDash struct {
		C Union2[umRecDash, umRecLeaf] `json:"c" discriminator:"-" union_mode:"left_to_right"`
	}
	umRecLeaf struct {
		Kind string `json:"kind" enum:"leaf" discriminator:""`
	}
	umRecList struct {
		Kids []Union2[umRecList, umRecLeaf] `json:"kids" discriminator:"-"`
	}
)

func TestUnionMarksRecursive(t *testing.T) {
	t.Parallel()
	// the leaf first, then the node
	mustCompile(t, reflect.TypeFor[umRecLeaf]())
	for i := range 2 {
		if _, err := Compile(reflect.TypeFor[umRecNode]()); err == nil || !strings.Contains(err.Error(), "has no discriminator mark") {
			t.Errorf("#%d: Compile(umRecNode) = %v, want the marks error", i, err)
		}
	}
	ct := mustCompile(t, reflect.TypeFor[umRecDash]())
	c := fieldOf(t, ct, "c").Type
	if c.Kind != KindUnion || c.UnionMode != UnionLeftToRight || c.Discriminator != nil || c.Members[0] != ct {
		t.Errorf("umRecDash.c = %+v", c)
	}
	// "-" on a slice cannot reach its elements, the elements are checked
	if _, err := Compile(reflect.TypeFor[umRecList]()); err == nil {
		t.Error("Compile(umRecList) succeeded")
	}
}
