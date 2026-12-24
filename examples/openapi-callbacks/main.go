// Command openapi-callbacks ports the FastAPI advanced page "OpenAPI Callbacks"
// (docs/en/docs/advanced/openapi-callbacks.md, docs_src/openapi_callbacks/tutorial001.py).
//
// A callback documents the request that YOUR API will send to the API of another
// developer ("the external API"). It is documentation only: nothing here serves or sends
// it. FastAPI collects the routes of a throwaway APIRouter and puts them in the
// "callbacks" of the operation; here the router is a fastapi.NewRouter whose routes are
// handed to the Callbacks option. The path of a callback route is an OpenAPI runtime
// expression ("{$callback_url}/invoices/{$request.body.id}"), which is not a path
// that can be served, and the router is never included in the app, so a request to
// it answers 404.
//
// The golden files compare the app with the real FastAPI (compat/cases/openapi-callbacks/001,
// see main_test.go). The query parameter callback_url is HttpUrl | None, which is a
// *fastapi.HTTPURL in Go.
//
//	go run ./examples/openapi-callbacks
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// Invoice, InvoiceEvent and InvoiceEventReceived are the pydantic models
//
//	class Invoice(BaseModel):
//	    id: str
//	    title: str | None = None
//	    customer: str
//	    total: float
//
//	class InvoiceEvent(BaseModel):
//	    description: str
//	    paid: bool
//
//	class InvoiceEventReceived(BaseModel):
//	    ok: bool
//
//docs:start models
type Invoice struct {
	ID       string  `json:"id"`
	Title    *string `json:"title"`
	Customer string  `json:"customer"`
	Total    float64 `json:"total"`
}

type InvoiceEvent struct {
	Description string `json:"description"`
	Paid        bool   `json:"paid"`
}

type InvoiceEventReceived struct {
	OK bool `json:"ok"`
}

//docs:end models

// invoicesCallbackRouter holds the callback route: the request that the API sends to the
// external developer's URL when the invoice event happens. The handler is never called
// (it exists only to give the operation its parameters and its response model).
//
//docs:start callback-router
func invoicesCallbackRouter() *fastapi.APIRouter {
	router := fastapi.NewRouter()
	fastapi.Post(router, "{$callback_url}/invoices/{$request.body.id}",
		func(ctx context.Context, in struct {
			Body InvoiceEvent `body:""`
		}) (any, error) {
			return nil, nil
		},
		fastapi.Name("invoice_notification"),
		fastapi.ResponseModel[InvoiceEventReceived]())
	return router
}

//docs:end callback-router

// description is the docstring of create_invoice (the operation's description).
const description = `Create an invoice.

This will (let's imagine) let the API user (some external developer) create an
invoice.

And this path operation will:

* Send the invoice to the client.
* Collect the money from the client.
* Send a notification back to the API user (the external developer), as a callback.
    * At this point is that the API will somehow send a POST request to the
        external API with the notification of the invoice event
        (e.g. "payment successful").`

// tutorial001: callbacks=invoices_callback_router.routes.
//
//docs:start tutorial001
func tutorial001() *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app, "/invoices/", func(ctx context.Context, in struct {
		Invoice     Invoice          `body:""`
		CallbackURL *fastapi.HTTPURL `query:"callback_url"`
	}) (any, error) {
		// Send the invoice, collect the money, send the notification (the callback)
		return map[string]string{"msg": "Invoice received"}, nil
	}, fastapi.Name("create_invoice"),
		fastapi.Description(description),
		fastapi.Callbacks(invoicesCallbackRouter()))
	return app
}

//docs:end tutorial001

// tutorials maps the tutorial number to its app.
var tutorials = map[string]func() *fastapi.App{"001": tutorial001}

func main() {
	uvicorn.Main(tutorial001())
}
