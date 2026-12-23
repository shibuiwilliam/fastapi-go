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
// FastAPI says with None. Test the key for being non-empty before comparing it, and
// compare with crypto/subtle.ConstantTimeCompare (not ==), so that the time of the
// comparison does not tell how many leading bytes of a guess were right:
//
//	if in.Key != "" && subtle.ConstantTimeCompare([]byte(in.Key), []byte(cfg.APIKey)) == 1 {
//		/* authenticated */
//	}
//
// The non-empty test is not optional: ConstantTimeCompare returns 1 for two empty values, so
// with DisableAutoError a request without the header would be authenticated whenever
// cfg.APIKey is empty. Reject an unset cfg.APIKey at start-up as well (log.Fatal when it is
// ""), so that a missing configuration is not a key that nobody can be refused with.
// ConstantTimeCompare returns at once for keys of different lengths; if the length is a
// secret too, compare fixed-length digests (sha256.Sum256) of both instead.
//
// A scheme without a Name never finds a key: every request is unauthenticated (see
// [Validate], which reports the empty Name at start-up). Header values are decoded as
// latin-1 (as Starlette does), so a key with non-ASCII characters sent as UTF-8 never
// equals the configured text; FastAPI behaves the same, and it fails closed.
//
// The scheme only reads the key; whether it is the right one is up to the dependant.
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
	return checkAPIKey[T](headerValue(conn, s.Name), s.DisableAutoError, s.MakeNotAuthenticatedError)
}

// SecuritySchemeName implements fastapi.SecurityScheme.
func (s APIKeyHeader[T]) SecuritySchemeName() string { return schemeName(s.SchemeName, "APIKeyHeader") }

// OpenAPISecurityScheme implements fastapi.SecurityScheme: {"type": "apiKey",
// "in": "header", "name": Name} (FastAPI: openapi.models.APIKey).
func (s APIKeyHeader[T]) OpenAPISecurityScheme() fastapi.SecuritySchemeObject {
	return &openapi.APIKey{Description: s.Description, In: openapi.APIKeyInHeader, Name: s.Name}
}

// APIKeyQuery reads an API key from the query parameter Name (FastAPI:
// APIKeyQuery). T is the credential type provided to dependants: the decoded value, not
// trimmed.
//
// It behaves like [APIKeyHeader]: a missing or empty parameter is not authenticated (401
// {"detail":"Not authenticated"} with WWW-Authenticate: APIKey, or the zero value of T with
// DisableAutoError), and the same notes on comparing the key apply. When the parameter is
// repeated, the last value is the key (Starlette: query_params.get).
//
// A key in the URL is recorded by proxies, access logs and browser history, and sent in the
// Referer header; prefer [APIKeyHeader] for anything that must stay secret.
type APIKeyQuery[T ~string] struct {
	Name        string // the query parameter, for example "api_key"
	SchemeName  string // default "APIKeyQuery"
	Description string
	// DisableAutoError provides the zero value instead of failing (FastAPI:
	// auto_error=False).
	DisableAutoError bool
	// NotAuthenticatedError builds the error returned when the key is missing; see
	// [APIKeyHeader.NotAuthenticatedError].
	NotAuthenticatedError func() *fastapi.HTTPException
}

// MakeNotAuthenticatedError returns the error of a request without a key
// (FastAPI: make_not_authenticated_error); see [APIKeyHeader.MakeNotAuthenticatedError].
func (s APIKeyQuery[T]) MakeNotAuthenticatedError() *fastapi.HTTPException {
	return notAuthenticatedOr(s.NotAuthenticatedError, "APIKey")
}

// Authenticate implements fastapi.SecurityScheme.
func (s APIKeyQuery[T]) Authenticate(ctx context.Context, conn fastapi.HTTPConnection) (T, error) {
	return checkAPIKey[T](queryValue(conn, s.Name), s.DisableAutoError, s.MakeNotAuthenticatedError)
}

// SecuritySchemeName implements fastapi.SecurityScheme.
func (s APIKeyQuery[T]) SecuritySchemeName() string { return schemeName(s.SchemeName, "APIKeyQuery") }

// OpenAPISecurityScheme implements fastapi.SecurityScheme: {"type": "apiKey",
// "in": "query", "name": Name}.
func (s APIKeyQuery[T]) OpenAPISecurityScheme() fastapi.SecuritySchemeObject {
	return &openapi.APIKey{Description: s.Description, In: openapi.APIKeyInQuery, Name: s.Name}
}

// APIKeyCookie reads an API key from the cookie Name (FastAPI: APIKeyCookie). T is the
// credential type provided to dependants: the cookie value as parsed (quotes removed, not
// percent-decoded, not trimmed).
//
// It behaves like [APIKeyHeader]: a missing or empty cookie is not authenticated (401
// {"detail":"Not authenticated"} with WWW-Authenticate: APIKey, or the zero value of T with
// DisableAutoError), and the same notes on comparing the key apply. When a cookie of that
// name is sent twice, the last one is the key (Starlette: request.cookies).
//
// A cookie is sent by the browser on its own, so an API that authenticates by cookie is open
// to cross-site request forgery for requests that change state; set SameSite on the cookie
// and check the Origin header, or use a header scheme.
type APIKeyCookie[T ~string] struct {
	Name        string // the cookie, for example "session"
	SchemeName  string // default "APIKeyCookie"
	Description string
	// DisableAutoError provides the zero value instead of failing (FastAPI:
	// auto_error=False).
	DisableAutoError bool
	// NotAuthenticatedError builds the error returned when the key is missing; see
	// [APIKeyHeader.NotAuthenticatedError].
	NotAuthenticatedError func() *fastapi.HTTPException
}

// MakeNotAuthenticatedError returns the error of a request without a key
// (FastAPI: make_not_authenticated_error); see [APIKeyHeader.MakeNotAuthenticatedError].
func (s APIKeyCookie[T]) MakeNotAuthenticatedError() *fastapi.HTTPException {
	return notAuthenticatedOr(s.NotAuthenticatedError, "APIKey")
}

// Authenticate implements fastapi.SecurityScheme.
func (s APIKeyCookie[T]) Authenticate(ctx context.Context, conn fastapi.HTTPConnection) (T, error) {
	return checkAPIKey[T](cookieValue(conn, s.Name), s.DisableAutoError, s.MakeNotAuthenticatedError)
}

// SecuritySchemeName implements fastapi.SecurityScheme.
func (s APIKeyCookie[T]) SecuritySchemeName() string { return schemeName(s.SchemeName, "APIKeyCookie") }

// OpenAPISecurityScheme implements fastapi.SecurityScheme: {"type": "apiKey",
// "in": "cookie", "name": Name}.
func (s APIKeyCookie[T]) OpenAPISecurityScheme() fastapi.SecuritySchemeObject {
	return &openapi.APIKey{Description: s.Description, In: openapi.APIKeyInCookie, Name: s.Name}
}

// checkAPIKey is APIKeyBase.check_api_key: an empty key is a missing one, which fails with
// the not-authenticated error unless disableAutoError is set.
func checkAPIKey[T ~string](key string, disableAutoError bool, notAuthenticated func() *fastapi.HTTPException) (T, error) {
	if key == "" {
		if disableAutoError {
			return "", nil
		}
		return "", notAuthenticated()
	}
	return T(key), nil
}

var (
	_ fastapi.SecurityScheme[string] = APIKeyHeader[string]{}
	_ fastapi.SecurityScheme[string] = APIKeyQuery[string]{}
	_ fastapi.SecurityScheme[string] = APIKeyCookie[string]{}
)
