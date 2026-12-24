package graphql

import (
	"bytes"
	"strings"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

// "fastapi-go sdl" exports the schema through App.Export, also when the SDL route is not
// registered and when Introspection(false) makes it answer 404 (docs/design/cli.md section 4).
func TestExportSDL(t *testing.T) {
	for name, opts := range map[string][]MountOption{
		"no route":                   nil,
		"route":                      {SDLEndpoint(true)},
		"introspection off":          {SDLEndpoint(true), Introspection(false)},
		"introspection off no route": {Introspection(false)},
	} {
		t.Run(name, func(t *testing.T) {
			e := tpMount(t, opts...)
			want, err := e.s.SDL()
			if err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			if err := e.app.Export("sdl", &out); err != nil {
				t.Fatal(err)
			}
			if out.String() != want || !strings.HasPrefix(want, "type Query {") {
				t.Errorf("export = %q, want %q", out.String(), want)
			}
		})
	}
}

// Several mounts are told apart by their path.
func TestExportSDLSeveralMounts(t *testing.T) {
	ev := &tpEvents{}
	app := fastapi.New()
	tpProviders(app, ev)
	s := tpSchema(ev)
	Mount(app, "/a", s)
	Mount(app, "/b", s)
	var out bytes.Buffer
	err := app.Export("sdl", &out)
	if err == nil || !strings.Contains(err.Error(), "sdl:/a") || !strings.Contains(err.Error(), "sdl:/b") {
		t.Fatalf("err = %v", err)
	}
	out.Reset()
	if err := app.Export("sdl:/b", &out); err != nil || !strings.HasPrefix(out.String(), "type Query {") {
		t.Errorf("Export(sdl:/b) = %q, %v", out.String(), err)
	}
}

// A schema that does not build is an error of the export, not an empty output.
func TestExportSDLBuildError(t *testing.T) {
	app := fastapi.New()
	s := NewSchema() // no Query: the schema is invalid
	Mount(app, "/graphql", s)
	if err := app.Export("sdl", &bytes.Buffer{}); err == nil {
		t.Error("an invalid schema exported")
	}
}
