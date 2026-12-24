// Command using-request-directly ports the FastAPI tutorial page "Using the Request
// Directly" (docs/en/docs/advanced/using-request-directly.md,
// docs_src/using_request_directly/tutorial001.py). The golden files compare the app with
// the real FastAPI (compat/cases/using-request-directly/001, see main_test.go).
//
// A *fastapi.Request field in the input struct is injected as it is (FastAPI: a
// parameter typed Request); the other fields are validated as usual.
//
//	go run ./examples/using-request-directly
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

//docs:start result
type result struct {
	ClientHost string `json:"client_host"`
	ItemID     string `json:"item_id"`
}

//docs:end result

//docs:start app
func newApp() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID  string           `path:"item_id"`
		Request *fastapi.Request // request.client.host
	}) (any, error) {
		return result{in.Request.Client().Host, in.ItemID}, nil
	}, fastapi.Name("read_root"))
	return app
}

//docs:end app

var tutorials = map[string]func() *fastapi.App{"001": newApp}

func main() {
	uvicorn.Main(newApp())
}
