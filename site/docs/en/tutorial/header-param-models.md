# Header Parameter Models

When several headers belong together, declare them in one struct. You can reuse the struct in many routes, and its tags validate all the headers at once.

## Headers in a struct { #headers-in-a-struct }

Declare a struct with one field for each header:

{* examples/header-param-models/main.go region[model] *}

These fields have no `json` tag, so FastAPI Go derives the names from the Go names. `SaveData` is the member `save_data`, which is the key in the JSON response. The header name is the same name with hyphens: `save-data`. A pointer makes a header optional, and the `default` tag gives a value when the client sends none.

Use the struct as a field with the `header` tag and an empty name:

{* examples/header-param-models/main.go region[route] hl[2] *}

The framework reads one header for each field, builds the struct, and passes it to the handler. This request sets `Host` and `save-data`, and the other fields get their defaults:

{* compat/testdata/golden/header-param-models/001/responses.json case[host-override] *}

A value that does not fit the type, such as `save-data: maybe` for a bool, is a `422` error. Header names are not case sensitive.

## The schema { #the-schema }

Each header of the struct is a separate parameter in the OpenAPI document, with `in` set to `header`. The names are `host`, `save-data`, `if-modified-since`, `traceparent`, and `x-tag`. The parameters for `host` and `save-data` are required, and the others are not.

## Forbid extra headers { #forbid-extra-headers }

By default, the framework ignores the headers that the struct does not name. To reject them, add a blank field with the `extra:"forbid"` tag:

{* examples/header-param-models/main.go region[forbid] hl[2] *}

Now every header that the struct does not name is an `extra_forbidden` error. A client sends many headers on its own. The test client in this request sends `accept`, `accept-encoding`, `connection`, and `user-agent`, and each one is an error:

{* compat/testdata/golden/header-param-models/002/responses.json case[defaults] *}

/// warning | Real clients send many headers
Browsers, proxies, and tools add headers that you do not control. A struct with `extra:"forbid"` rejects all of them, so name every header that you expect, or use it only when you control the client.
///

## Keep underscores in header names { #keep-underscores-in-header-names }

A name that comes from the Go field name has its underscores turned into hyphens. A name that you write in a `json` tag is used as it is. To read headers such as `save_data` and `x_tag`, write the names:

{* examples/header-param-models/main.go region[underscore] *}

The model is used as before, and the headers keep their underscores:

{* compat/testdata/golden/header-param-models/003/responses.json case[underscored] *}

## Optional header models { #optional-header-models }

To make the whole group optional, use a pointer to the struct:

{* examples/header-param-models/main.go region[client] *}

{* examples/header-param-models/main.go region[client-route] hl[2] *}

The framework builds the struct only when the request has at least one of its headers. Otherwise the field is `nil`:

{* compat/testdata/golden/header-param-models/004/responses.json case[none] *}

{* compat/testdata/golden/header-param-models/004/responses.json case[both] *}

When the request has only some of the headers, the missing ones are `422` errors.

## Recap { #recap }

- Declare a struct with one field for each header, and use it with `header:""`.
- Names that come from Go field names use hyphens. Names in `json` tags are used as they are.
- Add `_ struct{}` with `extra:"forbid"` to reject headers that the struct does not name.
- Use a pointer to the struct to make the group optional.

The next page, [Response Model - Return Type](response-model.md), declares what a route returns.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

- **A struct, not a Pydantic model.** FastAPI reads `headers: Annotated[CommonHeaders, Header()]` where `CommonHeaders` is a `BaseModel`. FastAPI Go reads a struct field with `header:""`.
- **Settings in a blank field.** FastAPI uses `model_config = {"extra": "forbid"}`. FastAPI Go uses `_ struct{}` with the tag `extra:"forbid"`.
- **The order of `extra_forbidden` errors.** FastAPI lists them in the order in which the headers arrived. `net/http` does not keep that order, so FastAPI Go lists `Host` first and then the other names in ascending order. The `loc` of each error is the same.
- **Keys of `input` in a `missing` error.** For a name derived from the field name, the keys of the echoed `input` are the header names with hyphens. FastAPI uses the field names with underscores. The `loc` is the same.
- **Optional is a pointer.** `ClientHeaders | None = None` is `*ClientHeaders`.

See also: [Compatibility differences](../compatibility/differences.md), [Header Parameters](header-params.md).
