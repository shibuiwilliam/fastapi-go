package main

import (
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
)

// TestGolden replays compat/cases/debugging/* against the real FastAPI's answers
// (status, headers, body and /openapi.json).
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "debugging", tutorials, nil)
}
