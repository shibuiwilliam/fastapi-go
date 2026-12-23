package security

import (
	"net/http"
	"strings"
	"unicode"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

// Base is what every security scheme reports about itself for OpenAPI, whatever
// credential it provides (FastAPI: fastapi.security.base.SecurityBase, whose model
// and scheme_name attributes these two methods are). A scheme additionally has
// Authenticate, which makes it a [fastapi.SecurityScheme] of its credential type;
// register it with [fastapi.ProvideSecurity].
//
// Routes whose dependencies reach a registered scheme get the scheme in
// components.securitySchemes and in their operation's security.
type Base interface {
	// SecuritySchemeName is the key under components.securitySchemes (FastAPI:
	// scheme_name, which defaults to the class name).
	SecuritySchemeName() string
	// OpenAPISecurityScheme is the OpenAPI Security Scheme Object (FastAPI: model).
	OpenAPISecurityScheme() fastapi.SecuritySchemeObject
}

// GetAuthorizationSchemeParam splits the value of an Authorization header into the
// scheme and the parameter (FastAPI: fastapi.security.utils.get_authorization_scheme_param).
//
// The scheme is what precedes the first space; the parameter is the rest with
// white space removed from both ends (Python's str.strip, which also removes the
// separators U+001C to U+001F). An empty value gives two empty strings; a value
// without a space has an empty parameter; a leading space gives an empty scheme.
func GetAuthorizationSchemeParam(authorization string) (scheme, param string) {
	if authorization == "" {
		return "", ""
	}
	scheme, param, _ = strings.Cut(authorization, " ")
	return scheme, strings.TrimFunc(param, isPySpace)
}

// isPySpace reports whether Python's str.isspace is true for r: the Unicode white
// space of unicode.IsSpace plus the information separators U+001C..U+001F.
func isPySpace(r rune) bool {
	return unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f)
}

// schemeName returns name, or def (FastAPI: scheme_name or self.__class__.__name__).
func schemeName(name, def string) string {
	if name != "" {
		return name
	}
	return def
}

// notAuthenticated is the error of a scheme that did not find its credential: 401
// with detail "Not authenticated" and a WWW-Authenticate challenge (FastAPI:
// make_not_authenticated_error). Every call returns a new exception, because
// handlers may change its headers.
func notAuthenticated(challenge string) *fastapi.HTTPException {
	e := fastapi.NewHTTPException(http.StatusUnauthorized, "Not authenticated")
	e.Headers = map[string]string{"WWW-Authenticate": challenge}
	return e
}

// authorizationHeader returns the first Authorization header of conn, "" when there
// is none or conn is nil (FastAPI: request.headers.get("Authorization")).
func authorizationHeader(conn fastapi.HTTPConnection) string {
	return headerValue(conn, "Authorization")
}

// headerValue returns the first value of the header name of conn (Starlette:
// headers.get), "" when it is absent or conn is nil.
func headerValue(conn fastapi.HTTPConnection, name string) string {
	if conn == nil {
		return ""
	}
	v, _ := conn.Headers().Get(name)
	return v
}
