# Cookie Parameter Models

When several cookies belong together, declare them in one struct. You can reuse the struct in many routes, and its tags validate all the cookies at once.

## Cookies in a struct { #cookies-in-a-struct }

Declare a struct with one field for each cookie. A field that is a pointer is optional:

{* examples/cookie-param-models/main.go region[model] *}

The name of each cookie is the name in the `json` tag. A field without a `json` tag uses its name in snake case.

Then use the struct as a field with the `cookie` tag and an empty name:

{* examples/cookie-param-models/main.go region[route] hl[2] *}

The framework reads one cookie for each field, builds the struct, and passes it to the handler. A request with all the cookies gets them back:

{* compat/testdata/golden/cookie-param-models/001/responses.json case[all] *}

## Missing cookies { #missing-cookies }

`SessionID` is required. A request without it gets a `422` response, and `loc` starts with `cookie`:

{* compat/testdata/golden/cookie-param-models/001/responses.json case[missing] *}

## The schema { #the-schema }

The cookies of the struct are listed as separate parameters in the OpenAPI document, so Swagger UI shows each one:

{* compat/testdata/golden/cookie-param-models/001/openapi.json path[$.paths./items/.get.parameters] *}

## Forbid extra cookies { #forbid-extra-cookies }

By default, the framework ignores cookies that the struct does not name. To reject them, add a blank field with the `extra:"forbid"` tag. The blank field holds the settings of the whole struct:

{* examples/cookie-param-models/main.go region[forbid] hl[2] *}

A request with a cookie that the struct does not name now gets an `extra_forbidden` error. The `loc` has the real cookie name:

{* compat/testdata/golden/cookie-param-models/002/responses.json case[extra] *}

/// note | Sibling parameters count as extra
A cookie that another parameter of the same route reads is also an extra cookie for this struct. With `extra:"forbid"`, the struct rejects it.
///

## Optional cookie models { #optional-cookie-models }

To make the whole group optional, use a pointer to the struct:

{* examples/cookie-param-models/main.go region[preferences] *}

{* examples/cookie-param-models/main.go region[optional-route] hl[2] *}

The framework builds the struct only when the request has at least one of its cookies. When there is none, the field is `nil`:

{* compat/testdata/golden/cookie-param-models/003/responses.json case[none] *}

When the request has some of the cookies, the struct must be complete. Here the `locale` cookie is missing:

{* compat/testdata/golden/cookie-param-models/003/responses.json case[only-theme] show[response] *}

## Recap { #recap }

- Declare a struct with one field for each cookie, and use it with `cookie:""`.
- The tags of the fields, such as `min_length`, validate every cookie.
- Add `_ struct{}` with `extra:"forbid"` to reject cookies that the struct does not name.
- Use a pointer to the struct to make the group optional.

The same technique works for headers. The next page, [Header Parameter Models](header-param-models.md), shows it.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

- **A struct, not a Pydantic model.** FastAPI reads `cookies: Annotated[Cookies, Cookie()]` where `Cookies` is a `BaseModel`. FastAPI Go reads a struct field with `cookie:""`.
- **Settings in a blank field.** FastAPI uses `model_config = {"extra": "forbid"}`. FastAPI Go uses `_ struct{}` with the tag `extra:"forbid"`.
- **Optional is a pointer.** `Preferences | None = None` is `*Preferences`.
- **Same errors.** The status, the error list, and the OpenAPI document match FastAPI. The tests accept one difference: the order of the keys in the echoed `input` of an error.

See also: [Compatibility differences](../compatibility/differences.md), [Query Parameter Models](query-param-models.md).
