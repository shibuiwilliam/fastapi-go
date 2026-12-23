# Form Data

When a client sends form fields instead of JSON, you declare them with the `form` tag. This page shows how to read fields from an HTML form, which errors you get, and what a checkbox needs.

/// fastapi | No extra package
FastAPI needs the package `python-multipart` to read forms. FastAPI Go reads forms with its own parser, so there is nothing to install.
///

## Declare form fields { #declare-form-fields }

Put the tag `form:"name"` on a field of the input struct. The name is the name of the field in the form:

{* examples/request-forms/main.go region[tutorial001] hl[4,5] *}

The tag tells FastAPI Go to read the field from the form in the body of the request, and to document it in OpenAPI as a form field.

The OAuth2 "password flow" is an example of a form: it needs a `username` and a `password` that are sent as form fields, not as JSON. [Simple OAuth2 with Password and Bearer](security/simple-oauth2.md) uses it.

Send a form with `curl -d`, which sets the content type `application/x-www-form-urlencoded`:

```sh
curl -d 'username=Foo&password=secret' http://127.0.0.1:8000/login/
```

The handler returns the user name:

{* compat/testdata/golden/request-forms/001/responses.json case[ok] *}

## Missing fields { #missing-fields }

A field that is not in the form is a validation error. A field with an empty value, such as `username=`, is also reported as missing:

{* compat/testdata/golden/request-forms/001/responses.json case[no-password] *}

All the errors are reported together. A body that is not a form gives a `missing` error for every field. This covers a JSON body, a body without a content type, and a body with the content type `text/plain`.

If a field is sent more than once, the last value is used. A field that the struct does not declare is ignored.

## Urlencoded and multipart { #urlencoded-and-multipart }

HTML forms send their data in one of two encodings. Without files, the browser uses `application/x-www-form-urlencoded`. With files, it uses `multipart/form-data`. A route with `form` fields accepts both:

```sh
curl -F username=Foo -F password=secret http://127.0.0.1:8000/login/
```

{* compat/testdata/golden/request-forms/001/responses.json case[multipart] show[request,response] *}

The OpenAPI document describes the body as `application/x-www-form-urlencoded`, unless the route also has files. The next pages show forms with files.

## Boolean fields { #boolean-fields }

A browser does not send an unchecked checkbox. Give a boolean field a default, and you get the default when the checkbox is off:

{* examples/request-forms/main.go region[tutorial002] hl[4] *}

The `default` tag holds the value for a field that the client does not send. A checked checkbox sends its value, which is `on` unless the HTML says otherwise, and `on` is read as `true`. An unchecked checkbox leaves the field out:

{* compat/testdata/golden/request-forms/002/responses.json case[unchecked] show[response] *}

{* compat/testdata/golden/request-forms/002/responses.json case[on] *}

A value that is not a boolean is an error:

{* compat/testdata/golden/request-forms/002/responses.json case[invalid] show[response] *}

The OpenAPI document gives the request body of this route the media type `application/x-www-form-urlencoded`:

{* compat/testdata/golden/request-forms/002/openapi.json path[$.paths./preferences/.post.requestBody] *}

## Limits { #limits }

A form has at most 1000 fields, and one text field can have at most 1 MiB. A larger form is answered with status `400`, for example with the detail `Too many fields. Maximum number of fields is 1000.`. Use `fastapi.MaxFormFields` and `fastapi.MaxFormPartSize` to change the limits for the app, for a router, or for one route. [Request Files](request-files.md#limit-uploads) explains the limits for uploads and the option `fastapi.SafeLimits`.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **A tag, not `Form()`.** FastAPI reads `Annotated[str, Form()]`. FastAPI Go reads a struct field with the tag `form:"username"`.
* **No `python-multipart`.** The form parser is part of FastAPI Go. It follows `python-multipart` 0.0.37, so the same malformed bodies are errors.
* **A file in a text field.** If a client sends a file where the form expects text, both frameworks return a `string_type` error. In FastAPI, the `input` of that error is the Python `repr` of its `UploadFile` object. FastAPI Go does not reproduce that text.

See also: [Compatibility differences](../compatibility/differences.md), [Form Models](request-form-models.md), and [Request Files](request-files.md).
