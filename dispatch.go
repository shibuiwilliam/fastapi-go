package fastapi

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/shibuiwilliam/fastapi-go/internal/routing"
	"github.com/shibuiwilliam/fastapi-go/internal/urlx"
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
//  4. else 404.
//
// A WebSocket handshake (Connection: Upgrade, Upgrade: websocket) is matched in
// the WebSocket scope, in which only WebSocket routes and mounts take part and
// the method is ignored; when nothing matches it is closed before accept, which a
// server reports as 403 (Starlette: not_found sends websocket.close).
//
// The 404 and the 405 are what FastAPI answers: Starlette's router raises
// HTTPException when it runs inside an application, and the exception handler
// turns it into {"detail": ...}. They are written here directly until the
// exception layer exists (P2-09); notFound, methodNotAllowed and notFoundWebSocket
// are the single places that change then.

// itemKind says what a dispatchItem is.
type itemKind uint8

const (
	// itemRoute is an HTTP route: an API operation or a raw http.Handler.
	itemRoute itemKind = iota + 1
	// itemWebSocket is a WebSocket route.
	itemWebSocket
	// itemMount serves a whole path prefix (Starlette: Mount). P2-12 builds these.
	itemMount
)

// dispatchItem is one entry of the router, in registration order.
type dispatchItem struct {
	kind itemKind
	// rr is the resolved route of an itemRoute or itemWebSocket; nil for mounts.
	rr *resolvedRoute
	// pattern is the compiled path (a mount pattern for itemMount).
	pattern *routing.Pattern
	// methods are the allowed methods of an itemRoute; empty means any.
	methods []string
	// handler serves the request once the item matched.
	handler http.Handler
	// enter, for itemMount, is called before handler with the route path that was
	// matched and the rest of it (without the leading slash); it moves the mount
	// prefix into the root path (Mount.matches).
	enter func(r *http.Request, ci *connInfo, routePath, remaining string)
	// pathValues makes the dispatcher set the path parameters as
	// (*http.Request).PathValue, for handlers that do not know the connInfo.
	pathValues bool

	// Computed by newDispatcher.
	names      []string  // parameter names of the pattern
	notAllowed *Response // the 405 answer of an itemRoute
}

// dispatcher is the compiled router: an immutable value, safe for concurrent use.
type dispatcher struct {
	seq             *routing.Sequence
	items           []dispatchItem
	redirectSlashes bool
	notFoundJSON    *Response
}

// newDispatcher compiles items, which are copied. Item i of the result is item i
// of the argument.
func newDispatcher(items []dispatchItem, redirectSlashes bool) (*dispatcher, error) {
	d := &dispatcher{
		items:           slices.Clone(items),
		redirectSlashes: redirectSlashes,
		notFoundJSON:    detailResponse(http.StatusNotFound, "Not Found", nil),
	}
	var b routing.SequenceBuilder
	for i := range d.items {
		it := &d.items[i]
		if it.pattern == nil || it.handler == nil {
			return nil, fmt.Errorf("fastapi: router item %d has no pattern or no handler", i)
		}
		var scopes routing.Scope
		switch it.kind {
		case itemRoute:
			scopes = routing.ScopeHTTP
		case itemWebSocket:
			scopes = routing.ScopeWebSocket
		case itemMount:
			scopes = routing.ScopeHTTP | routing.ScopeWebSocket
		default:
			return nil, fmt.Errorf("fastapi: router item %d has an unknown kind", i)
		}
		idx, err := b.AddRoute(routing.Entry{Pattern: it.pattern, Scopes: scopes, Methods: it.methods})
		if err != nil {
			return nil, fmt.Errorf("fastapi: router item %d: %w", i, err)
		}
		if idx != i {
			return nil, errors.New("fastapi: router item order mismatch")
		}
		it.names = it.pattern.ParamNames()
	}
	d.seq = b.Build()
	for i := range d.items {
		if it := &d.items[i]; it.kind == itemRoute {
			if ms := d.seq.Methods(i); len(ms) > 0 {
				it.notAllowed = detailResponse(http.StatusMethodNotAllowed, "Method Not Allowed",
					http.Header{"Allow": {strings.Join(ms, ", ")}})
			}
		}
	}
	return d, nil
}

// detailResponse is the default HTTPException response: {"detail": detail}.
func detailResponse(status int, detail string, headers http.Header) *Response {
	r := NewResponse(status, []byte(`{"detail":"`+detail+`"}`), "application/json")
	r.Headers = headers
	return r
}

// paramsPool holds the scratch parameter lists of lookups.
var paramsPool = sync.Pool{New: func() any { return new(routing.Params) }}

// ServeHTTP implements http.Handler: Router.app.
func (d *dispatcher) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ci := connInfoOf(r)
	if ci == nil {
		ci = &connInfo{}
		r = withConnInfo(r, ci)
	}
	scope := routing.ScopeHTTP
	ws := isWebSocketUpgrade(r)
	if ws {
		scope = routing.ScopeWebSocket
	}
	full := scopePath(r, ci)
	path := routing.RoutePath(full, ci.rootPath)

	ps := paramsPool.Get().(*routing.Params)
	ps.Reset()
	idx, m := d.seq.Lookup(scope, "", path, r.Method, ps)
	if m == routing.MatchNone {
		paramsPool.Put(ps)
		d.unmatched(w, r, ci, ws, full, path)
		return
	}
	it := &d.items[idx]
	remaining := d.record(r, ci, it, ps)
	paramsPool.Put(ps)
	if m == routing.MatchPartial {
		d.methodNotAllowed(w, r, it)
		return
	}
	if it.kind == itemMount && it.enter != nil {
		it.enter(r, ci, path, remaining)
	}
	it.handler.ServeHTTP(w, r)
}

// scopePath is scope["path"]: the path of the request including the root path.
func scopePath(r *http.Request, ci *connInfo) string {
	if ci.path != "" {
		return ci.path
	}
	if r.URL == nil {
		return ""
	}
	return r.URL.Path
}

// record stores the match in ci (Starlette: scope["route"] and the update of
// scope["path_params"]) and returns the rest of the path of a mount. The values
// of the scratch ps are copied: ps goes back to the pool.
func (d *dispatcher) record(r *http.Request, ci *connInfo, it *dispatchItem, ps *routing.Params) (remaining string) {
	ci.route = it
	n := ps.Len()
	if n == 0 {
		return ""
	}
	if it.kind == itemMount {
		// Mount.matches pops the "path" parameter, which is the last one.
		_, remaining = ps.At(n - 1)
		n--
	}
	if n == 0 {
		return remaining
	}
	var values []string
	if len(ci.paramNames) == 0 && n <= len(ci.valBuf) {
		// The common case needs no allocation: the connInfo has room for a few.
		values = ci.valBuf[:n]
	} else {
		values = make([]string, n)
	}
	for i := range values {
		_, values[i] = ps.At(i)
	}
	ci.addParams(it.names[:n], values)
	if it.pathValues {
		for i, v := range values {
			r.SetPathValue(it.names[i], v)
		}
	}
	return remaining
}

// unmatched answers a request that no route matched.
func (d *dispatcher) unmatched(w http.ResponseWriter, r *http.Request, ci *connInfo, ws bool, full, path string) {
	if ws {
		d.notFoundWebSocket(w)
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
		ps := paramsPool.Get().(*routing.Params)
		ps.Reset()
		_, m := d.seq.Lookup(routing.ScopeHTTP, "", routing.RoutePath(next, ci.rootPath), r.Method, ps)
		paramsPool.Put(ps)
		if m != routing.MatchNone {
			d.redirect(w, r, ci, next)
			return
		}
	}
	d.notFound(w, r)
}

// redirect answers 307 to the absolute URL of the request with path replaced
// (Starlette: RedirectResponse(URL(scope=redirect_scope))), query included.
func (d *dispatcher) redirect(w http.ResponseWriter, r *http.Request, ci *connInfo, path string) {
	var query string
	if r.URL != nil {
		query = r.URL.RawQuery
	}
	loc := urlx.FromScope(urlx.ScopeURL{
		Scheme:  requestScheme(r, ci, false),
		Server:  requestServer(r, ci),
		Path:    path,
		Query:   query,
		Host:    r.Host,
		HasHost: r.Host != "",
	})
	_ = NewRedirectResponse(loc).WriteResponse(w, r)
}

// notFound is HTTPException(404) for an HTTP request (P2-09: raise it).
func (d *dispatcher) notFound(w http.ResponseWriter, r *http.Request) {
	_ = d.notFoundJSON.WriteResponse(w, r)
}

// methodNotAllowed is HTTPException(405, headers={"Allow": ...}) (P2-09: raise
// it). The Allow header lists the methods of the route that matched partially,
// sorted.
func (d *dispatcher) methodNotAllowed(w http.ResponseWriter, r *http.Request, it *dispatchItem) {
	_ = it.notAllowed.WriteResponse(w, r)
}

// notFoundWebSocket closes a handshake before accept: servers answer 403
// without a body (uvicorn: "websocket.close" before "websocket.accept").
func (d *dispatcher) notFoundWebSocket(w http.ResponseWriter) {
	w.WriteHeader(http.StatusForbidden)
}

// isWebSocketUpgrade reports whether r is a WebSocket opening handshake, which
// a server delivers as an ASGI "websocket" scope instead of an "http" one.
func isWebSocketUpgrade(r *http.Request) bool {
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

// addParams appends matched path parameters (scope["path_params"].update): a
// later entry with the same name wins. names may be shared and is not modified;
// values must not be modified by the caller afterwards.
func (ci *connInfo) addParams(names, values []string) {
	if len(names) == 0 {
		return
	}
	ci.pathParams = nil
	if len(ci.paramNames) == 0 {
		ci.paramNames, ci.paramValues = names, values
		return
	}
	ci.paramNames = slices.Concat(ci.paramNames, names)
	ci.paramValues = slices.Concat(ci.paramValues, values)
}

// pathParam returns the value of the path parameter called name.
func (ci *connInfo) pathParam(name string) (string, bool) {
	if ci.pathParams != nil && len(ci.paramNames) == 0 {
		v, ok := ci.pathParams[name]
		return v, ok
	}
	for i := len(ci.paramNames) - 1; i >= 0; i-- {
		if ci.paramNames[i] == name {
			return ci.paramValues[i], true
		}
	}
	return "", false
}

// pathParamMap returns the path parameters as a map (Request.PathParams): the
// map set by whoever created the connInfo, or one built from the matched
// parameters on first use, or nil when there are none. The map must not be
// modified.
func (ci *connInfo) pathParamMap() map[string]string {
	if ci.pathParams == nil && len(ci.paramNames) > 0 {
		m := make(map[string]string, len(ci.paramNames))
		for i, n := range ci.paramNames {
			m[n] = ci.paramValues[i]
		}
		ci.pathParams = m
	}
	return ci.pathParams
}
