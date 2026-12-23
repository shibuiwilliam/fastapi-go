package fastapi

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/internal/routing"
	"github.com/shibuiwilliam/fastapi-go/internal/urlx"
)

// URL generation (Starlette: url_path_for, URLPath, request.url_for).
//
// A name is looked up in the router in registration order. A route matches when
// its name is the given one and the parameters are exactly its path parameters.
// A mount with a name N serves "N" (given the parameter "path": the rest of the
// path) and "N:child" (the child is looked up in the mounted handler, if it is an
// *App); a mount without a name passes every name through. A host does the same
// and also puts the host, built from its pattern, into the result.

// URLPath is the result of URLPathFor (Starlette: URLPath, a str that may also hold
// a protocol and a host). Path is the path with a backslash written as "%5C" and
// a leading "//" as "/%2F", so that it cannot be parsed as an authority.
type URLPath struct {
	// Path is the path, root path excluded.
	Path string
	// Host is the host (with the port, if the host pattern has one) of a route that
	// is below a Host; empty otherwise.
	Host string
	// Protocol is "http" for an HTTP route, "websocket" for a WebSocket route and
	// "" for a mount or a host that is addressed by its own name. It decides the
	// scheme of MakeAbsoluteURL.
	Protocol string
}

// String returns the path (Starlette: str(url_path)).
func (p URLPath) String() string { return p.Path }

// MakeAbsoluteURL joins p to base (Starlette: URLPath.make_absolute_url). The
// scheme is the one of base, or, for a route with a protocol, http / https and
// ws / wss according to whether base is secure; the host replaces the host of
// base; the path is appended to the path of base, without its trailing slash.
func (p URLPath) MakeAbsoluteURL(base URL) URL {
	scheme := base.Scheme()
	switch p.Protocol {
	case "http":
		scheme = "http"
		if base.IsSecure() {
			scheme = "https"
		}
	case "websocket":
		scheme = "ws"
		if base.IsSecure() {
			scheme = "wss"
		}
	}
	bp := base.parts()
	netloc := p.Host
	if netloc == "" {
		netloc = bp.Netloc
	}
	return URL{s: urlx.Unsplit(urlx.Parts{
		Scheme: scheme,
		Netloc: netloc,
		Path:   strings.TrimRight(bp.Path, "/") + normalizeURLPath(p.Path),
	})}
}

// newURLPath is the constructor of URLPath: it normalizes the path.
func newURLPath(path, protocol, host string) URLPath {
	return URLPath{Path: normalizeURLPath(path), Protocol: protocol, Host: host}
}

func normalizeURLPath(path string) string { return routing.NormalizeURLPath(path) }

// NoMatchFoundError is the error of URLPathFor and of URLFor for a name that no
// route has with the given parameters (Starlette: NoMatchFound). Name is the name
// that was asked for and Params the sorted names of the parameters that were
// given.
type NoMatchFoundError = routing.NoMatchFound

// PathParamError is the error of URLPathFor for a parameter value that the
// convertor of the path refuses (Starlette: the AssertionError of
// Convertor.to_string), for example a negative number for an int parameter or an
// empty string for a str parameter.
type PathParamError = routing.ParamError

// urlReverser is what a mounted handler implements to take part in the url_path_for
// of its mount (Starlette: the "routes" of the mounted app). *App does.
type urlReverser interface {
	urlPathFor(name string, params map[string]any) (URLPath, error)
}

// errNoMatch is what the reversal of one item returns when the item does not have
// the name: the router goes on with the next one.
var errNoMatch = errors.New("fastapi: no match")

func isNoMatch(err error) bool {
	var nm *routing.NoMatchFound
	return errors.Is(err, errNoMatch) || errors.As(err, &nm)
}

// URLPathFor builds the path of the named route (Starlette: app.url_path_for). The
// parameters must be exactly the path parameters of the route; each value is
// checked and formatted by the convertor of its parameter. For a route under a
// mount the name is "mount:route" and the parameters of the mount are given too;
// the name of a mount alone takes the parameter "path" (the rest of the path).
//
// The app is built first, so the routes of every router it includes are
// reachable; a Build error is returned as it is. A name that matches nothing gives
// a *NoMatchFoundError and a rejected value a *PathParamError. Only routes added
// with AddRoute, the API and WebSocket routes, mounts and hosts have names.
//
// Starlette passes the parameters as keyword arguments, whose order is shown in
// the NoMatchFound message; a map has no order, so the names are sorted.
func (a *App) URLPathFor(name string, params map[string]string) (URLPath, error) {
	m := make(map[string]any, len(params))
	for k, v := range params {
		m[k] = v
	}
	return a.urlPathFor(name, m)
}

// urlPathFor implements urlReverser.
func (a *App) urlPathFor(name string, params map[string]any) (URLPath, error) {
	if err := a.Build(); err != nil {
		return URLPath{}, err
	}
	d := a.dispatch.Load()
	if d == nil {
		return URLPath{}, newNoMatch(name, params)
	}
	return d.urlPathFor(name, params)
}

// newNoMatch is NoMatchFound(name, path_params).
func newNoMatch(name string, params map[string]any) error {
	return &routing.NoMatchFound{Name: name, Params: slices.Sorted(maps.Keys(params))}
}

// urlPathFor is Router.url_path_for: the first item that has the name wins.
func (d *dispatcher) urlPathFor(name string, params map[string]any) (URLPath, error) {
	for i := range d.items {
		p, err := d.items[i].reverse(name, params)
		switch {
		case err == nil:
			return p, nil
		case isNoMatch(err):
		default:
			return URLPath{}, err
		}
	}
	return URLPath{}, newNoMatch(name, params)
}

// reverse is the url_path_for of one item (Route, WebSocketRoute, Mount, Host). It
// returns errNoMatch, or the error of the child, when the item does not have the
// name; any other error is a rejected parameter value.
func (it *dispatchItem) reverse(name string, params map[string]any) (URLPath, error) {
	switch it.kind {
	case itemRoute, itemWebSocket:
		if it.name == "" || name != it.name {
			return URLPath{}, errNoMatch
		}
		path, err := it.pattern.URLPath(params)
		if err != nil {
			if errors.Is(err, routing.ErrParamsMismatch) {
				return URLPath{}, errNoMatch
			}
			return URLPath{}, err
		}
		if it.kind == itemWebSocket {
			return newURLPath(path, "websocket", ""), nil
		}
		return newURLPath(path, "http", ""), nil
	case itemMount:
		return it.reverseMount(name, params)
	case itemHost:
		return it.reverseHost(name, params)
	}
	return URLPath{}, errNoMatch
}

// reverseMount is Mount.url_path_for.
func (it *dispatchItem) reverseMount(name string, params map[string]any) (URLPath, error) {
	if it.name != "" && name == it.name {
		if v, ok := params["path"]; ok {
			// 'name' matches "<mount_name>".
			p := maps.Clone(params)
			p["path"] = strings.TrimLeft(paramText(v), "/")
			path, remaining, err := it.pattern.Replace(p)
			if err != nil {
				return URLPath{}, err
			}
			if len(remaining) == 0 {
				return newURLPath(path, "", ""), nil
			}
		}
		return URLPath{}, errNoMatch
	}
	remainingName, ok := childName(it.name, name)
	if !ok {
		return URLPath{}, errNoMatch
	}
	pathKwarg, hasPath := params["path"]
	p := maps.Clone(params)
	p["path"] = ""
	prefix, remaining, err := it.pattern.Replace(p)
	if err != nil {
		return URLPath{}, err
	}
	if remaining == nil {
		remaining = map[string]any{}
	}
	if hasPath {
		remaining["path"] = pathKwarg
	}
	if it.child == nil {
		return URLPath{}, errNoMatch
	}
	url, err := it.child.urlPathFor(remainingName, remaining)
	if err != nil {
		return URLPath{}, err
	}
	// The host of the child is dropped, as Starlette does.
	return newURLPath(strings.TrimRight(prefix, "/")+url.Path, url.Protocol, ""), nil
}

// reverseHost is Host.url_path_for.
func (it *dispatchItem) reverseHost(name string, params map[string]any) (URLPath, error) {
	if it.name != "" && name == it.name {
		if v, ok := params["path"]; ok {
			// 'name' matches "<host_name>".
			p := maps.Clone(params)
			delete(p, "path")
			host, remaining, err := it.pattern.Replace(p)
			if err != nil {
				return URLPath{}, err
			}
			if len(remaining) == 0 {
				return newURLPath(paramText(v), "", host), nil
			}
		}
		return URLPath{}, errNoMatch
	}
	remainingName, ok := childName(it.name, name)
	if !ok {
		return URLPath{}, errNoMatch
	}
	host, remaining, err := it.pattern.Replace(params)
	if err != nil {
		return URLPath{}, err
	}
	if it.child == nil {
		return URLPath{}, errNoMatch
	}
	if remaining == nil {
		remaining = map[string]any{}
	}
	url, err := it.child.urlPathFor(remainingName, remaining)
	if err != nil {
		return URLPath{}, err
	}
	return newURLPath(url.Path, url.Protocol, host), nil
}

// childName is the name below a mount or host called mountName: the whole name when
// the mount has none, the part after "<mountName>:" otherwise.
func childName(mountName, name string) (string, bool) {
	if mountName == "" {
		return name, true
	}
	if rest, ok := strings.CutPrefix(name, mountName+":"); ok {
		return rest, true
	}
	return "", false
}

// paramText is the string of a parameter value that was not given as a string.
func paramText(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

// urlFor is url_for of a connection (Starlette: HTTPConnection.url_for): the path
// of the named route, looked up in the router the request entered first, joined to
// the base URL.
func urlFor(ci *connInfo, base URL, name string, params map[string]string) (URL, error) {
	var p URLPath
	switch {
	case ci != nil && ci.urlPathFor != nil:
		path, err := ci.urlPathFor(name, params)
		if err != nil {
			return URL{}, err
		}
		p = newURLPath(path, "", "")
	case ci != nil && (ci.rootApp != nil || ci.app != nil):
		app := ci.rootApp
		if app == nil {
			app = ci.app
		}
		var err error
		if p, err = app.URLPathFor(name, params); err != nil {
			return URL{}, err
		}
	default:
		return URL{}, errors.New("fastapi: the `url_for` method can only be used inside a FastAPI application or with a router")
	}
	return p.MakeAbsoluteURL(base), nil
}
