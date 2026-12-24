# Configure Swagger UI

The interactive docs at `/docs` are Swagger UI, and Swagger UI has many settings. This page shows how to change them from your app, with the option `fastapi.SwaggerUIParameters`.

## The example app { #the-example-app }

The three examples on this page use the same app, which has one route. They differ only in the parameters that they pass:

{* examples/configure-swagger-ui/main.go region[user] *}

{* examples/configure-swagger-ui/main.go region[app] *}

`fastapi.SwaggerUIParameters` takes a `map[string]any`. The keys are the names of Swagger UI's configuration parameters, and the values are JSON values. The app writes them into the HTML of `/docs`.

## Disable syntax highlighting { #disable-syntax-highlighting }

Swagger UI highlights the code of the examples and the responses. If you do not want that, pass the parameter `syntaxHighlight` with the value `false`:

{* examples/configure-swagger-ui/main.go region[tutorial001] hl[2] *}

Swagger UI now shows the code without highlighting. The page of the app has the parameter in its configuration, after the defaults:

```text
"deepLinking": true,
"showExtensions": true,
"showCommonExtensions": true,
"syntaxHighlight": false,
```

## Change the theme { #change-the-theme }

The same parameter can also be an object. Give it a `theme`, and Swagger UI uses that color scheme for the highlighting:

{* examples/configure-swagger-ui/main.go region[tutorial002] hl[2] *}

The parameter is written into the page as `"syntaxHighlight": {"theme": "obsidian"}`. The names of the themes and the other parameters are Swagger UI's, and its [configuration documentation](https://swagger.io/docs/open-source-tools/swagger-ui/usage/configuration/) lists them.

## Override a default { #override-a-default }

The app sets some parameters on its own. `fastapi.SwaggerUIDefaultParameters()` returns a copy of them:

| Parameter | Default |
|---|---|
| `dom_id` | `"#swagger-ui"` |
| `layout` | `"BaseLayout"` |
| `deepLinking` | `true` |
| `showExtensions` | `true` |
| `showCommonExtensions` | `true` |

Your parameters are merged over these. A key that has the name of a default replaces its value, so you can change one of them:

{* examples/configure-swagger-ui/main.go region[tutorial003] hl[2] *}

Now the page has `"deepLinking": false`, in the place where the default was.

## Run it { #run-it }

Run the example from the root of the repository. The flag `--tutorial` picks the app, and the other flags are the ones of the server:

```sh
go run ./examples/configure-swagger-ui --tutorial 002 --port 8000
```

Open `http://127.0.0.1:8000/docs` to see the effect.

## The order and the values { #the-order-and-the-values }

A Go map has no order, so the page writes the parameters in a fixed order. The defaults come first, in the order of the table above, and your other keys follow in sorted order. If the order inside a nested value matters, pass an `*openapi.Map[any]` for that value. It keeps the order in which you set the members.

The values are written as JSON that is safe inside HTML. The characters `<`, `>`, and `&` become the escape sequences `\u003c`, `\u003e`, and `\u0026`, so no value can close the `<script>` element of the page. A value that cannot be written as JSON, such as a channel, is an error that `Build` reports when the app starts.

## Related options { #related-options }

Two more options belong to the same page:

- `fastapi.SwaggerUIInitOAuth` passes settings to Swagger UI's `initOAuth` call, for example a client id for the **Authorize** button. The values are written in the same safe way.
- `fastapi.SwaggerUIOAuth2RedirectURL` changes the URL of the page that receives the OAuth2 redirect. The default is `/docs/oauth2-redirect`.

To change the scripts and style sheets that the page loads, read [Custom Docs UI Static Assets](custom-docs-ui-assets.md).

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **An option, not an argument.** FastAPI reads `swagger_ui_parameters={...}` in the `FastAPI(...)` call. FastAPI Go reads `fastapi.SwaggerUIParameters(map[string]any{...})`, which you pass to `fastapi.New`.
* **The order of keys.** A Python dict keeps the order of its keys. A Go map does not, so the page writes the defaults first and your other keys in sorted order. Use `*openapi.Map[any]` for a nested value whose order matters.
* **Bad values fail early.** FastAPI fails on the first request to `/docs` when a value cannot be turned into JSON. FastAPI Go reports it in `Build`.
* **Safe JSON in the page.** The parameters are escaped for HTML. The page has the same content as FastAPI's. Only the order of your own keys can differ.

See also: [Intentional differences](../compatibility/differences.md) and [Metadata and Docs URLs](../tutorial/metadata.md).
