package main

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/compat/golden"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// TestGolden replays compat/cases/separate-openapi-schemas/{001,002} (the two tutorial
// files from docs_src) against the real FastAPI's answers: status, headers, body and
// /openapi.json.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "separate-openapi-schemas", tutorials, nil)
}

// TestRoutes is test_tutorial/test_separate_openapi_schemas of FastAPI: both tutorials
// answer alike.
func TestRoutes(t *testing.T) {
	t.Parallel()
	for name, mk := range tutorials {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := fastapitest.New(t, mk())
			c.Post("/items/", fastapitest.JSON(map[string]any{"name": "Foo"})).
				AssertStatus(http.StatusOK).
				AssertJSON(`{"name":"Foo","description":null}`)
			c.Get("/items/").
				AssertStatus(http.StatusOK).
				AssertJSON(`[{"name":"Portal Gun","description":"Device to travel through the multi-rick-verse"},{"name":"Plumbus","description":null}]`)
		})
	}
}

func schemaNames(t *testing.T, doc []byte) []string {
	t.Helper()
	var d struct {
		Components struct {
			Schemas map[string]struct {
				Required []string `json:"required"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(doc, &d); err != nil {
		t.Fatal(err)
	}
	var names []string
	for n := range d.Components.Schemas {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

// TestItemIsDocumentedOnce: Item has defaults but its input and output schemas are the
// same, so there is no Item-Input and no Item-Output, with the option on or off.
func TestItemIsDocumentedOnce(t *testing.T) {
	t.Parallel()
	for name, mk := range tutorials {
		doc, err := mk().OpenAPIJSON()
		if err != nil {
			t.Fatal(name, err)
		}
		want := []string{"HTTPValidationError", "Item", "ValidationError"}
		if got := schemaNames(t, doc); !slices.Equal(got, want) {
			t.Errorf("tutorial %s: schemas %v, want %v", name, got, want)
		}
	}
}

// TestSplitItem: a model whose output schema differs (here: every member required) has
// two schemas with the option on, and the input one with it off.
func TestSplitItem(t *testing.T) {
	t.Parallel()
	on, err := splitApp().OpenAPIJSON()
	if err != nil {
		t.Fatal(err)
	}
	if got, want := schemaNames(t, on), []string{"HTTPValidationError", "SplitItem-Input", "SplitItem-Output", "ValidationError"}; !slices.Equal(got, want) {
		t.Errorf("separated: schemas %v, want %v", got, want)
	}
	var d struct {
		Components struct {
			Schemas map[string]struct {
				Required []string `json:"required"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(on, &d); err != nil {
		t.Fatal(err)
	}
	if got := d.Components.Schemas["SplitItem-Input"].Required; !slices.Equal(got, []string{"name"}) {
		t.Errorf("SplitItem-Input required = %v, want [name]", got)
	}
	if got := d.Components.Schemas["SplitItem-Output"].Required; !slices.Equal(got, []string{"name", "description"}) {
		t.Errorf("SplitItem-Output required = %v, want [name description]", got)
	}
	off, err := splitApp(fastapi.SeparateInputOutputSchemas(false)).OpenAPIJSON()
	if err != nil {
		t.Fatal(err)
	}
	if got, want := schemaNames(t, off), []string{"HTTPValidationError", "SplitItem", "ValidationError"}; !slices.Equal(got, want) {
		t.Errorf("not separated: schemas %v, want %v", got, want)
	}
}
