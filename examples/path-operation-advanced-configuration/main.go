// Command path-operation-advanced-configuration ports the FastAPI advanced page "Path
// Operation Advanced Configuration"
// (docs/en/docs/advanced/path-operation-advanced-configuration.md,
// docs_src/path_operation_advanced_configuration/tutorial001.py - tutorial006.py).
//
// Every Python tutorial file is one app constructor here; tutorials maps the tutorial
// number to it. The golden files compare each app with the real FastAPI
// (compat/cases/path-operation-advanced-configuration/NNN, see main_test.go).
//
// tutorial007 (a handler that parses the body as YAML) is not ported: Go's standard
// library has no YAML, and the core of FastAPI Go has no dependencies. The page shows
// how to describe a request body that FastAPI does not parse with OpenAPIExtra; the
// YAML parser is the application's choice (gopkg.in/yaml.v3, for example), and the
// OpenAPIExtra part is the same as in tutorial006.
//
// Notes on the Go port:
//
//   - operation_id= is the OperationID option; generate_unique_id_function= is the
//     GenerateUniqueID option (it receives the RouteContext of the route, whose Name is
//     route.name); include_in_schema= is IncludeInSchema.
//
//   - The docstring of a Python function is the description of the operation. Go has no
//     docstrings at run time, so fastapi.Description carries the text, and the "\f"
//     (form feed) that cuts the description is the same character.
//
//   - openapi_extra= is OpenAPIExtra. It is merged into the operation (dicts are merged,
//     lists are concatenated, other values replace). A Go map has no order, so its keys are
//     written sorted; an *openapi.Map keeps the order of the keys you Set.
//
//     go run ./examples/path-operation-advanced-configuration
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/openapi"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// readItems is the handler of tutorials 001, 002, 003 and 005.
//
//docs:start read-items
func readItems(context.Context, struct{}) (any, error) {
	return []map[string]string{{"item_id": "Foo"}}, nil
}

//docs:end read-items

// tutorial001: operation_id="some_specific_id_you_define".
//
//docs:start tutorial001
func tutorial001() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", readItems,
		fastapi.Name("read_items"), fastapi.OperationID("some_specific_id_you_define"))
	return app
}

//docs:end tutorial001

// tutorial002: generate_unique_id_function: the operationId is the name of the route.
//
//docs:start tutorial002
func tutorial002() *fastapi.App {
	app := fastapi.New(fastapi.GenerateUniqueID(func(route fastapi.RouteContext) string {
		return route.Name
	}))
	fastapi.Get(app, "/items/", readItems, fastapi.Name("read_items"))
	return app
}

//docs:end tutorial002

// tutorial003: include_in_schema=False. The route is served, and not in /openapi.json.
//
//docs:start tutorial003
func tutorial003() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", readItems,
		fastapi.Name("read_items"), fastapi.IncludeInSchema(false))
	return app
}

//docs:end tutorial003

// Item is the pydantic model of tutorial004
//
//	class Item(BaseModel):
//	    name: str
//	    description: str | None = None
//	    price: float
//	    tax: float | None = None
//	    tags: set[str] = set()
//
//docs:start item
type Item struct {
	Name        string              `json:"name"`
	Description *string             `json:"description"`
	Price       float64             `json:"price"`
	Tax         *float64            `json:"tax"`
	Tags        fastapi.Set[string] `json:"tags" default:"[]"`
}

//docs:end item

// docstring is the docstring of create_item, up to the form feed: what follows it
// (":param item: User input.") is for the reader of the code, not of the API docs.
//
//docs:start docstring
const docstring = "Create an item with all the information:\n\n" +
	"- **name**: each item must have a name\n" +
	"- **description**: a long description\n" +
	"- **price**: required\n" +
	"- **tax**: if the item doesn't have tax, you can omit this\n" +
	"- **tags**: a set of unique tag strings for this item\n" +
	"\f\n" +
	":param item: User input."

//docs:end docstring

// tutorial004: summary, and a description that is cut at \f.
//
//docs:start tutorial004
func tutorial004() *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app, "/items/", func(ctx context.Context, in struct {
		Item Item `body:""`
	}) (Item, error) {
		return in.Item, nil
	}, fastapi.Name("create_item"), fastapi.Summary("Create an item"), fastapi.Description(docstring))
	return app
}

//docs:end tutorial004

// tutorial005: openapi_extra={"x-aperture-labs-portal": "blue"}.
//
//docs:start tutorial005
func tutorial005() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(context.Context, struct{}) (any, error) {
		return []map[string]string{{"item_id": "portal-gun"}}, nil
	}, fastapi.Name("read_items"), fastapi.OpenAPIExtra(map[string]any{"x-aperture-labs-portal": "blue"}))
	return app
}

//docs:end tutorial005

// magicData is what magic_data_reader returns: the size of the body and a made-up item.
type magicData struct {
	Size    int `json:"size"`
	Content struct {
		Name        string `json:"name"`
		Price       int    `json:"price"`
		Description string `json:"description"`
	} `json:"content"`
}

// magicDataReader is magic_data_reader(raw_body).
func magicDataReader(rawBody []byte) magicData {
	d := magicData{Size: len(rawBody)}
	d.Content.Name = "Maaaagic"
	d.Content.Price = 42
	d.Content.Description = "Just kiddin', no magic here. ✨"
	return d
}

// obj is a JSON object whose keys keep the order they are set in.
//
//docs:start obj-helper
func obj(kv ...any) *openapi.Map[any] {
	m := openapi.NewMap[any](len(kv) / 2)
	for i := 0; i < len(kv); i += 2 {
		m.Set(kv[i].(string), kv[i+1])
	}
	return m
}

//docs:end obj-helper

// tutorial006: the request body is described with openapi_extra and read by hand: there
// is no body field, so FastAPI Go does not touch the body, and the handler takes the
// *fastapi.Request and reads the raw bytes.
//
//docs:start tutorial006
func tutorial006() *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app, "/items/", func(ctx context.Context, in struct {
		Request *fastapi.Request
	}) (any, error) {
		rawBody, err := in.Request.BodyBytes()
		if err != nil {
			return nil, err
		}
		return magicDataReader(rawBody), nil
	}, fastapi.Name("create_item"), fastapi.OpenAPIExtra(map[string]any{
		"requestBody": obj(
			"content", obj(
				"application/json", obj(
					"schema", obj(
						"required", []any{"name", "price"},
						"type", "object",
						"properties", obj(
							"name", obj("type", "string"),
							"price", obj("type", "number"),
							"description", obj("type", "string"),
						),
					),
				),
			),
			"required", true,
		),
	}))
	return app
}

//docs:end tutorial006

// tutorials maps the tutorial number to its app.
var tutorials = map[string]func() *fastapi.App{
	"001": tutorial001, "002": tutorial002, "003": tutorial003,
	"004": tutorial004, "005": tutorial005, "006": tutorial006,
}

func main() {
	uvicorn.Main(tutorial001())
}
