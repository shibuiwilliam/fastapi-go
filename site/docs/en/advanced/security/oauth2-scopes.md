# OAuth2 Scopes

OAuth2 scopes give each token a list of permissions, so that a token can read the user's profile and not their items, for example. This page adds scopes to the password flow of the [security tutorial](../../tutorial/security/oauth2-jwt.md): the login route puts scopes in the token, each route declares the scopes it needs, and a dependency checks them.

/// warning | Scopes are a declaration, not a check
A `security:"scope"` tag does two things: it documents the scope in the OpenAPI document, and it hands the scope to the dependencies below it as `fastapi.SecurityScopes`. It does not compare anything with the token. The code that rejects a token without the scope is yours, and this page shows where it goes. The security scheme itself only reads the bearer string from the `Authorization` header and does not validate it. A route that has scopes but no dependency that checks them accepts every token that its other dependencies accept, which is any bearer string if none of them validates the token. The example validates the signature in `getCurrentUser`, and checks the scopes there too.
///

## How scopes fit together { #how-scopes-fit-together }

The flow has four parts:

1. The scheme `security.OAuth2PasswordBearer` lists the scopes that exist, with a description of each. The interactive docs show them in the **Authorize** dialog.
2. The login route reads the `scope` field of the form, which holds scopes separated by spaces, and writes the scopes into the token.
3. Each route declares the scopes it needs with a `security` tag on the dependency field.
4. One dependency reads the token, receives the needed scopes as `fastapi.SecurityScopes`, and answers `401` when the token lacks one.

/// info
OAuth2 itself does not say what a scope means. It is only a string, usually `things:read`, `me`, or `items`. The meaning is up to your app.
///

The example is based on the code of the previous pages. The token handling is the same minimal HS256 token as in [OAuth2 with a password, and JWT tokens](../../tutorial/security/oauth2-jwt.md), and the password hash is a stand-in. Read the warnings of that page before you use any of it.

## Declare the scopes in the scheme { #declare-the-scopes-in-the-scheme }

The scheme takes the list of scopes with their descriptions:

{* examples/security-oauth2-scopes/main.go region[scheme] hl[3,4,5] *}

The descriptions appear in the OpenAPI document, in the `scopes` of the flow:

{* compat/testdata/golden/security-oauth2-scopes/005/openapi.json path[$.components.securitySchemes] *}

## Put the scopes in the token { #put-the-scopes-in-the-token }

The login route reads the form with `security.OAuth2PasswordRequestForm`. Its method `Scopes()` returns the scopes of the `scope` field as a slice. The route joins them with spaces and stores them in the `scope` claim of the token, which is the claim that OAuth2 uses for this:

{* examples/security-oauth2-scopes/main.go region[login] hl[8] *}

The route answers with this model, and `createAccessToken` writes the claims `sub` (the user name), `scope` (the scopes joined with spaces), and `exp` (the expiry time):

{* examples/security-oauth2-scopes/main.go region[token-model,create-token] *}

The client asks for the scopes in the form, with spaces between them (`me+items` in a form body):

{* compat/testdata/golden/security-oauth2-scopes/005/responses.json case[login-me-items] show[request] *}

/// danger | The example grants whatever the client asks for
This login route copies the requested scopes into the token without asking whether the user may have them. The user `johndoe` can ask for `admin` and gets a token that says so, as the case `login-unknown-scope` of the tests shows. The code does this for brevity, and so does the FastAPI tutorial. In a real app, intersect the requested scopes with the scopes that the user is allowed to have, and put only the result in the token.
///

## Declare the scopes in the routes { #declare-the-scopes-in-the-routes }

A route declares what it needs with a `security` tag on the field of the dependency. The tag lists scopes separated by spaces. These types are two dependencies with different roles: `CurrentUser` is the user that the token names, and `ActiveUser` is that user when they are not disabled.

{* examples/security-oauth2-scopes/main.go region[user-types] *}

The second dependency asks for `CurrentUser` and declares the scope `me`:

{* examples/security-oauth2-scopes/main.go region[get-current-active-user] hl[2] *}

The routes then declare the scopes they add. `GET /users/me/` asks for the active user, so it needs `me`. `GET /users/me/items/` asks for the active user with the extra scope `items`, so it needs `items` and `me`. `GET /status/` asks for the plain `CurrentUser`, so it needs no scope:

{* examples/security-oauth2-scopes/main.go region[read-users-me,read-own-items,read-system-status] hl[2,7,12] *}

The scopes go along the dependencies. When the handler asks for `ActiveUser`, the framework passes the scopes of the whole chain to the dependency at the bottom, which is `getCurrentUser`. There is one shared token dependency, and its `SecurityScopes` differs from route to route. The OpenAPI document records the scopes for each route:

{* compat/testdata/golden/security-oauth2-scopes/005/openapi.json path[$.paths./users/me/items/.get.security] *}

Register the providers and the routes:

{* examples/security-oauth2-scopes/main.go region[app] *}

## Check the scopes { #check-the-scopes }

`getCurrentUser` is the dependency that reads the token and receives `fastapi.SecurityScopes`. Its field `Scopes` holds the scopes that the route needs, without duplicates, in the order in which the framework found them. `ScopeStr()` joins them with a space.

The code first builds the `WWW-Authenticate` header. When the route needs scopes, the header says which ones, as the OAuth2 specification suggests. Then it prepares the error for an invalid token:

{* examples/security-oauth2-scopes/main.go region[authenticate-value] *}

The whole dependency decodes the token, finds the user, and checks the scopes:

{* examples/security-oauth2-scopes/main.go region[get-current-user] hl[2,6:7,35:49] *}

The scope check is the last part. It compares every required scope with the scopes in the token, and compares whole strings. The token scope `me-prefix` does not give the scope `me`:

{* examples/security-oauth2-scopes/main.go region[check-scopes] *}

Three points make this check safe:

- **The check runs after the token is verified.** The scopes are read from a token whose signature and expiry were already checked. A scope in a token that failed those checks is never looked at.
- **Every required scope must be present.** The loop returns an error at the first missing scope. A token with more scopes than needed passes, and a token with fewer does not.
- **An unknown user is not told apart from a bad token.** Both answer `Could not validate credentials`. The message `Not enough permissions` is reserved for a token that is valid and names an existing user.

/// warning | Treat the `scope` claim as input
The `scope` claim is data that arrives in a request, even though you signed it. If its type is wrong, this example returns an error, which is a `500` response. The FastAPI tutorial does the same, with an `AttributeError`. Do not let an unexpected claim grant access. An unexpected value must fail the request, never skip the check.
///

## Try it { #try-it }

Run the example:

```sh
go run ./examples/security-oauth2-scopes
```

Open `http://127.0.0.1:8000/docs`, click **Authorize**, and log in as `johndoe` with the password `secret`. Tick the scopes you want. The docs send them in the login form and use the token for the later requests.

In the tests of the example, the token of a user who asked only for `me` can read `GET /users/me/`:

{* compat/testdata/golden/security-oauth2-scopes/005/responses.json case[me-users-me] show[response] *}

The same token cannot read `GET /users/me/items/`. The header says which scopes the route needs:

{* compat/testdata/golden/security-oauth2-scopes/005/responses.json case[me-users-me-items] headers[content-type,www-authenticate] *}

A token with both scopes can:

{* compat/testdata/golden/security-oauth2-scopes/005/responses.json case[me-items-users-me-items] *}

`GET /status/` needs no scope, so any valid token reads it:

{* compat/testdata/golden/security-oauth2-scopes/005/responses.json case[me-status] *}

A request without a token is not authenticated:

{* compat/testdata/golden/security-oauth2-scopes/005/responses.json case[no-auth-users-me-items] headers[content-type,www-authenticate] *}

A token for a user that does not exist, and a token that is not valid at all, give the same answer:

{* compat/testdata/golden/security-oauth2-scopes/005/responses.json case[unknown-me-users-me,garbage-users-me] headers[content-type,www-authenticate] *}

A user who is disabled is refused by the second dependency, after the scope check passed:

{* compat/testdata/golden/security-oauth2-scopes/005/responses.json case[alice-me-users-me] *}

## Third-party integrations { #third-party-integrations }

An OAuth2 provider such as Google, GitHub, or Microsoft can issue tokens for your API. Use `security.OAuth2AuthorizationCodeBearer`, which takes an `AuthorizationURL`, a `TokenURL`, and the scopes. Your dependency then verifies the token that the provider issued, with the keys and rules of the provider. That part is specific to the provider, and the framework does not do it for you.

## Recap { #recap }

- List the scopes in the scheme, put the granted scopes in the token, and declare the needed scopes with `security` tags.
- `fastapi.SecurityScopes` carries the scopes of the whole dependency chain to one dependency, and that dependency must compare them with the token.
- A scope is a plain string. Compare whole strings, check the token before its scopes, and grant only scopes the user may have.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **A tag, not `Security(...)`.** FastAPI writes `Security(get_current_active_user, scopes=["items"])`. FastAPI Go writes the field `User ActiveUser` with the tag `security:"items"`. Outside a struct, `fastapi.Security[T]("items")` declares the same for `fastapi.Dependencies`.
* **Two types for two dependencies.** FastAPI tells `get_current_user` and `get_current_active_user` apart by the function. FastAPI Go uses the named types `CurrentUser` and `ActiveUser`.
* **The scopes are a field.** FastAPI passes `security_scopes: SecurityScopes`. FastAPI Go has a `Scopes fastapi.SecurityScopes` field in the input struct, with `Scopes` and `ScopeStr()`.
* **Same answers.** The status codes, the `WWW-Authenticate: Bearer scope="..."` header, the messages, and the OpenAPI scopes match FastAPI in the compatibility tests.
* **Placeholders for the hash and the token.** The tutorial uses Argon2 and PyJWT. The example uses a salted SHA-256 and a small HS256 token so that it needs no dependency. Use `golang.org/x/crypto/argon2` or bcrypt, and a maintained JWT library, in an app.

See also: [Intentional differences](../../compatibility/differences.md).
