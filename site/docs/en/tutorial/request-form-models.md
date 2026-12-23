# Form Models

You can declare the fields of a form as one struct. This groups related fields, validates them together, and gives the form one schema in OpenAPI.

## A struct for a form { #a-struct-for-a-form }

Give a struct field the tag `form:""`, with an empty name. The struct is then a form model: each of its fields is a field of the form. A member is named by its `json` tag, or by its name in snake case when it has no `json` tag:

{* examples/request-form-models/main.go region[tutorial001] hl[2:5,8] *}

The handler gets the whole model in `in.Data`. It returns the model, so the response has the same two fields.

Send a form with the fields:

{* compat/testdata/golden/request-form-models/001/responses.json case[ok] *}

If a field is missing, the error is `missing`. Its `input` is the data that the form model received, which is the fields that the client did send:

{* compat/testdata/golden/request-form-models/001/responses.json case[no-password] *}

## Check the docs { #check-the-docs }

The model is a schema in the OpenAPI document, so you can see it in the interactive docs at `/docs`. The request body uses the media type `application/x-www-form-urlencoded`:

{* compat/testdata/golden/request-form-models/001/openapi.json path[$.components.schemas.FormData] *}

## Forbid extra form fields { #forbid-extra-form-fields }

By default, a field that the model does not declare is ignored. For the first model, the request `username=Foo&password=s&extra=extra` returns `200`.

To reject such fields, put the tag `extra:"forbid"` on a blank field of the struct. The blank field is only a place for the setting of the model, and it holds no data:

{* examples/request-form-models/main.go region[tutorial002] hl[3] *}

An extra field is now a validation error:

{* compat/testdata/golden/request-form-models/002/responses.json case[extra] *}

The OpenAPI schema of the model has `additionalProperties` set to `false`.

## Combine form models { #combine-form-models }

A route can have several form models, and plain form fields next to them. All of them read the same form:

{* examples/request-form-models/main.go region[tutorial003] hl[2:7,15:17] *}

The field `tags` is a list, so the form can repeat it. A missing `tags` gives its default, an empty list:

{* compat/testdata/golden/request-form-models/003/responses.json case[ok] *}

{* compat/testdata/golden/request-form-models/003/responses.json case[no-tags] show[response] *}

## Optional form models { #optional-form-models }

Make the form model a pointer to make it optional. The model is built only when the form has at least one of its fields. If the form has none of them, the pointer is `nil`:

{* examples/request-form-models/main.go region[tutorial005] hl[13] *}

With only the token, `profile` is `null`:

{* compat/testdata/golden/request-form-models/005/responses.json case[token-only] *}

If the form has some of the fields, the model must be complete:

{* compat/testdata/golden/request-form-models/005/responses.json case[incomplete-name] *}

## Optional unions of form models { #optional-unions-of-form-models }

A form can carry one of several models. Declare a `fastapi.Union2` of structs with the tags `form:""` and `discriminator:"kind"`. The `kind` tag names the form field that tells which model to use. A pointer makes the union optional:

{* examples/request-form-models/main.go region[tutorial006] hl[2:9,12] *}

The `Kind` fields have the `enum` tag, so each model accepts only its own value. A form with `kind=person` is read as a `Person`:

{* compat/testdata/golden/request-form-models/006/responses.json case[person] *}

If the form has no field of any model, the result is `null`. If `kind` is missing or unknown, the error says so:

{* compat/testdata/golden/request-form-models/006/responses.json case[unknown-kind] *}

The OpenAPI schema of the body uses `oneOf` with a `discriminator`. [Extra Models](extra-models.md) shows unions in response models.

## Combine unions of form models { #combine-unions-of-form-models }

A route can have more than one union, and plain fields next to them. Each union has its own discriminator field. In this example, `Contact` is required, and `Notification` is optional:

{* examples/request-form-models/main.go region[tutorial007] hl[25,27] *}

{* compat/testdata/golden/request-form-models/007/responses.json case[person-email] *}

## Form models and files { #form-models-and-files }

A form model and a file can be in the same request. A request with a file is `multipart/form-data`. Declare the file with the tag `file`, as [Request Files](request-files.md) shows:

{* examples/request-form-models/main.go region[tutorial004] hl[11,12] *}

{* compat/testdata/golden/request-form-models/004/responses.json case[ok] show[response] *}

You can send this request with `curl`:

```sh
curl -F name=Rick -F avatar=@avatar.png http://127.0.0.1:8000/profiles/
```

## Summary { #summary }

Use `form:""` on a struct to read its fields from a form. Add `extra:"forbid"` to reject unknown fields, make the field a pointer to make the model optional, and use a union with `discriminator` when the form can carry one of several models.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **A struct and a tag, not a Pydantic model.** FastAPI reads `Annotated[FormData, Form()]`. FastAPI Go reads a struct field with the tag `form:""`.
* **Model settings are on a blank field.** FastAPI uses `model_config = {"extra": "forbid"}`. FastAPI Go uses a blank field with the tag `extra:"forbid"`.
* **Unions use `fastapi.UnionN`.** FastAPI reads `Person | Company | None` with `Form(discriminator="kind")`. FastAPI Go reads a `*fastapi.Union2[Person, Company]` with the tags `form:""` and `discriminator:"kind"`.
* **An uploaded file in an error.** For a few errors that involve an uploaded file, FastAPI puts the Python `repr` of its `UploadFile` in `input`. FastAPI Go does not reproduce that text.

See also: [Compatibility differences](../compatibility/differences.md) and [Form Data](request-forms.md).
