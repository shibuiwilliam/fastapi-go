package reflectx

import (
	"reflect"
	"strings"
	"testing"
)

// The arg tag (docs/design/graphql.md §8.2.6): the argument of a GraphQL resolver or a
// gRPC method. A field that has it and no source tag is not an error even with a
// constraint tag; it is not part of the plan's fields (REST never sets it) and the plan
// lists it in ArgFields so that the caller can reject it where it has no meaning.

func TestArgTagAcceptsConstraintsWithoutASource(t *testing.T) {
	t.Parallel()
	type in struct {
		ID    int    `arg:"id" ge:"1"`
		Name  string `arg:"name" max_length:"10" default:"x"`
		Skip  int    `arg:"skip"`
		Query string `query:"q"`
	}
	p, err := BuildPlan(reflect.TypeFor[in](), Options{})
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	if len(p.Fields) != 1 || p.Fields[0].GoName != "Query" {
		t.Errorf("Fields = %+v, want only Query", p.Fields)
	}
	var got []string
	for _, a := range p.ArgFields {
		got = append(got, a.GoName+"="+a.Name)
	}
	want := "ID=id;Name=name;Skip=skip"
	if strings.Join(got, ";") != want {
		t.Errorf("ArgFields = %v, want %s", got, want)
	}
}

func TestArgTagDoesNotHideOtherMistakes(t *testing.T) {
	t.Parallel()
	type dash struct {
		N int `arg:"-" ge:"1"`
	}
	type none struct {
		N int `ge:"1"`
	}
	type unexported struct {
		n int `arg:"n" ge:"1"`
	}
	for name, typ := range map[string]reflect.Type{
		"dash": reflect.TypeFor[dash](), "none": reflect.TypeFor[none](),
	} {
		if _, err := BuildPlan(typ, Options{}); err == nil || !strings.Contains(err.Error(), `"ge"`) {
			t.Errorf("%s: err = %v, want the no-source error for ge", name, err)
		}
	}
	// An unexported field is never set; it was never an error and is not listed.
	p, err := BuildPlan(reflect.TypeFor[unexported](), Options{})
	if err != nil || len(p.ArgFields) != 0 {
		t.Errorf("unexported: plan %+v, err %v", p, err)
	}
}

func TestArgTagWithASourceIsNotArgOnly(t *testing.T) {
	t.Parallel()
	// REST reads the source tag and ignores arg; GraphQL renames the argument.
	type in struct {
		ID int `path:"item_id" arg:"id" ge:"1"`
		N  int `arg:"-"`
	}
	p, err := BuildPlan(reflect.TypeFor[in](), Options{})
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	if len(p.Fields) != 1 || len(p.ArgFields) != 0 {
		t.Errorf("Fields = %+v, ArgFields = %+v", p.Fields, p.ArgFields)
	}
}

func TestArgTagOnEmbeddedStructIsAnArgument(t *testing.T) {
	t.Parallel()
	type in struct {
		Page `arg:"page"`
	}
	p, err := BuildPlan(reflect.TypeFor[in](), Options{})
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	// GraphQL takes the field as one argument, so it is not flattened.
	if len(p.Fields) != 0 || len(p.ArgFields) != 1 || p.ArgFields[0].Name != "page" {
		t.Errorf("an embedded struct with arg must not be flattened: %+v, %+v", p.Fields, p.ArgFields)
	}
}

// Page is embedded by TestArgTagOnEmbeddedStructIsAnArgument.
type Page struct {
	Skip int `query:"skip"`
}
