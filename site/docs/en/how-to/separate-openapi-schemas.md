# Separate OpenAPI Schemas for Input and Output or Not

A model can describe two different things: the data that a route accepts, and the data that a route returns. This page explains when the OpenAPI document keeps two schemas for one model, `Name-Input` and `Name-Output`, when it keeps one, and how to choose.

## Two schemas for one model { #two-schemas-for-one-model }

The app generates the JSON Schema of a model in two modes. In the **validation** mode, it describes what the route accepts, for example the body of a request. In the **serialization** mode, it describes what the route returns, for example a response model.

When the two schemas of a model are the same, the document has one schema, named after the model. When they differ, the document has two, and it adds the suffixes `-Input` and `-Output` to the names. Tools that read the document, such as client generators, then get the more exact type for each direction.

## A model with one schema { #a-model-with-one-schema }

The model of the first example has a required `name` and an optional `description`. Both directions use it: the route that creates an item reads it, and the route that lists items returns it:

{* examples/separate-openapi-schemas/main.go region[item] *}

{* examples/separate-openapi-schemas/main.go region[app] *}

{* examples/separate-openapi-schemas/main.go region[tutorial001] *}

In the OpenAPI document, `Item` is a single schema. The request body and the response both refer to it:

{* compat/testdata/golden/separate-openapi-schemas/001/openapi.json path[$.components.schemas.Item] *}

The `description` member is not in `required`, in both directions. A pointer field can be absent in the input, and in the output it is `null` when it has no value. The two schemas are the same, so there is no reason to split them.

/// note
The FastAPI documentation still shows this model as `Item-Input` and `Item-Output`. That is not what FastAPI 0.168.4 builds for it, and it is not what FastAPI Go builds. The document of this page is compared with the document that FastAPI generates for the same app, and both have the single `Item`.
///

Calling the routes works as usual. A request without `description` gets a response where it is `null`:

{* compat/testdata/golden/separate-openapi-schemas/001/responses.json case[create-item] *}

## A model with two schemas { #a-model-with-two-schemas }

A model splits when its output schema differs from its input schema. For example, the response may always contain every member, while the request may leave some out. `SplitItem` says so. It implements `schema.JSONSchemaExtender`, the hook that adds keywords to the schema of a type. When the mode is serialization, the hook returns a `required` list with both members:

{* examples/separate-openapi-schemas/main.go region[split-item] hl[8:10] *}

An app that uses `SplitItem` in a request body and in a response gets two schemas in `components.schemas`:

{* examples/separate-openapi-schemas/main.go region[split-app] *}

- `SplitItem-Input` requires only `name`.
- `SplitItem-Output` requires `name` and `description`.
- The request body refers to `SplitItem-Input`, and the response refers to `SplitItem-Output`.

The same hook is how you declare a member that only the output has: return it in `properties` for the serialization mode. Go has no computed fields, so the hook takes their place.

/// info | When a model is split
The app splits a model only when both of these are true: the model is used in an input and in an output, and its two schemas are different. A model that is used in one direction only keeps its plain name, even when its schemas would differ. A model that refers to itself and is used in both directions is split as well, because the references inside the two schemas have different names.
///

Members that are `Opt[T]`, pointers with `omitzero`, or have a `default` tag read the same in both directions, so they do not cause a split by themselves.

## Do not separate the schemas { #do-not-separate-the-schemas }

You may prefer one schema for each model, for example to keep the names of the types in the generated clients short and stable. Turn the split off with `fastapi.SeparateInputOutputSchemas(false)`:

{* examples/separate-openapi-schemas/main.go region[tutorial002] *}

The app now generates the schemas of the responses in the validation mode too, so each model has one schema. For `Item`, the document is the same as before. For `SplitItem`, it has one schema named `SplitItem`, and that schema is the input schema. It says that `description` is optional, also in the response.

/// warning
With the split off, the response schema no longer says which members are always present. A client that is generated from the document then treats them as optional.
///

## Run it { #run-it }

Run the example from the root of the repository. It serves the first app, and you can read the document at `/openapi.json`:

```sh
go run ./examples/separate-openapi-schemas --port 8000
```

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **The same default.** `SeparateInputOutputSchemas` is on by default, as `separate_input_output_schemas` is in FastAPI. The documents of the two `Item` apps on this page are the same as FastAPI's, with and without the option.
* **Hooks instead of model settings.** In Pydantic, the split comes from model settings such as `json_schema_serialization_defaults_required` and from computed fields. Go has neither. A model implements `schema.JSONSchemaExtender` and returns different keywords for the two modes.
* **Turned off means validation only.** With `separate_input_output_schemas=False`, FastAPI keeps the output schema of a model that has a computed field. FastAPI Go has no computed fields, so with the option off, every schema is generated in the validation mode.

See also: [Intentional differences](../compatibility/differences.md), [Response Model](../tutorial/response-model.md), and [Generating SDKs](../advanced/generate-clients.md).
