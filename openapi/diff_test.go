package openapi

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestDifferential compares the Go output with FastAPI's for the random documents
// that testdata/gen_random.py wrote into $OPENAPI_DIFF_DIR. It is skipped when the
// variable is not set.
func TestDifferential(t *testing.T) {
	dir := os.Getenv("OPENAPI_DIFF_DIR")
	if dir == "" {
		t.Skip()
	}
	files, _ := filepath.Glob(dir + "/*.in.json")
	bad := 0
	for _, f := range files {
		src, _ := os.ReadFile(f)
		want, _ := os.ReadFile(strings.TrimSuffix(f, ".in.json") + ".golden.json")
		var d Document
		if err := json.Unmarshal(src, &d); err != nil {
			t.Errorf("%s: %v", f, err)
			bad++
			continue
		}
		got, err := d.AppendJSON(nil)
		if err != nil || !bytes.Equal(got, want) {
			bad++
			if bad <= 8 {
				i := 0
				for i < len(got) && i < len(want) && got[i] == want[i] {
					i++
				}
				lo := max(0, i-120)
				t.Errorf("%s: %v\n got:  ...%s\n want: ...%s", filepath.Base(f), err, got[lo:min(len(got), i+80)], want[lo:min(len(want), i+80)])
			}
		}
	}
	t.Logf("%d files, %d bad", len(files), bad)
}
