# Plain Structs Instead of Dataclasses

In Python, FastAPI accepts Pydantic models, and it also accepts the standard `dataclass` as a request body, as a response model, and as a nested value. Go has neither concept, and it needs neither: a plain `struct` is already the model. This page shows that everything that a dataclass does in FastAPI is a struct in FastAPI Go.

## A struct is the model { #a-struct-is-the-model }

In FastAPI Go, you declare the shape of your data once, as a struct with `json` tags. FastAPI Go reads the struct to validate the request, to write the response, and to generate the JSON Schema of the OpenAPI document. There is no base class to inherit from and nothing to wrap the struct with.

Here is a struct for an item:

{* examples/body/main.go region[item] *}

A field is required when its type is not a pointer and it has no default. A pointer field is optional, and `nil` stands for "not sent" or `null`.

## Use it as a request body { #use-it-as-a-request-body }

To read the struct from the body, declare a field of the struct type in the input struct, with the tag `body:""`:

{* examples/body/main.go region[tutorial001] hl[4] *}

The framework reads the JSON, validates it against the struct, and gives you the value. A request with only the required fields works, and a request that misses one gets a `422` that names the field:

{* compat/testdata/golden/body/001/responses.json case[only-required] *}

{* compat/testdata/golden/body/001/responses.json case[only-name] show[response] *}

## Use it as a response model { #use-it-as-a-response-model }

The first result of the handler is the response model. Return the struct, or a slice of it, and the framework validates the result, writes it as JSON, and documents it:

{* examples/response-model/main.go region[item] *}

{* examples/response-model/main.go region[tutorial001] hl[3,6] *}

The tag `default:"[]"` on `Tags` plays the role of `field(default_factory=list)` in a dataclass. When the client leaves the field out, the value is an empty list, and so is the response:

{* compat/testdata/golden/response-model/001/responses.json case[create] show[response] *}

The same struct appears in the OpenAPI document under `components.schemas`, once for the input and once for the output when they differ.

## Share fields: embed a struct { #share-fields-embed-a-struct }

Dataclasses can inherit from each other. Go uses embedding. A struct that embeds another one, without a tag, has the fields of both, and its JSON is flat. This is how you build an input model that adds a password to a shared base, and answer with the base only:

{* examples/response-model/main.go region[inherit] hl[6:9,15] *}

The option `fastapi.ResponseModel[BaseUser]()` makes the base the response model, so the password never leaves the server. [Response Model](../tutorial/response-model.md) explains the options in more detail.

## Nested values and metadata { #nested-values-and-metadata }

A struct can hold another struct, a slice of structs, or a map. Each of them is validated recursively, and the errors have the full `loc`, such as `["body", "items", 0, "name"]`. See [Body - Nested Models](../tutorial/body-nested-models.md).

The metadata that Python puts in `Field(...)` or in `dataclasses.field(metadata=...)` goes in struct tags, such as `ge:"0"`, `max_length:"50"`, `title:"..."`, and `description:"..."`. See [Body - Fields](../tutorial/body-fields.md). Validation that needs code, which a dataclass does in `__post_init__`, is a method `Validate() error` on the struct. FastAPI Go calls it after the field checks pass, and an error becomes a `422` of the type `value_error`.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **Alternative, not a port.** There is no `dataclass` and no `BaseModel` in Go. A struct with tags is the model, so a page about Python dataclasses has no direct counterpart. All the examples of the FastAPI page work with structs, as shown here.
* **Inheritance is embedding.** A model that extends another one embeds it. The embedded fields are flattened in the JSON, and in the OpenAPI schema.
* **Defaults are tags.** `default_factory=list` is `default:"[]"`. A fixed default such as `x: int = 3` is `default:"3"`.
* **The responses match.** The statuses and the bodies of the examples on this page, including the `422` for a missing field, are the same as FastAPI's with a Pydantic model.

See also: [Compatibility differences](../compatibility/differences.md), [Request Body](../tutorial/body.md), and [Response Model](../tutorial/response-model.md).
