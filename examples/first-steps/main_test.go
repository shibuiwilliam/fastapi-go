package main

import (
	"net/http"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// TestGolden replays compat/cases/first-steps/* against the real FastAPI's
// answers (status, headers, body and /openapi.json).
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "first-steps", tutorials, nil)
}

// TestRoot is test_tutorial/test_first_steps of FastAPI: GET / answers 200 with
// {"message": "Hello World"}.
func TestRoot(t *testing.T) {
	t.Parallel()
	r := fastapitest.New(t, newApp()).Get("/").
		AssertStatus(http.StatusOK).
		AssertHeader("Content-Type", "application/json").
		AssertJSON(`{"message":"Hello World"}`)
	if r.Text() != `{"message":"Hello World"}` {
		t.Fatalf("body = %q", r.Text())
	}
}

func TestMethodNotAllowed(t *testing.T) {
	t.Parallel()
	fastapitest.New(t, newApp()).Post("/").
		AssertStatus(http.StatusMethodNotAllowed).
		AssertHeader("Allow", "GET")
}
