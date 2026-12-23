// Command first-steps ports the FastAPI tutorial page "First Steps"
// (docs/en/docs/tutorial/first-steps.md, docs_src/first_steps/tutorial001.py).
//
//	go run ./examples/first-steps --port 8000
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// root is FastAPI's
//
//	@app.get("/")
//	async def root():
//	    return {"message": "Hello World"}
//
// The Python endpoint has no return annotation, so it has no response model and
// its OpenAPI response schema is {}. Out = any reproduces that. A typed result
// (for example a Message struct) would add a response model and a schema.
func root(ctx context.Context, _ struct{}) (any, error) {
	return map[string]string{"message": "Hello World"}, nil
}

func newApp() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/", root) // name "root", summary "Root", operationId "root__get"
	return app
}

func main() {
	uvicorn.Main(newApp())
}
