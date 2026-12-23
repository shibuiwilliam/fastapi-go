package main

import (
	"net/http"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// TestRoot is test_tutorial/test_first_steps of FastAPI: GET / answers 200 with
// {"message": "Hello World"}.
func TestRoot(t *testing.T) {
	r := fastapitest.New(t, newApp()).Get("/").
		AssertStatus(http.StatusOK).
		AssertHeader("Content-Type", "application/json").
		AssertJSON(`{"message":"Hello World"}`)
	if r.Text() != `{"message":"Hello World"}` {
		t.Fatalf("body = %q", r.Text())
	}
}

func TestMethodNotAllowed(t *testing.T) {
	fastapitest.New(t, newApp()).Post("/").
		AssertStatus(http.StatusMethodNotAllowed).
		AssertHeader("Allow", "GET")
}
