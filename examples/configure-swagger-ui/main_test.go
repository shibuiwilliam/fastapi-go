package main

import (
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// defaults are the assertions "default configs should be preserved" of the three tests.
var defaults = []string{
	`"dom_id": "#swagger-ui"`, "presets: [", "SwaggerUIBundle.presets.apis,", "SwaggerUIBundle.SwaggerUIStandalonePreset",
	`"layout": "BaseLayout",`, `"showExtensions": true,`, `"showCommonExtensions": true,`,
}

func checkDocs(t *testing.T, tutorial string, want, notWant []string) {
	t.Helper()
	c := fastapitest.New(t, tutorials[tutorial]())
	resp := c.Get("/docs").AssertStatus(200)
	for _, w := range append(defaults, want...) {
		if !strings.Contains(resp.Text(), w) {
			t.Errorf("/docs lacks %q:\n%s", w, resp.Text())
		}
	}
	for _, w := range notWant {
		if strings.Contains(resp.Text(), w) {
			t.Errorf("/docs has %q:\n%s", w, resp.Text())
		}
	}
	c.Get("/users/foo").AssertStatus(200).AssertJSON(`{"message":"Hello foo"}`)
}

// test_tutorial/test_configure_swagger_ui/test_tutorial001 of FastAPI.
func TestTutorial001(t *testing.T) {
	checkDocs(t, "001", []string{`"syntaxHighlight": false`, `"deepLinking": true,`}, nil)
}

// test_tutorial002: "parameters with middle dots should be included in a JSON compatible way".
func TestTutorial002(t *testing.T) {
	checkDocs(t, "002", []string{`"syntaxHighlight": {"theme": "obsidian"}`, `"deepLinking": true,`}, []string{`"syntaxHighlight": false`})
}

// test_tutorial003: a default can be overridden.
func TestTutorial003(t *testing.T) {
	checkDocs(t, "003", []string{`"deepLinking": false,`}, []string{`"deepLinking": true,`})
}

func TestSelectTutorial(t *testing.T) {
	name, rest := selectTutorial([]string{"--tutorial", "003", "--port", "1"})
	if name != "003" || len(rest) != 2 {
		t.Errorf("%q %v", name, rest)
	}
	if name, _ := selectTutorial(nil); name != "001" {
		t.Errorf("default %q", name)
	}
}
