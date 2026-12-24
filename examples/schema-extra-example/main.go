// Command schema-extra-example ports the FastAPI tutorial page "Declare Request
// Example Data" (docs/en/docs/tutorial/schema-extra-example.md,
// docs_src/schema_extra_example/tutorial001.py - tutorial005.py).
//
// Every Python tutorial file is one app constructor here; tutorials maps the tutorial
// number to it ("003-non-an" and so on are the files without Annotated, which are the
// same apps in Go). The golden files compare each app with the real FastAPI
// (compat/cases/schema-extra-example/NNN, see main_test.go).
//
// The three ways to declare an example map to Go like this:
//
//   - model_config["json_schema_extra"]["examples"] is the examples tag of the blank
//     field of the struct (api.md section 4.3): the examples are in the schema of Item;
//   - Field(examples=[...]) and Body(examples=[...]) are the examples tag of a member
//     or of the body field: the examples are in the schema of that member or body;
//   - Body(openapi_examples={...}) has no tag. It is the route option BodyExamples, which
//     takes named openapi.Example values: they appear next to the schema of the body in
//     the OpenAPI document (and in Swagger UI's "Examples" drop-down).
//
// The examples are only documentation: the app does not validate or use them.
//
//	go run ./examples/schema-extra-example
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/openapi"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// result is {"item_id": item_id, "item": item}.
type result[T any] struct {
	ItemID int `json:"item_id"`
	Item   T   `json:"item"`
}

// Item is the pydantic model of tutorials 003 - 005
//
//	class Item(BaseModel):
//	    name: str
//	    description: str | None = None
//	    price: float
//	    tax: float | None = None
//
//docs:start item
type Item struct {
	Name        string   `json:"name"`
	Description *string  `json:"description"`
	Price       float64  `json:"price"`
	Tax         *float64 `json:"tax"`
}

//docs:end item

// tutorial001: model_config = {"json_schema_extra": {"examples": [...]}}. The model's
// configuration is the tags of the blank field; the schema gets "examples".
//
// The Item of this tutorial is declared inside the function, with the same name as the
// Item above (the name of a model is the name of its Go type), so that one file can
// hold every variant.
//
//docs:start tutorial001
func tutorial001() *fastapi.App {
	type Item struct {
		_ struct{} `examples:"[{\"name\": \"Foo\", \"description\": \"A very nice Item\", \"price\": 35.4, \"tax\": 3.2}]"`

		Name        string   `json:"name"`
		Description *string  `json:"description"`
		Price       float64  `json:"price"`
		Tax         *float64 `json:"tax"`
	}
	app := fastapi.New()
	fastapi.Put(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID int  `path:"item_id"`
		Item   Item `body:""`
	}) (any, error) {
		return result[Item]{in.ItemID, in.Item}, nil
	}, fastapi.Name("update_item"))
	return app
}

//docs:end tutorial001

// tutorial002: Field(examples=[...]) on every member: the tag next to the json name.
//
//docs:start tutorial002
func tutorial002() *fastapi.App {
	type Item struct {
		Name        string   `json:"name" examples:"[\"Foo\"]"`
		Description *string  `json:"description" examples:"[\"A very nice Item\"]"`
		Price       float64  `json:"price" examples:"[35.4]"`
		Tax         *float64 `json:"tax" examples:"[3.2]"`
	}
	app := fastapi.New()
	fastapi.Put(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID int  `path:"item_id"`
		Item   Item `body:""`
	}) (any, error) {
		return result[Item]{in.ItemID, in.Item}, nil
	}, fastapi.Name("update_item"))
	return app
}

//docs:end tutorial002

// tutorial003: Body(examples=[...]).
//
//docs:start tutorial003
func tutorial003() *fastapi.App {
	app := fastapi.New()
	fastapi.Put(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID int  `path:"item_id"`
		Item   Item `body:"" examples:"[{\"name\": \"Foo\", \"description\": \"A very nice Item\", \"price\": 35.4, \"tax\": 3.2}]"`
	}) (any, error) {
		return result[Item]{in.ItemID, in.Item}, nil
	}, fastapi.Name("update_item"))
	return app
}

//docs:end tutorial003

// tutorial004: Body(examples=[...]) with several examples. Two of them are not valid
// (the price of "Baz" is not a number): the examples are never checked, they are
// documentation.
//
//docs:start tutorial004
func tutorial004() *fastapi.App {
	app := fastapi.New()
	fastapi.Put(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID int  `path:"item_id"`
		Item   Item `body:"" examples:"[{\"name\": \"Foo\", \"description\": \"A very nice Item\", \"price\": 35.4, \"tax\": 3.2}, {\"name\": \"Bar\", \"price\": \"35.4\"}, {\"name\": \"Baz\", \"price\": \"thirty five point four\"}]"`
	}) (any, error) {
		return result[Item]{in.ItemID, in.Item}, nil
	}, fastapi.Name("update_item"))
	return app
}

//docs:end tutorial004

// object is a JSON object that keeps the order of its keys (a Go map has none).
func object(kv ...any) *openapi.Map[any] {
	m := openapi.NewMap[any](len(kv) / 2)
	for i := 0; i < len(kv); i += 2 {
		m.Set(kv[i].(string), kv[i+1])
	}
	return m
}

// tutorial005: Body(openapi_examples={...}). The named examples are the BodyExamples
// option; an openapi.Map keeps their order.
//
//docs:start tutorial005
func tutorial005() *fastapi.App {
	examples := openapi.NewMap[*openapi.Example](3)
	examples.Set("normal", &openapi.Example{
		Summary:     "A normal example",
		Description: "A **normal** item works correctly.",
		Value:       object("name", "Foo", "description", "A very nice Item", "price", 35.4, "tax", 3.2),
	})
	examples.Set("converted", &openapi.Example{
		Summary:     "An example with converted data",
		Description: "FastAPI can convert price `strings` to actual `numbers` automatically",
		Value:       object("name", "Bar", "price", "35.4"),
	})
	examples.Set("invalid", &openapi.Example{
		Summary: "Invalid data is rejected with an error",
		Value:   object("name", "Baz", "price", "thirty five point four"),
	})

	app := fastapi.New()
	fastapi.Put(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID int  `path:"item_id"`
		Item   Item `body:""`
	}) (any, error) {
		return result[Item]{in.ItemID, in.Item}, nil
	}, fastapi.Name("update_item"), fastapi.BodyExamples(examples))
	return app
}

//docs:end tutorial005

// tutorials maps the tutorial number to its app. The "-non-an" variants are the same
// tutorials written without Annotated, which is the same app in Go.
var tutorials = map[string]func() *fastapi.App{
	"001": tutorial001, "002": tutorial002,
	"003": tutorial003, "003-non-an": tutorial003,
	"004": tutorial004, "004-non-an": tutorial004,
	"005": tutorial005, "005-non-an": tutorial005,
}

func main() {
	uvicorn.Main(tutorial001())
}
