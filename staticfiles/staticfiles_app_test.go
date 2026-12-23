package staticfiles_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/staticfiles"
)

// FastAPI's tutorial (docs_src/static_files/tutorial001.py):
// app.mount("/static", StaticFiles(directory="static"), name="static").
func TestMountedInApp(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "example.txt"), "<file content>")
	writeFile(t, filepath.Join(dir, "dir/index.html"), "<h1>Hello</h1>")
	app := fastapi.New()
	mount(t, app, "/static", staticfiles.New(staticfiles.Dir(dir), staticfiles.HTML(true)))

	do(t, app, "GET", "/static/example.txt").want(t, 200, "<file content>")
	do(t, app, "GET", "/static/dir/").want(t, 200, "<h1>Hello</h1>")
	do(t, app, "GET", "/static/missing.txt").want(t, 404, "Not Found")
	res := do(t, app, "POST", "/static/example.txt")
	res.want(t, 405, "Method Not Allowed")
	if got := res.Header.Get("Allow"); got != "GET, HEAD" {
		t.Errorf("allow = %q", got)
	}
	res = do(t, app, "GET", "/static/dir")
	res.want(t, 307, "")
	if loc := res.Header.Get("Location"); loc != "http://example.com/static/dir/" {
		t.Errorf("location = %q", loc)
	}
	req := httptest.NewRequest("GET", "/static/example.txt", nil)
	req.Header.Set("If-None-Match", "*")
	serve(t, app, req).want(t, 304, "")
}

// mount skips the test while App.Mount is still the API stub (P2-12).
func mount(t *testing.T, app *fastapi.App, path string, h http.Handler) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			if s := fmt.Sprint(r); strings.Contains(s, "not implemented") {
				t.Skip("App.Mount is not implemented yet")
			}
			panic(r)
		}
	}()
	app.Mount(path, h, fastapi.Name("static"))
}
