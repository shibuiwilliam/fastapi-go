// Package security provides FastAPI's security schemes: API keys, HTTP
// Basic/Bearer/Digest, OAuth2 and OpenID Connect (fastapi.security).
//
// # Usage
//
// A scheme is registered as the provider of a named credential type with
// fastapi.ProvideSecurity, and consumed through `depends:""` or
// `security:"scope ..."` fields. Check the configuration of a scheme with [Validate]
// before registering it:
//
//	type Token string
//	scheme := security.OAuth2PasswordBearer[Token]{TokenURL: "token"}
//	if err := security.Validate(scheme); err != nil {
//		log.Fatal(err)
//	}
//	fastapi.ProvideSecurity(app, scheme)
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
// The credentials that a scheme provides ([HTTPBasicCredentials],
// [HTTPAuthorizationCredentials], [HTTPDigestCredentials], the OAuth2 password forms) show
// "[REDACTED]" for their secrets in slog and fmt output; compare secrets with
// crypto/subtle.ConstantTimeCompare after checking that the value is not empty.
package security
