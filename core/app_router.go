package core

import (
	"errors"
	"net/http"

	"github.com/shibuiwilliam/fastapi-go/internal/dispatch"
)

// Contract of the mount and host items (built by mount.go, P2-12).
//
// A dispatch.Item of kind KindMount or KindHost is built by Mount and Host
// registration. For a mount the dispatcher, after a full match:
//
//   - stores the mount's path parameters in the conninfo.Info, without the "path"
//     parameter that Mount.matches pops;
//   - sets ci.Path to the whole scope path if it is not set yet (scope["path"]
//     stays whole, as in Starlette; only root_path grows), so that URLFor,
//     AbsoluteURL and further routing keep seeing the full path;
//   - calls item.Enter(r, ci, routePath, remaining) and serves the request that
//     Enter returns (the original one when it returns nil).
//
// Enter moves the matched prefix into ci.RootPath (and ci.AppRootPath once, at
// the top level) and returns the request for the mounted handler. If the handler
// should see only the rest of the path, as a foreign http.Handler expects (the
// way http.StripPrefix does), Enter returns a shallow copy of r with a cloned
// URL (new(url.URL) copy with Path and RawPath changed). It must never modify
// r.URL or r in place: they are shared with the layers outside the mount, which
// read them after the handler returns. The returned request must keep the
// context of r, which carries ci.
//
// A host item matches whatever the path is: the dispatcher passes the Host header
// of the request to every lookup, including the one of
// redirect_slashes.

// routerHandler is the innermost handler of the stack: the router (Starlette:
// Router.app) over the routes of the App's own router, in registration order.
// The App's definition checks have run by the time it is called, so every entry
// resolves.
//
// Mounts and hosts (mount.go) are items of the router like the routes; the docs routes
// (docs.go) are the first items.
func (a *App) routerHandler() (http.Handler, error) {
	items, err := a.routeItems()
	if err != nil {
		return nil, err
	}
	d, err := dispatch.New(items, a.cfg.redirectSlashes)
	if err != nil {
		return nil, err
	}
	a.dispatch.Store(d)
	return d, nil
}

// routeItems converts the routes registered on the App, and on the routers it
// includes (IncludeRouter), to router items, in registration order with each
// included router's routes at the position of the include (decision D-013). The
// webhooks and callback routers are documentation only and not routed.
func (a *App) routeItems() ([]dispatch.Item, error) {
	var items []dispatch.Item
	var err error
	w := routerWalk{enter: a.watch, visit: func(v routeVisit) {
		// The definition errors were reported by the build check.
		if rr, _ := v.entry.resolveAs(v.mode, v.prefix, v.parent); rr != nil {
			// The routers of the include path: the dependency graph of the route looks
			// its providers up along them (the Build check does the same).
			rr.routers = v.routers
			it, ierr := a.itemOf(rr)
			err = errors.Join(err, ierr)
			a.limitItem(&it, itemLimit(v, rr))
			items = append(items, it)
		}
	}, mount: func(mv mountVisit) {
		it, merr := a.mountItem(mv)
		err = errors.Join(err, merr)
		a.limitItem(&it, mountLimit(mv))
		items = append(items, it)
	}}
	// The docs routes (FastAPI.setup) come first.
	if a.docs != nil && a.docs.router != nil {
		dw := routerWalk{visit: w.visit}
		dw.walk(a.docs.router, resolveTable, "", a.cfg.common, nil)
	}
	w.walk(a.router, resolveTable, "", a.cfg.common, nil)
	return items, err
}

// itemOf is the router item of a resolved route.
func (a *App) itemOf(rr *resolvedRoute) (dispatch.Item, error) {
	e := rr.entry
	it := dispatch.Item{Route: rr, Pattern: rr.pattern, Methods: e.methods, Name: rr.name}
	switch e.kind {
	case routeWebSocket:
		it.Kind = dispatch.KindWebSocket
		it.Methods = nil
		h, err := a.webSocketHandler(rr)
		if err != nil {
			return it, err
		}
		it.Handler = h
	case routeRaw:
		it.Kind = dispatch.KindRoute
		it.Handler = e.raw.handler
		it.PathValues = true
	case routeFrontend:
		it.Kind = dispatch.KindFrontend
		it.Pattern, it.Methods, it.Name = nil, nil, ""
		it.FrontendPath, it.Specificity = rr.path, frontendSpecificity(rr.path)
		it.FrontendRest = func(routePath string) (string, bool) { return frontendRest(rr.path, routePath) }
		h, err := a.apiHandler(rr)
		if err != nil {
			return it, err
		}
		it.Handler = frontendHandler{plan: h, fe: e.frontend}
	default:
		it.Kind = dispatch.KindRoute
		h, err := a.apiHandler(rr)
		if err != nil {
			return it, err
		}
		it.Handler = h
	}
	if x := e.cfg.ext; x != nil && (e.kind == routeAPI || e.kind == routeWebSocket) {
		it.Ext = &extPlan{app: a, rr: rr, x: x}
	}
	return it, nil
}
