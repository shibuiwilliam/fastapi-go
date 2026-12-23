// Command behind-a-proxy ports the FastAPI page "Behind a Proxy"
// (docs/en/docs/advanced/behind-a-proxy.md, docs_src/behind_a_proxy/tutorial001.py
// to tutorial004.py and tutorial001_01.py) with the server's own support for it: the
// options --forwarded-allow-ips, --proxy-headers and --root-path of the uvicorn package.
//
// A proxy (Traefik, nginx, a load balancer) in front of the app tells it the original scheme
// and client address with X-Forwarded-Proto and X-Forwarded-For. The server believes them
// only from the peers in --forwarded-allow-ips (127.0.0.1 and ::1 by default). A proxy that
// strips a path prefix before it forwards the request (/api/v1/app arrives as /app) is
// described by --root-path /api/v1: the app then reports the prefix in Request.RootPath(),
// and /openapi.json and /docs point the browser at the prefixed URLs.
//
//	go run ./examples/behind-a-proxy --forwarded-allow-ips='*' --root-path /api/v1
//	curl -i localhost:8000/app          # {"message":"Hello World","root_path":"/api/v1"}
//	curl -i localhost:8000/openapi.json # "servers": [{"url": "/api/v1"}]
//
// FastAPI(root_path="/api/v1") of tutorial002 is deprecated in FastAPI itself (it warns to
// use fastapi run --root-path), and FastAPI Go has no such App option: the root path
// always comes from the server (uvicorn.Config.RootPath), which is what tutorial002 does
// as well, so it is the same app as tutorial001.
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/openapi"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

type none struct{}

// readMain is
//
//	@app.get("/app")
//	def read_main(request: Request):
//	    return {"message": "Hello World", "root_path": request.scope.get("root_path")}
func readMain(_ context.Context, in struct{ Req *fastapi.Request }) (any, error) {
	return map[string]any{"message": "Hello World", "root_path": in.Req.RootPath()}, nil
}

func withApp(app *fastapi.App) *fastapi.App {
	fastapi.Get(app, "/app", readMain, fastapi.Name("read_main"))
	return app
}

// tutorial001 is docs_src/behind_a_proxy/tutorial001.py. Start it with a root path (the
// server's --root-path, or uvicorn.Config.RootPath) to see the proxy's prefix.
func tutorial001() *fastapi.App { return withApp(fastapi.New()) }

// tutorial001_01 is docs_src/behind_a_proxy/tutorial001_01.py: GET /items redirects to
// /items/, on the scheme and host the client used when the proxy headers say so.
func tutorial001_01() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(context.Context, none) ([]string, error) {
		return []string{"plumbus", "portal gun"}, nil
	}, fastapi.Name("read_items"))
	return app
}

// tutorial002 is docs_src/behind_a_proxy/tutorial002.py, FastAPI(root_path="/api/v1"):
// the root path is the server's here, so the app is tutorial001 started with
// uvicorn.Config{RootPath: "/api/v1"}.
func tutorial002() *fastapi.App { return tutorial001() }

var servers = []openapi.Server{
	{URL: "https://stag.example.com", Description: "Staging environment"},
	{URL: "https://prod.example.com", Description: "Production environment"},
}

// tutorial003 is docs_src/behind_a_proxy/tutorial003.py: extra servers in the OpenAPI
// document; the root path comes first.
func tutorial003() *fastapi.App { return withApp(fastapi.New(fastapi.Servers(servers...))) }

// tutorial004 is docs_src/behind_a_proxy/tutorial004.py: root_path_in_servers=False keeps
// the root path out of the servers.
func tutorial004() *fastapi.App {
	return withApp(fastapi.New(fastapi.Servers(servers...), fastapi.RootPathInServers(false)))
}

func main() {
	uvicorn.Main(tutorial001())
}
