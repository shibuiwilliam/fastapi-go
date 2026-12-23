package main

import (
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
)

// TestGolden replays compat/cases/response-directly/* (the requests of
// FastAPI's tests/test_tutorial/test_response_directly plus edge cases) and compares
// status, headers, body and /openapi.json with what the real FastAPI answered.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "response-directly", tutorials, nil)
}
