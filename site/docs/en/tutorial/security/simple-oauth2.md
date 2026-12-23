# Simple OAuth2 with Password and Bearer

This page completes the password flow. It adds the route where the client sends a username and a password and receives a token, and it makes the dependencies reject unknown tokens and inactive users. The code is deliberately simple, and it is not secure: [the warning about the fake database](#the-users-and-the-fake-database) lists what to replace.

## Get the username and password { #get-the-username-and-password }

The OAuth2 specification says that the client sends the `username` and the `password` as **form data**. It does not accept JSON for these fields. The form can also carry a `scope`, a string with scopes that are separated by spaces. This page does not use scopes. The [advanced guide](../../advanced/security/oauth2-scopes.md) does.

## The `OAuth2PasswordRequestForm` { #oauth2passwordrequestform }

`security.OAuth2PasswordRequestForm` is a struct dependency that reads these form fields. It needs no registration. Ask for it with a `depends:""` field:

| Field | Form field | Rule |
|---|---|---|
| `Username` | `username` | Required. |
| `Password` | `password` | Required. |
| `GrantType` | `grant_type` | Optional. When it is sent, it must be `password`. |
| `Scope` | `scope` | Optional. The method `Scopes()` returns the scopes as a `[]string`. |
| `ClientID` | `client_id` | Optional. |
| `ClientSecret` | `client_secret` | Optional. |

An empty value counts as missing, as for any form field. The form is a dependency, not a form model, so the OpenAPI document and the `422` errors are the same as in FastAPI. The OpenAPI schema of the body marks the password as `format: password`, as FastAPI does:

{* compat/testdata/golden/security-simple-oauth2/003/openapi.json path[$.components.schemas.Body_login_token_post] *}

/// tip
The password and the client secret of the form print as `[REDACTED]` with `fmt` and `slog`, so logging the form by mistake does not write the password. This protection ends when you copy `in.Form.Password` into a plain `string`, so do not log that copy either.
///

## The users and the fake database { #the-users-and-the-fake-database }

The user models are the ones of the previous page, and `UserInDB` adds the stored password hash. Embedding `User` in the struct takes the place of inheritance:

{* examples/security-simple-oauth2/main.go region[user,user-in-db] *}

The dependencies use two types, one for each step: `CurrentUser` for the user that the token names, and `ActiveUser` for the user that is not disabled. Two types, not one, because a dependency is identified by its type:

{* examples/security-simple-oauth2/main.go region[user-types] *}

The database is a map with two users. `alice` is disabled. The "hash" of a password is the password with `fakehashed` in front:

{* examples/security-simple-oauth2/main.go region[fake-db] *}

/// danger | This is not secure
Do not copy this code into an app.

- `fakeHashPassword` is not a hash function. Anyone who sees the stored value reads the password.
- The token is the user name. Anyone who knows a user name can be that user.

The next page replaces the token with a signed token and the hash with a salted hash. Even there, the hash is a placeholder, and the page says what to use instead.
///

## The login route { #the-login-route }

The route reads the form, finds the user, hashes the password that it received, and compares the result with the stored hash. When everything matches, it answers with the token. The OAuth2 specification says that the answer is a JSON object with an `access_token` and a `token_type` of `bearer`:

{* examples/security-simple-oauth2/main.go region[login] hl[13] *}

The comparison uses `crypto/subtle.ConstantTimeCompare`, not `==`. The time of `==` depends on how many bytes match, which can help an attacker guess a secret one byte at a time. `ConstantTimeCompare` returns `1` for two empty values, so check that a value is not empty before you compare it. Here, the form already refuses an empty password, and the computed hash always starts with `fakehashed`.

/// danger | The early return leaks which users exist
When the user is unknown, this route answers at once. When the user is known, it hashes the password first, so the known case takes longer. An attacker can measure the difference and learn which names exist. The code mirrors the Python tutorial, and you should not copy it. [The next page](oauth2-jwt.md) does the same hashing work for an unknown user as for a known one, and it gives the same answer for both.
///

## Update the dependencies { #update-the-dependencies }

The dependency `getCurrentUser` now looks the token up. When no user has that token, it answers `401` with `WWW-Authenticate: Bearer`, which is what the OAuth2 specification asks for:

{* examples/security-simple-oauth2/main.go region[get-current-user] *}

A second dependency asks for the first one and rejects disabled users with `400`. The routes ask for this one:

{* examples/security-simple-oauth2/main.go region[get-active-user] *}

The route `GET /users/me` asks for the active user, and the app registers everything:

{* examples/security-simple-oauth2/main.go region[read-users-me] *}

{* examples/security-simple-oauth2/main.go region[app] *}

## See it in action { #see-it-in-action }

Run the example from the root of the repository:

```sh
go run ./examples/security-simple-oauth2
```

Open `http://127.0.0.1:8000/docs`, click **Authorize**, and log in as `johndoe` with the password `secret`. The docs call the login route with a form, and they send the token with the later requests.

### Authenticate { #authenticate }

The login route answers with the token:

{* compat/testdata/golden/security-simple-oauth2/003/responses.json case[login-ok] *}

A wrong password and an unknown user get the same answer:

{* compat/testdata/golden/security-simple-oauth2/003/responses.json case[login-wrong-password] *}

The request must be a form. JSON is not accepted, and the missing fields are reported as validation errors:

{* compat/testdata/golden/security-simple-oauth2/003/responses.json case[login-json-body] *}

When `grant_type` is sent, it must be `password`:

{* compat/testdata/golden/security-simple-oauth2/003/responses.json case[login-grant-type-bad] *}

### Get your own user data { #get-your-own-user-data }

With the token in the header, `GET /users/me` returns the user, including the stored hash. A real route would use a response model without it:

{* compat/testdata/golden/security-simple-oauth2/003/responses.json case[bearer] *}

A token that no user has is a `401`. An empty token is a `401` too, because the scheme passes an empty token on, and no user has it:

{* compat/testdata/golden/security-simple-oauth2/003/responses.json case[me-empty-token] headers[content-type,www-authenticate] *}

### Inactive user { #inactive-user }

`alice` is a disabled user. Her token is valid, and the second dependency answers `400`:

{* compat/testdata/golden/security-simple-oauth2/003/responses.json case[me-alice-disabled] *}

## Recap { #recap }

- The login route reads `security.OAuth2PasswordRequestForm` as a struct dependency.
- It answers with `access_token` and `token_type`. Later requests send the token as a bearer token.
- Dependencies can build on each other: the token, then the user, then the active user.
- Compare secrets with `subtle.ConstantTimeCompare`, check for empty values first, and do the same work for known and unknown users.
- Do not log passwords and tokens.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **The form is a struct dependency.** FastAPI uses `Annotated[OAuth2PasswordRequestForm, Depends()]`. FastAPI Go uses a `depends:""` field of the type `security.OAuth2PasswordRequestForm`. The OpenAPI body and the `422` details are the same as FastAPI's.
* **Scopes are a method.** FastAPI has the attribute `form_data.scopes`. FastAPI Go has the method `Scopes()`, which splits `scope` on whitespace.
* **Secrets are hidden in logs.** The password and the client secret print as `[REDACTED]`.
* **Constant-time comparison.** The tutorial of FastAPI compares the hashes with `==`. FastAPI Go compares them with `crypto/subtle.ConstantTimeCompare`. `fakeHashPassword` and the token are placeholders, as in the tutorial.
* **An `HTTPException` is returned.** `get_current_user` raises it in Python. In Go, the dependency returns it, with the `WWW-Authenticate` header in its `Headers`.

See also: [Intentional differences](../../compatibility/differences.md).
