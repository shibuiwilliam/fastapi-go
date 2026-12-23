package main

import (
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// TestGolden replays compat/cases/additional-status-codes/* (the requests of
// FastAPI's tests/test_tutorial/test_additional_status_codes plus edge cases) and
// compares status, headers, body and /openapi.json with what the real FastAPI answered.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "additional-status-codes", tutorials, nil)
}

// The OpenAPI document does not know the 201: it comes from a returned response.
func TestUpsert(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, tutorial001())
	if r := c.Put("/items/foo", fastapitest.JSON(map[string]any{"name": "Wrestlers", "size": 20})); r.StatusCode != 200 {
		t.Fatalf("existing item: %d %s", r.StatusCode, r.Text())
	}
	r := c.Put("/items/baz", fastapitest.JSON(map[string]any{"name": "Thanks for all the fish", "size": 42}))
	if r.StatusCode != 201 || r.Text() != `{"name":"Thanks for all the fish","size":42}` {
		t.Fatalf("new item: %d %s", r.StatusCode, r.Text())
	}
}
