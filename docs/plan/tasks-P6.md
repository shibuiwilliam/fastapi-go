# P6 Security (M3)

The index is [`PLAN.md`](../../PLAN.md). The format and operating rules are in `CLAUDE.md` §13. Only the orchestrator edits this file.

- [x] **P6-01** Security foundation — deps: P3-03 — agent: `impl` (2026-12-23 done. Waiting for review. Review findings fixed.)
  - Content: Providers with OpenAPI scheme metadata (scheme_name, description, auto_error), and a function equivalent to `get_authorization_scheme_param`.
  - DoD: Reflected in the OpenAPI securitySchemes and in the operation's security.
- [x] **P6-02** APIKey — deps: P6-01 — agent: `impl` (2026-12-23 done. Waiting for review. Reviewed (approved). Findings fixed (Validate, masking of secrets, notes on ConstantTimeCompare).)
  - Content: APIKeyQuery, Header, and Cookie. Treat an empty string as missing. On failure, return 401 and `WWW-Authenticate: APIKey`.
  - DoD: Behavior tests pass.
- [x] **P6-03** HTTP schemes — deps: P6-01 — agent: `impl` (2026-12-23 done. Waiting for review. Reviewed (approved). Findings fixed.)
  - Content:
    - HTTPBasic: a realm can be set. Decode base64 leniently. If decoding fails, return 401 even with auto_error=False.
    - HTTPBearer and HTTPDigest.
    - Credential types.
  - DoD: The compatibility tests of http-basic-auth pass.
- [x] **P6-04** OAuth2 / OpenID Connect — deps: P6-01 — agent: `impl` (2026-12-23 done. Waiting for review. Reviewed (approved). Findings fixed.)
  - Content:
    - OAuth2, OAuth2PasswordBearer (returns 401 if the scheme is not bearer, and returns an empty string if the value is only `Bearer`), OAuth2AuthorizationCodeBearer, and OpenIdConnect.
    - Accumulation of SecurityScopes.
    - OAuth2PasswordRequestForm and its Strict version (implemented as form models).
  - DoD: The compatibility tests of security/* and oauth2-scopes pass.
- [x] **P6-05** Integration of security and OpenAPI — deps: P6-04, P4-02 — agent: `impl` (2026-12-23 done. Reviewed (approved). Findings fixed. D-073.)
  - Content: Collect schemes with DFS, merge and deduplicate scopes, and output security per operation.
  - DoD: The OpenAPI golden matches.
- [x] **P6-06** Tutorial compatibility tests (security) — deps: P6-05 — agent: `test` (2026-12-24 done. 15 cases on the 7 security pages match the real FastAPI. JWT matches PyJWT byte for byte. Argon2 is replaced by SHA-256.)
  - Content: security/first-steps, get-current-user, simple-oauth2, oauth2-jwt (the JWT library goes in the go.mod on the examples side), advanced/security/*, and how-to/authentication-error-status-code.
  - DoD: The golden matches.
- [x] **P6-07** Make the credentials of HTTPBearer and HTTPDigest type parameters (Q-12 option A) — deps: P6-03 — agent: `impl` (2026-12-23 done. Reviewed (approved). Findings fixed. D-073.)
  - Content: Make them `HTTPBearer[T ~struct{Scheme, Credentials string}]` and `HTTPDigest[T …]`, supplying `*T` (D-073). This allows several `HTTPBearer` instances with different names in the same scope, and `HTTPBearer` and `HTTPDigest` do not collide in the registry. Remove `HTTPDigestCredentials` from P6-03 (option B), and keep `HTTPAuthorizationCredentials` as the default `T` (the language has no default type arguments, so show how to write `security.HTTPBearer[security.HTTPAuthorizationCredentials]{}` in the examples and godoc). Make the masking of secrets (`LogValue` and others) and `Validate` correspond to `T` (assuming `T` embeds the type).
  - DoD: The golden (1706 requests against the real FastAPI) passes unchanged. A test that registers two `HTTPBearer` instances with different names in the same App passes. `docs/design/api.md` §2.3 and §12, and the `HTTPDigestCredentials` description in `docs/compat.md` §4.44, are updated. Reviewed.
