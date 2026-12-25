// Package dispatch is the request-time router of an App (Starlette: Router.app, as
// FastAPI uses it) and the reverse URL lookup that goes with it (url_path_for).
//
// A [Dispatcher] is compiled from the [Item]s that core builds, in registration
// order: API and raw routes, WebSocket routes, mounts, hosts and frontends. A request
// is matched in that order (the first full match, else the first partial match
// answers 405, else redirect_slashes answers 307, else a frontend, else 404), the
// match is recorded in the request's [conninfo.Info], and the item's handler is
// called. [Dispatcher.URLPathFor] looks a route up by name, across mounts and hosts.
//
// It is an internal package of the framework and is not part of the public API. It
// does not know the framework's App or route types: the resolved route of an item is
// the opaque [Item.Route], and what enters a mount and what reverses the names below
// it are function values that core passes in ([Item.Enter], [Item.Child],
// [Item.FrontendRest]; docs/design/layout.md section 3.5, T2). It depends on
// conninfo, routing, core/responses, core/datastructures and core/exceptions.
package dispatch
