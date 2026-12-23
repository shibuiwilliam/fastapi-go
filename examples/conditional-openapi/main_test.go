package main

import (
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
	"github.com/shibuiwilliam/fastapi-go/settings"
)

// test_tutorial/test_conditional_openapi/test_tutorial001 of FastAPI, with the setting
// from the environment as pydantic-settings reads it.
func load(t *testing.T, env map[string]string) Settings {
	t.Helper()
	s, err := settings.Load[Settings](settings.Environ(env))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestDefaultServesTheDocs(t *testing.T) {
	s := load(t, nil)
	if s.OpenAPIURL != "/openapi.json" {
		t.Fatalf("default %q", s.OpenAPIURL)
	}
	c := fastapitest.New(t, newApp(s))
	c.Get("/").AssertStatus(200).AssertJSON(`{"message":"Hello World"}`)
	c.Get("/openapi.json").AssertStatus(200)
	c.Get("/docs").AssertStatus(200)
	c.Get("/redoc").AssertStatus(200)
}

// OPENAPI_URL= turns the document and the docs pages off.
func TestEmptyURLDisablesTheDocs(t *testing.T) {
	s := load(t, map[string]string{"OPENAPI_URL": ""})
	if s.OpenAPIURL != "" {
		t.Fatalf("OpenAPIURL = %q", s.OpenAPIURL)
	}
	c := fastapitest.New(t, newApp(s))
	c.Get("/").AssertStatus(200).AssertJSON(`{"message":"Hello World"}`)
	for _, p := range []string{"/openapi.json", "/docs", "/redoc", "/docs/oauth2-redirect"} {
		c.Get(p).AssertStatus(404).AssertJSON(`{"detail":"Not Found"}`)
	}
}

func TestOtherURL(t *testing.T) {
	c := fastapitest.New(t, newApp(load(t, map[string]string{"OPENAPI_URL": "/api/openapi.json"})))
	c.Get("/api/openapi.json").AssertStatus(200)
	c.Get("/openapi.json").AssertStatus(404)
	// The docs follow the document's URL.
	if body := c.Get("/docs").AssertStatus(200).Text(); !strings.Contains(body, "url: '/api/openapi.json'") {
		t.Errorf("docs: %s", body)
	}
}
