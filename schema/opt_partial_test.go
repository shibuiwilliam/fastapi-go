package schema

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// pItem is the FastAPI body-updates model
//
//	class Item(BaseModel):
//	    name: str | None = None
//	    description: str | None = None
//	    price: float | None = None
//	    tax: float = 10.5
//	    tags: list[str] = []
//
// as a Go struct whose members track whether they were set. tax and tags have a
// default, which pydantic does not count as "set".
type pItem struct {
	Name        Opt[string]   `json:"name"`
	Description Opt[string]   `json:"description"`
	Price       Opt[float64]  `json:"price"`
	Tax         Opt[float64]  `json:"tax" default:"10.5"`
	Tags        Opt[[]string] `json:"tags" default:"[]"`
}

type pInner struct {
	A Opt[int]    `json:"a"`
	B Opt[string] `json:"b"`
}

type pOuter struct {
	ID    int                      `json:"id"`
	Inner Opt[pInner]              `json:"inner"`
	Ptr   Opt[*pInner]             `json:"ptr"`
	List  Opt[[]pInner]            `json:"list"`
	Kids  []pInner                 `json:"kids" default:"[]"`
	Map   Opt[map[string]Opt[int]] `json:"map"`
}

func validatePartial[T any](t *testing.T, doc string) T {
	t.Helper()
	got, err := mustAdapter[T](t).ValidateJSON([]byte(doc))
	if err != nil {
		t.Fatalf("%s: %v", doc, err)
	}
	return got
}

func dumpUnset(t *testing.T, v any, opts ...DumpOption) string {
	t.Helper()
	b, err := DumpJSON(v, append([]DumpOption{ExcludeUnset(true)}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestOptDecodeThreeStates(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, doc string
		want      [3]string // name, description, price states
	}{
		{"all absent", `{}`, [3]string{"unset", "unset", "unset"}},
		{"null", `{"name":null,"price":null}`, [3]string{"null", "unset", "null"}},
		{"value", `{"name":"x","description":"","price":0}`, [3]string{"value", "value", "value"}},
		{"mixed", `{"description":null,"price":1.5}`, [3]string{"unset", "null", "value"}},
	}
	state := func(isSet, isNull bool) string {
		switch {
		case !isSet:
			return "unset"
		case isNull:
			return "null"
		}
		return "value"
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := validatePartial[pItem](t, tt.doc)
			states := [3]string{
				state(got.Name.IsSet(), got.Name.IsNull()),
				state(got.Description.IsSet(), got.Description.IsNull()),
				state(got.Price.IsSet(), got.Price.IsNull()),
			}
			if states != tt.want {
				t.Errorf("states = %v, want %v", states, tt.want)
			}
		})
	}
}

// A member with a default is not "set" when the input omits it (pydantic:
// model_fields_set), but it holds the default.
func TestOptDefaultIsNotSet(t *testing.T) {
	t.Parallel()
	got := validatePartial[pItem](t, `{"name":"x"}`)
	if got.Tax.IsSet() || got.Tax.IsNull() {
		t.Errorf("a defaulted Opt is not set: %+v", got.Tax)
	}
	if v, ok := got.Tax.Get(); !ok || v != 10.5 {
		t.Errorf("Tax.Get() = %v, %v; want 10.5, true", v, ok)
	}
	if v, ok := got.Tags.Get(); !ok || v == nil || len(v) != 0 {
		t.Errorf("Tags.Get() = %#v, %v; want an empty list", v, ok)
	}
	if got.Tax.IsZero() {
		t.Error("a defaulted Opt holds a value: IsZero is false")
	}
	if !got.Description.IsZero() {
		t.Error("an unset Opt is zero")
	}
	// the key is present: the default is replaced by the input and the member is set
	got = validatePartial[pItem](t, `{"tax":10.5,"tags":[]}`)
	if !got.Tax.IsSet() || !got.Tags.IsSet() {
		t.Errorf("explicit values are set: %+v", got)
	}
	// tax: float = 10.5 is not float | None: null is an error, where a member
	// without a default accepts it
	_, err := mustAdapter[pItem](t).ValidateJSON([]byte(`{"tax":null,"name":null}`))
	errs := detailsOf(t, err)
	if len(errs) != 1 || errs[0].Type != "float_type" || errs[0].Loc[0] != "tax" || errs[0].Input != nil {
		t.Errorf("errors for a null tax = %v", errs)
	}
}

func TestOptDefaultJSONAndDump(t *testing.T) {
	t.Parallel()
	got := validatePartial[pItem](t, `{"name":"Foo"}`)
	b, err := DumpJSON(got)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"name":"Foo","description":null,"price":null,"tax":10.5,"tags":[]}`
	if string(b) != want {
		t.Errorf("dump = %s, want %s", b, want)
	}
	if s := dumpUnset(t, got); s != `{"name":"Foo"}` {
		t.Errorf("exclude_unset dump = %s, want only the name", s)
	}
	// exclude_unset and exclude_none together: pydantic drops the unset members first
	got = validatePartial[pItem](t, `{"name":"Foo","description":null}`)
	if s := dumpUnset(t, got); s != `{"name":"Foo","description":null}` {
		t.Errorf("exclude_unset keeps a set null: %s", s)
	}
	if s := dumpUnset(t, got, ExcludeNone(true)); s != `{"name":"Foo"}` {
		t.Errorf("exclude_unset + exclude_none = %s", s)
	}
	// exclude_defaults: tax equals its default, description is the null default
	if s, _ := DumpJSON(got, ExcludeDefaults(true)); string(s) != `{"name":"Foo"}` {
		t.Errorf("exclude_defaults = %s", s)
	}
	// encoding/json sees the value of a defaulted Opt
	jb, err := json.Marshal(got)
	if err != nil || string(jb) != `{"name":"Foo","description":null,"price":null,"tax":10.5,"tags":[]}` {
		t.Errorf("json.Marshal = %s, %v", jb, err)
	}
}

func TestOptDecodeShapes(t *testing.T) {
	t.Parallel()
	got := validatePartial[pOuter](t, `{"id":1}`)
	if got.Inner.IsSet() || got.Ptr.IsSet() || got.List.IsSet() || got.Map.IsSet() {
		t.Errorf("absent members are unset: %+v", got)
	}
	got = validatePartial[pOuter](t, `{"id":1,"inner":null,"ptr":null,"list":null,"map":null}`)
	if !got.Inner.IsNull() || !got.Ptr.IsNull() || !got.List.IsNull() || !got.Map.IsNull() {
		t.Errorf("null members are null: %+v", got)
	}
	got = validatePartial[pOuter](t, `{"id":1,"inner":{"a":null},"ptr":{"b":"x"},"list":[{},{"a":1}],"kids":[{"b":null}],"map":{"k":null,"j":2}}`)
	inner, _ := got.Inner.Get()
	if !inner.A.IsNull() || inner.B.IsSet() {
		t.Errorf("nested Opt in Opt[Model] = %+v", inner)
	}
	ptr, ok := got.Ptr.Get()
	if !ok || ptr == nil || ptr.A.IsSet() || !ptr.B.IsSet() {
		t.Errorf("Opt[*Model] = %+v", ptr)
	}
	list, _ := got.List.Get()
	if len(list) != 2 || list[0].A.IsSet() || !list[1].A.IsSet() {
		t.Errorf("Opt[[]Model] = %+v", list)
	}
	if len(got.Kids) != 1 || !got.Kids[0].B.IsNull() || got.Kids[0].A.IsSet() {
		t.Errorf("[]Model = %+v", got.Kids)
	}
	m, _ := got.Map.Get()
	if !m["k"].IsNull() || !m["j"].IsSet() {
		t.Errorf("Opt[map[string]Opt[int]] = %+v", m)
	}
	if s := dumpUnset(t, got); s != `{"id":1,"inner":{"a":null},"ptr":{"b":"x"},"list":[{},{"a":1}],"kids":[{"b":null}],"map":{"j":2,"k":null}}` {
		t.Errorf("exclude_unset dump = %s", s)
	}
}

// A wrong type inside an Opt is reported at the member (pydantic: the 422 of the
// body-updates app), with the input.
func TestOptDecodeErrors(t *testing.T) {
	t.Parallel()
	_, err := mustAdapter[pItem](t).ValidateJSON([]byte(`{"price":"abc","tags":[1],"name":5}`))
	got := detailsOf(t, err)
	var types []string
	for _, e := range got {
		types = append(types, e.Type)
	}
	want := []string{"string_type", "float_parsing", "string_type"}
	// order of the members: name, price, tags
	if !slices.Equal(types, []string{"string_type", "float_parsing", "string_type"}) {
		t.Fatalf("types = %v, want %v; %v", types, want, got)
	}
	if got[1].Loc[0] != "price" || got[2].Loc[0] != "tags" || got[2].Loc[1] != 0 {
		t.Errorf("locs = %v %v", got[1].Loc, got[2].Loc)
	}
}

func TestFieldsSet(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		v    any
		want []string
	}{
		{"none", pItem{}, nil},
		{"two", pItem{Name: Some("x"), Price: Null[float64]()}, []string{"name", "price"}},
		{"pointer", &pItem{Tags: Some([]string{})}, []string{"tags"}},
		{"defaulted", validatePartial[pItem](t, `{"name":"x"}`), []string{"name"}},
		{"nil pointer", (*pItem)(nil), nil},
		{"not a struct", 5, nil},
		{"nil", nil, nil},
		{"nested is not walked", pOuter{Inner: Some(pInner{A: Some(1)})}, []string{"inner"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := FieldsSet(tt.v)
			if !slices.Equal(got, tt.want) {
				t.Errorf("FieldsSet = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestApplyPatch(t *testing.T) {
	t.Parallel()
	stored := validatePartial[pItem](t, `{"name":"Bar","description":"The bartenders","price":62,"tax":20.2}`)
	patch := validatePartial[pItem](t, `{"name":"Barz","description":null}`)
	ApplyPatch(&stored, patch)
	if s, _ := DumpJSON(stored); string(s) != `{"name":"Barz","description":null,"price":62.0,"tax":20.2,"tags":[]}` {
		t.Errorf("patched = %s", s)
	}
	// tax is untouched even though the patch holds the default: it was not set
	if v, _ := stored.Tax.Get(); v != 20.2 {
		t.Errorf("tax = %v, want 20.2", v)
	}
	// the stored member stays "set" after a patch; an unset one becomes set by a patch
	if !stored.Name.IsSet() || !stored.Description.IsNull() {
		t.Errorf("states after patch: %+v", stored)
	}
	// an empty patch changes nothing
	before := stored
	ApplyPatch(&stored, pItem{})
	if !reflect.DeepEqual(before, stored) {
		t.Errorf("empty patch changed %+v into %+v", before, stored)
	}
	// plain members of the destination type are untouched: only Opt members are tracked
	type plain struct {
		ID   int         `json:"id"`
		Name Opt[string] `json:"name"`
	}
	d := plain{ID: 1, Name: Some("a")}
	ApplyPatch(&d, plain{ID: 2, Name: Null[string]()})
	if d.ID != 1 || !d.Name.IsNull() {
		t.Errorf("plain member changed: %+v", d)
	}
}

// Patch works on a different destination type: members are matched by name,
// null clears a pointer, a slice or a scalar to its zero value.
func TestPatchConvert(t *testing.T) {
	t.Parallel()
	type stored struct {
		Name *string  `json:"name"`
		Tags []string `json:"tags"`
		Tax  float64  `json:"tax"`
		Note string   `json:"note"`
	}
	type patch struct {
		Name Opt[string]   `json:"name"`
		Tags Opt[[]string] `json:"tags"`
		Tax  Opt[float64]  `json:"tax"`
		Note Opt[string]   `json:"note"`
		Skip Opt[int]      `json:"skip"`
	}
	n := "old"
	d := stored{Name: &n, Tags: []string{"a"}, Tax: 3, Note: "keep"}
	if err := ApplyPatchFrom(&d, patch{Name: Some("new"), Tags: Null[[]string](), Tax: Null[float64](), Skip: Some(1)}); err != nil {
		t.Fatal(err)
	}
	if d.Name == nil || *d.Name != "new" || d.Tags != nil || d.Tax != 0 || d.Note != "keep" {
		t.Errorf("patched = %+v", d)
	}
	if err := ApplyPatchFrom(&d, patch{Name: Null[string]()}); err != nil || d.Name != nil {
		t.Errorf("null clears a pointer: %+v, %v", d, err)
	}
	// a set member whose destination has another type is an error
	type bad struct{ Name int }
	var b bad
	if err := ApplyPatchFrom(&b, patch{Name: Some("x")}); err == nil {
		t.Error("ApplyPatchFrom into an int member must fail")
	}
	if err := ApplyPatchFrom(d, patch{}); err == nil {
		t.Error("ApplyPatchFrom needs a pointer to a struct")
	}
}

// body-updates: name: str | None = None is anyOf [string, null] with a null
// default, tax: float = 10.5 is a plain number with its default.
func TestOptJSONSchema(t *testing.T) {
	t.Parallel()
	var got struct {
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
	}
	if err := json.Unmarshal([]byte(schemaText(t, compileT[pItem](t), ModeValidation)), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"name":        `{"anyOf":[{"type":"string"},{"type":"null"}],"default":null,"title":"Name"}`,
		"description": `{"anyOf":[{"type":"string"},{"type":"null"}],"default":null,"title":"Description"}`,
		"price":       `{"anyOf":[{"type":"number"},{"type":"null"}],"default":null,"title":"Price"}`,
		"tax":         `{"default":10.5,"title":"Tax","type":"number"}`,
		"tags":        `{"default":[],"items":{"type":"string"},"title":"Tags","type":"array"}`,
	}
	for k, w := range want {
		if string(got.Properties[k]) != w {
			t.Errorf("%s: got %s\nwant %s", k, got.Properties[k], w)
		}
	}
	if len(got.Required) != 0 {
		t.Errorf("required = %v, want none", got.Required)
	}
	// a null default keeps the member nullable
	type nd struct {
		A Opt[int] `json:"a" default:"null"`
	}
	if s := schemaText(t, compileT[nd](t), ModeValidation); !strings.Contains(s, `"anyOf":[{"type":"integer"},{"type":"null"}]`) {
		t.Errorf("an Opt with a null default is nullable: %s", s)
	}
}
