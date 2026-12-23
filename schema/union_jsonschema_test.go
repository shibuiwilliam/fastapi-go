package schema

import (
	"reflect"
	"strings"
	"testing"
)

// The JSON Schema of unions beyond the pydantic golden (union_golden_test.go).

type ujDog struct {
	PetType string `json:"pet_type" enum:"dog"`
	Barks   int    `json:"barks"`
}

// ujUnionWithCat is the tagged union of a model called ujCat and a dog.
func ujUnionWithCat() reflect.Type {
	type ujCat struct {
		PetType string `json:"pet_type" enum:"cat"`
		Meows   int    `json:"meows"`
	}
	return reflect.TypeFor[Union2[ujCat, ujDog]]()
}

// ujOtherCat is another model called ujCat, with another schema.
func ujOtherCat() reflect.Type {
	type ujCat struct {
		Lives int `json:"lives"`
	}
	return reflect.TypeFor[ujCat]()
}

// TestUnionJSONSchemaMappingFollowsRenamedDefinitions: two models with the same
// name and different schemas get qualified definition names, and the values of a
// discriminator's mapping (strings, not "$ref" objects) are renamed with them.
func TestUnionJSONSchemaMappingFollowsRenamedDefinitions(t *testing.T) {
	t.Parallel()
	root := reflect.StructOf([]reflect.StructField{
		{Name: "Pet", Type: ujUnionWithCat(), Tag: `json:"pet" discriminator:"pet_type"`},
		{Name: "Other", Type: ujOtherCat(), Tag: `json:"other"`},
	})
	ct := mustCompile(t, root)
	s, err := JSONSchema(ct, ModeValidation)
	if err != nil {
		t.Fatal(err)
	}
	pet, _ := s.Get("properties")
	petSchema, _ := pet.(*Object).Get("pet")
	disc, _ := petSchema.(*Object).Get("discriminator")
	mapping, _ := disc.(*Object).Get("mapping")
	oneOf, _ := petSchema.(*Object).Get("oneOf")
	refs := map[string]bool{}
	for _, m := range oneOf.([]any) {
		r, _ := getString(m.(*Object), "$ref")
		refs[r] = true
	}
	defs, _ := s.Get("$defs")
	for tag, ref := range mapping.(*Object).All() {
		r := ref.(string)
		if !refs[r] {
			t.Errorf("mapping[%s] = %s is not one of the oneOf references %v", tag, r, refs)
		}
		name := strings.TrimPrefix(r, "#/$defs/")
		if _, ok := defs.(*Object).Get(name); !ok {
			t.Errorf("mapping[%s] = %s names no definition in %s", tag, r, jsonText(t, defs))
		}
	}
	if cat, _ := mapping.(*Object).Get("cat"); !strings.Contains(cat.(string), "__") {
		t.Errorf("the two ujCat models should be told apart by a qualified name, got %v", cat)
	}
}

// TestUnionJSONSchemaOptionalFormat: json_schema_extra={"format": ...} on an Optional
// field is a sibling of anyOf (pydantic 2.14.4 puts it there: the diff that
// compat/cases/extra-data-types/001 once recorded as a Go bug was the
// `*string` + `format:"time"` stand-in for `time | None`, which is a different
// schema); `Optional[time]` itself has the format inside the first member.
func TestUnionJSONSchemaOptionalFormat(t *testing.T) {
	t.Parallel()
	type m struct {
		A *string    `json:"a" format:"time"`
		B *TimeOfDay `json:"b"`
		C *string    `json:"c" title:"T" description:"d" format:"password"`
		D string     `json:"d" default:"x" format:"password"`
	}
	ct := mustCompile(t, reflect.TypeFor[m]())
	s, err := JSONSchema(ct, ModeValidation)
	if err != nil {
		t.Fatal(err)
	}
	props, _ := s.Get("properties")
	// pydantic 2.14.4, M.model_json_schema()["properties"] of the same model
	want := map[string]string{
		"a": `{"anyOf":[{"type":"string"},{"type":"null"}],"default":null,"format":"time","title":"A"}`,
		"b": `{"anyOf":[{"format":"time","type":"string"},{"type":"null"}],"default":null,"title":"B"}`,
		"c": `{"anyOf":[{"type":"string"},{"type":"null"}],"default":null,"description":"d","format":"password","title":"T"}`,
		"d": `{"default":"x","format":"password","title":"D","type":"string"}`,
	}
	for name, w := range want {
		v, _ := props.(*Object).Get(name)
		if got := jsonText(t, sortSchema(v, "")); got != w {
			t.Errorf("%s:\n got %s\nwant %s", name, got, w)
		}
	}
}
