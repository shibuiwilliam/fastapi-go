// Command separate-openapi-schemas ports the FastAPI how-to page "Separate OpenAPI
// Schemas for Input and Output or Not" (docs/en/docs/how-to/separate-openapi-schemas.md,
// docs_src/separate_openapi_schemas/tutorial001.py and tutorial002.py).
//
// FastAPI documents a model by two JSON Schemas, one for input (validation) and one for
// output (serialization), and calls them Item-Input and Item-Output when they differ. They
// differ when something about the model changes with the direction: a computed field that
// only the output has, or json_schema_serialization_defaults_required=True, which makes the
// members that have defaults required in the output. A model that has a default for
// description, like Item here, does not differ in the FastAPI of this repository (the page
// still says so; the documents that FastAPI 0.168.4 builds have a single Item), so tutorial001
// documents Item once, and tutorial002, which turns the split off with
// fastapi.SeparateInputOutputSchemas(false), documents it the same way.
//
// To see the split, give the model a JSONSchemaExtender (api.md section 4.4), as
// SplitItem does: in serialization mode it adds the members to the required list. Go has no
// computed fields, so that hook is also how a member that only the output has is declared.
//
//	go run ./examples/separate-openapi-schemas --port 8000   # serves tutorial001
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/schema"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// Item is the pydantic model
//
//	class Item(BaseModel):
//	    name: str
//	    description: str | None = None
//
//docs:start item
type Item struct {
	Name        string  `json:"name"`
	Description *string `json:"description"`
}

//docs:end item

// SplitItem is Item with model_config = {"json_schema_serialization_defaults_required": True}:
// the JSON Schema of a response requires every member, so the document has SplitItem-Input
// and SplitItem-Output.
//
//docs:start split-item
type SplitItem struct {
	Name        string  `json:"name"`
	Description *string `json:"description"`
}

// JSONSchemaExtra implements schema.JSONSchemaExtender.
func (SplitItem) JSONSchemaExtra(mode schema.Mode) map[string]any {
	if mode == schema.ModeSerialization {
		return map[string]any{"required": []any{"name", "description"}}
	}
	return nil
}

//docs:end split-item

//docs:start app
type createIn struct {
	Item Item `body:""`
}

func createItem(_ context.Context, in createIn) (any, error) { return in.Item, nil }

func readItems(context.Context, struct{}) ([]Item, error) {
	desc := "Device to travel through the multi-rick-verse"
	return []Item{{Name: "Portal Gun", Description: &desc}, {Name: "Plumbus"}}, nil
}

func newApp(opts ...fastapi.AppOption) *fastapi.App {
	app := fastapi.New(opts...)
	fastapi.Post(app, "/items/", createItem)
	fastapi.Get(app, "/items/", readItems)
	return app
}

//docs:end app

// tutorial001 is the default: the schemas are separated where they differ.
//
//docs:start tutorial001
func tutorial001() *fastapi.App { return newApp() }

//docs:end tutorial001

// tutorial002 is FastAPI(separate_input_output_schemas=False).
//
//docs:start tutorial002
func tutorial002() *fastapi.App { return newApp(fastapi.SeparateInputOutputSchemas(false)) }

//docs:end tutorial002

// splitApp is tutorial001 with SplitItem, a model whose two schemas differ, so that its
// document has SplitItem-Input and SplitItem-Output.
//
//docs:start split-app
func splitApp(opts ...fastapi.AppOption) *fastapi.App {
	app := fastapi.New(opts...)
	fastapi.Post(app, "/items/", createSplitItem)
	return app
}

type createSplitIn struct {
	Item SplitItem `body:""`
}

func createSplitItem(_ context.Context, in createSplitIn) (SplitItem, error) { return in.Item, nil }

//docs:end split-app

// tutorials maps the tutorial number to its app; compat/cases/separate-openapi-schemas/NNN
// holds the golden files (see main_test.go).
var tutorials = map[string]func() *fastapi.App{"001": tutorial001, "002": tutorial002}

func main() {
	uvicorn.Main(tutorial001())
}
