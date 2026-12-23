package staticfiles_test

import (
	"embed"
	"fmt"
	"io/fs"
	"net/http/httptest"

	"github.com/shibuiwilliam/fastapi-go/staticfiles"
)

//go:embed testdata/site
var site embed.FS

// FastAPI: app.mount("/static", StaticFiles(directory="static"), name="static").
// In an app that is app.Mount("/static", staticfiles.New(staticfiles.Dir("static")),
// fastapi.Name("static")).
func ExampleNew() {
	h := staticfiles.New(staticfiles.Dir("testdata/site"))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/index.html", nil))
	fmt.Println(rec.Code, rec.Body.String())
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/missing.html", nil))
	fmt.Println(rec.Code, rec.Body.String())
	// Output:
	// 200 <h1>embedded</h1>
	//
	// 404 Not Found
}

// Serving an embedded site in HTML mode. Give ModTime the build time so that
// every replica sends the same ETag.
func ExampleFS() {
	sub, err := fs.Sub(site, "testdata/site")
	if err != nil {
		panic(err)
	}
	h := staticfiles.New(staticfiles.FS(sub), staticfiles.HTML(true))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	fmt.Println(rec.Code, rec.Header().Get("Content-Type"))
	// Output: 200 text/html; charset=utf-8
}
