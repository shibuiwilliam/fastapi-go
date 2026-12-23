// Package security provides FastAPI's security schemes: API keys, HTTP
// Basic/Bearer/Digest, OAuth2 and OpenID Connect (fastapi.security).
//
// # Usage
//
// A scheme is registered as the provider of a named credential type with
// fastapi.ProvideSecurity, and consumed through `depends:""` or
// `security:"scope ..."` fields. ProvideSecurity checks the configuration of a scheme
// (a missing Name or TokenURL, a URL that does not belong to an OAuth2 flow) and reports a
// mistake as a Build error; [Validate] does the same check where you want it earlier:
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
//
// [HTTPBearer] and [HTTPDigest] take the type of the credentials they provide as a type
// parameter. Use [HTTPAuthorizationCredentials] when one scheme of a kind is enough, and a
// type of your own that embeds [HTTPCredentials] for each further one, so that an App can
// hold several bearer schemes (dependencies are keyed by type):
//
//	type AdminToken struct{ security.HTTPCredentials }
//
//	fastapi.ProvideSecurity(app, security.DefaultHTTPBearer{}) // HTTPBearer[HTTPAuthorizationCredentials]
//	fastapi.ProvideSecurity(app, security.HTTPBearer[AdminToken]{SchemeName: "Admin"})
//
// The credentials that a scheme provides ([HTTPBasicCredentials], [HTTPCredentials] and
// the types that embed it, the OAuth2 password forms) show "[REDACTED]" for their secrets
// in slog and fmt output; compare secrets with crypto/subtle.ConstantTimeCompare after
// checking that the value is not empty.
package security
