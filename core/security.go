package core

import (
	"github.com/shibuiwilliam/fastapi-go/internal/depgraph"
	"github.com/shibuiwilliam/fastapi-go/openapi"
)

// routeSecurity returns the security schemes that the route reaches through its
// dependencies, for the OpenAPI document (docs/design/api.md §9): schemes are the
// entries for components.securitySchemes in order of first use, and security is the
// operation's security. Both are nil for a route that reaches no scheme, a raw route
// and a route with a definition error. The OpenAPI generator calls it once per route
// of the document and merges schemes of all routes into components.securitySchemes
// (a name used again overwrites the earlier scheme and keeps its position).
//
// The graph is compiled here, without the App's overrides: FastAPI generates the
// document from route.dependant, which dependency_overrides never touch, so an
// Override of a scheme (a test replacing authentication) does not remove the scheme
// from the document, whenever the document is generated.
func (a *App) routeSecurity(rr *resolvedRoute) (schemes *openapi.Map[openapi.SecurityScheme], security []openapi.SecurityRequirement) {
	if rr == nil || rr.entry == nil {
		return nil, nil
	}
	dr := a.depRoute(rr)
	dr.Overrides = nil
	g, _ := depgraph.CompileGraph(dr)
	return g.OpenAPISecurity()
}
