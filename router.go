package fastapi

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"weak"
)

// Registrar is implemented by *App and *APIRouter. The package-level
// registration functions (Get, Post, Provide, ...) accept either.
//
// The interface is sealed. A type that embeds *App or *APIRouter implements it
// through the promoted methods and registers on the embedded value.
type Registrar interface {
	apiRouter() *APIRouter
	// appOf returns the App the registration belongs to, or nil for a router.
	appOf() *App
}

// APIRouter groups routes, providers and defaults (FastAPI: fastapi.APIRouter).
//
// An APIRouter can be used from several goroutines: registrations are
// serialised and readers (the App, while it serves requests) always see a
// consistent, immutable list of routes. A route registered after the router was
// included in an App makes that App compile again (see App.Build).
type APIRouter struct {
	cfg routerConfig

	// routes is the list of registered routes. It is replaced, never modified
	// (copy on write), so a snapshot can be read without a lock.
	routes atomic.Pointer[[]*routeEntry]

	// providers are the dependency providers registered on this router (P3-01).
	// The root router of an App holds the App's own.
	providers providerSet

	// mu serialises registrations and guards subs and wired.
	mu sync.Mutex
	// subs are called, without mu held, after every registration. An App
	// subscribes to every router it serves (subscribeApp) and holds on to the
	// router, not the other way round: see subscription.
	subs []*subscription
	// wired is set on the root router of an App once the App has installed its
	// route check and subscribed to the router (see App.wireRouting).
	wired bool
	// watched are the routers (webhooks, callbacks) the App owning this root
	// router has subscribed to. Guarded by mu.
	watched map[*APIRouter]bool
	// warned are the build warnings already logged for the App owning this root
	// router. Guarded by mu.
	warned map[string]bool
}

// subscription is a callback on registrations. fn reports whether the
// subscriber is still alive; a dead subscription is dropped at the next
// registration.
type subscription struct {
	fn func() bool
}

// NewRouter creates an APIRouter (FastAPI: APIRouter(...)).
//
// A definition error in the options (a prefix that does not start with "/" or
// ends with "/", a negative limit) is not reported here but by Build of the App
// the router is part of, together with every other definition error.
func NewRouter(opts ...RouterOption) *APIRouter {
	r := &APIRouter{}
	for _, o := range opts {
		if o != nil {
			o.applyRouter(&r.cfg)
		}
	}
	return r
}

func (r *APIRouter) apiRouter() *APIRouter { return r }
func (r *APIRouter) appOf() *App           { return nil }

// snapshot returns the routes registered so far. The slice and its elements
// must not be modified.
func (r *APIRouter) snapshot() []*routeEntry {
	if p := r.routes.Load(); p != nil {
		return *p
	}
	return nil
}

// add appends e. It copies the list, so earlier snapshots are unaffected, and
// then calls the subscribers.
func (r *APIRouter) add(e *routeEntry) {
	r.mu.Lock()
	old := r.snapshot()
	next := make([]*routeEntry, len(old)+1)
	copy(next, old)
	next[len(old)] = e
	r.routes.Store(&next)
	subs := slices.Clone(r.subs)
	r.mu.Unlock()
	r.callSubscribers(subs)
}

// notifySubscribers calls the subscribers without a route having been added: a
// registration that changes what the Apps compile (a provider, P3-01).
func (r *APIRouter) notifySubscribers() {
	r.mu.Lock()
	subs := slices.Clone(r.subs)
	r.mu.Unlock()
	r.callSubscribers(subs)
}

// callSubscribers calls subs, which must not be called with mu held, and drops
// the ones that report that they are dead.
func (r *APIRouter) callSubscribers(subs []*subscription) {
	var dead []*subscription
	for _, sub := range subs {
		if !sub.fn() {
			dead = append(dead, sub)
		}
	}
	if len(dead) > 0 {
		r.mu.Lock()
		r.subs = slices.DeleteFunc(r.subs, func(s *subscription) bool { return slices.Contains(dead, s) })
		r.mu.Unlock()
	}
}

// subscribe registers fn to be called after every later registration on r and
// returns the function that cancels it.
func (r *APIRouter) subscribe(fn func()) (unsubscribe func()) {
	return r.addSubscription(&subscription{fn: func() bool { fn(); return true }})
}

// subscribeApp makes registrations on r invalidate the build of a. The router
// keeps only a weak reference to the App, so a router shared by many short-lived
// Apps (included into each of them) does not keep them alive; the dead
// subscriptions are dropped at the next registration. The returned function
// cancels the subscription at once.
func (r *APIRouter) subscribeApp(a *App) (unsubscribe func()) {
	return r.addSubscription(appSubscription(a))
}

func appSubscription(a *App) *subscription {
	wp := weak.Make(a)
	return &subscription{fn: func() bool {
		app := wp.Value()
		if app == nil {
			return false
		}
		app.invalidate()
		return true
	}}
}

func (r *APIRouter) addSubscription(s *subscription) (unsubscribe func()) {
	r.mu.Lock()
	r.subs = append(r.subs, s)
	r.mu.Unlock()
	return func() {
		r.mu.Lock()
		r.subs = slices.DeleteFunc(r.subs, func(o *subscription) bool { return o == s })
		r.mu.Unlock()
	}
}

// definitionErrors returns the definition errors of the router itself and of
// its own routes, and of the routers used as callbacks by those routes. seen
// stops the walk at routers that were already visited (callbacks can share a
// router). Included routers are walked by the App (routerWalk), which calls this
// for each of them.
func (r *APIRouter) definitionErrors(seen map[*APIRouter]bool) (errs []error) {
	if seen[r] {
		return nil
	}
	seen[r] = true
	errs = append(errs, r.cfg.validate()...)
	for _, e := range r.snapshot() {
		// An include entry carries the errors of its options (include.go).
		errs = append(errs, e.errs...)
		for _, cb := range e.common.callbacks {
			if cb != nil {
				errs = append(errs, cb.definitionErrors(seen)...)
			}
		}
	}
	return errs
}

// validate returns the problems of the router options (FastAPI asserts the
// prefix in APIRouter.__init__ and validates the limits in validate_max_body_size
// and _validate_form_limits).
func (c *routerConfig) validate() (errs []error) {
	errs = prefixErrors("router prefix", c.group.prefix)
	return append(errs, c.common.validateLimits("router")...)
}

// prefixErrors checks a path prefix (FastAPI asserts it in APIRouter.__init__
// and include_router). what names the prefix in the messages.
func prefixErrors(what, p string) (errs []error) {
	if p == "" {
		return nil
	}
	if !strings.HasPrefix(p, "/") {
		errs = append(errs, fmt.Errorf("fastapi: %s %q: a path prefix must start with \"/\"", what, p))
	}
	if strings.HasSuffix(p, "/") {
		errs = append(errs, fmt.Errorf("fastapi: %s %q: a path prefix must not end with \"/\", as the routes will start with \"/\"", what, p))
	}
	return errs
}

// validateLimits checks the body and form limits. where names the level in the
// message.
func (c *commonConfig) validateLimits(where string) (errs []error) {
	check := func(name string, negative bool) {
		if negative {
			errs = append(errs, fmt.Errorf("fastapi: %s: %s must not be negative", where, name))
		}
	}
	check("MaxBodySize", c.maxBodySize != nil && *c.maxBodySize < 0)
	check("MaxFormFields", c.maxFormFields != nil && *c.maxFormFields < 0)
	check("MaxFormFiles", c.maxFormFiles != nil && *c.maxFormFiles < 0)
	check("MaxFormPartSize", c.maxFormPartSize != nil && *c.maxFormPartSize < 0)
	return errs
}

// Mount serves h under path (Starlette: router.mount).
func (r *APIRouter) Mount(path string, h http.Handler, opts ...RouteOption) {
	panic(notImplemented)
}

// AddRoute registers a plain net/http handler (Starlette: router.add_route,
// Route). The default methods follow Starlette's rule "a function endpoint is
// GET, a class (ASGI app) endpoint takes every method" (decision D-050):
//
//   - nil methods with an http.HandlerFunc: GET, and HEAD as well;
//   - nil methods with any other http.Handler (a mux, a reverse proxy, a struct):
//     every method;
//   - an empty non-nil slice: every method;
//   - otherwise the given methods; GET always brings HEAD along (unlike API
//     operations, decision D-011).
//
// A request with another method gets 405 and an Allow header. The path may use
// convertors ("/files/{path:path}"); the matched parameters are available through
// (*http.Request).PathValue and Request.PathParams. The route is not part of the
// OpenAPI document.
//
// Only Name and IncludeInSchema are accepted as options; any other option panics,
// as does a nil handler. MaxBodySize is a Build error until the body limit exists
// (P5-02). A path that does not start with "/" or an invalid method is reported by
// Build. The name defaults to the name of the handler function or type, unchanged
// (Starlette: get_name).
func (r *APIRouter) AddRoute(path string, methods []string, h http.Handler, opts ...RouteOption) {
	if h == nil {
		panic(fmt.Sprintf("fastapi: AddRoute(%s): nil handler", path))
	}
	r.add(newRawEntry(r, path, methods, h, opts))
}
