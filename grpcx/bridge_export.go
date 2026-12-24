package grpcx

import (
	"encoding/json"
	"io"

	"github.com/shibuiwilliam/fastapi-go/core"
)

// addExport lets "fastapi-go proto" find the .proto files: App.Export("proto") writes
// ProtoFiles as a JSON list of {"path", "source"} (docs/design/cli.md section 4). Of calls it
// once, with the first Server of the App.
func (s *Server) addExport() {
	core.AddExporter(s.app, "proto", "", func(w io.Writer) error {
		files, err := s.ProtoFiles()
		if err != nil {
			return err
		}
		type entry struct {
			Path   string `json:"path"`
			Source string `json:"source"`
		}
		list := make([]entry, len(files))
		for i, f := range files {
			list[i] = entry(f)
		}
		return json.NewEncoder(w).Encode(list)
	})
}
