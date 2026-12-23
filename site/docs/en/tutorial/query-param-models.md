# Query Parameter Models

When a route takes a group of related query parameters, you can declare the group as one struct. The struct holds the fields, their defaults, and their rules, and you can reuse it in several routes.

## Query parameters with a struct { #query-parameters-with-a-struct }

Declare the parameters in a struct. Each field has the rules that you already know from the tags: `default`, `gt`, `ge`, `le`, and `enum`:

{* examples/query-param-models/main.go region[filter-params] *}

The `json` tag names each parameter. Without it, the name is the field name in snake case. In the input struct of the route, declare a field of that type with the `query` tag and an empty name:

{* examples/query-param-models/main.go region[tutorial001] hl[4] *}

With `query:""`, the fields of the struct are the query parameters, and they stay at the top level of the query. There is no `filter_query` key in the URL. FastAPI Go reads the values from the request, converts and validates them as one object, and gives you the struct in `in.FilterQuery`.

Without any parameter in the URL, you get the defaults:

{* compat/testdata/golden/query-param-models/001/responses.json case[defaults] *}

A request such as `?limit=10&offset=5&order_by=updated_at&tags=a&tags=b` replaces them. A slice field reads a parameter that is repeated:

{* compat/testdata/golden/query-param-models/001/responses.json case[all] *}

If a value breaks a rule, the client gets a `422`, as with any other parameter. The error lists all the problems at once, with the `loc` of each parameter:

{* compat/testdata/golden/query-param-models/001/responses.json case[many-errors] show[response] *}

## Check the docs { #check-the-docs }

The OpenAPI schema lists the fields of the struct as separate query parameters, each with its rules and default. The interactive docs show them in the same way:

{* compat/testdata/golden/query-param-models/001/openapi.json path[$.paths./items/.get.parameters] *}

## Forbid extra query parameters { #forbid-extra-query-parameters }

By default, a query parameter that the struct does not declare is ignored. To reject it, set `extra:"forbid"` on a blank field of the struct. The blank field `_ struct{}` holds settings for the whole struct, and it does not change the JSON:

{* examples/query-param-models/main.go region[forbid-filter-params] hl[2] *}

Use this struct in the route:

{* examples/query-param-models/main.go region[tutorial002] hl[4] *}

A client that sends a parameter that is not in the struct gets an error:

{* compat/testdata/golden/query-param-models/002/responses.json case[extra] show[response] *}

When there are also other errors, the error of the declared parameter comes first in this example, and the extra parameters follow in the order of the URL:

{* compat/testdata/golden/query-param-models/002/responses.json case[extra-and-invalid] show[response] *}

## Combine parameter models { #combine-parameter-models }

You can declare several query parameter structs in one input struct, and combine them with single parameters. These two structs describe the pagination and the filters:

{* examples/query-param-models/main.go region[pagination,filters] *}

The route has both of them and a separate `search` parameter:

{* examples/query-param-models/main.go region[tutorial003] hl[9:11] *}

The parameters stay at the same level in the URL: `?limit=5&offset=1&tags=x&tags=y&search=foo`. There are no `pagination` or `filters` keys in the query. Each struct validates the parameters that it declares, with its own defaults and rules, and the result keeps them apart:

{* compat/testdata/golden/query-param-models/003/responses.json case[all] *}

/// note
The `extra` setting of a struct looks at all the query parameters of the request, including the ones that other structs and fields of the same input declare. With `extra:"forbid"`, any parameter that is not in that struct is rejected.
///

## Optional query parameter models { #optional-query-parameter-models }

Declare the field as a pointer to make the group optional. This struct has two dates:

{* examples/query-param-models/main.go region[date-range] *}

`fastapi.Date` is a calendar date with no time. It reads `2006-01-02`, and the JSON Schema has `format: date`. The Go `time.Time` is a date with a time, so use `fastapi.Date` for a date.

The route has a `limit` and an optional group:

{* examples/query-param-models/main.go region[tutorial004] hl[8:9] *}

If the request has neither `start` nor `end`, the pointer is `nil`, and the result has `null`:

{* compat/testdata/golden/query-param-models/004/responses.json case[limit] show[response] *}

If the request has either one, FastAPI Go builds the struct and validates it, and both fields are required:

{* compat/testdata/golden/query-param-models/004/responses.json case[range] *}

{* compat/testdata/golden/query-param-models/004/responses.json case[only-start] show[response] *}

A parameter that the struct does not declare, and that is ignored, does not make the group present. The OpenAPI schema lists `start` and `end` as separate, optional parameters.

## Recap { #recap }

- Declare a struct for a group of query parameters, and add a field of that type with `query:""`.
- The fields use the same tags as other parameters, and the `json` tag sets the name in the URL.
- `extra:"forbid"` on a blank field rejects the parameters that the struct does not declare.
- You can combine several structs and single parameters, and make a group optional with a pointer.

The same pattern works for header and cookie parameters, which you meet later in the tutorial.

Next: [Body - Multiple Parameters](body-multiple-params.md).

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **A struct with tags.** FastAPI reads a Pydantic model that is declared with `Query()`. FastAPI Go reads a struct field that has `query:""`, and the rules are tags on the fields of the struct, not `Field()` calls.
* **Literal values.** A `Literal["created_at", "updated_at"]` field is a string with the `enum` tag, and an invalid value gives a `literal_error`.
* **Forbidding extra parameters.** `model_config = {"extra": "forbid"}` becomes `extra:"forbid"` on a blank `_ struct{}` field.
* **Dates.** `date` is `fastapi.Date`. The tags `gt`, `ge`, `lt`, and `le` do not apply to it, though Pydantic allows them for dates.

See also: [Compatibility differences](../compatibility/differences.md).
