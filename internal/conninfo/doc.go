// Package conninfo holds the per-connection information of a request: the part
// of Starlette's ASGI scope that net/http does not carry (the app, the state,
// the root path, the matched path parameters, the form limits and the values
// that a proxy-headers layer overrides), and the derivation of the URLs,
// headers, cookies and query parameters of a connection from it.
//
// It is an internal package of the framework: package core installs an [Info]
// in the request context and reads it back. It does not know the framework's
// App or route types: [Info.App], [Info.RootApp] and [Info.Route] are any, and
// the caller type-asserts them.
package conninfo
