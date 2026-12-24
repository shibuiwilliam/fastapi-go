package graphql

import (
	"context"
	"net/http"
	"strings"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

// The SDL endpoint (docs/design/graphql.md 8.6.9): GET <path>/schema.graphql answers the
// schema in the format of graphql-js printSchema, as text/plain.
//
// The route is registered whenever SDLEndpoint(true) is given, but it answers 404 while
// introspection is off: the schema is then not for clients, and Introspection(false)
// is the one switch that hides it (the GraphiQL page follows it the same way). The route
// keeps its name, graphql_sdl, so that a tool that runs the App in-process can find it
// (the export command, P12-02).

const sdlSuffix = "/schema.graphql"

// mountSDL registers the SDL route of a mounting that asked for it.
func (m *mount) mountSDL(r fastapi.Registrar, path string) {
	if !m.cfg.sdlEndpoint {
		return
	}
	opts := append([]fastapi.RouteOption{
		fastapi.Name("graphql_sdl"),
		fastapi.IncludeInSchema(false),
	}, m.cfg.routeOpts...)
	fastapi.Get(r, strings.TrimSuffix(path, "/")+sdlSuffix, m.handleSDL, opts...)
}

// handleSDL answers the SDL of the schema.
func (m *mount) handleSDL(_ context.Context, _ httpIn) (any, error) {
	if m.cfg.introspectionOff {
		return nil, fastapi.NewHTTPException(http.StatusNotFound, nil)
	}
	sdl, err := m.s.SDL()
	if err != nil {
		return nil, err
	}
	return fastapi.NewPlainTextResponse(http.StatusOK, sdl), nil
}
