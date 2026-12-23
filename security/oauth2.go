package security

import (
	"context"
	"strings"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/openapi"
)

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
// the order of the OpenAPI document. A name that is listed twice keeps its first position
// and takes the last description (a Python dict cannot hold it twice).
type OAuth2Scope struct {
	Name        string
	Description string
}

// OAuth2Flow is one OAuth2 flow of [OAuth2Flows] (FastAPI: OAuthFlowImplicit,
// OAuthFlowPassword, OAuthFlowClientCredentials and OAuthFlowAuthorizationCode, which
// are one type here). The flow it is stored in selects the URLs that are documented:
//
//	Implicit:          AuthorizationURL
//	Password:          TokenURL
//	ClientCredentials: TokenURL
//	AuthorizationCode: AuthorizationURL and TokenURL
//
// RefreshURL is optional in every flow and Scopes may be empty (documented as {}).
type OAuth2Flow struct {
	AuthorizationURL string
	TokenURL         string
	RefreshURL       string
	Scopes           []OAuth2Scope
}

// OAuth2Flows are the flows an [OAuth2] scheme documents (FastAPI: OAuthFlows). A nil flow
// is not documented.
type OAuth2Flows struct {
	Implicit          *OAuth2Flow
	Password          *OAuth2Flow
	ClientCredentials *OAuth2Flow
	AuthorizationCode *OAuth2Flow
}

// model is the OpenAPI OAuthFlows of f; a nil f has no flows ({}).
func (f *OAuth2Flows) model() *openapi.OAuthFlows {
	m := &openapi.OAuthFlows{}
	if f == nil {
		return m
	}
	m.Implicit = f.Implicit.model()
	m.Password = f.Password.model()
	m.ClientCredentials = f.ClientCredentials.model()
	m.AuthorizationCode = f.AuthorizationCode.model()
	return m
}

func (f *OAuth2Flow) model() *openapi.OAuthFlow {
	if f == nil {
		return nil
	}
	return &openapi.OAuthFlow{
		RefreshURL:       f.RefreshURL,
		Scopes:           scopeMap(f.Scopes),
		AuthorizationURL: f.AuthorizationURL,
		TokenURL:         f.TokenURL,
	}
}

// scopeMap is the ordered scopes dict of a flow ({} for none).
func scopeMap(scopes []OAuth2Scope) *openapi.Map[string] {
	m := openapi.NewMap[string](len(scopes))
	for _, s := range scopes {
		m.Set(s.Name, s.Description)
	}
	return m
}

// oauth2Challenge is the WWW-Authenticate value of every OAuth2 scheme and OpenID Connect
// (FastAPI: make_not_authenticated_error).
const oauth2Challenge = "Bearer"

// bearerToken is the shared part of OAuth2PasswordBearer and OAuth2AuthorizationCodeBearer:
// FastAPI's `if not authorization or scheme.lower() != "bearer"` fails, else the parameter of the
// header (which may be empty: "Authorization: Bearer" is not an error there).
func bearerToken(conn fastapi.HTTPConnection) (token string, ok bool) {
	authorization := authorizationHeader(conn)
	scheme, param := GetAuthorizationSchemeParam(authorization)
	if authorization == "" || !asciiLowerEqual(scheme, "bearer") {
		return "", false
	}
	return param, true
}

// wholeHeader is the shared part of OAuth2 and OpenIDConnect: the Authorization header as
// it is, whatever its scheme, and ok false when it is missing or empty.
func wholeHeader(conn fastapi.HTTPConnection) (value string, ok bool) {
	value = authorizationHeader(conn)
	return value, value != ""
}

// OAuth2 reads the Authorization header and documents any OAuth2 flows (FastAPI: OAuth2).
// T is the credential type provided to dependants: the whole header value, with whatever
// scheme it has ("Bearer abc" is provided as "Bearer abc"); use [OAuth2PasswordBearer] or
// [OAuth2AuthorizationCodeBearer] to get the token alone.
//
// A missing or empty header is 401 {"detail":"Not authenticated"} with WWW-Authenticate:
// Bearer, or the zero value of T with DisableAutoError (where "" means "not authenticated").
// Nothing is checked about the value: the dependant must validate it.
type OAuth2[T ~string] struct {
	Flows       *OAuth2Flows // nil documents no flows ({})
	SchemeName  string       // default "OAuth2"
	Description string
	// DisableAutoError provides the zero value instead of failing (FastAPI:
	// auto_error=False).
	DisableAutoError bool
	// NotAuthenticatedError builds the error returned when there is no header; see
	// [HTTPBearer.NotAuthenticatedError].
	NotAuthenticatedError func() *fastapi.HTTPException
}

// MakeNotAuthenticatedError returns the error of a request without credentials (FastAPI:
// make_not_authenticated_error): NotAuthenticatedError() when set, else 401 "Not
// authenticated" with WWW-Authenticate: Bearer.
func (s OAuth2[T]) MakeNotAuthenticatedError() *fastapi.HTTPException {
	return notAuthenticatedOr(s.NotAuthenticatedError, oauth2Challenge)
}

// Authenticate implements fastapi.SecurityScheme.
func (s OAuth2[T]) Authenticate(ctx context.Context, conn fastapi.HTTPConnection) (T, error) {
	v, ok := wholeHeader(conn)
	if !ok {
		if s.DisableAutoError {
			return "", nil
		}
		return "", s.MakeNotAuthenticatedError()
	}
	return T(v), nil
}

// SecuritySchemeName implements fastapi.SecurityScheme.
func (s OAuth2[T]) SecuritySchemeName() string { return schemeName(s.SchemeName, "OAuth2") }

// OpenAPISecurityScheme implements fastapi.SecurityScheme: {"type": "oauth2", "flows": ...}
// (FastAPI: openapi.models.OAuth2).
func (s OAuth2[T]) OpenAPISecurityScheme() fastapi.SecuritySchemeObject {
	return &openapi.OAuth2{Description: s.Description, Flows: s.Flows.model()}
}

// OAuth2PasswordBearer reads a bearer token from the Authorization header and
// documents the OAuth2 password flow (FastAPI: OAuth2PasswordBearer). T is the
// credential type provided to dependants: the token, without the "Bearer " prefix.
//
// A missing header or one with another scheme ("bearer" is compared case-insensitively) is
// 401 {"detail":"Not authenticated"} with WWW-Authenticate: Bearer, or the zero value of T
// with DisableAutoError (where "" means "not authenticated").
//
// Beware, as in FastAPI: "Authorization: Bearer" with no token is not an error; the token
// is "". The scheme checks the form of the header only, never the token, so the dependant
// must validate it, and must treat the empty token as invalid (a validator that compares
// the token to a stored value must not match an empty stored value).
//
// Compare tokens with crypto/subtle.ConstantTimeCompare, not ==, when they are looked up by
// value; a signed token (JWT) is verified with its own constant-time check (hmac.Equal).
type OAuth2PasswordBearer[T ~string] struct {
	TokenURL    string
	RefreshURL  string
	Scopes      []OAuth2Scope
	SchemeName  string // default "OAuth2PasswordBearer"
	Description string
	// DisableAutoError provides the zero value instead of failing (FastAPI:
	// auto_error=False).
	DisableAutoError bool
	// NotAuthenticatedError builds the error returned when there is no bearer header; see
	// [HTTPBearer.NotAuthenticatedError].
	NotAuthenticatedError func() *fastapi.HTTPException
}

// MakeNotAuthenticatedError returns the error of a request without a bearer token (FastAPI:
// make_not_authenticated_error): NotAuthenticatedError() when set, else 401 "Not
// authenticated" with WWW-Authenticate: Bearer.
func (s OAuth2PasswordBearer[T]) MakeNotAuthenticatedError() *fastapi.HTTPException {
	return notAuthenticatedOr(s.NotAuthenticatedError, oauth2Challenge)
}

// Authenticate implements fastapi.SecurityScheme.
func (s OAuth2PasswordBearer[T]) Authenticate(ctx context.Context, conn fastapi.HTTPConnection) (T, error) {
	token, ok := bearerToken(conn)
	if !ok {
		if s.DisableAutoError {
			return "", nil
		}
		return "", s.MakeNotAuthenticatedError()
	}
	return T(token), nil
}

// SecuritySchemeName implements fastapi.SecurityScheme.
func (s OAuth2PasswordBearer[T]) SecuritySchemeName() string {
	return schemeName(s.SchemeName, "OAuth2PasswordBearer")
}

// OpenAPISecurityScheme implements fastapi.SecurityScheme: an oauth2 scheme with the
// password flow.
func (s OAuth2PasswordBearer[T]) OpenAPISecurityScheme() fastapi.SecuritySchemeObject {
	flows := &OAuth2Flows{Password: &OAuth2Flow{TokenURL: s.TokenURL, RefreshURL: s.RefreshURL, Scopes: s.Scopes}}
	return &openapi.OAuth2{Description: s.Description, Flows: flows.model()}
}

// OAuth2AuthorizationCodeBearer reads a bearer token and documents the OAuth2
// authorization code flow (FastAPI: OAuth2AuthorizationCodeBearer). It reads the header
// exactly as [OAuth2PasswordBearer] does, including the warning there about an empty token.
type OAuth2AuthorizationCodeBearer[T ~string] struct {
	AuthorizationURL string
	TokenURL         string
	RefreshURL       string
	Scopes           []OAuth2Scope
	SchemeName       string // default "OAuth2AuthorizationCodeBearer"
	Description      string
	// DisableAutoError provides the zero value instead of failing (FastAPI:
	// auto_error=False).
	DisableAutoError bool
	// NotAuthenticatedError builds the error returned when there is no bearer header; see
	// [HTTPBearer.NotAuthenticatedError].
	NotAuthenticatedError func() *fastapi.HTTPException
}

// MakeNotAuthenticatedError returns the error of a request without a bearer token (FastAPI:
// make_not_authenticated_error): NotAuthenticatedError() when set, else 401 "Not
// authenticated" with WWW-Authenticate: Bearer.
func (s OAuth2AuthorizationCodeBearer[T]) MakeNotAuthenticatedError() *fastapi.HTTPException {
	return notAuthenticatedOr(s.NotAuthenticatedError, oauth2Challenge)
}

// Authenticate implements fastapi.SecurityScheme.
func (s OAuth2AuthorizationCodeBearer[T]) Authenticate(ctx context.Context, conn fastapi.HTTPConnection) (T, error) {
	token, ok := bearerToken(conn)
	if !ok {
		if s.DisableAutoError {
			return "", nil
		}
		return "", s.MakeNotAuthenticatedError()
	}
	return T(token), nil
}

// SecuritySchemeName implements fastapi.SecurityScheme.
func (s OAuth2AuthorizationCodeBearer[T]) SecuritySchemeName() string {
	return schemeName(s.SchemeName, "OAuth2AuthorizationCodeBearer")
}

// OpenAPISecurityScheme implements fastapi.SecurityScheme: an oauth2 scheme with the
// authorization code flow.
func (s OAuth2AuthorizationCodeBearer[T]) OpenAPISecurityScheme() fastapi.SecuritySchemeObject {
	flows := &OAuth2Flows{AuthorizationCode: &OAuth2Flow{
		AuthorizationURL: s.AuthorizationURL, TokenURL: s.TokenURL, RefreshURL: s.RefreshURL, Scopes: s.Scopes,
	}}
	return &openapi.OAuth2{Description: s.Description, Flows: flows.model()}
}

// OpenIDConnect documents an OpenID Connect discovery URL and reads the
// Authorization header (FastAPI: OpenIdConnect; the default scheme name stays
// "OpenIdConnect"). T is the credential type provided to dependants: the whole header
// value, with whatever scheme it has, as for [OAuth2].
//
// A missing or empty header is 401 {"detail":"Not authenticated"} with WWW-Authenticate:
// Bearer, or the zero value of T with DisableAutoError. The token is not validated.
type OpenIDConnect[T ~string] struct {
	OpenIDConnectURL string
	SchemeName       string // default "OpenIdConnect"
	Description      string
	// DisableAutoError provides the zero value instead of failing (FastAPI:
	// auto_error=False).
	DisableAutoError bool
	// NotAuthenticatedError builds the error returned when there is no header; see
	// [HTTPBearer.NotAuthenticatedError].
	NotAuthenticatedError func() *fastapi.HTTPException
}

// MakeNotAuthenticatedError returns the error of a request without credentials (FastAPI:
// make_not_authenticated_error): NotAuthenticatedError() when set, else 401 "Not
// authenticated" with WWW-Authenticate: Bearer.
func (s OpenIDConnect[T]) MakeNotAuthenticatedError() *fastapi.HTTPException {
	return notAuthenticatedOr(s.NotAuthenticatedError, oauth2Challenge)
}

// Authenticate implements fastapi.SecurityScheme.
func (s OpenIDConnect[T]) Authenticate(ctx context.Context, conn fastapi.HTTPConnection) (T, error) {
	v, ok := wholeHeader(conn)
	if !ok {
		if s.DisableAutoError {
			return "", nil
		}
		return "", s.MakeNotAuthenticatedError()
	}
	return T(v), nil
}

// SecuritySchemeName implements fastapi.SecurityScheme.
func (s OpenIDConnect[T]) SecuritySchemeName() string {
	return schemeName(s.SchemeName, "OpenIdConnect")
}

// OpenAPISecurityScheme implements fastapi.SecurityScheme: {"type": "openIdConnect",
// "openIdConnectUrl": ...}.
func (s OpenIDConnect[T]) OpenAPISecurityScheme() fastapi.SecuritySchemeObject {
	return &openapi.OpenIdConnect{Description: s.Description, OpenIDConnectURL: s.OpenIDConnectURL}
}

// OAuth2PasswordRequestForm is a struct dependency that reads the OAuth2
// password grant form (FastAPI: OAuth2PasswordRequestForm), the body of a token
// endpoint. Use it as a field tagged depends; it declares the form fields (so the
// OpenAPI document and the 422 errors are FastAPI's) and needs no registration:
//
//	Form security.OAuth2PasswordRequestForm `depends:""`
//
// grant_type is optional here but, when sent, must be "password" (a pattern match, so
// "password\n" is refused); username and password are required (an empty value counts as
// missing, as for any form field); scope is a space-separated list, see [OAuth2PasswordRequestForm.Scopes];
// client_id and client_secret are optional. The client_secret and the password are
// documented with format "password".
//
// Never log the form, and compare the password with crypto/subtle.ConstantTimeCompare or a
// password hash function's own verifier (not ==), and do the same work for an unknown user
// as for a wrong password so that the time does not tell which names exist.
type OAuth2PasswordRequestForm struct {
	GrantType    *string `form:"grant_type" pattern:"^password$"`
	Username     string  `form:"username"`
	Password     string  `form:"password" format:"password"`
	Scope        string  `form:"scope" default:""`
	ClientID     *string `form:"client_id"`
	ClientSecret *string `form:"client_secret" format:"password"`
}

// Scopes is Scope split on white space (FastAPI: form.scopes, scope.split()): "me  items"
// gives ["me", "items"], an empty scope none. White space is what Python's str.split
// takes, which includes U+00A0 and U+001C to U+001F. Every call returns a new slice.
func (f OAuth2PasswordRequestForm) Scopes() []string { return splitScopes(f.Scope) }

// OAuth2PasswordRequestFormStrict is OAuth2PasswordRequestForm with a required
// grant_type that must be "password" (FastAPI: OAuth2PasswordRequestFormStrict). Its
// password and client_secret are not documented with format "password" (FastAPI's
// strict form leaves them out).
type OAuth2PasswordRequestFormStrict struct {
	GrantType    string  `form:"grant_type" pattern:"^password$"`
	Username     string  `form:"username"`
	Password     string  `form:"password"`
	Scope        string  `form:"scope" default:""`
	ClientID     *string `form:"client_id"`
	ClientSecret *string `form:"client_secret"`
}

// Scopes is Scope split on white space; see [OAuth2PasswordRequestForm.Scopes].
func (f OAuth2PasswordRequestFormStrict) Scopes() []string { return splitScopes(f.Scope) }

// splitScopes is scope.split().
func splitScopes(scope string) []string {
	return strings.FieldsFunc(scope, isPySpace)
}

var (
	_ fastapi.SecurityScheme[string] = OAuth2[string]{}
	_ fastapi.SecurityScheme[string] = OAuth2PasswordBearer[string]{}
	_ fastapi.SecurityScheme[string] = OAuth2AuthorizationCodeBearer[string]{}
	_ fastapi.SecurityScheme[string] = OpenIDConnect[string]{}
)
