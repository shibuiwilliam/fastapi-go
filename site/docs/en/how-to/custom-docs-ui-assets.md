# Custom Docs UI Static Assets (Self-Hosting)

The built-in docs pages load the JavaScript and CSS of Swagger UI and ReDoc from a CDN. This page shows how to load them from another CDN, or from files that your own app serves, for example when the machines that read the docs have no access to the internet.

## What the built-in pages load { #what-the-built-in-pages-load }

The page at `/docs` loads `swagger-ui-bundle.js` and `swagger-ui.css` from the `swagger-ui-dist@5` package on the jsDelivr CDN. The page at `/redoc` loads `redoc.standalone.js` from the `redoc@2` package on the same CDN. Both pages also load the favicon of FastAPI.

To change a URL, you serve the pages yourself. The package gives you the functions that build them: `fastapi.SwaggerUIHTML`, `fastapi.ReDocHTML`, and `fastapi.SwaggerUIOAuth2RedirectHTML`. They return the same HTML that the built-in pages return. You call them from your own handlers and pass the URLs that you want.

## Turn off the built-in pages { #turn-off-the-built-in-pages }

The routes of the docs are served before the routes of your app, so a route of yours at `/docs` would never be reached. Turn the built-in pages off first. `fastapi.DocsURL("")` removes `/docs` and its OAuth2 redirect page, and `fastapi.RedocURL("")` removes `/redoc`. The OpenAPI document at `/openapi.json` stays.

## Serve the pages yourself { #serve-the-pages-yourself }

The example keeps what the three pages share in a small struct, with the three URLs that differ:

{* examples/custom-docs-ui-assets/main.go region[docs-type] *}

The method `register` adds the three pages and a route to try them with. The names `openAPIURL`, `oauth2RedirectURL`, and `title` are constants of the example: the URL of the document, `/docs/oauth2-redirect`, and the title of the app. An app has no attributes to read these values back, so the example states them once.

{* examples/custom-docs-ui-assets/main.go region[register] hl[3:9,13,17:21] *}

Notes on the code:

- Each handler returns `*fastapi.HTMLResponse`, so the response is HTML with the right content type.
- `fastapi.SwaggerUIHTML` returns an error as well, because it can fail when a parameter cannot be written as JSON. `fastapi.ReDocHTML` cannot fail.
- A field that you leave empty keeps the default. Here the favicon is not set, so the pages use the default favicon.
- `fastapi.IncludeInSchema(false)` keeps the three pages out of the OpenAPI document. They are not part of your API.
- The OAuth2 redirect page is the page that Swagger UI opens after a login with OAuth2. Serve it at the URL that you pass as `OAuth2RedirectURL`.
- The title and the URLs are escaped for the place where they are written, so a title with `<` or `&` in it cannot break the page.

## Load the assets from another CDN { #load-the-assets-from-another-cdn }

The first variant only changes the URLs. It loads the files from unpkg instead of jsDelivr:

{* examples/custom-docs-ui-assets/main.go region[tutorial001] hl[3:5] *}

Run it, and open `/docs` and `/redoc`:

```sh
go run ./examples/custom-docs-ui-assets --tutorial 001 --port 8000
```

The source of the page now names unpkg. You can check it with `curl http://127.0.0.1:8000/docs`.

## Serve the files yourself { #serve-the-files-yourself }

The second variant serves the files from your app, so that the docs work with no outside network. It takes three steps.

First, put the three files in a directory named `static` next to the program. The example uses the same files that the first variant loads from unpkg, so you can download them from there:

```sh
mkdir -p static
curl -L -o static/swagger-ui-bundle.js https://unpkg.com/swagger-ui-dist@5/swagger-ui-bundle.js
curl -L -o static/swagger-ui.css https://unpkg.com/swagger-ui-dist@5/swagger-ui.css
curl -L -o static/redoc.standalone.js https://unpkg.com/redoc@2/bundles/redoc.standalone.js
```

Second, mount the directory at `/static` with the `staticfiles` package. Third, point the three URLs at the mount. The paths are relative to your own server:

{* examples/custom-docs-ui-assets/main.go region[tutorial002] hl[3,5:7] *}

Run it from the directory that holds `static`:

```sh
go run ./examples/custom-docs-ui-assets --tutorial 002 --port 8000
```

The pages `/docs` and `/redoc` now load their scripts from `/static`, and the browser makes no request to a CDN for them. See [Static Files](../tutorial/static-files.md) for the options of `staticfiles`.

/// info | The favicon and the fonts
The pages still use the default favicon, which is a URL on the web. Set `SwaggerFaviconURL` and `ReDocFaviconURL` to a file under `/static` to serve it yourself. ReDoc also loads a style sheet with fonts from Google Fonts by default. Set `DisableGoogleFonts` in the `ReDocConfig` to leave it out.
///

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **Config structs.** FastAPI calls `get_swagger_ui_html(openapi_url=..., title=..., swagger_js_url=...)` with keyword arguments. FastAPI Go takes a `fastapi.SwaggerUIConfig` or `fastapi.ReDocConfig` struct, and an empty string field means the default. `get_redoc_html(with_google_fonts=False)` is the field `DisableGoogleFonts`.
* **The URLs are not attributes.** FastAPI reads `app.openapi_url` and `app.swagger_ui_oauth2_redirect_url`. A Go `*fastapi.App` has no such attributes, so you write the URLs yourself, as the constants of the example.
* **Escaped output.** `SwaggerUIHTML` and `ReDocHTML` escape the title and the URLs for the place where they appear. FastAPI pastes them in as they are, so a title such as `</title><script>...` can inject script there. For a title or URL without `&`, `'`, `"`, `<`, or `>`, the bytes are the same as FastAPI's.
* **An error from `SwaggerUIHTML`.** A parameter that cannot be written as JSON is an error that the function returns.

See also: [Configure Swagger UI](configure-swagger-ui.md), [Metadata and Docs URLs](../tutorial/metadata.md), and [Intentional differences](../compatibility/differences.md).
