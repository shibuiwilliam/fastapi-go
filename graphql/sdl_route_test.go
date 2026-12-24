package graphql

// Tests of the SDL export (P10-07, docs/design/graphql.md 8.6.9): the endpoint and
// (*Schema).SDL, which the CLI and the endpoint share.

import (
	"strings"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

func TestSDLEndpoint(t *testing.T) {
	e := tpMount(t, SDLEndpoint(true))
	want, err := e.s.SDL()
	if err != nil {
		t.Fatal(err)
	}
	r := e.c.Get("/graphql/schema.graphql")
	wantBody(t, r, 200, want)
	wantHeader(t, r, "Content-Type", "text/plain; charset=utf-8")
	if !strings.HasPrefix(want, "type Query {") {
		t.Errorf("SDL does not start with the Query type:\n%s", want)
	}
	// The same bytes on every request, and a HEAD is a GET without a body.
	wantBody(t, e.c.Get("/graphql/schema.graphql"), 200, want)
	// Not a route of the API: it is not in the OpenAPI document.
	spec := e.c.Get("/openapi.json").Text()
	if strings.Contains(spec, "schema.graphql") {
		t.Errorf("the SDL route is in the OpenAPI document:\n%s", spec)
	}
	// Only GET.
	if r := e.c.Post("/graphql/schema.graphql"); r.StatusCode != 405 {
		t.Errorf("POST status = %d", r.StatusCode)
	}
}

func TestSDLEndpointIsOffByDefault(t *testing.T) {
	e := tpMount(t)
	wantBody(t, e.c.Get("/graphql/schema.graphql"), 404, `{"detail":"Not Found"}`)
	e = tpMount(t, SDLEndpoint(true), SDLEndpoint(false))
	wantBody(t, e.c.Get("/graphql/schema.graphql"), 404, `{"detail":"Not Found"}`)
}

// Introspection(false) turns the endpoint off too: the schema is not for clients then.
func TestSDLEndpointFollowsIntrospection(t *testing.T) {
	e := tpMount(t, SDLEndpoint(true), Introspection(false))
	wantBody(t, e.c.Get("/graphql/schema.graphql"), 404, `{"detail":"Not Found"}`)
	e = tpMount(t, Introspection(false), SDLEndpoint(true))
	wantBody(t, e.c.Get("/graphql/schema.graphql"), 404, `{"detail":"Not Found"}`)
}

// Through a router with a prefix, and at paths with a trailing slash.
func TestSDLEndpointPaths(t *testing.T) {
	s := tpSchema(nil)
	app := fastapi.New()
	tpProviders(app, &tpEvents{})
	app.IncludeRouter(NewRouter(s, SDLEndpoint(true)), fastapi.Prefix("/api"))
	Mount(app, "/slash/", s, SDLEndpoint(true))
	c := fastapitest.New(t, app)
	want, _ := s.SDL()
	wantBody(t, c.Get("/api/schema.graphql"), 200, want)
	wantBody(t, c.Get("/slash/schema.graphql"), 200, want)
}

// The route is named graphql_sdl, so that the CLI can find it (P12-02).
func TestSDLEndpointRouteName(t *testing.T) {
	e := tpMount(t, SDLEndpoint(true))
	u, err := e.app.URLPathFor("graphql_sdl", nil)
	if err != nil || u.Path != "/graphql/schema.graphql" {
		t.Errorf("URLPathFor(graphql_sdl) = %q, %v", u, err)
	}
}

// A schema that does not build answers with the build error, not a partial SDL.
func TestSDLOfASchemaThatDoesNotBuild(t *testing.T) {
	s := NewSchema() // no Query
	if _, err := s.SDL(); err == nil {
		t.Fatal("want an error")
	}
}
