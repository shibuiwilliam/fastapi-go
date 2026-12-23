package openapi

import (
	"encoding/json"
	"errors"
	"math"
	"testing"
)

func mustJSON(t *testing.T, v appender) string {
	t.Helper()
	b, err := v.appendJSON(nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestMarshalNoneVersusEmpty(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   appender
		want string
	}{
		{"zero schema", &Schema{}, `{}`},
		{"nil slices and maps are None", &Schema{Required: nil, AllOf: nil, Properties: nil, Enum: nil}, `{}`},
		{"empty values are kept", &Schema{
			Required: []string{}, AllOf: []*Schema{}, Properties: NewMap[*Schema](0), Enum: []any{}, Examples: []any{},
			DependentRequired: NewMap[[]string](0),
		}, `{"allOf":[],"properties":{},"enum":[],"required":[],"dependentRequired":{},"examples":[]}`},
		{"false and zero are values", &Schema{
			UniqueItems: Ptr(false), MinLength: Ptr(0), Deprecated: Ptr(false), Default: 0, Const: false,
		}, `{"const":false,"minLength":0,"uniqueItems":false,"default":0,"deprecated":false}`},
		{"nil schema strings are None", &Schema{Title: nil, Description: nil, Pattern: nil}, `{}`},
		{"empty schema strings are written", &Schema{Title: Ptr(""), Description: Ptr(""), Pattern: Ptr(""), Format: Ptr("")}, `{"pattern":"","format":"","title":"","description":""}`},
		{"empty strings of other models are None", &Operation{Summary: "", Description: "", OperationID: ""}, `{}`},
		{"nil default and const are None", &Schema{Default: nil, Const: nil}, `{}`},
		{"required members are always written", &Info{}, `{"title":"","version":""}`},
		{"response description is required", &Response{}, `{"description":""}`},
		{"request body content is required", &RequestBody{}, `{"content":{}}`},
		{"tag name is required", &Tag{}, `{"name":""}`},
		{"oauth2 flows are required", &OAuth2{}, `{"type":"oauth2","flows":{}}`},
		{"flow scopes are always written", &OAuthFlows{Password: &OAuthFlow{TokenURL: "t"}}, `{"password":{"scopes":{},"tokenUrl":"t"}}`},
		{"empty server variable enum is dropped", &ServerVariable{Enum: []string{}, Default: "x"}, `{"default":"x"}`},
		{"empty responses stay", &Operation{Responses: NewMap[any](0)}, `{"responses":{}}`},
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

func TestMarshalExtraAfterDeclared(t *testing.T) {
	t.Parallel()
	s := &Schema{Extra: extra("x-b", 1, "x-a", nil, "x-c", []any{nil, extra("k", nil, "v", true)}), Title: Ptr("T"), Type: Type("string")}
	// declared members first (type before title), extras in insertion order, nulls removed from objects only.
	if got, want := mustJSON(t, s), `{"type":"string","title":"T","x-b":1,"x-c":[null,{"v":true}]}`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestMarshalNullRemovalInAnyValues(t *testing.T) {
	t.Parallel()
	s := &Schema{
		Default:  map[string]any{"b": nil, "a": []any{nil, map[string]any{"z": nil}}},
		Example:  extra("k", nil, "n", extra("m", nil)),
		Examples: []any{nil, map[string]any{"a": nil}, "x"},
		Enum:     []any{nil, 1},
	}
	want := `{"enum":[null,1],"default":{"a":[null,{}]},"examples":[null,{},"x"],"example":{"n":{}}}`
	if got := mustJSON(t, s); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestMarshalAnyTypes(t *testing.T) {
	t.Parallel()
	type pair struct {
		A *int   `json:"a"`
		B string `json:"b"`
	}
	tests := []struct {
		name string
		in   any
		want string
	}{
		{"ints", []any{int8(-1), int16(2), int32(3), int64(4), uint(5), uint8(6), uint16(7), uint32(8), uint64(9)}, `[-1,2,3,4,5,6,7,8,9]`},
		{"float32 uses its shortest repr", float32(0.1), `0.1`},
		{"float integral", 2.0, `2.0`},
		{"float exponent", 1e22, `1e+22`},
		{"big int", bigInt(t, "100000000000000000000"), `100000000000000000000`},
		{"json.Number", json.Number("1.50"), `1.50`},
		{"map keys are sorted", map[string]any{"b": 1, "a": nil, "c": map[string]any{"z": nil}}, `{"b":1,"c":{}}`},
		{"string slice", []string{"a", "b"}, `["a","b"]`},
		{"escapes", "a\"\\\n<>& é\x01", "\"a\\\"\\\\\\n<>& é\\u0001\""},
		{"struct falls back to encoding/json and drops nulls", pair{B: "x"}, `{"b":"x"}`},
		{"ordered map", extra("z", 1, "a", 2), `{"z":1,"a":2}`},
		{"nil pointer model", (*Schema)(nil), `null`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := appendAny(nil, tt.in, 0)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

func TestMarshalNonFiniteFloat(t *testing.T) {
	t.Parallel()
	for _, f := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if _, err := (&Schema{Minimum: Ptr(f)}).appendJSON(nil, 0); err == nil {
			t.Errorf("Minimum %v: want an error (json.dumps allow_nan=False)", f)
		}
		if _, err := (&Schema{Default: f}).appendJSON(nil, 0); err == nil {
			t.Errorf("Default %v: want an error", f)
		}
	}
}

func TestMarshalReferences(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   appender
		want string
	}{
		{"parameter ref drops everything else", &Parameter{Ref: "#/p", Name: "q", In: InQuery}, `{"$ref":"#/p"}`},
		{"response ref", &Response{Ref: "#/r", Description: "x"}, `{"$ref":"#/r"}`},
		{"request body ref", &RequestBody{Ref: "#/b"}, `{"$ref":"#/b"}`},
		{"callback ref", &Callback{Ref: "#/c"}, `{"$ref":"#/c"}`},
		{"header ref is an extra", &Header{ParameterBase: ParameterBase{Description: "d"}, Ref: "#/h", Extra: extra("x-a", 1)}, `{"description":"d","$ref":"#/h","x-a":1}`},
		{"example ref is an extra", &Example{Summary: "s", Ref: "#/e"}, `{"summary":"s","$ref":"#/e"}`},
		{"link ref is an extra", &Link{OperationID: "o", Ref: "#/l"}, `{"operationId":"o","$ref":"#/l"}`},
		{"path item ref comes first", &PathItem{Summary: "s", Ref: "#/p"}, `{"$ref":"#/p","summary":"s"}`},
		{"schema ref sits among the keywords", &Schema{Title: Ptr("t"), Ref: "#/s", Description: Ptr("d")}, `{"$ref":"#/s","title":"t","description":"d"}`},
		{"security reference", &Reference{Ref: "#/x"}, `{"$ref":"#/x"}`},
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

func TestSchemaTypeAndBool(t *testing.T) {
	t.Parallel()
	if !(SchemaType{}).IsZero() || Type("a").IsZero() || Types().IsZero() {
		t.Error("IsZero: zero value is absent, Type and Types are present")
	}
	if got := mustJSON(t, &Schema{Type: Type("string")}); got != `{"type":"string"}` {
		t.Errorf("single: %s", got)
	}
	if got := mustJSON(t, &Schema{Type: Types("string")}); got != `{"type":["string"]}` {
		t.Errorf("list of one stays a list: %s", got)
	}
	if got := mustJSON(t, &Schema{Type: Types("string", "null")}); got != `{"type":["string","null"]}` {
		t.Errorf("list: %s", got)
	}
	if got := mustJSON(t, &Schema{Type: Types()}); got != `{"type":[]}` {
		t.Errorf("empty list: %s", got)
	}
	s := &Schema{Properties: NewMap[*Schema](2).Set("a", BoolSchema(true)).Set("b", BoolSchema(false)), AdditionalProperties: BoolSchema(false)}
	if got, want := mustJSON(t, s), `{"properties":{"a":true,"b":false},"additionalProperties":false}`; got != want {
		t.Errorf("got %s want %s", got, want)
	}
	if v, ok := BoolSchema(false).Bool(); v || !ok {
		t.Error("BoolSchema(false).Bool() = ", v, ok)
	}
	if _, ok := (&Schema{}).Bool(); ok {
		t.Error("an object schema is not a boolean schema")
	}
	if _, ok := (*Schema)(nil).Bool(); ok {
		t.Error("nil schema is not a boolean schema")
	}
}

func TestMarshalOAuthFlowKinds(t *testing.T) {
	t.Parallel()
	f := &OAuthFlow{RefreshURL: "r", AuthorizationURL: "a", TokenURL: "t", Scopes: NewMap[string](1).Set("s", "S"), Extra: extra("x-f", 1)}
	got := mustJSON(t, &OAuthFlows{Implicit: f, Password: f, ClientCredentials: f, AuthorizationCode: f})
	want := `{` +
		`"implicit":{"refreshUrl":"r","scopes":{"s":"S"},"authorizationUrl":"a","x-f":1},` +
		`"password":{"refreshUrl":"r","scopes":{"s":"S"},"tokenUrl":"t","x-f":1},` +
		`"clientCredentials":{"refreshUrl":"r","scopes":{"s":"S"},"tokenUrl":"t","x-f":1},` +
		`"authorizationCode":{"refreshUrl":"r","scopes":{"s":"S"},"authorizationUrl":"a","tokenUrl":"t","x-f":1}}`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestMarshalSecurityRequirements(t *testing.T) {
	t.Parallel()
	op := &Operation{Security: []SecurityRequirement{
		NewMap[[]string](2).Set("a", []string{"x", "y"}).Set("b", nil),
		nil,
		NewMap[[]string](0),
	}}
	if got, want := mustJSON(t, op), `{"security":[{"a":["x","y"],"b":[]},{},{}]}`; got != want {
		t.Errorf("got %s want %s", got, want)
	}
}

func TestMarshalNilReceivers(t *testing.T) {
	t.Parallel()
	for name, f := range map[string]func() ([]byte, error){
		"Document": (*Document)(nil).MarshalJSON, "Info": (*Info)(nil).MarshalJSON, "Schema": (*Schema)(nil).MarshalJSON,
		"Operation": (*Operation)(nil).MarshalJSON, "Reference": (*Reference)(nil).MarshalJSON, "APIKey": (*APIKey)(nil).MarshalJSON,
	} {
		if b, err := f(); err != nil || string(b) != "null" {
			t.Errorf("%s: nil receiver gave %s, %v", name, b, err)
		}
	}
}

func TestMapValuesThatAreNilAreDropped(t *testing.T) {
	t.Parallel()
	m := NewMap[*Schema](3).Set("a", &Schema{Type: Type("string")}).Set("gone", nil).Set("b", BoolSchema(true))
	if got, want := mustJSON(t, &Schema{Properties: m}), `{"properties":{"a":{"type":"string"},"b":true}}`; got != want {
		t.Errorf("got %s want %s", got, want)
	}
	// A typed nil stored in an any-valued map is dropped too.
	paths := NewMap[any](2).Set("/a", (*PathItem)(nil)).Set("/b", nil).Set("/c", &PathItem{Summary: "s"})
	if got, want := mustJSON(t, &Document{OpenAPI: "3.1.0", Paths: paths}), `{"openapi":"3.1.0","paths":{"/c":{"summary":"s"}}}`; got != want {
		t.Errorf("got %s want %s", got, want)
	}
}

func TestStdlibMarshalIntegration(t *testing.T) {
	t.Parallel()
	type wrapper struct {
		Schema *Schema `json:"schema"`
		Doc    *Info   `json:"info"`
	}
	b, err := json.Marshal(wrapper{Schema: &Schema{Type: Type("string"), Minimum: Ptr(1.0)}, Doc: &Info{Title: "t", Version: "1"}})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"schema":{"type":"string","minimum":1.0},"info":{"title":"t","version":"1"}}`; string(b) != want {
		t.Errorf("got %s want %s", b, want)
	}
}

func TestDocumentMemberOrder(t *testing.T) {
	t.Parallel()
	doc := &Document{
		OpenAPI: "3.1.0", Info: &Info{Title: "t", Version: "1"}, JSONSchemaDialect: "d",
		Servers: []*Server{{URL: "/"}}, Paths: NewMap[any](0), Webhooks: NewMap[*PathItem](0),
		Components: &Components{}, Security: []SecurityRequirement{}, Tags: []*Tag{}, ExternalDocs: &ExternalDocumentation{URL: "http://a.b"},
		Extra: extra("x-last", true),
	}
	want := `{"openapi":"3.1.0","info":{"title":"t","version":"1"},"jsonSchemaDialect":"d","servers":[{"url":"/"}],` +
		`"paths":{},"webhooks":{},"components":{},"security":[],"tags":[],"externalDocs":{"url":"http://a.b/"},"x-last":true}`
	if got := mustJSON(t, doc); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// Expected values come from pydantic's AnyUrl (pydantic 2.14.4); see
// testdata/gen_golden.py for how they were obtained.
func TestNormalizeAnyURL(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, want string }{
		{"http://example.com", "http://example.com/"},
		{"HTTP://Example.COM:80", "http://example.com/"},
		{"https://a.com:443/x", "https://a.com/x"},
		{"https://a.com:8443", "https://a.com:8443/"},
		{"http://a.com?q=1", "http://a.com/?q=1"},
		{"http://a.com#f", "http://a.com/#f"},
		{"http://user:pw@A.com", "http://user:pw@a.com/"},
		{"ftp://h:21", "ftp://h/"},
		{"ws://h:80/p", "ws://h/p"},
		{"wss://h:443", "wss://h/"},
		{"mailto:a@b.c", "mailto:a@b.c"},
		{"urn:x:y", "urn:x:y"},
		{"custom://Host", "custom://Host"},
		{"http://a.com/a b", "http://a.com/a%20b"},
		{"http://[::1]:80", "http://[::1]/"},
		{"http://a.com//", "http://a.com//"},
		{"http://a.com:80/", "http://a.com/"},
		{"HTTPS://X.COM/Path?Q=1#F", "https://x.com/Path?Q=1#F"},
		{"", ""},
		{"/relative", "/relative"},
		{"http://", "http://"},
	}
	for _, tt := range tests {
		if got := normalizeAnyURL(tt.in); got != tt.want {
			t.Errorf("normalizeAnyURL(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestDecodeErrorMessage(t *testing.T) {
	t.Parallel()
	var e error = &DecodeError{Path: "info.title", Msg: "expected a string, got a number"}
	if got, want := e.Error(), "openapi: info.title: expected a string, got a number"; got != want {
		t.Errorf("got %q want %q", got, want)
	}
	if got := (&DecodeError{Msg: "m"}).Error(); got != "openapi: m" {
		t.Errorf("got %q", got)
	}
	var de *DecodeError
	if !errors.As(e, &de) || de.Path != "info.title" {
		t.Error("errors.As must find *DecodeError")
	}
}
