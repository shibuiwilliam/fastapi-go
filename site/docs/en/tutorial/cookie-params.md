# Cookie Parameters

You read a cookie of the request with a field that has the `cookie` tag. It works like a query or a path parameter, with the same types and the same validation tags.

## Declare a cookie parameter { #declare-a-cookie-parameter }

Put the `cookie` tag on a field of the input struct. The value of the tag is the name of the cookie:

{* examples/cookie-params/main.go region[route] hl[6] *}

`AdsID` is a pointer, so the cookie is optional. When the client does not send it, the field is `nil`, and the response has `null`.

If the field is not a pointer and has no `default` tag, the cookie is required. A request without it gets a `422` response.

## Send a cookie { #send-a-cookie }

A request without the cookie gets `null`:

{* compat/testdata/golden/cookie-params/001/responses.json case[none] *}

A request with the cookie gets its value:

{* compat/testdata/golden/cookie-params/001/responses.json case[one] *}

The cookie header can hold other cookies too. The framework reads only the cookie that you name:

{* compat/testdata/golden/cookie-params/001/responses.json case[several] *}

If the header has the same name twice, the last value wins:

{* compat/testdata/golden/cookie-params/001/responses.json case[duplicate] show[response] *}

## The schema { #the-schema }

The cookie appears in the OpenAPI document with `in` set to `cookie`:

{* compat/testdata/golden/cookie-params/001/openapi.json path[$.paths./items/.get.parameters] *}

## Recap { #recap }

- Use the `cookie` tag on a field to read a cookie.
- A pointer makes the cookie optional, and a field without a pointer or a default makes it required.
- The constraint tags, such as `min_length` and `pattern`, work on a cookie as they do on a query parameter.

The next page, [Header Parameters](header-params.md), reads values from request headers.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

- **A tag, not `Cookie()`.** FastAPI declares `ads_id: Annotated[str | None, Cookie()] = None`. FastAPI Go declares `AdsID *string` with `cookie:"ads_id"`.
- **Optional is a pointer.** `str | None = None` is a `*string`. Without a pointer, a field is required unless it has a `default` tag.
- **Same results.** The responses and the OpenAPI document match FastAPI for the requests that the tests of this page send, including a repeated cookie name and a quoted value.

See also: [Compatibility differences](../compatibility/differences.md), [Cookie Parameter Models](cookie-param-models.md).
