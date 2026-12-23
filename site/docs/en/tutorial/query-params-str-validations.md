# Query Parameters and String Validations

Struct tags let you add rules and metadata to a query parameter: a length, a pattern, a default, a title, an alias, and more. The framework checks the rules for every request and puts them in the OpenAPI schema. This page builds up one route, `GET /items/`, with a different parameter in each step.

## Additional validation { #additional-validation }

Start with an optional query parameter `q`. A `*string` field is optional, and it is `nil` when the client sends nothing:

{* examples/query-params-str-validations/main.go region[tutorial001] hl[4] *}

The handler returns a list of items, and `q` when the client sent a value:

{* compat/testdata/golden/query-params-str-validations/001/responses.json case[q] *}

Now suppose that `q` must not be longer than 50 characters.

### Add a maximum length { #add-a-maximum-length }

Add the `max_length` tag to the field:

{* examples/query-params-str-validations/main.go region[tutorial002] hl[4] *}

The framework validates the value, and a client that sends 51 characters gets an error that says what the limit was. Here `q` has 51 letters `q`:

{* compat/testdata/golden/query-params-str-validations/002/responses.json case[q-51] show[response] *}

The limit counts characters, not bytes. A value of 50 characters such as `é` is valid, even though it takes 100 bytes in UTF-8.

The tag also adds `maxLength` to the OpenAPI schema, so the interactive docs show the limit.

### Add a minimum length { #add-a-minimum-length }

You can combine `min_length` with `max_length`:

{* examples/query-params-str-validations/main.go region[tutorial003] hl[4] *}

A value that is too short is an error. An empty value counts as a value that the client sent, so `?q=` is also too short:

{* compat/testdata/golden/query-params-str-validations/003/responses.json case[empty-q] show[response] *}

### Add a regular expression { #add-a-regular-expression }

The `pattern` tag defines a regular expression that the value must match:

{* examples/query-params-str-validations/main.go region[tutorial004] hl[4] *}

This pattern accepts only the text `fixedquery`:

- `^` means that the text starts there, with no characters before it.
- `fixedquery` is the exact text.
- `$` means that the text ends there, with no characters after it.

The pattern uses the RE2 syntax of Go. If you have not used regular expressions, you can skip this part. A pattern that does not compile is a mistake in your code, and it is reported before the app serves a request. A value that does not match returns an error with the pattern:

{* compat/testdata/golden/query-params-str-validations/004/responses.json case[nonregexquery] show[response] *}

## Default values { #default-values }

A parameter can have a default, as in the [Query Parameters](query-params.md) page. Here the type is `string`, not a pointer, because the field always has a value:

{* examples/query-params-str-validations/main.go region[tutorial005] hl[4] *}

When the client sends no `q`, the handler receives the default. The rules still apply to values that the client sends:

{* compat/testdata/golden/query-params-str-validations/005/responses.json case[no-q] show[response] *}

/// note
A parameter that has a default is not required.
///

## Required parameters { #required-parameters }

To make a parameter required, use a type that is not a pointer, and give it no `default` tag:

{* examples/query-params-str-validations/main.go region[tutorial006] hl[4] *}

When the client does not send it, the error says that the field is missing:

{* compat/testdata/golden/query-params-str-validations/006/responses.json case[no-q] show[response] *}

### Required, but can be null { #required-but-can-be-null }

A pointer type is optional by default. To make a pointer parameter required, add the `required` tag. The schema still allows `null`, because the type is a pointer:

{* examples/query-params-str-validations/main.go region[tutorial006c] hl[4] *}

{* compat/testdata/golden/query-params-str-validations/006c/openapi.json path[$.paths./items/.get.parameters] *}

## A list of values { #a-list-of-values }

A query parameter can appear several times in the URL, as in `?q=foo&q=bar`. Declare a slice to receive all the values:

{* examples/query-params-str-validations/main.go region[tutorial011] hl[4] *}

The field is a pointer to a slice, so it is optional. A plain `[]string` would be a required list. The response for `http://127.0.0.1:8000/items/?q=foo&q=bar` is:

{* compat/testdata/golden/query-params-str-validations/011/responses.json case[two] *}

In the OpenAPI schema, the parameter is an array of strings:

{* compat/testdata/golden/query-params-str-validations/011/openapi.json path[$.paths./items/.get.parameters] *}

### A list with defaults { #a-list-with-defaults }

A `default` tag on a slice holds JSON, because a list is not a scalar:

{* examples/query-params-str-validations/main.go region[tutorial012] hl[4] *}

If the client sends no `q`, the handler receives the two defaults:

{* compat/testdata/golden/query-params-str-validations/012/responses.json case[default] show[response] *}

### A list of anything { #a-list-of-anything }

Use `[]any` for a list whose items can have any type. The default `[]` is an empty list:

{* examples/query-params-str-validations/main.go region[tutorial013] hl[4] *}

## More metadata { #more-metadata }

The `title` and `description` tags add information to the OpenAPI schema, and the interactive docs show it.

### Add a title { #add-a-title }

{* examples/query-params-str-validations/main.go region[tutorial007] hl[4] *}

### Add a description { #add-a-description }

{* examples/query-params-str-validations/main.go region[tutorial008] hl[4] *}

The parameter in the schema now has the title and the description:

{* compat/testdata/golden/query-params-str-validations/008/openapi.json path[$.paths./items/.get.parameters] *}

## Alias parameters { #alias-parameters }

Suppose that you want the parameter to be named `item-query` in the URL, as in `?item-query=foobaredit`. That is not a valid name for a Go field. The name in the `query` tag is the name that the client uses, and the field can have any Go name:

{* examples/query-params-str-validations/main.go region[tutorial009] hl[4] *}

The value of `item-query` arrives in `in.Q`. The name `q` is not read any more:

{* compat/testdata/golden/query-params-str-validations/009/responses.json case[alias] *}

## Deprecating parameters { #deprecating-parameters }

Suppose that clients still use a parameter, but you want them to stop. Add the `deprecated` tag, and the docs show it as deprecated. This route also combines the tags that you have seen so far:

{* examples/query-params-str-validations/main.go region[tutorial010] hl[4] *}

The schema marks the parameter as deprecated:

{* compat/testdata/golden/query-params-str-validations/010/openapi.json path[$.paths./items/.get.parameters] *}

## Exclude a parameter from OpenAPI { #exclude-a-parameter-from-openapi }

The `hidden` tag keeps a parameter out of the OpenAPI schema and the interactive docs. The parameter still works:

{* examples/query-params-str-validations/main.go region[tutorial014] hl[4] *}

The route accepts `?hidden_query=somevalue`, but its schema has no parameters:

{* compat/testdata/golden/query-params-str-validations/014/openapi.json path[$.paths./items/.get] *}

## Custom validation { #custom-validation }

When the tags are not enough, give the value a type with a `Validate() error` method. The framework calls it after the value has been converted. This type accepts only IDs that start with `isbn-` or `imdb-`:

{* examples/query-params-str-validations/main.go region[item-id,data] *}

The handler uses the type for an optional parameter:

{* examples/query-params-str-validations/main.go region[tutorial015] hl[4] *}

If `Validate` returns an error, the client gets a `422` with the error type `value_error`, and the message starts with `Value error,`:

{* compat/testdata/golden/query-params-str-validations/015/responses.json case[invalid] show[response] *}

/// note
The message of this error starts with a capital letter, because the client sees it and it matches the message of FastAPI. Go linters expect error strings in lowercase, so the example has a `//nolint` comment. A validation message is not a typical Go error string.
///

When the client sends no `id`, this handler returns a random item, as the FastAPI tutorial does. The tests do not replay that request, because its answer changes. For a `Validate` method that sets its own error type and message, return a `*schema.CustomError`.

## Recap { #recap }

- Add rules with tags: `min_length`, `max_length`, `pattern`, and `default`.
- A pointer is optional, a plain type is required, and `required` makes a pointer required.
- A slice receives a repeated parameter, and its `default` tag holds JSON.
- `title`, `description`, `deprecated`, and `hidden` change the OpenAPI schema. The name in the `query` tag is the name in the URL.
- A `Validate() error` method adds a check of your own.

Next: [Path Parameters and Numeric Validations](path-params-numeric-validations.md).

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **Tags, not `Query()`.** `Query(max_length=50)` becomes the tags `query:"q" max_length:"50"` on the field. The FastAPI examples that are written with and without `Annotated` are one example in Go.
* **Optional and required.** `str | None = None` is a `*string`. A required parameter that may be `None` is a `*string` with the `required` tag.
* **Patterns use RE2.** The `pattern` tag takes the RE2 syntax of Go, which has no lookaround and no backreferences. Python's `re` has both.
* **Lists.** A list parameter is a slice. Its default is written as JSON in the `default` tag.
* **Alias.** The name in the `query` tag is the name in the URL. There is no separate `alias` argument.
* **Custom validation.** An `AfterValidator` becomes a `Validate() error` method on the type.
* **Random item.** The FastAPI tutorial for custom validation picks a random item when no `id` is sent. The example does the same, and the recorded tests skip that request.

See also: [Compatibility differences](../compatibility/differences.md).
