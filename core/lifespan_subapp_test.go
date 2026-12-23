package core

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
)

// Sub-applications (advanced/sub-applications.md): each mounted App has its own
// docs and openapi.json, and the mount path is its root path.

func subAppGet(a *App, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	return rec
}

func TestNestedSubApplicationDocsUseTheWholeMountPath(t *testing.T) {
	t.Parallel()
	deep := New()
	mid := New()
	mid.Mount("/deep", deep)
	top := New()
	top.Mount("/subapi", mid)
	if rec := subAppGet(top, "/subapi/deep/docs"); rec.Code != 200 ||
		!strings.Contains(rec.Body.String(), "url: '/subapi/deep/openapi.json'") {
		t.Fatalf("/subapi/deep/docs = %d\n%s", rec.Code, rec.Body)
	}
	rec := subAppGet(top, "/subapi/deep/openapi.json")
	if rec.Code != 200 {
		t.Fatalf("openapi.json = %d", rec.Code)
	}
	var doc struct {
		Servers []map[string]string `json:"servers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Servers) != 1 || doc.Servers[0]["url"] != "/subapi/deep" {
		t.Fatalf("servers = %v", doc.Servers)
	}
	// The top level app has no servers.
	var top0 map[string]any
	_ = json.Unmarshal(subAppGet(top, "/openapi.json").Body.Bytes(), &top0)
	if _, ok := top0["servers"]; ok {
		t.Fatalf("top-level document has servers: %v", top0["servers"])
	}
}

func TestSubApplicationOwnDocsSwitches(t *testing.T) {
	t.Parallel()
	// The sub-application's own options apply to it: no docs at all in this one,
	// while the parent keeps its own.
	sub := New(DocsURL(""), RedocURL(""), OpenAPIURL(""))
	top := New()
	top.Mount("/s", sub)
	if rec := subAppGet(top, "/s/docs"); rec.Code != http.StatusNotFound {
		t.Fatalf("/s/docs = %d, want 404", rec.Code)
	}
	if rec := subAppGet(top, "/docs"); rec.Code != 200 {
		t.Fatalf("/docs = %d, want 200", rec.Code)
	}
}

func TestSubApplicationLifespanIsSeparate(t *testing.T) {
	t.Parallel()
	rec := &chainRec{}
	sub := New(Lifespan(chainLS(rec, "sub", datastructures.State{"sub": 1})))
	top := New(Lifespan(chainLS(rec, "top", datastructures.State{"top": 1})))
	top.Mount("/s", sub)
	ctx := context.Background()
	if err := top.Startup(ctx); err != nil {
		t.Fatal(err)
	}
	if got := rec.got(); got != "top+" {
		t.Fatalf("events = %s: the parent started the sub-application", got)
	}
	// The sub-application serves the parent's request state.
	sub.AddRoute("/state", nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		st := NewRequest(r).State().Map()
		if st["top"] != 1 || st["sub"] != nil {
			w.WriteHeader(500)
		}
	}))
	if rec := subAppGet(top, "/s/state"); rec.Code != 200 {
		t.Fatalf("state in the sub-application = %d", rec.Code)
	}
	if err := sub.Startup(ctx); err != nil {
		t.Fatal(err)
	}
	if err := sub.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if err := top.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if got := rec.got(); got != "top+,sub+,sub-,top-" {
		t.Fatalf("events = %s", got)
	}
}
