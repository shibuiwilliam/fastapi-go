package core

import (
	"fmt"

	"github.com/shibuiwilliam/fastapi-go/internal/depgraph"
)

// The glue between the App, the routers and internal/depgraph: registering a
// provider on a router, storing an override, and packing a resolved route into
// the depgraph.Route that the graph compiler reads (docs/design/layout.md §3.5
// T3). The providers, the overrides and the compile are in internal/depgraph.

// addProvider stores p on the router of r and makes the App(s) that serve the
// router compile again.
func addProvider(r Registrar, p *depgraph.Provider) {
	rt, app := routerOf(r)
	p.Owner = rt
	p.Where = describeRouter(rt, app != nil)
	rt.providers.Add(p)
	rt.notifySubscribers()
}

func describeRouter(rt *APIRouter, isApp bool) string {
	switch {
	case isApp:
		return "the App"
	case rt.cfg.group.prefix != "":
		return fmt.Sprintf("the router %q", rt.cfg.group.prefix)
	}
	return "a router without a prefix"
}

// setOverride stores p as the override of its type (Override, OverrideWithCleanup,
// OverrideValue). It panics when p has definition errors.
func (a *App) setOverride(p *depgraph.Provider) {
	if a == nil {
		panic("fastapi: Override: nil App")
	}
	if err := p.AsOverride(); err != nil {
		panic(fmt.Sprintf("fastapi: invalid override: %v", err))
	}
	a.overrides.Set(p.Key, p)
}

// depRoute packs rr, as the App sees it now, for depgraph.CompileGraph: the
// route's input, its Dependencies, the registries it sees (its chain) and the
// overrides of the App.
func (a *App) depRoute(rr *resolvedRoute) *depgraph.Route {
	e := rr.entry
	r := &depgraph.Route{Chain: a.chainOfRoute(rr), Overrides: &a.overrides, Limits: &a.limits}
	if e == nil || e.kind == routeRaw {
		r.Raw = true
		return r
	}
	r.Label = e.label()
	r.InType = e.inType
	r.Dependant = rr.dep
	r.Dependencies = rr.common.dependencies
	r.StrictContentType = rr.common.strictContentType
	r.ParallelDependencies = rr.common.parallelDependencies
	return r
}

// checkDependencies returns the definition errors of the providers and of the
// dependency graphs of routes: types nothing provides, cycles, scope violations.
// It is run by checkRoutes. The graphs are compiled to be checked; they are kept
// in the resolvedRoutes of this check only (resolvedRoute.graph), and the request
// path compiles its own (depgraph.CompileGraph). entered are the routers reached
// through IncludeRouter: their registrations are checked even if no route needs
// them.
func (a *App) checkDependencies(routes []*resolvedRoute, entered []*APIRouter) []error {
	registries := []*depgraph.ProviderSet{&a.router.providers}
	if a.webhooks != nil {
		registries = append(registries, &a.webhooks.providers)
	}
	for _, r := range entered {
		registries = append(registries, &r.providers)
	}
	droutes := make([]*depgraph.Route, len(routes), len(routes)+4)
	for i, rr := range routes {
		droutes[i] = a.depRoute(rr)
	}
	// The input structs of the extensions (WithExtInputs) are checked with the routes:
	// each entry of an ExtInputs, for each route that has it, is one more route here.
	ext := a.extUnits(routes)
	for _, u := range ext.units {
		droutes = append(droutes, a.extDepRoute(u.rr, u.x, u.i, nil))
	}
	graphs, errs := depgraph.Check(registries, droutes)
	for i, rr := range routes {
		rr.graph = graphs[i]
	}
	errs = append(ext.errs, errs...)
	return append(errs, ext.check(graphs[len(routes):])...)
}

// extDepRoute packs entry i of x, as the route rr serves it, for depgraph.CompileGraph (see
// export_ext.go). slots, when set, numbers the cache keys of all the entries of one session.
func (a *App) extDepRoute(rr *resolvedRoute, x *ExtInputs, i int, slots *depgraph.SlotTable) *depgraph.Route {
	en := x.entries[i]
	r := &depgraph.Route{
		Label:        en.Label + " (" + rr.entry.label() + ")",
		InType:       en.In,
		Dependant:    x.deps[i],
		Dependencies: en.Dependencies,
		Chain:        a.chainOfRoute(rr),
		Overrides:    &a.overrides,
		Limits:       &a.limits,
		SharedSlots:  slots,
		RootArgs:     x.spec.RootArgs,
		Sequential:   !en.Parallel,
	}
	if en.Parallel {
		on := true
		r.ParallelDependencies = &on
	}
	return r
}

// chainOfRoute returns the registries that rr sees, innermost first.
func (a *App) chainOfRoute(rr *resolvedRoute) depgraph.ProviderChain {
	if rr.routers != nil {
		return a.providerChainOfStack(rr.routers)
	}
	return a.providerChainOf(rr.entry)
}

// providerChainOf returns the registries that a route sees, innermost first.
//
// A route registered on the App's own router sees the App's providers. A route of
// another router (the webhooks router) sees its own router's providers and the
// App's. A route reached through include_router sees every router on the include
// path: chainOfRoute passes the walk's stack of routers to providerChainOfStack.
func (a *App) providerChainOf(e *routeEntry) depgraph.ProviderChain {
	if e == nil || e.router == nil {
		return depgraph.ProviderChain{&a.router.providers}
	}
	return a.providerChainOfStack([]*APIRouter{e.router})
}

// providerChainOfStack returns the chain for a route whose routers, outermost
// first, are stack: the routers from the one the walk started at (usually the App's
// root router) down to the router that owns the route. The App's root router is
// always the last element of the chain.
func (a *App) providerChainOfStack(stack []*APIRouter) depgraph.ProviderChain {
	chain := make(depgraph.ProviderChain, 0, len(stack)+1)
	for i := len(stack) - 1; i >= 0; i-- {
		if stack[i] != a.router {
			chain = append(chain, &stack[i].providers)
		}
	}
	return append(chain, &a.router.providers)
}
