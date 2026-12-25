package core

import (
	"errors"
	"net/http"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/dispatch"
)

// URL generation (Starlette: url_path_for, URLPath, request.url_for). The lookup in the
// router (names, mounts and hosts) is internal/dispatch; this file is what needs the App.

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

// urlPathFor is the ReverseFunc of an App mounted in another one (reverserOf).
func (a *App) urlPathFor(name string, params map[string]any) (datastructures.URLPath, error) {
	if err := a.Build(); err != nil {
		return datastructures.URLPath{}, err
	}
	d := a.dispatch.Load()
	if d == nil {
		return datastructures.URLPath{}, dispatch.NoMatch(name, params)
	}
	return d.URLPathFor(name, params)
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

// reverserOf is the part of h that takes part in the URL generation of its mount: the
// url_path_for of an *App or of the router that a host below an include prefix serves;
// nil for any other handler.
func reverserOf(h http.Handler) dispatch.ReverseFunc {
	switch h := h.(type) {
	case *App:
		return h.urlPathFor
	case *dispatch.Dispatcher:
		return h.URLPathFor
	}
	return nil
}
