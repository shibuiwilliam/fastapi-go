# Extra Models

An application often has several related models: one for the input, one for the output, and one for the database. This page shows how to declare them, how to share their fields, and how to return a union of models or a list.

## Several models { #several-models }

A user has a plain password when it arrives, no password in the response, and a hashed password in the database. Declare one struct for each:

{* examples/extra-models/main.go region[models] *}

Here is a function that "saves" the user. It builds the database struct from the input struct, and it hashes the password on the way:

{* examples/extra-models/main.go region[hasher] *}

{* examples/extra-models/main.go region[save-user] *}

You copy the fields in plain Go code, so the compiler checks every name and every type. There is no step that unpacks one model into another.

The route takes a `UserIn` and returns the saved `UserInDB`. The `ResponseModel[UserOut]()` option makes `UserOut` the response model, so the response has no password and no hash:

{* examples/extra-models/main.go region[route] hl[5] *}

{* compat/testdata/golden/extra-models/001/responses.json case[create] *}

The OpenAPI document shows `UserOut` as the response, and `UserIn` as the input. `UserInDB` is not in the document, because no route uses it as an input or a response model.

## Share the fields { #share-the-fields }

The three structs repeat the same fields. To avoid this, put the shared fields in a base struct, and embed it in the others:

{* examples/extra-models/main.go region[embedded] hl[6:16] *}

An embedded struct adds its fields to the outer struct. The JSON has the fields of `UserBase` first, then the fields of the outer struct. The response is the same as before.

/// tip | Embedding is not inheritance
Go does not treat a `UserIn` as a `UserBase`. Where you need the base value, use the embedded field, such as `userIn.UserBase`.
///

## Union or anyOf { #union-or-anyof }

A response model can be one of several models. Use `fastapi.Union2` to name two models, and `Union3` to `Union8` for more. In the OpenAPI document, a union is `anyOf`:

{* examples/extra-models/main.go region[union-models] *}

The route below returns a map with the data of an item. The response model is the union of `PlaneItem` and `CarItem`:

{* examples/extra-models/main.go region[union-route] hl[9] *}

The framework validates the result against the models. When two models fit equally well, it uses the first one in the type parameters, so `PlaneItem` comes before `CarItem` here. The item with `"type": "car"` has no size, so it is a `CarItem`:

{* compat/testdata/golden/extra-models/003/responses.json case[item1] *}

The item with `"type": "plane"` has a size, so it is a `PlaneItem`:

{* compat/testdata/golden/extra-models/003/responses.json case[item2] show[response] *}

The schema of the response lists both models:

{* compat/testdata/golden/extra-models/003/openapi.json path[$.paths./items/{item_id}.get.responses.200] *}

## A list of models { #a-list-of-models }

To return a list, declare a slice as the result type:

{* examples/extra-models/main.go region[list] hl[1] *}

{* compat/testdata/golden/extra-models/004/responses.json case[items] show[response] *}

## A response with a map { #a-response-with-a-map }

When you do not know the field names in advance, but you know the type of the values, declare a map as the result type:

{* examples/extra-models/main.go region[map] hl[1] *}

The response is a JSON object that maps each name to a number. Its keys are `bar` and `foo`, sorted, because a Go map has no order.

## Recap { #recap }

- Declare one struct for each use of the data: input, output, and storage.
- Use `fastapi.ResponseModel[T]()` to choose the model of the response.
- Embed a struct to share fields.
- Use `fastapi.Union2` and its relatives for a response model that is one of several models.
- Use a slice for a list, and a map for names that you do not know in advance.

The next page, [Response Status Code](response-status-code.md), sets the status of a response.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

- **Embedding, not subclasses.** A model that extends another model in Python is a struct that embeds the other struct in Go. The fields of the embedded struct come first in the JSON, as they do with a Pydantic subclass.
- **No unpacking.** FastAPI writes `UserInDB(**user_in.model_dump(), hashed_password=...)`. In Go you write the fields out, as `fakeSaveUser` does.
- **`Union` is `fastapi.UnionN`.** A Python `PlaneItem | CarItem` is `fastapi.Union2[PlaneItem, CarItem]`. The members are the type parameters, in the order that decides a tie. You read the held value with `Value` or with `Get1` and `Get2`.
- **Maps have no order.** Python's `dict[str, float]` keeps the order of insertion. A Go map does not, so the keys of the response come out sorted. To keep an order, use a struct, or `*schema.Object`.
- **`EmailStr` is `fastapi.Email`.** The errors match FastAPI. A few rare cases of non-ASCII addresses are not reproduced exactly.

See also: [Compatibility differences](../compatibility/differences.md), [Response Model - Return Type](response-model.md).
