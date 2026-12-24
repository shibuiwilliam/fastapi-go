# Additional Responses in OpenAPI

A route has one main response, but it can answer with others, such as a `404` with its own body. This page shows how to document those responses in the OpenAPI document, so that the interactive docs and the client generators know about them.

/// warning | The option documents the response, it does not send it
The option `fastapi.Responses` only changes the OpenAPI document. Your handler still has to return the response itself, with the status and the body that you document. FastAPI Go does not check that the two agree.
///

## An additional response with a model { #an-additional-response-with-a-model }

The examples on this page use two models. `Item` is the model of the main response, and `Message` is the body of the error:

{* examples/additional-responses/main.go region[item] *}

{* examples/additional-responses/main.go region[message] *}

To document a `404` response, pass `fastapi.Responses` to the registration function. It takes a map from the status code, as a string, to a `fastapi.ResponseSpec`. The field `Model` of the spec is the type of the body. A type is not a value in Go, so you give it as a `reflect.Type`, for example `reflect.TypeFor[Message]()`:

{* examples/additional-responses/main.go region[tutorial001] hl[9,11:13] *}

The handler returns the item for the id `foo`. For any other id it returns a `fastapi.NewJSONResponse` with the status `404`. A `Responder` that the handler returns is written as it is, and it skips the response model, so the `Message` is not checked against `Item`:

{* compat/testdata/golden/additional-responses/001/responses.json case[foo] *}

{* compat/testdata/golden/additional-responses/001/responses.json case[not-found] show[response] *}

In the OpenAPI document, the operation has the main response `200` with the schema `Item`, the response `404` with the schema `Message`, and the `422` response that FastAPI Go adds for the validation errors:

{* compat/testdata/golden/additional-responses/001/openapi.json path[$.paths./items/{item_id}.get.responses] *}

The response `404` has no description in the spec, so FastAPI Go uses the reason phrase of the status, `Not Found`. The schemas `Item` and `Message` are in `components.schemas`, and the responses refer to them.

/// tip | Status keys
The key of the map is a string. Besides a status code such as `"404"`, you can use a range such as `"4XX"`, or `"default"`.
///

## More media types for the main response { #more-media-types-for-the-main-response }

A route may return the same status with another media type. For example, a route can send the JSON of an item, or an image of it. Add the media type to the `Content` field of the spec for the status `200`.

The handler for this example returns the item, and with the query parameter `img=true` it returns a file. A `fastapi.FileResponse` is not checked against the response model either:

{* examples/additional-responses/main.go region[read-item-or-image] hl[5:8] *}

The spec adds the media type `image/png` to the response `200`. FastAPI Go merges the `Content` of the spec with the content that the response model creates, so the JSON schema of `Item` stays:

{* examples/additional-responses/main.go region[tutorial002] hl[6:9] *}

{* compat/testdata/golden/additional-responses/002/openapi.json path[$.paths./items/{item_id}.get.responses.200] *}

/// note
The `Description` of the spec replaces the default description `Successful Response`. Without the field, the default stays.
///

## Description and example { #description-and-example }

You can combine the fields in one spec. In this example the `404` response has a model and a description of its own. The `200` response has a description and an example of its JSON body:

{* examples/additional-responses/main.go region[tutorial003] hl[11:20] *}

`Content` is merged into the `content` object of the response, key by key, so the `example` is added next to the `schema` that comes from the response model:

{* compat/testdata/golden/additional-responses/003/openapi.json path[$.paths./items/{item_id}.get.responses.200] *}

## Order of the responses { #order-of-the-responses }

A Go map has no order, so FastAPI Go writes the keys of one `fastapi.Responses` call in sorted order. If the order of the responses in the document matters to you, call the option once for each status code. The calls are applied in the order that you write them, and the main response is always first:

{* examples/additional-responses/main.go region[tutorial004] hl[5:10] *}

{* compat/testdata/golden/additional-responses/004/openapi.json path[$.paths./items/{item_id}.get.responses] *}

The same option exists for the `App` and for a router. Then the responses are shared by all the routes below. A route that sets the same status again overrides the shared one, and the more specific level wins.

## The fields of a response spec { #the-fields-of-a-response-spec }

| Field | Meaning |
|---|---|
| `Description` | The description of the response. |
| `Model` | The type of the body (`reflect.Type`). Only the OpenAPI document uses it. |
| `Content` | A map from a media type to its OpenAPI object. It is merged into the `content` object. |
| `Extra` | Any other keys of the response object, for example `headers` or `links`. It is merged into the response object. |

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **A map of specs.** FastAPI reads a `responses=` dict whose values are dicts. FastAPI Go reads `map[string]fastapi.ResponseSpec`, and the model is a `reflect.Type`.
* **Key order.** The keys of one map are sorted, because a Go map has no order. Call `fastapi.Responses` once per status code to choose the order. The order between the levels (app, router, route) is the same as in FastAPI.
* **The OpenAPI documents match.** For the four examples on this page, the OpenAPI document and the responses are the same as FastAPI's for the same routes.

See also: [Compatibility differences](../compatibility/differences.md) and [Response Model](../tutorial/response-model.md).
