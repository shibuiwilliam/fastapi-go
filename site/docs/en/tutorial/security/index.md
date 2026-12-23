# Security

There are many ways to handle security, authentication, and authorization. FastAPI Go gives you the building blocks as dependencies, in the `security` package, and documents them in OpenAPI so that the interactive docs can use them. This page gives the background and a map of the pages that follow.

## In a hurry? { #in-a-hurry }

If you do not care about the terms, go to the next pages. They build a login with a username and a password, step by step:

1. [First steps](first-steps.md) protects a route with a bearer token.
2. [Get the current user](get-current-user.md) turns the token into a user.
3. [Simple OAuth2 with a password and a bearer token](simple-oauth2.md) adds the login route.
4. [OAuth2 with a password, and JWT tokens](oauth2-jwt.md) adds password hashing and signed tokens.

## OAuth2 { #oauth2 }

OAuth2 is a specification that defines several ways to handle authentication and authorization. It calls each way a **flow**. The flows are "implicit", "password", "client credentials", and "authorization code".

The tutorial uses the **password flow**. The client sends a `username` and a `password` to the backend, which answers with a token. The client then sends the token in the `Authorization` header of later requests. The token is a credential, like a temporary key, so keep it secret. OAuth2 does not encrypt the traffic. Serve the app over HTTPS, or the token and the password can be read on the network.

## OpenID Connect { #openid-connect }

OpenID Connect is another specification, based on OAuth2, which some sign-in providers use. OpenAPI describes it with an `openIdConnect` scheme, and FastAPI Go has `security.OpenIDConnect` for it.

## OpenAPI security schemes { #openapi-security-schemes }

OpenAPI, the standard that FastAPI Go uses for the document of your API, defines security schemes of these kinds, and the `security` package supports them:

- `apiKey`: a key in a query parameter, a header, or a cookie.
- `http`: standard HTTP authentication, such as `basic`, `bearer`, and `digest`.
- `oauth2`: the OAuth2 flows.
- `openIdConnect`: OpenID Connect.

When a route depends on a scheme, FastAPI Go adds the scheme to the OpenAPI document, and the interactive docs show how to authenticate. You do not write that part.

## The schemes in the `security` package { #the-schemes-in-the-security-package }

You build a scheme with a struct literal, such as `security.OAuth2PasswordBearer[Token]{TokenURL: "token"}`, and register it with `fastapi.ProvideSecurity`. A handler or another provider asks for the credential with a `depends:""` field of the type that the scheme provides.

| Scheme | The value that the dependency receives |
|---|---|
| `security.OAuth2PasswordBearer[T]` | `T`, the bearer token without the `Bearer ` prefix |
| `security.OAuth2AuthorizationCodeBearer[T]` | `T`, the bearer token without the `Bearer ` prefix |
| `security.OAuth2[T]` | `T`, the whole `Authorization` header |
| `security.OpenIDConnect[T]` | `T`, the whole `Authorization` header |
| `security.APIKeyHeader[T]`, `security.APIKeyQuery[T]`, `security.APIKeyCookie[T]` | `T`, the key |
| `security.HTTPBasic` | `*security.HTTPBasicCredentials` |
| `security.HTTPBearer[T]` | `*T`, by default `*security.HTTPAuthorizationCredentials` |
| `security.HTTPDigest[T]` | `*T`, by default `*security.HTTPAuthorizationCredentials` |

`T` is a type that you choose, such as `type Token string`. A dependency is identified by its type, so each scheme gets its own type, and an app can use several schemes at once.

A scheme only reads the credential. When it finds none, it answers `401` with `{"detail":"Not authenticated"}` and a `WWW-Authenticate` header. To get the zero value instead, set `DisableAutoError: true` on the scheme.

/// danger | A scheme does not check the credential
A scheme checks the form of the request, for example that the `Authorization` header says `Bearer`. It never checks the token or the key. Your dependency does that. With `OAuth2PasswordBearer` and `OAuth2AuthorizationCodeBearer`, the header `Authorization: Bearer` without a token is not an error for the scheme. It provides an empty token, so your dependency must treat an empty value as invalid.
///

/// danger | Compare credentials in constant time
Do not compare a key or a token with `==`. Use `crypto/subtle.ConstantTimeCompare`. It returns `1` for two empty values, so check that the value is not empty first, for example `in.Key != "" && subtle.ConstantTimeCompare([]byte(in.Key), []byte(want)) == 1`. This matters most with `DisableAutoError`, where a missing key arrives as `""`. Without the check, a request with no key passes whenever the configured key is also empty. Make the app refuse to start when the configured key is empty.

`ConstantTimeCompare` returns at once when the two values differ in length. If the length is also secret, compare `sha256.Sum256` digests of both. This comparison is for keys and tokens, not for passwords. Never store or compare a password as plain text: compare the output of a password-hash verifier (Argon2id, bcrypt), as the OAuth2 pages do.
///

## Check the configuration { #check-the-configuration }

A scheme that is missing a required setting, such as an `APIKeyHeader` without a `Name` or an `OAuth2PasswordBearer` without a `TokenURL`, would not work. `fastapi.ProvideSecurity` checks the scheme, and a mistake becomes an error of `Build`, so the app does not start. To check a scheme earlier, for example a setting that you read at startup, call `security.Validate(scheme)`.

## Secrets in logs { #secrets-in-logs }

The credentials that the schemes provide, such as `security.HTTPBasicCredentials` and `security.OAuth2PasswordRequestForm`, show `[REDACTED]` in place of a password or a secret when you print them with `fmt` or log them with `slog`. This is a precaution against a mistake. The fields are still plain strings that you can copy, and the JSON handler of `slog` writes a slice, a map, or a struct that contains them with `encoding/json`, which does not hide them. Log the credentials value itself, or nothing at all.

Not every credential is hidden. A credential of type `T ~string`, such as the token of `OAuth2PasswordBearer` or an API key, is a plain string: `slog` and `fmt` print it as it is. Do not log it.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **Schemes are values, registered once.** FastAPI creates `OAuth2PasswordBearer(tokenUrl="token")` and passes it to `Depends`. FastAPI Go builds `security.OAuth2PasswordBearer[Token]{TokenURL: "token"}` and registers it with `fastapi.ProvideSecurity`.
* **The credential has a type that you choose.** The `[T ~string]` type parameter names the token. `HTTPBearer[T]` and `HTTPDigest[T]` take a struct type that embeds `security.HTTPCredentials`.
* **`auto_error=False` is `DisableAutoError: true`.** FastAPI returns `None` when a credential is missing. FastAPI Go returns the zero value of the type, which is `""` for string credentials and `nil` for the pointer credentials of `HTTPBasic`, `HTTPBearer` and `HTTPDigest`. For strings, an empty value means "not authenticated".
* **The configuration is checked.** FastAPI requires the constructor arguments. FastAPI Go checks the struct fields when the app builds.
* **Secrets are hidden in logs.** The credentials types print `[REDACTED]`. FastAPI prints them.
* **Two schemes cannot share a name with different settings.** If two different schemes use the same `SchemeName`, `Build` reports an error. FastAPI keeps the last one without a warning.

See also: [Intentional differences](../../compatibility/differences.md).
