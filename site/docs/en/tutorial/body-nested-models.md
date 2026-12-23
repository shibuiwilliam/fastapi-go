# Body - Nested Models

A body field can hold a list, a set, or another struct, to any depth. FastAPI Go validates every level, documents every level in OpenAPI, and reports the exact position of each error.

## List fields { #list-fields }

Declare a list with a Go slice. A `[]any` accepts a list of anything:

{* examples/body-nested-models/main.go region[list-field] hl[6] *}

To validate the items, give the slice an element type. A `[]string` accepts only strings:

{* examples/body-nested-models/main.go region[list-of-str] hl[6] *}

The `default:"[]"` tag says that the list is optional and is empty when the client sends nothing. Without a default tag, a slice is required.

The handler for these models reads the whole body into the `Item` struct, because `Item` is the only body field:

{* examples/body-nested-models/main.go region[route] *}

## Set types { #set-types }

A set is a list without repeated items. Use `fastapi.Set[T]`:

{* examples/body-nested-models/main.go region[set] hl[6] *}

The client can send a list with repeated items, and the repeats are dropped. A list of `["a", "a", "a"]` becomes the set `["a"]`:

{* compat/testdata/golden/body-nested-models/003/responses.json case[duplicates] *}

In the OpenAPI schema, the field is an array with `uniqueItems`:

{* compat/testdata/golden/body-nested-models/003/openapi.json path[$.components.schemas.Item.properties.tags] *}

A value that is not a list gets a `set_type` error. An item of the wrong type gets the error of the item type, with its position in `loc`:

{* compat/testdata/golden/body-nested-models/003/responses.json case[wrong-element] show[response] *}

## Nested models { #nested-models }

A field can have the type of another struct. Declare `Image`, and use it as the type of a field of `Item`. A pointer makes the field optional:

{* examples/body-nested-models/main.go region[nested] hl[11] *}

The client sends the image as a nested JSON object, and the response has the same shape:

{* compat/testdata/golden/body-nested-models/004/responses.json case[image] *}

The error positions follow the nesting. When the image is missing its `name`, `loc` is `["body", "image", "name"]`:

{* compat/testdata/golden/body-nested-models/004/responses.json case[image-incomplete] show[response] *}

## Special types { #special-types }

You can use more types than `string` and numbers. For a URL, use `fastapi.HTTPURL`. It accepts only `http` and `https` URLs, and it rewrites the value in a normal form:

{* examples/body-nested-models/main.go region[url] hl[2] *}

The request sent `https://Example.com:8443/a b?q=1#f`. The host is lowercased, and the space in the path is percent-encoded:

{* compat/testdata/golden/body-nested-models/005/responses.json case[image-https-port] *}

A value that is not a URL, or has another scheme, is a `422` error:

{* compat/testdata/golden/body-nested-models/005/responses.json case[image-ftp] show[response] *}

/// warning | A URL check is not a safety check
`HTTPURL` checks the form of the value. It accepts addresses such as `localhost` and `http://10.0.0.1/`. If your server fetches the URL, check the target address yourself.
///

## Lists of models { #lists-of-models }

You can use a struct as the item type of a slice. A pointer to the slice makes the whole list optional:

{* examples/body-nested-models/main.go region[images-list] hl[7] *}

The error of an item in the list has its index in `loc`, as in `["body", "images", 1, "url"]`.

## Deeply nested models { #deeply-nested-models }

You can nest models as deeply as you need. An `Offer` has a list of `Item`, and each `Item` has a list of `Image`:

{* examples/body-nested-models/main.go region[offer] hl[13:18] *}

## Bodies of pure lists { #bodies-of-pure-lists }

The body can be a JSON list. Declare the body field as a slice of structs:

{* examples/body-nested-models/main.go region[list-body] *}

A list with a bad item reports every error, with the index of the item in `loc`:

{* compat/testdata/golden/body-nested-models/008/responses.json case[bad-item] *}

## Bodies of maps { #bodies-of-maps }

The body can be a JSON object with keys that you do not know in advance. Declare the body field as a Go map. JSON keys are always strings, so the map converts each key to the key type of the map, here `int`:

{* examples/body-nested-models/main.go region[dict-body] *}

{* compat/testdata/golden/body-nested-models/009/responses.json case[ok] *}

A key that is not an integer is an error with `[key]` at the end of `loc`:

{* compat/testdata/golden/body-nested-models/009/responses.json case[key-not-int] show[response] *}

## Recap { #recap }

- A slice is a list, `fastapi.Set[T]` is a set, and a struct field is a nested model.
- Every level is validated, and `loc` shows the exact position of an error.
- A pointer makes a field optional, and a `default` tag gives it a value when the client sends none.
- The nested types appear in the OpenAPI schema, so the docs show them too.

The next page, [Schema Extra - Example](schema-extra-example.md), shows how to add examples to the schema.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

- **Sets have their own type.** Python's `set[str]` is `fastapi.Set[string]`. It drops repeats and has `uniqueItems: true` in the schema. A plain `[]string` keeps repeats and has no `uniqueItems`. Python's set has no order, so FastAPI Go sorts the items of a set in the output.
- **Pointers for optional values.** Python's `list[Image] | None` is `*[]Image`, and `Image | None` is `*Image`. A nil pointer is `null` in the response.
- **URLs are strings.** Pydantic's `HttpUrl` is `fastapi.HTTPURL`, a string type that holds the normalized URL. Call `URL()` on it for a `*url.URL`. Use `fastapi.AnyURL` when any scheme is valid.
- **Maps have no order.** Python's `dict` keeps the insertion order. A Go map does not, and the JSON output of a map has its keys sorted. To keep an order, use a struct or `*schema.Object`.
- **Integers are 64 bits.** A `map[int]float64` or an `int` field rejects values that do not fit in 64 bits.

See also: [Compatibility differences](../compatibility/differences.md), [Body - Fields](body-fields.md).
