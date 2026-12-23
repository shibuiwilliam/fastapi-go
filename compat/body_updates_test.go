package compat_test

import (
	"context"
	"net/http"
	"sync"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// The Go port of cases/body-updates-spec/app.py (examples/body-updates is a package
// main, so the compat test carries its own copy of the port).

type Item struct {
	Name        fastapi.Opt[string]   `json:"name"`
	Description fastapi.Opt[string]   `json:"description"`
	Price       fastapi.Opt[float64]  `json:"price"`
	Tax         fastapi.Opt[float64]  `json:"tax" default:"10.5"`
	Tags        fastapi.Opt[[]string] `json:"tags" default:"[]"`
}

type buID struct {
	ID string `path:"item_id"`
}

type buBody struct {
	ID   string `path:"item_id"`
	Item Item   `body:""`
}

func bodyUpdatesApp() http.Handler {
	var mu sync.Mutex
	adapter, err := schema.NewTypeAdapter[Item]()
	if err != nil {
		panic(err)
	}
	items := map[string]Item{}
	for id, doc := range map[string]string{
		"foo": `{"name": "Foo", "price": 50.2}`,
		"bar": `{"name": "Bar", "description": "The bartenders", "price": 62, "tax": 20.2}`,
		"baz": `{"name": "Baz", "description": null, "price": 50.2, "tax": 10.5, "tags": []}`,
	} {
		if items[id], err = adapter.ValidateJSON([]byte(doc)); err != nil {
			panic(err)
		}
	}
	app := fastapi.New()
	fastapi.Get(app, "/items/{item_id}", func(_ context.Context, in buID) (Item, error) {
		mu.Lock()
		defer mu.Unlock()
		return items[in.ID], nil
	}, fastapi.Name("read_item"))
	fastapi.Put(app, "/items/{item_id}", func(_ context.Context, in buBody) (Item, error) {
		mu.Lock()
		defer mu.Unlock()
		items[in.ID] = in.Item
		return in.Item, nil
	}, fastapi.Name("replace_item"))
	fastapi.Patch(app, "/items/{item_id}", func(_ context.Context, in buBody) (Item, error) {
		mu.Lock()
		defer mu.Unlock()
		stored := items[in.ID]
		fastapi.ApplyPatch(&stored, in.Item)
		items[in.ID] = stored
		return stored, nil
	}, fastapi.Name("update_item"))
	return app
}

func init() { apps["body-updates-spec"] = bodyUpdatesApp }
