package main

import (
	"net/http"
	"strconv"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/compat/golden"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// TestResponseHeaders is test_tutorial/test_middleware/test_tutorial001.py: the response
// has an X-Process-Time header, a number of seconds.
func TestResponseHeaders(t *testing.T) {
	r := fastapitest.New(t, newApp()).Get("/openapi.json").AssertStatus(http.StatusOK)
	v := r.Header.Get("X-Process-Time")
	if v == "" {
		t.Fatalf("no X-Process-Time header in %v", r.Header)
	}
	if _, err := strconv.ParseFloat(v, 64); err != nil {
		t.Fatalf("X-Process-Time = %q is not a number", v)
	}
}

// TestOpenAPISchema is test_openapi_schema of the same file: an app without routes.
func TestOpenAPISchema(t *testing.T) {
	fastapitest.New(t, newApp()).Get("/openapi.json").
		AssertStatus(http.StatusOK).
		AssertJSON(`{"openapi":"3.1.0","info":{"title":"FastAPI","version":"0.1.0"},"paths":{}}`)
}

// The middleware sees the responses of the application that it does not produce itself,
// a 404 as well.
func TestHeaderOnEveryResponse(t *testing.T) {
	r := fastapitest.New(t, newApp()).Get("/missing").AssertStatus(http.StatusNotFound)
	if r.Header.Get("X-Process-Time") == "" {
		t.Fatalf("no X-Process-Time header on a 404: %v", r.Header)
	}
}

// TestExecutionOrder is "Multiple middleware execution order": the middleware added last
// runs first.
func TestExecutionOrder(t *testing.T) {
	var log []string
	fastapitest.New(t, orderApp(&log)).Get("/").AssertStatus(http.StatusOK)
	want := []string{"B request", "A request", "endpoint", "A response", "B response"}
	if len(log) != len(want) {
		t.Fatalf("log = %v, want %v", log, want)
	}
	for i := range want {
		if log[i] != want[i] {
			t.Fatalf("log = %v, want %v", log, want)
		}
	}
}

// TestGolden replays compat/cases/middleware/001 (docs_src/middleware/tutorial001.py)
// against the real FastAPI's answers. The value of X-Process-Time changes from run to
// run; the scenario compares that the header is there.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "middleware", map[string]func() *fastapi.App{"001": newApp}, nil)
}
