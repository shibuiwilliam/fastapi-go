# Body - Multiple Parameters

You know how to declare path and query parameters, and one request body. This page combines them: an optional body, several bodies in one request, single values inside the body, and a body that is nested under a key.

## Mix path, query, and body parameters { #mix-path-query-and-body-parameters }

You can mix the sources in one input struct. A body parameter becomes optional when its type is a pointer. This route has a path parameter with limits, an optional query parameter, and an optional body. The model for the body is the same `Item` as in [Request Body](body.md):

{* examples/body-multiple-params/main.go region[item,tutorial001] hl[15:17] *}

A request without a body is valid, because the pointer is `nil`. The handler leaves out `item` when it is `nil`:

{* compat/testdata/golden/body-multiple-params/001/responses.json case[no-body-q] *}

With a body, the handler returns the item too:

{* compat/testdata/golden/body-multiple-params/001/responses.json case[item-q] *}

A path value outside its limits is a `422` that names the place `path`. Here `1001` is more than the limit of `1000`:

{* compat/testdata/golden/body-multiple-params/001/responses.json case[id-1001] show[response] *}

## Multiple body parameters { #multiple-body-parameters }

A request can have more than one body field. This route has an `Item` and a `User`:

{* examples/body-multiple-params/main.go region[user,tutorial002] hl[14:15] *}

When there is more than one body field, the body is an object, and each field is read from the key that has its name. The default name is the field name in snake case. So the body of this request has the keys `item` and `user`:

{* compat/testdata/golden/body-multiple-params/002/responses.json case[minimal] *}

FastAPI Go validates each part on its own.

If a key is missing, the error names it:

{* compat/testdata/golden/body-multiple-params/002/responses.json case[only-item] show[response] *}

The path to a field inside a part is in `loc`, so a client can tell which part and which field failed:

{* compat/testdata/golden/body-multiple-params/002/responses.json case[incomplete-both] show[response] *}

## Singular values in the body { #singular-values-in-the-body }

A body field does not have to be a struct. An `int` with the `body` tag is read from the body too, next to the models:

{* examples/body-multiple-params/main.go region[tutorial003] hl[13] *}

The body now has three keys, and `importance` is a number:

{* compat/testdata/golden/body-multiple-params/003/responses.json case[ok] *}

The value is converted and validated like any other. The text `"7"` becomes the integer `7`, and the text `"x"` is an error:

{* compat/testdata/golden/body-multiple-params/003/responses.json case[importance-text] show[response] *}

## Multiple body parameters and query { #multiple-body-parameters-and-query }

You can add a query parameter in the same struct. Every field says where it comes from, so the framework does not have to guess. Here `importance` must be greater than 0, and `q` is an optional query parameter:

{* examples/body-multiple-params/main.go region[tutorial004] hl[14:15] *}

The query parameter does not change the body:

{* compat/testdata/golden/body-multiple-params/004/responses.json case[with-q] *}

The `gt` tag works on a field of the body in the same way as on a path or a query parameter:

{* compat/testdata/golden/body-multiple-params/004/responses.json case[importance-0] show[response] *}

/// note
A field with no source tag is not read from the request. Give every field of an input struct a tag that names its source, such as `path`, `query`, `header`, `cookie`, `form`, `file`, or `body`.
///

## Embed a single body parameter { #embed-a-single-body-parameter }

When there is only one body field, the body is the value of that field. Suppose that you want the item to be nested under the key `item`, as if there were several body fields. Add `embed` to the tag, after the comma:

{* examples/body-multiple-params/main.go region[tutorial005] hl[9] *}

Without `embed`, the body is the item itself, as in [Request Body](body.md). With `embed`, the client sends the item under its key:

{* compat/testdata/golden/body-multiple-params/005/responses.json case[ok] *}

The flat form is no longer valid:

{* compat/testdata/golden/body-multiple-params/005/responses.json case[flat] show[response] *}

## Name the input and output types { #name-the-input-and-output-types }

The routes above use anonymous input structs in function literals, so each one needs `fastapi.Name`. In a larger app, you name the types and write the handler as a named function. The route name comes from the function name, here `update_item`, and the output type becomes a response model in the OpenAPI schema:

{* examples/body-multiple-params/main.go region[typed] *}

The tests of the example check this variant. A request with a valid body and `?q=x` returns the `q` and the `importance` that it sent, and `importance` of `0` is a `422`. <!-- test: TestTypedResponseModel in examples/body-multiple-params/main_test.go -->

## Recap { #recap }

- Mix path, query, and body fields in one input struct. The tag of each field names its source.
- A pointer body is optional.
- With more than one body field, the body is an object that has a key for each field.
- A body field can be a single value, and `body:"" gt:"0"` adds a rule to it.
- Add `embed` to the `body` tag to nest a single body field under its name.

Next: [Body - Fields](body-fields.md).

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **Tags name the source.** FastAPI chooses the source from the type and the default: a model is a body, a single value is a query parameter unless it is `Body()`. FastAPI Go reads the tag of each field, so a single value in the body is `body:""`.
* **Embedding.** `Body(embed=True)` becomes `body:",embed"`. To rename the key, put the name before the comma, as in `body:"item,embed"`.
* **Optional body.** `item: Item | None = None` is a field of type `*Item`.
* **No ordering rules.** The order of the fields does not matter, so the Python rule about parameters with and without defaults does not apply.

See also: [Compatibility differences](../compatibility/differences.md).
