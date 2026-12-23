package main

import (
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
)

// TestGolden replays compat/cases/response-change-status-code/* (the requests
// of FastAPI's tests/test_tutorial/test_response_change_status_code plus edge cases) and
// compares status, headers, body and /openapi.json with what the real FastAPI answered.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "response-change-status-code", tutorials, nil)
}
