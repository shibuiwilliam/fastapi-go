package main

import (
	"net/http"
	"strings"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/compat/golden"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// The tests of FastAPI's docs_src/sub_applications/tutorial001
// (tests/test_tutorial/test_sub_applications/test_tutorial001.py), plus the docs
// pages the tutorial text describes: each app has its own docs, which point at its
// own openapi.json under the mount path.

func TestMain_(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newApp())
	c.Get("/app").AssertStatus(http.StatusOK).AssertJSON(`{"message":"Hello World from main app"}`)
}

func TestSub(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newApp())
	c.Get("/subapi/sub").AssertStatus(http.StatusOK).AssertJSON(`{"message":"Hello World from sub API"}`)
}

func op(summary, id string) map[string]any {
	return map[string]any{"get": map[string]any{
		"summary":     summary,
		"operationId": id,
		"responses": map[string]any{"200": map[string]any{
			"description": "Successful Response",
			"content":     map[string]any{"application/json": map[string]any{"schema": map[string]any{}}},
		}},
	}}
}

func TestOpenAPISchemaMain(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newApp())
	c.Get("/openapi.json").AssertStatus(http.StatusOK).AssertJSON(map[string]any{
		"openapi": "3.1.0",
		"info":    map[string]any{"title": "FastAPI", "version": "0.1.0"},
		"paths":   map[string]any{"/app": op("Read Main", "read_main_app_get")},
	})
}

func TestOpenAPISchemaSub(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newApp())
	c.Get("/subapi/openapi.json").AssertStatus(http.StatusOK).AssertJSON(map[string]any{
		"openapi": "3.1.0",
		"info":    map[string]any{"title": "FastAPI", "version": "0.1.0"},
		"paths":   map[string]any{"/sub": op("Read Sub", "read_sub_sub_get")},
		// The root path of the sub-application is the mount path: it is added to
		// the servers of its document.
		"servers": []any{map[string]any{"url": "/subapi"}},
	})
}

func TestDocsPointToOwnOpenAPI(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newApp())
	main := c.Get("/docs").AssertStatus(http.StatusOK).Text()
	if !strings.Contains(main, "url: '/openapi.json'") {
		t.Errorf("/docs does not use /openapi.json:\n%s", main)
	}
	sub := c.Get("/subapi/docs").AssertStatus(http.StatusOK).Text()
	if !strings.Contains(sub, "url: '/subapi/openapi.json'") {
		t.Errorf("/subapi/docs does not use /subapi/openapi.json:\n%s", sub)
	}
	redoc := c.Get("/subapi/redoc").AssertStatus(http.StatusOK).Text()
	if !strings.Contains(redoc, `spec-url="/subapi/openapi.json"`) {
		t.Errorf("/subapi/redoc does not use /subapi/openapi.json:\n%s", redoc)
	}
}

func TestSubDocsAreNotTheMainApps(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newApp())
	// /app is not in the sub-application and /sub is not in the main one.
	c.Get("/subapi/app").AssertStatus(http.StatusNotFound)
	c.Get("/sub").AssertStatus(http.StatusNotFound)
}

// TestGolden replays compat/cases/sub-applications/001 against the real FastAPI's
// answers, the sub application's /openapi.json, docs and redirects included.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "sub-applications", map[string]func() *fastapi.App{"001": newApp}, nil)
}
