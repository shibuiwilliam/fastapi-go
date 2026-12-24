# Custom Response - HTML, Stream, File, others

By default a handler returns data, and FastAPI Go answers with JSON. This page shows how to answer with something else, such as HTML, plain text, a redirect, a stream, or a file. There are two ways: you choose a response class for the route, or the handler returns a response itself.

## Choose a response class { #choose-a-response-class }

The option `fastapi.ResponseClass[R]()` selects the response class `R` for a route. The class decides how a result that is not already a response is written, and which media type the OpenAPI document shows. You give the class as a type argument, because the choice is a type and not a value.

For example, `fastapi.HTMLResponse` writes a `string` result as the body, with the media type `text/html`. First, the HTML that the examples use:

{* examples/custom-response/main.go region[html-content] *}

Then the route:

{* examples/custom-response/main.go region[html-response] hl[5] *}

The client gets the HTML, and the header `Content-Type` is `text/html`:

{* compat/testdata/golden/custom-response/002/responses.json case[items] headers[content-type] *}

The class is also in the OpenAPI document, so the interactive docs know that this route answers with `text/html`:

{* compat/testdata/golden/custom-response/002/openapi.json path[$.paths./items/.get.responses] *}

## Return a response { #return-a-response }

A handler can also return a response, and FastAPI Go writes it as it is. The result type is the response type, and you create the value with a constructor such as `fastapi.NewHTMLResponse`:

{* examples/custom-response/main.go region[return-html] hl[3,4] *}

The response on the wire is the same as before. The difference is in the OpenAPI document. Without the option `fastapi.ResponseClass`, the framework does not know that the route sends HTML, and it documents the default `application/json`:

{* compat/testdata/golden/custom-response/003/openapi.json path[$.paths./items/.get.responses] *}

To get both, return the response and name the class. The handler decides the content, and the class is the documentation:

{* examples/custom-response/main.go region[generate-html] *}

{* examples/custom-response/main.go region[both] hl[3,5] *}

{* compat/testdata/golden/custom-response/004/openapi.json path[$.paths./items/.get.responses] *}

/// info | A returned response skips the response model
A response that the handler returns is not validated, filtered, or serialized by the response model. The headers and the status of the injected `*fastapi.Response` are not merged into it either. [Return a Response Directly](response-directly.md) explains this in more detail.
///

## Available responses { #available-responses }

The root package has these response types. Each has a constructor, and the fields of the struct are public, so you can change the status, the headers, and, for most types, the media type (`MediaType`) after you create it.

| Type | Constructor | What it sends |
|---|---|---|
| `fastapi.Response` | `fastapi.NewResponse(status, body, mediaType)` | A body of bytes with a media type that you give. |
| `fastapi.JSONResponse` | `fastapi.NewJSONResponse(status, content)` | The JSON of the content. This is the default class. |
| `fastapi.HTMLResponse` | `fastapi.NewHTMLResponse(status, html)` | HTML, as `text/html`. |
| `fastapi.PlainTextResponse` | `fastapi.NewPlainTextResponse(status, text)` | Text, as `text/plain`. |
| `fastapi.RedirectResponse` | `fastapi.NewRedirectResponse(url)` | A redirect. The status is `307` unless you set it. |
| `fastapi.StreamingResponse` | `fastapi.NewStreamingResponse(chunks, mediaType)` | A body that you produce in chunks. |
| `fastapi.FileResponse` | `fastapi.NewFileResponse(path)` | A file, with `Range`, `ETag`, and `Last-Modified` support. |

For a type that has a `text/*` media type and no charset, FastAPI Go adds `; charset=utf-8`.

/// note | JSON encoding
FastAPI Go writes JSON with the standard library's `encoding/json` encoder, with HTML escaping turned off, so `<` is written as it is and not as `\u003c`. FastAPI offers `UJSONResponse` and `ORJSONResponse` for other encoders, but both are deprecated there, and FastAPI Go has no counterpart.
///

## Plain text { #plain-text }

`fastapi.PlainTextResponse` as a class sends the string as `text/plain`:

{* examples/custom-response/main.go region[plain-text] hl[5] *}

{* compat/testdata/golden/custom-response/005/responses.json case[main] *}

## Redirects { #redirects }

Return a `fastapi.NewRedirectResponse` to send the client to another URL. The status is `307` ("Temporary Redirect"), which keeps the method of the request:

{* examples/custom-response/main.go region[redirect] hl[3,4] *}

{* compat/testdata/golden/custom-response/006/responses.json case[redirect] *}

You can also use the class, with a string result that is the URL:

{* examples/custom-response/main.go region[redirect-class] hl[4,5] *}

The default status of the class is `307`. Add the option `fastapi.Status` to use another one, for example `http.StatusFound` (`302`):

{* examples/custom-response/main.go region[redirect-status] hl[5] *}

{* compat/testdata/golden/custom-response/006c/responses.json case[redirect] *}

The OpenAPI document shows the status of the class, and a redirect has no content:

{* compat/testdata/golden/custom-response/006c/openapi.json path[$.paths./pydantic.get.responses] *}

## Stream a response { #stream-a-response }

A `fastapi.StreamingResponse` sends the body in chunks, as your code produces them. The content is an `iter.Seq2[[]byte, error]`. If you have an `iter.Seq` of strings or byte slices, `fastapi.StreamChunks` converts it:

{* examples/custom-response/main.go region[stream-generator] hl[4:10,11] *}

The generator runs in its own goroutine, and the response stops it when the client disconnects. The loop `if !yield(...) { return }` is how a generator learns about that. [Stream Data](stream-data.md) goes deeper.

### Stream a file-like object { #stream-a-file-like-object }

Any `io.Reader` is a source for the stream. `fastapi.StreamReader` reads it in chunks of up to 32 KiB, and it closes the reader when the stream ends, whatever the reason. Pass the request context, so that a cancelled request stops the reading:

{* examples/custom-response/main.go region[stream-file] hl[3:7,8] *}

Here the media type is given as the second argument of `fastapi.NewStreamingResponse`. This route only streams the bytes. To serve a file with `Range` support, use the next class.

## File responses { #file-responses }

`fastapi.FileResponse` sends a file. It sets `Content-Length`, `Last-Modified`, and `ETag` from the file, and it guesses the media type from the name. It also answers requests with a `Range` header:

{* examples/custom-response/main.go region[file-response] hl[4] *}

{* compat/testdata/golden/custom-response/009/responses.json case[range] headers[content-type,accept-ranges,content-range] *}

An invalid range is a `400`, and a range that the file cannot satisfy is a `416`. The media type of the response here is `video/mp4`, which comes from the name `large-video-file.mp4`.

The class form takes the path as a string result:

{* examples/custom-response/main.go region[file-class] hl[4,5] *}

/// danger | Do not build the path from request data
`fastapi.FileResponse` opens the path exactly as you give it, and it does not sanitize it. If part of the path comes from the request, for example a path parameter, check it first. Otherwise a client can read any file that the process can read, with a value such as `../../etc/passwd`. To serve a directory, use [Static Files](../tutorial/static-files.md), which checks the paths. To serve one file of an `fs.FS` such as an `embed.FS`, use `fastapi.NewFileResponseFS`: a name inside an `fs.FS` cannot leave it.
///

## Set a default response class { #set-a-default-response-class }

When most routes of an app answer with the same class, set it once, when you create the `App`. The same option works on a router. A route can still choose another class:

{* examples/custom-response/main.go region[default-class] hl[2] *}

{* compat/testdata/golden/custom-response/010/responses.json case[items] *}

## Write your own response class { #write-your-own-response-class }

A response class is a type with the method `ResponseClass() fastapi.ResponseClassInfo`. The returned value holds the media type that the document shows, the default status, and an optional function `Render` that turns the result of the handler into a response. [Stream Data](stream-data.md) has a small class, `PNGStreamingResponse`, that streams bytes with the media type `image/png`.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **A type argument.** FastAPI reads `response_class=HTMLResponse` as a value. FastAPI Go reads `fastapi.ResponseClass[fastapi.HTMLResponse]()`. The same option sets the default class of an `App` or a router, which FastAPI calls `default_response_class`.
* **Constructors.** A response is a struct with public fields, and you create it with `fastapi.NewXxxResponse`. The status code is the first argument of the constructors that take one.
* **No `UJSONResponse` and `ORJSONResponse`.** They are deprecated in FastAPI, so FastAPI Go leaves them out.
* **Key order of JSON.** `fastapi.JSONResponse` writes the keys of a struct in the order of its fields and the keys of a map in sorted order, with the format of `encoding/json`. Python writes the keys in insertion order and writes `1.0` for a float.
* **The responses match.** The statuses, the headers, and the bodies on this page, including the `Range` handling of a file, and the OpenAPI documents, are the same as FastAPI's.

See also: [Compatibility differences](../compatibility/differences.md).
