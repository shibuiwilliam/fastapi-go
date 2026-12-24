package reflectx

import (
	"fmt"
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

// The pb tag (docs/design/grpc.md §9.4, P11-11) is an argument tag like arg: a field with it
// (other than pb:"-") and no source tag is a field of the gRPC request message, so a
// constraint tag on it is not an error, and the plan lists it in ArgFields.
func TestPBTagIsAnArgument(t *testing.T) {
	t.Parallel()
	type in struct {
		ID    int    `pb:"1" ge:"1"`
		Name  string `pb:"2" max_length:"10"`
		Both  int    `arg:"b" pb:"3" ge:"0"`
		Skip  int    `pb:"-"`
		Query string `query:"q" pb:"4"`
	}
	p, err := BuildPlan(reflect.TypeFor[in](), Options{})
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	if len(p.Fields) != 1 || p.Fields[0].GoName != "Query" {
		t.Errorf("Fields = %+v, want only Query (it has a source tag)", p.Fields)
	}
	var got []string
	for _, a := range p.ArgFields {
		got = append(got, a.GoName+"|"+a.Name+"|"+a.PB)
	}
	if want := "ID||1;Name||2;Both|b|3"; strings.Join(got, ";") != want {
		t.Errorf("ArgFields = %v, want %s", got, want)
	}
}

func TestPBTagDoesNotHideOtherMistakes(t *testing.T) {
	t.Parallel()
	type dash struct {
		N int `pb:"-" ge:"1"`
	}
	if _, err := BuildPlan(reflect.TypeFor[dash](), Options{}); err == nil || !strings.Contains(err.Error(), `"ge"`) {
		t.Errorf("pb:\"-\" must not hide the no-source error: %v", err)
	}
	type unexported struct {
		n int `pb:"1" ge:"1"`
	}
	p, err := BuildPlan(reflect.TypeFor[unexported](), Options{})
	if err != nil || len(p.ArgFields) != 0 {
		t.Errorf("unexported: plan %+v, err %v", p, err)
	}
	// An embedded struct with pb is one field of the message, not flattened.
	type emb struct {
		Page `pb:"1"`
	}
	p, err = BuildPlan(reflect.TypeFor[emb](), Options{})
	if err != nil || len(p.Fields) != 0 || len(p.ArgFields) != 1 || p.ArgFields[0].PB != "1" {
		t.Errorf("embedded: plan %+v, err %v", p, err)
	}
}

// The metadata tag (docs/design/grpc.md §9.4, P11-06) is an argument tag too: a gRPC field that
// is read from the metadata of the call. Constraint tags are not an error on it, and the plan
// lists it in ArgFields with HasMD.
func TestMetadataTagIsAnArgument(t *testing.T) {
	t.Parallel()
	type in struct {
		Age  int    `metadata:"x-age" ge:"18"`
		Name string `metadata:"x-name" default:"anon"`
		Hdr  string `header:"x-h" metadata:"x-ignored"` // a source tag wins: it is a header parameter
	}
	p, err := BuildPlan(reflect.TypeFor[in](), Options{})
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}
	if len(p.Fields) != 1 || p.Fields[0].GoName != "Hdr" {
		t.Errorf("Fields = %+v, want only Hdr", p.Fields)
	}
	var got []string
	for _, a := range p.ArgFields {
		got = append(got, a.GoName+"|"+a.MD+"|"+fmt.Sprint(a.HasMD, a.HasPB))
	}
	if want := "Age|x-age|true false;Name|x-name|true false"; strings.Join(got, ";") != want {
		t.Errorf("ArgFields = %v, want %s", got, want)
	}
}
