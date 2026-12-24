// Command middleware ports the FastAPI tutorial page "Middleware"
// (docs/en/docs/tutorial/middleware.md, docs_src/middleware/tutorial001.py) and the
// execution order of "Multiple middleware execution order".
//
// A middleware is added with App.AddMiddleware. Two kinds are accepted: any standard
// func(http.Handler) http.Handler (what the other examples of this repository and the
// libraries of net/http offer, FastAPI's "pure ASGI middleware"), and
// fastapi.HTTPMiddleware, which turns a function into one and is FastAPI's
// @app.middleware("http") (Starlette's BaseHTTPMiddleware): the function gets the request
// and next, which runs the rest of the application and returns its response, still
// streaming, to be changed before it is returned.
//
//	go run ./examples/middleware --port 8000
package main

import (
	"context"
	"net/http"
	"strconv"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// addProcessTimeHeader is
//
//	@app.middleware("http")
//	async def add_process_time_header(request: Request, call_next):
//	    start_time = time.perf_counter()
//	    response = await call_next(request)
//	    process_time = time.perf_counter() - start_time
//	    response.headers["X-Process-Time"] = str(process_time)
//	    return response
//
//docs:start process-time
func addProcessTimeHeader() fastapi.Middleware {
	return fastapi.HTTPMiddleware(func(ctx context.Context, r *fastapi.Request, next fastapi.CallNext) (fastapi.Responder, error) {
		start := time.Now()
		response, err := next(ctx, r)
		if err != nil {
			return nil, err
		}
		response.Headers.Set("X-Process-Time", strconv.FormatFloat(time.Since(start).Seconds(), 'g', -1, 64))
		return response, nil
	})
}

//docs:end process-time

// newApp is docs_src/middleware/tutorial001.py. The Python app has no routes, so it
// answers 404 to everything but its OpenAPI document and docs; the middleware adds
// the header to those answers too.
//
//docs:start app
func newApp() *fastapi.App {
	app := fastapi.New()
	app.AddMiddleware(addProcessTimeHeader())
	return app
}

//docs:end app

// orderApp is "Multiple middleware execution order": the middleware that is added last
// is the outermost, so it runs first on the request and last on the response.
//
//	app.add_middleware(MiddlewareA)
//	app.add_middleware(MiddlewareB)
//
// runs B, then A, then the application on the way in, and A, then B on the way out. The
// log is what an application would write; here it is returned by the route "/".
//
//docs:start order
func orderApp(log *[]string) *fastapi.App {
	named := func(name string) fastapi.Middleware {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				*log = append(*log, name+" request")
				next.ServeHTTP(w, r)
				*log = append(*log, name+" response")
			})
		}
	}
	app := fastapi.New()
	fastapi.Get(app, "/", func(context.Context, struct{}) (any, error) {
		*log = append(*log, "endpoint")
		return map[string]bool{"ok": true}, nil
	}, fastapi.Name("root"))
	app.AddMiddleware(named("A"))
	app.AddMiddleware(named("B"))
	return app
}

//docs:end order

func main() {
	uvicorn.Main(newApp())
}
