package graphql

import "io"

// addExport lets "fastapi-go sdl" find the schema of a mounting: App.Export("sdl") writes
// SDL() whatever Introspection says and whether or not SDLEndpoint registered the route
// (docs/design/cli.md section 4). The exporter belongs to the mounting's ExtInputs, so the
// App finds it through the routes that have it, and tells several mounts apart by their path
// ("sdl:/graphql").
func (m *mount) addExport() {
	m.b.x.AddExport("sdl", func(w io.Writer) error {
		sdl, err := m.s.SDL()
		if err != nil {
			return err
		}
		_, err = io.WriteString(w, sdl)
		return err
	})
}
