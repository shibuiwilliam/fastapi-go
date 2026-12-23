package openapi

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
)

func TestMapMarshalJSON(t *testing.T) {
	t.Parallel()
	m := NewMap[*Schema](2).Set("b", &Schema{Type: Type("string"), Minimum: Ptr(1.0)}).Set("a", BoolSchema(true))
	b, err := json.Marshal(m)
	if err != nil || string(b) != `{"b":{"type":"string","minimum":1.0},"a":true}` {
		t.Errorf("json.Marshal(*Map) = %s, %v", b, err)
	}
	// encoding/json writes null for a nil pointer without calling the method;
	// calling it directly gives {}.
	if b, err := (*Map[int])(nil).MarshalJSON(); err != nil || string(b) != `{}` {
		t.Errorf("nil Map = %s, %v; want {}", b, err)
	}
	// Maps keep their order and survive as values of any-typed fields.
	b, err = json.Marshal(struct {
		S *Map[string] `json:"s"`
		A []any        `json:"a"`
	}{NewMap[string](2).Set("z", "1").Set("a", "2"), []any{NewMap[any](1).Set("k", nil).Set("v", 1.0)}})
	if want := `{"s":{"z":"1","a":"2"},"a":[{"v":1.0}]}`; err != nil || string(b) != want {
		t.Errorf("got %s, %v; want %s", b, err, want)
	}
}

func TestAnyContainersKeepMapsAndNumbers(t *testing.T) {
	t.Parallel()
	req := []SecurityRequirement{NewMap[[]string](1).Set("a", []string{"x"}), nil}
	s := &Schema{
		Extra: extra(
			"x-sec", req,
			"x-maps", []*Map[any]{extra("k", 1.0, "n", nil)},
			"x-floats", []float64{1, 0.5, 1e20},
			"x-ints", []int{1, 2}, "x-i64", []int64{3}, "x-bools", []bool{true},
			"x-f32", []float32{0.1},
		),
		Default:  NewMap[any](1).Set("a", NewMap[any](1).Set("z", nil).Set("y", 2.0)),
		Examples: []any{NewMap[any](1).Set("p", []any{1.0, nil})},
	}
	want := `{"default":{"a":{"y":2.0}},"examples":[{"p":[1.0,null]}],` +
		`"x-sec":[{"a":["x"]},{}],"x-maps":[{"k":1.0}],"x-floats":[1.0,0.5,1e+20],"x-ints":[1,2],"x-i64":[3],"x-bools":[true],"x-f32":[0.1]}`
	if got := mustJSON(t, s); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestExtraDoesNotRepeatDeclaredKeys(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   appender
		want string
	}{
		{"schema", &Schema{Title: Ptr("T"), Extra: extra("title", "dup", "x-a", 1, "type", "string")}, `{"title":"T","x-a":1,"type":"string"}`},
		{"info", &Info{Title: "t", Version: "1", Extra: extra("version", "2", "contact", 1, "x", 1)}, `{"title":"t","version":"1","contact":1,"x":1}`},
		{"header ref", &Header{Ref: "#/h", Extra: extra("$ref", "#/other", "x-a", 1)}, `{"$ref":"#/h","x-a":1}`},
		{"parameter", &Parameter{Name: "q", In: InQuery, Extra: extra("name", "z", "x", 1)}, `{"name":"q","in":"query","x":1}`},
		{"oauth flow", &OAuthFlows{Password: &OAuthFlow{TokenURL: "t", Extra: extra("tokenUrl", "z", "authorizationUrl", "ok")}}, `{"password":{"scopes":{},"tokenUrl":"t","authorizationUrl":"ok"}}`},
		{"escaped key", &Schema{Title: Ptr("T"), Extra: extra("ti\"tle", 1)}, `{"title":"T","ti\"tle":1}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := mustJSON(t, tt.in); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

func TestCyclicSchemaIsAnError(t *testing.T) {
	t.Parallel()
	s := &Schema{Type: Type("object")}
	s.Items = s
	for _, f := range []func() ([]byte, error){s.MarshalJSON, func() ([]byte, error) {
		return (&Document{OpenAPI: "3.1.0", Components: &Components{Schemas: NewMap[*Schema](1).Set("A", s)}}).AppendJSON(nil)
	}} {
		if _, err := f(); !errors.Is(err, ErrTooDeep) {
			t.Errorf("err = %v, want ErrTooDeep", err)
		}
	}
	m := NewMap[any](1)
	m.Set("self", m)
	if _, err := appendAny(nil, m, 0); !errors.Is(err, ErrTooDeep) {
		t.Errorf("cyclic Map: err = %v, want ErrTooDeep", err)
	}
	// A legitimately deep schema still works.
	deep := &Schema{Type: Type("string")}
	for range 200 {
		deep = &Schema{Items: deep}
	}
	if _, err := deep.MarshalJSON(); err != nil {
		t.Errorf("depth 200: %v", err)
	}
}

func TestJSONNumberIsValidated(t *testing.T) {
	t.Parallel()
	for _, n := range []json.Number{"", "abc", "1.", "01", "1e", " 1", "[1]", "NaN"} {
		if _, err := (&Schema{Default: n}).MarshalJSON(); err == nil {
			t.Errorf("json.Number(%q): want an error", n)
		}
	}
	for _, n := range []json.Number{"0", "-1", "1.50", "1e+5", "123456789012345678901234567890"} {
		if got, err := (&Schema{Default: n}).MarshalJSON(); err != nil || string(got) != `{"default":`+string(n)+`}` {
			t.Errorf("json.Number(%q) = %s, %v", n, got, err)
		}
	}
}

func TestMapEdgeCases(t *testing.T) {
	t.Parallel()
	m := NewMap[int](-1) // must not panic
	m.Set("a", 1)
	if m.Len() != 1 {
		t.Error("NewMap(-1) broken")
	}
	defer func() {
		if recover() == nil {
			t.Error("Set on a nil *Map must panic like a write to a nil map")
		}
	}()
	(*Map[int])(nil).Set("a", 1)
}

func TestDocumentFromMap(t *testing.T) {
	t.Parallel()
	// A raw tree the way FastAPI's generator builds it: ordered dicts, Go numbers of any kind.
	params := []any{extra("name", "item_id", "in", "path", "required", true,
		"schema", extra("type", "integer", "minimum", 1, "title", "Item Id", "default", nil))}
	op := extra("responses", extra("200", extra("description", "ok")), "tags", []string{"a"}, "parameters", params)
	paths := extra("/items/{item_id}", extra("get", op))
	doc, err := DocumentFromMap(extra("openapi", "3.1.0", "info", extra("title", "t", "version", "1"), "paths", paths,
		"x-int", int32(7), "x-f", float32(0.5), "x-big", bigInt(t, "100000000000000000000"), "x-str", []string{"a"},
		"x-typed", &Info{Title: "x"}))
	if err != nil {
		t.Fatal(err)
	}
	got, err := doc.AppendJSON(nil)
	if err != nil {
		t.Fatal(err)
	}
	// parameters make the path item verbatim: the generator's key order and the int minimum survive.
	want := `{"openapi":"3.1.0","info":{"title":"t","version":"1"},"paths":{"/items/{item_id}":{"get":{"responses":{"200":{"description":"ok"}},"tags":["a"],"parameters":[{"name":"item_id","in":"path","required":true,"schema":{"type":"integer","minimum":1,"title":"Item Id"}}]}}},` +
		`"x-int":7,"x-f":0.5,"x-big":100000000000000000000,"x-str":["a"],"x-typed":{"title":"x","version":""}}`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}

	// Same result as going through bytes.
	var viaBytes Document
	if err := json.Unmarshal([]byte(want), &viaBytes); err != nil {
		t.Fatal(err)
	}
	if b2, _ := viaBytes.AppendJSON(nil); string(b2) != want {
		t.Errorf("bytes path differs: %s", b2)
	}

	if _, err := DocumentFromMap(nil); err == nil {
		t.Error("nil map must be an error")
	}
	var de *DecodeError
	if _, err := DocumentFromMap(extra("openapi", "3.1.0")); !errors.As(err, &de) || de.Path != "info" {
		t.Errorf("missing info: %v", err)
	}
	if _, err := DocumentFromMap(extra("openapi", "3.1.0", "info", extra("title", "t", "version", "1"), "x", math.NaN())); err == nil {
		t.Error("NaN must be rejected")
	}
	if _, err := DocumentFromMap(extra("openapi", "3.1.0", "info", extra("title", "t", "version", "1"), "x", make(chan int))); err == nil {
		t.Error("unsupported value must be an error")
	}
}

func TestDocumentFromMapTypedOrVerbatim(t *testing.T) {
	t.Parallel()
	// No parameters, no AnyUrl: the path item becomes typed (model order, float minimum).
	doc, err := DocumentFromMap(extra("openapi", "3.1.0", "info", extra("title", "t", "version", "1"),
		"paths", extra("/a", extra("post", extra("responses", extra("200", extra("description", "ok")),
			"requestBody", extra("content", extra("a/b", extra("schema", extra("minimum", 1)))), "tags", []any{"z"})))))
	if err != nil {
		t.Fatal(err)
	}
	v, _ := doc.Paths.Get("/a")
	if _, ok := v.(*PathItem); !ok {
		t.Fatalf("path item is %T, want *PathItem", v)
	}
	got, _ := doc.AppendJSON(nil)
	if !strings.Contains(string(got), `"post":{"tags":["z"],"requestBody":{"content":{"a/b":{"schema":{"minimum":1.0}}}},"responses"`) {
		t.Errorf("typed path item not in model order: %s", got)
	}
}

func TestDecodeHTTPSchemeDefaultsToBearer(t *testing.T) {
	t.Parallel()
	d, err := decode(t, head+`"components":{"securitySchemes":{"h":{"type":"http"}}}}`)
	if err != nil {
		t.Fatal(err)
	}
	v, _ := d.Components.SecuritySchemes.Get("h")
	if _, ok := v.(*HTTPBearer); !ok {
		t.Errorf("decoded as %T, want *HTTPBearer", v)
	}
}

func TestDecodeIntRange(t *testing.T) {
	t.Parallel()
	for _, in := range []string{`1e30`, `-1e30`, `9223372036854775808`, `1.5`} {
		if _, err := decode(t, head+`"components":{"schemas":{"A":{"minLength":`+in+`}}}}`); err == nil {
			t.Errorf("minLength %s: want an error", in)
		}
	}
	if _, err := decode(t, head+`"components":{"schemas":{"A":{"minLength":3.0}}}}`); err != nil {
		t.Errorf("integral float must be accepted: %v", err)
	}
}

func TestInfoNilIsOmitted(t *testing.T) {
	t.Parallel()
	if got := mustJSON(t, &Document{OpenAPI: "3.1.0"}); got != `{"openapi":"3.1.0"}` {
		t.Errorf("got %s", got)
	}
}

func TestDecodeKeepsEmptySchemaStrings(t *testing.T) {
	t.Parallel()
	d, err := decode(t, head+`"components":{"schemas":{"A":{"title":"","description":null,"pattern":"","type":"string"}}}}`)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := d.Components.Schemas.Get("A")
	if a.Title == nil || *a.Title != "" || a.Pattern == nil || a.Description != nil {
		t.Errorf("title %v, pattern %v, description %v: empty must be kept, null must be nil", a.Title, a.Pattern, a.Description)
	}
	if got, _ := d.AppendJSON(nil); !strings.Contains(string(got), `"pattern":"","type":"string","title":""`) && !strings.Contains(string(got), `"type":"string","pattern":"","title":""`) {
		t.Errorf("got %s", got)
	}
}
