package staticfiles_test

import (
	"embed"
	"io/fs"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/staticfiles"
)

//go:embed testdata/site
var site embed.FS

// FastAPI: app.mount("/static", StaticFiles(directory="static"), name="static").
func ExampleNew() {
	app := fastapi.New()
	app.Mount("/static", staticfiles.New(staticfiles.Dir("static")), fastapi.Name("static"))
}

// Serving an embedded site in HTML mode.
func ExampleFS() {
	sub, err := fs.Sub(site, "testdata/site")
	if err != nil {
		panic(err)
	}
	app := fastapi.New()
	app.Mount("/", staticfiles.New(staticfiles.FS(sub), staticfiles.HTML(true)))
}
