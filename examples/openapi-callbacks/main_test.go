package main

import (
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// TestGolden replays compat/cases/openapi-callbacks/* (the requests of FastAPI's
// tests/test_tutorial/test_openapi_callbacks plus edge cases) and compares status,
// headers, body and /openapi.json with what the real FastAPI answered.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "openapi-callbacks", tutorials, nil)
}

// TestCallbackIsNotServed: the callback route is documentation. Neither its expression
// nor a path made of it is a route of the app.
func TestCallbackIsNotServed(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, tutorial001())
	for _, path := range []string{"/invoices/fooinvoice", "/{$callback_url}/invoices/{$request.body.id}"} {
		c.Post(path, fastapitest.JSON(map[string]any{"description": "Payment", "paid": true})).
			AssertStatus(404)
	}
}
