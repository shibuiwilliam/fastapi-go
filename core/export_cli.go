package core

import (
	"io"
	"slices"
)

// The export bridge for extension packages (docs/design/cli.md section 4): graphql/ and grpcx/
// add what "fastapi-go sdl" and "fastapi-go proto" write, and App.Export (app_export.go)
// finds it.

// AddExporter adds an exporter of the given kind to app: App.Export(kind) calls fn with the
// writer. label tells apart several exporters of one kind ("/graphql" for a GraphQL mount;
// "" when there is one by nature, as for the gRPC server), and App.Export("kind:label")
// selects one. Adding the same kind and label again replaces the earlier exporter. fn
// runs outside any lock and may Build the App.
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
func AddExporter(app *App, kind, label string, fn func(w io.Writer) error) {
	if app == nil || kind == "" || fn == nil {
		panic("fastapi: AddExporter: nil App or function, or an empty kind")
	}
	app.mu.Lock()
	defer app.mu.Unlock()
	e := appExporter{kind: kind, label: label, fn: fn}
	if i := slices.IndexFunc(app.exporters, func(x appExporter) bool { return x.kind == kind && x.label == label }); i >= 0 {
		app.exporters[i] = e
		return
	}
	app.exporters = append(app.exporters, e)
}

// appExporter is one AddExporter registration.
type appExporter struct {
	kind, label string
	fn          func(w io.Writer) error
}

// exportFn is an exporter of an ExtInputs.
type exportFn struct {
	kind string
	fn   func(w io.Writer) error
}

// AddExport adds an exporter of the given kind to x: App.Export(kind) calls fn for an App
// that has a route with x (WithExtInputs). The exporter's label is the path of the first
// route with x, with the include prefixes, so that the mounts of one extension can be told
// apart ("sdl:/api/graphql"); the routes that share x are one exporter. Call it before x is
// attached to a route.
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
func (x *ExtInputs) AddExport(kind string, fn func(w io.Writer) error) {
	if kind == "" || fn == nil {
		panic("fastapi: AddExport: nil function or an empty kind")
	}
	x.exports = append(x.exports, exportFn{kind, fn})
}

// routeExporters returns the exporters of the ExtInputs of the routes, labelled with the
// path of the first route that has each ExtInputs. The App is built.
func (a *App) routeExporters() []appExporter {
	var out []appExporter
	seen := map[*ExtInputs]bool{}
	w := routerWalk{visit: func(v routeVisit) {
		x := v.entry.cfg.ext
		if x == nil || seen[x] {
			return
		}
		seen[x] = true
		for _, e := range x.exports {
			out = append(out, appExporter{kind: e.kind, label: v.prefix + v.entry.path, fn: e.fn})
		}
	}}
	w.walk(a.router, resolveTable, "", a.cfg.common, nil)
	return out
}
