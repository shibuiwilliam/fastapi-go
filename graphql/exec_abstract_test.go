package graphql

import (
	"context"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/schema"
)

type xPet interface{ isPet() }

type XPetFields struct {
	Name string `json:"name"`
}

type xDog struct {
	XPetFields
	Woofs bool `json:"woofs"`
}

type xCat struct {
	XPetFields
	Meows bool `json:"meows"`
}

type xBird struct {
	Name string `json:"name"`
}

func (xDog) isPet()  {}
func (*xCat) isPet() {}
func (xBird) isPet() {}

type xSearch interface{}

func abstractExecSchema() *Schema {
	s := NewSchema()
	Interface[xPet, XPetFields](s, Member[xDog](), Member[xCat]())
	Union[xSearch](s, Member[xDog](), Member[xBird]())
	Field[XPetFields](s, "shout", func(ctx context.Context, src *XPetFields, in struct{}) (string, error) {
		return src.Name + "!", nil
	})
	Query(s, "pets", func(ctx context.Context, in struct{}) ([]xPet, error) {
		return []xPet{xDog{XPetFields{"Odie"}, true}, &xCat{XPetFields{"Garfield"}, false}}, nil
	})
	Query(s, "pet", func(ctx context.Context, in struct{}) (xPet, error) { return xDog{XPetFields{"Rex"}, true}, nil })
	Query(s, "noPet", func(ctx context.Context, in struct{}) (xPet, error) { return nil, nil })
	Query(s, "bad", func(ctx context.Context, in struct{}) (xPet, error) { return &xBird{"Tweety"}, nil })
	Query(s, "search", func(ctx context.Context, in struct{}) ([]xSearch, error) {
		return []xSearch{xDog{XPetFields{"Odie"}, true}, &xBird{"Tweety"}}, nil
	})
	Query(s, "either", func(ctx context.Context, in struct{}) ([]schema.Union2[xDog, xBird], error) {
		var a, b schema.Union2[xDog, xBird]
		a.Set1(xDog{XPetFields{"A"}, false})
		b.Set2(xBird{"B"})
		return []schema.Union2[xDog, xBird]{a, b}, nil
	})
	return s
}

// abstract-test.ts and union-interface-test.ts: the runtime type of an interface or
// union value comes from the Go type of the value.
func TestAbstractTypes(t *testing.T) {
	t.Parallel()
	e := engineOf(t, abstractExecSchema())
	checkCases(t, e, []execCase{
		{"interface", `{ pets { __typename name ... on xDog { woofs } ... on xCat { meows } } }`, "",
			`{"data":{"pets":[{"__typename":"xDog","name":"Odie","woofs":true},{"__typename":"xCat","name":"Garfield","meows":false}]}}`},
		{"fragment on the interface", `{ pets { ...P } } fragment P on xPet { name shout }`, "",
			`{"data":{"pets":[{"name":"Odie","shout":"Odie!"},{"name":"Garfield","shout":"Garfield!"}]}}`},
		{"a fragment on another member does not apply", `{ pet { ... on xCat { meows } __typename } }`, "", `{"data":{"pet":{"__typename":"xDog"}}}`},
		{"nil interface is null", `{ noPet { name } }`, "", `{"data":{"noPet":null}}`},
		{"union", `{ search { __typename ... on xDog { name } ... on xBird { name } } }`, "",
			`{"data":{"search":[{"__typename":"xDog","name":"Odie"},{"__typename":"xBird","name":"Tweety"}]}}`},
		{"union of the schema package", `{ either { __typename ... on xDog { name } ... on xBird { name } } }`, "",
			`{"data":{"either":[{"__typename":"xDog","name":"A"},{"__typename":"xBird","name":"B"}]}}`},
		{"a value that is not a member", `{ bad { name } }`, "",
			`{"errors":[{"message":"Abstract type \"xPet\" must resolve to an Object type at runtime for field \"Query.bad\"; the Go type *graphql.xBird is not a member.","locations":[{"line":1,"column":3}],"path":["bad"],"extensions":{"code":"INTERNAL_SERVER_ERROR"}}],"data":{"bad":null}}`},
	})
}
