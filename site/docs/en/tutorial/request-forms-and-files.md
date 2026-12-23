# Request Forms and Files

A route can receive files and form fields in the same request. This page shows a route with two files and one form field, and what the request and the OpenAPI document look like.

## Declare files and form fields { #declare-files-and-form-fields }

Declare each file with the tag `file:"name"` and each form field with the tag `form:"name"`, as you did on [Request Files](request-files.md) and [Form Data](request-forms.md). Fields of both kinds can be in the same input struct:

{* examples/request-forms-and-files/main.go region[new-app] hl[4,5,6] *}

You can declare some of the files as `[]byte` and others as `*fastapi.UploadFile`. Here, `file` is bytes, so the handler reads its length. `fileb` is an `UploadFile`, so the handler can read its content type. The content type is empty when the client sends no `Content-Type` header for that part, and the handler then returns `null`.

The response is a struct, so that the keys keep their order:

{* examples/request-forms-and-files/main.go region[result] *}

Send the request with `curl -F`:

```sh
curl -F file=@hello.txt -F fileb=@hello.txt -F token=foo http://127.0.0.1:8000/files/
```

{* compat/testdata/golden/request-forms-and-files/001/responses.json case[ok] *}

The files and the field arrive in one `multipart/form-data` body, in any order.

If a file or the field is missing, each missing value is its own error, in the order of the declaration:

{* compat/testdata/golden/request-forms-and-files/001/responses.json case[file-no-token] show[response] *}

## Check the docs { #check-the-docs }

The OpenAPI document gives the body the media type `multipart/form-data`. It lists the files as binary strings, and the field as a string:

{* compat/testdata/golden/request-forms-and-files/001/openapi.json path[$.components.schemas.Body_create_file_files__post] *}

## Limit the form { #limit-the-form }

The example starts the server with limits for the form: at most 5 files, 10 text fields, and 4 KiB for each text field. A larger form is answered with status `400`. You can set the limits for the app, a router, an include, or one route. Each limit is inherited on its own.

{* examples/request-forms-and-files/main.go region[main] *}

Without these options, the limits are 1000 files, 1000 fields, and 1 MiB for a text field, and the size of the body is not limited. See [Request Files](request-files.md#limit-uploads) for `fastapi.MaxBodySize` and `fastapi.SafeLimits`.

/// warning | One body encoding
A request with files is encoded as `multipart/form-data`, not as `application/json`. So a route cannot read a JSON body at the same time as files or form fields. This comes from the HTTP protocol, not from FastAPI Go.
///

## Recap { #recap }

Use the `file` and `form` tags together when you need to receive data and files in the same request.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **Tags, not `File()` and `Form()`.** FastAPI reads `Annotated[bytes, File()]` and `Annotated[str, Form()]`. FastAPI Go reads the tags `file:"file"` and `form:"token"` on struct fields.
* **A file in a form field.** If a client sends a file where the form expects text, both frameworks return a `string_type` error. FastAPI puts the Python `repr` of its `UploadFile` in the `input` of that error. FastAPI Go does not reproduce it.

See also: [Compatibility differences](../compatibility/differences.md) and [Handling Errors](handling-errors.md).
