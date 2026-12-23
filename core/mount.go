package core

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/params"
	"github.com/shibuiwilliam/fastapi-go/internal/routing"
)

// Mount and Host (Starlette: Mount, Host; FastAPI: app.mount).
//
// A mount serves a path prefix with an http.Handler: a request for "/sub/x" goes
// to the handler, which sees the path "/x". Two things are kept from the request
// as it came in (Starlette: scope["path"] stays whole and only scope["root_path"]
// grows, with scope["app_root_path"] set once, by the first mount, to the root
// path the top level app was given):
//
//   - the whole path is in the conninfo.Info, so Request.AbsoluteURL, URLFor and a
//     redirect built from them keep the prefix, and routing in a mounted *App (a
//     sub-application) starts from it;
//   - the prefix is added to the root path (Request.RootPath).
//
// A handler other than an *App sees a copy of the request whose URL has the rest of
// the path, as with http.StripPrefix; the request of the layers outside the mount
// is not touched. An *App gets the request as it is: it routes by the whole path
// and the root path, as Starlette's Router does, which also keeps the path that its
// own raw routes (AddRoute) see the same as in an app that is not mounted.
//
// A sub-application is independent of its parent, as in FastAPI: its middleware,
// exception handlers, dependency overrides, lifespan and OpenAPI document are its
// own, and a definition error of it is reported by its own Build, not by the
// parent's.

// mountOptionsNote lists what Mount and Host accept.
const mountOptionsNote = "only Name is accepted"

// Mount serves h under path (Starlette: router.mount). It is registered in the
// order of the calls, with the routes, like any other route (decision D-013).
//
//   - path must be "" or start with "/", and may have parameters
//     ("/{tenant}/api"); a trailing "/" is removed ("/" and "" mount at the root).
//   - A request for the prefix without a slash ("/sub") is not served by the mount
//     but redirected, with 307, to "/sub/" when redirect_slashes is on.
//   - h is called with the prefix moved into the root path (Request.RootPath),
//     the whole path kept for AbsoluteURL, and the parameters of path as path
//     parameters. WebSocket handshakes are routed to mounts too.
//   - A handler that is not an *App gets a copy of the request whose URL path is
//     the rest of the path (as with http.StripPrefix; the request of the layers
//     outside the mount is not touched, and (*http.Request).PathValue returns the
//     parameters of path). An *App (a sub-application) gets the request as it is:
//     r.URL.Path stays the whole path and the App routes by it minus the root path,
//     like Starlette's Router.
//   - The name given with Name is used by URLPathFor: "name" with the parameter
//     "path" builds a path below the mount, and "name:child" looks "child" up in h
//     when h is an *App. A mount without a name lets every name of h through.
//
// A mounted *App is independent of its parent, as in FastAPI: its middleware,
// exception handlers, dependency overrides and OpenAPI document are its own. Two
// things are shared. Build of the parent also builds the sub-application and
// reports its definition errors, each prefixed with the mount path (the parent
// watches the routers of the sub-application, so a registration there makes the
// parent compile again); an App mounted on itself, directly or through other
// mounted Apps, is a Build error. And, as in Starlette's Mount, the lifespan of
// the parent does not start the lifespan of the sub-application: Startup and
// Shutdown of the parent leave it alone, so call sub.Startup(ctx) and
// sub.Shutdown(ctx) yourself when it has a lifespan. The per-request State is the
// copy of the parent's lifespan state, shared with the layers above the mount; the state of the sub-application's own
// lifespan is used only when the parent has none.
//
// Like AddRoute, a path that is not valid is reported by Build. Only Name is
// accepted as an option; any other option panics, as does a nil handler (also a
// nil *App). As in Starlette the router's own Prefix is not put in front of path,
// only the prefixes of the includes above the router are.
func (r *APIRouter) Mount(path string, h http.Handler, opts ...RouteOption) {
	if isNilHandler(h) {
		panic(fmt.Sprintf("fastapi: Mount(%s): nil handler", path))
	}
	r.add(newMountEntry(r, routeMount, path, h, opts))
}

// Host serves h for the requests whose Host header matches pattern (Starlette:
// router.host). It is registered in the order of the calls, with the routes.
//
//   - pattern is a host name that may have parameters ("{subdomain}.example.org");
//     it must not start with "/". It is matched against the Host header without
//     its port (unless the pattern has one), ignoring ASCII case. A Host header
//     that is not valid, or with an invalid port, never matches.
//   - The parameters are path parameters of the request. The host does not look at
//     the path, and h gets the request unchanged.
//   - The name given with Name is used by URLPathFor: "name" with the parameter
//     "path" gives a path on the host, "name:child" looks the child up in h when h
//     is an *App, and the Host of the result is the pattern filled in.
//
// Only Name is accepted as an option; any other option panics, as does a nil
// handler. The rest is reported by Build.
func (r *APIRouter) Host(pattern string, h http.Handler, opts ...RouteOption) {
	if isNilHandler(h) {
		panic(fmt.Sprintf("fastapi: Host(%s): nil handler", pattern))
	}
	r.add(newMountEntry(r, routeHost, pattern, h, opts))
}

// Mount serves h under path (Starlette: app.mount). See APIRouter.Mount: h
// receives the request with the mount prefix moved into the root path (the rest of
// the path as r.URL.Path, unless h is an *App, which gets the whole path and
// routes by it). Only Name is accepted as an option. The lifespan of a mounted
// *App is not started by the parent's Startup.
func (a *App) Mount(path string, h http.Handler, opts ...RouteOption) {
	a.router.Mount(path, h, opts...)
}

// Host serves h for a host pattern (Starlette: app.host). See APIRouter.Host.
func (a *App) Host(pattern string, h http.Handler, opts ...RouteOption) {
	a.router.Host(pattern, h, opts...)
}

// isNilHandler reports a nil handler, also a typed nil *App.
func isNilHandler(h http.Handler) bool {
	if h == nil {
		return true
	}
	app, ok := h.(*App)
	return ok && app == nil
}

// newMountEntry builds the entry of Mount and Host. Misuse that is visible locally
// (an option that is not accepted) panics; the path is checked, and compiled so
// that a bad convertor shows up at once, and the errors are reported by Build.
func newMountEntry(r *APIRouter, kind routeKind, path string, h http.Handler, opts []RouteOption) *routeEntry {
	e := &routeEntry{kind: kind, router: r, handler: h}
	for _, o := range opts {
		if o != nil {
			o.applyRoute(&e.cfg)
		}
	}
	if bad := unsupportedMountOptions(e.cfg); len(bad) > 0 {
		panic(fmt.Sprintf("fastapi: %s(%s): the options %s are not accepted (%s)",
			map[routeKind]string{routeMount: "Mount", routeHost: "Host"}[kind], path, strings.Join(bad, ", "), mountOptionsNote))
	}
	e.name = e.cfg.name
	fail := func(format string, args ...any) {
		e.errs = append(e.errs, fmt.Errorf("fastapi: %s: %s", e.label(), fmt.Sprintf(format, args...)))
	}
	switch kind {
	case routeMount:
		// Starlette: path.rstrip("/"), and the assertion that it is routed.
		e.path = strings.TrimRight(path, "/")
		if path != "" && !strings.HasPrefix(path, "/") {
			e.path = path
			fail("path %q must start with \"/\" (Starlette: Routed paths must start with '/')", path)
			return e
		}
		if _, err := routing.CompileMount(e.path); err != nil {
			fail("invalid path %q: %v", path, err)
		}
	case routeHost:
		e.path = path
		if strings.HasPrefix(path, "/") {
			fail("the host %q must not start with \"/\" (Starlette: Host must not start with '/')", path)
			return e
		}
		if _, err := routing.Compile(path); err != nil {
			fail("invalid host pattern %q: %v", path, err)
		}
	}
	return e
}

// unsupportedMountOptions names the options set in c other than Name.
func unsupportedMountOptions(c routeConfig) []string {
	bad := unsupportedWebSocketOptions(c)
	if len(c.common.dependencies) > 0 {
		bad = append(bad, "Dependencies")
	}
	return bad
}

// mountVisit is a Mount or Host met by routerWalk.
type mountVisit struct {
	routeVisit
	// pattern is the compiled mount path (include prefixes in front) or host
	// pattern.
	pattern *routing.Pattern
	// prefix is, for a Host below an include that has a prefix, the compiled mount of
	// that prefix. FastAPI serves such a host with a router that mounts the handler
	// at the prefix.
	prefix *routing.Pattern
}

// mountOf compiles the pattern of a Mount or Host entry reached by the walk. The
// returned errors are definition errors found by the walk.
func mountOf(v routeVisit) (mv mountVisit, errs []error) {
	e := v.entry
	mv.routeVisit = v
	fail := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf("fastapi: %s: %s", e.label(), fmt.Sprintf(format, args...)))
	}
	var err error
	switch e.kind {
	case routeMount:
		// FastAPI: path_for(route).rstrip("/"), compiled with "/{path:path}".
		mv.pattern, err = routing.CompileMount(v.prefix + e.path)
		if err != nil {
			fail("invalid path %q: %v", v.prefix+e.path, err)
		}
	case routeHost:
		mv.pattern, err = routing.Compile(e.path)
		if err != nil {
			fail("invalid host pattern %q: %v", e.path, err)
		}
		if v.prefix != "" {
			if mv.prefix, err = routing.CompileMount(v.prefix); err != nil {
				fail("invalid include prefix %q: %v", v.prefix, err)
			}
		}
	}
	return mv, errs
}

// mountItem is the router item of a Mount or Host. For a Host below an include
// prefix the item serves a router of its own with one mount at the prefix, as
// FastAPI does.
func (a *App) mountItem(mv mountVisit) (dispatchItem, error) {
	e := mv.entry
	if sub, ok := e.handler.(*App); ok {
		where := fmt.Sprintf("mounted app at %q", mv.routeVisit.prefix+e.path)
		if e.kind == routeHost {
			where = fmt.Sprintf("app of the host %q", e.path)
		}
		if err := a.checkSubApp(sub, where); err != nil {
			return dispatchItem{}, err
		}
	}
	if e.kind == routeMount {
		return dispatchItem{
			kind:    itemMount,
			pattern: mv.pattern,
			handler: e.handler,
			enter:   mountEnter(e.handler),
			name:    e.name,
			child:   reverserOf(e.handler),
			// A handler that is not an App reads the parameters of the mount
			// path with (*http.Request).PathValue, as raw routes do.
			pathValues: !isApp(e.handler),
		}, nil
	}
	it := dispatchItem{kind: itemHost, pattern: mv.pattern, handler: e.handler, name: e.name, child: reverserOf(e.handler)}
	if mv.prefix != nil {
		d, err := newDispatcher([]dispatchItem{{
			kind:    itemMount,
			pattern: mv.prefix,
			handler: e.handler,
			enter:   mountEnter(e.handler),
			child:   reverserOf(e.handler),
		}}, a.cfg.redirectSlashes)
		if err != nil {
			return dispatchItem{}, err
		}
		it.handler, it.child = d, d
	}
	return it, nil
}

// isApp reports whether h is an *App, which routes by the whole path.
func isApp(h http.Handler) bool {
	_, ok := h.(*App)
	return ok
}

// reverserOf is the part of h that takes part in the URL generation of its mount.
func reverserOf(h http.Handler) urlReverser {
	rv, _ := h.(urlReverser)
	return rv
}

// strippedRequest is the copy of a request that a mount hands to a net/http
// handler.
type strippedRequest struct {
	req http.Request
	url url.URL
}

// mountEnter is the enter function of a mount item (see app_router.go): it moves
// the matched prefix into the root path and, for a handler that does not route by
// the whole path itself, returns a copy of the request with the rest of the path.
func mountEnter(h http.Handler) func(r *http.Request, ci *conninfo.Info, routePath, remaining string) *http.Request {
	routesByWholePath := isApp(h)
	return func(r *http.Request, ci *conninfo.Info, routePath, remaining string) *http.Request {
		if !ci.HasAppRoot() {
			// app_root_path is set once, by the first mount, to the root path the
			// request came in with.
			ci.AppRootPath, ci.AppRootSet = ci.RootPath, true
		}
		matched, rest := routing.MountSplit(routePath, remaining)
		ci.RootPath += matched
		if routesByWholePath || r.URL == nil {
			return nil
		}
		// Like http.StripPrefix: a copy of the request and of its URL, so that the
		// layers outside the mount, which read them after the handler returns, see
		// what they were given. RawPath is dropped: the router matched the decoded
		// path, and EscapedPath derives the encoding from the new Path.
		// The request and its URL are one allocation.
		c := new(strippedRequest)
		c.req, c.url = *r, *r.URL
		c.url.Path, c.url.RawPath = rest, ""
		c.req.URL = &c.url
		return &c.req
	}
}

// checkSubApp builds the sub-application sub mounted on a and returns its
// definition errors, each marked with where, so that the parent reports them
// (fail fast, CLAUDE.md section 3.3). The parent is subscribed to the routers of
// sub, so a later registration there makes it compile again. An App that
// mounts itself, or is mounted by an App it mounts, cannot be built.
func (a *App) checkSubApp(sub *App, where string) error {
	if sub == a || sub.mountsReach(a, map[*App]bool{}) {
		return fmt.Errorf("fastapi: %s: an App cannot be mounted on itself, directly or through the Apps it mounts", where)
	}
	a.watchApp(sub, map[*App]bool{})
	err := sub.Build()
	if err == nil {
		return nil
	}
	var errs []error
	for _, e := range params.FlattenErrors(nil, err) {
		errs = append(errs, fmt.Errorf("fastapi: %s: %w", where, e))
	}
	return errors.Join(errs...)
}

// mountedApps returns the Apps mounted, with Mount or Host, on a or on a router
// it includes.
func (a *App) mountedApps() []*App {
	var apps []*App
	w := routerWalk{visit: func(routeVisit) {}, mount: func(mv mountVisit) {
		if sub, ok := mv.entry.handler.(*App); ok && sub != nil {
			apps = append(apps, sub)
		}
	}}
	w.walk(a.router, resolveTable, "", a.cfg.common, nil)
	return apps
}

// mountsReach reports whether target is mounted on a, directly or through the Apps
// mounted on it. seen stops the walk at Apps already visited.
func (a *App) mountsReach(target *App, seen map[*App]bool) bool {
	if seen[a] {
		return false
	}
	seen[a] = true
	for _, m := range a.mountedApps() {
		if m == target || m.mountsReach(target, seen) {
			return true
		}
	}
	return false
}

// watchApp subscribes a to the routers of sub (its own, the webhooks router and
// the ones it includes) and, recursively, of the Apps mounted on sub, so that a
// registration on any of them invalidates a. The routers used as callbacks are
// not watched: a registration there is seen by sub, not by a, until a is built
// again.
func (a *App) watchApp(sub *App, seen map[*App]bool) {
	if seen[sub] {
		return
	}
	seen[sub] = true
	a.watch(sub.router)
	a.watch(sub.webhooks)
	w := routerWalk{enter: a.watch, visit: func(routeVisit) {}, mount: func(mv mountVisit) {
		if m, ok := mv.entry.handler.(*App); ok && m != nil {
			a.watchApp(m, seen)
		}
	}}
	w.walk(sub.router, resolveTable, "", sub.cfg.common, nil)
}
