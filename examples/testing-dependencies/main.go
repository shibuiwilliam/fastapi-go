// Command testing-dependencies ports the FastAPI page "Testing Dependencies with
// Overrides" (docs/en/docs/advanced/testing-dependencies.md,
// docs_src/dependency_testing/tutorial001.py).
//
// A dependency is replaced for a test by registering another provider of the same type
// with fastapi.Override (Python: app.dependency_overrides[original] = override). The
// override is app-wide and has its own parameters, which are resolved like those of any
// provider; main_test.go shows it.
//
//	go run ./examples/testing-dependencies --port 8000
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// CommonParameters is the dict that common_parameters returns: its own named type, so
// that the dependency is identified by it (the Python function identifies it).
type CommonParameters struct {
	Q     *string `json:"q"`
	Skip  int     `json:"skip"`
	Limit int     `json:"limit"`
}

// commonParametersIn is the parameters of common_parameters:
//
//	async def common_parameters(q: str | None = None, skip: int = 0, limit: int = 100)
type commonParametersIn struct {
	Q     *string `query:"q"`
	Skip  int     `query:"skip" default:"0"`
	Limit int     `query:"limit" default:"100"`
}

func commonParameters(ctx context.Context, in commonParametersIn) (CommonParameters, error) {
	return CommonParameters(in), nil
}

// Page is the answer of both endpoints. The handlers return it as any, because the
// Python functions have no return annotation: the response schema in OpenAPI is empty,
// not a Page model.
type Page struct {
	Message string           `json:"message"`
	Params  CommonParameters `json:"params"`
}

type commonIn struct {
	Commons CommonParameters `depends:""`
}

func readItems(ctx context.Context, in commonIn) (any, error) {
	return Page{Message: "Hello Items!", Params: in.Commons}, nil
}

func readUsers(ctx context.Context, in commonIn) (any, error) {
	return Page{Message: "Hello Users!", Params: in.Commons}, nil
}

func newApp() *fastapi.App {
	app := fastapi.New()
	fastapi.Provide(app, commonParameters)
	fastapi.Get(app, "/items/", readItems, fastapi.Name("read_items"))
	fastapi.Get(app, "/users/", readUsers, fastapi.Name("read_users"))
	return app
}

func main() {
	uvicorn.Main(newApp())
}
