package model

import (
	"reflect"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/schema"
)

func TestParseGQLTag(t *testing.T) {
	t.Parallel()
	tests := []struct {
		tag     string
		want    gqlTag
		wantErr string
	}{
		{"", gqlTag{}, ""},
		{"-", gqlTag{skip: true}, ""},
		{"fullName", gqlTag{name: "fullName"}, ""},
		{",deprecated=Use b", gqlTag{deprecated: strPtr("Use b")}, ""},
		{"x,deprecated=Use b, or c", gqlTag{name: "x", deprecated: strPtr("Use b, or c")}, ""},
		{",deprecated", gqlTag{deprecated: strPtr("")}, ""},
		{",union=Animal", gqlTag{union: "Animal"}, ""},
		{",union=Animal,deprecated=old", gqlTag{union: "Animal", deprecated: strPtr("old")}, ""},
		{",bogus", gqlTag{}, "unknown option"},
	}
	for _, tt := range tests {
		got, err := parseGQLTag(tt.tag)
		if tt.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("parseGQLTag(%q) error = %v, want %q", tt.tag, err, tt.wantErr)
			}
			continue
		}
		if err != nil || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("parseGQLTag(%q) = %+v, %v; want %+v", tt.tag, got, err, tt.want)
		}
	}
}

type tTextOnly struct{ s string }

func (s *tTextOnly) UnmarshalText(b []byte) error { s.s = string(b); return nil }

type tPet struct {
	A Union2AB `json:"a" graphql:",union=Animal"`
	B Union2AB `json:"b"`
	C Union2AB `json:"c" graphql:",union=Animal"`
}

func TestCustomScalarWithoutMarshalCannotBeReturned(t *testing.T) {
	t.Parallel()
	b := NewBuilder(cfg())
	b.Root(OpQuery, "f", typeOf[tTextOnly](), nil, FieldMeta{})
	if _, err := b.Build(); err == nil || !strings.Contains(err.Error(), "MarshalText") {
		t.Errorf("err = %v", err)
	}
	// ... but it can be an argument.
	b = NewBuilder(cfg())
	b.Root(OpQuery, "f", typeOf[int](), []ArgSpec{{Name: "a", Type: typeOf[tTextOnly]()}}, FieldMeta{})
	s := mustBuild(t, b)
	if !strings.Contains(s.SDL, "f(a: tTextOnly!): Int!") {
		t.Errorf("SDL:\n%s", s.SDL)
	}
}

func TestEnumNamesErrors(t *testing.T) {
	t.Parallel()
	b := NewBuilder(cfg())
	b.Root(OpQuery, "f", typeOf[tBadNameEnum](), nil, FieldMeta{})
	if _, err := b.Build(); err == nil || !strings.Contains(err.Error(), "GraphQLEnumNames") {
		t.Errorf("err = %v", err)
	}
	b = NewBuilder(cfg())
	b.Root(OpQuery, "f", typeOf[tShortNamesEnum](), nil, FieldMeta{})
	if _, err := b.Build(); err == nil || !strings.Contains(err.Error(), "2 names for 3 values") {
		t.Errorf("err = %v", err)
	}
}

type tBadNameEnum string

func (tBadNameEnum) EnumValues() []any { return []any{"not-a-name", "true"} }

type tShortNamesEnum int

func (tShortNamesEnum) EnumValues() []any          { return []any{1, 2, 3} }
func (tShortNamesEnum) GraphQLEnumNames() []string { return []string{"A", "B"} }

func TestInputObjectDefaultsUseGraphQLNames(t *testing.T) {
	t.Parallel()
	type inner struct {
		FirstName string `json:"first_name"`
		Age       int    `json:"age"`
	}
	b := NewBuilder(cfg())
	b.Root(OpQuery, "f", typeOf[int](), []ArgSpec{
		{Name: "p", Type: typeOf[inner](), Default: strPtr(`{"age": 3, "first_name": "Ann"}`)},
		{Name: "q", Type: typeOf[[]inner](), Default: strPtr(`[{"first_name": "B"}, {}]`)},
	}, FieldMeta{})
	s := mustBuild(t, b)
	want := `f(p: innerInput! = {firstName: "Ann", age: 3}, q: [innerInput!]! = [{firstName: "B"}, {}]): Int!`
	if !strings.Contains(s.SDL, want) {
		t.Errorf("SDL does not contain %s:\n%s", want, s.SDL)
	}
	b = NewBuilder(cfg())
	b.Root(OpQuery, "f", typeOf[int](), []ArgSpec{{Name: "p", Type: typeOf[inner](), Default: strPtr(`{"nope": 1}`)}}, FieldMeta{})
	if _, err := b.Build(); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("an unknown key in a default should be an error, got %v", err)
	}
}

func TestEmbeddedStructAndHiddenFields(t *testing.T) {
	t.Parallel()
	type base struct {
		ID testID `json:"id"`
	}
	type derived struct {
		base
		Name   string `json:"name"`
		Hidden string `json:"-"`
	}
	b := NewBuilder(cfg())
	b.Root(OpQuery, "f", typeOf[derived](), nil, FieldMeta{})
	s := mustBuild(t, b)
	if !strings.Contains(s.SDL, "type derived {\n  id: ID!\n  name: String!\n}") {
		t.Errorf("SDL:\n%s", s.SDL)
	}
}

func TestSameAutoUnionIsSharedAndOverridable(t *testing.T) {
	t.Parallel()
	b := NewBuilder(cfg())
	b.Root(OpQuery, "f", typeOf[tPet](), nil, FieldMeta{})
	s := mustBuild(t, b)
	if strings.Count(s.SDL, "union ") != 2 || !strings.Contains(s.SDL, "union Animal = tCat | tDog") || !strings.Contains(s.SDL, "union tCattDog = tCat | tDog") {
		t.Errorf("SDL:\n%s", s.SDL)
	}
}

type tCat struct{ Lives int }
type tDog struct{ Good bool }

type Union2AB = schema.Union2[tCat, tDog]
