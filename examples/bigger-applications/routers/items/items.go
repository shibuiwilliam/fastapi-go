// Package items is the items router of the bigger-applications example
// (docs_src/bigger_applications/app/routers/items.py).
package items

import (
	"context"
	"net/http"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/examples/bigger-applications/dependencies"
)

var fakeItemsDB = map[string]map[string]string{
	"plumbus": {"name": "Plumbus"},
	"gun":     {"name": "Portal Gun"},
}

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
	r := fastapi.NewRouter(
		fastapi.Prefix("/items"),
		fastapi.Tags("items"),
		fastapi.Dependencies(fastapi.Dep[dependencies.TokenHeader]()),
		fastapi.Responses(map[string]fastapi.ResponseSpec{"404": {Description: "Not found"}}),
	)
	fastapi.Get(r, "/", readItems)
	fastapi.Get(r, "/{item_id}", readItem)
	fastapi.Put(r, "/{item_id}", updateItem,
		fastapi.Tags("custom"),
		fastapi.Responses(map[string]fastapi.ResponseSpec{"403": {Description: "Operation forbidden"}}),
	)
	return r
}

// ItemIDIn is the input shared by the item operations.
type ItemIDIn struct {
	ItemID string `path:"item_id"`
}

func readItems(ctx context.Context, _ struct{}) (any, error) {
	return fakeItemsDB, nil
}

func readItem(ctx context.Context, in ItemIDIn) (any, error) {
	item, ok := fakeItemsDB[in.ItemID]
	if !ok {
		return nil, fastapi.NewHTTPException(http.StatusNotFound, "Item not found")
	}
	return map[string]string{"name": item["name"], "item_id": in.ItemID}, nil
}

func updateItem(ctx context.Context, in ItemIDIn) (any, error) {
	if in.ItemID != "plumbus" {
		return nil, fastapi.NewHTTPException(http.StatusForbidden, "You can only update the item: plumbus")
	}
	return map[string]string{"item_id": in.ItemID, "name": "The great Plumbus"}, nil
}
