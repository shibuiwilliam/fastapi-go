// Package items is the items router of the bigger-applications example
// (docs_src/bigger_applications/app/routers/items.py).
package items

import (
	"context"
	"net/http"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/examples/bigger-applications/dependencies"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// fakeItemsDB is a dict, so its order is the order of insertion (plumbus, gun):
// an ordered object keeps it in the JSON of the "read_items" response.
//
//docs:start ordered-dict
var fakeItemsDB = schema.NewObject(
	schema.Member{Key: "plumbus", Value: map[string]string{"name": "Plumbus"}},
	schema.Member{Key: "gun", Value: map[string]string{"name": "Portal Gun"}},
)

//docs:end ordered-dict

var itemNames = map[string]string{"plumbus": "Plumbus", "gun": "Portal Gun"}

// Router returns the router
//
//	router = APIRouter(
//	    prefix="/items",
//	    tags=["items"],
//	    dependencies=[Depends(get_token_header)],
//	    responses={404: {"description": "Not found"}},
//	)
//
// A constructor (instead of a package-level variable) keeps the router free of
// global state, so tests can build independent apps.
func Router() *fastapi.APIRouter {
	//docs:start router-options
	r := fastapi.NewRouter(
		fastapi.Prefix("/items"),
		fastapi.Tags("items"),
		fastapi.Dependencies(fastapi.Dep[dependencies.TokenHeader]()),
		fastapi.Responses(map[string]fastapi.ResponseSpec{"404": {Description: "Not found"}}),
	)
	//docs:end router-options
	fastapi.Get(r, "/", readItems)
	fastapi.Get(r, "/{item_id}", readItem)
	//docs:start put-route
	fastapi.Put(r, "/{item_id}", updateItem,
		fastapi.Tags("custom"),
		fastapi.Responses(map[string]fastapi.ResponseSpec{"403": {Description: "Operation forbidden"}}),
	)
	//docs:end put-route
	return r
}

// ItemIDIn is the input shared by the item operations.
type ItemIDIn struct {
	ItemID string `path:"item_id"`
}

func readItems(ctx context.Context, _ struct{}) (any, error) {
	return fakeItemsDB, nil
}

//docs:start read-item
func readItem(ctx context.Context, in ItemIDIn) (any, error) {
	name, ok := itemNames[in.ItemID]
	if !ok {
		return nil, fastapi.NewHTTPException(http.StatusNotFound, "Item not found")
	}
	// {"name": ..., "item_id": ...}: a struct keeps the order of the dict.
	return struct {
		Name   string `json:"name"`
		ItemID string `json:"item_id"`
	}{name, in.ItemID}, nil
}

//docs:end read-item

func updateItem(ctx context.Context, in ItemIDIn) (any, error) {
	if in.ItemID != "plumbus" {
		return nil, fastapi.NewHTTPException(http.StatusForbidden, "You can only update the item: plumbus")
	}
	return map[string]string{"item_id": in.ItemID, "name": "The great Plumbus"}, nil
}
