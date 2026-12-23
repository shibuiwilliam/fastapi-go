package security

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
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
// provides *HTTPAuthorizationCredentials.
type HTTPBearer struct {
	BearerFormat     string
	SchemeName       string // default "HTTPBearer"
	Description      string
	DisableAutoError bool
}

// Authenticate implements fastapi.SecurityScheme.
func (s HTTPBearer) Authenticate(ctx context.Context, conn fastapi.HTTPConnection) (*HTTPAuthorizationCredentials, error) {
	panic(notImplemented)
}

// SecuritySchemeName implements fastapi.SecurityScheme.
func (s HTTPBearer) SecuritySchemeName() string { panic(notImplemented) }

// OpenAPISecurityScheme implements fastapi.SecurityScheme.
func (s HTTPBearer) OpenAPISecurityScheme() fastapi.SecuritySchemeObject { panic(notImplemented) }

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
