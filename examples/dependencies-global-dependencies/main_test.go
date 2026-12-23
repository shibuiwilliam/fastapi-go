package main

import (
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
)

// TestGolden replays compat/cases/dependencies-global-dependencies/* (the requests of
// FastAPI's tests/test_tutorial/test_dependencies/test_tutorial012.py plus the docs
// pages, 404, 405 and redirects, which the global dependencies do not touch) and
// compares status, headers, body and /openapi.json with what the real FastAPI answered.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "dependencies-global-dependencies", tutorials, nil)
}
