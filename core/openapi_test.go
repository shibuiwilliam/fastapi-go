package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/openapi"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

type (
	oatItem struct {
		Name string `json:"name"`
	}
	oatHiddenModel struct {
		Secret string `json:"secret"`
	}
	oatBad struct {
		C int `json:"c"`
	}
	oatNone struct{}
)

// JSONSchema panics: the schema of an oatBad cannot be generated, though the type compiles.
func (oatBad) JSONSchema(schema.Mode) map[string]any { panic("no schema for oatBad") }

func oatHandler[In, Out any](context.Context, In) (Out, error) {
	var z Out
	return z, nil
}

func oatGet[In, Out any](r Registrar, path, name string, opts ...RouteOption) {
	Get(r, path, oatHandler[In, Out], append([]RouteOption{Name(name)}, opts...)...)
}

func oatJSON(t *testing.T, a *App) string {
	t.Helper()
	b, err := a.OpenAPIJSON()
	if err != nil {
		t.Fatalf("OpenAPIJSON: %v", err)
	}
	return string(b)
}

func TestRawOfAndDeepUpdate(t *testing.T) {
	t.Parallel()
	ordered := newRaw()
	ordered.Set("z", 1)
	ordered.Set("a", 2)
	cases := []struct {
		name         string
		main, update any
		want         string
	}{
		{"merge dicts", map[string]any{"a": map[string]any{"x": 1}}, map[string]any{"a": map[string]any{"y": 2}}, `{"a":{"x":1,"y":2}}`},
		{"concat lists", map[string]any{"a": []any{1}}, map[string]any{"a": []any{2, 3}}, `{"a":[1,2,3]}`},
		{"replace scalar by dict", map[string]any{"a": 1}, map[string]any{"a": map[string]any{"x": 1}}, `{"a":{"x":1}}`},
		{"replace dict by scalar", map[string]any{"a": map[string]any{"x": 1}}, map[string]any{"a": 1}, `{"a":1}`},
		{"replace list by dict", map[string]any{"a": []any{1}}, map[string]any{"a": map[string]any{}}, `{"a":{}}`},
		{"new key goes last", map[string]any{"b": 1}, map[string]any{"a": 2}, `{"b":1,"a":2}`},
		{"ordered update keeps its order", map[string]any{}, map[string]any{"k": ordered}, `{"k":{"z":1,"a":2}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := rawOf(tc.main).(*rawMap)
			deepUpdate(m, rawOf(tc.update).(*rawMap))
			b, err := m.MarshalJSON()
			if err != nil || string(b) != tc.want {
				t.Errorf("got %s (%v), want %s", b, err, tc.want)
			}
		})
	}
	// the key keeps its position when it is replaced
	m := rawOf(map[string]any{"a": 1}).(*rawMap)
	m.Set("b", 2)
	deepUpdate(m, rawOf(map[string]any{"a": 9}).(*rawMap))
	if b, _ := m.MarshalJSON(); string(b) != `{"a":9,"b":2}` {
		t.Errorf("replaced key moved: %s", b)
	}
}

func TestDeepUpdateDoesNotShare(t *testing.T) {
	t.Parallel()
	src := map[string]any{"a": map[string]any{"x": []any{1}}}
	dst := newRaw()
	deepUpdate(dst, rawOf(src).(*rawMap))
	a, _ := dst.Get("a")
	a.(*rawMap).Set("y", 2)
	if _, ok := src["a"].(map[string]any)["y"]; ok {
		t.Error("the update was shared with its source")
	}
}

func TestOpenAPIDescriptionCutAtFormFeed(t *testing.T) {
	t.Parallel()
	a := New()
	oatGet[oatNone, any](a, "/", "root", Description("  first line\n\f\nsecond  "))
	if got := oatJSON(t, a); !strings.Contains(got, `"description":"first line"`) || strings.Contains(got, "second") {
		t.Errorf("description not cut: %s", got)
	}
	b := New()
	oatGet[oatNone, any](b, "/", "root", Description("\fonly a cut"))
	if got := oatJSON(t, b); strings.Contains(got, `"description":"`) && !strings.Contains(got, `"description":"Successful Response"`) {
		t.Errorf("an empty description must be omitted: %s", got)
	}
}

func TestOpenAPIRootPathServers(t *testing.T) {
	t.Parallel()
	servers := func(opts ...AppOption) *App {
		a := New(opts...)
		oatGet[oatNone, any](a, "/", "root")
		return a
	}
	cases := []struct {
		name string
		app  *App
		root string
		want string
	}{
		{"no root path", servers(), "", `"paths"`},
		{"prepended at the end when there are no servers", servers(), "/api", `}},"servers":[{"url":"/api"}]}`},
		{"trailing slash", servers(), "/api/", `"servers":[{"url":"/api"}]}`},
		{"before the servers", servers(Servers(openapi.Server{URL: "https://x.example"})), "/api", `"servers":[{"url":"/api"},{"url":"https://x.example"}]`},
		{"already a server", servers(Servers(openapi.Server{URL: "/api"})), "/api", `"servers":[{"url":"/api"}]`},
		{"disabled", servers(RootPathInServers(false)), "/api", `"paths"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			b, err := tc.app.openAPIForRootPath(tc.root)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(b), tc.want) {
				t.Errorf("want %s in %s", tc.want, b)
			}
			if tc.name == "disabled" || tc.name == "no root path" {
				if strings.Contains(string(b), "/api") {
					t.Errorf("root path leaked: %s", b)
				}
			}
			var doc openapi.Document
			if err := doc.UnmarshalJSON(b); err != nil {
				t.Errorf("the document with the root path is not valid: %v", err)
			}
		})
	}
}

// With the document disabled, Build does not generate it; OpenAPI does on demand.
func TestOpenAPIDisabledIsGeneratedOnDemand(t *testing.T) {
	t.Parallel()
	a := New(OpenAPIURL(""))
	oatGet[oatNone, oatBad](a, "/bad", "bad")
	oatGet[oatNone, any](a, "/ok", "ok")
	if err := a.Build(); err != nil {
		t.Fatalf("Build with the document disabled must not generate it: %v", err)
	}
	if _, err := a.OpenAPI(); err == nil {
		t.Error("OpenAPI of an unsupported model: want an error")
	}
}

// A schema that cannot be generated is a Build error when the app serves the document.
func TestOpenAPIGenerationErrorIsABuildError(t *testing.T) {
	t.Parallel()
	a := New()
	oatGet[oatNone, oatBad](a, "/bad", "bad")
	err := a.Build()
	if err == nil {
		t.Fatal("want a Build error")
	}
	if !strings.Contains(err.Error(), "GET /bad") || !strings.Contains(err.Error(), "OpenAPI") {
		t.Errorf("the error does not name the route and the stage: %v", err)
	}
}

func TestOpenAPIExcludedRoutesAddNoModels(t *testing.T) {
	t.Parallel()
	a := New()
	oatGet[oatNone, oatItem](a, "/items", "items")
	oatGet[oatNone, oatHiddenModel](a, "/hidden", "hidden", IncludeInSchema(false))
	got := oatJSON(t, a)
	if !strings.Contains(got, `"oatItem"`) || strings.Contains(got, "oatHiddenModel") || strings.Contains(got, "/hidden") {
		t.Errorf("excluded route leaked into the document: %s", got)
	}
}

// A route with several methods has one operation per method, in registration order, and
// one operationId (the first method's, FastAPI: unique_id).
func TestOpenAPIMultipleMethods(t *testing.T) {
	t.Parallel()
	a := New()
	APIRoute(a, "/x", []string{"put", "GET", "PUT"}, oatHandler[oatNone, any], Name("multi"))
	got := oatJSON(t, a)
	// (no parameters, so the path item is the typed model: its order is get, put)
	if !strings.Contains(got, `"get":`) || !strings.Contains(got, `"put":`) {
		t.Errorf("methods: %s", got)
	}
	if strings.Count(got, `"operationId":"multi_x_put"`) != 2 {
		t.Errorf("operation ids: %s", got)
	}
}

// OpenAPIExtra values that are ordered keep their order; a Go map is sorted.
func TestOpenAPIExtraOrder(t *testing.T) {
	t.Parallel()
	ord := openapi.NewMap[any](2)
	ord.Set("x-z", 1)
	ord.Set("x-a", 2)
	a := New()
	oatGet[oatNone, any](a, "/", "root", OpenAPIExtra(map[string]any{"x-ordered": ord, "x-map": map[string]any{"b": 1, "a": 2}}))
	got := oatJSON(t, a)
	if !strings.Contains(got, `"x-ordered":{"x-z":1,"x-a":2}`) {
		t.Errorf("ordered extra: %s", got)
	}
	if !strings.Contains(got, `"x-map":{"a":2,"b":1}`) {
		t.Errorf("map extra: %s", got)
	}
}

// The ResponseSpec of the configuration is never modified by the generation: two apps
// share it, and generating twice gives the same document.
func TestOpenAPIDoesNotModifyResponseSpecs(t *testing.T) {
	t.Parallel()
	spec := ResponseSpec{
		Description: "x",
		Content:     map[string]any{"application/json": map[string]any{"example": map[string]any{"a": 1}}},
		Extra:       map[string]any{"headers": map[string]any{"X": map[string]any{"schema": map[string]any{"type": "string"}}}},
		Model:       reflect.TypeFor[oatItem](),
	}
	before := reflect.ValueOf(spec).Interface()
	var docs [2]string
	for i := range docs {
		a := New(Responses(map[string]ResponseSpec{"200": spec}))
		oatGet[oatNone, any](a, "/", "root")
		docs[i] = oatJSON(t, a)
	}
	if docs[0] != docs[1] {
		t.Error("two generations differ")
	}
	if !reflect.DeepEqual(spec, before) {
		t.Errorf("spec modified: %+v", spec)
	}
	if !strings.Contains(docs[0], `"example":{"a":1}`) || !strings.Contains(docs[0], `"X"`) {
		t.Errorf("content or headers missing: %s", docs[0])
	}
}

// A callback router that documents a route that uses it again is reported, not looped on.
func TestOpenAPICallbackCycle(t *testing.T) {
	t.Parallel()
	cb := NewRouter()
	oatGet[oatNone, any](cb, "{$url}", "notify", Callbacks(cb))
	a := New()
	oatGet[oatNone, any](a, "/", "root", Callbacks(cb))
	err := a.Build()
	if err == nil || !strings.Contains(err.Error(), "callbacks are nested too deeply") {
		t.Errorf("Build = %v", err)
	}
}

// A webhooks router given to New is documented as webhooks and not routed.
func TestOpenAPIWebhooksRouterIsNotRouted(t *testing.T) {
	t.Parallel()
	wh := NewRouter()
	oatGet[oatNone, any](wh, "event", "event")
	a := New(Webhooks(wh))
	oatGet[oatNone, any](a, "/", "root")
	got := oatJSON(t, a)
	if !strings.Contains(got, `"webhooks":{"event":`) {
		t.Errorf("webhook missing: %s", got)
	}
	if code := serveStatus(a, "/event"); code != http.StatusNotFound {
		t.Errorf("a webhook was routed: %d", code)
	}
}

func serveStatus(a *App, path string) int {
	rec := &statusRecorder{header: http.Header{}}
	a.ServeHTTP(rec, mustRequest(path))
	return rec.code
}

type statusRecorder struct {
	header http.Header
	code   int
}

func (r *statusRecorder) Header() http.Header         { return r.header }
func (r *statusRecorder) Write(b []byte) (int, error) { return len(b), nil }
func (r *statusRecorder) WriteHeader(c int)           { r.code = c }

func mustRequest(path string) *http.Request {
	r, _ := http.NewRequest(http.MethodGet, "http://testserver"+path, nil)
	return r
}

// A late registration makes the next Build generate the document again.
func TestOpenAPIRegenerationAfterLateRoute(t *testing.T) {
	t.Parallel()
	a := New()
	oatGet[oatNone, any](a, "/a", "a")
	d1, err := a.OpenAPI()
	if err != nil {
		t.Fatal(err)
	}
	oatGet[oatNone, any](a, "/b", "b")
	d2, err := a.OpenAPI()
	if err != nil {
		t.Fatal(err)
	}
	if d1 == d2 || d1.Paths.Len() != 1 || d2.Paths.Len() != 2 {
		t.Errorf("paths %d then %d", d1.Paths.Len(), d2.Paths.Len())
	}
}

// A panic while generating is kept as the error of the generation: later calls return it
// too, instead of a nil document that OpenAPIJSON would marshal.
func TestOpenAPIResultKeepsPanic(t *testing.T) {
	t.Parallel()
	r := &oaResult{gen: func() (*openapi.Document, error) { panic("boom") }}
	for range 2 {
		doc, err := r.get()
		if doc != nil || err == nil || !strings.Contains(err.Error(), "boom") {
			t.Fatalf("get = %v, %v", doc, err)
		}
	}
	var be interface{ Unwrap() []error }
	if !errors.As(func() error { _, err := r.get(); return err }(), &be) {
		t.Error("the error is not a *BuildError")
	}
}

// OpenAPI, OpenAPIJSON, requests and late registrations (which invalidate the build) from
// many goroutines at once.
func TestOpenAPIConcurrent(t *testing.T) {
	t.Parallel()
	a := New()
	oatGet[oatNone, oatItem](a, "/", "root")
	var wg sync.WaitGroup
	errc := make(chan error, 64)
	for g := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				if _, err := a.OpenAPI(); err != nil {
					errc <- err
					return
				}
				b, err := a.OpenAPIJSON()
				if err != nil || len(b) == 0 {
					errc <- fmt.Errorf("OpenAPIJSON: %d bytes, %v", len(b), err)
					return
				}
				if g%2 == 0 {
					if code := serveStatus(a, "/"); code != 0 && code != http.StatusOK {
						errc <- fmt.Errorf("status %d", code)
						return
					}
				}
			}
		}()
	}
	for i := range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			oatGet[oatNone, any](a, fmt.Sprintf("/late%d", i), fmt.Sprintf("late%d", i))
		}()
	}
	wg.Wait()
	close(errc)
	for err := range errc {
		t.Error(err)
	}
	doc, err := a.OpenAPI()
	if err != nil {
		t.Fatal(err)
	}
	if doc.Paths.Len() != 11 {
		t.Errorf("paths = %d, want 11", doc.Paths.Len())
	}
}

// RedirectResponse as the response class redirects to the returned string, at run time as
// well as in the document.
func TestRedirectResponseClassServes(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/go", func(context.Context, oatNone) (string, error) { return "/target", nil },
		Name("go"), ResponseClass[responses.RedirectResponse]())
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, mustRequest("/go"))
	if rec.Code != http.StatusTemporaryRedirect || rec.Header().Get("Location") != "/target" {
		t.Errorf("got %d %v", rec.Code, rec.Header())
	}
	if got := oatJSON(t, a); !strings.Contains(got, `"307":{"description":"Successful Response"}`) {
		t.Errorf("document: %s", got)
	}
}
