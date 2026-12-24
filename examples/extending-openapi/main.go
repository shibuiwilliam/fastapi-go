// Command extending-openapi ports the how-to page "Extending OpenAPI"
// (docs/en/docs/how-to/extending-openapi.md, docs_src/extending_openapi/tutorial001.py).
//
// FastAPI replaces app.openapi with a function that generates the schema once with
// get_openapi, adds to it and keeps it in app.openapi_schema. In FastAPI Go the generator is
// replaced with App.SetOpenAPIFunc: the framework calls the function once per Build and keeps
// the result, so the function needs no cache of its own.
//
//	go run ./examples/extending-openapi --port 8000
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/openapi"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// readItems is
//
//	@app.get("/items/")
//	async def read_items():
//	    return [{"name": "Foo"}]
//
//docs:start read-items
func readItems(ctx context.Context, _ struct{}) (any, error) {
	return []map[string]string{{"name": "Foo"}}, nil
}

//docs:end read-items

// customOpenAPI is
//
//	def custom_openapi():
//	    if app.openapi_schema:
//	        return app.openapi_schema
//	    openapi_schema = get_openapi(title="Custom title", version="2.5.0",
//	        summary="This is a very custom OpenAPI schema",
//	        description="Here's a longer description of the custom **OpenAPI** schema",
//	        routes=app.routes)
//	    openapi_schema["info"]["x-logo"] = {"url": "https://fastapi.tiangolo.com/img/logo-margin/logo-teal.png"}
//	    app.openapi_schema = openapi_schema
//	    return app.openapi_schema
//
// GenerateOpenAPI is get_openapi(routes=app.routes); the document is the app's own, so
// the title, the version and the rest of the info are set on it afterwards.
//
//docs:start custom-openapi
func customOpenAPI(app *fastapi.App) (*openapi.Document, error) {
	doc, err := app.GenerateOpenAPI()
	if err != nil {
		return nil, err
	}
	doc.Info.Title = "Custom title"
	doc.Info.Version = "2.5.0"
	doc.Info.Summary = "This is a very custom OpenAPI schema"
	doc.Info.Description = "Here's a longer description of the custom **OpenAPI** schema"
	doc.Info.Extra = openapi.NewMap[any](1)
	doc.Info.Extra.Set("x-logo", map[string]any{
		"url": "https://fastapi.tiangolo.com/img/logo-margin/logo-teal.png",
	})
	return doc, nil
}

//docs:end custom-openapi

func newApp() *fastapi.App {
	//docs:start app
	app := fastapi.New()
	fastapi.Get(app, "/items/", readItems) // name "read_items"
	//docs:end app
	// FastAPI assigns app.openapi = custom_openapi; here the generator is replaced.
	//docs:start set
	app.SetOpenAPIFunc(customOpenAPI)
	//docs:end set
	return app
}

func main() { uvicorn.Main(newApp()) }
