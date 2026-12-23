package core

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/internal/urlx"
)

// formLimits are the per-request form limits (FastAPI: form_limits, Starlette:
// request.form(max_files=, max_fields=, max_part_size=)). A limit is "set" when
// its value is not 0 or when its bit in set is on; an unset limit means the
// Starlette default. The bit is what lets an explicit 0 (for example
// MaxFormFiles(0): no uploads) differ from "not specified". Use the with*
// methods to set a limit, so that 0 is recorded.
type formLimits struct {
	maxFiles    int
	maxFields   int
	maxPartSize int
	set         uint8
}

const (
	limitFiles uint8 = 1 << iota
	limitFields
	limitPartSize
)

const (
	defaultMaxFiles    = 1000
	defaultMaxFields   = 1000
	defaultMaxPartSize = 1024 * 1024
)

func (l formLimits) hasFiles() bool    { return l.maxFiles != 0 || l.set&limitFiles != 0 }
func (l formLimits) hasFields() bool   { return l.maxFields != 0 || l.set&limitFields != 0 }
func (l formLimits) hasPartSize() bool { return l.maxPartSize != 0 || l.set&limitPartSize != 0 }

func (l formLimits) withFiles(n int) formLimits  { l.maxFiles, l.set = n, l.set|limitFiles; return l }
func (l formLimits) withFields(n int) formLimits { l.maxFields, l.set = n, l.set|limitFields; return l }
func (l formLimits) withPartSize(n int) formLimits {
	l.maxPartSize, l.set = n, l.set|limitPartSize
	return l
}

// override returns l with every limit that is set in o replacing the one in l:
// each key inherits independently, and the level closer to the route wins.
func (l formLimits) override(o formLimits) formLimits {
	if o.hasFiles() {
		l = l.withFiles(o.maxFiles)
	}
	if o.hasFields() {
		l = l.withFields(o.maxFields)
	}
	if o.hasPartSize() {
		l = l.withPartSize(o.maxPartSize)
	}
	return l
}

// withDefaults fills every unset limit with the Starlette default.
func (l formLimits) withDefaults() formLimits {
	if !l.hasFiles() {
		l = l.withFiles(defaultMaxFiles)
	}
	if !l.hasFields() {
		l = l.withFields(defaultMaxFields)
	}
	if !l.hasPartSize() {
		l = l.withPartSize(defaultMaxPartSize)
	}
	return l
}

// connInfo is the part of Starlette's ASGI scope that net/http does not carry:
// the app, the state, the root path, the matched path parameters and the values
// that a proxy-headers layer overrides. App.ServeHTTP (and uvicorn's proxy
// support) install one in the request context with [withConnInfo]; code that
// builds a *Request without a server sees none and falls back to net/http
// values. It is owned by one request and not safe for concurrent use.
type connInfo struct {
	app *App
	// rootApp is the app whose router the request entered first (Starlette:
	// scope["router"], which is set once): URLFor looks names up there, so that a
	// route of a mounted app is reached as "mount:name" whatever app serves it.
	rootApp *App
	// state is the per-request state (a shallow copy of the lifespan state).
	state datastructures.State
	// path is the original request path (scope["path"], including the root path).
	// A router that strips a mount prefix from r.URL.Path must set it so that
	// AbsoluteURL and URLFor keep the full path; if empty, r.URL.Path is used.
	path string
	// rootPath is scope["root_path"] of the innermost mount; appRootPath is the
	// top level app's root path (scope["app_root_path"]), used by BaseURL. The
	// scope path already includes the root path.
	rootPath    string
	appRootPath string
	// appRootSet says that appRootPath was set, possibly to "" (Starlette:
	// "app_root_path" in the scope); appRootPath != "" implies it. Without it
	// base_url falls back to rootPath.
	appRootSet bool
	// scheme, client and server override what net/http reports (uvicorn's proxy
	// headers support rewrites scope["scheme"], ["client"] and ["server"]).
	scheme string
	client *datastructures.Address
	server *urlx.Server
	// pathParams are the matched path parameters (scope["path_params"]).
	pathParams map[string]string
	// route is the route the router matched (scope["route"]); nil before routing.
	route *dispatchItem
	// paramNames and paramValues are the path parameters the router matched, in
	// match order and as parallel slices, so that routing does not build a map
	// per request; pathParamMap builds pathParams from them on demand. The
	// slices are shared and must not be modified. See dispatch.go.
	paramNames, paramValues []string
	// valBuf is the storage of paramValues for the first few parameters.
	valBuf [4]string
	// pmap caches the map pathParamMap builds from paramNames (a
	// map[string]string; an atomic.Value, because WebSocket.PathParams is safe for
	// concurrent use and several goroutines may ask first).
	pmap       atomic.Value
	formLimits formLimits
	// urlPathFor builds the path of a named route (scope["router"].url_path_for);
	// when nil, app.URLPathFor is used if there is an app.
	urlPathFor func(name string, params map[string]string) (datastructures.URLPath, error)
}

// hasAppRoot reports whether app_root_path was set (by the first mount).
func (ci *connInfo) hasAppRoot() bool { return ci.appRootSet || ci.appRootPath != "" }

// appRoot is the root path of the top level app (Starlette: scope.get(
// "app_root_path", root_path)), which base_url is built from.
func (ci *connInfo) appRoot() string {
	if ci.hasAppRoot() {
		return ci.appRootPath
	}
	return ci.rootPath
}

type connInfoKey struct{}

// withConnInfo returns a shallow copy of r whose context carries ci.
func withConnInfo(r *http.Request, ci *connInfo) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), connInfoKey{}, ci))
}

// connInfoOf returns the connInfo of r, or nil.
func connInfoOf(r *http.Request) *connInfo {
	ci, _ := r.Context().Value(connInfoKey{}).(*connInfo)
	return ci
}

// requestScheme is scope["scheme"]: http / https for a request, ws / wss for a
// WebSocket handshake (websocket is true). It is not guessed from the Upgrade
// header.
func requestScheme(r *http.Request, ci *connInfo, websocket bool) string {
	if ci != nil && ci.scheme != "" {
		return ci.scheme
	}
	switch {
	case r.TLS != nil && websocket:
		return "wss"
	case r.TLS != nil:
		return "https"
	case websocket:
		return "ws"
	}
	return "http"
}

// requestServer is scope["server"]: the address the connection was accepted on.
func requestServer(r *http.Request, ci *connInfo) urlx.Server {
	if ci != nil && ci.server != nil {
		return *ci.server
	}
	addr, _ := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	switch a := addr.(type) {
	case nil:
		return urlx.Server{}
	case *net.TCPAddr:
		return urlx.Server{Host: a.IP.String(), Port: a.Port, Has: true}
	case *net.UnixAddr:
		return urlx.Server{Host: a.Name, Has: true}
	default:
		host, port, err := net.SplitHostPort(addr.String())
		if err != nil {
			return urlx.Server{Host: addr.String(), Has: true}
		}
		p, _ := strconv.Atoi(port)
		return urlx.Server{Host: host, Port: p, Has: true}
	}
}

// requestClient is scope["client"].
func requestClient(r *http.Request, ci *connInfo) datastructures.Address {
	if ci != nil && ci.client != nil {
		return *ci.client
	}
	// A unix socket peer ("@", "", a path) has no host and port: unknown, like
	// uvicorn's scope["client"] = None.
	host, port, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return datastructures.Address{}
	}
	p, _ := strconv.Atoi(port)
	return datastructures.Address{Host: host, Port: p}
}

// absoluteURLOf is request.url: the URL built from the scope (Starlette:
// URL(scope=...)).
func absoluteURLOf(r *http.Request, ci *connInfo, websocket bool) datastructures.URL {
	var path, query string
	if r.URL != nil {
		path, query = r.URL.Path, r.URL.RawQuery
	}
	if ci != nil && ci.path != "" {
		path = ci.path
	}
	return datastructures.NewURL(urlx.FromScope(urlx.ScopeURL{
		Scheme:  requestScheme(r, ci, websocket),
		Server:  requestServer(r, ci),
		Path:    path,
		Query:   query,
		Host:    r.Host,
		HasHost: r.Host != "",
	}))
}

// baseURLOf is request.base_url: the top level app's root path plus "/".
func baseURLOf(r *http.Request, ci *connInfo, websocket bool) datastructures.URL {
	root := ""
	if ci != nil {
		root = ci.appRoot()
	}
	if !strings.HasSuffix(root, "/") {
		root += "/"
	}
	return datastructures.NewURL(urlx.FromScope(urlx.ScopeURL{
		Scheme:  requestScheme(r, ci, websocket),
		Server:  requestServer(r, ci),
		Path:    root,
		Host:    r.Host,
		HasHost: r.Host != "",
	}))
}

// headersOf is request.headers.
func headersOf(r *http.Request) datastructures.Headers {
	return datastructures.HeadersFromRequest(r.Host, r.Header, r.TransferEncoding)
}

// cookiesOf is request.cookies: every Cookie header merged, later cookies of the
// same name replacing earlier ones.
func cookiesOf(h datastructures.Headers) map[string]string {
	cookies := map[string]string{}
	items := datastructures.HeaderItems(h)
	for i := range items {
		if items[i].Key != "cookie" {
			continue
		}
		urlx.CookieParse(items[i].Value, func(name, value string) { cookies[name] = value })
	}
	return cookies
}

// queryOf is request.query_params.
func queryOf(r *http.Request) datastructures.QueryParams {
	if r.URL == nil || r.URL.RawQuery == "" {
		return datastructures.QueryParams{}
	}
	// Starlette decodes the raw query bytes as latin-1 before parsing.
	return datastructures.ParseQueryParams(urlx.Latin1(r.URL.RawQuery))
}
