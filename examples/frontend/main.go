// Command frontend ports the FastAPI tutorial page "Frontend"
// (docs/en/docs/tutorial/frontend.md, docs_src/frontend/tutorial001.py to tutorial006.py).
//
// app.Frontend serves the static output of a frontend build (React with Vite, Astro, Vue,
// Svelte, Angular, ...) from a directory such as "dist", as low-priority routes: the path
// operations of the app are tried first, and the build answers only what no route matched.
// What is not a file of the build is answered as the fallback says: 404.html with status
// 404, or index.html for a browser navigation request (an Accept header with text/html or
// application/xhtml+xml), or the normal 404. The dependencies of the app, the router and the
// include run for the frontend too. Each tutorial takes the directory of the build, so the
// tests can point it at a fixture; main serves "dist".
//
//	go run ./examples/frontend
package main

import (
	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// tutorial001: app.frontend("/", directory="dist"). The fallback is "auto".
//
//docs:start tutorial001
func tutorial001(dist string) *fastapi.App {
	app := fastapi.New()
	app.Frontend("/", fastapi.FrontendDir(dist))
	return app
}

//docs:end tutorial001

// tutorial002: fallback="index.html", for client-side routing.
//
//docs:start tutorial002
func tutorial002(dist string) *fastapi.App {
	app := fastapi.New()
	app.Frontend("/", fastapi.FrontendDir(dist), fastapi.WithFrontendFallback(fastapi.FallbackIndexHTML))
	return app
}

//docs:end tutorial002

// tutorial003: fallback="404.html".
//
//docs:start tutorial003
func tutorial003(dist string) *fastapi.App {
	app := fastapi.New()
	app.Frontend("/", fastapi.FrontendDir(dist), fastapi.WithFrontendFallback(fastapi.Fallback404HTML))
	return app
}

//docs:end tutorial003

// tutorial004: router.frontend("/") included with the prefix "/app".
//
//docs:start tutorial004
func tutorial004(dist string) *fastapi.App {
	app := fastapi.New()
	router := fastapi.NewRouter()

	router.Frontend("/", fastapi.FrontendDir(dist), fastapi.WithFrontendFallback(fastapi.FallbackIndexHTML))
	app.IncludeRouter(router, fastapi.Prefix("/app"))
	return app
}

//docs:end tutorial004

// tutorial005: fallback=None.
//
//docs:start tutorial005
func tutorial005(dist string) *fastapi.App {
	app := fastapi.New()
	app.Frontend("/", fastapi.FrontendDir(dist), fastapi.WithFrontendFallback(fastapi.FallbackNone))
	return app
}

//docs:end tutorial005

// tutorial006: check_dir=False, for a build that is made after the app was created.
//
//docs:start tutorial006
func tutorial006(dist string) *fastapi.App {
	app := fastapi.New()
	app.Frontend("/", fastapi.FrontendDir(dist), fastapi.WithFrontendCheckDir(false))
	return app
}

//docs:end tutorial006

func main() {
	uvicorn.Main(tutorial001("dist"))
}
