// Command wsgi ports the FastAPI tutorial page "Including WSGI - Flask, Django, others"
// (docs/en/docs/advanced/wsgi.md, docs_src/wsgi/tutorial001.py). The golden files
// compare the app with the real FastAPI (compat/cases/wsgi/001, see main_test.go).
//
// Go has no WSGI: an application that is an http.Handler is mounted directly, which is
// what WSGIMiddleware does for a WSGI application. The Flask application of the Python
// tutorial is a small http.Handler here that answers like it: the greeting with the
// name escaped, and Flask's HTML pages for a path it does not know (404) and a method
// it does not allow (405, with Allow).
//
//	go run ./examples/wsgi
package main

import (
	"context"
	"fmt"
	"html"
	"net/http"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

const (
	flaskNotFound = "<!doctype html>\n<html lang=en>\n<title>404 Not Found</title>\n<h1>Not Found</h1>\n" +
		"<p>The requested URL was not found on the server. If you entered the URL manually please check your spelling and try again.</p>\n"
	flaskMethodNotAllowed = "<!doctype html>\n<html lang=en>\n<title>405 Method Not Allowed</title>\n<h1>Method Not Allowed</h1>\n" +
		"<p>The method is not allowed for the requested URL.</p>\n"
)

// flaskApp is
//
//	flask_app = Flask(__name__)
//
//	@flask_app.route("/")
//	def flask_main():
//	    name = request.args.get("name", "World")
//	    return f"Hello, {escape(name)} from Flask!"
//
//docs:start handler
func flaskApp() http.Handler {
	page := func(w http.ResponseWriter, status int, body string) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			page(w, http.StatusNotFound, flaskNotFound)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			w.Header().Set("Allow", "GET, HEAD, OPTIONS")
			page(w, http.StatusMethodNotAllowed, flaskMethodNotAllowed)
			return
		}
		name := "World"
		if v := r.URL.Query()["name"]; len(v) > 0 {
			name = v[0]
		}
		page(w, http.StatusOK, "Hello, "+html.EscapeString(name)+" from Flask!")
	})
}

//docs:end handler

//docs:start app
func newApp() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/v2", func(ctx context.Context, _ struct{}) (any, error) {
		return struct {
			Message string `json:"message"`
		}{"Hello World"}, nil
	}, fastapi.Name("read_main"))
	app.Mount("/v1", flaskApp())
	return app
}

//docs:end app

var tutorials = map[string]func() *fastapi.App{"001": newApp}

func main() {
	uvicorn.Main(newApp())
}
