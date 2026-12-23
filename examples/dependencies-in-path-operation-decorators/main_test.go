package main

import (
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
)

// TestGolden replays compat/cases/dependencies-in-path-operation-decorators/* (the
// requests of FastAPI's tests/test_tutorial/test_dependencies/test_tutorial006.py plus
// the order in which the two dependencies run and fail) and compares status, headers,
// body and /openapi.json with what the real FastAPI answered.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "dependencies-in-path-operation-decorators", tutorials, nil)
}
