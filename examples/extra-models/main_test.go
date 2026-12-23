package main

import (
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
)

// TestGolden replays compat/cases/extra-models/* (the requests of FastAPI's
// tests/test_tutorial/test_extra_models plus edge cases) and compares status,
// headers, body and /openapi.json with what the real FastAPI answered.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "extra-models", tutorials, blocked)
}
