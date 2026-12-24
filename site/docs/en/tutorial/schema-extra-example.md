# Declare Request Example Data

You can tell the clients of your API what a request looks like, with examples. The examples are written to the OpenAPI document, and the interactive docs show them. They are only documentation: the app does not check them and does not use them.

There are three places for an example: the whole model, one field of the model, and the body of a route. Named examples, which have a summary and a description, are a route option.

## Examples for a model { #examples-for-a-model }

In FastAPI you put `json_schema_extra` in the `model_config` of the model. In FastAPI Go, the configuration of a model is the tags of a blank field `_ struct{}`. The `examples` tag holds a JSON list:

{* examples/schema-extra-example/main.go region[tutorial001] hl[3] *}

The list goes into the JSON Schema of the model:

{* compat/testdata/golden/schema-extra-example/001/openapi.json path[$.components.schemas.Item.examples] *}

## Examples for a field { #examples-for-a-field }

Add the `examples` tag next to the `json` name of a field. Each field then has its own examples:

{* examples/schema-extra-example/main.go region[tutorial002] hl[3:6] *}

The examples are in the schema of each property. This is the schema of `name`:

{* compat/testdata/golden/schema-extra-example/002/openapi.json path[$.components.schemas.Item.properties.name] *}

## Examples for a body { #examples-for-a-body }

The `examples` tag also works on the field that has the `body` tag. It is the same job that `Body(examples=[...])` does in FastAPI. The examples are written next to the reference to the model, in the request body of the route:

{* examples/schema-extra-example/main.go region[item] *}

{* examples/schema-extra-example/main.go region[tutorial003] hl[5] *}

{* compat/testdata/golden/schema-extra-example/003/openapi.json path[$.paths./items/{item_id}.put.requestBody] *}

You can give several examples in the list:

{* examples/schema-extra-example/main.go region[tutorial004] hl[5] *}

## Examples are not checked { #examples-are-not-checked }

The last example of the previous app does not match the model: the price of `Baz` is not a number. The app does not look at the examples, so it starts and it documents them as they are. A request that has the same data gets the usual `422`:

{* compat/testdata/golden/schema-extra-example/003/responses.json case[price-invalid] *}

A price that is a string with a number in it, such as `"35.4"`, is converted, as it is for any other request:

{* compat/testdata/golden/schema-extra-example/003/responses.json case[price-converted] *}

## Named examples { #named-examples }

In OpenAPI, the examples of a media type can have a name, a summary, and a description. Swagger UI shows them in a drop-down. FastAPI has `openapi_examples` in `Body()` for them. FastAPI Go has the route option `fastapi.BodyExamples`. It takes an `*openapi.Map[*openapi.Example]`, which keeps the order of the names:

{* examples/schema-extra-example/main.go region[tutorial005] hl[2:16,24] *}

The examples are in the `examples` of the media type, not in the schema:

{* compat/testdata/golden/schema-extra-example/005/openapi.json path[$.paths./items/{item_id}.put.requestBody] *}

## Recap { #recap }

- The `examples` tag on the blank field `_ struct{}` gives examples for the model.
- The `examples` tag on a field gives examples for that field, and on a `body` field it gives examples for the body.
- `fastapi.BodyExamples` gives named examples, with a summary and a description.
- The examples are documentation only. The app does not validate them.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

- **Tags, not `model_config` and `Body()`.** The `examples` tag takes the JSON text of a list. There is nothing to import. The tag of the blank field replaces `model_config["json_schema_extra"]["examples"]`.
- **Named examples are a route option.** `openapi_examples=` of `Body()` is `fastapi.BodyExamples(...)`. The examples show only when the body is a single field. Named examples of a parameter use `fastapi.ParameterExamples`.
- **Same documents.** The `openapi.json` of all five apps is equal to the one that FastAPI makes, and the answers to the test requests match too.

See also: [Body - Fields](body-fields.md).
