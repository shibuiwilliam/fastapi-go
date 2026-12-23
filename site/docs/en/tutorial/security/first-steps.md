# Security - First Steps

Suppose your backend API is on one domain and a frontend is on another, and the frontend needs to know who the user is. This page protects a route with a bearer token, using the OAuth2 password flow. The route only receives the token. The next pages check it.

## The flow in short { #the-flow-in-short }

In the **password flow**, the user types a username and a password in the frontend. The frontend sends them to a route of the backend, and the backend answers with a token. The frontend keeps the token and sends it in the `Authorization` header of every later request, as `Authorization: Bearer <token>`. This page covers the last part: a route that needs the header. The route that issues the token comes in [Simple OAuth2 with Password and Bearer](simple-oauth2.md).

## Write the code { #write-the-code }

The scheme provides the token as a value of a type that you choose. Define the type first. A named type tells this credential apart from every other string in the app:

{* examples/security-first-steps/main.go region[token] *}

The handler asks for the token with a `depends:""` field, as it does for any dependency. This route returns the token that it received:

{* examples/security-first-steps/main.go region[handler] *}

In the function that builds the app, register the scheme with `fastapi.ProvideSecurity`, and then the route:

{* examples/security-first-steps/main.go region[register] *}

`security.OAuth2PasswordBearer[Token]` says three things:

- The route needs a bearer token, which it reads from the `Authorization` header.
- The credential has the type `Token`.
- The token is issued by a route at `token`. `TokenURL` is a relative URL, and it is part of the OpenAPI document. This example does not have that route yet.

## Run it { #run-it }

Run the example from the root of the repository:

```sh
go run ./examples/security-first-steps
```

## Check it { #check-it }

Open the interactive docs at `http://127.0.0.1:8000/docs`. The page has an **Authorize** button, which opens a form for the password flow. You cannot log in yet, because the example has no login route.

Call the route without a token. The scheme answers `401`, and the `WWW-Authenticate` header tells the client which kind of credential is missing:

{* compat/testdata/golden/security-first-steps/001/responses.json case[no-auth] headers[content-type,www-authenticate] *}

With a token, the handler runs and returns the token:

{* compat/testdata/golden/security-first-steps/001/responses.json case[bearer] *}

The scheme compares the word `Bearer` without regard to case, and it takes the token from the rest of the header. A different scheme in the header, such as `Basic`, is a `401`:

{* compat/testdata/golden/security-first-steps/001/responses.json case[basic-scheme] headers[content-type,www-authenticate] *}

/// danger | The scheme does not check the token
This example accepts any token. A request with `Authorization: Bearer testtoken` gets a `200`. The scheme checks the form of the header and never the value of the token. Your dependency has to check it, and the next pages do.

The header `Authorization: Bearer`, with no token, is not an error for `OAuth2PasswordBearer`. The handler receives an empty token:

{* compat/testdata/golden/security-first-steps/001/responses.json case[scheme-only] *}

A dependency that verifies the token must treat an empty token as invalid.
///

## What is in the OpenAPI document { #openapi }

The interactive docs know how to authenticate because the OpenAPI document describes the scheme. The `components` hold the scheme, with the flow and the token URL:

{* compat/testdata/golden/security-first-steps/001/openapi.json path[$.components.securitySchemes] *}

The route lists the scheme in its `security`, which tells the docs that the route needs authorization:

{* compat/testdata/golden/security-first-steps/001/openapi.json path[$.paths./items/.get.security] *}

## The configuration is checked { #the-configuration-is-checked }

A struct literal accepts anything, so `fastapi.ProvideSecurity` checks the scheme when you register it. A scheme without a `TokenURL`, for example, is a mistake that `Build` reports, together with the other definition errors, so the app does not start. To check a scheme earlier, or one that you do not register, call `security.Validate(scheme)`.

## Recap { #recap }

- `security.OAuth2PasswordBearer[T]{TokenURL: "token"}` documents the password flow and reads a bearer token from the `Authorization` header.
- Register it with `fastapi.ProvideSecurity`, and ask for the token with a `depends:""` field of type `T`.
- Without a valid header form, the route answers `401` with `WWW-Authenticate: Bearer`.
- The scheme never checks the token. That is the job of the next dependency.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **A scheme is a value of the `security` package.** FastAPI creates `OAuth2PasswordBearer(tokenUrl="token")` and puts it in `Depends`. FastAPI Go builds `security.OAuth2PasswordBearer[Token]{TokenURL: "token"}`, registers it once, and asks for the `Token` with a tagged field.
* **The token has a type that you choose.** The type parameter turns the string into a named type, which identifies the dependency.
* **The configuration is validated.** FastAPI's constructor requires `tokenUrl`. FastAPI Go checks the struct when the app builds, and you can call `security.Validate` to check it earlier.
* **The same answers.** The status codes, the `WWW-Authenticate: Bearer` header, the empty token for `Authorization: Bearer`, and the OpenAPI document are the same as in FastAPI.

See also: [Intentional differences](../../compatibility/differences.md).
