package main

import (
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
)

// TestGolden replays compat/cases/path-operation-advanced-configuration/* (the requests of
// FastAPI's tests/test_tutorial/test_path_operation_advanced_configurations plus edge
// cases) and compares status, headers, body and /openapi.json with what the real FastAPI
// answered.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "path-operation-advanced-configuration", tutorials, nil)
}
