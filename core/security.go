package core

import (
	"fmt"
	"reflect"

	"github.com/shibuiwilliam/fastapi-go/internal/depgraph"
	"github.com/shibuiwilliam/fastapi-go/openapi"
)

// schemeValidator is what the schemes of package security implement when they have a
// configuration to check (security.Validator). ProvideSecurity calls it, so that package
// core needs no import of package security.
type schemeValidator interface{ Validate() error }

// validateScheme adds the configuration error of the scheme s to the provider p, which
// Build reports with the other definition errors. A scheme without Validate, and a
// provider that already has an error (a typed nil scheme would panic in Validate), are
// left alone.
func validateScheme(p *depgraph.Provider, s any) {
	v, ok := s.(schemeValidator)
	if !ok || len(p.Errs) > 0 {
		return
	}
	if err := v.Validate(); err != nil {
		p.Errs = append(p.Errs, fmt.Errorf("fastapi: %s: %w", p.Describe(), err))
	}
}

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
	schemes, security, _ = a.routeSecurityChecked(rr, false)
	return schemes, security
}

// routeSecurityChecked is routeSecurity with the check that FastAPI does not make: one name
// under components.securitySchemes must be one scheme. FastAPI keeps the last scheme of a
// name silently, which documents the wrong scheme for the routes that use the first; here
// two schemes whose OpenAPI objects differ under one name are an error (equal objects are
// the same scheme and are merged, as in FastAPI). The schemes and security are returned
// with the error too.
//
// callback is set for the route of a callback: FastAPI drops the schemes of a callback from
// the document, so a clash inside a callback documents nothing wrong and is not checked.
func (a *App) routeSecurityChecked(rr *resolvedRoute, callback bool) (schemes *openapi.Map[openapi.SecurityScheme], security []openapi.SecurityRequirement, err error) {
	if rr == nil || rr.entry == nil {
		return nil, nil, nil
	}
	dr := a.depRoute(rr)
	dr.Overrides = nil
	g, _ := depgraph.CompileGraph(dr)
	schemes, security = g.OpenAPISecurity()
	if callback {
		return schemes, security, nil
	}
	first := map[string]openapi.SecurityScheme{}
	for _, u := range g.SecurityUses() {
		prev, seen := first[u.Name]
		if !seen {
			first[u.Name] = u.Scheme
			continue
		}
		if !reflect.DeepEqual(prev, u.Scheme) {
			return schemes, security, nameCollision(u.Name, rr.entry.label(), rr.entry.label())
		}
	}
	return schemes, security, nil
}

// duplicateTypeHint adds the advice that the "provided more than once" error of the registry
// does not have for a security scheme: one credentials type names one scheme in an App.
// It is called before p is added, and does nothing when no provider of the type exists yet.
func duplicateTypeHint(r Registrar, p *depgraph.Provider) {
	rt, _ := routerOf(r)
	if rt == nil || rt.providers.Load().ByType[p.Key] == nil {
		return
	}
	p.Errs = append(p.Errs, fmt.Errorf("fastapi: %s: the type %s is already provided, and one type can name only one "+
		"scheme (or other provider) in an App; give this scheme a type of its own (for HTTPBearer and HTTPDigest, "+
		"a struct that embeds security.HTTPCredentials, used as the type argument)", p.Describe(), p.Key))
}

// nameCollision is the error of two different schemes under one name, found in the routes
// first and second (the same route when the two are reached by one route).
func nameCollision(name, first, second string) error {
	where := "route " + first
	if first != second {
		where = "routes " + first + " and " + second
	}
	return fmt.Errorf("fastapi: OpenAPI: the security scheme name %q is used by two different schemes (%s); "+
		"give each scheme its own SchemeName, which is the key under components.securitySchemes "+
		"(FastAPI would document only the last one)", name, where)
}
