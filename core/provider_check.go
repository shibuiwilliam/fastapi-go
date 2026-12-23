package core

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
)

// The Build check of the dependencies: every definition error of the provider
// registrations, and every problem of the dependency graph of every route (a type
// that nothing provides, a cycle, a scope violation), reported together.
//
// The graph itself is compiled in graph.go (App.compileGraph); this file collects
// its problems across routes, so that a problem that many routes meet is one error
// that names them, and finds the registries a route sees.

// providerChainOf returns the registries that a route sees, innermost first.
//
// A route registered on the App's own router sees the App's providers. A route of
// another router (the webhooks router) sees its own router's providers and the
// App's. A route reached through include_router sees every router on the include
// path: chainOfRoute passes the walk's stack of routers to providerChainOfStack.
func (a *App) providerChainOf(e *routeEntry) providerChain {
	if e == nil || e.router == nil {
		return providerChain{&a.router.providers}
	}
	return a.providerChainOfStack([]*APIRouter{e.router})
}

// providerChainOfStack returns the chain for a route whose routers, outermost
// first, are stack: the routers from the one the walk started at (usually the App's
// root router) down to the router that owns the route. The App's root router is
// always the last element of the chain.
func (a *App) providerChainOfStack(stack []*APIRouter) providerChain {
	chain := make(providerChain, 0, len(stack)+1)
	for i := len(stack) - 1; i >= 0; i-- {
		if stack[i] != a.router {
			chain = append(chain, &stack[i].providers)
		}
	}
	return append(chain, &a.router.providers)
}

// maxRequirersShown limits the routes named in a dependency error.
const maxRequirersShown = 5

// requirer is who needs a dependency: the field of an input struct, or an option,
// of a route; via names the provider whose In holds the field.
type requirer struct {
	route string
	// field is the field ("pvListIn.DB") or the option ("Dependencies(...)").
	field string
	via   string
}

func (r requirer) String() string {
	if r.via != "" {
		return fmt.Sprintf("%s (%s, in %s)", r.route, r.field, r.via)
	}
	return fmt.Sprintf("%s (%s)", r.route, r.field)
}

// findingKey identifies one distinct problem: a missing type, an invalid struct
// dependency, or a message (a cycle, a scope error), whichever routes meet it.
type findingKey struct {
	kind probKind
	typ  reflect.Type
	msg  string
}

// finding is one distinct problem, with who needs it.
type finding struct {
	key findingKey
	// err is the analysis error of a struct dependency.
	err       error
	requirers []requirer
	seen      map[requirer]bool
	// hints are registered types that look like what the requirers meant.
	hints []reflect.Type
}

// depChecker compiles the dependency graphs of the routes of one App and
// collects their problems.
type depChecker struct {
	a        *App
	seenSet  map[*providerSet]bool
	found    map[findingKey]*finding
	order    []*finding
	registry []error
}

// checkDependencies returns the definition errors of the providers and of the
// dependency graphs of routes: types nothing provides, cycles, scope violations.
// It is run by checkRoutes. The graphs are compiled to be checked; they are kept
// in the resolvedRoutes of this check only (resolvedRoute.graph), and the request
// path compiles its own (compileGraph). entered are the routers reached through IncludeRouter:
// their registrations are checked even if no route needs them.
func (a *App) checkDependencies(routes []*resolvedRoute, entered []*APIRouter) []error {
	c := &depChecker{a: a, seenSet: map[*providerSet]bool{}, found: map[findingKey]*finding{}}
	c.addSet(&a.router.providers)
	if a.webhooks != nil {
		c.addSet(&a.webhooks.providers)
	}
	for _, r := range entered {
		c.addSet(&r.providers)
	}
	for _, rr := range routes {
		// The route sees the routers of its include path, which differs for the
		// same router included under different parents.
		for _, s := range a.chainOfRoute(rr) {
			c.addSet(s)
		}
		g, probs := a.compileGraph(rr)
		rr.graph = g
		for _, p := range probs {
			c.add(p)
		}
	}

	errs := c.registry
	for _, f := range c.order {
		errs = append(errs, f.report())
	}
	return errs
}

// addSet collects the registration errors of s, once.
func (c *depChecker) addSet(s *providerSet) {
	if c.seenSet[s] {
		return
	}
	c.seenSet[s] = true
	c.registry = append(c.registry, s.load().errs...)
}

// add records a problem of a route.
func (c *depChecker) add(p depProblem) {
	k := findingKey{kind: p.kind, typ: p.typ, msg: p.msg}
	f := c.found[k]
	if f == nil {
		f = &finding{key: k, err: p.err, seen: map[requirer]bool{}}
		c.found[k] = f
		c.order = append(c.order, f)
	}
	if !f.seen[p.req] {
		f.seen[p.req] = true
		f.requirers = append(f.requirers, p.req)
	}
	for _, h := range p.hints {
		if !slices.Contains(f.hints, h) {
			f.hints = append(f.hints, h)
		}
	}
}

// maxHints limits the "did you mean" candidates.
const maxHints = 3

// nearTypes returns the types registered in chain that t is probably confused
// with, in registration order (innermost registry first). Dependency types match
// exactly, so these are the usual slips: T for *T (or the reverse), a registered
// implementation for the interface a field asks for (or the reverse), and a
// distinct named type with the same underlying type.
func nearTypes(chain providerChain, t reflect.Type) (out []reflect.Type) {
	for _, set := range chain {
		for _, p := range set.load().order {
			k := p.key
			if k != t && !slices.Contains(out, k) && looksLike(t, k) {
				out = append(out, k)
				if len(out) == maxHints {
					return out
				}
			}
		}
	}
	return out
}

func looksLike(want, have reflect.Type) bool {
	switch {
	case want.Kind() == reflect.Pointer && want.Elem() == have, have.Kind() == reflect.Pointer && have.Elem() == want:
		return true
	case want.Kind() == reflect.Interface && want.NumMethod() > 0 && have.Implements(want):
		return true
	case have.Kind() == reflect.Interface && have.NumMethod() > 0 && want.Implements(have):
		return true
	}
	// A defined type with the same underlying type: convertible, and of the same
	// kind (int and string are convertible to each other, but nobody means one by
	// the other).
	return want.Kind() == have.Kind() && want.Kind() != reflect.Interface && want.Kind() != reflect.Pointer &&
		want.Name() != "" && have.Name() != "" && want.ConvertibleTo(have)
}

// report is the error of a finding: one per problem, naming the requirers.
func (f *finding) report() error {
	shown, more := f.requirers, ""
	if len(shown) > maxRequirersShown {
		more = fmt.Sprintf("\n  ... and %d more", len(shown)-maxRequirersShown)
		shown = shown[:maxRequirersShown]
	}
	var b strings.Builder
	switch f.key.kind {
	case probStruct:
		fmt.Fprintf(&b, "fastapi: struct dependency %s is not valid: %v", reflectx.TypeString(f.key.typ), f.err)
	case probMissing:
		fmt.Fprintf(&b, "fastapi: no provider for type %s: register one with fastapi.Provide, ProvideWithCleanup or ProvideValue (on the App or a router), or make it a struct dependency", reflectx.TypeString(f.key.typ))
	default:
		fmt.Fprintf(&b, "fastapi: %s", f.key.msg)
	}
	b.WriteString("\n  required by:")
	for _, r := range shown {
		b.WriteString("\n    ")
		b.WriteString(r.String())
	}
	b.WriteString(more)
	if len(f.hints) > 0 {
		names := make([]string, len(f.hints))
		for i, h := range f.hints {
			names[i] = reflectx.TypeString(h)
		}
		fmt.Fprintf(&b, "\n  did you mean %s? (registered: %s; a dependency type must match exactly: T, *T, an interface and the type that implements it are different keys)",
			names[0], strings.Join(names, ", "))
	}
	return errors.New(b.String())
}
