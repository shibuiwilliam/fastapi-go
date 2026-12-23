// Command path-operation-configuration ports the FastAPI tutorial page "Path
// Operation Configuration"
// (docs/en/docs/tutorial/path-operation-configuration.md,
// docs_src/path_operation_configuration/tutorial00x.py).
//
// Every Python tutorial file is one app constructor here; tutorials maps the
// tutorial number to it. The golden files compare each app with the real FastAPI
// (compat/cases/path-operation-configuration/NNN, see main_test.go).
//
// The model of tutorials 001 - 005 has tags: set[str]. Go has no set type, so the
// port uses []string: the OpenAPI schema lacks "uniqueItems" (the scenarios list
// it as a known difference), and the requests whose answer depends on the set
// (a duplicate tag, a text instead of a list) are marked as known differences.
// The docstring of a Python function is the description of the operation; Go has
// no docstrings at run time, so fastapi.Description carries the text.
//
//	go run ./examples/path-operation-configuration
package main

import (
	"context"
	"net/http"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// Item is
//
//	class Item(BaseModel):
//	    name: str
//	    description: str | None = None
//	    price: float
//	    tax: float | None = None
//	    tags: set[str] = set()
//
//docs:start item-model
type Item struct {
	Name        string              `json:"name"`
	Description *string             `json:"description"`
	Price       float64             `json:"price"`
	Tax         *float64            `json:"tax"`
	Tags        fastapi.Set[string] `json:"tags" default:"[]"`
}

//docs:end item-model

//docs:start create-item
func createItem(ctx context.Context, in struct {
	Item Item `body:""`
}) (Item, error) {
	return in.Item, nil
}

//docs:end create-item

// tutorial001: status_code=status.HTTP_201_CREATED.
//
//docs:start tutorial001
func tutorial001() *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app, "/items/", createItem, fastapi.Name("create_item"), fastapi.Status(http.StatusCreated))
	return app
}

//docs:end tutorial001

// tutorial002: tags.
//
//docs:start tutorial002
func tutorial002() *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app, "/items/", createItem, fastapi.Name("create_item"), fastapi.Tags("items"))
	fastapi.Get(app, "/items/", func(ctx context.Context, _ struct{}) (any, error) {
		return []map[string]any{{"name": "Foo", "price": 42}}, nil
	}, fastapi.Name("read_items"), fastapi.Tags("items"))
	fastapi.Get(app, "/users/", func(ctx context.Context, _ struct{}) (any, error) {
		return []map[string]any{{"username": "johndoe"}}, nil
	}, fastapi.Name("read_users"), fastapi.Tags("users"))
	return app
}

//docs:end tutorial002

// Tags is the Python Enum used as tags (tutorial002b). The members are plain
// strings in Go: Tags("items").
//
//docs:start tag-constants
const (
	tagItems = "items"
	tagUsers = "users"
)

//docs:end tag-constants

// tutorial002b: tags=[Tags.items].
//
//docs:start tutorial002b
func tutorial002b() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, _ struct{}) (any, error) {
		return []string{"Portal gun", "Plumbus"}, nil
	}, fastapi.Name("get_items"), fastapi.Tags(tagItems))
	fastapi.Get(app, "/users/", func(ctx context.Context, _ struct{}) (any, error) {
		return []string{"Rick", "Morty"}, nil
	}, fastapi.Name("read_users"), fastapi.Tags(tagUsers))
	return app
}

//docs:end tutorial002b

// tutorial003: summary and description.
//
//docs:start tutorial003
func tutorial003() *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app, "/items/", createItem, fastapi.Name("create_item"),
		fastapi.Summary("Create an item"),
		fastapi.Description("Create an item with all the information, name, description, price, tax and a set of unique tags"))
	return app
}

//docs:end tutorial003

// docstring is the docstring of create_item in tutorials 004 and 005, as
// FastAPI's inspect.cleandoc leaves it.
//
//docs:start docstring
const docstring = `Create an item with all the information:

- **name**: each item must have a name
- **description**: a long description
- **price**: required
- **tax**: if the item doesn't have tax, you can omit this
- **tags**: a set of unique tag strings for this item`

//docs:end docstring

// tutorial004: the description comes from the docstring.
//
//docs:start tutorial004
func tutorial004() *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app, "/items/", createItem, fastapi.Name("create_item"),
		fastapi.Summary("Create an item"), fastapi.Description(docstring))
	return app
}

//docs:end tutorial004

// tutorial005: response_description.
//
//docs:start tutorial005
func tutorial005() *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app, "/items/", createItem, fastapi.Name("create_item"),
		fastapi.Summary("Create an item"), fastapi.Description(docstring),
		fastapi.ResponseDescription("The created item"))
	return app
}

//docs:end tutorial005

// tutorial006: deprecated=True.
//
//docs:start tutorial006
func tutorial006() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, _ struct{}) (any, error) {
		return []map[string]any{{"name": "Foo", "price": 42}}, nil
	}, fastapi.Name("read_items"), fastapi.Tags("items"))
	fastapi.Get(app, "/users/", func(ctx context.Context, _ struct{}) (any, error) {
		return []map[string]any{{"username": "johndoe"}}, nil
	}, fastapi.Name("read_users"), fastapi.Tags("users"))
	fastapi.Get(app, "/elements/", func(ctx context.Context, _ struct{}) (any, error) {
		return []map[string]any{{"item_id": "Foo"}}, nil
	}, fastapi.Name("read_elements"), fastapi.Tags("items"), fastapi.Deprecated(true))
	return app
}

//docs:end tutorial006

var tutorials = map[string]func() *fastapi.App{
	"001": tutorial001, "002": tutorial002, "002b": tutorial002b, "003": tutorial003,
	"004": tutorial004, "005": tutorial005, "006": tutorial006,
}

func main() {
	uvicorn.Main(tutorials["005"]())
}
