package security_test

import (
	"context"
	"crypto/subtle"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/security"
)

type exampleKey string

// With DisableAutoError the empty string means "not authenticated" (FastAPI: None), so
// test for non-empty before comparing: crypto/subtle.ConstantTimeCompare returns 1 for two
// empty values, so an unset configured key would match a request that sent no header. A real
// program also refuses to start when the configured key is empty.
func ExampleAPIKeyHeader_optional() {
	configured := "" // an unset configuration
	app := fastapi.New()
	fastapi.ProvideSecurity(app, security.APIKeyHeader[exampleKey]{Name: "X-API-Key", DisableAutoError: true})
	fastapi.Get(app, "/", func(_ context.Context, in struct {
		Key exampleKey `security:""`
	}) (string, error) {
		switch {
		case in.Key != "" && subtle.ConstantTimeCompare([]byte(in.Key), []byte(configured)) == 1:
			return "admin", nil
		case in.Key == "":
			return "anonymous", nil
		}
		return "unknown key", nil
	}, fastapi.Name("root"))

	for _, key := range []string{"", "secret"} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		if key != "" {
			r.Header.Set("X-API-Key", key)
		}
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, r)
		fmt.Printf("%q: %s\n", key, rec.Body)
	}
	// Output:
	// "": "anonymous"
	// "secret": "unknown key"
}

type exampleUser struct{ Name string }

// A `security:"scope"` tag declares the scope for OpenAPI and for SecurityScopes; the
// dependency that receives SecurityScopes checks it against what the token grants
// (FastAPI: the get_current_user of the oauth2-scopes tutorial).
func Example_scopes() {
	granted := map[string][]string{"alice-token": {"items"}, "bob-token": {"items", "read"}}
	app := fastapi.New()
	fastapi.ProvideSecurity(app, security.HTTPBearer{})
	fastapi.Provide(app, func(_ context.Context, in struct {
		Creds  *security.HTTPAuthorizationCredentials `security:""`
		Scopes fastapi.SecurityScopes
	}) (exampleUser, error) {
		have := granted[in.Creds.Credentials]
		for _, s := range in.Scopes.Scopes {
			if !slices.Contains(have, s) {
				e := fastapi.NewHTTPException(http.StatusUnauthorized, "Not enough permissions")
				e.Headers = map[string]string{"WWW-Authenticate": `Bearer scope="` + in.Scopes.ScopeStr() + `"`}
				return exampleUser{}, e
			}
		}
		return exampleUser{Name: in.Creds.Credentials}, nil
	})
	fastapi.Get(app, "/items", func(_ context.Context, in struct {
		User exampleUser `security:"items read"`
	}) (exampleUser, error) {
		return in.User, nil
	}, fastapi.Name("items"))

	for _, token := range []string{"alice-token", "bob-token"} {
		r := httptest.NewRequest(http.MethodGet, "/items", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, r)
		fmt.Println(rec.Code, rec.Header().Get("WWW-Authenticate"), rec.Body)
	}
	// Output:
	// 401 Bearer scope="items read" {"detail":"Not enough permissions"}
	// 200  {"name":"bob-token"}
}
