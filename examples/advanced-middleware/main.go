// Command advanced-middleware ports the FastAPI page "Advanced Middleware"
// (docs/en/docs/advanced/middleware.md, docs_src/advanced_middleware/tutorial001..003.py).
//
// The three middleware of Starlette that FastAPI documents: HTTPSRedirect (every request
// must be https or wss), TrustedHost (the Host header must be one of a list, against Host
// header attacks) and GZip (compress the responses for the clients that accept it). Each
// Python tutorial file declares its own app, so each one is a separate constructor.
//
//	go run ./examples/advanced-middleware --tutorial 003 --port 8000
package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/middleware"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

//docs:start hello
func hello(context.Context, struct{}) (any, error) {
	return map[string]string{"message": "Hello World"}, nil
}

//docs:end hello

// tutorial001 is
//
//	app.add_middleware(HTTPSRedirectMiddleware)
//
// An http request is answered with 307 to the same URL on https (ws to wss), so that the
// method and the body are repeated.
//
//docs:start https-redirect
func tutorial001() *fastapi.App {
	app := fastapi.New()
	app.AddMiddleware(middleware.HTTPSRedirect())
	fastapi.Get(app, "/", hello, fastapi.Name("main"))
	return app
}

//docs:end https-redirect

// tutorial002 is
//
//	app.add_middleware(TrustedHostMiddleware, allowed_hosts=["example.com", "*.example.com"])
//
// A request whose Host header is not one of them gets 400 "Invalid host header".
//
//docs:start trusted-host
func tutorial002() *fastapi.App {
	app := fastapi.New()
	app.AddMiddleware(middleware.TrustedHost([]string{"example.com", "*.example.com"}))
	fastapi.Get(app, "/", hello, fastapi.Name("main"))
	return app
}

//docs:end trusted-host

// tutorial003 is
//
//	app.add_middleware(GZipMiddleware, minimum_size=1000, compresslevel=5)
//
// and the route returns "somebigcontent". A response of at least 1000 bytes is compressed
// for a client whose Accept-Encoding has gzip.
//
//docs:start gzip
func tutorial003() *fastapi.App {
	app := fastapi.New()
	app.AddMiddleware(middleware.GZip(middleware.GZipMinimumSize(1000), middleware.GZipCompressLevel(5)))
	fastapi.Get(app, "/", func(context.Context, struct{}) (any, error) {
		return "somebigcontent", nil
	}, fastapi.Name("main"))
	return app
}

//docs:end gzip

var tutorials = map[string]func() *fastapi.App{
	"001": tutorial001, "002": tutorial002, "003": tutorial003,
}

// selectTutorial removes --tutorial NAME (or --tutorial=NAME) from args and returns NAME,
// "003" when it is not given. The rest of the arguments are uvicorn's, which rejects an
// option it does not know, so the standard flag package cannot be used here.
func selectTutorial(args []string) (name string, rest []string) {
	name = "003"
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--tutorial" && i+1 < len(args):
			name = args[i+1]
			i++
		case strings.HasPrefix(a, "--tutorial="):
			name = strings.TrimPrefix(a, "--tutorial=")
		default:
			rest = append(rest, a)
		}
	}
	return name, rest
}

func main() {
	name, rest := selectTutorial(os.Args[1:])
	build, ok := tutorials[name]
	if !ok {
		fmt.Fprintf(os.Stderr, "unknown --tutorial %q (001 to 003)\n", name)
		os.Exit(2)
	}
	os.Args = append(os.Args[:1], rest...)
	uvicorn.Main(build())
}
