package grpcx_test

import (
	"bytes"
	"encoding/json"
	"testing"
)

// "fastapi-go proto" exports the .proto files through App.Export: a JSON list of
// {"path", "source"} that is what Server.ProtoFiles returns (docs/design/cli.md section 4).
func TestExportProto(t *testing.T) {
	app, srv := newBuiltinApp(t)
	var out bytes.Buffer
	if err := app.Export("proto", &out); err != nil {
		t.Fatal(err)
	}
	var got []struct {
		Path   string `json:"path"`
		Source string `json:"source"`
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("%v:\n%s", err, out.Bytes())
	}
	want, err := srv.ProtoFiles()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 || len(got) != len(want) {
		t.Fatalf("got %d files, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].Path != want[i].Path || got[i].Source != want[i].Source {
			t.Errorf("file %d: %q differs from %q", i, got[i].Path, want[i].Path)
		}
	}
}
