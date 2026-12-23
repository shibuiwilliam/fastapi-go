# Path Operation Configuration

You configure a route with options that you pass to its registration function. The options set the status code, the tags, the summary, the description, and more. Except for the status code, they only change the OpenAPI document and the interactive docs, not the response.

The examples on this page use the same model. `Tags` is a `fastapi.Set[string]`, a set of distinct values:

{* examples/path-operation-configuration/main.go region[item-model] *}

The handler `createItem` takes the model in the body and returns it. Every example on the page registers it:

{* examples/path-operation-configuration/main.go region[create-item] *}

## Response status code { #response-status-code }

Use the option `fastapi.Status` to define the status code of the response. Give it a number, or a constant from `net/http`:

{* examples/path-operation-configuration/main.go region[tutorial001] hl[3] *}

The status is in the OpenAPI document and the interactive docs. [Response Status Code](response-status-code.md) explains it in more detail.

## Tags { #tags }

Use the option `fastapi.Tags` to group routes. The interactive docs show the routes with the same tag together:

{* examples/path-operation-configuration/main.go region[tutorial002] hl[3,6,9] *}

`fastapi.Tags` takes any number of strings, so one route can have several tags. In the OpenAPI document, the tags are in the `tags` list of each operation:

{* compat/testdata/golden/path-operation-configuration/002/openapi.json path[$.paths./users/.get.tags] *}

### Tags from constants { #tags-from-constants }

In a bigger application, the same tags are used by many routes. Define each tag name once, as a constant, so that a typing mistake is a compile error:

{* examples/path-operation-configuration/main.go region[tag-constants] *}

{* examples/path-operation-configuration/main.go region[tutorial002b] hl[5,8] *}

The tags are the same as before: `items` for the first route and `users` for the second.

## Summary and description { #summary-and-description }

Use `fastapi.Summary` and `fastapi.Description` to document a route:

{* examples/path-operation-configuration/main.go region[tutorial003] hl[4,5] *}

Without a summary, the summary is made from the name of the route, such as `Create Item`. The two values are in the operation of the OpenAPI document:

{* compat/testdata/golden/path-operation-configuration/003/openapi.json path[$.paths./items/.post.summary] *}

## A long description { #a-long-description }

A description is often long, and it can be Markdown. FastAPI reads it from the docstring of the function. Go does not keep docstrings in the compiled program, so you pass the text to `fastapi.Description`. A raw string constant keeps the lines of the text as they are:

{* examples/path-operation-configuration/main.go region[docstring] *}

{* examples/path-operation-configuration/main.go region[tutorial004] hl[4] *}

The OpenAPI document has the whole text, with its line breaks:

{* compat/testdata/golden/path-operation-configuration/004/openapi.json path[$.paths./items/.post.description] *}

## Response description { #response-description }

Use `fastapi.ResponseDescription` to describe the response. It is not the description of the route:

{* examples/path-operation-configuration/main.go region[tutorial005] hl[5] *}

{* compat/testdata/golden/path-operation-configuration/005/openapi.json path[$.paths./items/.post.responses.200] *}

/// info | Different descriptions
`fastapi.ResponseDescription` is the description of the response. `fastapi.Description` is the description of the route. If you give no response description, FastAPI Go uses `Successful Response`.
///

## Deprecate a route { #deprecate-a-route }

To mark a route as deprecated without removing it, use `fastapi.Deprecated(true)`:

{* examples/path-operation-configuration/main.go region[tutorial006] hl[11] *}

The route still works. The interactive docs show it as deprecated, and the operation has `"deprecated": true`:

{* compat/testdata/golden/path-operation-configuration/006/openapi.json path[$.paths./elements/.get] *}

## Recap { #recap }

You configure a route by passing options to its registration function:

- `fastapi.Status` sets the status code.
- `fastapi.Tags` groups routes.
- `fastapi.Summary` and `fastapi.Description` describe the route.
- `fastapi.ResponseDescription` describes the response.
- `fastapi.Deprecated` marks a route as deprecated.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **Options, not decorator arguments.** FastAPI reads `status_code=`, `tags=`, `summary=`, and `deprecated=` in the decorator. FastAPI Go reads the options `fastapi.Status`, `fastapi.Tags`, `fastapi.Summary`, and `fastapi.Deprecated` in the call of the registration function.
* **No docstrings.** FastAPI uses the docstring of the function as the description. FastAPI Go has no docstrings at run time, so you pass the text to `fastapi.Description`.
* **Tags are strings.** FastAPI accepts `Enum` members in `tags`. In FastAPI Go, use string constants.
* **Sets are `fastapi.Set`.** A Python `set[str]` becomes `fastapi.Set[string]`. It has the same JSON Schema, with `uniqueItems`, and the items of a set are written in sorted order.

See also: [Compatibility differences](../compatibility/differences.md), [Metadata and Docs URLs](metadata.md), and [Response Status Code](response-status-code.md).
