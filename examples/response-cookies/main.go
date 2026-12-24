// Command response-cookies ports the FastAPI tutorial page "Response Cookies"
// (docs/en/docs/advanced/response-cookies.md, docs_src/response_cookies/tutorial00x.py).
//
// SetCookie writes the header the way Starlette's set_cookie does: Path defaults to "/"
// and SameSite to "lax".
//
//	go run ./examples/response-cookies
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

// tutorial001: a cookie on a response that the handler returns.
//
//docs:start tutorial001
func tutorial001() *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app, "/cookie/", func(ctx context.Context, in struct{}) (*fastapi.JSONResponse, error) {
		resp := fastapi.NewJSONResponse(0, message{"Come to the dark side, we have cookies"})
		resp.SetCookie(&http.Cookie{Name: "fakesession", Value: "fake-cookie-session-value"})
		return resp, nil
	}, fastapi.Name("create_cookie"))
	return app
}

//docs:end tutorial001

// tutorial002: a cookie on the injected *Response.
//
//docs:start tutorial002
func tutorial002() *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app, "/cookie-and-object/", func(ctx context.Context, in struct {
		Response *fastapi.Response
	}) (any, error) {
		in.Response.SetCookie(&http.Cookie{Name: "fakesession", Value: "fake-cookie-session-value"})
		return message{"Come to the dark side, we have cookies"}, nil
	}, fastapi.Name("create_cookie"))
	return app
}

//docs:end tutorial002

var tutorials = map[string]func() *fastapi.App{"001": tutorial001, "002": tutorial002}

func main() {
	uvicorn.Main(tutorial002())
}
