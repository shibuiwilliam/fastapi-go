# Use Old 403 Authentication Error Status Codes

When a request has no credentials, the security schemes answer `401 Not authenticated`. Older versions of FastAPI answered `403`, and a client that was written for that status may still expect it. This page shows how to get the old status back.

## The default { #the-default }

A scheme such as `security.HTTPBearer` rejects a request without credentials with the status `401`, the body `{"detail":"Not authenticated"}`, and a `WWW-Authenticate` header that names the scheme (`Bearer` for `HTTPBearer`). The HTTP specification asks for this pair: `401` means "not authenticated", and the header tells the client how to authenticate.

FastAPI answered `403` before version 0.122. If your clients depend on that, you can change the error that one scheme returns, and leave the others alone.

## Replace the error of a scheme { #replace-the-error-of-a-scheme }

Every scheme of the `security` package has a field `NotAuthenticatedError`. It is a function that returns the `*fastapi.HTTPException` to use when the credentials are missing. When the field is `nil`, the scheme uses its default `401`.

First, define a type for the credentials of this scheme. `security.HTTPBearer` provides a value of the type that you choose, and dependencies are identified by type, so this scheme gets a type of its own:

{* examples/authentication-error-status-code/main.go region[credentials] *}

A handler asks for the credentials with a `security:""` field:

{* examples/authentication-error-status-code/main.go region[handler] *}

Then register the scheme with `fastapi.ProvideSecurity`, and give it the function that builds the `403`:

{* examples/authentication-error-status-code/main.go region[scheme] hl[3:5] *}

`SchemeName` is the key of the scheme in `components.securitySchemes`. You do not need it to change the status. The example sets it so that the OpenAPI document names the scheme `HTTPBearer403`.

/// info | The function runs for every failure
The scheme calls `NotAuthenticatedError` each time it rejects a request: a missing header, a header without a token, and a scheme other than `Bearer`. Return a new `*fastapi.HTTPException` on each call. If the function returns `nil`, the scheme falls back to the default `401`.
///

## Check it { #check-it }

Run the example from the root of the repository:

```sh
go run ./examples/authentication-error-status-code
```

A request without the header gets the `403`. The response has no `WWW-Authenticate` header, because the exception that the example returns has none. It is the same answer that the old FastAPI gave:

{* compat/testdata/golden/authentication-error-status-code/001/responses.json case[no-auth] headers[*] *}

A header with another scheme, such as `Basic`, is rejected in the same way:

{* compat/testdata/golden/authentication-error-status-code/001/responses.json case[basic-scheme] *}

With a bearer token, the handler runs:

{* compat/testdata/golden/authentication-error-status-code/001/responses.json case[bearer] *}

The scheme does not check the token. It checks the form of the header, and your dependency has to check the value.

/// warning | You give up the `WWW-Authenticate` header
A `403` is not a challenge, so the exception of this example sends no `WWW-Authenticate` header, and a client cannot learn from the response how to authenticate. If you want the header with the new status, set it in the `Headers` map of the `*fastapi.HTTPException` that the function returns.
///

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **A field, not a subclass.** FastAPI asks you to subclass the scheme and override `make_not_authenticated_error`. FastAPI Go has no subclasses, so each scheme has the field `NotAuthenticatedError func() *fastapi.HTTPException`. The scheme's method `MakeNotAuthenticatedError()` returns what the field returns, or the default `401` when the field is `nil`.
* **The scheme has a name of its own.** The scheme name in OpenAPI is the name of the class in Python. In Go you set `SchemeName` yourself, as the example does with `HTTPBearer403`.
* **The responses match.** The status codes, the bodies, and the headers of the responses on this page, and the OpenAPI document, are the same as FastAPI's for the same app.

See also: [Security - First Steps](../tutorial/security/first-steps.md) and [Intentional differences](../compatibility/differences.md).
