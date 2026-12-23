package security

import (
	"context"
	"strings"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

// notImplemented is the panic value used by the P0-05 API stubs.
const notImplemented = "security: not implemented (P0-05 API stub)"

// Usage
//
// A scheme is registered as the provider of a named credential type with
// fastapi.ProvideSecurity, and consumed through `depends:""` or
// `security:"scope ..."` fields:
//
//	type Token string
//	fastapi.ProvideSecurity(app, security.OAuth2PasswordBearer[Token]{TokenURL: "token"})
//
//	func getCurrentUser(ctx context.Context, in struct {
//		Token  Token `security:"me"`
//		Scopes fastapi.SecurityScopes
//	}) (CurrentUser, error)
//
// Every scheme reports a missing credential as 401 {"detail":"Not
// authenticated"} with the WWW-Authenticate header FastAPI uses, unless
// DisableAutoError is set; then the zero value (or nil) is provided instead
// (FastAPI: auto_error=False returning None).

// OAuth2Scope is one OAuth2 scope and its description. Scopes are a slice to keep
// the order of the OpenAPI document.
type OAuth2Scope struct {
	Name        string
	Description string
}

// OAuth2PasswordBearer reads a bearer token from the Authorization header and
// documents the OAuth2 password flow (FastAPI: OAuth2PasswordBearer). T is the
// credential type provided to dependants.
type OAuth2PasswordBearer[T ~string] struct {
	TokenURL         string
	RefreshURL       string
	Scopes           []OAuth2Scope
	SchemeName       string // default "OAuth2PasswordBearer"
	Description      string
	DisableAutoError bool
}

// Authenticate implements fastapi.SecurityScheme.
func (s OAuth2PasswordBearer[T]) Authenticate(ctx context.Context, conn fastapi.HTTPConnection) (T, error) {
	panic(notImplemented)
}

// SecuritySchemeName implements fastapi.SecurityScheme.
func (s OAuth2PasswordBearer[T]) SecuritySchemeName() string {
	if s.SchemeName != "" {
		return s.SchemeName
	}
	return "OAuth2PasswordBearer"
}

// OpenAPISecurityScheme implements fastapi.SecurityScheme.
func (s OAuth2PasswordBearer[T]) OpenAPISecurityScheme() fastapi.SecuritySchemeObject {
	panic(notImplemented)
}

// OAuth2AuthorizationCodeBearer reads a bearer token and documents the OAuth2
// authorization code flow (FastAPI: OAuth2AuthorizationCodeBearer).
type OAuth2AuthorizationCodeBearer[T ~string] struct {
	AuthorizationURL string
	TokenURL         string
	RefreshURL       string
	Scopes           []OAuth2Scope
	SchemeName       string
	Description      string
	DisableAutoError bool
}

// Authenticate implements fastapi.SecurityScheme.
func (s OAuth2AuthorizationCodeBearer[T]) Authenticate(ctx context.Context, conn fastapi.HTTPConnection) (T, error) {
	panic(notImplemented)
}

// SecuritySchemeName implements fastapi.SecurityScheme.
func (s OAuth2AuthorizationCodeBearer[T]) SecuritySchemeName() string { panic(notImplemented) }

// OpenAPISecurityScheme implements fastapi.SecurityScheme.
func (s OAuth2AuthorizationCodeBearer[T]) OpenAPISecurityScheme() fastapi.SecuritySchemeObject {
	panic(notImplemented)
}

// OAuth2PasswordRequestForm is a struct dependency that reads the OAuth2
// password grant form (FastAPI: OAuth2PasswordRequestForm). Use it as a field
// tagged depends:
//
//	Form security.OAuth2PasswordRequestForm `depends:""`
type OAuth2PasswordRequestForm struct {
	GrantType    *string `form:"grant_type" pattern:"^password$"`
	Username     string  `form:"username"`
	Password     string  `form:"password" format:"password"`
	Scope        string  `form:"scope" default:""`
	ClientID     *string `form:"client_id"`
	ClientSecret *string `form:"client_secret" format:"password"`
	// Scopes is Scope split on spaces; filled by Resolve.
	Scopes []string
}

// Resolve implements fastapi.ResolveHook.
func (f *OAuth2PasswordRequestForm) Resolve(ctx context.Context) error {
	f.Scopes = strings.Fields(f.Scope)
	return nil
}

// OAuth2PasswordRequestFormStrict is OAuth2PasswordRequestForm with a required
// grant_type (FastAPI: OAuth2PasswordRequestFormStrict).
type OAuth2PasswordRequestFormStrict struct {
	GrantType    string  `form:"grant_type" pattern:"^password$"`
	Username     string  `form:"username"`
	Password     string  `form:"password" format:"password"`
	Scope        string  `form:"scope" default:""`
	ClientID     *string `form:"client_id"`
	ClientSecret *string `form:"client_secret" format:"password"`
	Scopes       []string
}

// Resolve implements fastapi.ResolveHook.
func (f *OAuth2PasswordRequestFormStrict) Resolve(ctx context.Context) error {
	f.Scopes = strings.Fields(f.Scope)
	return nil
}

// GetAuthorizationSchemeParam splits an Authorization header value into scheme
// and parameter (FastAPI: fastapi.security.utils.get_authorization_scheme_param).
func GetAuthorizationSchemeParam(authorization string) (scheme, param string) {
	scheme, param, _ = strings.Cut(authorization, " ")
	return scheme, strings.TrimSpace(param)
}

var (
	_ fastapi.SecurityScheme[string] = OAuth2PasswordBearer[string]{}
	_ fastapi.SecurityScheme[string] = OAuth2AuthorizationCodeBearer[string]{}
	_ fastapi.ResolveHook            = (*OAuth2PasswordRequestForm)(nil)
)
