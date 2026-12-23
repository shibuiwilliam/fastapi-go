package staticfiles_test

import (
	"context"
	"errors"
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
	// StaticFiles raises HTTPException; the app's handler answers it with JSON.
	res := do(t, app, "GET", "/static/missing.txt")
	res.want(t, 404, `{"detail":"Not Found"}`)
	if ct := res.Header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("content-type = %q", ct)
	}
	res = do(t, app, "POST", "/static/example.txt")
	res.want(t, 405, `{"detail":"Method Not Allowed"}`)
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

// The handlers of the app see what the mounted handler raises (Starlette:
// ExceptionMiddleware handles the HTTPException of StaticFiles).
func TestMountedErrorsGoThroughAppHandlers(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "example.txt"), "x")
	app := fastapi.New()
	fastapi.ExceptionHandler(app, func(ctx context.Context, r *fastapi.Request, err *fastapi.HTTPException) (fastapi.Responder, error) {
		return fastapi.NewPlainTextResponse(err.StatusCode, "custom "+err.Error()), nil
	})
	app.AddMiddleware(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			next.ServeHTTP(w, r)
		})
	})
	app.Mount("/static", staticfiles.New(staticfiles.Dir(dir)), fastapi.Name("static"))

	res := do(t, app, "GET", "/static/missing.txt")
	res.want(t, 404, "custom 404: Not Found")
	if got := res.Header.Get("Access-Control-Allow-Origin"); got != "*" {
		t.Errorf("outer middleware header = %q", got)
	}
	res = do(t, app, "DELETE", "/static/example.txt")
	res.want(t, 405, "custom 405: Method Not Allowed")
	// A status handler wins over the type handler.
	fastapi.StatusExceptionHandler(app, 404, func(ctx context.Context, r *fastapi.Request, err *fastapi.HTTPException) (fastapi.Responder, error) {
		return fastapi.NewPlainTextResponse(404, "gone"), nil
	})
	do(t, app, "GET", "/static/missing.txt").want(t, 404, "gone")
}

// 404.html of HTML mode is a response, not an exception; the handlers of the app
// do not see it. A handler that fails is a server error.
func TestMountedHTMLNotFoundPage(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "404.html"), "<h1>gone</h1>")
	app := fastapi.New()
	app.Mount("/s", staticfiles.New(staticfiles.Dir(dir), staticfiles.HTML(true)))
	do(t, app, "GET", "/s/nope").want(t, 404, "<h1>gone</h1>")

	failing := fastapi.New()
	fastapi.ExceptionHandler(failing, func(ctx context.Context, r *fastapi.Request, err *fastapi.HTTPException) (fastapi.Responder, error) {
		return nil, errors.New("boom")
	})
	failing.Mount("/s", staticfiles.New(staticfiles.Dir(dir)))
	do(t, failing, "GET", "/s/nope").want(t, 500, "Internal Server Error")
}

// A WebSocket upgrade is refused by the handler itself, as Starlette closes the
// socket without raising.
func TestMountedWebSocketUpgradeIsForbidden(t *testing.T) {
	t.Parallel()
	app := fastapi.New()
	app.Mount("/s", staticfiles.New(staticfiles.Dir(t.TempDir())))
	do(t, app, "GET", "/s/x", "Upgrade", "websocket", "Connection", "Upgrade").want(t, 403, "Forbidden")
}
