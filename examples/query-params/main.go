// Command query-params ports the FastAPI tutorial page "Query Parameters"
// (docs/en/docs/tutorial/query-params.md, docs_src/query_params/tutorial00x.py).
//
// Every Python tutorial file is one app constructor here; tutorials maps the
// tutorial number to it. The golden files compare each app with the real
// FastAPI (compat/cases/query-params/NNN, see main_test.go).
//
//	go run ./examples/query-params
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/schema"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

//docs:start fake-db
type fakeItem struct {
	ItemName string `json:"item_name"`
}

var fakeItemsDB = []fakeItem{{"Foo"}, {"Bar"}, {"Baz"}}

//docs:end fake-db

// tutorial001: skip: int = 0, limit: int = 10, and the Python slice
// fake_items_db[skip : skip + limit] (negative indexes count from the end,
// out-of-range bounds are clamped).
//
//docs:start tutorial001
func tutorial001() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Skip  int `query:"skip" default:"0"`
		Limit int `query:"limit" default:"10"`
	}) (any, error) {
		return pySlice(fakeItemsDB, in.Skip, in.Skip+in.Limit), nil
	}, fastapi.Name("read_item"))
	return app
}

//docs:end tutorial001

// pySlice is s[start:stop] with Python's semantics.
func pySlice[T any](s []T, start, stop int) []T {
	clamp := func(i int) int {
		if i < 0 {
			i += len(s)
		}
		return max(0, min(i, len(s)))
	}
	start, stop = clamp(start), clamp(stop)
	if start >= stop {
		return []T{}
	}
	return s[start:stop]
}

// tutorial002: q: str | None = None. The dict only gets "q" when it is
// non-empty ("if q:").
//
//docs:start tutorial002
func tutorial002() *fastapi.App {
	type result struct {
		ItemID string `json:"item_id"`
		Q      string `json:"q,omitempty"`
	}
	app := fastapi.New()
	fastapi.Get(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID string  `path:"item_id"`
		Q      *string `query:"q"`
	}) (any, error) {
		r := result{ItemID: in.ItemID}
		if in.Q != nil {
			r.Q = *in.Q
		}
		return r, nil
	}, fastapi.Name("read_item"))
	return app
}

//docs:end tutorial002

const longDescription = "This is an amazing item that has a long description"

// itemWithDescription builds the dict the tutorials 003 and 004 return:
// item_id, [owner_id], [q], [description]. A dict keeps insertion order, which
// *schema.Object reproduces.
func itemWithDescription(itemID string, ownerID *int, q *string, short bool) *schema.Object {
	item := schema.NewObject(schema.Member{Key: "item_id", Value: itemID})
	if ownerID != nil {
		item.Set("owner_id", *ownerID)
	}
	if q != nil && *q != "" {
		item.Set("q", *q)
	}
	if !short {
		item.Set("description", longDescription)
	}
	return item
}

// tutorial003: q: str | None = None, short: bool = False.
//
//docs:start tutorial003
func tutorial003() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID string  `path:"item_id"`
		Q      *string `query:"q"`
		Short  bool    `query:"short" default:"false"`
	}) (any, error) {
		return itemWithDescription(in.ItemID, nil, in.Q, in.Short), nil
	}, fastapi.Name("read_item"))
	return app
}

//docs:end tutorial003

// tutorial004: several path parameters and query parameters.
//
//docs:start tutorial004
func tutorial004() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/users/{user_id}/items/{item_id}", func(ctx context.Context, in struct {
		UserID int     `path:"user_id"`
		ItemID string  `path:"item_id"`
		Q      *string `query:"q"`
		Short  bool    `query:"short" default:"false"`
	}) (any, error) {
		return itemWithDescription(in.ItemID, &in.UserID, in.Q, in.Short), nil
	}, fastapi.Name("read_user_item"))
	return app
}

//docs:end tutorial004

// tutorial005: needy: str is a required query parameter.
//
//docs:start tutorial005
func tutorial005() *fastapi.App {
	type result struct {
		ItemID string `json:"item_id"`
		Needy  string `json:"needy"`
	}
	app := fastapi.New()
	fastapi.Get(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID string `path:"item_id"`
		Needy  string `query:"needy"`
	}) (any, error) {
		return result{in.ItemID, in.Needy}, nil
	}, fastapi.Name("read_user_item"))
	return app
}

//docs:end tutorial005

// tutorial006: needy: str (required), skip: int = 0, limit: int | None = None.
//
//docs:start tutorial006
func tutorial006() *fastapi.App {
	type result struct {
		ItemID string `json:"item_id"`
		Needy  string `json:"needy"`
		Skip   int    `json:"skip"`
		Limit  *int   `json:"limit"`
	}
	app := fastapi.New()
	fastapi.Get(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID string `path:"item_id"`
		Needy  string `query:"needy"`
		Skip   int    `query:"skip" default:"0"`
		Limit  *int   `query:"limit"`
	}) (any, error) {
		return result{in.ItemID, in.Needy, in.Skip, in.Limit}, nil
	}, fastapi.Name("read_user_item"))
	return app
}

//docs:end tutorial006

var tutorials = map[string]func() *fastapi.App{
	"001": tutorial001, "002": tutorial002, "003": tutorial003, "004": tutorial004,
	"005": tutorial005, "006": tutorial006,
}

func main() {
	uvicorn.Main(tutorials["006"]())
}
