// Command additional-responses ports the FastAPI advanced page "Additional Responses in
// OpenAPI" (docs/en/docs/advanced/additional-responses.md,
// docs_src/additional_responses/tutorial001.py - tutorial004.py).
//
// The responses= argument of a path operation is the Responses option: a map from the
// status code (or "4XX", "default") to a ResponseSpec. A ResponseSpec only documents the
// response: it adds the entry to the OpenAPI document, and the handler still has to
// return it (here, with fastapi.NewJSONResponse). Model is the type of the body
// (a reflect.Type, as the type of a Go value is not a value), Description and Content
// are the same keys as in FastAPI; the Content of the main response (200) is merged with
// the one that the response model makes.
//
// The keys of one Responses call are written in sorted order (a Go map has no order);
// FastAPI writes the main response first and the others in the order of the dict. Tutorial
// 004 therefore calls Responses once per status code, in the order of the Python dict.
//
// Every Python tutorial file is one app constructor here; tutorials maps the tutorial
// number to it. The golden files compare each app with the real FastAPI
// (compat/cases/additional-responses/NNN, see main_test.go). image.png is the file
// that tutorials 002 and 004 send.
//
//	go run ./examples/additional-responses
package main

import (
	"context"
	"net/http"
	"reflect"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// Item is the response model
//
//	class Item(BaseModel):
//	    id: str
//	    value: str
//
//docs:start item
type Item struct {
	ID    string `json:"id"`
	Value string `json:"value"`
}

//docs:end item

// Message is the model of the 404 response
//
//	class Message(BaseModel):
//	    message: str
//
//docs:start message
type Message struct {
	Message string `json:"message"`
}

//docs:end message

// tutorial001: responses={404: {"model": Message}}.
//
//docs:start tutorial001
func tutorial001() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID string `path:"item_id"`
	}) (any, error) {
		if in.ItemID == "foo" {
			return Item{ID: "foo", Value: "there goes my hero"}, nil
		}
		return fastapi.NewJSONResponse(http.StatusNotFound, Message{"Item not found"}), nil
	}, fastapi.Name("read_item"), fastapi.ResponseModel[Item](),
		fastapi.Responses(map[string]fastapi.ResponseSpec{
			"404": {Model: reflect.TypeFor[Message]()},
		}))
	return app
}

//docs:end tutorial001

// readItemOrImage is the handler of tutorials 002 and 004: with ?img=true it sends the
// file, otherwise the item. A FileResponse is not checked against the response model.
//
//docs:start read-item-or-image
func readItemOrImage(ctx context.Context, in struct {
	ItemID string `path:"item_id"`
	Img    *bool  `query:"img"`
}) (any, error) {
	if in.Img != nil && *in.Img {
		resp := fastapi.NewFileResponse("image.png")
		resp.MediaType = "image/png"
		return resp, nil
	}
	return Item{ID: "foo", Value: "there goes my hero"}, nil
}

//docs:end read-item-or-image

// tutorial002: the 200 response can also be an image/png.
//
//docs:start tutorial002
func tutorial002() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/{item_id}", readItemOrImage,
		fastapi.Name("read_item"), fastapi.ResponseModel[Item](),
		fastapi.Responses(map[string]fastapi.ResponseSpec{
			"200": {
				Description: "Return the JSON item or an image.",
				Content:     map[string]any{"image/png": map[string]any{}},
			},
		}))
	return app
}

//docs:end tutorial002

// tutorial003: a description for 404, and a description and an example for 200.
//
//docs:start tutorial003
func tutorial003() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID string `path:"item_id"`
	}) (any, error) {
		if in.ItemID == "foo" {
			return Item{ID: "foo", Value: "there goes my hero"}, nil
		}
		return fastapi.NewJSONResponse(http.StatusNotFound, Message{"Item not found"}), nil
	}, fastapi.Name("read_item"), fastapi.ResponseModel[Item](),
		fastapi.Responses(map[string]fastapi.ResponseSpec{
			"404": {Model: reflect.TypeFor[Message](), Description: "The item was not found"},
			"200": {
				Description: "Item requested by ID",
				Content: map[string]any{
					"application/json": map[string]any{
						"example": map[string]any{"id": "bar", "value": "The bar tenders"},
					},
				},
			},
		}))
	return app
}

//docs:end tutorial003

// tutorial004: shared responses. The Python dict is {**responses, 200: {...}}; the
// order of its keys is the order of the entries in the document, so each status code
// gets its own Responses call, in that order.
//
//docs:start tutorial004
func tutorial004() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/{item_id}", readItemOrImage,
		fastapi.Name("read_item"), fastapi.ResponseModel[Item](),
		fastapi.Responses(map[string]fastapi.ResponseSpec{"404": {Description: "Item not found"}}),
		fastapi.Responses(map[string]fastapi.ResponseSpec{"302": {Description: "The item was moved"}}),
		fastapi.Responses(map[string]fastapi.ResponseSpec{"403": {Description: "Not enough privileges"}}),
		fastapi.Responses(map[string]fastapi.ResponseSpec{
			"200": {Content: map[string]any{"image/png": map[string]any{}}},
		}))
	return app
}

//docs:end tutorial004

// tutorials maps the tutorial number to its app.
var tutorials = map[string]func() *fastapi.App{
	"001": tutorial001, "002": tutorial002, "003": tutorial003, "004": tutorial004,
}

func main() {
	uvicorn.Main(tutorial001())
}
