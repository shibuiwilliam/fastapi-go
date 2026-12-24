// Command sub-applications ports the FastAPI "Sub Applications - Mounts" page
// (docs/en/docs/advanced/sub-applications.md, docs_src/sub_applications/tutorial001.py).
//
// A mounted *fastapi.App is independent of its parent: its own routes, docs page,
// openapi.json, middleware, exception handlers and lifespan. The parent passes the
// mount path as the root path, so the docs of the sub-application ask for
// /subapi/openapi.json and its OpenAPI "servers" lists /subapi.
//
// Like Starlette's Mount, the parent's Startup does not start the lifespan of the
// sub-application; call sub.Startup(ctx) and sub.Shutdown(ctx) when it has one.
//
//	go run ./examples/sub-applications --port 8000
//	# http://127.0.0.1:8000/docs and http://127.0.0.1:8000/subapi/docs
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

func readMain(ctx context.Context, _ struct{}) (any, error) {
	return map[string]string{"message": "Hello World from main app"}, nil
}

func readSub(ctx context.Context, _ struct{}) (any, error) {
	return map[string]string{"message": "Hello World from sub API"}, nil
}

//docs:start app
func newApp() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/app", readMain, fastapi.Name("read_main"))

	subapi := fastapi.New()
	fastapi.Get(subapi, "/sub", readSub, fastapi.Name("read_sub"))

	app.Mount("/subapi", subapi)
	return app
}

//docs:end app

func main() {
	uvicorn.Main(newApp())
}
