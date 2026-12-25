package dispatch

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/routing"
	"github.com/shibuiwilliam/fastapi-go/internal/urlx"
	"github.com/shibuiwilliam/fastapi-go/internal/wsconfig"
)

// The router (Starlette: Router.app, as FastAPI uses it).
//
// A request is matched against the routes in registration order, whatever their
// kind (decision D-013):
//
//  1. the first route that matches fully handles the request;
//  2. else the first route that matches the path but not the method (PARTIAL)
//     answers 405 with an Allow header;
//  3. else, for an HTTP request and when redirect_slashes is on, the same path
//     with a trailing slash added (or the trailing slashes removed) is tried and,
//     if any route matches it (fully or partially), the answer is a 307 to that
//     absolute URL, query included;
//  4. else, for an HTTP request, the frontends (App.Frontend: low-priority routes,
//     which are not in the list above): the one with the longest path that the path
//     is below serves the request, whatever the method (frontend.go);
//  5. else 404.
//
// A WebSocket handshake (Connection: Upgrade, Upgrade: websocket) is matched in
// the WebSocket scope, in which only WebSocket routes and mounts take part and
// the method is ignored; when nothing matches it is closed before accept, which a
// server reports as 403 (Starlette: not_found sends websocket.close).
//
// The 404 and the 405 are what FastAPI answers: Starlette's router raises
// HTTPException when it runs inside an application, and the exception handler
// turns it into {"detail": ...}. notFound and methodNotAllowed raise it the same
// way (a panic that the exception layer of the app recovers, see app_stack.go), so
// that handlers for it, and status handlers for 404 and 405, apply. The redirect
// of redirect_slashes is a response, not an exception, and the WebSocket close
// before accept is not an HTTP answer at all. When the app registered no handler that
// could see them, the two are not raised but answered directly with the default
// response (App.fastErrors), which is byte for byte what the handler would write.

// Kind says what an [Item] is.
type Kind uint8

const (
	// KindRoute is an HTTP route: an API operation or a raw http.Handler.
	KindRoute Kind = iota + 1
	// KindWebSocket is a WebSocket route.
	KindWebSocket
	// KindMount serves a whole path prefix (Starlette: Mount).
	KindMount
	// KindHost serves every request of a host pattern (Starlette: Host).
	KindHost
	// KindFrontend is a static frontend build (core/frontend.go). It is not in the
	// routing table: the dispatcher tries these last, see Dispatcher.low.
	KindFrontend
)

// FrontendPathKey is the key under which the dispatcher puts the path below the
// frontend (without the leading "/") in the request, as a path value. It cannot be
// the name of a path parameter, which has no ".".
const FrontendPathKey = "fastapi.frontend_path"

// ReverseFunc is the url_path_for of a mounted handler (Starlette: the "routes" of the
// mounted app): core passes the URLPathFor of the mounted *App, or of the
// [Dispatcher] of a host below an include prefix, as a function value, so that this
// package does not know the framework's App (docs/design/layout.md section 3.5, T2).
type ReverseFunc = func(name string, params map[string]any) (datastructures.URLPath, error)

// Observer is the part of core.RequestObserver that the router reports to. The
// observer of a request is held as any in [conninfo.Info.Observer].
type Observer interface {
	// RouteSelected is told the path format of the route that the router selected
	// ("/items/{item_id}"), and whether it is a mount.
	RouteSelected(route string, mount bool)
}

// Item is one entry of the router, in registration order.
type Item struct {
	Kind Kind
	// Route is the payload of the item that core attaches: the resolved route of a
	// KindRoute or KindWebSocket item, nil for mounts. It is opaque to this package
	// (held as any so that it does not depend on core); core reads it back from
	// the [conninfo.Info.Route] of a request, which is the *Item that matched.
	Route any
	// Ext is a second opaque payload of core: the compiled ExtInputs of a route
	// registered with WithExtInputs, nil for every other item.
	Ext any
	// Pattern is the compiled path (a mount pattern for KindMount).
	Pattern *routing.Pattern
	// Methods are the allowed methods of a KindRoute item; empty means any.
	Methods []string
	// Handler serves the request once the item matched.
	Handler http.Handler
	// Enter, for KindMount, is called before Handler with the route path that was
	// matched and the rest of it (without the leading slash); it moves the mount
	// prefix into the root path (Mount.matches) and returns the request that the
	// handler is given. See the contract in core/app_router.go.
	Enter func(r *http.Request, ci *conninfo.Info, routePath, remaining string) *http.Request
	// PathValues makes the dispatcher set the path parameters as
	// (*http.Request).PathValue, for handlers that do not know the conninfo.Info.
	PathValues bool
	// Name is the name of the route, mount or host for URL generation (Starlette:
	// route.name); empty means none.
	Name string
	// Child, for a mount or host, looks the names below it up (Starlette: the
	// "routes" of the mounted app); nil when the handler has none.
	Child ReverseFunc

	// FrontendPath is the path of a KindFrontend item (the include prefixes and the
	// router prefix applied; "/" for the whole site) and Specificity its
	// frontendSpecificity.
	FrontendPath string
	Specificity  int
	// FrontendRest is _get_frontend_path for a KindFrontend item: what of the route
	// path is below FrontendPath (without the leading "/"), and whether it is below
	// it at all.
	FrontendRest func(routePath string) (rest string, ok bool)

	// Computed by New.
	names []string // parameter names of the pattern
	allow string   // the Allow header of the 405 of a KindRoute item ("" when none)
	// notAllowedResp is the response of the default handler for the 405 of a KindRoute item.
	notAllowedResp *responses.Response
}

// Dispatcher is the compiled router: an immutable value, safe for concurrent use.
type Dispatcher struct {
	seq             *routing.Sequence
	items           []Item
	redirectSlashes bool
	// low are the frontends, the most specific path first (registration order among
	// equals). They are tried when nothing in seq matched and redirect_slashes did not
	// answer.
	low []Item
	// fastErrors lets notFound and methodNotAllowed write the response of the default
	// HTTPException handler themselves instead of raising the exception (see
	// core.App.fastErrors); set with SetFastErrors, false for a Dispatcher used alone.
	fastErrors bool
	// notFoundResp is the response of the default handler for HTTPException(404).
	notFoundResp *responses.Response
}

// Items returns the items of the router in registration order (the frontends are
// not among them). The slice is shared and must not be modified; it is for tests and
// diagnostics.
func (d *Dispatcher) Items() []Item { return d.items }

// FastErrors reports what SetFastErrors set.
func (d *Dispatcher) FastErrors() bool { return d.fastErrors }

// SetFastErrors lets the dispatcher answer 404 and 405 with the response of the default
// HTTPException handler instead of raising the exception. It must be called before the
// dispatcher serves its first request.
func (d *Dispatcher) SetFastErrors(v bool) { d.fastErrors = v }

// New compiles items, which are copied (newDispatcher). Item i of the result is item i
// of the argument.
func New(items []Item, redirectSlashes bool) (*Dispatcher, error) {
	d := &Dispatcher{
		redirectSlashes: redirectSlashes,
		notFoundResp:    responses.NewResponse(http.StatusNotFound, []byte(`{"detail":"Not Found"}`), "application/json"),
	}
	for i := range items {
		if items[i].Kind == KindFrontend {
			if items[i].Handler == nil || items[i].FrontendRest == nil {
				return nil, fmt.Errorf("fastapi: router item %d has no handler or no FrontendRest", i)
			}
			d.low = append(d.low, items[i])
		} else {
			d.items = append(d.items, items[i])
		}
	}
	slices.SortStableFunc(d.low, func(a, b Item) int { return b.Specificity - a.Specificity })
	var b routing.SequenceBuilder
	for i := range d.items {
		it := &d.items[i]
		if it.Pattern == nil || it.Handler == nil {
			return nil, fmt.Errorf("fastapi: router item %d has no pattern or no handler", i)
		}
		var scopes routing.Scope
		switch it.Kind {
		case KindRoute:
			scopes = routing.ScopeHTTP
		case KindWebSocket:
			scopes = routing.ScopeWebSocket
		case KindMount:
			scopes = routing.ScopeHTTP | routing.ScopeWebSocket
		case KindHost:
			if !it.Pattern.IsHost() {
				return nil, fmt.Errorf("fastapi: router item %d: a host item needs a host pattern", i)
			}
		default:
			return nil, fmt.Errorf("fastapi: router item %d has an unknown kind", i)
		}
		var idx int
		var err error
		if it.Kind == KindHost {
			idx, err = b.AddHost(it.Pattern)
		} else {
			idx, err = b.AddRoute(routing.Entry{Pattern: it.Pattern, Scopes: scopes, Methods: it.Methods})
		}
		if err != nil {
			return nil, fmt.Errorf("fastapi: router item %d: %w", i, err)
		}
		if idx != i {
			return nil, errors.New("fastapi: router item order mismatch")
		}
		it.names = it.Pattern.ParamNames()
	}
	d.seq = b.Build()
	for i := range d.items {
		if it := &d.items[i]; it.Kind == KindRoute {
			it.allow = strings.Join(d.seq.Methods(i), ", ")
			it.notAllowedResp = responses.NewResponse(http.StatusMethodNotAllowed, []byte(`{"detail":"Method Not Allowed"}`), "application/json")
			if it.allow != "" {
				it.notAllowedResp.Headers = http.Header{"Allow": {it.allow}}
			}
		}
	}
	return d, nil
}

// paramsPool holds the scratch parameter lists of lookups.
var paramsPool = sync.Pool{New: func() any { return new(routing.Params) }}

// getParams returns an empty scratch parameter list; putParams gives it back.
func getParams() *routing.Params {
	ps := paramsPool.Get().(*routing.Params)
	ps.Reset()
	return ps
}

// putParams overwrites the entries in use, which are substrings of request
// paths, so that a pooled list does not keep the paths alive, and returns ps to
// the pool. (Best effort: Params has no way to clear entries beyond its length,
// which a lookup that dropped a partial match may leave behind.)
func putParams(ps *routing.Params) {
	n := ps.Len()
	ps.Reset()
	for range n {
		ps.Append("", "")
	}
	ps.Reset()
	paramsPool.Put(ps)
}

// requestHost is the Host header value that host routes are matched against
// (Starlette: headers.get("host", "")): empty when the request has none. The port
// is removed by routing.Pattern.MatchHost, which also handles bracketed IPv6
// literals, so the raw value is passed on.
func requestHost(r *http.Request) string { return r.Host }

// ServeHTTP implements http.Handler: Router.app.
func (d *Dispatcher) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ci := conninfo.Of(r)
	if ci == nil {
		ci = &conninfo.Info{}
		r = conninfo.With(r, ci)
	}
	scope := routing.ScopeHTTP
	ws := IsWebSocketUpgrade(r)
	if ws {
		scope = routing.ScopeWebSocket
	}
	full := ScopePath(r, ci)
	path := routing.RoutePath(full, ci.RootPath)

	ps := getParams()
	idx, m := d.seq.Lookup(scope, requestHost(r), path, r.Method, ps)
	if m == routing.MatchNone {
		putParams(ps)
		d.unmatched(w, r, ci, ws, full, path)
		return
	}
	it := &d.items[idx]
	remaining := d.record(r, ci, it, ps)
	putParams(ps)
	if ci.Observer != nil {
		routeSelected(ci, it)
	}
	if m == routing.MatchPartial {
		d.methodNotAllowed(w, r, it)
		return
	}
	if it.Kind == KindMount && it.Enter != nil {
		// The mount sees the rest of the path, but scope["path"] stays whole.
		if ci.Path == "" {
			ci.Path = full
		}
		if nr := it.Enter(r, ci, path, remaining); nr != nil {
			r = nr
		}
	}
	it.Handler.ServeHTTP(w, r)
}

// ScopePath is scope["path"]: the path of the request including the root path.
func ScopePath(r *http.Request, ci *conninfo.Info) string {
	if ci.Path != "" {
		return ci.Path
	}
	if r.URL == nil {
		return ""
	}
	return r.URL.Path
}

// record stores the match in ci (Starlette: scope["route"] and the update of
// scope["path_params"]) and returns the rest of the path of a mount. The values
// of the scratch ps are copied: ps goes back to the pool.
func (d *Dispatcher) record(r *http.Request, ci *conninfo.Info, it *Item, ps *routing.Params) (remaining string) {
	ci.Route = it
	n := ps.Len()
	if n == 0 {
		return ""
	}
	if it.Kind == KindMount {
		// Mount.matches pops the "path" parameter, which is the last one.
		_, remaining = ps.At(n - 1)
		n--
	}
	if n == 0 {
		return remaining
	}
	var values []string
	if len(ci.ParamNames) == 0 && n <= len(ci.ValBuf) {
		// The common case needs no allocation: the conninfo.Info has room for a few.
		values = ci.ValBuf[:n]
	} else {
		values = make([]string, n)
	}
	for i := range values {
		_, values[i] = ps.At(i)
	}
	ci.AddParams(it.names[:n], values)
	if it.PathValues {
		for i, v := range values {
			r.SetPathValue(it.names[i], v)
		}
	}
	return remaining
}

// unmatched answers a request that no route matched.
func (d *Dispatcher) unmatched(w http.ResponseWriter, r *http.Request, ci *conninfo.Info, ws bool, full, path string) {
	if ws {
		d.notFoundWebSocket(w, r)
		return
	}
	if d.redirectSlashes && path != "/" {
		// Starlette strips every trailing slash of the full path, or adds one.
		var next string
		if strings.HasSuffix(path, "/") {
			next = strings.TrimRight(full, "/")
		} else {
			next = full + "/"
		}
		ps := getParams()
		ridx, m := d.seq.Lookup(routing.ScopeHTTP, requestHost(r), routing.RoutePath(next, ci.RootPath), r.Method, ps)
		putParams(ps)
		if m != routing.MatchNone {
			if ci.Observer != nil {
				routeSelected(ci, &d.items[ridx])
			}
			d.redirect(w, r, ci, next)
			return
		}
	}
	if d.serveFrontend(w, r, path) {
		return
	}
	d.notFound(w, r)
}

// serveFrontend serves r with the frontend that has the longest path of those that path
// is below (Router._match_low_priority). It reports whether there was one.
func (d *Dispatcher) serveFrontend(w http.ResponseWriter, r *http.Request, path string) bool {
	for i := range d.low {
		it := &d.low[i]
		if rest, ok := it.FrontendRest(path); ok {
			if obs := observerIn(conninfo.Of(r)); obs != nil {
				obs.RouteSelected(it.FrontendPath, false)
			}
			r.SetPathValue(FrontendPathKey, rest)
			it.Handler.ServeHTTP(w, r)
			return true
		}
	}
	return false
}

// redirect answers 307 to the absolute URL of the request with path replaced
// (Starlette: RedirectResponse(URL(scope=redirect_scope))), query included.
func (d *Dispatcher) redirect(w http.ResponseWriter, r *http.Request, ci *conninfo.Info, path string) {
	var query string
	if r.URL != nil {
		query = r.URL.RawQuery
	}
	loc := urlx.FromScope(urlx.ScopeURL{
		Scheme:  conninfo.RequestScheme(r, ci, false),
		Server:  conninfo.RequestServer(r, ci),
		Path:    path,
		Query:   query,
		Host:    r.Host,
		HasHost: r.Host != "",
	})
	_ = responses.NewRedirectResponse(loc).WriteResponse(w, r)
}

// notFound raises HTTPException(404) for an HTTP request (Starlette: Router.not_found
// raises it when it runs inside an application). The detail is the phrase of the
// status.
//
// When the app registered no handler that could see it (App.fastErrors), the response
// of the default handler is written directly: a 404 is a common request and raising
// costs a panic and a recover.
func (d *Dispatcher) notFound(w http.ResponseWriter, r *http.Request) {
	if d.fastErrors {
		_ = d.notFoundResp.WriteResponse(w, r)
		return
	}
	panic(exceptions.NewHTTPException(http.StatusNotFound, nil))
}

// methodNotAllowed raises HTTPException(405, headers={"Allow": ...}). The Allow
// header lists the methods of the route that matched partially, sorted.
func (d *Dispatcher) methodNotAllowed(w http.ResponseWriter, r *http.Request, it *Item) {
	if d.fastErrors {
		_ = it.notAllowedResp.WriteResponse(w, r)
		return
	}
	e := exceptions.NewHTTPException(http.StatusMethodNotAllowed, nil)
	if it.allow != "" {
		e.Headers = map[string]string{"Allow": it.allow}
	}
	panic(e)
}

// notFoundWebSocket closes a handshake before accept: servers answer 403
// without a body (uvicorn: "websocket.close" before "websocket.accept").
func (d *Dispatcher) notFoundWebSocket(w http.ResponseWriter, r *http.Request) {
	// Starlette's not_found sends WebSocketClose(), whose code is 1000.
	wsconfig.Refuse(r.Context(), 1000, "")
	w.WriteHeader(http.StatusForbidden)
}

// IsWebSocketUpgrade reports whether r is a WebSocket opening handshake, which
// a server delivers as an ASGI "websocket" scope instead of an "http" one.
func IsWebSocketUpgrade(r *http.Request) bool {
	return headerHasToken(r.Header["Upgrade"], "websocket") && headerHasToken(r.Header["Connection"], "upgrade")
}

// headerHasToken reports whether one of the comma separated lists vals holds
// token, compared case-insensitively.
func headerHasToken(vals []string, token string) bool {
	for _, v := range vals {
		for v != "" {
			var part string
			if i := strings.IndexByte(v, ','); i >= 0 {
				part, v = v[:i], v[i+1:]
			} else {
				part, v = v, ""
			}
			if strings.EqualFold(strings.TrimSpace(part), token) {
				return true
			}
		}
	}
	return false
}

// observerIn returns the observer that core.ObserveRequest installed in ci, or nil.
func observerIn(ci *conninfo.Info) Observer {
	if ci == nil || ci.Observer == nil {
		return nil
	}
	obs, _ := ci.Observer.(Observer)
	return obs
}

// routeSelected tells the observer of the request which item the router selected
// (FastAPI: _route_selected). A host item has no path, so it selects nothing.
func routeSelected(ci *conninfo.Info, it *Item) {
	if it.Kind == KindHost || it.Pattern == nil {
		return
	}
	if obs := observerIn(ci); obs != nil {
		obs.RouteSelected(it.Pattern.Format(), it.Kind == KindMount)
	}
}
