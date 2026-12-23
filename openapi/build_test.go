package openapi

import (
	"bytes"
	"os"
	"testing"
)

func readGolden(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name + ".golden.json")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func extra(kv ...any) *Map[any] {
	m := NewMap[any](len(kv) / 2)
	for i := 0; i < len(kv); i += 2 {
		m.Set(kv[i].(string), kv[i+1])
	}
	return m
}

// TestBuiltDocumentsMatchGolden builds the documents with the Go structs and
// compares the bytes with what FastAPI produced for the equivalent input.
func TestBuiltDocumentsMatchGolden(t *testing.T) {
	t.Parallel()
	info := &Info{Title: "t", Version: "1"}
	cases := map[string]*Document{
		"minimal": {OpenAPI: "3.1.0", Info: info},
		"info_servers": {
			OpenAPI: "3.1.0",
			Info: &Info{
				Title:          "My API",
				Summary:        "sum",
				Description:    "Ünï   <b>&amp;</b> \u0001 \"q\" \\ / \n\t",
				TermsOfService: "http://example.com/terms/",
				Contact:        &Contact{Name: "Deadpoolio", URL: "http://x-force.example.com/contact/", Email: "a@example.com"},
				License: &License{Name: "Apache 2.0", Identifier: "Apache-2.0",
					URL: "https://www.apache.org/licenses/LICENSE-2.0.html", Extra: extra("x-l", nil)},
				Version: "1.0.0",
				Extra:   extra("x-logo", extra("url", "https://example.com/logo.png", "altText", nil)),
			},
			JSONSchemaDialect: "https://json-schema.org/draft/2020-12/schema",
			Servers: []*Server{
				{URL: "http://localhost:8000", Description: "local"},
				{URL: "/sub"},
				{
					URL: "https://{env}.example.com:{port}",
					Variables: NewMap[*ServerVariable](2).
						Set("env", &ServerVariable{Enum: []string{"prod", "dev"}, Default: "prod", Description: "env"}).
						Set("port", &ServerVariable{Default: "443"}),
					Extra: extra("x-s", 1),
				},
			},
			Tags: []*Tag{
				{Name: "one", Description: "tag one", Extra: extra("x-tag", true),
					ExternalDocs: &ExternalDocumentation{Description: "d", URL: "HTTP://Example.COM:80"}},
				{Name: "two"},
			},
			ExternalDocs: &ExternalDocumentation{Description: "Docs", URL: "https://docs.example.com"},
			Extra:        extra("x-top", extra("b", nil, "a", []any{int64(1), nil, extra("z", nil)})),
		},
		"security_schemes": {
			OpenAPI: "3.1.0", Info: info,
			Components: &Components{SecuritySchemes: NewMap[SecurityScheme](6).
				Set("ApiKey", &APIKey{Description: "key", In: APIKeyInHeader, Name: "X-API-Key"}).
				Set("Basic", &HTTPBase{Scheme: "basic"}).
				Set("Bearer", &HTTPBearer{Description: "jwt", BearerFormat: "JWT"}).
				Set("OAuth2", &OAuth2{Description: "oauth", Flows: &OAuthFlows{
					// Declared out of order on purpose: the output order is fixed.
					AuthorizationCode: &OAuthFlow{RefreshURL: "r", AuthorizationURL: "a", TokenURL: "t",
						Scopes: NewMap[string](2).Set("read", "Read").Set("write", "Write")},
					ClientCredentials: &OAuthFlow{TokenURL: "tok", Scopes: NewMap[string](1).Set("x", "X")},
					Implicit:          &OAuthFlow{AuthorizationURL: "https://a.example.com", TokenURL: "ignored", Scopes: NewMap[string](1).Set("me", "Me")},
					Password:          &OAuthFlow{TokenURL: "token", AuthorizationURL: "ignored"},
				}}).
				Set("Oidc", &OpenIdConnect{OpenIDConnectURL: "https://o.example.com/.well-known/openid-configuration"}).
				Set("Ref", &Reference{Ref: "#/components/securitySchemes/ApiKey"})},
		},
		"webhooks_callbacks": {
			OpenAPI: "3.1.0", Info: info,
			Webhooks: NewMap[*PathItem](2).
				Set("newItem", &PathItem{Post: &Operation{
					Summary: "New",
					RequestBody: &RequestBody{Required: Ptr(true), Content: NewMap[*MediaType](1).
						Set("application/json", &MediaType{Schema: &Schema{Ref: "#/components/schemas/Item"}})},
					Responses: NewMap[any](1).Set("200", &Response{Description: "ok"}),
				}}).
				Set("ref", &PathItem{Ref: "#/components/pathItems/p"}),
			Security: []SecurityRequirement{
				NewMap[[]string](1).Set("b", []string{"x"}),
				NewMap[[]string](1).Set("a", []string{}),
			},
		},
		"floats": {
			OpenAPI: "3.1.0", Info: info,
			Components: &Components{Schemas: NewMap[*Schema](2).
				Set("Floats", &Schema{
					Type:             Type("number"),
					Const:            1e16,
					MultipleOf:       Ptr(0.1),
					Maximum:          Ptr(1e20),
					ExclusiveMaximum: Ptr(1e20),
					Minimum:          Ptr(-5.0),
					ExclusiveMinimum: Ptr(1e-5),
					Default:          1.0,
					Examples:         []any{int64(1), 1.5, 1e-7, bigInt(t, "123456789012345680000"), 0.0001, 1e15, negZero()},
					Example:          3.0,
				}).
				Set("Big", &Schema{Maximum: Ptr(1.5e300), Minimum: Ptr(-1e-300), MultipleOf: Ptr(123456789.0),
					Default: bigInt(t, "12345678901234567890123")})},
		},
	}
	for name, doc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := doc.AppendJSON(nil)
			if err != nil {
				t.Fatal(err)
			}
			if want := readGolden(t, name); !bytes.Equal(got, want) {
				t.Errorf("built document differs from the FastAPI golden\n got: %s\nwant: %s", got, want)
			}
		})
	}
}
