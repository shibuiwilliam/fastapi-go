package core

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
)

// The documentation pages (FastAPI: fastapi.openapi.docs, FastAPI.setup).
//
// New registers the routes that FastAPI.setup adds, before any other route: the OpenAPI
// document (OpenAPIURL), the Swagger UI page (DocsURL) with its OAuth2 redirect page
// (SwaggerUIOAuth2RedirectURL), and the ReDoc page (RedocURL). They are plain routes that
// are not in the schema, named "openapi", "swagger_ui_html", "swagger_ui_redirect" and
// "redoc_html". An empty OpenAPIURL disables all of them, as in FastAPI.
//
// SwaggerUIHTML, ReDocHTML and SwaggerUIOAuth2RedirectHTML make the same pages for an
// application that serves them itself (the how-to "Custom Docs UI Static Assets").
//
// Differences from FastAPI's HTML: the title and the URLs that are written into the
// page are escaped for the place where they appear (FastAPI pastes them in as they are, so
// a title that contains "</title><script>" is an injection). For the titles and URLs that
// a page normally has the bytes are the same.

// Default URLs of the pages (FastAPI: the defaults of get_swagger_ui_html and get_redoc_html).
const (
	defaultSwaggerJSURL  = "https://cdn.jsdelivr.net/npm/swagger-ui-dist@5/swagger-ui-bundle.js"
	defaultSwaggerCSSURL = "https://cdn.jsdelivr.net/npm/swagger-ui-dist@5/swagger-ui.css"
	defaultFaviconURL    = "https://fastapi.tiangolo.com/img/favicon.png"
	defaultReDocJSURL    = "https://cdn.jsdelivr.net/npm/redoc@2/bundles/redoc.standalone.js"
)

// swaggerDefaultParameter is one entry of swagger_ui_default_parameters.
type swaggerDefaultParameter struct {
	key   string
	value any
}

// swaggerUIDefaults is swagger_ui_default_parameters, in FastAPI's order.
var swaggerUIDefaults = [...]swaggerDefaultParameter{
	{"dom_id", "#swagger-ui"},
	{"layout", "BaseLayout"},
	{"deepLinking", true},
	{"showExtensions", true},
	{"showCommonExtensions", true},
}

// SwaggerUIDefaultParameters returns a copy of the default Swagger UI parameters
// (FastAPI: fastapi.openapi.docs.swagger_ui_default_parameters), to use as a template for
// SwaggerUIParameters or SwaggerUIConfig.Parameters. The page writes the defaults first, in
// FastAPI's order (dom_id, layout, deepLinking, showExtensions, showCommonExtensions), and
// then the parameters that are not defaults in sorted key order; a parameter that has the
// name of a default replaces its value and keeps its place.
func SwaggerUIDefaultParameters() map[string]any {
	m := make(map[string]any, len(swaggerUIDefaults))
	for _, d := range swaggerUIDefaults {
		m[d.key] = d.value
	}
	return m
}

// SwaggerUIConfig holds the arguments of get_swagger_ui_html. The zero value of a string
// field selects FastAPI's default (or no value).
type SwaggerUIConfig struct {
	// OpenAPIURL is the URL that Swagger UI loads the document from (openapi_url).
	OpenAPIURL string
	// Title is the HTML title (title).
	Title string
	// SwaggerJSURL, SwaggerCSSURL and SwaggerFaviconURL are the URLs of the script, the
	// style sheet and the favicon (swagger_js_url, swagger_css_url, swagger_favicon_url).
	// The defaults are the jsDelivr CDN files of swagger-ui-dist@5 and FastAPI's favicon.
	SwaggerJSURL      string
	SwaggerCSSURL     string
	SwaggerFaviconURL string
	// OAuth2RedirectURL is the path of the OAuth2 redirect page; Swagger UI is given
	// window.location.origin + OAuth2RedirectURL (oauth2_redirect_url). Empty: none.
	OAuth2RedirectURL string
	// InitOAuth is passed to ui.initOAuth (init_oauth). Empty: no call.
	InitOAuth map[string]any
	// Parameters are merged over SwaggerUIDefaultParameters (swagger_ui_parameters).
	// Values are JSON values: nil, bool, numbers, strings, []any, map[string]any,
	// *openapi.Map[any] (keeps its order) or anything encoding/json can write.
	Parameters map[string]any
}

// SwaggerUIHTML returns the page that loads Swagger UI (FastAPI:
// fastapi.openapi.docs.get_swagger_ui_html, the body of GET /docs). Call it from your own
// handler when the page has to differ, for example to load Swagger UI from your own files
// (https://fastapi.tiangolo.com/how-to/custom-docs-ui-assets/).
//
// The parameters and InitOAuth are written as JSON in which "<", ">" and "&" are escaped,
// so no value can close the script element. The error is returned when such a value cannot
// be written as JSON.
func SwaggerUIHTML(c SwaggerUIConfig) (*responses.HTMLResponse, error) {
	params, err := swaggerParametersBlock(c.Parameters)
	if err != nil {
		return nil, fmt.Errorf("fastapi: SwaggerUIHTML: Parameters: %w", err)
	}
	oauth, err := swaggerInitOAuthBlock(c.InitOAuth)
	if err != nil {
		return nil, fmt.Errorf("fastapi: SwaggerUIHTML: InitOAuth: %w", err)
	}
	return responses.NewHTMLResponse(http.StatusOK, renderSwaggerUI(&c, params, oauth)), nil
}

// swaggerParametersBlock writes the members of the Swagger UI configuration object: the
// defaults, updated by params, then the rest of params. Each line is `key: value,\n`.
func swaggerParametersBlock(params map[string]any) (string, error) {
	var b []byte
	var err error
	line := func(key string, v any) error {
		b = appendDocsString(b, key)
		b = append(b, ": "...)
		if b, err = appendDocsJSON(b, v); err != nil {
			return fmt.Errorf("%q: %w", key, err)
		}
		b = append(b, ",\n"...)
		return nil
	}
	for _, d := range swaggerUIDefaults {
		v := d.value
		if u, ok := params[d.key]; ok {
			v = u
		}
		if err := line(d.key, v); err != nil {
			return "", err
		}
	}
	for _, k := range slices.Sorted(maps.Keys(params)) {
		if isSwaggerDefault(k) {
			continue
		}
		if err := line(k, params[k]); err != nil {
			return "", err
		}
	}
	return string(b), nil
}

func isSwaggerDefault(key string) bool {
	for _, d := range swaggerUIDefaults {
		if d.key == key {
			return true
		}
	}
	return false
}

// swaggerInitOAuthBlock is the ui.initOAuth call, or "" for an empty init_oauth.
func swaggerInitOAuthBlock(initOAuth map[string]any) (string, error) {
	if len(initOAuth) == 0 {
		return "", nil
	}
	b, err := appendDocsJSON(nil, initOAuth)
	if err != nil {
		return "", err
	}
	return "\n        ui.initOAuth(" + string(b) + ")\n        ", nil
}

// renderSwaggerUI writes the page of get_swagger_ui_html. params and initOAuth are the
// blocks that swaggerParametersBlock and swaggerInitOAuthBlock made.
func renderSwaggerUI(c *SwaggerUIConfig, params, initOAuth string) string {
	cssURL, jsURL, favicon := c.SwaggerCSSURL, c.SwaggerJSURL, c.SwaggerFaviconURL
	if cssURL == "" {
		cssURL = defaultSwaggerCSSURL
	}
	if jsURL == "" {
		jsURL = defaultSwaggerJSURL
	}
	if favicon == "" {
		favicon = defaultFaviconURL
	}
	var b strings.Builder
	b.Grow(900 + len(params) + len(initOAuth))
	b.WriteString("\n    <!DOCTYPE html>\n    <html>\n    <head>\n" +
		"    <meta name=\"viewport\" content=\"width=device-width, initial-scale=1.0\">\n" +
		"    <link type=\"text/css\" rel=\"stylesheet\" href=\"")
	b.WriteString(htmlEscape(cssURL))
	b.WriteString("\">\n    <link rel=\"shortcut icon\" href=\"")
	b.WriteString(htmlEscape(favicon))
	b.WriteString("\">\n    <title>")
	b.WriteString(htmlEscape(c.Title))
	b.WriteString("</title>\n    </head>\n    <body>\n    <div id=\"swagger-ui\">\n    </div>\n    <script src=\"")
	b.WriteString(htmlEscape(jsURL))
	b.WriteString("\"></script>\n    <!-- `SwaggerUIBundle` is now available on the page -->\n    <script>\n" +
		"    const ui = SwaggerUIBundle({\n        url: '")
	b.WriteString(jsStringEscape(c.OpenAPIURL))
	b.WriteString("',\n    ")
	b.WriteString(params)
	if c.OAuth2RedirectURL != "" {
		b.WriteString("oauth2RedirectUrl: window.location.origin + '")
		b.WriteString(jsStringEscape(c.OAuth2RedirectURL))
		b.WriteString("',")
	}
	b.WriteString("\n    presets: [\n        SwaggerUIBundle.presets.apis,\n" +
		"        SwaggerUIBundle.SwaggerUIStandalonePreset\n        ],\n    })")
	b.WriteString(initOAuth)
	b.WriteString("\n    </script>\n    </body>\n    </html>\n    ")
	return b.String()
}

// ReDocConfig holds the arguments of get_redoc_html. The zero value of a string field
// selects FastAPI's default.
type ReDocConfig struct {
	// OpenAPIURL is the URL that ReDoc loads the document from (openapi_url).
	OpenAPIURL string
	// Title is the HTML title (title).
	Title string
	// ReDocJSURL and ReDocFaviconURL are the URLs of the script and of the favicon
	// (redoc_js_url, redoc_favicon_url). The defaults are the jsDelivr CDN file of
	// redoc@2 and FastAPI's favicon.
	ReDocJSURL      string
	ReDocFaviconURL string
	// DisableGoogleFonts leaves out the Google Fonts style sheet (with_google_fonts=False;
	// FastAPI loads the fonts by default).
	DisableGoogleFonts bool
}

// ReDocHTML returns the page that loads ReDoc (FastAPI: fastapi.openapi.docs.get_redoc_html,
// the body of GET /redoc).
func ReDocHTML(c ReDocConfig) *responses.HTMLResponse {
	return responses.NewHTMLResponse(http.StatusOK, renderReDoc(&c))
}

func renderReDoc(c *ReDocConfig) string {
	jsURL, favicon := c.ReDocJSURL, c.ReDocFaviconURL
	if jsURL == "" {
		jsURL = defaultReDocJSURL
	}
	if favicon == "" {
		favicon = defaultFaviconURL
	}
	var b strings.Builder
	b.Grow(900)
	b.WriteString("\n    <!DOCTYPE html>\n    <html>\n    <head>\n    <title>")
	b.WriteString(htmlEscape(c.Title))
	b.WriteString("</title>\n    <!-- needed for adaptive design -->\n    <meta charset=\"utf-8\"/>\n" +
		"    <meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n    ")
	if !c.DisableGoogleFonts {
		b.WriteString("\n    <link href=\"https://fonts.googleapis.com/css?family=Montserrat:300,400,700|Roboto:300,400,700\" rel=\"stylesheet\">\n    ")
	}
	b.WriteString("\n    <link rel=\"shortcut icon\" href=\"")
	b.WriteString(htmlEscape(favicon))
	b.WriteString("\">\n    <!--\n    ReDoc doesn't change outer page styles\n    -->\n    <style>\n" +
		"      body {\n        margin: 0;\n        padding: 0;\n      }\n    </style>\n    </head>\n    <body>\n" +
		"    <noscript>\n        ReDoc requires Javascript to function. Please enable it to browse the documentation.\n" +
		"    </noscript>\n    <redoc spec-url=\"")
	b.WriteString(htmlEscape(c.OpenAPIURL))
	b.WriteString("\"></redoc>\n    <script src=\"")
	b.WriteString(htmlEscape(jsURL))
	b.WriteString("\"> </script>\n    </body>\n    </html>\n    ")
	return b.String()
}

// SwaggerUIOAuth2RedirectHTML returns the page that Swagger UI's OAuth2 flows redirect to
// (FastAPI: fastapi.openapi.docs.get_swagger_ui_oauth2_redirect_html, the body of GET
// /docs/oauth2-redirect). The page is a fixed asset of swagger-ui; see NOTICE.
func SwaggerUIOAuth2RedirectHTML() *responses.HTMLResponse {
	return responses.NewHTMLResponse(http.StatusOK, swaggerUIOAuth2RedirectHTML)
}

// htmlReplacer is Python's html.escape(s, quote=True), which FastAPI's pages would need
// (but do not use).
var htmlReplacer = strings.NewReplacer(
	"&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#x27;",
)

// htmlEscape escapes s for an HTML text node or a quoted attribute value.
// Invalid UTF-8 becomes U+FFFD, as in jsStringEscape.
func htmlEscape(s string) string { return htmlReplacer.Replace(strings.ToValidUTF8(s, "\uFFFD")) }

// jsStringEscape escapes s for the inside of a single-quoted JavaScript string literal
// written into an HTML <script> element: quotes, backslashes, line terminators, control
// characters and "<", ">" and "&" become escapes, so the literal can neither end early nor
// close the element. Non-ASCII text is kept (the page is UTF-8) except U+2028 and U+2029;
// invalid UTF-8 becomes U+FFFD.
func jsStringEscape(s string) string {
	clean := true
	for _, r := range s {
		if r < 0x20 || r == '\'' || r == '"' || r == '\\' || r == '<' || r == '>' || r == '&' ||
			r == 0x7f || r == 0x2028 || r == 0x2029 || r == utf8.RuneError {
			clean = false
			break
		}
	}
	if clean {
		return s
	}
	var b []byte
	for _, r := range s {
		switch {
		case r == '\\':
			b = append(b, `\\`...)
		case r == '\n':
			b = append(b, `\n`...)
		case r == '\r':
			b = append(b, `\r`...)
		case r < 0x20 || r == '\'' || r == '"' || r == '<' || r == '>' || r == '&' ||
			r == 0x7f || r == 0x2028 || r == 0x2029:
			b = appendDocsU(b, r)
		default:
			b = append(b, string(r)...)
		}
	}
	return string(b)
}

// ---- the routes of the App --------------------------------------------------------

// docsState is what New prepares for the docs routes: the pieces of the Swagger UI page
// that do not depend on the request, or the error that made them. The error is reported
// by Build.
type docsState struct {
	params, initOAuth string
	err               error
	// router holds the docs routes. It is not the router of the App: the routes are not
	// listed by App.Routes, are not in the schema and need no registration checks; the
	// dispatcher puts them before the routes of the App (routeItems).
	router *APIRouter
}

func newDocsState(c *appConfig) *docsState {
	s := &docsState{}
	if c.openAPIURL == "" || c.docsURL == "" {
		return s
	}
	var err error
	if s.params, err = swaggerParametersBlock(c.swaggerUIParameters); err != nil {
		s.err = fmt.Errorf("fastapi: SwaggerUIParameters: %w", err)
		return s
	}
	if s.initOAuth, err = swaggerInitOAuthBlock(c.swaggerUIInitOAuth); err != nil {
		s.err = fmt.Errorf("fastapi: SwaggerUIInitOAuth: %w", err)
	}
	return s
}

// setupDocs makes the routes of FastAPI.setup. A path that is not valid ("" is
// "disabled"; one without a leading "/" is a Build error, see appConfig.validate) is not
// registered. The routes come before every other route, as in FastAPI, where setup runs
// in __init__.
func (a *App) setupDocs() {
	p := a.cfg.docsPaths()
	r := &APIRouter{}
	a.docs.router = r
	add := func(path, name string, h http.HandlerFunc) {
		if strings.HasPrefix(path, "/") {
			r.AddRoute(path, nil, h, Name(name), IncludeInSchema(false))
		}
	}
	if p.openapi != "" {
		add(p.openapi, "openapi", a.serveOpenAPI)
	}
	if p.docs != "" {
		add(p.docs, "swagger_ui_html", a.serveSwaggerUI)
		if p.oauth2Redirect != "" {
			add(p.oauth2Redirect, "swagger_ui_redirect", func(w http.ResponseWriter, r *http.Request) {
				a.writeDocsPage(w, r, SwaggerUIOAuth2RedirectHTML())
			})
		}
	}
	if p.redoc != "" {
		add(p.redoc, "redoc_html", a.serveReDoc)
	}
}

// requestRootPath is scope.get("root_path", "").rstrip("/") of FastAPI.setup. It is the
// root path of the server or of the mount (Request.RootPath), never a request header.
func requestRootPath(r *http.Request) string {
	return strings.TrimRight(NewRequest(r).RootPath(), "/")
}

func (a *App) serveSwaggerUI(w http.ResponseWriter, r *http.Request) {
	rp := requestRootPath(r)
	c := SwaggerUIConfig{
		OpenAPIURL: rp + a.cfg.openAPIURL,
		Title:      a.cfg.title + " - Swagger UI",
	}
	if a.cfg.swaggerUIOAuth2RedirectURL != "" {
		c.OAuth2RedirectURL = rp + a.cfg.swaggerUIOAuth2RedirectURL
	}
	a.writeDocsPage(w, r, responses.NewHTMLResponse(http.StatusOK, renderSwaggerUI(&c, a.docs.params, a.docs.initOAuth)))
}

func (a *App) serveReDoc(w http.ResponseWriter, r *http.Request) {
	a.writeDocsPage(w, r, ReDocHTML(ReDocConfig{
		OpenAPIURL: requestRootPath(r) + a.cfg.openAPIURL,
		Title:      a.cfg.title + " - ReDoc",
	}))
}

// serveOpenAPI is the openapi function of FastAPI.setup: the cached document, with the
// root_path of the request in the servers (see openAPIForRootPath).
func (a *App) serveOpenAPI(w http.ResponseWriter, r *http.Request) {
	resp, err := a.openAPIResponse(requestRootPath(r))
	if err != nil {
		a.docsFailure(w, r, err)
		return
	}
	a.writeDocsPage(w, r, resp)
}

func (a *App) writeDocsPage(w http.ResponseWriter, r *http.Request, resp responses.Responder) {
	if err := resp.WriteResponse(w, r); err != nil {
		a.docsFailure(w, r, err)
	}
}

// docsFailure answers 500 and reports err, as an unhandled error would be.
func (a *App) docsFailure(w http.ResponseWriter, r *http.Request, err error) {
	if !srverr.Report(r.Context(), err) {
		panic(err)
	}
	_ = responses.NewPlainTextResponse(http.StatusInternalServerError, "Internal Server Error").WriteResponse(w, r)
}
