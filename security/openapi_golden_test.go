package security_test

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/security"
)

// The golden test of security in the OpenAPI document (P6-05): testdata/security_openapi_
// golden.json.gz holds the whole openapi.json that real FastAPI 0.168.4 builds for ten apps
// (testdata/gen_security_openapi_golden.py has the Python apps: docs_src/security/
// tutorial001, tutorial005's scopes and tutorial006, one app with every scheme class, and
// the shapes of tests/test_security_*.py, test_top_level_security_scheme_in_openapi.py and
// test_webhooks_security.py). The same apps are declared below, by case name, with the
// security package and typed handlers; App.OpenAPIJSON must equal FastAPI's bytes, so the
// order of every key, of the security requirements and of the scopes is checked too.

type soCase struct {
	Name    string `json:"name"`
	OpenAPI string `json:"openapi"`
}

func soLoad(t testing.TB) []soCase {
	t.Helper()
	f, err := os.Open("testdata/security_openapi_golden.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(gz)
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		FastAPI string   `json:"fastapi"`
		Cases   []soCase `json:"cases"`
	}
	if err := json.Unmarshal(data, &d); err != nil {
		t.Fatal(err)
	}
	if d.FastAPI != "0.168.4" {
		t.Fatalf("golden of FastAPI %s", d.FastAPI)
	}
	return d.Cases
}

func soFirstDiff(want, got string) string {
	n := min(len(want), len(got))
	i := 0
	for i < n && want[i] == got[i] {
		i++
	}
	lo := max(i-120, 0)
	hi := func(s string) int { return min(i+160, len(s)) }
	return "first difference at byte " + strconv.Itoa(i) + "\n want: ..." + want[lo:hi(want)] + "\n  got: ..." + got[lo:hi(got)]
}

// ---- models and credentials of the Python apps ------------------------------------

// Token and User are the pydantic models of tutorial005 (the schema titles are the names).
type Token struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
}

type User struct {
	Username string  `json:"username"`
	Email    *string `json:"email"`
	FullName *string `json:"full_name"`
	Disabled *bool   `json:"disabled"`
}

// Subscription is the webhook body.
type Subscription struct {
	Username   string  `json:"username"`
	MonthlyFee float64 `json:"monthly_fee"`
}

type (
	soTok1      string // tutorial001
	soTok5      string // tutorial005
	soCurrent   User   // get_current_user
	soActive    User   // get_current_active_user
	soAuthTok   string // authcode_scopes: oauth2_scheme
	soGetToken  string // authcode_scopes: get_token
	soMTok      string // merged_scopes
	soMOther    string
	soMChild    string
	soHeaderKey string
	soQueryKey  string
	soCookieKey string
	soAdminCred struct{ security.HTTPCredentials }
	soUserCred  struct{ security.HTTPCredentials }
	soDigest    struct{ security.HTTPCredentials }
	soOAuth2Tok string
	soPWB       string
	soCode      string
	soOIDC      string
)

// soGet registers a GET handler for the dependency C, which answers nothing.
func soGet[C any](r fastapi.Registrar, path, name string, opts ...fastapi.RouteOption) {
	fastapi.Get(r, path, func(_ context.Context, _ struct {
		C C `depends:""`
	}) (any, error) {
		return nil, nil
	}, append([]fastapi.RouteOption{fastapi.Name(name)}, opts...)...)
}

// soPlain registers a GET handler without input.
func soPlain(r fastapi.Registrar, method, path, name string, opts ...fastapi.RouteOption) {
	h := func(context.Context, struct{}) (any, error) { return nil, nil }
	opts = append([]fastapi.RouteOption{fastapi.Name(name)}, opts...)
	switch method {
	case http.MethodPost:
		fastapi.Post(r, path, h, opts...)
	default:
		fastapi.Get(r, path, h, opts...)
	}
}

func soPasswordScopes() []security.OAuth2Scope {
	return []security.OAuth2Scope{{Name: "read:users", Description: "Read the users"}, {Name: "write:users", Description: "Create users"}}
}

var soApps = map[string]func() *fastapi.App{
	"tutorial001": func() *fastapi.App {
		app := fastapi.New()
		fastapi.ProvideSecurity(app, security.OAuth2PasswordBearer[soTok1]{TokenURL: "token"})
		fastapi.Get(app, "/items/", func(_ context.Context, in struct {
			Token soTok1 `depends:""`
		}) (any, error) {
			return map[string]string{"token": string(in.Token)}, nil
		}, fastapi.Name("read_items"))
		return app
	},
	"tutorial005_scopes": func() *fastapi.App {
		app := fastapi.New()
		fastapi.ProvideSecurity(app, security.OAuth2PasswordBearer[soTok5]{
			TokenURL: "token",
			Scopes: []security.OAuth2Scope{
				{Name: "me", Description: "Read information about the current user."},
				{Name: "items", Description: "Read items."},
			},
		})
		// get_current_user(security_scopes: SecurityScopes, token: Depends(oauth2_scheme))
		fastapi.Provide(app, func(_ context.Context, in struct {
			Scopes fastapi.SecurityScopes
			Token  soTok5 `depends:""`
		}) (soCurrent, error) {
			return soCurrent{Username: string(in.Token)}, nil
		})
		// get_current_active_user(current_user: Security(get_current_user, scopes=["me"]))
		fastapi.Provide(app, func(_ context.Context, in struct {
			User soCurrent `security:"me"`
		}) (soActive, error) {
			return soActive(in.User), nil
		})
		fastapi.Post(app, "/token", func(_ context.Context, in struct {
			Form security.OAuth2PasswordRequestForm `depends:""`
		}) (Token, error) {
			return Token{AccessToken: in.Form.Username, TokenType: "bearer"}, nil
		}, fastapi.Name("login_for_access_token"))
		fastapi.Get(app, "/users/me/", func(_ context.Context, in struct {
			User soActive `depends:""`
		}) (User, error) {
			return User(in.User), nil
		}, fastapi.Name("read_users_me"))
		fastapi.Get(app, "/users/me/items/", func(_ context.Context, in struct {
			User soActive `security:"items"`
		}) (any, error) {
			return []map[string]string{{"item_id": "Foo", "owner": in.User.Username}}, nil
		}, fastapi.Name("read_own_items"))
		fastapi.Get(app, "/status/", func(_ context.Context, in struct {
			User soCurrent `depends:""`
		}) (any, error) {
			return map[string]string{"status": "ok"}, nil
		}, fastapi.Name("read_system_status"))
		return app
	},
	"tutorial006": func() *fastapi.App {
		app := fastapi.New()
		fastapi.ProvideSecurity(app, security.HTTPBasic{})
		fastapi.Get(app, "/users/me", func(_ context.Context, in struct {
			Credentials *security.HTTPBasicCredentials `depends:""`
		}) (any, error) {
			return map[string]string{"username": in.Credentials.Username, "password": in.Credentials.Password}, nil
		}, fastapi.Name("read_current_user"))
		return app
	},
	"all_classes": func() *fastapi.App {
		app := fastapi.New()
		fastapi.ProvideSecurity(app, security.APIKeyHeader[soHeaderKey]{Name: "X-API-Key"})
		fastapi.ProvideSecurity(app, security.APIKeyQuery[soQueryKey]{Name: "api_key", SchemeName: "MyQuery", Description: "A query key"})
		fastapi.ProvideSecurity(app, security.APIKeyCookie[soCookieKey]{Name: "session", DisableAutoError: true, SchemeName: "OptionalCookie"})
		fastapi.ProvideSecurity(app, security.DefaultHTTPBearer{BearerFormat: "JWT", Description: "A bearer token"})
		fastapi.ProvideSecurity(app, security.HTTPBasic{Realm: "Simple", Description: "Basic auth"})
		fastapi.ProvideSecurity(app, security.HTTPDigest[soDigest]{SchemeName: "MyDigest"})
		fastapi.ProvideSecurity(app, security.OAuth2[soOAuth2Tok]{Description: "All the flows", Flows: &security.OAuth2Flows{
			Implicit: &security.OAuth2Flow{
				AuthorizationURL: "https://example.com/auth",
				RefreshURL:       "https://example.com/refresh",
				Scopes:           []security.OAuth2Scope{{Name: "a", Description: "A"}},
			},
			Password:          &security.OAuth2Flow{TokenURL: "token", Scopes: soPasswordScopes()},
			ClientCredentials: &security.OAuth2Flow{TokenURL: "https://example.com/cc"},
			AuthorizationCode: &security.OAuth2Flow{
				AuthorizationURL: "https://example.com/auth",
				TokenURL:         "https://example.com/token",
				Scopes:           []security.OAuth2Scope{{Name: "b", Description: "B"}, {Name: "a", Description: "A"}},
			},
		}})
		fastapi.ProvideSecurity(app, security.OAuth2PasswordBearer[soPWB]{
			TokenURL: "token", Scopes: []security.OAuth2Scope{{Name: "me", Description: "Read me"}}, SchemeName: "MyPWB",
		})
		fastapi.ProvideSecurity(app, security.OAuth2AuthorizationCodeBearer[soCode]{
			AuthorizationURL: "https://example.com/auth",
			TokenURL:         "https://example.com/token",
			RefreshURL:       "https://example.com/refresh",
			Scopes:           []security.OAuth2Scope{{Name: "x", Description: "X"}},
			DisableAutoError: true,
			Description:      "Auth code",
		})
		fastapi.ProvideSecurity(app, security.OpenIDConnect[soOIDC]{
			OpenIDConnectURL: "https://example.com/.well-known/openid-configuration", Description: "OIDC",
		})
		soGet[soHeaderKey](app, "/apikey-header", "apikey_header")
		soGet[soQueryKey](app, "/apikey-query", "apikey_query")
		soGet[soCookieKey](app, "/apikey-cookie", "apikey_cookie")
		soGet[*security.HTTPAuthorizationCredentials](app, "/bearer", "bearer")
		soGet[*security.HTTPBasicCredentials](app, "/basic", "basic")
		soGet[*soDigest](app, "/digest", "digest")
		soGet[soOAuth2Tok](app, "/oauth2", "oauth2")
		soGet[soPWB](app, "/oauth2-password", "oauth2_password")
		soGet[soCode](app, "/oauth2-code", "oauth2_code")
		soGet[soOIDC](app, "/oidc", "oidc")
		return app
	},
	"authcode_scopes": func() *fastapi.App {
		app := fastapi.New(fastapi.Dependencies(fastapi.Dep[soGetToken]()))
		fastapi.ProvideSecurity(app, security.OAuth2AuthorizationCodeBearer[soAuthTok]{
			AuthorizationURL: "authorize",
			TokenURL:         "token",
			Scopes:           []security.OAuth2Scope{{Name: "read", Description: "Read access"}, {Name: "write", Description: "Write access"}},
		})
		fastapi.Provide(app, func(_ context.Context, in struct {
			Token soAuthTok `depends:""`
		}) (soGetToken, error) {
			return soGetToken(in.Token), nil
		})
		soPlain(app, "GET", "/", "root")
		soPlain(app, "GET", "/with-oauth2-scheme", "read_with_oauth2_scheme",
			fastapi.Dependencies(fastapi.Security[soAuthTok]("read", "write")))
		soPlain(app, "GET", "/with-get-token", "read_with_get_token",
			fastapi.Dependencies(fastapi.Security[soGetToken]("read", "write")))
		router := fastapi.NewRouter(fastapi.Dependencies(fastapi.Security[soAuthTok]("read")))
		soGet[soAuthTok](router, "/items/", "read_items")
		fastapi.Post(router, "/items/", func(_ context.Context, in struct {
			Token soAuthTok `security:"read write"`
		}) (any, error) {
			return nil, nil
		}, fastapi.Name("create_item"))
		app.IncludeRouter(router)
		return app
	},
	"top_level": func() *fastapi.App {
		app := fastapi.New()
		fastapi.ProvideSecurity(app, security.DefaultHTTPBearer{})
		soPlain(app, "GET", "/", "get_root", fastapi.Dependencies(fastapi.Dep[*security.HTTPAuthorizationCredentials]()))
		return app
	},
	"webhooks": func() *fastapi.App {
		app := fastapi.New()
		fastapi.ProvideSecurity(app, security.DefaultHTTPBearer{})
		fastapi.Post(app.Webhooks(), "new-subscription", func(_ context.Context, _ struct {
			Body  Subscription                           `body:""`
			Token *security.HTTPAuthorizationCredentials `security:""`
		}) (any, error) {
			return nil, nil
		}, fastapi.Name("new_subscription"), fastapi.Description("When a user subscribes."))
		fastapi.Get(app, "/ping", func(_ context.Context, _ struct {
			Token *security.HTTPAuthorizationCredentials `security:""`
		}) (any, error) {
			return nil, nil
		}, fastapi.Name("ping"))
		return app
	},
	"two_bearers": func() *fastapi.App {
		app := fastapi.New()
		fastapi.ProvideSecurity(app, security.HTTPBearer[soAdminCred]{SchemeName: "Admin", BearerFormat: "JWT"})
		fastapi.ProvideSecurity(app, security.HTTPBearer[soUserCred]{SchemeName: "User"})
		soGet[*soAdminCred](app, "/admin", "admin_area")
		soGet[*soUserCred](app, "/user", "user_area")
		fastapi.Get(app, "/both", func(_ context.Context, _ struct {
			A *soAdminCred `security:""`
			U *soUserCred  `security:""`
		}) (any, error) {
			return nil, nil
		}, fastapi.Name("both"))
		soPlain(app, "GET", "/public", "public")
		return app
	},
	"bearer_and_digest": func() *fastapi.App {
		app := fastapi.New()
		fastapi.ProvideSecurity(app, security.DefaultHTTPBearer{})
		fastapi.ProvideSecurity(app, security.HTTPDigest[soDigest]{})
		soGet[*security.HTTPAuthorizationCredentials](app, "/b", "b")
		soGet[*soDigest](app, "/d", "d")
		return app
	},
	"merged_scopes": func() *fastapi.App {
		app := fastapi.New(fastapi.Dependencies(fastapi.Security[soMTok]("a")))
		fastapi.ProvideSecurity(app, security.OAuth2PasswordBearer[soMTok]{
			TokenURL: "token",
			Scopes: []security.OAuth2Scope{
				{Name: "a", Description: "A"}, {Name: "b", Description: "B"}, {Name: "c", Description: "C"}, {Name: "d", Description: "D"},
			},
		})
		fastapi.ProvideSecurity(app, security.APIKeyHeader[soMOther]{Name: "X-Other", SchemeName: "Other"})
		fastapi.Provide(app, func(_ context.Context, in struct {
			Token soMTok `security:"b"`
		}) (soMChild, error) {
			return soMChild(in.Token), nil
		})
		router := fastapi.NewRouter(fastapi.Dependencies(fastapi.Security[soMOther]("router")))
		fastapi.Get(router, "/x", func(_ context.Context, _ struct {
			T soMChild `security:"d"`
		}) (any, error) {
			return nil, nil
		}, fastapi.Name("x"), fastapi.Dependencies(fastapi.Security[soMTok]("c", "a")))
		soPlain(router, "GET", "/y", "y")
		app.IncludeRouter(router, fastapi.Prefix("/r"), fastapi.Dependencies(fastapi.Security[soMTok]("b")))
		soGet[soMChild](app, "/z", "z")
		return app
	},
}

func TestOpenAPIGolden(t *testing.T) {
	t.Parallel()
	cases := soLoad(t)
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			mk, ok := soApps[c.Name]
			if !ok {
				t.Fatalf("no Go app for the golden case %q", c.Name)
			}
			app := mk()
			if err := app.Build(); err != nil {
				t.Fatalf("Build: %v", err)
			}
			got, err := app.OpenAPIJSON()
			if err != nil {
				t.Fatalf("OpenAPIJSON: %v", err)
			}
			if string(got) != c.OpenAPI {
				t.Fatalf("OpenAPI differs from FastAPI's\n%s", soFirstDiff(c.OpenAPI, string(got)))
			}
		})
	}
}

// TestOpenAPIGoldenCases keeps the Go apps and the golden in step.
func TestOpenAPIGoldenCases(t *testing.T) {
	t.Parallel()
	var names []string
	for _, c := range soLoad(t) {
		names = append(names, c.Name)
	}
	for name := range soApps {
		if !slices.Contains(names, name) {
			t.Errorf("the Go app %q has no golden case", name)
		}
	}
	if len(names) < 10 {
		t.Errorf("the golden has %d cases", len(names))
	}
}

// What FastAPI does not do: two different schemes under one name are a definition error
// (FastAPI documents the last one only). The same scheme object twice is not.
func TestOpenAPISchemeNameCollisionIsABuildError(t *testing.T) {
	t.Parallel()
	app := fastapi.New()
	// Both are named "HTTPBearer" (the default), but one has a bearerFormat.
	fastapi.ProvideSecurity(app, security.HTTPBearer[soAdminCred]{BearerFormat: "JWT"})
	fastapi.ProvideSecurity(app, security.HTTPBearer[soUserCred]{})
	soGet[*soAdminCred](app, "/admin", "admin_area")
	soGet[*soUserCred](app, "/user", "user_area")
	err := app.Build()
	if err == nil || !strings.Contains(err.Error(), `"HTTPBearer"`) || !strings.Contains(err.Error(), "SchemeName") {
		t.Fatalf("Build = %v, want the name collision", err)
	}

	// The same configuration is one scheme: no collision.
	app = fastapi.New()
	fastapi.ProvideSecurity(app, security.HTTPBearer[soAdminCred]{})
	fastapi.ProvideSecurity(app, security.HTTPBearer[soUserCred]{})
	soGet[*soAdminCred](app, "/admin", "admin_area")
	soGet[*soUserCred](app, "/user", "user_area")
	if err := app.Build(); err != nil {
		t.Fatalf("Build = %v", err)
	}
	b, err := app.OpenAPIJSON()
	if err != nil || strings.Count(string(b), `"HTTPBearer":{"type":"http"`) != 1 {
		t.Errorf("the scheme is not documented once: %s, %v", b, err)
	}
}
