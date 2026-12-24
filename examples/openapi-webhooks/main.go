// Command openapi-webhooks ports the FastAPI advanced page "OpenAPI Webhooks"
// (docs/en/docs/advanced/openapi-webhooks.md, docs_src/openapi_webhooks/tutorial001.py).
//
// A webhook is a request that your API sends to the URL that your users register; the
// OpenAPI document describes it under "webhooks" so that they know what to expect. The
// webhook routes are registered on app.Webhooks() (FastAPI: app.webhooks), a router that
// is only read for the document: its routes are not served, so a request to
// /new-subscription answers 404. The "path" of a webhook route is its name.
//
// The golden files compare the app with the real FastAPI
// (compat/cases/openapi-webhooks/001, see main_test.go).
//
//	go run ./examples/openapi-webhooks
package main

import (
	"context"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// Subscription is the pydantic model
//
//	class Subscription(BaseModel):
//	    username: str
//	    monthly_fee: float
//	    start_date: datetime
//
//docs:start subscription
type Subscription struct {
	Username   string    `json:"username"`
	MonthlyFee float64   `json:"monthly_fee"`
	StartDate  time.Time `json:"start_date"`
}

//docs:end subscription

// tutorial001: @app.webhooks.post("new-subscription"). The docstring is the description.
//
//docs:start tutorial001
func tutorial001() *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app.Webhooks(), "new-subscription", func(ctx context.Context, in struct {
		Body Subscription `body:""`
	}) (any, error) {
		return nil, nil
	}, fastapi.Name("new_subscription"),
		fastapi.Description("When a new user subscribes to your service we'll send you a POST request with this\n"+
			"data to the URL that you register for the event `new-subscription` in the dashboard."))

	fastapi.Get(app, "/users/", func(ctx context.Context, _ struct{}) (any, error) {
		return []string{"Rick", "Morty"}, nil
	}, fastapi.Name("read_users"))
	return app
}

//docs:end tutorial001

// tutorials maps the tutorial number to its app.
var tutorials = map[string]func() *fastapi.App{"001": tutorial001}

func main() {
	uvicorn.Main(tutorial001())
}
