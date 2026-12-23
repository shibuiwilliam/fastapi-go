// Command request-forms ports the FastAPI tutorial page "Form Data"
// (docs/en/docs/tutorial/request-forms.md, docs_src/request_forms/tutorial001.py
// and tutorial002.py).
//
// A form field is a struct field with the form tag. The body is read as
// application/x-www-form-urlencoded (or multipart/form-data) and a field that is
// missing or empty is reported as "missing" (422), exactly as FastAPI does.
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// tutorial001 is
//
//	@app.post("/login/")
//	async def login(username: Annotated[str, Form()], password: Annotated[str, Form()]):
//	    return {"username": username}
//
//docs:start tutorial001
func tutorial001() *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app, "/login/", func(ctx context.Context, in struct {
		Username string `form:"username"`
		Password string `form:"password"`
	}) (any, error) {
		return map[string]any{"username": in.Username}, nil
	}, fastapi.Name("login"))
	return app
}

//docs:end tutorial001

// tutorial002 is a boolean form field with a default (HTML checkboxes send
// nothing when unchecked):
//
//	async def update_preferences(subscribe: Annotated[bool, Form()] = False)
//
//docs:start tutorial002
func tutorial002() *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app, "/preferences/", func(ctx context.Context, in struct {
		Subscribe bool `form:"subscribe" default:"false"`
	}) (any, error) {
		return map[string]any{"subscribe": in.Subscribe}, nil
	}, fastapi.Name("update_preferences"))
	return app
}

//docs:end tutorial002

// tutorials maps the tutorial number to its app; a "-non-an" twin is the same
// tutorial written without Annotated, which is the same app in Go.
var tutorials = map[string]func() *fastapi.App{
	"001": tutorial001, "001-non-an": tutorial001, "002": tutorial002, "002-non-an": tutorial002,
}

func main() {
	uvicorn.Main(tutorials["001"]())
}
