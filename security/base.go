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

// notAuthenticatedOr returns custom() when it is set and gives an exception, else the
// default 401 with the challenge. A custom function that returns nil falls back to the
// default: the result is returned as an error, and a nil *HTTPException in an error
// interface is not nil.
func notAuthenticatedOr(custom func() *fastapi.HTTPException, challenge string) *fastapi.HTTPException {
	if custom != nil {
		if e := custom(); e != nil {
			return e
		}
	}
	return notAuthenticated(challenge)
}

// authorizationHeader returns the first Authorization header of conn, "" when there
// is none or conn is nil (FastAPI: request.headers.get("Authorization")).
func authorizationHeader(conn fastapi.HTTPConnection) string {
	return headerValue(conn, "Authorization")
}

// headerValue returns the first value of the header name of conn (Starlette:
// headers.get), "" when it is absent, name is empty, or conn is nil. A typed nil
// (a nil *Request or *WebSocket in the interface) counts as nil: it must not panic,
// and a scheme that cannot see the request is not authenticated.
func headerValue(conn fastapi.HTTPConnection, name string) string {
	if name == "" || isNilConn(conn) {
		return ""
	}
	v, _ := conn.Headers().Get(name)
	return v
}

// queryValue returns the last value of the query parameter name of conn (Starlette:
// query_params.get, which keeps the last of a repeated key), "" when it is absent, name
// is empty, or conn is nil.
func queryValue(conn fastapi.HTTPConnection, name string) string {
	if name == "" || isNilConn(conn) {
		return ""
	}
	v, _ := conn.QueryParams().Get(name)
	return v
}

// cookieValue returns the cookie name of conn (Starlette: request.cookies.get), "" when it
// is absent, name is empty, or conn is nil.
func cookieValue(conn fastapi.HTTPConnection, name string) string {
	if name == "" || isNilConn(conn) {
		return ""
	}
	return conn.CookieMap()[name]
}

// asciiLowerEqual reports whether s.lower() == lower in Python, for a lower made of
// ASCII lower-case letters: only the ASCII letters fold. Unicode folding (strings.EqualFold)
// would also match "Ba\u017fic" and "Dige\u017ft" (U+017F, LATIN SMALL LETTER LONG S), which
// Python's lower() leaves alone, so a scheme FastAPI rejects would be accepted.
func asciiLowerEqual(s, lower string) bool {
	if len(s) != len(lower) {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != lower[i] {
			return false
		}
	}
	return true
}

// isNilConn reports whether conn is nil or holds a nil *Request or *WebSocket, the two
// implementations of the package fastapi. A type switch instead of reflection: this runs for
// every request. A nil pointer of another implementation is not detected and panics at the
// first method call, which the ServerError layer answers with 500: it fails closed.
func isNilConn(conn fastapi.HTTPConnection) bool {
	switch c := conn.(type) {
	case nil:
		return true
	case *fastapi.Request:
		return c == nil
	case *fastapi.WebSocket:
		return c == nil
	}
	return false
}
