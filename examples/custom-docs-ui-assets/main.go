// Command custom-docs-ui-assets ports the how-to page "Custom Docs UI Static Assets
// (Self-Hosting)" (docs/en/docs/how-to/custom-docs-ui-assets.md,
// docs_src/custom_docs_ui/tutorial001.py and tutorial002.py).
//
// The built-in docs pages are disabled (DocsURL(""), RedocURL("")) and the application
// serves the same pages itself, from other URLs for the JavaScript and CSS:
// tutorial001 from unpkg, tutorial002 from files that it serves under /static.
//
//	go run ./examples/custom-docs-ui-assets --tutorial 002 --port 8000
package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/staticfiles"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// The URLs of the application. FastAPI reads them from app.openapi_url and
// app.swagger_ui_oauth2_redirect_url; the Go App has no such attributes, so the example
// names them once.
const (
	openAPIURL        = "/openapi.json"
	oauth2RedirectURL = "/docs/oauth2-redirect"
	title             = "FastAPI" // app.title
)

//docs:start docs-type
type docs struct {
	swaggerJS, swaggerCSS, redocJS string
}

//docs:end docs-type

// register adds the three pages and the user route. In Python:
//
//	@app.get("/docs", include_in_schema=False)
//	async def custom_swagger_ui_html():
//	    return get_swagger_ui_html(openapi_url=app.openapi_url, title=app.title + " - Swagger UI",
//	                               oauth2_redirect_url=app.swagger_ui_oauth2_redirect_url,
//	                               swagger_js_url=..., swagger_css_url=...)
//
//docs:start register
func (d docs) register(app *fastapi.App) *fastapi.App {
	fastapi.Get(app, "/docs", func(ctx context.Context, _ struct{}) (*fastapi.HTMLResponse, error) {
		return fastapi.SwaggerUIHTML(fastapi.SwaggerUIConfig{
			OpenAPIURL:        openAPIURL,
			Title:             title + " - Swagger UI",
			OAuth2RedirectURL: oauth2RedirectURL,
			SwaggerJSURL:      d.swaggerJS,
			SwaggerCSSURL:     d.swaggerCSS,
		})
	}, fastapi.Name("custom_swagger_ui_html"), fastapi.IncludeInSchema(false))

	fastapi.Get(app, oauth2RedirectURL, func(ctx context.Context, _ struct{}) (*fastapi.HTMLResponse, error) {
		return fastapi.SwaggerUIOAuth2RedirectHTML(), nil
	}, fastapi.Name("swagger_ui_redirect"), fastapi.IncludeInSchema(false))

	fastapi.Get(app, "/redoc", func(ctx context.Context, _ struct{}) (*fastapi.HTMLResponse, error) {
		return fastapi.ReDocHTML(fastapi.ReDocConfig{
			OpenAPIURL: openAPIURL,
			Title:      title + " - ReDoc",
			ReDocJSURL: d.redocJS,
		}), nil
	}, fastapi.Name("redoc_html"), fastapi.IncludeInSchema(false))

	fastapi.Get(app, "/users/{username}", readUser) // name "read_user"
	return app
}

//docs:end register

func readUser(ctx context.Context, in struct {
	Username string `path:"username"`
}) (any, error) {
	return map[string]string{"message": "Hello " + in.Username}, nil
}

// tutorial001 loads the assets from unpkg instead of jsDelivr.
//
//docs:start tutorial001
func tutorial001() *fastapi.App {
	return docs{
		swaggerJS:  "https://unpkg.com/swagger-ui-dist@5/swagger-ui-bundle.js",
		swaggerCSS: "https://unpkg.com/swagger-ui-dist@5/swagger-ui.css",
		redocJS:    "https://unpkg.com/redoc@2/bundles/redoc.standalone.js",
	}.register(fastapi.New(fastapi.DocsURL(""), fastapi.RedocURL("")))
}

//docs:end tutorial001

// tutorial002 serves the assets itself from the directory dir, mounted at /static:
//
//	app.mount("/static", StaticFiles(directory="static"), name="static")
//
//docs:start tutorial002
func tutorial002(dir string) *fastapi.App {
	app := fastapi.New(fastapi.DocsURL(""), fastapi.RedocURL(""))
	app.Mount("/static", staticfiles.New(staticfiles.Dir(dir)), fastapi.Name("static"))
	return docs{
		swaggerJS:  "/static/swagger-ui-bundle.js",
		swaggerCSS: "/static/swagger-ui.css",
		redocJS:    "/static/redoc.standalone.js",
	}.register(app)
}

//docs:end tutorial002

// selectTutorial removes --tutorial NAME (or --tutorial=NAME) from args and returns NAME,
// "001" when it is not given. The rest of the arguments are uvicorn's.
func selectTutorial(args []string) (name string, rest []string) {
	name = "001"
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
	var app *fastapi.App
	switch name {
	case "001":
		app = tutorial001()
	case "002":
		app = tutorial002("static")
	default:
		fmt.Fprintf(os.Stderr, "unknown --tutorial %q (001 or 002)\n", name)
		os.Exit(2)
	}
	os.Args = append(os.Args[:1], rest...)
	uvicorn.Main(app)
}
