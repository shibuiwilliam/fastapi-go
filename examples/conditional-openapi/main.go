// Command conditional-openapi ports the how-to page "Conditional OpenAPI from Settings and
// Env Vars" (docs/en/docs/how-to/conditional-openapi.md, docs_src/conditional_openapi/tutorial001.py).
//
// The URL of the OpenAPI document comes from the environment variable OPENAPI_URL; an empty
// value disables the document and, with it, /docs and /redoc:
//
//	go run ./examples/conditional-openapi --port 8000                # docs are on
//	OPENAPI_URL= go run ./examples/conditional-openapi --port 8000   # docs are off
package main

import (
	"context"
	"log"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/settings"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// Settings is
//
//	class Settings(BaseSettings):
//	    openapi_url: str = "/openapi.json"
//
//docs:start settings
type Settings struct {
	OpenAPIURL string `env:"OPENAPI_URL" default:"/openapi.json"` // the name derived from OpenAPIURL would be OPEN_APIURL
}

//docs:end settings

// root is
//
//	@app.get("/")
//	def root():
//	    return {"message": "Hello World"}
//
//docs:start root
func root(ctx context.Context, _ struct{}) (any, error) {
	return map[string]string{"message": "Hello World"}, nil
}

//docs:end root

// newApp is app = FastAPI(openapi_url=settings.openapi_url).
//
//docs:start app
func newApp(s Settings) *fastapi.App {
	app := fastapi.New(fastapi.OpenAPIURL(s.OpenAPIURL))
	fastapi.Get(app, "/", root)
	return app
}

//docs:end app

//docs:start main
func main() {
	s, err := settings.Load[Settings]()
	if err != nil {
		log.Fatal(err)
	}
	uvicorn.Main(newApp(s))
}

//docs:end main
