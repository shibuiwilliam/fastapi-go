package main

import (
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/compat/golden"
)

// TestGolden replays compat/cases/static-files/001 against the real FastAPI's answers:
// files, ranges, conditional requests, missing files, directories and path tricks.
func TestGolden(t *testing.T) {
	t.Parallel()
	const fixtures = "../../compat/cases/static-files/001/fixtures/static"
	tutorials := map[string]func() *fastapi.App{"001": func() *fastapi.App { return newApp(fixtures) }}
	golden.RunPage(t, "../../compat", "static-files", tutorials, nil)
}
