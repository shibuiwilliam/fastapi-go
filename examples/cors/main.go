// Command cors ports the FastAPI tutorial page "CORS (Cross-Origin Resource Sharing)"
// (docs/en/docs/tutorial/cors.md, docs_src/cors/tutorial001.py).
//
// A frontend served from one origin (scheme, host and port) can only read the answers of
// a backend at another origin if the backend allows it. middleware.CORS (FastAPI:
// CORSMiddleware, which is Starlette's) answers the preflight request that the browser
// sends first and adds the headers to the other responses.
//
//	go run ./examples/cors --port 8000
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/middleware"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// hello is
//
//	@app.get("/")
//	async def main():
//	    return {"message": "Hello World"}
func hello(context.Context, struct{}) (any, error) {
	return map[string]string{"message": "Hello World"}, nil
}

// newApp is docs_src/cors/tutorial001.py:
//
//	origins = [
//	    "http://localhost.tiangolo.com",
//	    "https://localhost.tiangolo.com",
//	    "http://localhost",
//	    "http://localhost:8080",
//	]
//
//	app.add_middleware(
//	    CORSMiddleware,
//	    allow_origins=origins,
//	    allow_credentials=True,
//	    allow_methods=["*"],
//	    allow_headers=["*"],
//	)
//
// With credentials (cookies, authorization headers) the origins, methods and headers
// should be listed; "*" for the methods and headers is accepted here because the
// middleware then answers with what the request asked for, and the origin is always listed.
//
//docs:start cors
func newApp() *fastapi.App {
	app := fastapi.New()
	app.AddMiddleware(middleware.CORS(
		middleware.CORSAllowOrigins(
			"http://localhost.tiangolo.com",
			"https://localhost.tiangolo.com",
			"http://localhost",
			"http://localhost:8080",
		),
		middleware.CORSAllowCredentials(true),
		middleware.CORSAllowMethods("*"),
		middleware.CORSAllowHeaders("*"),
	))
	fastapi.Get(app, "/", hello, fastapi.Name("main"))
	return app
}

//docs:end cors

func main() {
	uvicorn.Main(newApp())
}
