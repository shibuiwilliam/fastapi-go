# Body - Fields

You declare validation and metadata for a body field with struct tags on the field. This is the same job that `Field()` does for a model attribute in FastAPI, and the same tags work on path, query, header, and cookie parameters.

## Declare the field rules { #declare-the-field-rules }

A body is a struct. Put the rules of each field in tags next to its `json` name. You do not import anything for them:

{* examples/body-fields/main.go region[item] hl[3:4] *}

- `Description` is optional because it is a pointer. `max_length` limits it to 300 characters, and `title` sets its title in the schema.
- `Price` is required because it has no pointer and no default. `gt:"0"` means that it must be greater than zero, and `description` is the text that the docs show.
- `Name` has no rules, so any string is valid. `Tax` is an optional number.

The constraint tags are the same on every field and parameter: `gt`, `ge`, `lt`, `le`, `multiple_of`, `min_length`, `max_length`, `pattern`, and `enum`. The metadata tags are `title`, `description`, `examples`, and `deprecated`.

## Use the model in a route { #use-the-model-in-a-route }

The handler receives the struct in a field tagged `body:",embed"`. The `embed` option expects the JSON body to hold the item under the key `item`:

{* examples/body-fields/main.go region[tutorial001] hl[9] *}

A valid request returns the item:

{* compat/testdata/golden/body-fields/001/responses.json case[ok] *}

## See the errors { #see-the-errors }

When a rule is broken, the client gets status `422`. The `loc` of the error points to the field, and `ctx` holds the limit:

{* compat/testdata/golden/body-fields/001/responses.json case[price-negative] *}

A missing required field is reported the same way, with the type `missing`:

{* compat/testdata/golden/body-fields/001/responses.json case[missing-price] show[response] *}

## See the schema { #see-the-schema }

The rules are also in the OpenAPI document. `gt` becomes `exclusiveMinimum`, and `max_length` becomes `maxLength`. The `title` and `description` tags set the keys with the same names:

{* compat/testdata/golden/body-fields/001/openapi.json path[$.components.schemas.Item] *}

## Add extra information { #add-extra-information }

The `title`, `description`, `examples`, `deprecated`, and `format` tags add information to the generated JSON Schema. The `hidden` tag removes a parameter from the schema.

/// warning | Tools that check the schema
Some OpenAPI tools, such as the Swagger validator, can reject keys that the OpenAPI specification does not define. If you use such a tool, check the document after you add extra keys.
///

## Recap { #recap }

- A struct tag on a field declares its rules and its metadata.
- The same tags work on a body field and on a parameter.
- The rules apply to the request, and they appear in the OpenAPI schema.

The next page, [Body - Nested Models](body-nested-models.md), shows how to put one struct inside another.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

- **Tags, not `Field()`.** FastAPI calls `Field(gt=0, description="...")` in a default value. FastAPI Go writes `gt:"0" description:"..."` as tags on the field. There is nothing to import.
- **Optional is a pointer.** A field that accepts `None` in Python is a pointer (`*string`) in Go. A pointer without a `default` tag is not required, and the schema allows `null`.
- **Same errors.** The `422` body, the `loc`, and the `ctx` of the error match FastAPI.

See also: [Compatibility differences](../compatibility/differences.md), [Body - Multiple Parameters](body-multiple-params.md).
