package main

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
)

// goldenImage is the PNG that FastAPI sent for GET /image/stream: the Python
// tutorial's 29x29 image, which is not copied into this repository. The golden file
// holds it as base64 (a binary body), so the test feeds it to the app as its input.
func goldenImage(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("../../compat/testdata/golden/stream-data/002/responses.json")
	if err != nil {
		t.Fatal(err)
	}
	var entries []golden.Entry
	if err := json.Unmarshal(b, &entries); err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name == "stream" && e.Body.Type == golden.BodyBase64 {
			var enc string
			if err := json.Unmarshal(e.Body.Value, &enc); err != nil {
				t.Fatal(err)
			}
			img, err := base64.StdEncoding.DecodeString(enc)
			if err != nil {
				t.Fatal(err)
			}
			return img
		}
	}
	t.Fatal("no base64 body for the request \"stream\" in the golden file of stream-data/002")
	return nil
}

// TestGolden replays compat/cases/stream-data/* against the real FastAPI's answers
// (status, headers, body and /openapi.json).
func TestGolden(t *testing.T) {
	t.Parallel()
	img := goldenImage(t)
	golden.RunPage(t, "../../compat", "stream-data", map[string]func() http.Handler{
		"001": func() http.Handler { return tutorial001() },
		"002": func() http.Handler { return newImageApp(img) },
	}, nil)
}
