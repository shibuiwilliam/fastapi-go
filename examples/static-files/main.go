// Command static-files ports the FastAPI tutorial page "Static Files"
// (docs/en/docs/tutorial/static-files.md, docs_src/static_files/tutorial001.py). The
// golden files compare the app with the real FastAPI (compat/cases/static-files/001, see
// main_test.go; the files are in compat/cases/static-files/001/fixtures/static).
//
// app.mount("/static", StaticFiles(directory="static"), name="static") is Mount with a
// staticfiles handler. A mounted app is not part of the OpenAPI document.
//
//	go run ./examples/static-files
package main

import (
	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/staticfiles"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// newApp serves the files of dir under /static.
//
//docs:start static
func newApp(dir string) *fastapi.App {
	app := fastapi.New()
	app.Mount("/static", staticfiles.New(staticfiles.Dir(dir)), fastapi.Name("static"))
	return app
}

//docs:end static

func main() {
	uvicorn.Main(newApp("static"))
}
