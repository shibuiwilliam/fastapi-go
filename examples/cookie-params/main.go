// Command cookie-params ports the FastAPI tutorial page "Cookie Parameters"
// (docs/en/docs/tutorial/cookie-params.md, docs_src/cookie_params/tutorial001.py).
// The golden files compare the app with the real FastAPI
// (compat/cases/cookie-params/001 and 001-non-an, see main_test.go).
//
//	go run ./examples/cookie-params
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// tutorial001: ads_id: Annotated[str | None, Cookie()] = None.
func tutorial001() *fastapi.App {
	//docs:start route
	type result struct {
		AdsID *string `json:"ads_id"`
	}
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		AdsID *string `cookie:"ads_id"`
	}) (any, error) {
		return result{in.AdsID}, nil
	}, fastapi.Name("read_items"))
	//docs:end route
	return app
}

// tutorials maps the tutorial number to its app; "001-non-an" is the same
// tutorial written without Annotated, which is the same app in Go.
var tutorials = map[string]func() *fastapi.App{"001": tutorial001, "001-non-an": tutorial001}

func main() {
	uvicorn.Main(tutorial001())
}
