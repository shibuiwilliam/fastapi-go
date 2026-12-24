// Command templates ports the FastAPI tutorial page "Templates"
// (docs/en/docs/advanced/templates.md, docs_src/templates/tutorial001.py and
// tutorial002.py). The golden files compare each app with the real FastAPI
// (compat/cases/templates/NNN, see main_test.go).
//
// The templates are Go html/template files (templates/item.html and item_path.html), not
// Jinja2: the syntax differs, and so does the escaping (html/template escapes by context).
// They produce the same pages as the Jinja2 templates of the tutorial for the values that
// the scenarios use. url_for is Starlette's: tutorial001 writes the absolute URL, tutorial002
// only its path.
//
//	go run ./examples/templates
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/staticfiles"
	"github.com/shibuiwilliam/fastapi-go/templating"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// newApp serves GET /items/{id} with the template name (item.html or item_path.html);
// the static files and the templates are in the directories given.
//
//docs:start app
func newApp(staticDir, templatesDir, name string) *fastapi.App {
	app := fastapi.New()
	app.Mount("/static", staticfiles.New(staticfiles.Dir(staticDir)), fastapi.Name("static"))
	tpl := templating.NewDir(templatesDir)
	fastapi.Get(app, "/items/{id}", func(ctx context.Context, in struct {
		Request *fastapi.Request
		ID      string `path:"id"`
	}) (*templating.TemplateResponse, error) {
		return tpl.TemplateResponse(in.Request, name, map[string]any{"id": in.ID})
	}, fastapi.Name("read_item"), fastapi.ResponseClass[fastapi.HTMLResponse]())
	return app
}

//docs:end app

func main() {
	uvicorn.Main(newApp("static", "templates", "item.html"))
}
