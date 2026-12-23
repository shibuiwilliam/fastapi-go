package openapi

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func decode(t *testing.T, src string) (*Document, error) {
	t.Helper()
	var d Document
	if err := json.Unmarshal([]byte(src), &d); err != nil {
		return nil, err
	}
	return &d, nil
}

func roundTrip(t *testing.T, src string) string {
	t.Helper()
	d, err := decode(t, src)
	if err != nil {
		t.Fatalf("decode %s: %v", src, err)
	}
	b, err := d.AppendJSON(nil)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const head = `{"openapi":"3.1.0","info":{"title":"t","version":"1"},`

func TestDecodeNoInternalTypesEscape(t *testing.T) {
	t.Parallel()
	d, err := decode(t, head+`"x-o":{"a":[{"b":1}]},"paths":{"/a":{"get":{"deprecated":["x"],"responses":{}}}}}`)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := d.Extra.Get("x-o"); v == nil {
		t.Fatal("x-o missing")
	} else if _, ok := v.(*Map[any]); !ok {
		t.Errorf("Extra object decoded as %T, want *Map[any]", v)
	}
	if v, _ := d.Paths.Get("/a"); v == nil {
		t.Fatal("path missing")
	} else if _, ok := v.(*Map[any]); !ok {
		t.Errorf("verbatim path item decoded as %T, want *Map[any]", v)
	}
	if v, _ := d.Paths.Get("/a"); v != nil {
		if _, ok := v.(*PathItem); ok {
			t.Error("invalid path item must not be typed")
		}
	}
}

func TestDecodeTypedValues(t *testing.T) {
	t.Parallel()
	d, err := decode(t, head+`"paths":{"/a":{"get":{"responses":{"200":{"description":"ok"}}}}},`+
		`"components":{"securitySchemes":{"b":{"type":"http","scheme":"bearer"},"k":{"type":"apiKey","in":"header","name":"n"},"r":{"$ref":"#/x"}},`+
		`"schemas":{"A":{"items":true},"B":{"type":["string","null"],"maxLength":3.0}}}}`)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := d.Paths.Get("/a"); v == nil {
		t.Fatal("missing path")
	} else if p, ok := v.(*PathItem); !ok || p.Get == nil {
		t.Errorf("path decoded as %T", v)
	} else if r, _ := p.Get.Responses.Get("200"); r == nil {
		t.Error("missing response")
	} else if resp, ok := r.(*Response); !ok || resp.Description != "ok" {
		t.Errorf("response decoded as %T", r)
	}
	ss := d.Components.SecuritySchemes
	if v, _ := ss.Get("b"); v == nil {
		t.Fatal("b missing")
	} else if _, ok := v.(*HTTPBearer); !ok {
		t.Errorf("bearer decoded as %T", v)
	}
	if v, _ := ss.Get("k"); v == nil {
		t.Fatal("k missing")
	} else if k, ok := v.(*APIKey); !ok || k.In != APIKeyInHeader || k.Name != "n" {
		t.Errorf("apiKey decoded as %#v", v)
	}
	if v, _ := ss.Get("r"); v == nil {
		t.Fatal("r missing")
	} else if r, ok := v.(*Reference); !ok || r.Ref != "#/x" {
		t.Errorf("reference decoded as %#v", v)
	}
	a, _ := d.Components.Schemas.Get("A")
	if v, ok := a.Items.Bool(); !ok || !v {
		t.Error("schema true must decode as the boolean schema")
	}
	b, _ := d.Components.Schemas.Get("B")
	if !b.Type.IsList() || len(b.Type.Names()) != 2 || b.MaxLength == nil || *b.MaxLength != 3 {
		t.Errorf("schema B decoded as %#v", b)
	}
}

func TestDecodeErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, in, path string
	}{
		{"missing openapi", `{"info":{"title":"t","version":"1"}}`, "openapi"},
		{"missing info", `{"openapi":"3.1.0"}`, "info"},
		{"missing title", `{"openapi":"3.1.0","info":{"version":"1"}}`, "info.title"},
		{"title is not a string", `{"openapi":"3.1.0","info":{"title":1,"version":"1"}}`, "info.title"},
		{"document is not an object", `[]`, ""},
		{"info is not an object", `{"openapi":"3.1.0","info":"x"}`, "info"},
		{"license without name", `{"openapi":"3.1.0","info":{"title":"t","version":"1","license":{}}}`, "info.license.name"},
		{"server without url", head + `"servers":[{}]}`, "servers.0.url"},
		{"empty server variable enum", head + `"servers":[{"url":"/","variables":{"v":{"default":"a","enum":[]}}}]}`, "servers.0.variables.v.enum"},
		{"tag without name", head + `"tags":[{}]}`, "tags.0.name"},
		{"bad schema type", head + `"components":{"schemas":{"A":{"type":"strng"}}}}`, "components.schemas.A.type"},
		{"bad schema type in list", head + `"components":{"schemas":{"A":{"type":["string","x"]}}}}`, "components.schemas.A.type"},
		{"non-integral maxLength", head + `"components":{"schemas":{"A":{"maxLength":1.5}}}}`, "components.schemas.A.maxLength"},
		{"string minimum", head + `"components":{"schemas":{"A":{"minimum":"1"}}}}`, "components.schemas.A.minimum"},
		{"bad parameter location", head + `"components":{"parameters":{"p":{"name":"a","in":"body"}}}}`, "components.parameters.p.in"},
		{"parameter without name", head + `"components":{"parameters":{"p":{"in":"query"}}}}`, "components.parameters.p.name"},
		{"response without description", head + `"components":{"responses":{"r":{}}}}`, "components.responses.r.description"},
		{"request body without content", head + `"components":{"requestBodies":{"r":{}}}}`, "components.requestBodies.r.content"},
		{"unknown security type", head + `"components":{"securitySchemes":{"s":{"type":"magic"}}}}`, "components.securitySchemes.s"},
		{"apiKey without name", head + `"components":{"securitySchemes":{"s":{"type":"apiKey","in":"query"}}}}`, "components.securitySchemes.s.name"},
		{"apiKey bad location", head + `"components":{"securitySchemes":{"s":{"type":"apiKey","in":"body","name":"n"}}}}`, "components.securitySchemes.s.in"},
		{"oauth2 without flows", head + `"components":{"securitySchemes":{"s":{"type":"oauth2"}}}}`, "components.securitySchemes.s.flows"},
		{"password flow without tokenUrl", head + `"components":{"securitySchemes":{"s":{"type":"oauth2","flows":{"password":{"scopes":{}}}}}}}`, "components.securitySchemes.s.flows.password.tokenUrl"},
		{"scopes values must be strings", head + `"components":{"securitySchemes":{"s":{"type":"oauth2","flows":{"implicit":{"authorizationUrl":"a","scopes":{"x":1}}}}}}}`, "components.securitySchemes.s.flows.implicit.scopes.x"},
		{"security scopes must be strings", head + `"security":[{"a":[1]}]}`, "security.0.a.0"},
		{"paths must be an object", head + `"paths":[]}`, "paths"},
		{"bool field with a string", head + `"components":{"schemas":{"A":{"deprecated":"yes"}}}}`, "components.schemas.A.deprecated"},
		{"externalDocs without url", head + `"externalDocs":{}}`, "externalDocs.url"},
		{"a boolean is not a Schema | Reference", head + `"components":{"schemas":{"A":true}}}`, "components.schemas.A"},
		{"schema constraint multipleOf", head + `"components":{"schemas":{"A":{"multipleOf":0}}}}`, "components.schemas.A.multipleOf"},
		{"schema constraint minLength", head + `"components":{"schemas":{"A":{"minLength":-1}}}}`, "components.schemas.A.minLength"},
		{"webhook path item is not an object", head + `"webhooks":{"w":1}}`, "webhooks.w"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := decode(t, tt.in)
			var de *DecodeError
			if !errors.As(err, &de) {
				t.Fatalf("want *DecodeError, got %v", err)
			}
			if de.Path != tt.path {
				t.Errorf("path = %q, want %q (%v)", de.Path, tt.path, err)
			}
		})
	}
}

func TestDecodeSyntaxErrors(t *testing.T) {
	t.Parallel()
	for _, in := range []string{``, `{`, `{"openapi":NaN}`, `{"a":1,}`, "\xff"} {
		if _, err := decode(t, in); err == nil {
			t.Errorf("decode(%q): want an error", in)
		}
	}
}

// The typed-or-verbatim choices, null members, duplicate keys and the Reference
// fallbacks are covered by testdata/decode_*.in.json, whose goldens come from
// FastAPI (TestGoldenRoundTrip).

func TestDecodeFailureLeavesTargetUntouched(t *testing.T) {
	t.Parallel()
	d := &Document{OpenAPI: "keep"}
	if err := d.UnmarshalJSON([]byte(`{"openapi":"3.1.0"}`)); err == nil {
		t.Fatal("want an error")
	}
	if d.OpenAPI != "keep" {
		t.Errorf("failed decode modified the target: %q", d.OpenAPI)
	}
}

func TestDecodeErrorMentionsPath(t *testing.T) {
	t.Parallel()
	_, err := decode(t, head+`"components":{"schemas":{"A":{"minimum":"x"}}}}`)
	if err == nil || !strings.Contains(err.Error(), "components.schemas.A.minimum") {
		t.Errorf("error %v does not name the member", err)
	}
}
