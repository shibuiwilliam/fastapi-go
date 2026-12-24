package main

import (
	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/staticfiles"
)

// registerStatic is scenario 6: StaticFiles mounted at /static (Python:
// app.mount("/static", StaticFiles(directory=...), name="static")).
func registerStatic(app *fastapi.App, dir string) {
	app.Mount("/static", staticfiles.New(staticfiles.Dir(dir)), fastapi.Name("static"))
}
