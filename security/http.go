package security

import (
	"context"
	"strings"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/openapi"
)

// HTTPBasicCredentials are HTTP Basic credentials (FastAPI: HTTPBasicCredentials).
type HTTPBasicCredentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// HTTPAuthorizationCredentials are the scheme and credentials of an
// Authorization header (FastAPI: HTTPAuthorizationCredentials).
type HTTPAuthorizationCredentials struct {
	Scheme      string `json:"scheme"`
	Credentials string `json:"credentials"`
}

// HTTPBasic reads HTTP Basic credentials (FastAPI: HTTPBasic). It provides
// *HTTPBasicCredentials; nil when DisableAutoError is set and the header is
// missing.
type HTTPBasic struct {
	Realm            string
	SchemeName       string // default "HTTPBasic"
	Description      string
	DisableAutoError bool
}

// Authenticate implements fastapi.SecurityScheme.
func (s HTTPBasic) Authenticate(ctx context.Context, conn fastapi.HTTPConnection) (*HTTPBasicCredentials, error) {
	panic(notImplemented)
}

// SecuritySchemeName implements fastapi.SecurityScheme.
func (s HTTPBasic) SecuritySchemeName() string { panic(notImplemented) }

// OpenAPISecurityScheme implements fastapi.SecurityScheme.
func (s HTTPBasic) OpenAPISecurityScheme() fastapi.SecuritySchemeObject { panic(notImplemented) }

// HTTPBearer reads a bearer Authorization header (FastAPI: HTTPBearer). It
// provides *HTTPAuthorizationCredentials: the scheme as the client wrote it and
// the credentials after it.
//
// A missing header, a header without credentials (or without a scheme) and a
// scheme other than "bearer" (compared case-insensitively) are not authenticated:
// the dependency fails with 401 {"detail":"Not authenticated"} and
// WWW-Authenticate: Bearer, or, when DisableAutoError is set, provides nil.
type HTTPBearer struct {
	BearerFormat string // documented in OpenAPI only
	SchemeName   string // default "HTTPBearer"
	Description  string
	// DisableAutoError provides nil instead of failing (FastAPI: auto_error=False).
	DisableAutoError bool
	// NotAuthenticatedError builds the error returned when the credentials are
	// missing and DisableAutoError is not set; nil means the default 401. It is the
	// Go form of overriding make_not_authenticated_error in a subclass (for example
	// to answer 403 as FastAPI did before 0.122, see the how-to
	// "Use Old 403 Authentication Error Status Codes"). It is called for every
	// failure and must return a new value.
	NotAuthenticatedError func() *fastapi.HTTPException
}

// MakeNotAuthenticatedError returns the error of a request without valid
// credentials (FastAPI: make_not_authenticated_error): NotAuthenticatedError()
// when set, else 401 "Not authenticated" with WWW-Authenticate: Bearer.
func (s HTTPBearer) MakeNotAuthenticatedError() *fastapi.HTTPException {
	if s.NotAuthenticatedError != nil {
		return s.NotAuthenticatedError()
	}
	return notAuthenticated("Bearer")
}

// Authenticate implements fastapi.SecurityScheme. The result is nil, with a nil
// error, when DisableAutoError is set and the request has no bearer token.
func (s HTTPBearer) Authenticate(ctx context.Context, conn fastapi.HTTPConnection) (*HTTPAuthorizationCredentials, error) {
	authorization := authorizationHeader(conn)
	scheme, credentials := GetAuthorizationSchemeParam(authorization)
	if authorization == "" || scheme == "" || credentials == "" || !strings.EqualFold(scheme, "bearer") {
		if s.DisableAutoError {
			return nil, nil
		}
		return nil, s.MakeNotAuthenticatedError()
	}
	return &HTTPAuthorizationCredentials{Scheme: scheme, Credentials: credentials}, nil
}

// SecuritySchemeName implements fastapi.SecurityScheme.
func (s HTTPBearer) SecuritySchemeName() string { return schemeName(s.SchemeName, "HTTPBearer") }

// OpenAPISecurityScheme implements fastapi.SecurityScheme: {"type": "http",
// "scheme": "bearer", "bearerFormat": ...} (FastAPI: openapi.models.HTTPBearer).
func (s HTTPBearer) OpenAPISecurityScheme() fastapi.SecuritySchemeObject {
	return &openapi.HTTPBearer{Description: s.Description, BearerFormat: s.BearerFormat}
}

// HTTPDigest reads a digest Authorization header without verifying it (FastAPI:
// HTTPDigest). It provides *HTTPAuthorizationCredentials.
type HTTPDigest struct {
	SchemeName       string // default "HTTPDigest"
	Description      string
	DisableAutoError bool
}

// Authenticate implements fastapi.SecurityScheme.
func (s HTTPDigest) Authenticate(ctx context.Context, conn fastapi.HTTPConnection) (*HTTPAuthorizationCredentials, error) {
	panic(notImplemented)
}

// SecuritySchemeName implements fastapi.SecurityScheme.
func (s HTTPDigest) SecuritySchemeName() string { panic(notImplemented) }

// OpenAPISecurityScheme implements fastapi.SecurityScheme.
func (s HTTPDigest) OpenAPISecurityScheme() fastapi.SecuritySchemeObject { panic(notImplemented) }

var (
	_ fastapi.SecurityScheme[*HTTPBasicCredentials]         = HTTPBasic{}
	_ fastapi.SecurityScheme[*HTTPAuthorizationCredentials] = HTTPBearer{}
	_ fastapi.SecurityScheme[*HTTPAuthorizationCredentials] = HTTPDigest{}
)
