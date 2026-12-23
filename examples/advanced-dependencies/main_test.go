package main

import (
	"net/http"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/compat/golden"
)

// TestGolden replays compat/cases/dependencies-advanced/* and compares status, headers,
// body and /openapi.json with what the real FastAPI answered: 011 with the requests of
// FastAPI's tests/test_tutorial/test_dependencies/test_tutorial011.py plus edge cases, and
// 013 and 014 (dependencies with yield and StreamingResponse) with the order of the events
// around the response.
func TestGolden(t *testing.T) {
	t.Parallel()
	ports := map[string]func() http.Handler{}
	for v, mk := range tutorials {
		ports[v] = func() http.Handler { return mk() }
	}
	logged := func(mk func() (*fastapi.App, *Tracer)) func() http.Handler {
		return func() http.Handler {
			a, tr := mk()
			return golden.WithSendLog(a, tr, "/log")
		}
	}
	ports["013"], ports["014"] = logged(tutorial013), logged(tutorial014)
	golden.RunPage(t, "../../compat", "dependencies-advanced", ports, nil)
}
