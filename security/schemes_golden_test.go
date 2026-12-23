package security_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/security"
)

// The golden endpoints of P6-02..P6-04: the rest of the schemes, the OAuth2 password
// request forms and the scopes. The Python app is make_more() of
// testdata/gen_security_golden.py; golden_test.go replays its requests and compares the
// answers, the securitySchemes and the operations' security.

type sgTok string

// sgStrOut is {"value": ...} of the Python endpoints of the string schemes.
type sgStrOut struct {
	Value *string `json:"value"`
}

type sgBasicOut struct {
	Basic *security.HTTPBasicCredentials `json:"basic"`
}

type sgDigestOut = sgBearerOut

// sgStr mounts a scheme that provides a string. optional marks a scheme with
// DisableAutoError: the zero value cannot tell "" from None, so the Python endpoint
// answers null for both and so does this one.
func sgStr[T ~string](path string, s fastapi.SecurityScheme[T], optional bool) sgEndpoint {
	return sgEndpoint{path: path, scheme: s, register: func(app *fastapi.App) {
		fastapi.ProvideSecurity(app, s)
		fastapi.Get(app, "/", func(_ context.Context, in struct {
			V T `security:""`
		}) (sgStrOut, error) {
			v := string(in.V)
			if optional && v == "" {
				return sgStrOut{}, nil
			}
			return sgStrOut{Value: &v}, nil
		}, fastapi.Name("endpoint"))
	}}
}

func sgBasic(path string, s security.HTTPBasic) sgEndpoint {
	return sgEndpoint{path: path, scheme: s, register: func(app *fastapi.App) {
		fastapi.ProvideSecurity(app, s)
		fastapi.Get(app, "/", func(_ context.Context, in struct {
			Creds *security.HTTPBasicCredentials `security:""`
		}) (sgBasicOut, error) {
			return sgBasicOut{Basic: in.Creds}, nil
		}, fastapi.Name("endpoint"))
	}}
}

func sgDigest(path string, s security.DefaultHTTPDigest) sgEndpoint {
	return sgEndpoint{path: path, scheme: s, register: func(app *fastapi.App) {
		fastapi.ProvideSecurity(app, s)
		fastapi.Get(app, "/", func(_ context.Context, in struct {
			Creds *security.HTTPAuthorizationCredentials `security:""`
		}) (sgDigestOut, error) {
			if in.Creds == nil {
				return sgDigestOut{}, nil
			}
			return sgDigestOut{Scheme: &in.Creds.Scheme, Credentials: &in.Creds.Credentials}, nil
		}, fastapi.Name("endpoint"))
	}}
}

// sgFormOut is the dict of the Python login endpoints.
type sgFormOut struct {
	GrantType    *string  `json:"grant_type"`
	Username     string   `json:"username"`
	Password     string   `json:"password"`
	Scopes       []string `json:"scopes"`
	ClientID     *string  `json:"client_id"`
	ClientSecret *string  `json:"client_secret"`
}

func sgLogin(path string, mount func(app *fastapi.App)) sgEndpoint {
	return sgEndpoint{path: path, route: path, register: mount}
}

func sgFormEndpoints() []sgEndpoint {
	return []sgEndpoint{
		sgLogin("/login", func(app *fastapi.App) {
			fastapi.Post(app, "/login", func(_ context.Context, in struct {
				Form security.OAuth2PasswordRequestForm `depends:""`
			}) (any, error) {
				f := in.Form
				return sgFormOut{f.GrantType, f.Username, f.Password, f.Scopes(), f.ClientID, f.ClientSecret}, nil
			}, fastapi.Name("login"))
		}),
		sgLogin("/login-strict", func(app *fastapi.App) {
			fastapi.Post(app, "/login-strict", func(_ context.Context, in struct {
				Form security.OAuth2PasswordRequestFormStrict `depends:""`
			}) (any, error) {
				f := in.Form
				return sgFormOut{&f.GrantType, f.Username, f.Password, f.Scopes(), f.ClientID, f.ClientSecret}, nil
			}, fastapi.Name("login_strict"))
		}),
	}
}

type sgScopedUser struct {
	Scopes   []string `json:"scopes"`
	ScopeStr string   `json:"scope_str"`
	Token    string   `json:"token"`
}

type sgScopedToken string

func sgScopedEndpoints() []sgEndpoint {
	scoped := security.OAuth2PasswordBearer[sgScopedToken]{
		TokenURL: "token",
		Scopes: []security.OAuth2Scope{
			{Name: "me", Description: "Read information about the current user."},
			{Name: "items", Description: "Read items."},
		},
		SchemeName: "Scoped",
	}
	return []sgEndpoint{
		// get_user(sec: SecurityScopes, token = Security(scoped, scopes=["me"])) used by
		// Security(get_user, scopes=["items"]).
		{path: "/scoped", scheme: scoped, scopes: []string{"items", "me"}, register: func(app *fastapi.App) {
			fastapi.ProvideSecurity(app, scoped)
			fastapi.Provide(app, func(_ context.Context, in struct {
				Token  sgScopedToken `security:"me"`
				Scopes fastapi.SecurityScopes
			}) (sgScopedUser, error) {
				return sgScopedUser{Scopes: in.Scopes.Scopes, ScopeStr: in.Scopes.ScopeStr(), Token: string(in.Token)}, nil
			})
			fastapi.Get(app, "/", func(_ context.Context, in struct {
				User sgScopedUser `security:"items"`
			}) (sgScopedUser, error) {
				return in.User, nil
			}, fastapi.Name("scoped_endpoint"))
		}},
		{path: "/scoped-direct", scheme: scoped, scopes: []string{"me", "items"}, register: func(app *fastapi.App) {
			fastapi.ProvideSecurity(app, scoped)
			fastapi.Get(app, "/", func(_ context.Context, in struct {
				Token sgScopedToken `security:"me items me"`
			}) (sgStrOut, error) {
				v := string(in.Token)
				return sgStrOut{Value: &v}, nil
			}, fastapi.Name("scoped_direct"))
		}},
	}
}

func sgMoreEndpoints() []sgEndpoint {
	flows := func() *security.OAuth2Flows {
		return &security.OAuth2Flows{
			Implicit: &security.OAuth2Flow{
				AuthorizationURL: "https://example.com/auth",
				RefreshURL:       "https://example.com/refresh",
				Scopes:           []security.OAuth2Scope{{Name: "a", Description: "A"}},
			},
			Password: &security.OAuth2Flow{TokenURL: "token", Scopes: []security.OAuth2Scope{
				{Name: "read:users", Description: "Read the users"}, {Name: "write:users", Description: "Create users"},
			}},
			ClientCredentials: &security.OAuth2Flow{TokenURL: "https://example.com/cc"},
			AuthorizationCode: &security.OAuth2Flow{
				AuthorizationURL: "https://example.com/auth",
				TokenURL:         "https://example.com/token",
				Scopes:           []security.OAuth2Scope{{Name: "b", Description: "B"}, {Name: "a", Description: "A"}},
			},
		}
	}
	const oidcURL = "https://example.com/.well-known/openid-configuration"
	eps := []sgEndpoint{
		sgStr("/apikey-query", security.APIKeyQuery[sgTok]{Name: "api_key"}, false),
		sgStr("/apikey-query-noerror", security.APIKeyQuery[sgTok]{Name: "api_key", DisableAutoError: true, SchemeName: "OptionalQuery"}, true),
		sgStr("/apikey-query-described", security.APIKeyQuery[sgTok]{Name: "token", SchemeName: "MyQuery", Description: "A query key"}, false),
		sgStr("/apikey-cookie", security.APIKeyCookie[sgTok]{Name: "session"}, false),
		sgStr("/apikey-cookie-noerror", security.APIKeyCookie[sgTok]{Name: "session", DisableAutoError: true, SchemeName: "OptionalCookie"}, true),
		sgStr("/apikey-cookie-described", security.APIKeyCookie[sgTok]{Name: "sid", SchemeName: "MyCookie", Description: "A session"}, false),

		sgStr("/oauth2", security.OAuth2[sgTok]{Flows: &security.OAuth2Flows{
			Password: &security.OAuth2Flow{TokenURL: "token", Scopes: []security.OAuth2Scope{
				{Name: "read:users", Description: "Read the users"}, {Name: "write:users", Description: "Create users"},
			}},
		}}, false),
		sgStr("/oauth2-noerror", security.OAuth2[sgTok]{Flows: flows(), DisableAutoError: true, SchemeName: "OptionalOAuth2", Description: "All the flows"}, true),
		sgStr("/oauth2-noflows", security.OAuth2[sgTok]{SchemeName: "NoFlows"}, false),

		sgStr("/pwbearer", security.OAuth2PasswordBearer[sgTok]{TokenURL: "token"}, false),
		sgStr("/pwbearer-noerror", security.OAuth2PasswordBearer[sgTok]{TokenURL: "token", DisableAutoError: true, SchemeName: "OptionalPWB"}, true),
		sgStr("/pwbearer-described", security.OAuth2PasswordBearer[sgTok]{
			TokenURL:    "https://example.com/token",
			RefreshURL:  "https://example.com/refresh",
			Scopes:      []security.OAuth2Scope{{Name: "me", Description: "Read me"}, {Name: "items", Description: "Read items"}},
			Description: "The password flow",
			SchemeName:  "MyPWB",
		}, false),
		sgStr("/pwbearer-403", security.OAuth2PasswordBearer[sgTok]{TokenURL: "token", SchemeName: "PWB403", NotAuthenticatedError: sgForbidden}, false),

		sgStr("/acbearer", security.OAuth2AuthorizationCodeBearer[sgTok]{
			AuthorizationURL: "https://example.com/auth", TokenURL: "https://example.com/token",
		}, false),
		sgStr("/acbearer-noerror", security.OAuth2AuthorizationCodeBearer[sgTok]{
			AuthorizationURL: "https://example.com/auth",
			TokenURL:         "https://example.com/token",
			RefreshURL:       "https://example.com/refresh",
			Scopes:           []security.OAuth2Scope{{Name: "x", Description: "X"}},
			DisableAutoError: true,
			SchemeName:       "OptionalACB",
			Description:      "Auth code",
		}, true),

		sgStr("/oidc", security.OpenIDConnect[sgTok]{OpenIDConnectURL: oidcURL}, false),
		sgStr("/oidc-noerror", security.OpenIDConnect[sgTok]{OpenIDConnectURL: oidcURL, DisableAutoError: true, SchemeName: "OptionalOIDC", Description: "OIDC"}, true),

		sgBasic("/basic", security.HTTPBasic{}),
		sgBasic("/basic-realm", security.HTTPBasic{Realm: "Simple", SchemeName: "BasicRealm"}),
		sgBasic("/basic-noerror", security.HTTPBasic{DisableAutoError: true, SchemeName: "OptionalBasic"}),
		sgBasic("/basic-described", security.HTTPBasic{Realm: "my realm", SchemeName: "MyBasic", Description: "Basic auth"}),
		sgBasic("/basic-403", security.HTTPBasic{SchemeName: "Basic403", NotAuthenticatedError: sgForbidden}),

		sgDigest("/digest", security.DefaultHTTPDigest{}),
		sgDigest("/digest-noerror", security.DefaultHTTPDigest{DisableAutoError: true, SchemeName: "OptionalDigest"}),
		sgDigest("/digest-described", security.DefaultHTTPDigest{SchemeName: "MyDigest", Description: "Digest auth"}),
	}
	eps = append(eps, sgFormEndpoints()...)
	return append(eps, sgScopedEndpoints()...)
}

// The parts of openapi.json that the OAuth2 password request forms add (the request
// body schema Body_<operation>, the responses, the operationId) are the text FastAPI
// produced, member order included.
func TestGoldenFormOpenAPI(t *testing.T) {
	t.Parallel()
	d := sgLoad(t)
	for _, e := range sgFormEndpoints() {
		app := fastapi.New()
		e.register(app)
		if err := app.Build(); err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/openapi.json", nil))
		var doc struct {
			Paths      map[string]map[string]map[string]json.RawMessage `json:"paths"`
			Components struct {
				Schemas map[string]json.RawMessage `json:"schemas"`
			} `json:"components"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
			t.Fatal(err)
		}
		compact := func(raw json.RawMessage) string {
			var b bytes.Buffer
			if err := json.Compact(&b, raw); err != nil {
				t.Fatal(err)
			}
			return b.String()
		}
		post := doc.Paths[e.path]["post"]
		for _, member := range []string{"requestBody", "responses", "operationId"} {
			want, ok := d.OpenAPIPieces[e.path+"."+member]
			if !ok {
				t.Fatalf("no golden for %s.%s", e.path, member)
			}
			if got := compact(post[member]); got != want {
				t.Errorf("%s %s:\n got  %s\n want %s", e.path, member, got, want)
			}
		}
		checked := 0
		for name, raw := range doc.Components.Schemas {
			if !strings.HasPrefix(name, "Body_") {
				continue
			}
			checked++
			want, ok := d.OpenAPIPieces["schemas."+name]
			if !ok {
				t.Errorf("%s: schema %s is not in FastAPI's document", e.path, name)
				continue
			}
			if got := compact(raw); got != want {
				t.Errorf("schema %s:\n got  %s\n want %s", name, got, want)
			}
		}
		if checked != 1 {
			t.Errorf("%s: %d Body_ schemas, want 1", e.path, checked)
		}
	}
}
