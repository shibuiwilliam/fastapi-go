// Command response-directly ports the FastAPI tutorial page "Return a Response
// Directly" (docs/en/docs/advanced/response-directly.md,
// docs_src/response_directly/tutorial00x.py).
//
// A handler that returns a Responder (a JSONResponse, a Response, ...) skips the
// response model: the response is written as it is.
//
//	go run ./examples/response-directly
package main

import (
	"context"
	"encoding/json"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/schema"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// Item is the pydantic model
//
//	class Item(BaseModel):
//	    title: str
//	    timestamp: datetime
//	    description: str | None = None
//
//docs:start item
type Item struct {
	Title       string    `json:"title"`
	Timestamp   time.Time `json:"timestamp"`
	Description *string   `json:"description"`
}

//docs:end item

// tutorial001: jsonable_encoder turns the model into JSON-compatible data (a datetime
// becomes a string), which a JSONResponse renders.
//
//docs:start tutorial001
func tutorial001() *fastapi.App {
	app := fastapi.New()
	fastapi.Put(app, "/items/{id}", func(ctx context.Context, in struct {
		ID   string `path:"id"`
		Item Item   `body:""`
	}) (*fastapi.JSONResponse, error) {
		// jsonable_encoder(item): AppendJSONable writes the members in the order of the
		// model, as Python's dict has them (JSONableEncoder returns a map, which has none).
		data, err := schema.AppendJSONable(nil, in.Item)
		if err != nil {
			return nil, err
		}
		return fastapi.NewJSONResponse(0, json.RawMessage(data)), nil
	}, fastapi.Name("update_item"))
	return app
}

//docs:end tutorial001

// tutorial002: a Response with a media type of its own.
//
//docs:start tutorial002
func tutorial002() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/legacy/", func(ctx context.Context, in struct{}) (*fastapi.Response, error) {
		data := `<?xml version="1.0"?>
    <shampoo>
    <Header>
        Apply shampoo here.
    </Header>
    <Body>
        You'll have to use soap here.
    </Body>
    </shampoo>
    `
		return fastapi.NewResponse(0, []byte(data), "application/xml"), nil
	}, fastapi.Name("get_legacy_data"))
	return app
}

//docs:end tutorial002

var tutorials = map[string]func() *fastapi.App{"001": tutorial001, "002": tutorial002}

func main() {
	uvicorn.Main(tutorial001())
}
