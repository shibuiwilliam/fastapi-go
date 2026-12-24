// Command debugging ports the FastAPI tutorial page "Debugging"
// (docs/en/docs/tutorial/debugging.md, docs_src/debugging/tutorial001.py). The golden
// files compare the app with the real FastAPI (compat/cases/debugging/001, see
// main_test.go).
//
// The Python page is about running the file with a debugger: the code under
// "if __name__ == '__main__'" calls uvicorn.run. A Go program is already a main
// package, so the same is main below; run it under a debugger such as Delve
// (dlv debug ./examples/debugging) and set a breakpoint in root.
//
//	go run ./examples/debugging
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

//docs:start new-app
func newApp() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/", func(ctx context.Context, _ struct{}) (any, error) {
		a := "a"
		b := "b" + a
		return struct {
			HelloWorld string `json:"hello world"`
		}{b}, nil
	}, fastapi.Name("root"))
	return app
}

//docs:end new-app

// debugApp is an app that turns debug mode on in code (FastAPI: FastAPI(debug=True)) and
// has a route that panics. In debug mode the client gets a traceback page for it. The
// route is not part of the FastAPI tutorial, which only runs the app under a debugger.
//
//docs:start debug-app
func debugApp() *fastapi.App {
	app := fastapi.New(fastapi.Debug(true))
	fastapi.Get(app, "/boom", func(ctx context.Context, _ struct{}) (any, error) {
		scores := []int{90, 85}
		last := len(scores) + 1
		return scores[last], nil // panics: index out of range
	}, fastapi.Name("boom"))
	return app
}

//docs:end debug-app

var tutorials = map[string]func() *fastapi.App{"001": newApp}

//docs:start main
func main() {
	uvicorn.Main(newApp())
}

//docs:end main
