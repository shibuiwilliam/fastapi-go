package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// test_tutorial/test_custom_docs_ui/test_tutorial001 of FastAPI.
func TestTutorial001(t *testing.T) {
	c := fastapitest.New(t, tutorial001())
	c.Get("/docs").AssertStatus(200)
	for _, want := range []string{"https://unpkg.com/swagger-ui-dist@5/swagger-ui-bundle.js", "https://unpkg.com/swagger-ui-dist@5/swagger-ui.css"} {
		if !strings.Contains(c.Get("/docs").Text(), want) {
			t.Errorf("/docs lacks %q", want)
		}
	}
	if r := c.Get("/docs/oauth2-redirect").AssertStatus(200); !strings.Contains(r.Text(), "window.opener.swaggerUIRedirectOauth2") {
		t.Errorf("oauth2-redirect: %s", r.Text())
	}
	if r := c.Get("/redoc").AssertStatus(200); !strings.Contains(r.Text(), "https://unpkg.com/redoc@2/bundles/redoc.standalone.js") {
		t.Errorf("redoc: %s", r.Text())
	}
	var doc struct {
		Paths map[string]any `json:"paths"`
	}
	c.Get("/openapi.json").AssertStatus(200).JSON(&doc)
	if _, ok := doc.Paths["/users/{username}"]; !ok || len(doc.Paths) != 1 {
		t.Errorf("the docs pages are in the schema: %v", doc.Paths)
	}
	c.Get("/users/john").AssertStatus(200).AssertJSON(`{"message":"Hello john"}`)
}

// test_tutorial/test_custom_docs_ui/test_tutorial002: the assets come from /static.
func TestTutorial002(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "swagger-ui.css"), []byte("body{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := fastapitest.New(t, tutorial002(dir))
	if r := c.Get("/docs").AssertStatus(200); !strings.Contains(r.Text(), `src="/static/swagger-ui-bundle.js"`) || !strings.Contains(r.Text(), `href="/static/swagger-ui.css"`) {
		t.Errorf("docs: %s", r.Text())
	}
	if r := c.Get("/redoc").AssertStatus(200); !strings.Contains(r.Text(), `src="/static/redoc.standalone.js"`) {
		t.Errorf("redoc: %s", r.Text())
	}
	c.Get("/static/swagger-ui.css").AssertStatus(200).AssertText("body{}")
	c.Get("/static/missing.js").AssertStatus(404)
	c.Get("/users/john").AssertStatus(200).AssertJSON(`{"message":"Hello john"}`)
}

func TestSelectTutorial(t *testing.T) {
	if name, rest := selectTutorial([]string{"--tutorial=002", "--port", "1"}); name != "002" || len(rest) != 2 {
		t.Errorf("%q %v", name, rest)
	}
}
