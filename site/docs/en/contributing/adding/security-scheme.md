# Adding a Security Scheme

This page explains how to add a security scheme to the `security` package, or a scheme of your own that follows the same shape. A security scheme reads a credential from a request. A mistake here is a mistake in the protection of an app, so this page also lists what a reviewer checks.

## What must match FastAPI { #what-must-match-fastapi }

The status code and the `WWW-Authenticate` header of every failure must match FastAPI exactly. This is part of the compatibility policy, and clients depend on it.

- A missing or invalid credential is `401` with the body `{"detail":"Not authenticated"}`, unless the scheme says otherwise.
- The `WWW-Authenticate` value depends on the scheme. `HTTPBearer` and the OAuth2 schemes send `Bearer`. The API key schemes send `APIKey`. `HTTPBasic` sends `Basic`, with the realm when there is one.
- The scheme name in OpenAPI defaults to the FastAPI class name.

Take the expected values from the FastAPI source and tests in `.ref/fastapi`: the module for the scheme in `fastapi/security/`, and the tests of the same name. Do not take them from memory. The existing tests of `security/` show the form: they compare against output that was recorded from FastAPI.

## Shape of a scheme { #shape-of-a-scheme }

A scheme is a struct, and you configure it with a struct literal. It implements `fastapi.SecurityScheme[T]`, where `T` is the credential type that the scheme supplies to handlers. It has three methods:

- `Authenticate(ctx, conn)` reads the credential from the connection and returns it, or an error. It receives an `HTTPConnection`, so it works for WebSocket routes too. It must not panic when `conn` is nil.
- `SecuritySchemeName()` returns the key under `components.securitySchemes`. It must not be empty.
- `OpenAPISecurityScheme()` returns the OpenAPI Security Scheme Object. It must not be nil.

The name and the object must be the same on every call. The framework reads them once, when the app registers the scheme with `fastapi.ProvideSecurity`. A scheme may be called from many requests at the same time, so it must not keep state that changes.

Follow these conventions of the existing schemes:

- **Errors.** Return a `*fastapi.HTTPException` from a field `NotAuthenticatedError func() *fastapi.HTTPException`, so that an app can replace the error, as the FastAPI how-to for the old `403` does. A nil function, or a function that returns nil, falls back to the default `401` with its `WWW-Authenticate` header.
- **Optional credentials.** A field `DisableAutoError` turns the failure into the zero value (or nil, for a pointer type), the way `auto_error=False` does in FastAPI. The field is a negation so that the default, which is on, is the Go zero value.
- **Configuration mistakes.** A missing name or URL is a mistake that Go cannot catch at compile time, because the scheme is a struct literal. Give the scheme a `Validate() error` method. `ProvideSecurity` calls it, and a problem becomes an error of `Build`. `security.Validate` runs the same check earlier, if you want it.
- **Secrets.** A credential type that holds a secret implements `slog.LogValuer` and `fmt.Formatter`, so that `%v`, `%+v`, `%#v`, and slog show `[REDACTED]`. For an HTTP scheme, embed `security.HTTPCredentials`, which already does this.
- **Scopes.** A scope that a route declares is documentation in OpenAPI and a value that the handler can read as `fastapi.SecurityScopes`. The framework does not enforce it. Enforcement is the job of the dependency that receives `SecurityScopes`, as in FastAPI.

## OpenAPI { #openapi }

The `security` entry of an operation and `components.securitySchemes` are built from the dependency graph of the route. The graph for documentation ignores overrides, so a test that replaces the scheme with `Override` does not remove it from the documentation. This is what FastAPI does.

Two different Scheme Objects under the same scheme name are a mistake, because FastAPI would silently document only the last one. FastAPI Go reports it as an error when it builds the OpenAPI document. Two schemes with the same content are merged into one. Give each scheme its own `SchemeName` when the content differs.

Check the output with a golden test against the OpenAPI that FastAPI produces. See [Compatibility Tests](../testing/compat.md).

## Security review { #security-review }

A reviewer reads a new scheme with these questions.

- **Constant-time comparison.** Code that compares a credential with a secret, in the scheme or in an example, uses `crypto/subtle.ConstantTimeCompare`. A plain `==` leaks how many leading bytes match.
- **The empty value.** When a scheme is optional, the empty string means "not authenticated". `ConstantTimeCompare` returns 1 for two empty strings, so a check must first make sure that the credential is not empty. An example must not start when its secret is not configured, or it would accept a request without a credential.
- **Fail closed.** A scheme with a missing name, an undecodable value, or a header in an unexpected encoding rejects the request. Header bytes are decoded as Latin-1, as in Starlette, so a non-ASCII secret does not match, as in FastAPI.
- **No secrets in logs and errors.** A credential is not part of an error message, a log line, or a panic message. Use the redaction types.
- **Tests from FastAPI.** The tests cover the cases of the FastAPI tests for the same scheme: a missing header, a wrong scheme word, an empty value, a bad encoding, and the exact status and headers. Add the cases where FastAPI differs from what you expect. Reproduce them, and write the difference in the pull request.

A weak default is a defect, also when the documentation warns about it. If you are not sure that a default is safe, ask in an issue before you write the code. A vulnerability in an existing scheme is not reported in a public issue; follow the [security policy](https://github.com/shibuiwilliam/fastapi-go/blob/main/SECURITY.md).

## Where the rules live { #where-the-rules-live }

- [API design: the security package and security schemes](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/design/api.md) (Japanese)
- [Package documentation of `security`](https://github.com/shibuiwilliam/fastapi-go/blob/main/security/doc.go)
- [Compatibility record](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/compat.md) (Japanese)
