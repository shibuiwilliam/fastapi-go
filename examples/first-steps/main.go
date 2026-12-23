// Command first-steps ports the FastAPI tutorial page "First Steps"
// (docs/en/docs/tutorial/first-steps.md, docs_src/first_steps/tutorial001.py).
//
//	go run ./examples/first-steps --port 8000
//
//docs:start imports
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

//docs:end imports

// root is FastAPI's
//
//	@app.get("/")
//	async def root():
//	    return {"message": "Hello World"}
//
// The Python endpoint has no return annotation, so it has no response model and
// its OpenAPI response schema is {}. Out = any reproduces that. A typed result
// (for example a Message struct) would add a response model and a schema.
//
//docs:start app
func root(ctx context.Context, _ struct{}) (any, error) {
	return map[string]string{"message": "Hello World"}, nil
}

func newApp() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/", root) // name "root", summary "Root", operationId "root__get"
	return app
}

//docs:end app

// tutorial003 is docs_src/first_steps/tutorial003.py: the same endpoint as a
// plain def. Go has no async/sync distinction, so the app is the same.
func tutorial003() *fastapi.App { return newApp() }

// tutorials maps the tutorial number to its app; compat/cases/first-steps/NNN
// holds the golden files (see main_test.go).
var tutorials = map[string]func() *fastapi.App{"001": newApp, "003": tutorial003}

//docs:start main
func main() {
	uvicorn.Main(newApp())
}

//docs:end main
