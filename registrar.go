package fastapi

import (
	"fmt"
	"log/slog"
)

func (a *App) appOf() *App { return a }

// routerOf returns the router that registrations on r go to and, if r belongs
// to an App, the App. It panics for a nil Registrar (a programming error).
func routerOf(r Registrar) (rt *APIRouter, app *App) {
	switch v := r.(type) {
	case nil:
	case *App:
		if v != nil {
			return v.router, v
		}
	case *APIRouter:
		if v != nil {
			return v, nil
		}
	default:
		// A type that embeds *App or *APIRouter.
		if rt := r.apiRouter(); rt != nil {
			return rt, r.appOf()
		}
	}
	panic("fastapi: nil Registrar (pass an *App or an *APIRouter)")
}

// register stores e on r. app is the App when the registration was made on the
// App itself.
func (r *APIRouter) register(app *App, e *routeEntry) {
	if app != nil {
		app.wireRouting()
	}
	r.add(e)
}

// wireRouting connects the App to its own routers once, at New: a registration
// on the root router or on the webhooks router invalidates the build, and Build
// checks the routes. It is idempotent.
func (a *App) wireRouting() {
	root := a.router
	root.mu.Lock()
	defer root.mu.Unlock()
	if root.wired {
		return
	}
	root.wired = true
	root.subs = append(root.subs, appSubscription(a))
	if a.webhooks != nil && a.webhooks != root {
		a.watchLocked(a.webhooks)
	}
	a.addBuildCheck(a.checkRoutes)
}

// watch subscribes the App to rt (a webhooks or callback router) unless it
// already is, so that a later registration on rt makes the next Build compile
// again.
func (a *App) watch(rt *APIRouter) {
	a.router.mu.Lock()
	defer a.router.mu.Unlock()
	a.watchLocked(rt)
}

// watchLocked is watch with a.router.mu held.
func (a *App) watchLocked(rt *APIRouter) {
	if rt == a.router || a.router.watched[rt] {
		return
	}
	if a.router.watched == nil {
		a.router.watched = map[*APIRouter]bool{}
	}
	a.router.watched[rt] = true
	rt.subscribeApp(a)
}

// warnOnce reports whether msg has not been logged for this App yet and records
// it, so that a rebuild does not repeat a build warning.
func (a *App) warnOnce(msg string) bool {
	a.router.mu.Lock()
	defer a.router.mu.Unlock()
	if a.router.warned[msg] {
		return false
	}
	if a.router.warned == nil {
		a.router.warned = map[string]bool{}
	}
	a.router.warned[msg] = true
	return true
}

// resolveRoutes resolves the routes of the App's own router (with the App-level
// defaults applied), of the routers it includes (with every include level
// applied) and of the webhooks router, in registration order, and checks the
// callback routers. It returns the resolved routes that appear in the OpenAPI
// document or the routing table, and the definition errors of every router, route
// and resolved route together.
//
// The App subscribes to every router it reaches, so that a later registration on
// any of them makes the next Build compile again (live inclusion).
func (a *App) resolveRoutes() (routes []*resolvedRoute, errs []error) {
	routes, errs, _ = a.resolveAll()
	return routes, errs
}

// resolveAll is resolveRoutes that also returns the routers the walk entered
// (the routers included below the App's root router and the webhooks router), in
// the order they were found. They are needed by the provider check: a router that
// has no route of its own still has registrations that can be wrong.
//
// Errors with the same text are reported once: a router included several times
// meets the same problem on each of its paths.
func (a *App) resolveAll() (routes []*resolvedRoute, errs []error, entered []*APIRouter) {
	defer func() { errs = dedupErrors(errs) }()
	seen := map[*APIRouter]bool{}
	errs = append(errs, a.router.definitionErrors(seen)...)
	if a.webhooks != nil {
		errs = append(errs, a.webhooks.definitionErrors(seen)...)
	}

	// The routers used as callbacks, at every level and, transitively, by the
	// routes of callback routers, in the order they are found.
	var callbacks []*APIRouter
	found := map[*APIRouter]bool{}
	addCallbacks := func(rts []*APIRouter) {
		for _, cb := range rts {
			if cb != nil && !found[cb] {
				found[cb] = true
				callbacks = append(callbacks, cb)
			}
		}
	}
	addCallbacks(a.cfg.common.callbacks)

	enter := func(child *APIRouter) {
		a.watch(child)
		entered = append(entered, child)
		errs = append(errs, child.definitionErrors(seen)...)
	}
	w := routerWalk{enter: enter, visit: func(v routeVisit) {
		if v.entry.kind != routeRaw {
			addCallbacks(v.parent.callbacks)
			addCallbacks(v.entry.common.callbacks)
		}
		rr, es := v.entry.resolveAs(v.mode, v.prefix, v.parent)
		errs = append(errs, es...)
		if rr != nil {
			rr.routers = v.routers
			routes = append(routes, rr)
		}
	}}
	w.walk(a.router, resolveTable, "", a.cfg.common, nil)
	if a.webhooks != nil {
		// FastAPI's webhooks router is a plain APIRouter: the App-level defaults
		// do not apply to it, and a webhook "path" is a name.
		w.walk(a.webhooks, resolveDoc, "", commonConfig{}, nil)
	}
	errs = append(errs, w.errs...)

	cw := routerWalk{enter: enter, visit: func(v routeVisit) {
		if v.entry.kind != routeRaw {
			addCallbacks(v.parent.callbacks)
			addCallbacks(v.entry.common.callbacks)
		}
		_, es := v.entry.resolveAs(resolveDoc, v.prefix, v.parent)
		errs = append(errs, es...)
	}}
	for i := 0; i < len(callbacks); i++ {
		cb := callbacks[i]
		a.watch(cb)
		errs = append(errs, cb.definitionErrors(seen)...)
		cw.walk(cb, resolveDoc, "", commonConfig{}, nil)
	}
	return routes, append(errs, cw.errs...), entered
}

// dedupErrors removes the errors whose text was already seen, keeping the order.
// The errors of input types (inputTypeError) are merged by mergeTypeErrors and
// pass through untouched.
func dedupErrors(errs []error) []error {
	seen := make(map[string]bool, len(errs))
	out := errs[:0:0]
	for _, err := range errs {
		if _, ok := err.(*inputTypeError); !ok {
			msg := err.Error()
			if seen[msg] {
				continue
			}
			seen[msg] = true
		}
		out = append(out, err)
	}
	return out
}

// checkRoutes is the build check of the routes: it reports the definition
// errors and logs a warning, once, for every duplicate operationId (FastAPI
// warns while it generates the OpenAPI document).
func (a *App) checkRoutes() error {
	routes, errs, entered := a.resolveAll()
	errs = append(mergeTypeErrors(errs), a.checkDependencies(routes, entered)...)
	if len(errs) > 0 {
		return joinBuildErrors(errs)
	}
	for _, msg := range duplicateOperationIDs(routes) {
		if a.warnOnce(msg) {
			slog.Warn(fmt.Sprintf("fastapi: %s", msg))
		}
	}
	return nil
}
