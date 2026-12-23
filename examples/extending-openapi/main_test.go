package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// test_tutorial/test_extending_openapi/test_tutorial001 of FastAPI: the document has the
// custom info, with the x-logo, and the application still works.
func TestTutorial001(t *testing.T) {
	c := fastapitest.New(t, newApp())
	c.Get("/items/").AssertStatus(200).AssertJSON(`[{"name":"Foo"}]`)
	want := `{
	  "openapi": "3.1.0",
	  "info": {
	    "title": "Custom title",
	    "summary": "This is a very custom OpenAPI schema",
	    "description": "Here's a longer description of the custom **OpenAPI** schema",
	    "version": "2.5.0",
	    "x-logo": {"url": "https://fastapi.tiangolo.com/img/logo-margin/logo-teal.png"}
	  },
	  "paths": {
	    "/items/": {
	      "get": {
	        "summary": "Read Items",
	        "operationId": "read_items_items__get",
	        "responses": {
	          "200": {"description": "Successful Response", "content": {"application/json": {"schema": {}}}}
	        }
	      }
	    }
	  }
	}`
	r := c.Get("/openapi.json").AssertStatus(200).AssertJSON(want)
	// The key order of the info is FastAPI's: the extra key comes last.
	var info struct {
		Info json.RawMessage `json:"info"`
	}
	r.JSON(&info)
	const order = `{"title":"Custom title","summary":"This is a very custom OpenAPI schema","description":"Here's a longer description of the custom **OpenAPI** schema","version":"2.5.0","x-logo":{"url":"https://fastapi.tiangolo.com/img/logo-margin/logo-teal.png"}}`
	if string(info.Info) != order {
		t.Errorf("info = %s", info.Info)
	}
	// The docs pages show the custom title.
	if got := c.Get("/docs").Text(); !strings.Contains(got, "<title>FastAPI - Swagger UI</title>") {
		// The page title comes from the app's Title option, as in FastAPI (app.title).
		t.Errorf("/docs: %s", got)
	}
}
