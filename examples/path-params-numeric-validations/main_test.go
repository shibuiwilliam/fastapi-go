package main

import (
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
)

// TestGolden replays compat/cases/path-params-numeric-validations/* (the requests of FastAPI's
// tests/test_tutorial/test_path_params_numeric_validations plus edge cases) and compares status,
// headers, body and /openapi.json with what the real FastAPI answered.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "path-params-numeric-validations", tutorials, nil)
}
