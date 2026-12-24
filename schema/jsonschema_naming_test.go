package schema

import (
	"encoding/json"
	"path"
	"reflect"
	"slices"
	"strings"
	"testing"

	jsfixa "github.com/shibuiwilliam/fastapi-go/schema/internal/jsfix/a"
	jsfixb "github.com/shibuiwilliam/fastapi-go/schema/internal/jsfix/b"
)

// The tests in this file confirm the naming rules of docs/design/schema-naming.md
// (P1-14) at the level of the generator: the keys the definitions end up with and
// their titles, not only the strings DefaultNamer returns (TestDefaultNamer). The
// pydantic side of most rules is in the golden files (jsonschema_golden_test.go,
// union_golden_test.go); the cases without a golden were measured with pydantic
// 2.14.4 and are listed in the design document's appendix A.

type nmInput struct {
	typ  *Type
	mode Mode
}

type nmResult struct {
	refs   []string          // the definition each root refers to; "" for an inline root
	keys   []string          // the keys of the definitions, in output order
	titles map[string]string // the title of each definition that has one
	defs   string            // the definitions as JSON text
}

// nmGenerate runs one SchemaGenerator over the inputs, as the OpenAPI generator does
// for a whole application.
func nmGenerate(t *testing.T, opts []SchemaOption, in ...nmInput) nmResult {
	t.Helper()
	g := NewSchemaGenerator(opts...)
	roots := make([]*Object, 0, len(in))
	for _, x := range in {
		r, err := g.Add(x.typ, x.mode)
		if err != nil {
			t.Fatal(err)
		}
		roots = append(roots, r)
	}
	defs, err := g.Definitions()
	if err != nil {
		t.Fatal(err)
	}
	res := nmResult{titles: map[string]string{}, defs: jsonText(t, defs)}
	for k, v := range defs.All() {
		res.keys = append(res.keys, k)
		if s, ok := getString(v.(*Object), "title"); ok {
			res.titles[k] = s
		}
	}
	for _, r := range roots {
		ref, _ := getString(r, "$ref")
		res.refs = append(res.refs, strings.TrimPrefix(ref, "#/$defs/"))
	}
	return res
}

func nmOne(t *testing.T, typ *Type) nmResult {
	t.Helper()
	return nmGenerate(t, nil, nmInput{typ, ModeValidation})
}

// qualKey is the key of a definition that had to be qualified: the normalised import
// path, "__", the name.
func qualKey(pkgPath, name string) string { return normalizeDefName(pkgPath + "." + name) }

var schemaTestPkg = reflect.TypeFor[JsInner]().PkgPath()

type nmItemPage = JsPage[JsInner] // an alias is the instantiation itself

type NmItemPageDefined JsPage[JsInner] // a defined type is a type of its own

type NmTags []string

type NmLabel string

type NmTree map[string]NmTree

type NmBase struct {
	_    struct{} `title:"NmBaseTitle"`
	ID   int      `json:"id"`
	Note string   `json:"note"`
}

type NmDerived struct {
	NmBase
	Name string `json:"name"`
}

type NmShadow struct {
	*NmBase
	ID string `json:"id"` // hides NmBase.ID
}

type NmTagged struct {
	NmBase `json:"base"` // a member, not an embedding
	Name   string        `json:"name"`
}

type NmRenamed struct {
	_ struct{} `title:"Other"`
	X int      `json:"x"`
}

type NmTreeUser struct {
	A NmTree `json:"a"`
	B NmTree `json:"b" min_length:"1"`
}

// Rule 3.2 / 3.4: a model is named after its Go type; an instantiated generic after
// its type and the Python spelling of its type arguments.
func TestNamingOfNamedAndGenericTypes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		typ        *Type
		key, title string
	}{
		{compileT[JsInner](t), "JsInner", "JsInner"},
		{compileT[JsColor](t), "JsColor", "JsColor"},
		{compileT[JsPage[JsInner]](t), "JsPage_JsInner_", "JsPage[JsInner]"},
		{compileT[JsPair[string, JsInner]](t), "JsPair_str_JsInner_", "JsPair[str, JsInner]"},
		{compileT[JsPage[JsPage[int]]](t), "JsPage_JsPage_int__", "JsPage[JsPage[int]]"},
		{compileT[JsPage[*JsInner]](t), "JsPage_Union_JsInner__NoneType__", "JsPage[Union[JsInner, NoneType]]"},
		{compileT[JsPage[map[string][]int64]](t), "JsPage_dict_str__list_int___", "JsPage[dict[str, list[int]]]"},
		{compileT[JsPage[Union2[int, string]]](t), "JsPage_Union_int__str__", "JsPage[Union[int, str]]"},
		// pydantic: Page[tuple[int, ...]] is Page_tuple_int__________ ("." becomes "__")
		{compileT[JsPage[[20]int]](t), "JsPage_tuple_int__________", "JsPage[tuple[int, ...]]"},
		{compileT[nmItemPage](t), "JsPage_JsInner_", "JsPage[JsInner]"},
		{compileT[NmItemPageDefined](t), "NmItemPageDefined", "NmItemPageDefined"},
	}
	for _, tt := range tests {
		t.Run(tt.key, func(t *testing.T) {
			t.Parallel()
			r := nmOne(t, tt.typ)
			if r.refs[0] != tt.key {
				t.Fatalf("key = %q, want %q (definitions %v)", r.refs[0], tt.key, r.keys)
			}
			if got := r.titles[tt.key]; got != tt.title {
				t.Errorf("title = %q, want %q", got, tt.title)
			}
		})
	}
}

// Rule 3.1 / 3.5: only named structs, enums and named containers that contain
// themselves are definitions. An unnamed struct, a named slice, map or scalar is
// described in place.
func TestNamingWhatIsADefinition(t *testing.T) {
	t.Parallel()
	type withUnnamed struct {
		C struct {
			Q int `json:"q"`
		} `json:"c"`
		T NmTags  `json:"t"`
		L NmLabel `json:"l"`
	}
	r := nmOne(t, compileT[withUnnamed](t))
	if !slices.Equal(r.keys, []string{"withUnnamed"}) {
		t.Errorf("definitions %v, want only the outer model", r.keys)
	}
	if !strings.Contains(r.defs, `"c":{"properties":{"q":{"title":"Q","type":"integer"}},"required":["q"],"title":"C","type":"object"}`) {
		t.Errorf("an unnamed struct is in place, titled by its field: %s", r.defs)
	}
	for _, typ := range []*Type{compileT[NmTags](t), compileT[NmLabel](t), compileT[struct {
		A int `json:"a"`
	}](t)} {
		if r := nmOne(t, typ); r.refs[0] != "" || len(r.keys) != 0 {
			t.Errorf("%v: refs %v, definitions %v; want an inline schema", typ.GoType, r.refs, r.keys)
		}
	}
	// a named container that contains itself: a definition without a title (pydantic: a
	// recursive type alias)
	r = nmOne(t, compileT[NmTree](t))
	if r.refs[0] != "NmTree" {
		t.Fatalf("refs %v", r.refs)
	}
	if _, ok := r.titles["NmTree"]; ok {
		t.Errorf("the definition of a recursive container has no title: %s", r.defs)
	}
}

// Rule 3.6: an embedded struct is flattened into the model (pydantic: a base class);
// it becomes a definition only if it is used as a member somewhere. The blank-field
// settings of the embedded struct are inherited (pydantic: model_config of a base),
// and a field of the outer struct hides a promoted one with the same name.
func TestNamingEmbeddedStructs(t *testing.T) {
	t.Parallel()
	r := nmGenerate(t, nil,
		nmInput{compileT[NmDerived](t), ModeValidation},
		nmInput{compileT[NmShadow](t), ModeValidation},
		nmInput{compileT[NmTagged](t), ModeValidation},
	)
	if !slices.Equal(r.refs, []string{"NmDerived", "NmShadow", "NmTagged"}) {
		t.Errorf("refs %v", r.refs)
	}
	want := []string{"NmBase", "NmDerived", "NmShadow", "NmTagged"} // NmBase only for NmTagged
	if !slices.Equal(r.keys, want) {
		t.Errorf("definitions %v, want %v", r.keys, want)
	}
	for k, title := range map[string]string{
		"NmDerived": "NmBaseTitle", // inherited through the embedding
		"NmShadow":  "NmBaseTitle", // also through an embedded pointer
		"NmTagged":  "NmTagged",    // a tagged embedded struct is a member: nothing is inherited
		"NmBase":    "NmBaseTitle",
	} {
		if r.titles[k] != title {
			t.Errorf("title of %s = %q, want %q", k, r.titles[k], title)
		}
	}
	if !strings.Contains(r.defs, `"NmDerived":{"properties":{"id":{"title":"Id","type":"integer"},"note":{"title":"Note","type":"string"},"name":{"title":"Name","type":"string"}}`) {
		t.Errorf("NmDerived has the promoted fields first: %s", r.defs)
	}
	// (The position of the outer id is not pinned here: Go puts it where the outer
	// field is, pydantic keeps the base field's position; see the design document §7.)
	var defs map[string]struct {
		Properties map[string]struct {
			Type string `json:"type"`
		} `json:"properties"`
	}
	if err := json.Unmarshal([]byte(r.defs), &defs); err != nil {
		t.Fatal(err)
	}
	if p := defs["NmShadow"].Properties; len(p) != 2 || p["id"].Type != "string" || p["note"].Type != "string" {
		t.Errorf("the outer id hides the promoted one: %+v", p)
	}
	if !strings.Contains(r.defs, `"base":{"$ref":"#/$defs/NmBase"}`) {
		t.Errorf("a tagged embedded struct is a reference: %s", r.defs)
	}
}

// Rule 3.7: the title tag of the model (or a JSONSchemaExtender's title) changes the
// title only; the key is the type's name.
func TestNamingTitleDoesNotRename(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		typ        *Type
		key, title string
	}{
		{compileT[NmRenamed](t), "NmRenamed", "Other"},
		{compileT[JsExtended](t), "JsExtended", "Overridden"},
	} {
		r := nmOne(t, tt.typ)
		if r.refs[0] != tt.key || r.titles[tt.key] != tt.title {
			t.Errorf("%v: key %q title %q, want %q %q", tt.typ.GoType, r.refs[0], r.titles[r.refs[0]], tt.key, tt.title)
		}
	}
}

// Rule 4: a short name stands for one schema only. Types of different packages that
// share a name keep it when their schemas are equal (one definition) and are both
// qualified with their import path when they differ.
func TestNamingSameNameInTwoPackages(t *testing.T) {
	t.Parallel()
	a, b := compileT[jsfixa.Item](t), compileT[jsfixb.Item](t)
	pa, pb := reflect.TypeFor[jsfixa.Item]().PkgPath(), reflect.TypeFor[jsfixb.Item]().PkgPath()

	if r := nmOne(t, a); r.refs[0] != "Item" {
		t.Errorf("alone: %v", r.refs)
	}

	r := nmGenerate(t, nil, nmInput{a, ModeValidation}, nmInput{b, ModeValidation})
	if want := []string{qualKey(pa, "Item"), qualKey(pb, "Item")}; !slices.Equal(r.refs, want) {
		t.Errorf("different schemas: refs %v, want %v", r.refs, want)
	}
	for _, k := range r.keys {
		if r.titles[k] != "Item" {
			t.Errorf("a qualified definition keeps the plain title: %s = %q", k, r.titles[k])
		}
	}

	type Item struct { // the schema of jsfixa.Item, in another package
		X int `json:"x"`
	}
	r = nmGenerate(t, nil, nmInput{a, ModeValidation}, nmInput{compileT[Item](t), ModeValidation})
	if !slices.Equal(r.refs, []string{"Item", "Item"}) || len(r.keys) != 1 {
		t.Errorf("equal schemas share the name: refs %v, definitions %v", r.refs, r.keys)
	}

	// The candidate with the mode comes before the qualified name, so two types that
	// share a name and are used in one mode each are told apart by the mode, and a type
	// used in both modes can get two names for one schema (pydantic: Item-Input and
	// Item-Output; moda__Item, modb__Item and Item-Output).
	r = nmGenerate(t, nil, nmInput{a, ModeValidation}, nmInput{b, ModeSerialization})
	if !slices.Equal(r.refs, []string{"Item-Input", "Item-Output"}) {
		t.Errorf("one mode each: refs %v", r.refs)
	}
	r = nmGenerate(t, nil, nmInput{a, ModeValidation}, nmInput{b, ModeValidation}, nmInput{b, ModeSerialization})
	if want := []string{qualKey(pa, "Item"), qualKey(pb, "Item"), "Item-Output"}; !slices.Equal(r.refs, want) {
		t.Errorf("b in both modes: refs %v, want %v", r.refs, want)
	}

	// generic types whose arguments differ only in their package: the arguments are
	// qualified too (an intended difference from pydantic, which numbers them)
	pa2 := compileT[JsPage[jsfixa.Item]](t)
	pb2 := compileT[JsPage[jsfixb.Item]](t)
	r = nmGenerate(t, nil, nmInput{pa2, ModeValidation}, nmInput{pb2, ModeValidation})
	want := []string{
		normalizeDefName(schemaTestPkg + ".JsPage[" + pa + ".Item]"),
		normalizeDefName(schemaTestPkg + ".JsPage[" + pb + ".Item]"),
	}
	if !slices.Equal(r.refs, want) {
		t.Errorf("generic: refs %v, want %v", r.refs, want)
	}
	if r.titles[want[0]] != "JsPage[Item]" {
		t.Errorf("generic title %q", r.titles[want[0]])
	}

	// DefaultNamer.Package shortens the package part
	r = nmGenerate(t, []SchemaOption{WithNamer(DefaultNamer{Package: path.Base})}, nmInput{a, ModeValidation}, nmInput{b, ModeValidation})
	if !slices.Equal(r.refs, []string{"a__Item", "b__Item"}) {
		t.Errorf("with Package: refs %v", r.refs)
	}
}

// Rule 4 (last resort): types with one qualified name (here two function-local types
// of one package) are numbered in the order the generator first meets them.
func TestNamingOccurrenceFollowsFirstUse(t *testing.T) {
	t.Parallel()
	type Dup struct {
		A int `json:"a"`
	}
	first := compileT[Dup](t)
	var second *Type
	func() {
		type Dup struct {
			B string `json:"b"`
		}
		second = compileT[Dup](t)
	}()
	k1, k2 := qualKey(schemaTestPkg, "Dup__1"), qualKey(schemaTestPkg, "Dup__2")
	r := nmGenerate(t, nil, nmInput{first, ModeValidation}, nmInput{second, ModeValidation})
	if !slices.Equal(r.refs, []string{k1, k2}) {
		t.Errorf("first, second: %v", r.refs)
	}
	r = nmGenerate(t, nil, nmInput{second, ModeValidation}, nmInput{first, ModeValidation})
	if !slices.Equal(r.refs, []string{k1, k2}) {
		t.Errorf("second, first: %v (the one met first is __1)", r.refs)
	}
}

// A field constraint on a named recursive container makes a second definition of the
// same type; the two share every name but the numbered one, as pydantic's
// Annotated[Tree, Field(min_length=1)] does (__main____Tree__1, __main____Tree__2).
func TestNamingConstrainedRecursiveContainer(t *testing.T) {
	t.Parallel()
	r := nmOne(t, compileT[NmTreeUser](t))
	want := []string{"NmTreeUser", qualKey(schemaTestPkg, "NmTree__1"), qualKey(schemaTestPkg, "NmTree__2")}
	got := slices.Clone(r.keys)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("definitions %v, want %v", r.keys, want)
	}
	if !strings.Contains(r.defs, `"a":{"$ref":"#/$defs/`+qualKey(schemaTestPkg, "NmTree__1")+`"}`) {
		t.Errorf("the plain use is met first: %s", r.defs)
	}
}

// Rule 5: the names depend on the set of inputs and their schemas, not on the order
// they are added (the numbered names aside), and the same inputs give the same bytes.
func TestNamingIsDeterministic(t *testing.T) {
	t.Parallel()
	in := []nmInput{
		{compileT[JsHolder](t), ModeValidation},
		{compileT[JsHolder](t), ModeSerialization},
		{compileT[jsfixa.Item](t), ModeValidation},
		{compileT[jsfixb.Item](t), ModeValidation},
		{compileT[jsfixb.Item](t), ModeSerialization},
		{compileT[JsPage[JsInner]](t), ModeSerialization},
		{compileT[JsColor](t), ModeValidation},
	}
	pa, pb := reflect.TypeFor[jsfixa.Item]().PkgPath(), reflect.TypeFor[jsfixb.Item]().PkgPath()
	wantRefs := []string{"JsHolder-Input", "JsHolder-Output", qualKey(pa, "Item"), qualKey(pb, "Item"), "Item-Output", "JsPage_JsInner_", "JsColor"}
	base := nmGenerate(t, nil, in...)
	if !slices.Equal(base.refs, wantRefs) {
		t.Fatalf("refs %v, want %v", base.refs, wantRefs)
	}
	for _, k := range []string{"JsModalModel-Input", "JsModalModel-Output", "JsInner"} {
		if !slices.Contains(base.keys, k) {
			t.Errorf("no definition %s in %v", k, base.keys)
		}
	}
	if !slices.IsSorted(base.keys) {
		t.Errorf("the definitions are not sorted: %v", base.keys)
	}
	n := len(in)
	for rot := range n {
		for _, rev := range []bool{false, true} {
			order := make([]int, n)
			for i := range order {
				order[i] = (i + rot) % n
			}
			if rev {
				slices.Reverse(order)
			}
			perm := make([]nmInput, n)
			for i, j := range order {
				perm[i] = in[j]
			}
			r := nmGenerate(t, nil, perm...)
			for i, j := range order {
				if r.refs[i] != base.refs[j] {
					t.Errorf("order %v: input %d is %q, want %q", order, j, r.refs[i], base.refs[j])
				}
			}
			if r.defs != base.defs {
				t.Errorf("order %v: the definitions differ\n got: %s\nwant: %s", order, r.defs, base.defs)
			}
		}
	}
}
