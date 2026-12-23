package openapi

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// The golden files are produced by the reference FastAPI (testdata/gen_golden.py):
// the input is validated with fastapi.openapi.models.OpenAPI and serialized with
// jsonable_encoder(by_alias=True, exclude_none=True). The -update flag only
// rewrites goldens from the Go output for local experiments; the committed
// files must come from the Python script.
var update = flag.Bool("update", false, "rewrite the golden files with the Go output (see gen_golden.py for the real source)")

func goldenCases(t testing.TB) []string {
	t.Helper()
	files, err := filepath.Glob("testdata/*.in.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no golden inputs: %v", err)
	}
	return files
}

func TestGoldenRoundTrip(t *testing.T) {
	t.Parallel()
	for _, in := range goldenCases(t) {
		name := strings.TrimSuffix(filepath.Base(in), ".in.json")
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src, err := os.ReadFile(in)
			if err != nil {
				t.Fatal(err)
			}
			var doc Document
			if err := json.Unmarshal(src, &doc); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			got, err := doc.AppendJSON(nil)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			// jsonx.Marshal (HTML escaping off, as FastAPI's JSONResponse) must agree.
			if viaCodec, err := jsonx.Marshal(&doc); err != nil || !bytes.Equal(viaCodec, got) {
				t.Errorf("jsonx.Marshal differs from AppendJSON: %v\n got: %s\nwant: %s", err, viaCodec, got)
			}
			goldenPath := strings.TrimSuffix(in, ".in.json") + ".golden.json"
			if *update {
				if err := os.WriteFile(goldenPath, got, 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(goldenPath)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Errorf("output differs from the FastAPI golden\n got: %s\nwant: %s", got, want)
			}
			// The output is a fixed point: decoding and encoding it again changes nothing.
			var again Document
			if err := json.Unmarshal(got, &again); err != nil {
				t.Fatalf("unmarshal output: %v", err)
			}
			got2, err := again.AppendJSON(nil)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got2, want) {
				t.Errorf("re-encoding the golden changes it\n got: %s\nwant: %s", got2, want)
			}
		})
	}
}
