package core

import (
	"net/http"
)

// The gRPC side of the extension bridge (docs/design/grpc.md §9.2.3, P11-11). graphql/ and
// grpcx/ share export_ext.go; what gRPC adds is here: a protocol that the App serves before
// its middleware (ExtProtocol), and ExtInputs that belong to the App instead of a route
// (AttachExtInputs). The rest of the additions are on the types of export_ext.go: the
// ExtSpec.Owned field, ExtSession.SolveInto, and the sessions that need no route.
//
// The flow of an extension that serves a protocol:
//
//  1. UseExtProtocol(app, newP) attaches the protocol (once per App and type) and
//     AttachExtInputs(app, x) the ExtInputs of its methods.
//  2. App.Build calls BuildProtocol of each protocol first, then compiles and checks the
//     entries of x with the providers of the App, as for a route. Startup also starts the
//     lifespan dependencies that only an entry needs.
//  3. A request that a protocol matches is served by it, outside the middleware of the App;
//     for one operation it calls NewExtSession with the request it got, SolveInto or Solve,
//     and EndFunction and End (or Finish), as with a route.
//  4. uvicorn enables HTTP/2 for an App with a protocol that needs it (App.RequiresHTTP2).

// ExtProtocol is a protocol that the App serves in front of its middleware stack (gRPC).
// UseExtProtocol attaches one. For every request the App asks the protocols in the order of
// attachment (MatchRequest); the first that matches serves the request (ServeHTTP) and the
// middleware, the router and the exception handlers do not see it. The layer is inside the
// Instrumentation.Wrap of the telemetry and outside the server-error layer, so a panic of
// ServeHTTP is not turned into a 500: the protocol answers its own errors.
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
type ExtProtocol interface {
	// MatchRequest reports whether r is a request of this protocol. It looks at the headers
	// only and does not read the body. It is called for every request of the App.
	MatchRequest(r *http.Request) bool
	// ServeHTTP serves a request that MatchRequest accepted. r carries the connection
	// information of the App, and its URL.Path is the path without the root path (the
	// request that the caller sent is not changed). Panics and errors are the protocol's to
	// handle.
	ServeHTTP(w http.ResponseWriter, r *http.Request)
	// BuildProtocol is called at the start of every compilation of the App (App.Build),
	// before the routes and the entries of the ExtInputs are compiled. Its error is part of
	// the *BuildError. A rebuilt App calls it again.
	BuildProtocol(app *App) error
	// RequiresHTTP2 reports whether the protocol only works over HTTP/2. App.RequiresHTTP2
	// is true if any protocol says so; it is asked after Build.
	RequiresHTTP2() bool
}

// UseExtProtocol attaches a protocol of type P to app and returns it: the one of that type
// that is attached already, or else the one that newP makes (it is called without a lock
// held, so it may attach ExtInputs to app). Attaching a new protocol after the first Build
// panics; looking up an attached one does not. Protocols are asked in the order they were
// attached. It panics if app or newP is nil, or newP returns a nil protocol.
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
func UseExtProtocol[P ExtProtocol](app *App, newP func() P) P {
	if app == nil || newP == nil {
		panic("fastapi: UseExtProtocol: nil App or constructor")
	}
	find := func() (p P, ok bool) {
		for _, q := range app.extProtocols {
			if p, ok = q.(P); ok {
				return p, true
			}
		}
		return p, false
	}
	app.mu.Lock()
	p, ok := find()
	frozen := app.frozen
	app.mu.Unlock()
	if ok {
		return p
	}
	if frozen {
		panic("fastapi: UseExtProtocol: the App has been built; attach protocols before the first Build")
	}
	np := newP()
	if any(np) == nil {
		panic("fastapi: UseExtProtocol: the constructor returned nil")
	}
	app.mu.Lock()
	defer app.mu.Unlock()
	if p, ok := find(); ok {
		return p // attached by another goroutine meanwhile
	}
	if app.frozen {
		panic("fastapi: UseExtProtocol: the App has been built; attach protocols before the first Build")
	}
	app.extProtocols = append(app.extProtocols, np)
	return np
}

// AttachExtInputs attaches x to app itself instead of a route (compare WithExtInputs): Build
// compiles and checks its entries with the providers of the App, Startup starts the lifespan
// dependencies that they need, and NewExtSession can make a session of x for any request,
// also one that no route serves (a protocol served by ExtProtocol, a request that grpcx made
// from the metadata of its dedicated port). Such a session must be owned: only a route's
// pipeline can take over the cleanups of a session that is not.
//
// An ExtInputs belongs to one App: attaching it to another one panics, attaching it again to
// the same one does nothing. It may be attached after Build, which then compiles again, as
// for a route that is registered late. It panics if app or x is nil.
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
func AttachExtInputs(app *App, x *ExtInputs) {
	if app == nil || x == nil {
		panic("fastapi: AttachExtInputs: nil App or ExtInputs")
	}
	if !x.app.CompareAndSwap(nil, app) && x.app.Load() != app {
		panic("fastapi: AttachExtInputs: the ExtInputs are attached to another App already")
	}
	app.mu.Lock()
	for _, at := range app.extAttached {
		if at.x == x {
			app.mu.Unlock()
			return
		}
	}
	rr := &resolvedRoute{entry: &routeEntry{kind: routeExtApp}}
	app.extAttached = append(app.extAttached, &extAttach{x: x, rr: rr, plan: &extPlan{app: app, rr: rr, x: x}})
	app.mu.Unlock()
	app.invalidate()
}
