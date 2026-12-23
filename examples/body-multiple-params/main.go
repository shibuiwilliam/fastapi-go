// Command body-multiple-params ports the FastAPI tutorial page "Body - Multiple
// Parameters" (docs/en/docs/tutorial/body-multiple-params.md,
// docs_src/body_multiple_params/tutorial00x.py).
//
// Each Python tutorial file declares PUT /items/{item_id} differently, so each
// one is a separate app constructor.
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// Item is the pydantic model
//
//	class Item(BaseModel):
//	    name: str
//	    description: str | None = None
//	    price: float
//	    tax: float | None = None
type Item struct {
	Name        string   `json:"name"`
	Description *string  `json:"description"`
	Price       float64  `json:"price"`
	Tax         *float64 `json:"tax"`
}

// User is the pydantic model
//
//	class User(BaseModel):
//	    username: str
//	    full_name: str | None = None
type User struct {
	Username string  `json:"username"`
	FullName *string `json:"full_name"`
}

// tutorial001: a path parameter with validation, an optional query parameter
// and an optional body.
//
//	item_id: Annotated[int, Path(title="The ID of the item to get", ge=0, le=1000)],
//	q: str | None = None,
//	item: Item | None = None,
func tutorial001() *fastapi.App {
	app := fastapi.New()
	fastapi.Put(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID int     `path:"item_id" title:"The ID of the item to get" ge:"0" le:"1000"`
		Q      *string `query:"q"`
		Item   *Item   `body:""`
	}) (any, error) {
		results := map[string]any{"item_id": in.ItemID}
		if in.Q != nil && *in.Q != "" {
			results["q"] = *in.Q
		}
		if in.Item != nil {
			results["item"] = in.Item
		}
		return results, nil
	}, fastapi.Name("update_item"))
	return app
}

// tutorial002: two body parameters. With more than one body field the body is
// embedded: {"item": {...}, "user": {...}}. The keys are the snake_case field
// names, or the names given in the body tags.
func tutorial002() *fastapi.App {
	app := fastapi.New()
	fastapi.Put(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID int  `path:"item_id"`
		Item   Item `body:""`
		User   User `body:""`
	}) (any, error) {
		return map[string]any{"item_id": in.ItemID, "item": in.Item, "user": in.User}, nil
	}, fastapi.Name("update_item"))
	return app
}

// tutorial004: a singular value in the body (importance: Annotated[int,
// Body(gt=0)]) next to two models and a query parameter.
func tutorial004() *fastapi.App {
	app := fastapi.New()
	fastapi.Put(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID     int     `path:"item_id"`
		Item       Item    `body:""`
		User       User    `body:""`
		Importance int     `body:"" gt:"0"`
		Q          *string `query:"q"`
	}) (any, error) {
		results := map[string]any{"item_id": in.ItemID, "item": in.Item, "user": in.User, "importance": in.Importance}
		if in.Q != nil && *in.Q != "" {
			results["q"] = *in.Q
		}
		return results, nil
	}, fastapi.Name("update_item"))
	return app
}

// tutorial005: a single body parameter embedded under its name
// (item: Annotated[Item, Body(embed=True)]), so the body is {"item": {...}}.
func tutorial005() *fastapi.App {
	app := fastapi.New()
	fastapi.Put(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID int  `path:"item_id"`
		Item   Item `body:",embed"`
	}) (any, error) {
		return map[string]any{"item_id": in.ItemID, "item": in.Item}, nil
	}, fastapi.Name("update_item"))
	return app
}

// UpdateItemIn is tutorial004's input as a named type, which is how larger
// applications usually declare it: the handler can then be a named function
// and needs no fastapi.Name.
type UpdateItemIn struct {
	ItemID     int     `path:"item_id"`
	Item       Item    `body:""`
	User       User    `body:""`
	Importance int     `body:"" gt:"0"`
	Q          *string `query:"q"`
}

// UpdateItemOut is a typed result. Unlike the Python tutorial (no return
// annotation), it adds a response model to OpenAPI.
type UpdateItemOut struct {
	ItemID     int     `json:"item_id"`
	Item       Item    `json:"item"`
	User       User    `json:"user"`
	Importance int     `json:"importance"`
	Q          *string `json:"q,omitempty"`
}

func updateItem(ctx context.Context, in UpdateItemIn) (UpdateItemOut, error) {
	// The two structs have the same fields, so Go converts one into the other
	// (struct tags are ignored by conversions).
	return UpdateItemOut(in), nil
}

func typed() *fastapi.App {
	app := fastapi.New()
	fastapi.Put(app, "/items/{item_id}", updateItem) // name "update_item"
	return app
}

var tutorials = map[string]func() *fastapi.App{
	"001": tutorial001, "002": tutorial002, "004": tutorial004, "005": tutorial005, "typed": typed,
}

func main() {
	uvicorn.Main(tutorials["004"]())
}
