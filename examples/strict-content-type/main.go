// Command strict-content-type ports the FastAPI advanced page "Strict Content-Type
// Checking" (docs/en/docs/advanced/strict-content-type.md,
// docs_src/strict_content_type/tutorial001.py). The golden files compare the app with
// the real FastAPI (compat/cases/strict-content-type/001, see main_test.go).
//
// By default a body is read as JSON only when the request says Content-Type:
// application/json (or application/*+json). StrictContentType(false) reads a body
// without a Content-Type as JSON too; a different Content-Type (text/plain) is still
// not JSON.
//
//	go run ./examples/strict-content-type
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// Item is
//
//	class Item(BaseModel):
//	    name: str
//	    price: float
//
//docs:start item
type Item struct {
	Name  string  `json:"name"`
	Price float64 `json:"price"`
}

//docs:end item

// tutorial001: app = FastAPI(strict_content_type=False).
//
//docs:start tutorial001
func tutorial001() *fastapi.App {
	app := fastapi.New(fastapi.StrictContentType(false))
	fastapi.Post(app, "/items/", func(ctx context.Context, in struct {
		Item Item `body:""`
	}) (any, error) {
		return in.Item, nil
	}, fastapi.Name("create_item"))
	return app
}

//docs:end tutorial001

var tutorials = map[string]func() *fastapi.App{"001": tutorial001}

func main() {
	uvicorn.Main(tutorial001())
}
