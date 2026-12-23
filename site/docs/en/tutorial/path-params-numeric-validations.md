# Path Parameters and Numeric Validations

You can declare validations and metadata for path parameters with the same kind of struct tags that you use for query parameters. This page adds a title, and then numeric limits such as "at least 1" and "less than 10.5".

## Declare metadata { #declare-metadata }

Add tags to the field of a path parameter. The `title` tag sets the title of the parameter in the OpenAPI schema. This route also has a query parameter with the name `item-query`, which you saw in [Query Parameters and String Validations](query-params-str-validations.md):

{* examples/path-params-numeric-validations/main.go region[tutorial001] hl[4:5] *}

The parameter in the OpenAPI schema carries the title, and the interactive docs show it:

{* compat/testdata/golden/path-params-numeric-validations/001/openapi.json path[$.paths./items/{item_id}.get.parameters] *}

/// note
A path parameter is always required, because it is part of the path. You do not need to say so.
///

## Order the parameters as you need { #order-the-parameters }

Suppose that you want `q` to be required, and you want to declare it before the path parameter. In Go, the fields of an input struct are in no required order, because the framework finds each value by its tag. Both variants below are valid, and both give the same answers:

{* examples/path-params-numeric-validations/main.go region[tutorial002,tutorial003] hl[4:5,14:15] *}

Send `GET /items/5?q=foo`:

{* compat/testdata/golden/path-params-numeric-validations/002/responses.json case[ok] *}

The OpenAPI schema lists the path parameter first in both variants.

## Number validations: greater than or equal { #greater-than-or-equal }

The `ge` tag means "greater than or equal". Here `item_id` must be a number that is at least 1:

{* examples/path-params-numeric-validations/main.go region[tutorial004] hl[4] *}

A value below the limit is a validation error that names the limit:

{* compat/testdata/golden/path-params-numeric-validations/004/responses.json case[zero] show[response] *}

## Number validations: greater than and less than or equal { #greater-than-and-less-than-or-equal }

You can set a lower and an upper limit. The `gt` tag means "greater than", and the `le` tag means "less than or equal":

{* examples/path-params-numeric-validations/main.go region[tutorial005] hl[4] *}

The value `0` is not greater than 0, and `1001` is greater than 1000:

{* compat/testdata/golden/path-params-numeric-validations/005/responses.json case[zero] show[response] *}

{* compat/testdata/golden/path-params-numeric-validations/005/responses.json case[1001] show[response] *}

The OpenAPI schema of the path parameter has the limits as `exclusiveMinimum` and `maximum`:

{* compat/testdata/golden/path-params-numeric-validations/005/openapi.json path[$.paths./items/{item_id}.get.parameters] *}

## Number validations: floats, greater than and less than { #floats-greater-than-and-less-than }

The limits work for floating-point numbers too. Here `size` is a query parameter that must be greater than 0 and less than 10.5. The `lt` tag means "less than":

{* examples/path-params-numeric-validations/main.go region[tutorial006] hl[4:6] *}

The value `10.5` is not less than 10.5, so the request `GET /items/1?q=somequery&size=10.5` fails:

{* compat/testdata/golden/path-params-numeric-validations/006/responses.json case[size-too-large] show[response] *}

The value `10.4999` is valid:

{* compat/testdata/golden/path-params-numeric-validations/006/responses.json case[size-edge] show[response] *}

The `size` field is a `float64` with no pointer and no default, so a request without it gets an error:

{* compat/testdata/golden/path-params-numeric-validations/006/responses.json case[size-missing] show[response] *}

## Recap { #recap }

- Tags such as `title` add metadata, and tags such as `gt`, `ge`, `lt`, and `le` add numeric limits. The tag `multiple_of` requires a multiple of a number.
- The same tags work on path parameters, query parameters, and the fields of a request body.
- Every violated rule is reported in the `422` response, with the limit in `ctx`.
- The order of the fields in the input struct does not matter.

Next: [Query Parameter Models](query-param-models.md).

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **Tags, not `Path()`.** `Path(title="...", ge=1)` becomes the tags `path:"item_id" title:"..." ge:"1"` on the field.
* **No ordering tricks.** In Python, a parameter without a default cannot follow one with a default, so FastAPI shows the `*` trick. A Go input struct has no such rule, and the field order does not change how the request is read.
* **Same errors.** The error types and messages (`greater_than_equal`, `less_than`, and so on) are those of FastAPI, and the tests compare them with its recorded answers.

See also: [Compatibility differences](../compatibility/differences.md).
