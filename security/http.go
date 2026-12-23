package security

import (
	"context"
	"strings"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/openapi"
)

// HTTPBasicCredentials are HTTP Basic credentials (FastAPI: HTTPBasicCredentials).
//
// They are what the client sent and nothing more, and an empty user name or password is
// possible (the header "Basic Og==" is ":"). Reject empty credentials first, then compare
// with crypto/subtle.ConstantTimeCompare (never ==), and evaluate both comparisons before
// answering, so that neither the time of the check nor the order of the failures tells which
// of the two was wrong. ConstantTimeCompare returns 1 for two empty values, so an unset
// expected password must be refused at start-up, not compared:
//
//	if creds.Username == "" || creds.Password == "" { /* 401 with WWW-Authenticate: Basic */ }
//	okUser := subtle.ConstantTimeCompare([]byte(creds.Username), []byte(wantUser))
//	okPass := subtle.ConstantTimeCompare([]byte(creds.Password), []byte(wantPass))
//	if okUser&okPass != 1 { /* 401 with WWW-Authenticate: Basic */ }
//
// ConstantTimeCompare returns at once for values of different lengths; if the length is a
// secret too, compare fixed-length digests (sha256.Sum256) instead. The password is shown as
// [REDACTED] by slog and fmt (not by encoding/json, which is not a log).
type HTTPBasicCredentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// HTTPCredentials are the scheme and the credentials of an Authorization header: what
// [HTTPBearer] and [HTTPDigest] provide (FastAPI: HTTPAuthorizationCredentials, a pydantic
// model with the same two fields).
//
// It is the part that a credentials type T of those schemes embeds, and where the redaction
// of the secret lives: slog (LogValue) and fmt (every verb, String, GoString) show
// "[REDACTED]" for Credentials, and a T that embeds HTTPCredentials gets those methods and
// the JSON encoding {"scheme":...,"credentials":...} with it:
//
//	type AdminToken struct{ security.HTTPCredentials }
//	type UserToken struct{ security.HTTPCredentials }
//
//	fastapi.ProvideSecurity(app, security.HTTPBearer[AdminToken]{SchemeName: "Admin"})
//	fastapi.ProvideSecurity(app, security.HTTPBearer[UserToken]{SchemeName: "User"})
//
// T must have no fields besides the embedded HTTPCredentials (and no tag on it): the schemes
// build a T from the Authorization header. Dependencies are keyed by type, so one T names
// one scheme in an App; use another T for another scheme (FastAPI keys them by the
// dependency function, so two instances of HTTPBearer never collide there). Use
// [HTTPAuthorizationCredentials] when one scheme of a kind is enough.
type HTTPCredentials struct {
	// Scheme is the scheme as the client wrote it ("bearer", "Bearer", "BEARER").
	Scheme string `json:"scheme"`
	// Credentials is what follows the scheme, with white space removed from both ends: the
	// token of a bearer, the parameters of a digest. It is a secret.
	Credentials string `json:"credentials"`
}

// HTTPAuthorizationCredentials is the credentials type of a scheme that needs no type of
// its own (FastAPI: HTTPAuthorizationCredentials): the usual T of [HTTPBearer] and
// [HTTPDigest]. Go has no default type argument, so the scheme is written
//
//	fastapi.ProvideSecurity(app, security.DefaultHTTPBearer{})
//	// the same: security.HTTPBearer[security.HTTPAuthorizationCredentials]{}
//
// and a handler or dependency declares the field
//
//	Creds *security.HTTPAuthorizationCredentials `security:""`
//
// Scheme and Credentials are the promoted fields of [HTTPCredentials], whose secret
// redaction it has too. Build a value with [NewHTTPAuthorizationCredentials]. A type that
// embeds HTTPCredentials prints as "security.HTTPCredentials{...}" with %#v (the promoted
// GoString does not know the embedding type's name); %v, %+v and slog are not affected.
type HTTPAuthorizationCredentials struct{ HTTPCredentials }

// NewHTTPAuthorizationCredentials returns the credentials of an Authorization header with
// the given scheme and credentials, for tests and for code that builds them by hand (the
// literal needs the embedded HTTPCredentials spelt out).
func NewHTTPAuthorizationCredentials(scheme, credentials string) HTTPAuthorizationCredentials {
	return HTTPAuthorizationCredentials{HTTPCredentials{Scheme: scheme, Credentials: credentials}}
}

// DefaultHTTPBearer is HTTPBearer with the ready-made credentials type: the usual scheme,
// written security.DefaultHTTPBearer{} instead of
// security.HTTPBearer[security.HTTPAuthorizationCredentials]{} (Go has no default type
// argument). It provides *[HTTPAuthorizationCredentials], so it cannot be registered next
// to another scheme of that type; use HTTPBearer[T] with a type of your own for those.
type DefaultHTTPBearer = HTTPBearer[HTTPAuthorizationCredentials]

// DefaultHTTPDigest is HTTPDigest with the ready-made credentials type, like
// [DefaultHTTPBearer]. It provides *[HTTPAuthorizationCredentials] too, so it cannot be
// registered in the same App as DefaultHTTPBearer.
type DefaultHTTPDigest = HTTPDigest[HTTPAuthorizationCredentials]

// HTTPCredentialsType is the constraint on the credentials type T of [HTTPBearer] and
// [HTTPDigest]: a struct that embeds [HTTPCredentials] and has nothing else (type
// AdminToken struct{ security.HTTPCredentials }, or [HTTPAuthorizationCredentials]).
type HTTPCredentialsType interface {
	~struct{ HTTPCredentials }
}

// newCredentials is the *T of an Authorization header.
func newCredentials[T HTTPCredentialsType](scheme, credentials string) *T {
	c := T(struct{ HTTPCredentials }{HTTPCredentials{Scheme: scheme, Credentials: credentials}})
	return &c
}

// HTTPBasic reads HTTP Basic credentials (FastAPI: HTTPBasic). It provides
// *HTTPBasicCredentials; nil when DisableAutoError is set and the request has no
// Authorization header with the Basic scheme.
//
// The scheme is compared case-insensitively. The credentials are decoded as FastAPI
// does: Python's base64.b64decode (which is lenient: it drops characters outside the
// alphabet, such as spaces and line breaks, ignores padding after a complete group and
// stops at the first complete padding) and then ASCII. A value that cannot be decoded,
// is not ASCII (so a UTF-8 or latin-1 user name or password is not accepted: FastAPI
// does not either), or has no ":" is a 401 even when DisableAutoError is set: the header
// was there and malformed. The first ":" ends the user name, so a password may contain
// colons and a user name may not; either may be empty.
//
// Failures are 401 {"detail":"Not authenticated"} with WWW-Authenticate: Basic, or
// Basic realm="Realm" when Realm is set. Send the credentials over TLS only: Basic is
// not encrypted. See [HTTPBasicCredentials] for comparing them.
type HTTPBasic struct {
	// Realm is the protection space shown in the challenge (FastAPI: realm). A quote or a
	// backslash in it is escaped, which FastAPI does not (it sends a malformed header).
	Realm       string
	SchemeName  string // default "HTTPBasic"
	Description string
	// DisableAutoError provides nil when the request carries no Basic credentials, instead
	// of failing (FastAPI: auto_error=False). A malformed value still fails.
	DisableAutoError bool
	// NotAuthenticatedError builds the error returned for every failure (a missing header,
	// another scheme, an undecodable value); nil, or a function that returns nil, means the
	// default 401. See [HTTPBearer.NotAuthenticatedError].
	NotAuthenticatedError func() *fastapi.HTTPException
}

// MakeNotAuthenticatedError returns the error of a request without valid credentials
// (FastAPI: make_not_authenticated_error): NotAuthenticatedError() when set, else 401
// "Not authenticated" with WWW-Authenticate: Basic (and the realm).
func (s HTTPBasic) MakeNotAuthenticatedError() *fastapi.HTTPException {
	return notAuthenticatedOr(s.NotAuthenticatedError, s.challenge())
}

// challenge is make_authenticate_headers: Basic, or Basic realm="...".
func (s HTTPBasic) challenge() string {
	if s.Realm == "" {
		return "Basic"
	}
	return `Basic realm="` + quoteRealm(s.Realm) + `"`
}

// quoteRealm escapes the characters that end or escape a quoted-string.
func quoteRealm(realm string) string {
	if !strings.ContainsAny(realm, `"\`) {
		return realm
	}
	var b strings.Builder
	for i := 0; i < len(realm); i++ {
		if c := realm[i]; c == '"' || c == '\\' {
			b.WriteByte('\\')
		}
		b.WriteByte(realm[i])
	}
	return b.String()
}

// Authenticate implements fastapi.SecurityScheme.
func (s HTTPBasic) Authenticate(ctx context.Context, conn fastapi.HTTPConnection) (*HTTPBasicCredentials, error) {
	authorization := authorizationHeader(conn)
	scheme, param := GetAuthorizationSchemeParam(authorization)
	if authorization == "" || !asciiLowerEqual(scheme, "basic") {
		if s.DisableAutoError {
			return nil, nil
		}
		return nil, s.MakeNotAuthenticatedError()
	}
	data, ok := decodeBasic(param)
	if !ok {
		return nil, s.MakeNotAuthenticatedError()
	}
	username, password, found := strings.Cut(data, ":")
	if !found {
		return nil, s.MakeNotAuthenticatedError()
	}
	return &HTTPBasicCredentials{Username: username, Password: password}, nil
}

// SecuritySchemeName implements fastapi.SecurityScheme.
func (s HTTPBasic) SecuritySchemeName() string { return schemeName(s.SchemeName, "HTTPBasic") }

// OpenAPISecurityScheme implements fastapi.SecurityScheme: {"type": "http", "scheme":
// "basic"} (FastAPI: openapi.models.HTTPBase).
func (s HTTPBasic) OpenAPISecurityScheme() fastapi.SecuritySchemeObject {
	return &openapi.HTTPBase{Description: s.Description, Scheme: "basic"}
}

// decodeBasic is b64decode(param).decode("ascii"): ok is false when FastAPI raises
// (not ASCII text, an incorrect padding, a lone data character) and the text otherwise.
func decodeBasic(param string) (string, bool) {
	raw, ok := pyB64Decode(param)
	if !ok {
		return "", false
	}
	for _, c := range raw {
		if c >= 0x80 {
			return "", false
		}
	}
	return string(raw), true
}

// pyB64Decode is Python's base64.b64decode(s) for a str (validate=False, no altchars),
// which is binascii.a2b_base64 in its non-strict mode: it fails (ok false) when s is not
// ASCII, when it ends inside a group of four characters (too short a padding, or one
// data character after a complete group), and otherwise skips every character that is not
// in the standard alphabet, a pad that cannot complete a group, and everything after the
// pad that completes the last group.
func pyB64Decode(s string) (decoded []byte, ok bool) {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return nil, false // str.encode("ascii") raises ValueError
		}
	}
	out := make([]byte, 0, len(s)/4*3+3)
	var left byte
	quad, pads := 0, 0
	completed := false // the input ended at a pad that completes the last group
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '=' {
			// A pad counts only inside a group, after its second character; the pad that
			// reaches the end of the group ends the input.
			if quad >= 2 {
				pads++
				if quad+pads >= 4 {
					completed = true
					break
				}
			}
			continue
		}
		v := b64Value(c)
		if v >= 64 {
			continue
		}
		pads = 0
		switch quad {
		case 0:
			quad, left = 1, v
		case 1:
			out = append(out, left<<2|v>>4)
			quad, left = 2, v&0x0f
		case 2:
			out = append(out, left<<4|v>>2)
			quad, left = 3, v&0x03
		default:
			out = append(out, left<<6|v)
			quad, left = 0, 0
		}
	}
	// Running out of input inside a group is an error; stopping at the pad that completes
	// the group is not (the group was already decoded).
	if quad != 0 && !completed {
		return nil, false
	}
	return out, true
}

// b64Value is the value of a character of the standard base64 alphabet, 64 for any other.
func b64Value(c byte) byte {
	switch {
	case c >= 'A' && c <= 'Z':
		return c - 'A'
	case c >= 'a' && c <= 'z':
		return c - 'a' + 26
	case c >= '0' && c <= '9':
		return c - '0' + 52
	case c == '+':
		return 62
	case c == '/':
		return 63
	}
	return 64
}

// HTTPBearer reads a bearer Authorization header (FastAPI: HTTPBearer). It provides *T:
// the scheme as the client wrote it and the credentials after it. T is a struct that embeds
// [HTTPCredentials], usually [HTTPAuthorizationCredentials]; a second bearer scheme in the
// same App (another SchemeName) needs a type of its own, see [HTTPCredentials].
//
// A missing header, a header without credentials (or without a scheme) and a
// scheme other than "bearer" (compared case-insensitively) are not authenticated:
// the dependency fails with 401 {"detail":"Not authenticated"} and
// WWW-Authenticate: Bearer, or, when DisableAutoError is set, provides nil.
type HTTPBearer[T HTTPCredentialsType] struct {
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
	// failure and must return a new value; one that returns nil gives the default 401.
	NotAuthenticatedError func() *fastapi.HTTPException
}

// MakeNotAuthenticatedError returns the error of a request without valid
// credentials (FastAPI: make_not_authenticated_error): NotAuthenticatedError()
// when set, else 401 "Not authenticated" with WWW-Authenticate: Bearer.
func (s HTTPBearer[T]) MakeNotAuthenticatedError() *fastapi.HTTPException {
	return notAuthenticatedOr(s.NotAuthenticatedError, "Bearer")
}

// Authenticate implements fastapi.SecurityScheme. The result is nil, with a nil
// error, when DisableAutoError is set and the request has no bearer token.
func (s HTTPBearer[T]) Authenticate(ctx context.Context, conn fastapi.HTTPConnection) (*T, error) {
	scheme, credentials, ok := authorizationCredentials(conn, "bearer")
	if !ok {
		if s.DisableAutoError {
			return nil, nil
		}
		return nil, s.MakeNotAuthenticatedError()
	}
	return newCredentials[T](scheme, credentials), nil
}

// SecuritySchemeName implements fastapi.SecurityScheme.
func (s HTTPBearer[T]) SecuritySchemeName() string { return schemeName(s.SchemeName, "HTTPBearer") }

// OpenAPISecurityScheme implements fastapi.SecurityScheme: {"type": "http",
// "scheme": "bearer", "bearerFormat": ...} (FastAPI: openapi.models.HTTPBearer).
func (s HTTPBearer[T]) OpenAPISecurityScheme() fastapi.SecuritySchemeObject {
	return &openapi.HTTPBearer{Description: s.Description, BearerFormat: s.BearerFormat}
}

// HTTPDigest reads a digest Authorization header without verifying it (FastAPI:
// HTTPDigest). It provides *T: the scheme as the client wrote it and the parameters after it
// (FastAPI: HTTPAuthorizationCredentials). T is as for [HTTPBearer]; give it a type of its
// own to register a bearer and a digest scheme in one App.
//
// Like HTTPBearer, a missing header, one without parameters and one with another scheme
// ("digest", compared case-insensitively) is 401 {"detail":"Not authenticated"} with
// WWW-Authenticate: Digest, or nil with DisableAutoError. It does not check the digest
// response (nonce, realm, hash): that is for the dependant, and FastAPI does not either.
type HTTPDigest[T HTTPCredentialsType] struct {
	SchemeName  string // default "HTTPDigest"
	Description string
	// DisableAutoError provides nil instead of failing (FastAPI: auto_error=False).
	DisableAutoError bool
	// NotAuthenticatedError builds the error returned for a failure; see
	// [HTTPBearer.NotAuthenticatedError].
	NotAuthenticatedError func() *fastapi.HTTPException
}

// MakeNotAuthenticatedError returns the error of a request without valid credentials
// (FastAPI: make_not_authenticated_error): NotAuthenticatedError() when set, else 401
// "Not authenticated" with WWW-Authenticate: Digest.
func (s HTTPDigest[T]) MakeNotAuthenticatedError() *fastapi.HTTPException {
	return notAuthenticatedOr(s.NotAuthenticatedError, "Digest")
}

// Authenticate implements fastapi.SecurityScheme.
func (s HTTPDigest[T]) Authenticate(ctx context.Context, conn fastapi.HTTPConnection) (*T, error) {
	scheme, credentials, ok := authorizationCredentials(conn, "digest")
	if !ok {
		if s.DisableAutoError {
			return nil, nil
		}
		return nil, s.MakeNotAuthenticatedError()
	}
	return newCredentials[T](scheme, credentials), nil
}

// SecuritySchemeName implements fastapi.SecurityScheme.
func (s HTTPDigest[T]) SecuritySchemeName() string { return schemeName(s.SchemeName, "HTTPDigest") }

// OpenAPISecurityScheme implements fastapi.SecurityScheme: {"type": "http", "scheme":
// "digest"} (FastAPI: openapi.models.HTTPBase).
func (s HTTPDigest[T]) OpenAPISecurityScheme() fastapi.SecuritySchemeObject {
	return &openapi.HTTPBase{Description: s.Description, Scheme: "digest"}
}

// authorizationCredentials is the body of HTTPBearer.__call__ and HTTPDigest.__call__: the
// Authorization header must exist and have a scheme and credentials, and the scheme must be
// want (lower-case) when lower-cased. ok is false otherwise.
func authorizationCredentials(conn fastapi.HTTPConnection, want string) (scheme, credentials string, ok bool) {
	authorization := authorizationHeader(conn)
	scheme, credentials = GetAuthorizationSchemeParam(authorization)
	if authorization == "" || scheme == "" || credentials == "" || !asciiLowerEqual(scheme, want) {
		return "", "", false
	}
	return scheme, credentials, true
}

var (
	_ fastapi.SecurityScheme[*HTTPBasicCredentials]         = HTTPBasic{}
	_ fastapi.SecurityScheme[*HTTPAuthorizationCredentials] = HTTPBearer[HTTPAuthorizationCredentials]{}
	_ fastapi.SecurityScheme[*HTTPAuthorizationCredentials] = HTTPDigest[HTTPAuthorizationCredentials]{}
)
