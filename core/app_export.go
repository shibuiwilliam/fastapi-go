package core

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
)

// builtinExportKind is the one kind that the App itself provides.
const builtinExportKind = "openapi"

// Export writes an export of the app to w, for the command fastapi-go (docs/design/cli.md):
// uvicorn.Main calls it when the program is started with the hidden flag
// --fastapi-go-export=KIND, and exits. FastAPI has no counterpart (its tools run
// "python -c 'print(json.dumps(app.openapi()))'").
//
// spec is a kind, optionally followed by ":" and a label that selects one of several
// exporters of the kind ("sdl:/graphql"). The kind "openapi" is built in: the bytes of
// OpenAPIJSON (the body of GET /openapi.json), also when OpenAPIURL("") turned the endpoint
// off. The packages graphql and grpcx add "sdl" (the schema in SDL, whatever Introspection
// says) and "proto" (a JSON list of {"path", "source"} of the .proto files). Several
// exporters of one kind without a label in spec are an error that lists the labels.
//
// Export builds the app, as a request would, but does not run Startup: lifespan
// functions and their dependencies do not run, so an export needs no database.
func (a *App) Export(spec string, w io.Writer) error {
	kind, label, hasLabel := strings.Cut(spec, ":")
	if kind == builtinExportKind && hasLabel {
		return fmt.Errorf("fastapi: Export: the kind %q takes no label (got %q)", kind, label)
	}
	if kind == builtinExportKind {
		b, err := a.OpenAPIJSON()
		if err != nil {
			return err
		}
		_, err = w.Write(b)
		return err
	}
	all, err := a.allExporters()
	if err != nil {
		return err
	}
	var match []appExporter
	for _, e := range all {
		if e.kind == kind && (!hasLabel || e.label == label) {
			match = append(match, e)
		}
	}
	switch {
	case len(match) == 1:
		return match[0].fn(w)
	case len(match) == 0 && hasLabel && slices.ContainsFunc(all, func(e appExporter) bool { return e.kind == kind }):
		return fmt.Errorf("fastapi: Export: no %s exporter has the label %q", kind, label)
	case len(match) == 0:
		return fmt.Errorf("fastapi: Export: unknown kind %q (this app can export: %s)", kind, strings.Join(kindsOf(all), ", "))
	}
	labels := make([]string, len(match))
	for i, e := range match {
		labels[i] = fmt.Sprintf("%s:%s", e.kind, e.label)
	}
	return fmt.Errorf("fastapi: Export: %d exporters of kind %q; choose one of %s", len(match), kind, strings.Join(labels, ", "))
}

// ExportKinds returns the kinds that Export accepts, sorted: "openapi" and what
// extension packages added. It builds the app, and returns only "openapi" if that fails.
func (a *App) ExportKinds() []string {
	all, _ := a.allExporters()
	return kindsOf(all)
}

func kindsOf(all []appExporter) []string {
	kinds := []string{builtinExportKind}
	for _, e := range all {
		kinds = append(kinds, e.kind)
	}
	slices.Sort(kinds)
	return slices.Compact(kinds)
}

// allExporters builds the app and returns every exporter: the ones that were added to the
// App, then the ones of the routes' ExtInputs.
func (a *App) allExporters() ([]appExporter, error) {
	if err := a.Build(); err != nil {
		return nil, err
	}
	a.mu.Lock()
	all := slices.Clone(a.exporters)
	a.mu.Unlock()
	return append(all, a.routeExporters()...), nil
}

// envDebug is the default of debug mode: on when FASTAPI_GO_DEBUG is a true value, which
// "fastapi-go dev" sets (the option Debug overrides it either way). FastAPI has no
// counterpart: its "fastapi dev" does not turn debug on.
func envDebug() bool {
	switch strings.ToLower(os.Getenv("FASTAPI_GO_DEBUG")) {
	case "1", "true", "t", "yes", "y", "on":
		return true
	}
	return false
}
