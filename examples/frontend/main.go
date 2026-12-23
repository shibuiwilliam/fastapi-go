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
func tutorial001(dist string) *fastapi.App {
	app := fastapi.New()
	app.Frontend("/", fastapi.FrontendDir(dist))
	return app
}

// tutorial002: fallback="index.html", for client-side routing.
func tutorial002(dist string) *fastapi.App {
	app := fastapi.New()
	app.Frontend("/", fastapi.FrontendDir(dist), fastapi.WithFrontendFallback(fastapi.FallbackIndexHTML))
	return app
}

// tutorial003: fallback="404.html".
func tutorial003(dist string) *fastapi.App {
	app := fastapi.New()
	app.Frontend("/", fastapi.FrontendDir(dist), fastapi.WithFrontendFallback(fastapi.Fallback404HTML))
	return app
}

// tutorial004: router.frontend("/") included with the prefix "/app".
func tutorial004(dist string) *fastapi.App {
	app := fastapi.New()
	router := fastapi.NewRouter()

	router.Frontend("/", fastapi.FrontendDir(dist), fastapi.WithFrontendFallback(fastapi.FallbackIndexHTML))
	app.IncludeRouter(router, fastapi.Prefix("/app"))
	return app
}

// tutorial005: fallback=None.
func tutorial005(dist string) *fastapi.App {
	app := fastapi.New()
	app.Frontend("/", fastapi.FrontendDir(dist), fastapi.WithFrontendFallback(fastapi.FallbackNone))
	return app
}

// tutorial006: check_dir=False, for a build that is made after the app was created.
func tutorial006(dist string) *fastapi.App {
	app := fastapi.New()
	app.Frontend("/", fastapi.FrontendDir(dist), fastapi.WithFrontendCheckDir(false))
	return app
}

func main() {
	uvicorn.Main(tutorial001("dist"))
}
