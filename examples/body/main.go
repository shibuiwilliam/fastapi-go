// Command body ports the FastAPI tutorial page "Request Body"
// (docs/en/docs/tutorial/body.md, docs_src/body/tutorial00x.py).
//
// Every Python tutorial file is one app constructor here; tutorials maps the
// tutorial number to it. The golden files compare each app with the real
// FastAPI (compat/cases/body/NNN, see main_test.go).
//
//	go run ./examples/body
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
//	    price: float
//	    tax: float | None = None
//
// A pointer is the Go spelling of "X | None". Optional fields are not required
// in the OpenAPI schema either way.
type Item struct {
	Name        string   `json:"name"`
	Description *string  `json:"description"`
	Price       float64  `json:"price"`
	Tax         *float64 `json:"tax"`
}

// tutorial001: create_item(item: Item) returns the item as it is. The Python
// endpoint has no return annotation, hence no response model (Out = any).
func tutorial001() *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app, "/items/", func(ctx context.Context, in struct {
		Item Item `body:""`
	}) (any, error) {
		return in.Item, nil
	}, fastapi.Name("create_item"))
	return app
}

// tutorial002: item.model_dump() plus price_with_tax. A dict keeps insertion
// order, so the result is a *schema.Object.
func tutorial002() *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app, "/items/", func(ctx context.Context, in struct {
		Item Item `body:""`
	}) (any, error) {
		item := in.Item
		d := modelDump(item)
		if item.Tax != nil {
			d.Set("price_with_tax", item.Price+*item.Tax)
		}
		return d, nil
	}, fastapi.Name("create_item"))
	return app
}

// modelDump is item.model_dump(): a dict with the fields in declaration order.
func modelDump(item Item) *schema.Object {
	// *schema.Object writes float64 in Python's repr form (0.0, 1e-05) but
	// not a *float64, so optional values are passed as plain values or nil.
	var description, tax any
	if item.Description != nil {
		description = *item.Description
	}
	if item.Tax != nil {
		tax = *item.Tax
	}
	return schema.NewObject(
		schema.Member{Key: "name", Value: item.Name},
		schema.Member{Key: "description", Value: description},
		schema.Member{Key: "price", Value: item.Price},
		schema.Member{Key: "tax", Value: tax},
	)
}

// tutorial003: {"item_id": item_id, **item.model_dump()}. encoding/json
// flattens the embedded struct in place, like the ** unpacking.
func tutorial003() *fastapi.App {
	type result struct {
		ItemID int `json:"item_id"`
		Item
	}
	app := fastapi.New()
	fastapi.Put(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID int  `path:"item_id"`
		Item   Item `body:""`
	}) (any, error) {
		return result{in.ItemID, in.Item}, nil
	}, fastapi.Name("update_item"))
	return app
}

// tutorial004: path, body and an optional query parameter q (added to the
// result only when it is not empty).
func tutorial004() *fastapi.App {
	type result struct {
		ItemID int `json:"item_id"`
		Item
		Q string `json:"q,omitempty"`
	}
	app := fastapi.New()
	fastapi.Put(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID int     `path:"item_id"`
		Item   Item    `body:""`
		Q      *string `query:"q"`
	}) (any, error) {
		r := result{ItemID: in.ItemID, Item: in.Item}
		if in.Q != nil {
			r.Q = *in.Q
		}
		return r, nil
	}, fastapi.Name("update_item"))
	return app
}

var tutorials = map[string]func() *fastapi.App{
	"001": tutorial001, "002": tutorial002, "003": tutorial003, "004": tutorial004,
}

func main() {
	uvicorn.Main(tutorials["004"]())
}
