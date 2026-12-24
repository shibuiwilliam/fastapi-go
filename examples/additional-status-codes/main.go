// Command additional-status-codes ports the FastAPI tutorial page "Additional
// Status Codes" (docs/en/docs/advanced/additional-status-codes.md,
// docs_src/additional_status_codes/tutorial001.py).
//
// A handler that returns a Responder (here a JSONResponse) sets the status code itself;
// the route's declared status (200 by default) applies to everything else.
//
//	go run ./examples/additional-status-codes
package main

import (
	"context"
	"net/http"
	"sync"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// item is the dict {"name": ..., "size": ...} of the tutorial.
//
//docs:start item
type item struct {
	Name *string `json:"name"`
	Size *int    `json:"size"`
}

//docs:end item

func text(s string) *string { return &s }
func number(n int) *int     { return &n }

// tutorial001 is
//
//	items = {"foo": {"name": "Fighters", "size": 6}, "bar": {"name": "Tenders", "size": 3}}
//
//	@app.put("/items/{item_id}")
//	async def upsert_item(item_id: str, name: Annotated[str | None, Body()] = None,
//	                      size: Annotated[int | None, Body()] = None): ...
//
// An item that exists is updated and returned with the default 200; a new one is
// returned in a JSONResponse with status 201. The two body fields are optional, so the
// body is {"name": ..., "size": ...} and may be missing.
//
//docs:start tutorial001
func tutorial001() *fastapi.App {
	var mu sync.Mutex
	items := map[string]*item{
		"foo": {text("Fighters"), number(6)},
		"bar": {text("Tenders"), number(3)},
	}
	app := fastapi.New()
	fastapi.Put(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID string  `path:"item_id"`
		Name   *string `body:""`
		Size   *int    `body:""`
	}) (any, error) {
		mu.Lock()
		defer mu.Unlock()
		if it, ok := items[in.ItemID]; ok {
			it.Name, it.Size = in.Name, in.Size
			return *it, nil
		}
		it := &item{in.Name, in.Size}
		items[in.ItemID] = it
		return fastapi.NewJSONResponse(http.StatusCreated, *it), nil
	}, fastapi.Name("upsert_item"))
	return app
}

//docs:end tutorial001

var tutorials = map[string]func() *fastapi.App{"001": tutorial001}

func main() {
	uvicorn.Main(tutorial001())
}
