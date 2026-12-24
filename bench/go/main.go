// Command bench is the FastAPI Go side of the load comparison with FastAPI +
// uvicorn (development only; see bench/README.md and docs/benchmarks.md).
//
// It serves the six scenarios of bench/scenarios.tsv with the same behaviour as
// bench/python/app.py. Keep both in sync, and run "scripts/bench-compare
// verify" after changing either.
//
// It is started the way uvicorn is, so the flags are uvicorn's:
//
//	BENCH_STATIC_DIR=/path/to/dir go run ./bench/go --port 8000 --log-level warning --no-access-log
//
// To compare with a single-process uvicorn, run it with GOMAXPROCS=1.
package main

import (
	"os"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// newApp registers every scenario. The documentation routes are disabled, as
// they are in the Python app.
func newApp(staticDir string) *fastapi.App {
	app := fastapi.New(fastapi.OpenAPIURL(""), fastapi.DocsURL(""), fastapi.RedocURL(""))
	registerHello(app)
	registerValidate(app)
	registerNested(app)
	registerDI(app)
	registerJSONL(app)
	registerStatic(app, staticDir)
	return app
}

func main() {
	dir := os.Getenv("BENCH_STATIC_DIR")
	if dir == "" {
		dir = "static"
	}
	uvicorn.Main(newApp(dir))
}
