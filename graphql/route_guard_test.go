package graphql

// RouteOptions(Dependencies(...)) guards every route that a mounting adds that a browser
// or a tool can reach by GET: the GraphQL route (POST and GET), the GraphiQL page (a GET
// of the same route) and the SDL endpoint (P10-07, docs/design/graphql.md 8.6.8).

import (
	"context"
	"net/http"
	"strings"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

type routeGuard struct{}

func guardedClient(t *testing.T, opts ...MountOption) *fastapitest.Client {
	t.Helper()
	leakCheck(t)
	app := fastapi.New()
	tpProviders(app, &tpEvents{})
	fastapi.Provide(app, func(_ context.Context, in struct {
		Key *string `header:"x-key"`
	}) (*routeGuard, error) {
		switch {
		case in.Key != nil && *in.Key == "ok":
			return &routeGuard{}, nil
		case in.Key == nil:
			return nil, fastapi.NewHTTPException(http.StatusUnauthorized, "login")
		}
		return nil, fastapi.NewHTTPException(http.StatusForbidden, "bad key")
	})
	opts = append(opts, RouteOptions(fastapi.Dependencies(fastapi.Dep[*routeGuard]())))
	Mount(app, "/graphql", tpSchema(nil), opts...)
	return fastapitest.New(t, app, fastapitest.RaiseServerExceptions(false))
}

func TestRouteOptionsDependenciesGuardTheGraphiQLPage(t *testing.T) {
	c := guardedClient(t)
	page := func(key string) *fastapitest.Response {
		hdr := []fastapitest.RequestOption{fastapitest.Header("Accept", htmlAccept)}
		if key != "" {
			hdr = append(hdr, fastapitest.Header("x-key", key))
		}
		return c.Get("/graphql", hdr...)
	}
	wantBody(t, page(""), 401, "")
	wantBody(t, page("nope"), 403, "")
	r := page("ok")
	wantBody(t, r, 200, "")
	if r.Header.Get("Content-Type") != "text/html; charset=utf-8" {
		t.Errorf("Content-Type = %q", r.Header.Get("Content-Type"))
	}
	// The refusal is not the page.
	if got := page("").Text(); got == r.Text() {
		t.Error("the page was served to a request that failed the dependency")
	}
	// HEAD is not a method of the route (FastAPI does not add it to a GET route), so
	// it never gets the page, with the key or without it.
	for _, key := range []string{"", "nope", "ok"} {
		opts := []fastapitest.RequestOption{fastapitest.Header("Accept", htmlAccept)}
		if key != "" {
			opts = append(opts, fastapitest.Header("x-key", key))
		}
		if r := c.Head("/graphql", opts...); r.StatusCode != 405 || len(r.Body) != 0 {
			t.Errorf("HEAD with key %q = %d with %d bytes, want 405 and none", key, r.StatusCode, len(r.Body))
		}
	}
}

func TestRouteOptionsDependenciesGuardTheSDLEndpoint(t *testing.T) {
	c := guardedClient(t, SDLEndpoint(true))
	get := func(method, key string) *fastapitest.Response {
		var opts []fastapitest.RequestOption
		if key != "" {
			opts = append(opts, fastapitest.Header("x-key", key))
		}
		return c.Request(method, "/graphql/schema.graphql", opts...)
	}
	if r := get(http.MethodGet, ""); r.StatusCode != 401 || strings.Contains(r.Text(), "type Query") {
		t.Errorf("GET without a key = %d %q, want 401", r.StatusCode, r.Text())
	}
	if r := get(http.MethodGet, "nope"); r.StatusCode != 403 || strings.Contains(r.Text(), "type Query") {
		t.Errorf("GET with a bad key = %d %q, want 403", r.StatusCode, r.Text())
	}
	r := get(http.MethodGet, "ok")
	if r.StatusCode != 200 || !strings.HasPrefix(r.Text(), "type Query {") {
		t.Errorf("GET with the key = %d %.40q, want the SDL", r.StatusCode, r.Text())
	}
	// HEAD is not a method of the route, so it never gets the schema either.
	for _, key := range []string{"", "nope", "ok"} {
		if r := get(http.MethodHead, key); r.StatusCode != 405 || len(r.Body) != 0 {
			t.Errorf("HEAD with key %q = %d with %d bytes, want 405 and none", key, r.StatusCode, len(r.Body))
		}
	}
}
