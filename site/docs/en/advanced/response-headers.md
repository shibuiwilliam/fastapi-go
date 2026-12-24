# Response Headers

A response has headers next to its body, and sometimes your route has to set them, for example to tell the client about the language of the content. This page shows two ways to do it: on a response that you return, and on a response that the framework creates for you.

Both examples answer with this small body:

{* examples/response-headers/main.go region[message] *}

## Headers on a returned response { #headers-on-a-returned-response }

Every response type has a field `Headers` of the type `http.Header`. When the handler returns a response, as in [Return a Response Directly](response-directly.md), set the field before you return it:

{* examples/response-headers/main.go region[tutorial001] hl[5] *}

Both headers are on the wire, next to the `Content-Type` that the response sets itself:

{* compat/testdata/golden/response-headers/001/responses.json case[headers] show[response] headers[content-type,x-cat-dog,content-language] *}

The names of the keys of an `http.Header` literal are best written in the canonical form, such as `X-Cat-Dog`, because `net/http` looks up a header by that form in your own code. FastAPI Go canonicalizes the keys when it writes the response, so any case is sent as `X-Cat-Dog`, and the `Set` and `Add` methods do this for you.

## Headers on the injected response { #headers-on-the-injected-response }

When the handler returns data, you have no response object yet. Ask for one in the input struct with a field of the type `*fastapi.Response`, and the framework gives you a temporary response. Its status, headers, and cookies are copied to the response that the framework builds from your result:

{* examples/response-headers/main.go region[tutorial002] hl[3:5,6] *}

The field has no tag, because the type says what it is. The result is a normal response, so the response model, the validation, and the documentation still work. The extra header is in the response:

{* compat/testdata/golden/response-headers/002/responses.json case[headers] show[response] headers[content-type,x-cat-dog] *}

/// note
The headers of the injected response are added after the headers that the response class sets. If both have the same name, the response has the header twice. Use a different name, or return the response yourself.
///

/// warning | Not for a returned response
The injected `*fastapi.Response` works only for data that the framework turns into a response. When the handler returns a response, as in the first example, the framework does not merge the injected one. Set the headers on the response that you return.
///

## Custom headers { #custom-headers }

The convention for a custom header is to start the name with `X-`, as in `X-Cat-Dog`. If a browser application has to read the header from another origin, add the name with the CORS option `middleware.CORSExposeHeaders`. See [CORS](../tutorial/cors.md).

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **The temporary response is a struct field.** FastAPI reads a parameter `response: Response`. FastAPI Go reads a field of the type `*fastapi.Response` in the input struct, without a tag.
* **Headers are `http.Header`.** FastAPI uses a dict-like `MutableHeaders`. In Go, use the methods `Set`, `Add`, and `Del` of `http.Header`, which store the canonical form of the name. The responses on the wire are the same, and a client does not see a difference.
* **The responses match.** The status, the headers, and the body of the two examples on this page are the same as FastAPI's.

See also: [Compatibility differences](../compatibility/differences.md) and [Response Cookies](response-cookies.md).
