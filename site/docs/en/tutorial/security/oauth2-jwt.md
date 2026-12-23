# OAuth2 with Password (and hashing), Bearer with JWT tokens

The previous page used a fake hash and a token that was only a user name. This page gives the app the structure of a real login: the passwords are stored as hashes, and the tokens are signed JWTs that expire. The code uses only the Go standard library, so parts of it are stand-ins that you must replace in a real app. Read the warning first.

/// danger | Read this before you copy anything
- **The password hash is a stand-in.** The example hashes a password with SHA-256 and the same salt for every user. SHA-256 is fast, which is the opposite of what a password hash needs. Do not use it for real passwords. Use Argon2id or bcrypt from a maintained module, such as `golang.org/x/crypto/argon2`, in an app that has its own `go.mod`.
- **The JWT code is minimal.** It implements only HS256, which is the part that this tutorial needs. Use a maintained JWT library in a real app.
- **The secret key is published.** The key in the source is in this documentation, so anyone can sign a token with it. Generate your own, and read it from your configuration at startup. Never commit it.
- **Login is not protected, and tokens cannot be revoked.** Serve the app over HTTPS only: the password and the bearer token travel in clear text otherwise. Limit failed logins per account and per address, because `POST /token` lets a client guess passwords at full speed. A token is valid until its `exp` even if the user changes the password or logs out; keep tokens short-lived and add a revocation list or refresh tokens if you need to cut a session.
///

## About JWT { #about-jwt }

JWT means "JSON Web Token". It is a string, such as `eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiJqb2huZG9lIn0.…`, with three parts separated by dots: a header, a payload, and a signature. The payload is a JSON object of **claims**. This page uses two:

- `sub`, the subject: who the token is for. Here it is the user name.
- `exp`, the expiration: when the token stops being valid, in seconds since the Unix epoch.

A JWT is signed, not encrypted. Anyone who has the token can read the payload, so do not put secrets in it. The signature, made with the secret key, only lets the server detect a token that someone changed or made up. The server does not need to store the tokens that it issues.

## The secret key { #the-secret-key }

The signature needs a secret key. The example keeps it in a constant, so that you can run it. `openssl rand -hex 32` makes a random key of this form:

{* examples/security-oauth2-jwt/main.go region[settings] *}

`accessTokenExpireMinutes` is how long a token is valid after the login.

## Password hashing { #password-hashing }

An app stores a hash of each password, not the password. When a user logs in, the app hashes the password that was sent and compares it with the stored hash, so a leak of the database does not give the passwords. A good password hash is slow on purpose and has a different random salt for every password.

The file `hash.go` of the example has the stand-in. It is marked as such in the source, and it shows the shape of a hash function and a verifier. The verifier compares in constant time:

{* examples/security-oauth2-jwt/hash.go region[hash] *}

## The tokens { #the-tokens }

`jwt.go` of the example makes and checks the tokens. It is not the part to study, because a library does it in a real app, but two of its rules matter when you choose one.

The function `decodeHS256` accepts only the algorithm `HS256`, so a token that says `none` or another algorithm is refused. It compares the signature with `hmac.Equal`, which takes constant time, and then it checks the claims, such as `exp`:

{* examples/security-oauth2-jwt/jwt.go region[decode] hl[13,16,27] *}

The function that makes a token puts the claims `sub` and `exp` into the payload, in this order. The clock `now` is a variable only so that the test can freeze it:

{* examples/security-oauth2-jwt/main.go region[create-token] *}

/// warning | A token without `exp` is valid
As in PyJWT, a token that has no `exp` claim passes the check. The login route of this example always sets one, but a token from another source would not be refused for lacking one. In a real app, make your JWT library require `exp`.
///

## The models and the dependencies { #the-models-and-the-dependencies }

The response of the login route is a `Token` struct. The scheme provides a `BearerToken`, which is the string of the bearer token, and the dependencies provide two user types, one for each step:

{* examples/security-oauth2-jwt/main.go region[token-model,bearer-token,user-types] *}

The users are the ones of the previous page: `User`, and `UserInDB` with the hash. The database has one user, `johndoe`, whose password is `secret`.

When the token is not valid, the dependencies answer with one error, the same for every kind of failure, so that the response does not help an attacker. It is a `401` with `WWW-Authenticate: Bearer`:

{* examples/security-oauth2-jwt/main.go region[credentials-exception] *}

The dependency `getCurrentUser` decodes the token and takes the user name from `sub`. A token with no `sub`, an empty `sub`, a `sub` that is not a string, or the name of a user that does not exist is refused in the same way:

{* examples/security-oauth2-jwt/main.go region[get-current-user] *}

## The login route { #the-login-route }

The function `authenticateUser` finds the user and verifies the password. When the user does not exist, it still hashes the password against a dummy hash, so that an unknown user takes about as long as a known user with a wrong password. This is what the previous page's route did not do:

{* examples/security-oauth2-jwt/main.go region[authenticate] *}

The login route uses it. It answers with the same `401` for an unknown user and a wrong password, and it creates the token with the user name as `sub`:

{* examples/security-oauth2-jwt/main.go region[login] *}

The app registers the scheme and the two dependencies, and then the routes:

{* examples/security-oauth2-jwt/main.go region[app] *}

## Check it { #check-it }

Run the example from the root of the repository:

```sh
go run ./examples/security-oauth2-jwt
```

Open `http://127.0.0.1:8000/docs`, click **Authorize**, and log in as `johndoe` with the password `secret`.

The login route answers with the token. The test of this page freezes the clock, so that the token in the output is always the same. A token that you get from a running server has another `exp`, and therefore another signature:

{* compat/testdata/golden/security-oauth2-jwt/004/responses.json case[login-ok] *}

With the token, `GET /users/me/` returns the user:

{* compat/testdata/golden/security-oauth2-jwt/004/responses.json case[me-ok] *}

A token that has expired is a `401`:

{* compat/testdata/golden/security-oauth2-jwt/004/responses.json case[me-expired] headers[content-type,www-authenticate] *}

The tests of the example send many other tokens, and each is a `401` with the same answer: signed with another key, signed with `HS384` or `HS512`, unsigned with the algorithm `none`, with a changed payload, with a cut-off signature, with two parts only, and not a token at all. A login with a wrong password, or with an unknown user, is a `401` as well:

{* compat/testdata/golden/security-oauth2-jwt/004/responses.json case[login-wrong-password] headers[content-type,www-authenticate] *}

/// danger | Do not log tokens or passwords
A `BearerToken` is a plain string, so `fmt` and `slog` print it as it is. Do not write a token to a log, an error message, or a trace, because anyone who reads it can use the token until it expires. Do not log the `Authorization` header in a middleware or an access log either, and do not put a token in a URL. The password and the client secret of `security.OAuth2PasswordRequestForm` print as `[REDACTED]`, but a copy in a plain string does not.
///

## Scopes { #scopes }

OAuth2 scopes give a token some permissions and not others. A scope is part of the token that your code puts there, and your dependency decides what it allows. The [advanced guide](../../advanced/security/oauth2-scopes.md) builds on this page and adds scopes.

## Recap { #recap }

- The server stores password hashes, and a login hashes the password that was sent and compares it with the stored hash in constant time.
- The login route answers with a signed token that has `sub` and `exp`.
- A dependency verifies the token on every request: the signature, the algorithm, and the claims.
- Every failure answers with the same `401` and `WWW-Authenticate: Bearer`, and an unknown user costs about the same time as a wrong password.
- The hash and the JWT code of the example are stand-ins. In a real app, use a password hash such as Argon2id or bcrypt and a maintained JWT library, keep the key out of the source, and do not log tokens.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **The libraries are replaced.** The FastAPI tutorial uses PyJWT and pwdlib. The example here uses the standard library only, and its password hash is a SHA-256 stand-in where FastAPI uses Argon2id. It is a different function, so the stored hashes are different, and the example's tests use passwords that both versions judge the same way.
* **The tokens are the same.** The tokens that the example makes are the same bytes as the ones PyJWT makes for the same claims in the same order, and the default checks are reproduced: `exp`, `nbf`, and `iat` must be integers, `sub` and `jti` must be strings, a non-empty `aud` is refused, and the algorithm must be `HS256`.
* **One small difference.** PyJWT accepts an `exp` that is a string of digits. The example does not.
* **The status codes are the same.** A failed login is a `401` with `WWW-Authenticate: Bearer`, as in FastAPI's tutorial.

See also: [Intentional differences](../../compatibility/differences.md).
