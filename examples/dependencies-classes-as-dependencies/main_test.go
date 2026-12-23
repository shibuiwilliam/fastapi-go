package main

import (
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
)

// TestGolden replays compat/cases/dependencies-classes-as-dependencies/* (the requests of
// FastAPI's tests/test_tutorial/test_dependencies/test_tutorial002_tutorial003_tutorial004.py
// plus edge cases) and compares status, headers, body and /openapi.json with what the
// real FastAPI answered.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "dependencies-classes-as-dependencies", tutorials, nil)
}
