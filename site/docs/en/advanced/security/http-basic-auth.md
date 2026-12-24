# HTTP Basic Auth

HTTP Basic is the simplest authentication scheme: the client sends a user name and a password in the `Authorization` header. This page reads them with `security.HTTPBasic` and then checks them in a way that does not leak information through timing.

/// danger | Use TLS
Basic credentials are base64 text, not encrypted. Anyone who can read the request can read the password. Serve an app that uses Basic over HTTPS only.
///

## Read the credentials { #read-the-credentials }

Register `security.HTTPBasic` with `fastapi.ProvideSecurity`. The scheme provides a `*security.HTTPBasicCredentials` with the fields `Username` and `Password`. A handler asks for it with a `depends:""` field:

{* examples/security-http-basic-auth/main.go region[simple-route,simple-app] hl[2,13] *}

This first version echoes what the client sent, so it checks nothing. Run it to see what the scheme does:

```sh
go run ./examples/security-http-basic-auth
```

The example serves the secure version of the next section. The tests of the example run both versions. Without the header, the scheme answers `401` with a `WWW-Authenticate` header, which makes a browser ask for a user name and a password:

{* compat/testdata/golden/security-http-basic-auth/006/responses.json case[no-auth] headers[content-type,www-authenticate] *}

With credentials, the handler receives them:

{* compat/testdata/golden/security-http-basic-auth/006/responses.json case[valid] *}

The scheme also rejects a header that is malformed: a value that is not base64, a value with no `:`, or a value that is not ASCII. These are `401` too, even when the scheme is set up to skip the automatic error (`DisableAutoError`), because the client did send a header and it is wrong:

{* compat/testdata/golden/security-http-basic-auth/006/responses.json case[no-colon] headers[content-type,www-authenticate] *}

The first `:` ends the user name, so a password can contain colons and a user name cannot. Either can be empty:

{* compat/testdata/golden/security-http-basic-auth/006/responses.json case[password-with-colon,empty-user] *}

/// note
The scheme name `Basic` is compared without regard to case, so `basic` and `BASIC` work. The credentials are decoded as ASCII, as FastAPI does. A user name or a password with other characters, for example UTF-8 text, is refused with `401`.
///

## Check the credentials { #check-the-credentials }

Reading the header is not authentication. The dependency of this section compares the credentials with the expected user name and password, and answers `401` when they do not match. It returns a `Username`, a named type, so that handlers can ask for the user name as a dependency:

{* examples/security-http-basic-auth/main.go region[username-type] *}

The check:

{* examples/security-http-basic-auth/main.go region[check] hl[6,9,10,11] *}

Four rules are at work in these lines:

1. **Compare in constant time.** `crypto/subtle.ConstantTimeCompare` takes the same time whether the first byte or the last byte differs. The `==` operator stops at the first difference. An attacker who can measure the response time of many requests can use that difference to find a password one byte after another.
2. **Do both comparisons before deciding.** The code stores the result of each `ConstantTimeCompare` in a variable, `isCorrectUsername` and `isCorrectPassword`, before the `if`, and then combines them with `&`. Both comparisons have run by then, so a wrong user name does not make the response faster, and the time does not tell the attacker which of the two was wrong. The danger is to write the calls inside the condition, as `if a(...) == 1 && b(...) == 1`. The `&&` operator skips the second call when the first is false, so the password comparison would be skipped for a wrong user name.
3. **Refuse an empty value first.** `ConstantTimeCompare` returns `1` for two empty values. If the expected password were empty, because a setting is missing, an empty password from the client would match. The check refuses an empty user name or password before it compares anything. Make your app refuse to start when an expected value is empty.
4. **Give one answer for every failure.** The error says `Incorrect username or password` for a wrong user name, a wrong password, and both. It does not say which one was wrong.

Here is the error that the dependency returns. The header `WWW-Authenticate: Basic` is part of the `401` response, as the HTTP specification asks:

{* examples/security-http-basic-auth/main.go region[incorrect] *}

/// warning | The length of the secret can still leak
`ConstantTimeCompare` returns at once when the two values have different lengths, so a measurement can reveal the length of the expected value, though not its content. This is the same as `secrets.compare_digest` in Python. If the length matters to you, compare fixed-size digests, for example the `sha256.Sum256` of both values, and compare those.
///

/// danger | The values in this example are placeholders
The example compares with the literals `stanleyjobson` and `swordfish`, so that you can run it. Do not put credentials in source code. Read them from the settings of your app (see [Settings and Environment Variables](../settings.md)) or from a secrets store, and keep the password as a salted hash when you can. Do not log `in.Credentials`. The type prints the password as `[REDACTED]` with `fmt` and `slog`, but a copy into a plain `string` does not.
///

## Use it in a route { #use-it-in-a-route }

Register the check with `fastapi.Provide`. The route asks for the `Username` and does not see the password:

{* examples/security-http-basic-auth/main.go region[route,app] hl[2,9] *}

A correct login:

{* compat/testdata/golden/security-http-basic-auth/007/responses.json case[valid] *}

A wrong password gets the `401` with the challenge:

{* compat/testdata/golden/security-http-basic-auth/007/responses.json case[wrong-password] headers[content-type,www-authenticate] *}

The answer is the same for a wrong user name and for both wrong:

{* compat/testdata/golden/security-http-basic-auth/007/responses.json case[wrong-user,wrong-both] headers[content-type,www-authenticate] *}

An empty password is refused by the first rule, with the same answer:

{* compat/testdata/golden/security-http-basic-auth/007/responses.json case[empty-password] headers[content-type,www-authenticate] *}

The OpenAPI document lists the scheme, and the route requires it:

{* compat/testdata/golden/security-http-basic-auth/007/openapi.json path[$.components.securitySchemes] *}

{* compat/testdata/golden/security-http-basic-auth/007/openapi.json path[$.paths./users/me.get.security] *}

## Recap { #recap }

- `security.HTTPBasic` registered with `fastapi.ProvideSecurity` reads the credentials and answers `401` with `WWW-Authenticate: Basic` when they are missing or malformed.
- Check the credentials in a dependency of your own. Refuse empty values, compare with `subtle.ConstantTimeCompare`, do both comparisons before you decide, and give one answer for every failure.
- Use Basic only over TLS, and keep real credentials out of the source code and the logs.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **Constant-time comparison.** FastAPI encodes the values and uses `secrets.compare_digest`. FastAPI Go uses `crypto/subtle.ConstantTimeCompare` on the bytes, and, unlike the Python tutorial, refuses empty values first, because `ConstantTimeCompare` returns `1` for two empty values.
* **The credentials are a dependency.** FastAPI declares `credentials: Annotated[HTTPBasicCredentials, Depends(security)]`. FastAPI Go registers `security.HTTPBasic{}` with `ProvideSecurity` and reads a `*security.HTTPBasicCredentials` with a `depends:""` field.
* **A returned error, not a raised one.** The `HTTPException` with the `WWW-Authenticate` header is the value that the dependency returns.
* **Secrets are hidden in logs.** The password prints as `[REDACTED]` with `fmt` and `slog`. FastAPI prints it in the `repr`. JSON encoding and field access are not changed.
* **A realm is escaped.** When `Realm` has a quote or a backslash, FastAPI Go escapes it in the header. FastAPI sends it as is, which produces a broken header.

See also: [Intentional differences](../../compatibility/differences.md).
