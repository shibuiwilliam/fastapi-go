package depgraph

import (
	"slices"

	"github.com/shibuiwilliam/fastapi-go/openapi"
)

// The security of a route for the OpenAPI generator (FastAPI:
// openapi.utils._get_openapi_dependency_data and _get_openapi_security_definitions).
//
// FastAPI finds the security schemes of an operation by walking its dependant tree
// depth first, once per cache key, collecting the dependants whose callable is a
// SecurityBase, together with the OAuth2 scopes they were requested with. The graph
// already is that tree with the cache keys decided, so the walk here is the same
// walk over Graph.Root.

// SecurityUse is one security scheme that a route reaches (FastAPI: one item of
// _OpenAPIDependencyData.security_dependencies).
type SecurityUse struct {
	// Node is the NodeSecurity node.
	Node *Node
	// Name is the scheme name: the key under components.securitySchemes and in an
	// operation's security (FastAPI: scheme_name).
	Name string
	// Scheme is the OpenAPI Security Scheme Object (FastAPI: SecurityBase.model).
	Scheme openapi.SecurityScheme
	// Scopes are the OAuth2 scopes the scheme was requested with: those of every
	// dependant above it first, then its own, without duplicates. The slice belongs
	// to the caller.
	Scopes []string
}

// SecurityUses returns the security schemes the route reaches, in the order
// FastAPI's OpenAPI generator finds them: depth first over the edges (the
// Dependencies(...) entries first, then the fields of the input struct), a node once
// per cache key. A scheme that is reached with different scopes or by different
// paths shows up once for every cache key; OpenAPISecurity merges them by name. Nil
// for a nil graph and for a route that reaches no scheme.
//
// A security scheme that is replaced by an override is not a security node and is
// not returned; compile the graph without overrides (Route.Overrides nil) to
// document the registered schemes, as FastAPI does.
func (g *Graph) SecurityUses() []SecurityUse {
	if g == nil || g.Root == nil {
		return nil
	}
	var uses []SecurityUse
	visited := map[NodeKey]bool{}
	type item struct {
		n      *Node
		parent []string
		root   bool
	}
	// A stack, like FastAPI's: the children are pushed in reverse so that they are
	// popped in declaration order.
	stack := []item{{n: g.Root, root: true}}
	for len(stack) > 0 {
		it := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		n := it.n
		if !it.root {
			if visited[n.Key] {
				continue
			}
			visited[n.Key] = true
		}
		scopes := mergeScopes(it.parent, n.Scopes)
		if !it.root && n.Kind == NodeSecurity && n.Prov != nil && n.Prov.Sec != nil {
			uses = append(uses, SecurityUse{
				Node: n, Name: n.Prov.Sec.Name, Scheme: n.Prov.Sec.Object,
				Scopes: slices.Clone(scopes),
			})
		}
		for i := len(n.Edges) - 1; i >= 0; i-- {
			stack = append(stack, item{n: n.Edges[i].To, parent: scopes})
		}
	}
	return uses
}

// OpenAPISecurity returns what an operation and the document need of the route's
// security: the schemes under their names, in order of first use, and the operation's
// security requirements, one per scheme name, with the scopes of every use merged in
// order without duplicates (FastAPI: _get_openapi_security_definitions). A scheme
// name used by two different schemes keeps the last one, as in FastAPI. Both results
// are nil when the route reaches no scheme. They belong to the caller.
func (g *Graph) OpenAPISecurity() (schemes *openapi.Map[openapi.SecurityScheme], security []openapi.SecurityRequirement) {
	uses := g.SecurityUses()
	if len(uses) == 0 {
		return nil, nil
	}
	schemes = openapi.NewMap[openapi.SecurityScheme](len(uses))
	merged := openapi.NewMap[[]string](len(uses))
	for _, u := range uses {
		schemes.Set(u.Name, u.Scheme)
		cur, _ := merged.Get(u.Name)
		for _, s := range u.Scopes {
			if !slices.Contains(cur, s) {
				cur = append(cur, s)
			}
		}
		if cur == nil {
			cur = []string{} // an empty list is written as [], not omitted
		}
		merged.Set(u.Name, cur)
	}
	security = make([]openapi.SecurityRequirement, 0, merged.Len())
	for name, scopes := range merged.All() {
		security = append(security, openapi.NewMap[[]string](1).Set(name, scopes))
	}
	return schemes, security
}
