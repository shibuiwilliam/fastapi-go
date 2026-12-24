// Command union-types shows the parameters, bodies and response models that are unions
// (Python: Union[A, B], A | B, list[A | B], Annotated[Cat | Dog, Body(discriminator=...)]).
//
// A union is fastapi.Union2 ... Union8: it holds exactly one member, which Value (a type
// switch), Get1 ... GetN and Set1 ... SetN read and write. The input is validated like
// pydantic does (smart mode: the member that fits best wins; the discriminator tag picks
// the member directly), and the errors name the member that failed. The expected answers
// in main_test.go are what FastAPI 0.168.4 answers for the same Python apps
// (docs/design/union.md, appendix A.4); the pages of the FastAPI tutorial that use
// unions (extra-models, request-form-models) are ported in their own examples.
//
//	go run ./examples/union-types
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// Item and Other are two models that a body may be: the first one that fits wins.
type Item struct {
	Name  string  `json:"name"`
	Price float64 `json:"price"`
}

// Other is the second member of the body union.
type Other struct {
	Code int `json:"code"`
}

// Cat and Dog are the members of a discriminated union: the tag pet_type picks one.
type Cat struct {
	PetType string `json:"pet_type" enum:"cat"`
	Meows   int    `json:"meows"`
}

// Dog is the other member of the discriminated union.
type Dog struct {
	PetType string  `json:"pet_type" enum:"dog"`
	Barks   float64 `json:"barks"`
}

// kindOf names the member that a union holds, as the Python app returns type(v).__name__.
func kindOf(v any) string {
	switch v.(type) {
	case int:
		return "int"
	case float64:
		return "float"
	case string:
		return "str"
	case []int:
		return "list"
	case Item:
		return "Item"
	case Other:
		return "Other"
	case []Item:
		return "list[Item]"
	case Cat:
		return "Cat"
	case Dog:
		return "Dog"
	}
	return "?"
}

// New returns the app.
func New() *fastapi.App {
	app := fastapi.New()

	// GET /q: v: Union[int, str] = Query(). A query value is text, so "1" is the str.
	fastapi.Get(app, "/q", func(ctx context.Context, in struct {
		V fastapi.Union2[int, string] `query:"v"`
	}) (any, error) {
		return map[string]any{"v": in.V.Value(), "t": kindOf(in.V.Value())}, nil
	}, fastapi.Name("read_q"))

	// GET /ql: v: Union[list[int], int] = Query(). Repeated values are the list.
	fastapi.Get(app, "/ql", func(ctx context.Context, in struct {
		V fastapi.Union2[[]int, int] `query:"v"`
	}) (any, error) {
		return in.V, nil
	}, fastapi.Name("read_ql"))

	// GET /h: x_v: Annotated[Union[int, float], Header()] = None.
	fastapi.Get(app, "/h", func(ctx context.Context, in struct {
		V *fastapi.Union2[int, float64] `header:"x-v"`
	}) (any, error) {
		if in.V == nil {
			return nil, nil
		}
		return map[string]any{"v": in.V.Value(), "t": kindOf(in.V.Value())}, nil
	}, fastapi.Name("read_h"))

	// POST /u: item: Union[Item, Other] (a body that is a union is not embedded).
	fastapi.Post(app, "/u", func(ctx context.Context, in struct {
		Item fastapi.Union2[Item, Other] `body:""`
	}) (any, error) {
		return map[string]any{"item": in.Item, "t": kindOf(in.Item.Value())}, nil
	}, fastapi.Name("create_u"))

	// POST /one-or-many: item: Union[Item, list[Item]].
	fastapi.Post(app, "/one-or-many", func(ctx context.Context, in struct {
		Item fastapi.Union2[Item, []Item] `body:""`
	}) (any, error) {
		return map[string]any{"t": kindOf(in.Item.Value())}, nil
	}, fastapi.Name("create_many"))

	// POST /pet: pet: Annotated[Union[Cat, Dog], Body(discriminator="pet_type")].
	//docs:start discriminator
	fastapi.Post(app, "/pet", func(ctx context.Context, in struct {
		Pet fastapi.Union2[Cat, Dog] `body:"" discriminator:"pet_type"`
	}) (any, error) {
		return map[string]any{"t": kindOf(in.Pet.Value())}, nil
	}, fastapi.Name("create_pet"))
	//docs:end discriminator

	// POST /pets: pets: list[Annotated[Union[Cat, Dog], Field(discriminator="pet_type")]]
	// (a union that is in a list takes its discriminator from the members: the
	// `discriminator:""` mark; here the members are Cat2 and Dog2).
	fastapi.Post(app, "/pets", func(ctx context.Context, in struct {
		Pets []fastapi.Union2[Cat2, Dog2] `body:""`
	}) (any, error) {
		kinds := make([]string, len(in.Pets))
		for i, p := range in.Pets {
			kinds[i] = kindOf2(p.Value())
		}
		return kinds, nil
	}, fastapi.Name("create_pets"))

	// GET /pet/{pet_id}: response_model=Cat | Dog.
	fastapi.Get(app, "/pet/{pet_id}", func(ctx context.Context, in struct {
		PetID int `path:"pet_id"`
	}) (fastapi.Union2[Cat, Dog], error) {
		var out fastapi.Union2[Cat, Dog]
		if in.PetID%2 == 0 {
			out.Set2(Dog{PetType: "dog", Barks: 2.5})
		} else {
			out.Set1(Cat{PetType: "cat", Meows: 3})
		}
		return out, nil
	}, fastapi.Name("read_pet"))
	return app
}

// Cat2 and Dog2 mark the discriminator on the members, so that a union that is the
// element of a list, or a response model, is discriminated without a tag on a field.
//
//docs:start member-mark
type (
	Cat2 struct {
		PetType string `json:"pet_type" enum:"cat" discriminator:""`
		Meows   int    `json:"meows"`
	}
	Dog2 struct {
		PetType string  `json:"pet_type" enum:"dog" discriminator:""`
		Barks   float64 `json:"barks"`
	}
)

//docs:end member-mark

func kindOf2(v any) string {
	switch v.(type) {
	case Cat2:
		return "Cat"
	case Dog2:
		return "Dog"
	}
	return kindOf(v)
}

func main() {
	uvicorn.Main(New())
}
