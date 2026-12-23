package main

import (
	"testing"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

func TestRoot(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newApp())
	c.Get("/").AssertStatus(200).AssertJSON(`{"Hello": "World"}`)
}

func TestItemWithAndWithoutQuery(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newApp())
	c.Get("/items/5?q=somequery").AssertStatus(200).AssertJSON(`{"item_id": 5, "q": "somequery"}`)
	// q is null, and present as null, when the client sends none (a *string).
	r := c.Get("/items/5").AssertStatus(200)
	r.AssertJSON(`{"item_id": 5, "q": null}`)
	r.AssertText(`{"item_id":5,"q":null}`)
}

// The path parameter is an int: anything else is the 422 that FastAPI answers.
func TestItemIDMustBeAnInteger(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newApp())
	c.Get("/items/foo").AssertStatus(422).AssertJSON(`{"detail":[{"type":"int_parsing","loc":["path","item_id"],"msg":"Input should be a valid integer, unable to parse string as an integer","input":"foo"}]}`)
}

// The interactive documentation and the OpenAPI document come from the types.
func TestDocsAndOpenAPI(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newApp())
	c.Get("/docs").AssertStatus(200)
	c.Get("/redoc").AssertStatus(200)
	var doc struct {
		OpenAPI string `json:"openapi"`
		Paths   map[string]map[string]struct {
			OperationID string `json:"operationId"`
		} `json:"paths"`
	}
	c.Get("/openapi.json").AssertStatus(200).JSON(&doc)
	if doc.OpenAPI != "3.1.0" {
		t.Errorf("openapi = %q, want 3.1.0", doc.OpenAPI)
	}
	// The operation ids come from the handler names (readRoot is read_root).
	for path, wantID := range map[string]string{"/": "read_root__get", "/items/{item_id}": "read_item_items__item_id__get"} {
		if got := doc.Paths[path]["get"].OperationID; got != wantID {
			t.Errorf("operationId of GET %s = %q, want %q", path, got, wantID)
		}
	}
}
