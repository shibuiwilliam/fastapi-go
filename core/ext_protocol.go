package core

import (
	"net/http"
	"slices"

	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/dispatch"
	"github.com/shibuiwilliam/fastapi-go/internal/routing"
)

// The App side of the protocols and the App-level ExtInputs of the extension bridge
// (export_ext_protocol.go).

// extAttach is an ExtInputs that was attached to the App (AttachExtInputs): the App stands
// in for a route, with the providers of the App.
type extAttach struct {
	x *ExtInputs
	// rr is the stand-in for the route that has the entries (kind routeExtApp), and plan is
	// what a session reads.
	rr   *resolvedRoute
	plan *extPlan
}

// attachedExts returns the ExtInputs that are attached to the App.
func (a *App) attachedExts() []*extAttach {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.extAttached)
}

// extPlanOf returns the plan of x as an ExtInputs of the App, nil if x is not attached.
func (a *App) extPlanOf(x *ExtInputs) *extPlan {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, at := range a.extAttached {
		if at.x == x {
			return at.plan
		}
	}
	return nil
}

// protocols returns the attached protocols, in the order of attachment.
func (a *App) protocols() []ExtProtocol {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.extProtocols)
}

// RequiresHTTP2 reports whether a protocol that an extension package attached to the App
// only works over HTTP/2 (gRPC). It is false for an App without such a protocol, and it is
// meant to be asked after Build, as uvicorn does: it makes the App a uvicorn.HTTP2Requirer,
// which turns on HTTP/2 (h2 by ALPN with TLS, h2c with prior knowledge without) for the
// App's server. FastAPI has no counterpart: ASGI servers get HTTP/2 from their own flags.
func (a *App) RequiresHTTP2() bool {
	for _, p := range a.protocols() {
		if p.RequiresHTTP2() {
			return true
		}
	}
	return false
}

// buildProtocols calls BuildProtocol of every protocol (at the start of a compilation) and
// returns the errors, a panic included.
func (a *App) buildProtocols() (errs []error) {
	for _, p := range a.protocols() {
		errs = append(errs, runCheck(func() error { return p.BuildProtocol(a) })...)
	}
	return errs
}

// protocolLayer is the layer in front of the server-error layer that hands the requests of
// the protocols over (docs/design/grpc.md §9.2.2): nil when there are none, so that an App
// without a protocol has no extra layer.
func (a *App) protocolLayer() Middleware {
	ps := a.protocols()
	if len(ps) == 0 {
		return nil
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for _, p := range ps {
				if p.MatchRequest(r) {
					p.ServeHTTP(w, withoutRootPath(r))
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// withoutRootPath returns r with the path that the router would match: the path without the
// root path. It is r itself when that is the same, which is almost always.
func withoutRootPath(r *http.Request) *http.Request {
	ci := conninfo.Of(r)
	if ci == nil || r.URL == nil {
		return r
	}
	p := routing.RoutePath(dispatch.ScopePath(r, ci), ci.RootPath)
	if p == r.URL.Path {
		return r
	}
	r2 := new(http.Request)
	*r2 = *r
	u := *r.URL
	u.Path, u.RawPath = p, ""
	r2.URL = &u
	return r2
}
