package core

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/routing"
)

// URL generation (Starlette: url_path_for, URLPath, request.url_for).
//
// A name is looked up in the router in registration order. A route matches when
// its name is the given one and the parameters are exactly its path parameters.
// A mount with a name N serves "N" (given the parameter "path": the rest of the
// path) and "N:child" (the child is looked up in the mounted handler, if it is an
// *App); a mount without a name passes every name through. A host does the same
// and also puts the host, built from its pattern, into the result.

// urlReverser is what a mounted handler implements to take part in the url_path_for
// of its mount (Starlette: the "routes" of the mounted app). *App does.
type urlReverser interface {
	urlPathFor(name string, params map[string]any) (datastructures.URLPath, error)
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
func (a *App) URLPathFor(name string, params map[string]string) (datastructures.URLPath, error) {
	m := make(map[string]any, len(params))
	for k, v := range params {
		m[k] = v
	}
	return a.urlPathFor(name, m)
}

// urlPathFor implements urlReverser.
func (a *App) urlPathFor(name string, params map[string]any) (datastructures.URLPath, error) {
	if err := a.Build(); err != nil {
		return datastructures.URLPath{}, err
	}
	d := a.dispatch.Load()
	if d == nil {
		return datastructures.URLPath{}, newNoMatch(name, params)
	}
	return d.urlPathFor(name, params)
}

// newNoMatch is NoMatchFound(name, path_params).
func newNoMatch(name string, params map[string]any) error {
	return &routing.NoMatchFound{Name: name, Params: slices.Sorted(maps.Keys(params))}
}

// urlPathFor is Router.url_path_for: the first item that has the name wins.
func (d *dispatcher) urlPathFor(name string, params map[string]any) (datastructures.URLPath, error) {
	for i := range d.items {
		p, err := d.items[i].reverse(name, params)
		switch {
		case err == nil:
			return p, nil
		case isNoMatch(err):
		default:
			return datastructures.URLPath{}, err
		}
	}
	return datastructures.URLPath{}, newNoMatch(name, params)
}

// reverse is the url_path_for of one item (Route, WebSocketRoute, Mount, Host). It
// returns errNoMatch, or the error of the child, when the item does not have the
// name; any other error is a rejected parameter value.
func (it *dispatchItem) reverse(name string, params map[string]any) (datastructures.URLPath, error) {
	switch it.kind {
	case itemRoute, itemWebSocket:
		if it.name == "" || name != it.name {
			return datastructures.URLPath{}, errNoMatch
		}
		path, err := it.pattern.URLPath(params)
		if err != nil {
			if errors.Is(err, routing.ErrParamsMismatch) {
				return datastructures.URLPath{}, errNoMatch
			}
			return datastructures.URLPath{}, err
		}
		if it.kind == itemWebSocket {
			return datastructures.NewURLPath(path, "websocket", ""), nil
		}
		return datastructures.NewURLPath(path, "http", ""), nil
	case itemMount:
		return it.reverseMount(name, params)
	case itemHost:
		return it.reverseHost(name, params)
	}
	return datastructures.URLPath{}, errNoMatch
}

// reverseMount is Mount.url_path_for.
func (it *dispatchItem) reverseMount(name string, params map[string]any) (datastructures.URLPath, error) {
	if it.name != "" && name == it.name {
		if v, ok := params["path"]; ok {
			// 'name' matches "<mount_name>".
			p := maps.Clone(params)
			p["path"] = strings.TrimLeft(paramText(v), "/")
			path, remaining, err := it.pattern.Replace(p)
			if err != nil {
				return datastructures.URLPath{}, err
			}
			if len(remaining) == 0 {
				return datastructures.NewURLPath(path, "", ""), nil
			}
		}
		return datastructures.URLPath{}, errNoMatch
	}
	remainingName, ok := childName(it.name, name)
	if !ok {
		return datastructures.URLPath{}, errNoMatch
	}
	pathKwarg, hasPath := params["path"]
	p := maps.Clone(params)
	p["path"] = ""
	prefix, remaining, err := it.pattern.Replace(p)
	if err != nil {
		return datastructures.URLPath{}, err
	}
	if remaining == nil {
		remaining = map[string]any{}
	}
	if hasPath {
		remaining["path"] = pathKwarg
	}
	if it.child == nil {
		return datastructures.URLPath{}, errNoMatch
	}
	url, err := it.child.urlPathFor(remainingName, remaining)
	if err != nil {
		return datastructures.URLPath{}, err
	}
	// The host of the child is dropped, as Starlette does.
	return datastructures.NewURLPath(strings.TrimRight(prefix, "/")+url.Path, url.Protocol, ""), nil
}

// reverseHost is Host.url_path_for.
func (it *dispatchItem) reverseHost(name string, params map[string]any) (datastructures.URLPath, error) {
	if it.name != "" && name == it.name {
		if v, ok := params["path"]; ok {
			// 'name' matches "<host_name>".
			p := maps.Clone(params)
			delete(p, "path")
			host, remaining, err := it.pattern.Replace(p)
			if err != nil {
				return datastructures.URLPath{}, err
			}
			if len(remaining) == 0 {
				return datastructures.NewURLPath(paramText(v), "", host), nil
			}
		}
		return datastructures.URLPath{}, errNoMatch
	}
	remainingName, ok := childName(it.name, name)
	if !ok {
		return datastructures.URLPath{}, errNoMatch
	}
	host, remaining, err := it.pattern.Replace(params)
	if err != nil {
		return datastructures.URLPath{}, err
	}
	if it.child == nil {
		return datastructures.URLPath{}, errNoMatch
	}
	if remaining == nil {
		remaining = map[string]any{}
	}
	url, err := it.child.urlPathFor(remainingName, remaining)
	if err != nil {
		return datastructures.URLPath{}, err
	}
	return datastructures.NewURLPath(url.Path, url.Protocol, host), nil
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
func urlFor(ci *conninfo.Info, base datastructures.URL, name string, params map[string]string) (datastructures.URL, error) {
	var p datastructures.URLPath
	switch {
	case ci != nil && ci.URLPathFor != nil:
		var err error
		if p, err = ci.URLPathFor(name, params); err != nil {
			return datastructures.URL{}, err
		}
	case ci != nil && (ci.RootApp != nil || ci.App != nil):
		app, _ := ci.RootApp.(*App)
		if app == nil {
			app, _ = ci.App.(*App)
		}
		var err error
		if p, err = app.URLPathFor(name, params); err != nil {
			return datastructures.URL{}, err
		}
	default:
		return datastructures.URL{}, errors.New("fastapi: the `url_for` method can only be used inside a FastAPI application or with a router")
	}
	return p.MakeAbsoluteURL(base), nil
}
