# Strict Content-Type Checking

A route that declares a body reads it as JSON. This page explains when FastAPI Go does that, why the default is strict, and how to relax the rule for clients that do not send a `Content-Type` header.

## The default rule { #the-default-rule }

By default, FastAPI Go reads a body as JSON only when the request says so with the header `Content-Type`. The media type must be `application/json`, or a type that ends with `+json`, such as `application/vnd.api+json`. Parameters like `charset=utf-8` are fine.

A body that arrives without a `Content-Type`, or with another type such as `text/plain`, is not JSON for the framework. It does not try to parse it, and the validation of the model fails.

/// danger | Why the rule is strict
A browser can send a cross-origin `POST` with a plain-text body, or without a `Content-Type`, without asking the server first (no CORS preflight). If your API listens on `localhost` or on an internal network, and it trusts requests from there without authentication, a page on another site could make the browser send such a request and change state, as long as your API parses the body as JSON anyway. Requiring `application/json` closes this hole, because a browser cannot send that type across origins without a preflight. If you use cookies or other credentials, or your API is not on a trusted network, you still need authentication and a CORS policy, but keep the strict rule on.
///

## Accept a body without a Content-Type { #accept-a-body-without-a-content-type }

Some clients, such as old scripts and embedded devices, send JSON without a `Content-Type`. If you must serve them, turn the strict rule off with `fastapi.StrictContentType(false)`. This example sets it on the app:

{* examples/strict-content-type/main.go region[item] *}

{* examples/strict-content-type/main.go region[tutorial001] hl[2] *}

Now a body without a `Content-Type` header is parsed as JSON:

{* compat/testdata/golden/strict-content-type/001/responses.json case[no-content-type] *}

JSON that is marked as JSON works as before, with parameters or with a vendor type:

{* compat/testdata/golden/strict-content-type/001/responses.json case[vendor-json] *}

A body that says it is something else is still not JSON. The route answers with a validation error, because it expected an object and got a string:

{* compat/testdata/golden/strict-content-type/001/responses.json case[text-plain] *}

Broken JSON without a `Content-Type` is an error as usual, and the body of the error has the position of the problem:

{* compat/testdata/golden/strict-content-type/001/responses.json case[no-content-type-broken] show[response] *}

An empty body is `Field required` for a required body:

{* compat/testdata/golden/strict-content-type/001/responses.json case[no-content-type-empty] show[response] *}

## Where to set it { #where-to-set-it }

`fastapi.StrictContentType` is an option for every level: the `App`, a router, an `IncludeRouter` call, or a single route. A more specific level overrides the outer ones. The app, router, and route levels exist in FastAPI too; the `IncludeRouter` level is an extension of FastAPI Go (see the differences below). This lets you relax the rule for one legacy route and keep the strict rule for the rest of the app.

/// warning
Turning the rule off for the whole app removes the protection described above from every route. Prefer the narrowest level that works.
///

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **An option, not an argument.** FastAPI reads `strict_content_type=False` in the constructors of `FastAPI` and `APIRouter` and in `add_api_route` and `APIRoute`. `include_router` and the `@app.get`-style decorators have no such parameter. FastAPI Go uses the option `fastapi.StrictContentType(false)`, which you can pass at those levels and also to `IncludeRouter` and to a single route registered with the package functions. Those two are extensions that FastAPI does not have; the compatibility notes record them.
* **The responses match.** The statuses and the bodies of the 14 requests of this page, including all the cases of the `Content-Type` header and the validation errors, are the same as FastAPI's.

See also: [Compatibility differences](../compatibility/differences.md) and [Request Body](../tutorial/body.md).
