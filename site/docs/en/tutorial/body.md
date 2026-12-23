# Request Body

When a client sends data to your API, it sends it as a request body. A request body is data that the client sends to the API, and a response body is data that your API sends back. In FastAPI Go, you declare the shape of the body as a struct, and you declare it in the input struct with the `body` tag.

You send a body with `POST`, `PUT`, `DELETE`, or `PATCH`. The HTTP specification does not define the meaning of a body in a `GET` request, so avoid it.

## Create your data model { #create-your-data-model }

Declare the data that you expect as a struct. Use the `json` tag to name each field in the JSON:

{* examples/body/main.go region[item] *}

`Name` and `Price` are required, because they have no pointer type and no default. `Description` and `Tax` are pointers, so they are optional. When the client leaves one out, or sends `null`, the field is `nil`.

This JSON "object" is valid:

{* compat/testdata/golden/body/001/responses.json case[all-fields] show[request] *}

And so is this one, with the optional fields left out:

{* compat/testdata/golden/body/001/responses.json case[only-required] show[request] *}

## Declare it as a parameter { #declare-it-as-a-parameter }

Add a field of the struct type to the input struct, and give it the `body` tag. An empty name, `body:""`, means that the whole body is the value of the field:

{* examples/body/main.go region[tutorial001] *}

## Results { #results }

With only that declaration, FastAPI Go:

- Reads the body of the request as JSON.
- Converts the types, if needed.
- Validates the data.
- Reports every error, with the place where it happened, as a `422` response.
- Gives you the received data in `in.Item`, as a value of your struct.
- Generates a JSON Schema for the struct, and uses it in the OpenAPI schema and in the interactive docs.

The handler above returns the item as it is. With the optional fields left out, the response has `null` in their place:

{* compat/testdata/golden/body/001/responses.json case[only-required] *}

The conversion follows the rules of FastAPI. A price that arrives as the text `"50.5"` is converted to the number `50.5`:

{* compat/testdata/golden/body/001/responses.json case[price-str-all] *}

A field that the struct does not declare is ignored.

### Validation errors { #validation-errors }

If the data is not valid, the client gets a `422` response. Each error has the `type`, the `loc` (where the error is, here in the body), the `msg`, and the `input` that failed. When a required field is missing, the error is for that field:

{* compat/testdata/golden/body/001/responses.json case[only-name] show[response] *}

A value of the wrong type is an error for its field:

{* compat/testdata/golden/body/001/responses.json case[price-text] show[response] *}

If the body is not valid JSON, the error says where the JSON stops being valid:

{* compat/testdata/golden/body/001/responses.json case[broken-json] show[response] *}

/// note | The Content-Type header
FastAPI Go reads the body as JSON when the `Content-Type` header is `application/json` or another JSON type such as `application/geo+json`. Without the header, the body is not parsed as JSON, and a struct parameter fails with a `422`:

{* compat/testdata/golden/body/001/responses.json case[no-content-type] *}

See [Strict Content-Type Checking](../advanced/strict-content-type.md) to change this.
///

## Automatic docs { #automatic-docs }

The JSON Schema of your struct becomes part of the OpenAPI schema of your app, so the interactive docs show it. The schema of `Item` marks `name` and `price` as required, and the fields that are pointers can also be `null`:

{* compat/testdata/golden/body/001/openapi.json path[$.components.schemas.Item] *}

## Use the data { #use-the-data }

Inside the handler, you can read the fields of the struct directly. Here the handler adds a computed value to the result, when there is a tax:

{* examples/body/main.go region[tutorial002] *}

A Go map has no order, so the example builds the result as a `schema.Object`, which keeps the keys in the order in which you add them. The helper `modelDump` puts the fields of the item in it, in the order of the struct:

{* examples/body/main.go region[model-dump] *}

With a tax, the response has a new key, `price_with_tax`:

{* compat/testdata/golden/body/002/responses.json case[with-tax] *}

## Request body and path parameters { #request-body-and-path-parameters }

You can declare path parameters and a body in the same input struct. FastAPI Go takes the parameters that match the path from the URL, and the field with the `body` tag from the body:

{* examples/body/main.go region[tutorial003] *}

The result struct embeds `Item`, so the fields of the item are written next to `item_id`, at the same level of the JSON:

{* compat/testdata/golden/body/003/responses.json case[all] *}

## Request body, path, and query parameters { #request-body-path-and-query-parameters }

You can also declare the body, path, and query parameters together:

{* examples/body/main.go region[tutorial004] *}

Each field is read from the place that its tag names:

- A field with the `path` tag is read from the path.
- A field with the `query` tag is read from the query.
- A field with the `body` tag is read from the body.

{* compat/testdata/golden/body/004/responses.json case[all] *}

When the request has several problems, you get all the errors at once. The errors are in the order path, query, header, cookie, and body:

{* compat/testdata/golden/body/004/responses.json case[bad-id] show[response] *}

## Without a struct { #without-a-struct }

You can also declare a body that is not a struct, such as a single number, or combine several body fields. See [Body - Multiple Parameters](body-multiple-params.md).

## Recap { #recap }

- Declare the body with a struct and a field that has the `body:""` tag.
- Pointer fields are optional. The other fields are required.
- FastAPI Go reads, converts, and validates the JSON, and it documents the struct in the OpenAPI schema.
- You can combine a body with path and query parameters in one input struct.

Next: [Query Parameters and String Validations](query-params-str-validations.md).

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **A plain struct.** FastAPI reads a parameter whose type is a Pydantic model. FastAPI Go reads a struct field that has the `body:""` tag. The struct is an ordinary Go struct with `json` tags, and it does not inherit from a base class.
* **Optional fields are pointers.** A field `description: str | None = None` is a `*string` field. It is `nil` when the client sends nothing or `null`.
* **Unordered maps.** A Python `dict` keeps the order of its keys. A Go `map` does not, so return a struct, or a `*schema.Object`, if the order of the keys matters.
* **No `NaN` and `Infinity`.** A JSON body that contains `NaN`, `Infinity`, or `-Infinity` is rejected as invalid JSON with a `422` (`json_invalid`). Python's JSON reader accepts these values, and FastAPI then cannot write them back and answers with a `500`.
* **Same validation and errors.** The `422` bodies are the same as FastAPI's, and the recorded answers of FastAPI are compared in the tests of the example.

See also: [Compatibility differences](../compatibility/differences.md).
