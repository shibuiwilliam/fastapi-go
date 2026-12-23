package main

import (
	"net/http"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/compat/golden"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// TestCORS is test_tutorial/test_cors/test_tutorial001.py.
func TestCORS(t *testing.T) {
	c := fastapitest.New(t, newApp())

	// Test pre-flight response
	c.Options("/",
		fastapitest.Header("Origin", "https://localhost.tiangolo.com"),
		fastapitest.Header("Access-Control-Request-Method", "GET"),
		fastapitest.Header("Access-Control-Request-Headers", "X-Example")).
		AssertStatus(http.StatusOK).
		AssertText("OK").
		AssertHeader("Access-Control-Allow-Origin", "https://localhost.tiangolo.com").
		AssertHeader("Access-Control-Allow-Headers", "X-Example")

	// Test standard response
	c.Get("/", fastapitest.Header("Origin", "https://localhost.tiangolo.com")).
		AssertStatus(http.StatusOK).
		AssertJSON(`{"message":"Hello World"}`).
		AssertHeader("Access-Control-Allow-Origin", "https://localhost.tiangolo.com")

	// Test non-CORS response
	r := c.Get("/").AssertStatus(http.StatusOK).AssertJSON(`{"message":"Hello World"}`)
	if v := r.Header.Get("Access-Control-Allow-Origin"); v != "" {
		t.Fatalf("Access-Control-Allow-Origin = %q on a request without Origin", v)
	}
}

// An origin that is not in the list gets the answer but no permission: the browser, not the
// server, refuses to hand it to the script. A preflight request from it is a 400.
func TestOtherOrigin(t *testing.T) {
	c := fastapitest.New(t, newApp())
	r := c.Get("/", fastapitest.Header("Origin", "https://evil.example")).AssertStatus(http.StatusOK)
	if v := r.Header.Get("Access-Control-Allow-Origin"); v != "" {
		t.Fatalf("Access-Control-Allow-Origin = %q for an origin that is not allowed", v)
	}
	c.Options("/",
		fastapitest.Header("Origin", "https://evil.example"),
		fastapitest.Header("Access-Control-Request-Method", "GET")).
		AssertStatus(http.StatusBadRequest).
		AssertText("Disallowed CORS origin")
}

// The answer to an error carries the headers too, which is what lets the script read it.
func TestErrorsHaveHeaders(t *testing.T) {
	c := fastapitest.New(t, newApp())
	c.Get("/nope", fastapitest.Header("Origin", "http://localhost:8080")).
		AssertStatus(http.StatusNotFound).
		AssertHeader("Access-Control-Allow-Origin", "http://localhost:8080").
		AssertHeader("Access-Control-Allow-Credentials", "true")
}

// TestGolden replays compat/cases/cors/001 (docs_src/cors/tutorial001.py) against the
// real FastAPI's answers: simple and preflight requests, allowed and disallowed origins.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "cors", map[string]func() *fastapi.App{"001": newApp}, nil)
}
