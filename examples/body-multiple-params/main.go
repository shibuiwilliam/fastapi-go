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
//
//docs:start item
type Item struct {
	Name        string   `json:"name"`
	Description *string  `json:"description"`
	Price       float64  `json:"price"`
	Tax         *float64 `json:"tax"`
}

//docs:end item

// User is the pydantic model
//
//	class User(BaseModel):
//	    username: str
//	    full_name: str | None = None
//
//docs:start user
type User struct {
	Username string  `json:"username"`
	FullName *string `json:"full_name"`
}

//docs:end user

// tutorial001: a path parameter with validation, an optional query parameter
// and an optional body.
//
//	item_id: Annotated[int, Path(title="The ID of the item to get", ge=0, le=1000)],
//	q: str | None = None,
//	item: Item | None = None,
//
// The result is a dict (item_id, then q, then item), written as a struct so
// that the key order is the Python one.
//
//docs:start tutorial001
func tutorial001() *fastapi.App {
	type result struct {
		ItemID int    `json:"item_id"`
		Q      string `json:"q,omitempty"`
		Item   *Item  `json:"item,omitempty"`
	}
	app := fastapi.New()
	fastapi.Put(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID int     `path:"item_id" title:"The ID of the item to get" ge:"0" le:"1000"`
		Q      *string `query:"q"`
		Item   *Item   `body:""`
	}) (any, error) {
		r := result{ItemID: in.ItemID, Item: in.Item}
		if in.Q != nil {
			r.Q = *in.Q
		}
		return r, nil
	}, fastapi.Name("update_item"))
	return app
}

//docs:end tutorial001

// tutorial002: two body parameters. With more than one body field the body is
// embedded: {"item": {...}, "user": {...}}. The keys are the snake_case field
// names, or the names given in the body tags.
//
//docs:start tutorial002
func tutorial002() *fastapi.App {
	type result struct {
		ItemID int  `json:"item_id"`
		Item   Item `json:"item"`
		User   User `json:"user"`
	}
	app := fastapi.New()
	fastapi.Put(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID int  `path:"item_id"`
		Item   Item `body:""`
		User   User `body:""`
	}) (any, error) {
		return result{in.ItemID, in.Item, in.User}, nil
	}, fastapi.Name("update_item"))
	return app
}

//docs:end tutorial002

// tutorial003: a singular value in the body (importance: Annotated[int, Body()])
// next to two models.
//
//docs:start tutorial003
func tutorial003() *fastapi.App {
	type result struct {
		ItemID     int  `json:"item_id"`
		Item       Item `json:"item"`
		User       User `json:"user"`
		Importance int  `json:"importance"`
	}
	app := fastapi.New()
	fastapi.Put(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID     int  `path:"item_id"`
		Item       Item `body:""`
		User       User `body:""`
		Importance int  `body:""`
	}) (any, error) {
		return result{in.ItemID, in.Item, in.User, in.Importance}, nil
	}, fastapi.Name("update_item"))
	return app
}

//docs:end tutorial003

// tutorial004: importance: Annotated[int, Body(gt=0)] and a query parameter.
//
//docs:start tutorial004
func tutorial004() *fastapi.App {
	type result struct {
		ItemID     int    `json:"item_id"`
		Item       Item   `json:"item"`
		User       User   `json:"user"`
		Importance int    `json:"importance"`
		Q          string `json:"q,omitempty"`
	}
	app := fastapi.New()
	fastapi.Put(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID     int     `path:"item_id"`
		Item       Item    `body:""`
		User       User    `body:""`
		Importance int     `body:"" gt:"0"`
		Q          *string `query:"q"`
	}) (any, error) {
		r := result{in.ItemID, in.Item, in.User, in.Importance, ""}
		if in.Q != nil {
			r.Q = *in.Q
		}
		return r, nil
	}, fastapi.Name("update_item"))
	return app
}

//docs:end tutorial004

// tutorial005: a single body parameter embedded under its name
// (item: Annotated[Item, Body(embed=True)]), so the body is {"item": {...}}.
//
//docs:start tutorial005
func tutorial005() *fastapi.App {
	type result struct {
		ItemID int  `json:"item_id"`
		Item   Item `json:"item"`
	}
	app := fastapi.New()
	fastapi.Put(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID int  `path:"item_id"`
		Item   Item `body:",embed"`
	}) (any, error) {
		return result{in.ItemID, in.Item}, nil
	}, fastapi.Name("update_item"))
	return app
}

//docs:end tutorial005

//docs:start typed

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

//docs:end typed

// tutorials maps the tutorial number to its app. A "-non-an" entry is the same
// tutorial written without Annotated (docs_src/.../tutorialNNN_non_an.py; there
// is none for 002), which is the same app in Go. "typed" is not a Python
// tutorial. compat/cases/body-multiple-params/<key> holds the golden files.
var tutorials = map[string]func() *fastapi.App{
	"001": tutorial001, "001-non-an": tutorial001, "002": tutorial002,
	"003": tutorial003, "003-non-an": tutorial003, "004": tutorial004, "004-non-an": tutorial004,
	"005": tutorial005, "005-non-an": tutorial005, "typed": typed,
}

func main() {
	uvicorn.Main(tutorials["004"]())
}
