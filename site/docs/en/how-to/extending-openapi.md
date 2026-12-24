# Extending OpenAPI

The app builds the OpenAPI document from your routes, and sometimes you need something in it that the options do not offer, such as a vendor extension, a logo, or a change to every operation. This page shows how to take the generated document, change it, and give it back with `app.SetOpenAPIFunc`.

## When the options are enough { #when-the-options-are-enough }

For the usual metadata, you do not need this page. The options `fastapi.Title`, `fastapi.Version`, `fastapi.Contact`, `fastapi.License`, `fastapi.Servers`, and `fastapi.OpenAPITags` set the matching parts of the document. [Metadata and Docs URLs](../tutorial/metadata.md) covers them. Use `SetOpenAPIFunc` when you want to change something that no option reaches.

## The app { #the-app }

The example has one route, so that the document is small:

{* examples/extending-openapi/main.go region[read-items] *}

## Change the generated document { #change-the-generated-document }

`app.GenerateOpenAPI()` builds the document with the generator of the framework, as it would if you did nothing. It returns a new `*openapi.Document` each time, and nothing in it is shared with your route definitions, so you can change it freely. Write a function that generates the document, changes it, and returns it:

{* examples/extending-openapi/main.go region[custom-openapi] hl[2,6:13] *}

The `Info` of the document has fields for the title, the version, the summary, and the description. The extensions of the object, the members that start with `x-`, go in `Info.Extra`. It is an `*openapi.Map[any]`, which keeps the order in which you add the members, so the output is stable. Here, the extension `x-logo` adds a logo for the tools that read it.

## Use the function { #use-the-function }

Create the app and add the route as usual. Then give the function to the app:

{* examples/extending-openapi/main.go region[app,set] *}

The framework calls your function once for each `Build`, keeps the result, and uses it everywhere: for `/openapi.json`, for `app.OpenAPI()` and `app.OpenAPIJSON()`, and for the docs pages. It is the same job that the `openapi_schema` cache does in FastAPI, so your function needs no cache of its own. If you add a route later, the next `Build` calls the function again.

## Check it { #check-it }

Run the example from the root of the repository and open `http://127.0.0.1:8000/openapi.json`:

```sh
go run ./examples/extending-openapi
```

The `info` object of the document is now the one that the function set:

```json
{
    "title": "Custom title",
    "summary": "This is a very custom OpenAPI schema",
    "description": "Here's a longer description of the custom **OpenAPI** schema",
    "version": "2.5.0",
    "x-logo": {
        "url": "https://fastapi.tiangolo.com/img/logo-margin/logo-teal.png"
    }
}
```

The rest of the document, with the path `/items/` and its operation, is what the generator made. `/docs` and `/redoc` show the new information, because they load the same document.

## Rules for the function { #rules-for-the-function }

- **Do not call `app.OpenAPI()` or `app.OpenAPIJSON()` inside the function.** They would need the document that the function is making. The call returns an error instead of hanging. Return that error from your function, and `Build` reports it.
- **An error, a `nil` document, or a panic is a `Build` error.** The app does not start with a function that fails.
- **Do not change the document after you return it.** The framework shares it with every request.
- **`app.SetOpenAPIFunc(nil)` goes back to the generator of the framework.**

/// info | A function that is not called
`Build` generates the document only when the URL of the document is not empty. With `fastapi.OpenAPIURL("")`, as in [Conditional OpenAPI](conditional-openapi.md), the function runs the first time you call `app.OpenAPI()`.
///

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **A method, not an assignment.** FastAPI replaces `app.openapi` with your function, and your function caches the result in `app.openapi_schema`. FastAPI Go has `app.SetOpenAPIFunc(fn)`. The app calls `fn` once for each `Build` and keeps the result, so there is no cache to write.
* **Start from the app's own document.** FastAPI's example calls `get_openapi(title=..., routes=app.routes)`. In FastAPI Go, `app.GenerateOpenAPI()` already has the title, the routes, and every other setting of the app, and you change the fields that you want.
* **Typed, ordered objects.** The document is an `openapi.Document` struct, not a dict. Members that you add by hand go in the `Extra` field of the object, an ordered map.
* **Errors at startup.** An error in the function is reported by `Build`, not on the first request to `/openapi.json`.

See also: [Intentional differences](../compatibility/differences.md) and [Configure Swagger UI](configure-swagger-ui.md).
