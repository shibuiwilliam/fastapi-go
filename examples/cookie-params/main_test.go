package main

import (
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
)

// TestGolden replays compat/cases/cookie-params/* (the requests of FastAPI's
// tests/test_tutorial/test_cookie_params plus edge cases) and compares status,
// headers, body and /openapi.json with what the real FastAPI answered.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "cookie-params", tutorials, nil)
}
