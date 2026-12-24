# Advanced Security

The [security tutorial](../../tutorial/security/index.md) builds a login with a password and a token. This section covers two features that go beyond it: permissions on tokens, and a simpler scheme for small internal tools.

/// warning
Read the [security tutorial](../../tutorial/security/index.md) first. These pages build on its dependencies, its `security` package schemes, and its warnings about comparing and logging secrets.
///

## The pages { #the-pages }

- [OAuth2 scopes](oauth2-scopes.md) puts scopes in a token, declares the scopes that each route needs, and checks them in one dependency. The page says clearly where the check is your job: a scope tag documents a requirement and does not enforce it.
- [HTTP Basic auth](http-basic-auth.md) reads a user name and a password from the `Authorization` header and compares them in constant time.

## Related pages { #related-pages }

Other pages that touch on security:

- [Authentication error status code](../../how-to/authentication-error-status-code.md) changes the status code that a scheme answers when the credential is missing.
- [Behind a proxy](../behind-a-proxy.md) explains why the app must not trust forwarded headers from an arbitrary client, which matters when you build URLs or check the client address.
- [Middleware](../middleware.md) covers CORS, host checking, and redirecting to HTTPS.
- [Request body limits](../request-body-limits.md) bounds the size of what a client can send.

## Habits for every scheme { #habits-for-every-scheme }

Whatever the scheme, three habits keep the checks sound:

1. **A scheme reads, your dependency checks.** The scheme verifies the form of the header and never the secret. Reject an empty token or key yourself.
2. **Compare secrets in constant time.** Use `crypto/subtle.ConstantTimeCompare`, check that the value is not empty first, and do not stop at the first failed comparison.
3. **Keep secrets out of logs and out of the source.** The credential types print `[REDACTED]`, but a copy in a `string` does not.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **The pages list their own differences.** This page only introduces them. See [OAuth2 scopes](oauth2-scopes.md#differences-from-fastapi) and [HTTP Basic auth](http-basic-auth.md#differences-from-fastapi).

See also: [Intentional differences](../../compatibility/differences.md).
