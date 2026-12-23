package fastapi

import (
	"fmt"
	"reflect"
	"strings"
)

// The Build check of the provider registry: every definition error of the
// registrations, and every dependency type that nothing provides, reported
// together.
//
// This is the first half of the dependency analysis. It walks the dependencies of
// every route (the input struct, the Dependencies option, and what they reach
// through providers and struct dependencies) only to find types that cannot be
// resolved. The dependency graph proper (cycles, scopes, the security scheme
// propagation) is P3-02, which builds on resolveType and providerChainOf.

// providerChainOf returns the registries that a route sees, innermost first.
//
// A route registered on the App's own router sees the App's providers. A route of
// another router (the webhooks router) sees its own router's providers and the
// App's. A route reached through include_router sees every router on the include
// path: P3-02 passes the walk's stack of routers to providerChainOfStack.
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

// maxRequirersShown limits the routes named in a missing-provider error.
const maxRequirersShown = 5

// finding is one distinct problem of a dependency type, with who needs it.
type finding struct {
	typ reflect.Type
	// err is the analysis error of a struct dependency; nil for a missing provider.
	err         error
	requirers   []string
	hasRequirer map[string]bool
}

// depChecker walks the dependencies of the routes of one App.
type depChecker struct {
	a        *App
	sets     []*providerSet
	seenSet  map[*providerSet]bool
	found    map[reflect.Type]*finding
	order    []*finding
	registry []error
}

// checkDependencies returns the definition errors of the providers and the
// dependency types that cannot be resolved for routes. It is run by checkRoutes.
// entered are the routers reached through IncludeRouter: their registrations are
// checked even if no route needs them.
func (a *App) checkDependencies(routes []*resolvedRoute, entered []*APIRouter) []error {
	c := &depChecker{a: a, seenSet: map[*providerSet]bool{}, found: map[reflect.Type]*finding{}}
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
		chain := a.providerChainOf(rr.entry)
		if rr.routers != nil {
			chain = a.providerChainOfStack(rr.routers)
		}
		for _, s := range chain {
			c.addSet(s)
		}
		c.route(rr, chain)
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

// routeWalk is the walk of one route.
type routeWalk struct {
	c     *depChecker
	chain providerChain
	label string
	// visited are the types already walked for this route: it keeps a shared or
	// cyclic dependency from being walked twice (cycles are reported by P3-02).
	visited map[reflect.Type]bool
}

func (c *depChecker) route(rr *resolvedRoute, chain providerChain) {
	w := &routeWalk{c: c, chain: chain, label: rr.entry.label(), visited: map[reflect.Type]bool{}}
	if rr.dep != nil {
		w.walk(rr.dep, "")
	}
	for _, d := range rr.common.dependencies {
		w.require(d.typ, fmt.Sprintf("Dependencies(...) of %s", w.label), "")
	}
}

// walk requires every dependency field of d. via names the provider d is the
// input of, "" for the route's own input.
func (w *routeWalk) walk(d *dependant, via string) {
	for _, ref := range d.deps {
		requirer := fmt.Sprintf("%s (%s)", w.label, ref.desc)
		w.require(ref.typ, requirer, via)
	}
}

// require resolves t for the route and follows what it needs in turn.
func (w *routeWalk) require(t reflect.Type, requirer, via string) {
	if via != "" {
		requirer = fmt.Sprintf("%s, in %s", strings.TrimSuffix(requirer, ")"), via) + ")"
	}
	res := resolveType(&w.c.a.overrides, w.chain, t)
	switch res.kind {
	case resNone:
		w.c.add(t, nil, requirer)
	case resStruct:
		if res.err != nil {
			w.c.add(t, res.err, requirer)
			return
		}
		if w.visited[t] {
			return
		}
		w.visited[t] = true
		w.walk(res.dep, via)
	default: // override or provider
		if w.visited[t] || res.prov.dep == nil {
			return
		}
		w.visited[t] = true
		w.walk(res.prov.dep, res.prov.describe())
	}
}

// add records that requirer needs t.
func (c *depChecker) add(t reflect.Type, err error, requirer string) {
	f := c.found[t]
	if f == nil {
		f = &finding{typ: t, err: err, hasRequirer: map[string]bool{}}
		c.found[t] = f
		c.order = append(c.order, f)
	}
	if !f.hasRequirer[requirer] {
		f.hasRequirer[requirer] = true
		f.requirers = append(f.requirers, requirer)
	}
}

// report is the error of a finding: one per type, naming the requirers.
func (f *finding) report() error {
	shown, more := f.requirers, ""
	if len(shown) > maxRequirersShown {
		more = fmt.Sprintf("\n  ... and %d more", len(shown)-maxRequirersShown)
		shown = shown[:maxRequirersShown]
	}
	var b strings.Builder
	if f.err != nil {
		fmt.Fprintf(&b, "fastapi: struct dependency %s is not valid: %v", f.typ, f.err)
	} else {
		fmt.Fprintf(&b, "fastapi: no provider for type %s: register one with fastapi.Provide, ProvideWithCleanup or ProvideValue (on the App or a router), or make it a struct dependency", f.typ)
	}
	b.WriteString("\n  required by:")
	for _, r := range shown {
		b.WriteString("\n    ")
		b.WriteString(r)
	}
	b.WriteString(more)
	return fmt.Errorf("%s", b.String())
}
