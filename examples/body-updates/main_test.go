package main

import (
	"encoding/json"
	"sync"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// TestGolden replays compat/cases/body-updates/{001,002} (the two tutorial files
// from docs_src) against the real FastAPI's answers: status, headers, body and
// /openapi.json.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "body-updates", tutorials, nil)
}

func send(t *testing.T, c *fastapitest.Client, method, target, body string) (int, map[string]any) {
	t.Helper()
	var r *fastapitest.Response
	switch method {
	case "GET":
		r = c.Get(target)
	case "PUT":
		r = c.Put(target, fastapitest.Body([]byte(body), "application/json"))
	default:
		r = c.Patch(target, fastapitest.Body([]byte(body), "application/json"))
	}
	var got map[string]any
	r.JSON(&got)
	return r.StatusCode, got
}

func client(t *testing.T, name string) *fastapitest.Client {
	t.Helper()
	return fastapitest.New(t, tutorials[name]())
}

func check(t *testing.T, code int, got map[string]any, wantCode int, want string) {
	t.Helper()
	var w map[string]any
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatal(err)
	}
	g, _ := json.Marshal(got)
	wb, _ := json.Marshal(w)
	if code != wantCode || string(g) != string(wb) {
		t.Errorf("got %d %s\nwant %d %s", code, g, wantCode, wb)
	}
}

// test_tutorial/test_body_updates/test_tutorial001.py of FastAPI.
func TestTutorial001(t *testing.T) {
	t.Parallel()
	c := client(t, "001")
	code, got := send(t, c, "GET", "/items/baz", "")
	check(t, code, got, 200, `{"name":"Baz","description":null,"price":50.2,"tax":10.5,"tags":[]}`)

	code, got = send(t, c, "PUT", "/items/bar", `{"name":"Barz","price":3,"description":null}`)
	check(t, code, got, 200, `{"name":"Barz","description":null,"price":3,"tax":10.5,"tags":[]}`)

	// the stored item is the replaced one
	code, got = send(t, c, "GET", "/items/bar", "")
	check(t, code, got, 200, `{"name":"Barz","description":null,"price":3,"tax":10.5,"tags":[]}`)

	// the stored items that were declared without a tax or tags have the defaults
	code, got = send(t, c, "GET", "/items/foo", "")
	check(t, code, got, 200, `{"name":"Foo","description":null,"price":50.2,"tax":10.5,"tags":[]}`)
}

// test_tutorial/test_body_updates/test_tutorial002.py of FastAPI.
func TestTutorial002(t *testing.T) {
	t.Parallel()
	c := client(t, "002")
	code, got := send(t, c, "GET", "/items/baz", "")
	check(t, code, got, 200, `{"name":"Baz","description":null,"price":50.2,"tax":10.5,"tags":[]}`)

	code, got = send(t, c, "PATCH", "/items/foo", `{"name":"Fooz","description":"Item description","price":3,"tax":10.5,"tags":["tag1","tag2"]}`)
	check(t, code, got, 200, `{"name":"Fooz","description":"Item description","price":3,"tax":10.5,"tags":["tag1","tag2"]}`)

	// only the name is sent: tax and tags keep the stored values, not the defaults
	code, got = send(t, c, "PATCH", "/items/bar", `{"name":"Barz"}`)
	check(t, code, got, 200, `{"name":"Barz","description":"The bartenders","price":62,"tax":20.2,"tags":[]}`)

	// the patch is stored
	code, got = send(t, c, "GET", "/items/bar", "")
	check(t, code, got, 200, `{"name":"Barz","description":"The bartenders","price":62,"tax":20.2,"tags":[]}`)
}

// A key that is present with null is a change (to null); a missing key is not.
func TestPatchNullIsNotUnset(t *testing.T) {
	t.Parallel()
	c := client(t, "002")
	code, got := send(t, c, "PATCH", "/items/bar", `{"description":null,"price":null}`)
	check(t, code, got, 200, `{"name":"Bar","description":null,"price":null,"tax":20.2,"tags":[]}`)

	// an empty body changes nothing
	code, got = send(t, c, "PATCH", "/items/baz", `{}`)
	check(t, code, got, 200, `{"name":"Baz","description":null,"price":50.2,"tax":10.5,"tags":[]}`)

	// an empty list is a value: it replaces the stored tags
	code, _ = send(t, c, "PATCH", "/items/bar", `{"tags":["x"]}`)
	if code != 200 {
		t.Fatal(code)
	}
	code, got = send(t, c, "PATCH", "/items/bar", `{"tags":[]}`)
	check(t, code, got, 200, `{"name":"Bar","description":null,"price":null,"tax":20.2,"tags":[]}`)
}

func TestPatchValidation(t *testing.T) {
	t.Parallel()
	c := client(t, "002")
	// tax: float = 10.5 does not accept null, name: str | None does
	code, got := send(t, c, "PATCH", "/items/bar", `{"tax":null,"price":"abc","name":5}`)
	if code != 422 {
		t.Fatalf("status %d", code)
	}
	want := `{"detail":[` +
		`{"type":"string_type","loc":["body","name"],"msg":"Input should be a valid string","input":5},` +
		`{"type":"float_parsing","loc":["body","price"],"msg":"Input should be a valid number, unable to parse string as a number","input":"abc"},` +
		`{"type":"float_type","loc":["body","tax"],"msg":"Input should be a valid number","input":null}]}`
	g, _ := json.Marshal(got)
	var w any
	_ = json.Unmarshal([]byte(want), &w)
	wb, _ := json.Marshal(w)
	if string(g) != string(wb) {
		t.Errorf("got  %s\nwant %s", g, wb)
	}
	// a failed patch changes nothing
	code, got = send(t, c, "GET", "/items/bar", "")
	check(t, code, got, 200, `{"name":"Bar","description":"The bartenders","price":62,"tax":20.2,"tags":[]}`)

	// Python: KeyError, which TestClient(raise_server_exceptions=False) shows as a 500.
	quiet := fastapitest.New(t, tutorials["002"](), fastapitest.RaiseServerExceptions(false))
	if r := quiet.Patch("/items/nope", fastapitest.Body([]byte(`{}`), "application/json")); r.StatusCode != 500 {
		t.Errorf("unknown item: %d", r.StatusCode)
	}
}

func TestConcurrentPatches(t *testing.T) {
	t.Parallel()
	c := client(t, "002")
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			body := `{"name":"n"}`
			if i%2 == 0 {
				body = `{"price":1}`
			}
			if code, _ := send(t, c, "PATCH", "/items/foo", body); code != 200 {
				t.Errorf("status %d", code)
			}
		})
	}
	wg.Wait()
	code, got := send(t, c, "GET", "/items/foo", "")
	check(t, code, got, 200, `{"name":"n","description":null,"price":1,"tax":10.5,"tags":[]}`)
}

// The OpenAPI of both tutorials is the snapshot of FastAPI's tests: tax and tags
// have a default and are not nullable, the others are anyOf [T, null].
func TestOpenAPI(t *testing.T) {
	t.Parallel()
	var item map[string]any
	if err := json.Unmarshal([]byte(`{
		"type": "object", "title": "Item",
		"properties": {
			"name": {"anyOf": [{"type": "string"}, {"type": "null"}], "title": "Name"},
			"description": {"anyOf": [{"type": "string"}, {"type": "null"}], "title": "Description"},
			"price": {"anyOf": [{"type": "number"}, {"type": "null"}], "title": "Price"},
			"tax": {"title": "Tax", "type": "number", "default": 10.5},
			"tags": {"title": "Tags", "type": "array", "items": {"type": "string"}, "default": []}
		}}`), &item); err != nil {
		t.Fatal(err)
	}
	for name, methods := range map[string][]string{"001": {"get", "put"}, "002": {"get", "patch"}} {
		var doc struct {
			Paths      map[string]map[string]map[string]any `json:"paths"`
			Components struct {
				Schemas map[string]any `json:"schemas"`
			} `json:"components"`
		}
		client(t, name).Get("/openapi.json").JSON(&doc)
		g, _ := json.Marshal(doc.Components.Schemas["Item"])
		w, _ := json.Marshal(item)
		if string(g) != string(w) {
			t.Errorf("%s: Item = %s\nwant %s", name, g, w)
		}
		ops := doc.Paths["/items/{item_id}"]
		if len(ops) != 2 {
			t.Errorf("%s: operations = %v", name, ops)
		}
		for _, m := range methods {
			if ops[m] == nil {
				t.Errorf("%s: no %s operation", name, m)
			}
		}
		if m := methods[1]; ops[m]["requestBody"] == nil {
			t.Errorf("%s: %s has no request body", name, m)
		}
		id := map[string]string{"get": "read_item_items__item_id__get", "put": "update_item_items__item_id__put",
			"patch": "update_item_items__item_id__patch"}
		for _, m := range methods {
			if ops[m]["operationId"] != id[m] {
				t.Errorf("%s: %s operationId = %v", name, m, ops[m]["operationId"])
			}
		}
	}
}
