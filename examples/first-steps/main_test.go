package main

import (
	"net/http"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

func TestRoot(t *testing.T) {
	t.Skip("P0-05 API stub: compile-only until fastapi and fastapitest are implemented")

	c := fastapitest.New(t, newApp())
	c.Get("/").
		AssertStatus(http.StatusOK).
		AssertJSON(`{"message":"Hello World"}`)
}
