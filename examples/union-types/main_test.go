package main

import (
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// The expected answers are those of FastAPI 0.168.4 for the same Python apps
// (docs/design/union.md, appendix A.2 and A.4).

func call(t *testing.T, method, target, body string, hdr ...string) (int, any) {
	t.Helper()
	app := New()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	var v any
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("%s %s: %d %q: %v", method, target, rec.Code, rec.Body, err)
	}
	return rec.Code, v
}

func j(s string) any {
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		panic(err)
	}
	return v
}

func TestUnionTypes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, method, target, body string
		hdr                        []string
		code                       int
		want                       string
	}{
		// A query value is text: the str member is exact for it, so ?v=1 is "1".
		{"query str wins", "GET", "/q?v=1", "", nil, 200, `{"v":"1","t":"str"}`},
		{"query list", "GET", "/ql?v=1&v=2", "", nil, 200, `[1,2]`},
		// A union with a list takes the list of the values of the key (FastAPI: getlist), so
		// one value is a list of one.
		{"query one", "GET", "/ql?v=7", "", nil, 200, `[7]`},
		{"query list errors", "GET", "/ql?v=x", "", nil, 422, `{"detail":[` +
			`{"type":"int_parsing","loc":["query","v","list[int]",0],"msg":"Input should be a valid integer, unable to parse string as an integer","input":"x"},` +
			`{"type":"int_type","loc":["query","v","int"],"msg":"Input should be a valid integer","input":["x"]}]}`},
		// A header takes the first value; int and float are both lax for text, the first wins.
		{"header", "GET", "/h", "", []string{"x-v", "1"}, 200, `{"v":1,"t":"int"}`},
		{"header float", "GET", "/h", "", []string{"x-v", "1.5"}, 200, `{"v":1.5,"t":"float"}`},
		{"header absent", "GET", "/h", "", nil, 200, `null`},
		// A body that is a union: the member that fits.
		{"body first", "POST", "/u", `{"name":"a","price":1.5}`, nil, 200, `{"item":{"name":"a","price":1.5},"t":"Item"}`},
		{"body second", "POST", "/u", `{"code":3}`, nil, 200, `{"item":{"code":3},"t":"Other"}`},
		{"body none", "POST", "/u", `{"z":1}`, nil, 422, `{"detail":[` +
			`{"type":"missing","loc":["body","Item","name"],"msg":"Field required","input":{"z":1}},` +
			`{"type":"missing","loc":["body","Item","price"],"msg":"Field required","input":{"z":1}},` +
			`{"type":"missing","loc":["body","Other","code"],"msg":"Field required","input":{"z":1}}]}`},
		{"one or many: one", "POST", "/one-or-many", `{"name":"a","price":1}`, nil, 200, `{"t":"Item"}`},
		{"one or many: many", "POST", "/one-or-many", `[{"name":"a","price":1}]`, nil, 200, `{"t":"list[Item]"}`},
		{"one or many: wrong", "POST", "/one-or-many", `{"name":"a"}`, nil, 422, `{"detail":[` +
			`{"type":"missing","loc":["body","Item","price"],"msg":"Field required","input":{"name":"a"}},` +
			`{"type":"list_type","loc":["body","list[Item]"],"msg":"Input should be a valid list","input":{"name":"a"}}]}`},
		// A discriminated union: the tag picks the member.
		{"pet cat", "POST", "/pet", `{"pet_type":"cat","meows":2}`, nil, 200, `{"t":"Cat"}`},
		{"pet dog", "POST", "/pet", `{"pet_type":"dog","barks":2}`, nil, 200, `{"t":"Dog"}`},
		{"pet cat errors", "POST", "/pet", `{"pet_type":"cat"}`, nil, 422, `{"detail":[` +
			`{"type":"missing","loc":["body","cat","meows"],"msg":"Field required","input":{"pet_type":"cat"}}]}`},
		{"pet bad tag", "POST", "/pet", `{"pet_type":"x"}`, nil, 422, `{"detail":[` +
			`{"type":"union_tag_invalid","loc":["body"],"msg":"Input tag 'x' found using 'pet_type' does not match any of the expected tags: 'cat', 'dog'","input":{"pet_type":"x"},` +
			`"ctx":{"discriminator":"'pet_type'","tag":"x","expected_tags":"'cat', 'dog'"}}]}`},
		{"pet not a dict", "POST", "/pet", `[]`, nil, 422, `{"detail":[` +
			`{"type":"model_attributes_type","loc":["body"],"msg":"Input should be a valid dictionary or object to extract fields from","input":[]}]}`},
		// list[A | B]
		{"pets", "POST", "/pets", `[{"pet_type":"dog","barks":1},{"pet_type":"cat","meows":1}]`, nil, 200, `["Dog","Cat"]`},
		{"pets error", "POST", "/pets", `[{"pet_type":"dog","barks":1},{"pet_type":"cat"}]`, nil, 422, `{"detail":[` +
			`{"type":"missing","loc":["body",1,"cat","meows"],"msg":"Field required","input":{"pet_type":"cat"}}]}`},
		// response models that are unions
		{"response cat", "GET", "/pet/1", "", nil, 200, `{"pet_type":"cat","meows":3}`},
		{"response dog", "GET", "/pet/2", "", nil, 200, `{"pet_type":"dog","barks":2.5}`},
	} {
		code, got := call(t, tc.method, tc.target, tc.body, tc.hdr...)
		if code != tc.code || !reflect.DeepEqual(got, j(tc.want)) {
			gb, _ := json.Marshal(got)
			t.Errorf("%s: %d %s\n want %d %s", tc.name, code, gb, tc.code, tc.want)
		}
	}
}

// The OpenAPI of the unions (appendix A.4: anyOf for a smart union, oneOf with the
// discriminator mapping for a tagged one, a title from the parameter name).
func TestUnionTypesOpenAPI(t *testing.T) {
	t.Parallel()
	code, doc := call(t, "GET", "/openapi.json", "")
	if code != 200 {
		t.Fatal(code)
	}
	at := func(path ...any) any {
		v := doc
		for _, p := range path {
			switch k := p.(type) {
			case string:
				v = v.(map[string]any)[k]
			case int:
				v = v.([]any)[k]
			}
		}
		return v
	}
	for _, tc := range []struct {
		name string
		got  any
		want string
	}{
		{"query", at("paths", "/q", "get", "parameters", 0, "schema"), `{"anyOf":[{"type":"integer"},{"type":"string"}],"title":"V"}`},
		{"body smart", at("paths", "/u", "post", "requestBody", "content", "application/json", "schema"),
			`{"anyOf":[{"$ref":"#/components/schemas/Item"},{"$ref":"#/components/schemas/Other"}],"title":"Item"}`},
		{"body tagged", at("paths", "/pet", "post", "requestBody", "content", "application/json", "schema"),
			`{"oneOf":[{"$ref":"#/components/schemas/Cat"},{"$ref":"#/components/schemas/Dog"}],"title":"Pet",` +
				`"discriminator":{"propertyName":"pet_type","mapping":{"cat":"#/components/schemas/Cat","dog":"#/components/schemas/Dog"}}}`},
	} {
		if !reflect.DeepEqual(tc.got, j(tc.want)) {
			gb, _ := json.Marshal(tc.got)
			t.Errorf("%s:\n got %s\nwant %s", tc.name, gb, tc.want)
		}
	}
}
