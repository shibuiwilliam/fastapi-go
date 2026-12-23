// Command quickstart is the first API of the documentation: the pages "FastAPI
// Go" and "Quick Start" (docs/design/public-docs.md appendix A, rows ST-01 and
// ST-04) include it. It is the counterpart of the example on the first page of
// the FastAPI documentation (docs_src is not copied; the routes are the same: "/"
// and "/items/{item_id}").
//
// To run it from your own module, after "go mod init example.com/hello" and
// "go get github.com/shibuiwilliam/fastapi-go", save the file as main.go and
// run "go run .". Here, in this repository:
//
//	go run ./examples/quickstart
//
// Then open http://127.0.0.1:8000/items/5?q=somequery, and /docs for the
// interactive documentation that FastAPI Go builds from the types below.
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

//docs:start types

// Greeting is the response of "/". The type is the response model: it decides
// the JSON and the OpenAPI schema.
type Greeting struct {
	Hello string `json:"Hello"`
}

// Item is the response of "/items/{item_id}". A pointer is a value that can be
// null: q is null when the client sends no q.
type Item struct {
	ItemID int     `json:"item_id"`
	Q      *string `json:"q"`
}

//docs:end types

//docs:start handlers

// readRoot answers "/". A handler is a function from the input to the output
// and an error. This one needs no input.
func readRoot(ctx context.Context, _ struct{}) (Greeting, error) {
	return Greeting{Hello: "World"}, nil
}

// readItem answers "/items/{item_id}". The input is a struct: the fields and
// their tags say where each value comes from. item_id is in the path and must
// be an int; q is a query parameter that may be missing.
func readItem(ctx context.Context, in struct {
	ItemID int     `path:"item_id"`
	Q      *string `query:"q"`
}) (Item, error) {
	return Item{ItemID: in.ItemID, Q: in.Q}, nil
}

//docs:end handlers

// newApp builds the application. The tests and main use it.
func newApp() *fastapi.App {
	app := fastapi.New()

	//docs:start routes
	fastapi.Get(app, "/", readRoot)
	fastapi.Get(app, "/items/{item_id}", readItem)
	//docs:end routes

	return app
}

//docs:start main

func main() {
	uvicorn.Main(newApp())
}

//docs:end main
