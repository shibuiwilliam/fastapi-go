package openapi

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// FuzzUnmarshal checks that decoding never panics and that whatever decodes
// and encodes is valid JSON and a fixed point: decoding the output again and
// encoding it gives the same bytes.
func FuzzUnmarshal(f *testing.F) {
	files, _ := filepath.Glob("testdata/*.in.json")
	for _, name := range files {
		if b, err := os.ReadFile(name); err == nil {
			f.Add(b)
		}
	}
	f.Add([]byte(`{"openapi":"3.1.0","info":{"title":"t","version":"1"},"paths":{"/a":{"get":{"responses":{"200":{"description":"d"}}}}}}`))
	f.Add([]byte(`{"openapi":"3.1.0","info":{"title":"t","version":"1"},"components":{"schemas":{"A":{"minimum":1e400}}}}`))
	f.Add([]byte(`{"openapi":"3.1.0","info":{"title":"t","version":"1"},"components":{"examples":{"a":{"$ref":"x","externalValue":"HTTP://A.B"}}}}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		var doc Document
		if err := json.Unmarshal(data, &doc); err != nil {
			return
		}
		out, err := doc.AppendJSON(nil)
		if err != nil {
			return // e.g. an infinite float: json.dumps(allow_nan=False) fails too
		}
		if !json.Valid(out) {
			t.Fatalf("output is not valid JSON: %s", out)
		}
		var again Document
		if err := json.Unmarshal(out, &again); err != nil {
			t.Fatalf("output does not decode: %v\n%s", err, out)
		}
		out2, err := again.AppendJSON(nil)
		if err != nil || !bytes.Equal(out, out2) {
			t.Fatalf("not a fixed point (%v)\n first: %s\nsecond: %s", err, out, out2)
		}
	})
}
