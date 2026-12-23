package security

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

// APIKeyHeader reads an API key from the header Name (FastAPI: APIKeyHeader).
type APIKeyHeader[T ~string] struct {
	Name             string
	SchemeName       string // default "APIKeyHeader"
	Description      string
	DisableAutoError bool
}

// Authenticate implements fastapi.SecurityScheme.
func (s APIKeyHeader[T]) Authenticate(ctx context.Context, conn fastapi.HTTPConnection) (T, error) {
	panic(notImplemented)
}

// SecuritySchemeName implements fastapi.SecurityScheme.
func (s APIKeyHeader[T]) SecuritySchemeName() string { panic(notImplemented) }

// OpenAPISecurityScheme implements fastapi.SecurityScheme.
func (s APIKeyHeader[T]) OpenAPISecurityScheme() fastapi.SecuritySchemeObject {
	panic(notImplemented)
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
