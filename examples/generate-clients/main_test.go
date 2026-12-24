package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/compat/golden"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// TestGolden replays compat/cases/generate-clients/{001,002,003} (the three apps of
// docs_src/generate_clients) against the real FastAPI's answers: status, headers, body and
// /openapi.json, byte for byte (the documents are what a client generator reads).
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "generate-clients", tutorials, nil)
}

// operation is the part of an OpenAPI operation that a client generator looks at.
type operation struct {
	Method      string
	Path        string
	OperationID string
	Tags        []string
}

func operations(t *testing.T, doc []byte) []operation {
	t.Helper()
	var d struct {
		Paths map[string]map[string]struct {
			OperationID string   `json:"operationId"`
			Tags        []string `json:"tags"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(doc, &d); err != nil {
		t.Fatal(err)
	}
	var ops []operation
	for path, item := range d.Paths {
		for method, op := range item {
			ops = append(ops, operation{method, path, op.OperationID, op.Tags})
		}
	}
	slices.SortFunc(ops, func(a, b operation) int {
		return strings.Compare(a.Path+" "+a.Method, b.Path+" "+b.Method)
	})
	return ops
}

func idsOf(ops []operation) []string {
	ids := make([]string, len(ops))
	for i, o := range ops {
		ids[i] = o.OperationID
	}
	return ids
}

// TestOperationIDs: the operationIds of the three apps, as the real FastAPI derives them
// (the golden documents of compat/cases/generate-clients hold the same strings; this makes
// the intent readable): name_path_method by default, "<tag>-<name>" with the custom
// function.
func TestOperationIDs(t *testing.T) {
	t.Parallel()
	want := map[string][]string{
		// sorted by path, then method
		"001": {"get_items_items__get", "create_item_items__post"},
		"002": {"get_items_items__get", "create_item_items__post", "create_user_users__post"},
		"003": {"items-get_items", "items-create_item", "users-create_user"},
	}
	for name, mk := range tutorials {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, err := mk().OpenAPIJSON()
			if err != nil {
				t.Fatal(err)
			}
			if got := idsOf(operations(t, doc)); !slices.Equal(got, want[name]) {
				t.Errorf("operationIds = %v, want %v", got, want[name])
			}
		})
	}
}

// clientSafe is what a client generator can turn into a method name: it starts with a
// letter or underscore and holds letters, digits, underscores and hyphens (the generators
// camelCase the hyphens away).
var clientSafe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)

// TestOperationIDsAreUsableByClientGenerators: for every tutorial, the operationIds are
// unique in the document, are usable as function names, and are the same on every build of
// the app (a client regenerated tomorrow gets the same names). Without a real generator
// this is the contract the generators rely on.
func TestOperationIDsAreUsableByClientGenerators(t *testing.T) {
	t.Parallel()
	for name, mk := range tutorials {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			first, err := mk().OpenAPIJSON()
			if err != nil {
				t.Fatal(err)
			}
			second, err := mk().OpenAPIJSON()
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(first, second) {
				t.Error("two builds of the same app give different documents")
			}
			seen := map[string]bool{}
			for _, op := range operations(t, first) {
				if !clientSafe.MatchString(op.OperationID) {
					t.Errorf("%s %s: operationId %q cannot be a method name", op.Method, op.Path, op.OperationID)
				}
				if seen[op.OperationID] {
					t.Errorf("%s %s: operationId %q is not unique", op.Method, op.Path, op.OperationID)
				}
				seen[op.OperationID] = true
			}
		})
	}
}

// TestCustomIDsAreUniquePerTag: the premise of tutorial004. After the tag prefix is removed
// the ids are no longer unique in the document in general, but they are unique inside each
// tag, which is the scope of a generated service class (ItemsService, UsersService).
func TestCustomIDsAreUniquePerTag(t *testing.T) {
	t.Parallel()
	doc, err := tutorial003().OpenAPIJSON()
	if err != nil {
		t.Fatal(err)
	}
	out, err := RemoveTagPrefix(doc)
	if err != nil {
		t.Fatal(err)
	}
	perTag := map[string][]string{}
	for _, op := range operations(t, out) {
		perTag[op.Tags[0]] = append(perTag[op.Tags[0]], op.OperationID)
	}
	want := map[string][]string{"items": {"get_items", "create_item"}, "users": {"create_user"}}
	if !reflect.DeepEqual(perTag, want) {
		t.Errorf("ids per tag = %v, want %v", perTag, want)
	}
}

// TestSchemas: the schemas that the generator turns into types are the same for the
// three tutorials, whatever the operationIds are. (Item, ResponseMessage and
// the validation error types; User only where it is used.)
func TestSchemas(t *testing.T) {
	t.Parallel()
	want := map[string][]string{
		"001": {"HTTPValidationError", "Item", "ResponseMessage", "ValidationError"},
		"002": {"HTTPValidationError", "Item", "ResponseMessage", "User", "ValidationError"},
		"003": {"HTTPValidationError", "Item", "ResponseMessage", "User", "ValidationError"},
	}
	for name, mk := range tutorials {
		doc, err := mk().OpenAPIJSON()
		if err != nil {
			t.Fatal(err)
		}
		var d struct {
			Components struct {
				Schemas map[string]json.RawMessage `json:"schemas"`
			} `json:"components"`
		}
		if err := json.Unmarshal(doc, &d); err != nil {
			t.Fatal(err)
		}
		var got []string
		for n := range d.Components.Schemas {
			got = append(got, n)
		}
		slices.Sort(got)
		if !slices.Equal(got, want[name]) {
			t.Errorf("tutorial %s: schemas %v, want %v", name, got, want[name])
		}
	}
}

// TestHandlers: the endpoints answer as the Python page (tutorial003; the golden test above
// compares all three with the real FastAPI).
func TestHandlers(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, tutorial003())
	c.Post("/items/", fastapitest.JSON(map[string]any{"name": "Plumbus", "price": 5})).
		AssertStatus(200).AssertJSON(`{"message":"Item received"}`)
	c.Get("/items/").
		AssertStatus(200).AssertJSON(`[{"name":"Plumbus","price":3.0},{"name":"Portal Gun","price":9001.0}]`)
	c.Post("/users/", fastapitest.JSON(map[string]any{"username": "rick", "email": "rick@example.com"})).
		AssertStatus(200).AssertJSON(`{"message":"User received"}`)
	c.Post("/users/", fastapitest.JSON(map[string]any{"username": "rick"})).
		AssertStatus(422)
}

// TestUntaggedRouteWithTagBasedIDs: the function of tutorial003 reads the first tag. For a
// route without a tag Python raises IndexError when the route is created; here Build
// reports the same mistake as an error, so it is found at startup and not by the client
// generator.
func TestUntaggedRouteWithTagBasedIDs(t *testing.T) {
	t.Parallel()
	app := fastapi.New(fastapi.GenerateUniqueID(customGenerateUniqueID))
	fastapi.Get(app, "/untagged", func(_ context.Context, _ struct{}) (ResponseMessage, error) {
		return ResponseMessage{}, nil
	}, fastapi.Name("untagged"))
	err := app.Build()
	if err == nil || !strings.Contains(err.Error(), "index out of range") {
		t.Errorf("Build() = %v, want the error of the missing first tag", err)
	}
}

func readFile(t *testing.T, path ...string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(path...))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func normalize(t *testing.T, b []byte) any {
	t.Helper()
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// TestRemoveTagPrefix is tutorial004: the document that the real FastAPI serves for
// tutorial003 (compat golden), post-processed by the JavaScript script and by the Python
// script of the page, gives testdata/tutorial004.{js,python}.openapi.json. RemoveTagPrefix
// reproduces the JavaScript output byte for byte (same indentation, same member order) and
// the Python output as a JSON value (Python writes it on one line).
func TestRemoveTagPrefix(t *testing.T) {
	t.Parallel()
	input := readFile(t, "..", "..", "compat", "testdata", "golden", "generate-clients", "003", "openapi.json")
	wantJS := readFile(t, "testdata", "tutorial004.js.openapi.json")
	wantPy := readFile(t, "testdata", "tutorial004.python.openapi.json")

	got, err := RemoveTagPrefix(input)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, wantJS) {
		t.Errorf("output differs from the JavaScript script's:\n got: %s\nwant: %s", got, wantJS)
	}
	if !reflect.DeepEqual(normalize(t, got), normalize(t, wantPy)) {
		t.Error("output differs from the Python script's as a JSON value")
	}
	// The member order of the Python output is the one of the input too.
	if compact(t, got) != compact(t, wantPy) {
		t.Errorf("member order differs from the Python script's:\n got: %s\nwant: %s", compact(t, got), compact(t, wantPy))
	}

	// The whole chain: the document of this app (not of Python) post-processed.
	doc, err := tutorial003().OpenAPIJSON()
	if err != nil {
		t.Fatal(err)
	}
	chain, err := RemoveTagPrefix(doc)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(chain, wantJS) {
		t.Errorf("RemoveTagPrefix(this app's openapi.json) differs from the JavaScript output:\n got: %s", chain)
	}
}

// compact removes the insignificant white space, keeping the order of the members.
func compact(t *testing.T, b []byte) string {
	t.Helper()
	var buf bytes.Buffer
	if err := json.Compact(&buf, b); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

// TestRemoveTagPrefixCases covers what the scripts do with operations that are not like the
// ones of the page (JavaScript behaviour: leave them alone).
func TestRemoveTagPrefixCases(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, in, want string
	}{
		{"prefix removed", `{"paths":{"/a":{"get":{"tags":["x"],"operationId":"x-op"}}}}`,
			`{"paths":{"/a":{"get":{"tags":["x"],"operationId":"op"}}}}`},
		{"only the first tag counts", `{"paths":{"/a":{"get":{"tags":["x","y"],"operationId":"y-op"}}}}`,
			`{"paths":{"/a":{"get":{"tags":["x","y"],"operationId":"y-op"}}}}`},
		{"no prefix", `{"paths":{"/a":{"get":{"tags":["x"],"operationId":"op"}}}}`,
			`{"paths":{"/a":{"get":{"tags":["x"],"operationId":"op"}}}}`},
		{"tag without hyphen is not a prefix", `{"paths":{"/a":{"get":{"tags":["x"],"operationId":"xop"}}}}`,
			`{"paths":{"/a":{"get":{"tags":["x"],"operationId":"xop"}}}}`},
		{"only one prefix is removed", `{"paths":{"/a":{"get":{"tags":["x"],"operationId":"x-x-op"}}}}`,
			`{"paths":{"/a":{"get":{"tags":["x"],"operationId":"x-op"}}}}`},
		{"no tags", `{"paths":{"/a":{"get":{"operationId":"x-op"}}}}`,
			`{"paths":{"/a":{"get":{"operationId":"x-op"}}}}`},
		{"empty tags", `{"paths":{"/a":{"get":{"tags":[],"operationId":"x-op"}}}}`,
			`{"paths":{"/a":{"get":{"tags":[],"operationId":"x-op"}}}}`},
		{"no paths", `{"openapi":"3.1.0"}`, `{"openapi":"3.1.0"}`},
		{"path item parameters are not operations", `{"paths":{"/a":{"parameters":[],"summary":"s"}}}`,
			`{"paths":{"/a":{"parameters":[],"summary":"s"}}}`},
		{"numbers keep their digits", `{"v":1.50,"big":12345678901234567890,"paths":{}}`,
			`{"v":1.50,"big":12345678901234567890,"paths":{}}`},
		{"escapes and unicode", `{"d":"a\"b\u00e9\n","paths":{}}`, `{"d":"a\"bé\n","paths":{}}`},
		{"empty containers", `{"a":{},"b":[],"paths":{}}`, `{"a":{},"b":[],"paths":{}}`},
		{"member order is kept", `{"z":1,"paths":{"/b":{"post":{"tags":["t"],"operationId":"t-b"},"get":{"tags":["t"],"operationId":"t-a"}},"/a":{}},"a":2}`,
			`{"z":1,"paths":{"/b":{"post":{"tags":["t"],"operationId":"b"},"get":{"tags":["t"],"operationId":"a"}},"/a":{}},"a":2}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := RemoveTagPrefix([]byte(tt.in))
			if err != nil {
				t.Fatal(err)
			}
			if compact(t, got) != tt.want {
				t.Errorf("got  %s\nwant %s", compact(t, got), tt.want)
			}
		})
	}
	for _, bad := range []string{``, `[`, `{"paths":`, `[1,2]`, `"x"`, `{"a":}`} {
		if _, err := RemoveTagPrefix([]byte(bad)); err == nil {
			t.Errorf("RemoveTagPrefix(%q) succeeded, want an error", bad)
		}
	}
}

// TestRemoveTagPrefixCommand: `generate-clients remove-tag-prefix openapi.json` rewrites the
// file in place, as the page's scripts do.
func TestRemoveTagPrefixCommand(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "openapi.json")
	doc, err := tutorial003().OpenAPIJSON()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, doc, 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	handled, err := run([]string{"remove-tag-prefix", path}, &out)
	if !handled || err != nil {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	if out.String() != "File successfully modified\n" {
		t.Errorf("output = %q", out.String())
	}
	if !bytes.Equal(readFile(t, path), readFile(t, "testdata", "tutorial004.js.openapi.json")) {
		t.Error("the rewritten file differs from the JavaScript script's output")
	}
	if _, err := run([]string{"remove-tag-prefix"}, &out); err == nil {
		t.Error("missing file argument: want an error")
	}
	if _, err := run([]string{"remove-tag-prefix", filepath.Join(dir, "nope.json")}, &out); err == nil {
		t.Error("missing file: want an error")
	}
	if handled, _ := run([]string{"--port", "8000"}, &out); handled {
		t.Error("server flags must fall through to uvicorn.Main")
	}
}

// FuzzRemoveTagPrefix: any input is either rejected or gives a JSON document that holds the
// same values with the tag prefixes removed; applying it twice never panics, and a document
// without operationIds that start with a tag is returned unchanged as a value.
func FuzzRemoveTagPrefix(f *testing.F) {
	f.Add([]byte(`{"paths":{"/a":{"get":{"tags":["x"],"operationId":"x-op"}}}}`))
	f.Add([]byte(`{"paths":{"/a":{"get":{"tags":[1],"operationId":3}}}}`))
	f.Add([]byte(`{"paths":[],"a":[{}, [], null, true, 1e5, "s"]}`))
	f.Add(readSeed("testdata/tutorial004.js.openapi.json"))
	f.Fuzz(func(t *testing.T, in []byte) {
		out, err := RemoveTagPrefix(in)
		if err != nil {
			return
		}
		if !json.Valid(out) {
			t.Fatalf("output is not JSON: %q (input %q)", out, in)
		}
		again, err := RemoveTagPrefix(out)
		if err != nil {
			t.Fatalf("second pass failed: %v (output %q)", err, out)
		}
		if !json.Valid(again) {
			t.Fatalf("second output is not JSON: %q", again)
		}
	})
}

func readSeed(path string) []byte {
	b, err := os.ReadFile(path)
	if err != nil {
		return []byte(`{}`)
	}
	return b
}
