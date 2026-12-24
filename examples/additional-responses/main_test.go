package main

import (
	"bytes"
	"os"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
)

// TestGolden replays compat/cases/additional-responses/* (the requests of FastAPI's
// tests/test_tutorial/test_additional_responses plus edge cases) and compares status,
// headers, body and /openapi.json with what the real FastAPI answered. The etag and the
// last-modified of the image are compared by presence (the scenario's volatile_headers).
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "additional-responses", tutorials, nil)
}

// TestImageIsTheCompatImage: the golden files of tutorials 002 and 004 were made
// with compat/cases/additional-responses/image.png, which must have the bytes of this
// directory's image.png (the app reads "image.png" from the working directory).
func TestImageIsTheCompatImage(t *testing.T) {
	t.Parallel()
	mine, err := os.ReadFile("image.png")
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := os.ReadFile("../../compat/cases/additional-responses/image.png")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(mine, theirs) {
		t.Error("examples/additional-responses/image.png differs from compat/cases/additional-responses/image.png")
	}
}
