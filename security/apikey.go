package security

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/openapi"
)

// APIKeyHeader reads an API key from the header Name (FastAPI: APIKeyHeader). T
// is the credential type provided to dependants: the key as sent, not trimmed.
//
// An absent or empty header is not authenticated: the dependency fails with 401
// {"detail":"Not authenticated"} and WWW-Authenticate: APIKey (the header is not
// standardized for API keys, FastAPI sends this custom challenge), or, when
// DisableAutoError is set, provides the zero value of T (FastAPI: None).
//
// Beware: with DisableAutoError the empty string means "not authenticated", which
// FastAPI says with None. Test the key for being non-empty before comparing it:
//
//	if in.Key != "" && in.Key == Key(cfg.APIKey) { /* authenticated */ }
//
// A bare in.Key == Key(cfg.APIKey) authenticates a request without the header when
// cfg.APIKey is empty. A scheme without a Name never finds a key: every request is
// unauthenticated.
type APIKeyHeader[T ~string] struct {
	Name        string // the header, for example "X-API-Key"
	SchemeName  string // default "APIKeyHeader"
	Description string
	// DisableAutoError provides the zero value (the empty string, which means "not
	// authenticated") instead of failing (FastAPI: auto_error=False).
	DisableAutoError bool
	// NotAuthenticatedError builds the error returned when the key is missing and
	// DisableAutoError is not set; nil, or a function that returns nil, means the
	// default 401. See
	// [HTTPBearer.NotAuthenticatedError].
	NotAuthenticatedError func() *fastapi.HTTPException
}

// MakeNotAuthenticatedError returns the error of a request without a key
// (FastAPI: make_not_authenticated_error): NotAuthenticatedError() when it is set and returns an error, else
// 401 "Not authenticated" with WWW-Authenticate: APIKey.
func (s APIKeyHeader[T]) MakeNotAuthenticatedError() *fastapi.HTTPException {
	return notAuthenticatedOr(s.NotAuthenticatedError, "APIKey")
}

// Authenticate implements fastapi.SecurityScheme.
func (s APIKeyHeader[T]) Authenticate(ctx context.Context, conn fastapi.HTTPConnection) (T, error) {
	key := headerValue(conn, s.Name)
	if key == "" {
		if s.DisableAutoError {
			return "", nil
		}
		return "", s.MakeNotAuthenticatedError()
	}
	return T(key), nil
}

// SecuritySchemeName implements fastapi.SecurityScheme.
func (s APIKeyHeader[T]) SecuritySchemeName() string { return schemeName(s.SchemeName, "APIKeyHeader") }

// OpenAPISecurityScheme implements fastapi.SecurityScheme: {"type": "apiKey",
// "in": "header", "name": Name} (FastAPI: openapi.models.APIKey).
func (s APIKeyHeader[T]) OpenAPISecurityScheme() fastapi.SecuritySchemeObject {
	return &openapi.APIKey{Description: s.Description, In: openapi.APIKeyInHeader, Name: s.Name}
}

// APIKeyQuery reads an API key from the query parameter Name (FastAPI:
// APIKeyQuery).
type APIKeyQuery[T ~string] struct {
	Name             string
	SchemeName       string // default "APIKeyQuery"
	Description      string
	DisableAutoError bool
}

// Authenticate implements fastapi.SecurityScheme.
func (s APIKeyQuery[T]) Authenticate(ctx context.Context, conn fastapi.HTTPConnection) (T, error) {
	panic(notImplemented)
}

// SecuritySchemeName implements fastapi.SecurityScheme.
func (s APIKeyQuery[T]) SecuritySchemeName() string { panic(notImplemented) }

// OpenAPISecurityScheme implements fastapi.SecurityScheme.
func (s APIKeyQuery[T]) OpenAPISecurityScheme() fastapi.SecuritySchemeObject {
	panic(notImplemented)
}

// APIKeyCookie reads an API key from the cookie Name (FastAPI: APIKeyCookie).
type APIKeyCookie[T ~string] struct {
	Name             string
	SchemeName       string // default "APIKeyCookie"
	Description      string
	DisableAutoError bool
}

// Authenticate implements fastapi.SecurityScheme.
func (s APIKeyCookie[T]) Authenticate(ctx context.Context, conn fastapi.HTTPConnection) (T, error) {
	panic(notImplemented)
}

// SecuritySchemeName implements fastapi.SecurityScheme.
func (s APIKeyCookie[T]) SecuritySchemeName() string { panic(notImplemented) }

// OpenAPISecurityScheme implements fastapi.SecurityScheme.
func (s APIKeyCookie[T]) OpenAPISecurityScheme() fastapi.SecuritySchemeObject {
	panic(notImplemented)
}

// OpenIDConnect documents an OpenID Connect discovery URL and reads the
// Authorization header (FastAPI: OpenIdConnect; the default scheme name stays
// "OpenIdConnect").
type OpenIDConnect[T ~string] struct {
	OpenIDConnectURL string
	SchemeName       string
	Description      string
	DisableAutoError bool
}

// Authenticate implements fastapi.SecurityScheme.
func (s OpenIDConnect[T]) Authenticate(ctx context.Context, conn fastapi.HTTPConnection) (T, error) {
	panic(notImplemented)
}

// SecuritySchemeName implements fastapi.SecurityScheme.
func (s OpenIDConnect[T]) SecuritySchemeName() string { panic(notImplemented) }

// OpenAPISecurityScheme implements fastapi.SecurityScheme.
func (s OpenIDConnect[T]) OpenAPISecurityScheme() fastapi.SecuritySchemeObject {
	panic(notImplemented)
}

var (
	_ fastapi.SecurityScheme[string] = APIKeyHeader[string]{}
	_ fastapi.SecurityScheme[string] = APIKeyQuery[string]{}
	_ fastapi.SecurityScheme[string] = APIKeyCookie[string]{}
	_ fastapi.SecurityScheme[string] = OpenIDConnect[string]{}
)
