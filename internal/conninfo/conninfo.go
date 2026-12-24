package conninfo

import (
	"context"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/internal/urlx"
)

// FormLimits are the per-request form limits (FastAPI: form_limits, Starlette:
// request.form(max_files=, max_fields=, max_part_size=)). A limit is "set" when
// its value is not 0 or when its bit in set is on; an unset limit means the
// Starlette default. The bit is what lets an explicit 0 (for example
// MaxFormFiles(0): no uploads) differ from "not specified". Use the With*
// methods to set a limit, so that 0 is recorded.
type FormLimits struct {
	MaxFiles    int
	MaxFields   int
	MaxPartSize int
	set         uint8
}

const (
	limitFiles uint8 = 1 << iota
	limitFields
	limitPartSize
)

// The Starlette defaults of the form limits.
const (
	DefaultMaxFiles    = 1000
	DefaultMaxFields   = 1000
	DefaultMaxPartSize = 1024 * 1024
)

// HasFiles reports whether the file limit is set.
func (l FormLimits) HasFiles() bool { return l.MaxFiles != 0 || l.set&limitFiles != 0 }

// HasFields reports whether the field limit is set.
func (l FormLimits) HasFields() bool { return l.MaxFields != 0 || l.set&limitFields != 0 }

// HasPartSize reports whether the part size limit is set.
func (l FormLimits) HasPartSize() bool { return l.MaxPartSize != 0 || l.set&limitPartSize != 0 }

// WithFiles returns l with the file limit set to n (0 included).
func (l FormLimits) WithFiles(n int) FormLimits { l.MaxFiles, l.set = n, l.set|limitFiles; return l }

// WithFields returns l with the field limit set to n (0 included).
func (l FormLimits) WithFields(n int) FormLimits {
	l.MaxFields, l.set = n, l.set|limitFields
	return l
}

// WithPartSize returns l with the part size limit set to n (0 included).
func (l FormLimits) WithPartSize(n int) FormLimits {
	l.MaxPartSize, l.set = n, l.set|limitPartSize
	return l
}

// Override returns l with every limit that is set in o replacing the one in l:
// each key inherits independently, and the level closer to the route wins.
func (l FormLimits) Override(o FormLimits) FormLimits {
	if o.HasFiles() {
		l = l.WithFiles(o.MaxFiles)
	}
	if o.HasFields() {
		l = l.WithFields(o.MaxFields)
	}
	if o.HasPartSize() {
		l = l.WithPartSize(o.MaxPartSize)
	}
	return l
}

// WithDefaults fills every unset limit with the Starlette default.
func (l FormLimits) WithDefaults() FormLimits {
	if !l.HasFiles() {
		l = l.WithFiles(DefaultMaxFiles)
	}
	if !l.HasFields() {
		l = l.WithFields(DefaultMaxFields)
	}
	if !l.HasPartSize() {
		l = l.WithPartSize(DefaultMaxPartSize)
	}
	return l
}

// Info is the part of Starlette's ASGI scope that net/http does not carry:
// the app, the state, the root path, the matched path parameters and the values
// that a proxy-headers layer overrides. App.ServeHTTP (and uvicorn's proxy
// support) install one in the request context with [With]; code that builds a
// request without a server sees none and falls back to net/http values. It is
// owned by one request and not safe for concurrent use (the path parameter
// accessors, once routing is done, excepted).
type Info struct {
	// App is the app that serves the request (scope["app"]); the framework's *App,
	// held as any so that this package does not depend on it.
	App any
	// RootApp is the app whose router the request entered first (Starlette:
	// scope["router"], which is set once): URLFor looks names up there, so that a
	// route of a mounted app is reached as "mount:name" whatever app serves it.
	// Like App, it is the framework's *App.
	RootApp any
	// State is the per-request state (a shallow copy of the lifespan state). It is
	// nil until RequestState is first called: the copy is made lazily. Creating
	// it is not safe for concurrent use (call RequestState before starting
	// goroutines); using it afterwards is.
	State *datastructures.RequestState
	// Lifespan is the lifespan state that State is copied from. It is shared by
	// every request and must not be modified.
	Lifespan datastructures.State
	// Path is the original request path (scope["path"], including the root path).
	// A router that strips a mount prefix from r.URL.Path must set it so that
	// AbsoluteURL and URLFor keep the full path; if empty, r.URL.Path is used.
	Path string
	// RootPath is scope["root_path"] of the innermost mount; AppRootPath is the
	// top level app's root path (scope["app_root_path"]), used by BaseURL. The
	// scope path already includes the root path.
	RootPath    string
	AppRootPath string
	// AppRootSet says that AppRootPath was set, possibly to "" (Starlette:
	// "app_root_path" in the scope); AppRootPath != "" implies it. Without it
	// base_url falls back to RootPath.
	AppRootSet bool
	// Scheme, Client and Server override what net/http reports (uvicorn's proxy
	// headers support rewrites scope["scheme"], ["client"] and ["server"]).
	Scheme string
	Client *datastructures.Address
	Server *urlx.Server
	// PathParams are the matched path parameters (scope["path_params"]).
	PathParams map[string]string
	// Observer is the core.RequestObserver of the request when an Instrumentation
	// observes it (the analogue of scope["fastapi.telemetry"]), held as any so that this
	// package does not depend on the core. It is read at every layer that reports to it,
	// including the App mounted in an observed one, without a lookup in the context.
	Observer any
	// Route is the route the router matched (scope["route"]); nil before routing.
	// It is the router's own item type, held as any.
	Route any
	// ParamNames and ParamValues are the path parameters the router matched, in
	// match order and as parallel slices, so that routing does not build a map
	// per request; PathParamMap builds PathParams from them on demand. The
	// slices are shared and must not be modified. Use AddParams to append.
	ParamNames, ParamValues []string
	// ValBuf is the storage of ParamValues for the first few parameters.
	ValBuf [4]string
	// pmap caches the map PathParamMap builds from ParamNames (a
	// map[string]string; an atomic.Value, because WebSocket.PathParams is safe for
	// concurrent use and several goroutines may ask first).
	pmap       atomic.Value
	FormLimits FormLimits
	// URLPathFor builds the path of a named route (scope["router"].url_path_for);
	// when nil, the URLPathFor of the app is used if there is one.
	URLPathFor func(name string, params map[string]string) (datastructures.URLPath, error)
}

// RequestState returns the per-request state, creating it on the first call as a
// shallow copy of Lifespan (an empty State if there is none). A request that
// never reads its state does not pay for the copy.
func (ci *Info) RequestState() *datastructures.RequestState {
	if ci.State == nil {
		ci.State = datastructures.NewRequestState(ci.Lifespan)
	}
	return ci.State
}

// SetClient overrides the client address (scope["client"]) that RequestClient returns,
// as a proxy-headers layer does for the address that a trusted proxy forwarded.
func (ci *Info) SetClient(host string, port int) {
	ci.Client = &datastructures.Address{Host: host, Port: port}
}

// HasAppRoot reports whether app_root_path was set (by the first mount).
func (ci *Info) HasAppRoot() bool { return ci.AppRootSet || ci.AppRootPath != "" }

// AppRoot is the root path of the top level app (Starlette: scope.get(
// "app_root_path", root_path)), which base_url is built from.
func (ci *Info) AppRoot() string {
	if ci.HasAppRoot() {
		return ci.AppRootPath
	}
	return ci.RootPath
}

// AddParams appends matched path parameters (scope["path_params"].update): a
// later entry with the same name wins. names may be shared and is not modified;
// values must not be modified by the caller afterwards. It is called by the
// router, before the handler runs.
func (ci *Info) AddParams(names, values []string) {
	if len(names) == 0 {
		return
	}
	if ci.pmap.Load() != nil {
		ci.pmap.Store(map[string]string(nil)) // forget the cached map
	}
	if len(ci.ParamNames) == 0 {
		ci.ParamNames, ci.ParamValues = names, values
		return
	}
	ci.ParamNames = slices.Concat(ci.ParamNames, names)
	ci.ParamValues = slices.Concat(ci.ParamValues, values)
}

// PathParam returns the value of the path parameter called name.
func (ci *Info) PathParam(name string) (string, bool) {
	if len(ci.ParamNames) == 0 {
		v, ok := ci.PathParams[name]
		return v, ok
	}
	for i := len(ci.ParamNames) - 1; i >= 0; i-- {
		if ci.ParamNames[i] == name {
			return ci.ParamValues[i], true
		}
	}
	return "", false
}

// PathParamMap returns the path parameters as a map (Request.PathParams): built
// from the matched parameters on first use, or the map set by whoever created
// the Info when the router matched none, or nil. The map must not be
// modified. It is safe for concurrent use once routing is done: goroutines that
// ask first may each build the map, and one of the equal results is kept.
func (ci *Info) PathParamMap() map[string]string {
	if len(ci.ParamNames) == 0 {
		return ci.PathParams
	}
	if m, _ := ci.pmap.Load().(map[string]string); m != nil {
		return m
	}
	m := make(map[string]string, len(ci.ParamNames))
	for i, n := range ci.ParamNames {
		m[n] = ci.ParamValues[i]
	}
	ci.pmap.Store(m)
	return m
}

type infoKey struct{}

// With returns a shallow copy of r whose context carries ci.
func With(r *http.Request, ci *Info) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), infoKey{}, ci))
}

// Of returns the Info of r, or nil.
func Of(r *http.Request) *Info {
	ci, _ := r.Context().Value(infoKey{}).(*Info)
	return ci
}

// RequestScheme is scope["scheme"]: http / https for a request, ws / wss for a
// WebSocket handshake (websocket is true). It is not guessed from the Upgrade
// header.
func RequestScheme(r *http.Request, ci *Info, websocket bool) string {
	if ci != nil && ci.Scheme != "" {
		return ci.Scheme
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

// RequestServer is scope["server"]: the address the connection was accepted on.
func RequestServer(r *http.Request, ci *Info) urlx.Server {
	if ci != nil && ci.Server != nil {
		return *ci.Server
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

// RequestClient is scope["client"].
func RequestClient(r *http.Request, ci *Info) datastructures.Address {
	if ci != nil && ci.Client != nil {
		return *ci.Client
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

// AbsoluteURL is request.url: the URL built from the scope (Starlette:
// URL(scope=...)).
func AbsoluteURL(r *http.Request, ci *Info, websocket bool) datastructures.URL {
	var path, query string
	if r.URL != nil {
		path, query = r.URL.Path, r.URL.RawQuery
	}
	if ci != nil && ci.Path != "" {
		path = ci.Path
	}
	return datastructures.NewURL(urlx.FromScope(urlx.ScopeURL{
		Scheme:  RequestScheme(r, ci, websocket),
		Server:  RequestServer(r, ci),
		Path:    path,
		Query:   query,
		Host:    r.Host,
		HasHost: r.Host != "",
	}))
}

// BaseURL is request.base_url: the top level app's root path plus "/".
func BaseURL(r *http.Request, ci *Info, websocket bool) datastructures.URL {
	root := ""
	if ci != nil {
		root = ci.AppRoot()
	}
	if !strings.HasSuffix(root, "/") {
		root += "/"
	}
	return datastructures.NewURL(urlx.FromScope(urlx.ScopeURL{
		Scheme:  RequestScheme(r, ci, websocket),
		Server:  RequestServer(r, ci),
		Path:    root,
		Host:    r.Host,
		HasHost: r.Host != "",
	}))
}

// Headers is request.headers.
func Headers(r *http.Request) datastructures.Headers {
	return datastructures.HeadersFromRequest(r.Host, r.Header, r.TransferEncoding)
}

// Cookies is request.cookies: every Cookie header merged, later cookies of the
// same name replacing earlier ones.
func Cookies(h datastructures.Headers) map[string]string {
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

// Query is request.query_params.
func Query(r *http.Request) datastructures.QueryParams {
	if r.URL == nil || r.URL.RawQuery == "" {
		return datastructures.QueryParams{}
	}
	// Starlette decodes the raw query bytes as latin-1 before parsing.
	return datastructures.ParseQueryParams(urlx.Latin1(r.URL.RawQuery))
}
