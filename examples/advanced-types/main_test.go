package main

import (
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/compat/golden"
)

// TestGolden replays compat/cases/advanced-types/001: the answers of the real FastAPI
// (and its OpenAPI document) for the Python app that declares the same models.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "advanced-types", map[string]func() *fastapi.App{"001": newApp}, nil)
}
