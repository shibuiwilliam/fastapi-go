package core

import (
	"context"
	"reflect"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/openapi"
)

// Expectations come from FastAPI.__init__ and FastAPI.setup in
// .ref/fastapi/fastapi/applications.py (defaults, URL handling).

func TestNewDefaults(t *testing.T) {
	t.Parallel()
	a := New()
	c := a.cfg
	checks := []struct {
		name string
		got  any
		want any
	}{
		{"title", c.title, "FastAPI"},
		{"version", c.version, "0.1.0"},
		{"summary", c.doc.summary, ""},
		{"description", c.doc.description, ""},
		{"termsOfService", c.termsOfService, ""},
		{"openAPIURL", c.openAPIURL, "/openapi.json"},
		{"docsURL", c.docsURL, "/docs"},
		{"redocURL", c.redocURL, "/redoc"},
		{"oauth2 redirect", c.swaggerUIOAuth2RedirectURL, "/docs/oauth2-redirect"},
		{"debug", c.debug, false},
		{"redirectSlashes", c.redirectSlashes, true},
		{"rootPathInServers", c.rootPathInServers, true},
		{"separateInputOutputSchemas", c.separateInputOutputSchemas, true},
		{"lifespan", c.lifespan == nil, true},
		{"contact", c.contact == nil, true},
		{"license", c.license == nil, true},
		{"servers", len(c.servers), 0},
		{"tags", len(c.openAPITags), 0},
		{"externalDocs", c.externalDocs == nil, true},
		{"deprecated", c.common.deprecated == nil, true},
		{"includeInSchema", c.common.includeInSchema == nil, true},
		{"maxBodySize", c.common.maxBodySize == nil, true},
		{"strictContentType", c.common.strictContentType == nil, true},
	}
	for _, tc := range checks {
		if !reflect.DeepEqual(tc.got, tc.want) {
			t.Errorf("%s = %#v, want %#v", tc.name, tc.got, tc.want)
		}
	}
	if a.State() == nil {
		t.Error("State() must not be nil")
	}
	if a.Webhooks() == nil {
		t.Error("Webhooks() must not be nil")
	}
	if a.Debug() {
		t.Error("Debug() default must be false")
	}
}

func TestNewIgnoresNilOptions(t *testing.T) {
	t.Parallel()
	a := New(nil, Title("x"), nil)
	if a.cfg.title != "x" {
		t.Fatalf("title = %q", a.cfg.title)
	}
}

func TestLaterOptionWins(t *testing.T) {
	t.Parallel()
	a := New(Title("a"), Title("b"), Debug(true), Debug(false))
	if a.cfg.title != "b" || a.cfg.debug {
		t.Fatalf("title=%q debug=%v", a.cfg.title, a.cfg.debug)
	}
}

func okHandler(ctx context.Context, in struct{}) (string, error) { return "", nil }

func TestAppOptions(t *testing.T) {
	t.Parallel()
	gen := func(rc RouteContext) string { return "id-" + rc.Name }
	cb := NewRouter()
	ls := func(ctx context.Context, app *App) (datastructures.State, ShutdownFunc, error) { return nil, nil, nil }
	wh := NewRouter()
	dep := di.Dependency{}

	tests := []struct {
		name  string
		opts  []AppOption
		check func(t *testing.T, a *App)
	}{
		{"Title", []AppOption{Title("My API")}, func(t *testing.T, a *App) { eq(t, a.cfg.title, "My API") }},
		{"Version", []AppOption{Version("2.1.0")}, func(t *testing.T, a *App) { eq(t, a.cfg.version, "2.1.0") }},
		{"Summary", []AppOption{Summary("short")}, func(t *testing.T, a *App) { eq(t, a.cfg.doc.summary, "short") }},
		{"Description", []AppOption{Description("long **md**")}, func(t *testing.T, a *App) { eq(t, a.cfg.doc.description, "long **md**") }},
		{"TermsOfService", []AppOption{TermsOfService("http://example.com/terms/")}, func(t *testing.T, a *App) {
			eq(t, a.cfg.termsOfService, "http://example.com/terms/")
		}},
		{"Contact", []AppOption{Contact(openapi.Contact{Name: "Deadpoolio", URL: "http://x-force.example.com/contact/", Email: "dp@x-force.example.com"})}, func(t *testing.T, a *App) {
			if a.cfg.contact == nil || a.cfg.contact.Name != "Deadpoolio" || a.cfg.contact.Email != "dp@x-force.example.com" {
				t.Fatalf("contact = %+v", a.cfg.contact)
			}
		}},
		{"License", []AppOption{License(openapi.License{Name: "Apache 2.0", Identifier: "MIT"})}, func(t *testing.T, a *App) {
			if a.cfg.license == nil || a.cfg.license.Name != "Apache 2.0" || a.cfg.license.Identifier != "MIT" {
				t.Fatalf("license = %+v", a.cfg.license)
			}
		}},
		{"Servers", []AppOption{Servers(openapi.Server{URL: "https://stag.example.com", Description: "Staging"}), Servers(openapi.Server{URL: "https://prod.example.com"})}, func(t *testing.T, a *App) {
			if len(a.cfg.servers) != 2 || a.cfg.servers[0].URL != "https://stag.example.com" || a.cfg.servers[1].URL != "https://prod.example.com" {
				t.Fatalf("servers = %+v", a.cfg.servers)
			}
		}},
		{"OpenAPITags", []AppOption{OpenAPITags(openapi.Tag{Name: "users", Description: "Ops"}, openapi.Tag{Name: "items"})}, func(t *testing.T, a *App) {
			if len(a.cfg.openAPITags) != 2 || a.cfg.openAPITags[0].Name != "users" || a.cfg.openAPITags[1].Name != "items" {
				t.Fatalf("tags = %+v", a.cfg.openAPITags)
			}
		}},
		{"OpenAPIExternalDocs", []AppOption{OpenAPIExternalDocs(openapi.ExternalDocumentation{Description: "More", URL: "https://docs.example.com"})}, func(t *testing.T, a *App) {
			if a.cfg.externalDocs == nil || a.cfg.externalDocs.URL != "https://docs.example.com" {
				t.Fatalf("externalDocs = %+v", a.cfg.externalDocs)
			}
		}},
		{"OpenAPIURL", []AppOption{OpenAPIURL("/api/openapi.json")}, func(t *testing.T, a *App) { eq(t, a.cfg.openAPIURL, "/api/openapi.json") }},
		{"DocsURL", []AppOption{DocsURL("/documentation")}, func(t *testing.T, a *App) { eq(t, a.cfg.docsURL, "/documentation") }},
		{"RedocURL", []AppOption{RedocURL("/redocumentation")}, func(t *testing.T, a *App) { eq(t, a.cfg.redocURL, "/redocumentation") }},
		{"SwaggerUIOAuth2RedirectURL", []AppOption{SwaggerUIOAuth2RedirectURL("/oauth")}, func(t *testing.T, a *App) { eq(t, a.cfg.swaggerUIOAuth2RedirectURL, "/oauth") }},
		{"SwaggerUIInitOAuth", []AppOption{SwaggerUIInitOAuth(map[string]any{"clientId": "abc"})}, func(t *testing.T, a *App) {
			if !reflect.DeepEqual(a.cfg.swaggerUIInitOAuth, map[string]any{"clientId": "abc"}) {
				t.Fatalf("initOAuth = %v", a.cfg.swaggerUIInitOAuth)
			}
		}},
		{"SwaggerUIParameters", []AppOption{SwaggerUIParameters(map[string]any{"syntaxHighlight": false})}, func(t *testing.T, a *App) {
			if !reflect.DeepEqual(a.cfg.swaggerUIParameters, map[string]any{"syntaxHighlight": false}) {
				t.Fatalf("parameters = %v", a.cfg.swaggerUIParameters)
			}
		}},
		{"Debug", []AppOption{Debug(true)}, func(t *testing.T, a *App) { eq(t, a.Debug(), true) }},
		{"RedirectSlashes", []AppOption{RedirectSlashes(false)}, func(t *testing.T, a *App) { eq(t, a.cfg.redirectSlashes, false) }},
		{"RootPathInServers", []AppOption{RootPathInServers(false)}, func(t *testing.T, a *App) { eq(t, a.cfg.rootPathInServers, false) }},
		{"SeparateInputOutputSchemas", []AppOption{SeparateInputOutputSchemas(false)}, func(t *testing.T, a *App) { eq(t, a.cfg.separateInputOutputSchemas, false) }},
		{"Lifespan", []AppOption{Lifespan(ls)}, func(t *testing.T, a *App) { eq(t, a.cfg.lifespan != nil, true) }},
		{"Webhooks", []AppOption{Webhooks(wh)}, func(t *testing.T, a *App) {
			if a.Webhooks() != wh {
				t.Fatal("Webhooks() must return the router given to the option")
			}
		}},
		{"Tags", []AppOption{Tags("a", "b"), Tags("c")}, func(t *testing.T, a *App) {
			eq(t, a.cfg.common.tags, []string{"a", "b", "c"})
		}},
		{"Dependencies", []AppOption{Dependencies(dep, dep)}, func(t *testing.T, a *App) { eq(t, len(a.cfg.common.dependencies), 2) }},
		{"Responses", []AppOption{Responses(map[string]ResponseSpec{"404": {Description: "nf"}}), Responses(map[string]ResponseSpec{"4XX": {Description: "bad"}, "404": {Description: "nf2"}})}, func(t *testing.T, a *App) {
			r := a.cfg.common.responses
			eq(t, len(r), 2)
			eq(t, r["404"].Description, "nf2")
			eq(t, r["4XX"].Description, "bad")
		}},
		{"Callbacks", []AppOption{Callbacks(cb)}, func(t *testing.T, a *App) {
			if len(a.cfg.common.callbacks) != 1 || a.cfg.common.callbacks[0] != cb {
				t.Fatalf("callbacks = %v", a.cfg.common.callbacks)
			}
		}},
		{"Deprecated", []AppOption{Deprecated(true)}, func(t *testing.T, a *App) {
			if a.cfg.common.deprecated == nil || !*a.cfg.common.deprecated {
				t.Fatal("deprecated not set")
			}
		}},
		{"IncludeInSchema", []AppOption{IncludeInSchema(false)}, func(t *testing.T, a *App) {
			if a.cfg.common.includeInSchema == nil || *a.cfg.common.includeInSchema {
				t.Fatal("includeInSchema not false")
			}
		}},
		{"StrictContentType", []AppOption{StrictContentType(false)}, func(t *testing.T, a *App) {
			if a.cfg.common.strictContentType == nil || *a.cfg.common.strictContentType {
				t.Fatal("strictContentType not false")
			}
		}},
		{"MaxBodySize", []AppOption{MaxBodySize(1024)}, func(t *testing.T, a *App) {
			if a.cfg.common.maxBodySize == nil || *a.cfg.common.maxBodySize != 1024 {
				t.Fatal("maxBodySize not 1024")
			}
		}},
		{"MaxFormFields", []AppOption{MaxFormFields(7)}, func(t *testing.T, a *App) { eq(t, *a.cfg.common.maxFormFields, 7) }},
		{"MaxFormFiles", []AppOption{MaxFormFiles(0)}, func(t *testing.T, a *App) { eq(t, *a.cfg.common.maxFormFiles, 0) }},
		{"MaxFormPartSize", []AppOption{MaxFormPartSize(99)}, func(t *testing.T, a *App) { eq(t, *a.cfg.common.maxFormPartSize, int64(99)) }},
		{"ResponseClass", []AppOption{ResponseClass[responses.HTMLResponse]()}, func(t *testing.T, a *App) {
			eq(t, a.cfg.common.responseClass, reflect.TypeFor[responses.HTMLResponse]())
		}},
		{"GenerateUniqueID", []AppOption{GenerateUniqueID(gen)}, func(t *testing.T, a *App) {
			eq(t, a.cfg.common.generateUniqueID(RouteContext{Name: "n"}), "id-n")
		}},
		{"ParallelDependencies", []AppOption{ParallelDependencies(true)}, func(t *testing.T, a *App) {
			if a.cfg.common.parallelDependencies == nil || !*a.cfg.common.parallelDependencies {
				t.Fatal("parallelDependencies not set")
			}
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tc.check(t, New(tc.opts...))
		})
	}
}

func eq[T any](t *testing.T, got, want T) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v, want %#v", got, want)
	}
}

func TestDocsPaths(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		opts []AppOption
		want docsPaths
	}{
		{"defaults", nil, docsPaths{openapi: "/openapi.json", docs: "/docs", oauth2Redirect: "/docs/oauth2-redirect", redoc: "/redoc"}},
		{"openapi disabled disables all", []AppOption{OpenAPIURL("")}, docsPaths{}},
		{"docs disabled disables the redirect page too", []AppOption{DocsURL("")}, docsPaths{openapi: "/openapi.json", redoc: "/redoc"}},
		{"redoc disabled", []AppOption{RedocURL("")}, docsPaths{openapi: "/openapi.json", docs: "/docs", oauth2Redirect: "/docs/oauth2-redirect"}},
		{"redirect disabled", []AppOption{SwaggerUIOAuth2RedirectURL("")}, docsPaths{openapi: "/openapi.json", docs: "/docs", redoc: "/redoc"}},
		{"custom", []AppOption{OpenAPIURL("/o.json"), DocsURL("/d"), RedocURL("/r"), SwaggerUIOAuth2RedirectURL("/cb")}, docsPaths{openapi: "/o.json", docs: "/d", oauth2Redirect: "/cb", redoc: "/r"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := New(tc.opts...).cfg.docsPaths(); got != tc.want {
				t.Fatalf("docsPaths = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestStateIsPerApp(t *testing.T) {
	t.Parallel()
	a, b := New(), New()
	a.State()["k"] = 1
	if _, ok := b.State()["k"]; ok {
		t.Fatal("state shared between apps")
	}
	if a.State()["k"] != 1 {
		t.Fatal("State() must return the same map every call")
	}
}

func TestWebhooksDefaultIsPerApp(t *testing.T) {
	t.Parallel()
	a, b := New(), New()
	if a.Webhooks() == b.Webhooks() {
		t.Fatal("webhooks router shared between apps")
	}
	w := a.Webhooks()
	if a.Webhooks() != w {
		t.Fatal("Webhooks() must be stable")
	}
}

func TestOverrideStore(t *testing.T) {
	t.Parallel()
	a := New()
	ti := reflect.TypeFor[int]()
	if _, ok := a.overrides.get(ti); ok {
		t.Fatal("unexpected override")
	}
	a.overrides.set(ti, "provider")
	if v, ok := a.overrides.get(ti); !ok || v != "provider" {
		t.Fatalf("get = %v, %v", v, ok)
	}
	a.overrides.delete(ti)
	if _, ok := a.overrides.get(ti); ok {
		t.Fatal("override not deleted")
	}
	a.overrides.set(ti, "x")
	a.overrides.set(reflect.TypeFor[string](), "y")
	a.ClearOverrides()
	if a.overrides.len() != 0 {
		t.Fatal("ClearOverrides did not clear")
	}
}
