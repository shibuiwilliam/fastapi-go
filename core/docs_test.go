package core

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
	"github.com/shibuiwilliam/fastapi-go/openapi"
)

func docsGet(a *App, path, rootPath string, header http.Header) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for k, v := range header {
		req.Header[k] = v
	}
	if rootPath != "" {
		req = conninfo.With(req, &conninfo.Info{RootPath: rootPath})
	}
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, req)
	return rec
}

// Everything that FastAPI.setup adds is served, by default, with the names of its functions
// and without being in the schema.
func TestDocsRoutesDefault(t *testing.T) {
	t.Parallel()
	a := New(Title("T"))
	Get(a, "/x", func(context.Context, oatNone) (any, error) { return nil, nil }, Name("x"))
	for path, want := range map[string]string{
		"/docs": "<title>T - Swagger UI</title>", "/redoc": "<title>T - ReDoc</title>",
		"/docs/oauth2-redirect": "window.opener.swaggerUIRedirectOauth2", "/openapi.json": `"title":"T"`,
	} {
		rec := docsGet(a, path, "", nil)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s: %d %.200s", path, rec.Code, rec.Body.String())
		}
	}
	if rec := docsGet(a, "/openapi.json", "", nil); rec.Header().Get("Content-Type") != "application/json" {
		t.Errorf("openapi.json Content-Type %q", rec.Header().Get("Content-Type"))
	}
	if strings.Contains(oatJSON(t, a), "swagger_ui_html") || strings.Contains(oatJSON(t, a), `"/docs"`) {
		t.Errorf("docs routes are in the schema: %s", oatJSON(t, a))
	}
	// The router of the App has the routes that were registered, not the docs routes.
	if n := len(a.router.snapshot()); n != 1 {
		t.Errorf("the router has %d routes, want 1", n)
	}
	// Starlette's Route: GET and HEAD.
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/docs", nil))
	if rec.Code != 405 || rec.Header().Get("Allow") != "GET, HEAD" {
		t.Errorf("POST /docs: %d Allow=%q", rec.Code, rec.Header().Get("Allow"))
	}
	rec = httptest.NewRecorder()
	a.ServeHTTP(rec, httptest.NewRequest(http.MethodHead, "/openapi.json", nil))
	if rec.Code != 200 || rec.Header().Get("Content-Length") == "" {
		t.Errorf("HEAD /openapi.json: %d %v", rec.Code, rec.Header())
	}
	// url_path_for of the names.
	for name, want := range map[string]string{
		"openapi": "/openapi.json", "swagger_ui_html": "/docs", "swagger_ui_redirect": "/docs/oauth2-redirect", "redoc_html": "/redoc",
	} {
		if err := a.Build(); err != nil {
			t.Fatal(err)
		}
		p, err := a.URLPathFor(name, nil)
		if err != nil || p.Path != want {
			t.Errorf("URLPathFor(%q) = %v, %v; want %s", name, p, err, want)
		}
	}
}

// A docs route comes before the routes of the application (FastAPI.setup runs in __init__).
func TestDocsRoutesComeFirst(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/docs", func(context.Context, oatNone) (string, error) { return "mine", nil }, Name("mine"))
	if rec := docsGet(a, "/docs", "", nil); !strings.Contains(rec.Body.String(), "SwaggerUIBundle") {
		t.Errorf("the docs page lost to the application's route: %s", rec.Body.String())
	}
	b := New(DocsURL(""))
	Get(b, "/docs", func(context.Context, oatNone) (string, error) { return "mine", nil }, Name("mine"))
	if rec := docsGet(b, "/docs", "", nil); rec.Body.String() != `"mine"` {
		t.Errorf("DocsURL(\"\"): %s", rec.Body.String())
	}
}

func TestDocsDisabled(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		opts []AppOption
		live []string
		dead []string
	}{
		{"openapi_url none", []AppOption{OpenAPIURL("")}, nil, []string{"/docs", "/redoc", "/docs/oauth2-redirect", "/openapi.json"}},
		{"docs_url none", []AppOption{DocsURL("")}, []string{"/redoc", "/openapi.json"}, []string{"/docs", "/docs/oauth2-redirect"}},
		{"redoc_url none", []AppOption{RedocURL("")}, []string{"/docs", "/docs/oauth2-redirect", "/openapi.json"}, []string{"/redoc"}},
		{"no redirect page", []AppOption{SwaggerUIOAuth2RedirectURL("")}, []string{"/docs", "/redoc"}, []string{"/docs/oauth2-redirect"}},
		{"other paths", []AppOption{OpenAPIURL("/o.json"), DocsURL("/d"), RedocURL("/r")}, []string{"/o.json", "/d", "/r", "/docs/oauth2-redirect"}, []string{"/docs", "/redoc", "/openapi.json"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := New(tc.opts...)
			for _, p := range tc.live {
				if rec := docsGet(a, p, "", nil); rec.Code != 200 {
					t.Errorf("%s: %d", p, rec.Code)
				}
			}
			for _, p := range tc.dead {
				if rec := docsGet(a, p, "", nil); rec.Code != 404 || rec.Body.String() != `{"detail":"Not Found"}` {
					t.Errorf("%s: %d %s", p, rec.Code, rec.Body.String())
				}
			}
		})
	}
}

// The root path comes from the server (conninfo), never from a request header, and it is
// escaped where it is written.
func TestDocsRootPath(t *testing.T) {
	t.Parallel()
	a := New()
	h := http.Header{"X-Forwarded-Prefix": {"/evil'</script>"}, "X-Forwarded-Host": {"evil.example"}}
	for _, p := range []string{"/docs", "/redoc", "/openapi.json"} {
		body := docsGet(a, p, "", h).Body.String()
		if strings.Contains(body, "evil") {
			t.Errorf("%s follows a request header: %.300s", p, body)
		}
	}
	rec := docsGet(a, "/docs", "/api/v1/", nil)
	if !strings.Contains(rec.Body.String(), "url: '/api/v1/openapi.json'") ||
		!strings.Contains(rec.Body.String(), "window.location.origin + '/api/v1/docs/oauth2-redirect'") {
		t.Errorf("swagger: %s", rec.Body.String())
	}
	if rec := docsGet(a, "/redoc", "/api/v1", nil); !strings.Contains(rec.Body.String(), `<redoc spec-url="/api/v1/openapi.json">`) {
		t.Errorf("redoc: %s", rec.Body.String())
	}
	var doc struct {
		Servers []struct{ URL string } `json:"servers"`
	}
	if err := json.Unmarshal(docsGet(a, "/openapi.json", "/api/v1/", nil).Body.Bytes(), &doc); err != nil || len(doc.Servers) != 1 || doc.Servers[0].URL != "/api/v1" {
		t.Errorf("servers: %+v %v", doc, err)
	}
	// The value is data: a root path with quotes and a closing tag stays inside the
	// literal and inside the JSON string.
	nasty := "/x'</script><script>alert(1)//"
	body := docsGet(a, "/docs", nasty, nil).Body.String()
	if strings.Contains(body, "<script>alert") || strings.Contains(body, nasty[:4]+"</") {
		t.Errorf("root path escaped the script: %s", body)
	}
	if !strings.Contains(body, `url: '/x\u0027\u003c/script\u003e`) {
		t.Errorf("root path was not escaped for JavaScript: %s", body)
	}
	if err := json.Unmarshal(docsGet(a, "/openapi.json", nasty, nil).Body.Bytes(), &doc); err != nil || doc.Servers[0].URL != strings.TrimRight(nasty, "/") {
		t.Errorf("servers with a nasty root path: %+v %v", doc, err)
	}
	// root_path_in_servers=False leaves the servers alone.
	b := New(RootPathInServers(false))
	if strings.Contains(docsGet(b, "/openapi.json", "/api", nil).Body.String(), `"servers"`) {
		t.Error("RootPathInServers(false) still adds servers")
	}
	if !strings.Contains(docsGet(b, "/docs", "/api", nil).Body.String(), "url: '/api/openapi.json'") {
		t.Error("the docs page lost the root path")
	}
}

// A mounted application is served with the prefix of the mount as its root path.
func TestDocsOfMountedApp(t *testing.T) {
	t.Parallel()
	sub := New(Title("Sub"))
	main := New()
	main.Mount("/sub", sub)
	body := docsGet(main, "/sub/docs", "", nil).Body.String()
	if !strings.Contains(body, "url: '/sub/openapi.json'") || !strings.Contains(body, "<title>Sub - Swagger UI</title>") {
		t.Errorf("sub docs: %s", body)
	}
	if !strings.Contains(docsGet(main, "/sub/openapi.json", "", nil).Body.String(), `"servers":[{"url":"/sub"}]`) {
		t.Error("sub openapi.json has no server for the mount")
	}
}

// What is written into the page is escaped for where it is written.
func TestSwaggerUIHTMLEscapes(t *testing.T) {
	t.Parallel()
	resp, err := SwaggerUIHTML(SwaggerUIConfig{
		OpenAPIURL:        "/o'</script>.json",
		Title:             `A </title><script>alert(1)</script> & "B"`,
		SwaggerJSURL:      `/a"><script>x</script>.js`,
		SwaggerCSSURL:     `/c.css?a=1&b=2`,
		SwaggerFaviconURL: `/f"onload="x`,
		OAuth2RedirectURL: "/cb'+alert(1)+'",
		InitOAuth:         map[string]any{"x": "</script><!--", "y": "\u2028"},
		Parameters:        map[string]any{"deepLinking": "</script>", "k<": "&"},
	})
	if err != nil {
		t.Fatal(err)
	}
	html := resp.Content
	// Remove the template's own tags; nothing the caller gave may add one.
	if n := strings.Count(html, "</script>"); n != 2 {
		t.Errorf("%d closing script tags, want the 2 of the template:\n%s", n, html)
	}
	if n := strings.Count(html, "<script"); n != 2 {
		t.Errorf("%d script tags, want 2:\n%s", n, html)
	}
	for _, bad := range []string{"alert(1)</", "<script>alert", "<script>x", `"onload="`, "<!--</", "\u2028"} {
		if strings.Contains(html, bad) {
			t.Errorf("the page contains %q:\n%s", bad, html)
		}
	}
	for _, want := range []string{
		`<title>A &lt;/title&gt;&lt;script&gt;alert(1)&lt;/script&gt; &amp; &quot;B&quot;</title>`,
		`href="/c.css?a=1&amp;b=2"`,
		`url: '/o\u0027\u003c/script\u003e.json'`,
		`window.location.origin + '/cb\u0027+alert(1)+\u0027'`,
		`"deepLinking": "\u003c/script\u003e",`,
		`"k\u003c": "\u0026",`,
		`ui.initOAuth({"x": "\u003c/script\u003e\u003c!--", "y": "\u2028"})`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("the page lacks %q:\n%s", want, html)
		}
	}
}

func TestReDocHTMLEscapes(t *testing.T) {
	t.Parallel()
	html := ReDocHTML(ReDocConfig{OpenAPIURL: `/o"><script>`, Title: "<b>", ReDocJSURL: "/r.js?a&b"}).Content
	for _, want := range []string{"<title>&lt;b&gt;</title>", `spec-url="/o&quot;&gt;&lt;script&gt;"`, `src="/r.js?a&amp;b"`} {
		if !strings.Contains(html, want) {
			t.Errorf("lacks %q:\n%s", want, html)
		}
	}
	if strings.Contains(html, "<script>") {
		t.Errorf("injected script:\n%s", html)
	}
}

// swagger_ui_parameters: the defaults first, a given default keeps its place, the rest
// follows in sorted order; an ordered map keeps its order.
func TestSwaggerParametersOrder(t *testing.T) {
	t.Parallel()
	ordered := openapi.NewMap[any](2)
	ordered.Set("z", 1)
	ordered.Set("a", 2)
	got, err := swaggerParametersBlock(map[string]any{"b": ordered, "a": nil, "layout": "StandaloneLayout"})
	if err != nil {
		t.Fatal(err)
	}
	want := "\"dom_id\": \"#swagger-ui\",\n\"layout\": \"StandaloneLayout\",\n\"deepLinking\": true,\n\"showExtensions\": true,\n" +
		"\"showCommonExtensions\": true,\n\"a\": null,\n\"b\": {\"z\": 1, \"a\": 2},\n"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	d := SwaggerUIDefaultParameters()
	d["layout"] = "x" // a copy
	if SwaggerUIDefaultParameters()["layout"] != "BaseLayout" {
		t.Error("SwaggerUIDefaultParameters shares its map")
	}
}

func TestDocsJSONValues(t *testing.T) {
	t.Parallel()
	type s struct {
		B int    `json:"b"`
		A string `json:"a"`
	}
	tests := []struct {
		in   any
		want string
	}{
		{nil, "null"}, {true, "true"}, {int8(-3), "-3"}, {uint16(7), "7"}, {2.5, "2.5"}, {1.0, "1.0"},
		{float32(0.5), "0.5"}, {1e16, "1e+16"}, {1e-5, "1e-05"},
		{[]string{"a<", "b"}, `["a\u003c", "b"]`}, {map[string]any(nil), "null"},
		{s{B: 1, A: "x"}, `{"b": 1, "a": "x"}`}, // the order of the fields
		{map[string]int{"y": 1, "x": 2}, `{"x": 2, "y": 1}`},
		{"\x00\x1f\u007f\u00e9\U0001f600", `"\u0000\u001f\u007f\u00e9\ud83d\ude00"`},
		{"\xff", `"\ufffd"`},
		{json.Number("12"), "12"},
	}
	for _, tc := range tests {
		got, err := appendDocsJSON(nil, tc.in)
		if err != nil || string(got) != tc.want {
			t.Errorf("%#v: %s, %v; want %s", tc.in, got, err, tc.want)
		}
	}
	nan, _ := appendDocsJSON(nil, []any{nanValue(), infValue(1), infValue(-1)})
	if string(nan) != "[NaN, Infinity, -Infinity]" {
		t.Errorf("non-finite floats: %s", nan)
	}
	// Errors: a value JSON cannot hold, and a value that contains itself.
	if _, err := appendDocsJSON(nil, make(chan int)); err == nil {
		t.Error("a channel was written")
	}
	loop := map[string]any{}
	loop["me"] = loop
	if _, err := appendDocsJSON(nil, loop); !errors.Is(err, errDocsJSONDepth) {
		t.Errorf("a self-referencing map: %v", err)
	}
}

func nanValue() float64 { var z float64; return z / z }

func infValue(sign int) float64 {
	var z float64
	if sign < 0 {
		return -1 / z
	}
	return 1 / z
}

// A value that cannot be written is a Build error (and an error of SwaggerUIHTML), not a
// failing page.
func TestDocsBadParametersFailBuild(t *testing.T) {
	t.Parallel()
	a := New(SwaggerUIParameters(map[string]any{"bad": make(chan int)}))
	err := a.Build()
	if err == nil || !strings.Contains(err.Error(), "SwaggerUIParameters") || !strings.Contains(err.Error(), `"bad"`) {
		t.Errorf("Build() = %v", err)
	}
	b := New(SwaggerUIInitOAuth(map[string]any{"bad": func() {}}))
	if err := b.Build(); err == nil || !strings.Contains(err.Error(), "SwaggerUIInitOAuth") {
		t.Errorf("Build() = %v", err)
	}
	// With the docs disabled the options are not used, so they are not checked.
	if err := New(DocsURL(""), SwaggerUIParameters(map[string]any{"bad": make(chan int)})).Build(); err != nil {
		t.Errorf("Build() = %v", err)
	}
	if _, err := SwaggerUIHTML(SwaggerUIConfig{Parameters: map[string]any{"bad": make(chan int)}}); err == nil {
		t.Error("SwaggerUIHTML accepted a channel")
	}
}

// ---- caching and the OpenAPI function (P4-05) -------------------------------------------

// The document and its JSON are made once per Build, however many requests ask.
func TestOpenAPIGeneratedOncePerBuild(t *testing.T) {
	t.Parallel()
	a := New()
	var calls atomic.Int32
	a.SetOpenAPIFunc(func(app *App) (*openapi.Document, error) {
		calls.Add(1)
		return app.GenerateOpenAPI()
	})
	Get(a, "/x", func(context.Context, oatNone) (any, error) { return nil, nil }, Name("x"))
	first := docsGet(a, "/openapi.json", "", nil).Body.String()
	for range 5 {
		if got := docsGet(a, "/openapi.json", "", nil).Body.String(); got != first {
			t.Fatal("the document changed")
		}
		if _, err := a.OpenAPIJSON(); err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 1 {
		t.Errorf("generated %d times, want 1", calls.Load())
	}
	// A late route makes the next request generate it again.
	Get(a, "/y", func(context.Context, oatNone) (any, error) { return nil, nil }, Name("y"))
	if got := docsGet(a, "/openapi.json", "", nil).Body.String(); !strings.Contains(got, `"/y"`) {
		t.Errorf("the late route is not documented: %s", got)
	}
	if calls.Load() != 2 {
		t.Errorf("generated %d times after the late route, want 2", calls.Load())
	}
}

// OpenAPIJSON hands out a copy; the cached bytes cannot be damaged.
func TestOpenAPIJSONCopy(t *testing.T) {
	t.Parallel()
	a := New()
	b1, err := a.OpenAPIJSON()
	if err != nil {
		t.Fatal(err)
	}
	want := string(b1)
	for i := range b1 {
		b1[i] = 'x'
	}
	if b2, _ := a.OpenAPIJSON(); string(b2) != want {
		t.Error("the cached bytes were changed through the result")
	}
	if rec := docsGet(a, "/openapi.json", "", nil); rec.Body.String() != want {
		t.Error("the endpoint serves other bytes")
	}
}

// The JSON of a root path is cached with the document, up to a bound.
func TestOpenAPIRootPathVariantsAreBounded(t *testing.T) {
	t.Parallel()
	a := New()
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
	oa, _ := a.oaOf()
	for i := range 3 * maxRootPathVariants {
		rp := "/r" + string(rune('a'+i%26)) + strings.Repeat("x", i)
		if !strings.Contains(docsGet(a, "/openapi.json", rp, nil).Body.String(), `"url":"`+rp+`"`) {
			t.Fatalf("root path %q missing", rp)
		}
	}
	oa.mu.Lock()
	n := len(oa.variants)
	oa.mu.Unlock()
	if n > maxRootPathVariants {
		t.Errorf("%d variants are kept, the bound is %d", n, maxRootPathVariants)
	}
}

func TestSetOpenAPIFunc(t *testing.T) {
	t.Parallel()
	t.Run("extends the generated document", func(t *testing.T) {
		t.Parallel()
		a := New()
		Get(a, "/items/", func(context.Context, oatNone) (any, error) { return nil, nil }, Name("read_items"))
		a.SetOpenAPIFunc(func(app *App) (*openapi.Document, error) {
			doc, err := app.GenerateOpenAPI()
			if err != nil {
				return nil, err
			}
			doc.Info.Title, doc.Info.Version = "Custom title", "2.5.0"
			doc.Info.Summary = "This is a very custom OpenAPI schema"
			doc.Info.Extra = openapi.NewMap[any](1)
			doc.Info.Extra.Set("x-logo", map[string]any{"url": "https://example.com/logo.png"})
			return doc, nil
		})
		got := docsGet(a, "/openapi.json", "", nil).Body.String()
		want := `"info":{"title":"Custom title","summary":"This is a very custom OpenAPI schema","version":"2.5.0","x-logo":{"url":"https://example.com/logo.png"}}`
		if !strings.Contains(got, want) {
			t.Errorf("got %s", got)
		}
		doc, err := a.OpenAPI()
		if err != nil || doc.Info.Title != "Custom title" {
			t.Errorf("OpenAPI() = %v, %v", doc, err)
		}
		// The built-in generator is still there, and gives a fresh document each time.
		d1, _ := a.GenerateOpenAPI()
		d2, _ := a.GenerateOpenAPI()
		if d1 == d2 || d1.Info.Title != "FastAPI" {
			t.Errorf("GenerateOpenAPI: %p %p %q", d1, d2, d1.Info.Title)
		}
		// nil restores it.
		a.SetOpenAPIFunc(nil)
		if got := docsGet(a, "/openapi.json", "", nil).Body.String(); !strings.Contains(got, `"title":"FastAPI"`) {
			t.Errorf("after nil: %s", got)
		}
	})
	t.Run("errors are Build errors", func(t *testing.T) {
		t.Parallel()
		boom := errors.New("boom")
		a := New()
		a.SetOpenAPIFunc(func(*App) (*openapi.Document, error) { return nil, boom })
		if err := a.Build(); !errors.Is(err, boom) || !strings.Contains(err.Error(), "SetOpenAPIFunc") {
			t.Errorf("Build() = %v", err)
		}
		b := New()
		b.SetOpenAPIFunc(func(*App) (*openapi.Document, error) { return nil, nil })
		if err := b.Build(); err == nil || !strings.Contains(err.Error(), "nil document") {
			t.Errorf("Build() = %v", err)
		}
		c := New()
		c.SetOpenAPIFunc(func(*App) (*openapi.Document, error) { panic("oops") })
		if err := c.Build(); err == nil || !strings.Contains(err.Error(), "oops") {
			t.Errorf("Build() = %v", err)
		}
	})
	t.Run("asking for the document being made fails instead of hanging", func(t *testing.T) {
		t.Parallel()
		// With the document disabled it is generated lazily, outside Build.
		a := New(OpenAPIURL(""))
		a.SetOpenAPIFunc(func(app *App) (*openapi.Document, error) {
			_, err := app.OpenAPI()
			return nil, err
		})
		if err := a.Build(); err != nil {
			t.Fatal(err)
		}
		if _, err := a.OpenAPI(); err == nil || !strings.Contains(err.Error(), "GenerateOpenAPI") {
			t.Errorf("OpenAPI() = %v", err)
		}
	})
	t.Run("disabled document is generated on demand", func(t *testing.T) {
		t.Parallel()
		a := New(OpenAPIURL(""))
		var calls int
		a.SetOpenAPIFunc(func(app *App) (*openapi.Document, error) { calls++; return app.GenerateOpenAPI() })
		if err := a.Build(); err != nil || calls != 0 {
			t.Fatalf("Build() = %v after %d calls", err, calls)
		}
		for range 3 {
			if _, err := a.OpenAPIJSON(); err != nil {
				t.Fatal(err)
			}
		}
		if calls != 1 {
			t.Errorf("%d calls, want 1", calls)
		}
	})
}

// The document, its JSON and the late registrations may race: -race -count=20.
func TestOpenAPICacheConcurrency(t *testing.T) {
	t.Parallel()
	a := New(Title("C"))
	Get(a, "/x", func(context.Context, oatNone) (any, error) { return nil, nil }, Name("x"))
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range 40 {
				switch (i + j) % 4 {
				case 0:
					if b, err := a.OpenAPIJSON(); err != nil || !strings.Contains(string(b), `"title":"C"`) {
						t.Errorf("OpenAPIJSON: %v", err)
						return
					}
				case 1:
					rec := docsGet(a, "/openapi.json", "/p"+string(rune('a'+j%3)), nil)
					if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"servers"`) {
						t.Errorf("GET: %d", rec.Code)
						return
					}
				case 2:
					if _, err := a.OpenAPI(); err != nil {
						t.Errorf("OpenAPI: %v", err)
						return
					}
				default:
					if i == 0 {
						a.invalidate()
					} else if rec := docsGet(a, "/docs", "", nil); rec.Code != 200 {
						t.Errorf("GET /docs: %d", rec.Code)
						return
					}
				}
			}
		}()
	}
	wg.Wait()
}

// The endpoint that serves the cached document allocates a few small objects, not the
// document.
func TestOpenAPIEndpointAllocs(t *testing.T) {
	a := New()
	for _, p := range []string{"/a", "/b", "/c"} {
		Get(a, p, func(context.Context, oatNone) (any, error) { return nil, nil }, Name("n"+p[1:]))
	}
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.openAPIResponse(""); err != nil {
		t.Fatal(err)
	}
	n := testing.AllocsPerRun(100, func() {
		if _, err := a.openAPIResponse(""); err != nil {
			t.Fatal(err)
		}
	})
	if n != 0 {
		t.Errorf("openAPIResponse allocates %v times per call, want 0", n)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/openapi.json", nil)
	n = testing.AllocsPerRun(100, func() {
		rec.Body.Reset()
		a.serveOpenAPI(rec, req)
	})
	if n > 12 {
		t.Errorf("serveOpenAPI allocates %v times per call, want a few", n)
	}
}

// ---- GenerateOpenAPI hands out a document that nothing else holds ------------------------

type gaModel struct {
	Name string   `json:"name" examples:"[\"a\",\"b\"]"`
	Tags []string `json:"tags" default:"[\"x\"]"`
	Opts struct {
		K string `json:"k" default:"v"`
	} `json:"opts"`
}

func gaApp() *App {
	ex := openapi.NewMap[*openapi.Example](1)
	ex.Set("one", &openapi.Example{Summary: "s", Value: map[string]any{"name": "Foo", "list": []any{1, 2}}})
	extra := map[string]any{"x-nested": map[string]any{"list": []any{"a", map[string]any{"b": 1}}}}
	a := New(
		Contact(openapi.Contact{Name: "n", URL: "https://example.com"}),
		License(openapi.License{Name: "MIT"}),
		Servers(openapi.Server{URL: "https://x.example", Description: "d"}),
		OpenAPITags(openapi.Tag{Name: "t", Description: "td"}),
		OpenAPIExternalDocs(openapi.ExternalDocumentation{URL: "https://docs.example"}),
	)
	Post(a, "/items/{id}", func(context.Context, struct {
		ID   int     `path:"id"`
		Q    *string `query:"q"`
		Body gaModel `body:""`
	}) (gaModel, error) {
		return gaModel{}, nil
	}, Name("put_item"), Tags("t"),
		ParameterExamples(openapi.InQuery, "q", ex), BodyExamples(ex), OpenAPIExtra(extra),
		Responses(map[string]ResponseSpec{"404": {
			Description: "nope",
			Content:     map[string]any{"application/json": map[string]any{"example": map[string]any{"detail": []any{"x"}}}},
			Extra:       map[string]any{"headers": map[string]any{"X-A": map[string]any{"schema": map[string]any{"type": "string"}}}},
		}}))
	return a
}

// refsOf collects the addresses of every pointer, map and slice that v holds, reading
// unexported fields too.
func refsOf(v reflect.Value, seen map[uintptr]bool) {
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() || seen[v.Pointer()] {
			return
		}
		seen[v.Pointer()] = true
		refsOf(v.Elem(), seen)
	case reflect.Map:
		if v.IsNil() || seen[v.Pointer()] {
			return
		}
		seen[v.Pointer()] = true
		for it := v.MapRange(); it.Next(); {
			refsOf(it.Value(), seen)
		}
	case reflect.Slice:
		if v.Len() == 0 {
			return
		}
		p := v.Pointer()
		if seen[p] {
			return
		}
		seen[p] = true
		for i := range v.Len() {
			refsOf(v.Index(i), seen)
		}
	case reflect.Interface:
		if !v.IsNil() {
			refsOf(v.Elem(), seen)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			refsOf(v.Field(i), seen)
		}
	case reflect.Array:
		for i := range v.Len() {
			refsOf(v.Index(i), seen)
		}
	}
}

// No pointer, map or slice of a generated document is held by another document or by the
// application's definitions, so a caller that changes the document it got cannot damage
// the next one.
func TestGenerateOpenAPIIsIndependent(t *testing.T) {
	t.Parallel()
	a := gaApp()
	d1, err := a.GenerateOpenAPI()
	if err != nil {
		t.Fatal(err)
	}
	d2, _ := a.GenerateOpenAPI()
	d3, err := a.OpenAPI()
	if err != nil {
		t.Fatal(err)
	}
	s1, s2, s3 := map[uintptr]bool{}, map[uintptr]bool{}, map[uintptr]bool{}
	refsOf(reflect.ValueOf(d1), s1)
	refsOf(reflect.ValueOf(d2), s2)
	refsOf(reflect.ValueOf(d3), s3)
	if len(s1) < 50 {
		t.Fatalf("the walk saw only %d references", len(s1))
	}
	for p := range s1 {
		if s2[p] || s3[p] {
			t.Errorf("reference %#x is shared between documents", p)
		}
	}
	for p := range s2 {
		if s3[p] {
			t.Errorf("reference %#x is shared between documents", p)
		}
	}
	// The application's own configuration is not reachable from the document.
	cfg := map[uintptr]bool{}
	refsOf(reflect.ValueOf(&a.cfg), cfg)
	refsOf(reflect.ValueOf(a.router.snapshot()), cfg)
	for p := range s1 {
		if cfg[p] {
			t.Errorf("reference %#x of the document is part of the application's definitions", p)
		}
	}
}

// Changing nested values of a generated document leaves the next one and the cached JSON
// as they were.
func TestGenerateOpenAPIMutationIsHarmless(t *testing.T) {
	t.Parallel()
	a := gaApp()
	before, err := a.OpenAPIJSON()
	if err != nil {
		t.Fatal(err)
	}
	d, _ := a.GenerateOpenAPI()
	d.Info.Title = "changed"
	d.Info.Contact.Name = "changed"
	d.Servers[0].URL = "changed"
	d.Tags[0].Name = "changed"
	d.ExternalDocs.URL = "changed"
	mutateRaw(d.Paths)
	mutateRaw(d.Components)
	d.Paths.Set("/new", "x")
	again, _ := a.GenerateOpenAPI()
	if got, _ := again.AppendJSON(nil); string(got) != string(before) {
		t.Errorf("the next document was changed:\n%s", firstDiffText(string(before), string(got)))
	}
	if got, _ := a.OpenAPIJSON(); string(got) != string(before) {
		t.Errorf("the cached JSON was changed:\n%s", firstDiffText(string(before), string(got)))
	}
}

// mutateRaw changes what it can reach: strings in lists and maps, in place.
func mutateRaw(v any) {
	switch x := v.(type) {
	case *openapi.Map[any]:
		for k, e := range x.All() {
			if s, ok := e.(string); ok {
				x.Set(k, s+"!")
			} else {
				mutateRaw(e)
			}
		}
		x.Set("added", 1)
	case []any:
		for i, e := range x {
			if s, ok := e.(string); ok {
				x[i] = s + "!"
			} else {
				mutateRaw(e)
			}
		}
	case map[string]any:
		for k, e := range x {
			if s, ok := e.(string); ok {
				x[k] = s + "!"
			} else {
				mutateRaw(e)
			}
		}
		x["added"] = 1
	case *jsonx.Object:
		for k, e := range x.All() {
			if s, ok := e.(string); ok {
				x.Set(k, s+"!")
			} else {
				mutateRaw(e)
			}
		}
		x.Set("added", 1)
	case *openapi.Components:
		if x != nil {
			mutateRaw(x.Schemas)
		}
	}
}

func firstDiffText(a, b string) string {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			lo := max(i-40, 0)
			return "want ..." + a[lo:min(i+60, len(a))] + "\n got ..." + b[lo:min(i+60, len(b))]
		}
	}
	return "lengths differ"
}

// The recipe of FastAPI's extending-openapi page, written with a cache of its own (the
// app.openapi_schema of the Python code) that is reset on every Build, is safe while
// requests are served from the bytes of an older Build.
func TestSetOpenAPIFuncRecipeIsRaceFree(t *testing.T) {
	t.Parallel()
	a := gaApp()
	var mu sync.Mutex
	var cached *openapi.Document
	a.SetOpenAPIFunc(func(app *App) (*openapi.Document, error) {
		mu.Lock()
		defer mu.Unlock()
		if cached != nil {
			return cached, nil
		}
		doc, err := app.GenerateOpenAPI()
		if err != nil {
			return nil, err
		}
		doc.Info.Title = "Custom"
		doc.Info.Extra = openapi.NewMap[any](1)
		doc.Info.Extra.Set("x-logo", map[string]any{"url": "u"})
		cached = doc
		return doc, nil
	})
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range 30 {
				switch {
				case i == 0 && j%5 == 0:
					// A late registration: the next Build runs the function again, which
					// hands out the cached document (the recipe) and its bytes are made again.
					Get(a, "/late"+string(rune('a'+j%26))+string(rune('a'+j/26)), func(context.Context, oatNone) (any, error) { return nil, nil }, Name("late"+string(rune('a'+j%26))+string(rune('a'+j/26))))
				case i%2 == 1:
					if rec := docsGet(a, "/openapi.json", "/p", nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"x-logo":{"url":"u"}`) {
						t.Errorf("GET: %d", rec.Code)
						return
					}
				default:
					if b, err := a.OpenAPIJSON(); err != nil || !strings.Contains(string(b), `"title":"Custom"`) {
						t.Errorf("OpenAPIJSON: %v", err)
						return
					}
				}
			}
		}()
	}
	wg.Wait()
}

// A client that makes up root paths (a mount "/{tenant}/api") cannot push out a root path
// that is in use: the cache keeps the most recently used ones.
func TestOpenAPIRootPathCacheIsLRU(t *testing.T) {
	t.Parallel()
	a := New()
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
	hot, err := a.openAPIForRootPath("/hot")
	if err != nil {
		t.Fatal(err)
	}
	for i := range 3 * maxRootPathVariants {
		if _, err := a.openAPIForRootPath("/tenant" + strings.Repeat("x", i)); err != nil {
			t.Fatal(err)
		}
		again, err := a.openAPIForRootPath("/hot")
		if err != nil {
			t.Fatal(err)
		}
		if &again[0] != &hot[0] {
			t.Fatalf("after %d other root paths the bytes of the root path in use were made again", i+1)
		}
	}
	oa, _ := a.oaOf()
	oa.mu.Lock()
	n, m := len(oa.variants), oa.lru.Len()
	oa.mu.Unlock()
	if n != maxRootPathVariants || m != maxRootPathVariants {
		t.Errorf("%d map entries and %d list entries, want %d", n, m, maxRootPathVariants)
	}
}

// A json.Number is written only if it is a number of the JSON grammar; Go's float parser
// also takes "Inf", "nan", "infinity" and hexadecimal floats.
func TestDocsJSONNumbers(t *testing.T) {
	t.Parallel()
	for _, ok := range []string{"0", "-0", "12", "-1.5e+3", "1E5", "0.25"} {
		if got, err := appendDocsJSON(nil, json.Number(ok)); err != nil || string(got) != ok {
			t.Errorf("%q: %s %v", ok, got, err)
		}
	}
	for _, bad := range []string{"", "Inf", "-Inf", "nan", "NaN", "infinity", "0x1p-2", "1 ", " 1", "+1", "01", "1.", ".5", "1e", "[1]", "1,2", "0b1", "1_0"} {
		if got, err := appendDocsJSON(nil, json.Number(bad)); err == nil {
			t.Errorf("%q was written as %s", bad, got)
		}
	}
	// Reported as a Build error through the option.
	if err := New(SwaggerUIParameters(map[string]any{"n": json.Number("Inf")})).Build(); err == nil || !strings.Contains(err.Error(), "invalid number") {
		t.Errorf("Build() = %v", err)
	}
}

// Invalid UTF-8 is replaced with U+FFFD on every path of the escapers.
func TestDocsEscapeInvalidUTF8(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"/a\xffb":                  "/a\xef\xbf\xbdb",
		"/a\xffb'":                 "/a\xef\xbf\xbdb\\u0027",
		"\xc3(":                    "\xef\xbf\xbd(",
		"ok \xc3\xa9 \xe2\x80\xa8": "ok \xc3\xa9 \\u2028",
	} {
		if got := jsStringEscape(in); got != want {
			t.Errorf("jsStringEscape(%q) = %q, want %q", in, got, want)
		}
	}
	if got := htmlEscape("a\xff<"); got != "a\xef\xbf\xbd&lt;" {
		t.Errorf("htmlEscape = %q", got)
	}
}
