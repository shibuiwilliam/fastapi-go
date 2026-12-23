package fastapi

import (
	"net/http"
)

// routerHandler is the innermost handler of the stack: the router (Starlette:
// Router.app) over the routes of the App's own router, in registration order.
// The App's definition checks have run by the time it is called, so every entry
// resolves.
//
// Routers included with IncludeRouter (P2-11), mounts (P2-12) and the docs
// routes (P4) add their items here.
func (a *App) routerHandler() (http.Handler, error) {
	d, err := newDispatcher(a.routeItems(), a.cfg.redirectSlashes)
	if err != nil {
		return nil, err
	}
	return d, nil
}

// routeItems converts the routes registered on the App to router items. The
// webhooks and callback routers are documentation only and not routed.
func (a *App) routeItems() []dispatchItem {
	entries := a.router.snapshot()
	items := make([]dispatchItem, 0, len(entries))
	for _, e := range entries {
		rr, _ := e.resolve("", a.cfg.common)
		if rr == nil {
			continue
		}
		items = append(items, a.itemOf(rr))
	}
	return items
}

// itemOf is the router item of a resolved route.
func (a *App) itemOf(rr *resolvedRoute) dispatchItem {
	e := rr.entry
	it := dispatchItem{rr: rr, pattern: rr.pattern, methods: e.methods}
	switch e.kind {
	case routeWebSocket:
		it.kind = itemWebSocket
		it.methods = nil
		it.handler = a.webSocketHandler(rr)
	case routeRaw:
		it.kind = itemRoute
		it.handler = e.raw.handler
		it.pathValues = true
	default:
		it.kind = itemRoute
		it.handler = a.apiHandler(rr)
	}
	return it
}
