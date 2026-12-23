package fastapi

import (
	"fmt"
	"slices"
)

// Router inclusion.
//
// FastAPI 0.168 no longer copies the routes of an included router: include_router
// appends a lazy _IncludedRouter (an include context plus the router) and the
// effective route state is derived from it when a request is matched. FastAPI Go
// does the same with a routeInclude entry in the list of the router that includes.
// Nothing is derived at registration; App.Build walks the routers (routerWalk) and
// resolves every route with the levels above it applied, so a route added to an
// included router later is part of the next build (live inclusion). The registration
// of a route notifies the Apps that serve the router (APIRouter.subscribeApp), and
// the copy-on-write list of a router is what FastAPI's "routes version" protects.

// include is one call of IncludeRouter (FastAPI: _IncludedRouter and its
// _RouterIncludeContext).
type include struct {
	child *APIRouter
	cfg   includeConfig
}

// validate returns the problems of the options of the call (FastAPI asserts the
// prefix in include_router and validates the limits in for_include).
func (c *includeConfig) validate() (errs []error) {
	errs = prefixErrors("IncludeRouter prefix", c.group.prefix)
	return append(errs, c.common.validateLimits("IncludeRouter")...)
}

// IncludeRouter includes child (FastAPI: router.include_router). The routes of
// child are served under the prefix of the options, behind r's own prefix, with
// the defaults of r, of the options and of child applied (docs/reference/
// fastapi-core.md §2):
//
//   - the path is r's prefix, the Prefix option and then each route's path, which
//     already starts with child's prefix; nested inclusions concatenate;
//   - tags, dependencies and callbacks are the levels' in the order outermost
//     first: the App, r, the options, child, the route;
//   - responses are merged and the more specific level wins on a clash;
//   - Deprecated is an OR of all levels and IncludeInSchema an AND;
//   - ResponseClass, GenerateUniqueID, StrictContentType, MaxBodySize,
//     ParallelDependencies and each form limit take the value of the innermost
//     level that sets one (route, child, options, r, App).
//
// The inclusion is live: routes registered on child (or on a router child
// includes) later are served too. The same router can be included several times,
// with different options, and into several Apps or routers; child's own
// registrations are never copied. Routes registered with AddRoute and WebSocket
// routes are included as well. The webhooks of an App are not affected.
//
// A route is matched in the order of registration on r, with the included routes
// at the position of this call (decision D-013).
//
// Definition errors are reported by Build, together with all the others: a prefix
// that does not start with "/" or ends with "/", a route whose path and the prefix
// of this call are both empty (FastAPI: FastAPIError), a negative limit, an
// inclusion cycle (a router that includes itself, directly or through other
// routers; FastAPI asserts this at the call) and any error of the included
// routers. It panics for a nil router.
//
// The Lifespan-related parameters of FastAPI (on_startup, on_shutdown handlers
// of the child) do not exist in FastAPI Go.
func (r *APIRouter) IncludeRouter(child *APIRouter, opts ...IncludeOption) {
	if child == nil {
		panic("fastapi: IncludeRouter: nil router")
	}
	inc := &include{child: child}
	for _, o := range opts {
		if o != nil {
			o.applyInclude(&inc.cfg)
		}
	}
	e := &routeEntry{kind: routeInclude, router: r, inc: inc}
	e.errs = inc.cfg.validate()
	r.add(e)
}

// routeVisit is one route met by routerWalk, with everything resolveAs needs to
// apply the inclusions above it.
type routeVisit struct {
	entry *routeEntry
	// mode is how the route is used (resolveTable for the walked router's own
	// routes, resolveIncluded for the routes behind an include).
	mode resolveMode
	// prefix is what the inclusions put in front of the entry's path.
	prefix string
	// parent is the merge of the levels above the entry's router.
	parent commonConfig
	// routers are the routers on the include path, outermost first, ending with
	// the router that owns the entry. The walk's stack, copied: the slice is
	// shared by the entries of one router and must not be modified. Providers are
	// looked up along it, and Mount and Host (P2-12) use it the same way.
	routers []*APIRouter
}

// routerWalk visits the routes of a router and, recursively, of the routers it
// includes, in registration order, with the levels of the includes merged
// (FastAPI: _IncludedRouter.effective_candidates over _RouterIncludeContext.combine).
//
// The levels, outermost first, are the starting parent (the App), then for each
// include: the router that includes, the options of the call and, for the routes,
// the included router and the route, which are already merged in the entry.
// combineCommon is associative, so merging as the walk descends gives the same
// result as FastAPI's combine at every level.
type routerWalk struct {
	// enter, if set, is called for a router that is about to be walked because it
	// is included, before its routes are read. The App subscribes to it there, so
	// that a registration after the read is not missed.
	enter func(child *APIRouter)
	// visit is called for each route.
	visit func(v routeVisit)
	// mount, if set, is called for each Mount and Host of a router that is part of
	// the routing table (not for the webhooks and callback routers, which are only
	// documented), with the pattern compiled. The mounts are never passed to visit.
	mount func(v mountVisit)
	// errs are the errors found by the walk itself: inclusion cycles and a route
	// whose path and include prefix are both empty.
	errs []error

	stack []*APIRouter
}

// walk visits the routes of r. mode is the mode of its own routes; the routes
// behind an include use resolveIncluded (resolveDoc stays resolveDoc). via is the
// include that led to r, nil for the root.
func (w *routerWalk) walk(r *APIRouter, mode resolveMode, prefix string, parent commonConfig, via *include) {
	w.stack = append(w.stack, r)
	defer func() { w.stack = w.stack[:len(w.stack)-1] }()
	var routers []*APIRouter // the copy of the stack, made when the first route needs it
	for _, e := range r.snapshot() {
		if e.kind != routeInclude {
			// A Host has no path: FastAPI's check reads the "path" attribute of the
			// route, which Starlette's Host does not have.
			if via != nil && via.cfg.group.prefix == "" && e.path == "" && e.kind != routeHost {
				// FastAPI checks every route of the child when the include has no
				// prefix of its own, whatever the prefixes around it.
				w.errs = append(w.errs, fmt.Errorf("fastapi: IncludeRouter: Prefix and path cannot be both empty (path operation: %s) (FastAPI: FastAPIError)", e.name))
				continue
			}
			if routers == nil {
				routers = slices.Clone(w.stack)
			}
			if e.kind == routeMount || e.kind == routeHost {
				if mode != resolveDoc && len(e.errs) == 0 {
					mv, errs := mountOf(routeVisit{entry: e, mode: mode, prefix: prefix, parent: parent, routers: routers})
					w.errs = append(w.errs, errs...)
					if len(errs) == 0 && w.mount != nil {
						w.mount(mv)
					}
				}
				continue
			}
			w.visit(routeVisit{entry: e, mode: mode, prefix: prefix, parent: parent, routers: routers})
			continue
		}
		if len(e.errs) > 0 {
			// Reported by definitionErrors; the options are not usable.
			continue
		}
		inc := e.inc
		if i := slices.Index(w.stack, inc.child); i >= 0 {
			w.errs = append(w.errs, fmt.Errorf("fastapi: IncludeRouter: inclusion cycle of %d router(s): a router includes a router that includes it (FastAPI: Cannot include an APIRouter instance that already includes this router)", len(w.stack)-i))
			continue
		}
		if w.enter != nil {
			w.enter(inc.child)
		}
		childMode := mode
		if mode != resolveDoc {
			childMode = resolveIncluded
		}
		w.walk(inc.child, childMode,
			prefix+r.cfg.group.prefix+inc.cfg.group.prefix,
			combineCommon(combineCommon(parent, r.cfg.common), inc.cfg.common),
			inc)
	}
}
