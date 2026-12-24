// Command proxy-headers ports the FastAPI page "Behind a Proxy", the part on proxy
// forwarded headers (docs/en/docs/advanced/behind-a-proxy.md,
// docs_src/behind_a_proxy/tutorial001_01.py).
//
// A proxy (Traefik, nginx, a load balancer) that ends TLS tells the app the original
// scheme and the client's address with X-Forwarded-Proto and X-Forwarded-For. The app
// believes them only from a proxy that it trusts, which is what --forwarded-allow-ips
// of the server sets. Here the same is a middleware (uvicorn's ProxyHeadersMiddleware):
// without it, "/items" redirects to "http://...", and with it, to the URL the client used.
//
//	go run ./examples/proxy-headers --port 8000
//	curl -i -H 'X-Forwarded-Proto: https' -H 'X-Forwarded-For: 203.0.113.9' localhost:8000/items
//
// The trusted peers come from the environment variable FORWARDED_ALLOW_IPS, like uvicorn's
// (127.0.0.1 if it is not set; "*" trusts every peer and is safe only when nothing but the
// proxy can reach the app).
package main

import (
	"context"
	"os"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/middleware"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

type none struct{}

// App is docs_src/behind_a_proxy/tutorial001_01.py plus a route that shows what the
// request reports: the scheme, the client and the URL.
//
//docs:start app
func App(opts ...middleware.ProxyHeadersOption) *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(context.Context, none) ([]string, error) {
		return []string{"plumbus", "portal gun"}, nil
	}, fastapi.Name("read_items"))

	fastapi.Get(app, "/who", func(_ context.Context, in struct{ Req *fastapi.Request }) (map[string]any, error) {
		c := in.Req.Client()
		return map[string]any{
			"scheme": in.Req.AbsoluteURL().Scheme(),
			"client": c.Host,
			"port":   c.Port,
			"url":    in.Req.AbsoluteURL().String(),
		}, nil
	}, fastapi.Name("who"))

	// The last middleware added is the outermost: it has to see the request before the
	// others (and before the redirect of the router, which is why it is added here).
	app.AddMiddleware(middleware.ProxyHeaders(opts...))
	return app
}

//docs:end app

//docs:start main
func main() {
	var opts []middleware.ProxyHeadersOption
	if v, ok := os.LookupEnv("FORWARDED_ALLOW_IPS"); ok {
		opts = append(opts, middleware.ProxyHeadersForwardedAllowIPs(v))
	}
	uvicorn.Main(App(opts...))
}

//docs:end main
