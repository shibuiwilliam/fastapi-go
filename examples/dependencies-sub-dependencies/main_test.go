package main

import (
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
)

// TestGolden replays compat/cases/dependencies-sub-dependencies/* (the requests of
// FastAPI's tests/test_tutorial/test_dependencies/test_tutorial005.py plus edge cases, and
// the order of the errors of sub-dependencies with parameters from every source) and compares status, headers, body and /openapi.json with what the real FastAPI
// answered.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "dependencies-sub-dependencies", tutorials, nil)
}
