// Command response-headers ports the FastAPI tutorial page "Response Headers"
// (docs/en/docs/advanced/response-headers.md, docs_src/response_headers/tutorial00x.py).
//
//	go run ./examples/response-headers
package main

import (
	"context"
	"net/http"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

//docs:start message
type message struct {
	Message string `json:"message"`
}

//docs:end message

// tutorial001: the headers of a response that the handler returns.
//
//docs:start tutorial001
func tutorial001() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/headers/", func(ctx context.Context, in struct{}) (*fastapi.JSONResponse, error) {
		resp := fastapi.NewJSONResponse(0, message{"Hello World"})
		resp.Headers = http.Header{"X-Cat-Dog": {"alone in the world"}, "Content-Language": {"en-US"}}
		return resp, nil
	}, fastapi.Name("get_headers"))
	return app
}

//docs:end tutorial001

// tutorial002: the headers of the injected *Response, which the framework adds to the
// response it builds from the result.
//
//docs:start tutorial002
func tutorial002() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/headers-and-object/", func(ctx context.Context, in struct {
		Response *fastapi.Response
	}) (any, error) {
		in.Response.Headers.Set("X-Cat-Dog", "alone in the world")
		return message{"Hello World"}, nil
	}, fastapi.Name("get_headers"))
	return app
}

//docs:end tutorial002

var tutorials = map[string]func() *fastapi.App{"001": tutorial001, "002": tutorial002}

func main() {
	uvicorn.Main(tutorial002())
}
