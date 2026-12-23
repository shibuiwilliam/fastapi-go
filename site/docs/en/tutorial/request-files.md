# Request Files

A client uploads files in a form. This page shows how to receive them as bytes or as an `UploadFile`, how to make an upload optional, how to receive many files, and how to limit what a client can send.

## Declare a file as bytes { #declare-a-file-as-bytes }

Put the tag `file:"name"` on a field of the input struct. A field of type `[]byte` receives the whole content of the file:

{* examples/request-files/main.go region[bytes-file] hl[2] *}

The server reads the whole file into memory, so this fits small files. A file field is required by default.

Send a file with `curl -F`:

```sh
curl -F file=@hello.txt http://127.0.0.1:8000/files/
```

{* compat/testdata/golden/request-files/001/responses.json case[bytes-file] *}

Without the file, you get a validation error:

{* compat/testdata/golden/request-files/001/responses.json case[bytes-no-body] show[response] *}

## Declare a file as UploadFile { #declare-a-file-as-uploadfile }

For larger files, or when you need the name and the type of the file, declare the field as `*fastapi.UploadFile`:

{* examples/request-files/main.go region[upload-file] hl[2] *}

The `UploadFile` has several advantages over `[]byte`:

- It is a spooled file. The content stays in memory up to 1 MiB, and moves to a temporary file when it is larger, so a large upload does not use all of the memory.
- It carries metadata of the upload: `Filename`, `Size` (the real size of the content), `Header` (the headers of the part), and `ContentType()`.
- It implements `io.Reader`, `io.Writer`, `io.Seeker`, and `io.Closer`, so you can pass it to any function that reads or copies a file. `ReadAll()` returns the whole content, and `InMemory()` tells where the content is.

The content has one position that all the methods share, as in a normal file. After you read the content once, call `Seek(0, io.SeekStart)` to read it again. An `UploadFile` is not safe for concurrent use.

You do not close the file yourself: FastAPI Go closes the files of a request when the request is done, after the background tasks.

{* compat/testdata/golden/request-files/001/responses.json case[upload-file] *}

The OpenAPI document describes the body as `multipart/form-data`, and each file as a string with the format `binary`:

{* compat/testdata/golden/request-files/001/openapi.json path[$.components.schemas.Body_create_upload_file_uploadfile__post] *}

If the client sends plain text in a field where a file is expected, the error says so:

{* compat/testdata/golden/request-files/001/responses.json case[upload-text-field-not-file] show[response] *}

## What "form data" is { #what-is-form-data }

A form with files is encoded as `multipart/form-data`, and a form without files as `application/x-www-form-urlencoded`. The same route can read both kinds of fields. [Form Data](request-forms.md) explains the form fields. The next page, [Request Forms and Files](request-forms-and-files.md), uses fields and files together.

## Make a file optional { #make-a-file-optional }

Add `,optional` to the tag to make an upload optional. For an `UploadFile`, the pointer is `nil` when the client sends no file. For `[]byte`, the slice is empty:

{* examples/request-files/main.go region[tutorial001-02] hl[4,12] *}

A request without a file succeeds:

{* compat/testdata/golden/request-files/001_02/responses.json case[upload-no-body] *}

A file input that the browser submits with no file chosen, which has no file name and no content, also counts as not sent.

## Add metadata to a file { #add-metadata-to-a-file }

A file field takes the same descriptive tags as other fields, such as `description`:

{* examples/request-files/main.go region[tutorial001-03] hl[4,9] *}

The description appears in the OpenAPI document:

{* compat/testdata/golden/request-files/001_03/openapi.json path[$.components.schemas.Body_create_file_files__post] *}

## Receive many files { #receive-many-files }

To receive several files in one field, declare a slice: `[][]byte` for bytes, or `[]*fastapi.UploadFile`. The client repeats the field name, and the files keep their order:

{* examples/request-files/main.go region[tutorial002] hl[4,13] *}

The route `GET /` returns an HTML page with two forms that upload to these routes, so you can try them in a browser:

{* examples/request-files/main.go region[upload-forms] *}

To upload from the command line, repeat the field:

```sh
curl -F files=@a.txt -F files=@b.txt http://127.0.0.1:8000/uploadfiles/
```

{* compat/testdata/golden/request-files/002/responses.json case[upload-two-files] *}

## Add metadata to many files { #add-metadata-to-many-files }

The `description` tag also works on a slice of files:

{* examples/request-files/main.go region[tutorial003] hl[4,13] *}

## Save an uploaded file { #save-an-uploaded-file }

The file name comes from the client, so it is untrusted input. The server returns it as it was sent, even when it is a path:

{* compat/testdata/golden/request-files/001/responses.json case[upload-file-path-name] *}

/// danger | Never use the file name as a path
Do not join `Filename` to a directory as it is. A name such as `../../etc/cron.d/x` would write outside of the directory. Generate your own name for the file, and keep `Filename` as metadata. If you must use the client's name, keep only its last element.
///

The example shows one careful way. It keeps the last element of the name with both kinds of separator, refuses an empty name, `.`, and `..`, and does not overwrite an existing file:

{* examples/request-files/main.go region[save-upload] *}

## Limit uploads { #limit-uploads }

FastAPI Go parses a form before it resolves the dependencies of the route, including the security dependencies. A client that is not logged in can already make the server hold uploaded files: each file takes up to 1 MiB of memory, and a larger file also takes a temporary file and an open file descriptor until the request ends.

/// danger | The defaults have no size limit
By default, the size of the body is not limited, and a form can have up to 1000 files, 1000 fields, and 1 MiB for each text field. These are the same defaults as FastAPI. No option limits the size of one uploaded file by itself. Limit the whole body with `fastapi.MaxBodySize`.
///

For a route that takes uploads, set the limits that you need:

{* examples/request-files/main.go region[save-app] hl[15] *}

- `fastapi.MaxBodySize(n)` limits the whole body in bytes, all files and fields together. A larger body is answered with status `413`.
- `fastapi.MaxFormFiles(n)` limits the number of files. More files are answered with status `400` and the detail `Too many files. Maximum number of files is N.`.
- `fastapi.MaxFormFields(n)` limits the number of fields that are not files. More fields are answered with status `400`.
- `fastapi.MaxFormPartSize(n)` limits the size of one text field in bytes. It does not apply to files.

You can give these options to `fastapi.New`, to a router, or to one route. The innermost one wins.

For a public server, start with `fastapi.SafeLimits()`, which you pass to `fastapi.New`. It sets `MaxBodySize` to 100 MiB, `MaxFormFiles` to 100, `MaxFormFields` to 1000, and `MaxFormPartSize` to 1 MiB, except for a limit that you set yourself. 100 MiB is a limit for uploads. A route that does not take uploads should set a much smaller `MaxBodySize` of its own. See [Request Body Limits](../advanced/request-body-limits.md).

## Recap { #recap }

- Use the tag `file:"name"` with `[]byte` for small files and with `*fastapi.UploadFile` for the rest.
- Add `,optional` when the upload is optional.
- Use a slice type to receive many files.
- Never use `Filename` as a path as it is.
- Limit the size and the number of uploads for a route that is open to the public.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **A tag and a type.** FastAPI reads `Annotated[bytes, File()]` or a parameter typed `UploadFile`. FastAPI Go reads a field with the tag `file:"name"` and the type `[]byte` or `*fastapi.UploadFile`.
* **Optional files.** In FastAPI, `UploadFile | None = None` makes a file optional. In FastAPI Go, add `,optional` to the tag.
* **No `async` methods.** `UploadFile` is a normal file in Go. Its methods block, and they implement the `io` interfaces, so you do not `await` them.
* **No `python-multipart`.** FastAPI Go parses `multipart/form-data` itself, following `python-multipart` 0.0.37.
* **Safer limits are opt-in.** The defaults match FastAPI: no limit on the body. Use `fastapi.SafeLimits()` for a public server.
* **No `UploadFile` text in errors.** In some errors, FastAPI puts the Python `repr` of its `UploadFile` in `input`. FastAPI Go does not reproduce it.

See also: [Compatibility differences](../compatibility/differences.md), [Form Data](request-forms.md), and [Request Forms and Files](request-forms-and-files.md).
